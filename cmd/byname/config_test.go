package main

import (
	"strings"
	"testing"
)

func TestPublicOrigin(t *testing.T) {
	for _, raw := range []string{"https://example.com/#section", "https://example.com?", "https://example.com/%2F", "https://user:secret@example.com", "https://:8080", "http://127.0.0.1:8080", "https://[::1]"} {
		t.Setenv("PUBLIC_URL", raw)
		if _, err := loadAuthConfig("8080"); err == nil || strings.Contains(err.Error(), "secret") {
			t.Errorf("expected a redacted origin error, got %v", err)
		}
	}
}

func TestPoolOptions(t *testing.T) {
	t.Setenv("ENCRYPTION_KEY", "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=")
	for _, tc := range []struct {
		dsn      string
		want     int32
		explicit bool
	}{
		{"postgres://localhost/byname?application_name=pool_max_conns", defaultPoolSize, false},
		{"postgres://localhost/byname?pool_max_conns=7", 7, true},
		{"host=localhost pool_max_conns=9", 9, true},
	} {
		t.Setenv("DATABASE_URL", tc.dsn)
		cfg, err := loadConfig()
		if err != nil {
			t.Fatal(err)
		}
		if cfg.DB.MaxConns != tc.want || cfg.DBSizeSet != tc.explicit {
			t.Errorf("%s: got %d, explicit %v", tc.dsn, cfg.DB.MaxConns, cfg.DBSizeSet)
		}
	}
}
