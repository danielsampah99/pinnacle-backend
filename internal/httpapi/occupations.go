package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"pinnacle-backend/internal/db"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type OccupationRepository interface {
	CreateOccupation(context.Context, db.CreateOccupationParams) (uuid.UUID, error)
	GetOccupationByID(context.Context, uuid.UUID) (db.GetOccupationByIDRow, error)
	ListActiveOccupations(context.Context) ([]db.ListActiveOccupationsRow, error)
	ListInfiniteActiveOccupations(context.Context, uuid.NullUUID) ([]db.ListInfiniteActiveOccupationsRow, error)
	UpdateOccupation(context.Context, db.UpdateOccupationParams) (uuid.UUID, error)
	DeleteOccupation(context.Context, db.DeleteOccupationParams) (uuid.UUID, error)
}

type occupationHandler struct {
	logger     *slog.Logger
	repository OccupationRepository
	cache      SystemSetupsCache
}

type OccupationListQuery struct {
	Cursor *uuid.UUID `form:"cursor" format:"uuid"`
	All    bool       `form:"all"`
}

type OccupationRequest struct {
	Name        string  `json:"name" binding:"required,min=2,max=255" example:"Accountant"`
	Category    *string `json:"category,omitempty" binding:"omitnil,max=255" example:"Finance"`
	Description *string `json:"description,omitempty" binding:"omitnil,max=1000" example:"Prepares and reviews financial records."`
} // @name OccupationRequest

type OccupationListItem struct {
	ID          uuid.UUID `json:"id" format:"uuid"`
	Name        string    `json:"name" example:"Accountant"`
	Category    *string   `json:"category,omitempty" example:"Finance"`
	Description *string   `json:"description,omitempty" example:"Prepares and reviews financial records."`
} // @name OccupationListItem

type OccupationListResponse struct {
	Data       []OccupationListItem `json:"data"`
	NextCursor *uuid.UUID           `json:"nextCursor,omitempty" format:"uuid"`
	HasMore    bool                 `json:"hasMore"`
} // @name OccupationListResponse

type OccupationIDResponse struct {
	ID uuid.UUID `json:"id" format:"uuid"`
} // @name OccupationIDResponse

type OccupationResponse struct {
	ID          uuid.UUID  `json:"id" format:"uuid"`
	Name        string     `json:"name" example:"Accountant"`
	Category    *string    `json:"category,omitempty" example:"Finance"`
	Description *string    `json:"description,omitempty" example:"Prepares and reviews financial records."`
	CreatedAt   time.Time  `json:"createdAt" format:"date-time"`
	CreatedBy   *string    `json:"createdBy,omitempty" example:"Ada Lovelace"`
	UpdatedAt   *time.Time `json:"updatedAt,omitzero" format:"date-time"`
	UpdatedBy   *string    `json:"updatedBy,omitzero" example:"Ada Lovelace"`
} // @name OccupationResponse

const allOccupationsCacheKey = "occupations:all"

func RegisterOccupationRoutes(router *gin.Engine, logger *slog.Logger, repository OccupationRepository, cache SystemSetupsCache, requireSession gin.HandlerFunc) {
	handler := occupationHandler{logger: logger, repository: repository, cache: cache}
	occupations := router.Group("/api/v1/occupations")
	occupations.Use(requireSession)
	occupations.POST("", handler.createOccupation)
	occupations.GET("", handler.listOccupations)
	occupations.GET("/:id", handler.getOccupationByID)
	occupations.PUT("/:id", handler.updateOccupation)
	occupations.DELETE("/:id", handler.deleteOccupation)
}

