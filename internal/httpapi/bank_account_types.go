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

type BankAccountTypeRepository interface {
	CreateBankAccountType(context.Context, db.CreateBankAccountTypeParams) (uuid.UUID, error)
	GetBankAccountTypeByID(context.Context, uuid.UUID) (db.GetBankAccountTypeByIDRow, error)
	ListActiveBankAccountTypes(context.Context) ([]db.ListActiveBankAccountTypesRow, error)
	UpdateBankAccountType(context.Context, db.UpdateBankAccountTypeParams) (uuid.UUID, error)
	DeleteBankAccountType(context.Context, db.DeleteBankAccountTypeParams) (uuid.UUID, error)
}

type bankAccountTypeHandler struct {
	logger     *slog.Logger
	repository BankAccountTypeRepository
	cache      SystemSetupsCache
}

type BankAccountTypeListQuery struct {
	Cursor *uuid.UUID `form:"cursor" format:"uuid"`
	All    bool       `form:"all"`
}

type BankAccountTypeRequest struct {
	Name        string  `json:"name" binding:"required,min=2,max=255" example:"Savings"`
	Description *string `json:"description,omitempty" binding:"omitnil,max=1000" example:"An account used for savings."`
} // @name BankAccountTypeRequest

type BankAccountTypeListItem struct {
	ID          uuid.UUID `json:"id" format:"uuid"`
	Name        string    `json:"name" example:"Savings"`
	Description *string   `json:"description,omitempty" example:"An account used for savings."`
} // @name BankAccountTypeListItem

type BankAccountTypeListResponse struct {
	Data []BankAccountTypeListItem `json:"data"`
} // @name BankAccountTypeListResponse

type BankAccountTypeIDResponse struct {
	ID uuid.UUID `json:"id" format:"uuid"`
} // @name BankAccountTypeIDResponse

type BankAccountTypeResponse struct {
	ID          uuid.UUID  `json:"id" format:"uuid"`
	Name        string     `json:"name" example:"Savings"`
	Description *string    `json:"description,omitempty" example:"An account used for savings."`
	CreatedAt   time.Time  `json:"createdAt" format:"date-time"`
	CreatedBy   *string    `json:"createdBy,omitempty" example:"Ada Lovelace"`
	UpdatedAt   *time.Time `json:"updatedAt,omitzero" format:"date-time"`
	UpdatedBy   *string    `json:"updatedBy,omitzero" example:"Ada Lovelace"`
} // @name BankAccountTypeResponse

const allBankAccountTypesCacheKey = "bank_account_types:all"

func RegisterBankAccountTypeRoutes(router *gin.Engine, logger *slog.Logger, repository BankAccountTypeRepository, cache SystemSetupsCache, requireSession gin.HandlerFunc) {
	handler := bankAccountTypeHandler{logger: logger, repository: repository, cache: cache}
	bankAccountTypes := router.Group("/api/v1/bank-account-types")
	bankAccountTypes.Use(requireSession)
	bankAccountTypes.POST("", handler.createBankAccountType)
	bankAccountTypes.GET("", handler.listBankAccountTypes)
	bankAccountTypes.GET("/:id", handler.getBankAccountTypeByID)
	bankAccountTypes.PUT("/:id", handler.updateBankAccountType)
	bankAccountTypes.DELETE("/:id", handler.deleteBankAccountType)
}

// createBankAccountType documents creation of a bank account type.
// @Summary Create a bank account type
// @Description Creates an active bank account type.
// @ID createBankAccountType
// @Tags Bank Account Types
// @Accept json
// @Produce json
// @Param request body BankAccountTypeRequest true "Bank account type details"
// @Security SessionCookie
// @Success 201 {object} BankAccountTypeIDResponse "The bank account type was created."
// @Failure 400 {object} errorResponse "Malformed JSON, unknown fields, or invalid bank account type fields."
// @Failure 401 {object} errorResponse "The session is missing, invalid, expired, or revoked."
// @Failure 403 {object} errorResponse "The account must change its password before accessing this route."
// @Failure 413 {object} errorResponse "The JSON request body exceeds the 1 MiB limit."
// @Failure 415 {object} errorResponse "The request Content-Type must be application/json."
// @Failure 500 {object} errorResponse "The bank account type could not be created because of an internal error."
// @Router /api/v1/bank-account-types [post]
func (h bankAccountTypeHandler) createBankAccountType(c *gin.Context) {
	var request BankAccountTypeRequest
	if !bindJSON(c, &request) {
		return
	}

	user, ok := getCurrentUser(c)
	if !ok {
		c.JSON(http.StatusInternalServerError, errorResponse{Error: "could not identify authenticated user"})
		return
	}

	id, err := h.repository.CreateBankAccountType(c.Request.Context(), db.CreateBankAccountTypeParams{
		Name: request.Name, Description: request.Description,
		CreatedBy: uuid.NullUUID{UUID: user.ID, Valid: true},
	})
	if err != nil {
		handleApiError(c, h.logger, err, "bank account type", "")
		return
	}

	h.invalidateAllBankAccountTypesCache(c.Request.Context())
	c.Header("Location", "/api/v1/bank-account-types/"+id.String())
	c.JSON(http.StatusCreated, BankAccountTypeIDResponse{ID: id})
}

