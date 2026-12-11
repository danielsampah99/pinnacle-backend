package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"pinnacle-backend/internal/db"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
)

const (
	systemSetupsMaxPageSize = 100
	systemSetupsCacheTTL    = 1 * time.Hour
)

type SystemSetupsRepository interface {
	CreateBranch(context.Context, db.CreateBranchParams) (uuid.UUID, error)
	GetBranchByID(context.Context, uuid.UUID) (db.GetBranchByIDRow, error)
	ListActiveBranches(context.Context, sql.NullBool) ([]db.ListActiveBranchesRow, error)
	ListInfiniteActiveBranches(context.Context, db.ListInfiniteActiveBranchesParams) ([]db.ListInfiniteActiveBranchesRow, error)
	UpdateBranch(context.Context, db.UpdateBranchParams) (uuid.UUID, error)
	DeleteBranch(context.Context, db.DeleteBranchParams) error
	CreateDepartment(context.Context, db.CreateDepartmentParams) (uuid.UUID, error)
	GetDepartmentByID(context.Context, uuid.UUID) (db.GetDepartmentByIDRow, error)
	ListActiveDepartments(context.Context) ([]db.ListActiveDepartmentsRow, error)
	ListInfiniteActiveDepartments(context.Context, uuid.NullUUID) ([]db.ListInfiniteActiveDepartmentsRow, error)
	UpdateDepartment(context.Context, db.UpdateDepartmentParams) (uuid.UUID, error)
	DeleteDepartment(context.Context, db.DeleteDepartmentParams) error
}

type SystemSetupsCache interface {
	Get(context.Context, string) (string, bool, error)
	Set(context.Context, string, string, time.Duration) error
	Delete(context.Context, string) error
}

type systemSetupsHandler struct {
	logger     *slog.Logger
	repository SystemSetupsRepository
	cache      SystemSetupsCache
}

type ListBranchesQuery struct {
	IsHeadOffice bool `form:"isHeadOffice"`
	ListDepartmentsQuery
}

type ListDepartmentsQuery struct {
	Cursor *uuid.UUID `form:"cursor" format:"uuid"`
	All    bool       `form:"all"`
}

type CreateBranchRequest struct {
	Code         string  `json:"code" binding:"required,max=64" example:"NORTH-01"`
	Name         string  `json:"name" binding:"required,min=2,max=255" example:"North Branch"`
	Description  *string `json:"description,omitempty" binding:"omitempty,max=1000" example:"Northern regional office"`
	IsHeadOffice bool    `json:"isHeadOffice" example:"false"`
} // @name CreateBranchRequest

type CreateDepartmentRequest struct {
	Code        string  `json:"code" binding:"required,max=64" example:"FINANCE"`
	Name        string  `json:"name" binding:"required,min=2,max=255" example:"Finance"`
	Description *string `json:"description,omitempty" binding:"omitempty,max=1000" example:"Finance department"`
} // @name CreateDepartmentRequest

type DepartmentUpdateRequest struct {
	Code        string  `json:"code" binding:"required,max=64" example:"FINANCE"`
	Name        string  `json:"name" binding:"required,max=255" example:"Finance"`
	Description *string `json:"description" binding:"omitempty,max=1000" example:"Finance department"`
} // @name DepartmentUpdateRequest

type BranchResponse struct {
	DepartmentResponse
	IsHeadOffice bool `json:"isHeadOffice"`
} // @name BranchResponse

type CreateBranchResponse struct {
	ID string `json:"id"`
} // @name CreateBranchResponse

type DepartmentResponse struct {
	ID          uuid.UUID  `json:"id" format:"uuid"`
	Code        string     `json:"code" example:"FINANCE"`
	Name        string     `json:"name" example:"Finance"`
	Description *string    `json:"description,omitempty" example:"Finance department"`
	CreatedAt   time.Time  `json:"createdAt" format:"date-time"`
	CreatedBy   *string    `json:"createdBy,omitempty"`
	UpdatedAt   *time.Time `json:"updatedAt,omitzero" format:"date-time"`
	UpdatedBy   *string    `json:"updatedBy,omitzero"`
} // @name DepartmentResponse

