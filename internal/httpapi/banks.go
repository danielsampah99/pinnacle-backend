package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"pinnacle-backend/internal/db"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type BankSetupRepository interface {
	CreateBank(context.Context, db.CreateBankParams) (uuid.UUID, error)
	GetBankByID(context.Context, uuid.UUID) (db.GetBankByIDRow, error)
	ListActiveBanks(context.Context) ([]db.ListActiveBanksRow, error)
	ListInfiniteActiveBanks(context.Context, uuid.NullUUID) ([]db.ListInfiniteActiveBanksRow, error)
	UpdateBank(context.Context, db.UpdateBankParams) (uuid.UUID, error)
	DeleteBank(context.Context, db.DeleteBankParams) (uuid.UUID, error)
	ListActiveBankBranches(context.Context, uuid.UUID) ([]db.ListActiveBankBranchesRow, error)
	ListInfiniteActiveBankBranches(context.Context, db.ListInfiniteActiveBankBranchesParams) ([]db.ListInfiniteActiveBankBranchesRow, error)
	CreateBankBranch(context.Context, db.CreateBankBranchParams) (db.CreateBankBranchRow, error)
	GetBankBranchByID(context.Context, db.GetBankBranchByIDParams) (db.GetBankBranchByIDRow, error)
	UpdateBankBranch(context.Context, db.UpdateBankBranchParams) (uuid.UUID, error)
	DeleteBankBranch(context.Context, db.DeleteBankBranchParams) (uuid.UUID, error)
}

type bankSetupHandler struct {
	logger     *slog.Logger
	repository BankSetupRepository
	cache      SystemSetupsCache
}

type CreateBankReq struct {
	Name      string `json:"name" binding:"required,min=2,max=255" example:"Pinnacle Bank"`
	Prefix    string `json:"prefix" binding:"required,max=64" example:"PIN"`
	SwiftCode string `json:"swiftCode" binding:"required,min=8,max=11" example:"CAL33"`
} // @name CreateBankRequest

type CreateBankBranchReq struct {
	Name string `json:"name" binding:"required,min=2,max=255" example:"Downtown Branch"`
} // @name CreateBankBranchRequest

type BankListQuery struct {
	Cursor *uuid.UUID `form:"cursor" format:"uuid"`
	All    bool       `form:"all"`
} // @name BankListQuery

type BankListItem struct {
	ID                uuid.UUID `json:"id" format:"uuid"`
	Name              string    `json:"name"`
	Prefix            string    `json:"prefix"`
	SwiftCode         string    `json:"swiftCode"`
	ActiveBranchCount int64     `json:"activeBranchCount"`
} // @name BankListItem

type BankListResponse struct {
	Data       []BankListItem `json:"data"`
	NextCursor *uuid.UUID     `json:"nextCursor,omitempty" format:"uuid"`
	HasMore    bool           `json:"hasMore"`
} // @name BankListResponse

type BankBranchListItem struct {
	ID   uuid.UUID `json:"id" format:"uuid"`
	Name string    `json:"name"`
} // @name BankBranchListItem

type BankBranchListResponse struct {
	Data       []BankBranchListItem `json:"data"`
	NextCursor *uuid.UUID           `json:"nextCursor,omitempty" format:"uuid"`
	HasMore    bool                 `json:"hasMore"`
} // @name BankBranchListResponse

type BankResponse struct {
	ID        uuid.UUID            `json:"id" format:"uuid"`
	Name      string               `json:"name"`
	Prefix    string               `json:"prefix"`
	SwiftCode string               `json:"swiftCode"`
	Branches  []BankBranchListItem `json:"branches"`
	CreatedAt time.Time            `json:"createdAt" format:"date-time"`
	CreatedBy *string              `json:"createdBy,omitempty"`
	UpdatedAt *time.Time           `json:"updatedAt,omitzero" format:"date-time"`
	UpdatedBy *string              `json:"updatedBy,omitzero"`
} // @name BankResponse

type BankBranchResponse struct {
	ID        uuid.UUID  `json:"id" format:"uuid"`
	BankID    uuid.UUID  `json:"bankId" format:"uuid"`
	Name      string     `json:"name"`
	CreatedAt time.Time  `json:"createdAt" format:"date-time"`
	CreatedBy *string    `json:"createdBy,omitempty"`
	UpdatedAt *time.Time `json:"updatedAt,omitzero" format:"date-time"`
	UpdatedBy *string    `json:"updatedBy,omitzero"`
} // @name BankBranchResponse

