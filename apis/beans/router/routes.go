// @title 			Beans Search API
// @version 		1.0
// @description Beans helps applications discover current public information, focus retrieval with supported controls, and consume structured results.
// @description Use Beans for research assistants, monitoring features, application workflows, and scheduled services through REST or MCP. News is one capability alongside broader public-information discovery. Beans returns citable Articles, Source metadata, attention-ranked collections, related source material, external Article mentions, and normalized filter discovery. Coverage, availability, and update timing vary by source and record; they do not imply source endorsement or unrestricted content rights.
// @description All Cafecito products are currently available as free tier. When paid services are introduced, applicable pricing, billing, renewal, cancellation, refund, tax, and additional contract terms will be presented before purchase.
// @description Collections return `{data, pagination, meta}`. pagination contains `limit`, `num_results` (this page only), and `next_cursor`. Empty collections return HTTP 200 with `data: []`. Missing detail resources return HTTP 404. Errors return `{ "error": { "code", "message" } }`.
// @description General search requires q and limit. Article feeds support content-type and metadata filters. Precision depends on each route’s supported controls; semantic matching is imperfect and can miss relevant material or return irrelevant results. Available fields vary by record. Invalid documented values return HTTP 400; undocumented parameters may be ignored.
// @description Public clients send Authorization: Bearer <api-key>.
// @schemes 		https
// @termsOfService https://cafecito.tech/docs/terms-of-use/
// @contact.name 	Project Cafecito
// @contact.url  	https://cafecito.tech
// @contact.email 	support@cafecito.tech
// @securityDefinitions.apikey BackendAPIKey
// @in header
// @name X-API-KEY

package router

import (
	// "fmt" // Legacy route validation dependency.
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"github.com/soumitsalman/cafecito-api-platform/apis/beans/db"
	"github.com/soumitsalman/cafecito-api-platform/apis/beans/search"
	utils "github.com/soumitsalman/cafecito-api-platform/apis/shared"
	"github.com/soumitsalman/cafecito-api-platform/apis/shared/embedding"

	swaggerFiles "github.com/swaggo/files"
	ginSwagger "github.com/swaggo/gin-swagger"
)

const (
	MIN_WINDOW              = 1
	DEFAULT_WINDOW          = 7 // DAYS
	DEFAULT_SCORE_THRESHOLD = 0.5
	DEFAULT_LIMIT           = 20
	MAX_LIMIT               = 100
)

const (
	API_ERROR_MSG_OUR_BAD                     = "Our bad, please try again later."
	API_ERROR_MSG_ITEM_NOT_FOUND              = "Item with this ID not found."
	API_ERROR_MSG_SCORE_THRESHOLD_REQUIRED    = "score_threshold>0 is required when q is provided."
	API_ERROR_MSG_UNSUPPORTED_QUERY_PARAMETER = "Unknown or unsupported query parameter: "
)

type Configuration struct {
	DB           *db.PGSack
	Embedder     embedding.Embedder
	APIKeys      map[string]string
	SearchEngine *search.SearchEngine
}

type beanCollectionParams interface {
	bindableParams
	createPageRequest(c *gin.Context, r *Configuration) (*db.PageRequest, error)
	createFilters(c *gin.Context, r *Configuration) (*db.BeanFilters, error)
}

// createPageRequest creates a PageRequest for db from given pagination params and validates the cursor.
func (p *paginationParams) createPageRequest(c *gin.Context, config *Configuration) (*db.PageRequest, error) {
	if p.Limit == 0 {
		p.Limit = DEFAULT_LIMIT
	}
	cursor, err := db.DecodeCursor(p.Cursor)
	if err != nil {
		return nil, utils.NewAPIError(utils.API_ERROR_INVALID_REQUEST, err.Error())
	}
	return &db.PageRequest{Limit: p.Limit, Cursor: cursor}, nil
}

func (p *articleFilters) createFilters(c *gin.Context, r *Configuration) (*db.BeanFilters, error) {
	filters := db.BeanFilters{
		Kind:              strings.ToLower(p.ContentType),
		Sources:           p.Sources,
		ExcludeSources:    p.ExcludeSources,
		Domains:           utils.NormalizeTexts(p.Domains),
		ExcludeDomains:    utils.NormalizeTexts(p.ExcludeDomains),
		Authors:           p.Authors,
		Tags:              p.Tags,
		Categories:        utils.NormalizeTags(p.Categories),
		ExcludeCategories: utils.NormalizeTags(p.ExcludeCategories),
		Sentiments:        utils.NormalizeTags(p.Sentiments),
		Entities:          utils.NormalizeTags(p.Entities),
		Regions:           utils.NormalizeTags(p.Regions),
		FullContent:       p.FullContent,
	}
	language := utils.NormalizeText(p.Language)
	if language != "" {
		filters.Languages = []string{language}
	}
	return &filters, nil
}

