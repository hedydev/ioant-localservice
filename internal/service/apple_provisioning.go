package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var provisioningUUIDRE = regexp.MustCompile("^[a-fA-F0-9]{8}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{12}$")
var provisioningResourceRE = regexp.MustCompile("^[a-zA-Z0-9_-]{1,128}$")
var provisioningBundleRE = regexp.MustCompile("^[a-zA-Z0-9-]+(\\.[a-zA-Z0-9-]+)+$")

type localProvisioningInfo struct {
	UUID string
	Team string
	Expiration time.Time
}
type localProvisioningInventory struct {
	Count int `json:"count"`
	Complete bool `json:"complete"`
	Error string `json:"error,omitempty"`
}
func provisioningDirs(home string) []string {
	return []string{
		filepath.Join(home,"Library","Developer","Xcode","UserData","Provisioning Profiles"),
		filepath.Join(home,"Library","MobileDevice","Provisioning Profiles"),
	}
}
func decodeLocalProvisioning(ctx context.Context,path string)(localProvisioningInfo,error) {
	var info localProvisioningInfo
	stat,err:=os.Lstat(path)
	if err!=nil || !stat.Mode().IsRegular() || stat.Size()>4<<20 || stat.Size()==0 {
		return info,fmt.Errorf("描述文件不可读取或大小无效")
	}
	raw,err:=exec.CommandContext(ctx,"/usr/bin/security","cms","-D","-i",path).Output()
	if err!=nil { return info,fmt.Errorf("描述文件 CMS 解码失败") }
	read:=func(key string)(string,error){
		c:=exec.CommandContext(ctx,"/usr/bin/plutil","-extract",key,"raw","-o","-","--","-")
		c.Stdin=bytes.NewReader(raw)
		out,e:=c.Output()
		return strings.TrimSpace(string(out)),e
	}
	info.UUID,err=read("UUID")
	if err!=nil || !provisioningUUIDRE.MatchString(info.UUID) { return info,fmt.Errorf("描述文件 UUID 无效") }
	info.Team,err=read("TeamIdentifier.0")
	if err!=nil || !appleTeamIDRE.MatchString(info.Team) { return info,fmt.Errorf("描述文件 Team 无效") }
	expiry,err:=read("ExpirationDate")
	if err!=nil { return info,fmt.Errorf("描述文件有效期未知") }
	info.Expiration,err=time.Parse(time.RFC3339,expiry)
	if err!=nil { return info,fmt.Errorf("描述文件有效期无法解析") }
	return info,nil
}
func scanLocalProvisioning(ctx context.Context,home,team string,now time.Time)(map[string]bool,localProvisioningInventory) {
	found:=map[string]bool{}
	report:=localProvisioningInventory{Complete:true}
	mark:=func(){report.Complete=false;report.Error="部分本地描述文件无法读取或扫描超时"}
	count:=0
	for _, dir:=range provisioningDirs(home) {
		entries,err:=os.ReadDir(dir)
		if errors.Is(err,os.ErrNotExist){continue}
		if err!=nil {mark();continue}
		for _, entry:=range entries {
			ext:=strings.ToLower(filepath.Ext(entry.Name()))
			if ext!=".mobileprovision" && ext!=".provisionprofile" {continue}
			count++
			if count>300 || ctx.Err()!=nil {mark();report.Count=len(found);return found,report}
			info,e:=decodeLocalProvisioning(ctx,filepath.Join(dir,entry.Name()))
			if e!=nil {mark();continue}
			if info.Team==team && info.Expiration.After(now){found[strings.ToUpper(info.UUID)]=true}
		}
	}
	report.Count=len(found)
	return found,report
}
func profileExtension(kind string)(string,error){
	switch kind {
	case "IOS_APP_STORE","IOS_APP_ADHOC","IOS_APP_DEVELOPMENT","IOS_APP_INHOUSE":
		return ".mobileprovision",nil
	case "MAC_APP_STORE","MAC_APP_DEVELOPMENT","MAC_APP_DIRECT","MAC_CATALYST_APP_DEVELOPMENT","MAC_CATALYST_APP_STORE","MAC_CATALYST_APP_DIRECT":
		return ".provisionprofile",nil
	default:return "",fmt.Errorf("不支持的 Profile 类型")
	}
}
// Never overwrite a different file, even if it has the same UUID. Hard-link
// publication is exclusive, atomic, and leaves existing files untouched.
func writeProvisioningExclusive(dir,uuid,ext string,raw []byte)(string,error){
	if !provisioningUUIDRE.MatchString(uuid) || (ext!=".mobileprovision" && ext!=".provisionprofile") || len(raw)==0 || len(raw)>4<<20 {
		return "",fmt.Errorf("描述文件无效")
	}
	if err:=os.MkdirAll(dir,0700);err!=nil{return "",err}
	path:=filepath.Join(dir,strings.ToUpper(uuid)+ext)
	check:=func()(string,error){
		info,err:=os.Lstat(path)
		if err!=nil{return "",err}
		if !info.Mode().IsRegular() || info.Size()!=int64(len(raw)){return "",fmt.Errorf("同 UUID 文件已存在且内容不同，不覆盖")}
		old,err:=os.ReadFile(path)
		if err!=nil || !bytes.Equal(old,raw){return "",fmt.Errorf("同 UUID 文件已存在且内容不同，不覆盖")}
		return "already_installed",nil
	}
	if status,err:=check();!errors.Is(err,os.ErrNotExist){return status,err}
	f,err:=os.CreateTemp(dir,".ils-provisioning-*")
	if err!=nil{return "",err}
	defer os.Remove(f.Name())
	if _,err=f.Write(raw);err==nil{err=f.Sync()}
	closeErr:=f.Close()
	if err!=nil{return "",err};if closeErr!=nil{return "",closeErr}
	if err=os.Link(f.Name(),path);errors.Is(err,os.ErrExist){return check()}
	if err!=nil{return "",err}
	return "installed",nil
}
func provisioningConfig(a *App,team string)(AppStoreConnectConfig,error){
	cfg,err:=a.readAppStoreConnectConfig()
	if err!=nil{return cfg,fmt.Errorf("请先配置 App Store Connect API Key")}
	if appStoreConnectKeyType(cfg)!="team"{return cfg,fmt.Errorf("Provisioning 需要 Team API Key")}
	if err=a.validateAppStoreConnectTeamSelection(cfg,team);err!=nil{return cfg,err}
	return cfg,nil
}
type provisioningInstallResult struct {
	ProfileID string `json:"profile_id"`
	UUID string `json:"uuid,omitempty"`
	Name string `json:"name,omitempty"`
	InstallStatus string `json:"install_status"`
	ProfileAction string `json:"profile_action,omitempty"`
	InstallError string `json:"install_error,omitempty"`
}
func fetchAndInstallProvisioning(ctx context.Context,cfg AppStoreConnectConfig,team,id string)(provisioningInstallResult,error){
	result:=provisioningInstallResult{ProfileID:id,InstallStatus:"failed"}
	if !provisioningResourceRE.MatchString(id){return result,fmt.Errorf("Profile ID 无效")}
	var response struct{Data signingAssetResource `json:"data"`}
	q:=url.Values{"fields[profiles]":{"name,profileType,profileState,profileContent,uuid,expirationDate"}}
	if err:=ascGET(ctx,cfg,"/v1/profiles/"+id,q,&response);err!=nil{return result,err}
	asset,err:=signingAssetDecode(response.Data,"profiles",team,nil,false,time.Now())
	if err!=nil || asset.ID!=id || asset.State!="ACTIVE" || !provisioningUUIDRE.MatchString(asset.UUID) || !oneOf(asset.Validity,"valid","expiring"){return result,fmt.Errorf("Apple Profile 无效、已过期或非 ACTIVE")}
	result.Name=asset.Name;result.UUID=asset.UUID
	var attr struct{Content string `json:"profileContent"`}
	if json.Unmarshal(response.Data.Attributes,&attr)!=nil{return result,fmt.Errorf("Apple Profile 响应无效")}
	raw,err:=base64.StdEncoding.DecodeString(attr.Content)
	if err!=nil || len(raw)==0 || len(raw)>4<<20{return result,fmt.Errorf("Apple Profile 内容无效")}
	ext,err:=profileExtension(asset.Type);if err!=nil{return result,err}
	temp,err:=os.CreateTemp("","ils-profile-*.cms");if err!=nil{return result,err}
	defer os.Remove(temp.Name())
	_,err=temp.Write(raw);closeErr:=temp.Close()
	if err!=nil{return result,err};if closeErr!=nil{return result,closeErr}
	info,err:=decodeLocalProvisioning(ctx,temp.Name())
	if err!=nil || !strings.EqualFold(info.UUID,asset.UUID) || info.Team!=team || !info.Expiration.After(time.Now()){
		return result,fmt.Errorf("下载文件的 UUID、Team 或有效期校验失败")
	}
	home,err:=os.UserHomeDir();if err!=nil{return result,err}
	// Current Xcode (16+) build-time profile directory, not runtime system profiles.
	result.InstallStatus,err=writeProvisioningExclusive(provisioningDirs(home)[0],info.UUID,ext,raw)
	return result,err
}
func (a *App) appleProvisioningInstall(w http.ResponseWriter,r *http.Request){
	if !a.authorized(w,r){return}
	var input struct{TeamID string `json:"team_id"`}
	dec:=json.NewDecoder(http.MaxBytesReader(w,r.Body,4096));dec.DisallowUnknownFields()
	if dec.Decode(&input)!=nil{fail(w,400,"请求无效");return}
	team,err:=normalizeAppleTeamID(input.TeamID);if err!=nil{fail(w,400,err.Error());return}
	a.provisioningMu.Lock();defer a.provisioningMu.Unlock()
	cfg,err:=provisioningConfig(a,team);if err!=nil{fail(w,409,err.Error());return}
	ctx,cancel:=context.WithTimeout(r.Context(),45*time.Second);defer cancel()
	result,err:=fetchAndInstallProvisioning(ctx,cfg,team,r.PathValue("profile"))
	if err!=nil{fail(w,502,err.Error());return}
	result.ProfileAction="reused"
	respond(w,200,result)
}
type provisioningPrepareInput struct {
	TeamID string `json:"team_id"`
	BundleResourceID string `json:"bundle_resource_id"`
	CertificateID string `json:"certificate_id"`
	ProfileType string `json:"profile_type"`
	ConfirmCreate bool `json:"confirm_create"`
}
func storeProfileCertificateCompatible(kind,certType string)bool{
	return (kind=="IOS_APP_STORE" && oneOf(certType,"DISTRIBUTION","IOS_DISTRIBUTION")) ||
		(kind=="MAC_APP_STORE" && oneOf(certType,"DISTRIBUTION","MAC_APP_DISTRIBUTION"))
}
func storeProfileBundleCompatible(kind,platform string)bool{
	return (kind=="IOS_APP_STORE" && oneOf(platform,"IOS","UNIVERSAL")) ||
		(kind=="MAC_APP_STORE" && oneOf(platform,"MAC_OS","UNIVERSAL"))
}
func chooseStoreProfile(inv signingInventory,input provisioningPrepareInput)(signingAsset,*signingAsset,error){
	if !inv.Identifiers.Complete || !inv.Certificates.Complete || !inv.Profiles.Complete || inv.LocalError!="" {return signingAsset{},nil,fmt.Errorf("签名资产读取不完整，禁止创建")}
	var bundle,cert signingAsset
	for _, b:=range inv.Identifiers.Assets{if b.ID==input.BundleResourceID{bundle=b;break}}
	for _, c:=range inv.Certificates.Assets{if c.ID==input.CertificateID{cert=c;break}}
	if bundle.ID=="" || !provisioningBundleRE.MatchString(bundle.Identifier) || !storeProfileBundleCompatible(input.ProfileType,bundle.Platform){return bundle,nil,fmt.Errorf("请选择匹配平台的显式 Bundle ID")}
	if cert.ID=="" || cert.LocalMatch!="matched" || !oneOf(cert.Validity,"valid","expiring") || !storeProfileCertificateCompatible(input.ProfileType,cert.Type){return bundle,nil,fmt.Errorf("请选择匹配本机私钥和平台的有效发行证书")}
	var best *signingAsset
	for _, p:=range inv.Profiles.Assets{
		if p.Type!=input.ProfileType || p.State!="ACTIVE" || !oneOf(p.Validity,"valid","expiring"){continue}
		if p.BundleResourceID=="" {return bundle,nil,fmt.Errorf("Profile Bundle ID 关系未知，禁止重复创建")}
		if p.BundleResourceID!=bundle.ID{continue}
		if len(p.CertificateIDs)==0{return bundle,nil,fmt.Errorf("现有 Profile 证书关系未知，禁止重复创建")}
		if len(p.CertificateIDs)!=1 || p.CertificateIDs[0]!=cert.ID{continue}
		if best==nil || p.Expiration>best.Expiration{copy:=p;best=&copy}
	}
	return bundle,best,nil
}
func provisioningCreateBody(input provisioningPrepareInput,bundle signingAsset)map[string]any{
	hash:=sha256.Sum256([]byte(input.TeamID+"|"+bundle.Identifier+"|"+input.ProfileType+"|"+input.CertificateID))
	name:="ILS "+input.ProfileType+" "+bundle.Identifier
	if len(name)>65{name=name[:65]}
	name+=" "+hex.EncodeToString(hash[:6])
	return map[string]any{"data":map[string]any{
		"type":"profiles","attributes":map[string]any{"name":name,"profileType":input.ProfileType},
		"relationships":map[string]any{
			"bundleId":map[string]any{"data":map[string]string{"type":"bundleIds","id":bundle.ID}},
			"certificates":map[string]any{"data":[]map[string]string{{"type":"certificates","id":input.CertificateID}}},
		},
	}}
}
func (a *App) appleProvisioningPrepare(w http.ResponseWriter,r *http.Request){
	if !a.authorized(w,r){return}
	var input provisioningPrepareInput
	dec:=json.NewDecoder(http.MaxBytesReader(w,r.Body,4096));dec.DisallowUnknownFields()
	if dec.Decode(&input)!=nil || !input.ConfirmCreate || !provisioningResourceRE.MatchString(input.BundleResourceID) || !provisioningResourceRE.MatchString(input.CertificateID) || !oneOf(input.ProfileType,"IOS_APP_STORE","MAC_APP_STORE"){
		fail(w,400,"需要明确确认、Bundle ID、证书及 App Store Profile 类型");return
	}
	team,err:=normalizeAppleTeamID(input.TeamID);if err!=nil{fail(w,400,err.Error());return};input.TeamID=team
	a.provisioningMu.Lock();defer a.provisioningMu.Unlock()
	cfg,err:=provisioningConfig(a,team);if err!=nil{fail(w,409,err.Error());return}
	ctx,cancel:=context.WithTimeout(r.Context(),115*time.Second);defer cancel()
	localCtx,localCancel:=context.WithTimeout(ctx,8*time.Second);ids,err:=loadCodeSigningIdentities(localCtx);localCancel()
	if err!=nil{fail(w,409,err.Error());return}
	inv:=collectSigningInventory(ctx,cfg,team,ids,true,ascGET,time.Now().UTC())
	bundle,existing,err:=chooseStoreProfile(inv,input)
	if err!=nil{fail(w,409,err.Error());return}
	// Revalidate current key and binding before the single mutating request.
	current,err:=provisioningConfig(a,team)
	if err!=nil || current!=cfg{fail(w,409,"Apple API 配置已变化，请重新查询");return}
	id,action:="","reused"
	if existing!=nil{id=existing.ID}else{
		var created ascSingleResponse
		if err=ascPOST(ctx,cfg,"/v1/profiles",provisioningCreateBody(input,bundle),&created);err!=nil{
			fail(w,502,"创建未确认；请先重新查询 Apple Profile，不要盲目重复提交："+err.Error());return
		}
		id=created.Data.ID;action="created"
		if created.Data.Type!="profiles" || !provisioningResourceRE.MatchString(id){fail(w,502,"Apple 创建回执不完整；请重新查询，勿重复提交");return}
	}
	result,err:=fetchAndInstallProvisioning(ctx,cfg,team,id)
	result.ProfileAction=action
	if err!=nil{
		result.InstallStatus="failed";result.InstallError=err.Error()
		// Preserve successful cloud creation evidence even when local installation fails.
	}
	respond(w,200,result)
}
