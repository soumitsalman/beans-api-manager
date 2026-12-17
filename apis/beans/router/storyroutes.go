package router

import (
	"fmt"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/soumitsalman/cafecito-api-platform/apis/beans/db"
	utils "github.com/soumitsalman/cafecito-api-platform/apis/shared"
	datautils "github.com/soumitsalman/data-utils"
)

// storySearchParams is the B09 GET /stories target request.
type storySearchParams struct {
	articleFilters
	vectorFilters
	MinArticleCount int       `form:"min_article_count,default=2" binding:"min=2"`
	From            time.Time `form:"from" time_format:"2006-01-02" time_utc:"true" swaggertype:"string" format:"date"`
	To              time.Time `form:"to" time_format:"2006-01-02" time_utc:"true" swaggertype:"string" format:"date"`
	paginationParams
}

func (params *storySearchParams) shouldBind(c *gin.Context) error {
	if err := bindQuery(c, params); err != nil {
		return err
	}
	// if params.Q != "" && params.ScoreThreshold <= 0 {
	// 	return utils.NewAPIError(utils.API_ERROR_INVALID_REQUEST, API_ERROR_MSG_SCORE_THRESHOLD_REQUIRED)
	// }
	return nil
}

func (p *storySearchParams) createFilters(c *gin.Context, r *Configuration) (*db.ClusterFilters, error) {
	filters, _ := p.articleFilters.createFilters(c, r)
	filters.FullContent = false
	filters.CreatedFrom = p.From
	filters.CreatedTo = utils.NormalizeEndOfDay(p.To)
	if err := p.vectorFilters.attachToFilters(c, r, filters); err != nil {
		return nil, err
	}
	return &db.ClusterFilters{BeanFilters: *filters, MinBeanCount: p.MinArticleCount}, nil
}

// StoryDocument is the canonical Story payload for B09 and B10.
type StoryDocument struct {
	ID               uuid.UUID                `json:"id"`                // Canonical ID of the story
	Title            string                   `json:"title"`             // Title of a representative article
	Summary          string                   `json:"summary,omitempty"` // Summary of a representative article
	Image            string                   `json:"image,omitempty"`   // Image URL of a representative article
	FirstPublishedAt time.Time                `json:"first_published_at,omitzero" swaggertype:"string" format:"date-time"`
	LastPublishedAt  time.Time                `json:"last_published_at,omitzero" swaggertype:"string" format:"date-time"`
	ArticleCount     int                      `json:"article_count"`
	SourceCount      int                      `json:"source_count"`
	Categories       []string                 `json:"categories"`
	Regions          []string                 `json:"regions"`
	Entities         []string                 `json:"entities"`
	Tags             []string                 `json:"tags"`
	TopArticles      []ArticlePreviewDocument `json:"top_articles"`
}

// StoryLinks contains sub-resource links for B10 Story detail.
type StoryLinks struct {
	Articles string `json:"articles"`
}

func toStoryDocument(story *db.Cluster) StoryDocument {
	return StoryDocument{
		ID:               story.ID,
		Title:            story.Title.String,
		Summary:          story.Summary.String,
		Image:            story.ImageUrl.String,
		FirstPublishedAt: story.FirstCreated.Time,
		LastPublishedAt:  story.LastCreated.Time,
		ArticleCount:     story.BeansCount,
		SourceCount:      story.SourcesCount,
		Categories:       story.Categories,
		Regions:          story.Regions,
		Entities:         story.Entities,
		Tags:             concatArrays(story.Categories, story.Entities, story.Regions),
		TopArticles:      toArticlePreviewDocuments(story.TopBeans),
	}
}

func toStoryDocuments(stories []db.Cluster) []StoryDocument {
	return datautils.Transform(stories, func(story *db.Cluster) StoryDocument {
		return toStoryDocument(story)
	})
}

// StoryDetail wraps a StoryItem with detail-only links.
type StoryDetail struct {
	StoryDocument
	Links StoryLinks `json:"links"`
}

func toStoryDetail(story *db.Cluster) StoryDetail {
	return StoryDetail{
		StoryDocument: toStoryDocument(story),
		Links:         StoryLinks{Articles: fmt.Sprintf("/stories/%s/articles", story.ID)},
	}
}

// StoryDetailResponse names the Story detail schema for Swagger.
type StoryDetailResponse struct {
	Data StoryDetail `json:"data" binding:"required"`
}

// StoryCollectionResponse names the Story collection schema for Swagger.
type StoryCollectionResponse struct {
	Pagination Pagination      `json:"pagination" binding:"required"`
	Meta       ResponseMeta    `json:"meta" binding:"required"`
	Data       []StoryDocument `json:"data" binding:"required"`
}

// StoryArticleMeta contains freshness metadata for B11 Story article collections.
type StoryArticleMeta struct {
	StoryID uuid.UUID `json:"story_id"`
	AsOf    time.Time `json:"as_of"`
}

// StoryArticleCollectionResponse names the B11 Story article collection schema for Swagger.
type StoryArticleCollectionResponse struct {
	Pagination Pagination        `json:"pagination" binding:"required"`
	Meta       StoryArticleMeta  `json:"meta" binding:"required"`
	Data       []ArticleDocument `json:"data" binding:"required"`
}

