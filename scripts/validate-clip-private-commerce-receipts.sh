#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."
go test ./internal/service -run 'TestStoreCandidate|TestProfilesFromProjectManifest' -count=1 -v
ILS_CLIP_EXISTING_RECEIPTS=1 go test -tags clip_private_commerce_receipts ./internal/service -run '^TestClipExistingPrivateCommerceReceipts$' -count=1 -v -timeout 60s
