package server

import (
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/whoisnian/rocom-capture/internal/build"
)

// TestVersionRoute 保证首页角标取到的版本就是代码里的真源。
func TestVersionRoute(t *testing.T) {
	s := newTestServer(t)
	rr := httptest.NewRecorder()
	s.Handler().ServeHTTP(rr, httptest.NewRequest("GET", "/api/version", nil))
	if rr.Code != 200 {
		t.Fatalf("status = %d, want 200", rr.Code)
	}
	var got map[string]string
	if err := json.NewDecoder(rr.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got["version"] != build.Version {
		t.Fatalf("version = %q, want %q", got["version"], build.Version)
	}
}
