#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."

printf '%s\n' '[1/5] Checking release UI module syntax'
node --input-type=module --check < web/js/release-ui.js
printf '%s\n' '[2/5] Checking release history module syntax'
node --input-type=module --check < web/js/releases.js
printf '%s\n' '[3/5] Checking build jobs module syntax'
node --input-type=module --check < web/js/build-jobs.js
printf '%s\n' '[4/5] Running complete Go test suite'
go test ./...
printf '%s\n' '[5/5] Verifying live ILS serves the iOS install actions'
python3 - <<'PY'
import json
from urllib.parse import urlsplit
from urllib.request import urlopen

base = "http://127.0.0.1:8787"
for path, required in (
    ("/js/release-ui.js", ("直接安装到 iPhone / iPad", "复制直装链接", "Mac 浏览器不能直接安装到手机", "下载 IPA（备用）")),
    ("/js/releases.js", ("copyInstallURL(button)", "handleCopyInstall(event)")),
    ("/js/build-jobs.js", ("copyInstallURL(copyInstallButton)",)),
):
    with urlopen(base + path, timeout=8) as response:
        body = response.read().decode("utf-8")
        if response.status != 200:
            raise SystemExit("LIVE_UI_HTTP_FAIL " + path)
    missing = [item for item in required if item not in body]
    if missing:
        raise SystemExit("LIVE_UI_MISSING " + path + " " + repr(missing))
    print("LIVE_UI_PASS " + path)

with urlopen(base + "/api/projects/ioant-clip/releases", timeout=8) as response:
    releases = json.loads(response.read().decode("utf-8"))
adhoc = [item for item in releases if item.get("platform") == "ios" and item.get("delivery") != "testflight"]
adhoc.sort(key=lambda item: item.get("created_at") or "", reverse=True)
if not adhoc:
    raise SystemExit("LIVE_IOS_ADHOC_RELEASE_MISSING")
release = adhoc[0]
install = release.get("install_url") or ""
ota = (release.get("ota") or {}).get("status")
if urlsplit(install).scheme != "itms-services" or ota != "synced":
    raise SystemExit("LIVE_IOS_INSTALL_NOT_READY")
print("LIVE_IOS_INSTALL_PASS version=%s build=%s ota=%s" % (
    release.get("version"), release.get("build"), ota
))
PY
