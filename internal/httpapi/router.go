package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
	"github.com/gin-gonic/gin/binding"
)

type ReadinessChecker interface {
	Check(context.Context) error
}

var configureGinBinding sync.Once

func NewRouter(logger *slog.Logger, readiness ReadinessChecker, clientURL string) *gin.Engine {
	clientOrigin := strings.TrimSpace(clientURL)
	configureGinBinding.Do(func() {
		binding.EnableDecoderDisallowUnknownFields = true
	})
	router := gin.New()

	router.Use(requestLogger(logger), recoverPanics(logger))

	if clientOrigin != "" {
		router.Use(cors.New(cors.Config{
			AllowOrigins:     []string{clientOrigin},
			AllowMethods:     []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodDelete},
			AllowHeaders:     []string{"Content-Type"},
			AllowCredentials: true,
		}))
	}

	registerDocumentationRoutes(router)

	router.GET("/healthz", healthz)
	router.GET("/readyz", readinessHandler(logger, readiness))

	return router
}

type healthResponse struct {
	// Status is always "ok" when the process can respond.
	Status string `json:"status" binding:"required" example:"ok"`
}

type readinessResponse struct {
	// Status is "ready" when dependencies are available, or "not_ready" otherwise.
	Status string `json:"status" binding:"required" example:"ready"`
}

type errorResponse struct {
	// Error is a concise machine-readable summary of the failure.
	Error string `json:"error" binding:"required" example:"user not found"`
	// Details contains field-level validation messages when the request body can be validated.
	Details []string `json:"details,omitempty" example:"email is required"`
}

// healthz GoDoc
// @Summary Check API liveness
// @Description Confirms that the HTTP process is running. This probe does not check PostgreSQL or Dragonfly; use the readiness endpoint to verify dependencies.
// @Tags health
// @Produce json
// @Success 200 {object} healthResponse "The API process is alive."
// @Router /healthz [get]
func healthz(c *gin.Context) {
	c.JSON(http.StatusOK, healthResponse{Status: "ok"})
}

// readinessHandler GoDoc
// @Summary Check API readiness
// @Description Checks that the API can reach PostgreSQL and Dragonfly. The check has a three-second timeout and reports not-ready if either dependency is unavailable.
// @Tags health
// @Produce json
// @Success 200 {object} readinessResponse "The API and its required dependencies are ready."
// @Failure 503 {object} readinessResponse "PostgreSQL or Dragonfly is unavailable."
// @Router /readyz [get]
func readinessHandler(logger *slog.Logger, readiness ReadinessChecker) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 3*time.Second)
		defer cancel()

		if err := readiness.Check(ctx); err != nil {
			logger.WarnContext(ctx, "readiness check failed", "error", err)
			c.JSON(http.StatusServiceUnavailable, readinessResponse{Status: "not_ready"})
			return
		}

		c.JSON(http.StatusOK, readinessResponse{Status: "ready"})
	}
}

func requestLogger(logger *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		startedAt := time.Now()
		c.Next()

		logger.InfoContext(c.Request.Context(), "HTTP request",
			"method", c.Request.Method,
			"path", c.Request.URL.Path,
			"status", c.Writer.Status(),
			"duration", time.Since(startedAt),
		)
	}
}

func recoverPanics(logger *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			if recovered := recover(); recovered != nil {
				logger.ErrorContext(c.Request.Context(), "HTTP handler panic",
					"panic", recovered,
					"stack", string(debug.Stack()),
				)
				c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
			}
		}()

		c.Next()
	}
}
