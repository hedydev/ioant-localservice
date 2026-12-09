#!/usr/bin/env python3
"""Start the existing Mac ILS if stopped; never stop a running listener."""
import importlib.util
import os
from pathlib import Path
import stat
import subprocess

ROOT = Path(__file__).resolve().parents[1]
spec = importlib.util.spec_from_file_location("ils_lifecycle", ROOT / "scripts/restart-local-ils.py")
ils = importlib.util.module_from_spec(spec)
spec.loader.exec_module(ils)

def main():
    pids = ils.listeners()
    if pids:
        if len(pids) != 1:
            raise RuntimeError("Unexpected multiple listeners; no changes made")
        pid = next(iter(pids))
        ils.verify_owner(pid)
        assert ils.get("/api/health").get("status") == "ok", "ILS listener unhealthy; not restarting"
        print("ILS_ALREADY_RUNNING pid=" + str(pid), flush=True)
    else:
        # Preserve the installed binary and all project/release data.
        if not ils.DATA.is_dir() or not (ils.DATA / "admin-token").is_file():
            raise RuntimeError("Existing ILS data unavailable; refusing to initialize an empty service")
        info = ils.BIN.lstat()
        if not stat.S_ISREG(info.st_mode) or not os.access(ils.BIN, os.X_OK):
            raise RuntimeError("Existing ILS binary unavailable; no build or replacement performed")
        if ils.listeners():
            raise RuntimeError("Listener appeared concurrently; no duplicate start")
        pid = ils.start()
        print("ILS_STARTED pid=" + str(pid), flush=True)
    assert ils.get("/api/health").get("status") == "ok"
    assert ils.call("/api/admin/session")[0] == 401
    print("ILS_HEALTH_PASS port=8787 admin_protected=true", flush=True)
    print("ILS_PROJECT_COUNT=" + str(len(ils.get("/api/projects"))), flush=True)

if __name__ == "__main__":
    main()
