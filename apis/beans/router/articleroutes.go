package router

import (
	"fmt"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/soumitsalman/cafecito-api-platform/apis/beans/db"
	utils "github.com/soumitsalman/cafecito-api-platform/apis/shared"
	datautils "github.com/soumitsalman/data-utils"
)

// articleFilters contains the non-query, non-identity Article filters
// shared by B01, B03, B05, and B06. content_type accepts the supported selectors.
type articleFilters struct {
	ContentType       string      `form:"content_type" binding:"omitempty,oneof=announcement blog documentation event_information financial_report government_report job legal_case legislation_and_regulation news offering podcast procurement repository research sec_filing"`
	Sources           []uuid.UUID `form:"sources,parser=encoding.TextUnmarshaler" collection_format:"csv" binding:"max=100"`
	ExcludeSources    []uuid.UUID `form:"exclude_sources,parser=encoding.TextUnmarshaler" collection_format:"csv" binding:"max=100"`
	Domains           []string    `form:"domains" collection_format:"csv" binding:"max=100"`
	ExcludeDomains    []string    `form:"exclude_domains" collection_format:"csv" binding:"max=100"`
	Authors           []string    `form:"authors" collection_format:"csv" binding:"max=100"`
	Tags              []string    `form:"tags" collection_format:"csv" binding:"max=100"`
	Categories        []string    `form:"categories" collection_format:"csv" binding:"max=100"`
	ExcludeCategories []string    `form:"exclude_categories" collection_format:"csv" binding:"max=100"`
	Sentiments        []string    `form:"sentiments" collection_format:"csv" binding:"max=100"`
	Entities          []string    `form:"entities" collection_format:"csv" binding:"max=100"`
	Regions           []string    `form:"regions" collection_format:"csv" binding:"max=100"`
	FullContent       bool        `form:"full_content,default=false"`
	Language          string      `form:"language" binding:"max=100" example:"en"`
}

type vectorFilters struct {
	Q              string  `form:"q" binding:"max=2048"`
	ScoreThreshold float64 `form:"score_threshold" binding:"min=0,max=0.999"`
}

// linkedArticlesParams is the target request for GET /articles/{id}/similar
// and GET /stories/{id}/articles. It excludes q, score_threshold, ids, and urls.
// Story handlers set filters.ClusterID from the path id after binding.
type linkedArticlesParams struct {
	From time.Time `form:"from" time_format:"2006-01-02" time_utc:"true" swaggertype:"string" format:"date"`
	To   time.Time `form:"to" time_format:"2006-01-02" time_utc:"true" swaggertype:"string" format:"date"`
	itemIDParams
	articleFilters
	paginationParams
}

func (params *linkedArticlesParams) shouldBind(c *gin.Context) error {
	if err := c.ShouldBindUri(&params.itemIDParams); err != nil {
		return utils.NewAPIError(utils.API_ERROR_INVALID_REQUEST, err.Error())
	}
	return bindQuery(c, params)
}

// articleFeedParams is shared by the content-type latest and trending feeds.
// Latest and trending feeds accept a lower publication-date bound but no upper bound.
type articleFeedParams struct {
	From time.Time `form:"from" time_format:"2006-01-02" time_utc:"true" swaggertype:"string" format:"date"`
	articleFilters
	vectorFilters
	paginationParams
}

func (params *articleFeedParams) shouldBind(c *gin.Context) error {
	if err := bindQuery(c, params); err != nil {
		return err
	}
	// if params.Q != "" && params.ScoreThreshold <= 0 {
	// 	return utils.NewAPIError(utils.API_ERROR_INVALID_REQUEST, API_ERROR_MSG_SCORE_THRESHOLD_REQUIRED)
	// }
	// if c.Request.URL.Query().Has("to") {
	// 	return utils.NewAPIError(utils.API_ERROR_INVALID_REQUEST, API_ERROR_MSG_UNSUPPORTED_QUERY_PARAMETER+"to")
	// }
	return nil
}

func (p *articleFeedParams) createFilters(c *gin.Context, r *Configuration) (*db.BeanFilters, error) {
	filters, _ := p.articleFilters.createFilters(c, r)
	filters.CreatedFrom = p.From
	if err := p.vectorFilters.attachToFilters(c, r, filters); err != nil {
		return nil, err
	}
	return filters, nil
}

// articleDetailParams is the B02 GET /articles/{id} target request. The
// current scaffold handler is registered in NewRouter.
type articleDetailParams struct {
	itemIDParams
	FullContent bool `form:"full_content,default=false"`
}

func (params *articleDetailParams) shouldBind(c *gin.Context) error {
	if err := c.ShouldBindUri(&params.itemIDParams); err != nil {
		return utils.NewAPIError(utils.API_ERROR_INVALID_REQUEST, err.Error())
	}
	return bindQuery(c, params)
}

