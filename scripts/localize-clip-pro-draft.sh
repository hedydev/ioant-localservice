#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."
export ILS_CLIP_PRO_DRAFT=1 ILS_CLIP_PRO_LOCALIZE=1
go test -tags clip_pro_draft ./internal/service -run '^TestClipProDraft$' -count=1 -v -timeout 120s
