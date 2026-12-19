// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package gpu

// GPU server configuration path expansion, file loading, and public redaction (split from config.go).

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/user"
	"runtime"
	"strings"
	"syscall"
	"unicode/utf8"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pyos"
)

// ---------------------------------------------------------------- loading

const cfgWindows = runtime.GOOS == "windows"

// purePath is str(Path(p)): separators collapsed, "." parts dropped, no
// trailing separator ("\" separators and drives on Windows).
func cfgPurePath(p string) string {
	sep := "/"
	drive, root := "", ""
	rest := p
	if cfgWindows {
		sep = `\`
		rest = strings.ReplaceAll(p, "/", `\`)
		if strings.HasPrefix(rest, `\\`) && !strings.HasPrefix(rest, `\\\`) {
			// UNC: \\server\share is the drive.
			parts := strings.SplitN(rest[2:], `\`, 3)
			if len(parts) >= 2 && parts[0] != "" && parts[1] != "" {
				drive = `\\` + parts[0] + `\` + parts[1]
				rest = ""
				if len(parts) == 3 {
					rest = `\` + parts[2]
				}
			}
		} else if len(rest) >= 2 && rest[1] == ':' {
			drive, rest = rest[:2], rest[2:]
		}
		if strings.HasPrefix(rest, `\`) {
			root = `\`
		}
		if drive != "" && strings.HasPrefix(drive, `\\`) {
			root = `\`
		}
	} else if strings.HasPrefix(rest, "/") {
		root = "/"
		if strings.HasPrefix(rest, "//") && !strings.HasPrefix(rest, "///") {
			root = "//"
		}
	}
	var parts []string
	for _, part := range strings.Split(rest, sep) {
		if part != "" && part != "." {
			parts = append(parts, part)
		}
	}
	out := drive + root + strings.Join(parts, sep)
	if drive != "" && strings.HasPrefix(drive, `\\`) && len(parts) == 0 {
		out = drive + `\`
	}
	if out == "" {
		return "."
	}
	return out
}

// Windows: the MSVC CRT's _dosmaperr table (what open() reports); POSIX
// errnos pass through.
var winErrno = map[int]int{
	1: 22, 2: 2, 3: 2, 4: 24, 5: 13, 6: 9, 7: 12, 8: 12, 9: 12, 10: 7, 11: 8, 12: 22, 13: 22,
	15: 2, 16: 13, 17: 18, 18: 2, 33: 13, 53: 2, 65: 13, 67: 2, 80: 17, 82: 13, 83: 13, 87: 22,
	89: 11, 108: 13, 109: 32, 112: 28, 114: 9, 128: 10, 129: 10, 130: 9, 131: 22, 132: 13,
	145: 41, 158: 13, 161: 2, 164: 11, 167: 13, 183: 17, 206: 2, 215: 11, 1816: 12,
}

var strerrorWin = map[int]string{
	1: "Operation not permitted", 2: "No such file or directory", 5: "Input/output error",
	7: "Arg list too long", 8: "Exec format error", 9: "Bad file descriptor", 10: "No child processes",
	11: "Resource temporarily unavailable", 12: "Not enough space", 13: "Permission denied",
	17: "File exists", 18: "Improper link", 22: "Invalid argument", 24: "Too many open files",
	28: "No space left on device", 32: "Broken pipe", 38: "Filename too long", 41: "Directory not empty",
}

var strerrorPosix = map[int]string{
	1: "Operation not permitted", 2: "No such file or directory", 4: "Interrupted system call",
	5: "Input/output error", 6: "No such device or address", 9: "Bad file descriptor",
	11: "Resource temporarily unavailable", 12: "Cannot allocate memory", 13: "Permission denied",
	16: "Device or resource busy", 19: "No such device", 20: "Not a directory", 21: "Is a directory",
	22: "Invalid argument", 23: "Too many open files in system", 24: "Too many open files",
	26: "Text file busy", 36: "File name too long", 40: "Too many levels of symbolic links",
	75: "Value too large for defined data type", 95: "Operation not supported",
	116: "Stale file handle", 121: "Remote I/O error",
}

func cfgPyErrno(err error) (int, string, bool) {
	var errno syscall.Errno
	if !errors.As(err, &errno) {
		return 0, "", false
	}
	code := int(errno)
	if cfgWindows {
		mapped, ok := winErrno[code]
		switch {
		case ok:
			code = mapped
		case code >= 19 && code <= 36:
			code = 13
		case code >= 188 && code <= 202:
			code = 8
		default:
			code = 22
		}
		if msg, ok := strerrorWin[code]; ok {
			return code, msg, true
		}
		return code, "Unknown error", true
	}
	if msg, ok := strerrorPosix[code]; ok {
		return code, msg, true
	}
	return code, errno.Error(), true
}

// osErrorText is str(OSError) for a failed operation on filename.
func cfgOsErrorText(err error, filename string) string {
	code, msg, ok := cfgPyErrno(err)
	if !ok {
		return err.Error()
	}
	if filename == "" {
		return fmt.Sprintf("[Errno %d] %s", code, msg)
	}
	return fmt.Sprintf("[Errno %d] %s: %s", code, msg, pyjson.Repr(filename))
}

// PythonError is a non-ConfigError exception load_config lets escape:
// ValueError for a path with a NUL, RuntimeError when "~user" cannot be
// expanded.
type PythonError struct{ Type, Msg string }

func (e *PythonError) Error() string { return e.Msg }

// cfgExpandUser is Path(p).expanduser() (Python 3.10) on str(Path(p)).
func cfgExpandUser(p string) (string, error) {
	if !strings.HasPrefix(p, "~") {
		return p, nil
	}
	sep := "/"
	if cfgWindows {
		sep = `\`
	}
	first, rest, _ := strings.Cut(p, sep)
	if first == "~" {
		return pyos.ExpandUser(p), nil
	}
	fail := &PythonError{"RuntimeError", "Could not determine home directory."}
	username := first[1:]
	var home string
	if cfgWindows {
		// ntpath.expanduser: swap the last part of the current home.
		home = pyos.Home()
		if home == "" {
			return "", fail
		}
		if username != os.Getenv("USERNAME") {
			i := strings.LastIndexAny(home, `\/`)
			if os.Getenv("USERNAME") != home[i+1:] {
				return "", fail
			}
			home = home[:i+1] + username
		}
	} else {
		u, err := user.Lookup(username)
		if err != nil {
			return "", fail
		}
		home = strings.TrimRight(u.HomeDir, "/")
		if home == "" {
			home = "/"
		}
	}
	if !strings.Contains(p, sep) {
		return home, nil
	}
	return home + sep + rest, nil
}

// LoadConfig is load_config(path).  A missing file is a ConfigError with
// NotFound set and the path as message; a NUL in the path or an unknown
// "~user" gives a *PythonError (not a ConfigError, as in CPython).
func LoadConfig(path string) (*pyjson.Object, error) {
	expanded, err := cfgExpandUser(cfgPurePath(path))
	if err != nil {
		return nil, err
	}
	target := cfgPurePath(expanded)
	if strings.ContainsRune(target, 0) {
		return nil, &PythonError{"ValueError", "embedded null character"}
	}
	f, err := os.Open(target)
	if err != nil {
		if code, _, ok := cfgPyErrno(err); ok && code == 2 {
			return nil, &ConfigError{Msg: target, NotFound: true}
		}
		return nil, cfgErr("cannot read %s: %s", target, cfgOsErrorText(err, target))
	}
	defer f.Close()
	if fi, err := f.Stat(); err == nil && fi.IsDir() {
		if cfgWindows {
			return nil, cfgErr("cannot read %s: [Errno 13] Permission denied: %s", target, pyjson.Repr(target))
		}
		return nil, cfgErr("cannot read %s: [Errno 21] Is a directory: %s", target, pyjson.Repr(target))
	}
	raw, err := io.ReadAll(io.LimitReader(f, MaxConfigBytes+1))
	if err != nil {
		return nil, cfgErr("cannot read %s: %s", target, cfgOsErrorText(err, ""))
	}
	if len(raw) > MaxConfigBytes {
		return nil, cfgErr("%s is larger than %d KiB", target, MaxConfigBytes/1024)
	}
	raw = []byte(strings.TrimPrefix(string(raw), "\ufeff"))
	if !utf8.Valid(raw) {
		return nil, cfgErr("%s is not valid UTF-8", target)
	}
	parsed, err := ParseYAML(string(raw))
	if err != nil {
		return nil, err
	}
	return Validate(parsed)
}

var publicServerFields = []string{"name", "host", "port", "user", "tags", "note", "enabled", "no_dispatch", "timeout_seconds",
	"backend", "gpu", "scope", "projects", "owner", "allowed_users", "allowed_teams"}

// PublicServer is public_server(server): only the documented fields.
// backend_config is intentionally excluded so admin script paths are never leaked.
func PublicServer(server *pyjson.Object) *pyjson.Object {
	out := pyjson.NewObject()
	for _, k := range publicServerFields {
		if v, ok := server.Get(k); ok {
			out.Set(k, v)
		}
	}
	return out
}

func cfgBackendConfig(backend string, raw any, label string) (*pyjson.Object, error) {
	m, err := cfgRequireMapping(raw, label)
	if err != nil {
		return nil, err
	}
	for _, k := range m.Keys() {
		if cfgSecretField(k) {
			return nil, cfgErr("credential field %s is not supported in %s", pyjson.Repr(k), label)
		}
	}
	out := pyjson.NewObject()
	switch backend {
	case "external_script":
		allowed := []string{"script", "timeout_seconds", "submit_timeout_seconds", "probe", "telemetry_level", "inject_ark_env"}
		if err := cfgCheckFields(m, allowed, label); err != nil {
			return nil, err
		}
		script, err := cfgText(m.Value("script"), label+".script", 240, false)
		if err != nil {
			return nil, err
		}
		if !cfgAbsNoDotDot(script) {
			return nil, cfgErr("%s.script must be an absolute POSIX path without '..'", label)
		}
		out.Set("script", script)
		if v, ok := m.Get("timeout_seconds"); ok && v != nil {
			n, err := cfgInteger(v, label+".timeout_seconds", 1, 300)
			if err != nil {
				return nil, err
			}
			out.Set("timeout_seconds", n)
		}
		if v, ok := m.Get("submit_timeout_seconds"); ok && v != nil {
			n, err := cfgInteger(v, label+".submit_timeout_seconds", 1, 600)
			if err != nil {
				return nil, err
			}
			out.Set("submit_timeout_seconds", n)
		}
		if v, ok := m.Get("probe"); ok && v != nil {
			b, err := cfgBoolean(v, label+".probe")
			if err != nil {
				return nil, err
			}
			out.Set("probe", b)
		}
		if v, ok := m.Get("inject_ark_env"); ok && v != nil {
			b, err := cfgBoolean(v, label+".inject_ark_env")
			if err != nil {
				return nil, err
			}
			out.Set("inject_ark_env", b)
		}
		if v, ok := m.Get("telemetry_level"); ok && v != nil {
			tl, err := cfgText(v, label+".telemetry_level", 20, false)
			if err != nil {
				return nil, err
			}
			if tl != "external" && tl != "none" {
				return nil, cfgErr("%s.telemetry_level must be 'external' or 'none'", label)
			}
			out.Set("telemetry_level", tl)
		}
	case "slurm":
		allowed := []string{"partition", "account", "qos", "sbatch_args", "state_dir", "probe_sinfo", "local"}
		if err := cfgCheckFields(m, allowed, label); err != nil {
			return nil, err
		}
		for _, key := range []string{"partition", "account", "qos"} {
			if v, ok := m.Get(key); ok && v != nil {
				s, err := cfgText(v, label+"."+key, 128, true)
				if err != nil {
					return nil, err
				}
				if s != "" && !slurmTokenRE.MatchString(s) {
					return nil, cfgErr("%s.%s contains invalid characters", label, key)
				}
				if s != "" {
					out.Set(key, s)
				}
			}
		}
		if v, ok := m.Get("sbatch_args"); ok && v != nil {
			list, ok := v.([]any)
			if !ok {
				return nil, cfgErr("%s.sbatch_args must be a list of strings", label)
			}
			if len(list) > 16 {
				return nil, cfgErr("%s.sbatch_args can have at most 16 items", label)
			}
			args := make([]any, 0, len(list))
			for _, item := range list {
				s, err := cfgText(item, label+".sbatch_args", 120, false)
				if err != nil {
					return nil, err
				}
				if !strings.HasPrefix(s, "-") || strings.ContainsAny(s, "\r\n;`$|&<>") {
					return nil, cfgErr("%s.sbatch_args entry %s is not a safe sbatch flag", label, pyjson.Repr(s))
				}
				args = append(args, s)
			}
			out.Set("sbatch_args", args)
		}
		if v, ok := m.Get("state_dir"); ok && v != nil {
			sd, err := cfgText(v, label+".state_dir", 240, false)
			if err != nil {
				return nil, err
			}
			if !cfgAbsNoDotDot(sd) {
				return nil, cfgErr("%s.state_dir must be an absolute POSIX path without '..'", label)
			}
			out.Set("state_dir", sd)
		}
		for _, key := range []string{"probe_sinfo", "local"} {
			if v, ok := m.Get(key); ok && v != nil {
				b, err := cfgBoolean(v, label+"."+key)
				if err != nil {
					return nil, err
				}
				out.Set(key, b)
			}
		}
	case "worker_tunnel":
		allowed := []string{"worker_id", "state_dir"}
		if err := cfgCheckFields(m, allowed, label); err != nil {
			return nil, err
		}
		if v, ok := m.Get("worker_id"); ok && v != nil {
			wid, err := cfgText(v, label+".worker_id", 120, false)
			if err != nil {
				return nil, err
			}
			out.Set("worker_id", wid)
		}
		if v, ok := m.Get("state_dir"); ok && v != nil {
			sd, err := cfgText(v, label+".state_dir", 240, false)
			if err != nil {
				return nil, err
			}
			if !cfgAbsNoDotDot(sd) {
				return nil, cfgErr("%s.state_dir must be an absolute POSIX path without '..'", label)
			}
			out.Set("state_dir", sd)
		}
	default:
		allowed := []string{"state_dir"}
		if err := cfgCheckFields(m, allowed, label); err != nil {
			return nil, err
		}
		if v, ok := m.Get("state_dir"); ok && v != nil {
			sd, err := cfgText(v, label+".state_dir", 240, false)
			if err != nil {
				return nil, err
			}
			if !cfgAbsNoDotDot(sd) {
				return nil, cfgErr("%s.state_dir must be an absolute POSIX path without '..'", label)
			}
			out.Set("state_dir", sd)
		}
	}
	return out, nil
}

