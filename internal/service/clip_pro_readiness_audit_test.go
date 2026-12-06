//go:build clip_pro_readiness_audit

package service

import (
 "context"
 "encoding/json"
 "fmt"
 "net/url"
 "os"
 "path/filepath"
 "strings"
 "testing"
 "time"
)

// Read-only, explicitly invoked inventory. Never create a product, upload an image,
// change pricing, write review data or disclose credentials/raw error details.
func TestClipProReadinessAudit(t *testing.T) {
 if os.Getenv("ILS_CLIP_PRO_READINESS_AUDIT")!="1" { t.Skip("explicit audit required") }
 root,e:=filepath.Abs("../.."); if e!=nil {t.Fatal("root unavailable")}
 a:=&App{data:filepath.Join(root,".localservice")}
 cfg,e:=a.readAppStoreConnectConfig(); if e!=nil {t.Fatal("ASC configuration unavailable")}
 ctx,cancel:=context.WithTimeout(context.Background(),110*time.Second); defer cancel()
 type list struct { Data []ascResource `json:"data"`; Links struct {Next string `json:"next"`} `json:"links"` }
 get:=func(path string,q url.Values,label string) []ascResource {
  var rows list
  if ascGET(ctx,cfg,path,q,&rows)!=nil || rows.Links.Next!="" {t.Fatalf("%s: GET failed or incomplete",label)}
  return rows.Data
 }
 emit:=func(label string,v any){raw,_:=json.Marshal(v);fmt.Printf("%s %s\n",label,raw)}
 apps:=get("/v1/apps",url.Values{"filter[bundleId]":{"com.ioant.clip"},"limit":{"2"}},"app")
 if len(apps)!=1||apps[0].ID==""||apps[0].Type!="apps"{t.Fatal("app ambiguous")}
 ap:="/v1/apps/"+url.PathEscape(apps[0].ID)
 var detail ascSingleResponse
 var app struct {Bundle string `json:"bundleId"`; Name string `json:"name"`; SKU string `json:"sku"`}
 if ascGET(ctx,cfg,ap,nil,&detail)!=nil||detail.Data.ID!=apps[0].ID||detail.Data.Type!="apps"||json.Unmarshal(detail.Data.Attributes,&app)!=nil||app.Bundle!="com.ioant.clip"||app.Name!="ioant-Clip"||app.SKU!="ioant-clip"{t.Fatal("app identity mismatch")}
 type product struct { Product string `json:"productId"`; Kind string `json:"inAppPurchaseType"`; State string `json:"state"`; Name string `json:"name"`; ReviewNote string `json:"reviewNote"` }
 var id string
 for _,r:=range get(ap+"/inAppPurchasesV2",url.Values{"limit":{"100"}},"purchase list"){
  var p product
  if json.Unmarshal(r.Attributes,&p)!=nil{t.Fatal("invalid purchase")}
  if p.Product=="com.ioant.clip.pro.lifetime"{
   if id!=""||r.ID==""||r.Type!="inAppPurchases"||p.Kind!="NON_CONSUMABLE"{t.Fatal("invalid target")}
   id=r.ID
  }
 }
 if id==""{t.Fatal("product missing")}
 pp:="/v2/inAppPurchases/"+url.PathEscape(id)
 var p product
 if ascGET(ctx,cfg,pp,nil,&detail)!=nil||detail.Data.ID!=id||detail.Data.Type!="inAppPurchases"||json.Unmarshal(detail.Data.Attributes,&p)!=nil||p.Product!="com.ioant.clip.pro.lifetime"||p.Kind!="NON_CONSUMABLE"{t.Fatal("product identity mismatch")}
 emit("CLIP_PRODUCT",map[string]any{"state":p.State,"name_present":strings.TrimSpace(p.Name)!="","review_note_present":strings.TrimSpace(p.ReviewNote)!=""})
 versions:=get(pp+"/versions",url.Values{"limit":{"50"}},"versions")
 emit("CLIP_VERSION_COUNT",len(versions))
 expected:=[]string{"en-US","zh-Hans","zh-Hant","ja","ko"}
 for _,v:=range versions{
  var state struct{ State string `json:"state"` }
  if v.Type!="inAppPurchaseVersions"||v.ID==""||json.Unmarshal(v.Attributes,&state)!=nil{t.Fatal("invalid version")}
  locs:=get("/v1/inAppPurchaseVersions/"+url.PathEscape(v.ID)+"/localizations",url.Values{"limit":{"50"}},"localizations")
  seen:=map[string]bool{}
  for _,r:=range locs{
   var l struct {Locale string `json:"locale"`;Name string `json:"name"`;Description string `json:"description"`}
   if r.Type!="inAppPurchaseLocalizations"||json.Unmarshal(r.Attributes,&l)!=nil||l.Locale==""{t.Fatal("invalid locale")}
   if _,ok:=seen[l.Locale];ok{t.Fatal("duplicate locale")}
   seen[l.Locale]=strings.TrimSpace(l.Name)!=""&&strings.TrimSpace(l.Description)!=""
  }
  missing:=[]string{}
  for _,l:=range expected{if !seen[l]{missing=append(missing,l)}}
  emit("CLIP_VERSION",map[string]any{"state":state.State,"localization_count":len(locs),"missing_or_empty_locales":missing})
 }
 // The parent review screenshot is distinct from promotional version images.
 // Only recognize an exact GET 404 as absent/unavailable, never silently classify other failures.
 var screen ascSingleResponse
 err:=ascGET(ctx,cfg,pp+"/appStoreReviewScreenshot",url.Values{"fields[inAppPurchaseAppStoreReviewScreenshots]":{"fileSize,assetDeliveryState"}},&screen)
 if err!=nil{
  if strings.HasPrefix(err.Error(),"App Store Connect 返回 404 "){fmt.Println("CLIP_REVIEW_SCREENSHOT GET_404_NOT_FOUND")}else{t.Fatal("review screenshot GET failed; no absence inference")}
 }else if screen.Data.ID==""{
  fmt.Println("CLIP_REVIEW_SCREENSHOT EMPTY_RELATIONSHIP")
 }else{
  var info struct{ FileSize int64 `json:"fileSize"`; Delivery struct{ State string `json:"state"` } `json:"assetDeliveryState"` }
  if screen.Data.Type!="inAppPurchaseAppStoreReviewScreenshots"||json.Unmarshal(screen.Data.Attributes,&info)!=nil{t.Fatal("invalid screenshot")}
  emit("CLIP_REVIEW_SCREENSHOT",map[string]any{"present":true,"file_size":info.FileSize,"delivery_state":info.Delivery.State})
 }
 fmt.Println("CLIP_PRO_READINESS_READ_ONLY_COMPLETE")
}
