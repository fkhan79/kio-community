# KIO — Kinetic I/O (Keep It Offline)

**KIO** (**Kinetic I/O — Keep It Offline**) by **AtlasCore** is a single-binary, zero-telemetry, air-gapped-by-default S3-compatible object storage server. No Docker is required for local development, building, or running.

## Architecture

| Layer | Path | Technology |
| --- | --- | --- |
| Storage Engine | `/engine` | Rust (`edition = "2024"`) `staticlib` (`kio-engine`), atomic `.tmp -> sync_all -> rename` writes, streaming MD5/SHA-256 hashing, strict path sanitization, `catch_unwind` C ABI (`engine/kio_engine.h`) |
| Server & API | `/cmd/kio`, `/internal` | Go (`go 1.24+`, `CGO_ENABLED=1`) serving path-style S3 REST API (`:9000`) and Control API + embedded UI (`:9001`) |
| Embedded Console | `/web` | React 19 + TypeScript + Vite 6 + Tailwind CSS v4 + Lucide icons, compiled to `web/dist` and embedded via `//go:embed all:dist` |
| Licensing | `/internal/license` | Offline Ed25519 `.lic` verification (no outbound network calls); defaults cleanly to `community` tier |

Private Enterprise features live in a separate repository and plug in only via Go build tags.

---

## REST API Documentation

For external systems integrating with KIO over REST:

- [docs/REST_API.md](docs/REST_API.md) — Complete REST API Integration Guide & Reference (`:9000` S3 API & `:9001` Control API)
- [docs/openapi-s3.yaml](docs/openapi-s3.yaml) — OpenAPI 3.0.3 specification for the S3-Compatible REST API (`:9000`)
- [docs/openapi-control.yaml](docs/openapi-control.yaml) — OpenAPI 3.0.3 specification for the Control, Health & Management REST API (`:9001`)

---

## Prerequisites

Install these tools on your build machine (no Docker needed):

### Linux (Ubuntu / Debian) & WSL2

```bash
sudo apt-get update
sudo apt-get install -y build-essential pkg-config curl git
```

- **Rust stable** (`>= 1.85` for `edition = "2024"`): `curl --proto '=https' --tlsv1.2 -sSf https://sh.rustup.rs | sh`
- **Go `1.24+`**: <https://go.dev/dl/>
- **Node.js `22+`** (includes `npm`): <https://nodejs.org/> or via `nvm`

### macOS (Apple Silicon & Intel)

```bash
xcode-select --install
```

- **Rust stable** (`>= 1.85`): `curl --proto '=https' --tlsv1.2 -sSf https://sh.rustup.rs | sh`
- **Go `1.24+`**: `brew install go`
- **Node.js `22+`**: `brew install node@22`

### Windows

- **Option A — WSL2 Ubuntu (Recommended for development, testing & `-race`)**: follow the Linux instructions above inside WSL2. Your Windows browser can reach `http://localhost:9001` directly.
- **Option B — Native Windows PowerShell**:
  1. **MinGW-w64 GCC** on `PATH` (required by Go CGo on Windows; e.g., via MSYS2 `pacman -S mingw-w64-ucrt-x86_64-gcc` or WinLibs).
  2. **Rust GNU target** (so the Rust `staticlib` links cleanly with MinGW GCC):
     ```powershell
     rustup target add x86_64-pc-windows-gnu
     ```
  3. **Go `1.24+`**: <https://go.dev/dl/>
  4. **Node.js `22+`**: <https://nodejs.org/>

Verify your toolchain before building:

```bash
rustc --version
cargo --version
go version
node --version
npm --version
gcc --version
```

---

## Compiling KIO

### Option 1: Automated Build Scripts (Recommended)

**Linux / macOS / WSL2**

```bash
# Community edition (default version 0.1.0)
bash scripts/build.sh community 0.1.0
# Output: ./dist/kio

```

**Windows (PowerShell)**

