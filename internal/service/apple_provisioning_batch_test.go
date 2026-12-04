package service

import (
 "context"
 "errors"
 "net/http"
 "net/http/httptest"
 "strings"
 "testing"
 "testing/fstest"
)
func TestProvisioningBatchPlanAndDigest(t *testing.T){
 input:=provisioningBatchInput{TeamID:"ABCDEFGHIJ",Items:[]provisioningBatchItem{
  {BundleResourceID:"b1",CertificateID:"c1",ProfileType:"IOS_APP_STORE"},
  {BundleResourceID:"b2",CertificateID:"c2",ProfileType:"MAC_APP_STORE"},
 }}
 inv:=signingInventory{TeamID:input.TeamID,
 Identifiers:signingAssetSection{Complete:true,Assets:[]signingAsset{{ID:"b1",Identifier:"com.example.app",Platform:"IOS"},{ID:"b2",Identifier:"com.example.mac",Platform:"MAC_OS"}}},
 Certificates:signingAssetSection{Complete:true,Assets:[]signingAsset{{ID:"c1",Type:"DISTRIBUTION",LocalMatch:"matched",Validity:"valid"},{ID:"c2",Type:"MAC_APP_DISTRIBUTION",LocalMatch:"matched",Validity:"valid"}}},
 Profiles:signingAssetSection{Complete:true,Assets:[]signingAsset{{ID:"p1",Type:"IOS_APP_STORE",State:"ACTIVE",Validity:"valid",BundleResourceID:"b1",CertificateIDs:[]string{"c1"}}}},
 }
 cfg:=AppStoreConnectConfig{KeyID:"key1"}
 plan,err:=makeProvisioningBatchPlan(inv,cfg,input)
 if err!=nil||plan.ReuseCount!=1||plan.CreateCount!=1||len(plan.Digest)!=64{t.Fatal(plan,err)}
 again,err:=makeProvisioningBatchPlan(inv,cfg,input)
 if err!=nil||again.Digest!=plan.Digest{t.Fatal("unstable digest")}
 inv.Profiles.Assets=nil
 changed,err:=makeProvisioningBatchPlan(inv,cfg,input)
 if err!=nil||changed.Digest==plan.Digest{t.Fatal("change not detected")}
 inv.Certificates.Assets[1].LocalMatch="unknown"
 if _,err=makeProvisioningBatchPlan(inv,cfg,input);err==nil{t.Fatal("invalid second item accepted")}
 input.Items=append(input.Items,input.Items[0])
 if err=validateProvisioningBatch(&input);err==nil{t.Fatal("duplicate accepted")}
}
func TestProvisioningBatchStopsAndKeepsResults(t *testing.T){
 plan:=provisioningBatchPlan{Rows:[]provisioningBatchRow{{BundleID:"one"},{BundleID:"two"},{BundleID:"three"}}}
 calls:=0
 r:=executeProvisioningBatch(context.Background(),plan,func(_ context.Context,row provisioningBatchRow)(provisioningInstallResult,string,error){
  calls++
  if calls==2{return provisioningInstallResult{ProfileID:"new",ProfileAction:"created",InstallStatus:"failed"},"install_failed",errors.New("disk")}
  return provisioningInstallResult{ProfileID:"old",ProfileAction:"reused",InstallStatus:"installed"},"completed",nil
 })
 if calls!=2||!r.Stopped||r.Completed!=1||r.Rows[1].Result.ProfileID!="new"||r.Rows[2].Status!="not_run"{t.Fatal(r,calls)}
}
func TestProvisioningBatchAuthAndConfirmation(t *testing.T){
 a:=&App{data:t.TempDir(),token:strings.Repeat("a",32),static:fstest.MapFS{"index.html":&fstest.MapFile{Data:[]byte("ok")}}}
 h:=a.HandlerV2()
 for _,mode:=range []string{"plan","apply"}{
  req:=httptest.NewRequest(http.MethodPost,"/api/apple-signing/profile-batch/"+mode,strings.NewReader("{}"))
  w:=httptest.NewRecorder();h.ServeHTTP(w,req)
  if w.Code!=401{t.Fatal(mode,w.Code)}
 }
 req:=httptest.NewRequest(http.MethodPost,"/api/apple-signing/profile-batch/apply",strings.NewReader(`{"team_id":"ABCDEFGHIJ","items":[{"bundle_resource_id":"b","certificate_id":"c","profile_type":"IOS_APP_STORE"}]}`))
 req.Header.Set("Authorization","Bearer "+a.token)
 w:=httptest.NewRecorder();h.ServeHTTP(w,req)
 if w.Code!=400{t.Fatal(w.Code,w.Body.String())}
}
