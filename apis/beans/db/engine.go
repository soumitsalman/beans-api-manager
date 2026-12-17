package db

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/pgvector/pgvector-go"
	utils "github.com/soumitsalman/cafecito-api-platform/apis/shared"
	datautils "github.com/soumitsalman/data-utils"
)

// beans table columns
const (
	_BEAN_COLUMNS_SUMMARY      = "summary"
	_BEAN_COLUMNS_CONTENT      = "content" // "CASE WHEN restricted_content THEN NULL ELSE content END AS content" <-- use this
	_BEAN_COLUMNS_TREND        = "likes, comments, mentions, subscribers, related, trend_score"
	BEAN_COLUMNS_PREVIEW       = "id, url, created, title, source_id, base_url, domain_name, site_name, favicon, cluster_id"
	BEAN_COLUMNS_WITH_HEADLINE = "id, url, kind, created, author, image_url, language, categories, sentiments, entities, regions, ideology, title, source_id, base_url, domain_name, site_name, cluster_id"
	BEAN_COLUMNS_WITH_SUMMARY  = BEAN_COLUMNS_WITH_HEADLINE + ", " + _BEAN_COLUMNS_SUMMARY
	BEAN_COLUMNS_WITH_TREND    = BEAN_COLUMNS_WITH_SUMMARY + ", " + _BEAN_COLUMNS_TREND
	BEAN_COLUMNS_ALL           = BEAN_COLUMNS_WITH_TREND + ", " + _BEAN_COLUMNS_CONTENT
)

// source table columns
const (
	SOURCE_COLUMNS_BASE = "id, base_url, domain_name, site_name"
	SOURCE_COLUMNS_ALL  = SOURCE_COLUMNS_BASE + ", description, favicon, rss_feed"
)

// sort expressions
const (
	_SORT_RECENT   = "ORDER BY created DESC, id DESC"
	_SORT_TRENDING = "ORDER BY trend_score DESC, id DESC"
	_SORT_RELEVANT = "ORDER BY distance ASC, id ASC"
)

const (
	_LATEST_BEANS   = "latest_beans_view"
	_TRENDING_BEANS = "trending_beans_view"
)

// error constants
var (
	NonExistentIDError = errors.New("Item with this ID does not exist")
	DBError            = errors.New("Database or query error")
)

type PGSack struct {
	db *pgxpool.Pool
}

func NewPGSack(ctx context.Context, connString string) *PGSack {
	db, err := utils.NewConnection(ctx, connString)
	utils.NoError(err)
	return &PGSack{db: db}
}

func (p *PGSack) Close() {
	if p != nil && p.db != nil {
		p.db.Close()
	}
}

func buildSelect(columns string, full_content bool) string {
	if columns == "" {
		columns = BEAN_COLUMNS_ALL
	}
	if !strings.Contains(columns, "content") && full_content {
		columns += ", " + _BEAN_COLUMNS_CONTENT
	}
	return columns
}

// buildScalarWhere constructs the shared WHERE clause predicates for article queries.
// All filters reference columns on the beans table (or views that inherit beans.*).
func buildScalarWhere(filters *BeanFilters) ([]string, pgx.NamedArgs) {
	where := []string{}
	params := pgx.NamedArgs{}

	if len(filters.IDs) > 0 {
		where = append(where, "id = ANY(@ids)")
		params["ids"] = filters.IDs
	}
	if len(filters.ExcludeIDs) > 0 {
		where = append(where, "id != ALL(@exclude_ids)")
		params["exclude_ids"] = filters.ExcludeIDs
	}
	if len(filters.URLs) > 0 {
		where = append(where, "url = ANY(@urls)")
		params["urls"] = filters.URLs
	}
	if len(filters.Sources) > 0 {
		where = append(where, "source_id = ANY(@source_ids)")
		params["source_ids"] = filters.Sources
	}
	if len(filters.ExcludeSources) > 0 {
		where = append(where, "source_id != ALL(@exclude_source_ids)")
		params["exclude_source_ids"] = filters.ExcludeSources
	}
	if len(filters.Domains) > 0 {
		where = append(where, "domain_name = ANY(@domains)")
		params["domains"] = filters.Domains
	}
	if len(filters.ExcludeDomains) > 0 {
		where = append(where, "domain_name != ALL(@exclude_domains)")
		params["exclude_domains"] = filters.ExcludeDomains
	}
	if filters.Kind != "" {
		where = append(where, "kind = @kind")
		params["kind"] = filters.Kind
	}
	if !filters.CreatedFrom.IsZero() {
		where = append(where, "created >= @created_from")
		params["created_from"] = filters.CreatedFrom
	}
	if !filters.CreatedTo.IsZero() {
		where = append(where, "created <= @created_to")
		params["created_to"] = filters.CreatedTo
	}
	if !filters.ObservedFrom.IsZero() {
		where = append(where, "observed >= @observed_from")
		params["observed_from"] = filters.ObservedFrom
	}
	if !filters.ObservedTo.IsZero() {
		where = append(where, "observed <= @observed_to")
		params["observed_to"] = filters.ObservedTo
	}
	if len(filters.Tags) > 0 {
		where = append(where, "fts_vector @@ websearch_to_tsquery('simple', @tags_query)")
		params["tags_query"] = strings.Join(filters.Tags, " OR ")
	}
	if len(filters.Authors) > 0 {
		for i, author := range filters.Authors {
			param_key := fmt.Sprintf("author_%d", i)
			where = append(where, "author ILIKE '%' || @"+param_key+" || '%'")
			params[param_key] = strings.TrimSpace(author)
		}
	}
	if len(filters.Categories) > 0 {
		where = append(where, "categories && @categories")
		params["categories"] = filters.Categories
	}
	if len(filters.ExcludeCategories) > 0 {
		where = append(where, "NOT (categories && @exclude_categories)")
		params["exclude_categories"] = filters.ExcludeCategories
	}
	if len(filters.Regions) > 0 {
		where = append(where, "regions && @regions")
		params["regions"] = filters.Regions
	}
	if len(filters.Entities) > 0 {
		where = append(where, "entities && @entities")
		params["entities"] = filters.Entities
	}
	if len(filters.Sentiments) > 0 {
		where = append(where, "sentiments && @sentiments")
		params["sentiments"] = filters.Sentiments
	}
	if len(filters.Languages) > 0 {
		where = append(where, "language = ANY(@languages)")
		params["languages"] = filters.Languages
	}
	if filters.ClusterID != uuid.Nil {
		where = append(where, "cluster_id = @cluster_id")
		params["cluster_id"] = filters.ClusterID
	}
	if len(filters.Extra) > 0 {
		where = append(where, filters.Extra...)
	}
	return where, params
}

