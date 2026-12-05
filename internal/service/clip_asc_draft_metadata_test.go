//go:build clip_asc_draft_metadata

package service

import (
    "bytes"
    "context"
    "crypto/sha256"
    "encoding/hex"
    "encoding/json"
    "fmt"
    "io"
    "net/http"
    "net/url"
    "os"
    "os/exec"
    "path/filepath"
    "sort"
    "strings"
    "testing"
    "time"
    "unicode/utf8"
)

// An explicitly invoked, draft-only operator task. It cannot submit builds,
// create an App, change availability/prices or update existing nonempty copy.
const clipMetadataCommit = "76a47c51add0a313d9043c9b6f4ee38b0e7ee3a7"
const clipMetadataPath = "docs/app-store/metadata.json"
const clipDraftBundle = "com.ioant.clip"
const clipDraftVersion = "1.0.0"

type clipDraftCopy struct {
    Subtitle string `json:"subtitle"`
    Description string `json:"description"`
    Keywords string `json:"keywords"`
    PromotionalText string `json:"promotionalText"`
}
type clipDraftManifest struct {
    BundleID string `json:"bundleId"`
    Name string `json:"name"`
    Version string `json:"version"`
    PrimaryLocale string `json:"primaryLocale"`
    Status string `json:"status"`
    Localizations map[string]clipDraftCopy `json:"localizations"`
}
type clipDraftList struct {
    Data []ascResource `json:"data"`
    Links struct { Next string `json:"next"` } `json:"links"`
}
type clipDraftChange struct {
    Method string `json:"method"`
    Path string `json:"path"`
    Scope string `json:"scope"`
    Type string `json:"type"`
    ID string `json:"id,omitempty"`
    Attributes map[string]string `json:"attributes"`
    ParentType string `json:"parentType,omitempty"`
    ParentID string `json:"parentId,omitempty"`
    ParentRelation string `json:"parentRelation,omitempty"`
}

func clipDraftAttributes(r ascResource) (map[string]string,error) {
    var raw map[string]json.RawMessage
    if err:=json.Unmarshal(r.Attributes,&raw); err!=nil { return nil,err }
    out:=map[string]string{}
    for k,v:=range raw {
        var s string
        if json.Unmarshal(v,&s)==nil { out[k]=s }
    }
    return out,nil
}
func clipDraftMissing(existing,desired map[string]string) (map[string]string,error) {
    result:=map[string]string{}
    for k,v:=range desired {
        if existing[k]==v { continue }
        if strings.TrimSpace(existing[k])!="" { return nil,fmt.Errorf("existing nonempty field conflicts: %s",k) }
        result[k]=v
    }
    return result,nil
}
func clipDraftWrite(ctx context.Context,cfg AppStoreConnectConfig,op clipDraftChange) (ascResource,error) {
    var zero ascResource
    if op.Method!="POST" && op.Method!="PATCH" { return zero,fmt.Errorf("unsupported method") }
    if op.Type!="appStoreVersions" && op.Type!="appInfoLocalizations" && op.Type!="appStoreVersionLocalizations" { return zero,fmt.Errorf("unsupported resource") }
    expected:="/v1/"+op.Type
    if op.Method=="PATCH" { expected+="/"+url.PathEscape(op.ID) }
    if op.Path!=expected || (op.Type=="appStoreVersions" && op.Method!="PATCH") { return zero,fmt.Errorf("unexpected draft path") }
    data:=map[string]any{"type":op.Type,"attributes":op.Attributes}
    if op.Method=="PATCH" { data["id"]=op.ID } else {
        data["relationships"]=map[string]any{op.ParentRelation:map[string]any{"data":map[string]string{"type":op.ParentType,"id":op.ParentID}}}
    }
    raw,err:=json.Marshal(map[string]any{"data":data})
    if err!=nil { return zero,fmt.Errorf("encode draft payload") }
    token,err:=ascJWT(cfg,time.Now().UTC())
    if err!=nil { return zero,fmt.Errorf("sign request failed") }
    req,err:=http.NewRequestWithContext(ctx,op.Method,appStoreConnectOrigin+op.Path,bytes.NewReader(raw))
    if err!=nil { return zero,fmt.Errorf("construct draft request") }
    req.Header.Set("Authorization","Bearer "+token)
    req.Header.Set("Content-Type","application/json")
    req.Header.Set("Accept","application/json")
    client:=&http.Client{Timeout:20*time.Second,CheckRedirect:func(*http.Request,[]*http.Request) error {return fmt.Errorf("redirect refused")}}
    resp,err:=client.Do(req)
    if err!=nil { return zero,fmt.Errorf("draft request outcome unknown; reconcile before repeating") }
    defer resp.Body.Close()
    if resp.StatusCode<200 || resp.StatusCode>=300 {
        var e ascErrorResponse
        _=json.NewDecoder(io.LimitReader(resp.Body,64<<10)).Decode(&e)
        code:=""
        if len(e.Errors)>0 { code=e.Errors[0].Code }
        return zero,fmt.Errorf("Apple rejected draft operation HTTP %d code=%s",resp.StatusCode,code)
    }
    var result ascSingleResponse
    if json.NewDecoder(io.LimitReader(resp.Body,4<<20)).Decode(&result)!=nil || result.Data.Type!=op.Type || result.Data.ID=="" || (op.ID!=""&&result.Data.ID!=op.ID) {
        return zero,fmt.Errorf("write response unverified; reconcile before repeating")
    }
    return result.Data,nil
}