// ServerBackend returns the configured backend kind for a server (default "ssh_gpu").
func ServerBackend(server *pyjson.Object) string {
	if server == nil {
		return "ssh_gpu"
	}
	if v, ok := server.Value("backend").(string); ok && strings.TrimSpace(v) != "" {
		return strings.TrimSpace(v)
	}
	return "ssh_gpu"
}

// ServerHasGPU reports whether the server is expected to expose directly-probed GPUs.
func ServerHasGPU(server *pyjson.Object) bool {
	if server == nil {
		return true
	}
	if v, ok := server.Get("gpu"); ok && v != nil {
		if b, isBool := v.(bool); isBool {
			return b
		}
	}
	return ServerBackend(server) == "ssh_gpu"
}

// ServerNoDispatch reports whether the server is excluded from queue job
// dispatch (default false; still probed for dashboard visibility).
func ServerNoDispatch(server *pyjson.Object) bool {
	if server == nil {
		return false
	}
	if v, ok := server.Get("no_dispatch"); ok && v != nil {
		if b, isBool := v.(bool); isBool {
			return b
		}
	}
	return false
}

// QueueStateTTLDays returns the configured retention in days for remote
// terminal job state directories (default DefaultStateTTLDays = 7; 0 disables GC).
func QueueStateTTLDays(queue *pyjson.Object) int64 {
	if queue == nil {
		return DefaultStateTTLDays
	}
	if v, ok := queue.Get("state_ttl_days"); ok && v != nil {
		if n, isInt := v.(int64); isInt {
			return n
		}
	}
	return DefaultStateTTLDays
}

