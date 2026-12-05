#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."
export ILS_CLIP_DRAFT_METADATA=1 ILS_CLIP_STORE_LINKS=1
export ILS_CLIP_DRAFT_PLAN_DIGEST=062b2b8fce8d95ac13dd3c9d935b94150d67a4ca919182cc48a1745ef687ea67
go test -tags clip_asc_draft_metadata ./internal/service -run '^TestClipASCDraftMetadata$' -count=1 -v -timeout 270s
