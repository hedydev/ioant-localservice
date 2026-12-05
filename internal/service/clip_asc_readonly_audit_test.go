//go:build clip_asc_readonly_audit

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

// Explicitly invoked operator audit. Never runs in the ordinary test suite.
// Reuse the configured ILS credential locally; print no key, token or raw response.
func TestClipASCReadOnlyAudit(t *testing.T) {
    if os.Getenv("ILS_CLIP_ASC_READONLY") != "1" { t.Skip("explicit operator audit required") }
    root, err := filepath.Abs("../..")
    if err != nil { t.Fatal("resolve ILS root failed") }
    a := &App{data: filepath.Join(root,".localservice")}
    cfg, err := a.readAppStoreConnectConfig()
    if err != nil { t.Fatal("ASC configuration unavailable or invalid; no requests made") }
    ctx, cancel := context.WithTimeout(context.Background(), 95*time.Second)
    defer cancel()
    type list struct {
        Data []ascResource `json:"data"`
        Links struct { Next string `json:"next"` } `json:"links"`
    }
    emit := func(label string, value any) {
        raw, _ := json.Marshal(value)
        fmt.Printf("%s %s\n",label,raw)
    }
    get := func(path string, query url.Values) list {
        var result list
        if err := ascGET(ctx,cfg,path,query,&result); err != nil {
            // Classify only; server diagnostics may include unrelated identifiers.
            t.Fatalf("ASC GET failed for requested resource category; no mutation performed")
        }
        return result
    }
    apps := get("/v1/apps",url.Values{"filter[bundleId]":{"com.ioant.clip"},"fields[apps]":{"bundleId,name"},"limit":{"2"}})
    emit("CLIP_APP_COUNT",len(apps.Data))
    if len(apps.Data)==0 { fmt.Println("CLIP_APP_NOT_VISIBLE_TO_CONFIGURED_KEY"); return }
    if len(apps.Data)!=1 || apps.Links.Next!="" { t.Fatal("ambiguous app match") }
    app:=apps.Data[0]
    var attrs struct { BundleID string `json:"bundleId"`; Name string `json:"name"` }
    if json.Unmarshal(app.Attributes,&attrs)!=nil || app.ID=="" || app.Type!="apps" { t.Fatal("invalid app resource") }
    emit("CLIP_APP_LIST_EVIDENCE",map[string]any{"bundle_present":attrs.BundleID!="","bundle_matches":attrs.BundleID=="com.ioant.clip","name_matches":attrs.Name=="ioant-Clip","next_present":apps.Links.Next!=""})
    if attrs.BundleID!="" && attrs.BundleID!="com.ioant.clip" { if attrs.Name=="ioant-Clip" { emit("CLIP_ACTUAL_LIST_BUNDLE_ID",attrs.BundleID) } }
    path:="/v1/apps/"+url.PathEscape(app.ID)
    // Sparse fieldsets can omit attributes. Require independently fetched exact identity.
    var detail ascSingleResponse
    if err:=ascGET(ctx,cfg,path,nil,&detail); err!=nil { t.Fatal("exact app detail GET failed") }
    var verified struct { BundleID string `json:"bundleId"`; Name string `json:"name"`; SKU string `json:"sku"`; PrimaryLocale string `json:"primaryLocale"` }
    if json.Unmarshal(detail.Data.Attributes,&verified)!=nil || detail.Data.ID!=app.ID || detail.Data.Type!="apps" { t.Fatal("invalid app detail") }
    emit("CLIP_APP_DETAIL_EVIDENCE",map[string]any{"bundle_present":verified.BundleID!="","bundle_matches":verified.BundleID=="com.ioant.clip","sku_matches":verified.SKU=="ioant-clip","name_matches":verified.Name=="ioant-Clip","primary_locale":verified.PrimaryLocale})
    if verified.BundleID!="com.ioant.clip" { if verified.Name=="ioant-Clip" { emit("CLIP_ACTUAL_DETAIL_BUNDLE_ID",verified.BundleID) }; t.Fatal("exact app identity unverified") }
    emit("CLIP_APP",verified)
    versions:=get(path+"/appStoreVersions",url.Values{"fields[appStoreVersions]":{"platform,versionString,appStoreState"},"limit":{"100"}})
    for _, item:=range versions.Data {
        var row struct { Platform string `json:"platform"`; Version string `json:"versionString"`; State string `json:"appStoreState"` }
        if json.Unmarshal(item.Attributes,&row)!=nil { t.Fatal("version decode failed") }
        emit("CLIP_STORE_VERSION",row)
    }
    emit("CLIP_VERSION_LIST_COMPLETE",versions.Links.Next=="")
    if versions.Links.Next!="" { t.Fatal("incomplete version list") }
    // Inventory field presence only. Do not print previously entered text or URLs.
    inspectLocalizations:=func(label, scope string, rows list, keys []string) {
        if rows.Links.Next!="" { t.Fatal("incomplete localization list") }
        for _, item:=range rows.Data {
            var values map[string]json.RawMessage
            if json.Unmarshal(item.Attributes,&values)!=nil { t.Fatal("localization decode failed") }
            var locale string
            if json.Unmarshal(values["locale"],&locale)!=nil || locale=="" { t.Fatal("missing locale") }
            present:=map[string]bool{}
            for _, key:=range keys {
                var v string
                present[key]=json.Unmarshal(values[key],&v)==nil && v!=""
            }
            emit(label,map[string]any{"scope":scope,"locale":locale,"populated":present})
        }
        emit("CLIP_LOCALIZATION_COUNT",map[string]any{"scope":scope,"count":len(rows.Data)})
    }
    for _, item:=range versions.Data {
        var row struct { Platform string `json:"platform"`; Version string `json:"versionString"`; State string `json:"appStoreState"` }
        if json.Unmarshal(item.Attributes,&row)!=nil || item.ID=="" { t.Fatal("invalid version resource") }
        if row.Platform!="IOS" && row.Platform!="MAC_OS" { continue }
        localized:=get("/v1/appStoreVersions/"+url.PathEscape(item.ID)+"/appStoreVersionLocalizations",url.Values{"limit":{"50"}})
        inspectLocalizations("CLIP_VERSION_LOCALIZATION",row.Platform+" "+row.Version+" "+row.State,localized,[]string{"description","keywords","promotionalText","supportUrl","marketingUrl"})
    }
    infos:=get(path+"/appInfos",url.Values{"limit":{"50"}})
    if infos.Links.Next!="" { t.Fatal("incomplete app info list") }
    for _, item:=range infos.Data {
        var row struct { State string `json:"appStoreState"` }
        if json.Unmarshal(item.Attributes,&row)!=nil || item.ID=="" { t.Fatal("invalid app info resource") }
        localized:=get("/v1/appInfos/"+url.PathEscape(item.ID)+"/appInfoLocalizations",url.Values{"limit":{"50"}})
        inspectLocalizations("CLIP_APP_INFO_LOCALIZATION",row.State,localized,[]string{"name","subtitle","privacyPolicyUrl","privacyChoicesUrl"})
        // Read current questionnaire, never modify its answers.
        var age ascSingleResponse
        if err:=ascGET(ctx,cfg,"/v1/appInfos/"+url.PathEscape(item.ID)+"/ageRatingDeclaration",nil,&age);err!=nil{t.Fatal("age questionnaire GET failed; no mutation")}
        if age.Data.Type!="ageRatingDeclarations"||age.Data.ID==""{t.Fatal("invalid age declaration resource")}
        var answers map[string]json.RawMessage
        if json.Unmarshal(age.Data.Attributes,&answers)!=nil{t.Fatal("invalid age attributes")}
        emit("CLIP_AGE_DECLARATION",answers)
        fmt.Println("CLIP_AGE_READONLY_COMPLETE")
    }
    purchases:=get(path+"/inAppPurchasesV2",url.Values{"fields[inAppPurchases]":{"productId,inAppPurchaseType,state"},"limit":{"100"}})
    count:=0
    for _, item:=range purchases.Data {
        var row struct { Product string `json:"productId"`; Kind string `json:"inAppPurchaseType"`; State string `json:"state"` }
        if json.Unmarshal(item.Attributes,&row)!=nil { t.Fatal("purchase decode failed") }
        if row.Product=="com.ioant.clip.pro.lifetime" { count++; emit("CLIP_PRO_PRODUCT",row) }
    }
    emit("CLIP_PRO_PRODUCT_COUNT",count)
    emit("CLIP_PURCHASE_LIST_COMPLETE",purchases.Links.Next=="")
    fmt.Println("CLIP_ASC_READONLY_COMPLETE")
}
