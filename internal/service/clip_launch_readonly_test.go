//go:build clip_launch_readonly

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

func TestClipLaunchReadOnly(t *testing.T){
 if os.Getenv("ILS_CLIP_LAUNCH_READONLY")!="1"{t.Skip("explicit read-only task")}
 root,e:=filepath.Abs("../..");if e!=nil{t.Fatal(e)}
 a:=&App{data:filepath.Join(root,".localservice")}
 cfg,e:=a.readAppStoreConnectConfig();if e!=nil{t.Fatal("ASC configuration unavailable")}
 ctx,cancel:=context.WithTimeout(context.Background(),120*time.Second);defer cancel()
 type list struct{Data []ascResource `json:"data"`;Links struct{Next string `json:"next"`} `json:"links"`}
 read:=func(p string,q url.Values)(list,bool){var l list;if e:=ascGET(ctx,cfg,p,q,&l);e!=nil{return l,false};return l,true}
 attrs:=func(r ascResource)map[string]any{var x map[string]any;if json.Unmarshal(r.Attributes,&x)!=nil{t.Fatal("decode error")};return x}
 rows,ok:=read("/v1/apps",url.Values{"filter[bundleId]":{"com.ioant.clip"},"limit":{"2"}})
 if !ok||len(rows.Data)!=1||rows.Links.Next!=""{t.Fatal("app not unique")}
 ap:="/v1/apps/"+url.PathEscape(rows.Data[0].ID)
 var app ascSingleResponse
 if ascGET(ctx,cfg,ap,nil,&app)!=nil||app.Data.ID!=rows.Data[0].ID||app.Data.Type!="apps"{t.Fatal("app detail mismatch")}
 v:=attrs(app.Data);if v["bundleId"]!="com.ioant.clip"||v["name"]!="ioant-Clip"||v["sku"]!="ioant-clip"{t.Fatal("exact identity mismatch")}
 fmt.Println("CLIP_APP_IDENTITY_VERIFIED")
 purchases,ok:=read(ap+"/inAppPurchasesV2",url.Values{"limit":{"100"}});if !ok||purchases.Links.Next!=""{t.Fatal("product inventory incomplete")}
 var id string
 for _,r:=range purchases.Data{v:=attrs(r);if v["productId"]=="com.ioant.clip.pro.lifetime"{if id!=""||v["inAppPurchaseType"]!="NON_CONSUMABLE"{t.Fatal("product conflict")};id=r.ID;fmt.Println("CLIP_PRO_STATE",v["state"])}}
 if id==""{t.Fatal("product missing")}
 ip:="/v2/inAppPurchases/"+url.PathEscape(id)
 // Distinguish inaccessible from empty relationships. Never print raw responses.
 for _,x:=range []struct{label,path string; q url.Values}{
 {"PRO_VERSIONS",ip+"/versions",url.Values{"limit":{"50"}}},
 {"PRO_PRICE_POINTS_USA",ip+"/pricePoints",url.Values{"filter[territory]":{"USA"},"limit":{"100"}}},
 {"BUILDS",ap+"/builds",url.Values{"limit":{"50"}}},
 {"BETA_GROUPS",ap+"/betaGroups",url.Values{"limit":{"50"}}},
 }{
  l,ok:=read(x.path,x.q);if !ok{fmt.Println("CLIP_"+x.label+"_UNVERIFIED");continue}
  fmt.Printf("CLIP_%s_COUNT %d complete=%t\n",x.label,len(l.Data),l.Links.Next=="")
  if x.label=="PRO_PRICE_POINTS_USA"{for _,r:=range l.Data{v:=attrs(r);if s,ok:=v["customerPrice"].(string);ok&&oneOf(s,"2.99","4.99","6.99","9.99","14.99","19.99","24.99","29.99"){fmt.Println("CLIP_USD_PRICE_OPTION",s)}}}
  if x.label=="PRO_VERSIONS"{for _,r:=range l.Data{fmt.Println("CLIP_PRO_VERSION_STATE",attrs(r)["state"])}}
  if x.label=="BUILDS"{for _,r:=range l.Data{v:=attrs(r);fmt.Printf("CLIP_BUILD version=%v processing=%v expired=%v\n",v["version"],v["processingState"],v["expired"])}}
  if x.label=="BETA_GROUPS"{for _,r:=range l.Data{v:=attrs(r);fmt.Printf("CLIP_BETA_GROUP internal=%v public_link_enabled=%v\n",v["isInternalGroup"],v["publicLinkEnabled"])}}
 }
 for _,x:=range []struct{label,path string}{
 {"PRO_PRICE_SCHEDULE",ip+"/iapPriceSchedule"},
 {"PRO_AVAILABILITY",ip+"/inAppPurchaseAvailability"},
 {"APP_AVAILABILITY",ap+"/appAvailabilityV2"},
 {"APP_PRICE_SCHEDULE",ap+"/appPriceSchedule"},
 }{
 var r ascSingleResponse
 if e:=ascGET(ctx,cfg,x.path,nil,&r);e!=nil{fmt.Println("CLIP_"+x.label+"_UNVERIFIED");continue}
 fmt.Printf("CLIP_%s present=%t resource_type=%s\n",x.label,r.Data.ID!="",r.Data.Type)
 }
 fmt.Println("CLIP_LAUNCH_READONLY_COMPLETE no writes")
}