func (p *linkedArticlesParams) createFilters(c *gin.Context, r *Configuration) (*db.BeanFilters, error) {
	filters, _ := p.articleFilters.createFilters(c, r)
	filters.CreatedFrom = p.From
	filters.CreatedTo = utils.NormalizeEndOfDay(p.To)
	return filters, nil
}

func (p *vectorFilters) attachToFilters(c *gin.Context, config *Configuration, filters *db.BeanFilters) error {
	if q := prepareQuery(p.Q, filters.Entities, filters.Regions); q != "" {
		if len(filters.Entities) > 0 || len(filters.Regions) > 0 {
			q = fmt.Sprintf("%s | keywords: %s", q, strings.Join(append(filters.Entities, filters.Regions...), ", "))
		}
		filters.Embedding = config.Embedder.EmbedQuery(c.Request.Context(), q)
		if len(filters.Embedding) == 0 {
			return utils.NewAPIError(utils.API_ERROR_EMBEDDING_ERROR, API_ERROR_MSG_OUR_BAD)
		}
		if p.ScoreThreshold > 0 {
			distance := (1 - p.ScoreThreshold) * 2
			filters.Distance = distance
		}
	}
	return nil
}

// writeCollection writes a typed collection envelope as JSON, or compact text when requested.
func writeCollection[T any](c *gin.Context, items []T, limit int, next_cursor *db.Cursor) {
	if items == nil {
		items = []T{}
	}
	response := CollectionResponse[T]{
		Data:       items,
		Pagination: Pagination{Limit: limit, NumResults: len(items)},
		Meta:       ResponseMeta{AsOf: time.Now().UTC()},
	}
	if next_cursor != nil {
		if cur, err := next_cursor.Encode(); err == nil {
			response.Pagination.NextCursor = &cur
		}
	}
	c.JSON(http.StatusOK, response)
}

// writeDetail writes a typed detail envelope as JSON, or compact text when requested.
func writeDetail[T any](c *gin.Context, item T) {
	c.JSON(http.StatusOK, DetailResponse[T]{Data: item})
}

// writeError writes an APIError to the response.
// Uses InternalServerError for DB, Embedding, Encoding errors and default cases
func writeError(c *gin.Context, err error) {
	status := http.StatusInternalServerError
	body := ErrorBody{Code: utils.API_ERROR_UNCATEGORIZED, Message: err.Error()}
	if errors.Is(err, db.NonExistentIDError) {
		body.Code = utils.API_ERROR_NOT_FOUND
		body.Message = API_ERROR_MSG_ITEM_NOT_FOUND
	} else if errors.Is(err, db.DBError) {
		body.Code = utils.API_ERROR_DB_ERROR
		body.Message = API_ERROR_MSG_OUR_BAD
	} else if api_err, ok := err.(utils.APIError); ok {
		body.Code = api_err.Code
		body.Message = api_err.Message
		switch api_err.Code {
		case utils.API_ERROR_INVALID_REQUEST:
			status = http.StatusBadRequest
		case utils.API_ERROR_NOT_FOUND:
			status = http.StatusNotFound
		case utils.API_ERROR_UNAUTHORIZED:
			status = http.StatusUnauthorized
		}
	}
	c.AbortWithStatusJSON(status, ErrorResponse{Error: body})
}

// health godoc
// @Summary Check API health
// @Description Lightweight liveness probe. No authentication required.
// @Tags Health
// @Produce json
// @Success 200 {object} HealthResponse "status alive"
// @ID healthCheck
// @Router /health [get]
func (r *Configuration) health(c *gin.Context) {
	c.JSON(http.StatusOK, HealthResponse{Status: "alive"})
}

// in routes.go — replaces the broken getBeanFiltersAndPage
func extractBeanFiltersAndPage[P beanCollectionParams](r *Configuration, c *gin.Context, p P) (*db.BeanFilters, *db.PageRequest, error) {
	if err := p.shouldBind(c); err != nil {
		return nil, nil, err
	}
	page_req, err := p.createPageRequest(c, r)
	if err != nil {
		return nil, nil, err
	}
	filters, err := p.createFilters(c, r)
	if err != nil {
		return nil, nil, err
	}
	return filters, page_req, nil
}

