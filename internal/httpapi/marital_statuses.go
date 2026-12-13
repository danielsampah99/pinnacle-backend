package httpapi

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"pinnacle-backend/internal/db"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type MaritalStatusRepository interface {
	CreateMaritalStatus(context.Context, db.CreateMaritalStatusParams) (uuid.UUID, error)
	GetMaritalStatusByID(context.Context, uuid.UUID) (db.GetMaritalStatusByIDRow, error)
	ListActiveMaritalStatuses(context.Context) ([]db.ListActiveMaritalStatusesRow, error)
	UpdateMaritalStatus(context.Context, db.UpdateMaritalStatusParams) (uuid.UUID, error)
	DeleteMaritalStatus(context.Context, db.DeleteMaritalStatusParams) (uuid.UUID, error)
}

type maritalStatusHandler struct {
	logger     *slog.Logger
	repository MaritalStatusRepository
	cache      SystemSetupsCache
}

type MaritalStatusRequest struct {
	Name        string  `json:"name" binding:"required,min=2,max=255" example:"Married"`
	Description *string `json:"description,omitempty" binding:"omitnil,max=1000" example:"A person who is married."`
} // @name MaritalStatusRequest

type MaritalStatusListItem struct {
	ID          uuid.UUID `json:"id" format:"uuid"`
	Name        string    `json:"name" example:"Married"`
	Description *string   `json:"description,omitempty" example:"A person who is married."`
} // @name MaritalStatusListItem

type MaritalStatusListResponse struct {
	Data []MaritalStatusListItem `json:"data"`
} // @name MaritalStatusListResponse

type MaritalStatusIDResponse struct {
	ID uuid.UUID `json:"id" format:"uuid"`
} // @name MaritalStatusIDResponse

type MaritalStatusResponse struct {
	ID          uuid.UUID  `json:"id" format:"uuid"`
	Name        string     `json:"name" example:"Married"`
	Description *string    `json:"description,omitempty" example:"A person who is married."`
	CreatedAt   time.Time  `json:"createdAt" format:"date-time"`
	CreatedBy   *string    `json:"createdBy,omitempty" example:"Ada Lovelace"`
	UpdatedAt   *time.Time `json:"updatedAt,omitzero" format:"date-time"`
	UpdatedBy   *string    `json:"updatedBy,omitzero" example:"Ada Lovelace"`
} // @name MaritalStatusResponse

const allMaritalStatusesCacheKey = "marital_statuses:all"

func RegisterMaritalStatusRoutes(router *gin.Engine, logger *slog.Logger, repository MaritalStatusRepository, cache SystemSetupsCache, requireSession gin.HandlerFunc) {
	handler := maritalStatusHandler{logger: logger, repository: repository, cache: cache}
	maritalStatuses := router.Group("/api/v1/marital-statuses")
	maritalStatuses.Use(requireSession)
	maritalStatuses.POST("", handler.createMaritalStatus)
	maritalStatuses.GET("", handler.listMaritalStatuses)
	maritalStatuses.GET("/:id", handler.getMaritalStatusByID)
	maritalStatuses.PUT("/:id", handler.updateMaritalStatus)
	maritalStatuses.DELETE("/:id", handler.deleteMaritalStatus)
}

// createMaritalStatus documents creation of a marital-status.
// @Summary Create a marital status
// @Description Creates an active marital status.
// @ID createMaritalStatus
// @Tags Marital Statuses
// @Accept json
// @Produce json
// @Param request body MaritalStatusRequest true "Marital status details"
// @Security SessionCookie
// @Success 201 {object} MaritalStatusIDResponse "The marital status was created and its resource URI is returned in Location."
// @Failure 400 {object} errorResponse "Malformed JSON, unknown fields, or invalid marital status fields."
// @Failure 401 {object} errorResponse "The session is missing, invalid, expired, or revoked."
// @Failure 403 {object} errorResponse "The account must change its password before accessing this route."
// @Failure 413 {object} errorResponse "The JSON request body exceeds the 1 MiB limit."
// @Failure 415 {object} errorResponse "The request Content-Type must be application/json."
// @Failure 500 {object} errorResponse "The marital status could not be created because of an internal error."
// @Router /api/v1/marital-statuses [post]
func (h maritalStatusHandler) createMaritalStatus(c *gin.Context) {
	var request MaritalStatusRequest
	if !bindJSON(c, &request) {
		return
	}

	user, ok := getCurrentUser(c)
	if !ok {
		c.JSON(http.StatusInternalServerError, errorResponse{Error: "could not identify authenticated user"})
		return
	}

	id, err := h.repository.CreateMaritalStatus(c.Request.Context(), db.CreateMaritalStatusParams{
		Name: request.Name, Description: request.Description,
		CreatedBy: uuid.NullUUID{UUID: user.ID, Valid: true},
	})
	if err != nil {
		handleApiError(c, h.logger, err, "marital status", "")
		return
	}

	h.invalidateAllMaritalStatusesCache(c.Request.Context())
	c.Header("Location", "/api/v1/marital-statuses/"+id.String())
	c.JSON(http.StatusCreated, MaritalStatusIDResponse{ID: id})
}

