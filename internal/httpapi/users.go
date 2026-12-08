package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"pinnacle-backend/internal/db"

	"github.com/gin-gonic/gin"
	"github.com/go-playground/validator/v10"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"golang.org/x/crypto/bcrypt"
)

const userCacheTTL = 5 * time.Minute

type UserRepository interface {
	CreateUser(context.Context, db.CreateUserParams) (db.CreateUserRow, error)
	GetActiveUserByID(context.Context, uuid.UUID) (db.GetActiveUserByIDRow, error)
}

type UserCache interface {
	Get(context.Context, string) (string, bool, error)
	Set(context.Context, string, string, time.Duration) error
	Delete(context.Context, string) error
}

type userHandler struct {
	logger     *slog.Logger
	repository UserRepository
	cache      UserCache
}

type createUserRequest struct {
	// Email is required, is limited to 255 characters, and is normalized to lowercase before persistence.
	Email string `json:"email" binding:"required,email,max=255" format:"email" example:"ada@pinnacle.com"`

	// Password is required; it must have at least 12 characters.
	Password string `json:"password" binding:"required,min=12,max=72" format:"password" example:"correct-horse-battery"`

	// displayName is optional; blank values are treated as omitted.
	DisplayName *string `json:"displayName" binding:"omitempty,max=255" example:"Test Test"`

	// branchId is an optional branch UUID assignment and is not checked against a branch table yet.
	BranchID *string `json:"branchId" binding:"omitnil,uuid" format:"uuid" example:"1c5f3d9d-ef56-4d4a-9c4c-c79f5b546837"`

	// DepartmentID is an optional department UUID assignment and is not checked against a department table yet.
	DepartmentID *string `json:"departmentId" binding:"omitnil,uuid" format:"uuid"`
} // @name CreateUser

type CreateUserResponse struct {
	ID                 uuid.UUID  `json:"id" binding:"required" format:"uuid"`
	Email              string     `json:"email" binding:"required"`
	DisplayName        *string    `json:"displayName,omitempty"`
	BranchID           *uuid.UUID `json:"branchId,omitempty" format:"uuid"`
	DepartmentID       *uuid.UUID `json:"departmentId,omitempty" format:"uuid"`
	MustChangePassword bool       `json:"mustChangePassword" binding:"required"`
	CreatedAt          time.Time  `json:"createdAt" binding:"required" format:"date-time"`
	UpdatedAt          *time.Time `json:"updatedAt,omitempty" format:"date-time"`
}

func RegisterUserRoutes(router *gin.Engine, logger *slog.Logger, repository UserRepository, cache UserCache, requireSession gin.HandlerFunc) {
	handler := userHandler{logger: logger, repository: repository, cache: cache}
	users := router.Group("/api/v1/users")
	users.POST("", handler.create)
	users.GET("/:id", requireSession, handler.getByID)
}

const maxJSONBodyBytes = 1 << 20

func bindJSON(c *gin.Context, destination any) bool {
	mediaType := strings.ToLower(strings.TrimSpace(strings.Split(c.GetHeader("Content-Type"), ";")[0]))
	if mediaType != "application/json" {
		c.JSON(http.StatusUnsupportedMediaType, errorResponse{Error: "content type must be application/json"})
		return false
	}

	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxJSONBodyBytes)
	if err := c.ShouldBindJSON(destination); err != nil {
		if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
			c.JSON(http.StatusRequestEntityTooLarge, errorResponse{Error: "request body too large"})
			return false
		}
		c.JSON(http.StatusBadRequest, errorResponse{
			Error:   "invalid request body",
			Details: describeValidationErrors(err),
		})
		return false
	}
	return true
}

