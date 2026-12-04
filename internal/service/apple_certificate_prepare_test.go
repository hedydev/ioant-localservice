package service

import (
 "crypto/rand"
 "crypto/rsa"
 "crypto/x509"
 "crypto/x509/pkix"
 "encoding/json"
 "math/big"
 "net/http"
 "net/http/httptest"
 "path/filepath"
 "strings"
 "testing"
 "testing/fstest"
 "time"
)
func TestAppleCertificateCSRAndRecovery(t *testing.T){
 cfg:=AppStoreConnectConfig{KeyID:"key",IssuerID:"issuer"}
 p,err:=generateAppleCSR("ABCDEFGHIJ","DISTRIBUTION",cfg);if err!=nil{t.Fatal(err)}
 key,err:=pendingCertificateKey(p);if err!=nil{t.Fatal(err)}
 raw,_:=json.Marshal(certificateCreateBody(p))
 if strings.Contains(string(raw),"PRIVATE KEY")||!strings.Contains(string(raw),"CERTIFICATE REQUEST"){t.Fatal("request leaked private key or missing CSR")}
 path:=filepath.Join(t.TempDir(),"pending","cert.json")
 if err=savePendingAppleCertificate(path,p);err!=nil{t.Fatal(err)}
 if err=savePendingAppleCertificate(path,p);err==nil{t.Fatal("overwrote pending request")}
 saved,err:=readPendingAppleCertificate(path);if err!=nil||saved.CSR!=p.CSR{t.Fatal(err)}
 now:=time.Now()
 ca,err:=rsa.GenerateKey(rand.Reader,2048);if err!=nil{t.Fatal(err)}
 template:=&x509.Certificate{SerialNumber:big.NewInt(1),Subject:pkix.Name{OrganizationalUnit:[]string{"ABCDEFGHIJ"}},NotBefore:now.Add(-time.Hour),NotAfter:now.Add(time.Hour)}
 der,err:=x509.CreateCertificate(rand.Reader,template,template,&key.PublicKey,ca);if err!=nil{t.Fatal(err)}
 cert,err:=x509.ParseCertificate(der);if err!=nil{t.Fatal(err)}
 row:=certificateRecord{asset:signingAsset{ID:"c",Type:"DISTRIBUTION"},cert:cert}
 if !certificateMatchesKey(row,key,"ABCDEFGHIJ","DISTRIBUTION",now)||certificateMatchesKey(row,ca,"ABCDEFGHIJ","DISTRIBUTION",now)||certificateMatchesKey(row,key,"XXXXXXXXXX","DISTRIBUTION",now){t.Fatal("invalid key/team matching")}
 if chooseExistingCertificate([]certificateRecord{row},map[string]bool{},"ABCDEFGHIJ","DISTRIBUTION",now)!=nil{t.Fatal("cloud cert without local key reused")}
 if chooseExistingCertificate([]certificateRecord{row},map[string]bool{certificateHash(cert):true},"ABCDEFGHIJ","DISTRIBUTION",now)==nil{t.Fatal("local cert not reused")}
}
func TestAppleCertificatePrepareAuth(t *testing.T){
 a:=&App{data:t.TempDir(),token:strings.Repeat("a",32),static:fstest.MapFS{"index.html":&fstest.MapFile{Data:[]byte("ok")}}}
 h:=a.HandlerV2()
 req:=httptest.NewRequest(http.MethodPost,"/api/apple-signing/certificates/prepare",strings.NewReader("{}"))
 w:=httptest.NewRecorder();h.ServeHTTP(w,req)
 if w.Code!=401{t.Fatal(w.Code)}
 req=httptest.NewRequest(http.MethodPost,"/api/apple-signing/certificates/prepare",strings.NewReader(`{"team_id":"ABCDEFGHIJ","certificate_type":"DEVELOPER_ID_APPLICATION","confirm_create":true}`))
 req.Header.Set("Authorization","Bearer "+a.token)
 w=httptest.NewRecorder();h.ServeHTTP(w,req)
 if w.Code!=400{t.Fatal(w.Code)}
}
