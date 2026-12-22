package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/atlascoresoft/kio/internal/config"
	"github.com/atlascoresoft/kio/internal/health"
	"github.com/atlascoresoft/kio/internal/license"
	"github.com/atlascoresoft/kio/internal/storage"
)

const (
	AppVersion        = "0.1.0"
	maxLicenseBodyLen = 1 << 20   // 1 MiB
	maxUploadBodyLen  = 256 << 20 // 256 MiB
)

var licTmpSeq atomic.Uint64

// ConsoleDeps bundles dependencies for the :9001 Control API + embedded UI server.
type ConsoleDeps struct {
	Config         config.Config
	Store          storage.Backend
	Health         *health.Checker
	License        license.FeatureRegistry
	LicenseManager *license.Manager
	Logger         *slog.Logger
	WebFS          fs.FS
	Version        string
}

type licenseStatusResponse struct {
	Tier     string          `json:"tier"`
	Edition  string          `json:"edition"`
	Active   bool            `json:"active"`
	Features []string        `json:"features"`
	Claims   *license.Claims `json:"claims"`
}

type bucketSummaryJSON struct {
	Name         string `json:"name"`
	CreationDate string `json:"creation_date"`
	ObjectCount  int    `json:"object_count"`
}

type objectItemJSON struct {
	Key          string `json:"key"`
	Size         int64  `json:"size"`
	LastModified string `json:"last_modified"`
	ETag         string `json:"etag"`
	ContentType  string `json:"content_type,omitempty"`
}

// NewConsoleHandler builds the HTTP mux for health probes, Control API, License API,
// Bucket/Object Console API, Enterprise 402 routes, and the embedded React SPA with fallback routing.
func NewConsoleHandler(deps ConsoleDeps) http.Handler {
	mux := http.NewServeMux()
	logger := deps.Logger
	if logger == nil {
		logger = slog.Default()
	}
	version := strings.TrimSpace(deps.Version)
	if version == "" {
		version = AppVersion
	}

	licRegistry := deps.License
	if licRegistry == nil && deps.LicenseManager != nil {
		licRegistry = deps.LicenseManager.Registry()
	}

	registerConsoleRoutes(mux, deps, logger, version, licRegistry)
	return mux
}

