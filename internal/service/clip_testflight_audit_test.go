//go:build clip_testflight_audit

package service

import (
 "context"
 "encoding/json"
 "fmt"
 "net/url"
 "path/filepath"
 "testing"
 "time"
)

type clipAuditResource struct {
 ID string `json:"id"`
 Type string `json:"type"`
 Attributes map[string]interface{} `json:"attributes"`
 Relationships map[string]json.RawMessage `json:"relationships"`
}
type clipAuditList struct {
 Data []clipAuditResource `json:"data"`
 Links struct { Next string `json:"next"` } `json:"links"`
}
func TestClipTestFlightReadOnlyAudit(t *testing.T) {
 root,e:=filepath.Abs("../..");if e!=nil{t.Fatal("workspace unavailable")}
 a:=&App{data:filepath.Join(root,".localservice")}
 cfg,e:=a.readAppStoreConnectConfig();if e!=nil{t.Fatal("ASC configuration unavailable")}
 ctx,cancel:=context.WithTimeout(context.Background(),100*time.Second);defer cancel()
 list:=func(path string,q url.Values) []clipAuditResource {
  if q==nil{q=url.Values{}}
  q.Set("limit","200")
  var all []clipAuditResource
  for page:=0;page<10;page++{
   var r clipAuditList
   if err:=ascGET(ctx,cfg,path,q,&r);err!=nil{fmt.Printf("QUERY_FAILED %s\n",path);return all}
   all=append(all,r.Data...)
   if r.Links.Next==""{fmt.Printf("QUERY_OK %s count=%d\n",path,len(all));return all}
   u,err:=url.Parse(r.Links.Next);if err!=nil||u.Host!="api.appstoreconnect.apple.com"||u.Path!=path{fmt.Printf("PAGINATION_BLOCKED %s\n",path);return all};q=u.Query()
  }
  fmt.Printf("PAGINATION_LIMIT %s\n",path);return all
 }
 show:=func(label string,r clipAuditResource,keys ...string){
  m:=map[string]interface{}{"id":r.ID}
  for _,k:=range keys{if v,ok:=r.Attributes[k];ok{m[k]=v}}
  b,_:=json.Marshal(m);fmt.Printf("%s %s\n",label,b)
 }
 app:="/v1/apps/6843369159"
 builds:=list("/v1/builds",url.Values{"filter[app]":{"6843369159"},"sort":{"-uploadedDate"}})
 for _,b:=range builds{
  if b.Attributes["version"]!="624"&&b.Attributes["version"]!="625"&&b.Attributes["version"]!="611"{continue}
  show("BUILD",b,"version","uploadedDate","expirationDate","expired","minOsVersion","processingState","buildAudienceType","usesNonExemptEncryption")
  if b.Attributes["version"]=="624"||b.Attributes["version"]=="625"||b.Attributes["version"]=="611"{
   for _,rel:=range []string{"preReleaseVersion","buildBetaDetail"}{
    var single struct{Data clipAuditResource `json:"data"`}
    if ascGET(ctx,cfg,"/v1/builds/"+b.ID+"/"+rel,nil,&single)!=nil{fmt.Printf("QUERY_FAILED build=%v %s\n",b.Attributes["version"],rel);continue}
    show(fmt.Sprintf("BUILD_%v_%s",b.Attributes["version"],rel),single.Data,"platform","version","internalBuildState","externalBuildState","autoNotifyEnabled")
   }
  }
 }
 groups:=list(app+"/betaGroups",nil)
 for _,g:=range groups{
  show("GROUP",g,"name","isInternalGroup","hasAccessToAllBuilds")
  gp:="/v1/betaGroups/"+g.ID
  for _,b:=range list(gp+"/builds",nil){show("GROUP_BUILD "+g.ID,b,"version","expired","processingState","buildAudienceType")}
  for _,r:=range list(gp+"/betaTesters",nil){
   email:=r.Attributes["email"]
   if email!="hedydev@gmail.com"&&email!="hedycommon@gmail.com"{continue}
   label:="developer";if email=="hedycommon@gmail.com"{label="comparison"};show("GROUP_TESTER "+label+" "+g.ID,r,"inviteType","state")
   for _,ap:=range list("/v1/betaTesters/"+r.ID+"/apps",nil){if ap.ID=="6843369159"{show("TESTER_CLIP "+r.ID,ap,"name","bundleId")}}
   for _,b:=range list("/v1/betaTesters/"+r.ID+"/builds",nil){if b.Attributes["version"]=="624"||b.Attributes["version"]=="625"||b.Attributes["version"]=="611"{show("INDIVIDUAL_BUILD "+r.ID,b,"version","expired")}}
  }
 }
}
