#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."
export ILS_CLIP_DRAFT_METADATA=1 ILS_CLIP_STORE_LINKS=1
unset ILS_CLIP_DRAFT_PLAN_DIGEST
go test -tags clip_asc_draft_metadata ./internal/service -run '^TestClipASCDraftMetadata$' -count=1 -v -timeout 270s