// NOTE: temporarily disabled
// // buildScalarOrderQuery constructs the query for latest and trending beans
// // table: latest_beans_view or trending_beans_view or aggregated_beans_view.
// // sort: Present in page.Cursor.Sort. page must have a cursor and a valid sort value or else the query will fail
// // if filters.Embedding is present, then filter.Distance must be present. Default/not-assigned value = 0.0, returns exact match
// func buildScalarOrderQuery(table string, filters *BeanFilters, page *PageRequest, order string, select_columns string) (string, pgx.NamedArgs) {
// 	where, params := buildScalarWhere(filters)
// 	if len(filters.Embedding) > 0 {
// 		where = append(where, "embedding <=> @embedding <= @distance")
// 		params["embedding"] = pgvector.NewVector(filters.Embedding)
// 		params["distance"] = filters.Distance
// 	}

// 	order_by := ""
// 	switch order {
// 	case SORT_TRENDING:
// 		order_by = "trend_score DESC, id DESC"
// 		if page.Cursor != nil && page.Cursor.ID != uuid.Nil {
// 			where = append(where, "(trend_score, id) < (@cursor_value, @cursor_id)")
// 			params["cursor_value"] = page.Cursor.TrendScore
// 			params["cursor_id"] = page.Cursor.ID
// 		}
// 	case SORT_RECENT:
// 		order_by = "created DESC, id DESC"
// 		if page.Cursor != nil && page.Cursor.ID != uuid.Nil {
// 			where = append(where, "(created, id) < (@cursor_value, @cursor_id)")
// 			params["cursor_value"] = page.Cursor.Created
// 			params["cursor_id"] = page.Cursor.ID
// 		}
// 	default:
// 		return "", pgx.NamedArgs{}
// 	}

// 	where_expr := ""
// 	if len(where) > 0 {
// 		where_expr = "WHERE " + strings.Join(where, " AND ")
// 	}
// 	limit_expr := ""
// 	if page.Limit > 0 {
// 		params["limit"] = page.Limit + 1
// 		limit_expr = "LIMIT @limit"
// 	}

// 	query := fmt.Sprintf(`
// 		SELECT %s -- columns
// 		FROM %s -- latest_beans_view or trending_beans_view or aggregated_beans_view
// 		%s -- WHERE
// 		ORDER BY %s -- order by created DESC, id DESC or trend_score DESC, id DESC
// 		%s`,
// 		buildSelect(select_columns, filters.FullContent),
// 		table,
// 		where_expr,
// 		order_by,
// 		limit_expr,
// 	)
// 	return query, params
// }

// NOTE: temporarily disabled
// // buildKNNSearchQuery constructs the vector (semantic) search query for both latest and trending beans
// // table: latest_beans_view or trending_beans_view or aggregated_beans_view with cosine distance CTE.
// // filters.Embedding, filters.Limit must be present. filters.Distance will be considered only if > 0.0
// func buildKNNSearchQuery(table string, filters *BeanFilters, page *PageRequest, columns string) (string, pgx.NamedArgs) {
// 	where, params := buildScalarWhere(filters)
// 	if page.Cursor != nil && !page.Cursor.IsZero() {
// 		where = append(where, "(embedding <=> @embedding, id) > (@cursor_distance, @cursor_id)")
// 		params["cursor_distance"] = page.Cursor.Distance
// 		params["cursor_id"] = page.Cursor.ID
// 	}
// 	inner_where_expr := ""
// 	if len(where) > 0 {
// 		inner_where_expr = "WHERE " + strings.Join(where, " AND ")
// 	}
// 	outer_where_expr := ""
// 	if filters.Distance > 0 {
// 		outer_where_expr = "WHERE distance <= @distance"
// 		params["distance"] = filters.Distance
// 	}
// 	params["embedding"] = pgvector.NewVector(filters.Embedding)
// 	params["candidate_limit"] = searchCandidateLimit(page.Limit)
// 	params["limit"] = page.Limit + 1