type BranchListItem struct {
	DepartmentListItem
	IsHeadOffice bool `json:"isHeadOffice"`
} // @name BranchListItem

type DepartmentListItem struct {
	ID          uuid.UUID `json:"id" format:"uuid"`
	Code        string    `json:"code"`
	Name        string    `json:"name"`
	Description *string   `json:"description,omitempty"`
} // @name DepartmentListItem

type BranchListResponse struct {
	Data       []BranchListItem `json:"data"`
	NextCursor *uuid.UUID       `json:"nextCursor,omitempty" format:"uuid"`
	HasMore    bool             `json:"hasMore"`
} // @name BranchListResponse

type DepartmentListResponse struct {
	Data       []DepartmentListItem `json:"data"`
	NextCursor *uuid.UUID           `json:"nextCursor,omitempty" format:"uuid"`
	HasMore    bool                 `json:"hasMore"`
} // @name DepartmentListResponse

func RegisterSystemSetupRoutes(router *gin.Engine, logger *slog.Logger, repository SystemSetupsRepository, cache SystemSetupsCache, requireSession gin.HandlerFunc) {
	handler := systemSetupsHandler{logger: logger, repository: repository, cache: cache}
	branches := router.Group("/api/v1/branches")
	branches.Use(requireSession)
	branches.POST("", handler.createBranch)
	branches.GET("", handler.listBranches)
	branches.GET("/:id", handler.getBranchByID)
	branches.PUT("/:id", handler.updateBranch)
	branches.DELETE("/:id", handler.deleteBranch)

	departments := router.Group("/api/v1/departments")
	departments.Use(requireSession)
	departments.POST("", handler.createDepartment)
	departments.GET("", handler.listDepartments)
	departments.GET("/:id", handler.getDepartmentByID)
	departments.PUT("/:id", handler.updateDepartment)
	departments.DELETE("/:id", handler.deleteDepartment)
}

// createBranch documents creation of a branch directory entry.
// @Summary Create a branch
// @Description Creates a branch. Codes are trimmed, normalized to uppercase, and unique among non-deleted branches. `isHeadOffice` defaults to false. The authenticated session supplies the creator; the response includes that user's ID and name. Audit fields are never accepted from the request.
// @ID createBranch
// @Tags Branches
// @Accept json
// @Produce json
// @Param request body CreateBranchRequest true "Branch details"
// @Security SessionCookie
// @Success 201 {object} CreateBranchResponse "The branch was created and its resource URI is returned in Location."
// @Failure 400 {object} errorResponse "Malformed JSON, unknown fields, or invalid code, name, or description."
// @Failure 401 {object} errorResponse "The session is missing, invalid, expired, or revoked."
// @Failure 403 {object} errorResponse "The account must change its password before accessing this route."
// @Failure 409 {object} errorResponse "A non-deleted branch already uses this code."
// @Failure 413 {object} errorResponse "The JSON request body exceeds the 1 MiB limit."
// @Failure 415 {object} errorResponse "The request Content-Type must be application/json."
// @Failure 500 {object} errorResponse "The branch could not be created because of an internal error."
// @Router /api/v1/branches [post]
func (h systemSetupsHandler) createBranch(c *gin.Context) {
	var (
		req CreateBranchRequest
		ctx = c.Request.Context()
	)

	if !bindJSON(c, &req) {
		return
	}

	user, ok := getCurrentUser(c)
	if !ok {
		c.JSON(http.StatusInternalServerError, errorResponse{Error: "could not identify authenticated user"})
		return
	}

	branch := db.CreateBranchParams{
		Code:         req.Code,
		Name:         req.Name,
		Description:  req.Description,
		IsHeadOffice: req.IsHeadOffice,
		CreatedBy:    uuid.NullUUID{UUID: user.ID, Valid: true},
	}

	result, err := h.repository.CreateBranch(ctx, branch)
	if err != nil {
		handleApiError(c, h.logger, err, "branch", "branches_active_code_lower_unique_idx")
		return
	}

	h.invalidateBranchLists(ctx)

	c.Header("Location", fmt.Sprintf("/api/v1/branches/%s", result.String()))
	c.JSON(http.StatusCreated, gin.H{"id": result.String()})
}

