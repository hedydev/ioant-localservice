#!/usr/bin/env python3
"""Read-only actual Apple batch plan; never apply, create or install."""
import http.client
import json
from pathlib import Path
root=Path(__file__).resolve().parents[1]
token=(root/".localservice/admin-token").read_text().strip()
def api(path,body=None,admin=True):
    conn=http.client.HTTPConnection("127.0.0.1",8787,timeout=110)
    headers={"Authorization":"Bearer "+token} if admin else {}
    if body is not None:headers["Content-Type"]="application/json"
    try:
        conn.request("GET" if body is None else "POST",path,None if body is None else json.dumps(body),headers)
        response=conn.getresponse()
        return response.status,json.loads(response.read(8*1024*1024))
    finally:conn.close()
status,data=api("/api/apple-signing/inventory")
assert status==200 and all(data[k]["complete"] for k in ("identifiers","certificates","profiles"))
items=[]
for kind,platforms,cert_types in [("IOS_APP_STORE",("IOS","UNIVERSAL"),("DISTRIBUTION","IOS_DISTRIBUTION")),("MAC_APP_STORE",("MAC_OS","UNIVERSAL"),("DISTRIBUTION","MAC_APP_DISTRIBUTION"))]:
    cert=next((c for c in data["certificates"]["assets"] if c.get("local_match")=="matched" and c.get("type") in cert_types and c.get("validity") in ("valid","expiring")),None)
    bundles=[b for b in data["identifiers"]["assets"] if b.get("platform") in platforms and "." in b.get("identifier","") and "*" not in b.get("identifier","")]
    if cert and bundles:items.append({"bundle_resource_id":bundles[0]["id"],"certificate_id":cert["id"],"profile_type":kind})
assert items,"No compatible local distribution identity for preview"
body={"team_id":data["team_id"],"items":items}
assert api("/api/apple-signing/profile-batch/plan",body,False)[0]==401
assert api("/api/apple-signing/profile-batch/apply",body)[0]==400
status,plan=api("/api/apple-signing/profile-batch/plan",body)
if status!=200:
    print("LIVE_BATCH_PLAN_REJECTED "+str(plan.get("error")),flush=True)
    raise SystemExit(2)
assert len(plan["rows"])==len(items) and len(plan["digest"])==64
print(json.dumps({"targets":len(items),"types":[x["profile_type"] for x in items],"create_count":plan["create_count"],"reuse_count":plan["reuse_count"],"apple_writes":0},ensure_ascii=False),flush=True)
print("ILS_PROVISIONING_BATCH_PREVIEW_LIVE_PASS",flush=True)