// listMaritalStatuses documents full-list and cursor-paginated marital-status queries.
// @Summary List marital statuses
// @Description Returns active marital statuses.
// @ID listMaritalStatuses
// @Tags Marital Statuses
// @Produce json
// @Security SessionCookie
// @Success 200 {object} MaritalStatusListResponse "The active marital statuses and optional continuation cursor."
// @Failure 400 {object} errorResponse "The query parameters are invalid."
// @Failure 401 {object} errorResponse "The session is missing, invalid, expired, or revoked."
// @Failure 403 {object} errorResponse "The account must change its password before accessing this route."
// @Failure 500 {object} errorResponse "The marital statuses could not be retrieved because of an internal error."
// @Router /api/v1/marital-statuses [get]
func (h maritalStatusHandler) listMaritalStatuses(c *gin.Context) {

	ctx := c.Request.Context()
	response := MaritalStatusListResponse{Data: make([]MaritalStatusListItem, 0)}

	if cached, found := h.readAllMaritalStatusesCache(ctx); found {
		c.JSON(http.StatusOK, cached)
		return
	}

	rows, err := h.repository.ListActiveMaritalStatuses(ctx)
	if err != nil {
		handleApiError(c, h.logger, err, "marital statuses", "")
		return
	}
	for _, row := range rows {
		response.Data = append(response.Data, MaritalStatusListItem{ID: row.ID, Name: row.Name, Description: row.Description})
	}
	h.writeAllMaritalStatusesCache(ctx, response)

	c.JSON(http.StatusOK, response)
}

// getMaritalStatusByID documents retrieval of one active marital status.
// @Summary Get a marital status
// @Description Returns one active marital status, including creator and updater display names when available.
// @ID getMaritalStatusByID
// @Tags Marital Statuses
// @Produce json
// @Param id path string true "Marital status UUID" format(uuid)
// @Security SessionCookie
// @Success 200 {object} MaritalStatusResponse "The requested marital status."
// @Failure 400 {object} errorResponse "The path parameter is not a valid UUID."
// @Failure 401 {object} errorResponse "The session is missing, invalid, expired, or revoked."
// @Failure 403 {object} errorResponse "The account must change its password before accessing this route."
// @Failure 404 {object} errorResponse "No active marital status exists with this ID."
// @Failure 500 {object} errorResponse "The marital status could not be retrieved because of an internal error."
// @Router /api/v1/marital-statuses/{id} [get]
func (h maritalStatusHandler) getMaritalStatusByID(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, errorResponse{Error: "id must be a valid UUID"})
		return
	}

	row, err := h.repository.GetMaritalStatusByID(c.Request.Context(), id)
	if err != nil {
		handleApiError(c, h.logger, err, "marital status", "")
		return
	}

	c.JSON(http.StatusOK, MaritalStatusResponse{
		ID: row.ID, Name: row.Name, Description: row.Description,
		CreatedAt: row.CreatedAt, CreatedBy: row.CreatedByName,
		UpdatedAt: nullableTime(row.UpdatedAt), UpdatedBy: row.UpdatedByName,
	})
}

