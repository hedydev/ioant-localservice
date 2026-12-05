#!/bin/bash
# Exact reviewed draft-only plan; no submission, build upload or commercial settings.
set -euo pipefail
cd "$(dirname "$0")/.."
export ILS_CLIP_DRAFT_METADATA=1
export ILS_CLIP_DRAFT_PLAN_DIGEST=fc5fbef40cc7493fb2b65a0043641f2da260ca0db2c0e7b440163e716ced7c94
go test -tags clip_asc_draft_metadata ./internal/service -run '^TestClipASCDraftMetadata$' -count=1 -v -timeout 270s
