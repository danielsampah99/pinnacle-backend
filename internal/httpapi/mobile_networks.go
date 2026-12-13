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

type MobileNetworkRepository interface {
	CreateMobileNetwork(context.Context, db.CreateMobileNetworkParams) (uuid.UUID, error)
	GetMobileNetworkByID(context.Context, uuid.UUID) (db.GetMobileNetworkByIDRow, error)
	ListActiveMobileNetworks(context.Context) ([]db.ListActiveMobileNetworksRow, error)
	UpdateMobileNetwork(context.Context, db.UpdateMobileNetworkParams) (uuid.UUID, error)
	DeleteMobileNetwork(context.Context, db.DeleteMobileNetworkParams) (uuid.UUID, error)
}

type mobileNetworkHandler struct {
	logger     *slog.Logger
	repository MobileNetworkRepository
	cache      SystemSetupsCache
}

type MobileNetworkRequest struct {
	Name        string  `json:"name" binding:"required,min=2,max=255" example:"AirtelTigo"`
	Description *string `json:"description,omitempty" binding:"omitnil,max=1000" example:"Mobile network operator."`
} // @name MobileNetworkRequest

type MobileNetworkListItem struct {
	ID          uuid.UUID `json:"id" format:"uuid"`
	Name        string    `json:"name" example:"AirtelTigo"`
	Description *string   `json:"description,omitempty" example:"Mobile network operator."`
} // @name MobileNetworkListItem

type MobileNetworkListResponse struct {
	Data       []MobileNetworkListItem `json:"data"`
	NextCursor *uuid.UUID              `json:"nextCursor,omitempty" format:"uuid"`
	HasMore    bool                    `json:"hasMore"`
} // @name MobileNetworkListResponse

type MobileNetworkIDResponse struct {
	ID uuid.UUID `json:"id" format:"uuid"`
} // @name MobileNetworkIDResponse

type MobileNetworkResponse struct {
	ID          uuid.UUID  `json:"id" format:"uuid"`
	Name        string     `json:"name" example:"AirtelTigo"`
	Description *string    `json:"description,omitempty" example:"Mobile network operator."`
	CreatedAt   time.Time  `json:"createdAt" format:"date-time"`
	CreatedBy   *string    `json:"createdBy,omitempty" example:"Ada Lovelace"`
	UpdatedAt   *time.Time `json:"updatedAt,omitzero" format:"date-time"`
	UpdatedBy   *string    `json:"updatedBy,omitzero" example:"Ada Lovelace"`
} // @name MobileNetworkResponse

const allMobileNetworksCacheKey = "mobile-networks:all"

func RegisterMobileNetworkRoutes(router *gin.Engine, logger *slog.Logger, repository MobileNetworkRepository, cache SystemSetupsCache, requireSession gin.HandlerFunc) {
	handler := mobileNetworkHandler{logger: logger, repository: repository, cache: cache}
	mobileNetworks := router.Group("/api/v1/mobile-networks")
	mobileNetworks.Use(requireSession)
	mobileNetworks.POST("", handler.createMobileNetwork)
	mobileNetworks.GET("", handler.listMobileNetworks)
	mobileNetworks.GET("/:id", handler.getMobileNetworkByID)
	mobileNetworks.PUT("/:id", handler.updateMobileNetwork)
	mobileNetworks.DELETE("/:id", handler.deleteMobileNetwork)
}

// createMobileNetwork documents creation of a mobile-network.
// @Summary Create a mobile network
// @Description Creates an active mobile network.
// @ID createMobileNetwork
// @Tags Mobile Networks
// @Accept json
// @Produce json
// @Param request body MobileNetworkRequest true "Mobile network details"
// @Security SessionCookie
// @Success 201 {object} MobileNetworkIDResponse "The mobile network was created and its resource URI is returned in Location."
// @Failure 400 {object} errorResponse "Malformed JSON, unknown fields, or invalid mobile network fields."
// @Failure 401 {object} errorResponse "The session is missing, invalid, expired, or revoked."
// @Failure 403 {object} errorResponse "The account must change its password before accessing this route."
// @Failure 413 {object} errorResponse "The JSON request body exceeds the 1 MiB limit."
// @Failure 415 {object} errorResponse "The request Content-Type must be application/json."
// @Failure 500 {object} errorResponse "The mobile network could not be created because of an internal error."
// @Router /api/v1/mobile-networks [post]
func (h mobileNetworkHandler) createMobileNetwork(c *gin.Context) {
	var request MobileNetworkRequest
	if !bindJSON(c, &request) {
		return
	}

	user, ok := getCurrentUser(c)
	if !ok {
		c.JSON(http.StatusInternalServerError, errorResponse{Error: "could not identify authenticated user"})
		return
	}

	id, err := h.repository.CreateMobileNetwork(c.Request.Context(), db.CreateMobileNetworkParams{
		Name: request.Name, Description: request.Description,
		CreatedBy: uuid.NullUUID{UUID: user.ID, Valid: true},
	})
	if err != nil {
		handleApiError(c, h.logger, err, "mobile network", "")
		return
	}

	h.invalidateAllMobileNetworksCache(c.Request.Context())
	c.Header("Location", "/api/v1/mobile-networks/"+id.String())
	c.JSON(http.StatusCreated, MobileNetworkIDResponse{ID: id})
}

