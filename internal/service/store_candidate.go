package service

import (
	"context"
	"fmt"
	"os"
	"time"
	"path/filepath"
	"strings"
)

// Store candidates are signed export-only artifacts. They are not local
// Releases, OTA packages, or App Store Connect submissions.
func isStoreCandidateLane(lane string) bool {
	return lane == "macos-appstore" || lane == "ios-appstore"
}

func normalizeProfileEnvironment(p ReleaseProfile) (ReleaseProfile, error) {
	p.Environment = strings.TrimSpace(p.Environment)
	switch p.Environment {
	case "", "Development", "Production":
	default:
		return p, fmt.Errorf("运行环境必须为 Development、Production 或未指定")
	}
	if p.Environment != "" && p.ResultContract != "ils-result-v1" {
		return p, fmt.Errorf("显式运行环境必须使用 ils-result-v1")
	}
	if p.Variant=="commerce-validation" && (!isStoreCandidateLane(p.Lane)||p.Environment!="Production"||p.ResultContract!="ils-result-v1"){
		return p,fmt.Errorf("内购验收只允许 Production App Store 私有导出")
	}
	if isStoreCandidateLane(p.Lane) {
		if p.Environment != "Production" || p.ResultContract != "ils-result-v1" {
			return p, fmt.Errorf("App Store 候选包必须使用 Production 和 ils-result-v1")
		}
		if p.PackageCommand != "" {
			return p, fmt.Errorf("App Store 候选包只允许一个构建脚本入口")
		}
	}
	if p.Environment == "Development" && p.Lane == "ios-testflight" {
		return p, fmt.Errorf("TestFlight 不支持 Development 云环境")
	}
	if p.Environment == "Production" && (p.Lane == "macos-test" || p.Lane == "ios-simulator") {
		return p, fmt.Errorf("Internal Test 不支持 Production 运行环境")
	}
	return p, nil
}

// The environment is opt-in for legacy profiles. When explicitly configured,
// the project's result must attest the same environment.
func validateResultEnvironment(p ReleaseProfile, result BuildResult) error {
	if p.Environment != "" && result.Environment != p.Environment {
		return fmt.Errorf("ils-result.json environment 与 Profile 不一致")
	}
	return nil
}

func selectStoreCandidateSigning(identities []codeSigningIdentity, team, platform string) (codeSigningIdentity, error) {
	if !appleTeamIDRE.MatchString(team) {
		return codeSigningIdentity{}, fmt.Errorf("App Store 候选包必须明确选择 Apple Team")
	}
	for _, identity := range identities {
		if identity.TeamID != team {
			continue
		}
		if strings.HasPrefix(identity.Identity, "Apple Distribution:") ||
			(platform == "macos" && strings.HasPrefix(identity.Identity, "3rd Party Mac Developer Application:")) {
			return identity, nil
		}
	}
	return codeSigningIdentity{}, fmt.Errorf("Team %s 未找到有效 App Store 应用发行签名身份", team)
}

func resolveStoreCandidateSigning(ctx context.Context, profile ReleaseProfile) (codeSigningIdentity, error) {
	identities, err := loadCodeSigningIdentities(ctx)
	if err != nil {
		return codeSigningIdentity{}, err
	}
	return selectStoreCandidateSigning(identities, profile.AppleTeamID, profile.Platform)
}

// Strip orchestrator and inherited upload credentials from the environment
// supplied to candidate scripts. These trusted local scripts are not sandboxed.
func storeCandidateEnv(env []string) []string {
	out := make([]string, 0, len(env)+1)
	for _, item := range env {
		key, _, _ := strings.Cut(item, "=")
		if key == "ILS_TOKEN_FILE" || key == "LOCALSERVICE_TOKEN_FILE" ||
			key == "ILS_PUBLISH_MODE" || key == "ILS_APPLE_SIGNING_IDENTITY" || key=="ILS_APPLE_SIGNING_FINGERPRINT" || key=="CLIP_PRIVATE_COMMERCE_VALIDATION" || strings.HasPrefix(key, "ILS_ASC_") {
			continue
		}
		out = append(out, item)
	}
	return append(out, "ILS_PUBLISH_MODE=artifact-only")
}

