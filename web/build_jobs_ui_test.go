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
	for _, required := range []string{"if(release.install_url)", "安装到 iPhone / iPad", "release.install_url?'secondary'", "尚无可用 HTTPS 安装链接", "分发描述文件已过期或有效期未知"} {
		if !strings.Contains(string(ui), required) { t.Fatalf("shared release actions missing %q", required) }
	}
}
