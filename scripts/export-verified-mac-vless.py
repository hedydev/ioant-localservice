#!/usr/bin/env python3
"""Extract only the two current Mac VLESS/REALITY nodes for local import.
No credentials in stdout, Git, SSH, or tool artifacts. No VPN changes.
"""
import json, os, pathlib, re, subprocess, sys, tempfile, urllib.parse, uuid
home=pathlib.Path.home()
roots=[home/".config/clash",home/".config/clash.meta",home/".config/clash-meta",home/".config/mihomo",home/".config/clash-verge",home/"Library/Application Support/ClashX Meta",home/"Library/Application Support/ClashX",home/"Library/Application Support/ClashX.Meta",home/"Library/Application Support/io.github.clash-verge-rev.clash-verge-rev",home/"Library/Application Support/clash-verge",home/"Library/Application Support/Clash Verge"]
paths=set()
active=set()
try:
    raw=subprocess.check_output(["/bin/ps","-axo","command="],text=True,timeout=5)
    import shlex
    for line in raw.splitlines():
        if not re.search(r"(?i)(clash|mihomo)",line):continue
        try:args=shlex.split(line.strip())
        except ValueError:continue
        for i,arg in enumerate(args):
            if arg in ("-f","--config") and i+1<len(args):
                p=pathlib.Path(args[i+1]).expanduser()
                if p.is_file():active.add(p.resolve())
            if arg in ("-d","--home-dir") and i+1<len(args):
                p=pathlib.Path(args[i+1]).expanduser()
                if p.is_dir():
                    roots.append(p)
                    for f in (p/"config.yaml",p/"config.yml"):
                        if f.is_file():active.add(f.resolve())
except Exception:pass
for root in roots:
    if not root.is_dir():continue
    for pattern in ("*.yaml","*.yml","profiles/*.yaml","profiles/*.yml","configs/*.yaml","configs/*.yml","proxy_providers/*.yaml","proxy-providers/*.yaml","proxy_provider/*.yaml"):
        for p in root.glob(pattern):
            try:
                if p.is_file() and p.stat().st_size<=8*1024*1024:paths.add(p.resolve())
            except OSError:pass
paths.update(active)
def load(p):
    try:
        import yaml
        return yaml.safe_load(p.read_text())
    except ImportError:
        # macOS system Ruby YAML parser, with no arbitrary object loading.
        cmd=["/usr/bin/ruby","-ryaml","-rjson","-e","print JSON.generate(YAML.safe_load(File.read(ARGV[0]), aliases: true))",str(p)]
        r=subprocess.run(cmd,capture_output=True,text=True,timeout=8)
        if r.returncode==0:return json.loads(r.stdout)
    except Exception:pass
    return None
def label(name):
    if not isinstance(name,str):return None
    if re.search(r"(?i)(?:^|[^a-z0-9])dev(?:$|[^a-z0-9])",name):return "dev"
    if re.search(r"(?i)(?:^|[^a-z0-9])(?:wfk|wtf)(?:$|[^a-z0-9])",name):return "wfk"
    return None
def convert(n):
    if n.get("type")!="vless":return None
    reality=n.get("reality-opts") or {}
    if not isinstance(reality,dict) or not reality.get("public-key"):return None
    host=n.get("server");port=int(n["port"]);uid=str(uuid.UUID(str(n["uuid"])))
    if not isinstance(host,str) or not re.fullmatch(r"[a-zA-Z0-9][a-zA-Z0-9.-]*",host) or not 0<port<65536:return None
    if n.get("network","tcp") not in ("tcp",""):return None
    sni=n.get("servername") or n.get("sni")
    pbk=reality["public-key"]
    sid=str(reality.get("short-id",""))
    fp=n.get("client-fingerprint") or n.get("fingerprint")
    flow=n.get("flow")
    if not sni or not fp or flow!="xtls-rprx-vision" or not re.fullmatch(r"[A-Za-z0-9_-]{43}",pbk) or not re.fullmatch(r"(?:[0-9a-fA-F]{2}){0,8}",sid):return None
    params={"encryption":"none","security":"reality","type":"tcp","sni":sni,"fp":fp,"pbk":pbk,"sid":sid,"flow":flow}
    if reality.get("spider-x"):params["spx"]=reality["spider-x"]
    return "vless://"+uid+"@"+host+":"+str(port)+"?"+urllib.parse.urlencode(params)+"#"+urllib.parse.quote(label(n["name"])),host,port

