#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."
node --check web/js/apple-signing-inventory.js
node --check web/js/apple-global.js
node --check web/js/apple-profile-batch.js
node --check web/js/apple-project-signing.js
go test ./internal/service -run 'TestSigning(Asset|Certificate|Inventory)|TestProvisioning|TestProjectSigning|TestAppleCertificate' -count=1 -v
go test ./...
tmp="$(mktemp -d)"
trap 'rm -rf -- "$tmp"' EXIT
go build -o "$tmp/localservice" ./cmd/localservice
echo ILS_SIGNING_INVENTORY_REGRESSION_PASS
