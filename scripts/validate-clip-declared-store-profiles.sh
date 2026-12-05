#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."
go test ./internal/service -run 'TestStoreCandidate|TestProjectSigning|TestProfilesFromProjectManifest' -count=1 -v
ILS_CLIP_DECLARED_STORE_GATE=1 go test -tags clip_store_profile_gate ./internal/service -run '^TestClipDeclaredStoreProfiles$' -count=1 -v -timeout 370s
