package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const projectServicesFile = "project-services.json"
const projectServiceLimit = 32

// The owner-local registry is intentionally NOT editable by HTTP. A browser
// administrator can operate only a locally registered and hash-pinned
// LaunchAgent. Ports and display names are data, never command input.
type projectServiceEntry struct {
	ID             string `json:"id"`
	ProjectID      string `json:"project_id"`
	Name           string `json:"name"`
	Kind           string `json:"kind"`
	Label          string `json:"label,omitempty"`
	LocalPlistPath string `json:"local_plist_path,omitempty"`
	PlistSHA256    string `json:"plist_sha256,omitempty"`
	ProcessSHA256  string `json:"process_command_sha256,omitempty"`
	AllowControl   bool   `json:"allow_control,omitempty"`
	Ports          []int  `json:"ports"`
}

type projectServiceConfig struct {
	Version  int                   `json:"version"`
	Services []projectServiceEntry `json:"services"`
}

type projectServicePort struct {
	Port        int      `json:"port"`
	Status      string   `json:"status"`
	Addresses   []string `json:"addresses,omitempty"`
	ListenerPID int      `json:"listener_pid,omitempty"`
}

type projectServiceView struct {
	ID        string               `json:"id"`
	Name      string               `json:"name"`
	Kind      string               `json:"kind"`
	Label     string               `json:"label,omitempty"`
	Status    string               `json:"status"`
	PID       int                  `json:"pid,omitempty"`
	Health    string               `json:"health"`
	Identity  string               `json:"identity"`
	Loaded    bool                 `json:"loaded"`
	Message   string               `json:"message,omitempty"`
	Ports     []projectServicePort `json:"ports"`
	Actions   []string             `json:"actions"`
	Revision  string               `json:"revision"`
	CheckedAt time.Time            `json:"checked_at"`
}

type projectServiceGroup struct {
	ID       string               `json:"id"`
	Name     string               `json:"name"`
	Services []projectServiceView `json:"services"`
}

type projectServiceInventory struct {
	Configured bool                  `json:"configured"`
	Projects   []projectServiceGroup `json:"projects"`
	CheckedAt  time.Time             `json:"checked_at"`
}

type projectServiceObservation struct {
	// Never expose raw launchctl output: it can contain environment secrets.
	path, digest string
	loaded       bool
	pid          int
	status       string
	identity     string
	message      string
	ports        []projectServicePort
}

type projectServiceRuntime interface {
	observe(context.Context, projectServiceEntry) projectServiceObservation
	control(context.Context, projectServiceEntry, projectServiceObservation, string) error
}