// listBranches documents full-list and cursor-paginated branch queries.
// @Summary List branches
// @Description Returns top 100 branches by default.
// @Description Supply `isHeadOffice=true` or `false` to filter head-office status and `all=true` or `false` for unpaginated list
// @Description For a cursor-based pagination, set pass the returned `nextCursor` as `cursor`.
// @ID listBranches
// @Tags Branches
// @Produce json
// @Param isHeadOffice query bool false "Filter branches by head-office status"
// @Param all query bool false "Set true to request an unpaginated list of departments."
// @Param cursor query string false "last id of the previous page to continue the next fetch."
// @Security SessionCookie
// @Success 200 {object} BranchListResponse "The branch collection and optional continuation cursor."
// @Failure 400 {object} errorResponse "A filter, cursor, or pagination option is invalid."
// @Failure 401 {object} errorResponse "The session is missing, invalid, expired, or revoked."
// @Failure 403 {object} errorResponse "The account must change its password before accessing this route."
// @Failure 500 {object} errorResponse "The branches could not be retrieved because of an internal error."
// @Router /api/v1/branches [get]
func (h systemSetupsHandler) listBranches(c *gin.Context) {

	var (
		query    ListBranchesQuery
		ctx      = c.Request.Context()
		cursorID uuid.NullUUID
	)

	if err := c.ShouldBindQuery(&query); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	if query.Cursor != nil {
		cursorID = uuid.NullUUID{Valid: true, UUID: *query.Cursor}
	}

	response := BranchListResponse{Data: make([]BranchListItem, 0)}

	headOffice := sql.NullBool{Bool: query.IsHeadOffice, Valid: true}

	if query.All {
		if cached, found := h.listActiveBranchesCache(ctx, query.IsHeadOffice); found {

			c.JSON(http.StatusOK, cached)
			return
		}

		branches, err := h.repository.ListActiveBranches(ctx, headOffice)
		if err != nil {
			handleApiError(c, h.logger, err, "", "")
			return
		}

		for _, row := range branches {
			response.Data = append(response.Data, BranchListItem{
				DepartmentListItem: DepartmentListItem{
					ID:          row.ID,
					Code:        row.Code,
					Name:        row.Name,
					Description: row.Description,
				},
				IsHeadOffice: row.IsHeadOffice,
			})
		}

		h.writeActiveBranchesListCache(ctx, response, query.IsHeadOffice)
	} else {
		branches, err := h.repository.ListInfiniteActiveBranches(ctx, db.ListInfiniteActiveBranchesParams{
			IsHeadOffice: headOffice, CursorID: cursorID,
		})
		if err != nil {
			handleApiError(c, h.logger, err, "", "")
			return
		}

		for _, row := range branches {
			response.Data = append(response.Data, BranchListItem{
				DepartmentListItem: DepartmentListItem{
					ID:          row.ID,
					Code:        row.Code,
					Name:        row.Name,
					Description: row.Description,
				},
				IsHeadOffice: row.IsHeadOffice,
			})
		}

		if len(response.Data) > systemSetupsMaxPageSize {
			response.HasMore = true
			response.NextCursor = new(response.Data[len(response.Data)-1].ID)
		}
	}

	c.JSON(http.StatusOK, response)
}

