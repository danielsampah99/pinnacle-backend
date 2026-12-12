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

type RegionSetupRepository interface {
	CreateRegion(context.Context, db.CreateRegionParams) (uuid.UUID, error)
	GetRegionByID(context.Context, uuid.UUID) (db.GetRegionByIDRow, error)
	ListActiveRegions(context.Context) ([]db.ListActiveRegionsRow, error)
	ListInfiniteActiveRegions(context.Context, uuid.NullUUID) ([]db.ListInfiniteActiveRegionsRow, error)
	UpdateRegion(context.Context, db.UpdateRegionParams) (uuid.UUID, error)
	DeleteRegion(context.Context, db.DeleteRegionParams) (uuid.UUID, error)
	CreateDistrict(context.Context, db.CreateDistrictParams) (uuid.UUID, error)
	GetDistrictByID(context.Context, db.GetDistrictByIDParams) (db.GetDistrictByIDRow, error)
	ListActiveDistrictsByRegionID(context.Context, uuid.UUID) ([]db.ListActiveDistrictsByRegionIDRow, error)
	ListInfiniteActiveDistrictsByRegionID(context.Context, db.ListInfiniteActiveDistrictsByRegionIDParams) ([]db.ListInfiniteActiveDistrictsByRegionIDRow, error)
	UpdateDistrict(context.Context, db.UpdateDistrictParams) (uuid.UUID, error)
	DeleteDistrict(context.Context, db.DeleteDistrictParams) (uuid.UUID, error)
}

type regionSetupHandler struct {
	logger     *slog.Logger
	repository RegionSetupRepository
	cache      SystemSetupsCache
}

type RegionListQuery struct {
	Cursor *uuid.UUID `form:"cursor" format:"uuid"`
	All    bool       `form:"all"`
}

type DistrictListQuery struct {
	Cursor *uuid.UUID `form:"cursor" format:"uuid"`
	All    bool       `form:"all"`
}

type RegionPathParams struct {
	RegionID string `uri:"regionId" binding:"required,uuid"`
}

type RegionDistrictPathParams struct {
	RegionID   string `uri:"regionId" binding:"required,uuid"`
	DistrictID string `uri:"districtId" binding:"required,uuid"`
}

type RegionRequest struct {
	Name string `json:"name" binding:"required,min=2,max=255" example:"Greater Accra"`
} // @name RegionRequest

type DistrictRequest struct {
	Name string `json:"name" binding:"required,min=2,max=255" example:"Accra Metropolitan"`
} // @name DistrictRequest

type RegionListItem struct {
	ID            uuid.UUID `json:"id" format:"uuid"`
	Name          string    `json:"name" example:"Greater Accra"`
	DistrictCount int64     `json:"districtCount" example:"29"`
} // @name RegionListItem

type RegionListResponse struct {
	Data       []RegionListItem `json:"data"`
	NextCursor *uuid.UUID       `json:"nextCursor,omitempty" format:"uuid"`
	HasMore    bool             `json:"hasMore"`
} // @name RegionListResponse

type DistrictListItem struct {
	ID   uuid.UUID `json:"id" format:"uuid"`
	Name string    `json:"name" example:"Accra Metropolitan"`
} // @name DistrictListItem

type DistrictListResponse struct {
	Data       []DistrictListItem `json:"data"`
	NextCursor *uuid.UUID         `json:"nextCursor,omitempty" format:"uuid"`
	HasMore    bool               `json:"hasMore"`
} // @name DistrictListResponse

type RegionIDResponse struct {
	ID uuid.UUID `json:"id" format:"uuid"`
} // @name RegionIDResponse

type DistrictIDResponse struct {
	ID uuid.UUID `json:"id" format:"uuid"`
} // @name DistrictIDResponse

type RegionResponse struct {
	ID        uuid.UUID          `json:"id" format:"uuid"`
	Name      string             `json:"name" example:"Greater Accra"`
	Districts []DistrictListItem `json:"districts"`
	CreatedAt time.Time          `json:"createdAt" format:"date-time"`
	CreatedBy *string            `json:"createdBy,omitempty" example:"Ada Lovelace"`
	UpdatedAt *time.Time         `json:"updatedAt,omitzero" format:"date-time"`
	UpdatedBy *string            `json:"updatedBy,omitzero" example:"Ada Lovelace"`
} // @name RegionResponse

