#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."
export ILS_CLIP_REVIEW_COPYRIGHT=1
go test -tags 'clip_asc_draft_metadata clip_review_copyright' ./internal/service -run '^TestClipReviewCopyright$' -count=1 -v -timeout 130s
