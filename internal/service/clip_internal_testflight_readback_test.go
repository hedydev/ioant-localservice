//go:build clip_internal_testflight_operator

package service

import (
 "context"
 "encoding/json"
 "fmt"
 "net/url"
 "os"
 "path/filepath"
 "testing"
 "time"
)

// This audit deliberately does not assign groups, invite testers, change
// compliance, submit review, or expose tester identities.
func TestClipInternalTestFlightReadback(t *testing.T){
 if os.Getenv("ILS_CLIP_INTERNAL_READBACK")!="1"{t.Skip("explicit read-only audit required")}
 root,e:=filepath.Abs("../..");if e!=nil{t.Fatal("workspace unavailable")}
 a:=&App{data:filepath.Join(root,".localservice")}
 cfg,e:=a.readAppStoreConnectConfig();if e!=nil{t.Fatal("ASC configuration unavailable")}
 ctx,cancel:=context.WithTimeout(context.Background(),100*time.Second);defer cancel()
 type list struct{Data []ascResource `json:"data"`;Links struct{Next string `json:"next"`} `json:"links"`}
 get:=func(path string,q url.Values,label string)[]ascResource{
  var x list
  if ascGET(ctx,cfg,path,q,&x)!=nil||x.Links.Next!=""{t.Fatalf("%s: incomplete GET",label)}
  return x.Data
 }
 emit:=func(label string,row any){raw,_:=json.Marshal(row);fmt.Printf("%s %s\n",label,raw)}
 if rows:=get("/v1/apps",url.Values{"filter[bundleId]":{"com.ioant.clip"},"limit":{"2"}},"identity");len(rows)!=1||rows[0].ID!="6843369159"{t.Fatal("exact Clip app identity mismatch")}
 app:="/v1/apps/6843369159"
 for _,target:=range []struct{platform,build string}{{"MAC_OS","670"},{"MAC_OS","669"},{"IOS","668"}}{
  result:=map[string]any{"platform":target.platform,"build":target.build,"version":"1.0.0","build_visible":false,"ready_internal":false}
  uploads:=get(app+"/buildUploads",url.Values{"filter[cfBundleShortVersionString]":{"1.0.0"},"filter[cfBundleVersion]":{target.build},"filter[platform]":{target.platform},"limit":{"10"}},"upload")
  if len(uploads)>1{t.Fatal("ambiguous upload history; reconcile manually")}
  if len(uploads)==1{
   var u ascBuildUploadAttributes
   if json.Unmarshal(uploads[0].Attributes,&u)!=nil||u.CFBundleVersion!=target.build||u.CFBundleShortVersionString!="1.0.0"||u.Platform!=target.platform{t.Fatal("upload identity mismatch")}
   result["upload_state"]=u.State.State;result["upload_errors"]=len(u.State.Errors);result["upload_warnings"]=len(u.State.Warnings)
  }
  builds:=get("/v1/builds",url.Values{"filter[app]":{"6843369159"},"filter[version]":{target.build},"limit":{"2"}},"build")
  if len(builds)==0{emit("CLIP_TESTFLIGHT_READBACK",result);continue}
  if len(builds)!=1||builds[0].Type!="builds"||builds[0].ID==""{t.Fatal("ambiguous build")}
  var b struct{Version string `json:"version"`;Processing string `json:"processingState"`;Audience string `json:"buildAudienceType"`;Expired bool `json:"expired"`}
  if json.Unmarshal(builds[0].Attributes,&b)!=nil||b.Version!=target.build{t.Fatal("build identity mismatch")}
  bp:="/v1/builds/"+url.PathEscape(builds[0].ID)
  var pre ascSingleResponse
  var p struct{Version string `json:"version"`;Platform string `json:"platform"`}
  if ascGET(ctx,cfg,bp+"/preReleaseVersion",nil,&pre)!=nil||pre.Data.Type!="preReleaseVersions"||json.Unmarshal(pre.Data.Attributes,&p)!=nil||p.Version!="1.0.0"||p.Platform!=target.platform{t.Fatal("prerelease identity mismatch")}
  result["build_visible"]=true;result["processing_state"]=b.Processing;result["audience"]=b.Audience;result["expired"]=b.Expired
  if b.Audience!=""&&b.Audience!="INTERNAL_ONLY"{emit("CLIP_TESTFLIGHT_READBACK",result);t.Fatal("unexpected non-internal audience; no distribution")}
  if b.Processing=="VALID"&&b.Audience=="INTERNAL_ONLY"&&!b.Expired{
   var beta ascSingleResponse
   if ascGET(ctx,cfg,bp+"/buildBetaDetail",nil,&beta)!=nil||beta.Data.Type!="buildBetaDetails"{t.Fatal("beta detail unavailable")}
   var detail ascBetaDetailAttributes
   if json.Unmarshal(beta.Data.Attributes,&detail)!=nil{t.Fatal("beta detail invalid")}
   result["internal_state"]=detail.InternalBuildState;result["external_state"]=detail.ExternalBuildState
   var groupList list
   if ascGET(ctx,cfg,bp+"/betaGroups",url.Values{"limit":{"100"}},&groupList)!=nil||groupList.Links.Next!=""{
    result["group_readback"]="unavailable";emit("CLIP_TESTFLIGHT_READBACK",result);continue
   }
   groups:=groupList.Data
   internal,external,public:=0,0,0
   for _,g:=range groups{
    var attr ascBetaGroupAttributes
    if g.Type!="betaGroups"||json.Unmarshal(g.Attributes,&attr)!=nil{t.Fatal("invalid group")}
    if attr.IsInternalGroup{internal++}else{external++}
    if attr.PublicLinkEnabled{public++}
   }
   result["assigned_internal_groups"]=internal;result["assigned_external_groups"]=external;result["assigned_public_links"]=public
   result["ready_internal"]=betaAvailable(detail.InternalBuildState)&&internal>0&&external==0&&public==0
   if external>0||public>0{emit("CLIP_TESTFLIGHT_READBACK",result);t.Fatal("unexpected external distribution relationship")}
  }
  emit("CLIP_TESTFLIGHT_READBACK",result)
 }
 fmt.Println("CLIP_TESTFLIGHT_READBACK_COMPLETE; read-only inventory, no tester invitations or mutations")
}