// 	query := fmt.Sprintf(`
// 		WITH nearest_results AS MATERIALIZED (
// 			SELECT *, embedding <=> @embedding AS distance
// 			FROM %s	-- latest_beans_view or trending_beans_view or aggregated_beans_view
// 			%s -- WHERE inner
// 			ORDER BY distance ASC
// 			LIMIT @candidate_limit
// 		)
// 		SELECT %s, distance FROM nearest_results
// 		%s
// 		ORDER BY distance ASC, id ASC
// 		LIMIT @limit`,
// 		table,
// 		inner_where_expr,
// 		buildSelect(columns, filters.FullContent),
// 		outer_where_expr,
// 	)
// 	return query, params
// }

// # LESSIONS LEARNED:
// For vector search, making precision query on distance based filtering is intolerably expensive.
// Instead, larger vector limit on ORDER BY is faster and reduces the precision gap
// It is important to put cursor check before vector search to already remove larger set to increase precision
//
// These two shapes return essentially the same rows (same ids, urls, and next cursors)
// for /articles/latest?languages=en&q=semiconductor+supply+pressure&from=2026-11-01
// across 3 cursor pages, at limit=5&score_threshold=.65 and limit=20&score_threshold=0.6.
//
//	-- filter first, then distance
//	WITH filtered AS (
//		SELECT id, embedding
//		FROM latest_beans_view
//		WHERE created >= @created_from AND language = ANY(@languages)
//	),
//	selected AS (
//		SELECT id, (embedding <=> @embedding) AS distance
//		FROM filtered
//		ORDER BY distance ASC
//		LIMIT @vector_limit
//	)
//	SELECT ... FROM latest_beans_view
//	WHERE id IN (SELECT id FROM selected WHERE distance <= @distance)
//	ORDER BY created DESC, id DESC
//	LIMIT @limit
//
//	-- filters and distance in one scan
//	WITH selected AS (
//		SELECT id, (embedding <=> @embedding) AS distance
//		FROM latest_beans_view
//		WHERE created >= @created_from AND language = ANY(@languages)
//		ORDER BY distance ASC
//		LIMIT @vector_limit
//	)
//	SELECT ... FROM latest_beans_view
//	WHERE id IN (SELECT id FROM selected WHERE distance <= @distance)
//	ORDER BY created DESC, id DESC
//	LIMIT @limit
func buildBeansQuery(table_expr string, filters *BeanFilters, page *PageRequest, order_expr string, columns string) (string, pgx.NamedArgs) {
	columns_expr, scalar_where_expr := buildSelect(columns, filters.FullContent), ""
	where, params := buildScalarWhere(filters)
	if page.Cursor != nil && page.Cursor.ID != uuid.Nil {
		switch order_expr {
		case _SORT_TRENDING:
			where = append(where, "(trend_score, id) < (@cursor_trend_score, @cursor_id)")
			params["cursor_trend_score"] = page.Cursor.TrendScore
			params["cursor_id"] = page.Cursor.ID
		case _SORT_RECENT:
			where = append(where, "(created, id) < (@cursor_created, @cursor_id)")
			params["cursor_created"] = page.Cursor.Created
			params["cursor_id"] = page.Cursor.ID
		}
	}
	if len(where) > 0 {
		scalar_where_expr = "WHERE " + strings.Join(where, " AND ")
	}
	params["limit"] = page.Limit + 1
	// default scalar query
	query := fmt.Sprintf(`
		SELECT %s
		FROM %s
		%s -- WHERE
		%s -- ORDER BY
		LIMIT @limit`,
		columns_expr,
		table_expr,
		scalar_where_expr,
		order_expr,
	)

	// update query if embedding is present
	// BUG: it will choose top N matches after scalar filters. This might leave out some recent matches if they are not in top N. larger_vector limit helps
	if len(filters.Embedding) > 0 {
		params["embedding"] = pgvector.NewVector(filters.Embedding)
		params["distance"] = filters.Distance
		params["vector_limit"] = articleVectorSearchLimit(page.Limit) // this needs be larger than limit to ensure we get enough candidates
		vector_where_expr := ""
		if filters.Distance > 0 {
			vector_where_expr = "WHERE distance <= @distance"
			params["distance"] = filters.Distance
		}
		query = fmt.Sprintf(`
			WITH selected AS (
				SELECT id, (embedding <=> @embedding) AS distance
				FROM %s -- table_expr: latest_beans_view or trending_beans_view
				%s -- scalar_where_expr: WHERE created >= @created_from AND entities && @entities
				ORDER BY distance ASC
				FETCH FIRST (@vector_limit) ROWS WITH TIES
			)
			SELECT %s -- columns_expr
			FROM %s -- table_expr
			WHERE id IN (
				SELECT id FROM selected
				%s -- vector_where_expr: WHERE distance <= @distance
			)
			%s -- order_expr
			LIMIT @limit`,
			table_expr,
			scalar_where_expr,
			columns_expr,
			table_expr,
			vector_where_expr,
			order_expr,
		)
	}
	return query, params
}