```powershell
# Community edition
./scripts/build.ps1 -Edition community -Version 0.1.0
# Output: .\dist\kio.exe

```

Both scripts automatically build the web UI into `web/dist`, compile the Rust `kio-engine` release `staticlib` (`panic = "abort"`, `lto = true`), and link the final Go binary with `CGO_ENABLED=1`.

---

### Option 2: Manual 3-Step Build

If you prefer running each step directly:

#### Linux & macOS

```bash
# 1. Build embedded React Console UI -> web/dist
cd web
npm ci --no-audit --no-fund
npm run build
cd ..

# 2. Build Rust storage engine staticlib -> engine/target/release/libkio_engine.a
cargo build --manifest-path engine/Cargo.toml --release

# 3. Build single Go binary with CGo enabled -> dist/kio
mkdir -p dist
CGO_ENABLED=1 go build -trimpath -ldflags "-s -w -X main.Version=0.1.0" -o dist/kio ./cmd/kio
```

#### Windows (PowerShell)

```powershell
# 1. Build embedded React Console UI -> web/dist
Push-Location web
npm ci --no-audit --no-fund
npm run build
Pop-Location

# 2. Build Rust storage engine staticlib (GNU target for MinGW CGo)
cargo build --manifest-path engine/Cargo.toml --release --target x86_64-pc-windows-gnu

# 3. Build single Go binary with CGo enabled -> dist/kio.exe
$env:CGO_ENABLED = "1"
New-Item -ItemType Directory -Force -Path dist | Out-Null
go build -trimpath -ldflags "-s -w -X main.Version=0.1.0" -o dist/kio.exe ./cmd/kio
```

> **Note:** `internal/storage/cgo_engine.go` requires `CGO_ENABLED=1` and links against `engine/target/release/libkio_engine.a` (or `engine/target/x86_64-pc-windows-gnu/release/libkio_engine.a` on Windows). Compiling with `CGO_ENABLED=0` succeeds using the `!cgo` stub, which returns an error at runtime.

---

## Full Walkthrough: Build, Run & Verify

### 1. Build the Binary

On Linux / macOS / WSL2:

```bash
bash scripts/build.sh community 0.1.0
```

On Windows PowerShell:

```powershell
./scripts/build.ps1 -Edition community -Version 0.1.0
```

### 2. Start KIO

`--root-user` and `--root-password` (or `KIO_ROOT_USER` / `KIO_ROOT_PASSWORD`) are **required** — KIO refuses to start without them.

**Linux / macOS / WSL2**

```bash
./dist/kio \
  --data-dir ./kio-data \
  --api-addr :9000 \
  --console-addr :9001 \
  --root-user kioadmin \
  --root-password 'change-me-strong-password'
```

**Windows (PowerShell)**

```powershell
.\dist\kio.exe `
  --data-dir .\kio-data `
  --api-addr :9000 `
  --console-addr :9001 `
  --root-user kioadmin `
  --root-password "change-me-strong-password"
```

You should see structured JSON logs confirming both listeners are active with secrets redacted:

```json
{"level":"INFO","msg":"server.console_listening","addr":"[::]:9001","tls":false,"base_path":"/","edition":"community"}
{"level":"INFO","msg":"server.s3_listening","addr":"[::]:9000","tls":false,"version":"0.1.0","config":{"data_dir":"./kio-data","api_addr":":9000","console_addr":":9001","root_user":"[REDACTED]","root_password":"[REDACTED]","log_level":"info","log_format":"json","license_configured":false,"no_console":false,"console_base_path":"/","tls_enabled":false,"airgap":true}}
```

**Optional: Enable Native TLS (TLS 1.2+)**

Pass both `--tls-cert` and `--tls-key` together:

```bash
./dist/kio \
  --data-dir ./kio-data \
  --root-user kioadmin \
  --root-password 'change-me-strong-password' \
  --tls-cert /path/to/cert.pem \
  --tls-key /path/to/key.pem
