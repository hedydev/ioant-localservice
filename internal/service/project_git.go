package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const gitOverviewLimit = 120
const gitOverviewFresh = 5 * time.Minute
const gitOverviewLocalTTL = 15 * time.Second

// This inventory is intentionally separate from the build source / release API.
// An optional owner-local file identifies a development checkout; never infer
// one from the name of another worktree or mutate a repository to inspect it.
type gitOverviewSource struct {
	ProjectID string   `json:"project_id"`
	Name      string   `json:"name,omitempty"`
	Path      string   `json:"path"`
	Origin    string   `json:"origin"`
	Worktrees []string `json:"worktrees,omitempty"`
}
type gitOverviewSourceConfig struct {
	Version int                 `json:"version"`
	Sources []gitOverviewSource `json:"sources"`
}
type gitOverviewBranch struct {
	Name       string `json:"name"`
	Local      string `json:"local,omitempty"`
	Remote     string `json:"remote,omitempty"`
	Ahead      *int   `json:"ahead,omitempty"`
	Behind     *int   `json:"behind,omitempty"`
	BaseAhead  *int   `json:"base_ahead,omitempty"`
	BaseBehind *int   `json:"base_behind,omitempty"`
	Relation   string `json:"relation"`
}
type gitOverviewCheckout struct {
	Role            string              `json:"role"`
	Name            string              `json:"directory,omitempty"`
	Origin          string              `json:"origin,omitempty"`
	OriginTransport string              `json:"origin_transport,omitempty"`
	Branch          string              `json:"branch,omitempty"`
	ExpectedBranch  string              `json:"expected_branch,omitempty"`
	Head            string              `json:"head,omitempty"`
	Status          string              `json:"status"`
	Tracked         *int                `json:"tracked,omitempty"`
	Untracked       *int                `json:"untracked,omitempty"`
	CheckedAt       time.Time           `json:"checked_at"`
	Branches        []gitOverviewBranch `json:"branches"`
	Truncated       bool                `json:"truncated,omitempty"`
	graphAvailable  bool
	root            string
	endpoint        string
}
type gitOverviewRemote struct {
	Status      string    `json:"status"`
	ErrorCode   string    `json:"error_code,omitempty"`
	Origin      string    `json:"origin,omitempty"`
	Transport   string    `json:"transport,omitempty"`
	CheckedAt   time.Time `json:"checked_at,omitempty"`
	AttemptedAt time.Time `json:"attempted_at,omitempty"`
	Base        string    `json:"base,omitempty"`
	BranchCount int       `json:"branch_count,omitempty"`
	tips        map[string]string
}
type gitOverviewProject struct {
	ID                string                `json:"id"`
	Name              string                `json:"name"`
	Development       *gitOverviewCheckout  `json:"development,omitempty"`
	Release           gitOverviewCheckout   `json:"release_checkout"`
	ReleaseRegistered bool                  `json:"release_registered"`
	Worktrees         []gitOverviewCheckout `json:"worktrees,omitempty"`
	Remote            gitOverviewRemote     `json:"remote"`
}
type gitOverviewCacheEntry struct {
	item      gitOverviewProject
	checked   time.Time
	configKey string
}

