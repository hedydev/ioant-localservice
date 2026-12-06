#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."
export ILS_CLIP_ICON_READBACK=1
go test -tags clip_icon_readback ./internal/service -run '^TestClipIconReadback$' -count=1 -v -timeout 130s
