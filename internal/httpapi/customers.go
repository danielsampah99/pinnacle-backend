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

type CustomerRepository interface {
	CreateCustomer(ctx context.Context, arg db.CreateCustomerParams) (uuid.UUID, error)
	GetCustomerByID(ctx context.Context, id uuid.UUID) (db.GetCustomerByIDRow, error)
	ListActiveCustomers(ctx context.Context, arg db.ListActiveCustomersParams) ([]db.ListActiveCustomersRow, error)
	UpdateCustomer(ctx context.Context, arg db.UpdateCustomerParams) (uuid.UUID, error)
	DeleteCustomer(ctx context.Context, arg db.DeleteCustomerParams) (uuid.UUID, error)
}

type customerHandler struct {
	logger     *slog.Logger
	repository CustomerRepository
}

type CustomerListQuery struct {
	Cursor *string `form:"cursor" format:"uuid"`
	All    bool    `form:"all"`
}

type CustomerRequest struct {
	FirstName      string     `json:"firstName" binding:"required,min=2,max=100" example:"Ada"`
	LastName       *string    `json:"lastName,omitempty" binding:"omitempty,max=100" example:"Lovelace"`
	CustomerNumber *string    `json:"customerNumber,omitempty" binding:"omitempty,max=40" example:"CUS-1001"`
	Address        *string    `json:"address,omitempty" binding:"omitempty,max=200" example:"12 High Street"`
	PhoneNumber    *string    `json:"phoneNumber,omitempty" binding:"omitempty,max=12" example:"0241234567"`
	BirthDate      *time.Time `json:"birthDate,omitempty" format:"date-time"`
	Age            *int32     `json:"age,omitempty" binding:"omitempty,gte=0" minimum:"0" example:"36"`
} // @name CustomerRequest

type CustomerResponse struct {
	ID             uuid.UUID  `json:"id" format:"uuid"`
	FirstName      string     `json:"firstName" example:"Ada"`
	LastName       *string    `json:"lastName,omitempty" example:"Lovelace"`
	CustomerNumber *string    `json:"customerNumber,omitempty" example:"CUS-1001"`
	Address        *string    `json:"address,omitempty" example:"12 High Street"`
	PhoneNumber    *string    `json:"phoneNumber,omitempty" example:"0241234567"`
	BirthDate      *time.Time `json:"birthDate,omitempty" format:"date-time"`
	Age            *int32     `json:"age,omitempty" example:"36"`
	CreatedAt      time.Time  `json:"createdAt" format:"date-time"`
	CreatedBy      *string    `json:"createdBy,omitempty" example:"Ada Lovelace"`
} // @name CustomerResponse

type CustomerListResponse struct {
	Data       []CustomerResponse `json:"data"`
	NextCursor *uuid.UUID         `json:"nextCursor,omitempty" format:"uuid"`
	HasMore    bool               `json:"hasMore"`
} // @name CustomerListResponse

type CustomerIDResponse struct {
	ID uuid.UUID `json:"id" format:"uuid"`
} // @name CustomerIDResponse

func RegisterCustomerRoutes(router *gin.Engine, logger *slog.Logger, repository CustomerRepository, requireSession gin.HandlerFunc) {
	handler := customerHandler{logger: logger, repository: repository}
	customers := router.Group("/api/v1/customers")
	customers.Use(requireSession)
	customers.POST("", handler.createCustomer)
	customers.GET("", handler.listCustomers)
	customers.GET("/:id", handler.getCustomerByID)
	customers.PUT("/:id", handler.updateCustomer)
	customers.DELETE("/:id", handler.deleteCustomer)
}