var gitOverviewID = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,62}$`)
var gitOverviewOID = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)
var gitOverviewOriginRE = regexp.MustCompile(`^(?:git@github\.com:|ssh://git@github\.com/|https://github\.com/)([A-Za-z0-9][A-Za-z0-9-]{0,38})/([A-Za-z0-9_.-]{1,100})$`)

// No untrusted transport, hostname, URL rewrites, local credentials in URLs,
// custom ssh commands or arbitrary refspecs. Only explicit GitHub identities.
func gitOverviewOrigin(raw string) (identity, endpoint string) {
	match := gitOverviewOriginRE.FindStringSubmatch(strings.TrimSpace(raw))
	if len(match) != 3 {
		return "", ""
	}
	repo := strings.TrimSuffix(match[2], ".git")
	if repo == "" || repo == "." || repo == ".." {
		return "", ""
	}
	identity = strings.ToLower("github.com/" + match[1] + "/" + repo)
	// The read-only SSH endpoint is derived only from the exact GitHub
	// identity. Preserve configured transport separately; never modify origin.
	endpoint = "git@github.com:" + match[1] + "/" + repo + ".git"
	return
}

// Bounded stdout, no raw stderr/errors returned to API. Use a fixed Git/SSH,
// isolated global config, no optional writes, hooks, fsmonitor or lazy fetch.
type gitOverviewOutput struct{ b bytes.Buffer }

func (w *gitOverviewOutput) Write(p []byte) (int, error) {
	if w.b.Len()+len(p) > 2<<20 {
		return 0, errors.New("git output limit")
	}
	return w.b.Write(p)
}
func gitOverviewCommand(ctx context.Context, dir string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	opts := []string{"-c", "core.hooksPath=/dev/null", "-c", "core.fsmonitor=false", "-c", "core.untrackedCache=false", "-c", "core.preloadIndex=false", "-c", "credential.helper=", "-c", "http.followRedirects=false", "-c", "protocol.allow=never"}
	if len(args) > 0 && args[0] == "ls-remote" {
		opts = append(opts, "-c", "protocol.ssh.allow=always")
	}
	cmd := exec.CommandContext(ctx, "/usr/bin/git", append(opts, args...)...)
	cmd.Dir = dir
	home, _ := os.UserHomeDir()
	cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + home, "LC_ALL=C", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0", "GIT_NO_REPLACE_OBJECTS=1", "GIT_NO_LAZY_FETCH=1", "GIT_SSH_COMMAND=/usr/bin/ssh -F /dev/null -o BatchMode=yes -o StrictHostKeyChecking=yes -o UpdateHostKeys=no -o ConnectTimeout=4 -o IdentityAgent=SSH_AUTH_SOCK -o ControlMaster=no -o ClearAllForwardings=yes", "GIT_SSH_VARIANT=ssh", "GIT_ASKPASS=/usr/bin/false", "SSH_ASKPASS=/usr/bin/false"}
	if sock := os.Getenv("SSH_AUTH_SOCK"); sock != "" {
		cmd.Env = append(cmd.Env, "SSH_AUTH_SOCK="+sock)
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return os.ErrProcessDone
		}
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	cmd.WaitDelay = time.Second
	var out gitOverviewOutput
	cmd.Stdout = &out
	cmd.Stderr = io.Discard
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", err
	}
	return out.b.String(), nil
}
func gitOverviewPathInside(base, path string) bool {
	rel, err := filepath.Rel(base, path)
	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}
