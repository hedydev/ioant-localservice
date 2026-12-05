package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

func TestStoreCandidateProfiles(t *testing.T) {
	base := ReleaseProfile{ID: "store", Name: "Store candidate", Platform: "macos", Architecture: "arm64", Lane: "macos-appstore", Environment: "Production", ResultContract: "ils-result-v1", BuildCommand: "bash scripts/build.sh"}
	if _, err := normalizeReleaseProfile(base); err != nil {
		t.Fatal(err)
	}
	ios := base
	ios.Platform, ios.Lane = "ios", "ios-appstore"
	if _, err := normalizeReleaseProfile(ios); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{name string; mutate func(*ReleaseProfile)}{
		{"development", func(p *ReleaseProfile){p.Environment="Development"}},
		{"unset", func(p *ReleaseProfile){p.Environment=""}},
		{"legacy", func(p *ReleaseProfile){p.ResultContract=""}},
		{"second command", func(p *ReleaseProfile){p.PackageCommand="upload"}},
		{"wrong platform", func(p *ReleaseProfile){p.Platform="ios"}},
		{"TestFlight dev", func(p *ReleaseProfile){p.Platform="ios";p.Lane="ios-testflight";p.Environment="Development"}},
	} {
		t.Run(tc.name,func(t *testing.T){
			p:=base;tc.mutate(&p)
			if _, err:=normalizeReleaseProfile(p);err==nil {t.Fatal("unsafe profile accepted")}
		})
	}
	legacy:=base
	legacy.Lane,legacy.Environment="macos-test",""
	if got,err:=normalizeReleaseProfile(legacy);err!=nil||got.Environment!=""{t.Fatalf("legacy changed: %+v %v",got,err)}
	sim:=ios
	sim.Lane,sim.Environment="ios-simulator","Production"
	if _,err:=normalizeSimulatorReleaseProfile(sim);err==nil{t.Fatal("Production simulator accepted")}
	raw,_:=json.Marshal(map[string]any{"schema_version":1,"id":"clip","profiles":[]ReleaseProfile{base,iosWithDifferentID(ios)}})
	if profiles,err:=profilesFromProjectManifest(raw,"clip");err!=nil||len(profiles)!=2{t.Fatalf("manifest: %v",err)}
}

func iosWithDifferentID(p ReleaseProfile) ReleaseProfile { p.ID="store-ios";return p }

func TestStoreCandidateResult(t *testing.T) {
	out:=t.TempDir()
	path:=filepath.Join(out,"candidate.pkg")
	if err:=os.WriteFile(path,[]byte("fixture only"),0600);err!=nil{t.Fatal(err)}
	sha,err:=fileSHA256(path)
	if err!=nil{t.Fatal(err)}
	p:=ReleaseProfile{Platform:"macos",Architecture:"arm64",Lane:"macos-appstore",Environment:"Production"}
	base:=BuildResult{SchemaVersion:1,Platform:"macos",Architecture:"arm64",Lane:p.Lane,Status:"succeeded",Environment:"Production",Distribution:"app-store-connect",BundleID:"com.example.app",Version:"1.2.3",Build:"7",Artifact:path,SHA256:sha}
	resolved,err:=filepath.EvalSymlinks(path)
	if err!=nil{t.Fatal(err)}
	if got,err:=validateContractResult(p,base,out);err!=nil||got!=resolved{t.Fatalf("contract fixture rejected: %s %v",got,err)}
	for _, tc:=range []struct{name string;mutate func(*BuildResult)}{
		{"wrong environment",func(r *BuildResult){r.Environment="Development"}},
		{"missing environment",func(r *BuildResult){r.Environment=""}},
		{"wrong distribution",func(r *BuildResult){r.Distribution="developer-id"}},
		{"uploaded",func(r *BuildResult){r.Status="submitted";r.SubmissionResult="upload-succeeded"}},
		{"missing hash",func(r *BuildResult){r.SHA256=""}},
		{"bad hash",func(r *BuildResult){r.SHA256=strings.Repeat("0",64)}},
		{"wrong bundle",func(r *BuildResult){r.BundleID=""}},
	} {t.Run(tc.name,func(t *testing.T){r:=base;tc.mutate(&r);if _,err:=validateContractResult(p,r,out);err==nil{t.Fatal("invalid candidate accepted")}})}
}

