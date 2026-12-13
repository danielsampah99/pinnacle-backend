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

type AgencyTypeRepository interface {
	CreateAgencyType(context.Context, db.CreateAgencyTypeParams) (uuid.UUID, error)
	GetAgencyTypeByID(context.Context, uuid.UUID) (db.GetAgencyTypeByIDRow, error)
	ListActiveAgencyTypes(context.Context) ([]db.ListActiveAgencyTypesRow, error)
	UpdateAgencyType(context.Context, db.UpdateAgencyTypeParams) (uuid.UUID, error)
	DeleteAgencyType(context.Context, db.DeleteAgencyTypeParams) (uuid.UUID, error)
}

type agencyTypeHandler struct {
	logger     *slog.Logger
	repository AgencyTypeRepository
	cache      SystemSetupsCache
}

type AgencyTypeRequest struct {
	Name string `json:"name" binding:"required,min=2,max=255" example:"Corporate Agent"`
	Code string `json:"code" binding:"required,max=5" example:"CORP"`
} // @name AgencyTypeRequest

type AgencyTypeListItem struct {
	ID   uuid.UUID `json:"id" format:"uuid"`
	Name string    `json:"name" example:"Corporate Agent"`
	Code string    `json:"code" example:"CORP"`
} // @name AgencyTypeListItem

type AgencyTypeListResponse struct {
	Data []AgencyTypeListItem `json:"data"`
} // @name AgencyTypeListResponse

type AgencyTypeIDResponse struct {
	ID uuid.UUID `json:"id" format:"uuid"`
} // @name AgencyTypeIDResponse

type AgencyTypeResponse struct {
	ID        uuid.UUID  `json:"id" format:"uuid"`
	Name      string     `json:"name" example:"Corporate Agent"`
	Code      string     `json:"code" example:"CORP"`
	CreatedAt time.Time  `json:"createdAt" format:"date-time"`
	CreatedBy *string    `json:"createdBy,omitempty" example:"Ada Lovelace"`
	UpdatedAt *time.Time `json:"updatedAt,omitzero" format:"date-time"`
	UpdatedBy *string    `json:"updatedBy,omitzero" example:"Ada Lovelace"`
} // @name AgencyTypeResponse

const allAgencyTypesCacheKey = "agency-types:all"

func RegisterAgencyTypeRoutes(router *gin.Engine, logger *slog.Logger, repository AgencyTypeRepository, cache SystemSetupsCache, requireSession gin.HandlerFunc) {
	handler := agencyTypeHandler{logger: logger, repository: repository, cache: cache}
	agencyTypes := router.Group("/api/v1/agency-types")
	agencyTypes.Use(requireSession)
	agencyTypes.POST("", handler.createAgencyType)
	agencyTypes.GET("", handler.listAgencyTypes)
	agencyTypes.GET("/:id", handler.getAgencyTypeByID)
	agencyTypes.PUT("/:id", handler.updateAgencyType)
	agencyTypes.DELETE("/:id", handler.deleteAgencyType)
}

// createAgencyType documents creation of an agency-type.
// @Summary Create an agency type
// @Description Creates an active agency type. Its code is required and limited to five characters.
// @ID createAgencyType
// @Tags Agency Types
// @Accept json
// @Produce json
// @Param request body AgencyTypeRequest true "Agency type details"
// @Security SessionCookie
// @Success 201 {object} AgencyTypeIDResponse "The agency type was created and its resource URI is returned in Location."
// @Failure 400 {object} errorResponse "Malformed JSON, unknown fields, or invalid agency type fields."
// @Failure 401 {object} errorResponse "The session is missing, invalid, expired, or revoked."
// @Failure 403 {object} errorResponse "The account must change its password before accessing this route."
// @Failure 413 {object} errorResponse "The JSON request body exceeds the 1 MiB limit."
// @Failure 415 {object} errorResponse "The request Content-Type must be application/json."
// @Failure 500 {object} errorResponse "The agency type could not be created because of an internal error."
// @Router /api/v1/agency-types [post]
func (h agencyTypeHandler) createAgencyType(c *gin.Context) {
	var request AgencyTypeRequest
	if !bindJSON(c, &request) {
		return
	}

	user, ok := getCurrentUser(c)
	if !ok {
		c.JSON(http.StatusInternalServerError, errorResponse{Error: "could not identify authenticated user"})
		return
	}

	id, err := h.repository.CreateAgencyType(c.Request.Context(), db.CreateAgencyTypeParams{
		Name: request.Name, Code: request.Code,
		CreatedBy: uuid.NullUUID{UUID: user.ID, Valid: true},
	})
	if err != nil {
		handleApiError(c, h.logger, err, "agency type", "")
		return
	}

	h.invalidateAllAgencyTypesCache(c.Request.Context())
	c.Header("Location", "/api/v1/agency-types/"+id.String())
	c.JSON(http.StatusCreated, AgencyTypeIDResponse{ID: id})
}

