package service

import (
 "os"
 "os/exec"
 "path/filepath"
 "strings"
 "testing"
)

func TestOTAProjectDirectoryCommand(t *testing.T) {
 for _, input := range []struct{root,project string}{{otaManagedRoot,"../escape"},{otaManagedRoot,"a;touch"},{"/srv/../etc","demo"},{"/","demo"},{otaManagedRoot,"-demo"}} {
  if _,err:=otaProjectDirectoryCommand(input.root,input.project);err==nil{t.Fatalf("accepted unsafe path: %+v",input)}
 }
 command,err:=otaProjectDirectoryCommand(otaManagedRoot,"be-famous")
 if err!=nil||!strings.Contains(command,"sudo -n /usr/bin/python3")||!strings.Contains(command,"O_NOFOLLOW")||!strings.Contains(command,"FileExistsError"){t.Fatal("managed initialization guard missing",err)}
 if strings.Contains(command,"chmod -R")||strings.Contains(command,"chown -R")||strings.Contains(command,"rm -rf"){t.Fatal("unexpected recursive mutation")}
}
func TestOTAProjectDirectoryLocalShell(t *testing.T){
 root:=t.TempDir()
 parent:=filepath.Join(root,"releases")
 if err:=os.Mkdir(parent,0755);err!=nil{t.Fatal(err)}
 cmd,err:=otaProjectDirectoryCommand(root,"demo")
 if err!=nil{t.Fatal(err)}
 if strings.Contains(cmd,"sudo"){t.Fatal("custom roots must not elevate")}
 run:=func()error{return exec.Command("/bin/sh","-c",cmd).Run()}
 if err=run();err!=nil{t.Fatal(err)}
 dir:=filepath.Join(parent,"demo")
 marker:=filepath.Join(dir,"keep")
 if err=os.WriteFile(marker,[]byte("existing"),0600);err!=nil{t.Fatal(err)}
 if err=os.Chmod(dir,0700);err!=nil{t.Fatal(err)}
 if err=run();err!=nil{t.Fatal(err)}
 info,err:=os.Stat(dir);if err!=nil||info.Mode().Perm()!=0700{t.Fatal("existing directory changed",err)}
 raw,err:=os.ReadFile(marker);if err!=nil||string(raw)!="existing"{t.Fatal("existing content changed",err)}
 link:=filepath.Join(parent,"linked")
 if err=os.Symlink(dir,link);err!=nil{t.Fatal(err)}
 cmd,err=otaProjectDirectoryCommand(root,"linked");if err!=nil{t.Fatal(err)}
 if err=run();err==nil{t.Fatal("symlink accepted")}
 if err=os.WriteFile(filepath.Join(parent,"file"),[]byte("keep"),0600);err!=nil{t.Fatal(err)}
 cmd,err=otaProjectDirectoryCommand(root,"file");if err!=nil{t.Fatal(err)}
 if err=run();err==nil{t.Fatal("regular file accepted")}
}
