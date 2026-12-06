#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."
# Xcode re-creates bundle provisioning profiles during Mac packaging.
# The 603 controlled local exports proved that inherited 077 makes those
# packaged files 0600. Limit this correction to the Mac upload wrapper.
# The existing private job directory and explicit 0600 logs are unchanged.
umask 022
export ILS_CLIP_INTERNAL_UPLOAD=macos
go test -tags clip_internal_testflight_operator ./internal/service -run '^TestClipInternalTestFlightUpload$' -count=1 -v -timeout 1000s