// Explicit reserved variant consumes the separate private receipt only. Never
// turn a commerce receipt into a normal ils-result.json or a published Release.
func isStoreCommerceProfile(p ReleaseProfile)bool{
 return isStoreCandidateLane(p.Lane)&&p.Variant=="commerce-validation"&&p.Environment=="Production"&&p.ResultContract=="ils-result-v1"
}
func hasCommerceReceiptFields(r BuildResult)bool{
 return r.CommerceValidation!=nil||r.PublicationAllowed!=nil||r.StoreProductID!=""
}
func validateCommerceReceipt(p ReleaseProfile,r BuildResult)error{
 if !isStoreCommerceProfile(p){
  if hasCommerceReceiptFields(r){return fmt.Errorf("普通构建禁止私有内购验收结果")}
  return nil
 }
 if r.CommerceValidation==nil||!*r.CommerceValidation||r.PublicationAllowed==nil||*r.PublicationAllowed||strings.TrimSpace(r.StoreProductID)==""{
  return fmt.Errorf("私有内购验收结果缺少明确的禁止发布标记或商品 ID")
 }
 return nil
}
func readProfileBuildResult(p ReleaseProfile,output string)(BuildResult,error){
 if !isStoreCommerceProfile(p){return readBuildResult(output)}
 if _,err:=os.Lstat(filepath.Join(output,"ils-result.json"));!os.IsNotExist(err){return BuildResult{},fmt.Errorf("私有内购验收不允许同时存在普通 ils-result.json")}
 r,err:=readNamedBuildResult(output,"commerce-validation-result.json")
 if err!=nil{return BuildResult{},err}
 if err=validateCommerceReceipt(p,r);err!=nil{return BuildResult{},err}
 return r,nil
}

 // Select a single identity covering every declared target. Never infer success
 // from the first distribution certificate or combine profiles across certificates.
func selectDeclaredStoreCandidateSigning(ctx context.Context, p ReleaseProfile, req signingProjectRequirement, ids []codeSigningIdentity, evaluate projectSigningEvaluator)(codeSigningIdentity,error){
 if !appleTeamIDRE.MatchString(p.AppleTeamID){return codeSigningIdentity{},fmt.Errorf("App Store 候选包必须明确选择 Apple Team")}
 eligible:=[]codeSigningIdentity{}
 seen:=map[string]bool{}
 for _,id:=range ids{
  if id.TeamID!=p.AppleTeamID||seen[strings.ToUpper(id.Hash)]{continue}
  if !strings.HasPrefix(id.Identity,"Apple Distribution:")&&!(p.Platform=="macos"&&strings.HasPrefix(id.Identity,"3rd Party Mac Developer Application:")){continue}
  if len(id.Hash)!=40{continue}
  seen[strings.ToUpper(id.Hash)]=true
  eligible=append(eligible,id)
 }
 if len(eligible)==0||len(eligible)>8{return codeSigningIdentity{},fmt.Errorf("发行证书不存在或候选数量过多")}
 var matches []codeSigningIdentity
 for _,id:=range eligible{
  report,err:=evaluate(ctx,p,req,&id)
  if err!=nil{return codeSigningIdentity{},fmt.Errorf("发行证书匹配检查未完成：%w",err)}
  if len(report.Targets)!=len(req.Targets){return codeSigningIdentity{},fmt.Errorf("发行证书匹配结果不完整")}
  passed:=true
  for i,row:=range report.Targets{
   if row.BundleID!=req.Targets[i].BundleID||row.Target!=req.Targets[i].Target{return codeSigningIdentity{},fmt.Errorf("签名目标不一致")}
   if row.Status=="unverified"||row.Status==""{return codeSigningIdentity{},fmt.Errorf("发行证书目标无法核实：%s",row.BundleID)}
   if row.Status!="declared_checks_passed"{passed=false}
  }
  if passed{matches=append(matches,id)}
 }
 if len(matches)!=1{return codeSigningIdentity{},fmt.Errorf("需要唯一覆盖全部 Target 的已安装发行证书；匹配数=%d",len(matches))}
 return matches[0],nil
}
func (a *App) resolveDeclaredStoreCandidateSigning(ctx context.Context,checkout,project string,p ReleaseProfile)(codeSigningIdentity,error){
 reqs,err:=signingRequirementsFromCheckout(checkout,project)
 if err!=nil{return codeSigningIdentity{},err}
 req,err:=requirementForProfile(reqs,p)
 if err!=nil{return codeSigningIdentity{},err}
 if req==nil{
  if isStoreCommerceProfile(p){return codeSigningIdentity{},fmt.Errorf("私有内购验收必须声明全部签名目标")}
  return resolveStoreCandidateSigning(ctx,p)
 }
 ctx,cancel:=context.WithTimeout(ctx,150*time.Second);defer cancel()
 ids,err:=loadCodeSigningIdentities(ctx)
 if err!=nil{return codeSigningIdentity{},err}
 return selectDeclaredStoreCandidateSigning(ctx,p,*req,ids,a.evaluateProjectSigning)
}
