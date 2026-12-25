package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

func gitFixture(t *testing.T, dir string, args ...string) string {
	t.Helper()
	c := exec.Command("/usr/bin/git", append([]string{"-C", dir}, args...)...)
	c.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1", "GIT_AUTHOR_NAME=Fixture", "GIT_AUTHOR_EMAIL=fixture@example.invalid", "GIT_COMMITTER_NAME=Fixture", "GIT_COMMITTER_EMAIL=fixture@example.invalid")
	b, e := c.CombinedOutput()
	if e != nil {
		t.Fatalf("fixture git %s: %v %s", args[0], e, b)
	}
	return strings.TrimSpace(string(b))
}
func gitFixtureRoot(t *testing.T) string {
	t.Helper()
	root, e := filepath.EvalSymlinks(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	return root
}
func gitFixtureRepo(t *testing.T, base, name string) string {
	t.Helper()
	dir := filepath.Join(base, name)
	if e := os.Mkdir(dir, 0700); e != nil {
		t.Fatal(e)
	}
	gitFixture(t, dir, "init", "-b", "main")
	if e := os.WriteFile(filepath.Join(dir, "tracked.txt"), []byte("A"), 0600); e != nil {
		t.Fatal(e)
	}
	gitFixture(t, dir, "add", "tracked.txt")
	gitFixture(t, dir, "commit", "-m", "fixture initial")
	return dir
}
func gitFixtureWrite(t *testing.T, path string, v any) {
	t.Helper()
	b, e := json.Marshal(v)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(path, b, 0600); e != nil {
		t.Fatal(e)
	}
}
func TestGitOverviewOriginsAndOutput(t *testing.T) {
	for _, raw := range []string{"git@github.com:Hedydev/Repo.git", "ssh://git@github.com/Hedydev/Repo.git", "https://github.com/Hedydev/Repo"} {
		id, ep := gitOverviewOrigin(raw)
		if id != "github.com/hedydev/repo" || ep != "git@github.com:Hedydev/Repo.git" {
			t.Fatal("origin not normalized")
		}
	}
	for _, raw := range []string{"https://secret:token@github.com/o/r.git", "git@evil.example:o/r.git", "ext::sh -c attack", "https://github.com/o/r?token=secret", "git@github.com:o/../secret", "ssh://git@github.com:2222/o/r", "https://github.com/o/r#secret", "git@github.com:o/r\nother"} {
		if id, ep := gitOverviewOrigin(raw); id != "" || ep != "" {
			t.Fatalf("unsafe origin accepted")
		}
	}
	var out gitOverviewOutput
	if _, e := out.Write(make([]byte, (2<<20)+1)); e == nil {
		t.Fatal("output limit")
	}
}
func TestGitOverviewLocalDirtyDetachedAndUnsafe(t *testing.T) {
	base := gitFixtureRoot(t)
	dir := gitFixtureRepo(t, base, "repo")
	gitFixture(t, dir, "remote", "add", "origin", "git@github.com:hedydev/fixture.git")
	if e := os.WriteFile(filepath.Join(dir, "tracked.txt"), []byte("dirty"), 0600); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(filepath.Join(dir, "new.txt"), []byte("untracked"), 0600); e != nil {
		t.Fatal(e)
	}
	v := gitOverviewInspect(context.Background(), base, dir, "release", "different", "")
	if v.Status != "ok" || v.Branch != "main" || v.ExpectedBranch != "different" || v.Tracked == nil || *v.Tracked != 1 || v.Untracked == nil || *v.Untracked != 1 || len(v.Branches) != 1 {
		t.Fatalf("unexpected local metadata %+v", v)
	}
	gitFixture(t, dir, "checkout", "--detach", "HEAD")
	v = gitOverviewInspect(context.Background(), base, dir, "development", "", "")
	if v.Status != "detached" || v.Head == "" {
		t.Fatalf("detached not observed: %+v", v)
	}
	noGit := filepath.Join(base, "no-git")
	os.Mkdir(noGit, 0700)
	if v := gitOverviewInspect(context.Background(), base, noGit, "development", "", ""); v.Status != "not_git_or_unsafe" {
		t.Fatal(v.Status)
	}
	if v := gitOverviewInspect(context.Background(), base, "/", "development", "", ""); v.Status != "invalid_path" {
		t.Fatal(v.Status)
	}
	link := filepath.Join(base, "link")
	os.Symlink(dir, link)
	if v := gitOverviewInspect(context.Background(), base, link, "development", "", ""); v.Status != "invalid_path" {
		t.Fatal(v.Status)
	}
	v = gitOverviewInspect(context.Background(), base, dir, "development", "", "github.com/hedydev/other")
	if v.Status != "origin_mismatch" || v.Head != "" || v.Name != "" || v.Origin != "" || len(v.Branches) > 0 {
		t.Fatal("mismatched pin exposed metadata")
	}
	gitFixture(t, dir, "config", "filter.fixture.clean", "touch /tmp/ils-git-fixture-should-not-execute")
	v = gitOverviewInspect(context.Background(), base, dir, "development", "", "")
	if v.Tracked != nil || v.Untracked != nil {
		t.Fatal("external filter status not blocked")
	}
	gitFixture(t, dir, "config", "include.path", "/tmp/ils-untrusted-fixture")
	v = gitOverviewInspect(context.Background(), base, dir, "development", "", "")
	if v.Status != "not_git_or_unsafe" {
		t.Fatal("include not rejected")
	}
}
func TestGitOverviewStructuralGraph(t *testing.T) {
	base := gitFixtureRoot(t)
	dir := gitFixtureRepo(t, base, "repo")
	a := gitFixture(t, dir, "rev-parse", "HEAD")
	gitFixture(t, dir, "branch", "old")
	gitFixture(t, dir, "commit", "--allow-empty", "-m", "main tip")
	b := gitFixture(t, dir, "rev-parse", "HEAD")
	gitFixture(t, dir, "checkout", "-b", "parallel", a)
	gitFixture(t, dir, "commit", "--allow-empty", "-m", "parallel tip")
	c := gitFixture(t, dir, "rev-parse", "HEAD")
	gitFixture(t, dir, "checkout", "-b", "future", b)
	gitFixture(t, dir, "commit", "--allow-empty", "-m", "future tip")
	d := gitFixture(t, dir, "rev-parse", "HEAD")
	gitFixture(t, dir, "remote", "add", "origin", "git@github.com:hedydev/fixture.git")
	v := gitOverviewInspect(context.Background(), base, dir, "development", "", "")
	raw := "ref: refs/heads/main\tHEAD\n" + b + "\tHEAD\n" + b + "\trefs/heads/main\n" + a + "\trefs/heads/old\n" + c + "\trefs/heads/parallel\n" + d + "\trefs/heads/future\n" + strings.Repeat("f", 40) + "\trefs/heads/missing\n"
	head, tips, e := gitOverviewRemoteRefs(raw)
	if e != nil || head != "main" {
		t.Fatal(e)
	}
	r := gitOverviewRemote{Status: "fresh", Origin: v.Origin, Base: head, tips: tips}
	o := gitOverviewApplyRemote(context.Background(), v, r)
	m := map[string]gitOverviewBranch{}
	for _, b := range o.Branches {
		m[b.Name] = b
	}
	for name, want := range map[string]string{"main": "same", "old": "merged", "parallel": "parallel", "future": "fast_forward", "missing": "unknown"} {
		if m[name].Relation != want {
			t.Fatalf("%s got %s want %s", name, m[name].Relation, want)
		}
	}
	ahead, behind := gitOverviewCounts(context.Background(), dir, b, c)
	if ahead == nil || behind == nil || *ahead != 1 || *behind != 1 {
		t.Fatal("wrong divergence")
	}
	if m["old"].Ahead == nil || *m["old"].Ahead != 0 {
		t.Fatal("wrong remote same-tip counts")
	}
	hidden := gitOverviewHideRemoteCheckout(o)
	for _, b := range hidden.Branches {
		if b.Remote != "" || b.Ahead != nil || b.Relation != "unknown" {
			t.Fatal("stale relation")
		}
	}
}
func TestGitOverviewInventoryAdminAndRegistry(t *testing.T) {
	root := gitFixtureRoot(t)
	data := filepath.Join(root, "data")
	os.Mkdir(data, 0700)
	os.Mkdir(filepath.Join(data, "build-sources"), 0700)
	repo := gitFixtureRepo(t, root, "release")
	only := gitFixtureRepo(t, root, "git-only")
	gitFixture(t, repo, "remote", "add", "origin", "git@github.com:hedydev/release.git")
	gitFixture(t, only, "remote", "add", "origin", "https://github.com/hedydev/only.git")
	head := gitFixture(t, only, "rev-parse", "HEAD")
	a := &App{data: data, token: strings.Repeat("x", 32), static: fstest.MapFS{}, gitOverviewFixtureRoot: root, state: state{Projects: []Project{{ID: "release", Name: "Release fixture"}}}}
	gitFixtureWrite(t, a.sourcePath("release"), BuildSource{Path: repo, Branch: "main"})
	gitFixtureWrite(t, filepath.Join(data, "project-git-sources.json"), map[string]any{"version": 1, "sources": []gitOverviewSource{{ProjectID: "git-only", Name: "Git-only fixture", Path: only, Origin: "github.com/hedydev/only"}}})
	calls := 0
	a.gitOverviewFixtureRemote = func(ctx context.Context, identity string) (string, error) {
		calls++
		if identity != "github.com/hedydev/only" {
			t.Fatal("unexpected remote")
		}
		return "ref: refs/heads/main\tHEAD\n" + head + "\tHEAD\n" + head + "\trefs/heads/main\n", nil
	}
	h := a.HandlerV2()
	request := func(method, path string, admin bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, nil)
		if admin {
			r.Header.Set("Authorization", "Bearer "+a.token)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	if w := request("GET", "/api/project-git", false); w.Code != 401 {
		t.Fatal(w.Code)
	}
	if w := request("POST", "/api/projects/git-only/git/refresh", false); w.Code != 401 || calls != 0 {
		t.Fatal("guest remote access")
	}
	w := request("GET", "/api/project-git", true)
	if w.Code != 200 || calls != 0 || !strings.Contains(w.Body.String(), `"release_registered":true`) || !strings.Contains(w.Body.String(), `"release_registered":false`) || strings.Contains(w.Body.String(), root) || strings.Contains(w.Body.String(), a.token) {
		t.Fatalf("unexpected overview %d %s", w.Code, w.Body.String())
	}
	w = request("POST", "/api/projects/git-only/git/refresh", true)
	if w.Code != 200 || calls != 1 || !strings.Contains(w.Body.String(), `"origin_transport":"https"`) || !strings.Contains(w.Body.String(), `"transport":"ssh"`) || !strings.Contains(w.Body.String(), `"status":"fresh"`) || !strings.Contains(w.Body.String(), `"relation":"same"`) {
		t.Fatal(w.Body.String())
	}
	w = request("POST", "/api/projects/git-only/git/refresh", true)
	if calls != 1 || w.Code != 200 {
		t.Fatal("duplicate remote call")
	}
	entry := a.gitOverviewCache["git-only"]
	stale := entry
	stale.item.Remote.CheckedAt = time.Now().Add(-6 * time.Minute)
	a.gitOverviewCache["git-only"] = stale
	w = request("GET", "/api/project-git", true)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"status":"stale"`) || strings.Contains(w.Body.String(), `"remote":"`) {
		t.Fatal("stale remote still displayed")
	}
	a.gitOverviewCache["git-only"] = entry
	entry.item.Remote.AttemptedAt = time.Now().Add(-time.Minute)
	a.gitOverviewCache["git-only"] = entry
	a.gitOverviewFixtureRemote = func(context.Context, string) (string, error) {
		calls++
		return "", errors.New("secret_token_forbidden")
	}
	w = request("POST", "/api/projects/git-only/git/refresh", true)
	if w.Code != 200 || calls != 2 || strings.Contains(w.Body.String(), "secret_token_forbidden") || strings.Contains(w.Body.String(), `"remote":"`) || !strings.Contains(w.Body.String(), `"status":"error"`) {
		t.Fatal(w.Body.String())
	}
	entry = a.gitOverviewCache["git-only"]
	entry.item.Remote.AttemptedAt = time.Now().Add(-time.Minute)
	a.gitOverviewCache["git-only"] = entry
	a.gitOverviewFixtureRemote = func(context.Context, string) (string, error) { calls++; return "", context.DeadlineExceeded }
	w = request("POST", "/api/projects/git-only/git/refresh", true)
	if w.Code != 200 || calls != 3 || !strings.Contains(w.Body.String(), `"error_code":"timeout"`) || strings.Contains(w.Body.String(), `"remote":"`) {
		t.Fatal("timeout not safely represented")
	}
	if got := gitFixture(t, only, "config", "--get", "remote.origin.url"); got != "https://github.com/hedydev/only.git" {
		t.Fatal("origin config was modified")
	}
	if w = request("POST", "/api/projects/unknown/git/refresh", true); w.Code != 404 {
		t.Fatal(w.Code)
	}
	if w = request("GET", "/api/projects", false); w.Code != 200 || strings.Contains(w.Body.String(), "git-only") {
		t.Fatal("legacy release API changed")
	}
	gitFixtureWrite(t, filepath.Join(data, "project-git-sources.json"), map[string]any{"version": 1, "sources": []gitOverviewSource{{ProjectID: "git-only", Name: "malicious", Path: "/", Origin: "github.com/hedydev/only"}}})
	if w = request("GET", "/api/project-git", true); w.Code != 409 {
		t.Fatal("invalid config not blocked")
	}
	a.gitOverviewMu.Lock()
	w = request("GET", "/api/project-git", true)
	a.gitOverviewMu.Unlock()
	if w.Code != http.StatusConflict {
		t.Fatal("single-flight not enforced")
	}
}
