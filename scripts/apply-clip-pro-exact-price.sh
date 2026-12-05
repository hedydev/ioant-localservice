#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."
ILS_CLIP_PRO_EXACT_PRICE=1 ILS_CLIP_PRO_PRICE_APPLY=1 go test -tags clip_pro_price ./internal/service -run '^TestClipProExactPrice$' -count=1 -v -timeout 125s