// QueryLatestBeans returns latest beans sorted by created descending.
// BUG: it will choose top N matches after scalar filters. This might leave out some recent matches if they are not in top N.
func (b *PGSack) QueryLatestBeans(ctx context.Context, filters BeanFilters, page PageRequest, columns string) (Page[Bean], error) {
	query, params := buildBeansQuery(_LATEST_BEANS, &filters, &page, _SORT_RECENT, columns)
	rows, err := utils.FetchAll[Bean](ctx, b.db, query, params)
	if err != nil {
		return Page[Bean]{}, DBError
	}
	return finalizePage(rows, page.Limit, func(bean Bean) *Cursor {
		return &Cursor{Version: _CURSOR_VERSION, ID: bean.ID, Created: bean.Created}
	}), nil
}

// TrendingArticles returns articles ranked by trend_score descending.
// Forces sort by trend_score descending
func (b *PGSack) QueryTrendingBeans(ctx context.Context, filters BeanFilters, page PageRequest, columns string) (Page[Bean], error) {
	query, params := buildBeansQuery(_TRENDING_BEANS, &filters, &page, _SORT_TRENDING, columns)
	rows, err := utils.FetchAll[Bean](ctx, b.db, query, params)
	if err != nil {
		return Page[Bean]{}, DBError
	}
	return finalizePage(rows, page.Limit, func(bean Bean) *Cursor {
		return &Cursor{Version: _CURSOR_VERSION, ID: bean.ID, TrendScore: bean.TrendScore.Float64}
	}), nil
}

// QueryBeans returns beans matching filters, ordered by created descending.
// Dispatches to vector (cosine distance CTE) or scalar query based on whether an embedding is present in the filters.
// Forces sort by created descending if no embedding is present.
// Forces sort by relevance if an embedding is present and filters.Distance > 0.0.
func (b *PGSack) QueryBeans(ctx context.Context, filters BeanFilters, page PageRequest, columns string) (Page[Bean], error) {
	// NOTE: temporarily replacing with latest beans query
	return b.QueryLatestBeans(ctx, filters, page, columns)
	// query, params := "", pgx.NamedArgs{}
	// if len(filters.Embedding) > 0 {
	// 	query, params = buildKNNSearchQuery("latest_beans_view", &filters, &page, columns)
	// } else {
	// 	query, params = buildScalarOrderQuery("latest_beans_view", &filters, &page, SORT_RECENT, columns)
	// }

	// rows, err := utils.FetchAll[Bean](ctx, b.db, query, params)
	// if err != nil {
	// 	return Page[Bean]{}, DBError
	// }
	// return finalizePage(rows, page.Limit, func(bean Bean) *Cursor {
	// 	if len(filters.Embedding) > 0 {
	// 		return &Cursor{Version: _CURSOR_VERSION, ID: bean.ID, Distance: bean.Distance.Float64}
	// 	} else {
	// 		return &Cursor{Version: _CURSOR_VERSION, ID: bean.ID, Created: bean.Created}
	// 	}
	// }), nil
}

func (b *PGSack) beanExists(ctx context.Context, id uuid.UUID) (bool, error) {
	return utils.FetchOneScalar[bool](ctx, b.db,
		"SELECT EXISTS (SELECT 1 FROM beans WHERE id = @id LIMIT 1)",
		pgx.NamedArgs{"id": id},
	)
}

// QuerySimilarBeans returns known related publisher coverage for one Article UUID.
// related_beans edges are treated as undirected. Missing IDs return ErrNonExistentID.
func (b *PGSack) QuerySimilarBeans(ctx context.Context, id uuid.UUID, filters BeanFilters, page PageRequest, columns string) (Page[Bean], error) {
	where, params := buildScalarWhere(&filters)
	if page.Cursor != nil && !page.Cursor.Created.IsZero() && page.Cursor.ID != uuid.Nil {
		where = append(where, "(created, id) < (@cursor_created, @cursor_id)")
		params["cursor_created"] = page.Cursor.Created
		params["cursor_id"] = page.Cursor.ID
	}
	params["id"] = id
	params["limit"] = page.Limit + 1

	where_expr := ""
	if len(where) > 0 {
		where_expr = " AND " + strings.Join(where, " AND ")
	}
	query := fmt.Sprintf(`
		WITH target_ids AS (
			SELECT related_bean_id AS target_id FROM related_beans WHERE bean_id = @id
			UNION
			SELECT bean_id AS target_id FROM related_beans WHERE related_bean_id = @id
		)
		SELECT %s
		FROM target_ids
		INNER JOIN trending_beans_view ON id = target_id
		WHERE id <> @id
			AND EXISTS (SELECT 1 FROM beans WHERE id = @id)
			%s -- additional where
		ORDER BY created DESC, id DESC
		LIMIT @limit`,
		buildSelect(columns, filters.FullContent),
		where_expr,
	)
	rows, err := utils.FetchAll[Bean](ctx, b.db, query, params)
	if err != nil {
		return Page[Bean]{}, DBError
	}
	if len(rows) == 0 {
		exists, err := b.beanExists(ctx, id)
		if err != nil {
			return Page[Bean]{}, DBError
		}
		if !exists {
			return Page[Bean]{}, NonExistentIDError
		}
	}
	return finalizePage(rows, page.Limit, func(bean Bean) *Cursor {
		return &Cursor{Version: _CURSOR_VERSION, ID: bean.ID, Created: bean.Created}
	}), nil
}