// createCustomer documents creation of a customer.
// @Summary Create a customer
// @Description Creates a customer and records the authenticated user as its creator.
// @ID createCustomer
// @Tags Customers
// @Accept json
// @Produce json
// @Param request body CustomerRequest true "Customer details"
// @Security SessionCookie
// @Success 201 {object} CustomerIDResponse "The customer was created and its resource URI is returned in Location."
// @Failure 400 {object} errorResponse "Malformed JSON, unknown fields, or invalid customer fields."
// @Failure 401 {object} errorResponse "The session is missing, invalid, expired, or revoked."
// @Failure 403 {object} errorResponse "The account must change its password before accessing this route."
// @Failure 413 {object} errorResponse "The JSON request body exceeds the 1 MiB limit."
// @Failure 415 {object} errorResponse "The request Content-Type must be application/json."
// @Failure 500 {object} errorResponse "The customer could not be created because of an internal error."
// @Router /api/v1/customers [post]
func (h customerHandler) createCustomer(c *gin.Context) {
	var request CustomerRequest
	if !bindJSON(c, &request) {
		return
	}

	user, ok := getCurrentUser(c)
	if !ok {
		c.JSON(http.StatusInternalServerError, errorResponse{Error: "could not identify authenticated user"})
		return
	}

	fields := mapCustomerRequestToDB(request)
	id, err := h.repository.CreateCustomer(c.Request.Context(), db.CreateCustomerParams{
		FirstName:      fields.FirstName,
		LastName:       fields.LastName,
		CustomerNumber: fields.CustomerNumber,
		Address:        fields.Address,
		PhoneNumber:    fields.PhoneNumber,
		BirthDate:      fields.BirthDate,
		Age:            fields.Age,
		CreatedBy:      uuid.NullUUID{UUID: user.ID, Valid: true},
	})
	if err != nil {
		handleApiError(c, h.logger, err, "customer", "")
		return
	}

	c.Header("Location", "/api/v1/customers/"+id.String())
	c.JSON(http.StatusCreated, CustomerIDResponse{ID: id})
}

// listCustomers documents retrieval of active customers with cursor pagination.
// @Summary List customers
// @Description Returns active customers ordered by id cursor, including creator details.
// @Description Set `all=true` to return the complete active collection.
// @ID listCustomers
// @Tags Customers
// @Produce json
// @Param all query bool false "Return the complete active customer collection."
// @Param cursor query string false "Last customer ID from the previous page." format(uuid)
// @Security SessionCookie
// @Success 200 {object} CustomerListResponse "Active customers and an optional continuation cursor."
// @Failure 400 {object} errorResponse "The query parameters are invalid."
// @Failure 401 {object} errorResponse "The session is missing, invalid, expired, or revoked."
// @Failure 403 {object} errorResponse "The account must change its password before accessing this route."
// @Failure 500 {object} errorResponse "The customers could not be retrieved because of an internal error."
// @Router /api/v1/customers [get]
func (h customerHandler) listCustomers(c *gin.Context) {
	var query CustomerListQuery
	if err := c.ShouldBindQuery(&query); err != nil {
		c.JSON(http.StatusBadRequest, errorResponse{Error: "invalid customer list query"})
		return
	}
	var cursor *uuid.UUID
	if query.Cursor != nil {
		parsedCursor, err := uuid.Parse(*query.Cursor)
		if err != nil || parsedCursor == uuid.Nil {
			c.JSON(http.StatusBadRequest, errorResponse{Error: "invalid customer list query"})
			return
		}
		cursor = &parsedCursor
	}

	var params db.ListActiveCustomersParams
	if !query.All {
		params.Limit = sql.NullInt32{Int32: systemSetupsMaxPageSize + 1, Valid: true}
		if cursor != nil {
			params.CursorID = uuid.NullUUID{UUID: *cursor, Valid: true}
		}
	}

	rows, err := h.repository.ListActiveCustomers(c.Request.Context(), params)
	if err != nil {
		handleApiError(c, h.logger, err, "customers", "")
		return
	}

	response := CustomerListResponse{Data: make([]CustomerResponse, 0, len(rows))}
	for _, row := range rows {
		response.Data = append(response.Data, customerResponseFromListRow(row))
	}

	if !query.All && len(response.Data) > systemSetupsMaxPageSize {
		response.Data = response.Data[:systemSetupsMaxPageSize]
		response.HasMore = true
		response.NextCursor = &response.Data[len(response.Data)-1].ID
	}

	c.JSON(http.StatusOK, response)
}