func TestClipASCDraftMetadata(t *testing.T) {
    if os.Getenv("ILS_CLIP_DRAFT_METADATA")!="1" { t.Skip("explicit operator task only") }
    root,err:=filepath.Abs("../..")
    if err!=nil { t.Fatal("resolve ILS root") }
    clipRoot:=filepath.Join(filepath.Dir(root),"ioant-Clip")
    cmd:=exec.Command("git","-C",clipRoot,"show",clipMetadataCommit+":"+clipMetadataPath)
    raw,err:=cmd.Output()
    if err!=nil || len(raw)>256<<10 { t.Fatal("pinned Clip metadata unavailable") }
    var m clipDraftManifest
    if json.Unmarshal(raw,&m)!=nil || m.BundleID!=clipDraftBundle || m.Name!="ioant-Clip" || m.PrimaryLocale!="en-US" || m.Version!=clipDraftVersion || m.Status!="draft-pending-runtime-and-owner-approval" { t.Fatal("unexpected metadata manifest") }
    locales:=[]string{"en-US","ja","ko","zh-Hans","zh-Hant"}
    if len(m.Localizations)!=len(locales) { t.Fatal("unexpected locale count") }
    for _,locale:=range locales {
        v,ok:=m.Localizations[locale]
        if !ok || v.Subtitle=="" || utf8.RuneCountInString(v.Subtitle)>30 || v.Description=="" || utf8.RuneCountInString(v.Description)>4000 || v.Keywords=="" || len(v.Keywords)>100 || v.PromotionalText=="" || utf8.RuneCountInString(v.PromotionalText)>170 { t.Fatal("invalid localized draft limits") }
    }
    a:=&App{data:filepath.Join(root,".localservice")}
    cfg,err:=a.readAppStoreConnectConfig()
    if err!=nil { t.Fatal("ASC configuration unavailable") }
    ctx,cancel:=context.WithTimeout(context.Background(),240*time.Second)
    defer cancel()
    list:=func(path string,q url.Values) []ascResource {
        var rows clipDraftList
        if err:=ascGET(ctx,cfg,path,q,&rows); err!=nil { t.Fatal("ASC read-only inventory failed at resource collection") }
        if rows.Links.Next!="" { t.Fatal("incomplete inventory") }
        return rows.Data
    }
    attrs:=func(r ascResource) map[string]string {
        v,e:=clipDraftAttributes(r);if e!=nil {t.Fatal("invalid ASC attributes")};return v
    }
    getPlan:=func() []clipDraftChange {
        plan:=[]clipDraftChange{}
        apps:=list("/v1/apps",url.Values{"filter[bundleId]":{clipDraftBundle},"limit":{"2"}})
        if len(apps)!=1 || apps[0].Type!="apps" || apps[0].ID=="" { t.Fatal("ambiguous app record") }
        appPath:="/v1/apps/"+url.PathEscape(apps[0].ID)
        var app ascSingleResponse
        if ascGET(ctx,cfg,appPath,nil,&app)!=nil || app.Data.ID!=apps[0].ID || app.Data.Type!="apps" { t.Fatal("app detail unavailable") }
        av:=attrs(app.Data)
        if av["bundleId"]!=clipDraftBundle || av["name"]!=m.Name || av["sku"]!="ioant-clip" || av["primaryLocale"]!=m.PrimaryLocale { t.Fatal("exact Clip app identity mismatch") }
        versions:=list(appPath+"/appStoreVersions",url.Values{"limit":{"50"}})
        if len(versions)!=2 { t.Fatal("expected exactly two initial platform versions") }
        sort.Slice(versions,func(i,j int)bool{return attrs(versions[i])["platform"]<attrs(versions[j])["platform"]})
        seen:=map[string]bool{}
        for _,v:=range versions {
            x:=attrs(v); p:=x["platform"]
            if v.Type!="appStoreVersions" || v.ID=="" || (p!="IOS"&&p!="MAC_OS") || seen[p] || x["appStoreState"]!="PREPARE_FOR_SUBMISSION" || (x["versionString"]!="1.0"&&x["versionString"]!=clipDraftVersion) { t.Fatal("version identity or editable state mismatch") }
            seen[p]=true
            if x["versionString"]!=clipDraftVersion {
                plan=append(plan,clipDraftChange{Method:"PATCH",Path:"/v1/appStoreVersions/"+url.PathEscape(v.ID),Scope:p+" version",Type:"appStoreVersions",ID:v.ID,Attributes:map[string]string{"versionString":clipDraftVersion}})
            }
        }
        infos:=list(appPath+"/appInfos",url.Values{"limit":{"50"}})
        if len(infos)!=1 || infos[0].Type!="appInfos" || infos[0].ID=="" || attrs(infos[0])["appStoreState"]!="PREPARE_FOR_SUBMISSION" { t.Fatal("expected one editable initial app info") }
        localize:=func(parent ascResource,relation,resourceType,scope string,desired func(string)map[string]string) {
            parentPath:="/v1/"+parent.Type+"/"+url.PathEscape(parent.ID)+"/"+resourceType
            current:=list(parentPath,url.Values{"limit":{"50"}})
            byLocale:=map[string]ascResource{}
            for _,r:=range current {
                x:=attrs(r); l:=x["locale"]
                if r.Type!=resourceType||r.ID==""||l==""||byLocale[l].ID!="" { t.Fatal("invalid or duplicate locale") }
                byLocale[l]=r
            }
            for _,l:=range locales {
                want:=desired(l)
                if old,ok:=byLocale[l];ok {
                    missing,e:=clipDraftMissing(attrs(old),want)
                    if e!=nil { t.Fatalf("draft conflict in %s %s: %v",scope,l,e) }
                    if len(missing)>0 { plan=append(plan,clipDraftChange{Method:"PATCH",Path:"/v1/"+resourceType+"/"+url.PathEscape(old.ID),Scope:scope+" "+l,Type:resourceType,ID:old.ID,Attributes:missing}) }
                }else{
                    want["locale"]=l
                    plan=append(plan,clipDraftChange{Method:"POST",Path:"/v1/"+resourceType,Scope:scope+" "+l,Type:resourceType,Attributes:want,ParentType:parent.Type,ParentID:parent.ID,ParentRelation:relation})
                }
            }
        }
        // Link-only mode is opt-in after the independent public HTTPS receipt.
        if os.Getenv("ILS_CLIP_STORE_LINKS")=="1" {
            localize(infos[0],"appInfo","appInfoLocalizations","app info",func(l string)map[string]string{return map[string]string{"privacyPolicyUrl":"https://clip.ioant.com/privacy.html"}})
            for _,v:=range versions {
                localize(v,"appStoreVersion","appStoreVersionLocalizations",attrs(v)["platform"],func(l string)map[string]string{return map[string]string{"marketingUrl":"https://clip.ioant.com/","supportUrl":"https://clip.ioant.com/support.html"}})
            }
            // Never create a missing locale or change version in link-only mode.
            for _,op:=range plan {if op.Method!="PATCH"||op.Type=="appStoreVersions"{t.Fatal("link-only requires existing matching versions/locales")}}
            return plan
        }
        // The original copy operation does not touch URLs.
        localize(infos[0],"appInfo","appInfoLocalizations","app info",func(l string)map[string]string{return map[string]string{"name":m.Name,"subtitle":m.Localizations[l].Subtitle}})
        for _,v:=range versions {
            localize(v,"appStoreVersion","appStoreVersionLocalizations",attrs(v)["platform"],func(l string)map[string]string{
                d:=m.Localizations[l];return map[string]string{"description":d.Description,"keywords":d.Keywords,"promotionalText":d.PromotionalText}
            })
        }
        return plan
    }
    plan:=getPlan()
    encoded,err:=json.Marshal(plan)
    if err!=nil {t.Fatal("plan encode failed")}
    sum:=sha256.Sum256(encoded);digest:=hex.EncodeToString(sum[:])
    for _,op:=range plan {
        fields:=[]string{};for k:=range op.Attributes {fields=append(fields,k)};sort.Strings(fields)
        fmt.Printf("CLIP_DRAFT_PLAN %s %s fields=%s\n",op.Method,op.Scope,strings.Join(fields,","))
    }
    fmt.Printf("CLIP_DRAFT_PLAN_COUNT %d\nCLIP_DRAFT_PLAN_DIGEST %s\n",len(plan),digest)
    approval:=os.Getenv("ILS_CLIP_DRAFT_PLAN_DIGEST")
    if approval=="" {fmt.Println("CLIP_DRAFT_PLAN_ONLY apple_writes=0");return}
    if approval!=digest {t.Fatal("fresh plan differs from reviewed plan; no writes made")}
    for i,op:=range plan {
        fmt.Printf("CLIP_DRAFT_WRITE_BEGIN %d %s %s\n",i+1,op.Method,op.Scope)
        r,e:=clipDraftWrite(ctx,cfg,op)
        if e!=nil {t.Fatalf("stop after %d confirmed writes; %s: %v",i,op.Scope,e)}
        // Independently read the exact resource back; never blindly retry a write.
        var verified ascSingleResponse
        if ascGET(ctx,cfg,"/v1/"+op.Type+"/"+url.PathEscape(r.ID),nil,&verified)!=nil || verified.Data.ID!=r.ID || verified.Data.Type!=op.Type {t.Fatal("write verification failed; reconcile before repeating")}
        v:=attrs(verified.Data)
        for k,value:=range op.Attributes {if v[k]!=value {t.Fatalf("write readback mismatch for %s %s",op.Scope,k)}}
        fmt.Printf("CLIP_DRAFT_WRITE_VERIFIED %d %s\n",i+1,op.Scope)
    }
    if remaining:=getPlan();len(remaining)!=0 {t.Fatal("final draft inventory differs; do not automatically replay")}
    fmt.Printf("CLIP_DRAFT_APPLIED verified_writes=%d\n",len(plan))
}
