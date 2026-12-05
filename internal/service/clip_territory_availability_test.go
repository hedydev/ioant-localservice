//go:build clip_territory_availability

package service

import(
 "context"
 "encoding/json"
 "fmt"
 "net/http"
 "net/url"
 "os"
 "path/filepath"
 "testing"
 "time"
)

func TestClipTerritoryAvailability(t *testing.T){
 if os.Getenv("ILS_CLIP_TERRITORY_AVAILABILITY")!="1"{t.Skip("explicit approved all existing territories except China mainland")}
 root,e:=filepath.Abs("../..");if e!=nil{t.Fatal(e)}
 a:=&App{data:filepath.Join(root,".localservice")}
 cfg,e:=a.readAppStoreConnectConfig();if e!=nil{t.Fatal("ASC configuration unavailable")}
 ctx,cancel:=context.WithTimeout(context.Background(),100*time.Second);defer cancel()
 type resource struct{ID string `json:"id"`;Type string `json:"type"`;Attributes map[string]any `json:"attributes"`;Relationships map[string]struct{Data json.RawMessage `json:"data"`} `json:"relationships"`}
 type list struct{Data []resource `json:"data"`;Included []resource `json:"included"`;Links struct{Next string `json:"next"`} `json:"links"`}
 type single struct{Data resource `json:"data"`}
 get:=func(p string,q url.Values,out any)int{
  jwt,e:=ascJWT(cfg,time.Now().UTC());if e!=nil{t.Fatal("JWT failure")}
  u:=appStoreConnectOrigin+p;if len(q)>0{u+="?"+q.Encode()}
  req,e:=http.NewRequestWithContext(ctx,http.MethodGet,u,nil);if e!=nil{t.Fatal(e)}
  req.Header.Set("Authorization","Bearer "+jwt);req.Header.Set("Accept","application/json")
  c:=&http.Client{Timeout:20*time.Second,CheckRedirect:func(*http.Request,[]*http.Request)error{return fmt.Errorf("redirect refused")}}
  r,e:=c.Do(req);if e!=nil{t.Fatal("read failed")};defer r.Body.Close()
  if r.StatusCode==200{if json.NewDecoder(r.Body).Decode(out)!=nil{t.Fatal("decode failed")}}
  return r.StatusCode
 }
 var apps list
 if get("/v1/apps",url.Values{"filter[bundleId]":{"com.ioant.clip"},"limit":{"2"}},&apps)!=200||len(apps.Data)!=1||apps.Links.Next!=""{t.Fatal("app inventory incomplete")}
 ap:="/v1/apps/"+url.PathEscape(apps.Data[0].ID)
 var app single
 if get(ap,nil,&app)!=200||app.Data.ID!=apps.Data[0].ID||app.Data.Type!="apps"||app.Data.Attributes["bundleId"]!="com.ioant.clip"||app.Data.Attributes["sku"]!="ioant-clip"||app.Data.Attributes["name"]!="ioant-Clip"{t.Fatal("exact app identity mismatch")}
 var purchases list
 if get(ap+"/inAppPurchasesV2",url.Values{"limit":{"100"}},&purchases)!=200||purchases.Links.Next!=""{t.Fatal("product inventory incomplete")}
 id:=""
 for _,r:=range purchases.Data{if r.Attributes["productId"]=="com.ioant.clip.pro.lifetime"{if id!=""||r.Type!="inAppPurchases"||r.Attributes["inAppPurchaseType"]!="NON_CONSUMABLE"||r.Attributes["state"]!="MISSING_METADATA"{t.Fatal("product not expected editable draft")};id=r.ID}}
 if id==""{t.Fatal("product missing")}
 ip:="/v2/inAppPurchases/"+url.PathEscape(id)
 var versions list
 if get(ip+"/versions",url.Values{"limit":{"50"}},&versions)!=200||len(versions.Data)!=1||versions.Links.Next!=""||versions.Data[0].Attributes["state"]!="PREPARE_FOR_SUBMISSION"{t.Fatal("not initial draft")}

 var storeVersions list
 if get(ap+"/appStoreVersions",url.Values{"limit":{"50"}},&storeVersions)!=200||storeVersions.Links.Next!=""||len(storeVersions.Data)!=2{t.Fatal("app drafts not verified")}
 platforms:=map[string]bool{}
 for _,r:=range storeVersions.Data{p,_:=r.Attributes["platform"].(string);if platforms[p]||!oneOf(p,"IOS","MAC_OS")||r.Attributes["versionString"]!="1.0.0"||r.Attributes["appStoreState"]!="PREPARE_FOR_SUBMISSION"{t.Fatal("app draft differs")};platforms[p]=true}
 var territories list
 if get("/v1/territories",url.Values{"limit":{"200"}},&territories)!=200||territories.Links.Next!=""{t.Fatal("territory inventory incomplete")}
 all:=map[string]bool{}
 desired:=[]map[string]string{}
 for _,r:=range territories.Data{if r.Type!="territories"||len(r.ID)!=3||all[r.ID]{t.Fatal("invalid territory")};all[r.ID]=true;if r.ID!="CHN"{desired=append(desired,map[string]string{"type":"territories","id":r.ID})}}
 for _,k:=range []string{"CHN","USA","HKG","MAC","TWN","SGP","JPN","KOR","GBR","DEU"}{if !all[k]{t.Fatal("territory inventory missing expected storefront ",k)}}
 if len(all)<170||len(all)>200{t.Fatal("unexpected territory count")}
 fmt.Printf("CLIP_AVAILABLE_TERRITORY_PLAN total=%d selected=%d excluded=CHN future_auto_add=false\n",len(all),len(desired))
 var appAvail single
 appStatus:=get(ap+"/appAvailabilityV2",nil,&appAvail)
 fmt.Printf("CLIP_APP_AVAILABILITY_HTTP %d\n",appStatus)
 if appStatus==200{
  if appAvail.Data.Type!="appAvailabilities"||appAvail.Data.ID==""{t.Fatal("invalid app availability")}
  var l list
  st:=get("/v2/appAvailabilities/"+url.PathEscape(appAvail.Data.ID)+"/territoryAvailabilities",url.Values{"include":{"territory"},"limit":{"200"}},&l)
  fmt.Printf("CLIP_APP_TERRITORIES_HTTP %d count=%d complete=%t\n",st,len(l.Data),l.Links.Next=="")
  counts:=map[string]int{}
  if st==200&&l.Links.Next==""{for _,r:=range l.Data{
   var tr ascLinkage;_ = json.Unmarshal(r.Relationships["territory"].Data,&tr)
   counts[fmt.Sprint(r.Attributes["available"])+" "+fmt.Sprint(r.Attributes["contentStatuses"])]++
   if tr.ID=="CHN"{fmt.Printf("CLIP_APP_CHN_AVAILABLE %v\n",r.Attributes["available"])}
  };raw,_:=json.Marshal(counts);fmt.Printf("CLIP_APP_REGION_STATUS_COUNTS %s\n",raw)}
 }else if appStatus!=404{t.Fatal("app availability not verified")}
 // App availability create is documented as preorder creation. Do not invoke
 // that API without verifying regular-sale semantics, or set a release date.
 var iap single
 st:=get(ip+"/inAppPurchaseAvailability",nil,&iap)
 fmt.Printf("CLIP_IAP_AVAILABILITY_HTTP %d\n",st)
 verify:=func(a resource)bool{
  if a.Type!="inAppPurchaseAvailabilities"||a.ID==""{t.Fatal("invalid IAP availability")}
  var rows list
  if get("/v1/inAppPurchaseAvailabilities/"+url.PathEscape(a.ID)+"/availableTerritories",url.Values{"limit":{"200"}},&rows)!=200||rows.Links.Next!=""{t.Fatal("IAP availability readback incomplete")}
  found:=map[string]bool{}
  for _,r:=range rows.Data{if r.Type!="territories"||found[r.ID]||!all[r.ID]{t.Fatal("invalid territory readback")};found[r.ID]=true}
  matches:=!found["CHN"]&&len(found)==len(desired)&&a.Attributes["availableInNewTerritories"]==false
  fmt.Printf("CLIP_IAP_TERRITORIES count=%d CHN=%t matches=%t\n",len(found),found["CHN"],matches)
  return matches
 }
 if st==200{if verify(iap.Data){fmt.Println("CLIP_IAP_AVAILABILITY_VERIFIED already matched");return}}else if st!=404{t.Fatal("IAP availability not verified")}
 if os.Getenv("ILS_CLIP_TERRITORY_APPLY")!="1"{fmt.Println("READ_ONLY_NO_WRITES");return}
 body:=map[string]any{"data":map[string]any{"type":"inAppPurchaseAvailabilities","attributes":map[string]any{"availableInNewTerritories":false},"relationships":map[string]any{"availableTerritories":map[string]any{"data":desired},"inAppPurchase":map[string]any{"data":map[string]string{"type":"inAppPurchases","id":id}}}}}
 var made single
 fmt.Println("CLIP_IAP_AVAILABILITY_WRITE_BEGIN")
 if e:=ascPOST(ctx,cfg,"/v1/inAppPurchaseAvailabilities",body,&made);e!=nil{t.Fatal("write unconfirmed; reconcile before retry: ",e)}
 var saved single
 if get(ip+"/inAppPurchaseAvailability",nil,&saved)!=200||saved.Data.ID!=made.Data.ID||!verify(saved.Data){t.Fatal("write readback unverified")}
 fmt.Println("CLIP_IAP_AVAILABILITY_VERIFIED no app preorder or submission")
}
