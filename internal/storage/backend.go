package storage

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
	"time"
)

const DefaultContentType = "application/octet-stream"

var (
	ErrNotFound       = errors.New("object not found")
	ErrInvalidPath    = errors.New("invalid bucket or object key")
	ErrBucketNotFound = errors.New("bucket not found")
	ErrBucketExists   = errors.New("bucket already exists")
	ErrBucketNotEmpty = errors.New("bucket is not empty")

	sidecarTmpSeq atomic.Uint64
)

// ObjectMeta holds metadata returned by object storage operations.
type ObjectMeta struct {
	Key          string
	Size         int64
	LastModified time.Time
	ETag         string
	SHA256       string
	ContentType  string
	UserMeta     map[string]string
}

// PutOptions carries HTTP-level metadata persisted alongside an object.
type PutOptions struct {
	ContentType string
	UserMeta    map[string]string
}

// BucketInfo holds bucket metadata for ListBuckets.
type BucketInfo struct {
	Name         string
	CreationDate time.Time
}

// ListOptions controls ListObjectsV2 filtering and pagination.
type ListOptions struct {
	Prefix            string
	Delimiter         string
	MaxKeys           int
	ContinuationToken string
	StartAfter        string
}

// ListResult represents the output of ListObjectsV2.
type ListResult struct {
	Objects               []ObjectMeta
	CommonPrefixes        []string
	IsTruncated           bool
	NextContinuationToken string
}

// Backend defines the pluggable storage interface backed by the Rust kio-engine
// staticlib (or future Enterprise storage drivers).
type Backend interface {
	EnsureInitialized() error
	CreateBucket(bucket string) error
	DeleteBucket(bucket string) error
	HeadBucket(bucket string) error
	BucketExists(bucket string) (bool, error)
	ListBuckets() ([]BucketInfo, error)
	PutObject(bucket, key string, data []byte, opts PutOptions) (ObjectMeta, error)
	GetObject(bucket, key string) ([]byte, ObjectMeta, error)
	HeadObject(bucket, key string) (ObjectMeta, error)
	DeleteObject(bucket, key string) error
	ListObjectsV2(bucket string, opts ListOptions) (ListResult, error)
}

// ValidateBucketName enforces strict S3-safe bucket naming rules matching kio-engine.
func ValidateBucketName(bucket string) error {
	if len(bucket) < 3 || len(bucket) > 63 {
		return ErrInvalidPath
	}
	if strings.Contains(bucket, "..") || strings.ContainsAny(bucket, "/\\:\x00") {
		return ErrInvalidPath
	}
	first, last := bucket[0], bucket[len(bucket)-1]
	if !isLowerAlnum(first) || !isLowerAlnum(last) {
		return ErrInvalidPath
	}
	for i := 0; i < len(bucket); i++ {
		b := bucket[i]
		if !isLowerAlnum(b) && b != '.' && b != '-' {
			return ErrInvalidPath
		}
	}
	return nil
}

// ValidateObjectKey rejects empty keys, null bytes, backslashes, absolute paths,
// drive prefixes, relative segments, and URL-encoded traversal sequences.
func ValidateObjectKey(key string) error {
	if key == "" {
		return ErrInvalidPath
	}
	if strings.ContainsRune(key, 0) || strings.ContainsRune(key, '\\') || strings.ContainsRune(key, ':') {
		return ErrInvalidPath
	}
	if strings.HasPrefix(key, "/") {
		return ErrInvalidPath
	}
	if strings.Contains(strings.ToLower(key), "%2e%2e") {
		return ErrInvalidPath
	}
	for _, seg := range strings.Split(key, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return ErrInvalidPath
		}
	}
	return nil
}

func isLowerAlnum(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= '0' && b <= '9')
}

func ensureInitialized(dataDir string) error {
	if err := os.MkdirAll(filepath.Join(dataDir, "buckets"), 0o750); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(dataDir, ".kio-meta"), 0o750); err != nil {
		return err
	}
	dbPath := filepath.Join(dataDir, "kio.db")
	f, err := os.OpenFile(dbPath, os.O_CREATE|os.O_RDWR, 0o640)
	if err != nil {
		return err
	}
	return f.Close()
}