// articleMentionsParams is the B07 GET /articles/{id}/mentions scaffold
// request registered in NewRouter.
type articleMentionsParams struct {
	itemIDParams
	Platforms []string  `form:"platforms" collection_format:"csv" binding:"max=100"`
	Forums    []string  `form:"forums" collection_format:"csv" binding:"max=100"`
	From      time.Time `form:"from" time_format:"2006-01-02" time_utc:"true" swaggertype:"string" format:"date"`
	To        time.Time `form:"to" time_format:"2006-01-02" time_utc:"true" swaggertype:"string" format:"date"`
	paginationParams
}

func (params *articleMentionsParams) shouldBind(c *gin.Context) error {
	if err := c.ShouldBindUri(&params.itemIDParams); err != nil {
		return utils.NewAPIError(utils.API_ERROR_INVALID_REQUEST, err.Error())
	}
	return bindQuery(c, params)
}

func (p *articleMentionsParams) createFilters(c *gin.Context, r *Configuration) (*db.MentionFilters, error) {
	return &db.MentionFilters{
		Platforms:    utils.NormalizeTexts(p.Platforms),
		Forums:       utils.NormalizeTexts(p.Forums),
		ObservedFrom: p.From,
		ObservedTo:   utils.NormalizeEndOfDay(p.To),
	}, nil
}

// articleCountParams is the B19 GET /articles/count target request.
type articleCountParams struct {
	articleFilters
	IDs     []uuid.UUID `form:"ids,parser=encoding.TextUnmarshaler" collection_format:"csv" binding:"max=128"`
	Urls    []string    `form:"urls" collection_format:"csv" binding:"max=128"`
	From    time.Time   `form:"from" time_format:"2006-01-02" time_utc:"true" swaggertype:"string" format:"date" binding:"required"`
	To      time.Time   `form:"to" time_format:"2006-01-02" time_utc:"true" swaggertype:"string" format:"date" binding:"required"`
	GroupBy string      `form:"group_by" binding:"omitempty,oneof=published_day content_type domain category region sentiment"`
}

func (params *articleCountParams) shouldBind(c *gin.Context) error {
	return bindQuery(c, params)
}

// Trend contains nullable attention metrics for headline and trending Articles.
type Trend struct {
	Likes       *int64   `json:"likes,omitempty"`
	Comments    *int64   `json:"comments,omitempty"`
	Mentions    *int64   `json:"mentions,omitempty"`
	Subscribers *int64   `json:"audiences,omitempty"`
	Related     *int64   `json:"related,omitempty"`
	TrendScore  *float64 `json:"trend_score,omitempty"`
}

// ArticleDocument is the normalized public Article payload.
type ArticleDocument struct {
	ID      uuid.UUID `json:"id" swaggertype:"string" format:"uuid"`
	URL     string    `json:"url"`
	Kind    string    `json:"content_type" enums:"announcement,audio,blog,budget_document,contract,court_opinion,documentation,earnings_report,enacted_law,enforcement_action,event_information,financial_report,government_report,hearing,job,lawsuit,legal_case,legislation_and_regulation,legislative_bill,legislative_proposal,legislative_record,news,offering,official_statement,podcast,post,press_release,procurement,procurement_notice,regulation,repository,research,research_paper,rulemaking_notice,sec_filing,site,technical_documentation,whitepaper"`
	Created time.Time `json:"published_at,omitzero" swaggertype:"string" format:"date-time"`
	Author  *string   `json:"author"`
	// Image is the Article image URL; null when unavailable.
	Image      *string         `json:"image"`
	Title      *string         `json:"title"`
	Summary    *string         `json:"summary"`
	Content    *string         `json:"content,omitempty"`
	Language   *string         `json:"language,omitempty"`
	Categories []string        `json:"categories"`
	Regions    []string        `json:"regions"`
	Entities   []string        `json:"entities"`
	Sentiments []string        `json:"sentiments"`
	Ideology   string          `json:"ideology,omitempty"`
	Tags       []string        `json:"tags"`
	StoryID    uuid.UUID       `json:"story_id,omitzero" swaggertype:"string" format:"uuid"`
	Source     *SourceDocument `json:"source"`
	Trend      *Trend          `json:"trend,omitempty"`
}

func toArticleDocument(bean *db.Bean) *ArticleDocument {
	doc := &ArticleDocument{
		ID:         bean.ID,
		URL:        bean.URL,
		Kind:       bean.Kind,
		Created:    bean.Created,
		Author:     nullStringPtr(bean.Author),
		Image:      nullStringPtr(bean.ImageUrl),
		Categories: bean.Categories,
		Sentiments: bean.Sentiments,
		Regions:    bean.Regions,
		Entities:   bean.Entities,
		Ideology:   bean.Ideology.String,
		Tags:       concatArrays(bean.Categories, bean.Regions, bean.Entities),
		Title:      nullStringPtr(bean.Title),
		Summary:    nullStringPtr(bean.Summary),
		Content:    nullStringPtr(bean.Content),
		Language:   nullStringPtr(bean.Language),
		StoryID:    bean.ClusterID,
		Trend:      nullTrendPtr(&bean.TrendProperties),
		Source:     nullSourcePtr(bean),
	}
	return doc
}

