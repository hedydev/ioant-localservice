#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."
ILS_CLIP_LAUNCH_READONLY=1 go test -tags clip_launch_readonly ./internal/service -run '^TestClipLaunchReadOnly$' -count=1 -v -timeout 150s