func gitOverviewOwned(path string) bool {
	info, err := os.Lstat(path)
	if err != nil || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0022 != 0 {
		return false
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(stat.Uid) == os.Getuid()
}
func gitOverviewRoot(base, path string) (string, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || !gitOverviewPathInside(base, path) {
		return "", errors.New("scope")
	}
	actual, err := filepath.EvalSymlinks(path)
	if err != nil || actual != path || !gitOverviewOwned(path) {
		return "", errors.New("unsafe directory")
	}
	info, err := os.Stat(path)
	if err != nil || !info.IsDir() {
		return "", errors.New("not directory")
	}
	return path, nil
}
func (a *App) gitOverviewBase() string {
	if a.gitOverviewFixtureRoot != "" {
		return a.gitOverviewFixtureRoot
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Documents", "workspace")
}
func gitOverviewMetadata(ctx context.Context, base, root string) error {
	meta := filepath.Join(root, ".git")
	info, err := os.Lstat(meta)
	if err != nil {
		return err
	}
	if !gitOverviewOwned(meta) {
		return errors.New("unsafe git metadata")
	}
	if !info.IsDir() {
		raw, e := readOwnerFile(meta, 4096, false)
		if e != nil || !strings.HasPrefix(string(raw), "gitdir: ") {
			return errors.New("invalid gitdir")
		}
		target := strings.TrimSpace(strings.TrimPrefix(string(raw), "gitdir: "))
		if !filepath.IsAbs(target) {
			target = filepath.Join(root, target)
		}
		if _, e = gitOverviewRoot(base, filepath.Clean(target)); e != nil {
			return e
		}
		meta = filepath.Clean(target)
	}
	// A linked worktree's commondir also has to stay inside the workspace.
	common := meta
	if raw, e := readOwnerFile(filepath.Join(meta, "commondir"), 4096, false); e == nil {
		common = strings.TrimSpace(string(raw))
		if !filepath.IsAbs(common) {
			common = filepath.Join(meta, common)
		}
		common = filepath.Clean(common)
	} else if !errors.Is(e, os.ErrNotExist) {
		return e
	}
	if _, e := gitOverviewRoot(base, common); e != nil {
		return e
	}
	if _, e := os.Lstat(filepath.Join(common, "objects", "info", "alternates")); !errors.Is(e, os.ErrNotExist) {
		return errors.New("external object store unsupported")
	}
	for _, p := range []string{filepath.Join(common, "config"), filepath.Join(meta, "config.worktree")} {
		if _, e := os.Lstat(p); errors.Is(e, os.ErrNotExist) {
			continue
		} else if e != nil || !gitOverviewOwned(p) {
			return errors.New("unsafe config")
		}
		// Reject includes before Git reads them for any repository command.
		raw, e := gitOverviewCommand(ctx, "/", "config", "--file", p, "--no-includes", "--name-only", "--list")
		if e != nil {
			return e
		}
		for _, key := range strings.Split(strings.ToLower(raw), "\n") {
			if strings.HasPrefix(key, "include.") || strings.HasPrefix(key, "includeif.") || key == "core.worktree" {
				return errors.New("unsupported external configuration")
			}
		}
	}
	top, e := gitOverviewCommand(ctx, root, "rev-parse", "--show-toplevel")
	if e != nil || strings.TrimSpace(top) != root {
		return errors.New("not exact checkout")
	}
	return nil
}
func gitOverviewRefs(raw string) (map[string]string, bool, error) {
	out := map[string]string{}
	names := []string{}
	for _, line := range strings.Split(strings.TrimSpace(raw), "\n") {
		if line == "" {
			continue
		}
		p := strings.SplitN(line, "\t", 2)
		if len(p) != 2 || !gitOverviewOID.MatchString(p[0]) || !strings.HasPrefix(p[1], "refs/heads/") {
			return nil, false, errors.New("invalid branch listing")
		}
		name := strings.TrimPrefix(p[1], "refs/heads/")
		if name == "" || len(name) > 255 || strings.ContainsAny(name, "\r\n\x00") || out[name] != "" {
			return nil, false, errors.New("invalid branch name")
		}
		out[name] = p[0]
		names = append(names, name)
	}
	sort.Strings(names)
	truncated := len(names) > gitOverviewLimit
	if truncated {
		for _, n := range names[gitOverviewLimit:] {
			delete(out, n)
		}
	}
	return out, truncated, nil
}
func gitOverviewDirtyCount(raw string) (tracked, untracked int, ok bool) {
	for _, line := range strings.Split(raw, "\x00") {
		if line == "" {
			continue
		}
		if len(line) < 4 || line[2] != ' ' {
			return 0, 0, false
		}
		if line[:2] == "??" {
			untracked++
		} else {
			tracked++
		}
	}
	return tracked, untracked, true
}
func gitOverviewInspect(ctx context.Context, base, path, role, expected, expectedOrigin string) gitOverviewCheckout {
	v := gitOverviewCheckout{Role: role, ExpectedBranch: expected, Status: "not_configured", CheckedAt: time.Now().UTC(), Branches: []gitOverviewBranch{}}
	if path == "" {
		return v
	}
	if ctx.Err() != nil {
		v.Status = "timeout"
		return v
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	root, e := gitOverviewRoot(base, path)
	if e != nil {
		v.Status = "invalid_path"
		return v
	}
	v.Name = filepath.Base(root)
	if e = gitOverviewMetadata(ctx, base, root); e != nil {
		v.Status = "not_git_or_unsafe"
		if ctx.Err() != nil {
			v.Status = "timeout"
		}
		return v
	}
	v.root = root
	head, e := gitOverviewCommand(ctx, root, "rev-parse", "--verify", "HEAD")
	if e != nil || !gitOverviewOID.MatchString(strings.TrimSpace(head)) {
		v.Status = "unborn_or_unavailable"
		return v
	}
	v.Head = strings.TrimSpace(head)
	branch, _ := gitOverviewCommand(ctx, root, "symbolic-ref", "--quiet", "HEAD")
	if strings.HasPrefix(strings.TrimSpace(branch), "refs/heads/") {
		v.Branch = strings.TrimPrefix(strings.TrimSpace(branch), "refs/heads/")
	}
	v.Status = "ok"
	if v.Branch == "" {
		v.Status = "detached"
	}
	raw, _ := gitOverviewCommand(ctx, root, "config", "--local", "--no-includes", "--get-all", "remote.origin.url")
	v.Origin, v.endpoint = gitOverviewOrigin(strings.TrimSpace(raw))
	if v.Origin != "" {
		v.OriginTransport = "ssh"
		if strings.HasPrefix(strings.TrimSpace(raw), "https://") {
			v.OriginTransport = "https"
		}
	}
	if expectedOrigin != "" && v.Origin != expectedOrigin {
		return gitOverviewCheckout{Role: role, Status: "origin_mismatch", Branches: []gitOverviewBranch{}, CheckedAt: time.Now().UTC()}
	}
	shallow, e := gitOverviewCommand(ctx, root, "rev-parse", "--is-shallow-repository")
	v.graphAvailable = e == nil && strings.TrimSpace(shallow) == "false"
	grafts, ge := gitOverviewCommand(ctx, root, "rev-parse", "--git-path", "info/grafts")
	if ge != nil {
		v.graphAvailable = false
	} else {
		g := strings.TrimSpace(grafts)
		if !filepath.IsAbs(g) {
			g = filepath.Join(root, g)
		}
		if _, err := os.Lstat(g); !errors.Is(err, os.ErrNotExist) {
			v.graphAvailable = false
		}
	}
	refs, e := gitOverviewCommand(ctx, root, "for-each-ref", "--format=%(objectname)%09%(refname)", "refs/heads")
	if e == nil {
		m, truncated, err := gitOverviewRefs(refs)
		v.Truncated = truncated
		if err == nil {
			for n, sha := range m {
				v.Branches = append(v.Branches, gitOverviewBranch{Name: n, Local: sha, Relation: "unknown"})
			}
			sort.Slice(v.Branches, func(i, j int) bool { return v.Branches[i].Name < v.Branches[j].Name })
		} else {
			v.Status = "partial"
		}
	} else {
		v.Status = "partial"
	}
	// A clean/process filter can execute code during status; refuse to run status
	// in such a repository. No submodule recursion and no rename path parsing.
	keys, e := gitOverviewCommand(ctx, root, "config", "--name-only", "--list")
	safe := e == nil
	for _, key := range strings.Split(strings.ToLower(keys), "\n") {
		if strings.HasPrefix(key, "filter.") && (strings.HasSuffix(key, ".clean") || strings.HasSuffix(key, ".process")) {
			safe = false
		}
	}
	if safe {
		raw, e = gitOverviewCommand(ctx, root, "status", "--porcelain=v1", "-z", "--no-renames", "--untracked-files=all", "--ignore-submodules=all", "--no-ahead-behind")
		if e == nil {
			t, u, ok := gitOverviewDirtyCount(raw)
			if ok {
				v.Tracked = &t
				v.Untracked = &u
			}
		}
	}
	return v
}
func gitOverviewRemoteRefs(raw string) (base string, tips map[string]string, err error) {
	var refs []string
	var headOID string
	for _, line := range strings.Split(strings.TrimSpace(raw), "\n") {
		if line == "" {
			continue
		}
		p := strings.SplitN(line, "\t", 2)
		if len(p) != 2 {
			return "", nil, errors.New("remote refs")
		}
		if p[1] == "HEAD" {
			if strings.HasPrefix(p[0], "ref: refs/heads/") {
				base = strings.TrimPrefix(p[0], "ref: refs/heads/")
			} else if !gitOverviewOID.MatchString(p[0]) {
				return "", nil, errors.New("remote HEAD")
			} else {
				if headOID != "" && headOID != p[0] {
					return "", nil, errors.New("conflicting HEAD")
				}
				headOID = p[0]
			}
			continue
		}
		refs = append(refs, line)
	}
	tips, truncated, e := gitOverviewRefs(strings.Join(refs, "\n"))
	if e != nil || truncated {
		return "", nil, errors.New("remote branch limit or invalid listing")
	}
	if base != "" && tips[base] != "" && headOID != "" && tips[base] != headOID {
		return "", nil, errors.New("remote HEAD mismatch")
	}
	if tips[base] == "" {
		base = ""
		if tips["main"] != "" {
			base = "main"
		}
	}
	return base, tips, nil
}
func gitOverviewCounts(ctx context.Context, root, base, tip string) (ahead, behind *int) {
	if !gitOverviewOID.MatchString(base) || !gitOverviewOID.MatchString(tip) {
		return nil, nil
	}
	if base == tip {
		z := 0
		return &z, &z
	}
	raw, e := gitOverviewCommand(ctx, root, "rev-list", "--left-right", "--count", base+"..."+tip)
	if e != nil {
		return nil, nil
	}
	p := strings.Fields(raw)
	if len(p) != 2 {
		return nil, nil
	}
	b, e1 := strconv.Atoi(p[0])
	a, e2 := strconv.Atoi(p[1])
	if e1 != nil || e2 != nil || a < 0 || b < 0 {
		return nil, nil
	}
	return &a, &b
}
func gitOverviewRelation(a, b *int) string {
	if a == nil || b == nil {
		return "unknown"
	}
	if *a == 0 && *b == 0 {
		return "same"
	}
	if *a == 0 {
		return "merged"
	}
	if *b == 0 {
		return "fast_forward"
	}
	return "parallel"
}
func gitOverviewApplyRemote(ctx context.Context, v gitOverviewCheckout, r gitOverviewRemote) gitOverviewCheckout {
	v.Branches = append([]gitOverviewBranch(nil), v.Branches...)
	if r.Status != "fresh" || v.Origin == "" || v.Origin != r.Origin || v.root == "" {
		return v
	}
	index := map[string]int{}
	for i, b := range v.Branches {
		index[b.Name] = i
	}
	for n, sha := range r.tips {
		if i, ok := index[n]; ok {
			v.Branches[i].Remote = sha
		} else {
			v.Branches = append(v.Branches, gitOverviewBranch{Name: n, Remote: sha, Relation: "unknown"})
		}
	}
	sort.Slice(v.Branches, func(i, j int) bool { return v.Branches[i].Name < v.Branches[j].Name })
	if len(v.Branches) > gitOverviewLimit {
		v.Truncated = true
		v.Branches = v.Branches[:gitOverviewLimit]
	}
	if !v.graphAvailable {
		return v
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	for i := range v.Branches {
		b := &v.Branches[i]
		if ctx.Err() != nil {
			break
		}
		b.Ahead, b.Behind = gitOverviewCounts(ctx, v.root, b.Remote, b.Local)
		tip := b.Remote
		if tip == "" {
			tip = b.Local
		}
		b.BaseAhead, b.BaseBehind = gitOverviewCounts(ctx, v.root, r.tips[r.Base], tip)
		b.Relation = gitOverviewRelation(b.BaseAhead, b.BaseBehind)
	}
	return v
}
func (a *App) gitOverviewSources(projects []Project) (map[string]gitOverviewSource, []Project, error) {
	result := map[string]gitOverviewSource{}
	raw, e := readOwnerFile(filepath.Join(a.data, "project-git-sources.json"), 64<<10, true)
	if errors.Is(e, os.ErrNotExist) {
		return result, projects, nil
	}
	if e != nil {
		return nil, nil, e
	}
	var cfg gitOverviewSourceConfig
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&cfg) != nil || d.Decode(new(any)) != io.EOF || cfg.Version != 1 || len(cfg.Sources) > 64 {
		return nil, nil, errors.New("invalid source registry")
	}
	known := map[string]bool{}
	for _, p := range projects {
		known[p.ID] = true
	}
	origins := map[string]bool{}
	paths := map[string]bool{}
	total := 0
	for _, s := range cfg.Sources {
		identity, _ := gitOverviewOrigin("https://" + s.Origin)
		if !gitOverviewID.MatchString(s.ProjectID) || result[s.ProjectID].ProjectID != "" || s.Path == "" || identity == "" || identity != s.Origin || origins[identity] || len(s.Worktrees) > 3 {
			return nil, nil, errors.New("invalid source mapping")
		}
		for _, path := range append([]string{s.Path}, s.Worktrees...) {
			total++
			if total > 100 || paths[path] {
				return nil, nil, errors.New("duplicate source path or limit")
			}
			if !filepath.IsAbs(path) || filepath.Clean(path) != path || !gitOverviewPathInside(a.gitOverviewBase(), path) {
				return nil, nil, errors.New("invalid source path scope")
			}
			paths[path] = true
		}
		origins[identity] = true
		result[s.ProjectID] = s
		if !known[s.ProjectID] {
			if strings.TrimSpace(s.Name) == "" || len(s.Name) > 120 {
				return nil, nil, errors.New("git-only project name required")
			}
			projects = append(projects, Project{ID: s.ProjectID, Name: s.Name})
			known[s.ProjectID] = true
		}
	}
	return result, projects, nil
}
func (a *App) gitOverviewReadBuildSource(id string) ([]byte, error) {
	if !slugRE.MatchString(id) {
		return nil, errors.New("invalid project ID")
	}
	data, err := filepath.EvalSymlinks(a.data)
	if err != nil {
		return nil, err
	}
	parent, err := filepath.EvalSymlinks(filepath.Join(a.data, "build-sources"))
	if err != nil {
		return nil, err
	}
	if parent != filepath.Join(data, "build-sources") || !gitOverviewOwned(parent) {
		return nil, errors.New("unsafe source registry directory")
	}
	return readOwnerFile(filepath.Join(parent, id+".json"), 64<<10, true)
}
func (a *App) gitOverviewLocal(ctx context.Context, p Project, source gitOverviewSource, registered bool) gitOverviewProject {
	v := gitOverviewProject{ID: p.ID, Name: p.Name, ReleaseRegistered: registered, Remote: gitOverviewRemote{Status: "not_checked"}}
	var b BuildSource
	if registered {
		raw, e := a.gitOverviewReadBuildSource(p.ID)
		if e == nil {
			e = json.Unmarshal(raw, &b)
		}
		if e != nil {
			b = BuildSource{}
		}
		v.Release = gitOverviewInspect(ctx, a.gitOverviewBase(), b.Path, "release", b.Branch, source.Origin)
		if e != nil && !errors.Is(e, os.ErrNotExist) {
			v.Release.Status = "invalid_registration"
		}
	}
	if source.Path != "" {
		var d gitOverviewCheckout
		if source.Path == v.Release.root && v.Release.root != "" {
			d = v.Release
			d.Role = "same_as_release"
		} else {
			d = gitOverviewInspect(ctx, a.gitOverviewBase(), source.Path, "development", "", source.Origin)
		}
		v.Development = &d
	}
	for _, path := range source.Worktrees {
		if path == v.Release.root || v.Development != nil && path == v.Development.root {
			continue
		}
		v.Worktrees = append(v.Worktrees, gitOverviewInspect(ctx, a.gitOverviewBase(), path, "worktree", "", source.Origin))
	}
	return v
}
func gitOverviewHideRemoteCheckout(v gitOverviewCheckout) gitOverviewCheckout {
	branches := []gitOverviewBranch{}
	for _, b := range v.Branches {
		if b.Local != "" {
			b.Remote = ""
			b.Ahead = nil
			b.Behind = nil
			b.BaseAhead = nil
			b.BaseBehind = nil
			b.Relation = "unknown"
			branches = append(branches, b)
		}
	}
	v.Branches = branches
	return v
}
func gitOverviewHideRemote(v gitOverviewProject) gitOverviewProject {
	v.Release = gitOverviewHideRemoteCheckout(v.Release)
	if v.Development != nil {
		d := gitOverviewHideRemoteCheckout(*v.Development)
		v.Development = &d
	}
	v.Worktrees = append([]gitOverviewCheckout(nil), v.Worktrees...)
	for i, w := range v.Worktrees {
		v.Worktrees[i] = gitOverviewHideRemoteCheckout(w)
	}
	return v
}
func gitOverviewEndpoint(p gitOverviewProject) (identity, endpoint, status string) {
	identity, endpoint = p.Release.Origin, p.Release.endpoint
	if p.Release.Status == "origin_mismatch" {
		return "", "", "origin_mismatch"
	}
	if p.Development != nil {
		d := p.Development
		if d.Status == "origin_mismatch" {
			return "", "", "origin_mismatch"
		}
		if identity != "" && d.Origin != "" && identity != d.Origin {
			return "", "", "origin_mismatch"
		}
		if d.Origin != "" {
			identity, endpoint = d.Origin, d.endpoint
		}
	}
	for _, w := range p.Worktrees {
		if w.Status == "origin_mismatch" || w.Origin != "" && w.Origin != identity {
			return "", "", "origin_mismatch"
		}
	}
	if endpoint == "" {
		return "", "", "unsupported_or_missing"
	}
	return identity, endpoint, "not_checked"
}
func (a *App) gitOverviewRemoteCheck(ctx context.Context, identity, endpoint string) gitOverviewRemote {
	now := time.Now().UTC()
	r := gitOverviewRemote{Status: "error", ErrorCode: "query_failed", Origin: identity, Transport: "ssh", AttemptedAt: now}
	var raw string
	var e error
	if a.gitOverviewFixtureRemote != nil {
		raw, e = a.gitOverviewFixtureRemote(ctx, identity)
	} else {
		raw, e = gitOverviewCommand(ctx, "/", "ls-remote", "--symref", endpoint, "HEAD", "refs/heads/*")
	}
	if e != nil {
		if errors.Is(e, context.DeadlineExceeded) || errors.Is(e, context.Canceled) {
			r.ErrorCode = "timeout"
		}
		return r
	}
	base, tips, e := gitOverviewRemoteRefs(raw)
	if e != nil {
		r.ErrorCode = "invalid_listing_or_limit"
		return r
	}
	r.Status = "fresh"
	r.ErrorCode = ""
	r.CheckedAt = time.Now().UTC()
	r.Base = base
	r.BranchCount = len(tips)
	r.tips = tips
	return r
}
func (a *App) registerProjectGitRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/project-git", a.projectGitInventory)
	mux.HandleFunc("POST /api/projects/{project}/git/refresh", a.projectGitInventory)
}
func (a *App) projectGitInventory(w http.ResponseWriter, r *http.Request) {
	if !a.authorized(w, r) {
		return
	}
	if r.URL.RawQuery != "" || (r.Method == http.MethodPost && r.ContentLength != 0) {
		fail(w, 400, "Git 查询不接受自定义参数")
		return
	}
	a.mu.RLock()
	projects := append([]Project(nil), a.state.Projects...)
	a.mu.RUnlock()
	registered := map[string]bool{}
	for _, p := range projects {
		registered[p.ID] = true
	}
	if !a.gitOverviewMu.TryLock() {
		fail(w, 409, "Git 检查正在进行，请稍后刷新")
		return
	}
	defer a.gitOverviewMu.Unlock()
	sources, projects, e := a.gitOverviewSources(projects)
	if e != nil {
		fail(w, 409, "本机 Git 源登记无效，未检查仓库")
		return
	}
	if len(projects) > 128 {
		fail(w, 409, "登记项目超过 Git 查看上限")
		return
	}
	target := r.PathValue("project")
	if target != "" {
		found := false
		for _, p := range projects {
			if p.ID == target {
				found = true
			}
		}
		if !found {
			fail(w, 404, "项目不存在")
			return
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 18*time.Second)
	defer cancel()
	if a.gitOverviewCache == nil {
		a.gitOverviewCache = map[string]gitOverviewCacheEntry{}
	}
	for id := range a.gitOverviewCache {
		found := false
		for _, p := range projects {
			if p.ID == id {
				found = true
				break
			}
		}
		if !found {
			delete(a.gitOverviewCache, id)
		}
	}
	result := []gitOverviewProject{}
	for _, p := range projects {
		if target != "" && p.ID != target {
			continue
		}
		entry := a.gitOverviewCache[p.ID]
		v := entry.item
		cfg, _ := json.Marshal(sources[p.ID])
		key := string(cfg)
		// Credentials, tokens, raw paths and Git stderr never enter the response.
		if target != "" || time.Since(entry.checked) > gitOverviewLocalTTL || v.ID == "" || entry.configKey != key || v.ReleaseRegistered != registered[p.ID] {
			next := a.gitOverviewLocal(ctx, p, sources[p.ID], registered[p.ID])
			identity, endpoint, status := gitOverviewEndpoint(next)
			prior := v.Remote
			if prior.Origin == identity && identity != "" {
				next.Remote = prior
			} else {
				next.Remote = gitOverviewRemote{Status: status, Origin: identity}
			}
			if target != "" && endpoint != "" {
				if !prior.AttemptedAt.IsZero() && prior.Origin == identity && time.Since(prior.AttemptedAt) < 10*time.Second {
					next.Remote = prior
				} else {
					next.Remote = a.gitOverviewRemoteCheck(ctx, identity, endpoint)
					if next.Remote.Status != "fresh" && prior.Origin == identity {
						next.Remote.CheckedAt = prior.CheckedAt
					}
				}
			}
			if next.Remote.Status == "fresh" && time.Since(next.Remote.CheckedAt) <= gitOverviewFresh {
				next.Release = gitOverviewApplyRemote(ctx, next.Release, next.Remote)
				if next.Development != nil {
					var d gitOverviewCheckout
					if next.Development.Role == "same_as_release" {
						d = next.Release
						d.Role = "same_as_release"
					} else {
						d = gitOverviewApplyRemote(ctx, *next.Development, next.Remote)
					}
					next.Development = &d
				}
				for i, wt := range next.Worktrees {
					next.Worktrees[i] = gitOverviewApplyRemote(ctx, wt, next.Remote)
				}
			}
			v = next
			entry = gitOverviewCacheEntry{item: v, checked: time.Now(), configKey: key}
			a.gitOverviewCache[p.ID] = entry
		}
		if v.Remote.Status == "fresh" && time.Since(v.Remote.CheckedAt) > gitOverviewFresh {
			v.Remote.Status = "stale"
			v.Remote.tips = nil
			v.Remote.Base = ""
			v.Remote.BranchCount = 0
			v = gitOverviewHideRemote(v)
		}
		result = append(result, v)
	}
	respond(w, 200, map[string]any{"projects": result, "checked_at": time.Now().UTC(), "read_only": true})
}