```

**Optional: Pre-load an Enterprise License & Run Headless**

```bash
./dist/kio \
  --data-dir ./kio-data \
  --root-user kioadmin \
  --root-password 'change-me-strong-password' \
  --license-file /path/to/kio.lic \
  --no-console
```

### 3. Verify Health & Status Endpoints (`:9001`)

```bash
curl -i http://localhost:9001/kio/health/startup
curl -i http://localhost:9001/kio/health/live
curl -i http://localhost:9001/kio/health/ready
curl -s http://localhost:9001/kio/api/v1/status
```

Expected response for health probes: `HTTP/1.1 200 OK` with `{"status":"ok"}`.

### 4. Open the Embedded Console UI

Navigate to **<http://localhost:9001>** in your browser:

- **Overview (`/`)**: Storage path, readiness probe indicator (polled every 10s), bucket/object counts, S3 endpoint, air-gap status, and tier badge (`COMMUNITY` or `ENTERPRISE`).
- **Buckets (`/buckets` & `/buckets/:name`)**: Create/delete buckets, filter by prefix, drag-and-drop file upload, download, and delete objects.
- **License (`/license`)**: Shows active tier, organization, license ID, expiry, and enabled features; drag-and-drop a `.lic` file or paste signed JSON to activate offline via `POST /api/v1/license/activate`.
- **Enterprise Modules**: Audit Logs, SSO/OIDC, Object Lock, and Webhooks are gated by `<FeatureGate>` on Community edition with an upgrade CTA linking to `/license`.
- **Theme Toggle**: Sun/Moon button in the top bar switches between dark and light mode (`localStorage`-persisted).

### 5. Exercise the Path-Style S3 API (`:9000`)

```bash
# Create bucket
curl -i -X PUT http://localhost:9000/demo-bucket

# List buckets (S3 XML)
curl -s http://localhost:9000/

# Upload object with Content-Type and custom metadata
echo -n "0123456789hello-kio" > /tmp/sample.txt
curl -i -X PUT http://localhost:9000/demo-bucket/docs/sample.txt \
  -H "Content-Type: text/plain" \
  -H "X-Amz-Meta-Author: AtlasCore" \
  --data-binary @/tmp/sample.txt

# Head object (ETag, SHA-256 checksum, Content-Type, x-amz-meta-*)
curl -I http://localhost:9000/demo-bucket/docs/sample.txt

# Download full object
curl -s http://localhost:9000/demo-bucket/docs/sample.txt && echo

# Partial byte-range download (HTTP 206 Partial Content)
curl -i http://localhost:9000/demo-bucket/docs/sample.txt -H "Range: bytes=0-9"

# ListObjectsV2 with prefix and delimiter
curl -s "http://localhost:9000/demo-bucket?list-type=2&prefix=docs/&delimiter=/"

# Delete object (HTTP 204) and empty bucket (HTTP 204)
curl -i -X DELETE http://localhost:9000/demo-bucket/docs/sample.txt
curl -i -X DELETE http://localhost:9000/demo-bucket
rm -f /tmp/sample.txt
```

### 6. Check / Activate Offline License via API (`:9001`)

```bash
# Inspect current license status
curl -s http://localhost:9001/api/v1/license

# Activate an offline Ed25519 .lic file (JSON envelope)
curl -i -X POST http://localhost:9001/api/v1/license/activate \
  -H "Content-Type: application/json" \
  --data-binary @/path/to/kio.lic