func writeStoryArticles(c *gin.Context, items []ArticleDocument, limit int, next_cursor *db.Cursor, story_id uuid.UUID) {
	if items == nil {
		items = []ArticleDocument{}
	}
	response := StoryArticleCollectionResponse{
		Data:       items,
		Pagination: Pagination{Limit: limit, NumResults: len(items)},
		Meta:       StoryArticleMeta{StoryID: story_id, AsOf: time.Now().UTC()},
	}
	if next_cursor != nil {
		if cur, err := next_cursor.Encode(); err == nil {
			response.Pagination.NextCursor = &cur
		}
	}
	c.JSON(http.StatusOK, response)
}

// getStories godoc
// @Summary List Stories
// @Description Returns Stories identified by stable UUIDs. Use Story filters to narrow coverage; a Story collection does not include every member Article.
// @Tags Stories
// @Security BackendAPIKey
// @Produce json
// @Param q query string false "Optional Story relevance query." maxlength(512)
// @Param score_threshold query number false "Optional Story relevance threshold; requires q." minimum(0) maximum(0.999)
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
// @Param language query string false "Optional two-letter ISO 639-1 language code to include (for example, en, es, or zh). Stored language must exactly match this value." example(en)
// @Param min_article_count query int false "Minimum Story Article count. Default 2." default(2) minimum(2)
// @Param from query string false "UTC lower publication timestamp." format(date)
// @Param to query string false "UTC upper publication timestamp." format(date)
// @Param limit query int false "Maximum records per page. Default 20, max 100." default(20) minimum(1) maximum(100)
// @Param cursor query string false "Opaque continuation token from pagination.next_cursor. Send it unchanged."
// @Success 200 {object} StoryCollectionResponse "Story collection envelope"
// @Failure 400 {object} ErrorResponse "Invalid parameters"
// @Failure 500 {object} ErrorResponse "Service unavailable"
// @ID listStories
// @Router /stories [get]
func (r *Configuration) getStories(c *gin.Context) {
	var params storySearchParams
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

	page_out, err := r.DB.QueryClusters(c.Request.Context(), *filters, *page_req)
	if err != nil {
		writeError(c, utils.NewAPIError(utils.API_ERROR_DB_ERROR, API_ERROR_MSG_OUR_BAD))
		return
	}
	writeCollection(c, toStoryDocuments(page_out.Items), page_req.Limit, page_out.NextCursor)
}

// getStory godoc
// @Summary Get a Story
// @Description Returns one Story selected by its stable UUID, including a link to its paginated member Articles.
// @Tags Stories
// @Security BackendAPIKey
// @Produce json
// @Param id path string true "Story UUID." format(uuid)
// @Success 200 {object} StoryDetailResponse "Story detail envelope"
// @Failure 400 {object} ErrorResponse "Invalid parameters"
// @Failure 500 {object} ErrorResponse "Service unavailable"
// @Failure 404 {object} ErrorResponse "Story not found"
// @ID getStory
// @Router /stories/{id} [get]
func (r *Configuration) getStory(c *gin.Context) {
	var params itemIDParams
	if err := params.shouldBind(c); err != nil {
		writeError(c, err)
		return
	}
	story, err := r.DB.GetCluster(c.Request.Context(), params.ID, db.BeanFilters{})
	if err != nil {
		writeError(c, err)
		return
	}
	writeDetail(c, toStoryDetail(&story))
}

// getStoryArticles godoc
// @Summary List Story Articles
// @Description Returns the member Articles for one stable Story UUID. Article filters narrow the returned members.
// @Tags Stories
// @Security BackendAPIKey
// @Produce json
// @Param id path string true "Story UUID." format(uuid)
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
// @Param language query string false "Optional two-letter ISO 639-1 language code to include (for example, en, es, or zh). Stored language must exactly match this value." example(en)
// @Param from query string false "UTC lower publication timestamp." format(date)
// @Param to query string false "UTC upper publication timestamp." format(date)
// @Param full_content query bool false "Request available body content. Availability does not grant republication, redistribution, archival, training, or other downstream rights; preserve the canonical URL and follow the Third-Party Content and Attribution Policy." default(false)
// @Param limit query int false "Maximum records per page. Default 20, max 100." default(20) minimum(1) maximum(100)
// @Param cursor query string false "Opaque continuation token from pagination.next_cursor. Send it unchanged."
// @Success 200 {object} StoryArticleCollectionResponse "Story Article collection envelope"
// @Failure 400 {object} ErrorResponse "Invalid parameters"
// @Failure 500 {object} ErrorResponse "Service unavailable"
// @Failure 404 {object} ErrorResponse "Story not found"
// @ID listStoryArticles
// @Router /stories/{id}/articles [get]
func (r *Configuration) getStoryArticles(c *gin.Context) {
	var params linkedArticlesParams
	filters, page_req, err := extractBeanFiltersAndPage(r, c, &params)
	if err != nil {
		writeError(c, err)
		return
	}

	page_out, err := r.DB.QueryClusterMembers(c.Request.Context(), params.ID, *filters, *page_req, db.BEAN_COLUMNS_WITH_SUMMARY)
	if err != nil {
		writeError(c, err)
		return
	}
	writeStoryArticles(c, toArticleDocuments(page_out.Items), page_req.Limit, page_out.NextCursor, params.ID)
}
