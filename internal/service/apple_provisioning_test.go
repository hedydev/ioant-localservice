package service

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"net/http"
	"net/http/httptest"
	"testing/fstest"
)
func TestProvisioningExclusiveInstall(t *testing.T){
	dir:=t.TempDir()
	id:="ABCD1234-0000-0000-0000-123456789ABC"
	raw:=[]byte("sample-profile")
	got,err:=writeProvisioningExclusive(dir,id,".mobileprovision",raw)
	if err!=nil||got!="installed"{t.Fatal(got,err)}
	got,err=writeProvisioningExclusive(dir,id,".mobileprovision",raw)
	if err!=nil||got!="already_installed"{t.Fatal(got,err)}
	if _,err=writeProvisioningExclusive(dir,id,".mobileprovision",[]byte("other-profile"));err==nil{t.Fatal("overwrote existing")}
	if _,err=writeProvisioningExclusive(dir,"../unsafe",".mobileprovision",raw);err==nil{t.Fatal("unsafe UUID")}
	p:=filepath.Join(dir,id+".mobileprovision")
	old,_:=os.ReadFile(p);if string(old)!=string(raw){t.Fatal("changed original")}
}
func TestProvisioningReuseAndGuards(t *testing.T){
	input:=provisioningPrepareInput{TeamID:"ABCDEFGHIJ",BundleResourceID:"bundle",CertificateID:"cert",ProfileType:"IOS_APP_STORE",ConfirmCreate:true}
	inv:=signingInventory{
		Identifiers:signingAssetSection{Complete:true,Assets:[]signingAsset{{ID:"bundle",Identifier:"com.example.app",Platform:"UNIVERSAL"}}},
		Certificates:signingAssetSection{Complete:true,Assets:[]signingAsset{{ID:"cert",Type:"DISTRIBUTION",LocalMatch:"matched",Validity:"valid"}}},
		Profiles:signingAssetSection{Complete:true,Assets:[]signingAsset{{ID:"old",Type:"IOS_APP_STORE",State:"ACTIVE",Validity:"valid",BundleResourceID:"bundle",CertificateIDs:[]string{"cert"}}}},
	}
	_,existing,err:=chooseStoreProfile(inv,input)
	if err!=nil||existing==nil||existing.ID!="old"{t.Fatal(existing,err)}
	inv.Profiles.Assets[0].CertificateIDs=nil
	if _,_,err=chooseStoreProfile(inv,input);err==nil{t.Fatal("missing relationship accepted")}
	inv.Profiles.Assets=nil
	if _,existing,err=chooseStoreProfile(inv,input);err!=nil||existing!=nil{t.Fatal(existing,err)}
	inv.Certificates.Assets[0].LocalMatch="no_local_identity"
	if _,_,err=chooseStoreProfile(inv,input);err==nil{t.Fatal("unmatched cert accepted")}
	inv.Certificates.Assets[0].LocalMatch="matched"
	inv.Profiles.Complete=false
	if _,_,err=chooseStoreProfile(inv,input);err==nil{t.Fatal("incomplete inventory accepted")}
}
func TestProvisioningAdminAndConfirmation(t *testing.T){
	a:=&App{data:t.TempDir(),token:strings.Repeat("a",32),static:fstest.MapFS{"index.html":&fstest.MapFile{Data:[]byte("ok")}}}
	h:=a.HandlerV2()
	for _,path:=range []string{"/api/apple-signing/profiles/prepare","/api/apple-signing/profiles/test/install"}{
		req:=httptest.NewRequest(http.MethodPost,path,strings.NewReader("{}"))
		w:=httptest.NewRecorder();h.ServeHTTP(w,req)
		if w.Code!=401{t.Fatal(path,w.Code)}
	}
	req:=httptest.NewRequest(http.MethodPost,"/api/apple-signing/profiles/prepare",strings.NewReader("{}"))
	req.Header.Set("Authorization","Bearer "+a.token)
	w:=httptest.NewRecorder();h.ServeHTTP(w,req)
	if w.Code!=400{t.Fatal(w.Code,w.Body.String())}
}
