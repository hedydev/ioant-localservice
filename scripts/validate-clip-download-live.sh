#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."
go test ./...
echo 'BASELINE_COMPLETE_HTTP'
if ! python3 scripts/check-clip-public-download.py; then
  echo 'BASELINE_HTTP_FAILED (continue to apply the browser fix)'
fi
python3 scripts/restart-local-ils.py
echo 'UPDATED_COMPLETE_HTTP'
python3 scripts/check-clip-public-download.py
node scripts/check-clip-download-browser.mjs