// create GoDoc
// @Summary Create a user account
// @Description Creates a user and returns its public account representation. Email addresses must be valid before normalization to lowercase.
// @ID createUser
// @Tags Users
// @Accept json
// @Produce json
// @Param request body CreateUser true "Account details"
// @Success 201 {object} CreateUserResponse "The account was created. The Location header contains its resource URI."
// @Header 201 {string} Location "Relative URI of the created user, for example /api/v1/users/{id}."
// @Failure 400 {object} errorResponse "Malformed JSON, unknown fields, missing or invalid values, an invalid UUID assignment, or a password outside the supported length. Validation details are included when available."
// @Failure 413 {object} errorResponse "The JSON request body exceeds the 1 MiB limit."
// @Failure 409 {object} errorResponse "An active account already uses this email address, ignoring case."
// @Failure 415 {object} errorResponse "The request Content-Type must be application/json."
// @Failure 500 {object} errorResponse "The user could not be created because of an internal error."
// @Router /api/v1/users [post]
func (h userHandler) create(c *gin.Context) {
	var request createUserRequest
	if !bindJSON(c, &request) {
		return
	}

	request.Email = strings.ToLower(strings.TrimSpace(request.Email))
	if request.DisplayName != nil {
		trimmedName := strings.TrimSpace(*request.DisplayName)
		if trimmedName == "" {
			request.DisplayName = nil
		} else {
			request.DisplayName = &trimmedName
		}
	}
	if len(request.Password) > 72 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body", "details": []string{"password must be at most 72 bytes"}})
		return
	}
	branchID, branchIDValid := parseOptionalUUID(request.BranchID)
	departmentID, departmentIDValid := parseOptionalUUID(request.DepartmentID)
	if !branchIDValid || !departmentIDValid {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body", "details": []string{"branchId and departmentId must be valid, non-zero UUIDs"}})
		return
	}

	passwordHash, err := bcrypt.GenerateFromPassword([]byte(request.Password), bcrypt.DefaultCost)
	if err != nil {
		h.logger.ErrorContext(c.Request.Context(), "hash user password", "error", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not create user"})
		return
	}

	params := db.CreateUserParams{
		Email:        request.Email,
		PasswordHash: string(passwordHash),
		DisplayName:  request.DisplayName,
		BranchID:     branchID,
		DepartmentID: departmentID,
	}

	created, err := h.repository.CreateUser(c.Request.Context(), params)
	if err != nil {
		if isEmailConflict(err) {
			c.JSON(http.StatusConflict, gin.H{"error": "email already exists"})
			return
		}
		h.logger.ErrorContext(c.Request.Context(), "create user", "error", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not create user"})
		return
	}

	response := responseFromCreatedUser(created)
	c.Header("Location", "/api/v1/users/"+created.ID.String())
	c.JSON(http.StatusCreated, response)
}

// getByID GoDoc
// @Summary Get a user by ID
// @Description Returns an active user by UUID. Soft-deleted users are intentionally hidden and return 404. Responses are cached for up to five minutes; a cache miss or cache outage falls back to PostgreSQL.
// @Description Requires a valid session and, if the account requires a password change, that change must be completed first. The response never includes the stored password hash.
// @ID getUserByID
// @Tags Users
// @Produce json
// @Param id path string true "User UUID" format(uuid) example(046b6a4d-b5de-4e8d-a5ef-34cc05cb970a)
// @Security SessionCookie
// @Success 200 {object} CreateUserResponse "The active user account."
// @Failure 400 {object} errorResponse "The path parameter is not a valid, non-zero UUID."
// @Failure 404 {object} errorResponse "No active user exists with this ID."
// @Failure 401 {object} errorResponse "The session is missing, invalid, expired, or revoked."
// @Failure 403 {object} errorResponse "The account must change its password before accessing this route."
// @Failure 500 {object} errorResponse "The user could not be retrieved because of an internal error."
// @Router /api/v1/users/{id} [get]
func (h userHandler) getByID(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil || id == uuid.Nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "id must be a valid UUID"})
		return
	}

	cacheKey := "users:v1:" + id.String()
	if cached, found, err := h.cache.Get(c.Request.Context(), cacheKey); err != nil {
		h.logger.WarnContext(c.Request.Context(), "read user cache", "error", err)
	} else if found {
		var response CreateUserResponse
		if err := json.Unmarshal([]byte(cached), &response); err == nil && response.ID == id {
			c.JSON(http.StatusOK, response)
			return
		}
		h.logger.WarnContext(c.Request.Context(), "invalid user cache entry", "user_id", id)
		if err := h.cache.Delete(c.Request.Context(), cacheKey); err != nil {
			h.logger.WarnContext(c.Request.Context(), "delete invalid user cache entry", "error", err)
		}
	}

	user, err := h.repository.GetActiveUserByID(c.Request.Context(), id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			c.JSON(http.StatusNotFound, gin.H{"error": "user not found"})
			return
		}
		h.logger.ErrorContext(c.Request.Context(), "get user", "user_id", id, "error", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not get user"})
		return
	}

	response := responseFromActiveUser(user)
	if encoded, err := json.Marshal(response); err != nil {
		h.logger.WarnContext(c.Request.Context(), "encode user cache entry", "user_id", id, "error", err)
	} else if err := h.cache.Set(c.Request.Context(), cacheKey, string(encoded), userCacheTTL); err != nil {
		h.logger.WarnContext(c.Request.Context(), "write user cache", "user_id", id, "error", err)
	}
	c.JSON(http.StatusOK, response)
}