type DistrictResponse struct {
	ID        uuid.UUID  `json:"id" format:"uuid"`
	RegionID  uuid.UUID  `json:"regionId" format:"uuid"`
	Name      string     `json:"name" example:"Accra Metropolitan"`
	CreatedAt time.Time  `json:"createdAt" format:"date-time"`
	CreatedBy *string    `json:"createdBy,omitempty" example:"Ada Lovelace"`
	UpdatedAt *time.Time `json:"updatedAt,omitzero" format:"date-time"`
	UpdatedBy *string    `json:"updatedBy,omitzero" example:"Ada Lovelace"`
} // @name DistrictResponse

const allRegionsCacheKey = "regions:all"

func regionDistrictsCacheKey(regionID uuid.UUID) string {
	return "regions:" + regionID.String() + ":districts:all"
}

func RegisterRegionRoutes(router *gin.Engine, logger *slog.Logger, repository RegionSetupRepository, cache SystemSetupsCache, requireSession gin.HandlerFunc) {
	handler := regionSetupHandler{logger: logger, repository: repository, cache: cache}
	regions := router.Group("/api/v1/regions")
	regions.Use(requireSession)
	regions.POST("", handler.createRegion)
	regions.GET("", handler.listRegions)
	regions.GET("/:regionId", handler.getRegionByID)
	regions.PUT("/:regionId", handler.updateRegion)
	regions.DELETE("/:regionId", handler.deleteRegion)
	regions.POST("/:regionId/districts", handler.createDistrict)
	regions.GET("/:regionId/districts", handler.listDistricts)
	regions.GET("/:regionId/districts/:districtId", handler.getDistrictByID)
	regions.PUT("/:regionId/districts/:districtId", handler.updateDistrict)
	regions.DELETE("/:regionId/districts/:districtId", handler.deleteDistrict)
}

// createRegion documents creation of a Ghana region directory entry.
// @Summary Create a region
// @Description Creates an active region. Audit fields are assigned from the authenticated session and cannot be supplied in the request body.
// @ID createRegion
// @Tags Regions
// @Accept json
// @Produce json
// @Param request body RegionRequest true "Region details"
// @Security SessionCookie
// @Success 201 {object} RegionIDResponse "The region was created; its resource URI is returned in Location."
// @Failure 400 {object} errorResponse "Malformed JSON, unknown fields, or an invalid region name."
// @Failure 401 {object} errorResponse "The session is missing, invalid, expired, or revoked."
// @Failure 403 {object} errorResponse "The account must change its password before accessing this route."
// @Failure 413 {object} errorResponse "The JSON request body exceeds the 1 MiB limit."
// @Failure 415 {object} errorResponse "The request Content-Type must be application/json."
// @Failure 409 {object} errorResponse "An active region already uses this name."
// @Failure 500 {object} errorResponse "The region could not be created because of an internal error."
// @Router /api/v1/regions [post]
func (h regionSetupHandler) createRegion(c *gin.Context) {
	var request RegionRequest
	if !bindJSON(c, &request) {
		return
	}

	user, ok := getCurrentUser(c)
	if !ok {
		c.JSON(http.StatusInternalServerError, errorResponse{Error: "could not identify authenticated user"})
		return
	}

	id, err := h.repository.CreateRegion(c.Request.Context(), db.CreateRegionParams{
		Name: request.Name, CreatedBy: uuid.NullUUID{UUID: user.ID, Valid: true},
	})
	if err != nil {
		handleApiError(c, h.logger, err, "region", "regions_active_name_lower_unique_idx")
		return
	}

	h.invalidateAllRegionsCache(c.Request.Context())
	c.Header("Location", "/api/v1/regions/"+id.String())
	c.JSON(http.StatusCreated, RegionIDResponse{ID: id})
}