// QueryMentions returns the latest observed social/forum posts linking an Article URL.
// Missing IDs return ErrNonExistentID. Empty membership is an empty page.
func (b *PGSack) QueryMentions(ctx context.Context, id uuid.UUID, filters MentionFilters, page PageRequest) (Page[Mention], error) {
	inner_where := []string{
		"ch.bean_id = @bean_id",
		"EXISTS (SELECT 1 FROM beans WHERE id = @bean_id)",
	}
	params := pgx.NamedArgs{
		"bean_id": id,
		"limit":   page.Limit + 1,
	}
	if len(filters.Platforms) > 0 {
		inner_where = append(inner_where, "LOWER(ch.platform) = ANY(@platforms)")
		params["platforms"] = filters.Platforms
	}
	if len(filters.Forums) > 0 {
		inner_where = append(inner_where, "LOWER(ch.forum) = ANY(@forums)")
		params["forums"] = filters.Forums
	}
	if !filters.ObservedFrom.IsZero() {
		inner_where = append(inner_where, "ch.collected >= @observed_from")
		params["observed_from"] = filters.ObservedFrom
	}
	if !filters.ObservedTo.IsZero() {
		inner_where = append(inner_where, "ch.collected <= @observed_to")
		params["observed_to"] = filters.ObservedTo
	}

	outer_where_expr := ""
	if page.Cursor != nil && !page.Cursor.Created.IsZero() && page.Cursor.TextKey != "" {
		outer_where_expr = "WHERE (collected, chatter_url) < (@cursor_collected, @cursor_url)"
		params["cursor_collected"] = page.Cursor.Created
		params["cursor_url"] = page.Cursor.TextKey
	}

	query := fmt.Sprintf(`
		WITH latest_chatters AS (
			SELECT DISTINCT ON (ch.chatter_url)
				ch.chatter_url, ch.platform, ch.forum, ch.collected,
				ch.likes, ch.comments, ch.subscribers
			FROM chatters ch
			WHERE %s
			ORDER BY ch.chatter_url, ch.collected DESC
		)
		SELECT 
			chatter_url, platform, forum, 
			collected as observed,
			likes, comments, subscribers
		FROM latest_chatters
		%s
		ORDER BY observed DESC, chatter_url DESC
		LIMIT @limit`,
		strings.Join(inner_where, " AND "),
		outer_where_expr,
	)
	rows, err := utils.FetchAll[Mention](ctx, b.db, query, params)
	if err != nil {
		return Page[Mention]{}, DBError
	}
	if len(rows) == 0 {
		exists, err := b.beanExists(ctx, id)
		if err != nil {
			return Page[Mention]{}, DBError
		}
		if !exists {
			return Page[Mention]{}, NonExistentIDError
		}
	}
	return finalizePage(rows, page.Limit, func(mention Mention) *Cursor {
		url := mention.URL
		observed_at := mention.Observed
		return &Cursor{Version: _CURSOR_VERSION, Created: observed_at, TextKey: url}
	}), nil
}

// GetBean retrieves one bean record by UUID. Returns (zero, ErrInvalidID) when not found.
func (b *PGSack) GetBean(ctx context.Context, id uuid.UUID, full_content bool) (Bean, error) {
	if id == uuid.Nil {
		return Bean{}, NonExistentIDError
	}
	columns := BEAN_COLUMNS_WITH_TREND
	if full_content {
		columns = BEAN_COLUMNS_ALL
	}
	query := fmt.Sprintf(`
		SELECT %s -- columns
		FROM latest_beans_view
		WHERE id = @id
		LIMIT 1`,
		columns,
	)
	bean, err := utils.FetchOne[Bean](ctx, b.db, query, pgx.NamedArgs{"id": id})
	if errors.Is(err, pgx.ErrNoRows) {
		return bean, NonExistentIDError
	}
	if err != nil {
		return bean, DBError
	}
	return bean, err
}

