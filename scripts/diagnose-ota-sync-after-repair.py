#!/usr/bin/env python3
"""Inspect failed OTA sync without writing any remote artifact or credential."""
import importlib.util,json,os,subprocess
from pathlib import Path
ROOT=Path(__file__).resolve().parents[1]
spec=importlib.util.spec_from_file_location("rec",ROOT/"scripts/recover-clip-ota-321.py")
rec=importlib.util.module_from_spec(spec);spec.loader.exec_module(rec)
r=rec.selected()
cfg=rec.request("/api/ota-gateway/config",admin=True)
ota=r.get("ota") or {}
allowed=("cannot create OTA Gateway release directory","failed to upload IPA to OTA Gateway","failed to upload OTA manifest","failed to finalize OTA Gateway release directory","OTA Gateway public file is unreachable","OTA Gateway public file verification failed","Release IPA file was not found")
err=ota.get("last_error","")
report={"status":ota.get("status"),"last_error":err if err in allowed else "other" if err else None,"configured":cfg.get("configured"),"alias":cfg.get("ssh_host"),"artifact_size_matches":False}
artifact=ROOT/".localservice/artifacts"/rec.RELEASE
if artifact.is_file():report["artifact_size_matches"]=artifact.stat().st_size==r.get("size")
cfgraw=json.loads((ROOT/".localservice/ota-gateway.json").read_text())
options=["-i",cfgraw["ssh_key_path"],"-o","IdentitiesOnly=yes","-o","StrictHostKeyChecking=accept-new","-o","ConnectTimeout=12","-o","ServerAliveInterval=20","-o","ServerAliveCountMax=3"]
remote="""import os,json,pathlib,shutil
p=pathlib.Path('/srv/ils-adhoc-ota/releases')
q=p/'ioant-clip'
r=q/'8c0a33c6d02a4f2480d44af23f0f249f'
print(json.dumps({'root_exists':p.is_dir(),'root_writable':os.access(p,os.W_OK),'project_exists':q.is_dir(),'project_writable':os.access(q,os.W_OK) if q.exists() else None,'release_exists':r.exists(),'free_mib':shutil.disk_usage(p).free//1048576 if p.is_dir() else None,'ipa_exists':(r/'app.ipa').is_file(),'manifest_exists':(r/'manifest.plist').is_file()}))
"""
import shlex
p=subprocess.run(["/usr/bin/ssh",*options,"ubuntu@ils-ota-wfk-private","python3 -c "+shlex.quote(remote)],capture_output=True,text=True,timeout=30)
report["exact_ils_ssh_options_exit"]=p.returncode
if p.returncode==0:report["remote"]=json.loads(p.stdout)
else:
    err=p.stderr.lower()
    report["ssh_failure"]="host_key" if "host key" in err else "permission" if "permission denied" in err else "timeout" if "timed out" in err else "other"
q=subprocess.run(["/usr/sbin/lsof","-nP","-iTCP:8787","-sTCP:LISTEN","-Fp"],capture_output=True,text=True,timeout=5)
pids=[v[1:] for v in q.stdout.splitlines() if v.startswith("p") and v[1:].isdigit()]
report["ils_listener_found"]=bool(pids)
for pid in pids[:1]:
    p=subprocess.run(["/bin/ps","-o","user=,comm=","-p",pid],capture_output=True,text=True,timeout=5)
    report["ils_process_same_user"]=p.stdout.strip().split()[0]==os.environ.get("USER") if p.stdout.strip() else None
    report["ils_process_pid"]=int(pid)
print(json.dumps(report,sort_keys=True))
