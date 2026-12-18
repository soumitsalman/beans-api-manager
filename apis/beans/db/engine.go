package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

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

	// Rank narrow candidates before loading the page's article content.
	if len(filters.Embedding) > 0 {
		sort_column := "created"
		if order_expr == _SORT_TRENDING {
			sort_column = "trend_score"
		}
		params["embedding"] = pgvector.NewVector(filters.Embedding)
		params["vector_limit"] = articleVectorSearchLimit(page.Limit)
		distance_filter := ""
		if filters.Distance > 0 {
			distance_filter = "WHERE distance <= @distance"
			params["distance"] = filters.Distance
		}
		query = fmt.Sprintf(`
			WITH nearest AS MATERIALIZED (
				SELECT id, %s, embedding <=> @embedding AS distance
				FROM %s
				%s
				ORDER BY embedding <=> @embedding
				FETCH FIRST (@vector_limit) ROWS WITH TIES
			), page_ids AS MATERIALIZED (
				SELECT id FROM nearest
				%s
				%s
				LIMIT @limit
			)
			SELECT %s FROM %s
			JOIN page_ids USING (id)
			%s`, sort_column, table_expr, scalar_where_expr, distance_filter,
			order_expr, columns_expr, table_expr, order_expr)
	}
	return query, params
}

func (b *PGSack) fetchArticles(ctx context.Context, query string, params pgx.NamedArgs, page PageRequest, vector bool) ([]Bean, error) {
	if !vector {
		return utils.FetchAll[Bean](ctx, b.db, query, params)
	}
	return fetchVectorRows(ctx, b.db, page, query, params, "strict_order", pgx.RowToStructByNameLax[Bean])
}

func fetchVectorRows[T any](ctx context.Context, pool *pgxpool.Pool, page PageRequest, query string, params pgx.NamedArgs, mode string, scan pgx.RowToFunc[T]) ([]T, error) {
	// Keep the initial HNSW search width stable across pages. Allow more
	// iterative scanning on cursor requests to reach matches past the cursor.
	page_size := page.Limit + 1
	scan_factor := 128
	if page.Cursor != nil {
		scan_factor = 256
	}
	min_width := 64
	// Keep the article search width at the pool default while bounding filtered scans.
	if mode == "strict_order" {
		min_width = 100
	}
	scan_limit := fmt.Sprint(max(2048, scan_factor*page_size))
	ef_search := fmt.Sprint(min(1000, max(min_width, 3*page_size)))
	// Apply the budget before planning. A set_config CTE inside the SELECT
	// prevents parallel plans and can join every filtered article before limiting.
	// 16MB avoided lossy bitmap rechecks in the measured filtered workload.
	tx, err := pool.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		utils.LogError(err, "[DB ERROR]")
		return nil, DBError
	}
	defer tx.Rollback(ctx)
	_, err = tx.Exec(ctx, `SELECT
  set_config('hnsw.iterative_scan', $3, true),
  set_config('hnsw.ef_search', $1, true),
  set_config('hnsw.max_scan_tuples', $2, true),
  set_config('work_mem',
   GREATEST(pg_size_bytes(current_setting('work_mem')) / 1024, 16384)::text || 'kB', true)`, ef_search, scan_limit, mode)
	if err != nil {
		utils.LogError(err, "[DB ERROR]")
		return nil, DBError
	}
	rows, err := tx.Query(ctx, query, pgx.QueryExecModeCacheDescribe, params)
	if err != nil {
		utils.LogError(err, "[DB ERROR]")
		return nil, DBError
	}
	result, err := pgx.CollectRows(rows, scan)
	if err != nil {
		utils.LogError(err, "[DB ERROR]")
		return nil, DBError
	}
	if err = tx.Commit(ctx); err != nil {
		utils.LogError(err, "[DB ERROR]")
		return nil, DBError
	}
	return result, nil
}