// listRegions documents retrieval of active regions with active district counts.
// @Summary List regions
// @Description Returns active regions with the number of active districts in each. Set `all=true` for a complete collection; otherwise results are UUIDv7-cursor paginated, with up to 100 regions per response.
// @ID listRegions
// @Tags Regions
// @Produce json
// @Param all query bool false "Return the complete active region collection."
// @Param cursor query string false "Last region ID from the previous page." format(uuid)
// @Security SessionCookie
// @Success 200 {object} RegionListResponse "Active regions and their active district counts."
// @Failure 400 {object} errorResponse "The query parameters are invalid."
// @Failure 401 {object} errorResponse "The session is missing, invalid, expired, or revoked."
// @Failure 403 {object} errorResponse "The account must change its password before accessing this route."
// @Failure 500 {object} errorResponse "The regions could not be retrieved because of an internal error."
// @Router /api/v1/regions [get]
func (h regionSetupHandler) listRegions(c *gin.Context) {
	var query RegionListQuery
	if err := c.ShouldBindQuery(&query); err != nil || (query.Cursor != nil && *query.Cursor == uuid.Nil) {
		c.JSON(http.StatusBadRequest, errorResponse{Error: "invalid region list query"})
		return
	}

	ctx := c.Request.Context()
	response := RegionListResponse{Data: make([]RegionListItem, 0)}
	if query.All {
		if cached, found := h.readAllRegionsCache(ctx); found {
			c.JSON(http.StatusOK, cached)
			return
		}

		rows, err := h.repository.ListActiveRegions(ctx)
		if err != nil {
			handleApiError(c, h.logger, err, "regions", "")
			return
		}
		for _, row := range rows {
			response.Data = append(response.Data, RegionListItem{ID: row.ID, Name: row.Name, DistrictCount: row.ActiveDistrictCount})
		}
		h.writeAllRegionsCache(ctx, response)
	} else {
		var cursorID uuid.NullUUID
		if query.Cursor != nil {
			cursorID = uuid.NullUUID{UUID: *query.Cursor, Valid: true}
		}

		rows, err := h.repository.ListInfiniteActiveRegions(ctx, cursorID)
		if err != nil {
			handleApiError(c, h.logger, err, "regions", "")
			return
		}
		for _, row := range rows {
			response.Data = append(response.Data, RegionListItem{ID: row.ID, Name: row.Name, DistrictCount: row.ActiveDistrictCount})
		}
		if len(response.Data) > systemSetupsMaxPageSize {
			response.Data = response.Data[:systemSetupsMaxPageSize]
			response.HasMore = true
			response.NextCursor = &response.Data[len(response.Data)-1].ID
		}
	}

	c.JSON(http.StatusOK, response)
}

// getRegionByID documents retrieval of an active region and its active districts.
// @Summary Get a region
// @Description Returns an active region, creator/updater names when available, and every active district. Embedded districts contain only their ID and name; district audit fields are omitted.
// @ID getRegionByID
// @Tags Regions
// @Produce json
// @Param regionId path string true "Region UUID" format(uuid)
// @Security SessionCookie
// @Success 200 {object} RegionResponse "The region and its active districts."
// @Failure 400 {object} errorResponse "The path parameter is not a valid, non-zero UUID."
// @Failure 401 {object} errorResponse "The session is missing, invalid, expired, or revoked."
// @Failure 403 {object} errorResponse "The account must change its password before accessing this route."
// @Failure 404 {object} errorResponse "No active region exists with this ID."
// @Failure 500 {object} errorResponse "The region or its districts could not be retrieved because of an internal error."
// @Router /api/v1/regions/{regionId} [get]
func (h regionSetupHandler) getRegionByID(c *gin.Context) {

	regionID, err := uuid.Parse(c.Param("regionId"))
	if err != nil || regionID == uuid.Nil {
		c.JSON(http.StatusBadRequest, errorResponse{Error: "regionId must be a valid, non-zero UUID"})
		return
	}

	ctx := c.Request.Context()
	row, err := h.repository.GetRegionByID(ctx, regionID)
	if err != nil {
		handleApiError(c, h.logger, err, "region", "")
		return
	}

	districtRows, err := h.repository.ListActiveDistrictsByRegionID(ctx, regionID)
	if err != nil {
		handleApiError(c, h.logger, err, "districts", "")
		return
	}

	response := RegionResponse{
		ID: row.ID, Name: row.Name, CreatedAt: row.CreatedAt, CreatedBy: row.CreatedByName,
		UpdatedAt: nullableTime(row.UpdatedAt), UpdatedBy: row.UpdatedByName,
		Districts: make([]DistrictListItem, 0, len(districtRows)),
	}

	for _, district := range districtRows {
		response.Districts = append(response.Districts, DistrictListItem{ID: district.ID, Name: district.Name})
	}

	c.JSON(http.StatusOK, response)
}

