#!/usr/bin/env python3
"""Live stage-2 verification. No Apple POST and no new local provisioning assets."""
import http.client
import json
import hashlib
import re
from pathlib import Path

ROOT=Path(__file__).resolve().parents[1]
TOKEN=(ROOT/".localservice/admin-token").read_text().strip()
MODERN=Path.home()/"Library/Developer/Xcode/UserData/Provisioning Profiles"

def api(path, payload=None, admin=True):
    conn=http.client.HTTPConnection("127.0.0.1",8787,timeout=100)
    headers={"Authorization":"Bearer "+TOKEN} if admin else {}
    try:
        if payload is not None:
            headers["Content-Type"]="application/json"
        conn.request("POST" if payload is not None else "GET",path,json.dumps(payload) if payload is not None else None,headers)
        r=conn.getresponse()
        return r.status,json.loads(r.read(8*1024*1024))
    finally:
        conn.close()

status,inv=api("/api/apple-signing/inventory")
assert status==200,status
assert inv["key_type"]=="team"
assert all(inv[key]["complete"] for key in ("identifiers","certificates","profiles"))
assert not inv.get("local_error")
local=inv["local_profiles"]
profiles=inv["profiles"]["assets"]
counts={}
for p in profiles:
    key=p.get("local_install","unknown")
    counts[key]=counts.get(key,0)+1
print(json.dumps({"local_profiles":local,"apple_profile_install_states":counts},ensure_ascii=False),flush=True)
status,_=api("/api/apple-signing/profiles/prepare",{},admin=False)
assert status==401,status
status,_=api("/api/apple-signing/profiles/prepare",{})
assert status==400,status
candidates=[]
for p in profiles:
    uuid=p.get("uuid","")
    kind=p.get("type","")
    if p.get("state")!="ACTIVE" or p.get("validity") not in ("valid","expiring") or p.get("local_match")!="matched" or p.get("local_install")!="installed":
        continue
    if not re.fullmatch(r"[a-fA-F0-9-]{36}",uuid) or not re.fullmatch(r"[a-zA-Z0-9_-]{1,128}",p["id"]):
        continue
    ext=".mobileprovision" if kind.startswith("IOS_APP_") else ".provisionprofile" if kind.startswith(("MAC_APP_","MAC_CATALYST_APP_")) else None
    if not ext:continue
    target=MODERN/(uuid.upper()+ext)
    if target.is_file() and not target.is_symlink():
        candidates.append((p,target))
if not candidates:
    print("LIVE_INSTALL_NOT_RUN: no eligible exact canonical file already installed",flush=True)
else:
    p,target=sorted(candidates,key=lambda x:x[0]["id"])[0]
    before=hashlib.sha256(target.read_bytes()).digest()
    status,result=api("/api/apple-signing/profiles/"+p["id"]+"/install",{"team_id":inv["team_id"]})
    after=hashlib.sha256(target.read_bytes()).digest()
    assert before==after,"existing profile changed"
    if status!=200:
        print("LIVE_INSTALL_REJECTED: "+str(result.get("error","unknown")),flush=True)
        raise SystemExit(2)
    assert result["install_status"]=="already_installed",result.get("install_status")
    assert result["profile_action"]=="reused"
    print("LIVE_PROFILE_DOWNLOAD_AND_IDEMPOTENT_INSTALL_PASS",flush=True)
if not local.get("complete"):
    print("LOCAL_SCAN_PARTIAL",flush=True)
    raise SystemExit(2)
print("ILS_PROFILE_STAGE2_LIVE_PASS",flush=True)
