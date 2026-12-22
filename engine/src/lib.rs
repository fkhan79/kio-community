pub mod path;
pub mod storage;

use std::ffi::{c_char, CStr};
use std::mem::ManuallyDrop;
use std::panic::{catch_unwind, AssertUnwindSafe};
use std::path::Path;
use std::ptr;
use std::slice;

use storage::{ListOptions, ObjectMeta, StorageError};

pub const KIO_OK: i32 = 0;
pub const KIO_ERR_NOT_FOUND: i32 = 1;
pub const KIO_ERR_INVALID_PATH: i32 = 2;
pub const KIO_ERR_IO: i32 = 3;
pub const KIO_ERR_PANIC: i32 = 4;

#[repr(C)]
#[derive(Copy, Clone)]
pub struct KioObjectMeta {
    pub size: u64,
    pub modified_unix: i64,
    pub etag: [c_char; 33],
    pub sha256: [c_char; 65],
}

impl Default for KioObjectMeta {
    fn default() -> Self {
        Self {
            size: 0,
            modified_unix: 0,
            etag: [0; 33],
            sha256: [0; 65],
        }
    }
}

#[repr(C)]
#[derive(Copy, Clone)]
pub struct KioBuffer {
    pub data: *mut u8,
    pub len: usize,
    pub cap: usize,
}

impl Default for KioBuffer {
    fn default() -> Self {
        Self {
            data: ptr::null_mut(),
            len: 0,
            cap: 0,
        }
    }
}

fn fill_meta(dst: &mut KioObjectMeta, src: &ObjectMeta) {
    dst.size = src.size;
    dst.modified_unix = src.modified_unix;
    copy_c_str(&mut dst.etag, &src.etag);
    copy_c_str(&mut dst.sha256, &src.sha256);
}

fn copy_c_str(dst: &mut [c_char], src: &str) {
    dst.fill(0);
    let max_copy = dst.len().saturating_sub(1);
    for (i, b) in src.bytes().take(max_copy).enumerate() {
        dst[i] = b as c_char;
    }
}

unsafe fn read_c_str<'a>(ptr: *const c_char) -> Result<&'a str, i32> {
    if ptr.is_null() {
        return Err(KIO_ERR_INVALID_PATH);
    }
    unsafe { CStr::from_ptr(ptr) }
        .to_str()
        .map_err(|_| KIO_ERR_INVALID_PATH)
}

unsafe fn read_optional_c_str<'a>(ptr: *const c_char) -> Result<&'a str, i32> {
    if ptr.is_null() {
        return Ok("");
    }
    unsafe { CStr::from_ptr(ptr) }
        .to_str()
        .map_err(|_| KIO_ERR_INVALID_PATH)
}

fn map_storage_err(err: StorageError) -> i32 {
    match err {
        StorageError::NotFound => KIO_ERR_NOT_FOUND,
        StorageError::InvalidPath(_) => KIO_ERR_INVALID_PATH,
        StorageError::Io(_) => KIO_ERR_IO,
    }
}

/// Writes an object atomically to `<data_dir>/buckets/<bucket>/<key>` and writes
/// its sidecar metadata to `<object>.meta.json`.
///
/// # Safety
/// All non-null string pointers must be valid null-terminated UTF-8 C strings.
/// `data` may be null only when `data_len == 0`.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn kio_put_object(
    data_dir: *const c_char,
    bucket: *const c_char,
    key: *const c_char,
    data: *const u8,
    data_len: usize,
    out_meta: *mut KioObjectMeta,
) -> i32 {
    catch_unwind(AssertUnwindSafe(|| {
        if data_len > 0 && data.is_null() {
            return KIO_ERR_INVALID_PATH;
        }
        let data_dir_str = match unsafe { read_c_str(data_dir) } {
            Ok(s) => s,
            Err(code) => return code,
        };
        let bucket_str = match unsafe { read_c_str(bucket) } {
            Ok(s) => s,
            Err(code) => return code,
        };
        let key_str = match unsafe { read_c_str(key) } {
            Ok(s) => s,
            Err(code) => return code,
        };
        let bytes = if data_len == 0 {
            &[]
        } else {
            unsafe { slice::from_raw_parts(data, data_len) }
        };

        match storage::put_object(Path::new(data_dir_str), bucket_str, key_str, bytes) {
            Ok(meta) => {
                if !out_meta.is_null() {
                    unsafe { fill_meta(&mut *out_meta, &meta) };
                }
                KIO_OK
            }
            Err(err) => map_storage_err(err),
        }
    }))
    .unwrap_or(KIO_ERR_PANIC)
}

