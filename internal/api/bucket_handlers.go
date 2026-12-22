package api

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/atlascoresoft/kio/internal/logging"
	"github.com/atlascoresoft/kio/internal/storage"
)

func (h *S3Handler) handleListBuckets(w http.ResponseWriter, r *http.Request) {
	buckets, err := h.store.ListBuckets()
	if err != nil {
		h.logger.Error("bucket.list_failed", "error", err.Error())
		WriteS3Error(w, "InternalError", "Failed to list buckets.", "/", http.StatusInternalServerError)
		return
	}

	res := listAllMyBucketsResultXML{
		Xmlns: s3XMLNS,
		Owner: s3OwnerXML{
			ID:          "kio-owner",
			DisplayName: "kio",
		},
		Buckets: make([]s3BucketXML, 0, len(buckets)),
	}
	for _, b := range buckets {
		res.Buckets = append(res.Buckets, s3BucketXML{
			Name:         b.Name,
			CreationDate: b.CreationDate.UTC().Format(s3TimeFormat),
		})
	}

	h.logger.Info("bucket.listed",
		"count", len(buckets),
		"authorization", logging.RedactedString(r.Header.Get("Authorization")),
	)
	writeS3XML(w, http.StatusOK, res)
}

func (h *S3Handler) handleCreateBucket(w http.ResponseWriter, r *http.Request, bucket string) {
	if err := h.store.CreateBucket(bucket); err != nil {
		if errors.Is(err, storage.ErrInvalidPath) {
			WriteS3Error(w, "InvalidBucketName", "The specified bucket is not valid.", "/"+bucket, http.StatusBadRequest)
			return
		}
		h.writeStoreError(w, r, err, "/"+bucket, "bucket.create_failed", bucket, "")
		return
	}

	h.logger.Info("bucket.created",
		"bucket", bucket,
		"authorization", logging.RedactedString(r.Header.Get("Authorization")),
	)
	w.Header().Set("Location", "/"+bucket)
	w.WriteHeader(http.StatusOK)
}

func (h *S3Handler) handleHeadBucket(w http.ResponseWriter, r *http.Request, bucket string) {
	if err := h.store.HeadBucket(bucket); err != nil {
		h.writeStoreError(w, r, err, "/"+bucket, "bucket.head_failed", bucket, "")
		return
	}

	h.logger.Info("bucket.head_completed",
		"bucket", bucket,
		"authorization", logging.RedactedString(r.Header.Get("Authorization")),
	)
	w.WriteHeader(http.StatusOK)
}

func (h *S3Handler) handleDeleteBucket(w http.ResponseWriter, r *http.Request, bucket string) {
	if err := h.store.DeleteBucket(bucket); err != nil {
		if errors.Is(err, storage.ErrInvalidPath) {
			WriteS3Error(w, "InvalidBucketName", "The specified bucket is not valid.", "/"+bucket, http.StatusBadRequest)
			return
		}
		h.writeStoreError(w, r, err, "/"+bucket, "bucket.delete_failed", bucket, "")
		return
	}

	h.logger.Info("bucket.deleted",
		"bucket", bucket,
		"authorization", logging.RedactedString(r.Header.Get("Authorization")),
	)
	w.WriteHeader(http.StatusNoContent)
}

func (h *S3Handler) handleListObjectsV2(w http.ResponseWriter, r *http.Request, bucket string) {
	q := r.URL.Query()
	maxKeys := 1000
	if raw := q.Get("max-keys"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 0 {
			WriteS3Error(w, "InvalidArgument", "Argument max-keys must be a non-negative integer.", "/"+bucket, http.StatusBadRequest)
			return
		}
		maxKeys = parsed
	}

	opts := storage.ListOptions{
		Prefix:            q.Get("prefix"),
		Delimiter:         q.Get("delimiter"),
		MaxKeys:           maxKeys,
		ContinuationToken: q.Get("continuation-token"),
		StartAfter:        q.Get("start-after"),
	}

	listRes, err := h.store.ListObjectsV2(bucket, opts)
	if err != nil {
		h.writeStoreError(w, r, err, "/"+bucket, "object.list_failed", bucket, "")
		return
	}

	contents := make([]s3ObjectXML, 0, len(listRes.Objects))
	for _, obj := range listRes.Objects {
		contents = append(contents, s3ObjectXML{
			Key:          obj.Key,
			LastModified: obj.LastModified.UTC().Format(s3TimeFormat),
			ETag:         formatETag(obj.ETag),
			Size:         obj.Size,
			StorageClass: "STANDARD",
		})
	}

	commonPrefixes := make([]s3CommonPrefix, 0, len(listRes.CommonPrefixes))
	for _, p := range listRes.CommonPrefixes {
		commonPrefixes = append(commonPrefixes, s3CommonPrefix{Prefix: p})
	}

	xmlRes := listBucketResultV2XML{
		Xmlns:                 s3XMLNS,
		Name:                  bucket,
		Prefix:                opts.Prefix,
		Delimiter:             opts.Delimiter,
		KeyCount:              len(contents) + len(commonPrefixes),
		MaxKeys:               maxKeys,
		IsTruncated:           listRes.IsTruncated,
		ContinuationToken:     opts.ContinuationToken,
		NextContinuationToken: listRes.NextContinuationToken,
		StartAfter:            opts.StartAfter,
		Contents:              contents,
		CommonPrefixes:        commonPrefixes,
	}

	h.logger.Info("object.listed",
		"bucket", bucket,
		"key_count", xmlRes.KeyCount,
		"authorization", logging.RedactedString(r.Header.Get("Authorization")),
	)
	writeS3XML(w, http.StatusOK, xmlRes)
}
