//go:build clip_icon_readback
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
func TestClipIconReadback(t *testing.T){
 if os.Getenv("ILS_CLIP_ICON_READBACK")!="1"{t.Skip("read-only audit not requested")}
 root,e:=filepath.Abs("../..");if e!=nil{t.Fatal("workspace unavailable")}
 a:=&App{data:filepath.Join(root,".localservice")}
 cfg,e:=a.readAppStoreConnectConfig();if e!=nil{t.Fatal("ASC config unavailable")}
 ctx,cancel:=context.WithTimeout(context.Background(),100*time.Second);defer cancel()
 emit:=func(label string,row any){b,_:=json.Marshal(row);fmt.Printf("%s %s\n",label,b)}
 present:=func(raw json.RawMessage)bool{ return len(raw)>0&&string(raw)!="null"&&string(raw)!="{}"&&string(raw)!="\"\"" }
 var app ascSingleResponse
 if ascGET(ctx,cfg,"/v1/apps/6843369159",url.Values{"fields[apps]":{"bundleId,name,appStoreIcon"}},&app)!=nil||app.Data.ID!="6843369159"{t.Fatal("app lookup failed")}
 var aa struct{Bundle string `json:"bundleId"`;Icon json.RawMessage `json:"appStoreIcon"`}
 if json.Unmarshal(app.Data.Attributes,&aa)!=nil||aa.Bundle!="com.ioant.clip"{t.Fatal("app mismatch")}
 emit("CLIP_APP_ICON",map[string]any{"app_store_icon_present":present(aa.Icon)})
 for _,target:=range []struct{platform,build string}{{"IOS","602"},{"MAC_OS","603"},{"IOS","604"},{"IOS","605"},{"MAC_OS","606"},{"IOS","607"},{"MAC_OS","608"}}{
  var rows ascListResponse
  result:=map[string]any{"platform":target.platform,"build":target.build,"visible":false}
  if ascGET(ctx,cfg,"/v1/builds",url.Values{"filter[app]":{"6843369159"},"filter[version]":{target.build},"fields[builds]":{"version,processingState,buildAudienceType,iconAssetToken,expired"},"limit":{"2"}},&rows)!=nil{t.Fatal("build query failed")}
  if len(rows.Data)==0{emit("CLIP_BUILD_ICON",result);continue}
  if len(rows.Data)!=1{t.Fatal("ambiguous build")}
  b:=rows.Data[0];var attr struct{Version string `json:"version"`;Processing string `json:"processingState"`;Audience string `json:"buildAudienceType"`;Icon json.RawMessage `json:"iconAssetToken"`;Expired bool `json:"expired"`}
  if json.Unmarshal(b.Attributes,&attr)!=nil||attr.Version!=target.build||b.Type!="builds"{t.Fatal("build mismatch")}
  bp:="/v1/builds/"+url.PathEscape(b.ID)
  var pre ascSingleResponse;var pa struct{Version string `json:"version"`;Platform string `json:"platform"`}
  if ascGET(ctx,cfg,bp+"/preReleaseVersion",nil,&pre)!=nil||json.Unmarshal(pre.Data.Attributes,&pa)!=nil||pa.Version!="1.0.0"||pa.Platform!=target.platform{t.Fatal("prerelease mismatch")}
  result["visible"]=true;result["processing"]=attr.Processing;result["audience"]=attr.Audience;result["icon_asset_token_present"]=present(attr.Icon);result["expired"]=attr.Expired
  var icons ascListResponse
  if ascGET(ctx,cfg,bp+"/icons",url.Values{"fields[buildIcons]":{"iconAsset,iconType,masked,name"},"limit":{"200"}},&icons)==nil{
   n:=0
   for _,i:=range icons.Data{var v struct{Asset json.RawMessage `json:"iconAsset"`};if json.Unmarshal(i.Attributes,&v)==nil&&present(v.Asset){n++}}
   result["icon_records"]=len(icons.Data);result["icon_assets_present"]=n
  }else{result["icon_records_status"]="unavailable"}
  var beta ascSingleResponse;var ba ascBetaDetailAttributes
  if ascGET(ctx,cfg,bp+"/buildBetaDetail",nil,&beta)==nil&&json.Unmarshal(beta.Data.Attributes,&ba)==nil{result["internal_state"]=ba.InternalBuildState;result["external_state"]=ba.ExternalBuildState}
  emit("CLIP_BUILD_ICON",result)
 }
 fmt.Println("CLIP_ICON_READBACK_COMPLETE; no writes")
}
