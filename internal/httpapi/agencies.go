package httpapi

import (
	"context"
	"database/sql"
	"log/slog"
	"net/http"
	"time"

	"pinnacle-backend/internal/db"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type AgencyRepository interface {
	GetActiveAgencyTypeReference(context.Context, uuid.UUID) (db.GetActiveAgencyTypeReferenceRow, error)
	CreateAgency(context.Context, db.CreateAgencyParams) (uuid.UUID, error)
	GetAgencyByID(context.Context, uuid.UUID) (db.GetAgencyByIDRow, error)
	ListActiveAgencies(context.Context, db.ListActiveAgenciesParams) ([]db.ListActiveAgenciesRow, error)
	UpdateAgency(context.Context, db.UpdateAgencyParams) (uuid.UUID, error)
	DeleteAgency(context.Context, db.DeleteAgencyParams) (uuid.UUID, error)
}

type agencyHandler struct {
	logger     *slog.Logger
	repository AgencyRepository
}

type AgencyListQuery struct {
	Cursor *uuid.UUID `form:"cursor" format:"uuid"`
	All    bool       `form:"all"`
}

type AgencyRequest struct {
	FirstName           string     `json:"firstName" binding:"required,min=2,max=100" example:"Apex"`
	LastName            *string    `json:"lastName,omitempty" binding:"omitempty,max=100" example:"Brokers"`
	AgentCode           *string    `json:"agentCode,omitempty" binding:"omitempty,max=40" example:"AGT-1001"`
	Address             *string    `json:"address,omitempty" binding:"omitempty,max=200" example:"12 High Street"`
	PhoneNumber         *string    `json:"phoneNumber,omitempty" binding:"omitempty,max=12" example:"+233241234567"`
	PostCode            *string    `json:"postCode,omitempty" binding:"omitempty,max=50" example:"GA-123-4567"`
	Street              *string    `json:"street,omitempty" binding:"omitempty,max=200" example:"High Street"`
	Country             *string    `json:"country,omitempty" binding:"omitempty,max=100" example:"Ghana"`
	IsCommissionPayable *bool      `json:"isCommissionPayable,omitempty"`
	AgencyTypeID        string     `json:"agencyTypeId,uuid" binding:"required,uuid" format:"uuid"`
	Corporate           *string    `json:"corporate,omitempty" binding:"omitempty,max=50" example:"Pinnacle Ltd"`
	OverrideDate        *time.Time `json:"overrideDate,omitempty" format:"date-time"`
	BirthDate           *time.Time `json:"birthDate,omitempty" format:"date-time"`
	LicenseNumber       *string    `json:"licenseNumber,omitempty"`
	Email               *string    `json:"email,omitempty" binding:"omitempty,email,max=90" format:"email" example:"ada@example.com"`
	OldAgentNumber      *string    `json:"oldAgentNumber,omitempty" binding:"omitempty,max=90" example:"OLD-101"`
	CommissionStartDate *time.Time `json:"commissionStartDate,omitempty" format:"date-time"`
} // @name AgencyRequest

type AgencyTypeReference struct {
	ID   uuid.UUID `json:"id" format:"uuid"`
	Name string    `json:"name" example:"Corporate Agent"`
} // @name AgencyTypeReference

type AgencyResponse struct {
	ID                  uuid.UUID            `json:"id" format:"uuid"`
	FirstName           string               `json:"firstName" example:"Ada"`
	LastName            *string              `json:"lastName,omitempty" example:"Lovelace"`
	AgentCode           *string              `json:"agentCode,omitempty" example:"AGT-1001"`
	Address             *string              `json:"address,omitempty" example:"12 High Street"`
	PhoneNumber         *string              `json:"phoneNumber,omitempty" example:"0241234567"`
	PostCode            *string              `json:"postCode,omitempty" example:"GA-123-4567"`
	Street              *string              `json:"street,omitempty" example:"High Street"`
	Country             *string              `json:"country,omitempty" example:"Ghana"`
	AgentStatus         *bool                `json:"agentStatus,omitempty"`
	IsCommissionPayable *bool                `json:"isCommissionPayable,omitempty"`
	AgencyType          *AgencyTypeReference `json:"agencyType"`
	Corporate           *string              `json:"corporate,omitempty" example:"Pinnacle Ltd"`
	OverrideDate        *time.Time           `json:"overrideDate,omitempty" format:"date-time"`
	BirthDate           *time.Time           `json:"birthDate,omitempty" format:"date-time"`
	LicenseNumber       *string              `json:"licenseNumber,omitempty"`
	Email               *string              `json:"email,omitempty" format:"email" example:"ada@example.com"`
	OldAgentNumber      *string              `json:"oldAgentNumber,omitempty" example:"OLD-101"`
	CommissionStartDate *time.Time           `json:"commissionStartDate,omitempty" format:"date-time"`
	CreatedAt           time.Time            `json:"createdAt" format:"date-time"`
	CreatedBy           *string              `json:"createdBy,omitempty" example:"Ada Lovelace"`
	ApprovedAt          *time.Time           `json:"approvedAt" format:"date-time"`
	ApprovedBy          *string              `json:"approvedBy" example:"Grace Hopper"`
} // @name AgencyResponse

type AgencyListResponse struct {
	Data       []AgencyResponse `json:"data"`
	NextCursor *uuid.UUID       `json:"nextCursor,omitempty" format:"uuid"`
	HasMore    bool             `json:"hasMore"`
} // @name AgencyListResponse

type AgencyIDResponse struct {
	ID uuid.UUID `json:"id" format:"uuid"`
} // @name AgencyIDResponse

func RegisterAgencyRoutes(router *gin.Engine, logger *slog.Logger, repository AgencyRepository, requireSession gin.HandlerFunc) {
	handler := agencyHandler{logger: logger, repository: repository}
	agencies := router.Group("/api/v1/agencies")
	agencies.Use(requireSession)
	agencies.POST("", handler.createAgency)
	agencies.GET("", handler.listAgencies)
	agencies.GET("/:id", handler.getAgencyByID)
	agencies.PUT("/:id", handler.updateAgency)
	agencies.DELETE("/:id", handler.deleteAgency)
}

// createAgency documents creation of an agency.
// @Summary Create an agency
// @Description Creates an agency with a required active agency type.
// @ID createAgency
// @Tags Agencies
// @Accept json
// @Produce json
// @Param request body AgencyRequest true "Agency details"
// @Security SessionCookie
// @Success 201 {object} AgencyIDResponse "The agency was created and its resource URI is returned in Location."
// @Failure 400 {object} errorResponse "Malformed JSON, unknown fields, invalid agency fields"
// @Failure 401 {object} errorResponse "The session is missing, invalid, expired, or revoked."
// @Failure 403 {object} errorResponse "The account must change its password before accessing this route."
// @Failure 413 {object} errorResponse "The JSON request body exceeds the 1 MiB limit."
// @Failure 415 {object} errorResponse "The request Content-Type must be application/json."
// @Failure 500 {object} errorResponse "The agency could not be created because of an internal error."
// @Router /api/v1/agencies [post]
func (h agencyHandler) createAgency(c *gin.Context) {
	var (
		request AgencyRequest
		ctx     = c.Request.Context()
	)
	if !bindJSON(c, &request) {
		return
	}

	agencyTypeID, err := uuid.Parse(request.AgencyTypeID)
	if err != nil || agencyTypeID == uuid.Nil {
		c.JSON(http.StatusBadRequest, errorResponse{
			Error:   "invalid request body",
			Details: []string{"agencyTypeId must be a valid, non-zero UUID"},
		})
		return
	}

	user, ok := getCurrentUser(c)
	if !ok {
		c.JSON(http.StatusInternalServerError, errorResponse{Error: "could not identify authenticated user"})
		return
	}

	fields := mapAgencyRequestToDB(request, agencyTypeID)

	agency := db.CreateAgencyParams{
		FirstName:           fields.FirstName,
		LastName:            fields.LastName,
		AgentCode:           fields.AgentCode,
		Address:             fields.Address,
		PhoneNumber:         fields.PhoneNumber,
		PostCode:            fields.PostCode,
		Street:              fields.Street,
		Country:             fields.Country,
		IsCommissionPayable: fields.IsCommissionPayable,
		AgentType:           fields.AgentType,
		Corporate:           fields.Corporate,
		OverrideDate:        fields.OverrideDate,
		BirthDate:           fields.BirthDate,
		LicenseNumber:       fields.LicenseNumber,
		Email:               fields.Email,
		OldAgentNumber:      fields.OldAgentNumber,
		CommissionStartDate: fields.CommissionStartDate,
		CreatedBy:           uuid.NullUUID{UUID: user.ID, Valid: true},
	}

	id, err := h.repository.CreateAgency(ctx, agency)
	if err != nil {
		handleApiError(c, h.logger, err, "agency", "")
		return
	}

	c.Header("Location", "/api/v1/agencies/"+id.String())
	c.JSON(http.StatusCreated, AgencyIDResponse{ID: id})
}

// listAgencies documents retrieval of active agencies with cursor pagination.
// @Summary List agencies
// @Description Returns active agencies ordered by id cursor, including creator and approver details.
// @Description Set `all=true` to return the complete active collection.
// @ID listAgencies
// @Tags Agencies
// @Produce json
// @Param all query bool false "Return the complete active agency collection."
// @Param cursor query string false "Last agency ID from the previous page." format(uuid)
// @Security SessionCookie
// @Success 200 {object} AgencyListResponse "Active agencies and an optional continuation cursor."
// @Failure 400 {object} errorResponse "The query parameters are invalid."
// @Failure 401 {object} errorResponse "The session is missing, invalid, expired, or revoked."
// @Failure 403 {object} errorResponse "The account must change its password before accessing this route."
// @Failure 500 {object} errorResponse "The agencies could not be retrieved because of an internal error."
// @Router /api/v1/agencies [get]
func (h agencyHandler) listAgencies(c *gin.Context) {
	var (
		query AgencyListQuery
		ctx   = c.Request.Context()
	)

	if err := c.ShouldBindQuery(&query); err != nil || (query.Cursor != nil && *query.Cursor == uuid.Nil) {
		c.JSON(http.StatusBadRequest, errorResponse{Error: "invalid agency list query"})
		return
	}

	var params db.ListActiveAgenciesParams
	if !query.All {
		params.Limit = sql.NullInt32{Int32: systemSetupsMaxPageSize + 1, Valid: true}
		if query.Cursor != nil {
			params.CursorID = uuid.NullUUID{UUID: *query.Cursor, Valid: true}
		}
	}

	rows, err := h.repository.ListActiveAgencies(ctx, params)
	if err != nil {
		handleApiError(c, h.logger, err, "agencies", "")
		return
	}

	response := AgencyListResponse{Data: make([]AgencyResponse, 0, len(rows))}

	for _, row := range rows {
		response.Data = append(response.Data, agencyResponseFromListRow(row))
	}

	if !query.All && len(response.Data) > systemSetupsMaxPageSize {
		response.Data = response.Data[:systemSetupsMaxPageSize]
		response.HasMore = true
		response.NextCursor = &response.Data[len(response.Data)-1].ID
	}

	c.JSON(http.StatusOK, response)
}

// getAgencyByID documents retrieval of one active agency.
// @Summary Get an agency
// @Description Returns one active agency with creator, approver, and agency-type details.
// @ID getAgencyByID
// @Tags Agencies
// @Produce json
// @Param id path string true "Agency UUID" format(uuid)
// @Security SessionCookie
// @Success 200 {object} AgencyResponse "The requested agency."
// @Failure 400 {object} errorResponse "The path parameter is not a valid, non-zero UUID."
// @Failure 401 {object} errorResponse "The session is missing, invalid, expired, or revoked."
// @Failure 403 {object} errorResponse "The account must change its password before accessing this route."
// @Failure 404 {object} errorResponse "No active agency exists with this ID."
// @Failure 500 {object} errorResponse "The agency could not be retrieved because of an internal error."
// @Router /api/v1/agencies/{id} [get]
func (h agencyHandler) getAgencyByID(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil || id == uuid.Nil {
		c.JSON(http.StatusBadRequest, errorResponse{Error: "id must be a valid, non-zero UUID"})
		return
	}

	row, err := h.repository.GetAgencyByID(c.Request.Context(), id)
	if err != nil {
		handleApiError(c, h.logger, err, "agency", "")
		return
	}

	// the agency to return
	agency := agencyRecord{
		ID:                  row.ID,
		FirstName:           row.FirstName,
		LastName:            row.LastName,
		AgentCode:           row.AgentCode,
		Address:             row.Address,
		PhoneNumber:         row.PhoneNumber,
		PostCode:            row.PostCode,
		Street:              row.Street,
		Country:             row.Country,
		AgentStatus:         row.AgentStatus,
		IsCommissionPayable: row.IsCommissionPayable,
		AgencyTypeID:        row.AgencyTypeID,
		Corporate:           row.Corporate,
		OverrideDate:        row.OverrideDate,
		BirthDate:           row.BirthDate,
		AgencyTypeName:      row.AgencyTypeName,
		LicenseNumber:       row.LicenseNumber,
		Email:               row.Email,
		OldAgentNumber:      row.OldAgentNumber,
		CommissionStartDate: row.CommissionStartDate,
		CreatedAt:           row.CreatedAt,
		CreatedByName:       row.CreatedByName,
		ApprovedByName:      row.ApprovedByName,
		ApprovedAt:          row.ApprovedAt,
	}

	c.JSON(http.StatusOK, agency)
}

// updateAgency documents full replacement of an active agency.
// @Summary Update an agency
// @Description Replaces an active agency's business fields and validates that its agency type is active.
// @ID updateAgency
// @Tags Agencies
// @Accept json
// @Produce json
// @Param id path string true "Agency id" format(uuid)
// @Param request body AgencyRequest true "Replacement agency details"
// @Security SessionCookie
// @Success 200 {object} AgencyIDResponse "The agency was updated."
// @Failure 400 {object} errorResponse "Malformed JSON, unknown fields, invalid path UUID, invalid agency fields.
// @Failure 401 {object} errorResponse "The session is missing, invalid, expired, or revoked."
// @Failure 403 {object} errorResponse "The account must change its password before accessing this route."
// @Failure 404 {object} errorResponse "No active agency exists with this ID."
// @Failure 413 {object} errorResponse "The JSON request body exceeds the 1 MiB limit."
// @Failure 415 {object} errorResponse "The request Content-Type must be application/json."
// @Failure 500 {object} errorResponse "The agency could not be updated because of an internal error."
// @Router /api/v1/agencies/{id} [put]
func (h agencyHandler) updateAgency(c *gin.Context) {
	var req AgencyRequest

	id, err := uuid.Parse(c.Param("id"))
	if err != nil || id == uuid.Nil {
		c.JSON(http.StatusBadRequest, errorResponse{Error: "id must be a valid, non-zero UUID"})
		return
	}

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, errorResponse{
			Error:   "invalid request body",
			Details: describeValidationErrors(err),
		})
		return
	}

	agencyTypeID, err := uuid.Parse(req.AgencyTypeID)
	if err != nil {
		c.JSON(http.StatusBadRequest, errorResponse{
			Error:   "invalid request body",
			Details: []string{"agencyTypeId must be a valid, non-zero UUID"},
		})
		return
	}

	user, ok := getCurrentUser(c)
	if !ok {
		c.JSON(http.StatusInternalServerError, errorResponse{Error: "could not identify authenticated user"})
		return
	}

	fields := mapAgencyRequestToDB(req, agencyTypeID)

	agency := db.UpdateAgencyParams{
		ID:                  id,
		FirstName:           fields.FirstName,
		LastName:            fields.LastName,
		AgentCode:           fields.AgentCode,
		Address:             fields.Address,
		PhoneNumber:         fields.PhoneNumber,
		PostCode:            fields.PostCode,
		Street:              fields.Street,
		Country:             fields.Country,
		IsCommissionPayable: fields.IsCommissionPayable,
		AgentType:           fields.AgentType,
		Corporate:           fields.Corporate,
		OverrideDate:        fields.OverrideDate,
		BirthDate:           fields.BirthDate,
		LicenseNumber:       fields.LicenseNumber,
		Email:               fields.Email,
		OldAgentNumber:      fields.OldAgentNumber,
		CommissionStartDate: fields.CommissionStartDate,
		UpdatedBy:           uuid.NullUUID{UUID: user.ID, Valid: true},
	}

	updatedID, err := h.repository.UpdateAgency(c.Request.Context(), agency)
	if err != nil {
		handleApiError(c, h.logger, err, "agency", "")
		return
	}

	c.JSON(http.StatusOK, AgencyIDResponse{ID: updatedID})
}

