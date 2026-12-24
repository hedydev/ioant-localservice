package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
)

var serviceFixtureSHA = strings.Repeat("a", 64)

func fixtureProjectService() projectServiceEntry {
	return projectServiceEntry{ID: "fixture-service", ProjectID: "fixture", Name: "Fixture service", Kind: "launchd",
		Label: "com.ioant.fixture", AllowControl: true, PlistSHA256: serviceFixtureSHA, Ports: []int{9876}}
}

func TestProjectServiceRegistryValidation(t *testing.T) {
	projectIDs := map[string]bool{"fixture": true}
	validEntry := fixtureProjectService()
	cases := []struct {
		name  string
		edit  func(*projectServiceConfig)
		valid bool
	}{
		{"explicitly pinned service", func(*projectServiceConfig) {}, true},
		{"unknown project", func(c *projectServiceConfig) { c.Services[0].ProjectID = "other" }, false},
		{"duplicate service", func(c *projectServiceConfig) { c.Services = append(c.Services, c.Services[0]) }, false},
		{"duplicate label", func(c *projectServiceConfig) {
			x := c.Services[0]
			x.ID = "another"
			c.Services = append(c.Services, x)
		}, false},
		{"unknown type", func(c *projectServiceConfig) { c.Services[0].Kind = "shell" }, false},
		{"unapproved label", func(c *projectServiceConfig) { c.Services[0].Label = "com.apple.somejob" }, false},
		{"self control", func(c *projectServiceConfig) { c.Services[0].Label = "com.ioant.localservice" }, false},
		{"path traversal", func(c *projectServiceConfig) { c.Services[0].Label = "com.ioant../foo" }, false},
		{"process hash on launchd", func(c *projectServiceConfig) { c.Services[0].ProcessSHA256 = serviceFixtureSHA }, false},
		{"control without SHA", func(c *projectServiceConfig) { c.Services[0].PlistSHA256 = "" }, false},
		{"observe launchd without control", func(c *projectServiceConfig) { c.Services[0].AllowControl = false; c.Services[0].PlistSHA256 = "" }, true},
		{"bad port", func(c *projectServiceConfig) { c.Services[0].Ports = []int{0} }, false},
		{"duplicate port", func(c *projectServiceConfig) { c.Services[0].Ports = []int{9876, 9876} }, false},
		{"port-only control", func(c *projectServiceConfig) { c.Services[0].Kind = "observe" }, false},
		{"readonly port observation", func(c *projectServiceConfig) {
			c.Services[0].Kind = "observe"
			c.Services[0].Label = ""
			c.Services[0].AllowControl = false
			c.Services[0].PlistSHA256 = ""
		}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := projectServiceConfig{Version: 1, Services: []projectServiceEntry{validEntry}}
			tc.edit(&cfg)
			raw, _ := json.Marshal(cfg)
			_, err := decodeProjectServices(raw, projectIDs)
			if (err == nil) != tc.valid {
				t.Fatalf("valid=%v: %v", tc.valid, err)
			}
		})
	}
	raw, _ := json.Marshal(projectServiceConfig{Version: 1, Services: []projectServiceEntry{validEntry}})
	extra := strings.Replace(string(raw), `"ports":`, `"command":"touch /tmp/unexpected","ports":`, 1)
	if _, err := decodeProjectServices([]byte(extra), projectIDs); err == nil {
		t.Fatal("arbitrary command field accepted")
	}
	if _, err := decodeProjectServices(append(raw, []byte(" {}")...), projectIDs); err == nil {
		t.Fatal("trailing JSON accepted")
	}
}

func TestProjectServiceOwnerFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "registry")
	if err := os.WriteFile(path, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readOwnerFile(path, 10, true); err != nil {
		t.Fatal(err)
	}
	if _, err := readOwnerFile(path, 1, true); err == nil {
		t.Fatal("oversize accepted")
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	if _, err := readOwnerFile(link, 10, true); err == nil {
		t.Fatal("symlink accepted")
	}
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := readOwnerFile(path, 10, true); err == nil {
		t.Fatal("non-private registry accepted")
	}
	if _, err := readOwnerFile(path, 10, false); err != nil {
		t.Fatal(err)
	}
}

func TestProjectServicePrintParsesTopLevelOnly(t *testing.T) {
	path, kind, state, pid := parseProjectServicePrint("gui/501/com.ioant.fixture = {\n\tpath = /Users/test/Library/LaunchAgents/com.ioant.fixture.plist\n\ttype = LaunchAgent\n\tstate = running\n\tpid = 123\n\tenvironment = {\n\t\tpid = 999\n\t\tstate = fake\n\t}\n}")
	if path != "/Users/test/Library/LaunchAgents/com.ioant.fixture.plist" || kind != "LaunchAgent" || state != "running" || pid != 123 {
		t.Fatalf("bad identity: %q %q %q %d", path, kind, state, pid)
	}
}

func TestProjectServiceReadOnlyProcessHash(t *testing.T) {
	command := "/opt/fixture/bin/node /local/fixture/main.mjs"
	digest := sha256.Sum256([]byte(command))
	pinned := hex.EncodeToString(digest[:])
	entry := projectServiceEntry{ID: "observed", ProjectID: "fixture", Name: "Observed", Kind: "observe", ProcessSHA256: pinned, Ports: []int{9876}}
	raw, _ := json.Marshal(projectServiceConfig{Version: 1, Services: []projectServiceEntry{entry}})
	if _, err := decodeProjectServices(raw, map[string]bool{"fixture": true}); err != nil {
		t.Fatal(err)
	}
	if !projectServiceMatchesProcess(" 501   "+command+"\n", 501, pinned) {
		t.Fatal("valid owner/hash rejected")
	}
	if projectServiceMatchesProcess("502 "+command, 501, pinned) || projectServiceMatchesProcess("501 "+command+" --other", 501, pinned) {
		t.Fatal("wrong process identity accepted")
	}
	o := projectServiceObservation{status: "running", identity: "process_verified", pid: 123, digest: pinned, ports: []projectServicePort{{Port: 9876, Status: "owned_listener"}}}
	view := newProjectServiceView(entry, o)
	if view.Health != "listener_verified" || len(view.Actions) != 0 {
		t.Fatalf("read-only PID must never be controlled: %+v", view)
	}
}
func TestProjectServiceUnownedPortIsNotHealthOrControl(t *testing.T) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	port := listener.Addr().(*net.TCPAddr).Port
	entry := projectServiceEntry{ID: "observe", ProjectID: "fixture", Name: "Port", Kind: "observe", Ports: []int{port}}
	o := macProjectServiceRuntime{}.observe(context.Background(), entry)
	view := newProjectServiceView(entry, o)
	if view.Status != "observed" || view.Identity != "port_only" || view.Health != "reachable_unverified" || len(view.Actions) != 0 || view.PID != 0 {
		t.Fatalf("port observation overclaims identity: %+v", view)
	}
	controlled := fixtureProjectService()
	blocked := projectServiceObservation{status: "stopped", identity: "verified", digest: serviceFixtureSHA, ports: []projectServicePort{{Port: port, Status: "reachable_unverified"}}}
	if len(projectServiceActions(controlled, blocked)) != 0 {
		t.Fatal("known port conflict allowed start")
	}
}

type fixtureServiceRuntime struct {
	mu        sync.Mutex
	o         projectServiceObservation
	calls     int
	noReceipt bool
}

