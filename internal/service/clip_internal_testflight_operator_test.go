//go:build clip_internal_testflight_operator

package service

import (
 "context"
 "encoding/json"
 "fmt"
 "io"
 "net/url"
 "os"
 "os/exec"
 "path/filepath"
 "strings"
 "testing"
 "time"
)

const clipInternalSource="d44d621a2497a0e3580ec7a04246d64cbc5c3084"

func TestClipInternalTestFlightArchive(t *testing.T) {
 platform:=os.Getenv("ILS_CLIP_INTERNAL_ARCHIVE")
 if platform!="ios"&&platform!="macos"{t.Skip("explicit owner-authorized platform required")}
 root,e:=filepath.Abs("../..");if e!=nil{t.Fatal("workspace unavailable")}
 checkout:=filepath.Join(filepath.Dir(root),"ioant-Clip")
 run:=func(args ...string)string{
  cmd:=exec.Command(args[0],args[1:]...);cmd.Dir=checkout
  raw,e:=cmd.Output();if e!=nil{t.Fatal("local preflight command failed")};return strings.TrimSpace(string(raw))
 }
 if run("git","rev-parse","HEAD")!=clipInternalSource||run("git","status","--porcelain")!=""{t.Fatal("exact clean Clip source required")}
 // Confirm Xcode's actual local export capability before incurring build cost.
 help,_:=exec.Command("/usr/bin/xcodebuild","-help").CombinedOutput()
 if !strings.Contains(string(help),"testFlightInternalTestingOnly"){t.Fatal("installed Xcode lacks internal-only export flag")}
 a:=&App{data:filepath.Join(root,".localservice")}
 cfg,e:=a.readAppStoreConnectConfig();if e!=nil||cfg.IssuerID==""{t.Fatal("Team API key for upload unavailable")}
 ctx,cancel:=context.WithTimeout(context.Background(),90*time.Second);defer cancel()
 var apps ascListResponse
 if ascGET(ctx,cfg,"/v1/apps",url.Values{"filter[bundleId]":{"com.ioant.clip"},"limit":{"2"}},&apps)!=nil||len(apps.Data)!=1||apps.Data[0].ID!="6843369159"{t.Fatal("exact Clip ASC app not confirmed")}
 build,applePlatform:="604","IOS"
 if platform=="macos"{t.Fatal("Mac export permission diagnosis pending; no new upload or archive")}
 var existing ascListResponse
 if ascGET(ctx,cfg,"/v1/builds",url.Values{"filter[app]":{"6843369159"},"filter[version]":{build},"limit":{"2"}},&existing)!=nil||len(existing.Data)!=0{t.Fatal("build number collision or unavailable build inventory")}
 if ascGET(ctx,cfg,"/v1/apps/6843369159/buildUploads",url.Values{"filter[cfBundleShortVersionString]":{"1.0.0"},"filter[cfBundleVersion]":{build},"filter[platform]":{applePlatform},"limit":{"10"}},&existing)!=nil||len(existing.Data)!=0{t.Fatal("upload number collision or unavailable upload inventory")}
 fmt.Printf("CLIP_INTERNAL_ASC_PREFLIGHT_PASS %s build=%s Team key configured\n",platform,build)
 raw,e:=os.ReadFile(filepath.Join(checkout,".ils","project.json"));if e!=nil{t.Fatal("manifest unavailable")}
 profiles,e:=profilesFromProjectManifest(raw,"ioant-clip");if e!=nil{t.Fatal(e)}
 var p ReleaseProfile
 for _,v:=range profiles{if v.ID==platform+"-appstore-commerce"{p=v.ReleaseProfile}}
 if !isStoreCommerceProfile(p)||p.AppleTeamID!="64RS366WKG"{t.Fatal("existing signing declaration unavailable")}
 signCtx,stop:=context.WithTimeout(context.Background(),180*time.Second);defer stop()
 id,e:=a.resolveDeclaredStoreCandidateSigning(signCtx,checkout,"ioant-clip",p);if e!=nil{t.Fatal("exact signing selection failed")}
 if e=runDeclaredSigningGate(signCtx,checkout,"ioant-clip",p,&id,io.Discard,a.evaluateProjectSigning);e!=nil{t.Fatal("declared signing gate failed")}
 home,e:=os.UserHomeDir();if e!=nil{t.Fatal("home unavailable")}
 base:=filepath.Join(home,"Library","Caches","ioant-Clip-InternalTestFlight")
 if e=os.MkdirAll(base,0700);e!=nil{t.Fatal("output parent unavailable")}
 out:=filepath.Join(base,platform+"-"+clipInternalSource[:7]+"-"+build)
 if e=os.Mkdir(out,0700);e!=nil{t.Fatal("output exists or inaccessible; never replay")}
 fmt.Printf("CLIP_INTERNAL_ARCHIVE_OUTPUT %s\n",out)
 env:=storeCandidateEnv(os.Environ())
 env=append(env,"ILS_PROJECT_ID=ioant-clip","ILS_PLATFORM="+platform,"ILS_ARCHITECTURE=arm64","ILS_VARIANT=internal-testflight","ILS_LANE="+platform+"-appstore","ILS_ENVIRONMENT=Production","ILS_OUTPUT_DIR="+out,"ILS_GIT_COMMIT="+clipInternalSource,"ILS_APPLE_TEAM_ID=64RS366WKG","ILS_APPLE_SIGNING_IDENTITY="+id.Identity,"ILS_APPLE_SIGNING_FINGERPRINT="+id.Hash,"ILS_BUILD_NUMBER="+build,"ILS_VERSION=1.0.0","CLIP_INTERNAL_TESTFLIGHT_BUILD=1")
 cmd:=exec.Command("/bin/bash","scripts/ils-build-store-candidate.sh",platform+"-appstore","--testflight-internal")
 cmd.Dir=checkout;cmd.Env=env;cmd.Stdout=os.Stdout;cmd.Stderr=os.Stderr
 if cmd.Run()!=nil{t.Fatal("archive failed; preserve output; no upload")}
 var receipt struct {Status string `json:"status"`; Platform string `json:"platform"`; Build string `json:"build"`; Source string `json:"source"`; Internal bool `json:"internal_only"`; Public *bool `json:"public_release_allowed"`}
 raw,e=os.ReadFile(filepath.Join(out,"internal-testflight-archive.json"));if e!=nil||json.Unmarshal(raw,&receipt)!=nil||receipt.Status!="archive-verified"||receipt.Platform!=platform||receipt.Build!=build||receipt.Source!=clipInternalSource||!receipt.Internal||receipt.Public==nil||*receipt.Public{t.Fatal("archive receipt mismatch")}
 fmt.Printf("ILS_CLIP_INTERNAL_ARCHIVE_READY %s build=%s; upload separate\n",platform,build)
}
