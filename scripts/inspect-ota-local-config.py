#!/usr/bin/env python3
"""Read-only safe metadata inspection of the Mac-local OTA gateway config."""
import json
import os
from pathlib import Path
import subprocess

ROOT = Path(__file__).resolve().parents[1]
CONFIG = ROOT / ".localservice" / "ota-gateway.json"
OLD_HOST = "52.77.167.119"
NEW_HOST = "13.213.140.184"


def ssh_config(host):
    if not host:
        return {"ssh_config_readable": False}
    try:
        proc = subprocess.run(
            ["ssh", "-G", host],
            stdout=subprocess.PIPE,
            stderr=subprocess.DEVNULL,
            text=True,
            timeout=8,
            check=False,
        )
    except (OSError, subprocess.TimeoutExpired):
        return {"ssh_config_readable": False}
    if proc.returncode != 0:
        return {"ssh_config_readable": False}
    values = {}
    for line in proc.stdout.splitlines():
        parts = line.split(None, 1)
        if len(parts) == 2 and parts[0] in {
            "hostname", "user", "port", "identityfile", "proxyjump", "hostkeyalias"
        }:
            values.setdefault(parts[0], []).append(parts[1])
    identity = values.get("identityfile", [""])[0]
    resolved = values.get("hostname", [""])[0]
    return {
        "ssh_config_readable": True,
        "ssh_resolved_hostname": resolved,
        "ssh_resolved_host_class": (
            "lightsail" if resolved == NEW_HOST else
            "legacy_ec2" if resolved == OLD_HOST else
            "other"
        ),
        "ssh_user": values.get("user", [""])[0],
        "ssh_port": values.get("port", [""])[0],
        "ssh_identity_basename": Path(identity).name if identity else "",
        "ssh_proxyjump_configured": bool(values.get("proxyjump", [""])[0]),
        "ssh_hostkeyalias_configured": bool(values.get("hostkeyalias", [""])[0]),
    }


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
        "host_class": "lightsail" if host == NEW_HOST else "legacy_ec2" if host == OLD_HOST else "alias_or_unexpected",
        "ssh_key_basename": key.name,
        "ssh_key_exists": key.is_file(),
        "ssh_key_permissions": oct(key.stat().st_mode & 0o777) if key.is_file() else None,
        "public_url_matches": str(cfg.get("public_url") or "").rstrip("/") == "https://ota.ioant.com",
        "remote_root_matches": cfg.get("remote_root") == "/srv/ils-adhoc-ota",
        "token_file_basename": token.name,
        "token_file_exists": token.is_file(),
        "token_file_length_valid": token.is_file() and len(token.read_text().strip()) >= 32,
    }
    result.update(ssh_config(host))
    print(json.dumps(result, ensure_ascii=False, indent=2), flush=True)


if __name__ == "__main__":
    main()