// listMobileNetworks documents full-list and cursor-paginated mobile-network queries.
// @Summary List mobile networks
// @Description Returns active mobile networks ordered by UUIDv7 cursor. The default response contains up to 100 records; set `all=true` to return the complete active collection.
// @ID listMobileNetworks
// @Tags Mobile Networks
// @Produce json
// @Param all query bool false "Return the complete active mobile network collection."
// @Param cursor query string false "Last mobile network ID from the previous page." format(uuid)
// @Security SessionCookie
// @Success 200 {object} MobileNetworkListResponse "The active mobile networks and optional continuation cursor."
// @Failure 400 {object} errorResponse "The query parameters are invalid."
// @Failure 401 {object} errorResponse "The session is missing, invalid, expired, or revoked."
// @Failure 403 {object} errorResponse "The account must change its password before accessing this route."
// @Failure 500 {object} errorResponse "The mobile networks could not be retrieved because of an internal error."
// @Router /api/v1/mobile-networks [get]
func (h mobileNetworkHandler) listMobileNetworks(c *gin.Context) {

	ctx := c.Request.Context()
	response := MobileNetworkListResponse{Data: make([]MobileNetworkListItem, 0)}

	if cached, found := h.readAllMobileNetworksCache(ctx); found {
		c.JSON(http.StatusOK, cached)
		return
	}

	rows, err := h.repository.ListActiveMobileNetworks(ctx)
	if err != nil {
		handleApiError(c, h.logger, err, "mobile networks", "")
		return
	}
	for _, row := range rows {
		response.Data = append(response.Data, MobileNetworkListItem{ID: row.ID, Name: row.Name, Description: row.Description})
	}
	h.writeAllMobileNetworksCache(ctx, response)

	c.JSON(http.StatusOK, response)
}

// getMobileNetworkByID documents retrieval of one active mobile network.
// @Summary Get a mobile network
// @Description Returns one active mobile network, including creator and updater display names when available.
// @ID getMobileNetworkByID
// @Tags Mobile Networks
// @Produce json
// @Param id path string true "Mobile network id" format(uuid)
// @Security SessionCookie
// @Success 200 {object} MobileNetworkResponse "The requested mobile network."
// @Failure 400 {object} errorResponse "The path parameter is not a valid UUID."
// @Failure 401 {object} errorResponse "The session is missing, invalid, expired, or revoked."
// @Failure 403 {object} errorResponse "The account must change its password before accessing this route."
// @Failure 404 {object} errorResponse "No active mobile network exists with this ID."
// @Failure 500 {object} errorResponse "The mobile network could not be retrieved because of an internal error."
// @Router /api/v1/mobile-networks/{id} [get]
func (h mobileNetworkHandler) getMobileNetworkByID(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, errorResponse{Error: "id must be a valid UUID"})
		return
	}

	row, err := h.repository.GetMobileNetworkByID(c.Request.Context(), id)
	if err != nil {
		handleApiError(c, h.logger, err, "mobile network", "")
		return
	}

	c.JSON(http.StatusOK, MobileNetworkResponse{
		ID: row.ID, Name: row.Name, Description: row.Description,
		CreatedAt: row.CreatedAt, CreatedBy: row.CreatedByName,
		UpdatedAt: nullableTime(row.UpdatedAt), UpdatedBy: row.UpdatedByName,
	})
}

