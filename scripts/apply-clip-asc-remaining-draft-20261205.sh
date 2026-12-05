#!/bin/bash
# Reconciled plan after Apple auto-created platform localization records.
set -euo pipefail
cd "$(dirname "$0")/.."
export ILS_CLIP_DRAFT_METADATA=1
export ILS_CLIP_DRAFT_PLAN_DIGEST=8e8f13faab47d80aca82b8c13c4fb7e3b1b51b9798cae8b5a975f02b97dedc20
go test -tags clip_asc_draft_metadata ./internal/service -run '^TestClipASCDraftMetadata$' -count=1 -v -timeout 270s
