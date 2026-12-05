//go:build clip_pro_price

package service

import(
 "context"
 "encoding/json"
 "fmt"
 "net/http"
 "net/url"
 "os"
 "path/filepath"
 "strconv"
 "testing"
 "time"
)

func TestClipProExactPrice(t *testing.T){
 if os.Getenv("ILS_CLIP_PRO_EXACT_PRICE")!="1"{t.Skip("explicit owner-approved USD 5.80 task")}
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
 var points list
 if get(ip+"/pricePoints",url.Values{"filter[territory]":{"USA"},"include":{"territory"},"limit":{"8000"}},&points)!=200||points.Links.Next!=""{t.Fatal("price point inventory incomplete")}
 fmt.Printf("CLIP_USA_PRICE_POINTS_COMPLETE count=%d\n",len(points.Data))
 point:=""
 for _,r:=range points.Data{
  s,_:=r.Attributes["customerPrice"].(string);n,e:=strconv.ParseFloat(s,64)
  if e==nil&&n>=5&&n<=6.5{fmt.Println("CLIP_NEARBY_USD_PRICE",s)}
  if s!="5.80"&&s!="5.8"{continue}
  var l ascLinkage;if json.Unmarshal(r.Relationships["territory"].Data,&l)!=nil||l.Type!="territories"||l.ID!="USA"||r.Type!="inAppPurchasePricePoints"||point!=""{t.Fatal("price point ambiguity")}
  point=r.ID
 }
 if point==""{fmt.Println("CLIP_EXACT_USD_580_NOT_AVAILABLE no writes");return}
 fmt.Println("CLIP_EXACT_USD_580_AVAILABLE")
 // Never replace an existing schedule. Verify all manual prices and base territory.
 verify:=func()bool{
  var schedule single
  status:=get(ip+"/iapPriceSchedule",nil,&schedule)
  fmt.Printf("CLIP_PRICE_SCHEDULE_HTTP %d\n",status)
  if status==404{return false}
  if status!=200||schedule.Data.Type!="inAppPurchasePriceSchedules"||schedule.Data.ID==""{t.Fatal("schedule unverified")}
  p:="/v1/inAppPurchasePriceSchedules/"+url.PathEscape(schedule.Data.ID)
  var territory single
  if get(p+"/baseTerritory",nil,&territory)!=200||territory.Data.ID!="USA"||territory.Data.Attributes["currency"]!="USD"{t.Fatal("existing base territory differs")}
  var prices list
  if get(p+"/manualPrices",url.Values{"include":{"inAppPurchasePricePoint,territory"},"limit":{"200"}},&prices)!=200||prices.Links.Next!=""{t.Fatal("existing schedule readback incomplete")}
  if len(prices.Data)!=1{t.Fatal("existing price schedule differs; do not overwrite")}
  row:=prices.Data[0]
  var l ascLinkage
  if json.Unmarshal(row.Relationships["inAppPurchasePricePoint"].Data,&l)!=nil||l.ID!=point||l.Type!="inAppPurchasePricePoints"||row.Attributes["endDate"]!=nil{t.Fatal("existing schedule differs; do not overwrite")}
  for _,r:=range prices.Included{if r.ID==point&&r.Type=="inAppPurchasePricePoints"&&(r.Attributes["customerPrice"]=="5.80"||r.Attributes["customerPrice"]=="5.8"){fmt.Println("CLIP_PRO_USD_580_VERIFIED");return true}}
  t.Fatal("price point amount not verified");return false
 }
 if verify(){return}
 // Both documented schedule endpoints must independently confirm absence.
 var direct single
 if get("/v1/inAppPurchasePriceSchedules/"+url.PathEscape(id),nil,&direct)!=404{t.Fatal("schedule absence not independently confirmed")}
 if os.Getenv("ILS_CLIP_PRO_PRICE_APPLY")!="1"{fmt.Println("CLIP_PRICE_PLAN_READY no writes");return}
 link:=func(kind,id string)map[string]any{return map[string]any{"data":map[string]string{"type":kind,"id":id}}}
 inlineID:="${clip-price-580}"
 body:=map[string]any{"data":map[string]any{"type":"inAppPurchasePriceSchedules","relationships":map[string]any{"inAppPurchase":link("inAppPurchases",id),"baseTerritory":link("territories","USA"),"manualPrices":map[string]any{"data":[]map[string]string{{"type":"inAppPurchasePrices","id":inlineID}}}}},"included":[]map[string]any{{"type":"inAppPurchasePrices","id":inlineID,"attributes":map[string]any{"startDate":nil},"relationships":map[string]any{"inAppPurchaseV2":link("inAppPurchases",id),"inAppPurchasePricePoint":link("inAppPurchasePricePoints",point)}}}}
 var made single
 fmt.Println("CLIP_PRO_PRICE_WRITE_BEGIN")
 if e:=ascPOST(ctx,cfg,"/v1/inAppPurchasePriceSchedules",body,&made);e!=nil{t.Fatal("price write not confirmed: ",e)}
 if made.Data.Type!="inAppPurchasePriceSchedules"||made.Data.ID==""{t.Fatal("price write result unverified; reconcile before repeating")}
 if !verify(){t.Fatal("price readback missing; reconcile before repeating")}
 fmt.Println("CLIP_PRICE_APPLIED_NO_SUBMISSION")
}
