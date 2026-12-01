#!/usr/bin/env python3
"""Read-only ILS iOS delivery audit; no tokens, UDIDs, or private configuration."""
import json
import urllib.request
import urllib.parse
import plistlib

base = "http://127.0.0.1:8787"
def get(path):
    with urllib.request.urlopen(base + path, timeout=10) as response:
        return json.load(response)

def check_manifest(install):
    manifest = urllib.parse.parse_qs(urllib.parse.urlsplit(install).query).get("url", [""])[0]
    if urllib.parse.urlsplit(manifest).scheme != "https":
        return "not_https"
    try:
        with urllib.request.urlopen(manifest, timeout=12) as response:
            doc = plistlib.loads(response.read(1024*1024))
        assets = doc["items"][0]["assets"]
        ipa = next(a["url"] for a in assets if a["kind"] == "software-package")
        if urllib.parse.urlsplit(ipa).scheme != "https":
            return "ipa_not_https"
        with urllib.request.urlopen(urllib.request.Request(ipa, method="HEAD"), timeout=12) as response:
            return "manifest_ok_ipa_http_" + str(response.status)
    except Exception as exc:
        return type(exc).__name__ + (":" + str(exc.code) if hasattr(exc,"code") else "")

for project in get("/api/projects"):
    ident = project["id"]
    records = get("/api/projects/" + urllib.parse.quote(ident, safe="") + "/releases")
    ios = [r for r in records if r.get("platform") == "ios" and r.get("delivery") != "testflight"]
    if not ios:
        continue
    r = ios[0]
    info = r.get("ios") or {}
    ota = r.get("ota") or {}
    install = r.get("install_url")
    print(json.dumps(dict(project=ident, release_id=r["id"], version=r.get("version"), build=r.get("build"), profile_type=info.get("profile_type"), device_count=info.get("device_count"), expires_at=info.get("expires_at"), ota_status=ota.get("status"), ota_error=ota.get("last_error"), install_available=bool(install), manifest_check=check_manifest(install) if install and ident=="ioant-clip" else None),ensure_ascii=False),flush=True)
