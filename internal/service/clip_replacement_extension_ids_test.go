//go:build clip_replacement_extension_ids

package service

import (
 "context"
 "encoding/json"
 "fmt"
 "net/url"
 "os"
 "os/exec"
 "path/filepath"
 "strings"
 "testing"
 "time"
)

// Owner-approved internal TestFlight repair: register only four new, exact
// Clip extension IDs. No deletion, existing ID/capability changes, certificate
// creation, profile creation, group association or app upload.
func TestClipReplacementExtensionIDs(t *testing.T){
 if os.Getenv("ILS_CLIP_REPLACEMENT_EXTENSION_IDS")!="1"{t.Skip("explicit scoped registration required")}
 root,e:=filepath.Abs("../..");if e!=nil{t.Fatal("workspace unavailable")}
 checkout:=filepath.Join(filepath.Dir(root),"ioant-Clip")
 cmd:=exec.Command("git","rev-parse","HEAD");cmd.Dir=checkout
 raw,e:=cmd.Output();if e!=nil||strings.TrimSpace(string(raw))!="46dbac5a91f13e1dc95f71fd8d6b896bbe3588be"{t.Fatal("exact repaired Clip source required")}
 a:=&App{data:filepath.Join(root,".localservice")}
 cfg,e:=provisioningConfig(a,"64RS366WKG");if e!=nil{t.Fatal("existing team-bound ASC provisioning config unavailable")}
 ctx,cancel:=context.WithTimeout(context.Background(),150*time.Second);defer cancel()
 var app ascListResponse
 if ascGET(ctx,cfg,"/v1/apps",url.Values{"filter[bundleId]":{"com.ioant.clip"},"limit":{"2"}},&app)!=nil||len(app.Data)!=1||app.Data[0].ID!="6843369159"{t.Fatal("exact app identity not confirmed")}
 type attrs struct{Identifier string `json:"identifier"`;Platform string `json:"platform"`;Name string `json:"name"`}
 type list struct{Data []ascResource `json:"data"`; Links struct{Next string `json:"next"`} `json:"links"`}
 lookup:=func(id,platform string)(ascResource,bool){
  var rows list
  if ascGET(ctx,cfg,"/v1/bundleIds",url.Values{"filter[identifier]":{id},"fields[bundleIds]":{"identifier,platform,name"},"limit":{"10"}},&rows)!=nil||rows.Links.Next!=""{t.Fatal("identifier inventory incomplete")}
  if len(rows.Data)==0{return ascResource{},false}
  if len(rows.Data)!=1{t.Fatal("ambiguous identifier")}
  row:=rows.Data[0];var v attrs
  if row.Type!="bundleIds"||row.ID==""||json.Unmarshal(row.Attributes,&v)!=nil||v.Identifier!=id||(v.Platform!=platform&&v.Platform!="UNIVERSAL"){t.Fatal("identifier/platform mismatch")}
  return row,true
 }
 type target struct{platform,applePlatform,kind,name string}
 targets:=[]target{{"ios","IOS","safari","Clip iOS Store Safari"},{"ios","IOS","share","Clip iOS Store Share"},{"macos","MAC_OS","safari","Clip macOS Store Safari"},{"macos","MAC_OS","share","Clip macOS Store Share"}}
 // All historical source identities must be visible to this team before any POST.
 for _,x:=range targets{
  old:="com.ioant.clip.store."+x.platform+"."+x.kind
  if _,ok:=lookup(old,x.applePlatform);!ok{t.Fatal("historical team identifier missing")}
 }
 home,e:=os.UserHomeDir();if e!=nil{t.Fatal("home unavailable")}
 journal:=filepath.Join(home,"Library","Caches","ioant-Clip-InternalTestFlight","replacement-extension-ids")
 if os.MkdirAll(journal,0700)!=nil{t.Fatal("journal unavailable")}
 for _,x:=range targets{
  id:="com.ioant.clip."+x.platform+"-"+x.kind
  row,found:=lookup(id,x.applePlatform)
  action:="reuse"
  if !found{
   marker:=filepath.Join(journal,x.platform+"-"+x.kind+".attempt")
   f,e:=os.OpenFile(marker,os.O_WRONLY|os.O_CREATE|os.O_EXCL,0600);if e!=nil{t.Fatal("prior registration attempt; reconcile before retry")}
   if _,e=f.WriteString(id+"\n");e!=nil||f.Sync()!=nil||f.Close()!=nil{t.Fatal("cannot persist intent")}
   body:=map[string]any{"data":map[string]any{"type":"bundleIds","attributes":map[string]string{"identifier":id,"name":x.name,"platform":x.applePlatform}}}
   var resp ascSingleResponse
   err:=ascPOST(ctx,cfg,"/v1/bundleIds",body,&resp)
   row,found=lookup(id,x.applePlatform)
   if !found{if err!=nil{t.Fatal("registration request not confirmed; preserve attempt and inspect")};t.Fatal("registration not visible")}
   action="created-or-reconciled"
  }
  caps,e:=listSigningCapabilities(ctx,cfg,row.ID,ascGET);if e!=nil{t.Fatal("capability inventory unavailable")}
  group:=false;for _,c:=range caps{if c=="APP_GROUPS"{group=true}}
  fmt.Printf("CLIP_REPLACEMENT_ID %s action=%s app_groups_enabled=%t; association requires exact profile readback\n",id,action,group)
 }
 fmt.Println("CLIP_REPLACEMENT_IDENTIFIERS_VERIFIED; no existing assets modified")
}
