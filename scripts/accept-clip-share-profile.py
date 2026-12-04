#!/usr/bin/env python3
"""Explicit one-time Clip store profile acceptance. Reuse macOS Share and
prepare iOS Share only if missing. Never revoke/delete assets or modify Clip.
Do not replay a create with an unconfirmed receipt.
"""
import datetime, hashlib, http.client, json, pathlib, plistlib, re, subprocess
root=pathlib.Path(__file__).resolve().parents[1]
token=(root/".localservice/admin-token").read_text().strip()
def api(path,body=None):
    c=http.client.HTTPConnection("127.0.0.1",8787,timeout=130)
    h={"Authorization":"Bearer "+token}
    if body is not None:h["Content-Type"]="application/json"
    try:
        c.request("GET" if body is None else "POST",path,None if body is None else json.dumps(body),h)
        r=c.getresponse()
        return r.status,json.loads(r.read(8*1024*1024))
    finally:c.close()
def inventory():
    status,inv=api("/api/apple-signing/inventory")
    assert status==200 and all(inv[k]["complete"] for k in ("identifiers","certificates","profiles")), "Incomplete inventory"
    return inv
inv=inventory()
team=inv["team_id"]
status,cert=api("/api/apple-signing/certificates/prepare",{"team_id":team,"certificate_type":"DISTRIBUTION","confirm_create":False})
assert status==200 and cert["status"]=="ready"
cert_id=cert["certificate_id"]
identity_raw=subprocess.run(["/usr/bin/security","find-identity","-v","-p","codesigning"],capture_output=True,text=True,check=True,timeout=10).stdout
hashes={m.group(1).upper() for m in re.finditer(r'^\s*\d+\)\s+([A-Fa-f0-9]{40})\s+"Apple Distribution:[^"]+"',identity_raw,re.M)}
def verify(uuid,bundle,platform):
    assert re.fullmatch(r"[A-Fa-f0-9-]{36}",uuid)
    ext=".mobileprovision" if platform=="ios" else ".provisionprofile"
    path=pathlib.Path.home()/"Library/Developer/Xcode/UserData/Provisioning Profiles"/(uuid.upper()+ext)
    p=plistlib.loads(subprocess.run(["/usr/bin/security","cms","-D","-i",str(path)],capture_output=True,check=True,timeout=10).stdout)
    e=p["Entitlements"]
    assert p["UUID"].upper()==uuid.upper() and team in p["TeamIdentifier"]
    assert p["ExpirationDate"].replace(tzinfo=datetime.timezone.utc)>datetime.datetime.now(datetime.timezone.utc)
    assert not p.get("ProvisionedDevices") and not p.get("ProvisionsAllDevices") and not e.get("get-task-allow") and not e.get("com.apple.security.get-task-allow")
    assert e.get("application-identifier" if platform=="ios" else "com.apple.application-identifier")==team+"."+bundle
    assert "group.com.ioant.clip" in e.get("com.apple.security.application-groups",[]), "Profile missing Clip App Group"
    assert not any(k.startswith("com.apple.developer.icloud-") for k in e), "Share extension unexpected iCloud entitlement"
    assert any(hashlib.sha1(x).hexdigest().upper() in hashes for x in p.get("DeveloperCertificates",[])), "Profile missing local distribution identity"
    assert {str(x).lower() for x in p.get("Platform",[])} & ({"ios"} if platform=="ios" else {"osx","macos"})
def target(inv,platform,kind):
    bundle="com.ioant.clip.store."+platform+".share"
    platforms=("IOS","UNIVERSAL") if platform=="ios" else ("MAC_OS","UNIVERSAL")
    ids=[b for b in inv["identifiers"]["assets"] if b.get("identifier")==bundle and b.get("platform") in platforms]
    assert len(ids)==1, "Bundle ID ambiguity"
    bid=ids[0]["id"]
    status,caps=api("/api/apple-signing/bundles/"+bid+"/capabilities")
    assert status==200 and "APP_GROUPS" in caps["capabilities"], "Missing APP_GROUPS; no profile creation"
    candidates=[p for p in inv["profiles"]["assets"] if p.get("bundle_resource_id")==bid and p.get("type")==kind and p.get("state")=="ACTIVE" and p.get("validity") in ("valid","expiring") and p.get("local_match")=="matched"]
    return bundle,bid,candidates
bundle,bid,existing=target(inv,"macos","MAC_APP_STORE")
assert len(existing)==1,"Expected existing unique macOS Share profile"
p=existing[0]
print("MACOS_EXISTING_INSTALL_BEGIN",flush=True)
status,result=api("/api/apple-signing/profiles/"+p["id"]+"/install",{"team_id":team})
print(json.dumps({"platform":"macos","http":status,"profile_action":result.get("profile_action"),"install_status":result.get("install_status"),"error":result.get("error")}),flush=True)
assert status==200 and result["profile_action"]=="reused" and result["install_status"] in ("installed","already_installed")
verify(result["uuid"],bundle,"macos")
print("MACOS_EXISTING_PROFILE_VERIFIED",flush=True)
inv=inventory()
bundle,bid,existing=target(inv,"ios","IOS_APP_STORE")
# This task is specifically approved for one needed Share profile; refuse
# to create when any active same-target cloud profile has unknown matching.
if not existing:
    active=[p for p in inv["profiles"]["assets"] if p.get("bundle_resource_id")==bid and p.get("type")=="IOS_APP_STORE" and p.get("state")=="ACTIVE" and p.get("validity") in ("valid","expiring")]
    assert not active,"An active iOS Share profile exists without verified matching certificate"
print("IOS_SHARE_PREPARE_BEGIN (at most one Apple POST, do not replay unknown outcome)",flush=True)
status,result=api("/api/apple-signing/profiles/prepare",{"team_id":team,"bundle_resource_id":bid,"certificate_id":cert_id,"profile_type":"IOS_APP_STORE","confirm_create":True})
print(json.dumps({"platform":"ios","http":status,"profile_id":result.get("profile_id"),"profile_action":result.get("profile_action"),"install_status":result.get("install_status"),"error":result.get("error") or result.get("install_error")}),flush=True)
assert status==200 and result["profile_action"] in ("created","reused") and result["install_status"] in ("installed","already_installed")
verify(result["uuid"],bundle,"ios")
print("IOS_SHARE_PROFILE_VERIFIED",flush=True)
print("ILS_REAL_PROFILE_ACCEPTANCE_PASS",flush=True)
