#!/usr/bin/env python3
"""Read exact two internal-upload attempts; never reupload or touch archives."""
import hashlib,json,re
from pathlib import Path

def redact(line):
    line=re.sub(r'/Users/[^/\s]+(?:/[^\s"<>]+)*','[local-path]',line)
    line=re.sub(r'[\w.+-]+@[\w.-]+\.[A-Za-z]{2,}','[email]',line)
    line=re.sub(r'(?i)(bearer\s+|(?:token|password|authorization|api.?key|secret|issuer.?id|key.?id)\s*[:=]\s*)[^\s,;]+',r'\1[redacted]',line)
    line=re.sub(r'eyJ[A-Za-z0-9_.-]{20,}','[redacted-jwt]',line)
    line=re.sub(r'https?://[^\s<>"\']+','[url]',line)
    return line[:1500]

def diagnostics(raw):
    lines=raw.splitlines()
    selected=[]
    for line in lines:
        if re.search(r'(?i)\b(error|failed|failure|invalid|ITMS-\d+|denied|exception|not supported|unable to|missing|rejected)\b',line):
            # Never include credentials, request headers, or raw transport bodies.
            if re.search(r'(?i)(authorization|bearer|private.key|password|token|api.?key|request.body|response.body|authenticationKey)',line):
                continue
            text=redact(line.strip())
            if text and text not in selected:selected.append(text)
    return selected[-25:]

def main():
    base=Path.home()/"Library/Caches/ioant-Clip-InternalTestFlight"
    for platform,build in (("ios","600"),("macos","601")):
        out=base/(platform+"-d417544-"+build)
        print("CLIP_UPLOAD_DIAGNOSTICS",platform,build,flush=True)
        for name in ("internal-testflight-upload-attempt.json","internal-testflight-upload-result.json"):
            p=out/name
            if not p.is_file() or p.is_symlink():
                print(name,"absent",flush=True);continue
            data=json.loads(p.read_text())
            allowed=("platform","build","source","internal_only","internal_only_requested","xcode_exit_success","apple_upload_states","apple_readback_succeeded")
            print(name,json.dumps({k:data[k] for k in allowed if k in data}),flush=True)
        p=out/"internal-testflight-upload.log"
        if not p.is_file() or p.is_symlink(): print("log absent",flush=True);continue
        with p.open("rb") as f:
            size=p.stat().st_size;f.seek(max(0,size-1024*1024));tail=f.read()
        print("log bytes",size,"tail sha256",hashlib.sha256(tail).hexdigest(),flush=True)
        for line in diagnostics(tail.decode("utf-8",errors="replace")):print(line,flush=True)
        print("END_DIAGNOSTICS",flush=True)
if __name__=="__main__":main()
