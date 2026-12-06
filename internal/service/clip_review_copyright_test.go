//go:build clip_asc_draft_metadata && clip_review_copyright

package service

import (
 "context"
 "fmt"
 "net/url"
 "os"
 "path/filepath"
 "testing"
 "time"
)

// Only fill owner-confirmed copyright on the two existing editable draft versions.
// Never submit, release, attach a build, or modify legal declarations.
func TestClipReviewCopyright(t *testing.T) {
 if os.Getenv("ILS_CLIP_REVIEW_COPYRIGHT")!="1"{t.Skip("explicit draft-only task")}
 root,e:=filepath.Abs("../..");if e!=nil{t.Fatal("workspace unavailable")}
 a:=&App{data:filepath.Join(root,".localservice")}
 cfg,e:=a.readAppStoreConnectConfig();if e!=nil{t.Fatal("ASC unavailable")}
 ctx,cancel:=context.WithTimeout(context.Background(),100*time.Second);defer cancel()
 var app ascSingleResponse
 if ascGET(ctx,cfg,"/v1/apps/6843369159",url.Values{"fields[apps]":{"bundleId"}},&app)!=nil||app.Data.ID!="6843369159"{t.Fatal("app identity unavailable")}
 attr,e:=clipDraftAttributes(app.Data);if e!=nil||attr["bundleId"]!="com.ioant.clip"{t.Fatal("wrong app")}
 var rows clipDraftList
 if ascGET(ctx,cfg,"/v1/apps/6843369159/appStoreVersions",url.Values{"limit":{"50"}},&rows)!=nil||len(rows.Data)!=2||rows.Links.Next!=""{t.Fatal("unexpected version inventory")}
 seen:=map[string]bool{}
 for _,v:=range rows.Data{
  m,e:=clipDraftAttributes(v)
  p:=m["platform"]
  if e!=nil||v.ID==""||v.Type!="appStoreVersions"||(p!="IOS"&&p!="MAC_OS")||seen[p]||m["versionString"]!="1.0.0"||m["appStoreState"]!="PREPARE_FOR_SUBMISSION"||(m["copyright"]!=""&&m["copyright"]!="2026 ioant")||m["releaseType"]!="MANUAL"{t.Fatal("unexpected draft state; no writes")}
  seen[p]=true
 }
 for _,v:=range rows.Data{
  m,_:=clipDraftAttributes(v)
  path:="/v1/appStoreVersions/"+url.PathEscape(v.ID)
  if m["copyright"]!="2026 ioant"{
   op:=clipDraftChange{Method:"PATCH",Path:path,Type:"appStoreVersions",ID:v.ID,Attributes:map[string]string{"copyright":"2026 ioant"}}
   if _,e:=clipDraftWrite(ctx,cfg,op);e!=nil{t.Fatal("draft write unverified; reconcile before retry")}
  }
  var result ascSingleResponse
  if ascGET(ctx,cfg,path,nil,&result)!=nil||result.Data.ID!=v.ID{t.Fatal("readback failed")}
  fields,e:=clipDraftAttributes(result.Data)
  if e!=nil||fields["copyright"]!="2026 ioant"||fields["releaseType"]!="MANUAL"||fields["appStoreState"]!="PREPARE_FOR_SUBMISSION"||fields["versionString"]!="1.0.0"||fields["platform"]!=m["platform"]{t.Fatal("draft readback mismatch")}
  fmt.Println("CLIP_COPYRIGHT_VERIFIED",m["platform"])
 }
 fmt.Println("CLIP_COPYRIGHT_DRAFT_ONLY_COMPLETE; no submission or release")
}
