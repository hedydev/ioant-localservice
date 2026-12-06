#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."
export ILS_CLIP_REVIEW_NOTES_APPLY=1
go test -tags clip_review_notes_apply ./internal/service -run '^TestClipReviewNotesApply$' -count=1 -v -timeout 120s