// Read only a regular file belonging to the service account. The inode check
// avoids following a substituted path between inspection and open.
func readOwnerFile(path string, max int64, private bool) ([]byte, error) {
	before, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	stat, ok := before.Sys().(*syscall.Stat_t)
	if !ok || int(stat.Uid) != os.Getuid() || !before.Mode().IsRegular() ||
		before.Mode().Perm()&0022 != 0 || (private && before.Mode().Perm()&0077 != 0) {
		return nil, errors.New("unsafe owner-local file")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	after, err := f.Stat()
	if err != nil || !os.SameFile(before, after) || after.Size() > max {
		return nil, errors.New("owner-local file changed or too large")
	}
	raw, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil || int64(len(raw)) > max {
		return nil, errors.New("owner-local file unreadable or too large")
	}
	return raw, nil
}

var serviceLabelRE = regexp.MustCompile(`^com\.ioant\.[a-z0-9][a-z0-9.-]{0,110}$`)
var serviceDigestRE = regexp.MustCompile(`^[a-f0-9]{64}$`)

func decodeProjectServices(raw []byte, projects map[string]bool) (projectServiceConfig, error) {
	var cfg projectServiceConfig
	d := json.NewDecoder(strings.NewReader(string(raw)))
	d.DisallowUnknownFields()
	if err := d.Decode(&cfg); err != nil || d.Decode(new(any)) != io.EOF ||
		cfg.Version != 1 || len(cfg.Services) > projectServiceLimit {
		return cfg, errors.New("invalid registry schema")
	}
	ids, labels := map[string]bool{}, map[string]bool{}
	for _, item := range cfg.Services {
		if !slugRE.MatchString(item.ID) || ids[item.ID] || !projects[item.ProjectID] ||
			strings.TrimSpace(item.Name) == "" || len(item.Name) > 120 || len(item.Ports) > 8 {
			return cfg, errors.New("invalid or duplicate service or unknown project")
		}
		ids[item.ID] = true
		ports := map[int]bool{}
		for _, port := range item.Ports {
			if port < 1 || port > 65535 || ports[port] {
				return cfg, errors.New("invalid or duplicate port")
			}
			ports[port] = true
		}
		if item.Kind == "observe" {
			if item.Label != "" || item.LocalPlistPath != "" || item.AllowControl || item.PlistSHA256 != "" || len(item.Ports) == 0 ||
				(item.ProcessSHA256 != "" && !serviceDigestRE.MatchString(item.ProcessSHA256)) {
				return cfg, errors.New("port-only observations cannot grant control")
			}
			continue
		}
		// ILS must never stop itself. Controls are limited to explicit ioant
		// LaunchAgents, not to arbitrary system jobs or unrelated applications.
		if item.Kind != "launchd" || item.ProcessSHA256 != "" || !serviceLabelRE.MatchString(item.Label) ||
			labels[item.Label] || strings.HasPrefix(item.Label, "com.ioant.localservice") ||
			strings.HasPrefix(item.Label, "com.ioant.ils") ||
			(item.PlistSHA256 != "" && !serviceDigestRE.MatchString(item.PlistSHA256)) ||
			(item.LocalPlistPath != "" && (!filepath.IsAbs(item.LocalPlistPath) || !serviceDigestRE.MatchString(item.PlistSHA256))) ||
			(item.AllowControl && !serviceDigestRE.MatchString(item.PlistSHA256)) {
			return cfg, errors.New("invalid LaunchAgent identity or control approval")
		}
		labels[item.Label] = true
	}
	return cfg, nil
}

func (a *App) readProjectServiceRegistry() (projectServiceConfig, []Project, bool, error) {
	a.mu.RLock()
	projects := append([]Project(nil), a.state.Projects...)
	a.mu.RUnlock()
	projectIDs := make(map[string]bool, len(projects))
	for _, p := range projects {
		projectIDs[p.ID] = true
	}
	raw, err := readOwnerFile(filepath.Join(a.data, projectServicesFile), 64*1024, true)
	if errors.Is(err, os.ErrNotExist) {
		return projectServiceConfig{Version: 1}, projects, false, nil
	}
	if err != nil {
		return projectServiceConfig{}, projects, false, err
	}
	cfg, err := decodeProjectServices(raw, projectIDs)
	return cfg, projects, true, err
}

type macProjectServiceRuntime struct{}

func projectServiceCommand(ctx context.Context, executable string, args ...string) ([]byte, error) {
	limited, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	return exec.CommandContext(limited, executable, args...).CombinedOutput()
}

func projectServiceControlCommand(ctx context.Context, executable string, args ...string) ([]byte, error) {
	// launchd may intentionally throttle an immediate restart for ten seconds.
	// Bound the one operation, but do not cancel a normal throttle or replay it.
	limited, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	return exec.CommandContext(limited, executable, args...).CombinedOutput()
}

// Existing project-owned runtime plists may live outside LaunchAgents.
// Accept only an exact hash-pinned, owner-local plist under the two designated
// application/workspace roots. The browser cannot set this path.
func projectServiceAgentPath(item projectServiceEntry) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	if item.LocalPlistPath == "" {
		return filepath.Join(home, "Library", "LaunchAgents", item.Label+".plist"), nil
	}
	path := item.LocalPlistPath
	if filepath.Clean(path) != path || !filepath.IsAbs(path) || filepath.Ext(path) != ".plist" || !serviceDigestRE.MatchString(item.PlistSHA256) {
		return "", errors.New("invalid external launch agent path")
	}
	for _, root := range []string{filepath.Join(home, "Library", "Application Support"), filepath.Join(home, "Documents", "workspace")} {
		rel, err := filepath.Rel(root, path)
		if err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
			return path, nil
		}
	}
	return "", errors.New("launch agent path outside owner project roots")
}

