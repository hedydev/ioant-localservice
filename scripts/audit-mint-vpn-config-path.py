#!/usr/bin/env python3
"""Read saved v2rayA endpoint metadata and current local proxy configuration, no secrets."""
import base64,json,os,pathlib,re,shutil,subprocess
def run(args,timeout=12,source=None):
    try:return subprocess.run(args,input=source,text=True,capture_output=True,timeout=timeout)
    except (OSError,subprocess.TimeoutExpired):return None
for profile in ("hedydev-sg","default"):
    aws=next((str(p) for p in [pathlib.Path(shutil.which("aws") or "/nonexistent"),pathlib.Path("/usr/local/bin/aws"),pathlib.Path("/usr/local/aws-cli/v2/current/bin/aws"),pathlib.Path("/opt/homebrew/bin/aws"),pathlib.Path.home()/".local/bin/aws"] if p.is_file()),"/nonexistent")
    p=run([aws,"lightsail","get-instances","--region","ap-southeast-1","--profile",profile,"--query","instances[].{name:name,ip:publicIpAddress,state:state.name}","--output","json","--no-cli-pager"],20)
    if p and p.returncode==0:
        print(json.dumps({"aws_profile":profile,"nodes":[x for x in json.loads(p.stdout) if any(y in x["name"].lower() for y in ("dev","wfk","wtf"))]}),flush=True)
        break
    e=p.stderr.lower() if p else ""
    print(json.dumps({"aws_profile":profile,"aws_executable_exists":pathlib.Path(aws).is_file(),"error_class":next((s for s in ("expired","unable to locate credentials","profile","accessdenied","could not connect","proxy","ssl","not found","invalidclienttokenid","unrecognizedclient","login") if s in e),"other_or_unavailable")}),flush=True)
# Inspect only local Clash node name / server metadata, never print full YAML.
home=pathlib.Path.home()
roots=[home/".config/clash",home/".config/clash-verge",home/".config/mihomo",home/"Library/Application Support/ClashX Meta",home/"Library/Application Support/ClashX",home/"Library/Application Support/io.github.clash-verge-rev.clash-verge-rev"]
seen=set()
def emit(name,server,source):
    if not re.search(r"(?i)(dev|wfk|wtf)",name):return
    if not re.fullmatch(r"[a-zA-Z0-9][a-zA-Z0-9.:-]{0,252}",server):return
    key=(name,server)
    if key not in seen:seen.add(key);print(json.dumps({"mac_saved_node":name[:80],"server":server,"source":source}),flush=True)
for root in roots:
    if not root.is_dir():continue
    for p in list(root.glob("*.y*ml"))+list(root.glob("profiles/*.y*ml")):
        try:
            if p.stat().st_size>4*1024*1024:continue
            raw=p.read_text()
            for m in re.finditer(r"(?m)^\s*-\s*\{([^\n]+)\}",raw):
                fields=dict((k,v.strip().strip("'\042")) for k,v in re.findall(r"(name|server):\s*([^,}]+)",m.group(1)))
                if fields.get("name") and fields.get("server"):emit(fields["name"],fields["server"],p.name)
            for m in re.finditer(r"(?m)^\s*-\s+name:\s*(.+?)\s*$([\s\S]*?)(?=^\s*-\s+name:|\Z)",raw):
                host=re.search(r"(?m)^\s+server:\s*([^\s#]+)",m.group(2))
                if host:emit(m.group(1).strip("'\042"),host.group(1).strip("'\042"),p.name)
        except (OSError,UnicodeError):pass
