package service

import (
	"context"
	"crypto/sha1"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

// Signing inventory is deliberately read-only. Apple resource IDs are distinct
// from bundle identifiers and local signing identity fingerprints.
type signingAssetResource struct {
	Type string `json:"type"`
	ID string `json:"id"`
	Attributes json.RawMessage `json:"attributes"`
	Relationships map[string]struct {
		Data json.RawMessage `json:"data"`
	} `json:"relationships"`
}
type signingAssetPage struct {
	Data []signingAssetResource `json:"data"`
	Links struct { Next string `json:"next"` } `json:"links"`
}
type signingAsset struct {
	ID string `json:"id"`
	Name string `json:"name"`
	Identifier string `json:"identifier,omitempty"`
	Platform string `json:"platform,omitempty"`
	Type string `json:"type,omitempty"`
	State string `json:"state,omitempty"`
	Expiration string `json:"expiration,omitempty"`
	Validity string `json:"validity,omitempty"`
	UUID string `json:"uuid,omitempty"`
	BundleID string `json:"bundle_id,omitempty"`
	BundleResourceID string `json:"bundle_resource_id,omitempty"`
	CertificateIDs []string `json:"certificate_ids,omitempty"`
	LocalMatch string `json:"local_match,omitempty"`
	LocalInstall string `json:"local_install,omitempty"`
}
type signingAssetSection struct {
	Assets []signingAsset `json:"assets"`
	Error string `json:"error,omitempty"`
	Complete bool `json:"complete"`
}
type signingInventory struct {
	TeamID string `json:"team_id,omitempty"`
	KeyType string `json:"key_type,omitempty"`
	CheckedAt time.Time `json:"checked_at"`
	LocalError string `json:"local_error,omitempty"`
	LocalProfiles localProvisioningInventory `json:"local_profiles"`
	Identifiers signingAssetSection `json:"identifiers"`
	Certificates signingAssetSection `json:"certificates"`
	Profiles signingAssetSection `json:"profiles"`
}
type signingAssetGetter func(context.Context, AppStoreConnectConfig, string, url.Values, any) error

// Follow only the same Apple collection, never a foreign origin or arbitrary
// next-link path. Bound work and report incomplete instead of implying absence.
func signingAssetNext(raw, path string) (url.Values, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host != "api.appstoreconnect.apple.com" || u.User != nil || u.Path != path || u.Fragment != "" || u.RawQuery == "" {
		return nil, fmt.Errorf("Apple 分页链接无效")
	}
	return u.Query(), nil
}
func signingAssetList(ctx context.Context, cfg AppStoreConnectConfig, get signingAssetGetter, path string, query url.Values) ([]signingAssetResource, error) {
	out := []signingAssetResource{}
	seen := map[string]bool{}
	for page := 0; page < 30; page++ {
		key := query.Encode()
		if seen[key] { return out, fmt.Errorf("Apple 分页重复") }
		seen[key] = true
		var result signingAssetPage
		if err := get(ctx,cfg,path,query,&result); err != nil { return out, err }
		out = append(out,result.Data...)
		if result.Links.Next == "" { return out,nil }
		next,err := signingAssetNext(result.Links.Next,path)
		if err != nil { return out,err }
		query=next
	}
	return out,fmt.Errorf("Apple 分页超过安全上限，请缩小查询范围")
}

func signingValidity(expiry string, now time.Time) string {
	t, err := time.Parse(time.RFC3339, expiry)
	if err != nil { return "unknown" }
	if !t.After(now) { return "expired" }
	if t.Before(now.Add(30*24*time.Hour)) { return "expiring" }
	return "valid"
}
func signingCertificateMatch(content, team string, identities []codeSigningIdentity, localKnown bool, now time.Time) string {
	if !localKnown { return "unknown" }
	der, err := base64.StdEncoding.DecodeString(content)
	if err != nil || len(der)==0 { return "unknown" }
	cert, err := x509.ParseCertificate(der)
	if err != nil { return "unknown" }
	if appleCertificateTeamID(cert)!=team { return "team_mismatch" }
	if now.Before(cert.NotBefore) || !now.Before(cert.NotAfter) { return "expired_or_not_yet_valid" }
	sum := sha1.Sum(cert.Raw)
	hash := strings.ToUpper(hex.EncodeToString(sum[:]))
	for _, local := range identities {
		if local.TeamID==team && strings.EqualFold(local.Hash,hash) { return "matched" }
	}
	return "no_local_identity"
}
func signingAssetDecode(r signingAssetResource, kind, team string, identities []codeSigningIdentity, known bool, now time.Time) (signingAsset,error) {
	var attrs struct {
		Name string `json:"name"`
		DisplayName string `json:"displayName"`
		Identifier string `json:"identifier"`
		Platform string `json:"platform"`
		CertificateType string `json:"certificateType"`
		CertificateContent string `json:"certificateContent"`
		ProfileType string `json:"profileType"`
		ProfileState string `json:"profileState"`
		ExpirationDate string `json:"expirationDate"`
		UUID string `json:"uuid"`
	}
	if r.Type!=kind || r.ID=="" || json.Unmarshal(r.Attributes,&attrs)!=nil { return signingAsset{},fmt.Errorf("Apple 签名资产响应格式无效") }
	a:=signingAsset{ID:r.ID,Name:attrs.Name,Identifier:attrs.Identifier,Platform:attrs.Platform,Expiration:attrs.ExpirationDate,UUID:attrs.UUID}
	switch kind {
	case "certificates":
		if attrs.DisplayName!="" { a.Name=attrs.DisplayName }
		a.Type=attrs.CertificateType
		a.Validity=signingValidity(a.Expiration,now)
		a.LocalMatch=signingCertificateMatch(attrs.CertificateContent,team,identities,known,now)
	case "profiles":
		a.Type=attrs.ProfileType
		a.State=attrs.ProfileState
		a.Validity=signingValidity(a.Expiration,now)
		var bundle ascLinkage
		if json.Unmarshal(r.Relationships["bundleId"].Data,&bundle)==nil && bundle.Type=="bundleIds" { a.BundleResourceID=bundle.ID }
		var certs []ascLinkage
		if json.Unmarshal(r.Relationships["certificates"].Data,&certs)==nil {
			for _, c:=range certs { if c.Type=="certificates" && c.ID!="" { a.CertificateIDs=append(a.CertificateIDs,c.ID) } }
		}
	}
	return a,nil
}
func collectSigningInventory(ctx context.Context,cfg AppStoreConnectConfig,team string,ids []codeSigningIdentity,localKnown bool,get signingAssetGetter,now time.Time) signingInventory {
	result:=signingInventory{TeamID:team,KeyType:"team",CheckedAt:now}
	specs:=[]struct{ kind, fields, include string; section *signingAssetSection }{
		{"bundleIds","name,identifier,platform","",&result.Identifiers},
		{"certificates","name,displayName,certificateType,platform,expirationDate,certificateContent","",&result.Certificates},
		{"profiles","name,platform,profileType,profileState,expirationDate,uuid,bundleId,certificates","bundleId,certificates",&result.Profiles},
	}
	var wg sync.WaitGroup
	for _, spec:=range specs {
		wg.Add(1)
		go func(){
			defer wg.Done()
			section:=spec.section
			section.Assets=[]signingAsset{}
			q:=url.Values{"limit":{"50"},"fields["+spec.kind+"]":{spec.fields}}
			if spec.include!="" {
				q.Set("include",spec.include)
				q.Set("fields[bundleIds]","identifier")
				q.Set("fields[certificates]","name")
			}
			rows,err:=signingAssetList(ctx,cfg,get,"/v1/"+spec.kind,q)
			if err!=nil { section.Error=err.Error() }
			for _, row:=range rows {
				asset,e:=signingAssetDecode(row,spec.kind,team,ids,localKnown,now)
				if e!=nil { if section.Error=="" { section.Error=e.Error() };continue }
				section.Assets=append(section.Assets,asset)
			}
			section.Complete=section.Error==""
		}()
	}
	wg.Wait()
	bundles:=map[string]string{}
	for _, b:=range result.Identifiers.Assets { bundles[b.ID]=b.Identifier }
	matches:=map[string]string{}
	for _, c:=range result.Certificates.Assets { matches[c.ID]=c.LocalMatch }
	for i:=range result.Profiles.Assets {
		p:=&result.Profiles.Assets[i]
		p.BundleID=bundles[p.BundleResourceID]
		p.LocalMatch="unknown"
		// Positive matching is evidence of an available local identity, not
		// of installed provisioning, entitlements or device authorization.
		for _, id:=range p.CertificateIDs { if matches[id]=="matched" { p.LocalMatch="matched";break } }
	}
	return result
}
func (a *App) appleSigningInventory(w http.ResponseWriter,r *http.Request) {
	if !a.authorized(w,r) { return }
	cfg,err:=a.readAppStoreConnectConfig()
	if err!=nil { fail(w,http.StatusConflict,"请先配置 App Store Connect API Key");return }
	if appStoreConnectKeyType(cfg)!="team" { fail(w,http.StatusConflict,"Provisioning API 需要 Team API Key，Individual Key 不支持");return }
	binding,err:=a.readAppStoreConnectTeamBinding()
	if err!=nil { fail(w,http.StatusConflict,"请先绑定 Apple Team");return }
	if err=a.validateAppStoreConnectTeamSelection(cfg,binding.TeamID);err!=nil { fail(w,http.StatusConflict,err.Error());return }
	ctx,cancel:=context.WithTimeout(r.Context(),85*time.Second);defer cancel()
	localCtx,localCancel:=context.WithTimeout(ctx,8*time.Second)
	ids,localErr:=loadCodeSigningIdentities(localCtx)
	localCancel()
	result:=collectSigningInventory(ctx,cfg,binding.TeamID,ids,localErr==nil,ascGET,time.Now().UTC())
	if localErr!=nil { result.LocalError=localErr.Error() }
	home,homeErr:=os.UserHomeDir()
	found:=map[string]bool{}
	if homeErr!=nil {result.LocalProfiles=localProvisioningInventory{Error:"无法确定本机用户目录"}} else {
		scanCtx,scanCancel:=context.WithTimeout(ctx,18*time.Second)
		found,result.LocalProfiles=scanLocalProvisioning(scanCtx,home,binding.TeamID,time.Now())
		scanCancel()
	}
	for i:=range result.Profiles.Assets{
		p:=&result.Profiles.Assets[i]
		p.LocalInstall="unknown"
		if found[strings.ToUpper(p.UUID)] {p.LocalInstall="installed"} else if result.LocalProfiles.Complete {p.LocalInstall="not_installed"}
	}
	respond(w,http.StatusOK,result)
}
