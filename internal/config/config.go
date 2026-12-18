package config

import (
	"fmt"
	"os"
	"strings"

	"github.com/gin-gonic/gin"
)

type Config struct {
	ListenAddr          string
	DatabaseURL         string
	DragonflyURL        string
	ClientURL           string
	SessionCookieSecure bool
}

func Load() (Config, error) {
	databaseURL := strings.TrimSpace(os.Getenv("DB_URL"))
	if databaseURL == "" {
		return Config{}, fmt.Errorf("DB_URL is required")
	}

	dragonflyURL := strings.TrimSpace(os.Getenv("DRAGONFLY_URL"))
	if dragonflyURL == "" {
		dragonflyURL = "dragonfly:6379"
	}

	return Config{
		ListenAddr:          ":8099",
		DatabaseURL:         databaseURL,
		DragonflyURL:        dragonflyURL,
		ClientURL:           strings.TrimSpace(os.Getenv("CLIENT_URL")),
		SessionCookieSecure: gin.Mode() == gin.ReleaseMode,
	}, nil
}