// updateRegion documents replacement of an active region's name.
// @Summary Update a region
// @Description Replaces the name of an active region. The authenticated session supplies the updater audit value.
// @ID updateRegion
// @Tags Regions
// @Accept json
// @Produce json
// @Param regionId path string true "Region UUID" format(uuid)
// @Param request body RegionRequest true "Replacement region details"
// @Security SessionCookie
// @Success 200 {object} RegionIDResponse "The region was updated."
// @Failure 400 {object} errorResponse "Malformed JSON, unknown fields, invalid path UUID, or invalid region name."
// @Failure 401 {object} errorResponse "The session is missing, invalid, expired, or revoked."
// @Failure 403 {object} errorResponse "The account must change its password before accessing this route."
// @Failure 404 {object} errorResponse "No active region exists with this ID."
// @Failure 413 {object} errorResponse "The JSON request body exceeds the 1 MiB limit."
// @Failure 415 {object} errorResponse "The request Content-Type must be application/json."
// @Failure 409 {object} errorResponse "An active region already uses this name."
// @Failure 500 {object} errorResponse "The region could not be updated because of an internal error."
// @Router /api/v1/regions/{regionId} [put]
func (h regionSetupHandler) updateRegion(c *gin.Context) {

	regionID, err := uuid.Parse(c.Param("regionId"))
	if err != nil || regionID == uuid.Nil {
		c.JSON(http.StatusBadRequest, errorResponse{Error: "region must be a valid, non-zero UUID"})
		return
	}

	var request RegionRequest
	if !bindJSON(c, &request) {
		return
	}

	user, ok := getCurrentUser(c)
	if !ok {
		c.JSON(http.StatusInternalServerError, errorResponse{Error: "could not identify authenticated user"})
		return
	}

	id, err := h.repository.UpdateRegion(c.Request.Context(), db.UpdateRegionParams{
		ID: regionID, Name: request.Name, UpdatedBy: uuid.NullUUID{UUID: user.ID, Valid: true},
	})
	if err != nil {
		handleApiError(c, h.logger, err, "region", "regions_active_name_lower_unique_idx")
		return
	}

	h.invalidateAllRegionsCache(c.Request.Context())
	c.JSON(http.StatusOK, RegionIDResponse{ID: id})
}

// deleteRegion documents soft deletion of an active region.
// @Summary Delete a region
// @Description Soft-deletes the region. District rows are retained; they are excluded from active region and district reads while their parent region is deleted.
// @ID deleteRegion
// @Tags Regions
// @Produce json
// @Param regionId path string true "Region UUID" format(uuid)
// @Security SessionCookie
// @Success 204 "The region was soft-deleted."
// @Failure 400 {object} errorResponse "The path parameter is not a valid, non-zero UUID."
// @Failure 401 {object} errorResponse "The session is missing, invalid, expired, or revoked."
// @Failure 403 {object} errorResponse "The account must change its password before accessing this route."
// @Failure 404 {object} errorResponse "No active region exists with this ID."
// @Failure 500 {object} errorResponse "The region could not be deleted because of an internal error."
// @Router /api/v1/regions/{regionId} [delete]
func (h regionSetupHandler) deleteRegion(c *gin.Context) {

	regionID, err := uuid.Parse(c.Param("regionId"))
	if err != nil || regionID == uuid.Nil {
		c.JSON(http.StatusBadRequest, errorResponse{Error: "regionId must be a valid, non-zero UUID"})
		return
	}

	user, ok := getCurrentUser(c)
	if !ok {
		c.JSON(http.StatusInternalServerError, errorResponse{Error: "could not identify authenticated user"})
		return
	}

	if _, err := h.repository.DeleteRegion(c.Request.Context(), db.DeleteRegionParams{
		ID: regionID, DeletedBy: uuid.NullUUID{UUID: user.ID, Valid: true},
	}); err != nil {
		handleApiError(c, h.logger, err, "region", "")
		return
	}

	h.invalidateAllRegionsCache(c.Request.Context())
	h.invalidateAllDistrictsCache(c.Request.Context(), regionID)
	c.Status(http.StatusNoContent)
}