// createOccupation documents creation of an occupation catalogue entry.
// @Summary Create an occupation
// @Description Creates an active occupation catalogue entry.
// @ID createOccupation
// @Tags Occupations
// @Accept json
// @Produce json
// @Param request body OccupationRequest true "Occupation details"
// @Security SessionCookie
// @Success 201 {object} OccupationIDResponse "The occupation was created and its resource URI is returned in Location."
// @Failure 400 {object} errorResponse "Malformed JSON, unknown fields, or invalid occupation fields."
// @Failure 401 {object} errorResponse "The session is missing, invalid, expired, or revoked."
// @Failure 403 {object} errorResponse "The account must change its password before accessing this route."
// @Failure 413 {object} errorResponse "The JSON request body exceeds the 1 MiB limit."
// @Failure 415 {object} errorResponse "The request Content-Type must be application/json."
// @Failure 500 {object} errorResponse "The occupation could not be created because of an internal error."
// @Router /api/v1/occupations [post]
func (h occupationHandler) createOccupation(c *gin.Context) {
	var request OccupationRequest
	if !bindJSON(c, &request) {
		return
	}

	user, ok := getCurrentUser(c)
	if !ok {
		c.JSON(http.StatusInternalServerError, errorResponse{Error: "could not identify authenticated user"})
		return
	}

	var category sql.NullString
	if request.Category != nil {
		category = sql.NullString{String: *request.Category, Valid: true}
	}

	id, err := h.repository.CreateOccupation(c.Request.Context(), db.CreateOccupationParams{
		Name:        request.Name,
		Category:    category,
		Description: request.Description,
		CreatedBy:   uuid.NullUUID{UUID: user.ID, Valid: true},
	})
	if err != nil {
		handleApiError(c, h.logger, err, "occupation", "")
		return
	}

	h.invalidateAllOccupationsCache(c.Request.Context())
	c.Header("Location", "/api/v1/occupations/"+id.String())
	c.JSON(http.StatusCreated, OccupationIDResponse{ID: id})
}

// listOccupations documents full-list and cursor-paginated occupation queries.
// @Summary List occupations
// @Description Returns active occupations ordered by id cursor. The default response contains up to 100 records.
// @ID listOccupations
// @Tags Occupations
// @Produce json
// @Param all query bool false "Return the complete active occupation collection."
// @Param cursor query string false "Last occupation ID from the previous page." format(uuid)
// @Security SessionCookie
// @Success 200 {object} OccupationListResponse "The active occupation collection and optional continuation cursor."
// @Failure 400 {object} errorResponse "The query parameters are invalid."
// @Failure 401 {object} errorResponse "The session is missing, invalid, expired, or revoked."
// @Failure 403 {object} errorResponse "The account must change its password before accessing this route."
// @Failure 500 {object} errorResponse "The occupations could not be retrieved because of an internal error."
// @Router /api/v1/occupations [get]
func (h occupationHandler) listOccupations(c *gin.Context) {
	var query OccupationListQuery
	if err := c.ShouldBindQuery(&query); err != nil {
		c.JSON(http.StatusBadRequest, errorResponse{Error: "invalid occupation list query"})
		return
	}

	ctx := c.Request.Context()
	response := OccupationListResponse{Data: make([]OccupationListItem, 0)}
	if query.All {
		if cached, found := h.readAllOccupationsCache(ctx); found {
			c.JSON(http.StatusOK, cached)
			return
		}

		rows, err := h.repository.ListActiveOccupations(ctx)
		if err != nil {
			handleApiError(c, h.logger, err, "occupations", "")
			return
		}
		for _, row := range rows {
			var category *string
			if row.Category.Valid {
				category = &row.Category.String
			}
			response.Data = append(response.Data, OccupationListItem{
				ID: row.ID, Name: row.Name, Category: category, Description: row.Description,
			})
		}
		h.writeAllOccupationsCache(ctx, response)
	} else {
		var cursorID uuid.NullUUID
		if query.Cursor != nil {
			cursorID = uuid.NullUUID{UUID: *query.Cursor, Valid: true}
		}

		rows, err := h.repository.ListInfiniteActiveOccupations(ctx, cursorID)
		if err != nil {
			handleApiError(c, h.logger, err, "occupations", "")
			return
		}
		for _, row := range rows {
			var category *string
			if row.Category.Valid {
				category = &row.Category.String
			}
			response.Data = append(response.Data, OccupationListItem{
				ID: row.ID, Name: row.Name, Category: category, Description: row.Description,
			})
		}
		if len(response.Data) > systemSetupsMaxPageSize {
			response.Data = response.Data[:systemSetupsMaxPageSize]
			response.HasMore = true
			response.NextCursor = &response.Data[len(response.Data)-1].ID
		}
	}

	c.JSON(http.StatusOK, response)
}

