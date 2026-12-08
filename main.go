// @title Pinnacle Backend API
// @version 1.0
// @description HTTP API for managing Pinnacle COCOSHEA.
// @description ...
// @servers.url /
// @servers.description The API origin serving this documentation.
// @securityDefinitions.apikey SessionCookie
// @in cookie
// @name pinnacle_session
// @description Opaque HttpOnly session cookie issued by the login endpoint.
package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"pinnacle-backend/internal/app"
	"pinnacle-backend/internal/config"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	slog.SetDefault(logger)

	if err := run(logger); err != nil {
		logger.Error("API stopped", "error", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	return app.Run(ctx, cfg, logger)
}
