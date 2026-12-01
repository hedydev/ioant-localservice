#!/usr/bin/env python3
"""Recover one known existing Clip Ad Hoc release using the ILS API.

No re-build, token rotation, device enrollment or server configuration changes.
Only the existing guarded Lightsail rebind may change the local OTA config.
"""
import datetime
import http.client
import json
from pathlib import Path
import plistlib
import subprocess
import sys
import urllib.parse
import urllib.request

ROOT=Path(__file__).resolve().parents[1]
PROJECT="ioant-clip"
RELEASE="8c0a33c6d02a4f2480d44af23f0f249f"
BASE="https://ota.ioant.com"
HOST="13.213.140.184"
TOKEN=(ROOT/".localservice/admin-token").read_text().strip()

def request(path, method="GET", admin=False, timeout=15):
    conn=http.client.HTTPConnection("127.0.0.1",8787,timeout=timeout)
    try:
        headers={"Authorization":"Bearer "+TOKEN} if admin else {}
        conn.request(method,path,headers=headers)
        resp=conn.getresponse()
        raw=resp.read(4*1024*1024)
        if resp.status!=200:
            raise RuntimeError("ILS "+method+" "+path+" HTTP "+str(resp.status))
        return json.loads(raw)
    finally:
        conn.close()

def selected():
    releases=request("/api/projects/"+PROJECT+"/releases")
    r=next((x for x in releases if x.get("id")==RELEASE),None)
    if not r or str(r.get("build"))!="321" or r.get("platform")!="ios" or r.get("delivery")!="artifact":
        raise RuntimeError("Pinned Ad Hoc release identity mismatch")
    i=r.get("ios") or {}
    if i.get("profile_type")!="ad-hoc" or not i.get("device_count") or datetime.datetime.fromisoformat(i["expires_at"].replace("Z","+00:00"))<=datetime.datetime.now(datetime.timezone.utc):
        raise RuntimeError("Ad Hoc eligibility check failed")
    return r

def verify(r):
    ota=r.get("ota") or {}
    manifest=BASE+"/releases/"+PROJECT+"/"+RELEASE+"/manifest.plist"
    ipa=BASE+"/releases/"+PROJECT+"/"+RELEASE+"/app.ipa"
    if ota.get("status")!="synced" or ota.get("manifest_url")!=manifest or ota.get("artifact_url")!=ipa:
        raise RuntimeError("Release OTA state not synced to expected production origin")
    parsed=urllib.parse.urlsplit(r.get("install_url",""))
    q=urllib.parse.parse_qs(parsed.query)
    if parsed.scheme!="itms-services" or q.get("url")!=[manifest] or q.get("action")!=["download-manifest"]:
        raise RuntimeError("Install URL missing or unexpected")
    with urllib.request.urlopen(manifest,timeout=20) as response:
        doc=plistlib.loads(response.read(1024*1024))
    item=doc["items"][0]
    if item["metadata"]["bundle-identifier"]!=r["bundle_id"] or str(item["metadata"]["bundle-version"])!="321":
        raise RuntimeError("Manifest app identity mismatch")
    if not any(x.get("kind")=="software-package" and x.get("url")==ipa for x in item["assets"]):
        raise RuntimeError("Manifest IPA URL mismatch")
    with urllib.request.urlopen(urllib.request.Request(ipa,headers={"Range":"bytes=0-0"}),timeout=20) as response:
        if response.status!=206 or len(response.read(2))!=1:
            raise RuntimeError("IPA public range response invalid")
        size=response.headers.get("Content-Range","").rsplit("/",1)[-1]
        if size!=str(r["size"]):
            raise RuntimeError("IPA public size mismatch")
    print("CLIP_OTA_INSTALL_READY build=321 manifest=200 ipa_range=206",flush=True)

def main():
    r=selected()
    cfg=request("/api/ota-gateway/config",admin=True)
    print("OTA_CONFIGURED="+str(cfg.get("configured")),flush=True)
    if not cfg.get("configured"):
        path=ROOT/".localservice/ota-gateway.json"
        if not path.is_file():
            raise RuntimeError("Local OTA configuration absent; no guessed credentials")
        local=json.loads(path.read_text())
        if local.get("ssh_host") not in ("52.77.167.119",HOST) or local.get("public_url","").rstrip("/")!=BASE:
            raise RuntimeError("Unknown local OTA configuration; not changing it")
        print("Running existing guarded local Lightsail rebind",flush=True)
        subprocess.run([sys.executable,str(ROOT/"scripts/ota-lightsail-rebind-local.py"),"--apply","--confirm-local-config-only"],check=True,timeout=65)
        cfg=request("/api/ota-gateway/config",admin=True)
    if not cfg.get("configured") or cfg.get("ssh_host")!=HOST or cfg.get("public_url")!=BASE or cfg.get("remote_root")!="/srv/ils-adhoc-ota":
        raise RuntimeError("OTA target not verified; no upload")
    if (r.get("ota") or {}).get("status")=="synced":
        verify(r)
        return
    if (r.get("ota") or {}).get("status")=="syncing":
        raise RuntimeError("Already syncing; do not duplicate")
    print("OTA_TARGET_VERIFIED; sync only pinned release",flush=True)
    request("/api/releases/"+RELEASE+"/ota-sync",method="POST",admin=True,timeout=300)
    verify(selected())

if __name__=="__main__":
    main()