```

### 7. Graceful Shutdown

Press `Ctrl+C` (`SIGINT`) or send `SIGTERM`. KIO marks the startup probe unhealthy, drains active requests within a 10-second timeout, and exits cleanly with status `0`:

```json
{"level":"INFO","msg":"server.shutdown_started","signal":"terminated"}
{"level":"INFO","msg":"server.shutdown_completed"}
```

---

## Configuration Reference

Precedence order: **CLI flag > `KIO_*` environment variable > safe default**.

| CLI Flag | Env Variable | Default | Notes |
| --- | --- | --- | --- |
| `--data-dir` | `KIO_DATA_DIR` | `./data` | Root directory for buckets, `.meta.json` sidecars, and `kio.db` |
| `--api-addr` | `KIO_API_ADDR` | `:9000` | Path-style S3 REST API listen address |
| `--console-addr` | `KIO_CONSOLE_ADDR` | `:9001` | Control API, health probes, and embedded SPA listen address |
| `--root-user` | `KIO_ROOT_USER` | *(required)* | Root access username (redacted in logs) |
| `--root-password` | `KIO_ROOT_PASSWORD` | *(required)* | Root access password (redacted in logs) |
| `--log-level` | `KIO_LOG_LEVEL` | `info` | `debug`, `info`, `warn`/`warning`, `error` |
| `--log-format` | `KIO_LOG_FORMAT` | `json` | `json` or `text` |
| `--license-file` | `KIO_LICENSE_FILE` | *(empty)* | Path to offline Ed25519 `.lic` file; also persistence target on activation |
| `--no-console` | `KIO_NO_CONSOLE` | `false` | Disable the `:9001` Console/Admin HTTP server |
| `--console-base-path` | `KIO_CONSOLE_BASE_PATH` | `/` | Mount path for the embedded SPA (e.g. `/console`) |
| `--tls-cert` | `KIO_TLS_CERT` | *(empty)* | PEM certificate path (must be paired with `--tls-key`) |
| `--tls-key` | `KIO_TLS_KEY` | *(empty)* | PEM private key path (must be paired with `--tls-cert`) |
| `--airgap` | `KIO_AIRGAP` | `true` | Enforce air-gapped zero-telemetry mode |

---

## Running Tests & Frontend Dev Mode

### Test Suites

Run on Linux / macOS / WSL2:

```bash
# Rust storage engine unit tests (6 tests)
cargo test --manifest-path engine/Cargo.toml

# Build Rust release staticlib (required before Go CGo tests)
cargo build --manifest-path engine/Cargo.toml --release

# Go tests with race detector
CGO_ENABLED=1 go vet ./...
CGO_ENABLED=1 go test -race ./...

# React / Vitest unit tests
npm --prefix web install --no-audit --no-fund
npm --prefix web test -- --run
npm --prefix web run build
```

### Frontend Hot-Reload Dev Mode

Start the KIO backend on `:9001`, then run Vite on `:5173` (which proxies `/kio` and `/api` to `http://localhost:9001`):

```bash
npm --prefix web run dev
```

---

## Security & Hygiene

- **Zero telemetry**: Air-gapped by default (`--airgap=true`); no outbound phone-home calls.
- **Path traversal protection**: Both Go and Rust reject `..`, `%2e%2e`, backslashes, null bytes, drive prefixes, empty/dot segments, and symlink escapes.
- **FFI safety**: Every `extern "C"` function wraps execution in `std::panic::catch_unwind` and returns explicit integer status codes (`0 = OK`, `1 = NotFound`, `2 = InvalidPath`, `3 = IOError`, `4 = Panic`). Every returned `KioBuffer` is freed via `defer C.kio_free_buffer(...)`.
- **Log redaction**: `slog` redacts passwords, root user, access/secret keys, tokens, and `Authorization` headers automatically.
- **Paywall seam**: Locked Enterprise API routes return HTTP `402 Payment Required` with JSON `{ "error": "enterprise_feature_required", "feature": "<name>", "current_tier": "<tier>", "message": "Upgrade to KIO Enterprise by AtlasCore Soft", "upgrade_url": "/console/license" }`.
- **No secrets committed**: `.gitignore` excludes `*.lic`, `*.key`, `*.pem`, `.env*`, `data/`, `*.db`, `*.tmp`, `dist/`, `engine/target/`, `web/dist/`, and `web/node_modules/`.
