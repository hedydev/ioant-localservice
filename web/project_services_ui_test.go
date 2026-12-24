package web

import (
	"strings"
	"testing"
)

func TestProjectServiceManagementUI(t *testing.T) {
	checks := map[string][]string{
		"index.html":             {"data-global-view=\"project-services\" data-admin hidden", "data-view-panel=\"project-services\" data-admin-view hidden", "id=\"project-services-refresh\"", "id=\"project-services-list\""},
		"app.js":                 {"./js/project-services.js", "initProjectServices"},
		"js/navigation.js":       {"'project-services'", "if(adminViews.has(view)&&!state.admin)view='overview'"},
		"js/project-services.js": {"api('/api/project-services'", "expected_revision:revision", "await confirmAction(", "service?.actions?.includes(action)", "if(!document.hidden&&state.admin&&state.view==='project-services')", "snapshot=null", "escapeHTML(s.name)", "仅查看", "无登记服务 · 不代表该项目没有运行进程", "端口可达 · 归属未核实"},
		"project-services.css":   {"@media(max-width:900px)", "minmax(0,1fr)", "data-theme=\"dark\""},
	}
	for file, markers := range checks {
		raw, err := Files.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, marker := range markers {
			if !strings.Contains(string(raw), marker) {
				t.Fatalf("%s missing %q", file, marker)
			}
		}
	}
}