type BankBranchParams struct {
	BankID   uuid.UUID `uri:"bankId" binding:"required,uuid"`
	BranchID uuid.UUID `uri:"branchId" binding:"required,uuid"`
}

const allBanksCacheKey = "banks:all"

func RegisterBankRoutes(router *gin.Engine, logger *slog.Logger, repository BankSetupRepository, cache SystemSetupsCache, requireSession gin.HandlerFunc) {
	handler := bankSetupHandler{logger: logger, repository: repository, cache: cache}

	banks := router.Group("/api/v1/banks")
	banks.Use(requireSession)
	banks.POST("", handler.createBank)
	banks.GET("", handler.listBanks)
	banks.GET("/:bankId", handler.getBankByID)
	banks.PUT("/:bankId", handler.updateBank)
	banks.DELETE("/:bankId", handler.deleteBank)
	banks.POST("/:bankId/branches", handler.createBankBranch)
	banks.GET("/:bankId/branches", handler.listBankBranches)
	banks.GET("/:bankId/branches/:branchId", handler.getBankBranchByID)
	banks.PUT("/:bankId/branches/:branchId", handler.updateBankBranch)
	banks.DELETE("/:bankId/branches/:branchId", handler.deleteBankBranch)
}

// createBank documents creation of a bank system setup.
// @Summary Create a bank
// @Description Creates an active bank.
// @ID createBank
// @Tags Banks
// @Accept json
// @Produce json
// @Param request body CreateBankRequest true "Bank details"
// @Security SessionCookie
// @Success 201 {object} CreateBranchResponse "The bank was created and its resource URI is returned in Location."
// @Failure 400 {object} errorResponse "Malformed JSON, unknown fields, or invalid bank fields."
// @Failure 401 {object} errorResponse "The session is missing, invalid, expired, or revoked."
// @Failure 403 {object} errorResponse "The account must change its password before accessing this route."
// @Failure 413 {object} errorResponse "The JSON request body exceeds the 1 MiB limit."
// @Failure 415 {object} errorResponse "The request Content-Type must be application/json."
// @Failure 500 {object} errorResponse "The bank could not be created because of an internal error."
// @Router /api/v1/banks [post]
func (h bankSetupHandler) createBank(c *gin.Context) {
	var (
		request CreateBankReq
		ctx     = c.Request.Context()
	)

	if !bindJSON(c, &request) {
		return
	}

	user, ok := getCurrentUser(c)
	if !ok {
		c.JSON(http.StatusInternalServerError, errorResponse{Error: "could not identify authenticated user"})
		return
	}

	bank := db.CreateBankParams{
		Name:      request.Name,
		Prefix:    request.Prefix,
		SwiftCode: request.SwiftCode,
		CreatedBy: uuid.NullUUID{UUID: user.ID, Valid: true},
	}

	id, err := h.repository.CreateBank(ctx, bank)
	if err != nil {
		handleApiError(c, h.logger, err, "bank", "")
		return
	}

	h.invalidateBanksList(ctx)
	c.Header("Location", "/api/v1/banks/"+id.String())

	c.JSON(http.StatusCreated, gin.H{"id": id.String()})
}