// updateMaritalStatus documents full replacement of an active marital status.
// @Summary Update a marital status
// @Description Replaces the active marital status's name and description. The authenticated session supplies the updater audit value.
// @ID updateMaritalStatus
// @Tags Marital Statuses
// @Accept json
// @Produce json
// @Param id path string true "Marital status UUID" format(uuid)
// @Param request body MaritalStatusRequest true "Replacement marital status details"
// @Security SessionCookie
// @Success 200 {object} MaritalStatusIDResponse "The marital status was updated."
// @Failure 400 {object} errorResponse "Malformed JSON, unknown fields, invalid path UUID, or invalid marital status fields."
// @Failure 401 {object} errorResponse "The session is missing, invalid, expired, or revoked."
// @Failure 403 {object} errorResponse "The account must change its password before accessing this route."
// @Failure 404 {object} errorResponse "No active marital status exists with this ID."
// @Failure 413 {object} errorResponse "The JSON request body exceeds the 1 MiB limit."
// @Failure 415 {object} errorResponse "The request Content-Type must be application/json."
// @Failure 500 {object} errorResponse "The marital status could not be updated because of an internal error."
// @Router /api/v1/marital-statuses/{id} [put]
func (h maritalStatusHandler) updateMaritalStatus(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, errorResponse{Error: "id must be a valid uuid"})
		return
	}

	var request MaritalStatusRequest
	if !bindJSON(c, &request) {
		return
	}

	user, ok := getCurrentUser(c)
	if !ok {
		c.JSON(http.StatusInternalServerError, errorResponse{Error: "could not identify authenticated user"})
		return
	}

	updatedID, err := h.repository.UpdateMaritalStatus(c.Request.Context(), db.UpdateMaritalStatusParams{
		ID: id, Name: request.Name, Description: request.Description,
		UpdatedBy: uuid.NullUUID{UUID: user.ID, Valid: true},
	})
	if err != nil {
		handleApiError(c, h.logger, err, "marital status", "")
		return
	}

	h.invalidateAllMaritalStatusesCache(c.Request.Context())
	c.JSON(http.StatusOK, MaritalStatusIDResponse{ID: updatedID})
}

// deleteMaritalStatus documents soft deletion of an active marital status.
// @Summary Delete a marital status
// @Description Soft-deletes the active marital status; the record remains in the database and is excluded from active reads.
// @ID deleteMaritalStatus
// @Tags Marital Statuses
// @Produce json
// @Param id path string true "Marital status UUID" format(uuid)
// @Security SessionCookie
// @Success 204 "The marital status was deleted."
// @Failure 400 {object} errorResponse "The path parameter is not a valid UUID."
// @Failure 401 {object} errorResponse "The session is missing, invalid, expired, or revoked."
// @Failure 403 {object} errorResponse "The account must change its password before accessing this route."
// @Failure 404 {object} errorResponse "No active marital status exists with this ID."
// @Failure 500 {object} errorResponse "The marital status could not be deleted because of an internal error."
// @Router /api/v1/marital-statuses/{id} [delete]
func (h maritalStatusHandler) deleteMaritalStatus(c *gin.Context) {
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

	if _, err := h.repository.DeleteMaritalStatus(c.Request.Context(), db.DeleteMaritalStatusParams{
		ID: id, DeletedBy: uuid.NullUUID{UUID: user.ID, Valid: true},
	}); err != nil {
		handleApiError(c, h.logger, err, "marital status", "")
		return
	}

	h.invalidateAllMaritalStatusesCache(c.Request.Context())
	c.Status(http.StatusNoContent)
}

func (h maritalStatusHandler) readAllMaritalStatusesCache(ctx context.Context) (MaritalStatusListResponse, bool) {
	if h.cache == nil {
		return MaritalStatusListResponse{}, false
	}

	cached, found, err := h.cache.Get(ctx, allMaritalStatusesCacheKey)
	if err != nil {
		h.logger.WarnContext(ctx, "read active marital statuses list cache", "error", err)
		return MaritalStatusListResponse{}, false
	}
	if !found {
		return MaritalStatusListResponse{}, false
	}

	var response MaritalStatusListResponse
	if err := json.Unmarshal([]byte(cached), &response); err != nil {
		h.logger.WarnContext(ctx, "decode active marital statuses list cache", "cache_key", allMaritalStatusesCacheKey, "error", err)
		h.invalidateAllMaritalStatusesCache(ctx)
		return MaritalStatusListResponse{}, false
	}

	return response, true
}

func (h maritalStatusHandler) writeAllMaritalStatusesCache(ctx context.Context, response MaritalStatusListResponse) {
	if h.cache == nil {
		return
	}

	encoded, err := json.Marshal(response)
	if err != nil {
		h.logger.WarnContext(ctx, "encode active marital statuses list cache", "error", err)
		return
	}
	if err := h.cache.Set(ctx, allMaritalStatusesCacheKey, string(encoded), systemSetupsCacheTTL); err != nil {
		h.logger.WarnContext(ctx, "write active marital statuses list cache", "error", err)
	}
}

func (h maritalStatusHandler) invalidateAllMaritalStatusesCache(ctx context.Context) {
	if h.cache == nil {
		return
	}
	if err := h.cache.Delete(ctx, allMaritalStatusesCacheKey); err != nil {
		h.logger.WarnContext(ctx, "delete active marital statuses list cache", "cache_key", allMaritalStatusesCacheKey, "error", err)
	}
}
