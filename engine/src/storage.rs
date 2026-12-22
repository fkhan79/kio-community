use std::collections::HashSet;
use std::fs::{self, File};
use std::io::{self, Read, Write};
use std::path::{Path, PathBuf};
use std::sync::atomic::{AtomicU64, Ordering};

use chrono::{DateTime, Utc};
use md5::Md5;
use serde::{Deserialize, Serialize};
use sha2::{Digest, Sha256};

use crate::path::{
    resolve_bucket_path, resolve_meta_path, resolve_object_path, sidecar_path_for,
    validate_prefix, PathError,
};

const CHUNK_SIZE: usize = 64 * 1024;
const DEFAULT_MAX_KEYS: usize = 1000;
const SIDECAR_SUFFIX: &str = ".meta.json";
const TMP_SUFFIX: &str = ".tmp";
static TMP_SEQ: AtomicU64 = AtomicU64::new(1);

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct ObjectMeta {
    pub key: String,
    pub size: u64,
    pub etag: String,
    pub sha256: String,
    pub last_modified: DateTime<Utc>,
    pub modified_unix: i64,
}

#[derive(Debug, Clone, Default)]
pub struct ListOptions {
    pub prefix: String,
    pub delimiter: String,
    pub max_keys: usize,
    pub continuation_token: String,
    pub start_after: String,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct ListObjectsResult {
    pub objects: Vec<ObjectMeta>,
    pub common_prefixes: Vec<String>,
    pub is_truncated: bool,
    pub next_continuation_token: String,
}

#[derive(Debug)]
pub enum StorageError {
    InvalidPath(PathError),
    NotFound,
    Io(io::Error),
}

impl From<PathError> for StorageError {
    fn from(err: PathError) -> Self {
        match err {
            PathError::NotFound => StorageError::NotFound,
            PathError::Io(msg) => StorageError::Io(io::Error::new(io::ErrorKind::Other, msg)),
            other => StorageError::InvalidPath(other),
        }
    }
}

impl From<io::Error> for StorageError {
    fn from(err: io::Error) -> Self {
        if err.kind() == io::ErrorKind::NotFound {
            StorageError::NotFound
        } else {
            StorageError::Io(err)
        }
    }
}

/// Atomically writes object bytes from a streaming reader using
/// `.tmp -> flush -> sync_all() -> rename` and computes MD5 (ETag) and SHA-256
/// incrementally in 64 KiB chunks without buffering the full object in RAM.
pub fn put_object_stream<R: Read>(
    data_dir: &Path,
    bucket: &str,
    key: &str,
    mut reader: R,
) -> Result<ObjectMeta, StorageError> {
    let dest_path = resolve_object_path(data_dir, bucket, key, true)?;
    let meta_path = resolve_meta_path(data_dir, bucket, key, true)?;

    let mut md5_hasher = Md5::new();
    let mut sha256_hasher = Sha256::new();
    let mut total_size: u64 = 0;

    atomic_write(&dest_path, |file| {
        let mut buf = [0u8; CHUNK_SIZE];
        loop {
            let n = reader.read(&mut buf)?;
            if n == 0 {
                break;
            }
            let chunk = &buf[..n];
            file.write_all(chunk)?;
            md5_hasher.update(chunk);
            sha256_hasher.update(chunk);
            total_size = total_size.saturating_add(n as u64);
        }
        Ok(())
    })?;

    let etag = hex_encode(&md5_hasher.finalize());
    let sha256 = hex_encode(&sha256_hasher.finalize());

    let fs_meta = fs::metadata(&dest_path)?;
    let last_modified = file_last_modified(&fs_meta);
    let modified_unix = last_modified.timestamp();

    let meta = ObjectMeta {
        key: key.to_string(),
        size: total_size,
        etag,
        sha256,
        last_modified,
        modified_unix,
    };

    let sidecar_json = serde_json::to_vec(&meta)
        .map_err(|err| StorageError::Io(io::Error::new(io::ErrorKind::Other, err)))?;
    atomic_write(&meta_path, |file| file.write_all(&sidecar_json))?;

    Ok(meta)
}

/// Atomically writes an in-memory byte slice by delegating to `put_object_stream`.
pub fn put_object(
    data_dir: &Path,
    bucket: &str,
    key: &str,
    data: &[u8],
) -> Result<ObjectMeta, StorageError> {
    put_object_stream(data_dir, bucket, key, data)
}

/// Returns metadata for an existing object. Reads cached JSON sidecar metadata
/// or streams the object in 64 KiB chunks to compute hashes if the sidecar is absent or invalid.
pub fn head_object(data_dir: &Path, bucket: &str, key: &str) -> Result<ObjectMeta, StorageError> {
    let obj_path = resolve_object_path(data_dir, bucket, key, false)?;
    let fs_meta = match fs::metadata(&obj_path) {
        Ok(m) if m.is_file() => m,
        Ok(_) => return Err(StorageError::NotFound),
        Err(err) if err.kind() == io::ErrorKind::NotFound => return Err(StorageError::NotFound),
        Err(err) => return Err(StorageError::Io(err)),
    };

    let meta_path = resolve_meta_path(data_dir, bucket, key, false)?;
    if let Some(mut meta) = read_sidecar(&meta_path, fs_meta.len()) {
        meta.key = key.to_string();
        return Ok(meta);
    }

    let (etag, sha256) = compute_file_hashes(&obj_path)?;
    let last_modified = file_last_modified(&fs_meta);
    Ok(ObjectMeta {
        key: key.to_string(),
        size: fs_meta.len(),
        etag,
        sha256,
        last_modified,
        modified_unix: last_modified.timestamp(),
    })
}

/// Reads an object's bytes and metadata.
pub fn get_object(
    data_dir: &Path,
    bucket: &str,
    key: &str,
) -> Result<(Vec<u8>, ObjectMeta), StorageError> {
    let obj_path = resolve_object_path(data_dir, bucket, key, false)?;
    let fs_meta = match fs::metadata(&obj_path) {
        Ok(m) if m.is_file() => m,
        Ok(_) => return Err(StorageError::NotFound),
        Err(err) if err.kind() == io::ErrorKind::NotFound => return Err(StorageError::NotFound),
        Err(err) => return Err(StorageError::Io(err)),
    };

    let mut file = File::open(&obj_path)?;
    let mut data = Vec::with_capacity(fs_meta.len() as usize);
    let mut md5_hasher = Md5::new();
    let mut sha256_hasher = Sha256::new();
    let mut buf = [0u8; CHUNK_SIZE];

    loop {
        let n = file.read(&mut buf)?;
        if n == 0 {
            break;
        }
        let slice = &buf[..n];
        data.extend_from_slice(slice);
        md5_hasher.update(slice);
        sha256_hasher.update(slice);
    }

    let size = data.len() as u64;
    let meta_path = resolve_meta_path(data_dir, bucket, key, false)?;
    let meta = match read_sidecar(&meta_path, size) {
        Some(mut sidecar) => {
            sidecar.key = key.to_string();
            sidecar
        }
        None => {
            let last_modified = file_last_modified(&fs_meta);
            ObjectMeta {
                key: key.to_string(),
                size,
                etag: hex_encode(&md5_hasher.finalize()),
                sha256: hex_encode(&sha256_hasher.finalize()),
                last_modified,
                modified_unix: last_modified.timestamp(),
            }
        }
    };

    Ok((data, meta))
}

/// Deletes an object file and best-effort removes its `<object>.meta.json` sidecar file.
pub fn delete_object(data_dir: &Path, bucket: &str, key: &str) -> Result<(), StorageError> {
    let obj_path = resolve_object_path(data_dir, bucket, key, false)?;
    match fs::remove_file(&obj_path) {
        Ok(()) => {}
        Err(err) if err.kind() == io::ErrorKind::NotFound => return Err(StorageError::NotFound),
        Err(err) => return Err(StorageError::Io(err)),
    }

    if let Ok(meta_path) = resolve_meta_path(data_dir, bucket, key, false) {
        let _ = fs::remove_file(meta_path);
    }
    Ok(())
}

/// Lists objects in a bucket with optional `prefix`, `delimiter`, `max_keys`,
/// `continuation_token`, and `start_after` pagination.
/// Excludes `.meta.json` sidecars, `.tmp` temp files, and symlinks.
pub fn list_objects(
    data_dir: &Path,
    bucket: &str,
    opts: &ListOptions,
) -> Result<ListObjectsResult, StorageError> {
    validate_prefix(&opts.prefix)?;
    if opts.delimiter.contains('\0') {
        return Err(StorageError::InvalidPath(PathError::InvalidKey(
            "delimiter contains null byte",
        )));
    }

    let bucket_root = resolve_bucket_path(data_dir, bucket)?;
    let max_keys = if opts.max_keys == 0 || opts.max_keys > DEFAULT_MAX_KEYS {
        DEFAULT_MAX_KEYS
    } else {
        opts.max_keys
    };

    let mut all_objects = Vec::new();
    walk_objects(&bucket_root, &bucket_root, &opts.prefix, &mut all_objects)?;
    all_objects.sort_by(|a, b| a.key.cmp(&b.key));

    let marker = if !opts.continuation_token.is_empty() {
        opts.continuation_token.as_str()
    } else {
        opts.start_after.as_str()
    };

    enum Candidate {
        Prefix(String),
        Object(ObjectMeta),
    }

    impl Candidate {
        fn sort_key(&self) -> &str {
            match self {
                Candidate::Prefix(p) => p.as_str(),
                Candidate::Object(o) => o.key.as_str(),
            }
        }
    }

    let mut seen_prefixes = HashSet::new();
    let mut candidates = Vec::new();

    for obj in all_objects {
        if !opts.delimiter.is_empty() {
            let rest = obj
                .key
                .strip_prefix(&opts.prefix)
                .unwrap_or(obj.key.as_str());
            if let Some(idx) = rest.find(&opts.delimiter) {
                let end = idx + opts.delimiter.len();
                let common = format!("{}{}", opts.prefix, &rest[..end]);
                if !marker.is_empty() && common.as_str() <= marker {
                    continue;
                }
                if seen_prefixes.insert(common.clone()) {
                    candidates.push(Candidate::Prefix(common));
                }
                continue;
            }
        }
        if !marker.is_empty() && obj.key.as_str() <= marker {
            continue;
        }
        candidates.push(Candidate::Object(obj));
    }

    candidates.sort_by(|a, b| a.sort_key().cmp(b.sort_key()));

    let mut is_truncated = false;
    let mut next_continuation_token = String::new();
    if candidates.len() > max_keys {
        is_truncated = true;
        next_continuation_token = candidates[max_keys - 1].sort_key().to_string();
        candidates.truncate(max_keys);
    }

    let mut objects = Vec::new();
    let mut common_prefixes = Vec::new();
    for cand in candidates {
        match cand {
            Candidate::Prefix(p) => common_prefixes.push(p),
            Candidate::Object(o) => objects.push(o),
        }
    }

    Ok(ListObjectsResult {
        objects,
        common_prefixes,
        is_truncated,
        next_continuation_token,
    })
}

fn walk_objects(
    bucket_root: &Path,
    dir: &Path,
    prefix: &str,
    out: &mut Vec<ObjectMeta>,
) -> io::Result<()> {
    for entry in fs::read_dir(dir)? {
        let entry = entry?;
        let file_type = entry.file_type()?;
        if file_type.is_symlink() {
            continue;
        }

        let path = entry.path();
        if file_type.is_dir() {
            walk_objects(bucket_root, &path, prefix, out)?;
            continue;
        }
        if !file_type.is_file() {
            continue;
        }

        let file_name = entry.file_name();
        let name = file_name.to_string_lossy();
        if name.ends_with(SIDECAR_SUFFIX) || name.ends_with(TMP_SUFFIX) {
            continue;
        }

        let rel = match path.strip_prefix(bucket_root) {
            Ok(r) => r,
            Err(_) => continue,
        };
        let key = rel
            .components()
            .map(|c| c.as_os_str().to_string_lossy())
            .collect::<Vec<_>>()
            .join("/");
        if !prefix.is_empty() && !key.starts_with(prefix) {
            continue;
        }

        let fs_meta = entry.metadata()?;
        let meta_path = sidecar_path_for(&path);
        let meta = match read_sidecar(&meta_path, fs_meta.len()) {
            Some(mut sidecar) => {
                sidecar.key = key;
                sidecar
            }
            None => {
                let (etag, sha256) = compute_file_hashes(&path)?;
                let last_modified = file_last_modified(&fs_meta);
                ObjectMeta {
                    key,
                    size: fs_meta.len(),
                    etag,
                    sha256,
                    last_modified,
                    modified_unix: last_modified.timestamp(),
                }
            }
        };
        out.push(meta);
    }
    Ok(())
}

fn atomic_write<F>(dest: &Path, write_fn: F) -> io::Result<()>
where
    F: FnOnce(&mut File) -> io::Result<()>,
{
    let parent = dest
        .parent()
        .ok_or_else(|| io::Error::new(io::ErrorKind::InvalidInput, "destination has no parent"))?;
    let file_name = dest
        .file_name()
        .ok_or_else(|| io::Error::new(io::ErrorKind::InvalidInput, "destination has no filename"))?
        .to_string_lossy();
    let seq = TMP_SEQ.fetch_add(1, Ordering::Relaxed);
    let pid = std::process::id();
    let tmp_path: PathBuf = parent.join(format!(".{file_name}.{pid}.{seq}{TMP_SUFFIX}"));

    let result = (|| -> io::Result<()> {
        let mut file = File::create(&tmp_path)?;
        write_fn(&mut file)?;
        file.flush()?;
        file.sync_all()?;
        drop(file);
        fs::rename(&tmp_path, dest)?;
        Ok(())
    })();

    if result.is_err() {
        let _ = fs::remove_file(&tmp_path);
    }
    result
}

fn compute_file_hashes(path: &Path) -> io::Result<(String, String)> {
    let mut file = File::open(path)?;
    let mut md5_hasher = Md5::new();
    let mut sha256_hasher = Sha256::new();
    let mut buf = [0u8; CHUNK_SIZE];
    loop {
        let n = file.read(&mut buf)?;
        if n == 0 {
            break;
        }
        md5_hasher.update(&buf[..n]);
        sha256_hasher.update(&buf[..n]);
    }
    Ok((
        hex_encode(&md5_hasher.finalize()),
        hex_encode(&sha256_hasher.finalize()),
    ))
}

fn read_sidecar(path: &Path, expected_size: u64) -> Option<ObjectMeta> {
    let raw = fs::read(path).ok()?;
    let mut meta: ObjectMeta = serde_json::from_slice(&raw).ok()?;
    if meta.size != expected_size {
        return None;
    }
    if meta.etag.len() != 32 || !meta.etag.bytes().all(|b| b.is_ascii_hexdigit()) {
        return None;
    }
    if meta.sha256.len() != 64 || !meta.sha256.bytes().all(|b| b.is_ascii_hexdigit()) {
        return None;
    }
    meta.etag = meta.etag.to_ascii_lowercase();
    meta.sha256 = meta.sha256.to_ascii_lowercase();
    Some(meta)
}

fn file_last_modified(meta: &fs::Metadata) -> DateTime<Utc> {
    meta.modified()
        .ok()
        .map(DateTime::<Utc>::from)
        .unwrap_or_else(Utc::now)
}

fn hex_encode(bytes: &[u8]) -> String {
    const HEX: &[u8; 16] = b"0123456789abcdef";
    let mut out = String::with_capacity(bytes.len() * 2);
    for &b in bytes {
        out.push(HEX[(b >> 4) as usize] as char);
        out.push(HEX[(b & 0x0f) as usize] as char);
    }
    out
}
