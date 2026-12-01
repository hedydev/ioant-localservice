#!/usr/bin/env python3
"""Recover the ILS gateway after a DNS/IP migration, with identity guards.

Never send the local secret over SSH. Verify the remote token digest locally,
verify authenticated public HTTPS, then change only the local gateway target.
"""
import datetime
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import re
import socket
import subprocess
import tempfile
import urllib.request

ROOT=Path(__file__).resolve().parents[1]
CONFIG=ROOT/".localservice/ota-gateway.json"
DOMAIN="ota.ioant.com"
OBSERVED_IP="13.214.67.164"
PREVIOUS_IP="13.213.140.184"
OLD_IP="52.77.167.119"
KEY=Path.home()/".ssh/ioant-lightsail-20261026"
spec=importlib.util.spec_from_file_location("recovery",ROOT/"scripts/recover-clip-ota-321.py")
rec=importlib.util.module_from_spec(spec)
spec.loader.exec_module(rec)

REMOTE=r"""
import hashlib,subprocess,pathlib
p=subprocess.run(["sudo","-n","cat","/etc/ils-ota-gateway/sync-token"],capture_output=True,timeout=8)
if p.returncode!=0 or len(p.stdout.strip())<32:raise SystemExit(2)
if not pathlib.Path("/srv/ils-adhoc-ota").is_dir():raise SystemExit(3)
if subprocess.run(["systemctl","is-active","--quiet","ils-ota-gateway"],timeout=5).returncode:raise SystemExit(4)
print(hashlib.sha256(p.stdout.strip()).hexdigest())
"""

def ssh(host, options, expected):
    args=["ssh","-i",str(KEY),"-o","BatchMode=yes","-o","IdentitiesOnly=yes",
          "-o","ForwardAgent=no","-o","ConnectTimeout=8"]+options+["ubuntu@"+host,"python3","-"]
    try:
        p=subprocess.run(args,input=REMOTE,text=True,capture_output=True,timeout=20)
    except (OSError,subprocess.TimeoutExpired):
        return False,"timeout_or_unavailable"
    if p.returncode==0:
        return p.stdout.strip()==expected,"remote_identity_verified" if p.stdout.strip()==expected else "token_mismatch"
    err=p.stderr.lower()
    if "remote host identification has changed" in err or "host key verification failed" in err:
        return False,"host_key_unverified"
    if "timed out" in err:
        return False,"timeout"
    if "permission denied" in err:
        return False,"permission_denied"
    return False,"ssh_or_remote_service_failed"

def write_local(before,cfg,host):
    if CONFIG.read_bytes()!=before:raise RuntimeError("Config changed concurrently")
    new=dict(cfg,ssh_host=host,ssh_key_path=str(KEY))
    if new==cfg:return
    stamp=datetime.datetime.now(datetime.timezone.utc).strftime("%Y%m%dT%H%M%S%fZ")
    backup=CONFIG.with_name(CONFIG.name+".backup-"+stamp)
    with backup.open("xb") as f:
        os.fchmod(f.fileno(),0o600);f.write(before);f.flush();os.fsync(f.fileno())
    fd,name=tempfile.mkstemp(prefix=".ota-gateway-",dir=CONFIG.parent)
    try:
        with os.fdopen(fd,"w") as f:
            os.fchmod(f.fileno(),0o600);json.dump(new,f,indent=2);f.write("\n");f.flush();os.fsync(f.fileno())
        if CONFIG.read_bytes()!=before:raise RuntimeError("Config changed concurrently")
        os.replace(name,CONFIG)
    finally:
        if os.path.exists(name):os.unlink(name)