func projectServiceAgentIdentity(ctx context.Context, item projectServiceEntry) (string, string, error) {
	path, err := projectServiceAgentPath(item)
	if err != nil || os.Getuid() == 0 {
		return "", "", errors.New("invalid LaunchAgent home")
	}
	// No owner-pinned plist path may be redirected through a symlink.
	real, err := filepath.EvalSymlinks(path)
	if err != nil || real != path {
		return "", "", errors.New("LaunchAgent file missing or redirected")
	}
	raw, err := readOwnerFile(path, 256*1024, false)
	if err != nil {
		return "", "", err
	}
	hash := sha256.Sum256(raw)
	digest := hex.EncodeToString(hash[:])
	if item.PlistSHA256 != "" && digest != item.PlistSHA256 {
		return "", "", errors.New("registered LaunchAgent hash changed")
	}
	label, err := projectServiceCommand(ctx, "/usr/bin/plutil", "-extract", "Label", "raw", "-o", "-", path)
	if err != nil || strings.TrimSpace(string(label)) != item.Label {
		return "", "", errors.New("LaunchAgent label mismatch")
	}
	// Re-read after plutil to reject a changed file.
	raw2, err := readOwnerFile(path, 256*1024, false)
	if err != nil || sha256.Sum256(raw2) != hash {
		return "", "", errors.New("LaunchAgent file changed")
	}
	return path, digest, nil
}

func projectServiceTarget(label string) string {
	return fmt.Sprintf("gui/%d/%s", os.Getuid(), label)
}

func parseProjectServicePrint(raw string) (path, kind, state string, pid int) {
	// Only top-level properties from launchctl print; nested environment and
	// other subordinate "pid"/"state" values must not establish identity.
	indent := ""
	for _, line := range strings.Split(raw, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "path = ") {
			indent = line[:len(line)-len(strings.TrimLeft(line, " \t"))]
			break
		}
	}
	if indent == "" {
		return
	}
	for _, line := range strings.Split(raw, "\n") {
		if !strings.HasPrefix(line, indent) {
			continue
		}
		s := strings.TrimPrefix(line, indent)
		switch {
		case strings.HasPrefix(s, "path = "):
			path = strings.TrimPrefix(s, "path = ")
		case strings.HasPrefix(s, "type = "):
			kind = strings.TrimPrefix(s, "type = ")
		case strings.HasPrefix(s, "state = "):
			state = strings.TrimPrefix(s, "state = ")
		case strings.HasPrefix(s, "pid = "):
			pid, _ = strconv.Atoi(strings.TrimPrefix(s, "pid = "))
		}
	}
	return
}

