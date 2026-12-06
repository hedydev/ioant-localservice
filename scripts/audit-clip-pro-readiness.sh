#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."
export ILS_CLIP_PRO_READINESS_AUDIT=1
go test -tags clip_pro_readiness_audit ./internal/service -run '^TestClipProReadinessAudit$' -count=1 -v -timeout 150s
