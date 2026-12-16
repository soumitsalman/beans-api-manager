package search

import (
	"context"
	"time"
)

type SearchClient interface {
	Name() string
	Search(ctx context.Context, params SearchParams) ([]SearchResult, error)
}

type SearchParams struct {
	Query          string
	ContentType    string
	From           time.Time
	To             time.Time
	IncludeDomains []string
	ExcludeDomains []string
	Language       string
	Regions        []string
	// Entities       []string
	// IncludeKeywords []string
	Limit int
}

type SearchResult struct {
	URL      string    `json:"url"`
	Created  time.Time `json:"published_at,omitzero"`
	Title    string    `json:"title"`
	Summary  string    `json:"summary"`
	// Content is available source text, included only when full_content=true and text is available.
	Content  string    `json:"content,omitempty"`
	Author   string    `json:"author,omitempty"`
	Image    string    `json:"image,omitempty"`
	Tags     []string  `json:"tags,omitempty"`
	Language string    `json:"language,omitempty"`
	Kind     string    `json:"kind,omitempty"`
	SiteName string    `json:"site_name,omitempty"`
	Favicon  string    `json:"favicon,omitempty"`
}

type SearchJournal interface {
	JournalResults(ctx context.Context, params *SearchParams, results []SearchResult, provider string) error
	Close(ctx context.Context) error
}
