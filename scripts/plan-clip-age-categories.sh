#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."
export ILS_CLIP_AGE_CATEGORIES=1
unset ILS_CLIP_AGE_APPLY
go test -tags clip_age_categories ./internal/service -run '^TestClipAgeCategories$' -count=1 -v -timeout 135s