// QuerySources returns source records matching the optional query and domain filters.
func (b *PGSack) QuerySources(ctx context.Context, filters SourceFilters, page PageRequest, columns string) (Page[Source], error) {
	where := []string{}
	params := pgx.NamedArgs{
		"limit": page.Limit + 1,
	}
	if filters.Q != "" {
		where = append(where, "STARTS_WITH(LOWER(site_name), @q) OR STARTS_WITH(LOWER(base_url), @q)")
		params["q"] = filters.Q
	}
	if len(filters.IDs) > 0 {
		where = append(where, "id = ANY(@ids)")
		params["ids"] = filters.IDs
	}
	if len(filters.Domains) > 0 {
		where = append(where, "domain_name = ANY(@domains)")
		params["domains"] = filters.Domains
	}
	if page.Cursor != nil && page.Cursor.TextKey != "" {
		where = append(where, "base_url > @cursor_value")
		params["cursor_value"] = page.Cursor.TextKey
	}
	where_expr := ""
	if len(where) > 0 {
		where_expr = "WHERE " + strings.Join(where, " AND ")
	}
	if columns == "" {
		columns = SOURCE_COLUMNS_ALL
	}

	query := fmt.Sprintf(`
		SELECT %s
		FROM publishers
		%s
		ORDER BY base_url ASC
		LIMIT @limit`,
		columns,
		where_expr,
	)
	rows, err := utils.FetchAll[Source](ctx, b.db, query, params)
	if err != nil {
		return Page[Source]{}, DBError
	}
	return finalizePage(rows, page.Limit, func(source Source) *Cursor {
		return &Cursor{Version: _CURSOR_VERSION, TextKey: source.BaseURL}
	}), nil
}

// GetSource retrieves one source record by UUID. Returns (zero, ErrNonExistentID) when not found.
func (b *PGSack) GetSource(ctx context.Context, id uuid.UUID) (Source, error) {
	query := "SELECT " + SOURCE_COLUMNS_ALL + " FROM publishers WHERE id = @id LIMIT 1"
	source, err := utils.FetchOne[Source](ctx, b.db, query, pgx.NamedArgs{"id": id})
	if errors.Is(err, pgx.ErrNoRows) {
		return Source{}, NonExistentIDError
	}
	return source, err
}

// QueryTags returns distinct tag strings matching the optional query, scoped to a tag type column.
func (b *PGSack) QueryTags(ctx context.Context, q string, tag_type string, page PageRequest) (Page[string], error) {
	params := pgx.NamedArgs{
		"q":            q,
		"cursor_value": "",
		"limit":        page.Limit + 1,
	}
	if page.Cursor != nil && page.Cursor.TextKey != "" {
		params["cursor_value"] = page.Cursor.TextKey
	}
	query := fmt.Sprintf(`
		WITH tag_values AS MATERIALIZED (
			SELECT DISTINCT UNNEST(%s) AS value -- tag_type
			FROM beans
			WHERE %s IS NOT NULL
		)
		SELECT value FROM tag_values
		WHERE value > @cursor_value
			AND STARTS_WITH(value, @q)
		ORDER BY value ASC
		LIMIT @limit`,
		tag_type,
		tag_type,
	)
	rows, err := utils.FetchAllScalar[string](ctx, b.db, query, params)
	if err != nil {
		return Page[string]{}, DBError
	}
	return finalizePage(rows, page.Limit, func(item string) *Cursor {
		return &Cursor{
			Version: _CURSOR_VERSION,
			TextKey: item,
		}
	}), nil
}

func (b *PGSack) QueryClusters(ctx context.Context, filters ClusterFilters, page PageRequest) (Page[Cluster], error) {
	paged, err := b.QueryClusterPreviews(ctx, filters, page)
	if err != nil {
		return Page[Cluster]{}, err
	}
	hydrated, err := b.hydrateClusters(ctx, paged.Items, &filters.BeanFilters)
	if err != nil {
		return Page[Cluster]{}, DBError
	}
	paged.Items = hydrated
	return paged, nil
}

const _CLUSTER_QUERY_TEMPLATE = `
WITH
	candidate_beans AS MATERIALIZED (%s),
	candidate_clusters AS MATERIALIZED (%s),
	stats AS MATERIALIZED (
		SELECT
			cluster_id,
			MIN(created) AS first_created,
			MAX(created) AS last_created,
			COUNT(*) AS beans_count,
			COUNT(DISTINCT source_id) AS sources_count,
			MAX(trend_score) AS trend_score,
			SUM(mentions) AS mentions,
			SUM(comments) AS comments,
			SUM(likes) AS likes,			
			SUM(subscribers) AS subscribers
		FROM trending_beans_view AS tb
		WHERE EXISTS (
			SELECT 1
			FROM candidate_clusters AS cc
			WHERE cc.cluster_id = tb.cluster_id
		)
		GROUP BY cluster_id
		HAVING COUNT(*) >= @min_bean_count
	)
	SELECT 
		tb.cluster_id AS id, tb.title, tb.summary, tb.image_url, %s -- optional column to order by
		tb.categories, tb.entities, tb.regions,
		st.first_created, st.last_created, st.beans_count, st.sources_count, st.trend_score, st.mentions, st.comments, st.likes, st.subscribers
	FROM trending_beans_view tb
	INNER JOIN stats st ON st.cluster_id = tb.cluster_id
	INNER JOIN candidate_clusters AS cc ON cc.cluster_id = tb.cluster_id
	%s -- cursor
	%s -- order by
	LIMIT @limit
`