// getOccupationByID documents retrieval of one active occupation.
// @Summary Get an occupation
// @Description Returns one active occupation, including creator and updater names when available.
// @ID getOccupationByID
// @Tags Occupations
// @Produce json
// @Param id path string true "Occupation ID" format(uuid)
// @Security SessionCookie
// @Success 200 {object} OccupationResponse "The requested occupation."
// @Failure 400 {object} errorResponse "The path parameter is not a valid UUID."
// @Failure 401 {object} errorResponse "The session is missing, invalid, expired, or revoked."
// @Failure 403 {object} errorResponse "The account must change its password before accessing this route."
// @Failure 404 {object} errorResponse "No active occupation exists with this ID."
// @Failure 500 {object} errorResponse "The occupation could not be retrieved because of an internal error."
// @Router /api/v1/occupations/{id} [get]
func (h occupationHandler) getOccupationByID(c *gin.Context) {

	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, errorResponse{Error: "id must be a valid UUID"})
		return
	}

	row, err := h.repository.GetOccupationByID(c.Request.Context(), id)
	if err != nil {
		handleApiError(c, h.logger, err, "occupation", "")
		return
	}

	var category *string
	if row.Category.Valid {
		category = &row.Category.String
	}

	c.JSON(http.StatusOK, OccupationResponse{
		ID: row.ID, Name: row.Name, Category: category, Description: row.Description,
		CreatedAt: row.CreatedAt, CreatedBy: row.CreatedByName,
		UpdatedAt: nullableTime(row.UpdatedAt), UpdatedBy: row.UpdatedByName,
	})
}

// updateOccupation documents full replacement of an active occupation's editable fields.
// @Summary Update an occupation
// @Description Replaces the active occupation's name, category, and description.
// @ID updateOccupation
// @Tags Occupations
// @Accept json
// @Produce json
// @Param id path string true "Occupation ID" format(uuid)
// @Param request body OccupationRequest true "Replacement occupation details"
// @Security SessionCookie
// @Success 200 {object} OccupationIDResponse "The occupation was updated."
// @Failure 400 {object} errorResponse "Malformed JSON, unknown fields, invalid path ID, or invalid occupation fields."
// @Failure 401 {object} errorResponse "The session is missing, invalid, expired, or revoked."
// @Failure 403 {object} errorResponse "The account must change its password before accessing this route."
// @Failure 404 {object} errorResponse "No active occupation exists with this ID."
// @Failure 413 {object} errorResponse "The JSON request body exceeds the 1 MiB limit."
// @Failure 415 {object} errorResponse "The request Content-Type must be application/json."
// @Failure 500 {object} errorResponse "The occupation could not be updated because of an internal error."
// @Router /api/v1/occupations/{id} [put]
func (h occupationHandler) updateOccupation(c *gin.Context) {

	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, errorResponse{Error: "id must be a valid UUID"})
		return
	}

	var request OccupationRequest
	if !bindJSON(c, &request) {
		return
	}

	if request.Category != nil {
		category := strings.TrimSpace(*request.Category)
		if category == "" {
			request.Category = nil
		} else {
			request.Category = &category
		}
	}

	user, ok := getCurrentUser(c)
	if !ok {
		c.JSON(http.StatusInternalServerError, errorResponse{Error: "could not identify authenticated user"})
		return
	}

	var category sql.NullString
	if request.Category != nil {
		category = sql.NullString{String: *request.Category, Valid: true}
	}

	updatedID, err := h.repository.UpdateOccupation(c.Request.Context(), db.UpdateOccupationParams{
		ID: id, Name: request.Name, Category: category, Description: request.Description,
		UpdatedBy: uuid.NullUUID{UUID: user.ID, Valid: true},
	})
	if err != nil {
		handleApiError(c, h.logger, err, "occupation", "")
		return
	}

	h.invalidateAllOccupationsCache(c.Request.Context())
	c.JSON(http.StatusOK, OccupationIDResponse{ID: updatedID})
}

