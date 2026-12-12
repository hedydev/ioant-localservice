#!/usr/bin/env python3
"""Register only missing repo-owned Chrome profile through ILS and build once.
Does not install browser extensions, modify host registration or upload stores.
"""
import http.client
import json
from pathlib import Path
import subprocess
import time
import zipfile
import hashlib

ROOT = Path(__file__).resolve().parents[1]
CHECKOUT = ROOT.parent / "ioant-Clip"
DATA = ROOT / ".localservice"
EXPECTED = "7bd80e89eeb1154e106fab757fd2d66b046bc26d"
PROJECT = "/api/projects/ioant-clip"
PROFILE = "chrome-extension"

def git(*args):
    return subprocess.check_output(["git","-C",str(CHECKOUT),*args],text=True).strip()

def request(path, token=None, payload=None):
    conn = http.client.HTTPConnection("127.0.0.1",8787,timeout=10)
    headers = {"Accept":"application/json"}
    if token: headers["Authorization"] = "Bearer " + token
    body = None
    if payload is not None:
        headers["Content-Type"]="application/json"
        body=json.dumps(payload)
    try:
        conn.request("GET" if payload is None else "POST",path,body,headers)
        response=conn.getresponse()
        status=response.status
        data=response.read(4*1024*1024)
        if status not in (200,201,202):
            raise RuntimeError(f"ILS {path} HTTP {status}; do not replay uncertain POST")
        return json.loads(data)
    finally:
        conn.close()

def main():
    assert git("rev-parse","HEAD")==EXPECTED and not git("status","--porcelain"), "Expected exact clean Clip checkout"
    manifest=json.loads((CHECKOUT/".ils/project.json").read_text())
    profile=next(p for p in manifest["profiles"] if p["id"]==PROFILE)
    assert request("/api/health").get("status")=="ok"
    token=(DATA/"admin-token").read_text().strip()
    assert len(token)>=32
    source=request(PROJECT+"/build-source",token)
    assert Path(source["path"]).resolve()==CHECKOUT.resolve(), "ILS build source mismatch"
    rows=request(PROJECT+"/release-profiles",token)
    row=next(p for p in rows if p["id"]==PROFILE)
    for field in ("platform","architecture","channel","variant","lane","build_type","result_contract","build_command"):
        assert row.get(field)==profile[field],f"Existing profile differs: {field}; preserve local configuration"
    print("ILS_CHROME_PROFILE_VERIFIED",PROFILE,flush=True)
    jobs=request(PROJECT+"/builds",token)
    existing=[j for j in jobs if j.get("profile_id")==PROFILE and j.get("commit")==EXPECTED]
    assert len(existing)<=1,"Multiple matching jobs; inspect manually"
    if existing:
        job=existing[0]
    else:
        assert not any(j.get("status")=="running" for j in jobs),"Active Clip build; no new job"
        job=request(PROJECT+"/builds",token,{"profile":PROFILE})
    ident=job["id"]
    assert job.get("commit")==EXPECTED and job.get("profile_id")==PROFILE
    print("ILS_CHROME_JOB",ident,flush=True)
    for _ in range(90):
        rows=request(PROJECT+"/builds",token)
        job=next(j for j in rows if j["id"]==ident)
        if job["status"]=="succeeded": break
        if job["status"]!="running": raise RuntimeError("Chrome build failed; inspect same job "+ident)
        time.sleep(2)
    else: raise RuntimeError("Chrome build still pending; inspect same job "+ident)
    output=DATA/"builds"/ident/"output"
    result=json.loads((output/"ils-result.json").read_text())
    proof=json.loads((output/"chrome-build-provenance.json").read_text())
    artifact=Path(result["artifact"]).resolve()
    assert artifact.parent==output.resolve() and artifact.suffix==".zip"
    assert proof["source_commit"]==EXPECTED and proof["sha256"]==result["sha256"]==hashlib.sha256(artifact.read_bytes()).hexdigest()
    with zipfile.ZipFile(artifact) as z:
        assert z.testzip() is None
        assert json.loads(z.read("manifest.json"))==json.loads((CHECKOUT/"BrowserExtension/manifest.json").read_text())
    assert job.get("release_ids"),"Missing ILS release receipt"
    print("ILS_CHROME_BUILD_PASS",json.dumps({"job":ident,"release_ids":job["release_ids"],**proof}),flush=True)

if __name__=="__main__":
    main()