// deleteAgency documents soft deletion of an active agency.
// @Summary Delete an agency
// @Description Soft deletes an active agency and records the authenticated user as the deleter.
// @ID deleteAgency
// @Tags Agencies
// @Produce json
// @Param id path string true "Agency UUID" format(uuid)
// @Security SessionCookie
// @Success 204 "The agency was deleted."
// @Failure 400 {object} errorResponse "The path parameter is not a valid, non-zero UUID."
// @Failure 401 {object} errorResponse "The session is missing, invalid, expired, or revoked."
// @Failure 403 {object} errorResponse "The account must change its password before accessing this route."
// @Failure 404 {object} errorResponse "No active agency exists with this ID."
// @Failure 500 {object} errorResponse "The agency could not be deleted because of an internal error."
// @Router /api/v1/agencies/{id} [delete]
func (h agencyHandler) deleteAgency(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil || id == uuid.Nil {
		c.JSON(http.StatusBadRequest, errorResponse{Error: "id must be a valid, non-zero UUID"})
		return
	}

	user, ok := getCurrentUser(c)
	if !ok {
		c.JSON(http.StatusInternalServerError, errorResponse{Error: "could not identify authenticated user"})
		return
	}

	if _, err := h.repository.DeleteAgency(c.Request.Context(), db.DeleteAgencyParams{
		ID: id, DeletedBy: uuid.NullUUID{UUID: user.ID, Valid: true},
	}); err != nil {
		handleApiError(c, h.logger, err, "agency", "")
		return
	}

	c.Status(http.StatusNoContent)
}

