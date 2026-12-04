package service

import (
 "context"
 "crypto/sha256"
 "encoding/hex"
 "encoding/json"
 "fmt"
 "net/http"
 "os"
 "time"
)

type projectPreparationRow struct {
 Target string `json:"target"`
 BundleID string `json:"bundle_id"`
 BundleResourceID string `json:"bundle_resource_id,omitempty"`
 CertificateID string `json:"certificate_id,omitempty"`
 ProfileID string `json:"profile_id,omitempty"`
 ProfileUUID string `json:"profile_uuid,omitempty"`
 Action string `json:"action"`
 Message string `json:"message"`
}
type projectPreparationPlan struct {
 Project string `json:"project"`
 ProfileID string `json:"profile_id"`
 ProfileType string `json:"profile_type"`
 TeamID string `json:"team_id"`
 CertificateName string `json:"certificate_name"`
 Rows []projectPreparationRow `json:"rows"`
 ReadyCount int `json:"ready_count"`
 InstallCount int `json:"install_count"`
 CreateCount int `json:"create_count"`
 BlockedCount int `json:"blocked_count"`
 Digest string `json:"digest"`
}
func projectPreparationRowForTarget(t signingTargetRequirement,kind string,inv signingInventory,check signingTargetCheck)projectPreparationRow{
 row:=projectPreparationRow{Target:t.Target,BundleID:t.BundleID,Action:"blocked",Message:check.Message}
 if check.Target!=t.Target||check.BundleID!=t.BundleID{row.Message="检查结果 Target 不匹配";return row}
 if !inv.Identifiers.Complete||!inv.Certificates.Complete||!inv.Profiles.Complete||inv.LocalError!=""{row.Message="Apple 签名资产读取不完整";return row}
 if len(check.MissingCapabilities)>0||len(check.MissingEntitlements)>0{return row}
 if check.Status=="declared_checks_passed"&&check.ProfileID!=""&&check.LocalInstall=="installed"{
  row.Action="ready";row.ProfileID=check.ProfileID;row.ProfileUUID=check.ProfileUUID;return row
 }
 if check.Status!="needs_attention"{return row}
 if check.ProfileID!=""&&check.LocalInstall=="not_installed"{
  row.Action="install";row.ProfileID=check.ProfileID;row.ProfileUUID=check.ProfileUUID;return row
 }
 if check.Reason!="no_matching_profile"{return row}
 var bundle,cert signingAsset
 nb,nc:=0,0
 for _,b:=range inv.Identifiers.Assets{if b.Identifier==t.BundleID&&storeProfileBundleCompatible(kind,b.Platform){bundle=b;nb++}}
 for _,c:=range inv.Certificates.Assets{if c.LocalMatch=="matched"&&oneOf(c.Validity,"valid","expiring")&&storeProfileCertificateCompatible(kind,c.Type){cert=c;nc++}}
 if nb!=1||nc!=1{row.Message="缺少唯一可确认的 Bundle ID 或发行证书";return row}
 input:=provisioningPrepareInput{TeamID:inv.TeamID,BundleResourceID:bundle.ID,CertificateID:cert.ID,ProfileType:kind}
 _,found,err:=chooseStoreProfile(inv,input)
 if err!=nil{row.Message=err.Error();return row}
 if found!=nil{row.Message="存在可复用 Profile，但尚未确认权限；禁止自动创建";return row}
 row.BundleResourceID=bundle.ID;row.CertificateID=cert.ID
 row.Action="create";row.Message="云端没有匹配所选证书的有效 Profile；创建后仍需核验 Entitlements，不代表 Apple 容器等权限配置已齐全"
 return row
}
type projectPreparationState struct{
 cfg AppStoreConnectConfig
 profile ReleaseProfile
 req signingProjectRequirement
 identity codeSigningIdentity
 inv signingInventory
 installed map[string]bool
 scanComplete bool
}
func (a *App) loadProjectPreparation(ctx context.Context,project,id string)(projectPreparationState,error){
 var s projectPreparationState
 requirements,err:=a.readProjectSigningRequirements(project);if err!=nil{return s,err}
 p,err:=a.readReleaseProfile(project,id);if err!=nil||p.ID!=id{return s,fmt.Errorf("请先配置 ILS Release Profile")}
 req,err:=requirementForProfile(requirements,p);if err!=nil{return s,err};if req==nil{return s,fmt.Errorf("该 Release Profile 未声明 signing_requirements")}
 team,err:=normalizeAppleTeamID(p.AppleTeamID);if err!=nil{return s,err}
 cfg,err:=provisioningConfig(a,team);if err!=nil{return s,err}
 local,cancel:=context.WithTimeout(ctx,8*time.Second);ids,err:=loadCodeSigningIdentities(local);cancel();if err!=nil{return s,err}
 identity,err:=selectStoreCandidateSigning(ids,team,p.Platform);if err!=nil{return s,err}
 p.AppleTeamID=team;s.cfg=cfg;s.profile=p;s.req=*req;s.identity=identity
 s.inv=collectSigningInventory(ctx,cfg,team,[]codeSigningIdentity{identity},true,ascGET,time.Now().UTC())
 s.installed=map[string]bool{}
 if home,e:=os.UserHomeDir();e==nil{
  scan,cancel:=context.WithTimeout(ctx,18*time.Second);var local localProvisioningInventory
  s.installed,local=scanLocalProvisioning(scan,home,team,time.Now());cancel();s.scanComplete=local.Complete
 }
 return s,nil
}
func (s projectPreparationState) check(ctx context.Context,t signingTargetRequirement)signingTargetCheck{
 return checkSigningTarget(ctx,s.cfg,s.profile.AppleTeamID,s.req.ProfileType,t,s.inv,s.installed,s.scanComplete,listSigningCapabilities,profileEntitlementsFromApple)
}
func makeProjectPreparationPlan(project string,s projectPreparationState,check func(signingTargetRequirement)signingTargetCheck)(projectPreparationPlan,error){
 p:=projectPreparationPlan{Project:project,ProfileID:s.profile.ID,ProfileType:s.req.ProfileType,TeamID:s.profile.AppleTeamID,CertificateName:s.identity.Identity,Rows:[]projectPreparationRow{}}
 for _,t:=range s.req.Targets{
  row:=projectPreparationRowForTarget(t,s.req.ProfileType,s.inv,check(t))
  switch row.Action{case "ready":p.ReadyCount++;case "install":p.InstallCount++;case "create":p.CreateCount++;default:p.BlockedCount++}
  p.Rows=append(p.Rows,row)
 }
 raw,err:=json.Marshal(struct{Plan projectPreparationPlan;Requirement signingProjectRequirement;Key,Issuer,Identity string}{p,s.req,s.cfg.KeyID,s.cfg.IssuerID,s.identity.Hash})
 if err!=nil{return p,err};sum:=sha256.Sum256(raw);p.Digest=hex.EncodeToString(sum[:]);return p,nil
}
func (a *App) projectSigningPreparation(w http.ResponseWriter,r *http.Request){
 if !a.authorized(w,r){return}
 ctx,cancel:=context.WithTimeout(r.Context(),100*time.Second);defer cancel()
 project,id:=r.PathValue("project"),r.PathValue("profile")
 s,err:=a.loadProjectPreparation(ctx,project,id);if err!=nil{fail(w,409,err.Error());return}
 plan,err:=makeProjectPreparationPlan(project,s,func(t signingTargetRequirement)signingTargetCheck{return s.check(ctx,t)})
 if err!=nil{fail(w,409,err.Error());return}
 respond(w,200,plan)
}
