package config

import (
	"testing"

	"github.com/gin-gonic/gin"
)

func TestLoadSessionCookieSecureConfiguration(t *testing.T) {
	t.Setenv("DB_URL", "postgres://user:pass@localhost:5432/db?sslmode=disable")
	t.Setenv("DRAGONFLY_URL", "")
	originalMode := gin.Mode()
	defer gin.SetMode(originalMode)

	for _, test := range []struct {
		mode           string
		secureExpected bool
	}{
		{mode: gin.DebugMode, secureExpected: false},
		{mode: gin.TestMode, secureExpected: false},
		{mode: gin.ReleaseMode, secureExpected: true},
	} {
		t.Run(test.mode, func(t *testing.T) {
			gin.SetMode(test.mode)
			cfg, err := Load()
			if err != nil {
				t.Fatalf("load config in Gin %s mode: %v", test.mode, err)
			}
			if cfg.SessionCookieSecure != test.secureExpected {
				t.Errorf("SessionCookieSecure = %t in Gin %s mode; want %t", cfg.SessionCookieSecure, test.mode, test.secureExpected)
			}
		})
	}
}