// getBranchByID documents retrieval of one active branch.
// @Summary Get a branch
// @Description Returns one  active branch, including its head-office status and creator/updater.
// @ID getBranchByID
// @Tags Branches
// @Produce json
// @Param id path string true "Branch id" format(uuid)
// @Security SessionCookie
// @Success 200 {object} BranchResponse "The requested branch."
// @Failure 400 {object} errorResponse "The path parameter is not a valid, non-zero UUID."
// @Failure 401 {object} errorResponse "The session is missing, invalid, expired, or revoked."
// @Failure 403 {object} errorResponse "The account must change its password before accessing this route."
// @Failure 404 {object} errorResponse "No active branch exists with this ID."
// @Failure 500 {object} errorResponse "The branch could not be retrieved because of an internal error."
// @Router /api/v1/branches/{id} [get]
func (h systemSetupsHandler) getBranchByID(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil || id == uuid.Nil {
		c.JSON(http.StatusBadRequest, errorResponse{Error: "id must be a valid, non-zero UUID"})
		return
	}

	row, err := h.repository.GetBranchByID(c.Request.Context(), id)
	if err != nil {
		handleApiError(c, h.logger, err, "branch", "")
		return
	}

	branch := BranchResponse{
		DepartmentResponse: DepartmentResponse{
			ID:          row.ID,
			Code:        row.Code,
			Name:        row.Name,
			Description: row.Description,
			CreatedAt:   row.CreatedAt,
			CreatedBy:   row.CreatedByName,
			UpdatedAt:   nullableTime(row.UpdatedAt),
			UpdatedBy:   row.UpdatedByName,
		},
		IsHeadOffice: row.IsHeadOffice,
	}

	c.JSON(http.StatusOK, branch)
}

// updateBranch documents replacement of a branch's editable fields.
// @Summary Update a branch
// @Description Replaces the branch code, name, description, and head-office status.
// @ID updateBranch
// @Tags Branches
// @Accept json
// @Produce json
// @Param id path string true "Branch id" format(uuid)
// @Param request body CreateBranchRequest true "Replacement branch details"
// @Security SessionCookie
// @Success 200 {object} CreateBranchResponse "The updated branch."
// @Failure 400 {object} errorResponse "Malformed JSON, unknown fields, invalid path ID, or invalid field values."
// @Failure 401 {object} errorResponse "The session is missing, invalid, expired, or revoked."
// @Failure 403 {object} errorResponse "The account must change its password before accessing this route."
// @Failure 404 {object} errorResponse "No non-deleted branch exists with this ID."
// @Failure 409 {object} errorResponse "A non-deleted branch already uses this code."
// @Failure 413 {object} errorResponse "The JSON request body exceeds the 1 MiB limit."
// @Failure 415 {object} errorResponse "The request Content-Type must be application/json."
// @Failure 500 {object} errorResponse "The branch could not be updated because of an internal error."
// @Router /api/v1/branches/{id} [put]
func (h systemSetupsHandler) updateBranch(c *gin.Context) {

	var (
		req CreateBranchRequest
		id  = c.Param("id")
		ctx = c.Request.Context()
	)
	if !bindJSON(c, &req) {
		return
	}

	branchID, err := uuid.Parse(id)
	if err != nil {
		c.JSON(http.StatusBadRequest, errorResponse{Error: "invalid branch"})
		return
	}

	user, ok := getCurrentUser(c)
	if !ok {
		c.JSON(http.StatusInternalServerError, errorResponse{Error: "could not identify authenticated user"})
		return
	}

	branch := db.UpdateBranchParams{
		ID:           branchID,
		Code:         req.Code,
		Name:         req.Name,
		Description:  req.Description,
		IsHeadOffice: req.IsHeadOffice,
		UpdatedBy:    uuid.NullUUID{UUID: user.ID, Valid: true},
	}

	result, err := h.repository.UpdateBranch(ctx, branch)
	if err != nil {
		handleApiError(c, h.logger, err, "branch", "branches_active_code_lower_unique_idx")
		return
	}

	h.invalidateBranchLists(ctx)

	c.JSON(http.StatusOK, gin.H{"id": result.String()})
}

