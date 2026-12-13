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

type IDCardTypeRepository interface {
	CreateIDCardType(context.Context, db.CreateIDCardTypeParams) (uuid.UUID, error)
	GetIDCardTypeByID(context.Context, uuid.UUID) (db.GetIDCardTypeByIDRow, error)
	ListActiveIDCardTypes(context.Context) ([]db.ListActiveIDCardTypesRow, error)
	UpdateIDCardType(context.Context, db.UpdateIDCardTypeParams) (uuid.UUID, error)
	DeleteIDCardType(context.Context, db.DeleteIDCardTypeParams) (uuid.UUID, error)
}

type idCardTypeHandler struct {
	logger     *slog.Logger
	repository IDCardTypeRepository
	cache      SystemSetupsCache
}

type IDCardTypeRequest struct {
	Name        string  `json:"name" binding:"required,min=2,max=255" example:"Passport"`
	Description *string `json:"description,omitempty" binding:"omitnil,max=1000" example:"A government-issued travel document."`
} // @name IDCardTypeRequest

type IDCardTypeListItem struct {
	ID          uuid.UUID `json:"id" format:"uuid"`
	Name        string    `json:"name" example:"Passport"`
	Description *string   `json:"description,omitempty" example:"A government-issued travel document."`
} // @name IDCardTypeListItem

type IDCardTypeListResponse struct {
	Data []IDCardTypeListItem `json:"data"`
} // @name IDCardTypeListResponse

type IDCardTypeIDResponse struct {
	ID uuid.UUID `json:"id" format:"uuid"`
} // @name IDCardTypeIDResponse

type IDCardTypeResponse struct {
	ID          uuid.UUID  `json:"id" format:"uuid"`
	Name        string     `json:"name" example:"Passport"`
	Description *string    `json:"description,omitempty" example:"A government-issued travel document."`
	CreatedAt   time.Time  `json:"createdAt" format:"date-time"`
	CreatedBy   *string    `json:"createdBy,omitempty" example:"Ada Lovelace"`
	UpdatedAt   *time.Time `json:"updatedAt,omitzero" format:"date-time"`
	UpdatedBy   *string    `json:"updatedBy,omitzero" example:"Ada Lovelace"`
} // @name IDCardTypeResponse

const allIDCardTypesCacheKey = "id-card-types:all"

func RegisterIDCardTypeRoutes(router *gin.Engine, logger *slog.Logger, repository IDCardTypeRepository, cache SystemSetupsCache, requireSession gin.HandlerFunc) {
	handler := idCardTypeHandler{logger: logger, repository: repository, cache: cache}
	idCardTypes := router.Group("/api/v1/id-card-types")
	idCardTypes.Use(requireSession)
	idCardTypes.POST("", handler.createIDCardType)
	idCardTypes.GET("", handler.listIDCardTypes)
	idCardTypes.GET("/:id", handler.getIDCardTypeByID)
	idCardTypes.PUT("/:id", handler.updateIDCardType)
	idCardTypes.DELETE("/:id", handler.deleteIDCardType)
}

// createIDCardType documents creation of an ID-card type.
// @Summary Create an ID-card type
// @Description Creates an active ID-card type.
// @ID createIDCardType
// @Tags ID Card Types
// @Accept json
// @Produce json
// @Param request body IDCardTypeRequest true "ID-card type details"
// @Security SessionCookie
// @Success 201 {object} IDCardTypeIDResponse "The ID-card type was created and its resource URI is returned in Location."
// @Failure 400 {object} errorResponse "Malformed JSON, unknown fields, or invalid ID-card type fields."
// @Failure 401 {object} errorResponse "The session is missing, invalid, expired, or revoked."
// @Failure 403 {object} errorResponse "The account must change its password before accessing this route."
// @Failure 413 {object} errorResponse "The JSON request body exceeds the 1 MiB limit."
// @Failure 415 {object} errorResponse "The request Content-Type must be application/json."
// @Failure 500 {object} errorResponse "The ID-card type could not be created because of an internal error."
// @Router /api/v1/id-card-types [post]
func (h idCardTypeHandler) createIDCardType(c *gin.Context) {
	var request IDCardTypeRequest
	if !bindJSON(c, &request) {
		return
	}

	user, ok := getCurrentUser(c)
	if !ok {
		c.JSON(http.StatusInternalServerError, errorResponse{Error: "could not identify authenticated user"})
		return
	}

	id, err := h.repository.CreateIDCardType(c.Request.Context(), db.CreateIDCardTypeParams{
		Name: request.Name, Description: request.Description,
		CreatedBy: uuid.NullUUID{UUID: user.ID, Valid: true},
	})
	if err != nil {
		handleApiError(c, h.logger, err, "ID-card type", "")
		return
	}

	h.invalidateAllIDCardTypesCache(c.Request.Context())
	c.Header("Location", "/api/v1/id-card-types/"+id.String())
	c.JSON(http.StatusCreated, IDCardTypeIDResponse{ID: id})
}