/// Reads an object into a Rust-allocated `KioBuffer` which the caller must release
/// with `kio_free_buffer`.
///
/// # Safety
/// String pointers must be valid null-terminated UTF-8 C strings. `out_buf` must be
/// non-null and writable.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn kio_get_object(
    data_dir: *const c_char,
    bucket: *const c_char,
    key: *const c_char,
    out_buf: *mut KioBuffer,
    out_meta: *mut KioObjectMeta,
) -> i32 {
    catch_unwind(AssertUnwindSafe(|| {
        if out_buf.is_null() {
            return KIO_ERR_INVALID_PATH;
        }
        unsafe { *out_buf = KioBuffer::default() };

        let data_dir_str = match unsafe { read_c_str(data_dir) } {
            Ok(s) => s,
            Err(code) => return code,
        };
        let bucket_str = match unsafe { read_c_str(bucket) } {
            Ok(s) => s,
            Err(code) => return code,
        };
        let key_str = match unsafe { read_c_str(key) } {
            Ok(s) => s,
            Err(code) => return code,
        };

        match storage::get_object(Path::new(data_dir_str), bucket_str, key_str) {
            Ok((bytes, meta)) => {
                if !bytes.is_empty() {
                    let mut owned = ManuallyDrop::new(bytes);
                    unsafe {
                        *out_buf = KioBuffer {
                            data: owned.as_mut_ptr(),
                            len: owned.len(),
                            cap: owned.capacity(),
                        };
                    }
                }
                if !out_meta.is_null() {
                    unsafe { fill_meta(&mut *out_meta, &meta) };
                }
                KIO_OK
            }
            Err(err) => map_storage_err(err),
        }
    }))
    .unwrap_or(KIO_ERR_PANIC)
}

/// Returns metadata for an object without transferring its body.
///
/// # Safety
/// String pointers must be valid null-terminated UTF-8 C strings. `out_meta` must be
/// non-null and writable.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn kio_head_object(
    data_dir: *const c_char,
    bucket: *const c_char,
    key: *const c_char,
    out_meta: *mut KioObjectMeta,
) -> i32 {
    catch_unwind(AssertUnwindSafe(|| {
        if out_meta.is_null() {
            return KIO_ERR_INVALID_PATH;
        }
        let data_dir_str = match unsafe { read_c_str(data_dir) } {
            Ok(s) => s,
            Err(code) => return code,
        };
        let bucket_str = match unsafe { read_c_str(bucket) } {
            Ok(s) => s,
            Err(code) => return code,
        };
        let key_str = match unsafe { read_c_str(key) } {
            Ok(s) => s,
            Err(code) => return code,
        };

        match storage::head_object(Path::new(data_dir_str), bucket_str, key_str) {
            Ok(meta) => {
                unsafe { fill_meta(&mut *out_meta, &meta) };
                KIO_OK
            }
            Err(err) => map_storage_err(err),
        }
    }))
    .unwrap_or(KIO_ERR_PANIC)
}

