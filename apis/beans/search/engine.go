package search

import (
	"context"
	"errors"
	"slices"
	"sync"

	"github.com/rs/zerolog/log"
	datautils "github.com/soumitsalman/data-utils"
)

// SearchEngine is an external search API. Configure collections before serving.
// Close must run once, after all HTTP handlers have drained.
type SearchEngine struct {
	Clients    []SearchClient
	Journals   []SearchJournal
	journal_wg sync.WaitGroup
}

func NewSearchEngine(settings map[string]string) *SearchEngine {
	engine := &SearchEngine{}
	if key := settings["EXA_API_KEY"]; key != "" {
		if client := NewExaClient(key); client != nil {
			engine.Clients = append(engine.Clients, client)
		}
	}
	if key := settings["JINA_API_KEY"]; key != "" {
		if client := NewJinaClient(key); client != nil {
			engine.Clients = append(engine.Clients, client)
		}
	}
	if key := settings["TAVILY_API_KEY"]; key != "" {
		if client := NewTavilyClient(key); client != nil {
			engine.Clients = append(engine.Clients, client)
		}
	}
	if key := settings["INDEXING_JOURNAL_CONNECTION_STRING"]; key != "" {
		if writer := NewProcessingJournal(key); writer != nil {
			engine.Journals = append(engine.Journals, writer)
		} else {
			log.Warn().Msg("Processing journal initialization failed")
		}
	}
	if directory := settings["ANALYTICS_JOURNAL_LOCAL_DIR"]; directory != "" {
		if writer := NewAnalyticsJournal(AnalyticsConfig{LocalDir: directory}); writer != nil {
			engine.Journals = append(engine.Journals, writer)
		}
	}
	return engine
}

func (engine *SearchEngine) Search(ctx context.Context, params SearchParams) ([]SearchResult, error) {
	seen := make(map[string]SearchResult)
	for _, client := range engine.Clients {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		results, err := client.Search(ctx, params)
		if err != nil {
			log.Warn().Err(err).Str("provider", client.Name()).Msg("Search provider failed")
			continue
		}
		// journal the provider response, not the merged list
		engine.journalResults(ctx, params, results, client.Name())
		for _, item := range results {
			if _, ok := seen[item.URL]; ok {
				continue
			}
			seen[item.URL] = item
		}
		if len(seen) >= params.Limit {
			break

		}
	}
	_, values := datautils.MapToArray(seen)
	return datautils.SafeSlice(values, 0, params.Limit), nil
}

func (engine *SearchEngine) journalResults(ctx context.Context, params SearchParams, results []SearchResult, provider string) {
	if len(engine.Journals) == 0 {
		return
	}
	// snapshot of mutable fields
	params.IncludeDomains = slices.Clone(params.IncludeDomains)
	params.ExcludeDomains = slices.Clone(params.ExcludeDomains)
	params.Regions = slices.Clone(params.Regions)
	results = slices.Clone(results)
	for index := range results {
		results[index].Tags = slices.Clone(results[index].Tags)
	}

	engine.journal_wg.Go(func() {
		jrn_ctx, jrn_cancel := context.WithTimeout(context.WithoutCancel(ctx), JOURNAL_TIMEOUT)
		defer jrn_cancel()

		for _, writer := range engine.Journals {
			if err := writer.JournalResults(jrn_ctx, &params, results, provider); err != nil {
				log.Warn().Err(err).Str("provider", provider).Msg("Search journal write failed")
			}
		}
	})

}

// Close drains journal writes after HTTP shutdown, then closes owned resources.
// Search and Close must not run concurrently; the owner calls Close once.
func (engine *SearchEngine) Close() error {
	engine.journal_wg.Wait()
	var close_err error
	for _, writer := range engine.Journals {
		close_err = errors.Join(close_err, writer.Close(context.Background()))
	}
	return close_err
}
