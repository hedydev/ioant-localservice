#!/usr/bin/env python3
"""Read-only Mint proxy and live Lightsail node audit. Never print credentials."""
import json,os,pathlib,shutil,subprocess
def run(args, timeout=15, source=None):
    try:return subprocess.run(args,input=source,text=True,capture_output=True,timeout=timeout)
    except (OSError,subprocess.TimeoutExpired):return None
aws=shutil.which("aws") or "/opt/homebrew/bin/aws"
p=run([aws,"lightsail","get-instances","--region","ap-southeast-1","--profile","hedydev-sg","--query","instances[].{name:name,publicIp:publicIpAddress,privateIp:privateIpAddress,state:state.name}","--output","json","--no-cli-pager"],25)
if p and p.returncode==0:
    rows=json.loads(p.stdout)
    print(json.dumps({"lightsail":[x for x in rows if any(w in x["name"].lower() for w in ("dev","wfk","wtf"))]},ensure_ascii=False),flush=True)
else:
    print(json.dumps({"lightsail":"unavailable","reason":"expired_credentials" if p and ("expired" in p.stderr.lower() or "login" in p.stderr.lower()) else "query_failed"}),flush=True)
remote=r'''
import json,os,pathlib,subprocess,re,ipaddress
def command(args):
    try:return subprocess.run(args,text=True,capture_output=True,timeout=8)
    except (OSError,subprocess.TimeoutExpired):return None
def read(path):
    try:
        if path.is_file() and path.stat().st_size<=4*1024*1024:return path.read_text()
    except (OSError,UnicodeError):pass
    p=command(["sudo","-n","cat",str(path)])
    if p and p.returncode==0 and len(p.stdout)<=4*1024*1024:return p.stdout
    return None
out={"hostname":os.uname().nodename,"services":{},"runtime_configs":[],"processes":[],"connections":[]}
for name in ("v2raya","v2ray","xray","tailscaled","ioant-vpn","sing-box","clash","mihomo","wg-quick@wg0"):
    p=command(["systemctl","is-active",name])
    if p and p.stdout.strip() not in ("unknown","inactive",""):out["services"][name]=p.stdout.strip()
paths=set()
for p in pathlib.Path("/proc").glob("[0-9]*"):
    try:
        name=(p/"comm").read_text().strip()
        if not any(x in name.lower() for x in ("v2ray","xray","clash","mihomo","sing-box","ioant-vpn","wireguard")):continue
        out["processes"].append({"name":name,"pid":int(p.name)})
        args=(p/"cmdline").read_bytes().decode(errors="ignore").split("\0")
        for i,a in enumerate(args):
            if a in ("-config","--config","-c") and i+1<len(args) and args[i+1].startswith("/"):paths.add(args[i+1])
            elif a.startswith(("-config=","--config=")) and a.split("=",1)[1].startswith("/"):paths.add(a.split("=",1)[1])
    except (OSError,ValueError):pass
for folder in ("/etc/v2raya","/run/v2raya","/etc/v2ray","/usr/local/etc/v2ray","/etc/xray","/usr/local/etc/xray","/etc/sing-box"):
    paths.update(str(x) for x in pathlib.Path(folder).glob("*.json"))
def safehost(v):
    if not isinstance(v,str) or len(v)>253:return False
    try:ipaddress.ip_address(v);return True
    except ValueError:return bool(re.fullmatch(r"[a-zA-Z0-9][a-zA-Z0-9.-]*",v) and "." in v)
def nodes(v):
    found=[]
    def walk(x):
        if isinstance(x,dict):
            for k,val in x.items():
                if k in ("address","server") and safehost(val):
                    port=x.get("port",x.get("server_port"))
                    found.append({"host":val,"port":port if isinstance(port,int) else None})
                elif isinstance(val,(list,dict)):walk(val)
        elif isinstance(x,list):
            for y in x:walk(y)
    walk(v)
    return found
for path in sorted(paths):
    if not path.endswith(".json"):continue
    raw=read(pathlib.Path(path))
    if raw is None:continue
    try:d=json.loads(raw)
    except ValueError:continue
    if not isinstance(d,dict):continue
    o=[]
    for row in d.get("outbounds",[]):
        if not isinstance(row,dict):continue
        n=nodes(row.get("settings",row))
        if n:o.append({"protocol":row.get("protocol",row.get("type")),"nodes":n})
    if o:out["runtime_configs"].append({"path":path,"outbounds":o})
p=command(["sudo","-n","ss","-ntpH"])
if not p or p.returncode:p=command(["ss","-ntpH"])
if p and p.returncode==0:
    for line in p.stdout.splitlines():
        if any(s in line.lower() for s in ("v2ray","xray","clash","mihomo","sing-box","ioant-vpn")):
            cols=line.split()
            if len(cols)>=5:out["connections"].append({"state":cols[0],"peer":cols[4]})
p=command(["sudo","-n","wg","show","all","endpoints"])
if p and p.returncode==0:
    out["wireguard_endpoints"]=[{"interface":line.split()[0],"peer":line.split()[-1]} for line in p.stdout.splitlines() if len(line.split())>=3]
print(json.dumps(out,ensure_ascii=False))
'''
for host in ("192.168.0.104","100.68.150.18","tedx-linux-mint.tail33bbfc.ts.net"):
    p=run(["/usr/bin/ssh","-o","BatchMode=yes","-o","StrictHostKeyChecking=yes","-o","ConnectTimeout=5","tedz@"+host,"python3","-"],25,remote)
    if p and p.returncode==0:
        print(json.dumps({"ssh_host":host,"mint":json.loads(p.stdout)},ensure_ascii=False),flush=True)
        break
    print(json.dumps({"ssh_host":host,"status":"unreachable","reason":"host_key" if p and "host key" in p.stderr.lower() else "auth_or_connection"}),flush=True)
else:raise SystemExit("Mint SSH not confirmed")