// deleteBranch documents soft deletion of a branch.
// @Summary Delete a branch
// @Description Deletes the branch
// @ID deleteBranch
// @Tags Branches
// @Produce json
// @Param id path string true "Branch id" format(uuid)
// @Security SessionCookie
// @Success 204 "The branch was deleted."
// @Failure 400 {object} errorResponse "The path parameter is not a valid, non-zero UUID."
// @Failure 401 {object} errorResponse "The session is missing, invalid, expired, or revoked."
// @Failure 403 {object} errorResponse "The account must change its password before accessing this route."
// @Failure 404 {object} errorResponse "No non-deleted branch exists with this ID."
// @Failure 500 {object} errorResponse "The branch could not be deleted because of an internal error."
// @Router /api/v1/branches/{id} [delete]
func (h systemSetupsHandler) deleteBranch(c *gin.Context) {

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

	if err := h.repository.DeleteBranch(c.Request.Context(), db.DeleteBranchParams{
		ID: id, DeletedBy: uuid.NullUUID{UUID: user.ID, Valid: true},
	}); err != nil {
		handleApiError(c, h.logger, err, "branch", "")
		return
	}

	h.invalidateBranchLists(c.Request.Context())

	c.Status(http.StatusNoContent)
}

// createDepartment documents creation of a department directory entry.
// @Summary Create a department
// @Description Creates a department.
// @ID createDepartment
// @Tags Departments
// @Accept json
// @Produce json
// @Param request body CreateDepartmentRequest true "Department details"
// @Security SessionCookie
// @Success 201 {object} CreateBranchResponse "The department was created and its resource URI is returned in Location."
// @Failure 400 {object} errorResponse "Malformed JSON, unknown fields, or invalid code, name, or description."
// @Failure 401 {object} errorResponse "The session is missing, invalid, expired, or revoked."
// @Failure 403 {object} errorResponse "The account must change its password before accessing this route."
// @Failure 409 {object} errorResponse "A non-deleted department already uses this code."
// @Failure 413 {object} errorResponse "The JSON request body exceeds the 1 MiB limit."
// @Failure 415 {object} errorResponse "The request Content-Type must be application/json."
// @Failure 500 {object} errorResponse "The department could not be created because of an internal error."
// @Router /api/v1/departments [post]
func (h systemSetupsHandler) createDepartment(c *gin.Context) {
	var (
		req CreateDepartmentRequest
		ctx = c.Request.Context()
	)

	if !bindJSON(c, &req) {
		return
	}

	user, ok := getCurrentUser(c)
	if !ok {
		c.JSON(http.StatusInternalServerError, errorResponse{Error: "could not identify authenticated user"})
		return
	}

	department := db.CreateDepartmentParams{
		Code:        strings.ToUpper(req.Code),
		Name:        strings.TrimSpace(req.Name),
		Description: req.Description,
		CreatedBy:   uuid.NullUUID{UUID: user.ID, Valid: true},
	}

	result, err := h.repository.CreateDepartment(ctx, department)
	if err != nil {
		handleApiError(c, h.logger, err, "department", "departments_active_code_lower_unique_idx")
		return
	}

	h.invalidateDepartmentList(ctx)

	c.Header("Location", "/api/v1/departments/"+result.String())
	c.JSON(http.StatusCreated, gin.H{"id": result.String()})
}

