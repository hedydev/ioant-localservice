//go:build clip_review_materials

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

// Inventory only. No raw contacts, passwords, review notes, or credentials in logs.
func TestClipReviewMaterials(t *testing.T) {
 if os.Getenv("ILS_CLIP_REVIEW_MATERIALS")!="1"{t.Skip("explicit audit only")}
 root,e:=filepath.Abs("../..");if e!=nil{t.Fatal("workspace unavailable")}
 a:=&App{data:filepath.Join(root,".localservice")}
 cfg,e:=a.readAppStoreConnectConfig();if e!=nil{t.Fatal("ASC configuration unavailable")}
 ctx,cancel:=context.WithTimeout(context.Background(),130*time.Second);defer cancel()
 emit:=func(label string,v any){b,_:=json.Marshal(v);fmt.Printf("%s %s\n",label,b)}
 type list struct{Data []ascResource `json:"data"`;Links struct{Next string `json:"next"`} `json:"links"`}
 rows:=func(path string,q url.Values)(list,bool){var out list;e:=ascGET(ctx,cfg,path,q,&out);return out,e==nil&&out.Links.Next==""}
 attrs:=func(r ascResource)map[string]json.RawMessage{var m map[string]json.RawMessage;if json.Unmarshal(r.Attributes,&m)!=nil{t.Fatal("attribute decode failed")};return m}
 str:=func(m map[string]json.RawMessage,k string)string{var s string;_ = json.Unmarshal(m[k],&s);return s}
 present:=func(m map[string]json.RawMessage,k string)bool{return strings.TrimSpace(str(m,k))!=""}
 ap:="/v1/apps/6843369159"
 var app ascSingleResponse
 if ascGET(ctx,cfg,ap,url.Values{"fields[apps]":{"bundleId,name,sku,contentRightsDeclaration"}},&app)!=nil||app.Data.ID!="6843369159"||str(attrs(app.Data),"bundleId")!="com.ioant.clip"{t.Fatal("exact app not confirmed")}
 emit("CLIP_CONTENT_RIGHTS",str(attrs(app.Data),"contentRightsDeclaration"))
 versions,ok:=rows(ap+"/appStoreVersions",url.Values{"limit":{"50"}})
 if !ok||len(versions.Data)!=2{t.Fatal("expected both initial versions")}
 for _,v:=range versions.Data{
  m:=attrs(v);platform:=str(m,"platform")
  if v.Type!="appStoreVersions"||v.ID==""||(platform!="IOS"&&platform!="MAC_OS")||str(m,"versionString")!="1.0.0"||str(m,"appStoreState")!="PREPARE_FOR_SUBMISSION"{t.Fatal("unexpected version")}
  vp:="/v1/appStoreVersions/"+url.PathEscape(v.ID)
  result:=map[string]any{"platform":platform,"state":str(m,"appStoreState"),"copyright_present":present(m,"copyright"),"release_type":str(m,"releaseType")}
  var review ascSingleResponse
  err:=ascGET(ctx,cfg,vp+"/appStoreReviewDetail",url.Values{"fields[appStoreReviewDetails]":{"contactFirstName,contactLastName,contactPhone,contactEmail,demoAccountRequired,notes"}},&review)
  if err!=nil{
   if strings.HasPrefix(err.Error(),"App Store Connect 返回 404 "){result["review_detail"]="404"}else{result["review_detail"]="unavailable"}
  }else if review.Data.ID==""{result["review_detail"]="empty"}else{
   if review.Data.Type!="appStoreReviewDetails"{t.Fatal("review detail identity mismatch")}
   r:=attrs(review.Data);result["review_detail"]="present"
   for _,key:=range []string{"contactFirstName","contactLastName","contactPhone","contactEmail","notes"}{result[key+"_present"]=present(r,key)}
   var required bool
   if json.Unmarshal(r["demoAccountRequired"],&required)==nil{result["demo_account_required"]=required}
  }
  emit("CLIP_REVIEW_VERSION",result)
  locs,ok:=rows(vp+"/appStoreVersionLocalizations",url.Values{"limit":{"50"}})
  if !ok{t.Fatal("version localization list unavailable")}
  for _,l:=range locs.Data{
   locale:=str(attrs(l),"locale");lp:="/v1/appStoreVersionLocalizations/"+url.PathEscape(l.ID)
   sets,ok:=rows(lp+"/appScreenshotSets",url.Values{"limit":{"50"}})
   sr:=map[string]any{"platform":platform,"locale":locale,"inventory_ok":ok}
   if ok{
    counts:=map[string]int{}
    for _,set:=range sets.Data{
     kind:=str(attrs(set),"screenshotDisplayType")
     imgs,success:=rows("/v1/appScreenshotSets/"+url.PathEscape(set.ID)+"/appScreenshots",url.Values{"limit":{"50"}})
     if !success{sr["inventory_ok"]=false;continue}
     counts[kind]=len(imgs.Data)
    }
    sr["screenshot_counts"]=counts
   }
   emit("CLIP_SCREENSHOTS",sr)
  }
 }
 fmt.Println("CLIP_REVIEW_MATERIALS_READ_ONLY_COMPLETE")
}
