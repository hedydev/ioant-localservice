#!/usr/bin/env python3
"""Verify build 35 sync, public manifest and exact IPA bytes. Read-only unless
the explicit scoped sync task is requested and the release is still failed."""
import hashlib,http.client,json,pathlib,plistlib,subprocess,time,urllib.request,urllib.parse,sys
root=pathlib.Path(__file__).resolve().parents[1]
token=(root/".localservice/admin-token").read_text().strip()
rid="b42c1728419ef9c45cf24cd2c5516e28"
project="be-famous"
base="https://ota.ioant.com/releases/"+project+"/"+rid
opener=urllib.request.build_opener(urllib.request.ProxyHandler({}))
def api(path,method="GET",timeout=20):
    c=http.client.HTTPConnection("127.0.0.1",8787,timeout=timeout)
    try:
        c.request(method,path,headers={"Authorization":"Bearer "+token})
        r=c.getresponse(); data=json.loads(r.read(8*1024*1024))
        if r.status!=200:raise RuntimeError("ILS HTTP "+str(r.status)+": "+str(data.get("error","unknown")))
        return data
    finally:c.close()
def release():
    r=next(x for x in api("/api/projects/"+project+"/releases") if x["id"]==rid)
    assert r["platform"]=="ios" and r["build"]==35 and r["bundle_id"]=="com.ioant.befamous"
    assert r["ios"]["profile_type"]=="ad-hoc" and r["ios"]["device_count"]>0
    artifact=root/".localservice/artifacts"/rid
    assert artifact.is_file() and artifact.stat().st_size==r["size"]
    assert hashlib.sha256(artifact.read_bytes()).hexdigest()==r["sha256"]
    return r
def main():
    r=release()
    # Startup reconciliation may already be processing this release.
    for _ in range(30):
        if (r.get("ota") or {}).get("status") not in ("pending","syncing"):break
        time.sleep(2);r=release()
    state=(r.get("ota") or {}).get("status")
    if False:
        print("SCOPED_OTA_SYNC_BEGIN",flush=True)
        api("/api/releases/"+rid+"/ota-sync","POST",180)
        r=release()
    elif state!="synced":
        raise RuntimeError("OTA sync not settled: "+str(state))
    ota=r["ota"]
    assert ota["status"]=="synced" and ota["manifest_url"]==base+"/manifest.plist" and ota["artifact_url"]==base+"/app.ipa"
    with opener.open(ota["manifest_url"],timeout=20) as f:doc=plistlib.loads(f.read(1<<20))
    item=doc["items"][0]
    assert item["metadata"]["bundle-identifier"]=="com.ioant.befamous"
    assert str(item["metadata"]["bundle-version"]) in ("35","0.1.0")
    assert next(a["url"] for a in item["assets"] if a["kind"]=="software-package")==ota["artifact_url"]
    print(json.dumps({"status":state,"manifest_matches":True,"install_url":r.get("install_url")}),flush=True)
    raw=subprocess.check_output(["/usr/bin/curl","--fail","--silent","--show-error","--retry","3","--retry-all-errors","--retry-delay","1","--connect-timeout","10","--max-time","25","--noproxy","*","--max-filesize",str(r["size"]+1),ota["artifact_url"]],timeout=100)
    assert len(raw)==r["size"] and hashlib.sha256(raw).hexdigest()==r["sha256"]
    install=r.get("install_url")
    assert install and urllib.parse.parse_qs(urllib.parse.urlsplit(install).query)["url"]==[ota["manifest_url"]]
    print(json.dumps({"status":"synced","project":project,"build":35,"ipa_bytes":len(raw),"sha256_matches":True,"manifest_matches":True,"install_url":install,"manifest_url":ota["manifest_url"]}),flush=True)
if __name__=="__main__":main()
