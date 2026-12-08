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
	DragonflyAddr       string
	SessionCookieSecure bool
}

func Load() (Config, error) {
	databaseURL := strings.TrimSpace(os.Getenv("DB_URL"))
	if databaseURL == "" {
		return Config{}, fmt.Errorf("DB_URL is required")
	}

	dragonflyAddr := strings.TrimSpace(os.Getenv("DRAGONFLY_URL"))
	if dragonflyAddr == "" {
		dragonflyAddr = "dragonfly:6379"
	}

	return Config{
		ListenAddr:          ":8099",
		DatabaseURL:         databaseURL,
		DragonflyAddr:       dragonflyAddr,
		SessionCookieSecure: gin.Mode() == gin.ReleaseMode,
	}, nil
}