// listIDCardTypes documents full-list and cursor-paginated ID-card type queries.
// @Summary List ID-card types
// @Description Returns active ID-card types ordered by UUIDv7 cursor. The default response contains up to 100 records; set `all=true` to return the complete active collection.
// @ID listIDCardTypes
// @Tags ID Card Types
// @Produce json
// @Param all query bool false "Return the complete active ID-card type collection."
// @Param cursor query string false "Last ID-card type ID from the previous page." format(uuid)
// @Security SessionCookie
// @Success 200 {object} IDCardTypeListResponse "The active ID-card types and optional continuation cursor."
// @Failure 400 {object} errorResponse "The query parameters are invalid."
// @Failure 401 {object} errorResponse "The session is missing, invalid, expired, or revoked."
// @Failure 403 {object} errorResponse "The account must change its password before accessing this route."
// @Failure 500 {object} errorResponse "The ID-card types could not be retrieved because of an internal error."
// @Router /api/v1/id-card-types [get]
func (h idCardTypeHandler) listIDCardTypes(c *gin.Context) {

	ctx := c.Request.Context()
	response := IDCardTypeListResponse{Data: make([]IDCardTypeListItem, 0)}

	if cached, found := h.readAllIDCardTypesCache(ctx); found {
		c.JSON(http.StatusOK, cached)
		return
	}

	rows, err := h.repository.ListActiveIDCardTypes(ctx)
	if err != nil {
		handleApiError(c, h.logger, err, "ID-card types", "")
		return
	}

	for _, row := range rows {
		response.Data = append(response.Data, IDCardTypeListItem{ID: row.ID, Name: row.Name, Description: row.Description})
	}

	h.writeAllIDCardTypesCache(ctx, response)

	c.JSON(http.StatusOK, response)
}

// getIDCardTypeByID documents retrieval of one active ID-card type.
// @Summary Get an ID-card type
// @Description Returns one active ID-card type, including creator and updater display names when available.
// @ID getIDCardTypeByID
// @Tags ID Card Types
// @Produce json
// @Param id path string true "ID-card type id" format(uuid)
// @Security SessionCookie
// @Success 200 {object} IDCardTypeResponse "The requested ID-card type."
// @Failure 400 {object} errorResponse "The path parameter is not a valid UUID."
// @Failure 401 {object} errorResponse "The session is missing, invalid, expired, or revoked."
// @Failure 403 {object} errorResponse "The account must change its password before accessing this route."
// @Failure 404 {object} errorResponse "No active ID-card type exists with this ID."
// @Failure 500 {object} errorResponse "The ID-card type could not be retrieved because of an internal error."
// @Router /api/v1/id-card-types/{id} [get]
func (h idCardTypeHandler) getIDCardTypeByID(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, errorResponse{Error: "id must be a valid UUID"})
		return
	}

	row, err := h.repository.GetIDCardTypeByID(c.Request.Context(), id)
	if err != nil {
		handleApiError(c, h.logger, err, "ID-card type", "")
		return
	}

	c.JSON(http.StatusOK, IDCardTypeResponse{
		ID: row.ID, Name: row.Name, Description: row.Description,
		CreatedAt: row.CreatedAt, CreatedBy: row.CreatedByName,
		UpdatedAt: nullableTime(row.UpdatedAt), UpdatedBy: row.UpdatedByName,
	})
}