// listBanks documents active-bank collection retrieval.
// @Summary List banks
// @Description Returns active banks with the count of their active branches.
// @ID listBanks
// @Tags Banks
// @Produce json
// @Param all query bool false "Return the complete active bank collection."
// @Param cursor query string false "Last bank ID from the previous page." format(uuid)
// @Security SessionCookie
// @Success 200 {object} BankListResponse "The active banks and active branch counts."
// @Failure 400 {object} errorResponse "The query parameters are invalid."
// @Failure 401 {object} errorResponse "The session is missing, invalid, expired, or revoked."
// @Failure 403 {object} errorResponse "The account must change its password before accessing this route."
// @Failure 500 {object} errorResponse "The banks could not be retrieved because of an internal error."
// @Router /api/v1/banks [get]
func (h bankSetupHandler) listBanks(c *gin.Context) {
	var (
		ctx   = c.Request.Context()
		query BankListQuery
	)

	if err := c.ShouldBindQuery(&query); err != nil || (query.Cursor != nil && *query.Cursor == uuid.Nil) {
		c.JSON(http.StatusBadRequest, errorResponse{Error: "invalid bank list query"})
		return
	}

	response := BankListResponse{Data: make([]BankListItem, 0)}
	if query.All {
		if cached, found := h.readAllBanksCache(ctx); found {
			c.JSON(http.StatusOK, cached)
			return
		}

		rows, err := h.repository.ListActiveBanks(ctx)
		if err != nil {
			handleApiError(c, h.logger, err, "banks", "")
			return
		}

		for _, row := range rows {
			response.Data = append(response.Data, bankListItem(row.ID, row.Name, row.Prefix, row.SwiftCode, row.ActiveBranchCount))
		}

		h.writeAllBanksCache(ctx, response)
	} else {
		var cursorID uuid.NullUUID

		if query.Cursor != nil {
			cursorID = uuid.NullUUID{UUID: *query.Cursor, Valid: true}
		}

		rows, err := h.repository.ListInfiniteActiveBanks(ctx, cursorID)
		if err != nil {
			handleApiError(c, h.logger, err, "banks", "")
			return
		}

		for _, row := range rows {
			response.Data = append(response.Data, bankListItem(row.ID, row.Name, row.Prefix, row.SwiftCode, row.ActiveBranchCount))
		}

		if len(response.Data) > systemSetupsMaxPageSize {
			response.HasMore = true
			response.NextCursor = new(response.Data[len(response.Data)-1].ID)
		}
	}

	c.JSON(http.StatusOK, response)
}

// getBankByID documents retrieval of one active bank and its active branches.
// @Summary Get a bank
// @Description Returns an active bank, its creator/updater names, and all of its active branches.
// @ID getBankByID
// @Tags Banks
// @Produce json
// @Param bankId path string true "Bank id" format(uuid)
// @Security SessionCookie
// @Success 200 {object} BankResponse "The bank and its active branches."
// @Failure 400 {object} errorResponse "The path parameter is not a valid, non-zero UUID."
// @Failure 401 {object} errorResponse "The session is missing, invalid, expired, or revoked."
// @Failure 403 {object} errorResponse "The account must change its password before accessing this route."
// @Failure 404 {object} errorResponse "No active bank exists with this ID."
// @Failure 500 {object} errorResponse "The bank could not be retrieved because of an internal error."
// @Router /api/v1/banks/{bankId} [get]
func (h bankSetupHandler) getBankByID(c *gin.Context) {
	id, err := uuid.Parse(c.Param("bankId"))
	if err != nil || id == uuid.Nil {
		c.JSON(http.StatusBadRequest, errorResponse{Error: c.Param("id") + " must be a valid, non-zero UUID"})
		return
	}

	ctx := c.Request.Context()

	row, err := h.repository.GetBankByID(ctx, id)
	if err != nil {
		handleApiError(c, h.logger, err, "bank", "")
		return
	}

	branches, err := h.repository.ListActiveBankBranches(ctx, id)
	if err != nil {
		handleApiError(c, h.logger, err, "bank branches", "")
		return
	}

	response := BankResponse{
		ID:        row.ID,
		Name:      row.Name,
		Prefix:    row.Prefix,
		SwiftCode: row.SwiftCode,
		CreatedAt: row.CreatedAt,
		CreatedBy: row.CreatedByName,
		UpdatedAt: nullableTime(row.UpdatedAt),
		UpdatedBy: row.UpdatedByName,
	}

	response.Branches = make([]BankBranchListItem, 0, len(branches))
	for _, branch := range branches {
		response.Branches = append(response.Branches, BankBranchListItem{ID: branch.ID, Name: branch.Name})
	}

	c.JSON(http.StatusOK, response)
}

