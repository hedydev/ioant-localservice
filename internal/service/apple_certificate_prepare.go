package service

import (
 "bytes"
 "context"
 "crypto/rand"
 "crypto/rsa"
 "crypto/sha1"
 "crypto/x509"
 "crypto/x509/pkix"
 "encoding/base64"
 "encoding/hex"
 "encoding/json"
 "encoding/pem"
 "errors"
 "fmt"
 "io"
 "net/http"
 "net/url"
 "os"
 "os/exec"
 "path/filepath"
 "strings"
 "time"
)

type certificatePrepareInput struct{
 TeamID string `json:"team_id"`
 CertificateType string `json:"certificate_type"`
 ConfirmCreate bool `json:"confirm_create"`
}
type certificatePrepareResult struct{
 CertificateID string `json:"certificate_id,omitempty"`
 CertificateType string `json:"certificate_type"`
 Action string `json:"action"`
 Status string `json:"status"`
 Message string `json:"message,omitempty"`
}
type pendingAppleCertificate struct{
 TeamID string `json:"team_id"`
 CertificateType string `json:"certificate_type"`
 KeyID string `json:"key_id"`
 IssuerID string `json:"issuer_id"`
 PrivateKeyPEM string `json:"private_key_pem"`
 CSR string `json:"csr"`
}
type certificateRecord struct{
 asset signingAsset
 cert *x509.Certificate
}
func allowedCertificateType(t string)bool{return oneOf(t,"DEVELOPMENT","DISTRIBUTION","MAC_INSTALLER_DISTRIBUTION")}
func generateAppleCSR(team,kind string,cfg AppStoreConnectConfig)(pendingAppleCertificate,error){
 p:=pendingAppleCertificate{TeamID:team,CertificateType:kind,KeyID:cfg.KeyID,IssuerID:cfg.IssuerID}
 key,err:=rsa.GenerateKey(rand.Reader,2048);if err!=nil{return p,err}
 csr,err:=x509.CreateCertificateRequest(rand.Reader,&x509.CertificateRequest{Subject:pkix.Name{CommonName:"ILS "+kind}},key)
 if err!=nil{return p,err}
 p.PrivateKeyPEM=string(pem.EncodeToMemory(&pem.Block{Type:"RSA PRIVATE KEY",Bytes:x509.MarshalPKCS1PrivateKey(key)}))
 p.CSR=string(pem.EncodeToMemory(&pem.Block{Type:"CERTIFICATE REQUEST",Bytes:csr}))
 return p,nil
}
func pendingCertificateKey(p pendingAppleCertificate)(*rsa.PrivateKey,error){
 block,_:=pem.Decode([]byte(p.PrivateKeyPEM));if block==nil||block.Type!="RSA PRIVATE KEY"{return nil,fmt.Errorf("本机待恢复私钥无效")}
 key,err:=x509.ParsePKCS1PrivateKey(block.Bytes);if err!=nil{return nil,fmt.Errorf("本机待恢复私钥无效")}
 csrBlock,_:=pem.Decode([]byte(p.CSR));if csrBlock==nil{return nil,fmt.Errorf("本机 CSR 无效")}
 csr,err:=x509.ParseCertificateRequest(csrBlock.Bytes)
 if err!=nil||csr.CheckSignature()!=nil||!key.PublicKey.Equal(csr.PublicKey){return nil,fmt.Errorf("本机 CSR 与私钥不匹配")}
 return key,nil
}
func certificateCreateBody(p pendingAppleCertificate)map[string]any{
 return map[string]any{"data":map[string]any{"type":"certificates","attributes":map[string]string{"certificateType":p.CertificateType,"csrContent":p.CSR}}}
}
func decodeCertificateRecord(r signingAssetResource,team string,now time.Time)(certificateRecord,error){
 a,err:=signingAssetDecode(r,"certificates",team,nil,false,now)
 if err!=nil{return certificateRecord{},err}
 var attr struct{Content string `json:"certificateContent"`}
 if json.Unmarshal(r.Attributes,&attr)!=nil{return certificateRecord{},fmt.Errorf("证书响应无效")}
 der,err:=base64.StdEncoding.DecodeString(attr.Content)
 if err!=nil||len(der)==0||len(der)>64<<10{return certificateRecord{},fmt.Errorf("证书内容无效")}
 cert,err:=x509.ParseCertificate(der);if err!=nil{return certificateRecord{},fmt.Errorf("证书 DER 无效")}
 return certificateRecord{asset:a,cert:cert},nil
}
func certificateRecordValid(r certificateRecord,team,kind string,now time.Time)bool{
 return r.cert!=nil&&r.asset.Type==kind&&appleCertificateTeamID(r.cert)==team&&!now.Before(r.cert.NotBefore)&&now.Before(r.cert.NotAfter)
}
func certificateHash(c *x509.Certificate)string{sum:=sha1.Sum(c.Raw);return strings.ToUpper(hex.EncodeToString(sum[:]))}
func certificateMatchesKey(r certificateRecord,key *rsa.PrivateKey,team,kind string,now time.Time)bool{
 return certificateRecordValid(r,team,kind,now)&&key.PublicKey.Equal(r.cert.PublicKey)
}
func listCertificateRecords(ctx context.Context,cfg AppStoreConnectConfig,team,kind string)([]certificateRecord,error){
 q:=url.Values{"limit":{"50"},"filter[certificateType]":{kind},"fields[certificates]":{"name,certificateType,displayName,expirationDate,certificateContent"}}
 rows,err:=signingAssetList(ctx,cfg,ascGET,"/v1/certificates",q);if err!=nil{return nil,err}
 out:=[]certificateRecord{}
 for _,r:=range rows{
  c,e:=decodeCertificateRecord(r,team,time.Now());if e!=nil{return nil,e}
  out=append(out,c)
 }
 return out,nil
}
func localCertificateHashes(ctx context.Context,kind string)(map[string]bool,error){
 policy:="codesigning";if kind=="MAC_INSTALLER_DISTRIBUTION"{policy="basic"}
 raw,err:=exec.CommandContext(ctx,"/usr/bin/security","find-identity","-v","-p",policy).Output()
 if err!=nil{return nil,fmt.Errorf("无法读取本机有效钥匙串身份")}
 hashes:=map[string]bool{}
 for _,id:=range parseCodeSigningIdentityRefs(raw){hashes[id.Hash]=true}
 return hashes,nil
}
func chooseExistingCertificate(rows []certificateRecord,hashes map[string]bool,team,kind string,now time.Time)*certificateRecord{
 var best *certificateRecord
 for _,r:=range rows{
  if !certificateRecordValid(r,team,kind,now)||!hashes[certificateHash(r.cert)]{continue}
  if best==nil||r.cert.NotAfter.After(best.cert.NotAfter)||(r.cert.NotAfter.Equal(best.cert.NotAfter)&&r.asset.ID<best.asset.ID){copy:=r;best=&copy}
 }
 return best
}
func readPendingAppleCertificate(path string)(pendingAppleCertificate,error){
 var p pendingAppleCertificate
 info,err:=os.Lstat(path);if err!=nil{return p,err}
 if !info.Mode().IsRegular()||info.Mode().Perm()&0077!=0||info.Size()>64<<10{return p,fmt.Errorf("待恢复证书文件权限或格式不安全")}
 raw,err:=os.ReadFile(path);if err!=nil{return p,err}
 if json.Unmarshal(raw,&p)!=nil{return p,fmt.Errorf("待恢复证书文件损坏")}
 return p,nil
}
func savePendingAppleCertificate(path string,p pendingAppleCertificate)error{
 dir:=filepath.Dir(path)
 if err:=os.MkdirAll(dir,0700);err!=nil{return err}
 // Exclusive atomic publication before the only Apple POST.
 raw,err:=json.Marshal(p);if err!=nil{return err}
 f,err:=os.CreateTemp(dir,".pending-*");if err!=nil{return err};defer os.Remove(f.Name())
 if _,err=f.Write(raw);err==nil{err=f.Sync()};closeErr:=f.Close()
 if err!=nil{return err};if closeErr!=nil{return closeErr}
 return os.Link(f.Name(),path)
}
func importAppleCertificate(ctx context.Context,p pendingAppleCertificate,c *x509.Certificate)error{
 key,err:=pendingCertificateKey(p);if err!=nil||!key.PublicKey.Equal(c.PublicKey){return fmt.Errorf("证书和本机私钥不匹配")}
 home,err:=os.UserHomeDir();if err!=nil{return err}
 keychain:=filepath.Join(home,"Library","Keychains","login.keychain-db")
 if info,e:=os.Stat(keychain);e!=nil||!info.Mode().IsRegular(){return fmt.Errorf("无法确认当前用户登录钥匙串")}
 dir,err:=os.MkdirTemp("","ils-cert-import-*");if err!=nil{return err};defer os.RemoveAll(dir)
 keyPath,certPath,passPath,p12:=filepath.Join(dir,"key.pem"),filepath.Join(dir,"cert.pem"),filepath.Join(dir,"password"),filepath.Join(dir,"identity.p12")
 secret:=make([]byte,24);if _,err=io.ReadFull(rand.Reader,secret);err!=nil{return err};password:=hex.EncodeToString(secret)
 for path,raw:=range map[string][]byte{keyPath:[]byte(p.PrivateKeyPEM),certPath:pem.EncodeToMemory(&pem.Block{Type:"CERTIFICATE",Bytes:c.Raw}),passPath:[]byte(password+"\n")}{
  if err=os.WriteFile(path,raw,0600);err!=nil{return err}
 }
 cmd:=exec.CommandContext(ctx,"/usr/bin/openssl","pkcs12","-export","-inkey",keyPath,"-in",certPath,"-out",p12,"-passout","file:"+passPath)
 if err=cmd.Run();err!=nil{return fmt.Errorf("无法生成临时 PKCS#12，私钥已保留供恢复")}
 // One-time random PKCS#12 password, never logged or reused. Do not grant
 // access to every application or change the whole keychain ACL/partition list.
 tool:="/usr/bin/codesign";if p.CertificateType=="MAC_INSTALLER_DISTRIBUTION"{tool="/usr/bin/productsign"}
 cmd=exec.CommandContext(ctx,"/usr/bin/security","import",p12,"-k",keychain,"-f","pkcs12","-P",password,"-T",tool)
 if err=cmd.Run();err!=nil{return fmt.Errorf("钥匙串导入失败或需要本机授权，私钥已保留供恢复")}
 return nil
}
func (a *App) appleCertificatePrepare(w http.ResponseWriter,r *http.Request){
 if !a.authorized(w,r){return}
 var input certificatePrepareInput
 dec:=json.NewDecoder(http.MaxBytesReader(w,r.Body,4096));dec.DisallowUnknownFields()
 if dec.Decode(&input)!=nil||!allowedCertificateType(input.CertificateType){fail(w,400,"支持 DEVELOPMENT、DISTRIBUTION、MAC_INSTALLER_DISTRIBUTION");return}
 team,err:=normalizeAppleTeamID(input.TeamID);if err!=nil{fail(w,400,err.Error());return}
 if !a.provisioningMu.TryLock(){fail(w,409,"另一签名资产操作正在执行");return};defer a.provisioningMu.Unlock()
 cfg,err:=provisioningConfig(a,team);if err!=nil{fail(w,409,err.Error());return}
 ctx,cancel:=context.WithTimeout(r.Context(),100*time.Second);defer cancel()
 kind:=input.CertificateType
 result:=certificatePrepareResult{CertificateType:kind,Status:"unverified"}
 path:=filepath.Join(a.data,"pending-apple-certificates",team+"-"+kind+".json")
 pending,err:=readPendingAppleCertificate(path)
 exists:=err==nil
 if err!=nil&&!errors.Is(err,os.ErrNotExist){fail(w,409,err.Error());return}
 rows,err:=listCertificateRecords(ctx,cfg,team,kind);if err!=nil{fail(w,502,err.Error());return}
 hashes,err:=localCertificateHashes(ctx,kind);if err!=nil{fail(w,409,err.Error());return}
 var cert *certificateRecord
 if exists{
  result.Action="recover"
  if pending.TeamID!=team||pending.CertificateType!=kind||pending.KeyID!=cfg.KeyID||pending.IssuerID!=cfg.IssuerID{fail(w,409,"待恢复请求绑定不同 Apple API 配置；禁止重复申请");return}
  key,e:=pendingCertificateKey(pending);if e!=nil{fail(w,409,e.Error());return}
  for _,row:=range rows{if certificateMatchesKey(row,key,team,kind,time.Now()){copy:=row;cert=&copy;break}}
  if cert==nil{result.Status="create_unconfirmed";result.Message="存在待恢复 CSR，但 Apple 尚未返回对应证书；禁止自动重发，请人工核验";respond(w,200,result);return}
  if !input.ConfirmCreate{result.CertificateID=cert.asset.ID;result.Status="recovery_available";result.Message="已找到待恢复证书；确认后才导入钥匙串";respond(w,200,result);return}
 }else{
  if old:=chooseExistingCertificate(rows,hashes,team,kind,time.Now());old!=nil{
   result.CertificateID=old.asset.ID;result.Action="reused";result.Status="ready";respond(w,200,result);return
  }
  if !input.ConfirmCreate{result.Action="create_required";result.Status="confirmation_required";result.Message="没有匹配本机私钥的有效证书；申请会占用 Apple 证书配额";respond(w,200,result);return}
  // A cloud certificate without its private key cannot be recovered by
  // downloading it. Never revoke it to free a slot.
  pending,err=generateAppleCSR(team,kind,cfg);if err!=nil{fail(w,500,"生成本机 CSR 失败");return}
  current,e:=provisioningConfig(a,team);if e!=nil||current!=cfg{fail(w,409,"Apple API 配置已变化");return}
  if err=savePendingAppleCertificate(path,pending);err!=nil{fail(w,409,"无法安全保存待恢复 CSR；未发送 Apple 请求");return}
  result.Action="created"
  var response struct{Data signingAssetResource `json:"data"`}
  if err=ascPOST(ctx,cfg,"/v1/certificates",certificateCreateBody(pending),&response);err!=nil{
   result.Status="create_unconfirmed";result.Message="Apple 申请未确认；已保留本机私钥，后续仅查询恢复，不会重复 POST";respond(w,200,result);return
  }
  row,e:=decodeCertificateRecord(response.Data,team,time.Now())
  key,keyErr:=pendingCertificateKey(pending)
  if e!=nil||keyErr!=nil||!certificateMatchesKey(row,key,team,kind,time.Now()){
   result.Status="create_unconfirmed";result.Message="Apple 回执无法验证，已保留本机私钥，请重新查询恢复";respond(w,200,result);return
  }
  cert=&row
 }
 result.CertificateID=cert.asset.ID
 current,e:=provisioningConfig(a,team);if e!=nil||current!=cfg{result.Status="import_pending";result.Message="Apple API 配置已变化；保留私钥供恢复";respond(w,200,result);return}
 if !hashes[certificateHash(cert.cert)]{
  if err=importAppleCertificate(ctx,pending,cert.cert);err!=nil{result.Status="import_pending";result.Message=err.Error();respond(w,200,result);return}
 }
 hashes,err=localCertificateHashes(ctx,kind)
 if err!=nil||!hashes[certificateHash(cert.cert)]{result.Status="import_pending";result.Message="尚未确认钥匙串中存在有效身份；保留本机私钥供恢复";respond(w,200,result);return}
 if err=os.Remove(path);err!=nil{result.Status="ready_cleanup_pending";result.Message="签名身份已确认，但待恢复文件清理失败";respond(w,200,result);return}
 result.Status="ready";respond(w,200,result)
}
