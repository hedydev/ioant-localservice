#!/usr/bin/env python3
"""Restore ILS OTA access using AWS-attested WFK private SSH.
Only local SSH alias, dedicated public host pin and ILS target may change.
No Clip build, token rotation, gateway restart, firewall or proxy setting change.
"""
import hashlib
import importlib.util
import ipaddress
import json
import os
from pathlib import Path
import re
import shutil
import socket
import subprocess
import sys
import tempfile

ROOT=Path(__file__).resolve().parents[1]
spec=importlib.util.spec_from_file_location("recovery",ROOT/"scripts/recover-current-ota.py")
rec=importlib.util.module_from_spec(spec)
spec.loader.exec_module(rec)
ALIAS="ils-ota-wfk-private"
INSTANCE="ioant-ls-wfk-20261026"
REGION="ap-southeast-1"
KEY=rec.KEY
def run(args,timeout=20,input=None):
    try:return subprocess.run(args,input=input,capture_output=True,text=True,timeout=timeout)
    except (OSError,subprocess.TimeoutExpired):raise RuntimeError("command_timeout_or_unavailable") from None

def atomic(path,data,old=None):
    if path.is_symlink():raise RuntimeError("symlink_config_refused")
    if old is None and path.exists():raise RuntimeError("unexpected_existing_file")
    if old is not None and path.read_bytes()!=old:raise RuntimeError("concurrent_config_change")
    fd,name=tempfile.mkstemp(prefix=".ils-ota-",dir=path.parent)
    try:
        with os.fdopen(fd,"wb") as f:
            os.fchmod(f.fileno(),0o600);f.write(data);f.flush();os.fsync(f.fileno())
        if (old is None and path.exists()) or (old is not None and path.read_bytes()!=old):
            raise RuntimeError("concurrent_config_change")
        os.replace(name,path)
    finally:
        if os.path.exists(name):os.unlink(name)