func (f *fixtureServiceRuntime) observe(_ context.Context, _ projectServiceEntry) projectServiceObservation {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.o
}
func (f *fixtureServiceRuntime) control(_ context.Context, _ projectServiceEntry, _ projectServiceObservation, action string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.noReceipt {
		return nil
	}
	switch action {
	case "stop":
		f.o.loaded = false
		f.o.pid = 0
		f.o.status = "stopped"
		f.o.ports = []projectServicePort{{Port: 9876, Status: "unreachable"}}
	case "start":
		f.o.loaded = true
		f.o.pid = 123
		f.o.status = "running"
		f.o.ports = []projectServicePort{{Port: 9876, Status: "owned_listener"}}
	case "restart":
		f.o.pid++
	}
	return nil
}
func newFixtureProjectServices(t *testing.T) (*App, *fixtureServiceRuntime) {
	t.Helper()
	rt := &fixtureServiceRuntime{o: projectServiceObservation{path: "fixture", digest: serviceFixtureSHA, identity: "verified", loaded: true, pid: 123, status: "running", ports: []projectServicePort{{Port: 9876, Status: "owned_listener"}}}}
	a := &App{data: t.TempDir(), token: strings.Repeat("t", 64), static: fstest.MapFS{}, state: state{Projects: []Project{{ID: "fixture", Name: "Fixture"}, {ID: "no-service", Name: "No service"}}}, projectRuntime: rt}
	return a, rt
}
func setFixtureProjectServiceRegistry(t *testing.T, a *App, item projectServiceEntry) {
	t.Helper()
	cfg := projectServiceConfig{Version: 1, Services: []projectServiceEntry{item}}
	raw, _ := json.Marshal(cfg)
	if err := os.WriteFile(filepath.Join(a.data, projectServicesFile), raw, 0600); err != nil {
		t.Fatal(err)
	}
}
func projectServiceRequest(t *testing.T, a *App, method, path, body string, auth bool) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if auth {
		req.Header.Set("Authorization", "Bearer "+a.token)
	}
	rec := httptest.NewRecorder()
	a.HandlerV2().ServeHTTP(rec, req)
	return rec
}
func readFixtureService(t *testing.T, a *App) projectServiceView {
	t.Helper()
	rec := projectServiceRequest(t, a, http.MethodGet, "/api/project-services", "", true)
	if rec.Code != 200 {
		t.Fatalf("inventory failed %d %s", rec.Code, rec.Body)
	}
	var inv projectServiceInventory
	if err := json.Unmarshal(rec.Body.Bytes(), &inv); err != nil {
		t.Fatal(err)
	}
	if !inv.Configured || len(inv.Projects) != 2 || len(inv.Projects[0].Services) != 1 || len(inv.Projects[1].Services) != 0 {
		t.Fatalf("groups incorrect: %+v", inv)
	}
	return inv.Projects[0].Services[0]
}
func requestFixtureControl(t *testing.T, a *App, project, action, rev string, auth bool) *httptest.ResponseRecorder {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"action": action, "expected_revision": rev})
	return projectServiceRequest(t, a, http.MethodPost, "/api/projects/"+project+"/services/fixture-service/control", string(body), auth)
}

func TestProjectServiceRoutesAuthenticationAndControls(t *testing.T) {
	a, rt := newFixtureProjectServices(t)
	if rec := projectServiceRequest(t, a, http.MethodGet, "/api/project-services", "", false); rec.Code != 401 {
		t.Fatalf("guest got %d", rec.Code)
	}
	rec := projectServiceRequest(t, a, http.MethodGet, "/api/project-services", "", true)
	var empty projectServiceInventory
	if err := json.Unmarshal(rec.Body.Bytes(), &empty); err != nil || empty.Configured || len(empty.Projects) != 2 {
		t.Fatalf("missing registry does not preserve projects: %s", rec.Body)
	}
	setFixtureProjectServiceRegistry(t, a, fixtureProjectService())
	initial := readFixtureService(t, a)
	if initial.Status != "running" || initial.Health != "listener_verified" || len(initial.Actions) != 2 || initial.PID != 123 {
		t.Fatalf("bad view: %+v", initial)
	}
	if requestFixtureControl(t, a, "fixture", "stop", initial.Revision, false).Code != 401 {
		t.Fatal("guest can stop")
	}
	if requestFixtureControl(t, a, "no-service", "stop", initial.Revision, true).Code != 404 {
		t.Fatal("cross-project service control accepted")
	}
	if requestFixtureControl(t, a, "fixture", "start", initial.Revision, true).Code != 409 {
		t.Fatal("start while already running accepted")
	}
	if requestFixtureControl(t, a, "fixture", "stop", strings.Repeat("b", 64), true).Code != 409 {
		t.Fatal("stale revision accepted")
	}
	if rt.calls != 0 {
		t.Fatalf("unauthorized runtime actions %d", rt.calls)
	}
	// Strict body and same-origin mutating route.
	if r := projectServiceRequest(t, a, http.MethodPost, "/api/projects/fixture/services/fixture-service/control", `{"action":"stop","command":"shell","expected_revision":"`+initial.Revision+`"}`, true); r.Code != 400 {
		t.Fatal("arbitrary command accepted")
	}
	req := httptest.NewRequest(http.MethodPost, "http://localhost/api/projects/fixture/services/fixture-service/control", strings.NewReader(`{"action":"stop","expected_revision":"`+initial.Revision+`"}`))
	req.Header.Set("Authorization", "Bearer "+a.token)
	req.Header.Set("Origin", "https://unrelated.example")
	rr := httptest.NewRecorder()
	a.HandlerV2().ServeHTTP(rr, req)
	if rr.Code != 403 {
		t.Fatal("cross-origin mutation allowed")
	}
	stop := requestFixtureControl(t, a, "fixture", "stop", initial.Revision, true)
	if stop.Code != 200 || !strings.Contains(stop.Body.String(), `"verified":true`) {
		t.Fatalf("stop not verified: %d %s", stop.Code, stop.Body)
	}
	if requestFixtureControl(t, a, "fixture", "stop", initial.Revision, true).Code != 409 {
		t.Fatal("stale duplicate accepted")
	}
	stopped := readFixtureService(t, a)
	if stopped.Status != "stopped" || !containsProjectServiceAction(stopped.Actions, "start") {
		t.Fatalf("expected stopped: %+v", stopped)
	}
	start := requestFixtureControl(t, a, "fixture", "start", stopped.Revision, true)
	if start.Code != 200 || !strings.Contains(start.Body.String(), `"verified":true`) {
		t.Fatalf("start not verified: %d %s", start.Code, start.Body)
	}
	started := readFixtureService(t, a)
	restart := requestFixtureControl(t, a, "fixture", "restart", started.Revision, true)
	if restart.Code != 200 || !strings.Contains(restart.Body.String(), `"verified":true`) {
		t.Fatalf("restart not verified: %d %s", restart.Code, restart.Body)
	}
	if rt.calls != 3 {
		t.Fatalf("expected exactly 3 runtime actions got %d", rt.calls)
	}
	audit, err := os.ReadFile(filepath.Join(a.data, "project-service-audit.jsonl"))
	if err != nil || strings.Count(string(audit), "\n") != 6 || strings.Contains(string(audit), a.token) {
		t.Fatal("audit missing/exposes token")
	}
}