func nullSourcePtr(bean *db.Bean) *SourceDocument {
	if !bean.SourceProperties.IsZero() {
		doc := toSourceDocumentProperities(&bean.SourceProperties)
		doc.ID = bean.SourceID
		return doc
	}
	return nil
}

func nullTrendPtr(trend *db.TrendProperties) *Trend {
	if trend.Likes.Valid || trend.Comments.Valid || trend.Mentions.Valid || trend.Subscribers.Valid || trend.Related.Valid {
		return &Trend{
			Likes:       nullInt64Ptr(trend.Likes),
			Comments:    nullInt64Ptr(trend.Comments),
			Mentions:    nullInt64Ptr(trend.Mentions),
			Subscribers: nullInt64Ptr(trend.Subscribers),
			Related:     nullInt64Ptr(trend.Related),
			TrendScore:  nullFloat64Ptr(trend.TrendScore),
		}
	}
	return nil
}

func toArticleDocuments(beans []db.Bean) []ArticleDocument {
	return datautils.Transform(beans, func(bean *db.Bean) ArticleDocument {
		return *toArticleDocument(bean)
	})
}

// ArticleLinks is the ArticleLinks object for the ArticleDocument.
type ArticleLinks struct {
	Similar  string `json:"similar,omitempty"`
	Mentions string `json:"mentions,omitempty"`
	Story    string `json:"story,omitempty"`
}

type ArticleDetail struct {
	*ArticleDocument
	Links *ArticleLinks `json:"links,omitempty"`
}

func toArticleDetail(bean *db.Bean) *ArticleDetail {
	return &ArticleDetail{
		ArticleDocument: toArticleDocument(bean),
		Links:           toArticleLinks(bean),
	}
}

func toArticleLinks(bean *db.Bean) *ArticleLinks {
	links := &ArticleLinks{
		Similar:  fmt.Sprintf("/articles/%s/similar", bean.ID),
		Mentions: fmt.Sprintf("/articles/%s/mentions", bean.ID),
	}
	if bean.ClusterID != uuid.Nil {
		links.Story = fmt.Sprintf("/stories/%s", bean.ClusterID)
	}
	return links
}

// MentionEngagement contains nullable observed engagement values.
type MentionEngagement struct {
	Likes    *int64 `json:"likes"`
	Comments *int64 `json:"comments"`
	Audience *int64 `json:"audience"`
}

// MentionDocument is the B07 external mention payload.
type MentionDocument struct {
	URL        string            `json:"url"`
	Platform   string            `json:"platform"`
	Forum      *string           `json:"forum"`
	Observed   time.Time         `json:"observed_at" swaggertype:"string" format:"date-time"`
	Engagement MentionEngagement `json:"engagement"`
}

func toMentionDocument(mention *db.Mention) *MentionDocument {
	return &MentionDocument{
		URL:      mention.URL,
		Platform: mention.Platform,
		Forum:    nullStringPtr(mention.Forum),
		Observed: mention.Observed,
		Engagement: MentionEngagement{
			Likes:    nullInt64Ptr(mention.Likes),
			Comments: nullInt64Ptr(mention.Comments),
			Audience: nullInt64Ptr(mention.Subscribers),
		},
	}
}

func toMentionDocuments(mentions []db.Mention) []MentionDocument {
	return datautils.Transform(mentions, func(mention *db.Mention) MentionDocument {
		return *toMentionDocument(mention)
	})
}

// ArticleCollectionResponse names the Article collection schema for Swagger.
type ArticleCollectionResponse struct {
	Pagination Pagination        `json:"pagination" binding:"required"`
	Meta       ResponseMeta      `json:"meta" binding:"required"`
	Data       []ArticleDocument `json:"data" binding:"required"`
}

// ArticleDetailResponse names the Article detail schema for Swagger.
type ArticleDetailResponse struct {
	Data ArticleDetail `json:"data" binding:"required"`
}

// MentionCollectionResponse names the mention collection schema for Swagger.
type MentionCollectionResponse struct {
	Pagination Pagination        `json:"pagination" binding:"required"`
	Meta       ResponseMeta      `json:"meta" binding:"required"`
	Data       []MentionDocument `json:"data" binding:"required"`
}

// ArticlePreviewDocument is a compact Article preview for Story top_articles.
type ArticlePreviewDocument struct {
	ID          uuid.UUID       `json:"id" swaggertype:"string" format:"uuid"`
	URL         string          `json:"url"`
	Title       string          `json:"title"`
	PublishedAt time.Time       `json:"published_at" swaggertype:"string" format:"date-time"`
	Source      *SourceDocument `json:"source"`
}