// deleteOccupation documents soft deletion of an active occupation.
// @Summary Delete an occupation
// @Description Deletes the active occupation.
// @ID deleteOccupation
// @Tags Occupations
// @Produce json
// @Param id path string true "Occupation ID" format(uuid)
// @Security SessionCookie
// @Success 204 "The occupation was deleted."
// @Failure 400 {object} errorResponse "The path parameter is not a valid UUID."
// @Failure 401 {object} errorResponse "The session is missing, invalid, expired, or revoked."
// @Failure 403 {object} errorResponse "The account must change its password before accessing this route."
// @Failure 404 {object} errorResponse "No active occupation exists with this ID."
// @Failure 500 {object} errorResponse "The occupation could not be deleted because of an internal error."
// @Router /api/v1/occupations/{id} [delete]
func (h occupationHandler) deleteOccupation(c *gin.Context) {

	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, errorResponse{Error: "id must be a valid UUID"})
		return
	}

	user, ok := getCurrentUser(c)
	if !ok {
		c.JSON(http.StatusInternalServerError, errorResponse{Error: "could not identify authenticated user"})
		return
	}

	if _, err := h.repository.DeleteOccupation(c.Request.Context(), db.DeleteOccupationParams{
		ID: id, DeletedBy: uuid.NullUUID{UUID: user.ID, Valid: true},
	}); err != nil {
		handleApiError(c, h.logger, err, "occupation", "")
		return
	}

	h.invalidateAllOccupationsCache(c.Request.Context())
	c.Status(http.StatusNoContent)
}

func (h occupationHandler) readAllOccupationsCache(ctx context.Context) (OccupationListResponse, bool) {
	if h.cache == nil {
		return OccupationListResponse{}, false
	}

	cached, found, err := h.cache.Get(ctx, allOccupationsCacheKey)
	if err != nil {
		h.logger.WarnContext(ctx, "read active occupations list cache", "error", err)
		return OccupationListResponse{}, false
	}
	if !found {
		return OccupationListResponse{}, false
	}

	var response OccupationListResponse
	if err := json.Unmarshal([]byte(cached), &response); err != nil {
		h.logger.WarnContext(ctx, "decode active occupations list cache", "cache_key", allOccupationsCacheKey, "error", err)
		h.invalidateAllOccupationsCache(ctx)
		return OccupationListResponse{}, false
	}
	if response.Data == nil || response.NextCursor != nil || response.HasMore {
		h.logger.WarnContext(ctx, "incomplete active occupations list cache", "cache_key", allOccupationsCacheKey)
		h.invalidateAllOccupationsCache(ctx)
		return OccupationListResponse{}, false
	}

	return response, true
}

func (h occupationHandler) writeAllOccupationsCache(ctx context.Context, response OccupationListResponse) {
	if h.cache == nil {
		return
	}

	encoded, err := json.Marshal(response)
	if err != nil {
		h.logger.WarnContext(ctx, "encode active occupations list cache", "error", err)
		return
	}
	if err := h.cache.Set(ctx, allOccupationsCacheKey, string(encoded), systemSetupsCacheTTL); err != nil {
		h.logger.WarnContext(ctx, "write active occupations list cache", "error", err)
	}
}

func (h occupationHandler) invalidateAllOccupationsCache(ctx context.Context) {
	if h.cache == nil {
		return
	}
	if err := h.cache.Delete(ctx, allOccupationsCacheKey); err != nil {
		h.logger.WarnContext(ctx, "delete active occupations list cache", "cache_key", allOccupationsCacheKey, "error", err)
	}
}