func registerConsoleRoutes(mux *http.ServeMux, deps ConsoleDeps, logger *slog.Logger, version string, licRegistry license.FeatureRegistry) {
	if deps.Health != nil {
		mux.HandleFunc("GET /kio/health/startup", deps.Health.StartupHandler)
		mux.HandleFunc("GET /kio/health/live", deps.Health.LiveHandler)
		mux.HandleFunc("GET /kio/health/ready", deps.Health.ReadyHandler)
	}

	mux.HandleFunc("GET /kio/api/v1/status", func(w http.ResponseWriter, _ *http.Request) {
		bucketsCount := 0
		objectsCount := 0
		if deps.Store != nil {
			if buckets, err := deps.Store.ListBuckets(); err == nil {
				bucketsCount = len(buckets)
				for _, b := range buckets {
					if list, err := deps.Store.ListObjectsV2(b.Name, storage.ListOptions{}); err == nil {
						objectsCount += len(list.Objects)
					}
				}
			}
		}
		edition := license.TierCommunity
		if licRegistry != nil {
			edition = licRegistry.Edition()
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"product":       "KIO",
			"vendor":        "AtlasCore Soft",
			"edition":       edition,
			"version":       version,
			"airgap":        deps.Config.Airgap,
			"storage_path":  deps.Config.DataDir,
			"api_addr":      deps.Config.APIAddr,
			"console_addr":  deps.Config.ConsoleAddr,
			"buckets_count": bucketsCount,
			"objects_count": objectsCount,
		})
	})

	// License status & offline activation endpoints.
	mux.HandleFunc("GET /api/v1/license", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, buildLicenseStatus(deps.LicenseManager, licRegistry))
	})

	mux.HandleFunc("POST /api/v1/license/activate", func(w http.ResponseWriter, r *http.Request) {
		if deps.LicenseManager == nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{
				"error":   "license_manager_unavailable",
				"message": "License manager is not configured.",
			})
			return
		}

		r.Body = http.MaxBytesReader(w, r.Body, maxLicenseBodyLen)
		body, err := io.ReadAll(r.Body)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{
				"error":   "invalid_request",
				"message": "Failed to read license payload.",
			})
			return
		}

		licBytes := extractLicenseBytes(body)
		if err := deps.LicenseManager.LoadBytes(licBytes); err != nil {
			logger.Warn("license.activation_failed", "error", err.Error())
			writeJSON(w, http.StatusBadRequest, map[string]string{
				"error":   "invalid_license",
				"message": err.Error(),
			})
			return
		}

		if strings.TrimSpace(deps.Config.LicenseFile) != "" {
			if err := atomicWriteFile(deps.Config.LicenseFile, licBytes, 0o600); err != nil {
				logger.Error("license.persist_failed", "error", err.Error())
				writeJSON(w, http.StatusInternalServerError, map[string]string{
					"error":   "license_persist_failed",
					"message": "License activated in memory but could not be persisted to disk.",
				})
				return
			}
		}

		status := buildLicenseStatus(deps.LicenseManager, licRegistry)
		logger.Info("license.activated", "tier", status.Tier, "feature_count", len(status.Features))
		writeJSON(w, http.StatusOK, status)
	})

	// Console Bucket & Object browser API (same-origin on :9001).
	mux.HandleFunc("GET /api/v1/buckets", func(w http.ResponseWriter, _ *http.Request) {
		if deps.Store == nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "storage_unavailable"})
			return
		}
		buckets, err := deps.Store.ListBuckets()
		if err != nil {
			logger.Error("console.bucket_list_failed", "error", err.Error())
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal_error", "message": "Failed to list buckets."})
			return
		}
		out := make([]bucketSummaryJSON, 0, len(buckets))
		for _, b := range buckets {
			count := 0
			if list, err := deps.Store.ListObjectsV2(b.Name, storage.ListOptions{}); err == nil {
				count = len(list.Objects)
			}
			out = append(out, bucketSummaryJSON{
				Name:         b.Name,
				CreationDate: b.CreationDate.UTC().Format(time.RFC3339),
				ObjectCount:  count,
			})
		}
		writeJSON(w, http.StatusOK, map[string]any{"buckets": out})
	})

	mux.HandleFunc("POST /api/v1/buckets", func(w http.ResponseWriter, r *http.Request) {
		if deps.Store == nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "storage_unavailable"})
			return
		}
		var req struct {
			Name string `json:"name"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_request", "message": "Invalid JSON body."})
			return
		}
		name := strings.TrimSpace(req.Name)
		if err := deps.Store.CreateBucket(name); err != nil {
			writeConsoleStoreError(w, logger, err, "console.bucket_create_failed")
			return
		}
		logger.Info("bucket.created", "bucket", name)
		writeJSON(w, http.StatusCreated, map[string]any{"name": name, "created": true})
	})

	mux.HandleFunc("DELETE /api/v1/buckets/{bucket}", func(w http.ResponseWriter, r *http.Request) {
		if deps.Store == nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "storage_unavailable"})
			return
		}
		bucket := r.PathValue("bucket")
		if err := deps.Store.DeleteBucket(bucket); err != nil {
			writeConsoleStoreError(w, logger, err, "console.bucket_delete_failed")
			return
		}
		logger.Info("bucket.deleted", "bucket", bucket)
		w.WriteHeader(http.StatusNoContent)
	})

	mux.HandleFunc("GET /api/v1/buckets/{bucket}/objects", func(w http.ResponseWriter, r *http.Request) {
		if deps.Store == nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "storage_unavailable"})
			return
		}
		bucket := r.PathValue("bucket")
		q := r.URL.Query()
		list, err := deps.Store.ListObjectsV2(bucket, storage.ListOptions{
			Prefix:    q.Get("prefix"),
			Delimiter: q.Get("delimiter"),
		})
		if err != nil {
			writeConsoleStoreError(w, logger, err, "console.object_list_failed")
			return
		}
		objects := make([]objectItemJSON, 0, len(list.Objects))
		for _, obj := range list.Objects {
			objects = append(objects, objectItemJSON{
				Key:          obj.Key,
				Size:         obj.Size,
				LastModified: obj.LastModified.UTC().Format(time.RFC3339),
				ETag:         obj.ETag,
				ContentType:  obj.ContentType,
			})
		}
		commonPrefixes := list.CommonPrefixes
		if commonPrefixes == nil {
			commonPrefixes = []string{}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"objects":         objects,
			"common_prefixes": commonPrefixes,
			"is_truncated":    list.IsTruncated,
		})
	})

	mux.HandleFunc("PUT /api/v1/buckets/{bucket}/objects/{key...}", func(w http.ResponseWriter, r *http.Request) {
		if deps.Store == nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "storage_unavailable"})
			return
		}
		bucket := r.PathValue("bucket")
		key := r.PathValue("key")
		if decoded, err := url.PathUnescape(key); err == nil {
			key = decoded
		}
		if hasTraversalSequence(r.RequestURI) || hasTraversalSequence(key) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_path", "message": "Invalid object key."})
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxUploadBodyLen)
		data, err := io.ReadAll(r.Body)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_request", "message": "Failed to read upload body."})
			return
		}
		contentType := strings.TrimSpace(r.Header.Get("Content-Type"))
		if contentType == "" {
			contentType = storage.DefaultContentType
		}
		meta, err := deps.Store.PutObject(bucket, key, data, storage.PutOptions{ContentType: contentType})
		if err != nil {
			writeConsoleStoreError(w, logger, err, "console.object_put_failed")
			return
		}
		logger.Info("object.put_completed", "bucket", bucket, "key", key, "size", meta.Size, "etag", meta.ETag)
		writeJSON(w, http.StatusOK, objectItemJSON{
			Key:          meta.Key,
			Size:         meta.Size,
			LastModified: meta.LastModified.UTC().Format(time.RFC3339),
			ETag:         meta.ETag,
			ContentType:  meta.ContentType,
		})
	})

	mux.HandleFunc("GET /api/v1/buckets/{bucket}/objects/{key...}", func(w http.ResponseWriter, r *http.Request) {
		if deps.Store == nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "storage_unavailable"})
			return
		}
		bucket := r.PathValue("bucket")
		key := r.PathValue("key")
		if decoded, err := url.PathUnescape(key); err == nil {
			key = decoded
		}
		if hasTraversalSequence(r.RequestURI) || hasTraversalSequence(key) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_path", "message": "Invalid object key."})
			return
		}
		data, meta, err := deps.Store.GetObject(bucket, key)
		if err != nil {
			writeConsoleStoreError(w, logger, err, "console.object_get_failed")
			return
		}
		ct := meta.ContentType
		if ct == "" {
			ct = storage.DefaultContentType
		}
		fileName := sanitizeFilename(path.Base(key))
		w.Header().Set("Content-Type", ct)
		w.Header().Set("ETag", formatETag(meta.ETag))
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, fileName))
		w.Header().Set("Content-Length", fmt.Sprintf("%d", len(data)))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data)
	})

	mux.HandleFunc("DELETE /api/v1/buckets/{bucket}/objects/{key...}", func(w http.ResponseWriter, r *http.Request) {
		if deps.Store == nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "storage_unavailable"})
			return
		}
		bucket := r.PathValue("bucket")
		key := r.PathValue("key")
		if decoded, err := url.PathUnescape(key); err == nil {
			key = decoded
		}
		if hasTraversalSequence(r.RequestURI) || hasTraversalSequence(key) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_path", "message": "Invalid object key."})
			return
		}
		if err := deps.Store.DeleteObject(bucket, key); err != nil {
			writeConsoleStoreError(w, logger, err, "console.object_delete_failed")
			return
		}
		logger.Info("object.deleted", "bucket", bucket, "key", key)
		w.WriteHeader(http.StatusNoContent)
	})

	// Gated Enterprise route seam: Community returns HTTP 402 Payment Required.
	mux.HandleFunc("/kio/api/v1/enterprise/{feature}", func(w http.ResponseWriter, r *http.Request) {
		feature := r.PathValue("feature")
		if licRegistry != nil {
			licRegistry.RequireFeature(feature, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				writeJSON(w, http.StatusOK, map[string]any{
					"feature": feature,
					"enabled": true,
				})
			})).ServeHTTP(w, r)
			return
		}
		license.WriteEnterpriseRequired(w, feature)
	})

	// Unknown /kio/ and /api/ paths return JSON 404 instead of SPA index.html.
	notFoundJSON := func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusNotFound, map[string]string{
			"error": "not_found",
		})
	}
	mux.HandleFunc("/kio/", notFoundJSON)
	mux.HandleFunc("/api/", notFoundJSON)

	if deps.WebFS != nil {
		sub, err := fs.Sub(deps.WebFS, "dist")
		if err != nil {
			sub = deps.WebFS
		}
		fileServer := http.FileServer(http.FS(sub))
		spa := spaHandler(sub, fileServer)
		basePath := config.NormalizeBasePath(deps.Config.ConsoleBasePath)
		if basePath == "/" {
			mux.Handle("/", spa)
		} else {
			stripped := http.StripPrefix(basePath, spa)
			mux.Handle(basePath, stripped)
			mux.Handle(basePath+"/", stripped)
		}
	}
}

func writeConsoleStoreError(w http.ResponseWriter, logger *slog.Logger, err error, event string) {
	switch {
	case errors.Is(err, storage.ErrInvalidPath):
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_path", "message": "Invalid bucket name or object key."})
	case errors.Is(err, storage.ErrBucketExists):
		writeJSON(w, http.StatusConflict, map[string]string{"error": "bucket_exists", "message": "Bucket already exists."})
	case errors.Is(err, storage.ErrBucketNotEmpty):
		writeJSON(w, http.StatusConflict, map[string]string{"error": "bucket_not_empty", "message": "Delete all objects before deleting the bucket."})
	case errors.Is(err, storage.ErrBucketNotFound):
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "bucket_not_found", "message": "Bucket not found."})
	case errors.Is(err, storage.ErrNotFound):
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "object_not_found", "message": "Object not found."})
	default:
		logger.Error(event, "error", err.Error())
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal_error", "message": "An internal storage error occurred."})
	}
}

func sanitizeFilename(name string) string {
	cleaned := strings.NewReplacer(`"`, "", "\r", "", "\n", "").Replace(name)
	if cleaned == "" || cleaned == "." || cleaned == "/" {
		return "download"
	}
	return cleaned
}