// updateBank documents full replacement of an active bank's editable fields.
// @Summary Update a bank
// @Description Updates the bank's details.
// @ID updateBank
// @Tags Banks
// @Accept json
// @Produce json
// @Param bankId path string true "Bank id" format(uuid)
// @Param request body CreateBankReq true "Replacement bank details"
// @Security SessionCookie
// @Success 200 {object} CreateBranchResponse "The updated bank bankId."
// @Failure 400 {object} errorResponse "Malformed JSON, unknown fields, invalid path id, or invalid bank fields."
// @Failure 401 {object} errorResponse "The session is missing, invalid, expired, or revoked."
// @Failure 403 {object} errorResponse "The account must change its password before accessing this route."
// @Failure 404 {object} errorResponse "No active bank exists with this id."
// @Failure 413 {object} errorResponse "The JSON request body exceeds the 1 MiB limit."
// @Failure 415 {object} errorResponse "The request Content-Type must be application/json."
// @Failure 500 {object} errorResponse "The bank could not be updated because of an internal error."
// @Router /api/v1/banks/{bankId} [put]
func (h bankSetupHandler) updateBank(c *gin.Context) {
	var (
		request CreateBankReq
		ctx     = c.Request.Context()
	)

	if !bindJSON(c, &request) {
		return
	}

	id, err := uuid.Parse(c.Param("bankId"))
	if err != nil {
		c.JSON(http.StatusBadRequest, errorResponse{Error: c.Param("id") + " must be a valid, non-zero UUID"})
		return
	}

	user, ok := getCurrentUser(c)
	if !ok {
		c.JSON(http.StatusInternalServerError, errorResponse{Error: "could not identify authenticated user"})
		return
	}

	bank := db.UpdateBankParams{
		ID:        id,
		Name:      request.Name,
		Prefix:    request.Prefix,
		SwiftCode: request.SwiftCode,
		UpdatedBy: uuid.NullUUID{UUID: user.ID, Valid: true},
	}

	updatedID, err := h.repository.UpdateBank(ctx, bank)
	if err != nil {
		handleApiError(c, h.logger, err, "bank", "")
		return
	}
	h.invalidateBanksList(ctx)
	c.JSON(http.StatusOK, gin.H{"id": updatedID.String()})
}

// deleteBank documents soft deletion of an active bank.
// @Summary Delete a bank
// @Description Deletes the bank.
// @ID deleteBank
// @Tags Banks
// @Produce json
// @Param bankId path string true "Bank UUID" format(uuid)
// @Security SessionCookie
// @Success 204 "The bank was deleted."
// @Failure 400 {object} errorResponse "The path parameter is not a valid, non-zero UUID."
// @Failure 401 {object} errorResponse "The session is missing, invalid, expired, or revoked."
// @Failure 403 {object} errorResponse "The account must change its password before accessing this route."
// @Failure 404 {object} errorResponse "No active bank exists with this ID."
// @Failure 500 {object} errorResponse "The bank could not be deleted because of an internal error."
// @Router /api/v1/banks/{bankId} [delete]
func (h bankSetupHandler) deleteBank(c *gin.Context) {

	id, err := uuid.Parse(c.Param("bankId"))
	if err != nil {
		c.JSON(http.StatusBadRequest, errorResponse{Error: c.Param("bankId") + " must be a valid, non-zero UUID"})
		return
	}

	ctx := c.Request.Context()

	user, ok := getCurrentUser(c)
	if !ok {
		c.JSON(http.StatusInternalServerError, errorResponse{Error: "could not identify authenticated user"})
		return
	}

	bank := db.DeleteBankParams{
		ID:        id,
		DeletedBy: uuid.NullUUID{UUID: user.ID, Valid: true},
	}

	if _, err := h.repository.DeleteBank(ctx, bank); err != nil {
		handleApiError(c, h.logger, err, "bank", "")
		return
	}

	h.invalidateBanksList(ctx)
	h.invalidateBankBranchesList(ctx, id)
	c.Status(http.StatusNoContent)
}

