#!/usr/bin/env python3
"""Read-only acceptance of the exact Clip store target IDs from Clip 65ae6477.
No Clip checkout change, no build, no Apple writes or profile installation.
"""
import datetime, hashlib, http.client, json, pathlib, plistlib, re, subprocess

root=pathlib.Path(__file__).resolve().parents[1]
token=(root/".localservice/admin-token").read_text().strip()
def api(path,body=None):
    conn=http.client.HTTPConnection("127.0.0.1",8787,timeout=110)
    headers={"Authorization":"Bearer "+token}
    if body is not None:headers["Content-Type"]="application/json"
    try:
        conn.request("GET" if body is None else "POST",path,None if body is None else json.dumps(body),headers)
        res=conn.getresponse()
        return res.status,json.loads(res.read(8*1024*1024))
    finally:conn.close()
status,inv=api("/api/apple-signing/inventory")
assert status==200 and all(inv[k]["complete"] for k in ("identifiers","certificates","profiles"))
team=inv["team_id"]
status,cert=api("/api/apple-signing/certificates/prepare",{"team_id":team,"certificate_type":"DISTRIBUTION","confirm_create":False})
assert status==200 and cert["status"]=="ready"
cert_id=cert["certificate_id"]
raw=subprocess.run(["/usr/bin/security","find-identity","-v","-p","codesigning"],capture_output=True,text=True,check=True,timeout=10).stdout
hashes={m.group(1).upper() for m in re.finditer(r'^\s*\d+\)\s+([A-Fa-f0-9]{40})\s+"Apple Distribution:[^"]+"',raw,re.M)}
profiles={};skipped=0
for folder in (pathlib.Path.home()/"Library/Developer/Xcode/UserData/Provisioning Profiles",pathlib.Path.home()/"Library/MobileDevice/Provisioning Profiles"):
    for p in folder.glob("*"):
        if p.suffix not in (".mobileprovision",".provisionprofile") or not p.is_file():continue
        try:
            assert p.stat().st_size<=4*1024*1024
            data=plistlib.loads(subprocess.run(["/usr/bin/security","cms","-D","-i",str(p)],capture_output=True,check=True,timeout=10).stdout)
            profiles[data["UUID"]]=data
        except Exception:skipped+=1
now=datetime.datetime.now(datetime.timezone.utc)
def match(p,bundle,platform):
    e=p.get("Entitlements",{})
    expiry=p.get("ExpirationDate")
    if not expiry or expiry.replace(tzinfo=datetime.timezone.utc)<=now:return False
    if team not in p.get("TeamIdentifier",[]):return False
    if p.get("ProvisionedDevices") or p.get("ProvisionsAllDevices") or e.get("get-task-allow") or e.get("com.apple.security.get-task-allow"):return False
    if e.get("com.apple.application-identifier" if platform=="macos" else "application-identifier")!=team+"."+bundle:return False
    if not ({str(x).lower() for x in p.get("Platform",[])} & ({"osx","macos"} if platform=="macos" else {"ios"})):return False
    if "group.com.ioant.clip" not in e.get("com.apple.security.application-groups",[]):return False
    if not any(hashlib.sha1(der).hexdigest().upper() in hashes for der in p.get("DeveloperCertificates",[])):return False
    if bundle=="com.ioant.clip":
        env=e.get("com.apple.developer.icloud-container-environment")
        return "iCloud.com.ioant.clip" in e.get("com.apple.developer.icloud-container-identifiers",[]) and (e.get("com.apple.developer.icloud-services")=="*" or isinstance(e.get("com.apple.developer.icloud-services"),list) and "CloudKit" in e["com.apple.developer.icloud-services"]) and (env=="Production" or isinstance(env,list) and "Production" in env)
    return not any(k.startswith("com.apple.developer.icloud-") for k in e)
rows=[]
for platform,kind,platforms in (("ios","IOS_APP_STORE",("IOS","UNIVERSAL")),("macos","MAC_APP_STORE",("MAC_OS","UNIVERSAL"))):
    for bundle in ("com.ioant.clip","com.ioant.clip.store."+platform+".safari","com.ioant.clip.store."+platform+".share"):
        ids=[b for b in inv["identifiers"]["assets"] if b.get("identifier")==bundle and b.get("platform") in platforms]
        active=[p for p in inv["profiles"]["assets"] if p.get("bundle_resource_id") in {b["id"] for b in ids} and p.get("type")==kind and p.get("state")=="ACTIVE" and p.get("validity") in ("valid","expiring") and p.get("local_match")=="matched"]
        count=sum(match(p,bundle,platform) for p in profiles.values())
        rows.append({"platform":platform,"bundle":bundle,"local_matching":count,"cloud_matching":len(active),"identifier_count":len(ids)})
print(json.dumps({"targets":rows,"unreadable":skipped,"apple_writes":0},ensure_ascii=False),flush=True)
print("ILS_CLIP_STORE_SIGNING_AUDIT_DONE",flush=True)
