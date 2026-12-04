package service

import (
 "context"
 "crypto/sha256"
 "encoding/hex"
 "encoding/json"
 "fmt"
 "net/http"
 "time"
)

const maxProvisioningBatch = 10

type provisioningBatchItem struct {
 BundleResourceID string `json:"bundle_resource_id"`
 CertificateID string `json:"certificate_id"`
 ProfileType string `json:"profile_type"`
}
type provisioningBatchInput struct {
 TeamID string `json:"team_id"`
 Items []provisioningBatchItem `json:"items"`
 PlanDigest string `json:"plan_digest,omitempty"`
 Confirm bool `json:"confirm,omitempty"`
}
type provisioningBatchRow struct {
 provisioningBatchItem
 BundleID string `json:"bundle_id"`
 CertificateName string `json:"certificate_name,omitempty"`
 Action string `json:"action"`
 ExistingID string `json:"existing_id,omitempty"`
 ExistingUUID string `json:"existing_uuid,omitempty"`
 ExistingExpiration string `json:"existing_expiration,omitempty"`
 Status string `json:"status,omitempty"`
 Result *provisioningInstallResult `json:"result,omitempty"`
 Error string `json:"error,omitempty"`
}
type provisioningBatchPlan struct {
 TeamID string `json:"team_id"`
 Digest string `json:"digest"`
 Rows []provisioningBatchRow `json:"rows"`
 CreateCount int `json:"create_count"`
 ReuseCount int `json:"reuse_count"`
}
type provisioningBatchResult struct {
 Rows []provisioningBatchRow `json:"rows"`
 Completed int `json:"completed"`
 Stopped bool `json:"stopped"`
}
func (i provisioningBatchItem) prepare(team string) provisioningPrepareInput {
 return provisioningPrepareInput{TeamID:team,BundleResourceID:i.BundleResourceID,CertificateID:i.CertificateID,ProfileType:i.ProfileType,ConfirmCreate:true}
}
func validateProvisioningBatch(input *provisioningBatchInput) error {
 team,err:=normalizeAppleTeamID(input.TeamID)
 if err!=nil{return err}
 input.TeamID=team
 if len(input.Items)==0 || len(input.Items)>maxProvisioningBatch{return fmt.Errorf("每批请选择 1–%d 个 Target",maxProvisioningBatch)}
 seen:=map[string]bool{}
 for _,item:=range input.Items {
  if !provisioningResourceRE.MatchString(item.BundleResourceID)||!provisioningResourceRE.MatchString(item.CertificateID)||!oneOf(item.ProfileType,"IOS_APP_STORE","MAC_APP_STORE"){return fmt.Errorf("批量 Target 参数无效")}
  key:=item.BundleResourceID+"|"+item.ProfileType
  if seen[key]{return fmt.Errorf("同一 Bundle ID 与 Profile 类型不能重复选择")}
  seen[key]=true
 }
 return nil
}
func makeProvisioningBatchPlan(inv signingInventory,cfg AppStoreConnectConfig,input provisioningBatchInput)(provisioningBatchPlan,error){
 plan:=provisioningBatchPlan{TeamID:input.TeamID,Rows:[]provisioningBatchRow{}}
 if err:=validateProvisioningBatch(&input);err!=nil{return plan,err}
 plan.TeamID=input.TeamID
 if inv.TeamID!=input.TeamID{return plan,fmt.Errorf("签名资产 Team 不匹配")}
 for index,item:=range input.Items {
  bundle,existing,err:=chooseStoreProfile(inv,item.prepare(input.TeamID))
  if err!=nil{return plan,fmt.Errorf("Target %d (%s)：%w",index+1,bundle.Identifier,err)}
  row:=provisioningBatchRow{provisioningBatchItem:item,BundleID:bundle.Identifier,Action:"create"}
  for _,c:=range inv.Certificates.Assets {if c.ID==item.CertificateID{row.CertificateName=c.Name;break}}
  if existing!=nil{
   row.Action="reuse";row.ExistingID=existing.ID;row.ExistingUUID=existing.UUID;row.ExistingExpiration=existing.Expiration
   plan.ReuseCount++
  }else{plan.CreateCount++}
  plan.Rows=append(plan.Rows,row)
 }
 // Bind confirmation to the exact current Apple key, team, ordered items and
 // observed reuse/create decisions. No private key path/content in response.
 raw,err:=json.Marshal(struct{Team,Key,Issuer string;Rows []provisioningBatchRow}{input.TeamID,cfg.KeyID,cfg.IssuerID,plan.Rows})
 if err!=nil{return plan,err}
 sum:=sha256.Sum256(raw);plan.Digest=hex.EncodeToString(sum[:])
 return plan,nil
}
type provisioningBatchExecutor func(context.Context,provisioningBatchRow)(provisioningInstallResult,string,error)
func executeProvisioningBatch(ctx context.Context,plan provisioningBatchPlan,execute provisioningBatchExecutor) provisioningBatchResult {
 result:=provisioningBatchResult{Rows:append([]provisioningBatchRow(nil),plan.Rows...)}
 for i:=range result.Rows {
  row:=&result.Rows[i]
  if result.Stopped {row.Status="not_run";continue}
  if ctx.Err()!=nil{row.Status="not_run";row.Error="操作已取消或超时";result.Stopped=true;continue}
  install,status,err:=execute(ctx,*row)
  row.Status=status
  if install.ProfileID!=""{row.Result=&install}
  if err!=nil{
   row.Error=err.Error()
   result.Stopped=true
   continue
  }
  result.Completed++
 }
 return result
}
func (a *App) appleProvisioningBatch(w http.ResponseWriter,r *http.Request){
 if !a.authorized(w,r){return}
 var input provisioningBatchInput
 dec:=json.NewDecoder(http.MaxBytesReader(w,r.Body,16<<10));dec.DisallowUnknownFields()
 if dec.Decode(&input)!=nil{fail(w,400,"批量准备请求无效");return}
 if err:=validateProvisioningBatch(&input);err!=nil{fail(w,400,err.Error());return}
 apply:=r.PathValue("mode")=="apply"
 if !apply && r.PathValue("mode")!="plan"{fail(w,404,"未知操作");return}
 if apply && (!input.Confirm||len(input.PlanDigest)!=64){fail(w,400,"请先预览并明确确认当前计划");return}
 if !apply && (input.Confirm||input.PlanDigest!=""){fail(w,400,"预览请求不能包含执行确认");return}
 // Avoid waiting behind a long batch or a concurrent single install.
 if !a.provisioningMu.TryLock(){fail(w,409,"另一签名资产操作正在执行，请重新查询");return}
 defer a.provisioningMu.Unlock()
 cfg,err:=provisioningConfig(a,input.TeamID);if err!=nil{fail(w,409,err.Error());return}
 ctx,cancel:=context.WithTimeout(r.Context(),4*time.Minute);defer cancel()
 localCtx,localCancel:=context.WithTimeout(ctx,8*time.Second)
 ids,err:=loadCodeSigningIdentities(localCtx);localCancel()
 if err!=nil{fail(w,409,err.Error());return}
 inv:=collectSigningInventory(ctx,cfg,input.TeamID,ids,true,ascGET,time.Now().UTC())
 plan,err:=makeProvisioningBatchPlan(inv,cfg,input);if err!=nil{fail(w,409,err.Error());return}
 if !apply{respond(w,200,plan);return}
 if plan.Digest!=input.PlanDigest{fail(w,409,"Apple 签名资产已变化，请重新预览确认");return}
 result:=executeProvisioningBatch(ctx,plan,func(ctx context.Context,row provisioningBatchRow)(provisioningInstallResult,string,error){
  current,e:=provisioningConfig(a,input.TeamID)
  if e!=nil||current!=cfg{return provisioningInstallResult{},"blocked",fmt.Errorf("Apple API 配置已变化")}
  id,action:=row.ExistingID,"reused"
  if row.Action=="create"{
   // Recheck just before each POST. External changes after the preview
   // must not silently create a duplicate or change a confirmed decision.
   fresh:=collectSigningInventory(ctx,cfg,input.TeamID,ids,true,ascGET,time.Now().UTC())
   bundle,existing,e:=chooseStoreProfile(fresh,row.provisioningBatchItem.prepare(input.TeamID))
   if e!=nil{return provisioningInstallResult{},"blocked",e}
   if existing!=nil{return provisioningInstallResult{},"blocked",fmt.Errorf("发现新的可复用 Profile，请重新预览")}
   current,e=provisioningConfig(a,input.TeamID)
   if e!=nil||current!=cfg{return provisioningInstallResult{},"blocked",fmt.Errorf("Apple API 配置已变化")}
   var created ascSingleResponse
   if e=ascPOST(ctx,cfg,"/v1/profiles",provisioningCreateBody(row.provisioningBatchItem.prepare(input.TeamID),bundle),&created);e!=nil{
    return provisioningInstallResult{},"create_unconfirmed",fmt.Errorf("创建未确认，必须重新查询，勿盲目重试：%w",e)
   }
   id=created.Data.ID;action="created"
   if created.Data.Type!="profiles"||!provisioningResourceRE.MatchString(id){return provisioningInstallResult{},"create_unconfirmed",fmt.Errorf("Apple 创建回执不完整，勿盲目重试")}
  }
  install,e:=fetchAndInstallProvisioning(ctx,cfg,input.TeamID,id)
  install.ProfileAction=action
  if e!=nil{install.InstallStatus="failed";install.InstallError=e.Error();return install,"install_failed",e}
  return install,"completed",nil
 })
 respond(w,200,result)
}
