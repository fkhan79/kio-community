---
name: kio-rust-engine
description: Build, modify, or test the Rust kio-engine storage crate and its C ABI header (engine/kio_engine.h). Use when editing .rs files, C FFI bindings, atomic writes, hashing, or disk encryption. Do NOT use for React UI or pure Go HTTP routing.
---

# KIO Rust Storage Engine Protocol

1. **Atomic Writes:** Write incoming bytes to a `.tmp` file in the same directory as the destination, `sync_all()`, then atomically rename into place. Clean up `.tmp` on any error.
2. **Hashing & Integrity:** Compute MD5 (for S3 `ETag`) and SHA-256 during streaming writes without buffering full objects in RAM.
3. **Path Safety:** Canonicalize and reject any bucket or object key containing `..`, null bytes, or absolute path prefixes to prevent directory traversal.
4. **C ABI Safety:**
   - Every `extern "C"` function must return explicit status codes and never unwind/panic across the FFI boundary (wrap with `std::panic::catch_unwind`).
   - Pair every heap allocation returned to Go with a `kio_free_buffer` call.
5. **Verification:** Run `cargo test --manifest-path engine/Cargo.toml` after changes.