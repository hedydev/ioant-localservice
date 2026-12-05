//go:build clip_private_commerce_receipts

package service

import("os";"path/filepath";"testing";"fmt")
func TestClipExistingPrivateCommerceReceipts(t *testing.T){
 if os.Getenv("ILS_CLIP_EXISTING_RECEIPTS")!="1"{t.Skip("explicit read-only acceptance")}
 home,err:=os.UserHomeDir();if err!=nil{t.Fatal("home unavailable")}
 for _,x:=range []struct{platform,dir,hash string}{
 {"ios","ios-b1fa6bf7-hf5f1abt","f1b65d3f2da43acad27f4d06de1455aaaee2c976b744cfb5614ef5fc19d4ed60"},
 {"macos","macos-b1fa6bf7-eaezoy_b","e392f99c17f49baa131388aa931fdb7552c732c6518c71ff7582802eed60c67a"},
 }{
  p:=ReleaseProfile{Platform:x.platform,Architecture:"arm64",Lane:x.platform+"-appstore",Environment:"Production",ResultContract:"ils-result-v1",Variant:"commerce-validation"}
  out:=filepath.Join(home,"Library","Caches","ioant-Clip-CommerceValidation",x.dir)
  r,e:=readProfileBuildResult(p,out);if e!=nil{t.Fatal(e)}
  if r.Version!="1.0.0"||r.Build!="490"||r.BundleID!="com.ioant.clip"||r.StoreProductID!="com.ioant.clip.pro.lifetime"||r.SHA256!=x.hash{t.Fatal("receipt differs from verified build")}
  if _,e=validateContractResult(p,r,out);e!=nil{t.Fatal(e)}
  fmt.Printf("ILS_CLIP_PRIVATE_RECEIPT_VERIFIED %s %s build=%s SHA256=%s publication_allowed=false\n",x.platform,r.Version,r.Build,r.SHA256)
 }
}