// listAgencyTypes documents full-list and cursor-paginated agency-type queries.
// @Summary List agency types
// @Description Returns active agency types ordered by UUIDv7 cursor. The default response contains up to 100 records; set `all=true` to return the complete active collection.
// @ID listAgencyTypes
// @Tags Agency Types
// @Produce json
// @Param all query bool false "Return the complete active agency type collection."
// @Param cursor query string false "Last agency type ID from the previous page." format(uuid)
// @Security SessionCookie
// @Success 200 {object} AgencyTypeListResponse "The active agency types and optional continuation cursor."
// @Failure 400 {object} errorResponse "The query parameters are invalid."
// @Failure 401 {object} errorResponse "The session is missing, invalid, expired, or revoked."
// @Failure 403 {object} errorResponse "The account must change its password before accessing this route."
// @Failure 500 {object} errorResponse "The agency types could not be retrieved because of an internal error."
// @Router /api/v1/agency-types [get]
func (h agencyTypeHandler) listAgencyTypes(c *gin.Context) {

	ctx := c.Request.Context()
	response := AgencyTypeListResponse{Data: make([]AgencyTypeListItem, 0)}

	if cached, found := h.readAllAgencyTypesCache(ctx); found {
		c.JSON(http.StatusOK, cached)
		return
	}

	rows, err := h.repository.ListActiveAgencyTypes(ctx)
	if err != nil {
		handleApiError(c, h.logger, err, "agency types", "")
		return
	}
	for _, row := range rows {
		response.Data = append(response.Data, AgencyTypeListItem{ID: row.ID, Name: row.Name, Code: row.Code})
	}
	h.writeAllAgencyTypesCache(ctx, response)

	c.JSON(http.StatusOK, response)
}

// getAgencyTypeByID documents retrieval of one active agency type.
// @Summary Get an agency type
// @Description Returns one active agency type, including creator and updater display names when available.
// @ID getAgencyTypeByID
// @Tags Agency Types
// @Produce json
// @Param id path string true "Agency type UUID" format(uuid)
// @Security SessionCookie
// @Success 200 {object} AgencyTypeResponse "The requested agency type."
// @Failure 400 {object} errorResponse "The path parameter is not a valid UUID."
// @Failure 401 {object} errorResponse "The session is missing, invalid, expired, or revoked."
// @Failure 403 {object} errorResponse "The account must change its password before accessing this route."
// @Failure 404 {object} errorResponse "No active agency type exists with this ID."
// @Failure 500 {object} errorResponse "The agency type could not be retrieved because of an internal error."
// @Router /api/v1/agency-types/{id} [get]
func (h agencyTypeHandler) getAgencyTypeByID(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, errorResponse{Error: "id must be a valid UUID"})
		return
	}

	row, err := h.repository.GetAgencyTypeByID(c.Request.Context(), id)
	if err != nil {
		handleApiError(c, h.logger, err, "agency type", "")
		return
	}

	c.JSON(http.StatusOK, AgencyTypeResponse{
		ID: row.ID, Name: row.Name, Code: row.Code,
		CreatedAt: row.CreatedAt, CreatedBy: row.CreatedByName,
		UpdatedAt: nullableTime(row.UpdatedAt), UpdatedBy: row.UpdatedByName,
	})
}