// The listener identity and reachable address are separate evidence. Only probe
// numeric addresses actually assigned to this computer; never accept a host
// from browser input or dial a stale/reassigned LAN address.
func projectServiceLocalAddresses() map[string]bool {
	out := map[string]bool{"127.0.0.1": true, "::1": true}
	if addrs, err := net.InterfaceAddrs(); err == nil {
		for _, a := range addrs {
			if ip, _, err := net.ParseCIDR(a.String()); err == nil {
				out[ip.String()] = true
			}
		}
	}
	return out
}
func projectServiceListenerAddresses(raw string, pid, port int) []string {
	result := []string{}
	seen := map[string]bool{}
	matched := false
	for _, line := range strings.Split(raw, "\n") {
		if strings.HasPrefix(line, "p") {
			matched = line == fmt.Sprintf("p%d", pid)
			continue
		}
		if !matched || !strings.HasPrefix(line, "n") {
			continue
		}
		host, p, err := net.SplitHostPort(strings.TrimPrefix(line, "n"))
		if err != nil || p != strconv.Itoa(port) {
			continue
		}
		if host != "*" {
			ip := net.ParseIP(host)
			if ip == nil {
				continue
			}
			host = ip.String()
		}
		if !seen[host] {
			seen[host] = true
			result = append(result, host)
		}
	}
	return result
}
func projectServiceListenerPIDs(raw string) []int {
	result := []int{}
	seen := map[int]bool{}
	for _, line := range strings.Split(raw, "\n") {
		if !strings.HasPrefix(line, "p") {
			continue
		}
		pid, err := strconv.Atoi(strings.TrimPrefix(line, "p"))
		if err == nil && pid > 0 && !seen[pid] {
			seen[pid] = true
			result = append(result, pid)
		}
	}
	return result
}
func projectServiceIsChild(ctx context.Context, pid, parent int) bool {
	for step := 0; step < 8 && pid > 1 && ctx.Err() == nil; step++ {
		if pid == parent {
			return true
		}
		raw, err := projectServiceCommand(ctx, "/bin/ps", "-p", strconv.Itoa(pid), "-o", "uid=", "-o", "ppid=")
		f := strings.Fields(string(raw))
		if err != nil || len(f) != 2 {
			return false
		}
		uid, e1 := strconv.Atoi(f[0])
		ppid, e2 := strconv.Atoi(f[1])
		if e1 != nil || e2 != nil || uid != os.Getuid() || ppid == pid {
			return false
		}
		pid = ppid
	}
	return false
}

func projectServicePorts(ctx context.Context, ports []int, pid int) []projectServicePort {
	out := make([]projectServicePort, len(ports))
	local := projectServiceLocalAddresses()
	var wg sync.WaitGroup
	for i, port := range ports {
		wg.Add(1)
		go func(i, port int) {
			defer wg.Done()
			out[i] = projectServicePort{Port: port, Status: "unknown"}
			if ctx.Err() != nil {
				return
			}
			targets := []string{"127.0.0.1", "::1"}
			owned := false
			if pid > 0 {
				listenerPID := pid
				raw, err := projectServiceCommand(ctx, "/usr/sbin/lsof", "-nP", "-a", "-p", strconv.Itoa(pid), "-iTCP:"+strconv.Itoa(port), "-sTCP:LISTEN", "-Fpn")
				addresses := []string{}
				if err == nil {
					addresses = projectServiceListenerAddresses(string(raw), pid, port)
				}
				if len(addresses) == 0 {
					// LaunchAgents can be shell wrappers. A distinct listener is
					// attributable only through the live same-owner parent chain.
					all, e := projectServiceCommand(ctx, "/usr/sbin/lsof", "-nP", "-iTCP:"+strconv.Itoa(port), "-sTCP:LISTEN", "-Fpn")
					if e == nil {
						candidate := 0
						for _, c := range projectServiceListenerPIDs(string(all)) {
							if c != pid && projectServiceIsChild(ctx, c, pid) {
								if candidate != 0 {
									candidate = 0
									break
								}
								candidate = c
							}
						}
						if candidate > 0 {
							listenerPID = candidate
							addresses = projectServiceListenerAddresses(string(all), candidate, port)
						}
					}
				}
				if len(addresses) > 0 {
					owned = true
					out[i].Addresses = addresses
					out[i].ListenerPID = listenerPID
					targets = nil
					for _, address := range addresses {
						if address == "*" || address == "0.0.0.0" || address == "::" {
							targets = append(targets, "127.0.0.1", "::1")
						} else if local[address] {
							targets = append(targets, address)
						}
					}
				}
			}

			for _, address := range targets {
				conn, err := (&net.Dialer{Timeout: 300 * time.Millisecond}).DialContext(ctx, "tcp", net.JoinHostPort(address, strconv.Itoa(port)))
				if err != nil {
					continue
				}
				_ = conn.Close()
				out[i].Status = "reachable_unverified"
				if owned {
					out[i].Status = "owned_listener"
				}
				return
			}
			if ctx.Err() != nil {
				return
			}
			if owned {
				out[i].Status = "owned_listener_unreachable"
				return
			}
			// Even a non-loopback-only listener must block a new service from starting.
			raw, err := projectServiceCommand(ctx, "/usr/sbin/lsof", "-nP", "-iTCP:"+strconv.Itoa(port), "-sTCP:LISTEN", "-Fp")
			if err == nil && len(projectServiceListenerPIDs(string(raw))) > 0 {
				out[i].Status = "listener_unverified"
				return
			}
			out[i].Status = "unreachable"
		}(i, port)
	}
	wg.Wait()
	return out
}