// listDepartments documents full-list and cursor-paginated department queries.
// @Summary List departments
// @Description Returns all active departments.
// @ID listDepartments
// @Tags Departments
// @Produce json
// @Param all query bool false "Set true to get an unpaginated list of departments; 100 per fetch"
// @Param cursor query string false "ID after which to continue the page"
// @Security SessionCookie
// @Success 200 {object} DepartmentListResponse "The department collection and optional continuation cursor."
// @Failure 400 {object} errorResponse "A filter, cursor option is invalid."
// @Failure 401 {object} errorResponse "The session is missing, invalid, expired, or revoked."
// @Failure 403 {object} errorResponse "The account must change its password before accessing this route."
// @Failure 500 {object} errorResponse "The departments could not be retrieved because of an internal error."
// @Router /api/v1/departments [get]
func (h systemSetupsHandler) listDepartments(c *gin.Context) {

	var (
		query    ListDepartmentsQuery
		ctx      = c.Request.Context()
		cursorID uuid.NullUUID
	)

	if err := c.ShouldBindQuery(&query); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	if query.Cursor != nil {
		cursorID = uuid.NullUUID{Valid: true, UUID: *query.Cursor}
	}

	response := DepartmentListResponse{Data: make([]DepartmentListItem, 0)}

	if query.All {
		h.logger.InfoContext(ctx, "query all true has been set")

		if cached, found := h.listActiveDepartmentsCache(ctx); found {
			c.JSON(http.StatusOK, cached)
			return
		}

		departments, err := h.repository.ListActiveDepartments(ctx)
		if err != nil {
			handleApiError(c, h.logger, err, "", "")
			return
		}

		for _, row := range departments {
			response.Data = append(response.Data, DepartmentListItem{
				ID:          row.ID,
				Code:        row.Code,
				Name:        row.Name,
				Description: row.Description,
			})
		}

		h.writeActiveDepartmentsListCache(ctx, response)
	} else {
		departments, err := h.repository.ListInfiniteActiveDepartments(ctx, cursorID)
		if err != nil {
			handleApiError(c, h.logger, err, "", "")
			return
		}

		for _, row := range departments {
			response.Data = append(response.Data, DepartmentListItem{
				ID:          row.ID,
				Code:        row.Code,
				Name:        row.Name,
				Description: row.Description,
			})
		}

		if len(response.Data) > systemSetupsMaxPageSize {
			response.HasMore = true
			response.NextCursor = new(response.Data[len(response.Data)-1].ID)
		}
	}

	c.JSON(http.StatusOK, response)
}

// getDepartmentByID documents retrieval of one active department.
// @Summary Get a department
// @Description Returns one active department, including creator/updater IDs and names when present.
// @ID getDepartmentByID
// @Tags Departments
// @Produce json
// @Param id path string true "Department id" format(uuid)
// @Security SessionCookie
// @Success 200 {object} DepartmentResponse "The requested department."
// @Failure 400 {object} errorResponse "The path parameter is not a valid, non-zero UUID."
// @Failure 401 {object} errorResponse "The session is missing, invalid, expired, or revoked."
// @Failure 403 {object} errorResponse "The account must change its password before accessing this route."
// @Failure 404 {object} errorResponse "No active department exists with this ID."
// @Failure 500 {object} errorResponse "The department could not be retrieved because of an internal error."
// @Router /api/v1/departments/{id} [get]
func (h systemSetupsHandler) getDepartmentByID(c *gin.Context) {
	departmentID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, errorResponse{Error: "invalid department"})
		return
	}

	row, err := h.repository.GetDepartmentByID(c.Request.Context(), departmentID)
	if err != nil {
		handleApiError(c, h.logger, err, "department", "")
		return
	}

	department := DepartmentResponse{
		ID:          departmentID,
		Code:        row.Code,
		Name:        row.Name,
		Description: row.Description,
		CreatedAt:   row.CreatedAt,
		CreatedBy:   row.CreatedByName,
		UpdatedAt:   nullableTime(row.UpdatedAt),
		UpdatedBy:   row.UpdatedByName,
	}

	c.JSON(http.StatusOK, gin.H{"branch": &department})
}

