#!/usr/bin/env python3
"""Live certificate reuse/availability check. No certificate creation."""
import http.client,json
from pathlib import Path
root=Path(__file__).resolve().parents[1]
token=(root/".localservice/admin-token").read_text().strip()
def api(path,body=None,admin=True):
    c=http.client.HTTPConnection("127.0.0.1",8787,timeout=110)
    headers={"Authorization":"Bearer "+token} if admin else {}
    if body is not None:headers["Content-Type"]="application/json"
    try:
        c.request("GET" if body is None else "POST",path,None if body is None else json.dumps(body),headers)
        r=c.getresponse()
        return r.status,json.loads(r.read(8*1024*1024))
    finally:c.close()
status,inv=api("/api/apple-signing/inventory")
assert status==200 and inv["certificates"]["complete"]
endpoint="/api/apple-signing/certificates/prepare"
assert api(endpoint,{},False)[0]==401
for kind in ("DEVELOPMENT","DISTRIBUTION","MAC_INSTALLER_DISTRIBUTION"):
    status,result=api(endpoint,{"team_id":inv["team_id"],"certificate_type":kind,"confirm_create":False})
    print(json.dumps({"type":kind,"http":status,"action":result.get("action"),"status":result.get("status"),"error":result.get("error")},ensure_ascii=False),flush=True)
    assert status==200
    assert result["status"] in ("ready","confirmation_required","recovery_available","create_unconfirmed")
print("ILS_CERTIFICATE_AVAILABILITY_LIVE_PASS",flush=True)
