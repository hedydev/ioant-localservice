#!/usr/bin/env python3
"""Read-only safe metadata inspection of the Mac-local OTA gateway config."""
import json
import os
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
CONFIG = ROOT / ".localservice" / "ota-gateway.json"
OLD_HOST = "52.77.167.119"
NEW_HOST = "13.213.140.184"


def main():
    if not CONFIG.is_file():
        raise SystemExit("LOCAL_OTA_CONFIG_MISSING")
    cfg = json.loads(CONFIG.read_text(encoding="utf-8"))
    host = str(cfg.get("ssh_host") or "")
    key = Path(str(cfg.get("ssh_key_path") or ""))
    token = Path(str(cfg.get("sync_token_file") or ""))
    mode = oct(CONFIG.stat().st_mode & 0o777)
    result = {
        "config_present": True,
        "config_mode": mode,
        "ssh_host": host,
        "host_class": "lightsail" if host == NEW_HOST else "legacy_ec2" if host == OLD_HOST else "unexpected",
        "ssh_key_basename": key.name,
        "ssh_key_exists": key.is_file(),
        "ssh_key_permissions": oct(key.stat().st_mode & 0o777) if key.is_file() else None,
        "public_url_matches": str(cfg.get("public_url") or "").rstrip("/") == "https://ota.ioant.com",
        "remote_root_matches": cfg.get("remote_root") == "/srv/ils-adhoc-ota",
        "token_file_basename": token.name,
        "token_file_exists": token.is_file(),
        "token_file_length_valid": token.is_file() and len(token.read_text().strip()) >= 32,
    }
    print(json.dumps(result, ensure_ascii=False, indent=2), flush=True)


if __name__ == "__main__":
    main()
