# KIO REST API Documentation

**KIO** (**Kinetic I/O — Keep It Offline**) by **AtlasCore Soft** exposes two HTTP REST listeners for external system integration:

- **S3-Compatible Object Storage REST API** (`--api-addr`, default `:9000`) — Path-style S3 XML and binary object storage API. Use this listener for primary external storage workloads, large uploads, byte-range reads, custom metadata, SHA-256 checksums, `HEAD` metadata checks, pagination, and S3 SDK compatibility.
- **Control, Health & Management REST API** (`--console-addr`, default `:9001`, disabled via `--no-console`) — JSON REST API for health probes, system status, offline Ed25519 license management, lightweight bucket/object operations, and Enterprise feature gating.

Machine-readable OpenAPI 3.0.3 specifications:
- [openapi-s3.yaml](./openapi-s3.yaml) — S3-Compatible REST API (`:9000`)
- [openapi-control.yaml](./openapi-control.yaml) — Control, Health & Management REST API (`:9001`)

---

## Table of Contents

1. [Listener Architecture & Comparison](#listener-architecture--comparison)
2. [Transport, Security, Authentication & Operational Constraints](#transport-security-authentication--operational-constraints)
3. [Input Validation Rules, Limits & Data Formats](#input-validation-rules-limits--data-formats)
4. [Part 1 — S3-Compatible REST API (`:9000`)](#part-1--s3-compatible-rest-api-9000)
5. [Part 2 — Control, Health & Management REST API (`:9001`)](#part-2--control-health--management-rest-api-9001)
6. [Part 3 — External System Integration Recipes](#part-3--external-system-integration-recipes)

---

## Listener Architecture & Comparison

| Capability | S3 API (`:9000`) | Control API (`:9001`) |
| --- | --- | --- |
| Primary purpose | Object storage for apps & SDKs | Probes, status, licensing, console UI |
| Response format | S3 XML (`application/xml`) & raw bytes | JSON (`application/json`) & raw bytes |
| Addressing style | Path-style (`/{bucket}/{key}`) | REST JSON (`/api/v1/...`, `/kio/...`) |
| Upload size limit | Unbounded (reads full request body) | `256 MiB` (returns `400 invalid_request` if exceeded) |
| Byte-range downloads (`Range` / `206`) | Supported (RFC 9110 single byte-range) | Not supported |
| Custom metadata (`X-Amz-Meta-*`) | Supported (lowercased, comma-joined) | Not supported |
| SHA-256 checksum (`x-amz-checksum-sha256`) | Returned on `PUT`, `GET`, `HEAD` | Not returned |
| Pagination (`max-keys`, `continuation-token`, `start-after`) | Supported | Not wired (returns first page up to 1,000 objects) |
| `CreateBucket` success status | `200 OK` + `Location: /{bucket}` | `201 Created` + JSON body |
| `DELETE` missing object | Idempotent `204 No Content` | `404 Not Found` (`object_not_found`) |
| `ETag` format | Quoted `"<md5>"` in headers & XML | Unquoted `<md5>` in JSON; quoted `"<md5>"` on `GET` download header |
| Dedicated `HEAD` metadata endpoints | Supported (`HEAD /{bucket}`, `HEAD /{bucket}/{key}`) | Not exposed as dedicated endpoints (Go `ServeMux` allows `HEAD` on `GET` routes) |
| Disable flag | Always active | Can be disabled with `--no-console` |

> **Counting Note:** `buckets_count` / `objects_count` in `GET /kio/api/v1/status` and `object_count` in `GET /api/v1/buckets` are computed via a single-page `ListObjectsV2` call (up to 1,000 objects per bucket). For exact counts on buckets with more than 1,000 objects, paginate via `GET /{bucket}` on `:9000`.

---

## Transport, Security, Authentication & Operational Constraints

- **TLS (Optional):** Native TLS 1.2+ is enabled on **both** listeners when both `--tls-cert` (`KIO_TLS_CERT`) and `--tls-key` (`KIO_TLS_KEY`) are supplied.
- **Timeouts & Shutdown:** Both HTTP servers enforce `ReadHeaderTimeout: 10s`. No `ReadTimeout` or `WriteTimeout` is applied at the server level. On `SIGINT` / `SIGTERM`, startup probes flip to `503` and in-flight requests drain for up to `10s`.
- **Authentication (Current Behavior):** Although `--root-user` (`KIO_ROOT_USER`) and `--root-password` (`KIO_ROOT_PASSWORD`) are required at startup, **neither `:9000` nor `:9001` currently enforces HTTP authentication or AWS SigV4 signature verification**. Any `Authorization` header sent to `:9000` is accepted without validation and automatically redacted as `[REDACTED]` in structured logs. When exposing KIO to external systems over untrusted networks, isolate it via private networking, mTLS, or an authenticating reverse proxy.
- **CORS:** KIO emits **no CORS headers**. It is intended for server-to-server REST integration and same-origin Console UI access. If calling KIO directly from an external browser origin, configure CORS on a reverse proxy.
- **Air-Gap / Zero Telemetry:** `--airgap=true` by default. KIO performs zero outbound network calls, including offline Ed25519 `.lic` verification.

---

## Input Validation Rules, Limits & Data Formats

### Bucket Name Rules
Enforced identically in both Go and the Rust storage engine:
- Length: **3 to 63** ASCII characters.
- Allowed characters: lowercase ASCII letters (`a-z`), digits (`0-9`), `.`, `-`.
- Must start and end with `[a-z0-9]`.
- Rejects `..`, `/`, `\`, `:`, and `\x00`.

### Object Key Rules
Enforced across Go HTTP handlers, Go storage validation, and the Rust storage engine:
- Must be non-empty; nested `/` path segments are supported (e.g., `docs/2026/report.pdf`).
- Rejects leading `/`, `\`, `:`, `\x00`.
- Rejects URL-encoded `%2e%2e` (case-insensitive), `%5c`, and `%00` at the HTTP layer.
- Rejects empty segments (`//`), `.`, `..`, and any symlink/canonical path escaping `<data_dir>/buckets`.

### Listing `prefix` and `delimiter` Rules
- `prefix`: Empty string allowed. Otherwise rejects `\x00`, `\`, `:`, leading `/`, `%2e%2e`, lone `/`, empty segments (`//`), `.`, and `..`. A single trailing `/` is allowed (e.g., `docs/`).
- `delimiter`: Must not contain `\x00`.

### Request Body Size Limits

| Endpoint | Limit | Error on Exceed |
| --- | --- | --- |
| `:9000` `PUT /{bucket}/{key}` | Unbounded | — |
| `:9001` `PUT /api/v1/buckets/{bucket}/objects/{key}` | `256 MiB` (`268,435,456` bytes) | `400 Bad Request` (`invalid_request`) |
| `:9001` `POST /api/v1/license/activate` | `1 MiB` (`1,048,576` bytes) | `400 Bad Request` (`invalid_request`) |
| `:9001` `POST /api/v1/buckets` | `4,096` bytes | `400 Bad Request` (`invalid_request`) |

### Checksums & Timestamps
- **MD5 (`ETag`):** Lowercase 32-character hex MD5 digest computed in 64 KiB streaming chunks. Quoted (`"<md5>"`) in S3 HTTP headers, S3 XML `<ETag>`, and `:9001` object download `ETag` header; **unquoted** in `:9001` JSON fields (`etag`).
- **SHA-256 (`x-amz-checksum-sha256`):** Lowercase 64-character hex SHA-256 digest returned on S3 `PUT`, `GET`, and `HEAD` object responses.
- **Timestamps:**
  - S3 XML bodies: `2006-01-02T15:04:05.000Z` (UTC)
  - S3 HTTP `Last-Modified` header: RFC 1123 (UTC)
  - Control API JSON bodies: RFC 3339 (UTC)

---

## Part 1 — S3-Compatible REST API (`:9000`)

All S3 routes use **path-style URLs** (`http://<host>:9000/{bucket}/{key}`). Virtual-hosted-style routing (`{bucket}.host`) is not used.

### S3 XML Error Contract

All non-`HEAD` errors return `Content-Type: application/xml`:

```xml
<?xml version="1.0" encoding="UTF-8"?>
<Error>
  <Code>NoSuchKey</Code>
  <Message>The specified key does not exist.</Message>
  <Resource>/demo-bucket/missing.txt</Resource>
</Error>
```

> **Note on `HEAD` errors:** Storage errors on `HEAD /{bucket}` and `HEAD /{bucket}/{key}` return the HTTP status code only with an empty body. (Path-traversal rejections caught before routing return `400 InvalidURI` XML.)

| HTTP Status | `<Code>` | When Returned |
| --- | --- | --- |
| `400` | `InvalidURI` | Path traversal or forbidden encoded sequences (`..`, `%2e%2e`, `\`, `%5c`, `\x00`, `%00`) |
| `400` | `InvalidBucketName` | Invalid bucket name on `CreateBucket` or `DeleteBucket` |
| `400` | `InvalidArgument` | Invalid bucket/key on other operations, invalid `prefix`, or negative/non-integer `max-keys` |
| `404` | `NoSuchBucket` | Referenced bucket does not exist |
| `404` | `NoSuchKey` | Referenced object does not exist (`GET` / `HEAD`) |
| `405` | `MethodNotAllowed` | Unsupported HTTP method on the resource |
| `409` | `BucketAlreadyOwnedByYou` | Bucket already exists on `CreateBucket` |
| `409` | `BucketNotEmpty` | Bucket still contains objects on `DeleteBucket` (`.meta.json` and `.tmp` files are ignored) |
| `416` | `InvalidRange` | Malformed, multi-range, out-of-bounds, or empty-object `Range` header (includes `Content-Range: bytes */<total>`) |
| `500` | `InternalError` | Storage, read, or I/O failure |

---

### S3 Endpoints

#### 1. `GET /` — ListBuckets

Returns all buckets in S3 XML format.

- **Request:** No query parameters, headers, or body required.
- **Success:** `200 OK`, `Content-Type: application/xml`

```xml
<?xml version="1.0" encoding="UTF-8"?>
<ListAllMyBucketsResult xmlns="http://s3.amazonaws.com/doc/2006-03-01/">
  <Owner>
    <ID>kio-owner</ID>
    <DisplayName>kio</DisplayName>
  </Owner>
  <Buckets>
    <Bucket>
      <Name>demo-bucket</Name>
      <CreationDate>2026-12-24T10:00:00.000Z</CreationDate>
    </Bucket>
  </Buckets>
</ListAllMyBucketsResult>
```

- **Errors:** `405 MethodNotAllowed`, `500 InternalError`.

```bash
curl -s http://localhost:9000/
```

---

#### 2. `PUT /{bucket}` (also `PUT /{bucket}/`) — CreateBucket

Creates a new bucket.

- **Path Parameters:** `bucket` (valid bucket name, 3–63 chars).
- **Request Body:** Ignored.
- **Success:** `200 OK`, empty body, response header `Location: /{bucket}`.
- **Errors:** `400 InvalidURI`, `400 InvalidBucketName`, `409 BucketAlreadyOwnedByYou`, `500 InternalError`.

```bash
curl -i -X PUT http://localhost:9000/demo-bucket
```

---

#### 3. `HEAD /{bucket}` (also `HEAD /{bucket}/`) — HeadBucket

Checks whether a bucket exists.

- **Path Parameters:** `bucket`.
- **Success:** `200 OK`, empty body.
- **Errors:** `400` (empty body for `InvalidArgument`, XML for `InvalidURI`), `404` (empty body), `500` (empty body).

```bash
curl -I http://localhost:9000/demo-bucket
```

---

#### 4. `DELETE /{bucket}` (also `DELETE /{bucket}/`) — DeleteBucket

Deletes an empty bucket. Internal sidecar `.meta.json` and `.tmp` files are ignored when checking emptiness.

- **Path Parameters:** `bucket`.
- **Success:** `204 No Content`, empty body.
- **Errors:** `400 InvalidURI`, `400 InvalidBucketName`, `404 NoSuchBucket`, `409 BucketNotEmpty`, `500 InternalError`.

```bash
curl -i -X DELETE http://localhost:9000/demo-bucket
```

---

#### 5. `GET /{bucket}` (also `GET /{bucket}/`) — ListObjectsV2

Lists objects and common prefixes inside a bucket.

- **Path Parameters:** `bucket`.
- **Query Parameters:**

| Parameter | Type | Default | Description |
| --- | --- | --- | --- |
| `list-type` | string | *(optional)* | Standard S3 clients send `2`. Any `GET /{bucket}` routes to `ListObjectsV2`. |
| `prefix` | string | `""` | Filter keys starting with `prefix` (validated; trailing `/` allowed). |
| `delimiter` | string | `""` | Group keys into `<CommonPrefixes>` using this delimiter (e.g., `/`). Must not contain `\x00`. |
| `max-keys` | integer | `1000` | Non-negative integer. Values `0` or `> 1000` are clamped to `1000` by the storage engine while `<MaxKeys>` in XML echoes the parsed integer. |
| `continuation-token` | string | `""` | Resume listing strictly after this key/prefix. Takes precedence over `start-after`. |
| `start-after` | string | `""` | Start listing strictly after this key/prefix. Ignored if `continuation-token` is non-empty. |

- **Success:** `200 OK`, `Content-Type: application/xml`

```xml
<?xml version="1.0" encoding="UTF-8"?>
<ListBucketResult xmlns="http://s3.amazonaws.com/doc/2006-03-01/">
  <Name>demo-bucket</Name>
  <Prefix>docs/</Prefix>
  <Delimiter>/</Delimiter>
  <KeyCount>2</KeyCount>
  <MaxKeys>1000</MaxKeys>
  <IsTruncated>false</IsTruncated>
  <Contents>
    <Key>docs/sample.txt</Key>
    <LastModified>2026-12-24T10:00:00.000Z</LastModified>
    <ETag>"d41d8cd98f00b204e9800998ecf8427e"</ETag>
    <Size>19</Size>
    <StorageClass>STANDARD</StorageClass>
  </Contents>
  <CommonPrefixes>
    <Prefix>docs/2026/</Prefix>
  </CommonPrefixes>
</ListBucketResult>
```

*(Optional elements `<Delimiter>`, `<ContinuationToken>`, `<NextContinuationToken>`, and `<StartAfter>` are omitted when empty.)*

- **Errors:** `400 InvalidURI`, `400 InvalidArgument`, `404 NoSuchBucket`, `500 InternalError`.

```bash
curl -s "http://localhost:9000/demo-bucket?list-type=2&prefix=docs/&delimiter=/&max-keys=100"
```

---

#### 6. `PUT /{bucket}/{key}` — PutObject

Uploads or overwrites an object atomically (`.tmp -> sync_all -> rename` in the Rust engine). Empty (0-byte) objects are permitted.

- **Path Parameters:** `bucket`, `key` (supports nested `/` segments).
- **Request Headers:**
  - `Content-Type` *(optional)* — Stored with object; defaults to `application/octet-stream`.
  - `X-Amz-Meta-<name>` *(optional, repeatable)* — Stored lowercased in the object's `.meta.json` sidecar; multiple values for the same header are joined with `,`.
- **Request Body:** Raw binary object bytes (no explicit server-side cap).
- **Success:** `200 OK`, empty body.
  - Response Headers:
    - `ETag: "<32-char-lowercase-md5>"`
    - `x-amz-checksum-sha256: <64-char-lowercase-sha256>` *(omitted only if empty)*
- **Errors:** `400 InvalidURI`, `400 InvalidArgument`, `404 NoSuchBucket`, `500 InternalError`.

```bash
curl -i -X PUT http://localhost:9000/demo-bucket/docs/sample.txt \
  -H "Content-Type: text/plain" \
  -H "X-Amz-Meta-Author: AtlasCore" \
  --data-binary "0123456789hello-kio"
```

---

#### 7. `GET /{bucket}/{key}` — GetObject

Downloads an object in full or as a single RFC 9110 byte range.

- **Path Parameters:** `bucket`, `key`.
- **Request Headers:**
  - `Range` *(optional)* — Single byte-range only:
    - `bytes=<start>-<end>` (if `end >= totalLen`, clamped to `totalLen - 1`)
    - `bytes=<start>-` (open-ended to EOF)
    - `bytes=-<suffix>` (last `suffix` bytes; if `suffix >= totalLen`, returns full object)
    - Multi-range headers containing `,` and any range request on a 0-byte object are rejected with `416 InvalidRange`.
- **Success (Full):** `200 OK`, raw object bytes.
  - Response Headers:
    - `Content-Type: <stored or application/octet-stream>`
    - `Accept-Ranges: bytes`
    - `ETag: "<32-char-md5>"`
    - `Last-Modified: <RFC 1123 UTC>`
    - `x-amz-checksum-sha256: <64-char-sha256>` *(omitted only if empty)*
    - `x-amz-meta-<key>: <value>` *(for each stored user metadata entry)*
    - `Content-Length: <total_bytes>`
- **Success (Partial Range):** `206 Partial Content`, sliced bytes.
  - Same headers as above plus `Content-Range: bytes <start>-<end>/<total_bytes>` and `Content-Length: <slice_len>`.
- **Errors:** `400 InvalidURI`, `400 InvalidArgument`, `404 NoSuchBucket`, `404 NoSuchKey`, `416 InvalidRange` (includes `Content-Range: bytes */<total_bytes>`), `500 InternalError`.

```bash
# Full download
curl -i http://localhost:9000/demo-bucket/docs/sample.txt

# Partial byte-range download (bytes 0..9)
curl -i http://localhost:9000/demo-bucket/docs/sample.txt -H "Range: bytes=0-9"
```

---

#### 8. `HEAD /{bucket}/{key}` — HeadObject

Retrieves object metadata and checksum headers without downloading the body.

- **Path Parameters:** `bucket`, `key`.
- **Success:** `200 OK`, empty body.
  - Response Headers: `Content-Type`, `Accept-Ranges: bytes`, `ETag`, `Last-Modified`, `x-amz-checksum-sha256`, `x-amz-meta-*`, `Content-Length`.
- **Errors:** `400` / `404` / `500` (empty body for store errors).

```bash
curl -I http://localhost:9000/demo-bucket/docs/sample.txt
```

---

#### 9. `DELETE /{bucket}/{key}` — DeleteObject

Deletes an object and its sidecar metadata. **Idempotent:** returns `204 No Content` even if the object does not exist, provided the bucket exists.

- **Path Parameters:** `bucket`, `key`.
- **Success:** `204 No Content`, empty body.
- **Errors:** `400 InvalidURI`, `400 InvalidArgument`, `404 NoSuchBucket`, `500 InternalError`.

```bash
curl -i -X DELETE http://localhost:9000/demo-bucket/docs/sample.txt
```

---

## Part 2 — Control, Health & Management REST API (`:9001`)

The `:9001` listener uses Go 1.22+ `http.ServeMux` method-scoped routing:
- Requests with an unsupported HTTP method on a registered path return `405 Method Not Allowed` with an `Allow` header.
- `GET` routes also match `HEAD`.
- Health probes, system status, and the Enterprise paywall seam live under `/kio/...`. License and Console bucket/object endpoints live under `/api/v1/...`.
- Unknown subpaths under `/kio/` or `/api/` return `404 Not Found` with JSON `{"error":"not_found"}` (never SPA `index.html`).
- All other unmatched routes fall back to the embedded React Console SPA (`index.html`).

### Control API JSON Error Contract

Standard error payload (`Content-Type: application/json`):

```json
{
  "error": "bucket_not_found",
  "message": "Bucket not found."
}
```

*(Note: `storage_unavailable` and catch-all `not_found` omit the `message` field.)*

| HTTP Status | `error` | When Returned |
| --- | --- | --- |
| `400` | `invalid_path` | Invalid bucket name, invalid object key, or path traversal |
| `400` | `invalid_request` | Malformed JSON body or request body exceeds endpoint size limit |
| `400` | `invalid_license` | Bad license JSON, unsupported `version`, invalid Ed25519 signature, missing required claims, or expired license |
| `402` | `enterprise_feature_required` | Enterprise-gated feature requested without an active license granting it |
| `404` | `bucket_not_found` | Referenced bucket does not exist |
| `404` | `object_not_found` | Referenced object does not exist (`GET` / `DELETE`) |
| `404` | `not_found` | Unknown path under `/kio/` or `/api/` |
| `405` | *(plain text / `Allow` header)* | Method not allowed by Go `ServeMux` |
| `409` | `bucket_exists` | Bucket already exists on `POST /api/v1/buckets` |
| `409` | `bucket_not_empty` | Deleting a non-empty bucket |
| `500` | `internal_error` | Unexpected storage or I/O error |
| `500` | `license_persist_failed` | License activated in memory, but failed to persist atomically to `--license-file` |
| `503` | `storage_unavailable` | Storage backend not initialized |
| `503` | `license_manager_unavailable` | License manager not configured |

---

### Health Probe Endpoints

#### 1. `GET /kio/health/startup`

Reports whether server initialization has finished.

- **`200 OK`:** `{"status":"ok"}`
- **`503 Service Unavailable`:** `{"status":"starting"}` (during boot or graceful shutdown)

```bash
curl -i http://localhost:9001/kio/health/startup
```

#### 2. `GET /kio/health/live`

Process liveness probe. Performs **zero disk I/O**.

- **`200 OK`:** `{"status":"ok"}`

```bash
curl -i http://localhost:9001/kio/health/live
```

#### 3. `GET /kio/health/ready`

Verifies that `--data-dir` is writable (creates and removes a temporary `.kio-ready-*` file) and that `<data_dir>/kio.db` exists and is not a directory. Internal OS paths are never exposed in responses.

- **`200 OK`:** `{"status":"ok"}`
- **`503 Service Unavailable`:**
  - `{"status":"not_ready","reason":"storage_unavailable"}` (`data_dir` not writable)
  - `{"status":"not_ready","reason":"metadata_unavailable"}` (`kio.db` missing or inaccessible)

```bash
curl -i http://localhost:9001/kio/health/ready
```

---

### System Status Endpoint

#### 4. `GET /kio/api/v1/status`

Returns server metadata, active edition, listener configuration, air-gap flag, and storage counts.

- **`200 OK` (`application/json`):**

```json
{
  "product": "KIO",
  "vendor": "AtlasCore Soft",
  "edition": "community",
  "version": "0.1.0",
  "airgap": true,
  "storage_path": "./data",
  "api_addr": ":9000",
  "console_addr": ":9001",
  "buckets_count": 0,
  "objects_count": 0
}
```

```bash
curl -s http://localhost:9001/kio/api/v1/status
```

---

### License Management Endpoints

#### 5. `GET /api/v1/license`

Inspects the active tier, enabled feature list, and verified license claims.

- **`200 OK` (`application/json`) — Community / no active license:**

```json
{
  "tier": "community",
  "edition": "community",
  "active": false,
  "features": [],
  "claims": null
}
```

- **`200 OK` (`application/json`) — Active Enterprise license:**

```json
{
  "tier": "enterprise",
  "edition": "enterprise",
  "active": true,
  "features": ["audit_logs", "kms"],
  "claims": {
    "license_id": "lic-001",
    "customer": "Acme Corp",
    "product": "kio",
    "tier": "enterprise",
    "features": ["audit_logs", "kms"],
    "issued_at": "2026-12-21T12:00:00Z",
    "expires_at": "2027-12-21T12:00:00Z",
    "max_nodes": 3,
    "max_storage_bytes": 1099511627776
  }
}
```

*(In `claims`, `license_id`, `customer`, `product`, `issued_at`, `max_nodes`, and `max_storage_bytes` are omitted when empty/zero.)*

```bash
curl -s http://localhost:9001/api/v1/license
```

#### 6. `POST /api/v1/license/activate`

Verifies an offline Ed25519-signed `.lic` file and activates it atomically in memory without restart. If `--license-file` (`KIO_LICENSE_FILE`) is configured, the license is also persisted atomically with mode `0600`.

- **Max Request Body:** `1 MiB` (`1,048,576` bytes).
- **Accepted Request Body Formats:**
  1. **Raw signed `.lic` envelope:**
     ```json
     {
       "version": 1,
       "payload": "<base64-encoded claims JSON>",
       "signature": "<base64-encoded 64-byte Ed25519 signature>"
     }
     ```
  2. **Wrapped JSON string (used by Console UI):**
     ```json
     {
       "license": "{\"version\":1,\"payload\":\"...\",\"signature\":\"...\"}"
     }
     ```
- **Verification Rules:** `version == 1`, valid base64 `payload` and 64-byte Ed25519 `signature`, signature verified over decoded raw `payload` bytes, non-empty `tier`, non-zero future `expires_at`.
- **`200 OK`:** Returns the same JSON schema as `GET /api/v1/license`.
- **Errors:** `400 invalid_request`, `400 invalid_license`, `500 license_persist_failed`, `503 license_manager_unavailable`.

```bash
curl -i -X POST http://localhost:9001/api/v1/license/activate \
  -H "Content-Type: application/json" \
  --data-binary @/path/to/kio.lic
```

---

### Console Bucket & Object Browser Endpoints

#### 7. `GET /api/v1/buckets`

Lists buckets with creation timestamp (RFC 3339) and object count.

- **`200 OK` (`application/json`):**

```json
{
  "buckets": [
    {
      "name": "demo-bucket",
      "creation_date": "2026-12-24T10:00:00Z",
      "object_count": 3
    }
  ]
}
```

- **Errors:** `500 internal_error`, `503 storage_unavailable`.

```bash
curl -s http://localhost:9001/api/v1/buckets
```

#### 8. `POST /api/v1/buckets`

Creates a new bucket. Leading/trailing whitespace in `name` is trimmed.

- **Max Request Body:** `4,096` bytes.
- **Request Body (`application/json`):**

```json
{
  "name": "demo-bucket"
}
```

- **`201 Created` (`application/json`):**

```json
{
  "name": "demo-bucket",
  "created": true
}
```

- **Errors:** `400 invalid_request`, `400 invalid_path`, `409 bucket_exists`, `500 internal_error`, `503 storage_unavailable`.

```bash
curl -i -X POST http://localhost:9001/api/v1/buckets \
  -H "Content-Type: application/json" \
  -d '{"name":"demo-bucket"}'
```

#### 9. `DELETE /api/v1/buckets/{bucket}`

Deletes an empty bucket.

- **Path Parameters:** `bucket`.
- **`204 No Content`:** Empty body.
- **Errors:** `400 invalid_path`, `404 bucket_not_found`, `409 bucket_not_empty`, `500 internal_error`, `503 storage_unavailable`.

```bash
curl -i -X DELETE http://localhost:9001/api/v1/buckets/demo-bucket
```

#### 10. `GET /api/v1/buckets/{bucket}/objects`

Lists objects inside a bucket (first page, up to 1,000 entries). Note that `content_type` is omitted from list items when not loaded from object sidecars.

- **Path Parameters:** `bucket`.
- **Query Parameters:**
  - `prefix` *(string, optional)*
  - `delimiter` *(string, optional)*
- **`200 OK` (`application/json`):**

```json
{
  "objects": [
    {
      "key": "docs/sample.txt",
      "size": 19,
      "last_modified": "2026-12-24T10:00:00Z",
      "etag": "d41d8cd98f00b204e9800998ecf8427e"
    }
  ],
  "common_prefixes": [],
  "is_truncated": false
}
```

- **Errors:** `400 invalid_path`, `404 bucket_not_found`, `500 internal_error`, `503 storage_unavailable`.

```bash
curl -s "http://localhost:9001/api/v1/buckets/demo-bucket/objects?prefix=docs/&delimiter=/"
```

#### 11. `PUT /api/v1/buckets/{bucket}/objects/{key}`

Uploads or overwrites an object (`{key}` accepts multi-segment `/` paths). Does **not** extract `X-Amz-Meta-*` headers.

- **Path Parameters:** `bucket`, `key` (wildcard multi-segment path, URL-unescaped, traversal-checked).
- **Request Headers:** `Content-Type` *(optional; defaults to `application/octet-stream`)*.
- **Max Request Body:** `256 MiB` (`268,435,456` bytes). Exceeding this limit returns `400 invalid_request`.
- **`200 OK` (`application/json`):**

```json
{
  "key": "docs/sample.txt",
  "size": 19,
  "last_modified": "2026-12-24T10:00:00Z",
  "etag": "d41d8cd98f00b204e9800998ecf8427e",
  "content_type": "text/plain"
}
```

*(Note: `etag` in JSON is unquoted.)*

- **Errors:** `400 invalid_path`, `400 invalid_request`, `404 bucket_not_found`, `500 internal_error`, `503 storage_unavailable`.

```bash
curl -i -X PUT http://localhost:9001/api/v1/buckets/demo-bucket/objects/docs/sample.txt \
  -H "Content-Type: text/plain" \
  --data-binary "0123456789hello-kio"
```

#### 12. `GET /api/v1/buckets/{bucket}/objects/{key}`

Downloads an object in full as a file attachment. Does **not** support `Range` requests (use `:9000` for partial reads).

- **Path Parameters:** `bucket`, `key` (wildcard multi-segment path).
- **`200 OK`:** Raw object bytes.
  - Response Headers:
    - `Content-Type: <stored or application/octet-stream>`
    - `ETag: "<32-char-md5>"` *(quoted)*
    - `Content-Disposition: attachment; filename="<sanitized-basename>"`
    - `Content-Length: <bytes>`
- **Errors:** `400 invalid_path`, `404 bucket_not_found`, `404 object_not_found`, `500 internal_error`, `503 storage_unavailable`.

```bash
curl -OJ http://localhost:9001/api/v1/buckets/demo-bucket/objects/docs/sample.txt
```

#### 13. `DELETE /api/v1/buckets/{bucket}/objects/{key}`

Deletes an object. Unlike the S3 API on `:9000`, returns `404 object_not_found` if the object does not exist.

- **Path Parameters:** `bucket`, `key` (wildcard multi-segment path).
- **`204 No Content`:** Empty body.
- **Errors:** `400 invalid_path`, `404 bucket_not_found`, `404 object_not_found`, `500 internal_error`, `503 storage_unavailable`.

```bash
curl -i -X DELETE http://localhost:9001/api/v1/buckets/demo-bucket/objects/docs/sample.txt
```

---

### Enterprise Feature Gate Seam

#### 14. `* /kio/api/v1/enterprise/{feature}`

Matches **all HTTP methods**. Checks whether the active, unexpired license grants `{feature}` (normalized to lowercase and trimmed).

Common feature identifiers: `audit_logs`, `sso`, `object_lock`, `webhooks`, `kms`, `replication`.

- **`200 OK`** (only when licensed with `{feature}`):

```json
{
  "feature": "audit_logs",
  "enabled": true
}
```

- **`402 Payment Required`** (Community edition or license lacking `{feature}`):

```json
{
  "error": "enterprise_feature_required",
  "feature": "kms",
  "current_tier": "community",
  "message": "Upgrade to KIO Enterprise by AtlasCore Soft",
  "upgrade_url": "/console/license"
}
```

```bash
curl -i http://localhost:9001/kio/api/v1/enterprise/kms
```

---

## Part 3 — External System Integration Recipes

### Python (`boto3`)

```python
import boto3
from botocore.config import Config

s3 = boto3.client(
    "s3",
    endpoint_url="http://localhost:9000",
    aws_access_key_id="kioadmin",
    aws_secret_access_key="change-me-strong-password",
    region_name="us-east-1",
    config=Config(s3={"addressing_style": "path"}),
)

s3.create_bucket(Bucket="app-data")
s3.put_object(
    Bucket="app-data",
    Key="reports/daily.json",
    Body=b'{"ok":true}',
    ContentType="application/json",
    Metadata={"source": "billing-service"},
)

resp = s3.list_objects_v2(Bucket="app-data", Prefix="reports/")
for obj in resp.get("Contents", []):
    print(obj["Key"], obj["Size"], obj["ETag"])
```

### Node.js (`@aws-sdk/client-s3`)

```js
import { S3Client, PutObjectCommand, GetObjectCommand } from "@aws-sdk/client-s3";

const s3 = new S3Client({
  endpoint: "http://localhost:9000",
  region: "us-east-1",
  forcePathStyle: true,
  credentials: {
    accessKeyId: "kioadmin",
    secretAccessKey: "change-me-strong-password",
  },
});

await s3.send(new PutObjectCommand({
  Bucket: "app-data",
  Key: "reports/daily.json",
  Body: JSON.stringify({ ok: true }),
  ContentType: "application/json",
  Metadata: { source: "billing-service" },
}));

const out = await s3.send(new GetObjectCommand({
  Bucket: "app-data",
  Key: "reports/daily.json",
}));
console.log(await out.Body.transformToString());
```

### AWS CLI

```bash
export AWS_ACCESS_KEY_ID=kioadmin
export AWS_SECRET_ACCESS_KEY=change-me-strong-password
export AWS_DEFAULT_REGION=us-east-1

aws --endpoint-url http://localhost:9000 s3 mb s3://app-data
aws --endpoint-url http://localhost:9000 s3 cp ./file.bin s3://app-data/uploads/file.bin
aws --endpoint-url http://localhost:9000 s3 ls s3://app-data/uploads/
```

### Direct REST Pagination Loop (`requests` + XML)

```python
import xml.etree.ElementTree as ET
import requests

BASE_S3 = "http://localhost:9000"
BASE_CTRL = "http://localhost:9001"
NS = {"s3": "http://s3.amazonaws.com/doc/2006-03-01/"}

# 1. Verify readiness on Control API
ready = requests.get(f"{BASE_CTRL}/kio/health/ready", timeout=5)
ready.raise_for_status()

# 2. Paginate all objects in a bucket via ListObjectsV2
def list_all_keys(bucket: str, prefix: str = "") -> list[str]:
    keys: list[str] = []
    token: str | None = None
    while True:
        params = {"list-type": "2", "max-keys": "1000"}
        if prefix:
            params["prefix"] = prefix
        if token:
            params["continuation-token"] = token

        r = requests.get(f"{BASE_S3}/{bucket}", params=params, timeout=15)
        r.raise_for_status()
        root = ET.fromstring(r.content)

        for item in root.findall("s3:Contents", NS):
            key = item.findtext("s3:Key", default="", namespaces=NS)
            if key:
                keys.append(key)

        is_truncated = root.findtext("s3:IsTruncated", default="false", namespaces=NS) == "true"
        next_token = root.findtext("s3:NextContinuationToken", default="", namespaces=NS)
        if not is_truncated or not next_token:
            break
        token = next_token
    return keys
```

### Kubernetes Probes

```yaml
startupProbe:
  httpGet:
    path: /kio/health/startup
    port: 9001
  failureThreshold: 30
  periodSeconds: 2
livenessProbe:
  httpGet:
    path: /kio/health/live
    port: 9001
  periodSeconds: 10
readinessProbe:
  httpGet:
    path: /kio/health/ready
    port: 9001
  periodSeconds: 5
```
