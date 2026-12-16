package router

import (
	"time"

	"github.com/gin-gonic/gin"
	"github.com/soumitsalman/cafecito-api-platform/apis/beans/search"
	utils "github.com/soumitsalman/cafecito-api-platform/apis/shared"
)

type searchQueryParams struct {
	Q              string    `form:"q" binding:"required,max=2048"`
	From           time.Time `form:"from" time_format:"2006-01-02" time_utc:"true"`
	To             time.Time `form:"to" time_format:"2006-01-02" time_utc:"true"`
	IncludeDomains []string  `form:"include_domains" collection_format:"csv" binding:"max=100"`
	ExcludeDomains []string  `form:"exclude_domains" collection_format:"csv" binding:"max=100"`
	Language       string    `form:"language"`
	Regions        []string  `form:"regions" collection_format:"csv" binding:"max=100"`
	Entities       []string  `form:"entities" collection_format:"csv" binding:"max=100"`
	FullContent    bool      `form:"full_content,default=false"`
	Limit          int       `form:"limit" binding:"min=1,max=100" default:"10"`
}

type SearchCollectionResponse struct {
	Pagination Pagination            `json:"pagination" binding:"required"`
	Meta       ResponseMeta          `json:"meta" binding:"required"`
	Data       []search.SearchResult `json:"data" binding:"required"`
}

// search godoc
// @Summary Search public content
// @Description General public-information search for applications. Returns one batch of URL-identified records with available text and metadata. The content field is omitted by default; set full_content=true to request available source text. Domain, date, language, and region support varies. Entities help express query intent. No content-type filter or cursor continuation is provided; pagination.next_cursor is always null.
// @Tags Search
// @Security BackendAPIKey
// @Produce json
// @Param q query string true "Search text." maxlength(2048)
// @Param from query string false "Publication-date lower bound, YYYY-MM-DD." format(date)
// @Param to query string false "Publication-date upper bound, YYYY-MM-DD." format(date)
// @Param include_domains query []string false "Included domains (CSV), where supported." collectionFormat(csv)
// @Param exclude_domains query []string false "Excluded domains (CSV), where supported." collectionFormat(csv)
// @Param language query string false "Language hint; support varies by provider."
// @Param regions query []string false "Region hints (CSV); may be interpreted as a country or location." collectionFormat(csv)
// @Param entities query []string false "Entity terms (CSV) that help express query intent; not strict entity filtering." collectionFormat(csv)
// @Param full_content query bool false "Include available source text in content. Defaults to false, which omits content; content is also omitted when unavailable." default(false)
// @Param limit query int true "Required maximum records in this batch, 1 to 100. Send explicitly." minimum(1) maximum(100)
// @Success 200 {object} SearchCollectionResponse
// @Failure 400 {object} ErrorResponse "Invalid parameters"
// @Failure 500 {object} ErrorResponse "Service unavailable"
// @ID searchContent
// @Router /search [get]
func (config *Configuration) search(c *gin.Context) {
	var p searchQueryParams
	if err := c.ShouldBindQuery(&p); err != nil {
		writeError(c, utils.NewAPIError(utils.API_ERROR_INVALID_REQUEST, "invalid query parameters"))
		return
	}

	params := search.SearchParams{
		Query:          prepareQuery(p.Q, p.Entities, p.Regions),
		From:           p.From,
		To:             utils.NormalizeEndOfDay(p.To),
		IncludeDomains: p.IncludeDomains,
		ExcludeDomains: p.ExcludeDomains,
		Language:       utils.NormalizeText(p.Language),
		Regions:        utils.NormalizeTexts(p.Regions),
		Limit:          p.Limit,
	}
	if params.Query == "" {
		writeError(c, utils.NewAPIError(utils.API_ERROR_INVALID_REQUEST, "q is required"))
		return
	}
	if !params.From.IsZero() && !params.To.IsZero() && params.To.Before(params.From) {
		writeError(c, utils.NewAPIError(utils.API_ERROR_INVALID_REQUEST, "to must not precede from"))
		return
	}

	results, err := config.SearchEngine.Search(c.Request.Context(), params)
	if err != nil {
		writeError(c, utils.NewAPIError(utils.API_ERROR_UNCATEGORIZED, "search failed"))
		return
	}
	if !p.FullContent {
		for i := range results {
			results[i].Content = ""
		}
	}
	writeCollection(c, results, params.Limit, nil)

}