func NewRouter(db *db.PGSack, embedder embedding.Embedder, api_keys map[string]string, search_engine *search.SearchEngine, responseCaches ...*utils.ResponseCache) *gin.Engine {
	config := &Configuration{DB: db, Embedder: embedder, APIKeys: api_keys, SearchEngine: search_engine}

	router := gin.New()
	// JSON logs and recovery using zerolog
	router.Use(
		requestLogger,
		gin.Recovery(),
		cors.New(cors.Config{
			AllowAllOrigins:  true,
			AllowMethods:     []string{"GET", "POST", "OPTIONS"},
			AllowHeaders:     []string{"*"},
			AllowCredentials: false,
			MaxAge:           24 * time.Hour,
		}),
	)

	// Swagger / OpenAPI endpoints
	// NOTE: run `swag init` to generate docs (package `docs`) before using the UI.
	// Serve Swagger UI and point it at the generated spec in assets/docs
	router.GET("/docs/*any", ginSwagger.WrapHandler(swaggerFiles.Handler))

	router.GET("/health", config.health)

	// Authenticated group
	var responseCache *utils.ResponseCache
	if len(responseCaches) > 0 {
		responseCache = responseCaches[0]
	}
	protected := router.Group("/")
	protected.Use(config.apiKeyMiddleware)

	// GENERIC SEARCH routes
	protected.GET("/search", responseCache.Wrap(config.search))
	// protected.GET("/:content_type/search", responseCache.Wrap(config.searchByContentType))

	// TAGS discovery routes
	// protected.GET("/tags", config.getTags)
	protected.GET("/categories", responseCache.Wrap(config.getCategories))
	protected.GET("/entities", responseCache.Wrap(config.getEntities))
	protected.GET("/regions", responseCache.Wrap(config.getRegions))
	protected.GET("/sentiments", responseCache.Wrap(config.getSentiments))

	// SOURCES routes
	protected.GET("/sources", responseCache.Wrap(config.getSources))
	protected.GET("/sources/:id", responseCache.Wrap(config.getSource))

	// INDEXED NEWS routes
	inject_content_type := func(c *gin.Context) {
		q := c.Request.URL.Query()
		q.Set("content_type", "news")
		c.Request.URL.RawQuery = q.Encode()
		c.Next()
	}
	protected.GET("/news/top-headlines", inject_content_type, responseCache.Wrap(config.getTopHeadlines))
	protected.GET("/news/latest", inject_content_type, responseCache.Wrap(config.getLatestNews))
	protected.GET("/news/trending", inject_content_type, responseCache.Wrap(config.getTrendingNews))

	// INDEXED ARTICLES routes
	protected.GET("/articles/latest", responseCache.Wrap(config.getLatestArticles))
	protected.GET("/articles/trending", responseCache.Wrap(config.getTrendingArticles))
	protected.GET("/articles/:id", responseCache.Wrap(config.getArticle))
	protected.GET("/articles/:id/similar", responseCache.Wrap(config.getSimilarArticles))
	protected.GET("/articles/:id/mentions", responseCache.Wrap(config.getArticleMentions))

	// INDEXXED STORIES routes. Wildcard captures URL-like story IDs (slashes); trailing /articles is membership.
	protected.GET("/stories", responseCache.Wrap(config.getStories))
	protected.GET("/stories/:id", responseCache.Wrap(config.getStory))
	protected.GET("/stories/:id/articles", responseCache.Wrap(config.getStoryArticles))

	// preview routes. These are not part of the public API and are intended for internal use.
	// They may change without notice.
	// Exclude these from Swaggo and `beans.oas.json` generation.
	preview := protected.Group("/preview")
	preview.GET("/articles/:id/similar", config.previewGetSimilarArticles)
	preview.GET("/stories", config.previewGetStories)
	preview.GET("/stories/:id", config.previewGetStory)
	preview.GET("/stories/:id/articles", config.previewGetStoryArticles)

	return router
}

// Middleware
func (r *Configuration) apiKeyMiddleware(c *gin.Context) {
	if len(r.APIKeys) == 0 {
		c.Next()
		return
	}
	for header, expected := range r.APIKeys {
		if strings.TrimSpace(c.GetHeader(header)) == expected {
			c.Next()
			return
		}
	}
	writeError(c, utils.NewAPIError(utils.API_ERROR_UNAUTHORIZED, "Missing or invalid API key"))
}

// requestLogger logs request path, query parameters, status and latency in JSON via zerolog
func requestLogger(c *gin.Context) {
	start := time.Now()
	c.Next()

	status := c.Writer.Status()

	var evt *zerolog.Event
	if len(c.Errors) > 0 || status >= 500 {
		evt = log.Error()
	} else if status >= 400 {
		evt = log.Warn()
	} else {
		evt = log.Info()
	}
	evt.Str("module", "ROUTER").Str("method", c.Request.Method).
		Str("path", c.Request.URL.Path).
		Interface("query", c.Request.URL.Query()).
		Int("status", status).
		Float64("latency", time.Since(start).Seconds())

	if len(c.Errors) > 0 {
		evt.Str("error", c.Errors.String())
	}
	evt.Msg("incoming")
}