// QueryLatestBeans returns latest beans sorted by created descending.
// BUG: it will choose top N matches after scalar filters. This might leave out some recent matches if they are not in top N.
func (b *PGSack) QueryLatestBeans(ctx context.Context, filters BeanFilters, page PageRequest, columns string) (Page[Bean], error) {
	query, params := buildBeansQuery(_LATEST_BEANS, &filters, &page, _SORT_RECENT, columns)
	rows, err := b.fetchArticles(ctx, query, params, page, len(filters.Embedding) > 0)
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
	rows, err := b.fetchArticles(ctx, query, params, page, len(filters.Embedding) > 0)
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

// QueryClusters selects the page before loading any representative fields or statistics.
func (b *PGSack) QueryClusters(ctx context.Context, filters ClusterFilters, page PageRequest) (Page[Cluster], error) {
	var paged Page[Cluster]
	var err error
	if len(filters.Embedding) > 0 {
		paged, err = b.vectorSearchClusterCandidates(ctx, filters, page)
	} else {
		paged, err = b.scalarQueryClusterCandidates(ctx, filters, page)
	}
	if err != nil {
		return Page[Cluster]{}, err
	}
	paged.Items, err = b.enrichClusters(ctx, paged.Items, &filters.BeanFilters)
	if err != nil {
		utils.LogError(err, "[DB ERROR]")
		return Page[Cluster]{}, DBError
	}
	return paged, nil
}

// scalarQueryClusterCandidates returns only cluster IDs and global last_created.
// Timestamp ties complete the recent prefix. Older matching members are checked
// only for heads that can enter the page, stopping at the first match.
// An exact fallback handles sparse or deep pages the prefix cannot fill.
func (b *PGSack) scalarQueryClusterCandidates(ctx context.Context, filters ClusterFilters, page PageRequest) (Page[Cluster], error) {
	where, params := buildScalarWhere(&filters.BeanFilters)
	predicate := "TRUE"
	if len(where) > 0 {
		predicate = strings.Join(where, " AND ")
	}
	params["min_related"] = max(1, filters.MinBeanCount)
	params["page_limit"] = page.Limit
	params["limit"] = page.Limit + 1
	prefix_limit := 512
	for prefix_limit < 32*(page.Limit+1) {
		prefix_limit *= 2
	}
	cursor, full_cursor := "TRUE", "TRUE"
	if page.Cursor != nil {
		cursor = "(c.last_created, c.cluster_id) < (@cursor_value, @cursor_id)"
		full_cursor = "(MAX(created), cluster_id) < (@cursor_value, @cursor_id)"
		params["cursor_value"] = page.Cursor.Created
		params["cursor_id"] = page.Cursor.ID
	}
	query := fmt.Sprintf(`
WITH frontier AS MATERIALIZED (
 SELECT cluster_id,created,(related>=@min_related AND (%s)) AS matches
 FROM trending_beans_view
 WHERE cluster_id IS NOT NULL AND created IS NOT NULL
 ORDER BY created DESC FETCH FIRST %d ROWS WITH TIES
), heads AS MATERIALIZED (
 SELECT * FROM (
 SELECT cluster_id,MAX(created) AS last_created,BOOL_OR(matches) AS matches FROM frontier GROUP BY cluster_id
 ) c WHERE %s
), fast AS MATERIALIZED (
 SELECT cluster_id,last_created FROM heads WHERE matches
), cutoff AS MATERIALIZED (
 SELECT cluster_id,last_created FROM fast ORDER BY last_created DESC,cluster_id DESC OFFSET @page_limit LIMIT 1
), unresolved AS MATERIALIZED (
 SELECT c.cluster_id,c.last_created FROM heads c WHERE c.matches IS NOT TRUE AND (
 NOT EXISTS(SELECT 1 FROM cutoff) OR(c.last_created,c.cluster_id)>(SELECT last_created,cluster_id FROM cutoff)
 )
), matching_members AS MATERIALIZED (
 SELECT cluster_id,array_agg(id) AS member_ids FROM trending_beans_view
 WHERE (SELECT EXISTS(SELECT 1 FROM unresolved))
 AND cluster_id=ANY((SELECT array_agg(cluster_id) FROM unresolved)::uuid[])
 AND related>=@min_related GROUP BY cluster_id
), first_page AS MATERIALIZED (
 -- Sort before checking older articles so LIMIT can stop the checks early.
 SELECT h.cluster_id, h.last_created
 FROM (
  SELECT cluster_id, last_created, matches, member_ids
  FROM heads LEFT JOIN matching_members USING (cluster_id)
  WHERE matches OR member_ids IS NOT NULL
  ORDER BY last_created DESC, cluster_id DESC OFFSET 0
 ) h
 CROSS JOIN LATERAL (
  SELECT 1 WHERE h.matches OR EXISTS (
   SELECT 1 FROM unnest(h.member_ids) ids(id)
   CROSS JOIN LATERAL (
    SELECT 1 FROM trending_beans_view WHERE id = ids.id AND (%s) OFFSET 0
   ) matched
  ) OFFSET 0
 ) eligible
 ORDER BY h.last_created DESC, h.cluster_id DESC LIMIT @limit
), need_full AS MATERIALIZED (
 SELECT (SELECT COUNT(*) FROM first_page)<@limit AND(SELECT COUNT(*) FROM frontier)>=%d AS yes
), full_matching AS MATERIALIZED (
 SELECT DISTINCT cluster_id FROM trending_beans_view WHERE(SELECT yes FROM need_full)
 AND cluster_id IS NOT NULL AND related>=@min_related AND(%s)
), full_page AS (
 SELECT cluster_id,MAX(created) AS last_created FROM trending_beans_view
 WHERE(SELECT yes FROM need_full)
 AND cluster_id=ANY((SELECT array_agg(cluster_id) FROM full_matching)::uuid[])AND created IS NOT NULL
 GROUP BY cluster_id HAVING %s
 ORDER BY last_created DESC,cluster_id DESC LIMIT @limit
)
SELECT * FROM first_page WHERE NOT(SELECT yes FROM need_full)
UNION ALL SELECT * FROM full_page WHERE(SELECT yes FROM need_full)
ORDER BY last_created DESC,cluster_id DESC LIMIT @limit
`, predicate, prefix_limit, cursor, predicate, prefix_limit, predicate, full_cursor)
	// Keep descriptions cached while planning each parameter-sensitive request.
	rows, err := b.db.Query(ctx, query, pgx.QueryExecModeCacheDescribe, params)
	if err != nil {
		utils.LogError(err, "[DB ERROR]")
		return Page[Cluster]{}, DBError
	}
	clusters, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Cluster, error) {
		var cluster Cluster
		scan_err := row.Scan(&cluster.ID, &cluster.LastCreated)
		return cluster, scan_err
	})
	if err != nil {
		utils.LogError(err, "[DB ERROR]")
		return Page[Cluster]{}, DBError
	}
	return finalizePage(clusters, page.Limit, func(cluster Cluster) *Cursor {
		return &Cursor{Version: _CURSOR_VERSION, Sort: _SORT_RECENT, ID: cluster.ID, Created: cluster.LastCreated.Time}
	}), nil
}