type agencyWriteFields struct {
	FirstName           string
	LastName            sql.NullString
	AgentCode           sql.NullString
	Address             sql.NullString
	PhoneNumber         sql.NullString
	PostCode            sql.NullString
	Street              sql.NullString
	Country             sql.NullString
	AgentStatus         sql.NullBool
	IsCommissionPayable sql.NullBool
	AgentType           uuid.UUID
	Corporate           sql.NullString
	OverrideDate        sql.NullTime
	BirthDate           sql.NullTime
	LicenseNumber       sql.NullString
	Email               sql.NullString
	OldAgentNumber      sql.NullString
	CommissionStartDate sql.NullTime
}

func mapAgencyRequestToDB(request AgencyRequest, agencyTypeID uuid.UUID) agencyWriteFields {
	return agencyWriteFields{
		FirstName:           request.FirstName,
		LastName:            nullableString(request.LastName),
		AgentCode:           nullableString(request.AgentCode),
		Address:             nullableString(request.Address),
		PhoneNumber:         nullableString(request.PhoneNumber),
		PostCode:            nullableString(request.PostCode),
		Street:              nullableString(request.Street),
		Country:             nullableString(request.Country),
		IsCommissionPayable: nullableBool(request.IsCommissionPayable),
		AgentType:           agencyTypeID,
		Corporate:           nullableString(request.Corporate),
		OverrideDate:        sqlNullableTime(request.OverrideDate),
		BirthDate:           sqlNullableTime(request.BirthDate),
		LicenseNumber:       nullableString(request.LicenseNumber),
		Email:               nullableString(request.Email),
		OldAgentNumber:      nullableString(request.OldAgentNumber),
		CommissionStartDate: sqlNullableTime(request.CommissionStartDate),
	}
}

