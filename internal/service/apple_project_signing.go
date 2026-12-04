package service

import (
 "bytes"
 "context"
 "encoding/base64"
 "encoding/json"
 "fmt"
 "io"
 "net/http"
 "net/url"
 "os"
 "os/exec"
 "path/filepath"
 "regexp"
 "sort"
 "strings"
 "time"
)

var signingCapabilityRE=regexp.MustCompile("^[A-Z][A-Z0-9_]{0,99}$")
var signingEntitlementRE=regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9._-]{0,199}$")

type signingTargetRequirement struct {
 Target string `json:"target"`
 BundleID string `json:"bundle_id"`
 Capabilities []string `json:"capabilities"`
 Entitlements map[string]any `json:"entitlements"`
}
type signingProjectRequirement struct {
 ProfileID string `json:"profile_id"`
 ProfileType string `json:"profile_type"`
 Targets []signingTargetRequirement `json:"targets"`
}
func literalEntitlement(v any)bool{
 switch value:=v.(type){
 case bool:return true
 case string:return len(value)>0&&len(value)<=512&&!strings.ContainsAny(value,"$*")
 case []any:
  if len(value)==0||len(value)>50{return false}
  for _,item:=range value{s,ok:=item.(string);if !ok||!literalEntitlement(s){return false}}
  return true
 default:return false
 }
}
func signingProfileTypeForLane(lane string)string{
 switch lane{
 case "ios-appstore","ios-testflight":return "IOS_APP_STORE"
 case "macos-appstore":return "MAC_APP_STORE"
 default:return ""
 }
}
func projectSigningRequirements(raw []byte,project string)([]signingProjectRequirement,error){
 var m struct{
  SchemaVersion int `json:"schema_version"`
  ID string `json:"id"`
  Profiles []struct{ID string `json:"id"`;Lane string `json:"lane"`} `json:"profiles"`
  Requirements json.RawMessage `json:"signing_requirements"`
 }
 if json.Unmarshal(raw,&m)!=nil||m.SchemaVersion!=1||m.ID!=project{return nil,fmt.Errorf("项目签名 manifest 无效或项目 ID 不匹配")}
 out:=[]signingProjectRequirement{}
 if len(m.Requirements)==0{return out,nil}
 dec:=json.NewDecoder(bytes.NewReader(m.Requirements));dec.DisallowUnknownFields()
 if dec.Decode(&out)!=nil||out==nil||len(out)>30{return nil,fmt.Errorf("signing_requirements 格式无效")}
 lanes:=map[string]string{};for _,p:=range m.Profiles{if _,exists:=lanes[p.ID];exists{return nil,fmt.Errorf("重复 Release Profile")};lanes[p.ID]=p.Lane}
 seen:=map[string]bool{}
 for _,r:=range out{
  expected:=signingProfileTypeForLane(lanes[r.ProfileID])
  if !slugRE.MatchString(r.ProfileID)||seen[r.ProfileID]||expected==""||r.ProfileType!=expected||len(r.Targets)==0||len(r.Targets)>10{return nil,fmt.Errorf("签名需求必须匹配已声明的 App Store/TestFlight Release Profile，并含 1–10 个 Target")}
  seen[r.ProfileID]=true
  bundles:=map[string]bool{}
  for _,t:=range r.Targets{
   if t.Target==""||len(t.Target)>120||len(t.BundleID)>255||!provisioningBundleRE.MatchString(t.BundleID)||bundles[t.BundleID]||t.Capabilities==nil||t.Entitlements==nil||len(t.Capabilities)>40||len(t.Entitlements)>60{return nil,fmt.Errorf("Target 签名声明无效或 Bundle ID 重复")}
   bundles[t.BundleID]=true
   caps:=map[string]bool{}
   for _,c:=range t.Capabilities{if !signingCapabilityRE.MatchString(c)||caps[c]{return nil,fmt.Errorf("Capability 类型无效或重复")};caps[c]=true}
   for k,v:=range t.Entitlements{if !signingEntitlementRE.MatchString(k)||!literalEntitlement(v){return nil,fmt.Errorf("Entitlement %s 需要已解析的字面量（布尔、字符串或字符串数组）",k)}}
  }
 }
 return out,nil
}
func (a *App) readProjectSigningRequirements(project string)([]signingProjectRequirement,error){
 source,err:=a.readSource(project);if err!=nil{return nil,fmt.Errorf("项目未配置本地 checkout")}
 return signingRequirementsFromCheckout(source.Path,project)
}
func signingRequirementsFromCheckout(checkout,project string)([]signingProjectRequirement,error){
 root,err:=filepath.EvalSymlinks(checkout);if err!=nil{return nil,fmt.Errorf("项目 checkout 不可访问")}
 path:=filepath.Join(root,".ils","project.json")
 resolved,err:=filepath.EvalSymlinks(path)
 if os.IsNotExist(err){return []signingProjectRequirement{},nil}
 if err!=nil{return nil,fmt.Errorf("无法解析项目 manifest")}
 rel,err:=filepath.Rel(root,resolved)
 if err!=nil||rel==".."||strings.HasPrefix(rel,".."+string(filepath.Separator)){return nil,fmt.Errorf("manifest 必须位于项目 checkout 内")}
 info,err:=os.Stat(resolved)
 if err!=nil||!info.Mode().IsRegular()||info.Size()>1<<20{return nil,fmt.Errorf("manifest 不可读取或过大")}
 f,err:=os.Open(resolved);if err!=nil{return nil,fmt.Errorf("读取 manifest 失败")};defer f.Close()
 raw,err:=io.ReadAll(io.LimitReader(f,(1<<20)+1));if err!=nil||len(raw)>1<<20{return nil,fmt.Errorf("读取 manifest 失败或过大")}
 return projectSigningRequirements(raw,project)
}
func (a *App) projectSigningManifest(w http.ResponseWriter,r *http.Request){
 if !a.authorized(w,r){return}
 requirements,err:=a.readProjectSigningRequirements(r.PathValue("project"))
 if err!=nil{fail(w,409,err.Error());return}
 respond(w,200,map[string]any{"requirements":requirements,"declared":len(requirements)>0})
}
func listSigningCapabilities(ctx context.Context,cfg AppStoreConnectConfig,id string,get signingAssetGetter)([]string,error){
 if !provisioningResourceRE.MatchString(id){return nil,fmt.Errorf("Bundle 资源 ID 无效")}
 path:="/v1/bundleIds/"+id+"/bundleIdCapabilities"
 resources,err:=signingAssetList(ctx,cfg,get,path,url.Values{"fields[bundleIdCapabilities]":{"capabilityType"}})
 if err!=nil{return nil,err}
 found:=map[string]bool{}
 for _,r:=range resources{
  var attrs struct{Type string `json:"capabilityType"`}
  if r.Type!="bundleIdCapabilities"||r.ID==""||json.Unmarshal(r.Attributes,&attrs)!=nil||!signingCapabilityRE.MatchString(attrs.Type){return nil,fmt.Errorf("Apple Capability 响应格式无效")}
  found[attrs.Type]=true
 }
 out:=[]string{};for c:=range found{out=append(out,c)};sort.Strings(out);return out,nil
}
func (a *App) appleSigningCapabilities(w http.ResponseWriter,r *http.Request){
 if !a.authorized(w,r){return}
 binding,err:=a.readAppStoreConnectTeamBinding();if err!=nil{fail(w,409,"请先绑定 Apple Team");return}
 cfg,err:=provisioningConfig(a,binding.TeamID);if err!=nil{fail(w,409,err.Error());return}
 ctx,cancel:=context.WithTimeout(r.Context(),30*time.Second);defer cancel()
 capabilities,err:=listSigningCapabilities(ctx,cfg,r.PathValue("bundle"),ascGET)
 if err!=nil{fail(w,502,err.Error());return}
 respond(w,200,map[string]any{"team_id":binding.TeamID,"capabilities":capabilities})
}
// Conservative literal coverage: a permitted array must explicitly contain
// every required value. Wildcard grants are deliberately not inferred.
func entitlementCovers(actual,required any)bool{
 switch req:=required.(type){
 case bool:v,ok:=actual.(bool);return ok&&v==req
 case string:
  if v,ok:=actual.(string);ok{return v==req}
  // Some profiles encode permitted scalar values as an array (e.g. iCloud environment).
  if arr,ok:=actual.([]any);ok{for _,v:=range arr{if s,ok:=v.(string);ok&&s==req{return true}}}
  return false
 case []any:
  arr,ok:=actual.([]any);if !ok{return false}
  for _,v:=range req{wanted,ok:=v.(string);if !ok{return false};found:=false;for _,a:=range arr{if s,ok:=a.(string);ok&&s==wanted{found=true;break}};if !found{return false}}
  return true
 default:return false
 }
}
func missingEntitlements(actual,required map[string]any)[]string{
 missing:=[]string{}
 for k,v:=range required{
  // Apple TN2415 documents the scalar "*" for iCloud services in a
  // provisioning profile. Recognize that form only for concrete CloudKit.
  // This is profile authorization, not a signed application's entitlement.
  if k=="com.apple.developer.icloud-services" && actual[k]=="*"{
   if requested,ok:=v.([]any);ok&&len(requested)==1&&requested[0]=="CloudKit"{continue}
  }
  if !entitlementCovers(actual[k],v){missing=append(missing,k)}
 };sort.Strings(missing);return missing
}
func profileEntitlementsFromApple(ctx context.Context,cfg AppStoreConnectConfig,team string,p signingAsset)(map[string]any,error){
 if !provisioningResourceRE.MatchString(p.ID)||!provisioningUUIDRE.MatchString(p.UUID){return nil,fmt.Errorf("Profile 资源标识无效")}
 var response struct{Data signingAssetResource `json:"data"`}
 q:=url.Values{"fields[profiles]":{"name,profileType,profileState,profileContent,uuid,expirationDate"}}
 if err:=ascGET(ctx,cfg,"/v1/profiles/"+p.ID,q,&response);err!=nil{return nil,err}
 asset,err:=signingAssetDecode(response.Data,"profiles",team,nil,false,time.Now())
 if err!=nil||asset.ID!=p.ID||asset.Type!=p.Type||asset.State!="ACTIVE"||!strings.EqualFold(asset.UUID,p.UUID)||!oneOf(asset.Validity,"valid","expiring"){return nil,fmt.Errorf("Profile 已变化或无效")}
 var attr struct{Content string `json:"profileContent"`}
 if json.Unmarshal(response.Data.Attributes,&attr)!=nil{return nil,fmt.Errorf("Profile 内容无效")}
 raw,err:=base64.StdEncoding.DecodeString(attr.Content)
 if err!=nil||len(raw)==0||len(raw)>4<<20{return nil,fmt.Errorf("Profile 内容无效")}
 f,err:=os.CreateTemp("","ils-entitlements-*.cms");if err!=nil{return nil,err};defer os.Remove(f.Name())
 _,err=f.Write(raw);closeErr:=f.Close();if err!=nil{return nil,err};if closeErr!=nil{return nil,closeErr}
 info,err:=decodeLocalProvisioning(ctx,f.Name())
 if err!=nil||!strings.EqualFold(info.UUID,p.UUID)||info.Team!=team||!info.Expiration.After(time.Now()){return nil,fmt.Errorf("Profile CMS Team、UUID 或有效期不匹配")}
 plist,err:=exec.CommandContext(ctx,"/usr/bin/security","cms","-D","-i",f.Name()).Output()
 if err!=nil{return nil,fmt.Errorf("Profile CMS 解码失败")}
 cmd:=exec.CommandContext(ctx,"/usr/bin/plutil","-extract","Entitlements","json","-o","-","--","-");cmd.Stdin=bytes.NewReader(plist)
 data,err:=cmd.Output();if err!=nil{return nil,fmt.Errorf("无法读取 Profile Entitlements")}
 var values map[string]any
 if json.Unmarshal(data,&values)!=nil||values==nil{return nil,fmt.Errorf("Profile Entitlements 无效")}
 return values,nil
}
type signingTargetCheck struct{
 Target string `json:"target"`
 BundleID string `json:"bundle_id"`
 Status string `json:"status"`
 Reason string `json:"reason,omitempty"`
 MissingCapabilities []string `json:"missing_capabilities"`
 MissingEntitlements []string `json:"missing_entitlements"`
 ProfileID string `json:"profile_id,omitempty"`
 ProfileUUID string `json:"profile_uuid,omitempty"`
 LocalInstall string `json:"local_install,omitempty"`
 Message string `json:"message,omitempty"`
}
func checkSigningTarget(ctx context.Context,cfg AppStoreConnectConfig,team,kind string,t signingTargetRequirement,inv signingInventory,installed map[string]bool,scanComplete bool,getCaps func(context.Context,AppStoreConnectConfig,string,signingAssetGetter)([]string,error),getEnt func(context.Context,AppStoreConnectConfig,string,signingAsset)(map[string]any,error)) signingTargetCheck {
 out:=signingTargetCheck{Target:t.Target,BundleID:t.BundleID,Status:"unverified",MissingCapabilities:[]string{},MissingEntitlements:[]string{}}
 if !inv.Identifiers.Complete||!inv.Profiles.Complete||!inv.Certificates.Complete{out.Message="Apple 资产读取不完整";return out}
 var bundle signingAsset
 count:=0
 for _,b:=range inv.Identifiers.Assets{if b.Identifier==t.BundleID&&storeProfileBundleCompatible(kind,b.Platform){bundle=b;count++}}
 if count!=1{out.Status="needs_attention";out.Message="未找到唯一匹配平台的 Bundle ID";return out}
 caps,err:=getCaps(ctx,cfg,bundle.ID,ascGET);if err!=nil{out.Message="Capabilities 查询失败："+err.Error();return out}
 for _,required:=range t.Capabilities{if !oneOf(required,caps...){out.MissingCapabilities=append(out.MissingCapabilities,required)}}
 if len(out.MissingCapabilities)>0{out.Status="needs_attention";out.Message="Apple Bundle ID 缺少声明的 Capability";return out}
 certs:=map[string]bool{}
 for _,c:=range inv.Certificates.Assets{if c.LocalMatch=="matched"&&oneOf(c.Validity,"valid","expiring")&&storeProfileCertificateCompatible(kind,c.Type){certs[c.ID]=true}}
 candidates:=[]signingAsset{}
 for _,p:=range inv.Profiles.Assets{
  if p.Type!=kind||p.BundleResourceID!=bundle.ID||p.State!="ACTIVE"||!oneOf(p.Validity,"valid","expiring"){continue}
  if len(p.CertificateIDs)==1&&certs[p.CertificateIDs[0]]{candidates=append(candidates,p)}
 }
 if len(candidates)==0{out.Reason="no_matching_profile";out.Status="needs_attention";out.Message="未找到云端有效 Profile 与本机发行签名身份组合；Xcode 本地自动管理的 Profile 未作此项推断";return out}
 sort.Slice(candidates,func(i,j int)bool{li,lj:=installed[strings.ToUpper(candidates[i].UUID)],installed[strings.ToUpper(candidates[j].UUID)];if li!=lj{return li};if candidates[i].Expiration!=candidates[j].Expiration{return candidates[i].Expiration>candidates[j].Expiration};return candidates[i].ID<candidates[j].ID})
 for i,p:=range candidates{
  if i>=4{out.Message="候选 Profile 超过本轮检查上限";return out}
  actual,e:=getEnt(ctx,cfg,team,p);if e!=nil{out.Message="Profile Entitlements 无法核验："+e.Error();return out}
  // Do not infer legacy App ID prefixes or wildcard application identifiers.
  identityKey:="application-identifier";if kind=="MAC_APP_STORE"{identityKey="com.apple.application-identifier"}
  if actual[identityKey]!=team+"."+t.BundleID{out.Message="Profile application identifier 无法精确匹配 Team 与 Bundle ID";return out}
  missing:=missingEntitlements(actual,t.Entitlements)
  if len(missing)>0{out.MissingEntitlements=missing;continue}
  out.MissingEntitlements=[]string{};out.ProfileID=p.ID;out.ProfileUUID=p.UUID
  if installed[strings.ToUpper(p.UUID)]{out.LocalInstall="installed";out.Status="declared_checks_passed";out.Message="声明的 Capability、云端 Profile 权限及本机 UUID 均匹配"}else if scanComplete{out.LocalInstall="not_installed";out.Status="needs_attention";out.Message="云端权限匹配，尚未安装该 Profile"}else{out.LocalInstall="unknown";out.Message="云端权限匹配，本地扫描不完整"}
  return out
 }
 out.Status="needs_attention";out.Message="候选 Profile 未覆盖全部声明的 Entitlements";return out
}
type projectSigningReport struct{
 ProfileID string `json:"profile_id"`
 TeamID string `json:"team_id"`
 Targets []signingTargetCheck `json:"targets"`
 Scope string `json:"scope"`
}
func requirementForProfile(requirements []signingProjectRequirement,profile ReleaseProfile)(*signingProjectRequirement,error){
 for i:=range requirements{
  if requirements[i].ProfileID!=profile.ID{continue}
  if signingProfileTypeForLane(profile.Lane)!=requirements[i].ProfileType{return nil,fmt.Errorf("Release Profile 与项目签名声明的类型不一致")}
  return &requirements[i],nil
 }
 return nil,nil
}
func (a *App) evaluateProjectSigning(ctx context.Context,profile ReleaseProfile,req signingProjectRequirement,selected *codeSigningIdentity)(projectSigningReport,error){
 report:=projectSigningReport{ProfileID:profile.ID,Scope:"declared_requirements_only",Targets:[]signingTargetCheck{}}
 team,err:=normalizeAppleTeamID(profile.AppleTeamID);if err!=nil{return report,fmt.Errorf("请先配置 Release Profile 的 Apple Team")}
 report.TeamID=team
 cfg,err:=provisioningConfig(a,team);if err!=nil{return report,err}
 ctx,cancel:=context.WithTimeout(ctx,100*time.Second);defer cancel()
 localCtx,localCancel:=context.WithTimeout(ctx,8*time.Second);ids,err:=loadCodeSigningIdentities(localCtx);localCancel()
 if err!=nil{return report,err}
 // For candidate builds use precisely the identity supplied to the script.
 if selected!=nil{
  matched:=[]codeSigningIdentity{}
  for _,id:=range ids{if id.TeamID==team&&strings.EqualFold(id.Hash,selected.Hash){matched=append(matched,id)}}
  if len(matched)==0{return report,fmt.Errorf("选定的发行签名身份已不可用")}
  ids=matched
 }
 inv:=collectSigningInventory(ctx,cfg,team,ids,true,ascGET,time.Now().UTC())
 installed:=map[string]bool{};scanComplete:=false
 if home,e:=os.UserHomeDir();e==nil{scanCtx,scanCancel:=context.WithTimeout(ctx,18*time.Second);var local localProvisioningInventory;installed,local=scanLocalProvisioning(scanCtx,home,team,time.Now());scanCancel();scanComplete=local.Complete}
 for _,target:=range req.Targets{report.Targets=append(report.Targets,checkSigningTarget(ctx,cfg,team,req.ProfileType,target,inv,installed,scanComplete,listSigningCapabilities,profileEntitlementsFromApple))}
 return report,nil
}
func (a *App) projectSigningPreflight(w http.ResponseWriter,r *http.Request){
 if !a.authorized(w,r){return}
 project,profileID:=r.PathValue("project"),r.PathValue("profile")
 requirements,err:=a.readProjectSigningRequirements(project);if err!=nil{fail(w,409,err.Error());return}
 profile,err:=a.readReleaseProfile(project,profileID)
 if err!=nil||profile.ID!=profileID{fail(w,409,"请先同步并配置匹配的 ILS Release Profile");return}
 req,err:=requirementForProfile(requirements,profile)
 if err!=nil{fail(w,409,err.Error());return}
 if req==nil{fail(w,409,"该 Release Profile 未声明签名需求；不能推断已具备权限");return}
 report,err:=a.evaluateProjectSigning(r.Context(),profile,*req,nil)
 if err!=nil{fail(w,409,err.Error());return}
 respond(w,200,report)
}