// getCustomerByID documents retrieval of one active customer.
// @Summary Get a customer
// @Description Returns one active customer with creator details.
// @ID getCustomerByID
// @Tags Customers
// @Produce json
// @Param id path string true "Customer UUID" format(uuid)
// @Security SessionCookie
// @Success 200 {object} CustomerResponse "The requested customer."
// @Failure 400 {object} errorResponse "The path parameter is not a valid, non-zero UUID."
// @Failure 401 {object} errorResponse "The session is missing, invalid, expired, or revoked."
// @Failure 403 {object} errorResponse "The account must change its password before accessing this route."
// @Failure 404 {object} errorResponse "No active customer exists with this ID."
// @Failure 500 {object} errorResponse "The customer could not be retrieved because of an internal error."
// @Router /api/v1/customers/{id} [get]
func (h customerHandler) getCustomerByID(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil || id == uuid.Nil {
		c.JSON(http.StatusBadRequest, errorResponse{Error: "id must be a valid, non-zero UUID"})
		return
	}

	row, err := h.repository.GetCustomerByID(c.Request.Context(), id)
	if err != nil {
		handleApiError(c, h.logger, err, "customer", "")
		return
	}

	c.JSON(http.StatusOK, customerResponseFromRecord(customerRecordFromGetRow(row)))
}

// updateCustomer documents full replacement of an active customer.
// @Summary Update a customer
// @Description Replaces an active customer's profile fields and records the authenticated user as its updater.
// @ID updateCustomer
// @Tags Customers
// @Accept json
// @Produce json
// @Param id path string true "Customer UUID" format(uuid)
// @Param request body CustomerRequest true "Replacement customer details"
// @Security SessionCookie
// @Success 200 {object} CustomerIDResponse "The customer was updated."
// @Failure 400 {object} errorResponse "Malformed JSON, unknown fields, invalid path UUID, or invalid customer fields."
// @Failure 401 {object} errorResponse "The session is missing, invalid, expired, or revoked."
// @Failure 403 {object} errorResponse "The account must change its password before accessing this route."
// @Failure 404 {object} errorResponse "No active customer exists with this ID."
// @Failure 413 {object} errorResponse "The JSON request body exceeds the 1 MiB limit."
// @Failure 415 {object} errorResponse "The request Content-Type must be application/json."
// @Failure 500 {object} errorResponse "The customer could not be updated because of an internal error."
// @Router /api/v1/customers/{id} [put]
func (h customerHandler) updateCustomer(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil || id == uuid.Nil {
		c.JSON(http.StatusBadRequest, errorResponse{Error: "id must be a valid, non-zero UUID"})
		return
	}

	var request CustomerRequest
	if !bindJSON(c, &request) {
		return
	}

	user, ok := getCurrentUser(c)
	if !ok {
		c.JSON(http.StatusInternalServerError, errorResponse{Error: "could not identify authenticated user"})
		return
	}

	fields := mapCustomerRequestToDB(request)
	updatedID, err := h.repository.UpdateCustomer(c.Request.Context(), db.UpdateCustomerParams{
		ID:             id,
		FirstName:      fields.FirstName,
		LastName:       fields.LastName,
		CustomerNumber: fields.CustomerNumber,
		Address:        fields.Address,
		PhoneNumber:    fields.PhoneNumber,
		BirthDate:      fields.BirthDate,
		Age:            fields.Age,
		UpdatedBy:      uuid.NullUUID{UUID: user.ID, Valid: true},
	})
	if err != nil {
		handleApiError(c, h.logger, err, "customer", "")
		return
	}

	c.JSON(http.StatusOK, CustomerIDResponse{ID: updatedID})
}