/// Deletes an object and best-effort deletes its `<object>.meta.json` sidecar.
///
/// # Safety
/// String pointers must be valid null-terminated UTF-8 C strings.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn kio_delete_object(
    data_dir: *const c_char,
    bucket: *const c_char,
    key: *const c_char,
) -> i32 {
    catch_unwind(AssertUnwindSafe(|| {
        let data_dir_str = match unsafe { read_c_str(data_dir) } {
            Ok(s) => s,
            Err(code) => return code,
        };
        let bucket_str = match unsafe { read_c_str(bucket) } {
            Ok(s) => s,
            Err(code) => return code,
        };
        let key_str = match unsafe { read_c_str(key) } {
            Ok(s) => s,
            Err(code) => return code,
        };

        match storage::delete_object(Path::new(data_dir_str), bucket_str, key_str) {
            Ok(()) => KIO_OK,
            Err(err) => map_storage_err(err),
        }
    }))
    .unwrap_or(KIO_ERR_PANIC)
}

/// Lists objects in a bucket and writes a UTF-8 JSON payload into `out_json_buf`.
/// `prefix`, `delimiter`, `continuation_token`, and `start_after` may be null.
/// The caller must release `out_json_buf` with `kio_free_buffer`.
///
/// # Safety
/// All non-null string pointers must be valid null-terminated UTF-8 C strings.
/// `out_json_buf` must be non-null and writable.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn kio_list_objects(
    data_dir: *const c_char,
    bucket: *const c_char,
    prefix: *const c_char,
    delimiter: *const c_char,
    max_keys: u32,
    continuation_token: *const c_char,
    start_after: *const c_char,
    out_json_buf: *mut KioBuffer,
) -> i32 {
    catch_unwind(AssertUnwindSafe(|| {
        if out_json_buf.is_null() {
            return KIO_ERR_INVALID_PATH;
        }
        unsafe { *out_json_buf = KioBuffer::default() };

        let data_dir_str = match unsafe { read_c_str(data_dir) } {
            Ok(s) => s,
            Err(code) => return code,
        };
        let bucket_str = match unsafe { read_c_str(bucket) } {
            Ok(s) => s,
            Err(code) => return code,
        };
        let prefix_str = match unsafe { read_optional_c_str(prefix) } {
            Ok(s) => s,
            Err(code) => return code,
        };
        let delimiter_str = match unsafe { read_optional_c_str(delimiter) } {
            Ok(s) => s,
            Err(code) => return code,
        };
        let continuation_str = match unsafe { read_optional_c_str(continuation_token) } {
            Ok(s) => s,
            Err(code) => return code,
        };
        let start_after_str = match unsafe { read_optional_c_str(start_after) } {
            Ok(s) => s,
            Err(code) => return code,
        };

        let opts = ListOptions {
            prefix: prefix_str.to_string(),
            delimiter: delimiter_str.to_string(),
            max_keys: max_keys as usize,
            continuation_token: continuation_str.to_string(),
            start_after: start_after_str.to_string(),
        };

        match storage::list_objects(Path::new(data_dir_str), bucket_str, &opts) {
            Ok(result) => {
                let json_bytes = match serde_json::to_vec(&result) {
                    Ok(bytes) => bytes,
                    Err(_) => return KIO_ERR_IO,
                };
                if !json_bytes.is_empty() {
                    let mut owned = ManuallyDrop::new(json_bytes);
                    unsafe {
                        *out_json_buf = KioBuffer {
                            data: owned.as_mut_ptr(),
                            len: owned.len(),
                            cap: owned.capacity(),
                        };
                    }
                }
                KIO_OK
            }
            Err(err) => map_storage_err(err),
        }
    }))
    .unwrap_or(KIO_ERR_PANIC)
}

/// Releases a `KioBuffer` previously returned by `kio_get_object` or `kio_list_objects`.
///
/// # Safety
/// `buf` must have been returned by `kio_get_object` or `kio_list_objects` and must not be freed twice.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn kio_free_buffer(buf: KioBuffer) {
    let _ = catch_unwind(AssertUnwindSafe(|| {
        if !buf.data.is_null() && buf.cap > 0 {
            let _ = unsafe { Vec::from_raw_parts(buf.data, buf.len, buf.cap) };
        }
    }));
}

