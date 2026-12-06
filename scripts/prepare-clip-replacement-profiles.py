#!/usr/bin/env python3
"""Owner-authorized Clip-only preparation of four replacement extension targets.
Uses ILS batch plan/apply, existing same-platform main app identity, no certificate
creation, revocation, capability mutation, upload or install of applications.
Never repeat an unconfirmed create; reconcile Apple inventory first.
"""
import datetime, hashlib, http.client, json, pathlib, plistlib, re, subprocess
root=pathlib.Path(__file__).resolve().parents[1]
token=(root/".localservice/admin-token").read_text().strip()
def api(path,body=None):
    c=http.client.HTTPConnection("127.0.0.1",8787,timeout=250)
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
assert team=="64RS366WKG", "Unexpected team"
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
    if bundle=="com.ioant.clip":
        env=e.get("com.apple.developer.icloud-container-environment")
        assert "iCloud.com.ioant.clip" in e.get("com.apple.developer.icloud-container-identifiers",[]), "Main app missing iCloud container"
        services=e.get("com.apple.developer.icloud-services")
        assert services=="*" or isinstance(services,list) and "CloudKit" in services, "Main app profile lacks CloudKit authorization"
        print("CLIP_MAIN_PROFILE_AUTHORIZED",platform,"wildcard" if services=="*" else "explicit",flush=True)
        assert env=="Production" or isinstance(env,list) and "Production" in env, "Main app missing Production environment"
    else:
        assert not any(k.startswith("com.apple.developer.icloud-") for k in e), "Extension unexpected iCloud entitlement"
    assert any(hashlib.sha1(x).hexdigest().upper() in hashes for x in p.get("DeveloperCertificates",[])), "Profile missing local distribution identity"
    assert {str(x).lower() for x in p.get("Platform",[])} & ({"ios"} if platform=="ios" else {"osx","macos"})

def find_bundle(platform,bundle):
    platforms=("IOS","UNIVERSAL") if platform=="ios" else ("MAC_OS","UNIVERSAL")
    ids=[b for b in inv["identifiers"]["assets"] if b.get("identifier")==bundle and b.get("platform") in platforms]
    assert len(ids)==1, f"Missing/ambiguous {platform} {bundle}"
    return ids[0]["id"]

def active_profiles(bid,kind):
    return [p for p in inv["profiles"]["assets"] if p.get("bundle_resource_id")==bid and p.get("type")==kind and p.get("state")=="ACTIVE" and p.get("validity") in ("valid","expiring")]

items=[]
expected={}
for platform,kind in (("macos","MAC_APP_STORE"),("ios","IOS_APP_STORE")):
    share="com.ioant.clip"
    share_id=find_bundle(platform,share)
    candidates=[p for p in active_profiles(share_id,kind) if p.get("local_match")=="matched" and p.get("local_install")=="installed" and len(p.get("certificate_ids",[]))==1]
    # A local_install marker may differ by ILS version; verify UUID/CMS directly.
    if not candidates:
        candidates=[p for p in active_profiles(share_id,kind) if p.get("local_match")=="matched" and len(p.get("certificate_ids",[]))==1]
    assert len(candidates)==1, f"Main profile not unambiguous for {platform}"
    verify(candidates[0]["uuid"],share,platform)
    selected=candidates[0]["certificate_ids"][0]
    for bundle in ("com.ioant.clip."+platform+"-safari","com.ioant.clip."+platform+"-share"):
        bid=find_bundle(platform,bundle)
        status,caps=api("/api/apple-signing/bundles/"+bid+"/capabilities")
        required={"APP_GROUPS","ICLOUD"} if bundle=="com.ioant.clip" else {"APP_GROUPS"}
        assert status==200 and required.issubset(set(caps["capabilities"])), f"Missing declared capabilities for {platform} {bundle}; no profile changes"
        active=active_profiles(bid,kind)
        assert all(p.get("certificate_ids")==[selected] and p.get("local_match")=="matched" for p in active), f"Active profile with different/unknown certificate for {platform} {bundle}; no duplicates"
        items.append({"bundle_resource_id":bid,"certificate_id":selected,"profile_type":kind})
        expected[(bid,kind)]=(platform,bundle)
body={"team_id":team,"items":items}
status,plan=api("/api/apple-signing/profile-batch/plan",body)
assert status==200, "Batch plan failed: "+str(plan.get("error"))
rows=plan["rows"]
assert len(rows)==4 and re.fullmatch(r"[0-9a-f]{64}",plan["digest"])
for item,row in zip(items,rows):
    assert all(row.get(k)==v for k,v in item.items())
    assert row.get("bundle_id")==expected[(item["bundle_resource_id"],item["profile_type"])][1]
    assert row.get("action") in ("reuse","create")
print(json.dumps({"plan":[{"bundle":r["bundle_id"],"type":r["profile_type"],"action":r["action"]} for r in rows]},ensure_ascii=False),flush=True)
journal=pathlib.Path.home()/"Library/Caches/ioant-Clip-InternalTestFlight/replacement-profiles.attempt"
with journal.open("x") as f:
    json.dump({"team":team,"items":items,"plan_digest":plan["digest"]},f)
    f.flush()
    import os
    os.fsync(f.fileno())
print("CLIP_BATCH_APPLY_BEGIN; DO NOT REPLAY UNKNOWN OUTCOME",flush=True)
status,result=api("/api/apple-signing/profile-batch/apply",{**body,"confirm":True,"plan_digest":plan["digest"]})
assert status==200, "Batch apply rejected/unknown: "+str(result.get("error"))
assert len(result.get("rows",[]))==4
for row in result["rows"]:
    print(json.dumps({"bundle":row.get("bundle_id"),"type":row.get("profile_type"),"status":row.get("status"),"action":(row.get("result") or {}).get("profile_action"),"install":(row.get("result") or {}).get("install_status"),"error":row.get("error")},ensure_ascii=False),flush=True)
for item,row in zip(items,result["rows"]):
    assert all(row.get(k)==v for k,v in item.items())
    if row.get("status")!="completed":
        continue
    platform,bundle=expected[(item["bundle_resource_id"],item["profile_type"])]
    verify(row["result"]["uuid"],bundle,platform)
    print("PROFILE_VERIFIED",platform,bundle,flush=True)
assert result["completed"]==4 and not result["stopped"], "Batch incomplete; reconcile current inventory, never repeat unknown create"
print("CLIP_REPLACEMENT_PROFILE_ACCEPTANCE_PASS",flush=True)
