use std::ffi::OsString;
use std::fs;
use std::io;
use std::path::{Component, Path, PathBuf};

#[derive(Debug, Clone, PartialEq, Eq)]
pub enum PathError {
    InvalidBucket(&'static str),
    InvalidKey(&'static str),
    TraversalDetected,
    NotFound,
    Io(String),
}

impl From<io::Error> for PathError {
    fn from(err: io::Error) -> Self {
        PathError::Io(err.to_string())
    }
}

/// Validates that `data_dir` is non-empty and contains no null bytes.
pub fn validate_data_dir(data_dir: &Path) -> Result<(), PathError> {
    let raw = data_dir
        .to_str()
        .ok_or(PathError::InvalidKey("data_dir must be valid UTF-8"))?;
    if raw.is_empty() {
        return Err(PathError::InvalidKey("data_dir must not be empty"));
    }
    if raw.contains('\0') {
        return Err(PathError::InvalidKey("data_dir contains null byte"));
    }
    Ok(())
}

/// Validates an S3 bucket name strictly to prevent traversal and unsafe filenames.
pub fn validate_bucket(bucket: &str) -> Result<(), PathError> {
    if bucket.len() < 3 || bucket.len() > 63 {
        return Err(PathError::InvalidBucket("bucket length must be 3..=63"));
    }
    if bucket.contains('\0')
        || bucket.contains('/')
        || bucket.contains('\\')
        || bucket.contains(':')
        || bucket.contains("..")
    {
        return Err(PathError::InvalidBucket("bucket contains forbidden characters"));
    }
    let bytes = bucket.as_bytes();
    if !bytes[0].is_ascii_lowercase() && !bytes[0].is_ascii_digit() {
        return Err(PathError::InvalidBucket("bucket must start with lowercase alphanumeric"));
    }
    let last = bytes[bytes.len() - 1];
    if !last.is_ascii_lowercase() && !last.is_ascii_digit() {
        return Err(PathError::InvalidBucket("bucket must end with lowercase alphanumeric"));
    }
    for b in bytes {
        if !(b.is_ascii_lowercase() || b.is_ascii_digit() || *b == b'.' || *b == b'-') {
            return Err(PathError::InvalidBucket("bucket contains invalid character"));
        }
    }
    Ok(())
}

/// Validates an S3 object key strictly to prevent directory traversal on POSIX and Windows.
pub fn validate_key(key: &str) -> Result<(), PathError> {
    if key.is_empty() {
        return Err(PathError::InvalidKey("key must not be empty"));
    }
    if key.contains('\0') {
        return Err(PathError::InvalidKey("key contains null byte"));
    }
    if key.contains('\\') {
        return Err(PathError::InvalidKey("key contains backslash"));
    }
    if key.starts_with('/') {
        return Err(PathError::InvalidKey("key must not start with slash"));
    }
    if key.contains(':') {
        return Err(PathError::InvalidKey("key must not contain colon"));
    }
    let lower = key.to_ascii_lowercase();
    if lower.contains("%2e%2e") {
        return Err(PathError::TraversalDetected);
    }
    for segment in key.split('/') {
        if segment.is_empty() || segment == "." || segment == ".." {
            return Err(PathError::InvalidKey("key contains empty or relative segment"));
        }
    }
    for comp in Path::new(key).components() {
        match comp {
            Component::Normal(_) => {}
            _ => return Err(PathError::TraversalDetected),
        }
    }
    Ok(())
}

/// Validates an S3 listing prefix. Allows empty string and a single optional trailing `/`.
pub fn validate_prefix(prefix: &str) -> Result<(), PathError> {
    if prefix.is_empty() {
        return Ok(());
    }
    if prefix.contains('\0') {
        return Err(PathError::InvalidKey("prefix contains null byte"));
    }
    if prefix.contains('\\') {
        return Err(PathError::InvalidKey("prefix contains backslash"));
    }
    if prefix.starts_with('/') {
        return Err(PathError::InvalidKey("prefix must not start with slash"));
    }
    if prefix.contains(':') {
        return Err(PathError::InvalidKey("prefix must not contain colon"));
    }
    let lower = prefix.to_ascii_lowercase();
    if lower.contains("%2e%2e") {
        return Err(PathError::TraversalDetected);
    }
    let trimmed = prefix.strip_suffix('/').unwrap_or(prefix);
    if trimmed.is_empty() {
        return Err(PathError::InvalidKey("prefix must not be only slash"));
    }
    for segment in trimmed.split('/') {
        if segment.is_empty() || segment == "." || segment == ".." {
            return Err(PathError::InvalidKey("prefix contains empty or relative segment"));
        }
    }
    for comp in Path::new(trimmed).components() {
        match comp {
            Component::Normal(_) => {}
            _ => return Err(PathError::TraversalDetected),
        }
    }
    Ok(())
}

/// Resolves `<data_dir>/buckets/<bucket>` with canonical root confinement.
pub fn resolve_bucket_path(data_dir: &Path, bucket: &str) -> Result<PathBuf, PathError> {
    validate_data_dir(data_dir)?;
    validate_bucket(bucket)?;

    let root = data_dir.join("buckets");
    if !root.exists() {
        return Err(PathError::NotFound);
    }
    let canon_root = fs::canonicalize(&root)?;
    let bucket_path = root.join(bucket);
    if !bucket_path.exists() {
        return Err(PathError::NotFound);
    }
    let canon_bucket = fs::canonicalize(&bucket_path)?;
    if !canon_bucket.starts_with(&canon_root) {
        return Err(PathError::TraversalDetected);
    }
    if !canon_bucket.is_dir() {
        return Err(PathError::NotFound);
    }
    Ok(canon_bucket)
}

/// Resolves `<data_dir>/buckets/<bucket>/<key>` with canonical root confinement.
pub fn resolve_object_path(
    data_dir: &Path,
    bucket: &str,
    key: &str,
    create_parents: bool,
) -> Result<PathBuf, PathError> {
    validate_data_dir(data_dir)?;
    let root = data_dir.join("buckets");
    resolve_confined_path(&root, bucket, key, "", create_parents)
}

/// Resolves `<data_dir>/buckets/<bucket>/<key>.meta.json` alongside the object
/// with canonical root confinement.
pub fn resolve_meta_path(
    data_dir: &Path,
    bucket: &str,
    key: &str,
    create_parents: bool,
) -> Result<PathBuf, PathError> {
    validate_data_dir(data_dir)?;
    let root = data_dir.join("buckets");
    resolve_confined_path(&root, bucket, key, ".meta.json", create_parents)
}

/// Computes the sidecar metadata path `<object>.meta.json` for an existing object path.
pub fn sidecar_path_for(object_path: &Path) -> PathBuf {
    let mut name = OsString::from(object_path.file_name().unwrap_or_default());
    name.push(".meta.json");
    object_path.with_file_name(name)
}

fn resolve_confined_path(
    root: &Path,
    bucket: &str,
    key: &str,
    suffix: &str,
    create_parents: bool,
) -> Result<PathBuf, PathError> {
    validate_bucket(bucket)?;
    validate_key(key)?;

    if create_parents {
        fs::create_dir_all(root)?;
    } else if !root.exists() {
        let mut fallback = root.join(bucket);
        for seg in key.split('/') {
            fallback.push(seg);
        }
        if !suffix.is_empty() {
            append_suffix(&mut fallback, suffix)?;
        }
        return Ok(fallback);
    }

    let canon_root = fs::canonicalize(root)?;
    let mut target = root.join(bucket);
    for seg in key.split('/') {
        target.push(seg);
    }
    if !suffix.is_empty() {
        append_suffix(&mut target, suffix)?;
    }

    let parent = target.parent().ok_or(PathError::TraversalDetected)?;
    if create_parents {
        fs::create_dir_all(parent)?;
    }

    if parent.exists() {
        let canon_parent = fs::canonicalize(parent)?;
        if !canon_parent.starts_with(&canon_root) {
            return Err(PathError::TraversalDetected);
        }
        let file_name = target
            .file_name()
            .ok_or(PathError::InvalidKey("missing file name"))?;
        Ok(canon_parent.join(file_name))
    } else {
        Ok(target)
    }
}

fn append_suffix(path: &mut PathBuf, suffix: &str) -> Result<(), PathError> {
    let name = path
        .file_name()
        .ok_or(PathError::InvalidKey("missing file name"))?
        .to_string_lossy()
        .to_string();
    path.set_file_name(format!("{name}{suffix}"));
    Ok(())
}
