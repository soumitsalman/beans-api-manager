package gobeansack_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
	"time"

	"github.com/soumitsalman/cafecito-api-platform/apis/beans/router"
	"github.com/soumitsalman/cafecito-api-platform/apis/beans/search"
	"github.com/stretchr/testify/require"
)

type searchFunc func(context.Context, search.SearchParams) ([]search.SearchResult, error)

func (fn searchFunc) Search(ctx context.Context, params search.SearchParams) ([]search.SearchResult, error) {
	return fn(ctx, params)
}

type fakeSearchClient struct {
	name string
	call searchFunc
}

func (client *fakeSearchClient) Name() string { return client.name }
func (client *fakeSearchClient) Search(ctx context.Context, params search.SearchParams) ([]search.SearchResult, error) {
	return client.call(ctx, params)
}

func TestSearchMergesUniqueResults(t *testing.T) {
	for _, tc := range []struct {
		name     string
		batches  [][]string
		fail     []bool
		limit    int
		want     []string
		attempts int
	}{
		{
			name:     "first provider fills",
			batches:  [][]string{{"https://a.example/1", "https://a.example/2"}, {"https://b.example/1"}},
			limit:    2,
			want:     []string{"https://a.example/1", "https://a.example/2"},
			attempts: 1,
		},
		{
			name:     "merge unique from next",
			batches:  [][]string{{"https://a.example/1"}, {"https://b.example/1", "https://b.example/2"}, {"https://c.example/1"}},
			limit:    2,
			want:     []string{"https://a.example/1", "https://b.example/1"},
			attempts: 2,
		},
		{
			name:     "duplicates ignored",
			batches:  [][]string{{"https://a.example/1", "https://a.example/1"}, {"https://a.example/1", "https://b.example/1"}, {"https://c.example/1"}},
			limit:    3,
			want:     []string{"https://a.example/1", "https://b.example/1", "https://c.example/1"},
			attempts: 3,
		},
		{
			name:     "skip error then merge",
			batches:  [][]string{nil, {"https://b.example/1"}, {"https://c.example/1"}},
			fail:     []bool{true, false, false},
			limit:    2,
			want:     []string{"https://b.example/1", "https://c.example/1"},
			attempts: 3,
		},
		{
			name:     "partial when short",
			batches:  [][]string{{"https://a.example/1"}, {"https://a.example/1", "https://b.example/1"}},
			limit:    5,
			want:     []string{"https://a.example/1", "https://b.example/1"},
			attempts: 2,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			clients := make([]search.SearchClient, 0, len(tc.batches))
			for index, urls := range tc.batches {
				index, urls := index, urls
				clients = append(clients, &fakeSearchClient{name: tc.name, call: func(_ context.Context, params search.SearchParams) ([]search.SearchResult, error) {
					calls++
					require.Equal(t, tc.limit, params.Limit)
					if index < len(tc.fail) && tc.fail[index] {
						return nil, errors.New("fake failure")
					}
					results := make([]search.SearchResult, len(urls))
					for i, item_url := range urls {
						results[i] = search.SearchResult{URL: item_url}
					}
					return results, nil
				}})
			}
			engine := testSearchEngine(clients, nil)
			results, err := engine.Search(context.Background(), search.SearchParams{Query: "topic", Limit: tc.limit})
			require.NoError(t, err)
			got := make([]string, len(results))
			for i, item := range results {
				got[i] = item.URL
			}
			require.Equal(t, tc.want, got)
			require.Equal(t, tc.attempts, calls)
			require.NoError(t, engine.Close())
		})
	}
}

func TestSearchBestEffortAndCancellation(t *testing.T) {
	engine := testSearchEngine([]search.SearchClient{&fakeSearchClient{name: "failure", call: func(context.Context, search.SearchParams) ([]search.SearchResult, error) {
		return nil, errors.New("failure")
	}}}, nil)
	results, err := engine.Search(context.Background(), search.SearchParams{Query: "topic", Limit: 20})
	require.NoError(t, err)
	require.Empty(t, results)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = engine.Search(ctx, search.SearchParams{Query: "topic"})
	require.ErrorIs(t, err, context.Canceled)
	require.NoError(t, engine.Close())

}

type journalSnapshot struct {
	ctx_err error
	params  search.SearchParams
	results []search.SearchResult
}
type blockingSearchJournal struct {
	started chan struct{}
	release chan struct{}
	saved   chan journalSnapshot
	closed  atomic.Bool
}

func (writer *blockingSearchJournal) JournalResults(ctx context.Context, params *search.SearchParams, results []search.SearchResult, _ string) error {
	close(writer.started)
	<-writer.release
	writer.saved <- journalSnapshot{ctx.Err(), *params, results}
	return nil
}
func (writer *blockingSearchJournal) Close(context.Context) error {
	writer.closed.Store(true)
	return nil
}