// createBankBranch documents creation of a branch belonging to a bank.
// @Summary Create a bank branch
// @Description Creates a branch under the active bank identified by `bankId`.
// @ID createBankBranch
// @Tags Bank Branches
// @Accept json
// @Produce json
// @Param bankId path string true "Parent bank UUID" format(uuid)
// @Param request body CreateBankBranchReq true "Branch details"
// @Security SessionCookie
// @Success 201 {object} CreateBranchResponse "The branch was created and its nested resource URI is returned in Location."
// @Failure 400 {object} errorResponse "Malformed JSON, unknown fields, invalid parent ID, or invalid branch name."
// @Failure 401 {object} errorResponse "The session is missing, invalid, expired, or revoked."
// @Failure 403 {object} errorResponse "The account must change its password before accessing this route."
// @Failure 404 {object} errorResponse "No active parent bank exists with this ID."
// @Failure 413 {object} errorResponse "The JSON request body exceeds the 1 MiB limit."
// @Failure 415 {object} errorResponse "The request Content-Type must be application/json."
// @Failure 500 {object} errorResponse "The bank branch could not be created because of an internal error."
// @Router /api/v1/banks/{bankId}/branches [post]
func (h bankSetupHandler) createBankBranch(c *gin.Context) {
	var (
		request CreateBankBranchReq
		ctx     = c.Request.Context()
	)

	if !bindJSON(c, &request) {
		return
	}

	bankID, err := uuid.Parse(c.Param("bankId"))
	if err != nil || bankID == uuid.Nil {
		c.JSON(http.StatusBadRequest, errorResponse{Error: c.Param("bankId") + " must be a valid, non-zero UUID"})
		return
	}

	user, ok := getCurrentUser(c)
	if !ok {
		c.JSON(http.StatusInternalServerError, errorResponse{Error: "could not identify authenticated user"})
		return
	}

	bankBranch := db.CreateBankBranchParams{
		BankID:    bankID,
		Name:      request.Name,
		CreatedBy: uuid.NullUUID{UUID: user.ID, Valid: true},
	}

	result, err := h.repository.CreateBankBranch(ctx, bankBranch)
	if err != nil {
		handleApiError(c, h.logger, err, "bank", "")
		return
	}

	h.invalidateBanksList(ctx)
	h.invalidateBankBranchesList(ctx, bankID)

	c.Header("Location", fmt.Sprintf("/api/v1/banks/%s/branches/%s", bankID, result.BankBranchID))

	c.JSON(http.StatusCreated, gin.H{"id": result.BankBranchID.String()})
}

// listBankBranches documents full-list and cursor-paginated branch queries for one bank.
// @Summary List a bank's branches
// @Description Returns active branches belonging to an active bank. By default, returns an id cursor page of up to 100 branches.
// @Description Use `cursor` with the previous response's `nextCursor` to continue. Set `all=true` for the complete collection, intended for dropdowns.
// @ID listBankBranches
// @Tags Bank Branches
// @Produce json
// @Param bankId path string true "Parent bank id" format(uuid)
// @Param all query bool false "Return the complete active branch collection."
// @Param cursor query string false "Last branch id from the previous page." format(uuid)
// @Security SessionCookie
// @Success 200 {object} BankBranchListResponse "The active branches for this bank."
// @Failure 400 {object} errorResponse "The path or query parameters are invalid."
// @Failure 401 {object} errorResponse "The session is missing, invalid, expired, or revoked."
// @Failure 403 {object} errorResponse "The account must change its password before accessing this route."
// @Failure 404 {object} errorResponse "No active parent bank exists with this ID."
// @Failure 500 {object} errorResponse "The bank branches could not be retrieved because of an internal error."
// @Router /api/v1/banks/{bankId}/branches [get]
func (h bankSetupHandler) listBankBranches(c *gin.Context) {

	var (
		ctx   = c.Request.Context()
		query BankListQuery
	)

	bankID, err := uuid.Parse(c.Param("bankId"))
	if err != nil || bankID == uuid.Nil {
		c.JSON(http.StatusBadRequest, errorResponse{Error: c.Param("bankId") + " must be a valid, non-zero UUID"})
		return
	}

	if err := c.ShouldBindQuery(&query); err != nil || (query.Cursor != nil && *query.Cursor == uuid.Nil) {
		c.JSON(http.StatusBadRequest, errorResponse{Error: "invalid bank branch list query"})
		return
	}

	if _, err := h.repository.GetBankByID(ctx, bankID); err != nil {
		handleApiError(c, h.logger, err, "bank", "")
		return
	}

	response := BankBranchListResponse{Data: make([]BankBranchListItem, 0)}
	if query.All {
		if cached, found := h.readAllBankBranchesCache(ctx, bankID); found {
			c.JSON(http.StatusOK, cached)
			return
		}

		rows, err := h.repository.ListActiveBankBranches(ctx, bankID)
		if err != nil {
			handleApiError(c, h.logger, err, "bank branches", "")
			return
		}

		for _, row := range rows {
			response.Data = append(response.Data, BankBranchListItem{ID: row.ID, Name: row.Name})
		}

		h.writeAllBankBranchesCache(ctx, bankID, response)
	} else {
		var cursorID uuid.NullUUID
		if query.Cursor != nil {
			cursorID = uuid.NullUUID{UUID: *query.Cursor, Valid: true}
		}

		rows, err := h.repository.ListInfiniteActiveBankBranches(
			ctx, db.ListInfiniteActiveBankBranchesParams{BankID: bankID, CursorID: cursorID},
		)
		if err != nil {
			handleApiError(c, h.logger, err, "bank branches", "")
			return
		}

		for _, row := range rows {
			response.Data = append(response.Data, BankBranchListItem{ID: row.ID, Name: row.Name})
		}

		setBranchPagination(&response.Data, len(rows), &response.NextCursor, &response.HasMore)
	}

	c.JSON(http.StatusOK, response)
}