func nullableString(value *string) sql.NullString {
	if value == nil {
		return sql.NullString{}
	}
	return sql.NullString{String: *value, Valid: true}
}

func nullableBool(value *bool) sql.NullBool {
	if value == nil {
		return sql.NullBool{}
	}
	return sql.NullBool{Bool: *value, Valid: true}
}

func sqlNullableTime(value *time.Time) sql.NullTime {
	if value == nil {
		return sql.NullTime{}
	}
	return sql.NullTime{Time: *value, Valid: true}
}

type agencyRecord struct {
	ID                  uuid.UUID
	FirstName           string
	LastName            sql.NullString
	AgentCode           sql.NullString
	Address             sql.NullString
	PhoneNumber         sql.NullString
	PostCode            sql.NullString
	Street              sql.NullString
	Country             sql.NullString
	AgentStatus         sql.NullBool
	IsCommissionPayable sql.NullBool
	AgencyTypeID        uuid.NullUUID
	AgencyTypeName      sql.NullString
	Corporate           sql.NullString
	OverrideDate        sql.NullTime
	BirthDate           sql.NullTime
	LicenseNumber       sql.NullString
	Email               sql.NullString
	OldAgentNumber      sql.NullString
	CommissionStartDate sql.NullTime
	CreatedAt           time.Time
	CreatedByName       *string
	ApprovedAt          sql.NullTime
	ApprovedByName      *string
}