// Read-only process attribution by declared local listener ports and an exact
// owner-pinned command hash. Never expose command lines or operate this PID.
func projectServiceObservedProcess(ctx context.Context, item projectServiceEntry) int {
	if runtime.GOOS != "darwin" || item.ProcessSHA256 == "" {
		return 0
	}
	pid := 0
	for _, port := range item.Ports {
		raw, err := projectServiceCommand(ctx, "/usr/sbin/lsof", "-nP", "-iTCP:"+strconv.Itoa(port), "-sTCP:LISTEN", "-Fp")
		if err != nil {
			return 0
		}
		owner := 0
		for _, line := range strings.Split(string(raw), "\n") {
			if !strings.HasPrefix(line, "p") {
				continue
			}
			candidate, err := strconv.Atoi(strings.TrimPrefix(line, "p"))
			if err != nil || candidate <= 0 || (owner != 0 && owner != candidate) {
				return 0
			}
			owner = candidate
		}
		if owner == 0 || (pid != 0 && owner != pid) {
			return 0
		}
		pid = owner
	}
	raw, err := projectServiceCommand(ctx, "/bin/ps", "-ww", "-p", strconv.Itoa(pid), "-o", "uid=", "-o", "command=")
	if err != nil || !projectServiceMatchesProcess(string(raw), os.Getuid(), item.ProcessSHA256) {
		return 0
	}
	return pid
}

func projectServiceMatchesProcess(raw string, uid int, expected string) bool {
	line := strings.TrimSpace(raw)
	breakAt := strings.IndexAny(line, " \t")
	if breakAt < 1 || strings.Contains(line, "\n") {
		return false
	}
	owner, err := strconv.Atoi(line[:breakAt])
	if err != nil || owner != uid {
		return false
	}
	command := strings.TrimSpace(line[breakAt:])
	digest := sha256.Sum256([]byte(command))
	return command != "" && hex.EncodeToString(digest[:]) == expected
}

