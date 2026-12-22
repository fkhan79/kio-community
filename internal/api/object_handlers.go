package api

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/atlascoresoft/kio/internal/logging"
	"github.com/atlascoresoft/kio/internal/storage"
)

const amzMetaPrefix = "X-Amz-Meta-"

func (h *S3Handler) handlePutObject(w http.ResponseWriter, r *http.Request, bucket, key string) {
	data, err := io.ReadAll(r.Body)
	if err != nil {
		WriteS3Error(w, "InternalError", "Failed to read request body.", "/"+bucket+"/"+key, http.StatusInternalServerError)
		return
	}

	contentType := strings.TrimSpace(r.Header.Get("Content-Type"))
	if contentType == "" {
		contentType = storage.DefaultContentType
	}
	userMeta := extractUserMeta(r.Header)

	meta, err := h.store.PutObject(bucket, key, data, storage.PutOptions{
		ContentType: contentType,
		UserMeta:    userMeta,
	})
	if err != nil {
		h.writeStoreError(w, r, err, "/"+bucket+"/"+key, "object.put_failed", bucket, key)
		return
	}

	w.Header().Set("ETag", formatETag(meta.ETag))
	if meta.SHA256 != "" {
		w.Header().Set("x-amz-checksum-sha256", meta.SHA256)
	}
	w.WriteHeader(http.StatusOK)

	h.logger.Info("object.put_completed",
		"bucket", bucket,
		"key", key,
		"size", meta.Size,
		"etag", meta.ETag,
		"authorization", logging.RedactedString(r.Header.Get("Authorization")),
	)
}

func (h *S3Handler) handleGetObject(w http.ResponseWriter, r *http.Request, bucket, key string) {
	data, meta, err := h.store.GetObject(bucket, key)
	if err != nil {
		h.writeStoreError(w, r, err, "/"+bucket+"/"+key, "object.get_failed", bucket, key)
		return
	}

	setObjectHeaders(w, meta)
	totalLen := int64(len(data))

	if rangeHeader := strings.TrimSpace(r.Header.Get("Range")); rangeHeader != "" {
		start, end, ok := parseSingleByteRange(rangeHeader, totalLen)
		if !ok {
			w.Header().Set("Content-Range", fmt.Sprintf("bytes */%d", totalLen))
			WriteS3Error(w, "InvalidRange", "The requested range is not satisfiable.", "/"+bucket+"/"+key, http.StatusRequestedRangeNotSatisfiable)
			return
		}
		slice := data[start : end+1]
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, totalLen))
		w.Header().Set("Content-Length", strconv.FormatInt(int64(len(slice)), 10))
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write(slice)

		h.logger.Info("object.get_completed",
			"bucket", bucket,
			"key", key,
			"size", len(slice),
			"range", rangeHeader,
			"authorization", logging.RedactedString(r.Header.Get("Authorization")),
		)
		return
	}

	w.Header().Set("Content-Length", strconv.FormatInt(totalLen, 10))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)

	h.logger.Info("object.get_completed",
		"bucket", bucket,
		"key", key,
		"size", meta.Size,
		"authorization", logging.RedactedString(r.Header.Get("Authorization")),
	)
}

func (h *S3Handler) handleHeadObject(w http.ResponseWriter, r *http.Request, bucket, key string) {
	meta, err := h.store.HeadObject(bucket, key)
	if err != nil {
		h.writeStoreError(w, r, err, "/"+bucket+"/"+key, "object.head_failed", bucket, key)
		return
	}

	setObjectHeaders(w, meta)
	w.Header().Set("Content-Length", strconv.FormatInt(meta.Size, 10))
	w.WriteHeader(http.StatusOK)

	h.logger.Info("object.head_completed",
		"bucket", bucket,
		"key", key,
		"size", meta.Size,
		"authorization", logging.RedactedString(r.Header.Get("Authorization")),
	)
}

func (h *S3Handler) handleDeleteObject(w http.ResponseWriter, r *http.Request, bucket, key string) {
	if err := h.store.DeleteObject(bucket, key); err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		h.writeStoreError(w, r, err, "/"+bucket+"/"+key, "object.delete_failed", bucket, key)
		return
	}

	h.logger.Info("object.deleted",
		"bucket", bucket,
		"key", key,
		"authorization", logging.RedactedString(r.Header.Get("Authorization")),
	)
	w.WriteHeader(http.StatusNoContent)
}

func extractUserMeta(headers http.Header) map[string]string {
	var meta map[string]string
	for name, values := range headers {
		if !strings.HasPrefix(name, amzMetaPrefix) || len(values) == 0 {
			continue
		}
		metaKey := strings.ToLower(strings.TrimPrefix(name, amzMetaPrefix))
		if metaKey == "" {
			continue
		}
		if meta == nil {
			meta = make(map[string]string)
		}
		meta[metaKey] = strings.Join(values, ",")
	}
	return meta
}

func setObjectHeaders(w http.ResponseWriter, meta storage.ObjectMeta) {
	contentType := meta.ContentType
	if contentType == "" {
		contentType = storage.DefaultContentType
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Accept-Ranges", "bytes")
	w.Header().Set("ETag", formatETag(meta.ETag))
	w.Header().Set("Last-Modified", meta.LastModified.UTC().Format(time.RFC1123))
	if meta.SHA256 != "" {
		w.Header().Set("x-amz-checksum-sha256", meta.SHA256)
	}
	for k, v := range meta.UserMeta {
		w.Header().Set("x-amz-meta-"+strings.ToLower(k), v)
	}
}

func formatETag(etag string) string {
	trimmed := strings.Trim(etag, `"`)
	return fmt.Sprintf(`"%s"`, trimmed)
}

// parseSingleByteRange parses RFC 9110 single byte-range specs:
//   - "bytes=start-end"
//   - "bytes=start-"
//   - "bytes=-suffix"
func parseSingleByteRange(header string, totalLen int64) (int64, int64, bool) {
	if totalLen <= 0 {
		return 0, 0, false
	}
	if !strings.HasPrefix(header, "bytes=") {
		return 0, 0, false
	}
	spec := strings.TrimSpace(strings.TrimPrefix(header, "bytes="))
	if spec == "" || strings.Contains(spec, ",") {
		return 0, 0, false
	}
	startStr, endStr, ok := strings.Cut(spec, "-")
	if !ok {
		return 0, 0, false
	}
	startStr = strings.TrimSpace(startStr)
	endStr = strings.TrimSpace(endStr)

	if startStr == "" {
		// Suffix range: bytes=-N
		if endStr == "" {
			return 0, 0, false
		}
		suffix, err := strconv.ParseInt(endStr, 10, 64)
		if err != nil || suffix <= 0 {
			return 0, 0, false
		}
		if suffix >= totalLen {
			return 0, totalLen - 1, true
		}
		return totalLen - suffix, totalLen - 1, true
	}

	start, err := strconv.ParseInt(startStr, 10, 64)
	if err != nil || start < 0 || start >= totalLen {
		return 0, 0, false
	}

	if endStr == "" {
		// Open-ended range: bytes=N-
		return start, totalLen - 1, true
	}

	end, err := strconv.ParseInt(endStr, 10, 64)
	if err != nil || end < start {
		return 0, 0, false
	}
	if end >= totalLen {
		end = totalLen - 1
	}
	return start, end, true
}
