#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."
go test -tags clip_testflight_audit ./internal/service -run '^TestClipTestFlightReadOnlyAudit$' -count=1 -v -timeout 150s