func (macProjectServiceRuntime) observe(ctx context.Context, item projectServiceEntry) projectServiceObservation {
	o := projectServiceObservation{status: "unknown", identity: "unverified"}
	if item.Kind == "observe" {
		o.status, o.identity = "observed", "port_only"
		o.message = "仅观察本机端口，尚未确认进程身份；不提供启停操作。"
		if pid := projectServiceObservedProcess(ctx, item); pid > 0 {
			o.status, o.identity, o.pid = "running", "process_verified", pid
			o.digest = item.ProcessSHA256
			o.message = "已核实本机进程及声明监听端口；此服务仅提供观察，不自动接管进程。"
		}
	} else if runtime.GOOS != "darwin" {
		o.message = "本机不是 macOS，无法验证 LaunchAgent。"
	} else if path, digest, err := projectServiceAgentIdentity(ctx, item); err != nil {
		o.message = "LaunchAgent 文件身份尚未核实，请检查本机登记。"
	} else {
		o.path, o.digest = path, digest
		raw, err := projectServiceCommand(ctx, "/bin/launchctl", "print", projectServiceTarget(item.Label))
		if err == nil {
			jobPath, kind, _, pid := parseProjectServicePrint(string(raw))
			if jobPath == path && kind == "LaunchAgent" {
				o.identity, o.loaded, o.pid = "verified", true, pid
				o.status = "loaded"
				if pid > 0 {
					o.status = "running"
				}
			} else {
				o.message = "已加载任务的身份与登记文件不一致，禁止操作。"
			}
		} else if strings.Contains(string(raw), fmt.Sprintf("Could not find service %q in domain", item.Label)) {
			o.status, o.identity = "stopped", "verified"
		} else {
			o.message = "无法确认 launchd 状态，禁止操作。"
		}
	}
	o.ports = projectServicePorts(ctx, item.Ports, o.pid)
	if o.identity == "process_verified" {
		for _, p := range o.ports {
			if p.Status != "owned_listener" && p.Status != "owned_listener_unreachable" {
				o.status, o.identity, o.pid, o.digest = "observed", "port_only", 0, ""
				o.message = "采样时监听进程发生变化；未核实进程身份。"
				break
			}
		}
	}
	return o
}

func (rt macProjectServiceRuntime) control(ctx context.Context, item projectServiceEntry, previous projectServiceObservation, action string) error {
	// Independently re-check identity and loaded state immediately before the
	// operation; the client-supplied revision alone is not sufficient.
	current := rt.observe(ctx, item)
	if !item.AllowControl || current.identity != "verified" || current.digest != item.PlistSHA256 ||
		current.path != previous.path || current.loaded != previous.loaded || current.pid != previous.pid ||
		current.status != previous.status || !containsProjectServiceAction(projectServiceActions(item, current), action) {
		return errors.New("服务状态或身份已改变，请刷新")
	}
	target := projectServiceTarget(item.Label)
	domain := fmt.Sprintf("gui/%d", os.Getuid())
	switch action {
	case "start":
		if !current.loaded {
			// bootstrap may automatically start RunAtLoad agents.
			if _, err := projectServiceControlCommand(ctx, "/bin/launchctl", "bootstrap", domain, current.path); err != nil {
				return errors.New("加载服务未确认")
			}
		}
		if _, err := projectServiceControlCommand(ctx, "/bin/launchctl", "kickstart", target); err != nil {
			return errors.New("启动服务未确认")
		}
	case "stop":
		if _, err := projectServiceControlCommand(ctx, "/bin/launchctl", "bootout", target); err != nil {
			return errors.New("停止服务未确认")
		}
	case "restart":
		if _, err := projectServiceControlCommand(ctx, "/bin/launchctl", "kickstart", "-k", target); err != nil {
			return errors.New("重启服务未确认")
		}
	default:
		return errors.New("不支持的操作")
	}
	return nil
}

func projectServiceActions(item projectServiceEntry, o projectServiceObservation) []string {
	actions := []string{}
	if !item.AllowControl || item.Kind != "launchd" || !serviceDigestRE.MatchString(item.PlistSHA256) ||
		o.identity != "verified" || item.PlistSHA256 != o.digest {
		return actions
	}
	switch o.status {
	case "running":
		actions = append(actions, "stop", "restart")
	case "loaded":
		actions = append(actions, "stop")
		fallthrough
	case "stopped":
		// An unowned listener on a declared port may be an unrelated service:
		// never try starting into a known or uncertain conflict.
		for _, p := range o.ports {
			if p.Status != "unreachable" {
				return actions
			}
		}
		actions = append(actions, "start")
	}
	return actions
}

func containsProjectServiceAction(actions []string, action string) bool {
	for _, enabled := range actions {
		if enabled == action {
			return true
		}
	}
	return false
}

