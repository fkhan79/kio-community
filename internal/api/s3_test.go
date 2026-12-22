package api

import (
	"bytes"
	"encoding/xml"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/atlascoresoft/kio/internal/logging"
	"github.com/atlascoresoft/kio/internal/storage"
)

func newTestS3Server(t *testing.T) (*httptest.Server, *bytes.Buffer) {
	t.Helper()
	dir := t.TempDir()
	store, err := storage.New(dir)
	if err != nil {
		t.Fatalf("storage.New: %v", err)
	}
	if err := store.EnsureInitialized(); err != nil {
		t.Fatalf("EnsureInitialized: %v", err)
	}
	var logBuf bytes.Buffer
	logger := logging.NewWithWriter(&logBuf, "info", "json")
	srv := httptest.NewServer(NewS3Handler(store, logger))
	t.Cleanup(srv.Close)
	return srv, &logBuf
}

func doReq(t *testing.T, method, url string, body io.Reader, headers map[string]string) (*http.Response, []byte) {
	t.Helper()
	req, err := http.NewRequest(method, url, body)
	if err != nil {
		t.Fatalf("NewRequest(%s %s): %v", method, url, err)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("Do(%s %s): %v", method, url, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("ReadAll(%s %s): %v", method, url, err)
	}
	return resp, data
}

func TestS3BucketLifecycle(t *testing.T) {
	srv, _ := newTestS3Server(t)

	// 1. CreateBucket -> 200 OK
	resp, _ := doReq(t, http.MethodPut, srv.URL+"/my-bucket", nil, map[string]string{
		"Authorization": "AWS4-HMAC-SHA256 SecretVal",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("CreateBucket status = %d, want 200", resp.StatusCode)
	}

	// 2. Duplicate CreateBucket -> 409 Conflict (BucketAlreadyOwnedByYou)
	resp, body := doReq(t, http.MethodPut, srv.URL+"/my-bucket", nil, nil)
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("duplicate CreateBucket status = %d, want 409", resp.StatusCode)
	}
	var errXML s3ErrorXML
	if err := xml.Unmarshal(body, &errXML); err != nil {
		t.Fatalf("duplicate error invalid XML: %v", err)
	}
	if errXML.Code != "BucketAlreadyOwnedByYou" {
		t.Fatalf("duplicate error code = %q, want BucketAlreadyOwnedByYou", errXML.Code)
	}

	// 3. ListBuckets -> 200 OK with xmlns
	resp, body = doReq(t, http.MethodGet, srv.URL+"/", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("ListBuckets status = %d, want 200", resp.StatusCode)
	}
	if !strings.Contains(string(body), s3XMLNS) {
		t.Fatalf("ListBuckets missing xmlns: %s", body)
	}
	var lb listAllMyBucketsResultXML
	if err := xml.Unmarshal(body, &lb); err != nil {
		t.Fatalf("ListBuckets invalid XML: %v", err)
	}
	if len(lb.Buckets) != 1 || lb.Buckets[0].Name != "my-bucket" {
		t.Fatalf("unexpected buckets: %+v", lb.Buckets)
	}

	// 4. HeadBucket -> 200 OK
	resp, _ = doReq(t, http.MethodHead, srv.URL+"/my-bucket", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("HeadBucket status = %d, want 200", resp.StatusCode)
	}

	// 5. Delete non-empty bucket -> 409 BucketNotEmpty
	resp, _ = doReq(t, http.MethodPut, srv.URL+"/my-bucket/temp.txt", bytes.NewReader([]byte("x")), nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PutObject status = %d, want 200", resp.StatusCode)
	}
	resp, body = doReq(t, http.MethodDelete, srv.URL+"/my-bucket", nil, nil)
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("DeleteBucket(non-empty) status = %d, want 409", resp.StatusCode)
	}
	errXML = s3ErrorXML{}
	if err := xml.Unmarshal(body, &errXML); err != nil || errXML.Code != "BucketNotEmpty" {
		t.Fatalf("expected BucketNotEmpty XML, got err=%v body=%s", err, body)
	}

	// 6. Delete object then DeleteBucket -> 204 No Content
	resp, _ = doReq(t, http.MethodDelete, srv.URL+"/my-bucket/temp.txt", nil, nil)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("DeleteObject status = %d, want 204", resp.StatusCode)
	}
	resp, _ = doReq(t, http.MethodDelete, srv.URL+"/my-bucket", nil, nil)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("DeleteBucket(empty) status = %d, want 204", resp.StatusCode)
	}

	// 7. HeadBucket after delete -> 404 Not Found
	resp, _ = doReq(t, http.MethodHead, srv.URL+"/my-bucket", nil, nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("HeadBucket after delete status = %d, want 404", resp.StatusCode)
	}
}