// getBankBranchByID documents retrieval of one active branch under its parent bank.
// @Summary Get a bank branch
// @Description Returns one active branch, including its parent bank id and creator/updater names.
// @ID getBankBranchByID
// @Tags Bank Branches
// @Produce json
// @Param bankId path string true "Parent bank id" format(uuid)
// @Param branchId path string true "Bank branch id" format(uuid)
// @Security SessionCookie
// @Success 200 {object} BankBranchResponse "The requested branch."
// @Failure 400 {object} errorResponse "A path parameter is not a valid, non-zero UUID."
// @Failure 401 {object} errorResponse "The session is missing, invalid, expired, or revoked."
// @Failure 403 {object} errorResponse "The account must change its password before accessing this route."
// @Failure 404 {object} errorResponse "No active branch exists under this active bank with this ID."
// @Failure 500 {object} errorResponse "The bank branch could not be retrieved because of an internal error."
// @Router /api/v1/banks/{bankId}/branches/{branchId} [get]
func (h bankSetupHandler) getBankBranchByID(c *gin.Context) {

	var params BankBranchParams
	if err := c.ShouldBindUri(&params); err != nil {
		c.JSON(http.StatusBadRequest, errorResponse{Error: err.Error()})
		return
	}

	bankBranch := db.GetBankBranchByIDParams{BankID: params.BankID, ID: params.BranchID}

	row, err := h.repository.GetBankBranchByID(c.Request.Context(), bankBranch)
	if err != nil {
		handleApiError(c, h.logger, err, "bank branch", "")
		return
	}

	c.JSON(http.StatusOK, bankBranchResponseFromRow(row))
}

// updateBankBranch documents replacement of an active branch's editable fields.
// @Summary Update a bank branch
// @Description Replaces the branch name. The parent bank is fixed.
// @ID updateBankBranch
// @Tags Bank Branches
// @Accept json
// @Produce json
// @Param bankId path string true "Parent bank id" format(uuid)
// @Param branchId path string true "Bank branch id" format(uuid)
// @Param request body CreateBankBranchReq true "Replacement branch details"
// @Security SessionCookie
// @Success 200 {object} CreateBranchResponse "The updated bank branch ID."
// @Failure 400 {object} errorResponse "Malformed JSON, unknown fields, invalid path IDs, or invalid branch name."
// @Failure 401 {object} errorResponse "The session is missing, invalid, expired, or revoked."
// @Failure 403 {object} errorResponse "The account must change its password before accessing this route."
// @Failure 404 {object} errorResponse "No active branch exists under this active bank with this ID."
// @Failure 413 {object} errorResponse "The JSON request body exceeds the 1 MiB limit."
// @Failure 415 {object} errorResponse "The request Content-Type must be application/json."
// @Failure 500 {object} errorResponse "The bank branch could not be updated because of an internal error."
// @Router /api/v1/banks/{bankId}/branches/{branchId} [put]
func (h bankSetupHandler) updateBankBranch(c *gin.Context) {
	var request CreateBankBranchReq
	if !bindJSON(c, &request) {
		return
	}

	bankID, err := uuid.Parse(c.Param("bankId"))
	if err != nil || bankID == uuid.Nil {
		c.JSON(http.StatusBadRequest, errorResponse{Error: c.Param("bankId") + " must be a valid, non-zero UUID"})
		return
	}

	branchID, err := uuid.Parse(c.Param("branchId"))
	if err != nil || bankID == uuid.Nil {
		c.JSON(http.StatusBadRequest, errorResponse{Error: c.Param("bankId") + " must be a valid, non-zero UUID"})
		return
	}

	user, ok := getCurrentUser(c)
	if !ok {
		c.JSON(http.StatusInternalServerError, errorResponse{Error: "could not identify authenticated user"})
		return
	}

	bankBranch := db.UpdateBankBranchParams{
		BankID:    bankID,
		ID:        branchID,
		Name:      request.Name,
		UpdatedBy: uuid.NullUUID{UUID: user.ID, Valid: true},
	}

	id, err := h.repository.UpdateBankBranch(c.Request.Context(), bankBranch)
	if err != nil {
		handleApiError(c, h.logger, err, "bank branch", "")
		return
	}

	h.invalidateBankBranchesList(c.Request.Context(), bankID)

	c.JSON(http.StatusOK, gin.H{"id": id.String()})
}

