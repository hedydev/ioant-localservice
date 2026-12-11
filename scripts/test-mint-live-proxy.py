#!/usr/bin/env python3
"""Read-only live proxy requests from Mint. No proxy credentials or config changes."""
import json,subprocess
remote=r'''
import concurrent.futures,json,os,re,socket,subprocess
def run(args,timeout=15):
    try:return subprocess.run(args,capture_output=True,text=True,timeout=timeout)
    except (OSError,subprocess.TimeoutExpired):return None
p=run(["ss","-lntH"])
ports=set()
if p and p.returncode==0:
    for line in p.stdout.splitlines():
        cols=line.split()
        if len(cols)>3:
            try:ports.add(int(cols[3].rsplit(":",1)[-1]))
            except ValueError:pass
print(json.dumps({"hostname":socket.gethostname(),"candidate_listeners":sorted(ports.intersection({2017,20170,20171,20172,20173,1080,1081,7890,7891,7892,8080,8118}))}),flush=True)
names=[]
for pid in os.listdir("/proc"):
    if not pid.isdigit():continue
    try:
        name=open("/proc/"+pid+"/comm").read().strip()
        if re.search(r"(?i)(xray|v2ray|mihomo|clash|sing-box)",name):names.append(name)
    except OSError:pass
print(json.dumps({"proxy_processes":sorted(set(names))}),flush=True)
targets={"google":"https://www.google.com/generate_204","github":"https://github.com/","openai":"https://chatgpt.com/"}
def check(task):
    mode,proxy,label,url=task
    args=["curl","-sS","--connect-timeout","5","--max-time","12","-o","/dev/null","-w","%{http_code} %{time_total}"]
    if proxy:args+=["--noproxy","","--proxy",proxy]
    else:args+=["--noproxy","*","--proxy",""]
    p=run(args+[url])
    status="000";seconds=None
    if p and len(p.stdout.split())==2:
        status,secs=p.stdout.split()
        try:seconds=round(float(secs),3)
        except ValueError:pass
    return {"mode":mode,"target":label,"http":status,"seconds":seconds,"curl_exit":p.returncode if p else None}
modes=[("default_network_no_explicit_proxy",None)]
for port,proto in ((20170,"socks5h"),(20171,"http"),(20172,"http"),(1080,"socks5h"),(7890,"http"),(7891,"socks5h")):
    if port in ports:modes.append((proto+":"+str(port),proto+"://127.0.0.1:"+str(port)))
tasks=[(m,p,k,v) for m,p in modes for k,v in targets.items()]
with concurrent.futures.ThreadPoolExecutor(max_workers=8) as pool:
    for result in pool.map(check,tasks):print(json.dumps(result),flush=True)
# A public IP request through every reachable explicit proxy identifies egress,
# not private configuration or authentication material.
for m,p in modes:
    if p is None:continue
    r=run(["curl","-fsS","--noproxy","","--proxy",p,"--connect-timeout","5","--max-time","10","https://api.ipify.org"])
    if r and r.returncode==0:
        import ipaddress
        try:ip=str(ipaddress.ip_address(r.stdout.strip()))
        except ValueError:continue
        print(json.dumps({"mode":m,"egress_ip":ip}),flush=True)
'''
p=subprocess.run(["/usr/bin/ssh","-o","BatchMode=yes","-o","StrictHostKeyChecking=yes","-o","ConnectTimeout=5","tedz@192.168.0.104","python3","-"],input=remote,text=True,capture_output=True,timeout=110)
if p.stdout:print(p.stdout,end="",flush=True)
if p.returncode:raise SystemExit("Mint SSH or test execution failed")