// deleteCustomer documents soft deletion of an active customer.
// @Summary Delete a customer
// @Description Soft deletes an active customer and records the authenticated user as its deleter.
// @ID deleteCustomer
// @Tags Customers
// @Produce json
// @Param id path string true "Customer UUID" format(uuid)
// @Security SessionCookie
// @Success 204 "The customer was deleted."
// @Failure 400 {object} errorResponse "The path parameter is not a valid, non-zero UUID."
// @Failure 401 {object} errorResponse "The session is missing, invalid, expired, or revoked."
// @Failure 403 {object} errorResponse "The account must change its password before accessing this route."
// @Failure 404 {object} errorResponse "No active customer exists with this ID."
// @Failure 500 {object} errorResponse "The customer could not be deleted because of an internal error."
// @Router /api/v1/customers/{id} [delete]
func (h customerHandler) deleteCustomer(c *gin.Context) {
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

	if _, err := h.repository.DeleteCustomer(c.Request.Context(), db.DeleteCustomerParams{
		ID: id, DeletedBy: uuid.NullUUID{UUID: user.ID, Valid: true},
	}); err != nil {
		handleApiError(c, h.logger, err, "customer", "")
		return
	}

	c.Status(http.StatusNoContent)
}

type customerWriteFields struct {
	FirstName      string
	LastName       sql.NullString
	CustomerNumber sql.NullString
	Address        sql.NullString
	PhoneNumber    sql.NullString
	BirthDate      sql.NullTime
	Age            sql.NullInt32
}

func mapCustomerRequestToDB(request CustomerRequest) customerWriteFields {
	fields := customerWriteFields{
		FirstName:      request.FirstName,
		LastName:       nullableString(request.LastName),
		CustomerNumber: nullableString(request.CustomerNumber),
		Address:        nullableString(request.Address),
		PhoneNumber:    nullableString(request.PhoneNumber),
		Age:            customerNullableInt32(request.Age),
	}
	if request.BirthDate != nil {
		fields.BirthDate = sql.NullTime{Time: *request.BirthDate, Valid: true}
	}
	return fields
}

func customerNullableInt32(value *int32) sql.NullInt32 {
	if value == nil {
		return sql.NullInt32{}
	}
	return sql.NullInt32{Int32: *value, Valid: true}
}

type customerRecord struct {
	ID             uuid.UUID
	FirstName      string
	LastName       sql.NullString
	CustomerNumber sql.NullString
	Address        sql.NullString
	PhoneNumber    sql.NullString
	BirthDate      sql.NullTime
	Age            sql.NullInt32
	CreatedAt      time.Time
	CreatedByName  *string
}

func customerRecordFromGetRow(row db.GetCustomerByIDRow) customerRecord {
	return customerRecord{
		ID:             row.ID,
		FirstName:      row.FirstName,
		LastName:       row.LastName,
		CustomerNumber: row.CustomerNumber,
		Address:        row.Address,
		PhoneNumber:    row.PhoneNumber,
		BirthDate:      row.BirthDate,
		Age:            row.Age,
		CreatedAt:      row.CreatedAt,
		CreatedByName:  row.CreatedByName,
	}
}

func customerResponseFromListRow(row db.ListActiveCustomersRow) CustomerResponse {
	return customerResponseFromRecord(customerRecord{
		ID:             row.ID,
		FirstName:      row.FirstName,
		LastName:       row.LastName,
		CustomerNumber: row.CustomerNumber,
		Address:        row.Address,
		PhoneNumber:    row.PhoneNumber,
		BirthDate:      row.BirthDate,
		Age:            row.Age,
		CreatedAt:      row.CreatedAt,
		CreatedByName:  row.CreatedByName,
	})
}

func customerResponseFromRecord(record customerRecord) CustomerResponse {
	return CustomerResponse{
		ID:             record.ID,
		FirstName:      record.FirstName,
		LastName:       nullableStringPointer(record.LastName),
		CustomerNumber: nullableStringPointer(record.CustomerNumber),
		Address:        nullableStringPointer(record.Address),
		PhoneNumber:    nullableStringPointer(record.PhoneNumber),
		BirthDate:      nullableTime(record.BirthDate),
		Age:            nullableInt32Pointer(record.Age),
		CreatedAt:      record.CreatedAt,
		CreatedBy:      record.CreatedByName,
	}
}

func nullableStringPointer(value sql.NullString) *string {
	if !value.Valid {
		return nil
	}
	return &value.String
}

func nullableInt32Pointer(value sql.NullInt32) *int32 {
	if !value.Valid {
		return nil
	}
	return &value.Int32
}
