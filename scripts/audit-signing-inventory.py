#!/usr/bin/env python3
"""Read-only live inventory audit: print counts and errors, not asset contents."""
import http.client
import json
from pathlib import Path
root=Path(__file__).resolve().parents[1]
token=(root/".localservice/admin-token").read_text().strip()
def get(path, authenticated):
    conn=http.client.HTTPConnection("127.0.0.1",8787,timeout=100)
    try:
        conn.request("GET",path,headers={"Authorization":"Bearer "+token} if authenticated else {})
        resp=conn.getresponse()
        return resp.status,json.loads(resp.read(8*1024*1024))
    finally:
        conn.close()
status,_=get("/api/apple-signing/inventory",False)
assert status==401, status
status,report=get("/api/apple-signing/inventory",True)
print("INVENTORY_HTTP="+str(status),flush=True)
if status!=200:
    print(json.dumps({"error":report.get("error")},ensure_ascii=False),flush=True)
    raise SystemExit(2)
out={"key_type":report.get("key_type"),"local_error":report.get("local_error")}
for k in ("identifiers","certificates","profiles"):
    s=report[k];assets=s["assets"]
    out[k]={"complete":s["complete"],"count":len(assets),"local_matches":sum(x.get("local_match")=="matched" for x in assets),"error":s.get("error")}
print(json.dumps(out,ensure_ascii=False),flush=True)
if not all(out[k]["complete"] for k in ("identifiers","certificates","profiles")) or out["local_error"]:
    raise SystemExit(2)
print("ILS_SIGNING_INVENTORY_LIVE_PASS",flush=True)