func toArticlePreview(bean *db.Bean) ArticlePreviewDocument {
	return ArticlePreviewDocument{
		ID:          bean.ID,
		URL:         bean.URL,
		Title:       bean.Title.String,
		PublishedAt: bean.Created,
		Source:      nullSourcePtr(bean),
	}
}

func toArticlePreviewDocuments(beans []db.Bean) []ArticlePreviewDocument {
	return datautils.Transform(beans, func(bean *db.Bean) ArticlePreviewDocument {
		return toArticlePreview(bean)
	})
}

// CountData is the B19 count response without group_by.
type CountData struct {
	Count int64 `json:"count"`
}

// CountBucket is a single bucket in a B19 group_by distribution.
type CountBucket struct {
	Key   string `json:"key"`
	Count int64  `json:"count"`
}

// CountGroupData is the B19 count response with group_by.
type CountGroupData struct {
	GroupBy string        `json:"group_by"`
	Buckets []CountBucket `json:"buckets"`
}

// CountMeta contains metadata for B19 count responses.
type CountMeta struct {
	CountedResource string    `json:"counted_resource"`
	TimeField       string    `json:"time_field"`
	AsOf            time.Time `json:"as_of"`
}

// CountResponse names the B19 count schema for Swagger.
type CountResponse struct {
	Data CountData `json:"data" binding:"required"`
	Meta CountMeta `json:"meta" binding:"required"`
}

// CountGroupResponse names the B19 group_by count schema for Swagger.
type CountGroupResponse struct {
	Data CountGroupData `json:"data" binding:"required"`
	Meta CountMeta      `json:"meta" binding:"required"`
}

// getLatestArticles godoc
// @Summary List latest Articles
// @Description Returns Articles ordered newest first. Optional from sets the starting publication date. No to filter is supported because latest and trending are continuously updating feeds.
// @Tags Articles
// @Security BackendAPIKey
// @Produce json
// @Param q query string false "Optional fuzzy semantic query; matches meaning, not exact keywords. For specific filtering, combine tags, entities, and regions. score_threshold is optional and recommended for better precision." maxlength(2048)
// @Param from query string false "Inclusive UTC publication-date lower bound, YYYY-MM-DD. No to parameter: latest and trending are continuously updating feeds." format(date)
// @Param score_threshold query number false "Optional semantic relevance threshold; recommended with q for better precision." minimum(0) maximum(0.999)
// @Param content_type query string false "Filter by one supported content type. Omit to leave content type unrestricted." Enums(announcement,blog,documentation,event_information,financial_report,government_report,job,legal_case,legislation_and_regulation,news,offering,podcast,procurement,repository,research,sec_filing)
// @Param sources query []string false "Source UUIDs to include (CSV)." collectionFormat(csv)
// @Param exclude_sources query []string false "Source UUIDs to exclude (CSV)." collectionFormat(csv)
// @Param domains query []string false "Source domains to include (CSV)." collectionFormat(csv)
// @Param exclude_domains query []string false "Source domains to exclude (CSV)." collectionFormat(csv)
// @Param authors query []string false "Author text filters (CSV)." collectionFormat(csv)
// @Param categories query []string false "Category values (CSV)." collectionFormat(csv)
// @Param exclude_categories query []string false "Excluded category values (CSV)." collectionFormat(csv)
// @Param regions query []string false "Region values (CSV)." collectionFormat(csv)
// @Param entities query []string false "Entity values (CSV)." collectionFormat(csv)
// @Param sentiments query []string false "Sentiment values (CSV)." collectionFormat(csv)
// @Param tags query []string false "Normalized tag terms (CSV)." collectionFormat(csv)
// @Param language query string false "Optional two-letter ISO 639-1 language code to include (for example, en, es, zh). Stored language must exactly match this value." example(en)
// @Param full_content query bool false "Request available body content. Availability does not grant republication, redistribution, archival, training, or other downstream rights; preserve the canonical URL and follow the Third-Party Content and Attribution Policy." default(false)
// @Param limit query int false "Maximum records per page. Default 20, max 100." default(20) minimum(1) maximum(100)
// @Param cursor query string false "Opaque continuation token from pagination.next_cursor. Send it unchanged."
// @Success 200 {object} ArticleCollectionResponse
// @Failure 400 {object} ErrorResponse "Invalid parameters"
// @Failure 500 {object} ErrorResponse "Service unavailable"
// @ID getLatestArticles
// @Router /articles/latest [get]
func (r *Configuration) getLatestArticles(c *gin.Context) {
	var params articleFeedParams
	filters, page_req, err := extractBeanFiltersAndPage(r, c, &params)
	if err != nil {
		writeError(c, err)
		return
	}
	page_out, err := r.DB.QueryLatestBeans(c.Request.Context(), *filters, *page_req, db.BEAN_COLUMNS_WITH_SUMMARY)
	if err != nil {
		writeError(c, utils.NewAPIError(utils.API_ERROR_DB_ERROR, API_ERROR_MSG_OUR_BAD))
		return
	}
	writeCollection(c, toArticleDocuments(page_out.Items), page_req.Limit, page_out.NextCursor)
}

