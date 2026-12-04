#!/usr/bin/env python3
"""Read-only real Apple capabilities plus project declaration discovery."""
import http.client,json
from pathlib import Path
root=Path(__file__).resolve().parents[1]
token=(root/".localservice/admin-token").read_text().strip()
def api(path,admin=True):
    c=http.client.HTTPConnection("127.0.0.1",8787,timeout=110)
    try:
        c.request("GET",path,headers={"Authorization":"Bearer "+token} if admin else {})
        r=c.getresponse()
        return r.status,json.loads(r.read(8*1024*1024))
    finally:c.close()
status,inv=api("/api/apple-signing/inventory")
assert status==200 and inv["identifiers"]["complete"]
rows=inv["identifiers"]["assets"]
assert rows
bundle=next((b for b in rows if b.get("identifier","").startswith("com.ioant.clip")),rows[0])
path="/api/apple-signing/bundles/"+bundle["id"]+"/capabilities"
assert api(path,False)[0]==401
status,result=api(path)
if status!=200:
    print("CAPABILITIES_QUERY_FAILED "+str(result.get("error")),flush=True)
    raise SystemExit(2)
assert isinstance(result["capabilities"],list)
status,projects=api("/api/projects",False)
assert status==200
declared=0;unknown=0;not_declared=0
for p in projects:
    status,d=api("/api/projects/"+p["id"]+"/signing-requirements")
    if status!=200:unknown+=1
    elif d["declared"]:declared+=1
    else:not_declared+=1
print(json.dumps({"capability_count":len(result["capabilities"]),"project_declarations":declared,"not_declared":not_declared,"unavailable":unknown,"apple_writes":0}),flush=True)
print("ILS_PROJECT_SIGNING_LIVE_READ_PASS",flush=True)