func agencyRecordFromListRow(row db.ListActiveAgenciesRow) agencyRecord {
	return agencyRecord{
		ID:                  row.ID,
		FirstName:           row.FirstName,
		LastName:            row.LastName,
		AgentCode:           row.AgentCode,
		Address:             row.Address,
		PhoneNumber:         row.PhoneNumber,
		PostCode:            row.PostCode,
		Street:              row.Street,
		Country:             row.Country,
		AgentStatus:         row.AgentStatus,
		IsCommissionPayable: row.IsCommissionPayable,
		AgencyTypeID:        row.AgencyTypeID,
		AgencyTypeName:      row.AgencyTypeName,
		Corporate:           row.Corporate,
		OverrideDate:        row.OverrideDate,
		BirthDate:           row.BirthDate,
		LicenseNumber:       row.LicenseNumber,
		Email:               row.Email,
		OldAgentNumber:      row.OldAgentNumber,
		CommissionStartDate: row.CommissionStartDate,
		CreatedAt:           row.CreatedAt,
		CreatedByName:       row.CreatedByName,
		ApprovedByName:      row.ApprovedByName,
		ApprovedAt:          row.ApprovedAt,
	}
}

func agencyResponseFromListRow(row db.ListActiveAgenciesRow) AgencyResponse {
	return agencyResponseFromRecord(agencyRecordFromListRow(row))
}