// updateDepartment documents replacement of a department's editable fields.
// @Summary Update a department
// @Description Replaces the department's details code, name, and description.
// @ID updateDepartment
// @Tags Departments
// @Accept json
// @Produce json
// @Param id path string true "Department id" format(uuid)
// @Param request body CreateDepartmentRequest true "Replacement department details"
// @Security SessionCookie
// @Success 200 {object} CreateBranchResponse "The updated department."
// @Failure 400 {object} errorResponse "Malformed JSON, unknown fields, invalid path ID, or invalid field values."
// @Failure 401 {object} errorResponse "The session is missing, invalid, expired, or revoked."
// @Failure 403 {object} errorResponse "The account must change its password before accessing this route."
// @Failure 404 {object} errorResponse "No active department exists with this ID."
// @Failure 409 {object} errorResponse "A active department already uses this code."
// @Failure 413 {object} errorResponse "The JSON request body exceeds the 1 MiB limit."
// @Failure 415 {object} errorResponse "The request Content-Type must be application/json."
// @Failure 500 {object} errorResponse "The department could not be updated because of an internal error."
// @Router /api/v1/departments/{id} [put]
func (h systemSetupsHandler) updateDepartment(c *gin.Context) {

	ctx := c.Request.Context()

	departmentID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, errorResponse{Error: "invalid department"})
		return
	}

	var req CreateDepartmentRequest
	if !bindJSON(c, &req) {
		return
	}

	user, ok := getCurrentUser(c)
	if !ok {
		c.JSON(http.StatusInternalServerError, errorResponse{Error: "could not identify authenticated user"})
		return
	}

	department := db.UpdateDepartmentParams{
		ID:          departmentID,
		Code:        req.Code,
		Name:        req.Name,
		Description: req.Description,
		UpdatedBy:   uuid.NullUUID{UUID: user.ID, Valid: true},
	}

	result, err := h.repository.UpdateDepartment(ctx, department)
	if err != nil {
		handleApiError(c, h.logger, err, "department", "departments_active_code_lower_unique_idx")
		return
	}

	h.invalidateDepartmentList(ctx)

	c.JSON(http.StatusOK, gin.H{"id": result.String()})
}

// deleteDepartment documents deletion of a department.
// @Summary Delete a department
// @Description Deletes the department
// @ID deleteDepartment
// @Tags Departments
// @Produce json
// @Param id path string true "Department id" format(uuid)
// @Security SessionCookie
// @Success 204 "The department was deleted."
// @Failure 400 {object} errorResponse "The path parameter is not a valid, non-zero UUID."
// @Failure 401 {object} errorResponse "The session is missing, invalid, expired, or revoked."
// @Failure 403 {object} errorResponse "The account must change its password before accessing this route."
// @Failure 404 {object} errorResponse "No active department exists with this ID."
// @Failure 500 {object} errorResponse "The department could not be deleted because of an internal error."
// @Router /api/v1/departments/{id} [delete]
func (h systemSetupsHandler) deleteDepartment(c *gin.Context) {

	ctx := c.Request.Context()

	departmentID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, errorResponse{Error: "invalid department"})
		return
	}

	user, ok := getCurrentUser(c)
	if !ok {
		c.JSON(http.StatusInternalServerError, errorResponse{Error: "could not identify authenticated user"})
		return
	}

	if err := h.repository.DeleteDepartment(ctx, db.DeleteDepartmentParams{
		ID: departmentID, DeletedBy: uuid.NullUUID{UUID: user.ID, Valid: true},
	}); err != nil {
		handleApiError(c, h.logger, err, "department", "")
		return
	}

	h.invalidateDepartmentList(ctx)

	c.Status(http.StatusNoContent)
}

const listActiveDepartmentsCacheKey = "departments:all"

func listActiveBranchesCacheKey(isHeadOffice bool) string {
	return fmt.Sprintf("branches:all:is_head_office:%t", isHeadOffice)
}

func (h systemSetupsHandler) listActiveBranchesCache(ctx context.Context, isHeadOffice bool) (BranchListResponse, bool) {
	if h.cache == nil {
		return BranchListResponse{}, false
	}

	cached, found, err := h.cache.Get(ctx, listActiveBranchesCacheKey(isHeadOffice))
	if err != nil {
		h.logger.WarnContext(ctx, "read active branches list cache", "error", err)
		return BranchListResponse{}, false
	}

	if !found {
		return BranchListResponse{}, false
	}

	var response BranchListResponse
	if err := json.Unmarshal([]byte(cached), &response); err != nil {
		h.logger.WarnContext(ctx, "decode branches list cache", "error", err)
		h.invalidateBranchLists(ctx)
		return BranchListResponse{}, false
	}

	return response, found
}

