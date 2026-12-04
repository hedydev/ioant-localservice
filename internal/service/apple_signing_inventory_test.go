package service

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha1"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

func TestSigningAssetPagination(t *testing.T) {
	for _, raw:=range []string{"https://evil.example/v1/profiles?cursor=x","https://api.appstoreconnect.apple.com/v1/certificates?cursor=x","http://api.appstoreconnect.apple.com/v1/profiles?cursor=x","https://api.appstoreconnect.apple.com@evil.example/v1/profiles?cursor=x"} {
		if _,err:=signingAssetNext(raw,"/v1/profiles");err==nil { t.Fatalf("accepted %s",raw) }
	}
	q,err:=signingAssetNext("https://api.appstoreconnect.apple.com/v1/profiles?cursor=x","/v1/profiles")
	if err!=nil || q.Get("cursor")!="x" { t.Fatal(q,err) }
}
func TestSigningCertificateExactMatch(t *testing.T) {
	now:=time.Now().UTC()
	key,err:=ecdsa.GenerateKey(elliptic.P256(),rand.Reader);if err!=nil { t.Fatal(err) }
	c:=&x509.Certificate{SerialNumber:big.NewInt(1),Subject:pkix.Name{OrganizationalUnit:[]string{"ABCDEFGHIJ"}},NotBefore:now.Add(-time.Hour),NotAfter:now.Add(time.Hour)}
	der,err:=x509.CreateCertificate(rand.Reader,c,c,&key.PublicKey,key);if err!=nil { t.Fatal(err) }
	sum:=sha1.Sum(der)
	ids:=[]codeSigningIdentity{{Hash:hex.EncodeToString(sum[:]),TeamID:"ABCDEFGHIJ"}}
	content:=base64.StdEncoding.EncodeToString(der)
	for _, tc:=range []struct{team string;ids []codeSigningIdentity;known bool;want string}{
		{"ABCDEFGHIJ",ids,true,"matched"},{"ABCDEFGHIJ",nil,true,"no_local_identity"},{"XXXXXXXXXX",ids,true,"team_mismatch"},{"ABCDEFGHIJ",ids,false,"unknown"},
	} { if got:=signingCertificateMatch(content,tc.team,tc.ids,tc.known,now);got!=tc.want { t.Fatalf("got %s want %s",got,tc.want) } }
	if got:=signingCertificateMatch(content,"ABCDEFGHIJ",ids,true,now.Add(2*time.Hour));got!="expired_or_not_yet_valid" { t.Fatal(got) }
}
func TestSigningInventorySectionsAndNoContent(t *testing.T) {
	get:=func(_ context.Context,_ AppStoreConnectConfig,path string,_ url.Values,target any)error {
		var raw string
		switch path {
		case "/v1/bundleIds":raw=`{"data":[{"id":"b","type":"bundleIds","attributes":{"name":"App","identifier":"com.example.app"}}]}`
		case "/v1/certificates":raw=`{"data":[{"id":"c","type":"certificates","attributes":{"name":"Cert","certificateContent":"DO_NOT_RETURN"}}]}`
		case "/v1/profiles":raw=`{"data":[{"id":"p","type":"profiles","attributes":{"name":"Profile","profileContent":"DO_NOT_RETURN","profileState":"ACTIVE"},"relationships":{"bundleId":{"data":{"type":"bundleIds","id":"b"}},"certificates":{"data":[{"type":"certificates","id":"c"}]}}}]}`
		default:t.Errorf("unexpected path %s",path);return nil
		}
		return json.Unmarshal([]byte(raw),target)
	}
	r:=collectSigningInventory(context.Background(),AppStoreConnectConfig{},"ABCDEFGHIJ",nil,true,get,time.Now())
	if !r.Profiles.Complete || len(r.Profiles.Assets)!=1 || r.Profiles.Assets[0].BundleID!="com.example.app" { t.Fatalf("%+v",r) }
	raw,_:=json.Marshal(r);if strings.Contains(string(raw),"DO_NOT_RETURN") { t.Fatal("raw content exposed") }
}
func TestSigningInventoryAdminAndKeyGuard(t *testing.T) {
	a:=&App{data:t.TempDir(),token:strings.Repeat("a",32),static:fstest.MapFS{"index.html":&fstest.MapFile{Data:[]byte("ok")}}}
	h:=a.HandlerV2()
	req:=httptest.NewRequest(http.MethodGet,"/api/apple-signing/inventory",nil)
	w:=httptest.NewRecorder();h.ServeHTTP(w,req)
	if w.Code!=401 { t.Fatal(w.Code) }
	path,_:=writeTestASCKey(t)
	if err:=atomicJSON(a.appStoreConnectConfigPath(),AppStoreConnectConfig{KeyID:"ABCDEF1234",PrivateKeyPath:path});err!=nil { t.Fatal(err) }
	req=httptest.NewRequest(http.MethodGet,"/api/apple-signing/inventory",nil)
	req.Header.Set("Authorization","Bearer "+a.token)
	w=httptest.NewRecorder();h.ServeHTTP(w,req)
	if w.Code!=409 || !strings.Contains(w.Body.String(),"Team API Key") { t.Fatal(w.Code,w.Body.String()) }
}
