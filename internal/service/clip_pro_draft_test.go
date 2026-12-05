//go:build clip_pro_draft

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

// Explicit operator task. Create only the approved non-consumable draft;
// no price, availability, family sharing, review submission or activation.
func TestClipProDraft(t *testing.T) {
    if os.Getenv("ILS_CLIP_PRO_DRAFT")!="1" {t.Skip("explicit draft operator task required")}
    root,e:=filepath.Abs("../..");if e!=nil{t.Fatal("resolve root")}
    a:=&App{data:filepath.Join(root,".localservice")}
    cfg,e:=a.readAppStoreConnectConfig();if e!=nil{t.Fatal("ASC config unavailable")}
    ctx,cancel:=context.WithTimeout(context.Background(),95*time.Second);defer cancel()
    type list struct { Data []ascResource `json:"data"`; Links struct { Next string `json:"next"` } `json:"links"` }
    get:=func(path string,q url.Values) []ascResource {
        var l list
        if ascGET(ctx,cfg,path,q,&l)!=nil||l.Links.Next!=""{t.Fatal("inventory incomplete; no blind retry")}
        return l.Data
    }
    type appAttrs struct { Bundle string `json:"bundleId"`; Name string `json:"name"`; SKU string `json:"sku"` }
    apps:=get("/v1/apps",url.Values{"filter[bundleId]":{"com.ioant.clip"},"limit":{"2"}})
    if len(apps)!=1||apps[0].Type!="apps"||apps[0].ID==""{t.Fatal("app ambiguous")}
    p:="/v1/apps/"+url.PathEscape(apps[0].ID)
    var app ascSingleResponse;var v appAttrs
    if ascGET(ctx,cfg,p,nil,&app)!=nil||app.Data.ID!=apps[0].ID||app.Data.Type!="apps"||json.Unmarshal(app.Data.Attributes,&v)!=nil||v.Bundle!="com.ioant.clip"||v.Name!="ioant-Clip"||v.SKU!="ioant-clip"{t.Fatal("exact app identity mismatch")}
    const product="com.ioant.clip.pro.lifetime"
    type purchase struct { Product string `json:"productId"`; Kind string `json:"inAppPurchaseType"`; Name string `json:"name"`; State string `json:"state"` }
    find:=func() []ascResource{
        rows:=get(p+"/inAppPurchasesV2",url.Values{"limit":{"100"}})
        found:=[]ascResource{}
        for _,r:=range rows{var x purchase;if json.Unmarshal(r.Attributes,&x)!=nil||r.Type!="inAppPurchases"||r.ID==""{t.Fatal("invalid product resource")};if x.Product==product{if x.Kind!="NON_CONSUMABLE"{t.Fatal("existing product type mismatch")};found=append(found,r)}}
        return found
    }
    existing:=find();if len(existing)>1{t.Fatal("duplicate product")}
    fmt.Printf("CLIP_PRO_EXISTING_COUNT %d\n",len(existing))
    id:=""
    if len(existing)==1{id=existing[0].ID}else{
        body:=map[string]any{"data":map[string]any{"type":"inAppPurchases","attributes":map[string]string{"name":"Clip Pro Lifetime","productId":product,"inAppPurchaseType":"NON_CONSUMABLE","reviewNote":"One-time Pro unlock for unlimited local clips, custom tags, favorite and important markers, and optional iCloud sync. Restore eligible purchases with StoreKit. Cloud sync is separately enabled by the user."},"relationships":map[string]any{"app":map[string]any{"data":map[string]string{"type":"apps","id":app.Data.ID}}}}}
        fmt.Println("CLIP_PRO_CREATE_DRAFT_BEGIN")
        var created ascSingleResponse
        if ascPOST(ctx,cfg,"/v2/inAppPurchases",body,&created)!=nil{t.Fatal("create outcome unconfirmed; inspect inventory before any new attempt")}
        if created.Data.Type!="inAppPurchases"||created.Data.ID==""{t.Fatal("create response unverified; inspect inventory")}
        id=created.Data.ID
    }
    var detail ascSingleResponse;var x purchase
    if ascGET(ctx,cfg,"/v2/inAppPurchases/"+url.PathEscape(id),nil,&detail)!=nil||detail.Data.ID!=id||detail.Data.Type!="inAppPurchases"||json.Unmarshal(detail.Data.Attributes,&x)!=nil||x.Product!=product||x.Kind!="NON_CONSUMABLE"{t.Fatal("exact product readback failed")}
    rows:=find();if len(rows)!=1||rows[0].ID!=id{t.Fatal("app relationship not verified")}
    raw,_:=json.Marshal(x)
    fmt.Printf("CLIP_PRO_DRAFT_VERIFIED %s\n",raw)
    fmt.Println("NO_PRICE_OR_AVAILABILITY_OR_SUBMISSION_WRITES")
}
