package service
import(
 "bytes"
 "context"
 "os"
 "path/filepath"
 "strings"
 "testing"
)
func TestProjectSigningBuildGate(t *testing.T){
 root:=t.TempDir()
 profile:=ReleaseProfile{ID:"store",Lane:"ios-appstore"}
 var log bytes.Buffer
 calls:=0
 selected:=&codeSigningIdentity{Hash:"selected"}
 good:=true
 eval:=func(_ context.Context,_ ReleaseProfile,r signingProjectRequirement,id *codeSigningIdentity)(projectSigningReport,error){
  calls++
  if id!=selected{t.Fatal("selected identity lost")}
  status:="declared_checks_passed";if !good{status="needs_attention"}
  return projectSigningReport{Targets:[]signingTargetCheck{{Target:r.Targets[0].Target,BundleID:r.Targets[0].BundleID,Status:status,Message:"fixture"}}},nil
 }
 run:=func()error{return runDeclaredSigningGate(context.Background(),root,"demo",profile,selected,&log,eval)}
 if err:=run();err!=nil||calls!=0||!strings.Contains(log.String(),"skipped"){t.Fatal(err,calls,log.String())}
 if err:=os.MkdirAll(filepath.Join(root,".ils"),0700);err!=nil{t.Fatal(err)}
 if err:=os.WriteFile(filepath.Join(root,".ils","project.json"),[]byte(testSigningManifest),0600);err!=nil{t.Fatal(err)}
 if err:=run();err!=nil||calls!=1{t.Fatal(err,calls)}
 good=false
 if err:=run();err==nil||!strings.Contains(err.Error(),"com.example.app")||calls!=2{t.Fatal(err,calls)}
 profile.Lane="ios-adhoc"
 if err:=run();err!=nil||calls!=2{t.Fatal("legacy lane changed",err,calls)}
 profile.Lane="macos-appstore"
 if err:=run();err==nil||calls!=2{t.Fatal("mismatched declaration accepted",err,calls)}
}
