#!/usr/bin/env python3
"""Compare the existing 603 archive with a fresh LOCAL Xcode export.
No upload, new build, provisioning changes, source modification or installation."""
import collections,json,os,plistlib,stat,subprocess,tempfile
from pathlib import Path
base=Path.home()/"Library/Caches/ioant-Clip-InternalTestFlight/macos-46dbac5-603"
archive=base/"Clip.xcarchive"
assert archive.is_dir() and not archive.is_symlink()
receipt=json.loads((base/"internal-testflight-archive.json").read_text())
assert receipt["build"]=="603" and receipt["internal_only"] is True and receipt["public_release_allowed"] is False
def inspect(app,label):
    counts=collections.Counter()
    bad=[]
    for p in [app,*app.rglob("*")]:
        s=p.lstat()
        if stat.S_ISLNK(s.st_mode):continue
        mode=stat.S_IMODE(s.st_mode)
        isdir=stat.S_ISDIR(s.st_mode)
        counts[("dir" if isdir else "file",oct(mode))]+=1
        required=0o055 if isdir else 0o044
        if mode&required!=required:bad.append({"path":str(p.relative_to(app)),"mode":oct(mode),"uid":s.st_uid})
    print(label,json.dumps({"counts":[[*k,v] for k,v in sorted(counts.items())],"unreadable":bad[:50],"unreadable_count":len(bad)}),flush=True)
def run(cmd,log,timeout):
    with log.open("xb") as f:
        p=subprocess.run(cmd,stdout=f,stderr=subprocess.STDOUT,timeout=timeout)
    print("LOCAL_STAGE",cmd[0],p.returncode,flush=True)
    if p.returncode:raise RuntimeError("Local diagnostic failed; inspect retained log, no upload")
inspect(archive/"Products/Applications/ioant-Clip-macOS.app","ARCHIVE_MODES")
options=plistlib.loads((base/"InternalTestFlightOptions.plist").read_bytes())
assert options.get("destination")=="upload" and options.get("testFlightInternalTestingOnly") is True and options.get("method")=="app-store-connect"
options["destination"]="export"
os.umask(0o077)
output=Path(tempfile.mkdtemp(prefix="mac603-local-export-077-",dir=base.parent))
print("DIAGNOSTIC_DIRECTORY",output,flush=True)
opt=output/"LocalExportOptions.plist"
with opt.open("xb") as f:plistlib.dump(options,f)
run(["/usr/bin/xcodebuild","-exportArchive","-archivePath",str(archive),"-exportPath",str(output/"export"),"-exportOptionsPlist",str(opt)],output/"export.log",420)
pkgs=list((output/"export").glob("*.pkg"))
assert len(pkgs)==1 and not pkgs[0].is_symlink()
run(["/usr/sbin/pkgutil","--expand-full",str(pkgs[0]),str(output/"expanded")],output/"expand.log",120)
apps=[p for p in (output/"expanded").rglob("ioant-Clip-macOS.app") if p.is_dir() and not p.is_symlink()]
assert len(apps)==1
inspect(apps[0],"XCODE_EXPORTED_PAYLOAD_MODES_077")
for bom in (output/"expanded").rglob("Bom"):
    assert bom.is_file() and not bom.is_symlink()
    lines=subprocess.check_output(["/usr/bin/lsbom","-p","fm",str(bom)],text=True,timeout=20)
    counts=collections.Counter();bad=[]
    for line in lines.splitlines():
        fields=line.split("\t")
        if len(fields)!=2:continue
        name,raw=fields
        try:mode=int(raw,8)
        except ValueError:continue
        if name=="." and mode==0:continue
        if stat.S_ISLNK(mode):continue
        directory=stat.S_ISDIR(mode)
        counts[("dir" if directory else "file",oct(stat.S_IMODE(mode)))]+=1
        need=0o055 if directory else 0o044
        if mode&need!=need:bad.append({"path":name,"mode":oct(stat.S_IMODE(mode))})
    print("PACKAGE_BOM_077",json.dumps({"counts":[[*k,v] for k,v in sorted(counts.items())],"unreadable":bad[:50],"unreadable_count":len(bad)}),flush=True)
print("CLIP_MAC603_LOCAL_EXPORT_077_DIAGNOSTIC_COMPLETE; no upload",flush=True)