#[cfg(test)]
mod tests {
    use super::*;
    use md5::Md5;
    use sha2::{Digest, Sha256};
    use std::ffi::CString;
    use std::fs;
    use std::io::{self, Read};
    use std::path::PathBuf;
    use std::sync::atomic::{AtomicU64, Ordering};
    use storage::{ListObjectsResult, ObjectMeta};

    static TEST_COUNTER: AtomicU64 = AtomicU64::new(1);

    fn temp_dir(label: &str) -> PathBuf {
        let id = TEST_COUNTER.fetch_add(1, Ordering::Relaxed);
        let dir = std::env::temp_dir().join(format!(
            "kio-engine-test-{label}-{}-{id}",
            std::process::id()
        ));
        let _ = fs::remove_dir_all(&dir);
        fs::create_dir_all(&dir).unwrap();
        dir
    }

    fn assert_no_tmp_files(dir: &Path) {
        if !dir.exists() {
            return;
        }
        for entry in fs::read_dir(dir).unwrap() {
            let name = entry.unwrap().file_name().to_string_lossy().to_string();
            assert!(!name.ends_with(".tmp"), "leftover .tmp file found: {name}");
        }
    }

    fn c_char_slice_to_str(buf: &[c_char]) -> &str {
        unsafe { CStr::from_ptr(buf.as_ptr()).to_str().unwrap() }
    }

    fn hex_lower(bytes: &[u8]) -> String {
        bytes.iter().map(|b| format!("{b:02x}")).collect()
    }

    struct FailingReader {
        prefix: Vec<u8>,
        sent: usize,
    }

    impl Read for FailingReader {
        fn read(&mut self, buf: &mut [u8]) -> io::Result<usize> {
            if self.sent < self.prefix.len() {
                let remaining = self.prefix.len() - self.sent;
                let n = remaining.min(buf.len());
                buf[..n].copy_from_slice(&self.prefix[self.sent..self.sent + n]);
                self.sent += n;
                return Ok(n);
            }
            Err(io::Error::new(
                io::ErrorKind::BrokenPipe,
                "simulated mid-stream failure",
            ))
        }
    }

    #[test]
    fn put_head_get_delete_roundtrip() {
        let dir = temp_dir("roundtrip");
        let bucket = "test-bucket";
        let key = "docs/hello.txt";
        let payload = b"hello kio storage engine";

        let meta = storage::put_object(&dir, bucket, key, payload).unwrap();
        assert_eq!(meta.key, key);
        assert_eq!(meta.size, payload.len() as u64);
        assert_eq!(meta.etag.len(), 32);
        assert_eq!(meta.sha256.len(), 64);

        let obj_path = dir.join("buckets").join(bucket).join("docs").join("hello.txt");
        let sidecar_path = dir
            .join("buckets")
            .join(bucket)
            .join("docs")
            .join("hello.txt.meta.json");
        assert!(obj_path.exists());
        assert!(sidecar_path.exists());

        let sidecar_json: ObjectMeta =
            serde_json::from_slice(&fs::read(&sidecar_path).unwrap()).unwrap();
        assert_eq!(sidecar_json.etag, meta.etag);
        assert_eq!(sidecar_json.sha256, meta.sha256);
        assert_eq!(sidecar_json.size, meta.size);

        let head = storage::head_object(&dir, bucket, key).unwrap();
        assert_eq!(head.key, meta.key);
        assert_eq!(head.size, meta.size);
        assert_eq!(head.etag, meta.etag);
        assert_eq!(head.sha256, meta.sha256);
        assert_eq!(head.modified_unix, meta.modified_unix);

        let (data, get_meta) = storage::get_object(&dir, bucket, key).unwrap();
        assert_eq!(data, payload);
        assert_eq!(get_meta.etag, meta.etag);
        assert_eq!(get_meta.sha256, meta.sha256);

        assert_no_tmp_files(obj_path.parent().unwrap());

        storage::delete_object(&dir, bucket, key).unwrap();
        assert!(!obj_path.exists());
        assert!(!sidecar_path.exists());
        assert!(matches!(
            storage::head_object(&dir, bucket, key),
            Err(StorageError::NotFound)
        ));
        assert!(matches!(
            storage::get_object(&dir, bucket, key),
            Err(StorageError::NotFound)
        ));
        assert!(matches!(
            storage::delete_object(&dir, bucket, key),
            Err(StorageError::NotFound)
        ));

        let _ = fs::remove_dir_all(&dir);
    }