// getTrendingArticles godoc
// @Summary List trending Articles
// @Description Returns attention-ranked Articles with trend metrics when available. Optional from sets the starting publication date. No to filter is supported because latest and trending are continuously updating feeds.
// @Tags Articles
// @Security BackendAPIKey
// @Produce json
// @Param q query string false "Optional fuzzy semantic query; matches meaning, not exact keywords. For specific filtering, combine tags, entities, and regions. score_threshold is optional and recommended for better precision." maxlength(2048)
// @Param from query string false "Inclusive UTC publication-date lower bound, YYYY-MM-DD. No to parameter: latest and trending are continuously updating feeds." format(date)
// @Param score_threshold query number false "Optional semantic relevance threshold; recommended with q for better precision." minimum(0) maximum(0.999)
// @Param content_type query string false "Filter by one supported content type. Omit to leave content type unrestricted." Enums(announcement,blog,documentation,event_information,financial_report,government_report,job,legal_case,legislation_and_regulation,news,offering,podcast,procurement,repository,research,sec_filing)
// @Param sources query []string false "Source UUIDs to include (CSV)." collectionFormat(csv)
// @Param exclude_sources query []string false "Source UUIDs to exclude (CSV)." collectionFormat(csv)
// @Param domains query []string false "Source domains to include (CSV)." collectionFormat(csv)
// @Param exclude_domains query []string false "Source domains to exclude (CSV)." collectionFormat(csv)
// @Param authors query []string false "Author text filters (CSV)." collectionFormat(csv)
// @Param categories query []string false "Category values (CSV)." collectionFormat(csv)
// @Param exclude_categories query []string false "Excluded category values (CSV)." collectionFormat(csv)
// @Param regions query []string false "Region values (CSV)." collectionFormat(csv)
// @Param entities query []string false "Entity values (CSV)." collectionFormat(csv)
// @Param sentiments query []string false "Sentiment values (CSV)." collectionFormat(csv)
// @Param tags query []string false "Normalized tag terms (CSV)." collectionFormat(csv)
// @Param language query string false "Optional two-letter ISO 639-1 language code to include (for example, en, es, zh). Stored language must exactly match this value." example(en)
// @Param full_content query bool false "Request available body content. Availability does not grant republication, redistribution, archival, training, or other downstream rights; preserve the canonical URL and follow the Third-Party Content and Attribution Policy." default(false)
// @Param limit query int false "Maximum records per page. Default 20, max 100." default(20) minimum(1) maximum(100)
// @Param cursor query string false "Opaque continuation token from pagination.next_cursor. Send it unchanged."
// @Success 200 {object} ArticleCollectionResponse
// @Failure 400 {object} ErrorResponse "Invalid parameters"
// @Failure 500 {object} ErrorResponse "Service unavailable"
// @ID getTrendingArticles
// @Router /articles/trending [get]
func (r *Configuration) getTrendingArticles(c *gin.Context) {
	var params articleFeedParams
	filters, page_req, err := extractBeanFiltersAndPage(r, c, &params)
	if err != nil {
		writeError(c, err)
		return
	}
	filters.ObservedFrom = params.From
	page_out, err := r.DB.QueryTrendingBeans(c.Request.Context(), *filters, *page_req, db.BEAN_COLUMNS_WITH_TREND)
	if err != nil {
		writeError(c, utils.NewAPIError(utils.API_ERROR_DB_ERROR, API_ERROR_MSG_OUR_BAD))
		return
	}
	writeCollection(c, toArticleDocuments(page_out.Items), page_req.Limit, page_out.NextCursor)
}

