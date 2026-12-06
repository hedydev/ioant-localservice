#!/usr/bin/env python3
"""Read-only audit of the exact prior local diagnostic package and current runner.
No export, upload, chmod, install or credential access."""
import os,stat,subprocess,json,collections,re
from pathlib import Path
base=Path.home()/"Library/Caches/ioant-Clip-InternalTestFlight/mac603-local-export-b7j1mcl3"
assert base.is_dir() and not base.is_symlink()
old=os.umask(0o022);os.umask(old)
print("RUNNER_INHERITED_UMASK",oct(old),flush=True)
pkgs=list((base/"export").glob("*.pkg"))
assert len(pkgs)==1 and not pkgs[0].is_symlink()
for bom in (base/"expanded").rglob("Bom"):
    assert bom.is_file() and not bom.is_symlink()
    raw=subprocess.check_output(["/usr/bin/lsbom","-p","fm",str(bom)],text=True,timeout=20)
    bad=[];counts=collections.Counter()
    for line in raw.splitlines():
        fields=line.split("\t")
        if len(fields)!=2:continue
        path,mode=fields
        try:m=int(mode,8)
        except ValueError:continue
        if stat.S_ISLNK(m):continue
        kind="directory" if stat.S_ISDIR(m) else "file"
        counts[(kind,oct(stat.S_IMODE(m)))]+=1
        req=0o055 if kind=="directory" else 0o044
        if m&req!=req:bad.append({"path":path,"mode":oct(m)})
    print("PACKAGE_BOM",json.dumps({"entries":sum(counts.values()),"counts":[[*k,v] for k,v in sorted(counts.items())],"unreadable":bad[:40],"unreadable_count":len(bad)}),flush=True)
# Read only the modes of the expanded package metadata and payload, excluding links.
bad=[]
for p in (base/"expanded").rglob("*"):
    mode=p.lstat().st_mode
    if stat.S_ISLNK(mode):continue
    req=0o055 if stat.S_ISDIR(mode) else 0o044
    if mode&req!=req:bad.append({"path":str(p.relative_to(base/"expanded")),"mode":oct(stat.S_IMODE(mode))})
print("EXPANDED_ALL_UNREADABLE",json.dumps({"count":len(bad),"entries":bad[:40]}),flush=True)
print("CLIP_MAC_PACKAGE_READ_ONLY_AUDIT_COMPLETE",flush=True)
