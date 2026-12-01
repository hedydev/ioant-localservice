#!/usr/bin/env python3
"""Test OTA finalize using only disposable files in the authorized Clip project directory.
No release data or server configuration changed."""
import json,os,shlex,subprocess,tempfile,uuid
from pathlib import Path
ROOT=Path(__file__).resolve().parents[1]
cfg=json.loads((ROOT/".localservice/ota-gateway.json").read_text())
if cfg.get("ssh_host")!="ils-ota-wfk-private" or cfg.get("remote_root")!="/srv/ils-adhoc-ota" or cfg.get("ssh_user")!="ubuntu":raise RuntimeError("unexpected_target")
opts=["-i",cfg["ssh_key_path"],"-o","IdentitiesOnly=yes","-o","StrictHostKeyChecking=yes","-o","ConnectTimeout=12","-o","ServerAliveInterval=20","-o","ServerAliveCountMax=3"]
host="ubuntu@ils-ota-wfk-private"
root="/srv/ils-adhoc-ota/releases/ioant-clip"
nonce=uuid.uuid4().hex
stage=root+"/.ils-check-"+nonce+".tmp"
final=root+"/.ils-check-"+nonce
report={"steps":[],"historical_releases_untouched":True}
def run(name,args):
    p=subprocess.run(args,capture_output=True,text=True,timeout=35)
    err=p.stderr.lower()
    reason=next((x for x in ("permission denied","operation not permitted","no such file","not a directory","connection closed","timed out","host key verification failed","connection reset","failure","not found") if x in err),"other") if p.returncode else None
    report["steps"].append({"step":name,"exit":p.returncode,"error":reason})
    return p
def ssh(name,cmd):return run(name,["/usr/bin/ssh",*opts,host,cmd])
try:
    if ssh("mkdir","mkdir -m 0700 -- "+stage).returncode:raise RuntimeError("stage_create_failed")
    with tempfile.TemporaryDirectory() as td:
        p=Path(td)/"dummy";p.write_bytes(b"ILS disposable probe\n")
        for f in ("app.ipa","manifest.plist"):
            if run("scp_"+f,["/usr/bin/scp",*opts,str(p),host+":"+stage+"/"+f]).returncode:raise RuntimeError("probe_scp_failed")
    p=ssh("verify_staged_files","test -f "+stage+"/app.ipa && test -f "+stage+"/manifest.plist && test ! -e "+final)
    if p.returncode:raise RuntimeError("stage_files_missing")
    if ssh("chmod","chmod 0644 -- "+stage+"/app.ipa "+stage+"/manifest.plist").returncode:raise RuntimeError("chmod_failed")
    if ssh("promote","test ! -e "+final+" && mv -T -- "+stage+" "+final).returncode:raise RuntimeError("rename_failed")
    if ssh("verify_final","test -f "+final+"/app.ipa && test -f "+final+"/manifest.plist").returncode:raise RuntimeError("final_verify_failed")
    report["passed"]=True
finally:
    # Only these unique test paths, never a real release path.
    report["cleanup_ok"]=ssh("cleanup","rm -f -- "+stage+"/app.ipa "+stage+"/manifest.plist "+final+"/app.ipa "+final+"/manifest.plist; for p in "+stage+" "+final+"; do if test -d \"$p\"; then rmdir -- \"$p\" || exit 1; fi; done").returncode==0
    print(json.dumps(report,sort_keys=True))
