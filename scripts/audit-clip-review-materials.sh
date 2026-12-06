#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."
export ILS_CLIP_REVIEW_MATERIALS=1
go test -tags clip_review_materials ./internal/service -run '^TestClipReviewMaterials$' -count=1 -v -timeout 160s