// deleteBankBranch documents deletion of an active branch.
// @Summary Delete a bank branch
// @Description Deletes the branch under the specified active bank.
// @ID deleteBankBranch
// @Tags Bank Branches
// @Produce json
// @Param bankId path string true "Parent bank id" format(uuid)
// @Param branchId path string true "Bank branch id" format(uuid)
// @Security SessionCookie
// @Success 204 "The bank branch was deleted."
// @Failure 400 {object} errorResponse "A path parameter is not a valid, non-zero id."
// @Failure 401 {object} errorResponse "The session is missing, invalid, expired, or revoked."
// @Failure 403 {object} errorResponse "The account must change its password before accessing this route."
// @Failure 404 {object} errorResponse "No active branch exists under this active bank with this ID."
// @Failure 500 {object} errorResponse "The bank branch could not be deleted because of an internal error."
// @Router /api/v1/banks/{bankId}/branches/{branchId} [delete]
func (h bankSetupHandler) deleteBankBranch(c *gin.Context) {

	var (
		ctx    = c.Request.Context()
		params BankBranchParams
	)

	if err := c.ShouldBindUri(&params); err != nil {
		c.JSON(http.StatusBadRequest, errorResponse{Error: err.Error()})
		return
	}

	user, ok := getCurrentUser(c)
	if !ok {
		c.JSON(http.StatusInternalServerError, errorResponse{Error: "could not identify authenticated user"})
		return
	}

	bankBranch := db.DeleteBankBranchParams{
		BankID: params.BankID, ID: params.BranchID,
		DeletedBy: uuid.NullUUID{UUID: user.ID, Valid: true},
	}

	if _, err := h.repository.DeleteBankBranch(ctx, bankBranch); err != nil {
		handleApiError(c, h.logger, err, "bank branch", "")
		return
	}

	h.invalidateBankBranchesList(ctx, params.BankID)
	h.invalidateBanksList(ctx)

	c.Status(http.StatusNoContent)
}

func bankListItem(id uuid.UUID, name, prefix, swiftCode string, activeBranchCount int64) BankListItem {
	return BankListItem{
		ID: id, Name: name, Prefix: prefix, SwiftCode: swiftCode, ActiveBranchCount: activeBranchCount,
	}
}

func bankBranchResponseFromRow(row db.GetBankBranchByIDRow) BankBranchResponse {
	return BankBranchResponse{
		ID: row.ID, BankID: row.BankID, Name: row.Name,
		CreatedAt: row.CreatedAt, CreatedBy: row.CreatedByName,
		UpdatedAt: nullableTime(row.UpdatedAt), UpdatedBy: row.UpdatedByName,
	}
}

func setBranchPagination(data *[]BankBranchListItem, totalRows int, nextCursor **uuid.UUID, hasMore *bool) {
	if totalRows <= systemSetupsMaxPageSize {
		return
	}
	*data = (*data)[:systemSetupsMaxPageSize]
	*hasMore = true
	*nextCursor = new((*data)[len(*data)-1].ID)
}

