package gobeansack_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRouterContentTypeFilters(t *testing.T) {
	server := newTestHTTPServer(t)
	paths := []string{
		"/articles/latest", "/articles/trending", "/stories",
		"/articles/" + fixtureArticleIDs[0].String() + "/similar",
		"/stories/" + fixtureArticleIDs[0].String() + "/articles",
	}
	supported := []string{
		"news", "blog", "offering", "procurement", "financial_report",
		"sec_filing", "announcement", "legal_case", "legislation_and_regulation",
		"government_report", "research", "documentation", "repository", "job",
		"podcast", "event_information",
	}
	rejected := []string{
		"audio", "site", "image", "video", "post", "game", "games", "horoscope",
		"press_release", "lawsuit", "research_paper", "technical_documentation",
		"news,blog", "unknown",
	}
	for _, path := range paths {
		for _, content_type := range supported {
			t.Run(path+"/"+content_type, func(t *testing.T) {
				status, body := routerGET(t, server.URL, path, url.Values{"content_type": {content_type}, "limit": {"5"}})
				require.Equal(t, http.StatusOK, status, string(body))
				if path == "/stories" {
					return
				}
				var response struct {
					Data []struct {
						ContentType string `json:"content_type"`
					} `json:"data"`
				}
				require.NoError(t, json.Unmarshal(body, &response))
				for _, item := range response.Data {
					require.Equal(t, content_type, item.ContentType)
				}
			})
		}
		for _, content_type := range rejected {
			t.Run(path+"/reject_"+content_type, func(t *testing.T) {
				status, body := routerGET(t, server.URL, path, url.Values{"content_type": {content_type}})
				require.Equal(t, http.StatusBadRequest, status, string(body))
			})
		}
	}
}
