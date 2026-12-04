package service

import (
 "context"
 "fmt"
 "io"
 "strings"
)

// Only explicitly declared App Store/TestFlight profiles opt in. Legacy
// profiles keep their original build behavior. No Apple write is allowed here.
type projectSigningEvaluator func(context.Context,ReleaseProfile,signingProjectRequirement,*codeSigningIdentity)(projectSigningReport,error)
func runDeclaredSigningGate(ctx context.Context,checkout,project string,profile ReleaseProfile,selected *codeSigningIdentity,log io.Writer,evaluate projectSigningEvaluator) error{
 if signingProfileTypeForLane(profile.Lane)==""{return nil}
 requirements,err:=signingRequirementsFromCheckout(checkout,project)
 if err!=nil{return fmt.Errorf("读取项目签名需求失败：%w",err)}
 req,err:=requirementForProfile(requirements,profile)
 if err!=nil{return err}
 if req==nil{
  fmt.Fprintln(log,"ILS signing preflight skipped: no declared signing requirements for this profile; legacy project checks unchanged.")
  return nil
 }
 fmt.Fprintf(log,"ILS declared signing preflight: %s, %d targets (read-only)\n",req.ProfileType,len(req.Targets))
 report,err:=evaluate(ctx,profile,*req,selected)
 if err!=nil{return fmt.Errorf("项目签名预检失败：%w",err)}
 if len(report.Targets)!=len(req.Targets){return fmt.Errorf("项目签名预检结果不完整")}
 failed:=[]string{}
 for i,row:=range report.Targets{
  if row.BundleID!=req.Targets[i].BundleID||row.Target!=req.Targets[i].Target{return fmt.Errorf("项目签名预检 Target 不匹配")}
  fmt.Fprintf(log,"Signing target %s (%s): %s — %s\n",row.Target,row.BundleID,row.Status,row.Message)
  if len(row.MissingCapabilities)>0{fmt.Fprintf(log,"  Missing capabilities: %s\n",strings.Join(row.MissingCapabilities,", "))}
  if len(row.MissingEntitlements)>0{fmt.Fprintf(log,"  Missing entitlements: %s\n",strings.Join(row.MissingEntitlements,", "))}
  if row.Status!="declared_checks_passed"{failed=append(failed,row.BundleID)}
 }
 if len(failed)>0{return fmt.Errorf("签名预检未通过：%s。请到 Apple Developer → 项目签名权限检查，确认并准备所需 Profile 后重试",strings.Join(failed,", "))}
 fmt.Fprintln(log,"ILS declared signing preflight passed; project remains responsible for actual archive/export signing and validation.")
 return nil
}
