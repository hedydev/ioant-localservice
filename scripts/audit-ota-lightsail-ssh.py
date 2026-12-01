#!/usr/bin/env python3
"""Read-only Lightsail SSH reachability/firewall audit; no AWS mutations."""
import ipaddress
import json
import subprocess
import urllib.request

INSTANCE = "ioant-ls-wfk-20261026"
REGION = "ap-southeast-1"
PROFILE = "hedydev-sg"
EXPECTED_PUBLIC_IP = "13.213.140.184"


def aws_json(args):
    command = ["aws", "--profile", PROFILE, "--region", REGION] + args + ["--output", "json"]
    try:
        proc = subprocess.run(command, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                              text=True, timeout=25, check=False)
    except (OSError, subprocess.TimeoutExpired):
        return None, "aws_cli_unavailable_or_timeout"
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


def main():
    result = {
        "read_only": True,
        "instance": INSTANCE,
        "region": REGION,
        "aws_profile": PROFILE,
        "instance_query": "pending",
        "firewall_query": "pending",
        "instance_state": None,
        "public_ip_matches_expected": None,
        "private_ip_present": None,
        "ssh_port_22": None,
        "http_port_80": None,
        "https_port_443": None,
        "current_egress_ip_allowed_for_ssh": None,
        "ssh_port_22_unrestricted": None,
        "ssh_allowed_source_rule_count": None,
    }

    instance, error = aws_json(["lightsail", "get-instance", "--instance-name", INSTANCE])
    if error:
        result["instance_query"] = error
    else:
        item = instance.get("instance") or {}
        result["instance_query"] = "ok"
        result["instance_state"] = item.get("state", {}).get("name")
        public_ip = item.get("publicIpAddress")
        private_ip = item.get("privateIpAddress")
        result["public_ip_matches_expected"] = public_ip == EXPECTED_PUBLIC_IP
        result["private_ip_present"] = bool(private_ip)

    ports, error = aws_json(["lightsail", "get-instance-port-states", "--instance-name", INSTANCE])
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
            row = {
                "state": item.get("state"),
                "cidrs": cidrs,
            }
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
        elif result["public_ip_matches_expected"] is not True:
            result["result"] = "PUBLIC_IP_MISMATCH"
        elif result["ssh_port_22"] != "open":
            result["result"] = "SSH_FIREWALL_NOT_OPEN"
        elif result["current_egress_ip_allowed_for_ssh"] is False:
            result["result"] = "CURRENT_EGRESS_NOT_ALLOWED"
        elif result["current_egress_ip_allowed_for_ssh"] is None:
            result["result"] = "EGRESS_ALLOWLIST_UNVERIFIED"
        else:
            result["result"] = "SSH_FIREWALL_PRECHECK_PASS"
    else:
        result["result"] = "AUDIT_INCOMPLETE"

    print(json.dumps(result, ensure_ascii=False, indent=2), flush=True)


if __name__ == "__main__":
    main()
