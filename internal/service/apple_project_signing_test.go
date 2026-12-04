package service

import (
 "context"
 "encoding/json"
 "net/http"
 "net/http/httptest"
 "net/url"
 "strings"
 "testing"
 "testing/fstest"
)
const testSigningManifest = `{"schema_version":1,"id":"demo","profiles":[{"id":"store","lane":"ios-appstore"}],"signing_requirements":[{"profile_id":"store","profile_type":"IOS_APP_STORE","targets":[{"target":"App","bundle_id":"com.example.app","capabilities":["ICLOUD"],"entitlements":{"com.apple.developer.icloud-container-identifiers":["iCloud.com.example.app"],"get-task-allow":false}}]}]}`
func TestProjectSigningManifestValidation(t *testing.T){
 r,err:=projectSigningRequirements([]byte(testSigningManifest),"demo")
 if err!=nil||len(r)!=1||len(r[0].Targets)!=1{t.Fatal(r,err)}
 for _,raw:=range []string{strings.Replace(testSigningManifest,"ios-appstore","ios-simulator",1),strings.Replace(testSigningManifest,"iCloud.com.example.app","$(PRODUCT_BUNDLE_IDENTIFIER)",1),strings.Replace(testSigningManifest,"com.example.app\"","com.example.*\"",1),strings.Replace(testSigningManifest,"\"target\":\"App\"","\"target\":\"App\",\"unexpected\":true",1)}{
  if _,err:=projectSigningRequirements([]byte(raw),"demo");err==nil{t.Fatal("invalid accepted",raw)}
 }
 r,err=projectSigningRequirements([]byte(`{"schema_version":1,"id":"demo","profiles":[]}`),"demo")
 if err!=nil||len(r)!=0{t.Fatal(r,err)}
}
func TestProjectSigningEntitlementsLiteralCoverage(t *testing.T){
 actual:=map[string]any{"groups":[]any{"group.a","group.b"},"cloud":[]any{"Production","Development"},"debug":false,"wild":"group.*"}
 required:=map[string]any{"groups":[]any{"group.b"},"cloud":"Production","debug":false}
 if missing:=missingEntitlements(actual,required);len(missing)!=0{t.Fatal(missing)}
 required["wild"]="group.a";required["debug"]=true;required["absent"]=false
 if missing:=missingEntitlements(actual,required);strings.Join(missing,",")!="absent,debug,wild"{t.Fatal(missing)}
}
func TestProjectSigningCloudKitProfileWildcard(t *testing.T){
 const key="com.apple.developer.icloud-services"
 const container="com.apple.developer.icloud-container-identifiers"
 actual:=map[string]any{key:"*",container:[]any{"iCloud.example"}}
 required:=map[string]any{key:[]any{"CloudKit"},container:[]any{"iCloud.example"}}
 if missing:=missingEntitlements(actual,required);len(missing)!=0{t.Fatal(missing)}
 for _,invalid:=range []any{nil,[]any{"*"},"CloudKit",[]any{"CloudDocuments"},"CloudKit*"}{
  if missing:=missingEntitlements(map[string]any{key:invalid},map[string]any{key:[]any{"CloudKit"}});len(missing)!=1{t.Fatal(invalid,missing)}
 }
 for _,invalid:=range []any{[]any{"CloudDocuments"},[]any{"CloudKit","CloudDocuments"},"CloudKit",[]any{"*"}}{
  if missing:=missingEntitlements(actual,map[string]any{key:invalid});len(missing)!=1{t.Fatal(invalid,missing)}
 }
 if missing:=missingEntitlements(map[string]any{container:"*"},map[string]any{container:[]any{"iCloud.example"}});len(missing)!=1{t.Fatal(missing)}
}
func TestProjectSigningCapabilitiesPagination(t *testing.T){
 calls:=0
 get:=func(_ context.Context,_ AppStoreConnectConfig,path string,q url.Values,target any)error{
  if path!="/v1/bundleIds/test/bundleIdCapabilities"{t.Fatal(path)}
  if q.Get("limit")!=""{t.Fatal("capability relationship rejects limit")}
  calls++
  raw:=`{"data":[{"type":"bundleIdCapabilities","id":"a","attributes":{"capabilityType":"ICLOUD"}}],"links":{"next":"https://api.appstoreconnect.apple.com/v1/bundleIds/test/bundleIdCapabilities?cursor=next"}}`
  if calls==2{raw=`{"data":[{"type":"bundleIdCapabilities","id":"b","attributes":{"capabilityType":"APP_GROUPS"}}]}`}
  return json.Unmarshal([]byte(raw),target)
 }
 got,err:=listSigningCapabilities(context.Background(),AppStoreConnectConfig{},"test",get)
 if err!=nil||strings.Join(got,",")!="APP_GROUPS,ICLOUD"||calls!=2{t.Fatal(got,err,calls)}
}
func TestProjectSigningTargetPreflight(t *testing.T){
 req,_:=projectSigningRequirements([]byte(testSigningManifest),"demo")
 target:=req[0].Targets[0]
 inv:=signingInventory{Identifiers:signingAssetSection{Complete:true,Assets:[]signingAsset{{ID:"b",Identifier:target.BundleID,Platform:"IOS"}}},Certificates:signingAssetSection{Complete:true,Assets:[]signingAsset{{ID:"c",LocalMatch:"matched",Type:"DISTRIBUTION",Validity:"valid"}}},Profiles:signingAssetSection{Complete:true,Assets:[]signingAsset{{ID:"p",UUID:"abc",Type:"IOS_APP_STORE",State:"ACTIVE",Validity:"valid",BundleResourceID:"b",CertificateIDs:[]string{"c"}}}}}
 caps:=func(context.Context,AppStoreConnectConfig,string,signingAssetGetter)([]string,error){return []string{"ICLOUD"},nil}
 ent:=func(context.Context,AppStoreConnectConfig,string,signingAsset)(map[string]any,error){return map[string]any{"application-identifier":"ABCDEFGHIJ."+target.BundleID,"com.apple.developer.icloud-container-identifiers":[]any{"iCloud.com.example.app"},"get-task-allow":false},nil}
 got:=checkSigningTarget(context.Background(),AppStoreConnectConfig{},"ABCDEFGHIJ","IOS_APP_STORE",target,inv,map[string]bool{"ABC":true},true,caps,ent)
 if got.Status!="declared_checks_passed"{t.Fatal(got)}
 got=checkSigningTarget(context.Background(),AppStoreConnectConfig{},"ABCDEFGHIJ","IOS_APP_STORE",target,inv,nil,true,caps,ent)
 if got.Status!="needs_attention"||got.LocalInstall!="not_installed"{t.Fatal(got)}
 target.Capabilities=append(target.Capabilities,"APP_GROUPS")
 got=checkSigningTarget(context.Background(),AppStoreConnectConfig{},"ABCDEFGHIJ","IOS_APP_STORE",target,inv,nil,true,caps,ent)
 if got.Status!="needs_attention"||len(got.MissingCapabilities)!=1{t.Fatal(got)}
}
func TestProjectSigningReadOnlyAdmin(t *testing.T){
 a:=&App{data:t.TempDir(),token:strings.Repeat("a",32),static:fstest.MapFS{"index.html":&fstest.MapFile{Data:[]byte("ok")}}}
 h:=a.HandlerV2()
 for _,path:=range []string{"/api/projects/demo/signing-requirements","/api/projects/demo/signing-preflight/store","/api/apple-signing/bundles/test/capabilities"}{
  w:=httptest.NewRecorder();h.ServeHTTP(w,httptest.NewRequest(http.MethodGet,path,nil))
  if w.Code!=401{t.Fatal(path,w.Code)}
 }
}
