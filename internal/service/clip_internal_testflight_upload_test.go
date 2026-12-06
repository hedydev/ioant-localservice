//go:build clip_internal_testflight_operator

package service

import (
 "context"
 "crypto/sha256"
 "encoding/hex"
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

func TestClipInternalTestFlightUpload(t *testing.T){
 platform:=os.Getenv("ILS_CLIP_INTERNAL_UPLOAD")
 if platform!="ios"&&platform!="macos"{t.Skip("explicit authorized upload platform required")}
 root,e:=filepath.Abs("../..");if e!=nil{t.Fatal("workspace unavailable")}
 checkout:=filepath.Join(filepath.Dir(root),"ioant-Clip")
 run:=func(args ...string)[]byte{cmd:=exec.Command(args[0],args[1:]...);cmd.Dir=checkout;raw,e:=cmd.Output();if e!=nil{t.Fatal("local read-only preflight failed")};return raw}
 if strings.TrimSpace(string(run("git","rev-parse","HEAD")))!=clipInternalSource||strings.TrimSpace(string(run("git","status","--porcelain")))!=""{t.Fatal("exact clean Clip source required")}
 build,applePlatform:="605","IOS"
 if platform=="macos"{t.Fatal("Mac export permission diagnosis pending; no new upload or archive")}
 home,e:=os.UserHomeDir();if e!=nil{t.Fatal("home unavailable")}
 out:=filepath.Join(home,"Library","Caches","ioant-Clip-InternalTestFlight",platform+"-"+clipInternalSource[:7]+"-"+build)
 archive:=filepath.Join(out,"Clip.xcarchive")
 options:=filepath.Join(out,"InternalTestFlightOptions.plist")
 for _,name:=range []string{"commerce-validation-result.json","ils-result.json","internal-testflight-upload-attempt.json","internal-testflight-upload-result.json"}{
  if _,e=os.Lstat(filepath.Join(out,name));!os.IsNotExist(e){t.Fatal("prior attempt or forbidden receipt exists; no upload")}
 }
 var receipt struct {Status string `json:"status"`; Platform string `json:"platform"`; Build string `json:"build"`; Version string `json:"version"`; Source string `json:"source"`; Internal bool `json:"internal_only"`; Public *bool `json:"public_release_allowed"`; Bundle string `json:"bundle_id"`; Product string `json:"store_product_id"`; Environment string `json:"environment"`; Archive string `json:"archive"`; OptionsHash string `json:"options_sha256"`; ExecutableHash string `json:"executable_sha256"`}
 raw,e:=os.ReadFile(filepath.Join(out,"internal-testflight-archive.json"));if e!=nil||json.Unmarshal(raw,&receipt)!=nil||receipt.Status!="archive-verified"||receipt.Platform!=platform||receipt.Version!="1.0.0"||receipt.Build!=build||receipt.Source!=clipInternalSource||receipt.Bundle!="com.ioant.clip"||receipt.Product!="com.ioant.clip.pro.lifetime"||receipt.Environment!="Production"||receipt.Archive!=archive||!receipt.Internal||receipt.Public==nil||*receipt.Public{t.Fatal("exact verified internal-only archive receipt required")}
 hash:=func(path string)string{f,e:=os.Open(path);if e!=nil{t.Fatal("file missing")};defer f.Close();h:=sha256.New();if _,e=io.Copy(h,f);e!=nil{t.Fatal("hash failed")};return hex.EncodeToString(h.Sum(nil))}
 if hash(options)!=receipt.OptionsHash{t.Fatal("options modified")}
 var opt map[string]any
 if json.Unmarshal(run("/usr/bin/plutil","-convert","json","-o","-",options),&opt)!=nil||opt["method"]!="app-store-connect"||opt["destination"]!="upload"||opt["testFlightInternalTestingOnly"]!=true||opt["teamID"]!="64RS366WKG"||opt["iCloudContainerEnvironment"]!="Production"||opt["manageAppVersionAndBuildNumber"]!=false||opt["signingStyle"]!="manual"{t.Fatal("internal-only options not confirmed")}
 app:=strings.TrimSpace(string(run("/usr/bin/python3","scripts/store_signing_preflight.py","--find-app",filepath.Join(archive,"Products"),"--platform",platform)))
 if !strings.HasPrefix(app,archive+string(os.PathSeparator)){t.Fatal("app outside archive")}
 base:=app;if platform=="macos"{base=filepath.Join(app,"Contents")}
 var info map[string]any
 if json.Unmarshal(run("/usr/bin/plutil","-convert","json","-o","-",filepath.Join(base,"Info.plist")),&info)!=nil||info["CFBundleIdentifier"]!=receipt.Bundle||info["CFBundleVersion"]!=build||info["CFBundleShortVersionString"]!="1.0.0"||info["ClipStoreProductID"]!=receipt.Product{t.Fatal("archive identity mismatch")}
 exe,ok:=info["CFBundleExecutable"].(string);if !ok||filepath.Base(exe)!=exe{t.Fatal("invalid executable")}
 exeBase:=base;if platform=="macos"{exeBase=filepath.Join(base,"MacOS")}
 if hash(filepath.Join(exeBase,exe))!=receipt.ExecutableHash{t.Fatal("archive executable changed")}
 plan:=filepath.Join(out,"StoreSigningPlan.json")
 var signing struct{Identity string `json:"identity"`;Team string `json:"team"`;Platform string `json:"platform"`}
 raw,e=os.ReadFile(plan);if e!=nil||json.Unmarshal(raw,&signing)!=nil||signing.Team!="64RS366WKG"||signing.Platform!=platform||signing.Identity==""{t.Fatal("signing plan mismatch")}
 cmd:=exec.Command("/usr/bin/python3","scripts/ils-verify-package.py",platform+"-appstore",app,"64RS366WKG","1.0.0",build,signing.Identity,plan,"--commerce-validation")
 cmd.Dir=checkout;cmd.Env=append(os.Environ(),"PYTHONDONTWRITEBYTECODE=1");cmd.Stdout=os.Stdout;cmd.Stderr=os.Stderr
 if cmd.Run()!=nil{t.Fatal("signature and exact archive re-verification failed")}
 a:=&App{data:filepath.Join(root,".localservice")}
 cfg,e:=a.readAppStoreConnectConfig();if e!=nil||cfg.IssuerID==""{t.Fatal("existing Team key unavailable")}
 ctx,cancel:=context.WithTimeout(context.Background(),90*time.Second);defer cancel()
 var rows ascListResponse
 if ascGET(ctx,cfg,"/v1/apps",url.Values{"filter[bundleId]":{"com.ioant.clip"},"limit":{"2"}},&rows)!=nil||len(rows.Data)!=1||rows.Data[0].ID!="6843369159"{t.Fatal("exact app identity not confirmed")}
 if ascGET(ctx,cfg,"/v1/builds",url.Values{"filter[app]":{"6843369159"},"filter[version]":{build},"limit":{"2"}},&rows)!=nil||len(rows.Data)!=0{t.Fatal("build exists or inventory failed; no repeat")}
 q:=url.Values{"filter[cfBundleShortVersionString]":{"1.0.0"},"filter[cfBundleVersion]":{build},"filter[platform]":{applePlatform},"limit":{"10"}}
 if ascGET(ctx,cfg,"/v1/apps/6843369159/buildUploads",q,&rows)!=nil||len(rows.Data)!=0{t.Fatal("prior upload exists or inventory failed; no repeat")}
 // Exclusive durable intent BEFORE submission. Never retry an uncertain attempt.
 attempt:=filepath.Join(out,"internal-testflight-upload-attempt.json")
 f,e:=os.OpenFile(attempt,os.O_CREATE|os.O_EXCL|os.O_WRONLY,0600);if e!=nil{t.Fatal("attempt already exists")}
 if json.NewEncoder(f).Encode(map[string]any{"platform":platform,"build":build,"internal_only":true,"source":clipInternalSource})!=nil||f.Sync()!=nil||f.Close()!=nil{t.Fatal("cannot persist intent")}
 log,e:=os.OpenFile(filepath.Join(out,"internal-testflight-upload.log"),os.O_CREATE|os.O_EXCL|os.O_WRONLY,0600);if e!=nil{t.Fatal("upload log exists")}
 fmt.Printf("CLIP_INTERNAL_UPLOAD_BEGIN %s build=%s\n",platform,build)
 // Existing manual profiles; no automatic provisioning changes. Key stays local.
 uploadCtx,stop:=context.WithTimeout(context.Background(),12*time.Minute);defer stop()
 cmd=exec.CommandContext(uploadCtx,"/usr/bin/xcodebuild","-exportArchive","-archivePath",archive,"-exportPath",filepath.Join(out,"internal-upload"),"-exportOptionsPlist",options,"-authenticationKeyPath",cfg.PrivateKeyPath,"-authenticationKeyID",cfg.KeyID,"-authenticationKeyIssuerID",cfg.IssuerID)
 cmd.Dir=checkout;cmd.Stdout=log;cmd.Stderr=log
 err:=cmd.Run();log.Close()
 // Reconcile Apple readback independently, even if Xcode exits nonzero.
 readCtx,done:=context.WithTimeout(context.Background(),60*time.Second);defer done()
 rows=ascListResponse{}
 readErr:=ascGET(readCtx,cfg,"/v1/apps/6843369159/buildUploads",q,&rows)
 states:=[]string{}
 if readErr==nil{for _,item:=range rows.Data{var a ascBuildUploadAttributes;if json.Unmarshal(item.Attributes,&a)==nil&&a.CFBundleVersion==build&&a.CFBundleShortVersionString=="1.0.0"&&a.Platform==applePlatform{states=append(states,a.State.State)}}}
 result:=map[string]any{"platform":platform,"build":build,"internal_only_requested":true,"xcode_exit_success":err==nil,"apple_upload_states":states,"apple_readback_succeeded":readErr==nil}
 rf,e:=os.OpenFile(filepath.Join(out,"internal-testflight-upload-result.json"),os.O_CREATE|os.O_EXCL|os.O_WRONLY,0600);if e!=nil{t.Fatal("upload outcome unverified; reconcile")}
 if json.NewEncoder(rf).Encode(result)!=nil||rf.Close()!=nil{t.Fatal("outcome not persisted; reconcile")}
 raw,_=json.Marshal(result);fmt.Printf("CLIP_INTERNAL_UPLOAD_RESULT %s\n",raw)
 if err!=nil||len(states)!=1||(states[0]!="PROCESSING"&&states[0]!="COMPLETE"){t.Fatal("Apple upload not confirmed; preserve exact attempt and inspect, no repeat")}
}
