#!/usr/bin/env python3
"""Read-only complete anonymous download of the real Clip macOS artifact."""
import hashlib
import http.client
import json
import re
import time
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
conn = http.client.HTTPConnection("127.0.0.1", 8787, timeout=15)
try:
    conn.request("GET", "/api/projects/ioant-clip/internal-test-records")
    response = conn.getresponse()
    assert response.status == 200, response.status
    records = json.loads(response.read())
    record = next(r for r in records if r["lane"] == "macos-test" and str(r["build"]) == "285")
    url = record["download_url"]
    assert re.fullmatch(r"/api/builds/[a-f0-9]{32}/artifact", url), "Unexpected artifact URL"
    jobid = url.split("/")[3]
    job = json.loads((ROOT / ".localservice/builds" / jobid / "job.json").read_text())
    result = job["result"]
    local = Path(result["artifact"])
    if not local.is_absolute():
        local = ROOT / ".localservice/builds" / jobid / "output" / local
    assert local.is_file()
    digest = hashlib.sha256()
    start = time.monotonic()
    conn.request("GET", url)
    response = conn.getresponse()
    assert response.status == 200, response.status
    assert "attachment" in response.getheader("Content-Disposition", "")
    size = 0
    while True:
        chunk = response.read(256 * 1024)
        if not chunk:
            break
        size += len(chunk)
        digest.update(chunk)
        if time.monotonic() - start > 30:
            raise RuntimeError("Download exceeded 30 seconds")
    expected = hashlib.sha256(local.read_bytes()).hexdigest()
    assert size == int(record["size"]) == local.stat().st_size
    assert digest.hexdigest() == expected
    if result.get("sha256"):
        assert digest.hexdigest() == result["sha256"]
    print("CLIP_HTTP_FULL_DOWNLOAD_PASS build=285 bytes=%d seconds=%.3f sha256=%s" %
          (size, time.monotonic() - start, expected), flush=True)
finally:
    conn.close()