// scalar query for clusters - always sort by latest
func buildScalarQueryForClusters(filters *ClusterFilters, page *PageRequest) (string, pgx.NamedArgs) {
	candidate_beans_template := `
	SELECT cluster_id, created 
	FROM trending_beans_view 
	WHERE cluster_id IS NOT NULL
	%s` // %s is the placeholder for scalar filters
	candidate_clusters_template := `
	SELECT DISTINCT ON (cluster_id) * 
	FROM candidate_beans 
	ORDER BY cluster_id, created DESC`
	filter_template := ""

	where, params := buildScalarWhere(&filters.BeanFilters)
	if len(where) > 0 {
		filter_template = fmt.Sprintf("AND %s", strings.Join(where, " AND "))
	}
	candidate_beans_template = fmt.Sprintf(candidate_beans_template, filter_template)
	params["min_bean_count"] = filters.MinBeanCount
	params["limit"] = page.Limit + 1

	cursor := ""
	if page.Cursor != nil {
		cursor = "WHERE (st.last_created, tb.cluster_id) < (@cursor_value, @cursor_id)"
		params["cursor_value"] = page.Cursor.Created
		params["cursor_id"] = page.Cursor.ID
	}

	return fmt.Sprintf(
		_CLUSTER_QUERY_TEMPLATE,
		candidate_beans_template,
		candidate_clusters_template,
		"",
		cursor,
		"ORDER BY st.last_created DESC, tb.cluster_id DESC",
	), params
}

// vector query for clusters - always sort by distance increasing distance
func buildVectorQueryForClusters(filters *ClusterFilters, page *PageRequest) (string, pgx.NamedArgs) {
	beans_where, params := buildScalarWhere(&filters.BeanFilters)
	beans_where = append(beans_where, "cluster_id IS NOT NULL")
	params["min_bean_count"] = filters.MinBeanCount
	params["limit"] = page.Limit + 1
	params["embedding"] = pgvector.NewVector(filters.Embedding)
	params["vector_limit"] = clusterVectorSearchLimit(page.Limit)
	candidate_beans := fmt.Sprintf(`
		SELECT cluster_id, embedding <=> @embedding AS distance
		FROM trending_beans_view
		WHERE %s
		ORDER BY distance ASC
		FETCH FIRST (@vector_limit) ROWS WITH TIES`,
		strings.Join(beans_where, " AND "),
	)

	cluster_where_expr := ""
	if filters.Distance > 0 {
		cluster_where_expr = "WHERE distance <= @distance"
		params["distance"] = filters.Distance
	}
	candidate_clusters := fmt.Sprintf(`
		SELECT DISTINCT ON (cluster_id) *
		FROM candidate_beans
		%s
		ORDER BY cluster_id, distance ASC`,
		cluster_where_expr,
	)

	cursor := ""
	if page.Cursor != nil {
		cursor = "WHERE (cc.distance, tb.cluster_id) > (@cursor_value, @cursor_id)"
		params["cursor_value"] = page.Cursor.Distance
		params["cursor_id"] = page.Cursor.ID
	}

	return fmt.Sprintf(
		_CLUSTER_QUERY_TEMPLATE,
		candidate_beans,
		candidate_clusters,
		"cc.distance,",
		cursor,
		"ORDER BY cc.distance ASC, tb.cluster_id ASC",
	), params
}

// Returns a page of cluster previews.
// Preview fields: id, representative title/summary/image, first created, last created, bean count, source count.
// Categories, entities, and regions are filled later by hydrateClusters.
// Selection:
// - filter existing beans by given filters --> this contributes to the overall set to build the clusters
// - for each cluster, use most relevant (for vector search) or most recent (for scalar search) bean as representative bean
// - for each cluster, get numerical stats its global set of beans
// Pagination: page on cluster_id (NOT the filtered bean id)
func (b *PGSack) QueryClusterPreviews(ctx context.Context, filters ClusterFilters, page PageRequest) (Page[Cluster], error) {
	query, params := "", pgx.NamedArgs{}
	if len(filters.Embedding) > 0 {
		query, params = buildVectorQueryForClusters(&filters, &page)
	} else {
		query, params = buildScalarQueryForClusters(&filters, &page)
	}

	rows, err := utils.FetchAll[Cluster](ctx, b.db, query, params)
	if err != nil {
		utils.LogError(err, "[DB ERROR]")
		return Page[Cluster]{}, DBError
	}

	return finalizePage(rows, page.Limit, func(cluster Cluster) *Cursor {
		if len(filters.Embedding) > 0 {
			return &Cursor{Version: _CURSOR_VERSION, Sort: _SORT_RELEVANT, ID: cluster.ID, Distance: cluster.Distance.Float64}
		}
		return &Cursor{Version: _CURSOR_VERSION, Sort: _SORT_RECENT, ID: cluster.ID, Created: cluster.LastCreated.Time}
	}), nil
}

func (b *PGSack) clusterExists(ctx context.Context, story_id uuid.UUID) (bool, error) {
	if story_id == uuid.Nil {
		return false, nil
	}
	return utils.FetchOneScalar[bool](
		ctx,
		b.db,
		`SELECT EXISTS(SELECT 1 FROM trend_aggregates WHERE cluster_id = @cluster_id)`,
		pgx.NamedArgs{"cluster_id": story_id},
	)
}