// getTopHeadlines is the B04 GET /news/top-headlines target scaffold.
// Primary difference between getTrendingArticles and getTopHeadlines is the window of time (last 48 hours) and content type (news).
// getTopHeadlines is always fixed within the last 48 hours and `news` content type. The returned news are created and trending in the last 48 hours.
// The result excludes content unless explicitly requested.
// getTopHeadlines godoc
// @Summary List top headlines
// @Description Returns news headlines from the recent 48-hour window. content_type and date bounds are not accepted.
// @Tags Articles
// @Security BackendAPIKey
// @Produce json
// @Param q query string false "Optional relevance query. score_threshold is optional and recommended for better precision." maxlength(2048)
// @Param score_threshold query number false "Optional semantic relevance threshold; recommended with q for better precision." minimum(0) maximum(0.999)
// @Param sources query []string false "Source UUIDs to include (CSV)." collectionFormat(csv)
// @Param exclude_sources query []string false "Source UUIDs to exclude (CSV)." collectionFormat(csv)
// @Param domains query []string false "Source domains to include (CSV)." collectionFormat(csv)
// @Param exclude_domains query []string false "Source domains to exclude (CSV)." collectionFormat(csv)
// @Param authors query []string false "Author text filters (CSV)." collectionFormat(csv)
// @Param categories query []string false "Category values (CSV)." collectionFormat(csv)
// @Param exclude_categories query []string false "Excluded category values (CSV)." collectionFormat(csv)
// @Param regions query []string false "Region values (CSV)." collectionFormat(csv)
// @Param entities query []string false "Entity values (CSV)." collectionFormat(csv)
// @Param sentiments query []string false "Sentiment values (CSV)." collectionFormat(csv)
// @Param tags query []string false "Normalized tag terms (CSV)." collectionFormat(csv)
// @Param language query string false "Optional two-letter ISO 639-1 language code to include (for example, en, es, zh). Stored language must exactly match this value." example(en)
// @Param full_content query bool false "Request available body content. Availability does not grant republication, redistribution, archival, training, or other downstream rights; preserve the canonical URL and follow the Third-Party Content and Attribution Policy." default(false)
// @Param limit query int false "Maximum records per page. Default 20, max 100." default(20) minimum(1) maximum(100)
// @Param cursor query string false "Opaque continuation token from pagination.next_cursor. Send it unchanged."
// @Success 200 {object} ArticleCollectionResponse
// @Failure 400 {object} ErrorResponse "Invalid parameters"
// @Failure 500 {object} ErrorResponse "Service unavailable"
// @ID getTopHeadlines
// @Router /news/top-headlines [get]
func (r *Configuration) getTopHeadlines(c *gin.Context) {
	if c.Request.URL.Query().Has("from") {
		writeError(c, utils.NewAPIError(utils.API_ERROR_INVALID_REQUEST, API_ERROR_MSG_UNSUPPORTED_QUERY_PARAMETER+"from"))
		return
	}
	var params articleFeedParams
	filters, page_req, err := extractBeanFiltersAndPage(r, c, &params)
	if err != nil {
		writeError(c, err)
		return
	}
	filters.CreatedFrom = time.Now().AddDate(0, 0, -2)
	filters.ObservedFrom = time.Now().AddDate(0, 0, -2)

	page_out, err := r.DB.QueryTrendingBeans(c.Request.Context(), *filters, *page_req, db.BEAN_COLUMNS_WITH_HEADLINE)
	if err != nil {
		writeError(c, utils.NewAPIError(utils.API_ERROR_DB_ERROR, API_ERROR_MSG_OUR_BAD))
		return
	}
	writeCollection(c, toArticleDocuments(page_out.Items), page_req.Limit, page_out.NextCursor)
}

// getArticle godoc
// @Summary Get an Article
// @Description Returns one Article selected by UUID. Set full_content=true to request available body content. Availability does not grant republication, redistribution, archival, training, or other downstream rights; preserve the canonical URL and follow the Third-Party Content and Attribution Policy.
// @Tags Articles
// @Security BackendAPIKey
// @Produce json
// @Param id path string true "Article UUID." format(uuid)
// @Param full_content query bool false "Request available body content. Availability does not grant republication, redistribution, archival, training, or other downstream rights; preserve the canonical URL and follow the Third-Party Content and Attribution Policy." default(false)
// @Success 200 {object} ArticleDetailResponse
// @Failure 400 {object} ErrorResponse "Invalid parameters"
// @Failure 500 {object} ErrorResponse "Service unavailable"
// @Failure 404 {object} ErrorResponse "Article not found"
// @ID getArticle
// @Router /articles/{id} [get]
func (r *Configuration) getArticle(c *gin.Context) {
	var params articleDetailParams
	if err := params.shouldBind(c); err != nil {
		writeError(c, err)
		return
	}
	bean, err := r.DB.GetBean(c.Request.Context(), params.ID, params.FullContent)
	if err != nil {
		writeError(c, err)
		return
	}
	writeDetail(c, *toArticleDetail(&bean))
}