func (h bankSetupHandler) readAllBanksCache(ctx context.Context) (BankListResponse, bool) {
	if h.cache == nil {
		return BankListResponse{}, false
	}

	cached, found, err := h.cache.Get(ctx, allBanksCacheKey)
	if err != nil {
		h.logger.WarnContext(ctx, "read active banks list cache", "error", err)
		return BankListResponse{}, false
	}

	if !found {
		return BankListResponse{}, false
	}

	var response BankListResponse
	if err := json.Unmarshal([]byte(cached), &response); err != nil {
		h.logger.WarnContext(ctx, "decode active banks list cache", "cache_key", allBanksCacheKey, "error", err)
		h.deleteBankSetupCacheEntry(ctx, allBanksCacheKey)
		return BankListResponse{}, false
	}

	if response.Data == nil || response.NextCursor != nil || response.HasMore {
		h.logger.WarnContext(ctx, "incomplete active banks list cache", "cache_key", allBanksCacheKey)
		h.deleteBankSetupCacheEntry(ctx, allBanksCacheKey)
		return BankListResponse{}, false
	}

	return response, true
}

func (h bankSetupHandler) writeAllBanksCache(ctx context.Context, response BankListResponse) {
	if h.cache == nil {
		return
	}

	encoded, err := json.Marshal(response)
	if err != nil {
		h.logger.WarnContext(ctx, "encode active banks list cache", "error", err)
		return
	}

	if err := h.cache.Set(ctx, allBanksCacheKey, string(encoded), systemSetupsCacheTTL); err != nil {
		h.logger.WarnContext(ctx, "write active banks list cache", "error", err)
	}
}

func bankBranchesCacheKey(bankID uuid.UUID) string {
	return fmt.Sprintf("banks:%s:branches:all", bankID)
}

func (h bankSetupHandler) readAllBankBranchesCache(ctx context.Context, bankID uuid.UUID) (BankBranchListResponse, bool) {
	if h.cache == nil {
		return BankBranchListResponse{}, false
	}

	key := bankBranchesCacheKey(bankID)
	cached, found, err := h.cache.Get(ctx, key)
	if err != nil {
		h.logger.WarnContext(ctx, "read active bank branches list cache", "cache_key", key, "error", err)
		return BankBranchListResponse{}, false
	}

	if !found {
		return BankBranchListResponse{}, false
	}

	var response BankBranchListResponse
	if err := json.Unmarshal([]byte(cached), &response); err != nil {
		h.logger.WarnContext(ctx, "decode active bank branches list cache", "cache_key", key, "error", err)
		h.deleteBankSetupCacheEntry(ctx, key)
		return BankBranchListResponse{}, false
	}

	if response.Data == nil || response.NextCursor != nil || response.HasMore {
		h.logger.WarnContext(ctx, "incomplete active bank branches list cache", "cache_key", key)
		h.deleteBankSetupCacheEntry(ctx, key)
		return BankBranchListResponse{}, false
	}

	return response, true
}

func (h bankSetupHandler) writeAllBankBranchesCache(ctx context.Context, bankID uuid.UUID, response BankBranchListResponse) {
	if h.cache == nil {
		return
	}

	key := bankBranchesCacheKey(bankID)

	encoded, err := json.Marshal(response)
	if err != nil {
		h.logger.WarnContext(ctx, "encode active bank branches list cache", "cache_key", key, "error", err)
		return
	}

	if err := h.cache.Set(ctx, key, string(encoded), systemSetupsCacheTTL); err != nil {
		h.logger.WarnContext(ctx, "write active bank branches list cache", "cache_key", key, "error", err)
	}
}

func (h bankSetupHandler) invalidateBanksList(ctx context.Context) {
	h.deleteBankSetupCacheEntry(ctx, allBanksCacheKey)
}

func (h bankSetupHandler) invalidateBankBranchesList(ctx context.Context, bankID uuid.UUID) {
	h.deleteBankSetupCacheEntry(ctx, bankBranchesCacheKey(bankID))
}

func (h bankSetupHandler) deleteBankSetupCacheEntry(ctx context.Context, key string) {
	if h.cache == nil {
		return
	}

	if err := h.cache.Delete(ctx, key); err != nil {
		h.logger.WarnContext(ctx, "delete bank setup cache entry", "cache_key", key, "error", err)
	}
}
