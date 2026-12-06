#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."
export ILS_CLIP_INTERNAL_UPLOAD=macos
go test -tags clip_internal_testflight_operator ./internal/service -run '^TestClipInternalTestFlightUpload$' -count=1 -v -timeout 1000s
