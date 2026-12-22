package api

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/atlascoresoft/kio/internal/config"
	"github.com/atlascoresoft/kio/internal/health"
	"github.com/atlascoresoft/kio/internal/license"
	"github.com/atlascoresoft/kio/internal/storage"
)

func TestConsoleRoutesAndSPAFallback(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "kio.db"), nil, 0o640); err != nil {
		t.Fatalf("create kio.db: %v", err)
	}
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	checker := health.NewChecker(dir, logger)
	checker.MarkStarted()

	memWeb := fstest.MapFS{
		"dist/index.html":    {Data: []byte("<!doctype html><html>KIO SPA</html>")},
		"dist/assets/app.js": {Data: []byte("console.log('kio');")},
	}

	store, err := storage.New(dir)
	if err != nil {
		t.Fatalf("storage.New: %v", err)
	}

	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	licMgr, err := license.NewManagerWithPublicKey(pub)
	if err != nil {
		t.Fatalf("NewManagerWithPublicKey: %v", err)
	}

	handler := NewConsoleHandler(ConsoleDeps{
		Config: config.Config{
			DataDir:         dir,
			APIAddr:         ":9000",
			ConsoleAddr:     ":9001",
			ConsoleBasePath: "/",
			Airgap:          true,
		},
		Store:          store,
		Health:         checker,
		License:        licMgr.Registry(),
		LicenseManager: licMgr,
		Logger:         logger,
		WebFS:          memWeb,
		Version:        "0.1.0",
	})

	// Status endpoint
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/kio/api/v1/status", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status endpoint = %d, want 200", rec.Code)
	}
	var st map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatalf("invalid status JSON: %v", err)
	}
	if st["edition"] != "community" || st["airgap"] != true || st["version"] != "0.1.0" {
		t.Fatalf("unexpected status payload: %+v", st)
	}

	// License GET -> defaults to community
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/license", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/license = %d, want 200", rec.Code)
	}
	var licStatus licenseStatusResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &licStatus); err != nil {
		t.Fatalf("invalid license JSON: %v", err)
	}
	if licStatus.Tier != "community" || licStatus.Active {
		t.Fatalf("unexpected initial license status: %+v", licStatus)
	}

	// License POST invalid -> 400
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/license/activate", strings.NewReader(`{"version":1,"payload":"bad","signature":"bad"}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("POST invalid license = %d, want 400", rec.Code)
	}

	// License POST valid signed Enterprise .lic -> 200
	rawPayload, _ := json.Marshal(license.Claims{
		LicenseID: "lic-console-1",
		Tier:      "enterprise",
		Features:  []string{"audit_logs"},
		ExpiresAt: time.Now().Add(24 * time.Hour),
	})
	sig := ed25519.Sign(priv, rawPayload)
	signedBody, _ := json.Marshal(license.SignedLicense{
		Version:   1,
		Payload:   base64.StdEncoding.EncodeToString(rawPayload),
		Signature: base64.StdEncoding.EncodeToString(sig),
	})
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/license/activate", bytes.NewReader(signedBody)))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST valid license = %d, want 200 (%s)", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &licStatus); err != nil {
		t.Fatalf("invalid activated license JSON: %v", err)
	}
	if licStatus.Tier != "enterprise" || !licStatus.Active || len(licStatus.Features) != 1 || licStatus.Features[0] != "audit_logs" {
		t.Fatalf("unexpected activated license status: %+v", licStatus)
	}

	// Health probes
	for _, probe := range []string{"/kio/health/startup", "/kio/health/live", "/kio/health/ready"} {
		rec = httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, probe, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s = %d, want 200", probe, rec.Code)
		}
	}

	// Locked enterprise route -> 402
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/kio/api/v1/enterprise/kms", nil))
	if rec.Code != http.StatusPaymentRequired {
		t.Fatalf("enterprise route = %d, want 402", rec.Code)
	}
	var paywall map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &paywall); err != nil {
		t.Fatalf("invalid 402 JSON: %v", err)
	}
	if paywall["error"] != "enterprise_feature_required" || paywall["feature"] != "kms" {
		t.Fatalf("unexpected 402 payload: %+v", paywall)
	}

	// Unknown /kio/ and /api/ paths -> 404 JSON
	for _, missing := range []string{"/kio/api/v1/missing", "/api/v1/missing"} {
		rec = httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, missing, nil))
		if rec.Code != http.StatusNotFound {
			t.Fatalf("unknown path %s = %d, want 404", missing, rec.Code)
		}
	}

	// Existing static asset
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/assets/app.js", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "console.log('kio')") {
		t.Fatalf("static asset failed: %d %q", rec.Code, rec.Body.String())
	}

	// SPA fallback for client-side route
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/buckets/my-bucket", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "KIO SPA") {
		t.Fatalf("SPA fallback failed: %d %q", rec.Code, rec.Body.String())
	}
}