// createDistrict documents creation of a district within an active region.
// @Summary Create a district
// @Description Creates an active district under the specified active region. Audit fields are assigned from the authenticated session.
// @ID createDistrict
// @Tags Districts
// @Accept json
// @Produce json
// @Param regionId path string true "Parent region UUID" format(uuid)
// @Param request body DistrictRequest true "District details"
// @Security SessionCookie
// @Success 201 {object} DistrictIDResponse "The district was created; its resource URI is returned in Location."
// @Failure 400 {object} errorResponse "Malformed JSON, unknown fields, invalid path UUID, or invalid district name."
// @Failure 401 {object} errorResponse "The session is missing, invalid, expired, or revoked."
// @Failure 403 {object} errorResponse "The account must change its password before accessing this route."
// @Failure 404 {object} errorResponse "No active region exists with this ID."
// @Failure 413 {object} errorResponse "The JSON request body exceeds the 1 MiB limit."
// @Failure 415 {object} errorResponse "The request Content-Type must be application/json."
// @Failure 409 {object} errorResponse "An active district in this region already uses this name."
// @Failure 500 {object} errorResponse "The district could not be created because of an internal error."
// @Router /api/v1/regions/{regionId}/districts [post]
func (h regionSetupHandler) createDistrict(c *gin.Context) {

	regionID, err := uuid.Parse(c.Param("regionId"))
	if err != nil || regionID == uuid.Nil {
		c.JSON(http.StatusBadRequest, errorResponse{Error: "regionId must be a valid, non-zero UUID"})
		return
	}

	var request DistrictRequest
	if !bindJSON(c, &request) {
		return
	}

	user, ok := getCurrentUser(c)
	if !ok {
		c.JSON(http.StatusInternalServerError, errorResponse{Error: "could not identify authenticated user"})
		return
	}

	ctx := c.Request.Context()
	id, err := h.repository.CreateDistrict(ctx, db.CreateDistrictParams{
		RegionID: regionID, Name: request.Name, CreatedBy: uuid.NullUUID{UUID: user.ID, Valid: true},
	})
	if err != nil {
		handleApiError(c, h.logger, err, "district", "districts_active_region_name_lower_unique_idx")
		return
	}

	h.invalidateAllRegionsCache(ctx)
	h.invalidateAllDistrictsCache(ctx, regionID)
	c.Header("Location", "/api/v1/regions/"+regionID.String()+"/districts/"+id.String())
	c.JSON(http.StatusCreated, DistrictIDResponse{ID: id})
}

// listDistricts documents active-district retrieval for one region.
// @Summary List a region's districts
// @Description Returns active districts under the active region. Set `all=true` for the complete collection; otherwise results are UUIDv7-cursor paginated, with up to 100 districts per response. List items do not contain audit fields.
// @ID listDistricts
// @Tags Districts
// @Produce json
// @Param regionId path string true "Parent region UUID" format(uuid)
// @Param all query bool false "Return the complete active district collection."
// @Param cursor query string false "Last district ID from the previous page." format(uuid)
// @Security SessionCookie
// @Success 200 {object} DistrictListResponse "The active districts for the region."
// @Failure 400 {object} errorResponse "The path or query parameters are invalid."
// @Failure 401 {object} errorResponse "The session is missing, invalid, expired, or revoked."
// @Failure 403 {object} errorResponse "The account must change its password before accessing this route."
// @Failure 404 {object} errorResponse "No active region exists with this ID."
// @Failure 500 {object} errorResponse "The districts could not be retrieved because of an internal error."
// @Router /api/v1/regions/{regionId}/districts [get]
func (h regionSetupHandler) listDistricts(c *gin.Context) {

	regionID, err := uuid.Parse(c.Param("regionId"))
	if err != nil || regionID == uuid.Nil {
		c.JSON(http.StatusBadRequest, errorResponse{Error: "regionId must be a valid, non-zero UUID"})
		return
	}

	var query DistrictListQuery
	if err := c.ShouldBindQuery(&query); err != nil || (query.Cursor != nil && *query.Cursor == uuid.Nil) {
		c.JSON(http.StatusBadRequest, errorResponse{Error: "invalid district list query"})
		return
	}

	ctx := c.Request.Context()
	if _, err := h.repository.GetRegionByID(ctx, regionID); err != nil {
		handleApiError(c, h.logger, err, "region", "")
		return
	}

	response := DistrictListResponse{Data: make([]DistrictListItem, 0)}
	if query.All {
		if cached, found := h.readAllDistrictsCache(ctx, regionID); found {
			c.JSON(http.StatusOK, cached)
			return
		}

		rows, err := h.repository.ListActiveDistrictsByRegionID(ctx, regionID)
		if err != nil {
			handleApiError(c, h.logger, err, "districts", "")
			return
		}
		for _, row := range rows {
			response.Data = append(response.Data, DistrictListItem{ID: row.ID, Name: row.Name})
		}
		h.writeAllDistrictsCache(ctx, regionID, response)
	} else {
		var cursorID uuid.NullUUID
		if query.Cursor != nil {
			cursorID = uuid.NullUUID{UUID: *query.Cursor, Valid: true}
		}

		rows, err := h.repository.ListInfiniteActiveDistrictsByRegionID(ctx, db.ListInfiniteActiveDistrictsByRegionIDParams{
			RegionID: regionID, CursorID: cursorID,
		})
		if err != nil {
			handleApiError(c, h.logger, err, "districts", "")
			return
		}
		for _, row := range rows {
			response.Data = append(response.Data, DistrictListItem{ID: row.ID, Name: row.Name})
		}
		if len(response.Data) > systemSetupsMaxPageSize {
			response.Data = response.Data[:systemSetupsMaxPageSize]
			response.HasMore = true
			response.NextCursor = &response.Data[len(response.Data)-1].ID
		}
	}

	c.JSON(http.StatusOK, response)
}

