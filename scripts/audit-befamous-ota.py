#!/usr/bin/env python3
"""Read-only BE FAMOUS release, registered build profile and OTA directory diagnosis."""
import hashlib,json,pathlib,subprocess,urllib.request,shlex
root=pathlib.Path(__file__).resolve().parents[1]
data=root/".localservice"
token=(data/"admin-token").read_text().strip()
opener=urllib.request.build_opener(urllib.request.ProxyHandler({}))
def get(path):
    req=urllib.request.Request("http://127.0.0.1:8787"+path,headers={"Authorization":"Bearer "+token})
    with opener.open(req,timeout=15) as r:return json.load(r)
project="be-famous"
rid="b42c1728419ef9c45cf24cd2c5516e28"
source=get("/api/projects/"+project+"/build-source")
profiles=get("/api/projects/"+project+"/release-profiles")
release=next(x for x in get("/api/projects/"+project+"/releases") if x["id"]==rid)
path=data/"artifacts"/rid
print(json.dumps({"source":{k:source.get(k) for k in ("path","branch","current_branch","dirty","blocker")},"profiles":[{k:p.get(k) for k in ("id","platform","lane","environment","architecture","build_type","result_contract","build_command","channel","variant")} for p in profiles],"artifact_size_matches":path.is_file() and path.stat().st_size==release["size"],"artifact_sha_matches":path.is_file() and hashlib.sha256(path.read_bytes()).hexdigest()==release["sha256"]},ensure_ascii=False),flush=True)
cfg=json.loads((data/"ota-gateway.json").read_text())
assert cfg["public_url"].rstrip("/")=="https://ota.ioant.com" and cfg["ssh_host"]=="ils-ota-wfk-private" and cfg["ssh_user"]=="ubuntu" and cfg["remote_root"]=="/srv/ils-adhoc-ota"
remote="""import os,json,stat,pathlib,subprocess,shutil
root=pathlib.Path('/srv/ils-adhoc-ota/releases')
def info(p):
    if not p.exists() and not p.is_symlink():return {'exists':False}
    s=p.lstat()
    return {'exists':True,'directory':stat.S_ISDIR(s.st_mode),'symlink':p.is_symlink(),'uid':s.st_uid,'gid':s.st_gid,'mode':oct(stat.S_IMODE(s.st_mode)),'writable':os.access(p,os.W_OK|os.X_OK)}
project=root/'be-famous'
release=project/'b42c1728419ef9c45cf24cd2c5516e28'
print(json.dumps({'ssh_uid':os.geteuid(),'root':info(root),'project':info(project),'release':info(release),'clip_directory':info(root/'ioant-clip'),'gateway_active':subprocess.run(['systemctl','is-active','--quiet','ils-ota-gateway'],timeout=5).returncode==0,'free_mib':shutil.disk_usage(root).free//1048576}))
"""
p=subprocess.run(["/usr/bin/ssh","-i",cfg["ssh_key_path"],"-o","BatchMode=yes","-o","IdentitiesOnly=yes","-o","StrictHostKeyChecking=yes","-o","ConnectTimeout=8","ubuntu@ils-ota-wfk-private","python3 -c "+shlex.quote(remote)],capture_output=True,text=True,timeout=25)
if p.returncode: print(json.dumps({"ssh_exit":p.returncode,"reason":"permission" if "permission denied" in p.stderr.lower() else "timeout" if "timed out" in p.stderr.lower() else "other"}),flush=True);raise SystemExit(2)
print(json.dumps({"ssh_exit":0,"remote":json.loads(p.stdout)}),flush=True)
