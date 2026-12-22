package health

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHealthProbes(t *testing.T) {
	dir := t.TempDir()
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	checker := NewChecker(dir, logger)

	// Startup before ready -> 503.
	rec := httptest.NewRecorder()
	checker.StartupHandler(rec, httptest.NewRequest(http.MethodGet, "/kio/health/startup", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("startup before ready = %d, want 503", rec.Code)
	}

	// Startup after ready -> 200.
	checker.SetStarted(true)
	rec = httptest.NewRecorder()
	checker.StartupHandler(rec, httptest.NewRequest(http.MethodGet, "/kio/health/startup", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("startup after ready = %d, want 200", rec.Code)
	}

	// Live probe always returns 200 without disk I/O.
	deadChecker := NewChecker(filepath.Join(dir, "does-not-exist"), logger)
	rec = httptest.NewRecorder()
	deadChecker.LiveHandler(rec, httptest.NewRequest(http.MethodGet, "/kio/health/live", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("live = %d, want 200", rec.Code)
	}

	// Ready without kio.db -> 503 without leaking path.
	rec = httptest.NewRecorder()
	checker.ReadyHandler(rec, httptest.NewRequest(http.MethodGet, "/kio/health/ready", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("ready without kio.db = %d, want 503", rec.Code)
	}
	if strings.Contains(rec.Body.String(), dir) {
		t.Fatalf("ready response leaked data dir: %s", rec.Body.String())
	}

	// Ready with missing dataDir -> 503 without leaking path.
	rec = httptest.NewRecorder()
	deadChecker.ReadyHandler(rec, httptest.NewRequest(http.MethodGet, "/kio/health/ready", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("ready missing dir = %d, want 503", rec.Code)
	}
	if strings.Contains(rec.Body.String(), dir) {
		t.Fatalf("ready response leaked data dir: %s", rec.Body.String())
	}

	// Create kio.db -> Ready returns 200.
	if err := os.WriteFile(filepath.Join(dir, "kio.db"), nil, 0o640); err != nil {
		t.Fatalf("create kio.db: %v", err)
	}
	rec = httptest.NewRecorder()
	checker.ReadyHandler(rec, httptest.NewRequest(http.MethodGet, "/kio/health/ready", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("ready with kio.db = %d, want 200", rec.Code)
	}
}
