//go:build clip_store_profile_gate
package service
import("context";"os";"path/filepath";"testing";"fmt";"time";"io")
func TestClipDeclaredStoreProfiles(t *testing.T){
 if os.Getenv("ILS_CLIP_DECLARED_STORE_GATE")!="1"{t.Skip("explicit read-only preflight")}
 root,e:=filepath.Abs("../..");if e!=nil{t.Fatal(e)}
 checkout:=filepath.Join(filepath.Dir(root),"ioant-Clip")
 raw,e:=os.ReadFile(filepath.Join(checkout,".ils","project.json"));if e!=nil{t.Fatal(e)}
 profiles,e:=profilesFromProjectManifest(raw,"ioant-clip");if e!=nil{t.Fatal(e)}
 a:=&App{data:filepath.Join(root,".localservice")}
 count:=0
 for _,entry:=range profiles{
  p:=entry.ReleaseProfile
  if !isStoreCommerceProfile(p){continue}
  count++
  ctx,cancel:=context.WithTimeout(context.Background(),170*time.Second)
  id,e:=a.resolveDeclaredStoreCandidateSigning(ctx,checkout,"ioant-clip",p)
  if e!=nil{cancel();t.Fatalf("%s selection: %v",p.ID,e)}
  e=runDeclaredSigningGate(ctx,checkout,"ioant-clip",p,&id,io.Discard,a.evaluateProjectSigning)
  cancel();if e!=nil{t.Fatalf("%s gate: %v",p.ID,e)}
  fmt.Printf("CLIP_DECLARED_STORE_GATE_VERIFIED %s all 3 targets, exact certificate fingerprint, read-only\n",p.ID)
 }
 if count!=2{t.Fatal("expected two commerce-validation profiles")}
}
