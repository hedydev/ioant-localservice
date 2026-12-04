package service
import("net/http";"net/http/httptest";"strings";"testing";"testing/fstest")
func TestProjectSigningPreparationDecisions(t *testing.T){
 target:=signingTargetRequirement{Target:"App",BundleID:"com.example.app"}
 inv:=signingInventory{TeamID:"ABCDEFGHIJ",Identifiers:signingAssetSection{Complete:true,Assets:[]signingAsset{{ID:"b",Identifier:target.BundleID,Platform:"IOS"}}},Certificates:signingAssetSection{Complete:true,Assets:[]signingAsset{{ID:"c",LocalMatch:"matched",Type:"DISTRIBUTION",Validity:"valid"}}},Profiles:signingAssetSection{Complete:true}}
 check:=signingTargetCheck{Target:target.Target,BundleID:target.BundleID,Status:"needs_attention",Reason:"no_matching_profile"}
 row:=projectPreparationRowForTarget(target,"IOS_APP_STORE",inv,check)
 if row.Action!="create"||row.CertificateID!="c"||row.BundleResourceID!="b"{t.Fatal(row)}
 inv.Profiles.Assets=[]signingAsset{{ID:"p",Type:"IOS_APP_STORE",State:"ACTIVE",Validity:"valid",BundleResourceID:"b",CertificateIDs:[]string{"c"}}}
 if row=projectPreparationRowForTarget(target,"IOS_APP_STORE",inv,check);row.Action!="blocked"{t.Fatal(row)}
 check.ProfileID="p";check.ProfileUUID="uuid";check.LocalInstall="not_installed";check.Reason=""
 if row=projectPreparationRowForTarget(target,"IOS_APP_STORE",inv,check);row.Action!="install"||row.ProfileID!="p"{t.Fatal(row)}
 check.Status="declared_checks_passed";check.LocalInstall="installed"
 if row=projectPreparationRowForTarget(target,"IOS_APP_STORE",inv,check);row.Action!="ready"{t.Fatal(row)}
 check.Status="needs_attention";check.LocalInstall="";check.ProfileID="";check.MissingEntitlements=[]string{"group"}
 if row=projectPreparationRowForTarget(target,"IOS_APP_STORE",inv,check);row.Action!="blocked"{t.Fatal(row)}
 check.MissingEntitlements=nil;check.Reason="no_matching_profile";inv.Profiles.Complete=false
 if row=projectPreparationRowForTarget(target,"IOS_APP_STORE",inv,check);row.Action!="blocked"{t.Fatal(row)}
}
func TestProjectSigningPreparationDigest(t *testing.T){
 target:=signingTargetRequirement{Target:"App",BundleID:"com.example.app",Entitlements:map[string]any{"example":"one"}}
 s:=projectPreparationState{profile:ReleaseProfile{ID:"store",AppleTeamID:"ABCDEFGHIJ"},req:signingProjectRequirement{ProfileID:"store",ProfileType:"IOS_APP_STORE",Targets:[]signingTargetRequirement{target}},identity:codeSigningIdentity{Hash:"hash"},inv:signingInventory{Identifiers:signingAssetSection{Complete:true},Certificates:signingAssetSection{Complete:true},Profiles:signingAssetSection{Complete:true}}}
 check:=func(t signingTargetRequirement)signingTargetCheck{return signingTargetCheck{Target:t.Target,BundleID:t.BundleID,Status:"unverified"}}
 p,e:=makeProjectPreparationPlan("demo",s,check)
 if e!=nil||p.BlockedCount!=1||len(p.Digest)!=64{t.Fatal(p,e)}
 s.req.Targets[0].Entitlements["example"]="two"
 q,e:=makeProjectPreparationPlan("demo",s,check)
 if e!=nil||p.Digest==q.Digest{t.Fatal("changed declaration not bound",e)}
}
func TestProjectSigningPreparationAuth(t *testing.T){
 a:=&App{data:t.TempDir(),token:strings.Repeat("a",32),static:fstest.MapFS{"index.html":&fstest.MapFile{Data:[]byte("ok")}}}
 h:=a.HandlerV2()
 w:=httptest.NewRecorder();h.ServeHTTP(w,httptest.NewRequest(http.MethodGet,"/api/projects/demo/signing-preparation/store",nil))
 if w.Code!=401{t.Fatal(w.Code)}
}
