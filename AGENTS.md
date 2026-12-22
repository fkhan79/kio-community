# KIO (AtlasCore Soft) — Workspace Rules

## Architecture & Boundaries
- `/engine`: Rust crate `kio-engine` (atomic disk writes, MD5/SHA-256 hashing, AES-256-GCM encryption). Exports a C ABI defined in `/engine/kio_engine.h` and compiles as a `staticlib`.
- `/cmd/kio` and `/internal`: Go server exposing S3 REST API (`:9000`) and Control API + embedded React UI (`:9001`).
- `/web`: React + TypeScript + Vite + Tailwind SPA compiled to `/web/dist` and embedded into Go via `//go:embed`.
- Private Enterprise code lives in a separate repository (`atlascoresoft/kio-private`) and plugs in only via Go build tags (`-tags enterprise`). NEVER put Enterprise implementation code or private signing keys in this repo.

## Hard Rules
1. Never modify `/engine/kio_engine.h` without updating both Rust `extern "C"` exports and Go CGo wrappers in the same change.
2. Zero telemetry / no outbound phone-home network calls (`--airgap=true` by default).
3. Config precedence: CLI flag > Environment variable > Safe default.
4. Locked Enterprise API routes must return HTTP `402 Payment Required` with JSON `{ "error": "enterprise_feature_required", "feature": "<name>" }`.
5. No Docker required for local development or single-binary builds.
6. Never commit secrets, `.lic` files, or Ed25519 private keys.
7. Use WSL for development and testing.

## Verification Commands
- Rust: `cargo test --manifest-path engine/Cargo.toml`
- Go: `go test ./...`
- Windows build: `./scripts/build.ps1 -Edition community`
- Linux/macOS build: `bash scripts/build.sh community`