package web

import (
	"strings"
	"testing"
)

func TestProjectGitManagementUI(t *testing.T) {
	checks := map[string][]string{
		"index.html":       {"data-global-view=\"project-git\" data-admin hidden", "data-view-panel=\"project-git\" data-admin-view hidden", "id=\"project-git-refresh\""},
		"app.js":           {"./js/project-git.js", "initProjectGit"},
		"js/navigation.js": {"'project-git'"}, "js/router.js": {"'project-git'"},
		"js/project-git.js": {"Git-only 项目", "发布构建工作树", "固定提交（Detached HEAD）", "v.expected_branch&&v.branch&&v.branch!==v.expected_branch", "开发源码工作树", "仅为提交图关系，不代表审核通过或允许合并", "/git/refresh", "远程信息已过期", "escapeHTML", "admin-cleared", "setInterval(()=>{if(!state.admin"},
		"project-git.css":   {"@media(max-width:900px)", "minmax(0,1fr)", "data-theme=\"dark\""},
	}
	for f, markers := range checks {
		b, e := Files.ReadFile(f)
		if e != nil {
			t.Fatal(e)
		}
		for _, m := range markers {
			if !strings.Contains(string(b), m) {
				t.Fatalf("%s missing %s", f, m)
			}
		}
	}
}
