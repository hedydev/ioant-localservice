#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."
export ILS_CLIP_ASC_READONLY=1
go test -tags clip_asc_readonly_audit ./internal/service -run '^TestClipASCReadOnlyAudit$' -count=1 -v -timeout 120s
