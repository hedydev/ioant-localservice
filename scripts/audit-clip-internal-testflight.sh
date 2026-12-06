#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."
export ILS_CLIP_INTERNAL_READBACK=1
go test -tags clip_internal_testflight_operator ./internal/service -run '^TestClipInternalTestFlightReadback$' -count=1 -v -timeout 140s