// updateMobileNetwork documents full replacement of an active mobile network.
// @Summary Update a mobile network
// @Description Replaces the active mobile network's name and description. The authenticated session supplies the updater audit value.
// @ID updateMobileNetwork
// @Tags Mobile Networks
// @Accept json
// @Produce json
// @Param id path string true "Mobile network UUID" format(uuid)
// @Param request body MobileNetworkRequest true "Replacement mobile network details"
// @Security SessionCookie
// @Success 200 {object} MobileNetworkIDResponse "The mobile network was updated."
// @Failure 400 {object} errorResponse "Malformed JSON, unknown fields, invalid path UUID, or invalid mobile network fields."
// @Failure 401 {object} errorResponse "The session is missing, invalid, expired, or revoked."
// @Failure 403 {object} errorResponse "The account must change its password before accessing this route."
// @Failure 404 {object} errorResponse "No active mobile network exists with this ID."
// @Failure 413 {object} errorResponse "The JSON request body exceeds the 1 MiB limit."
// @Failure 415 {object} errorResponse "The request Content-Type must be application/json."
// @Failure 500 {object} errorResponse "The mobile network could not be updated because of an internal error."
// @Router /api/v1/mobile-networks/{id} [put]
func (h mobileNetworkHandler) updateMobileNetwork(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, errorResponse{Error: "id must be a valid UUID"})
		return
	}

	var request MobileNetworkRequest
	if !bindJSON(c, &request) {
		return
	}

	user, ok := getCurrentUser(c)
	if !ok {
		c.JSON(http.StatusInternalServerError, errorResponse{Error: "could not identify authenticated user"})
		return
	}

	updatedID, err := h.repository.UpdateMobileNetwork(c.Request.Context(), db.UpdateMobileNetworkParams{
		ID: id, Name: request.Name, Description: request.Description,
		UpdatedBy: uuid.NullUUID{UUID: user.ID, Valid: true},
	})
	if err != nil {
		handleApiError(c, h.logger, err, "mobile network", "")
		return
	}

	h.invalidateAllMobileNetworksCache(c.Request.Context())
	c.JSON(http.StatusOK, MobileNetworkIDResponse{ID: updatedID})
}

// deleteMobileNetwork documents soft deletion of an active mobile network.
// @Summary Delete a mobile network
// @Description Deletes the active mobile network
// @ID deleteMobileNetwork
// @Tags Mobile Networks
// @Produce json
// @Param id path string true "Mobile network UUID" format(uuid)
// @Security SessionCookie
// @Success 204 "The mobile network was deleted."
// @Failure 400 {object} errorResponse "The path parameter is not a valid UUID."
// @Failure 401 {object} errorResponse "The session is missing, invalid, expired, or revoked."
// @Failure 403 {object} errorResponse "The account must change its password before accessing this route."
// @Failure 404 {object} errorResponse "No active mobile network exists with this ID."
// @Failure 500 {object} errorResponse "The mobile network could not be deleted because of an internal error."
// @Router /api/v1/mobile-networks/{id} [delete]
func (h mobileNetworkHandler) deleteMobileNetwork(c *gin.Context) {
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

	if _, err := h.repository.DeleteMobileNetwork(c.Request.Context(), db.DeleteMobileNetworkParams{
		ID: id, DeletedBy: uuid.NullUUID{UUID: user.ID, Valid: true},
	}); err != nil {
		handleApiError(c, h.logger, err, "mobile network", "")
		return
	}

	h.invalidateAllMobileNetworksCache(c.Request.Context())
	c.Status(http.StatusNoContent)
}

func (h mobileNetworkHandler) readAllMobileNetworksCache(ctx context.Context) (MobileNetworkListResponse, bool) {
	if h.cache == nil {
		return MobileNetworkListResponse{}, false
	}

	cached, found, err := h.cache.Get(ctx, allMobileNetworksCacheKey)
	if err != nil {
		h.logger.WarnContext(ctx, "read active mobile networks list cache", "error", err)
		return MobileNetworkListResponse{}, false
	}
	if !found {
		return MobileNetworkListResponse{}, false
	}

	var response MobileNetworkListResponse
	if err := json.Unmarshal([]byte(cached), &response); err != nil {
		h.logger.WarnContext(ctx, "decode active mobile networks list cache", "cache_key", allMobileNetworksCacheKey, "error", err)
		h.invalidateAllMobileNetworksCache(ctx)
		return MobileNetworkListResponse{}, false
	}
	if response.Data == nil || response.NextCursor != nil || response.HasMore {
		h.logger.WarnContext(ctx, "incomplete active mobile networks list cache", "cache_key", allMobileNetworksCacheKey)
		h.invalidateAllMobileNetworksCache(ctx)
		return MobileNetworkListResponse{}, false
	}

	return response, true
}

func (h mobileNetworkHandler) writeAllMobileNetworksCache(ctx context.Context, response MobileNetworkListResponse) {
	if h.cache == nil {
		return
	}

	encoded, err := json.Marshal(response)
	if err != nil {
		h.logger.WarnContext(ctx, "encode active mobile networks list cache", "error", err)
		return
	}
	if err := h.cache.Set(ctx, allMobileNetworksCacheKey, string(encoded), systemSetupsCacheTTL); err != nil {
		h.logger.WarnContext(ctx, "write active mobile networks list cache", "error", err)
	}
}

func (h mobileNetworkHandler) invalidateAllMobileNetworksCache(ctx context.Context) {
	if h.cache == nil {
		return
	}
	if err := h.cache.Delete(ctx, allMobileNetworksCacheKey); err != nil {
		h.logger.WarnContext(ctx, "delete active mobile networks list cache", "cache_key", allMobileNetworksCacheKey, "error", err)
	}
}