def main():
    r=rec.selected()
    before=CONFIG.read_bytes();cfg=json.loads(before)
    if cfg.get("ssh_host") not in (OLD_IP,PREVIOUS_IP,OBSERVED_IP,DOMAIN) or cfg.get("public_url","").rstrip("/")!=rec.BASE or cfg.get("remote_root")!="/srv/ils-adhoc-ota" or cfg.get("ssh_user")!="ubuntu":
        raise RuntimeError("Unexpected local config; no modification")
    if not KEY.is_file():raise RuntimeError("Expected Lightsail key unavailable")
    dns={x[4][0] for x in socket.getaddrinfo(DOMAIN,22,type=socket.SOCK_STREAM)}
    if OBSERVED_IP not in dns:raise RuntimeError("DNS changed again; no upload")
    token=Path(cfg["sync_token_file"]).read_text().strip()
    if len(token)<32:raise RuntimeError("Local gateway token invalid")
    expected=hashlib.sha256(token.encode()).hexdigest()
    request=urllib.request.Request(rec.BASE+"/api/ils/devices/pending",headers={"Authorization":"Bearer "+token})
    with urllib.request.build_opener(urllib.request.ProxyHandler({})).open(request,timeout=12) as resp:
        if resp.status!=200 or not isinstance(json.loads(resp.read(2<<20)),list):raise RuntimeError("Authenticated HTTPS check failed")
    print("AUTHENTICATED_HTTPS_OK",flush=True)
    target=None
    for host in (DOMAIN,OBSERVED_IP):
        ok,reason=ssh(host,["-o","StrictHostKeyChecking=yes"],expected)
        print("SSH_STRICT "+host+" "+reason,flush=True)
        if ok:
            target=host;break
        if reason=="token_mismatch":raise RuntimeError("Remote identity mismatch")
    if not target:
        # Use a temporary known-hosts file only. Do not upload or transmit a local
        # token until remote possession of the existing token has been confirmed.
        # Do not bypass a conflicting pre-existing host-key record.
        known=Path.home()/".ssh/known_hosts"
        if known.is_file():
            p=subprocess.run(["ssh-keygen","-F",OBSERVED_IP,"-f",str(known)],capture_output=True,text=True)
            if p.returncode==0 and p.stdout.strip():raise RuntimeError("Existing host pin did not validate; no override")
            p=subprocess.run(["ssh-keygen","-F",DOMAIN,"-f",str(known)],capture_output=True,text=True)
            if p.returncode==0 and p.stdout.strip():raise RuntimeError("Existing domain pin did not validate; no override")
        with tempfile.TemporaryDirectory() as d:
            temp=Path(d)/"known_hosts"
            ok,reason=ssh(OBSERVED_IP,["-o","StrictHostKeyChecking=accept-new","-o","UserKnownHostsFile="+str(temp),"-o","GlobalKnownHostsFile=/dev/null","-o","HashKnownHosts=no"],expected)
            print("SSH_NEW_PIN "+reason,flush=True)
            if not ok:raise RuntimeError("Current server identity not established; no local config changes")
            lines=temp.read_text().splitlines()
            pins=[line for line in lines if line.split() and line.split()[0]==OBSERVED_IP and len(line.split())>=3]
            if not pins:raise RuntimeError("Verified SSH key missing")
            # Persist only the verified public host key for the observed address.
            # No private keys or token material are written here.
            known.parent.mkdir(mode=0o700,exist_ok=True)
            if known.is_file():
                p=subprocess.run(["ssh-keygen","-F",OBSERVED_IP,"-f",str(known)],capture_output=True,text=True)
                if p.returncode==0 and p.stdout.strip():raise RuntimeError("Host pin appeared concurrently")
            with known.open("a",encoding="utf-8") as f:
                os.fchmod(f.fileno(),0o600)
                f.write("\n"+"\n".join(pins)+"\n")
            ok,reason=ssh(OBSERVED_IP,["-o","StrictHostKeyChecking=yes"],expected)
            if not ok:raise RuntimeError("Persisted host pin verification failed: "+reason)
            target=OBSERVED_IP
    print("GATEWAY_IDENTITY_VERIFIED",flush=True)
    write_local(before,cfg,target)
    state=rec.request("/api/ota-gateway/config",admin=True)
    if not state.get("configured") or state.get("ssh_host")!=target or state.get("public_url")!=rec.BASE or state.get("remote_root")!="/srv/ils-adhoc-ota":
        raise RuntimeError("New local OTA config not accepted")
    r=rec.selected()
    status=(r.get("ota") or {}).get("status")
    if status=="synced":
        rec.verify(r);return
    if status=="syncing":raise RuntimeError("Already syncing; do not duplicate")
    print("SYNC_EXISTING_CLIP_RELEASE_ONLY",flush=True)
    rec.request("/api/releases/"+rec.RELEASE+"/ota-sync",method="POST",admin=True,timeout=300)
    rec.verify(rec.selected())

if __name__=="__main__":main()
