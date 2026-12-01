#!/usr/bin/env python3
"""Local-only OTA SSH target migration; never change tokens or remote services.

Default is plan. The intended path is the private SSH alias already configured
in ~/.ssh/config. Apply only changes local ota-gateway.json and keeps a backup.
"""
import argparse
import datetime
import hashlib
import json
import os
from pathlib import Path
import shutil
import socket
import subprocess
import tempfile
import urllib.request

ROOT = Path(__file__).resolve().parents[1]
CONFIG = ROOT / ".localservice" / "ota-gateway.json"
INSTANCE = "ioant-ls-wfk-20261026"
REGION = "ap-southeast-1"
PROFILE = "hedydev-sg"
TARGET_ALIAS = "ils-ota-wfk-private"
PUBLIC_URL = "https://ota.ioant.com"
EXPECTED_ROOT = "/srv/ils-adhoc-ota"
NEW_KEY = Path.home() / ".ssh/ioant-lightsail-20261026"


def aws_binary():
    found = shutil.which("aws")
    if found:
        return found
    for candidate in (Path("/opt/homebrew/bin/aws"), Path("/usr/local/bin/aws"),
                      Path.home() / ".local/bin/aws", Path.home() / "bin/aws"):
        if candidate.is_file() and os.access(candidate, os.X_OK):
            return str(candidate)
    return None


def lightsail_private_ip():
    binary = aws_binary()
    if not binary:
        raise RuntimeError("AWS CLI unavailable")
    proc = subprocess.run(
        [binary, "--profile", PROFILE, "--region", REGION, "lightsail", "get-instance",
         "--instance-name", INSTANCE, "--output", "json"],
        stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, text=True, timeout=25, check=False
    )
    if proc.returncode != 0:
        raise RuntimeError("Lightsail instance lookup failed")
    data = json.loads(proc.stdout)
    item = data.get("instance") or {}
    if item.get("state", {}).get("name") != "running":
        raise RuntimeError("Lightsail instance is not running")
    return str(item.get("privateIpAddress") or "")


def ssh_settings(host):
    proc = subprocess.run(["ssh", "-G", host], stdout=subprocess.PIPE,
                          stderr=subprocess.DEVNULL, text=True, timeout=8, check=False)
    if proc.returncode != 0:
        raise RuntimeError("SSH alias configuration unavailable")
    values = {}
    for line in proc.stdout.splitlines():
        parts = line.split(None, 1)
        if len(parts) == 2 and parts[0] in {"hostname", "user", "port", "identityfile"}:
            values.setdefault(parts[0], []).append(parts[1])
    return {
        "hostname": values.get("hostname", [""])[0],
        "user": values.get("user", [""])[0],
        "port": values.get("port", [""])[0],
        "identityfile": values.get("identityfile", [""])[0],
    }


def remote_parity(token, host, key):
    expected = hashlib.sha256(token.encode()).hexdigest()
    script = """
import hashlib,subprocess
p=subprocess.run(["sudo","-n","cat","/etc/ils-ota-gateway/sync-token"],
 stdout=subprocess.PIPE,stderr=subprocess.DEVNULL,timeout=12)
if p.returncode!=0 or not p.stdout.strip():
 raise SystemExit(2)
print("TOKEN_PARITY_OK" if hashlib.sha256(p.stdout.strip()).hexdigest()=="__SHA__" else "TOKEN_PARITY_MISMATCH")
""".replace("__SHA__", expected)
    args = ["ssh", "-i", str(key), "-o", "BatchMode=yes", "-o", "IdentitiesOnly=yes",
            "-o", "StrictHostKeyChecking=yes", "-o", "ConnectTimeout=10", host, "python3", "-"]
    proc = subprocess.run(args, input=script, text=True, stdout=subprocess.PIPE,
                           stderr=subprocess.DEVNULL, timeout=25, check=False)
    return proc.returncode == 0 and proc.stdout.strip() == "TOKEN_PARITY_OK"


