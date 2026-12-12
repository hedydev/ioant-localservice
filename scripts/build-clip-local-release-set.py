#!/usr/bin/env python3
"""Build the four private Clip artifact profiles from one immutable checkout.
No Apple upload, browser installation, signing asset changes by this driver,
or OTA gateway reconfiguration. Stop on uncertain API state.
"""
import datetime
import hashlib
import http.client
import json
from pathlib import Path
import plistlib
import subprocess
import time
import urllib.parse
import urllib.request
import zipfile

ROOT=Path(__file__).resolve().parents[1]
CHECKOUT=ROOT.parent/"ioant-Clip"
DATA=ROOT/".localservice"
EXPECTED="12fdef58a97bcf5be87b59173ef0b2a834e217a6"
PROJECT="/api/projects/ioant-clip"
BASE="https://ota.ioant.com"
PROFILES=("chrome-bridge-setup","chrome-extension","macos-test","ios-adhoc")
def require(ok,message):
    if not ok: raise RuntimeError(message)
def git(*args):
    return subprocess.check_output(["git","-C",str(CHECKOUT),*args],text=True).strip()
def exact():
    require(git("rev-parse","HEAD")==EXPECTED and not git("status","--porcelain"),"Exact clean Clip source required")
def request(path,token=None,method="GET",payload=None,timeout=15):
    conn=http.client.HTTPConnection("127.0.0.1",8787,timeout=timeout)
    headers={"Accept":"application/json"}
    if token: headers["Authorization"]="Bearer "+token
    body=None
    if payload is not None:
        headers["Content-Type"]="application/json"
        body=json.dumps(payload)
    try:
        conn.request(method,path,body,headers)
        resp=conn.getresponse()
        raw=resp.read(4*1024*1024)
        if resp.status not in (200,201,202):
            raise RuntimeError(f"ILS {method} {path} HTTP {resp.status}; inspect before retry")
        return json.loads(raw)
    finally: conn.close()
def releases(token):
    return request(PROJECT+"/releases",token)
def artifact(job,profile,token):
    output=DATA/"builds"/job["id"]/"output"
    result=json.loads((output/"ils-result.json").read_text())
    path=Path(result["artifact"]).resolve()
    require(path.parent==output.resolve() and path.is_file() and not path.is_symlink(),"Unexpected artifact location")
    expected={"chrome-bridge-setup":".zip","chrome-extension":".zip","macos-test":".dmg","ios-adhoc":".ipa"}[profile]
    require(path.suffix==expected and result["status"]=="succeeded","Artifact type mismatch")
    with path.open("rb") as f: digest=hashlib.file_digest(f,"sha256").hexdigest()
    require(result["sha256"]==digest,"Artifact hash mismatch")
    if profile in ("chrome-extension","chrome-bridge-setup","ios-adhoc"):
        with zipfile.ZipFile(path) as z: require(z.testzip() is None,"Invalid ZIP/IPA")
    ids=job.get("release_ids",[])
    require(len(ids)==1,"Expected one ILS release")
    row=next(r for r in releases(token) if r["id"]==ids[0])
    require(str(row.get("build"))==str(result["build"]) and row.get("platform")==result["platform"],"Release identity mismatch")
    print("CLIP_ILS_ARTIFACT_READY",json.dumps({"profile":profile,"job":job["id"],"release":ids[0],"version":result["version"],"build":result["build"],"file":path.name,"sha256":digest,"source":EXPECTED}),flush=True)
    return row