    #[test]
    fn c_abi_put_head_get_delete_roundtrip() {
        let dir = temp_dir("cabi-roundtrip");
        let c_dir = CString::new(dir.to_string_lossy().as_bytes()).unwrap();
        let c_bucket = CString::new("cabi-bucket").unwrap();
        let c_key = CString::new("nested/item.txt").unwrap();
        let payload = b"ffi payload";
        let mut put_meta = KioObjectMeta::default();

        unsafe {
            assert_eq!(
                kio_put_object(
                    c_dir.as_ptr(),
                    c_bucket.as_ptr(),
                    c_key.as_ptr(),
                    payload.as_ptr(),
                    payload.len(),
                    &mut put_meta
                ),
                KIO_OK
            );
            assert_eq!(put_meta.size, payload.len() as u64);

            let mut head_meta = KioObjectMeta::default();
            assert_eq!(
                kio_head_object(
                    c_dir.as_ptr(),
                    c_bucket.as_ptr(),
                    c_key.as_ptr(),
                    &mut head_meta
                ),
                KIO_OK
            );
            assert_eq!(head_meta.size, put_meta.size);
            assert_eq!(
                c_char_slice_to_str(&head_meta.etag),
                c_char_slice_to_str(&put_meta.etag)
            );
            assert_eq!(
                c_char_slice_to_str(&head_meta.sha256),
                c_char_slice_to_str(&put_meta.sha256)
            );

            let mut buf = KioBuffer::default();
            let mut get_meta = KioObjectMeta::default();
            assert_eq!(
                kio_get_object(
                    c_dir.as_ptr(),
                    c_bucket.as_ptr(),
                    c_key.as_ptr(),
                    &mut buf,
                    &mut get_meta
                ),
                KIO_OK
            );
            let got = slice::from_raw_parts(buf.data, buf.len);
            assert_eq!(got, payload);
            assert_eq!(
                c_char_slice_to_str(&get_meta.etag),
                c_char_slice_to_str(&put_meta.etag)
            );
            kio_free_buffer(buf);

            assert_eq!(
                kio_delete_object(c_dir.as_ptr(), c_bucket.as_ptr(), c_key.as_ptr()),
                KIO_OK
            );
            assert_eq!(
                kio_head_object(
                    c_dir.as_ptr(),
                    c_bucket.as_ptr(),
                    c_key.as_ptr(),
                    &mut head_meta
                ),
                KIO_ERR_NOT_FOUND
            );

            // Empty put with null pointer is allowed when data_len == 0.
            assert_eq!(
                kio_put_object(
                    c_dir.as_ptr(),
                    c_bucket.as_ptr(),
                    c_key.as_ptr(),
                    ptr::null(),
                    0,
                    &mut put_meta
                ),
                KIO_OK
            );
            assert_eq!(put_meta.size, 0);
        }

        let _ = fs::remove_dir_all(&dir);
    }

