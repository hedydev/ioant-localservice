#!/usr/bin/env python3
"""Read-only safe metadata inspection of the Mac-local OTA gateway config."""
import json
from pathlib import Path
import subprocess

ROOT = Path(__file__).resolve().parents[1]
CONFIG = ROOT / ".localservice" / "ota-gateway.json"
OLD_HOST = "52.77.167.119"
NEW_HOST = "13.213.140.184"
NEW_KEY = Path.home() / ".ssh/ioant-lightsail-20261026"


def run(args, timeout=12):
    try:
        return subprocess.run(args, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                              text=True, timeout=timeout, check=False)
    except (OSError, subprocess.TimeoutExpired):
        return None


def ssh_config(host):
    proc = run(["ssh", "-G", host], timeout=8) if host else None
    if not proc or proc.returncode != 0:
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
            "legacy_ec2" if resolved == OLD_HOST else "other"
        ),
        "ssh_user": values.get("user", [""])[0],
        "ssh_port": values.get("port", [""])[0],
        "ssh_identity_basename": Path(identity).name if identity else "",
        "ssh_proxyjump_configured": bool(values.get("proxyjump", [""])[0]),
        "ssh_hostkeyalias_configured": bool(values.get("hostkeyalias", [""])[0]),
    }


def probe_ssh(alias_mode):
    if not NEW_KEY.is_file():
        return "key_missing"
    common = [
        "ssh", "-i", str(NEW_KEY), "-o", "BatchMode=yes",
        "-o", "IdentitiesOnly=yes", "-o", "StrictHostKeyChecking=yes",
        "-o", "ConnectTimeout=8",
    ]
    if alias_mode:
        args = common + ["-o", "HostName=" + NEW_HOST, "ils-ota-wfk-private", "true"]
    else:
        args = common + ["ubuntu@" + NEW_HOST, "true"]
    proc = run(args, timeout=12)
    if proc is None:
        return "probe_timeout_or_exec_error"
    if proc.returncode == 0:
        return "connected"
    error = (proc.stderr or "").lower()
    if "host key verification failed" in error or "no such identity" in error:
        return "host_key_or_identity_unverified"
    if "connection timed out" in error or "operation timed out" in error:
        return "connection_timeout"
    if "no route to host" in error or "network is unreachable" in error:
        return "no_route"
    if "connection refused" in error:
        return "connection_refused"
    if "permission denied" in error:
        return "authentication_denied"
    return "ssh_failed_other"


def probe_current_alias(host):
    if not host or not NEW_KEY.is_file():
        return "alias_or_key_missing"
    args = [
        "ssh", "-i", str(NEW_KEY), "-o", "BatchMode=yes",
        "-o", "IdentitiesOnly=yes", "-o", "StrictHostKeyChecking=yes",
        "-o", "ConnectTimeout=8", host, "true",
    ]
    proc = run(args, timeout=12)
    if proc is None:
        return "probe_timeout_or_exec_error"
    if proc.returncode == 0:
        return "connected"
    error = (proc.stderr or "").lower()
    if "host key verification failed" in error or "no such identity" in error:
        return "host_key_or_identity_unverified"
    if "connection timed out" in error or "operation timed out" in error:
        return "connection_timeout"
    if "no route to host" in error or "network is unreachable" in error:
        return "no_route"
    if "connection refused" in error:
        return "connection_refused"
    if "permission denied" in error:
        return "authentication_denied"
    return "ssh_failed_other"


def main():
    if not CONFIG.is_file():
        raise SystemExit("LOCAL_OTA_CONFIG_MISSING")
    cfg = json.loads(CONFIG.read_text(encoding="utf-8"))
    host = str(cfg.get("ssh_host") or "")
    key = Path(str(cfg.get("ssh_key_path") or ""))
    token = Path(str(cfg.get("sync_token_file") or ""))
    result = {
        "config_present": True,
        "config_mode": oct(CONFIG.stat().st_mode & 0o777),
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
        "new_lightsail_key_exists": NEW_KEY.is_file(),
    }
    result.update(ssh_config(host))
    result["current_alias_ssh_probe"] = probe_current_alias(host)
    result["new_lightsail_direct_ssh_probe"] = probe_ssh(False)
    result["new_lightsail_via_existing_alias_hostkey_probe"] = probe_ssh(True)
    print(json.dumps(result, ensure_ascii=False, indent=2), flush=True)


if __name__ == "__main__":
    main()