func (h systemSetupsHandler) listActiveDepartmentsCache(ctx context.Context) (DepartmentListResponse, bool) {
	if h.cache == nil {
		return DepartmentListResponse{}, false
	}

	cached, found, err := h.cache.Get(ctx, listActiveDepartmentsCacheKey)
	if err != nil {
		h.logger.WarnContext(ctx, "read active departments list cache", "error", err)
		return DepartmentListResponse{}, false
	}

	if !found {
		return DepartmentListResponse{}, false
	}

	var response DepartmentListResponse
	if err := json.Unmarshal([]byte(cached), &response); err != nil {
		h.logger.WarnContext(ctx, "decode department list cache", "error", err)
		h.invalidateDepartmentList(ctx)
		return DepartmentListResponse{}, false
	}

	return response, found
}

func (h systemSetupsHandler) writeActiveBranchesListCache(ctx context.Context, response BranchListResponse, isHeadOffice bool) {
	if h.cache == nil {
		return
	}

	encoded, err := json.Marshal(response)
	if err != nil {
		h.logger.WarnContext(ctx, "encode branches list cache", "error", err)
		return
	}

	if err := h.cache.Set(ctx, listActiveBranchesCacheKey(isHeadOffice), string(encoded), systemSetupsCacheTTL); err != nil {
		h.logger.WarnContext(ctx, "write branches list cache", "error", err)
	}
}

func (h systemSetupsHandler) writeActiveDepartmentsListCache(ctx context.Context, response DepartmentListResponse) {
	if h.cache == nil {
		return
	}

	encoded, err := json.Marshal(response)
	if err != nil {
		h.logger.WarnContext(ctx, "encode system setup list cache", "error", err)
		return
	}
	if err := h.cache.Set(ctx, listActiveDepartmentsCacheKey, string(encoded), systemSetupsCacheTTL); err != nil {
		h.logger.WarnContext(ctx, "write system setup list cache", "error", err)
	}
}

func (h systemSetupsHandler) deleteSystemSetupsCacheEntry(ctx context.Context, key string) {
	if h.cache == nil {
		return
	}
	if err := h.cache.Delete(ctx, key); err != nil {
		h.logger.WarnContext(ctx, "delete system setup list cache entry", "cache_key", key, "error", err)
	}
}

func (h systemSetupsHandler) invalidateBranchLists(ctx context.Context) {
	h.deleteSystemSetupsCacheEntry(ctx, listActiveBranchesCacheKey(false))
	h.deleteSystemSetupsCacheEntry(ctx, listActiveBranchesCacheKey(true))
}

func (h systemSetupsHandler) invalidateDepartmentList(ctx context.Context) {
	h.deleteSystemSetupsCacheEntry(ctx, listActiveDepartmentsCacheKey)
}

func handleApiError(c *gin.Context, logger *slog.Logger, err error, resource, uniqueConstraint string) {
	if errors.Is(err, sql.ErrNoRows) {
		c.JSON(http.StatusNotFound, errorResponse{Error: resource + " not found"})
		return
	}

	if uniqueConstraint != "" && isUniqueConstraint(err, uniqueConstraint) {
		c.JSON(http.StatusConflict, errorResponse{Error: fmt.Sprintf("%s already exists", resource)})
		return
	}

	logger.ErrorContext(c.Request.Context(), resource, "error", err)
	c.JSON(http.StatusInternalServerError, errorResponse{Error: "Something went wrong"})
}

func getCurrentUser(c *gin.Context) (db.GetActiveUserSessionRow, bool) {
	value, exists := c.Get(authenticatedKey)
	if !exists {
		return db.GetActiveUserSessionRow{}, false
	}

	session, ok := value.(authenticatedSession)
	if !ok {
		return db.GetActiveUserSessionRow{}, false
	}

	return session.user, true
}

func isUniqueConstraint(err error, constraintName string) bool {
	var postgresError *pgconn.PgError
	if !errors.As(err, &postgresError) || postgresError.Code != "23505" {
		return false
	}
	return postgresError.ConstraintName == constraintName
}
