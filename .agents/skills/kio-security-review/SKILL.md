---
name: kio-security-review
description: Audit KIO diffs for security, privacy, FFI memory leaks, SigV4 flaws, path traversal, or accidental leaks of private Enterprise code or keys. Use when asked to review code, inspect diffs, or verify release readiness.
---

# KIO Security & Privacy Review Checklist

- [ ] No directory traversal (`../`, URL-encoded `%2e%2e`, backslashes on Windows) possible in bucket or key handling.
- [ ] No panics crossing Rust → Go CGo boundary; all allocated C buffers freed.
- [ ] No hardcoded credentials, Ed25519 private keys, or outbound network/telemetry calls.
- [ ] SigV4 checks enforce clock-skew bounds (±15 min) and constant-time signature comparison (`hmac.Equal`).
- [ ] Error responses never leak stack traces, OS file paths, or secret material.
Report findings as `CRITICAL | HIGH | MEDIUM | LOW` with exact file:line references.