#!/usr/bin/env python3
"""Read-only ILS status for Clip artifact releases, no build or upload."""
import http.client
import json
from pathlib import Path
ROOT=Path(__file__).resolve().parents[1]
PROJECT="/api/projects/ioant-clip"
def get(path,token):
    conn=http.client.HTTPConnection("127.0.0.1",8787,timeout=10)
    try:
        conn.request("GET",path,headers={"Authorization":"Bearer "+token,"Accept":"application/json"})
        r=conn.getresponse()
        if r.status!=200: raise RuntimeError("ILS read HTTP "+str(r.status))
        return json.loads(r.read(8*1024*1024))
    finally: conn.close()
def main():
    token=(ROOT/".localservice/admin-token").read_text().strip()
    jobs=get(PROJECT+"/builds",token)
    releases={r["id"]:r for r in get(PROJECT+"/releases",token)}
    for profile in ("macos-test","ios-adhoc","chrome-extension","chrome-bridge-setup"):
        rows=sorted((j for j in jobs if j.get("profile_id")==profile),key=lambda j:j.get("created_at",""),reverse=True)
        for j in rows[:2]:
            rs=[]
            for ident in j.get("release_ids",[]):
                r=releases.get(ident,{})
                rs.append({"id":ident,"version":r.get("version"),"build":r.get("build"),"delivery":r.get("delivery"),"ota_status":(r.get("ota") or {}).get("status"),"install_url_present":bool(r.get("install_url"))})
            print("CLIP_LIVE_STATUS",json.dumps({"profile":profile,"job":j["id"],"commit":j.get("commit"),"status":j.get("status"),"releases":rs}),flush=True)
    j=next((x for x in jobs if x.get("id")=="50c5912dcde7577bb04e342fe00f5fdd"),None)
    if j and j.get("status")=="failed":
        path=ROOT/".localservice/builds"/j["id"]/"build.log"
        if path.is_file():
            lines=path.read_text(errors="replace").splitlines()
            print("CLIP_MAC_FAILURE", "\n".join(x for x in lines if "ERROR:" in x or "error:" in x or "requires ILS-selected" in x)[-2500:],flush=True)
if __name__=="__main__": main()
