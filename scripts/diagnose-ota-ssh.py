#!/usr/bin/env python3
"""Read-only diagnosis of the ILS OTA transport. No credentials or device IDs printed."""
import json
import os
from pathlib import Path
import socket
import subprocess
import shutil
import concurrent.futures

ROOT=Path(__file__).resolve().parents[1]
HOST="13.213.140.184"
KEY=Path.home()/".ssh/ioant-lightsail-20261026"
cfg=json.loads((ROOT/".localservice/ota-gateway.json").read_text())
print(json.dumps({"local_ssh_host":cfg.get("ssh_host"),"local_expected_key_exists":KEY.is_file(),"configured_key_exists":Path(cfg.get("ssh_key_path","/nonexistent")).is_file(),"dns":sorted({a[4][0] for a in socket.getaddrinfo("ota.ioant.com",443,type=socket.SOCK_STREAM)})}),flush=True)

def classify(s):
    s=s.lower()
    for pattern,label in [("connection timed out","timeout"),("operation timed out","timeout"),("host key verification failed","host_key_verification_failed"),("remote host identification has changed","host_key_changed"),("permission denied","permission_denied"),("connection refused","connection_refused"),("network is unreachable","network_unreachable"),("no route to host","no_route"),("connection closed","connection_closed"),("kex_exchange_identification","kex_failed"),("administratively prohibited","proxy_denied"),("proxy error","proxy_error"),("could not resolve","dns_error")]:
        if pattern in s:return label
    return "other"

def sshtest(label, extra):
    args=["ssh","-i",str(KEY),"-o","BatchMode=yes","-o","IdentitiesOnly=yes","-o","StrictHostKeyChecking=yes","-o","ConnectTimeout=8"]+extra+["ubuntu@"+HOST,"true"]
    try:
        p=subprocess.run(args,capture_output=True,text=True,timeout=14)
        return label,{"ok":p.returncode==0,"exit":p.returncode,"error":None if p.returncode==0 else classify(p.stderr)}
    except subprocess.TimeoutExpired:return label,{"ok":False,"error":"timeout"}
    except OSError:return label,{"ok":False,"error":"process_unavailable"}

def aws():
    exe=shutil.which("aws")
    if not exe:return "aws",{"available":False}
    env=dict(os.environ,AWS_PAGER="",AWS_CLI_AUTO_PROMPT="off")
    args=[exe,"--profile","hedydev-sg","--region","ap-southeast-1","--cli-connect-timeout","8","--cli-read-timeout","10","lightsail"]
    name="ioant-ls-wfk-20261026"
    out={}
    for key,cmd in [("instance",["get-instance","--instance-name",name,"--query","instance.{state:state.name,publicIp:publicIpAddress,isStaticIp:isStaticIp}"]),("ports",["get-instance-port-states","--instance-name",name,"--query","portStates[?fromPort<=`22` && toPort>=`22`].{state:state,protocol:protocol,cidrs:cidrs,cidrListAliases:cidrListAliases}"])]:
        try:
            p=subprocess.run(args+cmd+["--output","json"],env=env,capture_output=True,text=True,timeout=24)
            if p.returncode==0:out[key]=json.loads(p.stdout)
            else:out[key]={"error":"cli_failed","exit":p.returncode}
        except Exception as e:out[key]={"error":type(e).__name__}
    return "aws",out

proxies=[]
for port in (7890,7891,7892,1080,1086,10808,10809):
    try:
        with socket.create_connection(("127.0.0.1",port),timeout=.25) as s:
            s.settimeout(.5)
            s.sendall(b"\x05\x01\x00")
            if s.recv(2)==b"\x05\x00":proxies.append(port)
    except OSError:pass
print("SOCKS5_LOCAL_PORTS="+str(proxies),flush=True)
with concurrent.futures.ThreadPoolExecutor(max_workers=5) as pool:
    futures=[pool.submit(sshtest,"ssh_default",[]),pool.submit(sshtest,"ssh_direct",["-o","ProxyCommand=none","-o","ProxyJump=none"]),pool.submit(aws)]
    for port in proxies[:2]:
        futures.append(pool.submit(sshtest,"ssh_socks_"+str(port),["-o","ProxyCommand=/usr/bin/nc -x 127.0.0.1:"+str(port)+" -X 5 %h %p"]))
    for future in concurrent.futures.as_completed(futures):
        k,v=future.result()
        print(json.dumps({k:v}),flush=True)