func TestSearchJournalSnapshotsAndShutdown(t *testing.T) {
	writer := &blockingSearchJournal{started: make(chan struct{}), release: make(chan struct{}), saved: make(chan journalSnapshot, 1)}
	original := []search.SearchResult{{URL: "https://example.com", Tags: []string{"original"}}}
	engine := testSearchEngine([]search.SearchClient{&fakeSearchClient{name: "fake", call: func(context.Context, search.SearchParams) ([]search.SearchResult, error) { return original, nil }}}, []search.SearchJournal{writer})
	request_ctx, cancel_request := context.WithCancel(context.Background())
	params := search.SearchParams{Query: "topic", IncludeDomains: []string{"original.com"}, Limit: 1}
	returned, err := engine.Search(request_ctx, params)
	require.NoError(t, err)
	<-writer.started
	cancel_request()
	params.IncludeDomains[0] = "changed.com"
	returned[0].URL = "https://changed.com"
	returned[0].Tags[0] = "changed"
	closed := make(chan error, 1)
	go func() { closed <- engine.Close() }()
	select {
	case err := <-closed:
		t.Fatalf("closed before journal drained: %v", err)
	case <-time.After(20 * time.Millisecond):
	}
	require.False(t, writer.closed.Load())
	close(writer.release)
	require.NoError(t, <-closed)
	snapshot := <-writer.saved
	require.NoError(t, snapshot.ctx_err)
	require.Equal(t, "original.com", snapshot.params.IncludeDomains[0])
	require.Equal(t, "https://example.com", snapshot.results[0].URL)
	require.Equal(t, "original", snapshot.results[0].Tags[0])
	require.True(t, writer.closed.Load())
}

func TestSearchHTTPContractAndPassThrough(t *testing.T) {
	var received search.SearchParams
	handler := router.NewRouter(nil, nil, nil, testSearchEngine([]search.SearchClient{&fakeSearchClient{name: "fake", call: searchFunc(func(_ context.Context, params search.SearchParams) ([]search.SearchResult, error) {
		received = params
		return []search.SearchResult{{URL: "https://example.com", Title: "Result", Kind: "news", Image: "https://example.com/image", SiteName: "Example", Favicon: "https://example.com/favicon"}}, nil
	})}}, nil))
	query := url.Values{"q": {"topic"}, "from": {"2026-01-01"}, "to": {"2026-01-02"}, "include_domains": {"example.com,other.com"}, "exclude_domains": {"excluded.com"}, "language": {"es"}, "regions": {"United States,Europe"}, "entities": {"OpenAI,Microsoft"}, "limit": {"5"}}
	for _, path := range []string{"/search"} {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path+"?"+query.Encode(), nil))
		require.Equal(t, 200, recorder.Code, recorder.Body.String())
		require.Equal(t, []string{"example.com", "other.com"}, received.IncludeDomains)
		require.Equal(t, []string{"united states", "europe"}, received.Regions)
		// require.Equal(t, []string{"OpenAI", "Microsoft"}, received.Entities)
		// require.Equal(t, []string{"one", "two"}, received.IncludeKeywords)
		require.Equal(t, "es", received.Language)
		require.Empty(t, received.ContentType)
		require.False(t, received.From.IsZero())
		envelope := parseCollection(t, recorder.Body.Bytes())
		require.Nil(t, envelope.Pagination["next_cursor"])
		require.Equal(t, float64(1), envelope.Pagination["num_results"])
		document := envelope.Data[0]
		require.Equal(t, "news", document["kind"])
		require.Equal(t, "https://example.com/image", document["image"])
		require.Nil(t, document["published_at"])
		require.Equal(t, "Example", document["site_name"])
		require.Equal(t, "https://example.com/favicon", document["favicon"])
		for _, key := range []string{"id", "content_type", "source"} {
			require.NotContains(t, document, key)
		}
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest("GET", "/search?q=topic&limit=20", nil))
	require.Equal(t, 200, recorder.Code)
	require.Empty(t, received.ContentType)
	require.Equal(t, 20, received.Limit)
	require.Empty(t, received.Language)
	require.True(t, received.From.IsZero())
}

