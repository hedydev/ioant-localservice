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
    if json.Unmarshal(app.Attributes,&attrs)!=nil || attrs.BundleID!="com.ioant.clip" || app.ID=="" { t.Fatal("app identity mismatch") }
    emit("CLIP_APP",attrs)
    path:="/v1/apps/"+url.PathEscape(app.ID)
    versions:=get(path+"/appStoreVersions",url.Values{"fields[appStoreVersions]":{"platform,versionString,appStoreState"},"limit":{"100"}})
    for _, item:=range versions.Data {
        var row struct { Platform string `json:"platform"`; Version string `json:"versionString"`; State string `json:"appStoreState"` }
        if json.Unmarshal(item.Attributes,&row)!=nil { t.Fatal("version decode failed") }
        emit("CLIP_STORE_VERSION",row)
    }
    emit("CLIP_VERSION_LIST_COMPLETE",versions.Links.Next=="")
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