def main():
    report={"audit":"ILS_OTA_PRIVATE_SSH_REPAIR","state":"blocked","no_clip_build":True,
            "no_gateway_or_token_changes":True,"no_firewall_or_proxy_changes":True,"local_config_changed":False}
    out=Path(os.environ["OPENCLAW_OUTPUT_DIR"])
    try:
        release=rec.rec.selected()
        cfg=json.loads(rec.CONFIG.read_bytes());before=rec.CONFIG.read_bytes()
        if cfg.get("ssh_host") not in (rec.OLD_IP,rec.PREVIOUS_IP,rec.OBSERVED_IP,rec.DOMAIN,ALIAS) or cfg.get("public_url","").rstrip("/")!=rec.rec.BASE or cfg.get("remote_root")!="/srv/ils-adhoc-ota" or cfg.get("ssh_user")!="ubuntu":
            raise RuntimeError("unexpected_existing_ota_config")
        if not KEY.is_file():raise RuntimeError("existing_ssh_key_missing")
        binary=next((str(p) for p in (Path("/opt/homebrew/bin/aws"),Path("/usr/local/bin/aws")) if p.is_file()),None) or shutil.which("aws")
        if not binary:raise RuntimeError("aws_cli_missing")
        def aws(*args):
            p=run([binary,*args,"--profile","hedydev-sg","--region",REGION,"--no-cli-pager","--no-cli-auto-prompt","--output","json","--cli-connect-timeout","5","--cli-read-timeout","8"],25)
            if p.returncode:
                lower=p.stderr.lower()
                m=re.search(r"\(([A-Za-z0-9]{3,64})\)",p.stderr)
                category=m.group(1) if m else (
                    "login_expired" if any(x in lower for x in ("expired","reauthenticate","aws login","login session")) else
                    "credentials_unavailable" if "credentials" in lower else
                    "endpoint_unavailable" if "endpoint" in lower else "cli_failed")
                report["aws_failed_operation"]=" ".join(args[:2])
                report["aws_error_category"]=category
                raise RuntimeError("aws_read_failed")
            return json.loads(p.stdout)
        who=aws("sts","get-caller-identity")
        if who.get("Account")!="761948847297":raise RuntimeError("aws_account_unverified")
        inst=aws("lightsail","get-instance","--instance-name",INSTANCE)["instance"]
        public=inst["publicIpAddress"];private=inst["privateIpAddress"]
        if inst["state"]["name"]!="running" or not ipaddress.IPv4Address(public).is_global or not ipaddress.IPv4Address(private).is_private:
            raise RuntimeError("wfk_instance_invalid")
        dns={x[4][0] for x in socket.getaddrinfo(rec.DOMAIN,443,type=socket.SOCK_STREAM)}
        report["dns_matches_aws"]=public in dns
        report["aws_public_ip"]=public
        if public not in dns:raise RuntimeError("ota_dns_does_not_match_attested_wfk")
        keys=aws("lightsail","get-instance-access-details","--instance-name",INSTANCE,"--protocol","ssh","--query","accessDetails.hostKeys")
        pins=set()
        for x in keys:
            if x.get("algorithm")=="ssh-ed25519":
                raw=x.get("publicKey","").split()
                if len(raw)>=2 and raw[0]=="ssh-ed25519":pins.add(raw[1])
                elif len(raw)==1:pins.add(raw[0])
        if len(pins)!=1:raise RuntimeError("aws_host_pin_unavailable")
        pin=next(iter(pins))
        if not re.fullmatch(r"[A-Za-z0-9+/]+={0,2}",pin):raise RuntimeError("invalid_host_pin")
        # Only use the known WFK egress; do not send private RFC1918 traffic to an unrelated proxy.
        p=run(["/usr/bin/curl","-4","-fsS","--proxy","socks5h://127.0.0.1:7897","--noproxy","","--connect-timeout","4","--max-time","8","https://checkip.amazonaws.com"],12)
        report["proxy_exit_matches_wfk"]=p.returncode==0 and p.stdout.strip()==public
        if not report["proxy_exit_matches_wfk"]:raise RuntimeError("existing_proxy_exit_not_wfk")
        token=Path(cfg["sync_token_file"]).read_text().strip()
        if len(token)<32:raise RuntimeError("invalid_local_token")
        expected=hashlib.sha256(token.encode()).hexdigest()
        req=rec.urllib.request.Request(rec.rec.BASE+"/api/ils/devices/pending",headers={"Authorization":"Bearer "+token})
        with rec.urllib.request.urlopen(req,timeout=12) as resp:
            if resp.status!=200 or not isinstance(json.loads(resp.read(2<<20)),list):raise RuntimeError("authenticated_https_failed")
        report["authenticated_https"]=True
        with tempfile.TemporaryDirectory(prefix="ils-ota-wfk-") as d:
            known=Path(d)/"known_hosts";known.write_text(ALIAS+" ssh-ed25519 "+pin+"\n");known.chmod(0o600)
            options=["-F","/dev/null","-i",str(KEY),"-o","BatchMode=yes","-o","IdentitiesOnly=yes",
                "-o","StrictHostKeyChecking=yes","-o","UpdateHostKeys=no","-o","GlobalKnownHostsFile=/dev/null",
                "-o","UserKnownHostsFile="+str(known),"-o","HostKeyAlias="+ALIAS,"-o","HostKeyAlgorithms=ssh-ed25519",
                "-o","ProxyCommand=/usr/bin/nc -x 127.0.0.1:7897 -X 5 %h %p","-o","ConnectTimeout=8",
                "-o","ForwardAgent=no"]
            p=run(["/usr/bin/ssh",*options,"ubuntu@"+private,"python3","-"],25,rec.REMOTE)
            if p.returncode or p.stdout.strip()!=expected:raise RuntimeError("pinned_ssh_or_remote_token_mismatch")
            report["pinned_private_ssh"]=True;report["remote_token_matches"]=True
        # Dedicated alias only; existing host entries and global proxy settings stay intact.
        sshdir=Path.home()/".ssh"
        pinfile=sshdir/"known_hosts-ils-ota-wfk"
        pinbytes=(ALIAS+" ssh-ed25519 "+pin+"\n").encode()
        if pinfile.exists():
            if pinfile.is_symlink() or pinfile.read_bytes()!=pinbytes:raise RuntimeError("existing_ota_host_pin_conflicts")
        else:atomic(pinfile,pinbytes)
        config=sshdir/"config"
        old=config.read_bytes() if config.exists() else None
        block=(f"# ILS OTA WFK private route\nHost {ALIAS}\n    HostName {private}\n    User ubuntu\n"
               f"    IdentityFile {KEY}\n    IdentitiesOnly yes\n    BatchMode yes\n"
               f"    HostKeyAlias {ALIAS}\n    UserKnownHostsFile {pinfile}\n"
               "    GlobalKnownHostsFile /dev/null\n    StrictHostKeyChecking yes\n    UpdateHostKeys no\n"
               "    HostKeyAlgorithms ssh-ed25519\n    ForwardAgent no\n    ForwardX11 no\n"
               "    ClearAllForwardings yes\n    ProxyCommand /usr/bin/nc -x 127.0.0.1:7897 -X 5 %h %p\n\n").encode()
        if old and b"# ILS OTA WFK private route\n" in old:
            if not old.startswith(block):raise RuntimeError("existing_ota_alias_requires_review")
        else:
            if old and re.search(rb"(?im)^\s*Host\s+[^\n]*\bils-ota-wfk-private\b",old):
                raise RuntimeError("existing_ota_alias_conflicts")
            if old is not None:
                backup=sshdir/("config.ils-ota-backup-"+__import__("datetime").datetime.now(__import__("datetime").timezone.utc).strftime("%Y%m%dT%H%M%S%fZ"))
                atomic(backup,old)
            atomic(config,block+(old or b""),old)
        # Verify the exact plain ssh invocation used by ILS with persisted config.
        p=run(["/usr/bin/ssh","-i",str(KEY),"-o","IdentitiesOnly=yes","-o","StrictHostKeyChecking=yes","-o","ConnectTimeout=8","ubuntu@"+ALIAS,"python3","-"],25,rec.REMOTE)
        if p.returncode or p.stdout.strip()!=expected:raise RuntimeError("persisted_alias_login_failed")
        report["persisted_alias_verified"]=True
        rec.write_local(before,cfg,ALIAS)
        report["local_config_changed"]=cfg.get("ssh_host")!=ALIAS or cfg.get("ssh_key_path")!=str(KEY)
        state=rec.rec.request("/api/ota-gateway/config",admin=True)
        if not state.get("configured") or state.get("ssh_host")!=ALIAS or state.get("public_url")!=rec.rec.BASE or state.get("remote_root")!="/srv/ils-adhoc-ota":
            raise RuntimeError("ils_local_target_not_accepted")
        report["state"]="ssh_repaired"
        report["release_build"]=str(release["build"])
        report["release_ota_status"]=(rec.rec.selected().get("ota") or {}).get("status")
        return 0
    except Exception as exc:
        report["reason"]=str(exc) if isinstance(exc,RuntimeError) else type(exc).__name__
        return 1
    finally:
        (out/"ils-ota-private-ssh-repair.json").write_text(json.dumps(report,indent=2)+"\n")
        print(json.dumps(report,sort_keys=True))
if __name__=="__main__":sys.exit(main())
