//go:build cgo

package storage

/*
#cgo CFLAGS: -I${SRCDIR}/../../engine
#cgo !windows LDFLAGS: -L${SRCDIR}/../../engine/target/release -lkio_engine -lpthread -ldl -lm
#cgo windows LDFLAGS: -L${SRCDIR}/../../engine/target/x86_64-pc-windows-gnu/release -L${SRCDIR}/../../engine/target/release -lkio_engine -lws2_32 -luserenv -lbcrypt -lntdll

#include <stdlib.h>
#include "kio_engine.h"
*/
import "C"

import (
	"encoding/json"
	"fmt"
	"time"
	"unsafe"
)

// CGoEngine wraps the Rust kio-engine staticlib via CGo and implements Backend.
type CGoEngine struct {
	dataDir string
}

// New constructs the default storage Backend backed by the Rust kio-engine staticlib.
func New(dataDir string) (Backend, error) {
	return NewCGoEngine(dataDir)
}

// NewCGoEngine constructs a CGoEngine backed by the Rust kio-engine staticlib.
func NewCGoEngine(dataDir string) (Backend, error) {
	return &CGoEngine{dataDir: dataDir}, nil
}

func (e *CGoEngine) EnsureInitialized() error {
	return ensureInitialized(e.dataDir)
}

func (e *CGoEngine) CreateBucket(bucket string) error {
	return createBucketFS(e.dataDir, bucket)
}

func (e *CGoEngine) DeleteBucket(bucket string) error {
	return deleteBucketFS(e.dataDir, bucket)
}

func (e *CGoEngine) HeadBucket(bucket string) error {
	return headBucketFS(e.dataDir, bucket)
}

func (e *CGoEngine) BucketExists(bucket string) (bool, error) {
	return bucketExistsFS(e.dataDir, bucket)
}

func (e *CGoEngine) ListBuckets() ([]BucketInfo, error) {
	return listBucketsFS(e.dataDir)
}

type rustObjectMetaJSON struct {
	Key          string    `json:"key"`
	Size         uint64    `json:"size"`
	ETag         string    `json:"etag"`
	SHA256       string    `json:"sha256"`
	LastModified time.Time `json:"last_modified"`
	ModifiedUnix int64     `json:"modified_unix"`
}

type rustListResultJSON struct {
	Objects               []rustObjectMetaJSON `json:"objects"`
	CommonPrefixes        []string             `json:"common_prefixes"`
	IsTruncated           bool                 `json:"is_truncated"`
	NextContinuationToken string               `json:"next_continuation_token"`
}

func (e *CGoEngine) ListObjectsV2(bucket string, opts ListOptions) (ListResult, error) {
	if err := ValidateBucketName(bucket); err != nil {
		return ListResult{}, err
	}
	exists, err := e.BucketExists(bucket)
	if err != nil {
		return ListResult{}, err
	}
	if !exists {
		return ListResult{}, ErrBucketNotFound
	}

	cDir := C.CString(e.dataDir)
	cBucket := C.CString(bucket)
	defer C.free(unsafe.Pointer(cDir))
	defer C.free(unsafe.Pointer(cBucket))

	var cPrefix, cDelimiter, cToken, cStartAfter *C.char
	if opts.Prefix != "" {
		cPrefix = C.CString(opts.Prefix)
		defer C.free(unsafe.Pointer(cPrefix))
	}
	if opts.Delimiter != "" {
		cDelimiter = C.CString(opts.Delimiter)
		defer C.free(unsafe.Pointer(cDelimiter))
	}
	if opts.ContinuationToken != "" {
		cToken = C.CString(opts.ContinuationToken)
		defer C.free(unsafe.Pointer(cToken))
	}
	if opts.StartAfter != "" {
		cStartAfter = C.CString(opts.StartAfter)
		defer C.free(unsafe.Pointer(cStartAfter))
	}

	var maxKeys C.uint32_t
	if opts.MaxKeys > 0 {
		maxKeys = C.uint32_t(opts.MaxKeys)
	}

	var cBuf C.KioBuffer
	rc := C.kio_list_objects(cDir, cBucket, cPrefix, cDelimiter, maxKeys, cToken, cStartAfter, &cBuf)
	defer C.kio_free_buffer(cBuf)
	if err := mapStatus(rc); err != nil {
		return ListResult{}, err
	}

	if cBuf.data == nil || cBuf.len == 0 {
		return ListResult{}, nil
	}

	raw := C.GoBytes(unsafe.Pointer(cBuf.data), C.int(cBuf.len))
	var parsed rustListResultJSON
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return ListResult{}, fmt.Errorf("kio-engine: invalid list JSON: %w", err)
	}

	res := ListResult{
		Objects:               make([]ObjectMeta, 0, len(parsed.Objects)),
		CommonPrefixes:        parsed.CommonPrefixes,
		IsTruncated:           parsed.IsTruncated,
		NextContinuationToken: parsed.NextContinuationToken,
	}
	for _, o := range parsed.Objects {
		lastMod := o.LastModified.UTC()
		if lastMod.IsZero() && o.ModifiedUnix != 0 {
			lastMod = time.Unix(o.ModifiedUnix, 0).UTC()
		}
		res.Objects = append(res.Objects, ObjectMeta{
			Key:          o.Key,
			Size:         int64(o.Size),
			LastModified: lastMod,
			ETag:         o.ETag,
			SHA256:       o.SHA256,
		})
	}
	return res, nil
}

