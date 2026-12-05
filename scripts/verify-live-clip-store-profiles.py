#!/usr/bin/env python3
"""Verify live ILS registration after the guarded local service update.
Only read the normal authenticated profiles API, which imports missing manifest
profiles by design. Never start a build or submit anything to Apple.
"""
import importlib.util
import json
from pathlib import Path
import subprocess
ROOT=Path(__file__).resolve().parents[1]
spec=importlib.util.spec_from_file_location("restart_local_ils",ROOT/"scripts/restart-local-ils.py")
m=importlib.util.module_from_spec(spec)
spec.loader.exec_module(m)
checkout=ROOT.parent/"ioant-Clip"
expected="0d584bae27c9ba4556ec8b4929ba21fa58296ec1"
assert subprocess.check_output(["git","-C",str(checkout),"rev-parse","HEAD"],text=True).strip()==expected,"Clip checkout changed"
manifest=json.loads((checkout/".ils/project.json").read_text())
assert manifest["id"]=="ioant-clip"
expected_profiles={p["id"]:p for p in manifest["profiles"] if p.get("variant")=="commerce-validation"}
assert set(expected_profiles)=={"macos-appstore-commerce","ios-appstore-commerce"}
assert m.get("/api/health").get("status")=="ok"
m.check_idle()
token=(m.DATA/"admin-token").read_text().strip()
path="/api/projects/ioant-clip/release-profiles"
assert m.call(path)[0]==401,"Profile API must require authentication"
rows=m.get(path,token)
assert isinstance(rows,list),"Unexpected profile response"
found={r["id"]:r for r in rows}
assert len(found)==len(rows),"Duplicate profiles"
assert {"macos-test","ios-simulator","ios-adhoc"}.issubset(found),"Existing development profiles missing"
for ident,p in expected_profiles.items():
    assert ident in found,"Profile import missing: "+ident
    actual=found[ident]
    for key in ("id","platform","architecture","lane","environment","variant","apple_team_id","result_contract","build_command","build_type"):
        assert actual.get(key)==p[key], "Live profile differs; preserve local edits: "+ident+" "+key
    assert not actual.get("package_command") and not actual.get("testflight_create_group") and not actual.get("testflight_submit_beta_review")
    print("ILS_LIVE_CLIP_PROFILE_VERIFIED",ident,actual["environment"],actual["variant"],flush=True)
m.check_idle()
print("ILS_LIVE_CLIP_PROFILE_IMPORT_PASS; no build started, no Apple upload",flush=True)
