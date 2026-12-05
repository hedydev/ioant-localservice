//go:build clip_age_categories

package service

import(
 "bytes"
 "context"
 "encoding/json"
 "fmt"
 "io"
 "net/http"
 "net/url"
 "os"
 "path/filepath"
 "testing"
 "time"
)

func TestClipAgeCategories(t *testing.T){
 if os.Getenv("ILS_CLIP_AGE_CATEGORIES")!="1"{t.Skip("explicit draft task only")}
 root,e:=filepath.Abs("../..");if e!=nil{t.Fatal("resolve ILS root")}
 a:=&App{data:filepath.Join(root,".localservice")}
 cfg,e:=a.readAppStoreConnectConfig();if e!=nil{t.Fatal("ASC config unavailable")}
 ctx,cancel:=context.WithTimeout(context.Background(),110*time.Second);defer cancel()
 type list struct{Data []ascResource `json:"data"`;Links struct{Next string `json:"next"`} `json:"links"`}
 rows:=func(p string,q url.Values)[]ascResource{var x list;if ascGET(ctx,cfg,p,q,&x)!=nil||x.Links.Next!=""{t.Fatal("inventory incomplete")};return x.Data}
 one:=func(p,kind string)ascResource{var x ascSingleResponse;if ascGET(ctx,cfg,p,nil,&x)!=nil||x.Data.Type!=kind||x.Data.ID==""{t.Fatal("resource GET failed")};return x.Data}
 attrs:=func(r ascResource)map[string]any{var x map[string]any;if json.Unmarshal(r.Attributes,&x)!=nil{t.Fatal("invalid attributes")};return x}
 apps:=rows("/v1/apps",url.Values{"filter[bundleId]":{"com.ioant.clip"},"limit":{"2"}})
 if len(apps)!=1||apps[0].Type!="apps"||apps[0].ID==""{t.Fatal("ambiguous app")}
 ap:="/v1/apps/"+url.PathEscape(apps[0].ID)
 app:=one(ap,"apps");v:=attrs(app)
 if app.ID!=apps[0].ID||v["bundleId"]!="com.ioant.clip"||v["name"]!="ioant-Clip"||v["sku"]!="ioant-clip"{t.Fatal("exact identity mismatch")}
 versions:=rows(ap+"/appStoreVersions",url.Values{"limit":{"50"}})
 if len(versions)!=2{t.Fatal("unexpected version count")}
 seen:=map[string]bool{}
 for _,r:=range versions{v:=attrs(r);p,_:=v["platform"].(string);if (p!="IOS"&&p!="MAC_OS")||seen[p]||v["versionString"]!="1.0.0"||v["appStoreState"]!="PREPARE_FOR_SUBMISSION"{t.Fatal("version not initial editable draft")};seen[p]=true}
 infos:=rows(ap+"/appInfos",url.Values{"limit":{"50"}})
 if len(infos)!=1||infos[0].Type!="appInfos"||infos[0].ID==""||attrs(infos[0])["appStoreState"]!="PREPARE_FOR_SUBMISSION"{t.Fatal("app info not editable")}
 ip:="/v1/appInfos/"+url.PathEscape(infos[0].ID)
 age:=one(ip+"/ageRatingDeclaration","ageRatingDeclarations")
 agePath:="/v1/ageRatingDeclarations/"+url.PathEscape(age.ID)
 // Apple's definitions: offline archive + externally opened links, bounded capture worker,
 // no freely navigable in-app browser, no public user feed. No override or Kids category.
 want:=map[string]any{}
 for _,k:=range []string{"advertising","ageAssurance","datingAndRelationships","gambling","healthOrWellnessTopics","lootBox","messagingAndChat","parentalControls","sharedLocation","socialMedia","socialMediaAgeRestricted","unrestrictedWebAccess","userGeneratedContent"}{want[k]=false}
 for _,k:=range []string{"alcoholTobaccoOrDrugUseOrReferences","contests","gamblingSimulated","gunsOrOtherWeapons","horrorOrFearThemes","matureOrSuggestiveThemes","medicalOrTreatmentInformation","profanityOrCrudeHumor","sexualContentGraphicAndNudity","sexualContentOrNudity","violenceCartoonOrFantasy","violenceRealistic","violenceRealisticProlongedGraphicOrSadistic"}{want[k]="NONE"}
 av:=attrs(age);missing:=map[string]any{}
 for k,w:=range want{cur,ok:=av[k];if !ok{t.Fatalf("unknown age field %s",k)};if cur==nil{missing[k]=w}else if cur!=w{t.Fatalf("existing answer conflicts %s; do not overwrite",k)}}
 if av["kidsAgeBand"]!=nil||av["ageRatingOverrideV2"]!="NONE"||av["ageRatingOverride"]!="NONE"{t.Fatal("existing age override or kids category; no overwrite")}
 type linkage struct{Data *struct{Type string `json:"type"`;ID string `json:"id"`} `json:"data"`}
 getCat:=func(k string)string{var l linkage;if ascGET(ctx,cfg,ip+"/relationships/"+k,nil,&l)!=nil{t.Fatal("category linkage GET failed")};if l.Data==nil{return ""};if l.Data.Type!="appCategories"||l.Data.ID==""{t.Fatal("invalid category linkage")};return l.Data.ID}
 rel:=map[string]any{}
 for _,pair:=range [][2]string{{"primaryCategory","PRODUCTIVITY"},{"secondaryCategory","UTILITIES"}}{
  cat:=one("/v1/appCategories/"+pair[1],"appCategories");if cat.ID!=pair[1]{t.Fatal("category ID mismatch")}
  current:=getCat(pair[0]);fmt.Printf("CLIP_CATEGORY %s current=%q target=%s\n",pair[0],current,pair[1])
  if current==""{rel[pair[0]]=map[string]any{"data":map[string]string{"type":"appCategories","id":cat.ID}}}else if current!=cat.ID{t.Fatal("existing category differs; no overwrite")}
 }
 fmt.Printf("CLIP_AGE_PLAN unanswered=%d total=%d category_changes=%d\n",len(missing),len(want),len(rel))
 if os.Getenv("ILS_CLIP_AGE_APPLY")!="1"{fmt.Println("READ_ONLY no writes");return}
 patch:=func(path,kind,id string,data map[string]any){
  data["type"]=kind;data["id"]=id
  raw,e:=json.Marshal(map[string]any{"data":data});if e!=nil{t.Fatal("encode failed")}
  jwt,e:=ascJWT(cfg,time.Now().UTC());if e!=nil{t.Fatal("sign failed")}
  req,e:=http.NewRequestWithContext(ctx,"PATCH",appStoreConnectOrigin+path,bytes.NewReader(raw));if e!=nil{t.Fatal("request failed")}
  req.Header.Set("Authorization","Bearer "+jwt);req.Header.Set("Content-Type","application/json");req.Header.Set("Accept","application/json")
  c:=&http.Client{Timeout:20*time.Second,CheckRedirect:func(*http.Request,[]*http.Request)error{return fmt.Errorf("redirect refused")}}
  r,e:=c.Do(req);if e!=nil{t.Fatal("write result unknown; reconcile before repeat")};defer r.Body.Close()
  if r.StatusCode<200||r.StatusCode>=300{var ae ascErrorResponse;_ = json.NewDecoder(io.LimitReader(r.Body,65536)).Decode(&ae);code:="";if len(ae.Errors)>0{code=ae.Errors[0].Code};t.Fatalf("PATCH rejected status=%d code=%s; reconcile",r.StatusCode,code)}
  var result ascSingleResponse;if json.NewDecoder(io.LimitReader(r.Body,4<<20)).Decode(&result)!=nil||result.Data.ID!=id||result.Data.Type!=kind{t.Fatal("PATCH response unverified; reconcile")}
 }
 if len(rel)>0{patch(ip,"appInfos",infos[0].ID,map[string]any{"relationships":rel})}
 for _,pair:=range [][2]string{{"primaryCategory","PRODUCTIVITY"},{"secondaryCategory","UTILITIES"}}{if getCat(pair[0])!=pair[1]{t.Fatal("category readback mismatch")}}
 fmt.Println("CLIP_CATEGORIES_VERIFIED PRODUCTIVITY UTILITIES")
 if len(missing)>0{patch(agePath,"ageRatingDeclarations",age.ID,map[string]any{"attributes":missing})}
 saved:=one(ip+"/ageRatingDeclaration","ageRatingDeclarations");if saved.ID!=age.ID{t.Fatal("age declaration identity changed")}
 av=attrs(saved);for k,w:=range want{if av[k]!=w{t.Fatalf("age readback mismatch %s",k)}}
 fmt.Printf("CLIP_AGE_VERIFIED %d answers\n",len(want))
 info:=attrs(one(ip,"appInfos"))
 for _,k:=range []string{"appStoreAgeRating","australiaAgeRating","brazilAgeRating","brazilAgeRatingV2","franceAgeRating","koreaAgeRating"}{fmt.Printf("CLIP_COMPUTED_RATING %s %v\n",k,info[k])}
 fmt.Println("NO_SUBMISSION_OR_PRICE_OR_PRIVACY_LABEL_WRITES")
}