// updateIDCardType documents full replacement of an active ID-card type.
// @Summary Update an ID-card type
// @Description Replaces the active ID-card type's name and description.
// @ID updateIDCardType
// @Tags ID Card Types
// @Accept json
// @Produce json
// @Param id path string true "ID-card type UUID" format(uuid)
// @Param request body IDCardTypeRequest true "Replacement ID-card type details"
// @Security SessionCookie
// @Success 200 {object} IDCardTypeIDResponse "The ID-card type was updated."
// @Failure 400 {object} errorResponse "Malformed JSON, unknown fields, invalid path UUID, or invalid ID-card type fields."
// @Failure 401 {object} errorResponse "The session is missing, invalid, expired, or revoked."
// @Failure 403 {object} errorResponse "The account must change its password before accessing this route."
// @Failure 404 {object} errorResponse "No active ID-card type exists with this ID."
// @Failure 413 {object} errorResponse "The JSON request body exceeds the 1 MiB limit."
// @Failure 415 {object} errorResponse "The request Content-Type must be application/json."
// @Failure 500 {object} errorResponse "The ID-card type could not be updated because of an internal error."
// @Router /api/v1/id-card-types/{id} [put]
func (h idCardTypeHandler) updateIDCardType(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, errorResponse{Error: "id must be a valid uuid"})
		return
	}

	var request IDCardTypeRequest
	if !bindJSON(c, &request) {
		return
	}

	user, ok := getCurrentUser(c)
	if !ok {
		c.JSON(http.StatusInternalServerError, errorResponse{Error: "could not identify authenticated user"})
		return
	}

	updatedID, err := h.repository.UpdateIDCardType(c.Request.Context(), db.UpdateIDCardTypeParams{
		ID: id, Name: request.Name, Description: request.Description,
		UpdatedBy: uuid.NullUUID{UUID: user.ID, Valid: true},
	})
	if err != nil {
		handleApiError(c, h.logger, err, "ID-card type", "")
		return
	}

	h.invalidateAllIDCardTypesCache(c.Request.Context())
	c.JSON(http.StatusOK, IDCardTypeIDResponse{ID: updatedID})
}

// deleteIDCardType documents soft deletion of an active ID-card type.
// @Summary Delete an ID-card type
// @Description Soft-deletes the active ID-card type.
// @ID deleteIDCardType
// @Tags ID Card Types
// @Produce json
// @Param id path string true "ID-card type UUID" format(uuid)
// @Security SessionCookie
// @Success 204 "The ID-card type was deleted."
// @Failure 400 {object} errorResponse "The path parameter is not a valid UUID."
// @Failure 401 {object} errorResponse "The session is missing, invalid, expired, or revoked."
// @Failure 403 {object} errorResponse "The account must change its password before accessing this route."
// @Failure 404 {object} errorResponse "No active ID-card type exists with this ID."
// @Failure 500 {object} errorResponse "The ID-card type could not be deleted because of an internal error."
// @Router /api/v1/id-card-types/{id} [delete]
func (h idCardTypeHandler) deleteIDCardType(c *gin.Context) {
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

	if _, err := h.repository.DeleteIDCardType(c.Request.Context(), db.DeleteIDCardTypeParams{
		ID: id, DeletedBy: uuid.NullUUID{UUID: user.ID, Valid: true},
	}); err != nil {
		handleApiError(c, h.logger, err, "ID-card type", "")
		return
	}

	h.invalidateAllIDCardTypesCache(c.Request.Context())
	c.Status(http.StatusNoContent)
}

func (h idCardTypeHandler) readAllIDCardTypesCache(ctx context.Context) (IDCardTypeListResponse, bool) {
	if h.cache == nil {
		return IDCardTypeListResponse{}, false
	}

	cached, found, err := h.cache.Get(ctx, allIDCardTypesCacheKey)
	if err != nil {
		h.logger.WarnContext(ctx, "read active ID-card types list cache", "error", err)
		return IDCardTypeListResponse{}, false
	}

	if !found {
		return IDCardTypeListResponse{}, false
	}

	var response IDCardTypeListResponse
	if err := json.Unmarshal([]byte(cached), &response); err != nil {
		h.logger.WarnContext(ctx, "decode active ID-card types list cache", "cache_key", allIDCardTypesCacheKey, "error", err)
		h.invalidateAllIDCardTypesCache(ctx)
		return IDCardTypeListResponse{}, false
	}

	return response, true
}

func (h idCardTypeHandler) writeAllIDCardTypesCache(ctx context.Context, response IDCardTypeListResponse) {
	if h.cache == nil {
		return
	}

	encoded, err := json.Marshal(response)
	if err != nil {
		h.logger.WarnContext(ctx, "encode active ID-card types list cache", "error", err)
		return
	}
	if err := h.cache.Set(ctx, allIDCardTypesCacheKey, string(encoded), systemSetupsCacheTTL); err != nil {
		h.logger.WarnContext(ctx, "write active ID-card types list cache", "error", err)
	}
}

func (h idCardTypeHandler) invalidateAllIDCardTypesCache(ctx context.Context) {
	if h.cache == nil {
		return
	}
	if err := h.cache.Delete(ctx, allIDCardTypesCacheKey); err != nil {
		h.logger.WarnContext(ctx, "delete active ID-card types list cache", "cache_key", allIDCardTypesCacheKey, "error", err)
	}
}
