#!/usr/bin/env bash
set -euo pipefail

EDITION="${1:-community}"
VERSION="${2:-0.1.0}"
if [[ "$EDITION" != "community" ]]; then
  echo "Usage: $0 [community] [version]" >&2
  exit 1
fi

echo "==> Building web UI..."
(cd web && { { [ -x node_modules/.bin/tsc ] && [ -x node_modules/.bin/vite ]; } || npm ci --no-audit --no-fund; } && npm run build)

echo "==> Building Rust kio-engine (release)..."
cargo build --manifest-path engine/Cargo.toml --release

echo "==> Building Go binary (CGO_ENABLED=1, edition=$EDITION, version=$VERSION)..."
mkdir -p dist
CGO_ENABLED=1 go build -trimpath -ldflags "-s -w -X main.Version=${VERSION}" -o dist/kio ./cmd/kio

echo "==> Done: dist/kio ($EDITION $VERSION)"