func (e *CGoEngine) PutObject(bucket, key string, data []byte, opts PutOptions) (ObjectMeta, error) {
	if err := ValidateBucketName(bucket); err != nil {
		return ObjectMeta{}, err
	}
	if err := ValidateObjectKey(key); err != nil {
		return ObjectMeta{}, err
	}
	exists, err := e.BucketExists(bucket)
	if err != nil {
		return ObjectMeta{}, err
	}
	if !exists {
		return ObjectMeta{}, ErrBucketNotFound
	}

	cDir := C.CString(e.dataDir)
	cBucket := C.CString(bucket)
	cKey := C.CString(key)
	defer C.free(unsafe.Pointer(cDir))
	defer C.free(unsafe.Pointer(cBucket))
	defer C.free(unsafe.Pointer(cKey))

	var dataPtr *C.uint8_t
	if len(data) > 0 {
		dataPtr = (*C.uint8_t)(unsafe.Pointer(&data[0]))
	}

	var cMeta C.KioObjectMeta
	rc := C.kio_put_object(cDir, cBucket, cKey, dataPtr, C.size_t(len(data)), &cMeta)
	if err := mapStatus(rc); err != nil {
		return ObjectMeta{}, err
	}

	meta := metaFromC(key, cMeta)
	ct, userMeta, err := writeHTTPMetaSidecar(e.dataDir, bucket, key, opts)
	if err != nil {
		return ObjectMeta{}, err
	}
	meta.ContentType = ct
	meta.UserMeta = userMeta
	return meta, nil
}

func (e *CGoEngine) GetObject(bucket, key string) ([]byte, ObjectMeta, error) {
	if err := ValidateBucketName(bucket); err != nil {
		return nil, ObjectMeta{}, err
	}
	if err := ValidateObjectKey(key); err != nil {
		return nil, ObjectMeta{}, err
	}
	exists, err := e.BucketExists(bucket)
	if err != nil {
		return nil, ObjectMeta{}, err
	}
	if !exists {
		return nil, ObjectMeta{}, ErrBucketNotFound
	}

	cDir := C.CString(e.dataDir)
	cBucket := C.CString(bucket)
	cKey := C.CString(key)
	defer C.free(unsafe.Pointer(cDir))
	defer C.free(unsafe.Pointer(cBucket))
	defer C.free(unsafe.Pointer(cKey))

	var cBuf C.KioBuffer
	var cMeta C.KioObjectMeta
	rc := C.kio_get_object(cDir, cBucket, cKey, &cBuf, &cMeta)
	defer C.kio_free_buffer(cBuf)
	if err := mapStatus(rc); err != nil {
		return nil, ObjectMeta{}, err
	}

	var data []byte
	if cBuf.data != nil && cBuf.len > 0 {
		data = C.GoBytes(unsafe.Pointer(cBuf.data), C.int(cBuf.len))
	} else {
		data = []byte{}
	}

	meta := metaFromC(key, cMeta)
	ct, userMeta := readHTTPMetaSidecar(e.dataDir, bucket, key)
	meta.ContentType = ct
	meta.UserMeta = userMeta
	return data, meta, nil
}

func (e *CGoEngine) HeadObject(bucket, key string) (ObjectMeta, error) {
	if err := ValidateBucketName(bucket); err != nil {
		return ObjectMeta{}, err
	}
	if err := ValidateObjectKey(key); err != nil {
		return ObjectMeta{}, err
	}
	exists, err := e.BucketExists(bucket)
	if err != nil {
		return ObjectMeta{}, err
	}
	if !exists {
		return ObjectMeta{}, ErrBucketNotFound
	}

	cDir := C.CString(e.dataDir)
	cBucket := C.CString(bucket)
	cKey := C.CString(key)
	defer C.free(unsafe.Pointer(cDir))
	defer C.free(unsafe.Pointer(cBucket))
	defer C.free(unsafe.Pointer(cKey))

	var cMeta C.KioObjectMeta
	rc := C.kio_head_object(cDir, cBucket, cKey, &cMeta)
	if err := mapStatus(rc); err != nil {
		return ObjectMeta{}, err
	}

	meta := metaFromC(key, cMeta)
	ct, userMeta := readHTTPMetaSidecar(e.dataDir, bucket, key)
	meta.ContentType = ct
	meta.UserMeta = userMeta
	return meta, nil
}

func (e *CGoEngine) DeleteObject(bucket, key string) error {
	if err := ValidateBucketName(bucket); err != nil {
		return err
	}
	if err := ValidateObjectKey(key); err != nil {
		return err
	}
	exists, err := e.BucketExists(bucket)
	if err != nil {
		return err
	}
	if !exists {
		return ErrBucketNotFound
	}

	cDir := C.CString(e.dataDir)
	cBucket := C.CString(bucket)
	cKey := C.CString(key)
	defer C.free(unsafe.Pointer(cDir))
	defer C.free(unsafe.Pointer(cBucket))
	defer C.free(unsafe.Pointer(cKey))

	rc := C.kio_delete_object(cDir, cBucket, cKey)
	return mapStatus(rc)
}

func metaFromC(key string, m C.KioObjectMeta) ObjectMeta {
	return ObjectMeta{
		Key:          key,
		Size:         int64(m.size),
		LastModified: time.Unix(int64(m.modified_unix), 0).UTC(),
		ETag:         C.GoString(&m.etag[0]),
		SHA256:       C.GoString(&m.sha256[0]),
	}
}

func mapStatus(rc C.int32_t) error {
	switch int(rc) {
	case C.KIO_OK:
		return nil
	case C.KIO_ERR_NOT_FOUND:
		return ErrNotFound
	case C.KIO_ERR_INVALID_PATH:
		return ErrInvalidPath
	case C.KIO_ERR_PANIC:
		return fmt.Errorf("kio-engine: internal panic contained at FFI boundary")
	default:
		return fmt.Errorf("kio-engine: storage I/O error (code %d)", int(rc))
	}
}