func agencyResponseFromRecord(row agencyRecord) AgencyResponse {
	return AgencyResponse{
		ID:                  row.ID,
		FirstName:           row.FirstName,
		LastName:            agencyString(row.LastName),
		AgentCode:           agencyString(row.AgentCode),
		Address:             agencyString(row.Address),
		PhoneNumber:         agencyString(row.PhoneNumber),
		PostCode:            agencyString(row.PostCode),
		Street:              agencyString(row.Street),
		Country:             agencyString(row.Country),
		AgentStatus:         agencyBool(row.AgentStatus),
		IsCommissionPayable: agencyBool(row.IsCommissionPayable),
		AgencyType:          agencyTypeReference(row.AgencyTypeID, row.AgencyTypeName),
		Corporate:           agencyString(row.Corporate),
		OverrideDate:        nullableTime(row.OverrideDate),
		BirthDate:           nullableTime(row.BirthDate),
		LicenseNumber:       agencyString(row.LicenseNumber),
		Email:               agencyString(row.Email),
		OldAgentNumber:      agencyString(row.OldAgentNumber),
		CommissionStartDate: nullableTime(row.CommissionStartDate),
		CreatedAt:           row.CreatedAt,
		CreatedBy:           row.CreatedByName,
		ApprovedAt:          nullableTime(row.ApprovedAt),
		ApprovedBy:          row.ApprovedByName,
	}
}

func agencyTypeReference(id uuid.NullUUID, name sql.NullString) *AgencyTypeReference {
	if !id.Valid || !name.Valid {
		return nil
	}
	return &AgencyTypeReference{ID: id.UUID, Name: name.String}
}

func agencyString(value sql.NullString) *string {
	if !value.Valid {
		return nil
	}
	return &value.String
}

func agencyBool(value sql.NullBool) *bool {
	if !value.Valid {
		return nil
	}
	return &value.Bool
}
