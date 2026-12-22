package health

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"sync/atomic"
)

// Checker exposes Kubernetes-style startup, live, and ready HTTP handlers.
type Checker struct {
	dataDir string
	logger  *slog.Logger
	started atomic.Bool
}

// NewChecker constructs a health Checker targeting dataDir.
func NewChecker(dataDir string, logger *slog.Logger) *Checker {
	if logger == nil {
		logger = slog.Default()
	}
	return &Checker{
		dataDir: dataDir,
		logger:  logger,
	}
}

// MarkStarted marks startup initialization as completed.
func (c *Checker) MarkStarted() {
	c.started.Store(true)
}

// SetStarted toggles whether startup initialization has completed.
func (c *Checker) SetStarted(ready bool) {
	c.started.Store(ready)
}

// StartupHandler serves GET /kio/health/startup.
func (c *Checker) StartupHandler(w http.ResponseWriter, _ *http.Request) {
	if !c.started.Load() {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{
			"status": "starting",
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{
		"status": "ok",
	})
}

// LiveHandler serves GET /kio/health/live without performing any disk I/O.
func (c *Checker) LiveHandler(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{
		"status": "ok",
	})
}

// ReadyHandler serves GET /kio/health/ready by verifying data-dir writability and kio.db accessibility.
// OS file paths and detailed errors are logged internally and never leaked in HTTP responses.
func (c *Checker) ReadyHandler(w http.ResponseWriter, _ *http.Request) {
	if err := checkDirWritable(c.dataDir); err != nil {
		c.logger.Warn("health.ready_failed", "reason", "data_dir_not_writable")
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{
			"status": "not_ready",
			"reason": "storage_unavailable",
		})
		return
	}

	dbPath := filepath.Join(c.dataDir, "kio.db")
	info, err := os.Stat(dbPath)
	if err != nil || info.IsDir() {
		c.logger.Warn("health.ready_failed", "reason", "db_unavailable")
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{
			"status": "not_ready",
			"reason": "metadata_unavailable",
		})
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{
		"status": "ok",
	})
}

func checkDirWritable(dir string) error {
	f, err := os.CreateTemp(dir, ".kio-ready-*")
	if err != nil {
		return err
	}
	name := f.Name()
	if err := f.Close(); err != nil {
		_ = os.Remove(name)
		return err
	}
	return os.Remove(name)
}

func writeJSON(w http.ResponseWriter, status int, payload map[string]string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
