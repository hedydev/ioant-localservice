#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."
go test ./internal/service ./web -run 'TestPublicPackage' -count=1 -v
go test ./...
tmp="$(mktemp -d)"
trap 'rm -rf -- "$tmp"' EXIT
go build -o "$tmp/localservice" ./cmd/localservice
echo ILS_PUBLIC_PACKAGE_DOWNLOAD_VALIDATED