# The observed updated two-node cached profile, not the obsolete Desktop export.
source=home/"Library/Caches/com.MetaCubeX.ClashX.meta/cacheConfigs/94BEB555-610B-4BBC-880C-6868BB3B5978.yaml"
d=load(source)
if not isinstance(d,dict):raise SystemExit("Updated profile unreadable")
expected={"dev":("13.228.218.141",8443),"wfk":("13.214.67.164",28443)}
selected={};nodes={}
for n in d.get("proxies",[]):
    if not isinstance(n,dict):continue
    k=label(n.get("name"))
    if not k:continue
    v=convert(n)
    if not v or tuple(v[1:])!=expected[k] or k in selected:raise SystemExit("Unexpected updated node metadata")
    selected[k]=v[0];nodes[k]=n
if set(selected)!=set(expected):raise SystemExit("Missing updated nodes")
# Verify the cached node independently of the running Mac proxy, using its
# existing Mihomo binary in a temporary loopback-only process. No system proxy,
# routing rules, firewall, or running app configuration is changed.
import socket,time,shutil
binaries=[]
try:
    import shlex
    raw=subprocess.check_output(["/bin/ps","-axo","command="],text=True,timeout=5)
    for line in raw.splitlines():
        try:args=shlex.split(line.strip())
        except ValueError:continue
        if not args:continue
        b=pathlib.Path(args[0])
        if b.is_absolute() and b.is_file() and re.search(r"(?i)(mihomo|clash(?:-meta)?)$",b.name):binaries.append(b)
except Exception:pass
for app in (pathlib.Path("/Applications/ClashX Meta.app"),pathlib.Path("/Applications/ClashX.meta.app"),pathlib.Path("/Applications/ClashX Meta.app")):
    for pattern in ("Contents/Resources/mihomo","Contents/Resources/clash","Contents/Resources/clash-meta","Contents/MacOS/mihomo","Contents/MacOS/clash"):
        b=app/pattern
        if b.is_file() and os.access(b,os.X_OK):binaries.append(b)
for name in ("mihomo","clash-meta","clash"):
    x=shutil.which(name)
    if x:binaries.append(pathlib.Path(x))
binary=next((b for b in binaries if os.access(b,os.X_OK)),None)
if binary is None:raise SystemExit("Mihomo executable not found; no verified export")
for k,node in nodes.items():
    with tempfile.TemporaryDirectory(prefix="ils-vless-check-") as tmp:
        with socket.socket() as sock:
            sock.bind(("127.0.0.1",0));port=sock.getsockname()[1]
        conf={"mixed-port":port,"allow-lan":False,"bind-address":"127.0.0.1","mode":"rule","log-level":"silent","ipv6":False,"proxies":[node],"rules":["MATCH,"+node["name"]]}
        path=pathlib.Path(tmp)/"test.json"
        fd=os.open(path,os.O_WRONLY|os.O_CREAT|os.O_EXCL,0o600)
        with os.fdopen(fd,"w") as f:json.dump(conf,f)
        proc=subprocess.Popen([str(binary),"-d",tmp,"-f",str(path)],stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)
        try:
            for _ in range(30):
                if proc.poll() is not None:raise RuntimeError("Independent proxy failed to start")
                try:
                    with socket.create_connection(("127.0.0.1",port),timeout=.2):break
                except OSError:time.sleep(.2)
            result=subprocess.run(["/usr/bin/curl","--silent","--show-error","--noproxy","","--proxy","http://127.0.0.1:"+str(port),"--connect-timeout","8","--max-time","15","-o","/dev/null","-w","%{http_code}","https://www.google.com/generate_204"],capture_output=True,text=True,timeout=20)
            passed=result.returncode==0 and result.stdout.strip()=="204"
            print(json.dumps({"node":k,"host":expected[k][0],"port":expected[k][1],"https_204":passed}),flush=True)
            if not passed:raise RuntimeError("Node verification failed; no export")
        finally:
            if proc.poll() is None:
                proc.terminate()
                try:proc.wait(timeout=3)
                except subprocess.TimeoutExpired:proc.kill();proc.wait()
outdir=home/"Library/Application Support/ILS"
outdir.mkdir(mode=0o700,parents=True,exist_ok=True)
if outdir.is_symlink():raise SystemExit("Unsafe output directory")
out=outdir/"mint-vless-import.txt"
if out.is_symlink():raise SystemExit("Unsafe output file")
fd,tmp=tempfile.mkstemp(prefix=".mint-vless-",dir=outdir)
try:
    with os.fdopen(fd,"w") as f:
        os.fchmod(f.fileno(),0o600);f.write("\n".join(selected[k] for k in ("dev","wfk"))+"\n");f.flush();os.fsync(f.fileno())
    os.replace(tmp,out)
finally:
    if os.path.exists(tmp):os.unlink(tmp)
print("LOCAL_PRIVATE_EXPORT_READY nodes=2 mode=0600",flush=True)