    #[test]
    fn atomic_write_rollback_leaves_no_tmp_files() {
        let dir = temp_dir("atomic-rollback");
        let bucket = "rollback-bucket";
        let parent = dir.join("buckets").join(bucket).join("data");

        // 1. Failing stream on a new object leaves no object, no sidecar, and no .tmp files.
        let failing_new = FailingReader {
            prefix: b"partial data".to_vec(),
            sent: 0,
        };
        let err = storage::put_object_stream(&dir, bucket, "data/new.bin", failing_new);
        assert!(matches!(err, Err(StorageError::Io(_))));
        assert!(!parent.join("new.bin").exists());
        assert!(!parent.join("new.bin.meta.json").exists());
        assert_no_tmp_files(&parent);

        // 2. Failing stream overwriting an existing object preserves original object & sidecar.
        let original = b"committed original content";
        let orig_meta = storage::put_object(&dir, bucket, "data/existing.bin", original).unwrap();
        let failing_overwrite = FailingReader {
            prefix: b"corrupted overwrite bytes".to_vec(),
            sent: 0,
        };
        let err = storage::put_object_stream(&dir, bucket, "data/existing.bin", failing_overwrite);
        assert!(matches!(err, Err(StorageError::Io(_))));
        let (after_bytes, after_meta) =
            storage::get_object(&dir, bucket, "data/existing.bin").unwrap();
        assert_eq!(after_bytes, original);
        assert_eq!(after_meta.etag, orig_meta.etag);
        assert_eq!(after_meta.sha256, orig_meta.sha256);
        assert_no_tmp_files(&parent);

        // 3. Rename failure (destination is an existing directory) cleans up .tmp.
        let dir_dest = parent.join("dir-target");
        fs::create_dir_all(&dir_dest).unwrap();
        let err = storage::put_object(&dir, bucket, "data/dir-target", b"cannot overwrite dir");
        assert!(matches!(err, Err(StorageError::Io(_))));
        assert!(dir_dest.is_dir());
        assert!(!parent.join("dir-target.meta.json").exists());
        assert_no_tmp_files(&parent);

        let _ = fs::remove_dir_all(&dir);
    }

    #[test]
    fn md5_and_sha256_match_known_test_vectors() {
        let dir = temp_dir("hash-vectors");
        let bucket = "hash-bucket";

        let vectors: &[(&str, &[u8], &str, &str)] = &[
            (
                "empty",
                b"",
                "d41d8cd98f00b204e9800998ecf8427e",
                "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
            ),
            (
                "abc",
                b"abc",
                "900150983cd24fb0d6963f7d28e17f72",
                "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad",
            ),
            (
                "fox",
                b"The quick brown fox jumps over the lazy dog",
                "9e107d9d372bb6826bd81d3542a419d6",
                "d7a8fbb307d7809469ca9abcb0082e4f8d5651e46d3cdb762d02d0bf37c9e592",
            ),
        ];

        for &(key, payload, expected_md5, expected_sha256) in vectors {
            let meta = storage::put_object(&dir, bucket, key, payload).unwrap();
            assert_eq!(meta.etag, expected_md5, "MD5 mismatch for {key}");
            assert_eq!(meta.sha256, expected_sha256, "SHA-256 mismatch for {key}");

            let head = storage::head_object(&dir, bucket, key).unwrap();
            assert_eq!(head.etag, expected_md5, "HEAD MD5 mismatch for {key}");
            assert_eq!(head.sha256, expected_sha256, "HEAD SHA-256 mismatch for {key}");

            let (bytes, get_meta) = storage::get_object(&dir, bucket, key).unwrap();
            assert_eq!(bytes, payload);
            assert_eq!(get_meta.etag, expected_md5);
            assert_eq!(get_meta.sha256, expected_sha256);
        }

        // Multi-chunk (>64 KiB) streaming hash verification.
        let large_payload: Vec<u8> = (0..153_600u32).map(|i| (i % 251) as u8).collect();
        let expected_md5 = hex_lower(&Md5::digest(&large_payload));
        let expected_sha256 = hex_lower(&Sha256::digest(&large_payload));
        let meta =
            storage::put_object_stream(&dir, bucket, "large.bin", large_payload.as_slice())
                .unwrap();
        assert_eq!(meta.size, large_payload.len() as u64);
        assert_eq!(meta.etag, expected_md5);
        assert_eq!(meta.sha256, expected_sha256);

        let _ = fs::remove_dir_all(&dir);
    }