func projectServiceVersion(item projectServiceEntry, o projectServiceObservation) string {
	raw, _ := json.Marshal(struct {
		Entry    projectServiceEntry
		Digest   string
		Status   string
		Identity string
		Path     string
		Loaded   bool
		PID      int
		Actions  []string
	}{item, o.digest, o.status, o.identity, o.path, o.loaded, o.pid, projectServiceActions(item, o)})
	hash := sha256.Sum256(raw)
	return hex.EncodeToString(hash[:])
}

func newProjectServiceView(item projectServiceEntry, o projectServiceObservation) projectServiceView {
	health := "unverified"
	if len(o.ports) == 0 {
		health = "not_configured"
	} else {
		owned, allReachable, allDown := true, true, true
		for _, p := range o.ports {
			owned = owned && p.Status == "owned_listener"
			allReachable = allReachable && (p.Status == "owned_listener" || p.Status == "reachable_unverified")
			allDown = allDown && (p.Status == "unreachable" || p.Status == "owned_listener_unreachable")
		}
		switch {
		case owned && o.status == "running" && (o.identity == "verified" || o.identity == "process_verified"):
			health = "listener_verified"
		case allReachable:
			health = "reachable_unverified"
		case allDown:
			health = "unreachable"
		}
	}
	return projectServiceView{
		ID: item.ID, Name: item.Name, Kind: item.Kind, Label: item.Label,
		Status: o.status, PID: o.pid, Identity: o.identity, Loaded: o.loaded,
		Health: health, Message: o.message, Ports: o.ports,
		Actions: projectServiceActions(item, o), Revision: projectServiceVersion(item, o), CheckedAt: time.Now().UTC(),
	}
}

func (a *App) projectServicesRuntime() projectServiceRuntime {
	if a.projectRuntime != nil {
		return a.projectRuntime
	}
	return macProjectServiceRuntime{}
}

func (a *App) listProjectServices(w http.ResponseWriter, r *http.Request) {
	if !a.authorized(w, r) {
		return
	}
	cfg, projects, configured, err := a.readProjectServiceRegistry()
	if err != nil {
		fail(w, 409, "本机项目服务登记无效，未运行任何控制操作")
		return
	}
	groups := make([]projectServiceGroup, len(projects))
	indexes := map[string]int{}
	for i, p := range projects {
		groups[i] = projectServiceGroup{ID: p.ID, Name: p.Name, Services: []projectServiceView{}}
		indexes[p.ID] = i
	}
	// Batch probes are bounded and only use owner-local registered services.
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	rt := a.projectServicesRuntime()
	results := make([]projectServiceView, len(cfg.Services))
	var wg sync.WaitGroup
	limit := make(chan struct{}, 4)
	for i, item := range cfg.Services {
		wg.Add(1)
		go func(i int, item projectServiceEntry) {
			defer wg.Done()
			select {
			case limit <- struct{}{}:
				defer func() { <-limit }()
				results[i] = newProjectServiceView(item, rt.observe(ctx, item))
			case <-ctx.Done():
				results[i] = newProjectServiceView(item, projectServiceObservation{status: "unknown", identity: "unverified", message: "采样超时，等待刷新", ports: []projectServicePort{}})
			}
		}(i, item)
	}
	wg.Wait()
	for i, item := range cfg.Services {
		group := indexes[item.ProjectID]
		groups[group].Services = append(groups[group].Services, results[i])
	}
	respond(w, 200, projectServiceInventory{Configured: configured, Projects: groups, CheckedAt: time.Now().UTC()})
}

