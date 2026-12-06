//go:build clip_review_notes_apply
package service
import("context";"encoding/json";"fmt";"net/url";"os";"os/exec";"path/filepath";"strings";"testing";"time")
func TestClipReviewNotesApply(t *testing.T){
 if os.Getenv("ILS_CLIP_REVIEW_NOTES_APPLY")!="1"{t.Skip("explicit draft-only operation required")}
 root,e:=filepath.Abs("../..");if e!=nil{t.Fatal("root unavailable")}
 checkout:=filepath.Join(filepath.Dir(root),"ioant-Clip")
 raw,e:=exec.Command("git","-C",checkout,"show","f01baad4f0a898f5027bb54b78764d4b6aa3838d:docs/app-store/review-notes.json").Output()
 var m struct{AppID string `json:"appId"`;Bundle string `json:"bundleId"`;Version string `json:"version"`;Notes map[string]string `json:"notes"`}
 if e!=nil||json.Unmarshal(raw,&m)!=nil||m.AppID!="6843369159"||m.Bundle!="com.ioant.clip"||m.Version!="1.0.0"||len(m.Notes)!=2{t.Fatal("pinned notes unavailable")}
 for _,p:=range []string{"IOS","MAC_OS"}{if len(m.Notes[p])<100||len(m.Notes[p])>4000{t.Fatal("note length invalid")}}
 a:=&App{data:filepath.Join(root,".localservice")};cfg,e:=a.readAppStoreConnectConfig();if e!=nil{t.Fatal("ASC unavailable")}
 ctx,cancel:=context.WithTimeout(context.Background(),90*time.Second);defer cancel()
 ap:="/v1/apps/"+m.AppID
 var app ascSingleResponse
 var ainfo struct{Bundle string `json:"bundleId"`}
 if ascGET(ctx,cfg,ap,url.Values{"fields[apps]":{"bundleId"}},&app)!=nil||app.Data.ID!=m.AppID||json.Unmarshal(app.Data.Attributes,&ainfo)!=nil||ainfo.Bundle!=m.Bundle{t.Fatal("app identity mismatch")}
 var versions struct{Data []ascResource `json:"data"`;Links struct{Next string `json:"next"`} `json:"links"`}
 if ascGET(ctx,cfg,ap+"/appStoreVersions",url.Values{"limit":{"50"}},&versions)!=nil||len(versions.Data)!=2||versions.Links.Next!=""{t.Fatal("version inventory mismatch")}
 type reviewAttrs struct{Notes string `json:"notes"`;Required *bool `json:"demoAccountRequired"`}
 type target struct{Platform,ID string;Exists bool}
 targets:=[]target{};seen:=map[string]bool{}
 for _,v:=range versions.Data{
  var x struct{Platform string `json:"platform"`;Version string `json:"versionString"`;State string `json:"appStoreState"`}
  if v.Type!="appStoreVersions"||v.ID==""||json.Unmarshal(v.Attributes,&x)!=nil||m.Notes[x.Platform]==""||seen[x.Platform]||x.Version!=m.Version||x.State!="PREPARE_FOR_SUBMISSION"{t.Fatal("version not editable")}
  seen[x.Platform]=true
  var detail ascSingleResponse
  err:=ascGET(ctx,cfg,"/v1/appStoreVersions/"+url.PathEscape(v.ID)+"/appStoreReviewDetail",nil,&detail)
  if err!=nil{t.Fatal("review detail read failed; no writes")}
  exists:=detail.Data.ID!=""
  if exists{
   var ra reviewAttrs
   if detail.Data.Type!="appStoreReviewDetails"||json.Unmarshal(detail.Data.Attributes,&ra)!=nil||ra.Notes!=m.Notes[x.Platform]||ra.Required==nil||*ra.Required{t.Fatal("existing review detail differs; preserve owner fields")}
  }
  targets=append(targets,target{x.Platform,v.ID,exists})
 }
 // Create only an empty draft review relationship. No contact names,
 // telephone, demo credentials, privacy assertions or submission are written.
 for _,v:=range targets{
  if v.Exists{fmt.Println("CLIP_REVIEW_NOTE_ALREADY_MATCHES",v.Platform);continue}
  data:=map[string]any{"type":"appStoreReviewDetails","attributes":map[string]any{"notes":m.Notes[v.Platform],"demoAccountRequired":false},"relationships":map[string]any{"appStoreVersion":map[string]any{"data":map[string]string{"type":"appStoreVersions","id":v.ID}}}}
  var created ascSingleResponse
  if err:=ascPOST(ctx,cfg,"/v1/appStoreReviewDetails",map[string]any{"data":data},&created);err!=nil{
   if strings.HasPrefix(err.Error(),"App Store Connect 返回 4"){t.Fatal("Apple rejected incomplete review draft; owner contact fields may be required; reconcile")}
   t.Fatal("review detail create outcome not verified; reconcile, do not repeat")
  }
  var verified ascSingleResponse;var ra reviewAttrs
  if created.Data.ID==""||ascGET(ctx,cfg,"/v1/appStoreVersions/"+url.PathEscape(v.ID)+"/appStoreReviewDetail",nil,&verified)!=nil||verified.Data.ID!=created.Data.ID||json.Unmarshal(verified.Data.Attributes,&ra)!=nil||ra.Notes!=m.Notes[v.Platform]||ra.Required==nil||*ra.Required{t.Fatal("review draft readback mismatch; reconcile")}
  fmt.Println("CLIP_REVIEW_NOTE_VERIFIED",v.Platform)
 }
 fmt.Println("CLIP_REVIEW_NOTES_DRAFT_COMPLETE; no submission")
}