func (b *PGSack) GetCluster(ctx context.Context, id uuid.UUID, filters BeanFilters) (Cluster, error) {
	if id == uuid.Nil {
		return Cluster{}, NonExistentIDError
	}
	candidate_beans_template := `
	SELECT * FROM trending_beans_view 
	WHERE cluster_id = @cluster_id %s`
	candidate_cluster_template := `
	SELECT * FROM candidate_beans 
	ORDER BY created DESC LIMIT 1`
	filter_template := ""

	where, params := buildScalarWhere(&filters)
	if len(where) > 0 {
		filter_template = fmt.Sprintf("AND %s", strings.Join(where, " AND "))
	}
	candidate_beans_template = fmt.Sprintf(candidate_beans_template, filter_template)
	params["cluster_id"] = id
	params["limit"] = 1
	params["min_bean_count"] = 1 // A direct lookup has no list threshold. NULL makes HAVING COUNT(*) >= NULL drop every group.

	query := fmt.Sprintf(
		_CLUSTER_QUERY_TEMPLATE,
		candidate_beans_template,
		candidate_cluster_template,
		"",
		"",
		"",
	)
	cluster, err := utils.FetchOne[Cluster](ctx, b.db, query, params)
	if errors.Is(err, pgx.ErrNoRows) {
		return cluster, NonExistentIDError
	}
	if err != nil {
		return cluster, DBError
	}
	hydrated, err := b.hydrateClusters(ctx, []Cluster{cluster}, &filters)
	if err != nil {
		return cluster, DBError
	}
	if len(hydrated) > 0 {
		cluster = hydrated[0]
	}
	return cluster, nil
}

// topNUniqueValues returns the first-seen non-empty values of one bean field, in input order.
func topNUniqueValues(beans []Bean, field func(Bean) []string, n int) []string {
	seen := make(map[string]struct{})
	values := make([]string, 0)
	for _, bean := range beans {
		for _, value := range field(bean) {
			if value == "" {
				continue
			}
			if _, ok := seen[value]; ok {
				continue
			}
			seen[value] = struct{}{}
			values = append(values, value)
		}
	}
	return values[:min(n, len(values))]
}

// hydrateClusters loads the top 5 filtered members per cluster by trend_score.
// Categories, entities, regions, and tags are the distinct values across those 5.
// TopBeans is the first 3 of that ranking.
func (b *PGSack) hydrateClusters(ctx context.Context, clusters []Cluster, filters *BeanFilters) ([]Cluster, error) {
	if len(clusters) == 0 {
		return []Cluster{}, nil
	}

	where, params := buildScalarWhere(filters)
	params["cluster_ids"] = datautils.Transform(clusters, func(cluster *Cluster) uuid.UUID { return cluster.ID })
	filter_template := ""
	if len(where) > 0 {
		filter_template = fmt.Sprintf("AND %s", strings.Join(where, " AND "))
	}

	for i := range clusters {
		clusters[i].Categories = []string{}
		clusters[i].Entities = []string{}
		clusters[i].Regions = []string{}
	}
	clusters_by_id := make(map[uuid.UUID]*Cluster, len(clusters))
	for i := range clusters {
		clusters_by_id[clusters[i].ID] = &clusters[i]
	}

	query := fmt.Sprintf(`
		SELECT %s, categories, entities, regions
		FROM (
			SELECT *,
				ROW_NUMBER() OVER (
					PARTITION BY cluster_id
					ORDER BY trend_score DESC NULLS LAST, id DESC
				) AS rn
			FROM trending_beans_view
			WHERE cluster_id = ANY(@cluster_ids)
				%s
		) ranked
		WHERE rn <= 5
		ORDER BY cluster_id, rn`,
		BEAN_COLUMNS_PREVIEW,
		filter_template,
	)
	beans, err := utils.FetchAll[Bean](ctx, b.db, query, params)
	if err != nil {
		return nil, err
	}

	members := make(map[uuid.UUID][]Bean, len(clusters))
	for _, bean := range beans {
		if _, ok := clusters_by_id[bean.ClusterID]; !ok {
			continue
		}
		members[bean.ClusterID] = append(members[bean.ClusterID], bean)
	}
	for cluster_id, group := range members {
		cluster := clusters_by_id[cluster_id]
		cluster.Categories = topNUniqueValues(group, func(bean Bean) []string { return bean.Categories }, 10)
		cluster.Entities = topNUniqueValues(group, func(bean Bean) []string { return bean.Entities }, 10)
		cluster.Regions = topNUniqueValues(group, func(bean Bean) []string { return bean.Regions }, 10)
		cluster.TopBeans = group[:min(3, len(group))]
	}
	return clusters, nil
}

func (b *PGSack) QueryClusterMembers(ctx context.Context, cluster_id uuid.UUID, filters BeanFilters, page PageRequest, columns string) (Page[Bean], error) {
	filters.ClusterID = cluster_id
	page_out, err := b.QueryBeans(ctx, filters, page, columns)
	if err == nil && len(page_out.Items) == 0 {
		exists, err := b.clusterExists(ctx, cluster_id)
		if err != nil {
			return page_out, DBError
		}
		if !exists {
			return page_out, NonExistentIDError
		}
	}
	return page_out, nil
}