// getSimilarArticles godoc
// @Summary List related Articles
// @Description Returns related Articles for an Article UUID, ordered newest first. It is not a relevance-ranked search route.
// @Tags Articles
// @Security BackendAPIKey
// @Produce json
// @Param id path string true "Article UUID." format(uuid)
// @Param content_type query string false "Filter by one supported content type. Omit to leave content type unrestricted." Enums(announcement,blog,documentation,event_information,financial_report,government_report,job,legal_case,legislation_and_regulation,news,offering,podcast,procurement,repository,research,sec_filing)
// @Param sources query []string false "Source UUIDs to include (CSV)." collectionFormat(csv)
// @Param exclude_sources query []string false "Source UUIDs to exclude (CSV)." collectionFormat(csv)
// @Param domains query []string false "Source domains to include (CSV)." collectionFormat(csv)
// @Param exclude_domains query []string false "Source domains to exclude (CSV)." collectionFormat(csv)
// @Param authors query []string false "Author text filters (CSV)." collectionFormat(csv)
// @Param categories query []string false "Category values (CSV)." collectionFormat(csv)
// @Param exclude_categories query []string false "Excluded category values (CSV)." collectionFormat(csv)
// @Param regions query []string false "Region values (CSV)." collectionFormat(csv)
// @Param entities query []string false "Entity values (CSV)." collectionFormat(csv)
// @Param sentiments query []string false "Sentiment values (CSV)." collectionFormat(csv)
// @Param tags query []string false "Normalized tag terms (CSV)." collectionFormat(csv)
// @Param language query string false "Optional two-letter ISO 639-1 language code to include (for example, en, es, zh). Stored language must exactly match this value." example(en)
// @Param from query string false "UTC lower timestamp bound." format(date)
// @Param to query string false "UTC upper timestamp bound." format(date)
// @Param full_content query bool false "Request available body content. Availability does not grant republication, redistribution, archival, training, or other downstream rights; preserve the canonical URL and follow the Third-Party Content and Attribution Policy." default(false)
// @Param limit query int false "Maximum records per page. Default 20, max 100." default(20) minimum(1) maximum(100)
// @Param cursor query string false "Opaque continuation token from pagination.next_cursor. Send it unchanged."
// @Success 200 {object} ArticleCollectionResponse
// @Failure 400 {object} ErrorResponse "Invalid parameters"
// @Failure 500 {object} ErrorResponse "Service unavailable"
// @Failure 404 {object} ErrorResponse "Article not found"
// @ID getSimilarArticles
// @Router /articles/{id}/similar [get]
func (r *Configuration) getSimilarArticles(c *gin.Context) {
	var params linkedArticlesParams
	filters, page_req, err := extractBeanFiltersAndPage(r, c, &params)
	if err != nil {
		writeError(c, err)
		return
	}

	page_out, err := r.DB.QuerySimilarBeans(c.Request.Context(), params.ID, *filters, *page_req, db.BEAN_COLUMNS_WITH_SUMMARY)
	if err != nil {
		writeError(c, err)
		return
	}
	writeCollection(c, toArticleDocuments(page_out.Items), page_req.Limit, page_out.NextCursor)
}

// getArticleMentions godoc
// @Summary List Article mentions
// @Description Returns external platform or forum observations for an Article UUID, ordered by observation time.
// @Tags Articles
// @Security BackendAPIKey
// @Produce json
// @Param id path string true "Article UUID." format(uuid)
// @Param platforms query []string false "Mention platforms (CSV)." collectionFormat(csv)
// @Param forums query []string false "Mention forums (CSV)." collectionFormat(csv)
// @Param from query string false "UTC lower observation timestamp." format(date)
// @Param to query string false "UTC upper observation timestamp." format(date)
// @Param limit query int false "Maximum records per page. Default 20, max 100." default(20) minimum(1) maximum(100)
// @Param cursor query string false "Opaque continuation token from pagination.next_cursor. Send it unchanged."
// @Success 200 {object} MentionCollectionResponse
// @Failure 400 {object} ErrorResponse "Invalid parameters"
// @Failure 500 {object} ErrorResponse "Service unavailable"
// @Failure 404 {object} ErrorResponse "Article not found"
// @ID getArticleMentions
// @Router /articles/{id}/mentions [get]
func (r *Configuration) getArticleMentions(c *gin.Context) {
	var params articleMentionsParams
	if err := params.shouldBind(c); err != nil {
		writeError(c, err)
		return
	}
	page_req, err := params.createPageRequest(c, r)
	if err != nil {
		writeError(c, err)
		return
	}
	filters, err := params.createFilters(c, r)
	if err != nil {
		writeError(c, err)
		return
	}
	page_out, err := r.DB.QueryMentions(c.Request.Context(), params.ID, *filters, *page_req)
	if err != nil {
		writeError(c, err)
		return
	}
	writeCollection(c, toMentionDocuments(page_out.Items), page_req.Limit, page_out.NextCursor)
}