func TestS3ObjectLifecycleAndRange(t *testing.T) {
	srv, logBuf := newTestS3Server(t)

	resp, _ := doReq(t, http.MethodPut, srv.URL+"/obj-bucket", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("CreateBucket status = %d, want 200", resp.StatusCode)
	}

	payload := []byte("0123456789abcdefghijklmnopqrstuvwxyz")
	// PutObject with Content-Type and x-amz-meta-*
	resp, _ = doReq(t, http.MethodPut, srv.URL+"/obj-bucket/docs/data.txt", bytes.NewReader(payload), map[string]string{
		"Content-Type":      "text/plain; charset=utf-8",
		"X-Amz-Meta-Author": "AtlasCore",
		"X-Amz-Meta-Tier":   "gold",
		"Authorization":     "AWS4-HMAC-SHA256 ShouldBeRedacted",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PutObject status = %d, want 200", resp.StatusCode)
	}
	etag := resp.Header.Get("ETag")
	if etag == "" || resp.Header.Get("x-amz-checksum-sha256") == "" {
		t.Fatalf("PutObject missing ETag or SHA-256 header: %+v", resp.Header)
	}

	// HeadObject
	resp, body := doReq(t, http.MethodHead, srv.URL+"/obj-bucket/docs/data.txt", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("HeadObject status = %d, want 200", resp.StatusCode)
	}
	if len(body) != 0 {
		t.Fatalf("HeadObject must return empty body, got %d bytes", len(body))
	}
	if resp.Header.Get("ETag") != etag ||
		resp.Header.Get("Content-Type") != "text/plain; charset=utf-8" ||
		resp.Header.Get("Last-Modified") == "" ||
		resp.Header.Get("Accept-Ranges") != "bytes" ||
		resp.Header.Get("x-amz-meta-author") != "AtlasCore" ||
		resp.Header.Get("x-amz-meta-tier") != "gold" {
		t.Fatalf("HeadObject unexpected headers: %+v", resp.Header)
	}

	// GetObject (full)
	resp, body = doReq(t, http.MethodGet, srv.URL+"/obj-bucket/docs/data.txt", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GetObject status = %d, want 200", resp.StatusCode)
	}
	if !bytes.Equal(body, payload) {
		t.Fatalf("GetObject body = %q, want %q", body, payload)
	}
	if resp.Header.Get("ETag") != etag ||
		resp.Header.Get("Content-Type") != "text/plain; charset=utf-8" ||
		resp.Header.Get("x-amz-meta-author") != "AtlasCore" {
		t.Fatalf("GetObject unexpected headers: %+v", resp.Header)
	}

	// GetObject Range: bytes=0-9 -> 206 Partial Content
	resp, body = doReq(t, http.MethodGet, srv.URL+"/obj-bucket/docs/data.txt", nil, map[string]string{
		"Range": "bytes=0-9",
	})
	if resp.StatusCode != http.StatusPartialContent {
		t.Fatalf("Range status = %d, want 206", resp.StatusCode)
	}
	if string(body) != "0123456789" {
		t.Fatalf("Range body = %q, want %q", body, "0123456789")
	}
	if cr := resp.Header.Get("Content-Range"); cr != "bytes 0-9/36" {
		t.Fatalf("Content-Range = %q, want %q", cr, "bytes 0-9/36")
	}

	// GetObject suffix Range: bytes=-6 -> 206 Partial Content
	resp, body = doReq(t, http.MethodGet, srv.URL+"/obj-bucket/docs/data.txt", nil, map[string]string{
		"Range": "bytes=-6",
	})
	if resp.StatusCode != http.StatusPartialContent || string(body) != "uvwxyz" {
		t.Fatalf("suffix Range got status=%d body=%q", resp.StatusCode, body)
	}

	// GetObject out-of-bounds Range -> 416 InvalidRange XML
	resp, body = doReq(t, http.MethodGet, srv.URL+"/obj-bucket/docs/data.txt", nil, map[string]string{
		"Range": "bytes=9999-10000",
	})
	if resp.StatusCode != http.StatusRequestedRangeNotSatisfiable {
		t.Fatalf("invalid Range status = %d, want 416", resp.StatusCode)
	}
	var errXML s3ErrorXML
	if err := xml.Unmarshal(body, &errXML); err != nil || errXML.Code != "InvalidRange" {
		t.Fatalf("expected InvalidRange XML, got err=%v body=%s", err, body)
	}

	// DeleteObject -> 204 No Content
	resp, _ = doReq(t, http.MethodDelete, srv.URL+"/obj-bucket/docs/data.txt", nil, nil)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("DeleteObject status = %d, want 204", resp.StatusCode)
	}

	// Authorization header must be redacted in structured logs.
	logs := logBuf.String()
	if strings.Contains(logs, "ShouldBeRedacted") {
		t.Fatalf("authorization header leaked in logs: %s", logs)
	}
	if !strings.Contains(logs, "object.put_completed") {
		t.Fatalf("expected object.put_completed event in logs: %s", logs)
	}
}

