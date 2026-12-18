package gobeansack_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/soumitsalman/cafecito-api-platform/apis/beans/db"
	"github.com/soumitsalman/cafecito-api-platform/apis/beans/router"
	"github.com/stretchr/testify/require"
)

func TestScalarClusterRetrieval(t *testing.T) {
	conn_string := os.Getenv("PG_CONNECTION_STRING")
	if conn_string == "" {
		t.Skip("PG_CONNECTION_STRING is required for isolated scalar cluster fixtures")
	}
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, conn_string)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, conn.Close(context.Background())) })
	schema := "beans_cluster_scalar_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	schema_sql := pgx.Identifier{schema}.Sanitize()
	_, err = conn.Exec(ctx, "CREATE SCHEMA "+schema_sql)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, err := conn.Exec(context.Background(), "DROP SCHEMA "+schema_sql+" CASCADE")
		require.NoError(t, err)
	})
	_, err = conn.Exec(ctx, "SET search_path TO "+schema_sql+", public")
	require.NoError(t, err)
	_, err = conn.Exec(ctx, `
		CREATE TABLE beans (
			id uuid PRIMARY KEY, created timestamptz NOT NULL, url text, title text,
			summary text, image_url text, source_id uuid, base_url text, domain_name text,
			site_name text, favicon text, language text, categories text[], entities text[], regions text[], embedding vector(3)
		);
		CREATE TABLE trend_aggregates (
			id uuid PRIMARY KEY, cluster_id uuid, trend_score double precision,
			mentions bigint, comments bigint, likes bigint, subscribers bigint, related bigint
		);
		CREATE TABLE related_beans (bean_id uuid, related_bean_id uuid, UNIQUE(bean_id, related_bean_id));
		CREATE VIEW trending_beans_view AS
			SELECT b.*, tr.cluster_id, tr.trend_score, tr.mentions, tr.comments, tr.likes, tr.subscribers, tr.related
			FROM beans b INNER JOIN trend_aggregates tr USING(id);
	`)
	require.NoError(t, err)
	id_for := func(n int) uuid.UUID {
		return uuid.MustParse(fmt.Sprintf("00000000-0000-0000-0000-%012d", n))
	}
	created := time.Date(2026, 9, 25, 0, 0, 0, 0, time.UTC)
	insert := func(id, cluster_id, minute, score int, language string) {
		t.Helper()
		_, err := conn.Exec(ctx, `INSERT INTO beans
			(id, created, url, title, summary, source_id, base_url, domain_name, language, categories)
			VALUES ($1, $2, $3, $4, $4, $5, 'https://example.test', 'example.test', $6, ARRAY[$4])`,
			id_for(id), created.Add(time.Duration(minute)*time.Minute), fmt.Sprintf("https://example.test/%d", id),
			fmt.Sprintf("article %d", id), id_for(id%2+1), language)
		require.NoError(t, err)
		_, err = conn.Exec(ctx, `INSERT INTO trend_aggregates
			(id, cluster_id, trend_score, mentions, comments, likes, subscribers, related)
			VALUES ($1, $2, $3, 1, 2, 3, 4, $4)`, id_for(id), id_for(cluster_id), score, map[int]int{10: 5, 20: 2, 30: 2, 50: 2}[cluster_id])
		require.NoError(t, err)
		vector := "[0,0,1]"
		switch id {
		case 11:
			vector = "[1,0,0]"
		case 20, 21, 31, 32:
			vector = "[0.8,0.6,0]"
		case 14:
			vector = "[0,1,0]"
		}
		_, err = conn.Exec(ctx, "UPDATE beans SET embedding=$1::vector WHERE id=$2", vector, id_for(id))
		require.NoError(t, err)
	}
	insert(10, 10, 300, 100, "ja")
	for _, member := range []struct{ id, minute, score int }{{11, 10, 10}, {12, 20, 30}, {13, 30, 20}, {14, 40, 40}} {
		insert(member.id, 10, member.minute, member.score, "en")
	}
	insert(20, 20, 300, 10, "en")
	insert(21, 20, 30, 20, "en")
	// The matching member is older than the initial frontier, and the root is absent.
	insert(31, 30, 290, 10, "ja")
	insert(32, 30, 10, 20, "en")
	// A below-threshold related value stays ineligible despite stale metadata or an unrelated edge.
	insert(40, 40, 320, 100, "en")
	_, err = conn.Exec(ctx, `INSERT INTO trend_aggregates(id, cluster_id) VALUES ($1, $2);
	`, id_for(41), id_for(40))
	require.NoError(t, err)
	_, err = conn.Exec(ctx, `INSERT INTO related_beans VALUES ($1, $2)`, id_for(40), id_for(20))
	require.NoError(t, err)
	insert(50, 50, 5, 10, "ja")
	insert(51, 50, 310, 20, "en")
	// More than the initial member prefix: sparse requests must use the exact fallback.
	for n := 1000; n < 2200; n++ {
		insert(n, n, n, 1, "ja")
	}
	conn_url, err := url.Parse(conn_string)
	require.NoError(t, err)
	params := conn_url.Query()
	params.Set("search_path", schema+",public")
	conn_url.RawQuery = params.Encode()
	sack := db.NewPGSack(ctx, conn_url.String())
	t.Cleanup(sack.Close)
	filters := db.ClusterFilters{BeanFilters: db.BeanFilters{Languages: []string{"en"}}, MinBeanCount: 2}

	t.Run("page_then_shared_enrichment", func(t *testing.T) {
		first, err := sack.QueryClusters(ctx, filters, db.PageRequest{Limit: 2})
		require.NoError(t, err)
		require.Len(t, first.Items, 2)
		require.Equal(t, id_for(50), first.Items[0].ID)
		require.Equal(t, id_for(20), first.Items[1].ID)
		require.NotNil(t, first.NextCursor)
		require.Equal(t, id_for(20), first.NextCursor.ID)
		require.True(t, created.Add(300*time.Minute).Equal(first.NextCursor.Created))
		second, err := sack.QueryClusters(ctx, filters, db.PageRequest{Limit: 2, Cursor: first.NextCursor})
		require.NoError(t, err)
		require.Len(t, second.Items, 2)
		require.Nil(t, second.NextCursor)
		require.Equal(t, id_for(10), second.Items[0].ID)
		require.Equal(t, id_for(30), second.Items[1].ID)
		cluster := second.Items[0]
		require.Equal(t, 5, cluster.BeansCount) // Global, including the nonmatching newest member.
		require.Equal(t, 2, cluster.SourcesCount)
		require.Equal(t, int64(15), cluster.Likes.Int64)
		require.Equal(t, "article 14", cluster.Title.String)
		require.Equal(t, []string{"article 14"}, cluster.Categories)
		require.True(t, created.Add(300*time.Minute).Equal(cluster.LastCreated.Time))
		require.True(t, created.Add(10*time.Minute).Equal(cluster.FirstCreated.Time))
		require.Len(t, cluster.TopBeans, 3)
		for i, id := range []int{14, 13, 12} {
			require.Equal(t, id_for(id), cluster.TopBeans[i].ID)
			require.Equal(t, id_for(10), cluster.TopBeans[i].ClusterID)
			require.NotEmpty(t, cluster.TopBeans[i].URL)
		}
		direct, err := sack.GetCluster(ctx, id_for(10), filters.BeanFilters)
		require.NoError(t, err)
		require.Equal(t, cluster, direct)
		// Enrichment stays scalar even when a caller carries an embedding.
		direct_filters := filters.BeanFilters
		direct_filters.Embedding = []float32{1, 0, 0}
		direct, err = sack.GetCluster(ctx, id_for(10), direct_filters)
		require.NoError(t, err)
		require.Equal(t, cluster, direct)
	})
	t.Run("unbounded_and_created_filter", func(t *testing.T) {
		page, err := sack.QueryClusters(ctx, db.ClusterFilters{MinBeanCount: 2}, db.PageRequest{Limit: 20})
		require.NoError(t, err)
		require.Len(t, page.Items, 4)
		require.Equal(t, "article 10", page.Items[2].Title.String)
		filtered := filters
		filtered.CreatedFrom = created.Add(300 * time.Minute)
		page, err = sack.QueryClusters(ctx, filtered, db.PageRequest{Limit: 20})
		require.NoError(t, err)
		require.Len(t, page.Items, 2)
		require.Equal(t, id_for(50), page.Items[0].ID)
		require.Equal(t, id_for(20), page.Items[1].ID)
		require.Equal(t, 2, page.Items[0].BeansCount)
		require.Len(t, page.Items[0].TopBeans, 1)
	})
	t.Run("higher_minimum_and_id_filter", func(t *testing.T) {
		filtered := filters
		filtered.MinBeanCount = 5
		filtered.IDs = []uuid.UUID{id_for(12)}
		page, err := sack.QueryClusters(ctx, filtered, db.PageRequest{Limit: 20})
		require.NoError(t, err)
		require.Len(t, page.Items, 1)
		require.Equal(t, id_for(10), page.Items[0].ID)
		require.Equal(t, "article 12", page.Items[0].Title.String)
		require.Len(t, page.Items[0].TopBeans, 1)
		require.Equal(t, 5, page.Items[0].BeansCount)
	})
	t.Run("empty_and_nonmatching_detail", func(t *testing.T) {
		filtered := filters
		filtered.Languages = []string{"missing"}
		page, err := sack.QueryClusters(ctx, filtered, db.PageRequest{Limit: 20})
		require.NoError(t, err)
		require.Empty(t, page.Items)
		require.Nil(t, page.NextCursor)
		_, err = sack.GetCluster(ctx, id_for(10), filtered.BeanFilters)
		require.ErrorIs(t, err, db.NonExistentIDError)
	})

	t.Run("vector_and_router_first_and_cursor", func(t *testing.T) {
		gin.SetMode(gin.TestMode)
		engine := router.NewRouter(sack, clusterFixtureEmbedder{}, nil, nil)
		request := func(raw string) router.StoryCollectionResponse {
			t.Helper()
			recorder := httptest.NewRecorder()
			started := time.Now()
			engine.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, raw, nil))
			t.Logf("router %s: %s", raw, time.Since(started))
			require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
			var out router.StoryCollectionResponse
			require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &out))
			return out
		}
		for _, test := range []struct {
			name, query   string
			first, second []int
		}{
			{"scalar", "/stories?language=en&limit=2", []int{50, 20}, []int{10, 30}},
			{"vector", "/stories?language=en&q=fixture&limit=2", []int{10, 20}, []int{30, 50}},
		} {
			t.Run(test.name, func(t *testing.T) {
				first := request(test.query)
				require.Len(t, first.Data, 2)
				require.NotNil(t, first.Pagination.NextCursor)
				for i, id := range test.first {
					require.Equal(t, id_for(id), first.Data[i].ID)
				}
				if test.name == "vector" {
					require.Equal(t, "article 14", first.Data[0].Title)
					require.Equal(t, id_for(14), first.Data[0].TopArticles[0].ID)
				}
				second := request(test.query + "&cursor=" + url.QueryEscape(*first.Pagination.NextCursor))
				require.Len(t, second.Data, 2)
				require.Nil(t, second.Pagination.NextCursor)
				for i, id := range test.second {
					require.Equal(t, id_for(id), second.Data[i].ID)
				}
				for _, a := range first.Data {
					for _, b := range second.Data {
						require.NotEqual(t, a.ID, b.ID)
					}
				}
			})
		}
		threshold := request("/stories?language=en&q=fixture&limit=2&score_threshold=0.95")
		require.Len(t, threshold.Data, 1)
		require.Equal(t, id_for(10), threshold.Data[0].ID)
		require.Nil(t, threshold.Pagination.NextCursor)
	})
	t.Run("related_column_controls_eligibility", func(t *testing.T) {
		_, err := conn.Exec(ctx, "UPDATE trend_aggregates SET related=7 WHERE id=$1", id_for(40))
		require.NoError(t, err)
		defer func() {
			_, err := conn.Exec(ctx, "UPDATE trend_aggregates SET related=0 WHERE id=$1", id_for(40))
			require.NoError(t, err)
		}()
		page, err := sack.QueryClusters(ctx, db.ClusterFilters{MinBeanCount: 7}, db.PageRequest{Limit: 2})
		require.NoError(t, err)
		require.Len(t, page.Items, 1)
		require.Equal(t, id_for(40), page.Items[0].ID)
		require.Equal(t, 1, page.Items[0].BeansCount)
	})
	t.Run("complete_timestamp_ties", func(t *testing.T) {
		for n := 3000; n < 4140; n++ {
			insert(n, n, 4000, 1, "en")
			_, err = conn.Exec(ctx, "UPDATE trend_aggregates SET related=1 WHERE id=$1", id_for(n))
			require.NoError(t, err)
		}
		page, err := sack.QueryClusters(ctx, db.ClusterFilters{MinBeanCount: 1}, db.PageRequest{Limit: 2})
		require.NoError(t, err)
		require.Len(t, page.Items, 2)
		require.Equal(t, id_for(4139), page.Items[0].ID)
		require.Equal(t, id_for(4138), page.Items[1].ID)
	})
}

// The deterministic vector keeps router tests independent of an external embedder.
type clusterFixtureEmbedder struct{}

func (clusterFixtureEmbedder) EmbedQuery(context.Context, string) []float32 {
	return []float32{1, 0, 0}
}
func (clusterFixtureEmbedder) EmbedDocuments(_ context.Context, docs []string) [][]float32 {
	out := make([][]float32, len(docs))
	for i := range out {
		out[i] = []float32{1, 0, 0}
	}
	return out
}
func (clusterFixtureEmbedder) Close() error { return nil }