// getLatestNews godoc
// @Summary List latest News
// @Description Returns Articles ordered newest first. Optional from sets the starting publication date. No to filter is supported because latest and trending are continuously updating feeds.
// @Description Only news Articles are returned.
// @Tags Articles
// @Security BackendAPIKey
// @Produce json
// @Param q query string false "Optional fuzzy semantic query; matches meaning, not exact keywords. For specific filtering, combine tags, entities, and regions. score_threshold is optional and recommended for better precision." maxlength(2048)
// @Param from query string false "Inclusive UTC publication-date lower bound, YYYY-MM-DD. No to parameter: latest and trending are continuously updating feeds." format(date)
// @Param score_threshold query number false "Optional semantic relevance threshold; recommended with q for better precision." minimum(0) maximum(0.999)
// @Param sources query []string false "Source UUIDs to include (CSV)." collectionFormat(csv)
// @Param exclude_sources query []string false "Source UUIDs to exclude (CSV)." collectionFormat(csv)
// @Param domains query []string false "Source domains to include (CSV)." collectionFormat(csv)
// @Param exclude_domains query []string false "Source domains to exclude (CSV)." collectionFormat(csv)
// @Param authors query []string false "Author text filters (CSV)." collectionFormat(csv)
// @Param categories query []string false "Category values (CSV)." collectionFormat(csv)
// @Param exclude_categories query []string false "Excluded category values (CSV)." collectionFormat(csv)
// @Param regions query []string false "Region values (CSV)." collectionFormat(csv)
// @Param entities query []string false "Entity values (CSV)." collectionFormat(csv)
// @Param sentiments query []string false "Sentiment values (CSV)." collectionFormat(csv)
// @Param tags query []string false "Normalized tag terms (CSV)." collectionFormat(csv)
// @Param language query string false "Optional two-letter ISO 639-1 language code to include (for example, en, es, zh). Stored language must exactly match this value." example(en)
// @Param full_content query bool false "Request available body content. Availability does not grant republication, redistribution, archival, training, or other downstream rights; preserve the canonical URL and follow the Third-Party Content and Attribution Policy." default(false)
// @Param limit query int false "Maximum records per page. Default 20, max 100." default(20) minimum(1) maximum(100)
// @Param cursor query string false "Opaque continuation token from pagination.next_cursor. Send it unchanged."
// @Success 200 {object} ArticleCollectionResponse
// @Failure 400 {object} ErrorResponse "Invalid parameters"
// @Failure 500 {object} ErrorResponse "Service unavailable"
// @ID getLatestNews
// @Router /news/latest [get]
func (r *Configuration) getLatestNews(c *gin.Context) {
	r.getLatestArticles(c)
}

// getTrendingNews godoc
// @Summary List trending News
// @Description Returns attention-ranked Articles with trend metrics when available. Optional from sets the starting publication date. No to filter is supported because latest and trending are continuously updating feeds.
// @Description Only news Articles are returned.
// @Tags Articles
// @Security BackendAPIKey
// @Produce json
// @Param q query string false "Optional fuzzy semantic query; matches meaning, not exact keywords. For specific filtering, combine tags, entities, and regions. score_threshold is optional and recommended for better precision." maxlength(2048)
// @Param from query string false "Inclusive UTC publication-date lower bound, YYYY-MM-DD. No to parameter: latest and trending are continuously updating feeds." format(date)
// @Param score_threshold query number false "Optional semantic relevance threshold; recommended with q for better precision." minimum(0) maximum(0.999)
// @Param sources query []string false "Source UUIDs to include (CSV)." collectionFormat(csv)
// @Param exclude_sources query []string false "Source UUIDs to exclude (CSV)." collectionFormat(csv)
// @Param domains query []string false "Source domains to include (CSV)." collectionFormat(csv)
// @Param exclude_domains query []string false "Source domains to exclude (CSV)." collectionFormat(csv)
// @Param authors query []string false "Author text filters (CSV)." collectionFormat(csv)
// @Param categories query []string false "Category values (CSV)." collectionFormat(csv)
// @Param exclude_categories query []string false "Excluded category values (CSV)." collectionFormat(csv)
// @Param regions query []string false "Region values (CSV)." collectionFormat(csv)
// @Param entities query []string false "Entity values (CSV)." collectionFormat(csv)
// @Param sentiments query []string false "Sentiment values (CSV)." collectionFormat(csv)
// @Param tags query []string false "Normalized tag terms (CSV)." collectionFormat(csv)
// @Param language query string false "Optional two-letter ISO 639-1 language code to include (for example, en, es, zh). Stored language must exactly match this value." example(en)
// @Param full_content query bool false "Request available body content. Availability does not grant republication, redistribution, archival, training, or other downstream rights; preserve the canonical URL and follow the Third-Party Content and Attribution Policy." default(false)
// @Param limit query int false "Maximum records per page. Default 20, max 100." default(20) minimum(1) maximum(100)
// @Param cursor query string false "Opaque continuation token from pagination.next_cursor. Send it unchanged."
// @Success 200 {object} ArticleCollectionResponse
// @Failure 400 {object} ErrorResponse "Invalid parameters"
// @Failure 500 {object} ErrorResponse "Service unavailable"
// @ID getTrendingNews
// @Router /news/trending [get]
func (r *Configuration) getTrendingNews(c *gin.Context) {
	r.getTrendingArticles(c)
}