func TestSearchRouteValidationAndRemovedRoutes(t *testing.T) {
	calls := 0
	handler := router.NewRouter(nil, nil, nil, testSearchEngine([]search.SearchClient{&fakeSearchClient{name: "fake", call: searchFunc(func(context.Context, search.SearchParams) ([]search.SearchResult, error) {
		calls++
		return nil, nil
	})}}, nil))
	for _, path := range []string{
		"/search", "/search?q=%20", "/search?q=topic&limit=0", "/search?q=topic&limit=101",
		"/search?q=topic&from=2026-01-02&to=2026-01-01", "/search?q=topic&from=invalid",
	} {
		t.Run(path, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, httptest.NewRequest("GET", path, nil))
			require.Equal(t, 400, recorder.Code, recorder.Body.String())
		})
	}
	for _, path := range []string{"/news/search?q=topic", "/blog/latest"} {
		t.Run(path, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, httptest.NewRequest("GET", path, nil))
			require.Equal(t, 404, recorder.Code, recorder.Body.String())
		})
	}
	require.Zero(t, calls)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest("GET", "/search?q=topic&limit=20", nil))
	require.Equal(t, 200, recorder.Code)
	require.Empty(t, parseCollection(t, recorder.Body.Bytes()).Data)
}

func TestSearchTypedFeedsRetainIndexedContract(t *testing.T) {
	server := newTestHTTPServer(t)
	for _, feed := range []struct {
		path         string
		content_type string
	}{
		{"/news/latest", "news"},
		{"/articles/latest", "blog"},
		{"/news/trending", "news"},
	} {
		params := url.Values{"limit": {"5"}}
		if feed.content_type == "blog" {
			params.Set("content_type", "blog")
		}
		status, body := routerGET(t, server.URL, feed.path, params)
		requireStatus(t, 200, status, body)
		for _, item := range parseCollection(t, body).Data {
			require.NotEmpty(t, item["id"])
			require.Equal(t, feed.content_type, item["content_type"])
		}
	}
	status, body := routerGET(t, server.URL, "/news/latest", url.Values{"content_type": {"news"}})
	requireStatus(t, 200, status, body)
}

func testSearchEngine(clients []search.SearchClient, writers []search.SearchJournal) *search.SearchEngine {
	return &search.SearchEngine{Clients: clients, Journals: writers}
}

func TestSearchInitialization(t *testing.T) {
	engine := search.NewSearchEngine(map[string]string{"EXA_API_KEY": "fake", "JINA_API_KEY": "fake", "TAVILY_API_KEY": "fake", "ANALYTICS_JOURNAL_LOCAL_DIR": t.TempDir()})
	require.Len(t, engine.Clients, 3)
	require.Equal(t, "https://api.exa.ai", engine.Clients[0].Name())
	require.Equal(t, "https://s.jina.ai", engine.Clients[1].Name())
	require.Equal(t, "https://api.tavily.com", engine.Clients[2].Name())
	require.Len(t, engine.Journals, 1)
	require.NoError(t, engine.Close())
	empty := search.NewSearchEngine(nil)
	require.Empty(t, empty.Clients)
	require.Empty(t, empty.Journals)
	require.NoError(t, empty.Close())
}

func TestSearchRouterExclusiveDBDispatch(t *testing.T) {
	database := setupTestDB()
	defer database.Close()
	calls := 0
	external := testSearchEngine([]search.SearchClient{&fakeSearchClient{name: "external", call: func(context.Context, search.SearchParams) ([]search.SearchResult, error) {
		calls++
		return nil, nil
	}}}, nil)
	handler := router.NewRouter(database, fakeEmbedder{}, nil, external)
	for _, path := range []string{
		"/news/latest?limit=5",
		"/news/trending?limit=5",
		"/articles/latest?content_type=blog&limit=5",
		"/articles/latest?content_type=press_release&limit=5",
	} {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest("GET", path, nil))
		require.Equal(t, 200, recorder.Code, recorder.Body.String())
	}
	require.Zero(t, calls)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest("GET", "/search?q=topic&limit=5", nil))
	require.Equal(t, 200, recorder.Code)
	require.Equal(t, 1, calls)
	database.Close()
	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest("GET", "/news/latest?limit=5", nil))
	require.Equal(t, 500, recorder.Code)
	require.Equal(t, 1, calls)
}

func TestJinaResultBlankMetadata(t *testing.T) {
	result := (&search.JinaResult{
		URL:   "https://example.com/story",
		Title: "Story",
		Metadata: map[string]any{
			"og:image":     " , ",
			"author":       "",
			"lang":         "en, fr",
			"type":         "article",
			"og:site_name": "   ",
		},
	}).ToSearchResult()
	require.Equal(t, "https://example.com/story", result.URL)
	require.Empty(t, result.Image)
	require.Empty(t, result.Author)
	require.Equal(t, "en", result.Language)
	require.Equal(t, "article", result.Kind)
	require.Empty(t, result.SiteName)
}