// getDistrictByID documents retrieval of one active district.
// @Summary Get a district
// @Description Returns one active district under the specified active region, including creator and updater names when available.
// @ID getDistrictByID
// @Tags Districts
// @Produce json
// @Param regionId path string true "Parent region UUID" format(uuid)
// @Param districtId path string true "District UUID" format(uuid)
// @Security SessionCookie
// @Success 200 {object} DistrictResponse "The requested district."
// @Failure 400 {object} errorResponse "A path parameter is not a valid, non-zero UUID."
// @Failure 401 {object} errorResponse "The session is missing, invalid, expired, or revoked."
// @Failure 403 {object} errorResponse "The account must change its password before accessing this route."
// @Failure 404 {object} errorResponse "No active district exists under this active region with this ID."
// @Failure 500 {object} errorResponse "The district could not be retrieved because of an internal error."
// @Router /api/v1/regions/{regionId}/districts/{districtId} [get]
func (h regionSetupHandler) getDistrictByID(c *gin.Context) {
	var params RegionDistrictPathParams
	if err := c.ShouldBindUri(&params); err != nil {
		c.JSON(http.StatusBadRequest, errorResponse{Error: "region and district must be valid, non-zero UUIDs"})
		return
	}

	regionID, err := uuid.Parse(params.RegionID)
	districtID, districtIDErr := uuid.Parse(params.DistrictID)
	if err != nil || districtIDErr != nil || regionID == uuid.Nil || districtID == uuid.Nil {
		c.JSON(http.StatusBadRequest, errorResponse{Error: "regionId and districtId must be valid, non-zero UUIDs"})
		return
	}

	row, err := h.repository.GetDistrictByID(c.Request.Context(), db.GetDistrictByIDParams{
		RegionID: regionID, ID: districtID,
	})
	if err != nil {
		handleApiError(c, h.logger, err, "district", "")
		return
	}

	c.JSON(http.StatusOK, DistrictResponse{
		ID: row.ID, RegionID: row.RegionID, Name: row.Name, CreatedAt: row.CreatedAt,
		CreatedBy: row.CreatedByName, UpdatedAt: nullableTime(row.UpdatedAt), UpdatedBy: row.UpdatedByName,
	})
}

