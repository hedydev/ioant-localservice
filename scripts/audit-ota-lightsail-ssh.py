#!/usr/bin/env python3
"""Read-only Lightsail SSH reachability/firewall audit; no AWS mutations."""
import ipaddress
import json
import os
from pathlib import Path
import shutil
import socket
import subprocess
import urllib.request

ROOT = Path(__file__).resolve().parents[1]
CONFIG = ROOT / ".localservice" / "ota-gateway.json"
INSTANCE = "ioant-ls-wfk-20261026"
REGION = "ap-southeast-1"
PROFILE = "hedydev-sg"
EXPECTED_PUBLIC_IP = "13.213.140.184"


def aws_binary():
    found = shutil.which("aws")
    if found:
        return found
    for candidate in (
        Path("/opt/homebrew/bin/aws"),
        Path("/usr/local/bin/aws"),
        Path.home() / ".local/bin/aws",
        Path.home() / "bin/aws",
    ):
        if candidate.is_file() and os.access(candidate, os.X_OK):
            return str(candidate)
    return None


def aws_json(binary, args):
    command = [binary, "--profile", PROFILE, "--region", REGION] + args + ["--output", "json"]
    try:
        proc = subprocess.run(command, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                              text=True, timeout=25, check=False)
    except subprocess.TimeoutExpired:
        return None, "aws_request_timeout"
    except OSError:
        return None, "aws_cli_unavailable"
    if proc.returncode != 0:
        error = (proc.stderr or "").lower()
        if "unable to locate credentials" in error or "expiredtoken" in error:
            return None, "aws_credentials_unavailable"
        if "accessdenied" in error or "not authorized" in error:
            return None, "aws_permission_denied"
        return None, "aws_request_failed"
    try:
        return json.loads(proc.stdout), None
    except ValueError:
        return None, "aws_invalid_json"


def current_egress_ip():
    try:
        opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
        with opener.open("https://checkip.amazonaws.com", timeout=6) as response:
            value = response.read(128).decode("ascii", "ignore").strip()
        return ipaddress.ip_address(value)
    except Exception:
        return None


def allowed(cidr, address):
    try:
        return address in ipaddress.ip_network(cidr, strict=False)
    except (ValueError, TypeError):
        return False


def ssh_alias_hostname():
    try:
        cfg = json.loads(CONFIG.read_text(encoding="utf-8"))
        alias = str(cfg.get("ssh_host") or "")
        if not alias:
            return None
        proc = subprocess.run(["ssh", "-G", alias], stdout=subprocess.PIPE,
                              stderr=subprocess.DEVNULL, text=True, timeout=8, check=False)
        if proc.returncode != 0:
            return None
        for line in proc.stdout.splitlines():
            if line.startswith("hostname "):
                return line.split(None, 1)[1].strip()
    except (OSError, ValueError, subprocess.TimeoutExpired):
        pass
    return None


def dns_addresses(host):
    try:
        return sorted({item[4][0] for item in socket.getaddrinfo(host, None, type=socket.SOCK_STREAM)})
    except OSError:
        return []


def main():
    binary = aws_binary()
    result = {
        "read_only": True,
        "instance": INSTANCE,
        "region": REGION,
        "aws_profile": PROFILE,
        "aws_cli_found": bool(binary),
        "aws_cli_name": Path(binary).name if binary else None,
        "instance_query": "pending",
        "firewall_query": "pending",
        "instance_state": None,
        "actual_public_ip": None,
        "actual_private_ip": None,
        "expected_public_ip": EXPECTED_PUBLIC_IP,
        "public_ip_matches_expected": None,
        "ota_dns_matches_instance_public_ip": None,
        "ssh_alias_resolves_to_instance_private_ip": None,
        "ssh_port_22": None,
        "http_port_80": None,
        "https_port_443": None,
        "current_egress_ip_allowed_for_ssh": None,
        "ssh_port_22_unrestricted": None,
        "ssh_allowed_source_rule_count": None,
    }
    if not binary:
        result["instance_query"] = "aws_cli_unavailable"
        result["firewall_query"] = "aws_cli_unavailable"
        result["result"] = "AUDIT_INCOMPLETE"
        print(json.dumps(result, ensure_ascii=False, indent=2), flush=True)
        return

    instance, error = aws_json(binary, ["lightsail", "get-instance", "--instance-name", INSTANCE])
    if error:
        result["instance_query"] = error
    else:
        item = instance.get("instance") or {}
        result["instance_query"] = "ok"
        result["instance_state"] = item.get("state", {}).get("name")
        public_ip = item.get("publicIpAddress")
        private_ip = item.get("privateIpAddress")
        result["actual_public_ip"] = public_ip
        result["actual_private_ip"] = private_ip
        result["public_ip_matches_expected"] = public_ip == EXPECTED_PUBLIC_IP
        result["ota_dns_matches_instance_public_ip"] = public_ip in dns_addresses("ota.ioant.com")
        result["ssh_alias_resolves_to_instance_private_ip"] = ssh_alias_hostname() == private_ip

    ports, error = aws_json(binary, ["lightsail", "get-instance-port-states", "--instance-name", INSTANCE])
    if error:
        result["firewall_query"] = error
    else:
        result["firewall_query"] = "ok"
        address = current_egress_ip()
        by_port = {}
        for item in ports.get("portStates") or []:
            start = item.get("fromPort")
            end = item.get("toPort")
            if not isinstance(start, int) or not isinstance(end, int):
                continue
            cidrs = list(item.get("cidrs") or []) + list(item.get("ipv6Cidrs") or [])
            row = {"state": item.get("state"), "cidrs": cidrs}
            for port in range(start, end + 1):
                by_port[port] = row
        for port, key in ((22, "ssh_port_22"), (80, "http_port_80"), (443, "https_port_443")):
            row = by_port.get(port)
            result[key] = row.get("state") if row else "no_rule"
            if port == 22 and row:
                cidrs = row["cidrs"]
                result["ssh_allowed_source_rule_count"] = len(cidrs)
                result["ssh_port_22_unrestricted"] = any(c in ("0.0.0.0/0", "::/0") for c in cidrs)
                if address is not None:
                    result["current_egress_ip_allowed_for_ssh"] = any(allowed(c, address) for c in cidrs)

    if result["instance_query"] == "ok" and result["firewall_query"] == "ok":
        if result["instance_state"] != "running":
            result["result"] = "INSTANCE_NOT_RUNNING"
        elif result["ota_dns_matches_instance_public_ip"] is not True:
            result["result"] = "OTA_DNS_INSTANCE_MISMATCH"
        elif result["ssh_alias_resolves_to_instance_private_ip"] is not True:
            result["result"] = "SSH_ALIAS_TARGET_MISMATCH"
        elif result["ssh_port_22"] != "open":
            result["result"] = "SSH_FIREWALL_NOT_OPEN"
        elif result["current_egress_ip_allowed_for_ssh"] is False:
            result["result"] = "PUBLIC_SSH_EGRESS_NOT_ALLOWED_PRIVATE_ALIAS_EXPECTED"
        elif result["current_egress_ip_allowed_for_ssh"] is None:
            result["result"] = "EGRESS_ALLOWLIST_UNVERIFIED"
        else:
            result["result"] = "SSH_FIREWALL_PRECHECK_PASS"
    else:
        result["result"] = "AUDIT_INCOMPLETE"

    print(json.dumps(result, ensure_ascii=False, indent=2), flush=True)


if __name__ == "__main__":
    main()