    #[test]
    fn rejects_path_traversal_and_invalid_names() {
        let dir = temp_dir("traversal");
        let bad_keys = [
            "../etc/passwd",
            "a/../../b",
            "/abs/path",
            "foo\\bar",
            "",
            "../secret",
            "a/../../secret",
            "/etc/passwd",
            "a\\b\\c",
            "foo/%2e%2e/bar",
            "foo/%2E%2E/bar",
            "a/./b",
            "C:/windows/win.ini",
            "a//b",
            "a\0b",
        ];

        let c_dir = CString::new(dir.to_string_lossy().as_bytes()).unwrap();
        let c_bucket = CString::new("valid-bucket").unwrap();

        for key in bad_keys {
            assert!(
                matches!(
                    storage::put_object(&dir, "valid-bucket", key, b"x"),
                    Err(StorageError::InvalidPath(_))
                ),
                "expected InvalidPath for key {key:?}"
            );

            if !key.contains('\0') {
                let c_key = CString::new(key).unwrap();
                unsafe {
                    assert_eq!(
                        kio_put_object(
                            c_dir.as_ptr(),
                            c_bucket.as_ptr(),
                            c_key.as_ptr(),
                            b"x".as_ptr(),
                            1,
                            ptr::null_mut()
                        ),
                        KIO_ERR_INVALID_PATH,
                        "expected KIO_ERR_INVALID_PATH for key {key:?}"
                    );
                }
            }
        }

        let bad_buckets = [
            "ab",
            "../etc",
            "UPPER",
            "bad/name",
            "bad\\name",
            "-start",
            "end-",
            "a..b",
        ];
        for bucket in bad_buckets {
            assert!(
                matches!(
                    storage::put_object(&dir, bucket, "file.txt", b"x"),
                    Err(StorageError::InvalidPath(_))
                ),
                "expected InvalidPath for bucket {bucket:?}"
            );
        }

        let _ = fs::remove_dir_all(&dir);
    }