// listBankAccountTypes documents full-list and cursor-paginated bank account type queries.
// @Summary List bank account types
// @Description Returns active bank account types.
// @ID listBankAccountTypes
// @Tags Bank Account Types
// @Produce json
// @Security SessionCookie
// @Success 200 {object} BankAccountTypeListResponse "The active bank account types and optional continuation cursor."
// @Failure 400 {object} errorResponse "The query parameters are invalid."
// @Failure 401 {object} errorResponse "The session is missing, invalid, expired, or revoked."
// @Failure 403 {object} errorResponse "The account must change its password before accessing this route."
// @Failure 500 {object} errorResponse "The bank account types could not be retrieved because of an internal error."
// @Router /api/v1/bank-account-types [get]
func (h bankAccountTypeHandler) listBankAccountTypes(c *gin.Context) {

	ctx := c.Request.Context()
	response := BankAccountTypeListResponse{Data: make([]BankAccountTypeListItem, 0)}

	if cached, found := h.readAllBankAccountTypesCache(ctx); found {
		c.JSON(http.StatusOK, cached)
		return
	}

	rows, err := h.repository.ListActiveBankAccountTypes(ctx)
	if err != nil {
		handleApiError(c, h.logger, err, "bank account types", "")
		return
	}

	for _, row := range rows {
		response.Data = append(response.Data, BankAccountTypeListItem{ID: row.ID, Name: row.Name, Description: row.Description})
	}

	h.writeAllBankAccountTypesCache(ctx, response)

	c.JSON(http.StatusOK, response)
}

// getBankAccountTypeByID documents retrieval of one active bank account type.
// @Summary Get a bank account type
// @Description Returns one active bank account type, including creator and updater display names when available.
// @ID getBankAccountTypeByID
// @Tags Bank Account Types
// @Produce json
// @Param id path string true "Bank account type id" format(uuid)
// @Security SessionCookie
// @Success 200 {object} BankAccountTypeResponse "The requested bank account type."
// @Failure 400 {object} errorResponse "The path parameter is not a valid UUID."
// @Failure 401 {object} errorResponse "The session is missing, invalid, expired, or revoked."
// @Failure 403 {object} errorResponse "The account must change its password before accessing this route."
// @Failure 404 {object} errorResponse "No active bank account type exists with this ID."
// @Failure 500 {object} errorResponse "The bank account type could not be retrieved because of an internal error."
// @Router /api/v1/bank-account-types/{id} [get]
func (h bankAccountTypeHandler) getBankAccountTypeByID(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, errorResponse{Error: "id must be a valid UUID"})
		return
	}

	row, err := h.repository.GetBankAccountTypeByID(c.Request.Context(), id)
	if err != nil {
		handleApiError(c, h.logger, err, "bank account type", "")
		return
	}

	c.JSON(http.StatusOK, BankAccountTypeResponse{
		ID: row.ID, Name: row.Name, Description: row.Description,
		CreatedAt: row.CreatedAt, CreatedBy: row.CreatedByName,
		UpdatedAt: nullableTime(row.UpdatedAt), UpdatedBy: row.UpdatedByName,
	})
}