func TestProjectServiceRejectedOrUnverifiedReceipts(t *testing.T) {
	a, rt := newFixtureProjectServices(t)
	item := fixtureProjectService()
	item.AllowControl = false
	setFixtureProjectServiceRegistry(t, a, item)
	readonly := readFixtureService(t, a)
	if len(readonly.Actions) != 0 || requestFixtureControl(t, a, "fixture", "stop", readonly.Revision, true).Code != 409 || rt.calls != 0 {
		t.Fatal("read-only entry allows control")
	}
	item.AllowControl = true
	setFixtureProjectServiceRegistry(t, a, item)
	rt.o.digest = strings.Repeat("c", 64)
	mismatch := readFixtureService(t, a)
	if len(mismatch.Actions) != 0 || requestFixtureControl(t, a, "fixture", "restart", mismatch.Revision, true).Code != 409 || rt.calls != 0 {
		t.Fatal("changed pinned identity allowed control")
	}
	rt.o.digest = serviceFixtureSHA
	rt.noReceipt = true
	before := readFixtureService(t, a)
	rec := requestFixtureControl(t, a, "fixture", "restart", before.Revision, true)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"verified":false`) || rt.calls != 1 {
		t.Fatalf("CLI success without changed PID treated as verified: %s", rec.Body)
	}
}

func TestProjectServicePinnedListenerAddressParser(t *testing.T) {
	raw := "p99\nn127.0.0.1:8787\np123\nn192.168.0.100:8787\nn[::1]:8787\nn*:8787\nn192.168.0.100:9999\nnexample.com:8787\np999\nn10.0.0.1:8787\n"
	got := projectServiceListenerAddresses(raw, 123, 8787)
	if strings.Join(got, ",") != "192.168.0.100,::1,*" {
		t.Fatalf("wrong exact listener evidence %v", got)
	}
}

func TestOwnerPinnedProjectRuntimePlistPath(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	good := filepath.Join(home, "Library", "Application Support", "Test Project", "service.plist")
	item := projectServiceEntry{Label: "com.ioant.qa.test", LocalPlistPath: good, PlistSHA256: strings.Repeat("a", 64)}
	if got, err := projectServiceAgentPath(item); err != nil || got != good {
		t.Fatalf("expected pinned owner path %v %q", err, got)
	}
	for _, bad := range []string{"/tmp/service.plist", filepath.Join(home, "Documents", "workspace-bad", "service.plist"), filepath.Join(home, "Library", "Application Support", "service.sh")} {
		item.LocalPlistPath = bad
		if _, err := projectServiceAgentPath(item); err == nil {
			t.Fatalf("accepted outside path %s", bad)
		}
	}
	item.LocalPlistPath = good
	item.PlistSHA256 = ""
	if _, err := projectServiceAgentPath(item); err == nil {
		t.Fatal("accepted external path without SHA")
	}
}
