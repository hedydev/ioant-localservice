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

for p in sorted(paths):
    d=load(p)
    if not isinstance(d,dict):continue
    print(json.dumps({"file":str(p.relative_to(home)) if p.is_relative_to(home) else p.name,"active":p in active,"proxy_count":len(d.get("proxies") or []),"provider_count":len(d.get("proxy-providers") or {})}),flush=True)
    for n in d.get("proxies",[]) or []:
        if not isinstance(n,dict):continue
        name=str(n.get("name",""))[:100]
        host=n.get("server")
        if not isinstance(host,str) or not re.fullmatch(r"[a-zA-Z0-9][a-zA-Z0-9.-]*",host):host="unrecognized"
        opts=n.get("reality-opts")
        opts=opts if isinstance(opts,dict) else {}
        row={"name":name,"host":host,"port":n.get("port"),"type":n.get("type"),"network":n.get("network"),"flow":n.get("flow"),"tls":n.get("tls"),"has_sni":bool(n.get("servername") or n.get("sni")),"has_fingerprint":bool(n.get("client-fingerprint") or n.get("fingerprint")),"has_uuid":bool(n.get("uuid")),"reality_keys":list(opts),"public_key_length":len(str(opts.get("public-key",""))),"short_id_type":type(opts.get("short-id")).__name__,"short_id_length":len(str(opts.get("short-id",""))),"label":label(name)}
        print(json.dumps(row,ensure_ascii=False),flush=True)
