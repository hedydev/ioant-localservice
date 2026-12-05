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
        if os.Getenv("ILS_CLIP_PRO_LOCALIZE")=="1"{t.Fatal("localization requires existing verified product")}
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
    if os.Getenv("ILS_CLIP_PRO_LOCALIZE")!="1" {return}
    // Version-based API: create only one missing editable version, and fill
    // missing locales. No overwrite of existing text and no review submission.
    versionPath:="/v2/inAppPurchases/"+url.PathEscape(id)+"/versions"
    versions:=get(versionPath,url.Values{"limit":{"50"}})
    type versionAttrs struct { State string `json:"state"` }
    checkVersion:=func(r ascResource) {
        var a versionAttrs
        if r.Type!="inAppPurchaseVersions"||r.ID==""||json.Unmarshal(r.Attributes,&a)!=nil||a.State!="PREPARE_FOR_SUBMISSION"{t.Fatal("expected one editable purchase version")}
    }
    if len(versions)>1{t.Fatal("multiple purchase versions; manual review required")}
    if len(versions)==0{
        var made ascSingleResponse
        fmt.Println("CLIP_PRO_VERSION_CREATE_BEGIN")
        body:=map[string]any{"data":map[string]any{"type":"inAppPurchaseVersions","relationships":map[string]any{"inAppPurchase":map[string]any{"data":map[string]string{"type":"inAppPurchases","id":id}}}}}
        if ascPOST(ctx,cfg,"/v1/inAppPurchaseVersions",body,&made)!=nil{t.Fatal("purchase draft version create unconfirmed; reconcile first")}
        checkVersion(made.Data)
        versions=get(versionPath,url.Values{"limit":{"50"}})
        if len(versions)!=1||versions[0].ID!=made.Data.ID{t.Fatal("version relationship not verified")}
    }
    checkVersion(versions[0])
    versionID:=versions[0].ID
    lp:="/v1/inAppPurchaseVersions/"+url.PathEscape(versionID)+"/localizations"
    type localeCopy struct { Locale string `json:"locale"`; Name string `json:"name"`; Description string `json:"description"` }
    desired:=[]localeCopy{
        {"en-US","Clip Pro Lifetime","Unlimited clips, tags and optional iCloud."},
        {"zh-Hans","Clip Pro 永久版","无限剪藏、自定义标签及可选 iCloud 同步。"},
        {"zh-Hant","Clip Pro 永久版","無限剪藏、自訂標籤及選用 iCloud 同步。"},
        {"ja","Clip Pro 買い切り版","無制限のクリップとタグ、任意のiCloud同期。"},
        {"ko","Clip Pro 영구 이용권","무제한 클립과 태그, 선택적 iCloud 동기화."},
    }
    readLocales:=func()map[string]localeCopy{
        out:=map[string]localeCopy{}
        for _,r:=range get(lp,url.Values{"limit":{"50"}}){var x localeCopy;if r.Type!="inAppPurchaseLocalizations"||r.ID==""||json.Unmarshal(r.Attributes,&x)!=nil||x.Locale==""||out[x.Locale].Locale!=""{t.Fatal("localization inventory invalid")};out[x.Locale]=x}
        return out
    }
    current:=readLocales()
    for _,want:=range desired{
        if len([]rune(want.Name))<2||len([]rune(want.Name))>30||len([]rune(want.Description))>45{t.Fatal("copy limit exceeded")}
        if existing,ok:=current[want.Locale];ok&&existing!=want{t.Fatal("existing purchase localization differs; no overwrite")}
    }
    for _,want:=range desired{
        if _,ok:=current[want.Locale];ok{continue}
        var made ascSingleResponse
        body:=map[string]any{"data":map[string]any{"type":"inAppPurchaseLocalizations","attributes":want,"relationships":map[string]any{"version":map[string]any{"data":map[string]string{"type":"inAppPurchaseVersions","id":versionID}}}}}
        fmt.Printf("CLIP_PRO_LOCALIZE_BEGIN %s\n",want.Locale)
        if ascPOST(ctx,cfg,"/v2/inAppPurchaseLocalizations",body,&made)!=nil{t.Fatal("localization create unconfirmed; reconcile before repeating")}
        var check ascSingleResponse;var saved localeCopy
        if made.Data.Type!="inAppPurchaseLocalizations"||made.Data.ID==""||ascGET(ctx,cfg,"/v2/inAppPurchaseLocalizations/"+url.PathEscape(made.Data.ID),nil,&check)!=nil||check.Data.ID!=made.Data.ID||json.Unmarshal(check.Data.Attributes,&saved)!=nil||saved!=want{t.Fatal("localization readback failed")}
        fmt.Printf("CLIP_PRO_LOCALIZE_VERIFIED %s\n",want.Locale)
    }
    current=readLocales()
    for _,want:=range desired{if current[want.Locale]!=want{t.Fatal("final locale verification failed")}}
    fmt.Println("CLIP_PRO_FIVE_LOCALES_VERIFIED no_price_or_submission_writes")
}
