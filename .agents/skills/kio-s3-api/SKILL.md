---
name: kio-s3-api
description: Implement or modify KIO's S3-compatible REST API handlers, XML responses, Control API endpoints, and Go config/logging/health packages. Use when editing Go files under internal/api, internal/config, or internal/health. Do NOT use for Rust engine internals or React styling.
---

# KIO Go S3 & Control API Protocol

1. **Routing:** Use path-style S3 routing (`/{bucket}/{key}`) on `:9000` and Control API + embedded UI on `:9001`.
2. **S3 Compatibility:** Return valid S3 XML with `xmlns="http://s3.amazonaws.com/doc/2006-03-01/"` and centralized `WriteS3Error(w, code, message, resource, status)`.
3. **Structured Logging:** Use Go `log/slog` with stable event names (`object.put_completed`) and redact all access keys, secret keys, and Authorization headers via `slog.LogValuer`.
4. **Health Probes:** Keep `/kio/health/live` free of disk I/O; check data-dir writability and `kio.db` inside `/kio/health/ready`.
5. **Paywall Seam:** Gate Enterprise-only hooks behind `FeatureRegistry` interfaces whose Community defaults return HTTP `402 Payment Required`.