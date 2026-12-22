# Kinetic I/O- Keep It Offline

**A fast, single-binary, S3-compatible object storage server by AtlasCore Soft.**

KIO combines a **Rust** storage engine (`kio-engine`), a **Go** S3 API & Control server, and an embedded **React + Vite + Tailwind** web dashboard into a single executable with zero external runtime dependencies—no Docker, no separate database, and no Node.js required in production.

---

## Key Features

### Community Edition (Free & Open)
* **Single-Binary Deployment:** Download or build once, run anywhere on Windows, Linux, or macOS.
* **S3-Compatible REST API (`:9000`):** Path-style routing compatible with `aws s3`, `mc`, and standard S3 SDKs (`CreateBucket`, `ListBuckets`, `HeadBucket`, `DeleteBucket`, `PutObject`, `GetObject`, `HeadObject`, `DeleteObject`, `ListObjectsV2`, and Range requests).
* **Rust Storage Engine (`kio-engine`):** Atomic writes (`.tmp` → `fsync` → rename), streaming MD5 (`ETag`) & SHA-256 hashing, and strict path-traversal protection.
* **Embedded Modern Dashboard (`:9001`):** User-friendly web console built into the binary via `//go:embed` with bucket browsing, drag-and-drop uploads, and license management.
* **Privacy & Air-Gap First:** Zero telemetry and no outbound network calls by default (`--airgap=true`).
* **Observability Built-In:** Structured JSON logging (`log/slog`) with automatic secret redaction, plus `/kio/health/startup`, `/kio/health/live`, and `/kio/health/ready` probes.
* **Native TLS:** Optional `--tls-cert` and `--tls-key` flags for HTTPS on both ports.

### Enterprise Edition (Licensed Add-On)
Enterprise modules live in a separate private repository and unlock via offline, Ed25519-signed `.lic` files (air-gap friendly):
* **Immutable Audit Trail** & SIEM export (`audit_logs`)
* **SSO / OIDC / SAML** integration (`sso_oidc`)
* **Object Lock (WORM Compliance)** & versioning (`object_lock`)
* **External KMS Encryption** (`sse_kms`)
* **Lifecycle Expiration Policies** (`lifecycle`)
* **HMAC-Signed Event Webhooks** (`webhooks`)
* **Multi-Node Clustering & Replication** (`replication`)

> Note: Locked Enterprise endpoints return HTTP `402 Payment Required` on the Community edition.

---

## Quick Start

### 1. Run from Binary
Download the latest binary for your OS from the **Releases** page (Coming Soon), verify the SHA-256 checksum, and run:

**Linux / macOS**
```bash
./kio-community-linux-amd64 \
  --data-dir ./data \
  --root-user kioadmin \
  --root-password change-me-strong-password
