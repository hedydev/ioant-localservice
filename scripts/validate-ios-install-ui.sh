#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."

printf '%s\n' '[1/4] Checking release UI module syntax'
node --input-type=module --check < web/js/release-ui.js
printf '%s\n' '[2/4] Checking release history module syntax'
node --input-type=module --check < web/js/releases.js
printf '%s\n' '[3/4] Checking build jobs module syntax'
node --input-type=module --check < web/js/build-jobs.js
printf '%s\n' '[4/4] Running complete Go test suite'
go test ./...
