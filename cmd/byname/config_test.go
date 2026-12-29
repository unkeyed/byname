package main

import (
	"strings"
	"testing"
)

func TestPublicOrigin(t *testing.T) {
	for _, raw := range []string{"https://example.com/#section", "https://example.com?", "https://example.com/%2F", "https://user:secret@example.com", "https://:8080"} {
		t.Setenv("PUBLIC_URL", raw)
		if _, err := loadAuthConfig("8080"); err == nil || strings.Contains(err.Error(), "secret") {
			t.Errorf("expected a redacted origin error, got %v", err)
		}
	}
}