func (a *App) auditProjectService(record map[string]any) error {
	record["recorded_at"] = time.Now().UTC()
	raw, err := json.Marshal(record)
	if err != nil {
		return err
	}
	path := filepath.Join(a.data, "project-service-audit.jsonl")
	if before, err := os.Lstat(path); err == nil {
		stat, ok := before.Sys().(*syscall.Stat_t)
		if !ok || int(stat.Uid) != os.Getuid() || !before.Mode().IsRegular() || before.Mode().Perm()&0077 != 0 {
			return errors.New("unsafe service audit")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err = f.Write(append(raw, '\n')); err != nil {
		return err
	}
	return f.Sync()
}

func projectServiceReceiptVerified(action string, before, after projectServiceObservation) bool {
	if after.identity != "verified" || before.digest != after.digest || before.path != after.path {
		return false
	}
	switch action {
	case "start":
		return after.status == "running" && after.pid > 0
	case "stop":
		return after.status == "stopped" && !after.loaded
	case "restart":
		return after.status == "running" && after.pid > 0 && before.pid != after.pid
	default:
		return false
	}
}

func (a *App) controlProjectService(w http.ResponseWriter, r *http.Request) {
	if !a.authorized(w, r) {
		return
	}
	var req struct {
		Action           string `json:"action"`
		ExpectedRevision string `json:"expected_revision"`
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	d.DisallowUnknownFields()
	if err := d.Decode(&req); err != nil || d.Decode(new(any)) != io.EOF ||
		!containsProjectServiceAction([]string{"start", "stop", "restart"}, req.Action) ||
		!serviceDigestRE.MatchString(req.ExpectedRevision) {
		fail(w, 400, "无效服务操作请求")
		return
	}
	// Serialize mutations; repeated clicks with a stale observed revision
	// cannot race or hit the replacement service.
	a.projectServiceMu.Lock()
	defer a.projectServiceMu.Unlock()
	cfg, _, _, err := a.readProjectServiceRegistry()
	if err != nil {
		fail(w, 409, "本机项目服务登记无效")
		return
	}
	var item *projectServiceEntry
	for _, candidate := range cfg.Services {
		if candidate.ID == r.PathValue("service") && candidate.ProjectID == r.PathValue("project") {
			item = &candidate
			break
		}
	}
	if item == nil {
		fail(w, 404, "未登记此项目服务")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 32*time.Second)
	defer cancel()
	rt := a.projectServicesRuntime()
	before := rt.observe(ctx, *item)
	if req.ExpectedRevision != projectServiceVersion(*item, before) ||
		!containsProjectServiceAction(projectServiceActions(*item, before), req.Action) {
		fail(w, 409, "服务身份或状态已改变，或未授权此操作；请刷新")
		return
	}
	record := map[string]any{"project_id": item.ProjectID, "service_id": item.ID, "action": req.Action, "revision": req.ExpectedRevision, "stage": "requested"}
	if err := a.auditProjectService(record); err != nil {
		fail(w, 500, "无法写入本机审计记录，尚未执行")
		return
	}
	actionErr := rt.control(ctx, *item, before, req.Action)
	// Never report final success solely from a launchctl exit code.
	after := rt.observe(ctx, *item)
	verified := actionErr == nil && projectServiceReceiptVerified(req.Action, before, after)
	// Asynchronous launchd state may lag a successful operation. Observe only,
	// never replay the action. A caller that times out gets an uncertain receipt.
	for attempt := 0; actionErr == nil && !verified && attempt < 3 && ctx.Err() == nil; attempt++ {
		timer := time.NewTimer(350 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
		case <-timer.C:
		}
		if ctx.Err() == nil {
			after = rt.observe(ctx, *item)
			verified = projectServiceReceiptVerified(req.Action, before, after)
		}
	}
	record["stage"], record["verified"], record["observed_status"] = "observed", verified, after.status
	auditErr := a.auditProjectService(record)
	message := "命令后已核实服务状态"
	if !verified {
		message = "结果尚未核实；请刷新后确认，不要盲目重试"
		if actionErr != nil {
			message = actionErr.Error() + "；请刷新状态"
		}
	}
	if auditErr != nil {
		verified = false
		message = "操作后审计写入失败，结果待核实；请刷新状态"
	}
	respond(w, 200, map[string]any{"verified": verified, "message": message, "service": newProjectServiceView(*item, after)})
}

func (a *App) registerProjectServiceRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/project-services", a.listProjectServices)
	mux.HandleFunc("POST /api/projects/{project}/services/{service}/control", a.controlProjectService)
}