// updateDistrict documents replacement of an active district's name.
// @Summary Update a district
// @Description Replaces the name of an active district under the specified active region. The authenticated session supplies the updater audit value.
// @ID updateDistrict
// @Tags Districts
// @Accept json
// @Produce json
// @Param regionId path string true "Parent region UUID" format(uuid)
// @Param districtId path string true "District UUID" format(uuid)
// @Param request body DistrictRequest true "Replacement district details"
// @Security SessionCookie
// @Success 200 {object} DistrictIDResponse "The district was updated."
// @Failure 400 {object} errorResponse "Malformed JSON, unknown fields, invalid path UUIDs, or invalid district name."
// @Failure 401 {object} errorResponse "The session is missing, invalid, expired, or revoked."
// @Failure 403 {object} errorResponse "The account must change its password before accessing this route."
// @Failure 404 {object} errorResponse "No active district exists under this active region with these IDs."
// @Failure 413 {object} errorResponse "The JSON request body exceeds the 1 MiB limit."
// @Failure 415 {object} errorResponse "The request Content-Type must be application/json."
// @Failure 409 {object} errorResponse "An active district in this region already uses this name."
// @Failure 500 {object} errorResponse "The district could not be updated because of an internal error."
// @Router /api/v1/regions/{regionId}/districts/{districtId} [put]
func (h regionSetupHandler) updateDistrict(c *gin.Context) {
	var params RegionDistrictPathParams
	if err := c.ShouldBindUri(&params); err != nil {
		c.JSON(http.StatusBadRequest, errorResponse{Error: "region and district must be valid"})
		return
	}

	regionID, err := uuid.Parse(params.RegionID)
	districtID, districtIDErr := uuid.Parse(params.DistrictID)
	if err != nil || districtIDErr != nil || regionID == uuid.Nil || districtID == uuid.Nil {
		c.JSON(http.StatusBadRequest, errorResponse{Error: "regionId and districtId must be valid, non-zero UUIDs"})
		return
	}

	var request DistrictRequest
	if !bindJSON(c, &request) {
		return
	}

	user, ok := getCurrentUser(c)
	if !ok {
		c.JSON(http.StatusInternalServerError, errorResponse{Error: "could not identify authenticated user"})
		return
	}

	id, err := h.repository.UpdateDistrict(c.Request.Context(), db.UpdateDistrictParams{
		RegionID: regionID, ID: districtID, Name: request.Name,
		UpdatedBy: uuid.NullUUID{UUID: user.ID, Valid: true},
	})
	if err != nil {
		handleApiError(c, h.logger, err, "district", "districts_active_region_name_lower_unique_idx")
		return
	}

	h.invalidateAllDistrictsCache(c.Request.Context(), regionID)
	c.JSON(http.StatusOK, DistrictIDResponse{ID: id})
}

// deleteDistrict documents soft deletion of an active district.
// @Summary Delete a district
// @Description Soft-deletes the district under the specified active region.
// @ID deleteDistrict
// @Tags Districts
// @Produce json
// @Param regionId path string true "Parent region UUID" format(uuid)
// @Param districtId path string true "District UUID" format(uuid)
// @Security SessionCookie
// @Success 204 "The district was soft-deleted."
// @Failure 400 {object} errorResponse "A path parameter is not a valid, non-zero UUID."
// @Failure 401 {object} errorResponse "The session is missing, invalid, expired, or revoked."
// @Failure 403 {object} errorResponse "The account must change its password before accessing this route."
// @Failure 404 {object} errorResponse "No active district exists under this active region with these IDs."
// @Failure 500 {object} errorResponse "The district could not be deleted because of an internal error."
// @Router /api/v1/regions/{regionId}/districts/{districtId} [delete]
func (h regionSetupHandler) deleteDistrict(c *gin.Context) {
	var params RegionDistrictPathParams
	if err := c.ShouldBindUri(&params); err != nil {
		c.JSON(http.StatusBadRequest, errorResponse{Error: "regionId and districtId must be valid, non-zero UUIDs"})
		return
	}

	regionID, err := uuid.Parse(params.RegionID)
	districtID, districtIDErr := uuid.Parse(params.DistrictID)
	if err != nil || districtIDErr != nil || regionID == uuid.Nil || districtID == uuid.Nil {
		c.JSON(http.StatusBadRequest, errorResponse{Error: "regionId and districtId must be valid, non-zero UUIDs"})
		return
	}

	user, ok := getCurrentUser(c)
	if !ok {
		c.JSON(http.StatusInternalServerError, errorResponse{Error: "could not identify authenticated user"})
		return
	}

	ctx := c.Request.Context()
	if _, err := h.repository.DeleteDistrict(ctx, db.DeleteDistrictParams{
		RegionID: regionID, ID: districtID, DeletedBy: uuid.NullUUID{UUID: user.ID, Valid: true},
	}); err != nil {
		handleApiError(c, h.logger, err, "district", "")
		return
	}

	h.invalidateAllRegionsCache(ctx)
	h.invalidateAllDistrictsCache(ctx, regionID)
	c.Status(http.StatusNoContent)
}

