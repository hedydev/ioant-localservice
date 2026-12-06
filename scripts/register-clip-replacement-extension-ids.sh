#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."
export ILS_CLIP_REPLACEMENT_EXTENSION_IDS=1
go test -tags clip_replacement_extension_ids ./internal/service -run '^TestClipReplacementExtensionIDs$' -count=1 -v -timeout 190s