def https_auth(token):
    req = urllib.request.Request(
        PUBLIC_URL + "/api/ils/devices/pending",
        headers={"Authorization": "Bearer " + token, "Accept": "application/json"}
    )
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
    with opener.open(req, timeout=12) as resp:
        return resp.status == 200 and isinstance(json.loads(resp.read(2 << 20)), list)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--plan", action="store_true", help="read-only default")
    parser.add_argument("--apply", action="store_true", help="local config fields only")
    parser.add_argument("--confirm-local-config-only", action="store_true")
    args = parser.parse_args()
    if args.apply and (args.plan or not args.confirm_local_config_only):
        parser.error("--apply requires --confirm-local-config-only and cannot accompany --plan")
    if args.confirm_local_config_only and not args.apply:
        parser.error("confirmation requires --apply")
    if not CONFIG.is_file():
        print("BLOCKED: local config absent")
        return 2

    try:
        cfg = json.loads(CONFIG.read_text(encoding="utf-8"))
        if str(cfg.get("public_url", "")).rstrip("/") != PUBLIC_URL or cfg.get("remote_root") != EXPECTED_ROOT:
            raise RuntimeError("Unexpected public URL or remote root")
        if not NEW_KEY.is_file():
            raise RuntimeError("Lightsail SSH key unavailable")
        token_file = Path(str(cfg.get("sync_token_file") or ""))
        if not token_file.is_file():
            raise RuntimeError("Local sync token unavailable")
        token = token_file.read_text(encoding="utf-8").strip()
        if len(token) < 32:
            raise RuntimeError("Local sync token invalid")

        private_ip = lightsail_private_ip()
        target = ssh_settings(TARGET_ALIAS)
        if not private_ip or target["hostname"] != private_ip:
            raise RuntimeError("Private SSH alias does not resolve to the current Lightsail instance")
        if target["user"] != "ubuntu" or target["port"] != "22":
            raise RuntimeError("Private SSH alias user or port mismatch")
        if not remote_parity(token, TARGET_ALIAS, NEW_KEY):
            raise RuntimeError("Remote token parity not established through private alias")
        if not https_auth(token):
            raise RuntimeError("Authenticated HTTPS pending GET did not validate")
    except Exception as exc:
        # Report only a bounded reason; never print credentials, paths or command output.
        print("BLOCKED: " + str(exc))
        return 2

    change = cfg.get("ssh_host") != TARGET_ALIAS or str(cfg.get("ssh_key_path") or "") != str(NEW_KEY)
    print("LOCAL_OTA_PRIVATE_ALIAS_PREFLIGHT_PASS")
    print("private_alias_matches_lightsail=true")
    print("remote_token_parity=true")
    print("authenticated_https=true")
    print("changes_required=" + str(change))
    if not args.apply:
        print("PLAN_ONLY: unchanged")
        return 0
    if not change:
        print("ALREADY_CURRENT: no local config write")
        return 0

    # Preserve every other config value and the token file; only SSH target/key fields change.
    before = CONFIG.read_bytes()
    if CONFIG.read_bytes() != before:
        print("BLOCKED: concurrent local config change")
        return 2
    stamp = datetime.datetime.now(datetime.timezone.utc).strftime("%Y%m%dT%H%M%SZ")
    backup = CONFIG.with_name("ota-gateway.json.backup-" + stamp)
    with open(backup, "xb") as handle:
        os.fchmod(handle.fileno(), 0o600)
        handle.write(before)
        handle.flush()
        os.fsync(handle.fileno())
    updated = dict(cfg)
    updated["ssh_host"] = TARGET_ALIAS
    updated["ssh_key_path"] = str(NEW_KEY)
    fd, temp_path = tempfile.mkstemp(prefix="ota-gateway.", suffix=".tmp", dir=CONFIG.parent)
    try:
        with os.fdopen(fd, "w", encoding="utf-8") as handle:
            os.fchmod(handle.fileno(), 0o600)
            json.dump(updated, handle, ensure_ascii=False, indent=2)
            handle.write("\n")
            handle.flush()
            os.fsync(handle.fileno())
        os.replace(temp_path, CONFIG)
    finally:
        if os.path.exists(temp_path):
            os.unlink(temp_path)
    print("LOCAL_OTA_CONFIG_REBOUND_TO_PRIVATE_ALIAS backup retained; no remote mutation")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
