//go:build cgo

package storage

import (
	"bytes"
	"errors"
	"sync"
	"testing"
)

func TestCGoEngineLifecycleAndMetadata(t *testing.T) {
	store, err := New(t.TempDir())
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err := store.EnsureInitialized(); err != nil {
		t.Fatalf("EnsureInitialized: %v", err)
	}

	// Bucket lifecycle
	if err := store.CreateBucket("demo-bucket"); err != nil {
		t.Fatalf("CreateBucket: %v", err)
	}
	if err := store.CreateBucket("demo-bucket"); !errors.Is(err, ErrBucketExists) {
		t.Fatalf("duplicate CreateBucket err = %v, want ErrBucketExists", err)
	}
	if err := store.HeadBucket("demo-bucket"); err != nil {
		t.Fatalf("HeadBucket: %v", err)
	}
	buckets, err := store.ListBuckets()
	if err != nil || len(buckets) != 1 || buckets[0].Name != "demo-bucket" {
		t.Fatalf("ListBuckets = (%+v, %v)", buckets, err)
	}

	// PutObject with Content-Type and UserMeta
	payload := []byte("kio storage cgo payload")
	putMeta, err := store.PutObject("demo-bucket", "docs/readme.txt", payload, PutOptions{
		ContentType: "text/plain; charset=utf-8",
		UserMeta: map[string]string{
			"Author": "AtlasCore",
			"Env":    "test",
		},
	})
	if err != nil {
		t.Fatalf("PutObject: %v", err)
	}
	if putMeta.Size != int64(len(payload)) || len(putMeta.ETag) != 32 || len(putMeta.SHA256) != 64 {
		t.Fatalf("unexpected putMeta: %+v", putMeta)
	}

	// Delete non-empty bucket -> ErrBucketNotEmpty
	if err := store.DeleteBucket("demo-bucket"); !errors.Is(err, ErrBucketNotEmpty) {
		t.Fatalf("DeleteBucket(non-empty) err = %v, want ErrBucketNotEmpty", err)
	}

	// HeadObject preserves HTTP metadata
	headMeta, err := store.HeadObject("demo-bucket", "docs/readme.txt")
	if err != nil {
		t.Fatalf("HeadObject: %v", err)
	}
	if headMeta.ContentType != "text/plain; charset=utf-8" ||
		headMeta.UserMeta["author"] != "AtlasCore" ||
		headMeta.UserMeta["env"] != "test" ||
		headMeta.ETag != putMeta.ETag {
		t.Fatalf("unexpected headMeta: %+v", headMeta)
	}

	// GetObject returns exact bytes and metadata
	got, getMeta, err := store.GetObject("demo-bucket", "docs/readme.txt")
	if err != nil {
		t.Fatalf("GetObject: %v", err)
	}
	if !bytes.Equal(got, payload) || getMeta.ContentType != "text/plain; charset=utf-8" {
		t.Fatalf("unexpected get result: len=%d meta=%+v", len(got), getMeta)
	}

	// ListObjectsV2 with prefix and delimiter
	for _, k := range []string{"photos/2025/a.jpg", "photos/2026/b.jpg", "photos/cover.jpg"} {
		if _, err := store.PutObject("demo-bucket", k, []byte(k), PutOptions{}); err != nil {
			t.Fatalf("PutObject(%s): %v", k, err)
		}
	}
	listRes, err := store.ListObjectsV2("demo-bucket", ListOptions{
		Prefix:    "photos/",
		Delimiter: "/",
		MaxKeys:   10,
	})
	if err != nil {
		t.Fatalf("ListObjectsV2: %v", err)
	}
	if len(listRes.Objects) != 1 || listRes.Objects[0].Key != "photos/cover.jpg" {
		t.Fatalf("unexpected objects: %+v", listRes.Objects)
	}
	if len(listRes.CommonPrefixes) != 2 || listRes.CommonPrefixes[0] != "photos/2025/" || listRes.CommonPrefixes[1] != "photos/2026/" {
		t.Fatalf("unexpected common prefixes: %+v", listRes.CommonPrefixes)
	}

	// Delete objects, then delete empty bucket
	for _, k := range []string{"docs/readme.txt", "photos/2025/a.jpg", "photos/2026/b.jpg", "photos/cover.jpg"} {
		if err := store.DeleteObject("demo-bucket", k); err != nil {
			t.Fatalf("DeleteObject(%s): %v", k, err)
		}
	}
	if err := store.DeleteBucket("demo-bucket"); err != nil {
		t.Fatalf("DeleteBucket(empty): %v", err)
	}
	if err := store.HeadBucket("demo-bucket"); !errors.Is(err, ErrBucketNotFound) {
		t.Fatalf("HeadBucket after delete err = %v, want ErrBucketNotFound", err)
	}
}

func TestCGoEngineConcurrentAccess(t *testing.T) {
	store, err := New(t.TempDir())
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err := store.EnsureInitialized(); err != nil {
		t.Fatalf("EnsureInitialized: %v", err)
	}
	if err := store.CreateBucket("race-bucket"); err != nil {
		t.Fatalf("CreateBucket: %v", err)
	}
	if _, err := store.PutObject("race-bucket", "item.txt", []byte("initial"), PutOptions{ContentType: "text/plain"}); err != nil {
		t.Fatalf("PutObject: %v", err)
	}

	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				if _, _, err := store.GetObject("race-bucket", "item.txt"); err != nil {
					t.Errorf("GetObject: %v", err)
				}
				if _, err := store.HeadObject("race-bucket", "item.txt"); err != nil {
					t.Errorf("HeadObject: %v", err)
				}
				if _, err := store.ListObjectsV2("race-bucket", ListOptions{}); err != nil {
					t.Errorf("ListObjectsV2: %v", err)
				}
			}
		}()
	}
	wg.Wait()
}