// updateBankAccountType documents full replacement of an active bank account type.
// @Summary Update a bank account type
// @Description Replaces the active bank account type's name and description.
// @Tags Bank Account Types
// @Accept json
// @Produce json
// @Param id path string true "Bank account type UUID" format(uuid)
// @Param request body BankAccountTypeRequest true "Replacement bank account type details"
// @Security SessionCookie
// @Success 200 {object} BankAccountTypeIDResponse "The bank account type was updated."
// @Failure 400 {object} errorResponse "Malformed JSON, unknown fields, invalid path UUID, or invalid bank account type fields."
// @Failure 401 {object} errorResponse "The session is missing, invalid, expired, or revoked."
// @Failure 403 {object} errorResponse "The account must change its password before accessing this route."
// @Failure 404 {object} errorResponse "No active bank account type exists with this ID."
// @Failure 413 {object} errorResponse "The JSON request body exceeds the 1 MiB limit."
// @Failure 415 {object} errorResponse "The request Content-Type must be application/json."
// @Failure 500 {object} errorResponse "The bank account type could not be updated because of an internal error."
// @Router /api/v1/bank-account-types/{id} [put]
func (h bankAccountTypeHandler) updateBankAccountType(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, errorResponse{Error: "id must be a valid uuid"})
		return
	}

	var request BankAccountTypeRequest
	if !bindJSON(c, &request) {
		return
	}

	user, ok := getCurrentUser(c)
	if !ok {
		c.JSON(http.StatusInternalServerError, errorResponse{Error: "could not identify authenticated user"})
		return
	}

	updatedID, err := h.repository.UpdateBankAccountType(c.Request.Context(), db.UpdateBankAccountTypeParams{
		ID: id, Name: request.Name, Description: request.Description,
		UpdatedBy: uuid.NullUUID{UUID: user.ID, Valid: true},
	})
	if err != nil {
		handleApiError(c, h.logger, err, "bank account type", "")
		return
	}

	h.invalidateAllBankAccountTypesCache(c.Request.Context())
	c.JSON(http.StatusOK, BankAccountTypeIDResponse{ID: updatedID})
}

// deleteBankAccountType documents soft deletion of an active bank account type.
// @Summary Delete a bank account type
// @Description Soft-deletes the active bank account type; the record remains in the database and is excluded from active reads.
// @ID deleteBankAccountType
// @Tags Bank Account Types
// @Produce json
// @Param id path string true "Bank account type UUID" format(uuid)
// @Security SessionCookie
// @Success 204 "The bank account type was deleted."
// @Failure 400 {object} errorResponse "The path parameter is not a valid UUID."
// @Failure 401 {object} errorResponse "The session is missing, invalid, expired, or revoked."
// @Failure 403 {object} errorResponse "The account must change its password before accessing this route."
// @Failure 404 {object} errorResponse "No active bank account type exists with this ID."
// @Failure 500 {object} errorResponse "The bank account type could not be deleted because of an internal error."
// @Router /api/v1/bank-account-types/{id} [delete]
func (h bankAccountTypeHandler) deleteBankAccountType(c *gin.Context) {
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

	if _, err := h.repository.DeleteBankAccountType(c.Request.Context(), db.DeleteBankAccountTypeParams{
		ID: id, DeletedBy: uuid.NullUUID{UUID: user.ID, Valid: true},
	}); err != nil {
		handleApiError(c, h.logger, err, "bank account type", "")
		return
	}

	h.invalidateAllBankAccountTypesCache(c.Request.Context())
	c.Status(http.StatusNoContent)
}

func (h bankAccountTypeHandler) readAllBankAccountTypesCache(ctx context.Context) (BankAccountTypeListResponse, bool) {
	if h.cache == nil {
		return BankAccountTypeListResponse{}, false
	}

	cached, found, err := h.cache.Get(ctx, allBankAccountTypesCacheKey)
	if err != nil {
		h.logger.WarnContext(ctx, "read active bank account types list cache", "error", err)
		return BankAccountTypeListResponse{}, false
	}

	if !found {
		return BankAccountTypeListResponse{}, false
	}

	var response BankAccountTypeListResponse
	if err := json.Unmarshal([]byte(cached), &response); err != nil {
		h.logger.WarnContext(ctx, "decode active bank account types list cache", "cache_key", allBankAccountTypesCacheKey, "error", err)
		h.invalidateAllBankAccountTypesCache(ctx)
		return BankAccountTypeListResponse{}, false
	}

	if response.Data == nil {
		h.logger.WarnContext(ctx, "incomplete active bank account types list cache", "cache_key", allBankAccountTypesCacheKey)
		h.invalidateAllBankAccountTypesCache(ctx)
		return BankAccountTypeListResponse{}, false
	}

	return response, true
}

func (h bankAccountTypeHandler) writeAllBankAccountTypesCache(ctx context.Context, response BankAccountTypeListResponse) {
	if h.cache == nil {
		return
	}

	encoded, err := json.Marshal(response)
	if err != nil {
		h.logger.WarnContext(ctx, "encode active bank account types list cache", "error", err)
		return
	}
	if err := h.cache.Set(ctx, allBankAccountTypesCacheKey, string(encoded), systemSetupsCacheTTL); err != nil {
		h.logger.WarnContext(ctx, "write active bank account types list cache", "error", err)
	}
}

func (h bankAccountTypeHandler) invalidateAllBankAccountTypesCache(ctx context.Context) {
	if h.cache == nil {
		return
	}
	if err := h.cache.Delete(ctx, allBankAccountTypesCacheKey); err != nil {
		h.logger.WarnContext(ctx, "delete active bank account types list cache", "cache_key", allBankAccountTypesCacheKey, "error", err)
	}
}
