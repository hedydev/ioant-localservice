package web

import (
	"strings"
	"testing"
)

func TestBuildJobsPollingUXContract(t *testing.T) {
	jsRaw, err := Files.ReadFile("js/build-jobs.js")
	if err != nil {
		t.Fatal(err)
	}
	js := string(jsRaw)
	for _, required := range []string{
		"container.insertBefore(article,currentAtIndex)",
		"window.scrollTo(pageX,pageY)",
		"text.startsWith(previous)",
		"const scrollTop=element.scrollTop",
		"element.scrollTop=Math.min(scrollTop,maxScroll)",
		"buildState.followLog=false",
		"pipeline-flow",
		"fill.animate(",
	} {
		if !strings.Contains(js, required) {
			t.Fatalf("build-jobs.js missing UX guard %q", required)
		}
	}
	for _, forbidden := range []string{
		"container.appendChild(article);",
		"element.scrollTop=element.scrollHeight",
		"buildState.followLog=true",
	} {
		if strings.Contains(js, forbidden) {
			t.Fatalf("build polling contains forbidden auto-scroll/reappend behavior %q", forbidden)
		}
	}

	cssRaw, err := Files.ReadFile("build-jobs.css")
	if err != nil {
		t.Fatal(err)
	}
	css := string(cssRaw)
	for _, required := range []string{
		"overflow-anchor: none",
		".job-progress-track",
		".job-progress-shine",
		"ils-build-progress-indeterminate",
		"ils-build-stage-pulse",
		"ils-build-running-edge",
	} {
		if !strings.Contains(css, required) {
			t.Fatalf("build-jobs.css missing %q", required)
		}
	}
}

func TestBuildJobsReuseReleaseInstallActions(t *testing.T) {
	jobs, err := Files.ReadFile("js/build-jobs.js")
	if err != nil { t.Fatal(err) }
	if !strings.Contains(string(jobs), "return releaseActionsView(release);") {
		t.Fatal("build job must use the shared release actions, including iOS OTA install")
	}
	ui, err := Files.ReadFile("js/release-ui.js")
	if err != nil { t.Fatal(err) }
	for _, required := range []string{
		"if(release.install_url)",
		"直接安装到 iPhone / iPad",
		"复制直装链接",
		"data-copy-install-url",
		"writeText(url)",
		"请在 iPhone / iPad 的 Safari 中打开",
		"Mac 浏览器不能直接安装到手机",
		"下载 IPA（备用）",
		"release.install_url?'secondary'",
		"尚无可用 HTTPS 安装链接",
		"分发描述文件已过期或有效期未知",
	} {
		if !strings.Contains(string(ui), required) {
			t.Fatalf("shared release actions missing %q", required)
		}
	}
	for path, required := range map[string][]string{
		"js/releases.js": {"copyInstallURL(button)", "handleCopyInstall(event)"},
		"js/build-jobs.js": {"copyInstallURL(copyInstallButton)"},
	} {
		raw, err := Files.ReadFile(path)
		if err != nil { t.Fatal(err) }
		for _, item := range required {
			if !strings.Contains(string(raw), item) {
				t.Fatalf("%s missing install handoff handler %q", path, item)
			}
		}
	}
	cssRaw, err := Files.ReadFile("release-cards.css")
	if err != nil { t.Fatal(err) }
	for _, required := range []string{"button.download", ".release-install-guidance"} {
		if !strings.Contains(string(cssRaw), required) {
			t.Fatalf("release-cards.css missing %q", required)
		}
	}
}