func (h regionSetupHandler) readAllRegionsCache(ctx context.Context) (RegionListResponse, bool) {
	if h.cache == nil {
		return RegionListResponse{}, false
	}

	cached, found, err := h.cache.Get(ctx, allRegionsCacheKey)
	if err != nil {
		h.logger.WarnContext(ctx, "read active regions list cache", "error", err)
		return RegionListResponse{}, false
	}
	if !found {
		return RegionListResponse{}, false
	}

	var response RegionListResponse
	if err := json.Unmarshal([]byte(cached), &response); err != nil {
		h.logger.WarnContext(ctx, "decode active regions list cache", "cache_key", allRegionsCacheKey, "error", err)
		h.deleteRegionSetupCacheEntry(ctx, allRegionsCacheKey)
		return RegionListResponse{}, false
	}
	if response.Data == nil || response.NextCursor != nil || response.HasMore {
		h.logger.WarnContext(ctx, "incomplete active regions list cache", "cache_key", allRegionsCacheKey)
		h.deleteRegionSetupCacheEntry(ctx, allRegionsCacheKey)
		return RegionListResponse{}, false
	}

	return response, true
}

func (h regionSetupHandler) writeAllRegionsCache(ctx context.Context, response RegionListResponse) {
	if h.cache == nil {
		return
	}

	encoded, err := json.Marshal(response)
	if err != nil {
		h.logger.WarnContext(ctx, "encode active regions list cache", "error", err)
		return
	}
	if err := h.cache.Set(ctx, allRegionsCacheKey, string(encoded), systemSetupsCacheTTL); err != nil {
		h.logger.WarnContext(ctx, "write active regions list cache", "error", err)
	}
}

func (h regionSetupHandler) readAllDistrictsCache(ctx context.Context, regionID uuid.UUID) (DistrictListResponse, bool) {
	if h.cache == nil {
		return DistrictListResponse{}, false
	}

	key := regionDistrictsCacheKey(regionID)
	cached, found, err := h.cache.Get(ctx, key)
	if err != nil {
		h.logger.WarnContext(ctx, "read active districts list cache", "cache_key", key, "error", err)
		return DistrictListResponse{}, false
	}
	if !found {
		return DistrictListResponse{}, false
	}

	var response DistrictListResponse
	if err := json.Unmarshal([]byte(cached), &response); err != nil {
		h.logger.WarnContext(ctx, "decode active districts list cache", "cache_key", key, "error", err)
		h.deleteRegionSetupCacheEntry(ctx, key)
		return DistrictListResponse{}, false
	}
	if response.Data == nil || response.NextCursor != nil || response.HasMore {
		h.logger.WarnContext(ctx, "incomplete active districts list cache", "cache_key", key)
		h.deleteRegionSetupCacheEntry(ctx, key)
		return DistrictListResponse{}, false
	}

	return response, true
}

func (h regionSetupHandler) writeAllDistrictsCache(ctx context.Context, regionID uuid.UUID, response DistrictListResponse) {
	if h.cache == nil {
		return
	}

	key := regionDistrictsCacheKey(regionID)
	encoded, err := json.Marshal(response)
	if err != nil {
		h.logger.WarnContext(ctx, "encode active districts list cache", "cache_key", key, "error", err)
		return
	}
	if err := h.cache.Set(ctx, key, string(encoded), systemSetupsCacheTTL); err != nil {
		h.logger.WarnContext(ctx, "write active districts list cache", "cache_key", key, "error", err)
	}
}

func (h regionSetupHandler) invalidateAllRegionsCache(ctx context.Context) {
	h.deleteRegionSetupCacheEntry(ctx, allRegionsCacheKey)
}

func (h regionSetupHandler) invalidateAllDistrictsCache(ctx context.Context, regionID uuid.UUID) {
	h.deleteRegionSetupCacheEntry(ctx, regionDistrictsCacheKey(regionID))
}

func (h regionSetupHandler) deleteRegionSetupCacheEntry(ctx context.Context, key string) {
	if h.cache == nil {
		return
	}
	if err := h.cache.Delete(ctx, key); err != nil {
		h.logger.WarnContext(ctx, "delete region setup cache entry", "cache_key", key, "error", err)
	}
}