def ota(row,token):
    ident=row["id"]
    require(row.get("platform")=="ios" and row.get("bundle_id")=="com.ioant.clip.ios" and row.get("delivery")=="artifact","Unexpected OTA release")
    i=row.get("ios") or {}
    require(i.get("profile_type")=="ad-hoc" and i.get("device_count",0)>0 and datetime.datetime.fromisoformat(i["expires_at"].replace("Z","+00:00"))>datetime.datetime.now(datetime.timezone.utc),"Ad Hoc device eligibility failed")
    cfg=request("/api/ota-gateway/config",token)
    require(cfg.get("configured") and cfg.get("ssh_host")=="ils-ota-wfk-private" and cfg.get("public_url")==BASE and cfg.get("remote_root")=="/srv/ils-adhoc-ota","Existing OTA target is not verified; leave release downloadable in ILS")
    state=(row.get("ota") or {}).get("status")
    # ILS automatically syncs new eligible IPA releases. Observe an
    # existing transfer rather than submitting a second sync request.
    if state in (None,"","pending","unsynced","not_synced"):
        # Give automatic publication a chance to register first.
        for _ in range(5):
            time.sleep(2)
            row=next(r for r in releases(token) if r["id"]==ident)
            state=(row.get("ota") or {}).get("status")
            if state not in (None,"","pending","unsynced","not_synced"): break
    if state in (None,"","unsynced","not_synced"):
        print("CLIP_OTA_SYNC_BEGIN",ident,flush=True)
        request("/api/releases/"+ident+"/ota-sync",token,method="POST",timeout=300)
    for _ in range(100):
        row=next(r for r in releases(token) if r["id"]==ident)
        state=(row.get("ota") or {}).get("status")
        if state=="synced": break
        require(state in ("syncing","pending"),"OTA terminal/unrecognized state; inspect before retry")
        time.sleep(3)
    else: raise RuntimeError("OTA still syncing; do not replay")
    o=row.get("ota") or {}
    manifest=BASE+"/releases/ioant-clip/"+ident+"/manifest.plist"
    ipa=BASE+"/releases/ioant-clip/"+ident+"/app.ipa"
    require(o.get("status")=="synced" and o.get("manifest_url")==manifest and o.get("artifact_url")==ipa,"OTA readback incomplete; no retry")
    p=urllib.parse.urlsplit(row.get("install_url",""))
    q=urllib.parse.parse_qs(p.query)
    require(p.scheme=="itms-services" and q.get("action")==["download-manifest"] and q.get("url")==[manifest],"Unexpected OTA URL")
    with urllib.request.urlopen(manifest,timeout=20) as resp: doc=plistlib.loads(resp.read(1024*1024))
    item=doc["items"][0]
    require(item["metadata"]["bundle-identifier"]==row["bundle_id"] and str(item["metadata"]["bundle-version"])==str(row["build"]),"OTA manifest mismatch")
    require(any(a.get("kind")=="software-package" and a.get("url")==ipa for a in item["assets"]),"OTA asset mismatch")
    with urllib.request.urlopen(urllib.request.Request(ipa,headers={"Range":"bytes=0-0"}),timeout=20) as resp:
        require(resp.status==206 and len(resp.read(2))==1 and resp.headers.get("Content-Range","").rsplit("/",1)[-1]==str(row["size"]),"OTA IPA range/size mismatch")
    print("CLIP_OTA_INSTALL_READY",json.dumps({"release":ident,"build":row["build"],"manifest":manifest,"registered_devices":i["device_count"]}),flush=True)
def main():
    exact()
    require(request("/api/health").get("status")=="ok","ILS unhealthy")
    token=(DATA/"admin-token").read_text().strip()
    require(len(token)>=32,"Invalid admin credential")
    source=request(PROJECT+"/build-source",token)
    require(Path(source["path"]).resolve()==CHECKOUT.resolve(),"Wrong ILS checkout")
    manifest=json.loads((CHECKOUT/".ils/project.json").read_text())
    expected={p["id"]:p for p in manifest["profiles"]}
    live={p["id"]:p for p in request(PROJECT+"/release-profiles",token)}
    for p in PROFILES:
        require(p in live,"Missing profile "+p)
        for key in ("platform","architecture","channel","variant","lane","build_type","result_contract","build_command"):
            require(live[p].get(key)==expected[p][key],"Profile differs; preserve local edits "+p+" "+key)
    print("CLIP_ILS_PROFILES_VERIFIED",json.dumps(PROFILES),flush=True)
    failures=[]
    for profile in PROFILES:
        exact()
        jobs=request(PROJECT+"/builds",token)
        existing=[j for j in jobs if j.get("profile_id")==profile and j.get("commit")==EXPECTED]
        require(len(existing)<=1,"Multiple matching jobs; inspect manually")
        if existing:
            job=existing[0]
        else:
            require(not any(j.get("status")=="running" for j in jobs),"Active Clip build; do not overlap")
            job=request(PROJECT+"/builds",token,method="POST",payload={"profile":profile})
        ident=job["id"]
        require(job.get("profile_id")==profile and job.get("commit")==EXPECTED,"Unexpected build receipt")
        print("CLIP_ILS_JOB",profile,ident,flush=True)
        for _ in range(360):
            job=next(j for j in request(PROJECT+"/builds",token) if j["id"]==ident)
            if job["status"]!="running": break
            time.sleep(2)
        else: raise RuntimeError("Job still pending; inspect same job "+ident)
        if job["status"]!="succeeded":
            require(job["status"] in ("failed","cancelled","canceled"),"Unknown terminal state")
            failures.append(profile)
            print("CLIP_ILS_JOB_FAILED",profile,ident,job.get("error",""),flush=True)
            continue
        exact()
        row=artifact(job,profile,token)
        if profile=="ios-adhoc":
            try: ota(row,token)
            except Exception as e:
                failures.append("ota-sync")
                print("CLIP_OTA_BLOCKED",str(e),flush=True)
    print("CLIP_LOCAL_RELEASE_SET",json.dumps({"source":EXPECTED,"failures":failures}),flush=True)
    if failures: raise SystemExit(1)
if __name__=="__main__":
    main()