// updateAgencyType documents full replacement of an active agency type.
// @Summary Update an agency type
// @Description Replaces the active agency type's name and code. Its code remains limited to five characters; the authenticated session supplies the updater audit value.
// @ID updateAgencyType
// @Tags Agency Types
// @Accept json
// @Produce json
// @Param id path string true "Agency type UUID" format(uuid)
// @Param request body AgencyTypeRequest true "Replacement agency type details"
// @Security SessionCookie
// @Success 200 {object} AgencyTypeIDResponse "The agency type was updated."
// @Failure 400 {object} errorResponse "Malformed JSON, unknown fields, invalid path UUID, or invalid agency type fields."
// @Failure 401 {object} errorResponse "The session is missing, invalid, expired, or revoked."
// @Failure 403 {object} errorResponse "The account must change its password before accessing this route."
// @Failure 404 {object} errorResponse "No active agency type exists with this ID."
// @Failure 413 {object} errorResponse "The JSON request body exceeds the 1 MiB limit."
// @Failure 415 {object} errorResponse "The request Content-Type must be application/json."
// @Failure 500 {object} errorResponse "The agency type could not be updated because of an internal error."
// @Router /api/v1/agency-types/{id} [put]
func (h agencyTypeHandler) updateAgencyType(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, errorResponse{Error: "id must be a valid UUID"})
		return
	}

	var request AgencyTypeRequest
	if !bindJSON(c, &request) {
		return
	}

	user, ok := getCurrentUser(c)
	if !ok {
		c.JSON(http.StatusInternalServerError, errorResponse{Error: "could not identify authenticated user"})
		return
	}

	updatedID, err := h.repository.UpdateAgencyType(c.Request.Context(), db.UpdateAgencyTypeParams{
		ID: id, Name: request.Name, Code: request.Code,
		UpdatedBy: uuid.NullUUID{UUID: user.ID, Valid: true},
	})
	if err != nil {
		handleApiError(c, h.logger, err, "agency type", "")
		return
	}

	h.invalidateAllAgencyTypesCache(c.Request.Context())
	c.JSON(http.StatusOK, AgencyTypeIDResponse{ID: updatedID})
}

// deleteAgencyType documents soft deletion of an active agency type.
// @Summary Delete an agency type
// @Description Deletes the active agency type.
// @ID deleteAgencyType
// @Tags Agency Types
// @Produce json
// @Param id path string true "Agency type id" format(uuid)
// @Security SessionCookie
// @Success 204 "The agency type was deleted."
// @Failure 400 {object} errorResponse "The path parameter is not a valid UUID."
// @Failure 401 {object} errorResponse "The session is missing, invalid, expired, or revoked."
// @Failure 403 {object} errorResponse "The account must change its password before accessing this route."
// @Failure 404 {object} errorResponse "No active agency type exists with this ID."
// @Failure 500 {object} errorResponse "The agency type could not be deleted because of an internal error."
// @Router /api/v1/agency-types/{id} [delete]
func (h agencyTypeHandler) deleteAgencyType(c *gin.Context) {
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

	if _, err := h.repository.DeleteAgencyType(c.Request.Context(), db.DeleteAgencyTypeParams{
		ID: id, DeletedBy: uuid.NullUUID{UUID: user.ID, Valid: true},
	}); err != nil {
		handleApiError(c, h.logger, err, "agency type", "")
		return
	}

	h.invalidateAllAgencyTypesCache(c.Request.Context())
	c.Status(http.StatusNoContent)
}

func (h agencyTypeHandler) readAllAgencyTypesCache(ctx context.Context) (AgencyTypeListResponse, bool) {
	if h.cache == nil {
		return AgencyTypeListResponse{}, false
	}

	cached, found, err := h.cache.Get(ctx, allAgencyTypesCacheKey)
	if err != nil {
		h.logger.WarnContext(ctx, "read active agency types list cache", "error", err)
		return AgencyTypeListResponse{}, false
	}
	if !found {
		return AgencyTypeListResponse{}, false
	}

	var response AgencyTypeListResponse
	if err := json.Unmarshal([]byte(cached), &response); err != nil {
		h.logger.WarnContext(ctx, "decode active agency types list cache", "cache_key", allAgencyTypesCacheKey, "error", err)
		h.invalidateAllAgencyTypesCache(ctx)
		return AgencyTypeListResponse{}, false
	}

	return response, true
}

func (h agencyTypeHandler) writeAllAgencyTypesCache(ctx context.Context, response AgencyTypeListResponse) {
	if h.cache == nil {
		return
	}

	encoded, err := json.Marshal(response)
	if err != nil {
		h.logger.WarnContext(ctx, "encode active agency types list cache", "error", err)
		return
	}
	if err := h.cache.Set(ctx, allAgencyTypesCacheKey, string(encoded), systemSetupsCacheTTL); err != nil {
		h.logger.WarnContext(ctx, "write active agency types list cache", "error", err)
	}
}

func (h agencyTypeHandler) invalidateAllAgencyTypesCache(ctx context.Context) {
	if h.cache == nil {
		return
	}
	if err := h.cache.Delete(ctx, allAgencyTypesCacheKey); err != nil {
		h.logger.WarnContext(ctx, "delete active agency types list cache", "cache_key", allAgencyTypesCacheKey, "error", err)
	}
}