// ServerBackendConfig returns the admin backend_config mapping (never nil).
func ServerBackendConfig(server *pyjson.Object) *pyjson.Object {
	if server != nil {
		if bc, ok := server.Value("backend_config").(*pyjson.Object); ok && bc != nil {
			return bc
		}
	}
	return pyjson.NewObject()
}

// ServerIsLocal reports whether the server executes locally rather than over SSH.
func ServerIsLocal(server *pyjson.Object) bool {
	b := ServerBackend(server)
	if b == "local_exec" || b == "external_script" || b == "worker_tunnel" {
		return true
	}
	if b == "slurm" && pyjson.Truthy(ServerBackendConfig(server).Value("local")) {
		return true
	}
	return false
}

// ServerStateDir resolves the state directory for a job on server.
func ServerStateDir(server, queue *pyjson.Object) string {
	if sd, ok := ServerBackendConfig(server).Value("state_dir").(string); ok && strings.TrimSpace(sd) != "" {
		return strings.TrimRight(strings.TrimSpace(sd), "/")
	}
	if queue != nil {
		if sd, ok := queue.Value("state_dir").(string); ok && strings.TrimSpace(sd) != "" {
			return strings.TrimRight(strings.TrimSpace(sd), "/")
		}
	}
	return "/tmp/ark-gpu-queue"
}