func TestConsoleBasePathSPA(t *testing.T) {
	memWeb := fstest.MapFS{
		"dist/index.html":    {Data: []byte("<!doctype html><html>KIO SUBPATH SPA</html>")},
		"dist/assets/app.js": {Data: []byte("console.log('sub');")},
	}
	handler := NewConsoleHandler(ConsoleDeps{
		Config: config.Config{
			ConsoleBasePath: "/console",
		},
		WebFS: memWeb,
	})

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/console/assets/app.js", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "console.log('sub')") {
		t.Fatalf("subpath asset = %d %q", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/console/license", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "KIO SUBPATH SPA") {
		t.Fatalf("subpath SPA fallback = %d %q", rec.Code, rec.Body.String())
	}
}

func TestConsoleBucketAndObjectAPI(t *testing.T) {
	dir := t.TempDir()
	store, err := storage.New(dir)
	if err != nil {
		t.Fatalf("storage.New: %v", err)
	}
	if err := store.EnsureInitialized(); err != nil {
		t.Fatalf("EnsureInitialized: %v", err)
	}

	handler := NewConsoleHandler(ConsoleDeps{
		Config: config.Config{DataDir: dir, APIAddr: ":9000", ConsoleAddr: ":9001"},
		Store:  store,
	})

	// Create bucket
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/buckets", strings.NewReader(`{"name":"console-bucket"}`)))
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /api/v1/buckets = %d (%s), want 201", rec.Code, rec.Body.String())
	}

	// Upload object
	rec = httptest.NewRecorder()
	putReq := httptest.NewRequest(http.MethodPut, "/api/v1/buckets/console-bucket/objects/docs/hello.txt", strings.NewReader("hello console"))
	putReq.Header.Set("Content-Type", "text/plain")
	handler.ServeHTTP(rec, putReq)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT object = %d (%s), want 200", rec.Code, rec.Body.String())
	}

	// Status includes objects_count == 1
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/kio/api/v1/status", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET status = %d, want 200", rec.Code)
	}
	var st map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatalf("invalid status JSON: %v", err)
	}
	if int(st["buckets_count"].(float64)) != 1 || int(st["objects_count"].(float64)) != 1 {
		t.Fatalf("unexpected counts in status: %+v", st)
	}

	// List buckets
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/buckets", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "console-bucket") {
		t.Fatalf("GET buckets = %d %s", rec.Code, rec.Body.String())
	}

	// List objects
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/buckets/console-bucket/objects", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "docs/hello.txt") {
		t.Fatalf("GET objects = %d %s", rec.Code, rec.Body.String())
	}

	// Download object
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/buckets/console-bucket/objects/docs/hello.txt", nil))
	if rec.Code != http.StatusOK || rec.Body.String() != "hello console" {
		t.Fatalf("GET object = %d %q", rec.Code, rec.Body.String())
	}

	// Delete object then bucket
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/api/v1/buckets/console-bucket/objects/docs/hello.txt", nil))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("DELETE object = %d, want 204", rec.Code)
	}
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/api/v1/buckets/console-bucket", nil))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("DELETE bucket = %d, want 204", rec.Code)
	}
}
