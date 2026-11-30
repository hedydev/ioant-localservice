#!/usr/bin/env python3
"""Restart only the default manually started Mac ILS on port 8787.

Build first, refuse unrelated listeners or active builds, preserve all data and
use the same default startup configuration. No credentials in logs.
"""
import http.client
import json
import os
from pathlib import Path
import signal
import subprocess
import tempfile
import time

ROOT = Path(__file__).resolve().parents[1]
DATA = ROOT / ".localservice"
BIN = ROOT / "bin/localservice"
os.chdir(ROOT)

def call(path, token=None, range_header=None):
    conn = http.client.HTTPConnection("127.0.0.1", 8787, timeout=5)
    headers = {}
    if token:
        headers["Authorization"] = "Bearer " + token
    if range_header:
        headers["Range"] = range_header
    try:
        conn.request("GET", path, headers=headers)
        resp = conn.getresponse()
        body = resp.read(1 if range_header else 4 * 1024 * 1024)
        return resp.status, body
    finally:
        conn.close()

def get(path, token=None):
    status, body = call(path, token)
    if status != 200:
        raise RuntimeError("ILS request failed: " + path + " HTTP " + str(status))
    return json.loads(body)

def listeners():
    p = subprocess.run(["/usr/sbin/lsof", "-nP", "-iTCP:8787", "-sTCP:LISTEN", "-t"],
                       capture_output=True, text=True)
    if p.returncode not in (0, 1):
        raise RuntimeError("Cannot inspect listener")
    return {int(s) for s in p.stdout.split() if s.isdigit()}

def check_idle():
    token = (DATA / "admin-token").read_text().strip()
    projects = get("/api/projects")
    for project in projects:
        ident = project["id"]
        if any(j.get("status") == "running" for j in get("/api/projects/" + ident + "/builds", token)):
            raise RuntimeError("Active build: " + ident + "; not restarting")
    return projects

def verify_owner(pid):
    cmd = subprocess.check_output(["/bin/ps", "-p", str(pid), "-o", "command="], text=True).strip()
    if cmd not in ("./bin/localservice", str(BIN)):
        raise RuntimeError("Listener is not the expected default ILS command; preserve existing service")
    p = subprocess.check_output(["/usr/sbin/lsof", "-a", "-p", str(pid), "-d", "cwd", "-Fn"], text=True)
    if "n" + str(ROOT) not in p.splitlines():
        raise RuntimeError("Listener cwd differs from ILS workspace")

def start():
    with (DATA / "ils-restart.log").open("ab") as log:
        p = subprocess.Popen([str(BIN)], cwd=ROOT, stdin=subprocess.DEVNULL,
                             stdout=log, stderr=log, start_new_session=True)
    for _ in range(40):
        if p.poll() is not None:
            raise RuntimeError("New ILS exited; inspect local ils-restart.log")
        try:
            if get("/api/health").get("status") == "ok" and listeners() == {p.pid}:
                return p.pid
        except (OSError, RuntimeError, ValueError, http.client.HTTPException):
            pass
        time.sleep(0.5)
    raise RuntimeError("New ILS health not confirmed; do not start duplicate")

def main():
    pids = listeners()
    if len(pids) != 1:
        raise RuntimeError("Expected exactly one ILS listener on 8787")
    old = next(iter(pids))
    verify_owner(old)
    check_idle()
    print("ILS_PRECHECK_PASS old_pid=" + str(old), flush=True)
    with tempfile.TemporaryDirectory(prefix=".ils-rebuild-", dir=BIN.parent) as tmp:
        candidate = Path(tmp) / "localservice"
        subprocess.run(["go", "build", "-o", str(candidate), "./cmd/localservice"], check=True)
        print("ILS_BUILD_PASS", flush=True)
        if listeners() != {old}:
            raise RuntimeError("Listener changed during compilation")
        verify_owner(old)
        check_idle()
        os.kill(old, signal.SIGTERM)
        for _ in range(40):
            if not listeners():
                break
            time.sleep(0.5)
        else:
            raise RuntimeError("Old listener did not stop; no forced kill")
        os.replace(candidate, BIN)
        new = start()
        print("ILS_RESTART_PASS new_pid=" + str(new), flush=True)
    if call("/api/admin/session")[0] != 401:
        raise RuntimeError("Admin endpoint not protected")
    checked = set()
    for project in get("/api/projects"):
        for record in get("/api/projects/" + project["id"] + "/internal-test-records"):
            lane = record.get("lane")
            if lane in checked:
                continue
            url = record.get("download_url", "")
            if not url.startswith("/api/builds/") or not url.endswith("/artifact"):
                continue
            status, body = call(url, range_header="bytes=0-0")
            if status != 206 or len(body) != 1:
                raise RuntimeError("Anonymous artifact range check failed: " + str(lane) + " HTTP " + str(status))
            checked.add(lane)
            print("ILS_ANONYMOUS_DOWNLOAD_PASS lane=" + str(lane), flush=True)
    print("ILS_ADMIN_PROTECTED; live tested lanes=" + ",".join(sorted(checked)), flush=True)

if __name__ == "__main__":
    main()