// ConfigExplicitDefaultScope returns the top-level default_scope if explicitly
// configured in gpu_servers.yaml, or "" when omitted.
func ConfigExplicitDefaultScope(cfg *pyjson.Object) string {
	if cfg != nil {
		if s, ok := cfg.Value("default_scope").(string); ok {
			s = strings.ToLower(strings.TrimSpace(s))
			if cfgContains(validScopes, s) {
				return s
			}
		}
	}
	return ""
}

// ConfigDefaultScope returns the top-level visibility default ("all" unless
// explicitly set in gpu_servers.yaml).
func ConfigDefaultScope(cfg *pyjson.Object) string {
	if s := ConfigExplicitDefaultScope(cfg); s != "" {
		return s
	}
	return "all"
}

func serverStringList(server *pyjson.Object, key string) []string {
	if server == nil {
		return nil
	}
	list, ok := server.Value(key).([]any)
	if !ok || len(list) == 0 {
		return nil
	}
	out := make([]string, 0, len(list))
	for _, item := range list {
		if s := strings.TrimSpace(pyjson.Str(item)); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// ServerProjects returns the explicit project ID allowlist for a server, if any.
func ServerProjects(server *pyjson.Object) []string {
	return serverStringList(server, "projects")
}

// ServerOwner returns the configured personal owner username for a server, if any.
func ServerOwner(server *pyjson.Object) string {
	if server == nil {
		return ""
	}
	if s, ok := server.Value("owner").(string); ok {
		return strings.TrimSpace(s)
	}
	return ""
}

// ServerAllowedUsers returns the explicit username allowlist for a server, if any.
func ServerAllowedUsers(server *pyjson.Object) []string {
	return serverStringList(server, "allowed_users")
}

// ServerAllowedTeams returns the explicit team allowlist for a server, if any.
func ServerAllowedTeams(server *pyjson.Object) []string {
	return serverStringList(server, "allowed_teams")
}

// ServerEffectiveScopeFor returns a server's effective visibility mode:
// "owner", "users", "projects", "project", or "all".
//
// In multi-user auth mode (authRequired == true), servers without an explicit
// scope, projects, allowed_users, allowed_teams, or top-level default_scope
// default to "owner" so personal host GPUs never leak to project members.
// In local no-auth mode (authRequired == false), the legacy "all" default is preserved.
func ServerEffectiveScopeFor(server, cfg *pyjson.Object, authRequired bool) string {
	if server != nil {
		if raw, ok := server.Value("scope").(string); ok {
			s := strings.ToLower(strings.TrimSpace(raw))
			switch s {
			case "owner", "users", "projects":
				return s
			case "project", "all":
				if len(ServerProjects(server)) > 0 {
					return "projects"
				}
				return s
			}
		}
		if len(ServerProjects(server)) > 0 {
			return "projects"
		}
		if len(ServerAllowedUsers(server)) > 0 || len(ServerAllowedTeams(server)) > 0 {
			return "users"
		}
		if ServerOwner(server) != "" {
			return "owner"
		}
	}
	if ds := ConfigExplicitDefaultScope(cfg); ds != "" {
		return ds
	}
	if authRequired {
		return "owner"
	}
	return "all"
}

// ServerEffectiveScope returns a server's effective visibility mode in local
// (no-auth) mode: "owner", "users", "projects", "project", or "all".
func ServerEffectiveScope(server, cfg *pyjson.Object) string {
	return ServerEffectiveScopeFor(server, cfg, false)
}

// ServerAutoVisibleForProject reports whether an enabled configured server is
// automatically visible in projectID without requiring per-project Setup
// registration.
func ServerAutoVisibleForProject(server, cfg *pyjson.Object, projectID string) bool {
	if server == nil || !serverEnabled(server) {
		return false
	}
	if ServerBackend(server) == "worker_tunnel" {
		return false
	}
	projects := ServerProjects(server)
	if len(projects) > 0 {
		pid := strings.ToLower(strings.TrimSpace(projectID))
		if pid == "" {
			return false
		}
		for _, allowed := range projects {
			if strings.ToLower(strings.TrimSpace(allowed)) == pid {
				return true
			}
		}
		return false
	}
	return ServerEffectiveScope(server, cfg) == "all"
}

// QueueMaxCPUJobsPerHost returns the configured per-host CPU job cap (0 = unlimited).
func QueueMaxCPUJobsPerHost(queue *pyjson.Object) int64 {
	if queue == nil {
		return 0
	}
	if n, ok := queue.Value("max_cpu_jobs_per_host").(int64); ok && n > 0 {
		return n
	}
	return 0
}