func TestStoreCandidateSigningAndCredentials(t *testing.T) {
	team:="ABCDEFGHIJ"
	ids:=[]codeSigningIdentity{{TeamID:team,Identity:"Apple Development: Test"},{TeamID:"ZZZZZZZZZZ",Identity:"Apple Distribution: Other"},{TeamID:team,Identity:"Apple Distribution: Test"}}
	got,err:=selectStoreCandidateSigning(ids,team,"ios")
	if err!=nil||got.Identity!="Apple Distribution: Test"{t.Fatalf("wrong identity: %+v %v",got,err)}
	if _,err:=selectStoreCandidateSigning(ids[:2],team,"ios");err==nil{t.Fatal("wrong signing identity accepted")}
	env:=strings.Join(storeCandidateEnv([]string{"ILS_TOKEN_FILE=private","LOCALSERVICE_TOKEN_FILE=private","ILS_ASC_KEY_PATH=private","ILS_ENVIRONMENT=Production","ILS_PUBLISH_MODE=publish"}),"\n")
	if strings.Contains(env,"private")||strings.Contains(env,"=publish")||!strings.Contains(env,"ILS_PUBLISH_MODE=artifact-only"){t.Fatal("incorrect candidate environment")}
}

func TestStoreCandidateNotPublicDownload(t *testing.T) {
	a:=&App{data:t.TempDir(),token:strings.Repeat("a",32),static:fstest.MapFS{"index.html":&fstest.MapFile{Data:[]byte("ok")}}}
	for _,lane:=range []string{"macos-appstore","ios-appstore"}{
		id:=randomID(16)
		out:=filepath.Join(a.data,"builds",id,"output")
		if err:=os.MkdirAll(out,0700);err!=nil{t.Fatal(err)}
		platform,filename:="macos","candidate.pkg"
		if lane=="ios-appstore"{platform,filename="ios","candidate.ipa"}
		if err:=os.WriteFile(filepath.Join(out,filename),[]byte("not public"),0600);err!=nil{t.Fatal(err)}
		job:=BuildJob{ID:id,ProjectID:"clip",Platform:platform,Lane:lane,Status:"succeeded",Environment:"Production",Result:&BuildResult{Platform:platform,Lane:lane,Status:"succeeded",Artifact:filename,Environment:"Production"}}
		if err:=atomicJSON(a.buildJobPath(id),job);err!=nil{t.Fatal(err)}
		w:=httptest.NewRecorder()
		a.HandlerV2().ServeHTTP(w,httptest.NewRequest(http.MethodGet,"/api/builds/"+id+"/artifact",nil))
		if w.Code==200||strings.Contains(w.Body.String(),"not public"){t.Fatal("candidate leaked through public download")}
	}
	if len(a.internalTestRecords("clip"))!=0{t.Fatal("candidate appeared in public history")}
}