// vectorSearchClusterCandidates bounds the ANN member pool and graph scan by
// page size, then ranks distinct clusters before applying the cluster cursor.
// ANN coverage is approximate: it can omit clusters or underfill a page.
// Enrichment does no vector work.
func (b *PGSack) vectorSearchClusterCandidates(ctx context.Context, filters ClusterFilters, page PageRequest) (Page[Cluster], error) {
	where, params := buildScalarWhere(&filters.BeanFilters)
	predicate := "TRUE"
	if len(where) > 0 {
		predicate = strings.Join(where, " AND ")
	}
	params["embedding"] = pgvector.NewVector(filters.Embedding)
	params["min_related"] = max(1, filters.MinBeanCount)
	params["limit"] = page.Limit + 1
	params["member_limit"] = 16 * (page.Limit + 1)
	candidate_where := []string{}
	if page.Cursor != nil {
		candidate_where = append(candidate_where, "(distance, cluster_id) > (@cursor_distance, @cursor_id)")
		params["cursor_distance"] = page.Cursor.Distance
		params["cursor_id"] = page.Cursor.ID
	}
	if filters.Distance > 0 {
		candidate_where = append(candidate_where, "distance <= @distance")
		params["distance"] = filters.Distance
	}
	candidate_predicate := ""
	if len(candidate_where) > 0 {
		candidate_predicate = "WHERE " + strings.Join(candidate_where, " AND ")
	}
	query := fmt.Sprintf(`
WITH nearest AS MATERIALIZED (
 SELECT b.cluster_id, b.embedding <=> @embedding AS distance
 FROM trending_beans_view b
 WHERE (%s)
  AND b.cluster_id IS NOT NULL AND b.embedding IS NOT NULL AND b.related >= @min_related
 ORDER BY b.embedding <=> @embedding
 FETCH FIRST (@member_limit) ROWS WITH TIES
), candidates AS (
 SELECT cluster_id, MIN(distance) AS distance FROM nearest GROUP BY cluster_id
)
SELECT cluster_id, distance FROM candidates
%s
ORDER BY distance, cluster_id LIMIT @limit
`, predicate, candidate_predicate)
	clusters, err := fetchVectorRows(ctx, b.db, page, query, params, "relaxed_order", func(row pgx.CollectableRow) (Cluster, error) {
		var cluster Cluster
		scan_err := row.Scan(&cluster.ID, &cluster.Distance)
		return cluster, scan_err
	})
	if err != nil {
		return Page[Cluster]{}, err
	}
	return finalizePage(clusters, page.Limit, func(cluster Cluster) *Cursor {
		return &Cursor{Version: _CURSOR_VERSION, Sort: _SORT_RELEVANT, ID: cluster.ID, Distance: cluster.Distance.Float64}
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
	clusters, err := b.enrichClusters(ctx, []Cluster{{ID: id}}, &filters)
	if err != nil {
		utils.LogError(err, "[DB ERROR]")
		return Cluster{}, DBError
	}
	if len(clusters) == 0 {
		return Cluster{}, NonExistentIDError
	}
	return clusters[0], nil
}

// enrichClusters shares one selected-member scan across global statistics,
// the newest matching representative, and the latest three filtered members.
// Scalar discovery, vector discovery, and direct lookups all use this function.
func (b *PGSack) enrichClusters(ctx context.Context, clusters []Cluster, filters *BeanFilters) ([]Cluster, error) {
	if len(clusters) == 0 {
		return []Cluster{}, nil
	}
	where, params := buildScalarWhere(filters)
	params["cluster_ids"] = datautils.Transform(clusters, func(cluster *Cluster) uuid.UUID { return cluster.ID })
	predicate := "TRUE"
	if len(where) > 0 {
		predicate = strings.Join(where, " AND ")
	}
	query := fmt.Sprintf(`
		WITH members AS MATERIALIZED (
			SELECT %s, summary, image_url, categories, entities, regions,
				trend_score, mentions, comments, likes, subscribers,
				(%s) AS matches
			FROM trending_beans_view
			WHERE cluster_id = ANY(@cluster_ids)
		), stats AS (
			SELECT cluster_id, MIN(created) AS first_created, MAX(created) AS last_created,
				COUNT(*) AS beans_count, COUNT(DISTINCT source_id) AS sources_count,
				MAX(trend_score) AS trend_score, SUM(mentions) AS mentions,
				SUM(comments) AS comments, SUM(likes) AS likes, SUM(subscribers) AS subscribers
			FROM members GROUP BY cluster_id
		), representatives AS (
			SELECT DISTINCT ON (cluster_id) cluster_id, title, summary, image_url,
				categories, entities, regions
			FROM members WHERE matches
			ORDER BY cluster_id, created DESC, id DESC
		), ranked AS (
			SELECT *, ROW_NUMBER() OVER (
				PARTITION BY cluster_id ORDER BY created DESC, id DESC
			) AS rn
			FROM members WHERE matches
		)
		SELECT r.cluster_id AS id, r.title, r.summary, r.image_url,
			COALESCE(r.categories, '{}') AS categories, COALESCE(r.entities, '{}') AS entities,
			COALESCE(r.regions, '{}') AS regions,
			s.first_created, s.last_created, s.beans_count, s.sources_count,
			s.trend_score, s.mentions, s.comments, s.likes, s.subscribers,
			m.id AS member_id, m.url AS member_url, m.created AS member_created,
			m.title AS member_title, m.source_id AS member_source_id, m.base_url AS member_base_url,
			m.domain_name AS member_domain_name, m.site_name AS member_site_name, m.favicon AS member_favicon
		FROM representatives r JOIN stats s USING (cluster_id)
		JOIN ranked m ON m.cluster_id = r.cluster_id AND m.rn <= 3
		ORDER BY r.cluster_id, m.rn`, BEAN_COLUMNS_PREVIEW, predicate)
	rows, err := utils.FetchAll[struct {
		Cluster
		MemberID         uuid.UUID      `db:"member_id"`
		MemberURL        string         `db:"member_url"`
		MemberCreated    time.Time      `db:"member_created"`
		MemberTitle      sql.NullString `db:"member_title"`
		MemberSourceID   uuid.UUID      `db:"member_source_id"`
		MemberBaseURL    string         `db:"member_base_url"`
		MemberDomainName sql.NullString `db:"member_domain_name"`
		MemberSiteName   sql.NullString `db:"member_site_name"`
		MemberFavicon    sql.NullString `db:"member_favicon"`
	}](ctx, b.db, query, params)
	if err != nil {
		return nil, err
	}
	clusters_by_id := make(map[uuid.UUID]*Cluster, len(clusters))
	for _, row := range rows {
		cluster, ok := clusters_by_id[row.ID]
		if !ok {
			cluster = &Cluster{}
			*cluster = row.Cluster
			cluster.TopBeans = []Bean{}
			clusters_by_id[row.ID] = cluster
		}
		cluster.TopBeans = append(cluster.TopBeans, Bean{
			ID: row.MemberID, URL: row.MemberURL, Created: row.MemberCreated,
			Title: row.MemberTitle, SourceID: row.MemberSourceID, BaseURL: row.MemberBaseURL,
			SourceProperties: SourceProperties{
				BaseURL: row.MemberBaseURL, DomainName: row.MemberDomainName,
				SiteName: row.MemberSiteName, Favicon: row.MemberFavicon,
			},
			TrendProperties: TrendProperties{ClusterID: row.ID},
		})
	}
	// SQL groups rows by cluster; the returned clusters retain discovery order.
	enriched := make([]Cluster, 0, len(clusters_by_id))
	for _, candidate := range clusters {
		if cluster, ok := clusters_by_id[candidate.ID]; ok {
			cluster.Distance = candidate.Distance
			enriched = append(enriched, *cluster)
		}
	}
	return enriched, nil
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
