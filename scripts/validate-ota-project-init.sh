#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."
go test ./internal/service -run 'TestOTA(ProjectDirectory|FinalizeRemoteCommand)' -count=1 -v
go test ./...
go build ./cmd/localservice