func buildLicenseStatus(mgr *license.Manager, reg license.FeatureRegistry) licenseStatusResponse {
	if mgr != nil {
		claims := mgr.Claims()
		tier := mgr.Tier()
		features := []string{}
		active := claims != nil
		if claims != nil && len(claims.Features) > 0 {
			features = append(features, claims.Features...)
		}
		return licenseStatusResponse{
			Tier:     tier,
			Edition:  tier,
			Active:   active,
			Features: features,
			Claims:   claims,
		}
	}
	tier := license.TierCommunity
	if reg != nil {
		tier = reg.Edition()
	}
	return licenseStatusResponse{
		Tier:     tier,
		Edition:  tier,
		Active:   false,
		Features: []string{},
		Claims:   nil,
	}
}

func extractLicenseBytes(body []byte) []byte {
	var wrapper struct {
		License string `json:"license"`
	}
	if err := json.Unmarshal(body, &wrapper); err == nil && strings.TrimSpace(wrapper.License) != "" {
		return []byte(wrapper.License)
	}
	return body
}

func atomicWriteFile(dest string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(dest)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	seq := licTmpSeq.Add(1)
	tmp := filepath.Join(dir, fmt.Sprintf(".%s.%d.%d.tmp", filepath.Base(dest), os.Getpid(), seq))
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, dest); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func spaHandler(staticFS fs.FS, fileServer http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		clean := path.Clean(strings.TrimPrefix(r.URL.Path, "/"))
		if clean == "." || clean == "" {
			fileServer.ServeHTTP(w, r)
			return
		}
		if info, err := fs.Stat(staticFS, clean); err == nil && !info.IsDir() {
			fileServer.ServeHTTP(w, r)
			return
		}
		indexBytes, err := fs.ReadFile(staticFS, "index.html")
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(indexBytes)
	})
}
