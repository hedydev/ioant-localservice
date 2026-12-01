#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."
export PYTHONDONTWRITEBYTECODE=1
for path in web/js/build-profiles.js web/js/build-jobs.js web/js/build-actions.js; do node --check "$path"; done
go test ./internal/service -run 'TestStoreCandidate' -count=1 -v
go test ./...
tmp="$(mktemp -d)"
trap 'rm -rf -- "$tmp"' EXIT
go build -o "$tmp/localservice" ./cmd/localservice
echo ILS_STORE_CANDIDATE_CONTRACT_PASS