func createBucketFS(dataDir, bucket string) error {
	if err := ValidateBucketName(bucket); err != nil {
		return err
	}
	bucketDir := filepath.Join(dataDir, "buckets", bucket)
	if info, err := os.Stat(bucketDir); err == nil && info.IsDir() {
		return ErrBucketExists
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return os.MkdirAll(bucketDir, 0o750)
}

func headBucketFS(dataDir, bucket string) error {
	exists, err := bucketExistsFS(dataDir, bucket)
	if err != nil {
		return err
	}
	if !exists {
		return ErrBucketNotFound
	}
	return nil
}

func deleteBucketFS(dataDir, bucket string) error {
	if err := ValidateBucketName(bucket); err != nil {
		return err
	}
	bucketDir := filepath.Join(dataDir, "buckets", bucket)
	info, err := os.Stat(bucketDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return ErrBucketNotFound
		}
		return err
	}
	if !info.IsDir() {
		return ErrBucketNotFound
	}

	var notEmptyErr = errors.New("bucket_not_empty")
	err = filepath.WalkDir(bucketDir, func(_ string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		name := d.Name()
		if strings.HasSuffix(name, ".meta.json") || strings.HasSuffix(name, ".tmp") {
			return nil
		}
		return notEmptyErr
	})
	if errors.Is(err, notEmptyErr) {
		return ErrBucketNotEmpty
	}
	if err != nil {
		return err
	}
	return os.RemoveAll(bucketDir)
}

func bucketExistsFS(dataDir, bucket string) (bool, error) {
	if err := ValidateBucketName(bucket); err != nil {
		return false, err
	}
	info, err := os.Stat(filepath.Join(dataDir, "buckets", bucket))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	return info.IsDir(), nil
}

func listBucketsFS(dataDir string) ([]BucketInfo, error) {
	root := filepath.Join(dataDir, "buckets")
	entries, err := os.ReadDir(root)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []BucketInfo{}, nil
		}
		return nil, err
	}
	buckets := make([]BucketInfo, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		buckets = append(buckets, BucketInfo{
			Name:         entry.Name(),
			CreationDate: info.ModTime().UTC(),
		})
	}
	sort.Slice(buckets, func(i, j int) bool {
		return buckets[i].Name < buckets[j].Name
	})
	return buckets, nil
}

func normalizeUserMeta(in map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		nk := strings.ToLower(strings.TrimSpace(k))
		if nk == "" {
			continue
		}
		out[nk] = v
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func sidecarPath(dataDir, bucket, key string) string {
	return filepath.Join(dataDir, "buckets", bucket, filepath.FromSlash(key)+".meta.json")
}

// writeHTTPMetaSidecar atomically merges content_type and user_meta into the
// Rust-created `<object>.meta.json` sidecar while preserving existing hash fields.
func writeHTTPMetaSidecar(dataDir, bucket, key string, opts PutOptions) (string, map[string]string, error) {
	contentType := strings.TrimSpace(opts.ContentType)
	if contentType == "" {
		contentType = DefaultContentType
	}
	userMeta := normalizeUserMeta(opts.UserMeta)

	// Skip sidecar rewrite when only defaults apply.
	if contentType == DefaultContentType && len(userMeta) == 0 {
		return contentType, nil, nil
	}

	metaPath := sidecarPath(dataDir, bucket, key)
	doc := make(map[string]any)
	if raw, err := os.ReadFile(metaPath); err == nil {
		_ = json.Unmarshal(raw, &doc)
	}
	doc["content_type"] = contentType
	if len(userMeta) > 0 {
		doc["user_meta"] = userMeta
	} else {
		delete(doc, "user_meta")
	}

	encoded, err := json.Marshal(doc)
	if err != nil {
		return "", nil, err
	}

	dir := filepath.Dir(metaPath)
	seq := sidecarTmpSeq.Add(1)
	tmpPath := filepath.Join(dir, fmt.Sprintf(".%s.go.%d.%d.tmp", filepath.Base(metaPath), os.Getpid(), seq))
	f, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o640)
	if err != nil {
		return "", nil, err
	}
	if _, err := f.Write(encoded); err != nil {
		_ = f.Close()
		_ = os.Remove(tmpPath)
		return "", nil, err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmpPath)
		return "", nil, err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return "", nil, err
	}
	if err := os.Rename(tmpPath, metaPath); err != nil {
		_ = os.Remove(tmpPath)
		return "", nil, err
	}
	return contentType, userMeta, nil
}

func readHTTPMetaSidecar(dataDir, bucket, key string) (string, map[string]string) {
	raw, err := os.ReadFile(sidecarPath(dataDir, bucket, key))
	if err != nil {
		return DefaultContentType, nil
	}
	var parsed struct {
		ContentType string            `json:"content_type"`
		UserMeta    map[string]string `json:"user_meta"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return DefaultContentType, nil
	}
	ct := strings.TrimSpace(parsed.ContentType)
	if ct == "" {
		ct = DefaultContentType
	}
	return ct, normalizeUserMeta(parsed.UserMeta)
}
