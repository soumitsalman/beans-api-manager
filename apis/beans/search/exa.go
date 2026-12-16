package search

import (
	"context"
	"fmt"
	"strings"
	"time"

	"resty.dev/v3"

	"github.com/rs/zerolog/log"
	datautils "github.com/soumitsalman/data-utils"
)

const EXA_BASE_URL = "https://api.exa.ai"

type ExaClient struct {
	client *resty.Client
}

type exaContents struct {
	Highlights bool `json:"highlights"` // fixed to true
	Text       bool `json:"text"`       // fixed to true
}

type exaUserLocation struct {
	Country string `json:"country"`
}

type exaSearchRequest struct {
	Query              string           `json:"query"`
	Type               string           `json:"type"`     // fixed to "lite"
	Contents           exaContents      `json:"contents"` // fixed to highlights and text
	Category           string           `json:"category,omitempty"`
	StartPublishedDate time.Time        `json:"startPublishedDate,omitzero"`
	EndPublishedDate   time.Time        `json:"endPublishedDate,omitzero"`
	IncludeDomains     []string         `json:"includeDomains,omitempty"`
	ExcludeDomains     []string         `json:"excludeDomains,omitempty"`
	UserLocation       *exaUserLocation `json:"userLocation,omitempty"`
	NumResults         int              `json:"numResults,omitzero"`
}

type ExaResult struct {
	ID            string   `json:"id,omitempty"`
	URL           string   `json:"url,omitempty"`
	Title         string   `json:"title,omitempty"`
	PublishedDate string   `json:"publishedDate,omitempty"`
	Author        string   `json:"author,omitempty"`     // needs parsing comma-space
	Highlights    []string `json:"highlights,omitempty"` // needs string joining
	Text          string   `json:"text,omitempty"`
	Image         string   `json:"image,omitempty"`
	Favicon       string   `json:"favicon,omitempty"`
}
type exaSearchResponse struct {
	RequestID   string      `json:"requestId"`
	Results     []ExaResult `json:"results"`
	SearchTime  float64     `json:"searchTime"`
	CostDollars struct {
		Total  float64 `json:"total"`
		Search struct {
			Neural float64 `json:"neural"`
		} `json:"search"`
	} `json:"costDollars"`
}

func NewExaClient(api_key string) *ExaClient {
	if api_key == "" {
		log.Error().Msg("exa api key is not set")
		return nil
	}
	return &ExaClient{
		client: resty.New().
			SetTimeout(SEARCH_TIMEOUT).
			SetRetryCount(RETRY_COUNT).
			SetRetryWaitTime(RETRY_DELAY).
			SetHeader("User-Agent", USER_AGENT).
			SetBaseURL(EXA_BASE_URL).
			SetHeader("Authorization", "Bearer "+api_key),
	}
}

func (c *ExaClient) Name() string {
	return EXA_BASE_URL
}

func (c *ExaClient) Search(ctx context.Context, params SearchParams) ([]SearchResult, error) {
	search_params := exaSearchRequest{
		Query:          params.Query,
		Type:           "lite",
		Contents:       exaContents{Highlights: true, Text: true},
		Category:       params.ContentType,
		IncludeDomains: params.IncludeDomains,
		ExcludeDomains: params.ExcludeDomains,
		NumResults:     params.Limit,
	}
	// company and people reject published-date filters. people also rejects excludeDomains.
	if search_params.Category != "company" && search_params.Category != "people" {
		search_params.StartPublishedDate = params.From
		search_params.EndPublishedDate = params.To
	}
	if search_params.Category == "people" {
		search_params.ExcludeDomains = nil
	}
	if country := isoCountryCode(params.Regions); country != "" {
		search_params.UserLocation = &exaUserLocation{Country: country}
	}

	var body exaSearchResponse
	resp, err := c.client.R().
		SetContext(ctx).
		SetBody(search_params).
		SetResult(&body).
		Post("/search")
	if err != nil {
		return nil, err
	}
	if resp.IsStatusFailure() {
		return nil, fmt.Errorf("exa search: HTTP %d: %s", resp.StatusCode(), resp.String())
	}
	return datautils.Transform(body.Results, (*ExaResult).ToSearchResult), nil
}

func (exa_result *ExaResult) ToSearchResult() SearchResult {
	search_result := SearchResult{
		URL:     exa_result.URL,
		Created: parseDateTime(exa_result.PublishedDate),
		Title:   exa_result.Title,
		Summary: strings.Join(exa_result.Highlights, "\n"),
		Content: exa_result.Text,
		Image:   exa_result.Image,
		Author:  firstString(exa_result.Author),
		Favicon: exa_result.Favicon,
	}
	return search_result
}

// isoCountryCode returns a region only when it is one ISO 3166-1 alpha-2 code.
// Exa userLocation.country rejects names such as "United States".
func isoCountryCode(regions []string) string {
	if len(regions) != 1 {
		return ""
	}
	country := strings.ToUpper(strings.TrimSpace(regions[0]))
	if len(country) != 2 || country[0] < 'A' || country[0] > 'Z' || country[1] < 'A' || country[1] > 'Z' {
		return ""
	}
	return country
}

// Close releases the provider HTTP client.
func (client *ExaClient) Close() error { return client.client.Close() }
