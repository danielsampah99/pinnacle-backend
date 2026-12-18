package app

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"pinnacle-backend/internal/config"
	"pinnacle-backend/internal/db"
	"pinnacle-backend/internal/httpapi"

	"github.com/redis/go-redis/v9"

	_ "github.com/jackc/pgx/v5/stdlib"
)

func Run(ctx context.Context, cfg config.Config, logger *slog.Logger) error {
	database, err := sql.Open("pgx", cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("open PostgreSQL connection: %w", err)
	}
	defer func() {
		if err := database.Close(); err != nil {
			logger.Warn("close PostgreSQL connection", "error", err)
		}
	}()

	startupCtx, cancelStartup := context.WithTimeout(ctx, 5*time.Second)
	if err := database.PingContext(startupCtx); err != nil {
		cancelStartup()
		return fmt.Errorf("connect to PostgreSQL: %w", err)
	}
	cancelStartup()

	dragonflyOpts, err := redis.ParseURL(cfg.DragonflyURL)
	if err != nil {
		cancelStartup()
		return fmt.Errorf("connect to dragonfly-db: %w", err)
	}

	cache := redis.NewClient(dragonflyOpts)
	defer func() {
		if err := cache.Close(); err != nil {
			logger.Warn("close Dragonfly connection", "error", err)
		}
	}()

	startupCtx, cancelStartup = context.WithTimeout(ctx, 5*time.Second)
	if err := cache.Ping(startupCtx).Err(); err != nil {
		cancelStartup()
		return fmt.Errorf("connect to Dragonfly at %s: %w", cfg.DragonflyURL, err)
	}
	cancelStartup()

	queries := db.New(database)
	cleanupCtx, cancelCleanup := context.WithCancel(ctx)
	cleanupDone := make(chan struct{})
	go func() {
		defer close(cleanupDone)
		cleanupInactiveUserSessions(cleanupCtx, queries, logger)
	}()
	defer func() {
		cancelCleanup()
		<-cleanupDone
	}()

	readiness := dependencyReadiness{queries: queries, cache: cache}
	router := httpapi.NewRouter(logger, readiness, cfg.ClientURL)
	userCache := dragonflyCache{client: cache}

	sessionMiddleware := httpapi.RegisterAuthRoutes(router, logger, queries, cfg.SessionCookieSecure, dragonflyLoginLimiter{client: cache}, userCache)

	httpapi.RegisterUserRoutes(router, logger, queries, userCache, sessionMiddleware)
	httpapi.RegisterSystemSetupRoutes(router, logger, queries, userCache, sessionMiddleware)
	httpapi.RegisterBankRoutes(router, logger, queries, userCache, sessionMiddleware)
	httpapi.RegisterOccupationRoutes(router, logger, queries, userCache, sessionMiddleware)
	httpapi.RegisterBankAccountTypeRoutes(router, logger, queries, userCache, sessionMiddleware)
	httpapi.RegisterMaritalStatusRoutes(router, logger, queries, userCache, sessionMiddleware)
	httpapi.RegisterIDCardTypeRoutes(router, logger, queries, userCache, sessionMiddleware)
	httpapi.RegisterMobileNetworkRoutes(router, logger, queries, userCache, sessionMiddleware)
	httpapi.RegisterAgencyTypeRoutes(router, logger, queries, userCache, sessionMiddleware)
	httpapi.RegisterAgencyRoutes(router, logger, queries, sessionMiddleware)
	httpapi.RegisterCustomerRoutes(router, logger, queries, sessionMiddleware)
	httpapi.RegisterRegionRoutes(router, logger, queries, userCache, sessionMiddleware)

	server := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second,
	}

	serverErrors := make(chan error, 1)
	go func() {
		logger.Info("API listening", "address", cfg.ListenAddr)
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErrors <- err
			return
		}
		serverErrors <- nil
	}()

	select {
	case err := <-serverErrors:
		if err != nil {
			return fmt.Errorf("serve HTTP: %w", err)
		}
		return nil
	case <-ctx.Done():
		logger.Info("shutting down API")
		shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancelShutdown()
		if err := server.Shutdown(shutdownCtx); err != nil {
			return fmt.Errorf("shut down HTTP server: %w", err)
		}
		if err := <-serverErrors; err != nil {
			return fmt.Errorf("serve HTTP: %w", err)
		}
		return nil
	}
}

type dependencyReadiness struct {
	queries *db.Queries
	cache   *redis.Client
}

type dragonflyCache struct {
	client *redis.Client
}

type dragonflyLoginLimiter struct {
	client *redis.Client
}

func (l dragonflyLoginLimiter) Allow(ctx context.Context, clientIP string, limit int, window time.Duration) (bool, error) {
	const incrementLoginAttempts = `
local attempts = redis.call('INCR', KEYS[1])
if attempts == 1 then
    redis.call('EXPIRE', KEYS[1], ARGV[1])
end
return attempts
`
	key := "auth:login:attempts:" + clientIP
	attempts, err := l.client.Eval(ctx, incrementLoginAttempts, []string{key}, int64(window.Seconds())).Int64()
	if err != nil {
		return false, err
	}
	return attempts <= int64(limit), nil
}

func (c dragonflyCache) Get(ctx context.Context, key string) (string, bool, error) {
	value, err := c.client.Get(ctx, key).Result()
	if errors.Is(err, redis.Nil) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return value, true, nil
}

func (c dragonflyCache) Set(ctx context.Context, key, value string, expiration time.Duration) error {
	return c.client.Set(ctx, key, value, expiration).Err()
}

func (c dragonflyCache) Delete(ctx context.Context, key string) error {
	return c.client.Del(ctx, key).Err()
}

func (r dependencyReadiness) Check(ctx context.Context) error {
	if _, err := r.queries.Ping(ctx); err != nil {
		return fmt.Errorf("PostgreSQL: %w", err)
	}
	if err := r.cache.Ping(ctx).Err(); err != nil {
		return fmt.Errorf("dragonfly: %w", err)
	}
	return nil
}

func cleanupInactiveUserSessions(ctx context.Context, queries *db.Queries, logger *slog.Logger) {
	const cleanupInterval = 24 * time.Hour
	ticker := time.NewTicker(cleanupInterval)
	defer ticker.Stop()
	cleanup := func() {
		cleanupCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		deleted, err := queries.DeleteExpiredOrRevokedUserSessions(cleanupCtx)
		if err != nil {
			logger.ErrorContext(cleanupCtx, "delete expired or revoked user sessions", "error", err)
			return
		}
		if deleted > 0 {
			logger.InfoContext(cleanupCtx, "deleted expired or revoked user sessions", "count", deleted)
		}
	}

	cleanup()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			cleanup()
		}
	}
}
