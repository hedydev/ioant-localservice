#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."
ILS_CLIP_TERRITORY_AVAILABILITY=1 ILS_CLIP_TERRITORY_APPLY=1 go test -tags clip_territory_availability ./internal/service -run '^TestClipTerritoryAvailability$' -count=1 -v -timeout 125s
