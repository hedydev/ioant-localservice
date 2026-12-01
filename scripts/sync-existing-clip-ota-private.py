#!/usr/bin/env python3
"""Sync only the already-built Clip 321 via the repaired ILS OTA alias."""
import importlib.util
import json
import os
from pathlib import Path
import sys
ROOT=Path(__file__).resolve().parents[1]
spec=importlib.util.spec_from_file_location("recover",ROOT/"scripts/recover-clip-ota-321.py")
rec=importlib.util.module_from_spec(spec);spec.loader.exec_module(rec)
def main():
    r=rec.selected()
    cfg=rec.request("/api/ota-gateway/config",admin=True)
    if not cfg.get("configured") or cfg.get("ssh_host")!="ils-ota-wfk-private" or cfg.get("public_url")!=rec.BASE or cfg.get("remote_root")!="/srv/ils-adhoc-ota":
        raise RuntimeError("Repaired OTA configuration not verified")
    status=(r.get("ota") or {}).get("status")
    if status=="syncing":raise RuntimeError("Existing sync in progress; do not duplicate")
    if status!="synced":
        print("SYNC_EXISTING_CLIP_BUILD_321_ONLY",flush=True)
        rec.request("/api/releases/"+rec.RELEASE+"/ota-sync",method="POST",admin=True,timeout=300)
    rec.verify(rec.selected())
if __name__=="__main__":main()