    #[test]
    fn list_objects_with_prefix_delimiter_and_c_abi() {
        let dir = temp_dir("listing");
        let bucket = "list-bucket";

        let keys = [
            "alpha.txt",
            "photos/2025/jan/a.jpg",
            "photos/2025/feb/b.jpg",
            "photos/2026/c.jpg",
            "photos/cover.jpg",
            "videos/clip.mp4",
        ];
        for key in keys {
            storage::put_object(&dir, bucket, key, key.as_bytes()).unwrap();
        }

        // Plant a stray .tmp file to verify listing ignores it.
        fs::write(dir.join("buckets").join(bucket).join("stray.tmp"), b"tmp").unwrap();

        // 1. Full listing excludes .meta.json and .tmp files and is sorted.
        let full = storage::list_objects(&dir, bucket, &ListOptions::default()).unwrap();
        let full_keys: Vec<&str> = full.objects.iter().map(|o| o.key.as_str()).collect();
        assert_eq!(
            full_keys,
            vec![
                "alpha.txt",
                "photos/2025/feb/b.jpg",
                "photos/2025/jan/a.jpg",
                "photos/2026/c.jpg",
                "photos/cover.jpg",
                "videos/clip.mp4",
            ]
        );
        assert!(full.common_prefixes.is_empty());
        assert!(!full.is_truncated);

        // 2. Prefix filter without delimiter.
        let prefixed = storage::list_objects(
            &dir,
            bucket,
            &ListOptions {
                prefix: "photos/".to_string(),
                ..Default::default()
            },
        )
        .unwrap();
        let prefixed_keys: Vec<&str> = prefixed.objects.iter().map(|o| o.key.as_str()).collect();
        assert_eq!(
            prefixed_keys,
            vec![
                "photos/2025/feb/b.jpg",
                "photos/2025/jan/a.jpg",
                "photos/2026/c.jpg",
                "photos/cover.jpg",
            ]
        );

        // 3. Prefix + delimiter groups subdirectories into common_prefixes.
        let delimited = storage::list_objects(
            &dir,
            bucket,
            &ListOptions {
                prefix: "photos/".to_string(),
                delimiter: "/".to_string(),
                ..Default::default()
            },
        )
        .unwrap();
        assert_eq!(
            delimited.objects.iter().map(|o| o.key.as_str()).collect::<Vec<_>>(),
            vec!["photos/cover.jpg"]
        );
        assert_eq!(
            delimited.common_prefixes,
            vec!["photos/2025/", "photos/2026/"]
        );

        // 4. Pagination with max_keys + continuation_token.
        let page1 = storage::list_objects(
            &dir,
            bucket,
            &ListOptions {
                max_keys: 2,
                ..Default::default()
            },
        )
        .unwrap();
        assert!(page1.is_truncated);
        assert_eq!(page1.objects.len(), 2);
        assert_eq!(page1.next_continuation_token, "photos/2025/feb/b.jpg");

        let page2 = storage::list_objects(
            &dir,
            bucket,
            &ListOptions {
                max_keys: 2,
                continuation_token: page1.next_continuation_token.clone(),
                ..Default::default()
            },
        )
        .unwrap();
        assert!(page2.is_truncated);
        assert_eq!(
            page2.objects.iter().map(|o| o.key.as_str()).collect::<Vec<_>>(),
            vec!["photos/2025/jan/a.jpg", "photos/2026/c.jpg"]
        );

        // 5. C ABI kio_list_objects + kio_free_buffer.
        let c_dir = CString::new(dir.to_string_lossy().as_bytes()).unwrap();
        let c_bucket = CString::new(bucket).unwrap();
        let c_missing = CString::new("missing-bucket").unwrap();
        let c_prefix = CString::new("photos/").unwrap();
        let c_delim = CString::new("/").unwrap();
        let c_bad_prefix = CString::new("../etc").unwrap();

        unsafe {
            let mut buf = KioBuffer::default();
            assert_eq!(
                kio_list_objects(
                    c_dir.as_ptr(),
                    c_bucket.as_ptr(),
                    c_prefix.as_ptr(),
                    c_delim.as_ptr(),
                    0,
                    ptr::null(),
                    ptr::null(),
                    &mut buf
                ),
                KIO_OK
            );
            let json_bytes = slice::from_raw_parts(buf.data, buf.len);
            let parsed: ListObjectsResult = serde_json::from_slice(json_bytes).unwrap();
            kio_free_buffer(buf);

            assert_eq!(parsed.common_prefixes, vec!["photos/2025/", "photos/2026/"]);
            assert_eq!(parsed.objects.len(), 1);
            assert_eq!(parsed.objects[0].key, "photos/cover.jpg");

            let mut err_buf = KioBuffer::default();
            assert_eq!(
                kio_list_objects(
                    c_dir.as_ptr(),
                    c_missing.as_ptr(),
                    ptr::null(),
                    ptr::null(),
                    0,
                    ptr::null(),
                    ptr::null(),
                    &mut err_buf
                ),
                KIO_ERR_NOT_FOUND
            );
            assert_eq!(
                kio_list_objects(
                    c_dir.as_ptr(),
                    c_bucket.as_ptr(),
                    c_bad_prefix.as_ptr(),
                    ptr::null(),
                    0,
                    ptr::null(),
                    ptr::null(),
                    &mut err_buf
                ),
                KIO_ERR_INVALID_PATH
            );
        }

        let _ = fs::remove_dir_all(&dir);
    }
}
