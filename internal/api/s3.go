package api

import (
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"github.com/atlascoresoft/kio/internal/logging"
	"github.com/atlascoresoft/kio/internal/storage"
)

const s3TimeFormat = "2006-01-02T15:04:05.000Z"

// S3Handler serves path-style S3 REST API endpoints on :9000.
type S3Handler struct {
	store  storage.Backend
	logger *slog.Logger
}

// NewS3Handler constructs a new path-style S3 HTTP handler backed by storage.Backend.
func NewS3Handler(store storage.Backend, logger *slog.Logger) *S3Handler {
	if logger == nil {
		logger = slog.Default()
	}
	return &S3Handler{
		store:  store,
		logger: logger,
	}
}

func (h *S3Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	rawPath := r.URL.EscapedPath()
	if rawPath == "" {
		rawPath = r.URL.Path
	}

	if hasTraversalSequence(r.RequestURI) || hasTraversalSequence(rawPath) || hasTraversalSequence(r.URL.Path) {
		h.logger.Warn("s3.path_rejected",
			"method", r.Method,
			"authorization", logging.RedactedString(r.Header.Get("Authorization")),
		)
		WriteS3Error(w, "InvalidURI", "The requested URI contains forbidden path segments.", r.URL.Path, http.StatusBadRequest)
		return
	}

	trimmed := strings.TrimPrefix(r.URL.Path, "/")
	if trimmed == "" {
		if r.Method == http.MethodGet {
			h.handleListBuckets(w, r)
			return
		}
		WriteS3Error(w, "MethodNotAllowed", "The specified method is not allowed against this resource.", "/", http.StatusMethodNotAllowed)
		return
	}

	bucket, key, hasSlash := strings.Cut(trimmed, "/")
	if !hasSlash || key == "" {
		switch r.Method {
		case http.MethodPut:
			h.handleCreateBucket(w, r, bucket)
		case http.MethodHead:
			h.handleHeadBucket(w, r, bucket)
		case http.MethodDelete:
			h.handleDeleteBucket(w, r, bucket)
		case http.MethodGet:
			h.handleListObjectsV2(w, r, bucket)
		default:
			WriteS3Error(w, "MethodNotAllowed", "The specified method is not allowed against this resource.", r.URL.Path, http.StatusMethodNotAllowed)
		}
		return
	}

	if decodedKey, err := url.PathUnescape(key); err == nil {
		if hasTraversalSequence(decodedKey) {
			WriteS3Error(w, "InvalidURI", "The requested key contains forbidden path segments.", r.URL.Path, http.StatusBadRequest)
			return
		}
	}

	switch r.Method {
	case http.MethodPut:
		h.handlePutObject(w, r, bucket, key)
	case http.MethodGet:
		h.handleGetObject(w, r, bucket, key)
	case http.MethodHead:
		h.handleHeadObject(w, r, bucket, key)
	case http.MethodDelete:
		h.handleDeleteObject(w, r, bucket, key)
	default:
		WriteS3Error(w, "MethodNotAllowed", "The specified method is not allowed against this resource.", r.URL.Path, http.StatusMethodNotAllowed)
	}
}

func (h *S3Handler) writeStoreError(w http.ResponseWriter, r *http.Request, err error, resource, event, bucket, key string) {
	var code, msg string
	var status int
	switch {
	case errors.Is(err, storage.ErrInvalidPath):
		code, msg, status = "InvalidArgument", "The specified bucket or key is invalid.", http.StatusBadRequest
	case errors.Is(err, storage.ErrBucketNotFound):
		code, msg, status = "NoSuchBucket", "The specified bucket does not exist.", http.StatusNotFound
	case errors.Is(err, storage.ErrNotFound):
		code, msg, status = "NoSuchKey", "The specified key does not exist.", http.StatusNotFound
	case errors.Is(err, storage.ErrBucketExists):
		code, msg, status = "BucketAlreadyOwnedByYou", "The requested bucket already exists.", http.StatusConflict
	case errors.Is(err, storage.ErrBucketNotEmpty):
		code, msg, status = "BucketNotEmpty", "The bucket you tried to delete is not empty.", http.StatusConflict
	default:
		h.logger.Error(event, "bucket", bucket, "key", key, "error", err.Error())
		code, msg, status = "InternalError", "An internal storage error occurred.", http.StatusInternalServerError
	}

	if r.Method == http.MethodHead {
		w.WriteHeader(status)
		return
	}
	WriteS3Error(w, code, msg, resource, status)
}

func hasTraversalSequence(raw string) bool {
	if raw == "" {
		return false
	}
	lower := strings.ToLower(raw)
	if strings.Contains(lower, "%2e%2e") ||
		strings.Contains(lower, "%5c") ||
		strings.Contains(lower, "%00") ||
		strings.ContainsRune(raw, '\\') ||
		strings.ContainsRune(raw, 0) {
		return true
	}
	pathOnly := strings.SplitN(raw, "?", 2)[0]
	for _, seg := range strings.Split(pathOnly, "/") {
		if seg == ".." {
			return true
		}
	}
	return false
}