func TestS3ListObjectsV2PrefixAndDelimiter(t *testing.T) {
	srv, _ := newTestS3Server(t)

	resp, _ := doReq(t, http.MethodPut, srv.URL+"/media-bucket", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("CreateBucket status = %d, want 200", resp.StatusCode)
	}

	keys := []string{
		"notes.txt",
		"photos/2025/a.jpg",
		"photos/2025/b.jpg",
		"photos/2026/c.jpg",
		"photos/cover.jpg",
	}
	for _, k := range keys {
		resp, _ = doReq(t, http.MethodPut, srv.URL+"/media-bucket/"+k, bytes.NewReader([]byte(k)), nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("PutObject(%s) status = %d, want 200", k, resp.StatusCode)
		}
	}

	resp, body := doReq(t, http.MethodGet, srv.URL+"/media-bucket?list-type=2&prefix=photos/&delimiter=/&max-keys=10", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("ListObjectsV2 status = %d, want 200", resp.StatusCode)
	}
	if !strings.Contains(string(body), s3XMLNS) {
		t.Fatalf("ListObjectsV2 missing xmlns: %s", body)
	}
	var lo listBucketResultV2XML
	if err := xml.Unmarshal(body, &lo); err != nil {
		t.Fatalf("ListObjectsV2 invalid XML: %v", err)
	}
	if lo.KeyCount != 3 || len(lo.Contents) != 1 || lo.Contents[0].Key != "photos/cover.jpg" {
		t.Fatalf("unexpected Contents: %+v", lo)
	}
	if len(lo.CommonPrefixes) != 2 ||
		lo.CommonPrefixes[0].Prefix != "photos/2025/" ||
		lo.CommonPrefixes[1].Prefix != "photos/2026/" {
		t.Fatalf("unexpected CommonPrefixes: %+v", lo.CommonPrefixes)
	}
}

func TestS3ErrorsNoSuchBucketAndNoSuchKey(t *testing.T) {
	srv, _ := newTestS3Server(t)

	// Missing bucket on ListObjectsV2 -> 404 NoSuchBucket
	resp, body := doReq(t, http.MethodGet, srv.URL+"/missing-bucket?list-type=2", nil, nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("ListObjectsV2 missing bucket status = %d, want 404", resp.StatusCode)
	}
	var errXML s3ErrorXML
	if err := xml.Unmarshal(body, &errXML); err != nil || errXML.Code != "NoSuchBucket" {
		t.Fatalf("expected NoSuchBucket XML, got err=%v body=%s", err, body)
	}

	// Missing bucket on GetObject -> 404 NoSuchBucket
	resp, body = doReq(t, http.MethodGet, srv.URL+"/missing-bucket/item.txt", nil, nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("GetObject missing bucket status = %d, want 404", resp.StatusCode)
	}
	errXML = s3ErrorXML{}
	if err := xml.Unmarshal(body, &errXML); err != nil || errXML.Code != "NoSuchBucket" {
		t.Fatalf("expected NoSuchBucket XML, got err=%v body=%s", err, body)
	}

	// Real bucket, missing key -> 404 NoSuchKey
	resp, _ = doReq(t, http.MethodPut, srv.URL+"/real-bucket", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("CreateBucket status = %d, want 200", resp.StatusCode)
	}
	resp, body = doReq(t, http.MethodGet, srv.URL+"/real-bucket/missing.txt", nil, nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("GetObject missing key status = %d, want 404", resp.StatusCode)
	}
	errXML = s3ErrorXML{}
	if err := xml.Unmarshal(body, &errXML); err != nil || errXML.Code != "NoSuchKey" {
		t.Fatalf("expected NoSuchKey XML, got err=%v body=%s", err, body)
	}
}

func TestS3RejectsTraversal(t *testing.T) {
	srv, _ := newTestS3Server(t)
	h := srv.Config.Handler
	cases := []string{
		"/my-bucket/../secret",
		"/my-bucket/a/%2e%2e/secret",
		"/my-bucket/a/%2E%2E/secret",
		"/my-bucket/a%5cb",
		"/my-bucket/a%00b",
	}
	for _, target := range cases {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, target, nil)
		req.RequestURI = target
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("target %q returned %d, want 400", target, rec.Code)
		}
	}
}