func TestStoreCandidatePrivateCommerceReceipt(t *testing.T){
 out:=t.TempDir()
 artifact:=filepath.Join(out,"candidate.pkg")
 if err:=os.WriteFile(artifact,[]byte("fixture"),0600);err!=nil{t.Fatal(err)}
 hash,err:=fileSHA256(artifact);if err!=nil{t.Fatal(err)}
 yes,no:=true,false
 p:=ReleaseProfile{ID:"commerce",Name:"Private commerce",Platform:"macos",Architecture:"arm64",Lane:"macos-appstore",Environment:"Production",ResultContract:"ils-result-v1",Variant:"commerce-validation",BuildCommand:"bash scripts/build.sh"}
 if _,err:=normalizeReleaseProfile(p);err!=nil{t.Fatal(err)}
 bad:=p;bad.Lane="macos-test";bad.Environment="Development"
 if _,err:=normalizeReleaseProfile(bad);err==nil{t.Fatal("commerce validation accepted in non-Store lane")}
 r:=BuildResult{SchemaVersion:1,Lane:p.Lane,Platform:p.Platform,Architecture:p.Architecture,Environment:p.Environment,Status:"succeeded",Distribution:"app-store-connect",BundleID:"com.ioant.clip",Version:"1.0.0",Build:"490",Artifact:artifact,SHA256:hash,CommerceValidation:&yes,PublicationAllowed:&no,StoreProductID:"com.ioant.clip.pro.lifetime"}
 name:=filepath.Join(out,"commerce-validation-result.json")
 if err:=atomicJSON(name,r);err!=nil{t.Fatal(err)}
 got,err:=readProfileBuildResult(p,out);if err!=nil{t.Fatal(err)}
 if _,err:=validateContractResult(p,got,out);err!=nil{t.Fatal(err)}
 ordinary:=p;ordinary.Variant="default"
 if _,err:=validateContractResult(ordinary,r,out);err==nil{t.Fatal("ordinary profile accepted commerce receipt")}
 for _,x:=range []BuildResult{
  func()BuildResult{x:=r;x.PublicationAllowed=&yes;return x}(),
  func()BuildResult{x:=r;x.PublicationAllowed=nil;return x}(),
  func()BuildResult{x:=r;x.StoreProductID="";return x}(),
  func()BuildResult{x:=r;x.CommerceValidation=nil;return x}(),
 }{if _,err:=validateContractResult(p,x,out);err==nil{t.Fatal("unsafe commerce result accepted")}}
 if err:=atomicJSON(filepath.Join(out,"ils-result.json"),r);err!=nil{t.Fatal(err)}
 if _,err:=readProfileBuildResult(p,out);err==nil{t.Fatal("dual result accepted")}
 if _,err:=readBuildResult(out);err==nil{t.Fatal("ordinary parser accepted private receipt")}
}

func TestStoreCandidateDeclaredIdentitySelection(t *testing.T){
 team:="ABCDEFGHIJ"
 p:=ReleaseProfile{AppleTeamID:team,Platform:"ios"}
 a,b:=strings.Repeat("A",40),strings.Repeat("B",40)
 ids:=[]codeSigningIdentity{{TeamID:team,Identity:"Apple Distribution: Same",Hash:a},{TeamID:team,Identity:"Apple Distribution: Same",Hash:b}}
 req:=signingProjectRequirement{Targets:[]signingTargetRequirement{{Target:"App",BundleID:"com.example.app"},{Target:"Share",BundleID:"com.example.app.share"}}}
 evaluator:=func(allowBoth,unknown bool)projectSigningEvaluator{return func(_ context.Context,_ ReleaseProfile,_ signingProjectRequirement,id *codeSigningIdentity)(projectSigningReport,error){
  rows:=[]signingTargetCheck{}
  for i,x:=range req.Targets{status:="declared_checks_passed";if id.Hash==a&&!allowBoth&&i==1{status="needs_attention";if unknown{status="unverified"}}
  rows=append(rows,signingTargetCheck{Target:x.Target,BundleID:x.BundleID,Status:status})}
  return projectSigningReport{Targets:rows},nil
 }}
 got,err:=selectDeclaredStoreCandidateSigning(context.Background(),p,req,ids,evaluator(false,false));if err!=nil||got.Hash!=b{t.Fatal(got,err)}
 for _,mode:=range [][2]bool{{true,false},{false,true}}{if _,err:=selectDeclaredStoreCandidateSigning(context.Background(),p,req,ids,evaluator(mode[0],mode[1]));err==nil{t.Fatal("ambiguous or unverifiable selection accepted")}}
}