func responseFromCreatedUser(user db.CreateUserRow) CreateUserResponse {
	return CreateUserResponse{
		ID:                 user.ID,
		Email:              user.Email,
		DisplayName:        user.DisplayName,
		BranchID:           nullableUUID(user.BranchID),
		DepartmentID:       nullableUUID(user.DepartmentID),
		MustChangePassword: user.MustChangePassword,
		CreatedAt:          user.CreatedAt,
		UpdatedAt:          nullableTime(user.UpdatedAt),
	}
}

func responseFromActiveUser(user db.GetActiveUserByIDRow) CreateUserResponse {
	return CreateUserResponse{
		ID:                 user.ID,
		Email:              user.Email,
		DisplayName:        user.DisplayName,
		BranchID:           nullableUUID(user.BranchID),
		DepartmentID:       nullableUUID(user.DepartmentID),
		MustChangePassword: user.MustChangePassword,
		CreatedAt:          user.CreatedAt,
		UpdatedAt:          nullableTime(user.UpdatedAt),
	}
}

func nullableUUID(value uuid.NullUUID) *uuid.UUID {
	if !value.Valid {
		return nil
	}
	return &value.UUID
}

func parseOptionalUUID(value *string) (uuid.NullUUID, bool) {
	if value == nil {
		return uuid.NullUUID{}, true
	}

	id, err := uuid.Parse(*value)
	if err != nil || id == uuid.Nil {
		return uuid.NullUUID{}, false
	}
	return uuid.NullUUID{UUID: id, Valid: true}, true
}

func nullableTime(value sql.NullTime) *time.Time {
	if !value.Valid {
		return nil
	}
	return &value.Time
}

func isEmailConflict(err error) bool {
	var postgresError *pgconn.PgError
	return errors.As(err, &postgresError) && postgresError.Code == "23505" && postgresError.ConstraintName == "users_active_email_lower_unique_idx"
}

func describeValidationErrors(err error) []string {
	var validationErrors validator.ValidationErrors
	if !errors.As(err, &validationErrors) {
		return []string{"request fields are invalid"}
	}

	details := make([]string, 0, len(validationErrors))
	for _, validationError := range validationErrors {
		field := strings.ToLower(validationError.Field())
		switch validationError.Tag() {
		case "required":
			details = append(details, field+" is required")
		case "email":
			details = append(details, field+" must be a valid email address")
		case "min":
			details = append(details, field+" is too short")
		case "max":
			details = append(details, field+" is too long")
		default:
			details = append(details, field+" is invalid")
		}
	}
	return details
}
