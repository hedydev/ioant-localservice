#!/usr/bin/env python3
"""Inspect exact archived Mac bundle modes and tracked references only; no mutations."""
from pathlib import Path
import collections,json,os,stat,subprocess
root=Path(__file__).resolve().parents[1]
clip=root.parent/"ioant-Clip"
for repo in (clip,root):
    p=subprocess.run(["git","-C",str(repo),"grep","-l","-E",r"com\.ioant\.clip\.store|extension_prefix|\.endswith\(.*safari|\.endswith\(.*share"],capture_output=True,text=True,timeout=20)
    if p.returncode not in (0,1):raise SystemExit("reference scan unavailable")
    print("CLIP_ID_REFERENCES",repo.name,json.dumps(p.stdout.splitlines()),flush=True)
app=Path.home()/"Library/Caches/ioant-Clip-InternalTestFlight/macos-d417544-601/Clip.xcarchive/Products/Applications/ioant-Clip-macOS.app"
if not app.is_dir() or app.is_symlink():raise SystemExit("archive unavailable")
counts=collections.Counter()
bad=[]
for p in [app,*app.rglob("*")]:
    s=p.lstat()
    if stat.S_ISLNK(s.st_mode):continue
    mode=stat.S_IMODE(s.st_mode)
    directory=stat.S_ISDIR(s.st_mode)
    counts[("dir" if directory else "file",oct(mode))]+=1
    required=0o055 if directory else 0o044
    if mode&required!=required:
        bad.append({"path":str(p.relative_to(app)),"mode":oct(mode),"dir":directory})
print("MAC_ARCHIVE_MODE_COUNTS",json.dumps([[*k,v] for k,v in sorted(counts.items())]),flush=True)
print("MAC_ARCHIVE_UNREADABLE",len(bad),json.dumps(bad[:40]),flush=True)