remote=r'''
import base64,json,pathlib,re,subprocess,urllib.request,urllib.error
def run(args):
    try:return subprocess.run(args,capture_output=True,timeout=8)
    except (OSError,subprocess.TimeoutExpired):return None
def read(p):
    try:
        if p.is_file() and p.stat().st_size<=16*1024*1024:return p.read_bytes()
    except OSError:pass
    x=run(["sudo","-n","cat",str(p)])
    if x and x.returncode==0 and len(x.stdout)<=16*1024*1024:return x.stdout
    return None
def safehost(host):return isinstance(host,str) and bool(re.fullmatch(r"[a-zA-Z0-9][a-zA-Z0-9.:-]{0,252}",host))
rows=set()
def record(obj,origin):
    if not isinstance(obj,dict):return
    host=obj.get("add",obj.get("address",obj.get("server")))
    port=obj.get("port",obj.get("server_port"))
    name=obj.get("ps",obj.get("name",obj.get("remarks","")))
    if safehost(host) and (isinstance(port,int) or isinstance(port,str) and port.isdigit()):
        # Only emit recognizable node labels, never arbitrary metadata.
        label=next((x for x in ("dev","wfk","wtf") if isinstance(name,str) and x in name.lower()),"other")
        rows.add((origin,label,host,int(port)))
    for k,v in obj.items():
        if isinstance(v,dict):record(v,origin)
        elif isinstance(v,list):
            for a in v:
                if isinstance(a,dict):record(a,origin)
def scan(raw,origin):
    # BoltDB stores JSON values and/or encoded VMess URIs. Extract endpoint fields only.
    for m in re.finditer(rb'vmess://([A-Za-z0-9_+/=-]{20,8192})',raw):
        try:
            b=m.group(1);record(json.loads(base64.urlsafe_b64decode(b+b"="*((-len(b))%4))),origin)
        except Exception:pass
    text=raw.decode("utf-8","ignore")
    for m in re.finditer(r'\{[^{}\x00]{1,12000}\}',text):
        try:record(json.loads(m.group()),origin)
        except (ValueError,TypeError):pass
    try:record(json.loads(text),origin)
    except (ValueError,TypeError):pass
files=[]
folders={"/etc/v2raya","/var/lib/v2raya","/var/lib/v2rayA","/run/v2raya",str(pathlib.Path.home()/".config/v2raya"),"/etc/v2rayA"}
service=run(["systemctl","show","v2raya","-p","Environment","-p","ExecStart","-p","MainPID"])
if service and service.returncode==0:
    raw=service.stdout.decode(errors="ignore")
    for m in re.finditer(r"(?:V2RAYA_CONFIG=|--config(?:=|\s+))(/[a-zA-Z0-9._/-]+)",raw):
        folders.add(m.group(1))
    m=re.search(r"MainPID=(\d+)",raw)
    if m:
        pid=m.group(1)
        proc=pathlib.Path("/proc")/pid
        for source in (proc/"environ",proc/"cmdline"):
            value=read(source)
            if value:
                for q in re.finditer(rb"(?:V2RAYA_CONFIG=|--config(?:=|\x00))(/[a-zA-Z0-9._/-]+)",value):
                    folders.add(q.group(1).decode())
sudo=run(["sudo","-n","true"])
directories=[]
for folder in sorted(folders):
    p=pathlib.Path(folder)
    listing=run(["sudo","-n","find",str(p),"-maxdepth","2","-type","f","-print"]) if sudo and sudo.returncode==0 else None
    directories.append({"path":str(p),"visible":p.is_dir(),"sudo_list":bool(listing and listing.returncode==0)})
    try:
        candidates=[pathlib.Path(x) for x in listing.stdout.decode(errors="ignore").splitlines()] if listing and listing.returncode==0 else list(p.iterdir())
        for f in candidates:
            if (f.suffix in (".db",".json",".bolt") or "bolt" in f.name.lower()):
                raw=read(f)
                files.append({"file":str(f),"readable":raw is not None})
                if raw:scan(raw,f.name)
    except OSError:pass
api=[]
opener=urllib.request.build_opener(urllib.request.ProxyHandler({}))
for route in ("/api/touch","/api/connection","/api/setting"):
    try:
        with opener.open("http://127.0.0.1:2017"+route,timeout=3) as r:
            data=json.loads(r.read(2*1024*1024))
            record(data,"v2raya_api")
            api.append({"route":route,"http":r.status})
    except urllib.error.HTTPError as e:api.append({"route":route,"http":e.code})
    except Exception:api.append({"route":route,"status":"unavailable"})
print(json.dumps({"sudo_noninteractive":bool(sudo and sudo.returncode==0),"directories":directories,"storage":files,"api":api,"saved_endpoints":[{"source":a,"label":b,"host":c,"port":d} for a,b,c,d in sorted(rows)]}))
'''
p=run(["/usr/bin/ssh","-o","BatchMode=yes","-o","StrictHostKeyChecking=yes","-o","ConnectTimeout=5","tedz@192.168.0.104","python3","-"],45,remote)
if not p or p.returncode:raise SystemExit("Mint read-only query failed")
print(json.dumps({"mint":json.loads(p.stdout)}),flush=True)
