#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."
export ILS_CLIP_REVIEW_MANUAL_RELEASE=1
go test -tags 'clip_asc_draft_metadata clip_review_manual_release' ./internal/service -run '^TestClipReviewManualRelease$' -count=1 -v -timeout 130s
