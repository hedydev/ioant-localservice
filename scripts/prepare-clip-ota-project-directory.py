#!/usr/bin/env python3
"""Prepare only the missing Clip project release directory, preserve existing OTA data."""
import importlib.util,json,os,shlex,subprocess
from pathlib import Path
ROOT=Path(__file__).resolve().parents[1]
spec=importlib.util.spec_from_file_location("rec",ROOT/"scripts/recover-clip-ota-321.py")
rec=importlib.util.module_from_spec(spec);spec.loader.exec_module(rec)
r=rec.selected()
if (r.get("ota") or {}).get("status")!="failed" or (r.get("ota") or {}).get("last_error")!="cannot create OTA Gateway release directory":
    raise RuntimeError("Expected failed release state not present; reconcile first")
cfg=rec.request("/api/ota-gateway/config",admin=True)
if not cfg.get("configured") or cfg.get("ssh_host")!="ils-ota-wfk-private" or cfg.get("remote_root")!="/srv/ils-adhoc-ota":raise RuntimeError("OTA target not verified")
local=json.loads((ROOT/".localservice/ota-gateway.json").read_text())
remote=r"""
import json,os,pwd,stat,subprocess
from pathlib import Path
root=Path('/srv/ils-adhoc-ota/releases')
project=root/'ioant-clip'
user=pwd.getpwnam('ubuntu')
if root.resolve(strict=True)!=root or not root.is_dir() or not os.access(root,os.X_OK):raise SystemExit('OTA root rejected')
if os.geteuid()!=user.pw_uid:raise SystemExit('Unexpected SSH user')
if subprocess.run(['systemctl','is-active','--quiet','ils-ota-gateway'],timeout=5).returncode:raise SystemExit('Gateway inactive')
before=root.stat()
created=False
if not project.exists() and not project.is_symlink():
    # Exclusive creation; never chmod/chown an existing directory.
    subprocess.run(['sudo','-n','/usr/bin/python3','-c',
        "import os,sys; p=sys.argv[1]; os.mkdir(p,0o755); os.chown(p,int(sys.argv[2]),int(sys.argv[3])); os.chmod(p,0o755)",
        str(project),str(user.pw_uid),str(user.pw_gid)],check=True,timeout=10)
    created=True
info=project.lstat()
if not stat.S_ISDIR(info.st_mode) or project.resolve(strict=True)!=project or info.st_uid!=user.pw_uid or not os.access(project,os.W_OK|os.X_OK):
    raise SystemExit('Clip directory ownership or access rejected')
if (project/'8c0a33c6d02a4f2480d44af23f0f249f').exists():raise SystemExit('Existing release requires reconciliation')
after=root.stat()
assert (before.st_uid,before.st_gid,before.st_mode)==(after.st_uid,after.st_gid,after.st_mode)
print(json.dumps({'created_clip_project_directory':created,'clip_project_writable':True,'parent_permissions_unchanged':True,'gateway_active':True,'existing_release_absent':True}))
"""
p=subprocess.run(["/usr/bin/ssh","-i",local["ssh_key_path"],"-o","BatchMode=yes","-o","IdentitiesOnly=yes","-o","StrictHostKeyChecking=yes","-o","ConnectTimeout=8","ubuntu@ils-ota-wfk-private","python3 -c "+shlex.quote(remote)],capture_output=True,text=True,timeout=30)
if p.returncode:raise RuntimeError("Clip directory preparation not confirmed; inspect before retry")
print(json.dumps(json.loads(p.stdout),sort_keys=True))
