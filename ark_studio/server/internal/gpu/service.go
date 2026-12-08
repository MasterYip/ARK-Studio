// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package gpu

// service.go is arkstudio/gpu_probe.py: GpuService, the adapter between the
// HTTP API and the vendored probe (config re-read on every call).

import (
	"arkstudio/go/internal/platform/clock"
	"context"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pyos"
	"arkstudio/go/internal/compat/pytext"
)

const (
	vendorRelative    = "vendor/gpu_server_probe"
	exampleRelative   = vendorRelative + "/servers_rp.example.yaml"
	defaultConfigName = "gpu_servers.yaml"
	minTimeoutSeconds = 2
	maxTimeoutSeconds = 30
	maxParallelProbes = 32
	vendorVersion     = "0.1.0"
	probeFreshTTL     = 15 * time.Second
	probeStaleTTL     = 5 * time.Minute
)

// Error is gpu_probe.GpuError.
type Error struct {
	Status        int
	Message, Code string
}

func (e *Error) Error() string { return e.Message }

func truthy(v string) bool {
	switch pytext.Lower(pytext.Strip(v)) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

type serverProbeEntry struct {
	result      *pyjson.Object
	probedAt    time.Time
	probedAtStr string
}

// Service is GpuService.
type Service struct {
	// ConfigPathOverride is GpuService(config_path=...) (tests).
	ConfigPathOverride   string
	Runner, SystemRunner Runner
	// WorkerBridge integrates outbound compute ARK Workers (worker_tunnel backend).
	WorkerBridge WorkerTunnelBridge
	// AdapterEnv returns trusted loopback env vars (ARK_URL, ARK_SERVER_AGENT_TOKEN)
	// injected only into admin-configured external_script adapters.
	AdapterEnv func() []string

	mu            sync.Mutex
	configWriteMu sync.Mutex
	queue         *Queue
	startError any
	// Replay disables the worker loop: ticks run only on request (see
	// server: X-Replay-GpuTick under ARK_REPLAY_CLOCK=1).
	Replay bool

	summaryMu sync.Mutex
	// LastProbeSummary is last_probe_summary (Home); serverCache holds the
	// per-server merged probe results so single-project probes and queue
	// ticks upsert per server without wiping other projects' servers.
	LastProbeSummary *pyjson.Object
	serverCache      map[string]serverProbeEntry
	serverOrder      []string
	lastProbedAtStr  string

	// AllowedFor is the queue worker's per-job scope (project id, owner);
	// nil: every server (unit tests).  The server sets it (routes_gpu.go).
	AllowedFor func(projectID, owner string) Scope
	// OnFinished is Queue.OnFinished (wake.go); the server sets it.
	OnFinished func(job *pyjson.Object, wake Wake) error

	// probing holds the server probes in flight: a probe of the same server
	// (same settings) that starts meanwhile, from the GPU tab's timer, its
	// Refresh button or another viewer, waits for that one instead of
	// opening its own SSH connections.
	probingMu sync.Mutex
	probing   map[string]*probeCall

	bgRefreshMu sync.Mutex
	bgRefresh   map[string]bool
}

// probeCall is one server probe in flight (Service.probeShared).
type probeCall struct {
	done   chan struct{}
	result *pyjson.Object
	err    error
}

// probeShared is ProbeServer, shared with the identical probes that start
// while it runs.  The result is read-only afterwards (it is also kept as
// lastProbe), so every caller gets the same object.
func (s *Service) probeShared(server *pyjson.Object, runner Runner, timeout int, system Runner,
	dataPaths []string) (*pyjson.Object, error) {
	key := string(pyjson.Dumps(server)) + "\x00" + strconv.Itoa(timeout) + "\x00" + strings.Join(dataPaths, "\x00")
	s.probingMu.Lock()
	if call, ok := s.probing[key]; ok {
		s.probingMu.Unlock()
		<-call.done
		return call.result, call.err
	}
	call := &probeCall{done: make(chan struct{})}
	if s.probing == nil {
		s.probing = map[string]*probeCall{}
	}
	s.probing[key] = call
	s.probingMu.Unlock()
	defer func() {
		s.probingMu.Lock()
		delete(s.probing, key)
		s.probingMu.Unlock()
		close(call.done)
	}()
	backend := ServerBackend(server)
	if backend == "worker_tunnel" || backend == "external_script" {
		call.result, call.err = BackendFor(server, BackendDeps{
			WorkerBridge: s.WorkerBridge,
			AdapterEnv:   s.AdapterEnv,
		}).Probe(context.Background(), server, timeout, dataPaths...)
	} else {
		call.result, call.err = ProbeServer(server, runner, timeout, system, dataPaths...)
	}
	return call.result, call.err
}

// ConfigPath is GpuService.config_path().
func (s *Service) ConfigPath() string {
	if s.ConfigPathOverride != "" {
		return pathStr(pyos.ExpandUser(s.ConfigPathOverride))
	}
	if override := pytext.Strip(os.Getenv("ARK_GPU_SERVERS_CONFIG")); override != "" {
		return pathStr(pyos.ExpandUser(override))
	}
	base := filepath.Join(pyos.Home(), ".ark")
	if private := pytext.Strip(os.Getenv("ARK_PRIVATE_DIR")); private != "" {
		base = pyos.ExpandUser(private)
	}
	return pathStr(base + string(os.PathSeparator) + defaultConfigName)
}

type inspection struct {
	path       string
	present    bool
	hasWorkers bool
	config     *pyjson.Object
	err        string
	fatal      error // an exception other than ConfigError (escapes like in Python)
}

func (s *Service) inspect() inspection {
	path := s.ConfigPath()
	st := inspection{path: path, present: pyos.IsFile(path)}
	if st.present {
		cfg, err := LoadConfig(path)
		var ce *ConfigError
		if errors.As(err, &ce) {
			st.err = ce.Error()
		} else if err == nil {
			st.config = cfg
		} else {
			st.fatal = err
		}
	}
	if st.fatal == nil && st.err == "" && s.WorkerBridge != nil {
		if merged, hasWorkers := mergeWorkerNodesIntoConfig(st.config, s.WorkerBridge); hasWorkers {
			st.config = merged
			st.hasWorkers = true
		}
	}
	return st
}

func (s *Service) enabled(cfg *pyjson.Object) bool {
	if cfg == nil {
		return false
	}
	return truthy(os.Getenv("ARK_GPU_PROBE")) || pyjson.Truthy(cfg.Value("enabled"))
}

func (s *Service) requireEnabled() (*pyjson.Object, string, error) {
	st := s.inspect()
	if st.fatal != nil {
		return nil, "", st.fatal
	}
	if !st.present && !st.hasWorkers {
		return nil, "", &Error{409, "No GPU server list found at " + st.path + ". Copy " + exampleRelative +
			" there (hosts and ports only) and set enabled: true.", "config_missing"}
	}
	if st.err != "" {
		return nil, "", &Error{422, "GPU server list is invalid: " + st.err, "config_invalid"}
	}
	if !s.enabled(st.config) {
		return nil, "", &Error{403, "GPU probing is disabled by default. Set 'enabled: true' in " + st.path +
			" or start ARK with ARK_GPU_PROBE=1, then reload.", "disabled"}
	}
	return st.config, st.path, nil
}

func errOrNil(text string) any {
	if text == "" {
		return nil
	}
	return text
}

// Status is GpuService.status().
func (s *Service) Status() (*pyjson.Object, error) { return s.StatusFor(Unscoped()) }

// StatusFor is Status for one project and viewer: server_count counts the
// registered servers; non-admins get no config path, defaults or config
// error text.
func (s *Service) StatusFor(sc Scope) (*pyjson.Object, error) {
	st := s.inspect()
	if st.fatal != nil {
		return nil, st.fatal
	}
	source := "default-off"
	if truthy(os.Getenv("ARK_GPU_PROBE")) {
		source = "environment"
	} else if st.hasWorkers && !st.present {
		source = "worker_tunnel"
	} else if st.config != nil && pyjson.Truthy(st.config.Value("enabled")) {
		source = "config"
	}
	var count int64
	var defaults any
	if st.config != nil {
		servers, _ := st.config.Value("servers").([]any)
		count = int64(len(sc.filter(servers)))
		defaults = st.config.Value("defaults")
	}
	out := pyjson.NewObject(
		"available", true,
		"enabled", s.enabled(st.config),
		"enabled_source", source,
		"vendor", pyjson.NewObject("name", "gpu_server_probe", "version", vendorVersion, "path", vendorRelative),
		"config_path", st.path,
		"config_present", st.present,
		"config_error", errOrNil(st.err),
		"server_count", count,
		"defaults", defaults,
		"ssh", DependencyStatus(),
		"asyncssh", pyjson.NewObject("available", false, "required", false,
			"note", "asyncssh is optional; ARK uses the OpenSSH client."),
		"how_to_enable", []any{
			"Copy " + exampleRelative + " to " + st.path + " and edit hosts.",
			"Set 'enabled: true' in that file, or start ARK with ARK_GPU_PROBE=1.",
			"Keep the file outside the repository; authentication uses your SSH agent or ~/.ssh/config.",
		},
		"security", pyjson.NewObject(
			"credentials", "not supported or stored; the schema rejects passwords, keys, tokens and identity files",
			"remote_commands", "read-only nvidia-smi probe by default; dispatch preparation is dry-run; "+
				"the opt-in queue may execute allocated jobs over SSH",
			"storage", "user-level private config; never inside a project folder"),
		"checked_at", clock.UTCNow())
	if !sc.Admin {
		out.Delete("config_path")
		out.Delete("defaults")
		out.Set("how_to_enable", memberHowTo)
		if st.err != "" {
			out.Set("config_error", memberConfigError)
		}
	}
	return out, nil
}

// Servers is GpuService.servers().
func (s *Service) Servers() (*pyjson.Object, error) { return s.ServersFor(Unscoped(), "") }

// ServersFor is Servers for one project and viewer: only the registered
// servers (name, tags, enabled for non-admins) plus "registration".
func (s *Service) ServersFor(sc Scope, projectID string) (*pyjson.Object, error) {
	st := s.inspect()
	if st.fatal != nil {
		return nil, st.fatal
	}
	enabled := s.enabled(st.config)
	payload := pyjson.NewObject("available", true, "enabled", enabled, "config_path", st.path,
		"config_present", st.present, "config_error", errOrNil(st.err), "servers", []any{}, "count", int64(0),
		"checked_at", clock.UTCNow())
	switch {
	case enabled && st.config != nil:
		servers, _ := st.config.Value("servers").([]any)
		scoped := sc.filter(servers)
		out := make([]any, len(scoped))
		for i, item := range scoped {
			out[i] = PublicServer(item.(*pyjson.Object))
			if !sc.Admin {
				out[i] = memberServer(out[i].(*pyjson.Object))
			}
		}
		payload.Set("servers", out).Set("count", int64(len(out))).Set("defaults", st.config.Value("defaults"))
	case !st.present:
		payload.Set("hint", "No server list configured yet.")
	case st.err != "":
		payload.Set("hint", "The server list is invalid; fix config_error and reload.")
	case !enabled:
		payload.Set("hint", "GPU probing is disabled by default; set enabled: true.")
	}
	if !sc.Admin {
		payload.Delete("config_path")
		payload.Delete("defaults")
		if st.err != "" {
			payload.Set("config_error", memberConfigError)
		}
	}
	if !sc.All && enabled && st.config != nil {
		payload.Set("registration", s.registration(sc, st.config, projectID))
	}
	return payload, nil
}

// names is gpu_probe._names.
func names(raw any) ([]string, error) {
	var values []string
	switch x := raw.(type) {
	case nil:
		return nil, nil
	case string:
		if x == "" {
			return nil, nil
		}
		for _, part := range strings.Split(x, ",") {
			values = append(values, pytext.Strip(part))
		}
	case []any:
		for _, part := range x {
			values = append(values, pytext.Strip(pyjson.Str(part)))
		}
	default:
		return nil, &Error{400, "servers must be a name, comma-separated string or list", "invalid_request"}
	}
	var out []string
	seen := map[string]bool{}
	for _, v := range values {
		if v != "" && !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out, nil
}

// timeoutArg is GpuService._timeout: 0 = None.
func timeoutArg(raw any) (int64, error) {
	if raw == nil || raw == "" {
		return 0, nil
	}
	bad := &Error{400, "timeout_seconds must be an integer", "invalid_request"}
	if _, isBool := raw.(bool); isBool {
		return 0, bad
	}
	n, ok, err := pyIntArg(raw)
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, bad
	}
	if n.Cmp(bigInt(minTimeoutSeconds)) < 0 || n.Cmp(bigInt(maxTimeoutSeconds)) > 0 {
		return 0, &Error{400, "timeout_seconds must be between " + strconv.Itoa(minTimeoutSeconds) + " and " +
			strconv.Itoa(maxTimeoutSeconds), "invalid_request"}
	}
	return n.Int64(), nil
}

func serverEnabled(server *pyjson.Object) bool {
	v, ok := server.Get("enabled")
	return !ok || pyjson.Truthy(v)
}

// Probe is GpuService.probe(body).
func (s *Service) Probe(body *pyjson.Object) (*pyjson.Object, error) {
	return s.ProbeFor(Unscoped(), body, "")
}

// ProbeFor is Probe for one project and viewer: a named server the project
// does not register is refused (404 GPU_SERVER_NOT_REGISTERED); without
// names only the registered servers are probed (none: an empty reply with
// the registration hint, nothing is probed).  When body sets fresh=false,
// SWR caching serves fresh/stale per-server entries immediately and refreshes
// stale servers asynchronously.
func (s *Service) ProbeFor(sc Scope, body *pyjson.Object, projectID string) (*pyjson.Object, error) {
	fresh := true
	if body != nil && body.Has("fresh") {
		fresh = pyjson.Truthy(body.Value("fresh"))
	}
	return s.probeFor(sc, body, projectID, fresh)
}

func (s *Service) probeFor(sc Scope, body *pyjson.Object, projectID string, fresh bool) (*pyjson.Object, error) {
	cfg, path, err := s.requireEnabled()
	if err != nil {
		return nil, sc.redactErr(err)
	}
	if body == nil {
		body = pyjson.NewObject()
	}
	raw := body.Value("server")
	if body.Has("servers") {
		raw = body.Value("servers")
	}
	if list, ok := raw.([]any); ok && len(list) == 0 {
		raw = nil
	}
	requested, err := names(raw)
	if err != nil {
		return nil, err
	}
	all, _ := cfg.Value("servers").([]any)
	if len(all) == 0 {
		return nil, &Error{409, "No GPU servers are configured in the server list.", "no_servers"}
	}
	for i, name := range requested {
		if !sc.Allows(name) {
			return nil, errNotRegistered(name)
		}
		requested[i] = sc.canonical(name, all)
	}
	if !sc.All {
		all = sc.filter(all)
		if len(all) == 0 {
			return pyjson.NewObject("enabled", true, "read_only", true, "probed_at", clock.UTCNow(),
				"timeout_seconds", nil, "servers", []any{}, "skipped", []any{}, "ranked", []any{},
				"summary", pyjson.NewObject("configured", int64(0), "probed", int64(0), "ok", int64(0),
					"failed", int64(0), "gpus", int64(0), "free_gpus", int64(0)),
				"registration", s.registration(sc, cfg, projectID)), nil
		}
	}
	var targets []*pyjson.Object
	if len(requested) > 0 {
		known := map[string]bool{}
		for _, item := range all {
			known[pyjson.Str(item.(*pyjson.Object).Value("name"))] = true
		}
		var unknown []string
		want := map[string]bool{}
		for _, name := range requested {
			want[name] = true
			if !known[name] {
				unknown = append(unknown, name)
			}
		}
		if len(unknown) > 0 {
			return nil, &Error{400, "Unknown server(s): " + strings.Join(unknown, ", "), "unknown_server"}
		}
		for _, item := range all {
			if o := item.(*pyjson.Object); want[pyjson.Str(o.Value("name"))] {
				targets = append(targets, o)
			}
		}
	} else {
		for _, item := range all {
			targets = append(targets, item.(*pyjson.Object))
		}
	}
	override, err := timeoutArg(body.Value("timeout_seconds"))
	if err != nil {
		return nil, err
	}
	var active []*pyjson.Object
	skipped := []any{}
	for _, server := range targets {
		if serverEnabled(server) {
			active = append(active, server)
		} else {
			skipped = append(skipped, server.Value("name"))
		}
	}
	if len(active) == 0 {
		return nil, &Error{409, "All selected servers are disabled in the server list.", "no_servers"}
	}
	runner, system := s.Runner, s.SystemRunner
	if runner == nil {
		runner = RunRemote
		if system == nil {
			system = RunRemoteSystem
		}
	}

	results := make([]*pyjson.Object, len(active))
	probedAtStr := ""
	if !fresh && override == 0 {
		now := clock.Now()
		allHit := true
		var staleServers []*pyjson.Object
		var newestAt time.Time
		s.summaryMu.Lock()
		for i, server := range active {
			name := pyjson.Str(server.Value("name"))
			entry, ok := s.serverCache[name]
			if !ok || now.Sub(entry.probedAt) >= probeStaleTTL {
				allHit = false
				continue
			}
			results[i] = entry.result
			if entry.probedAt.After(newestAt) || probedAtStr == "" {
				newestAt = entry.probedAt
				probedAtStr = entry.probedAtStr
			}
			if now.Sub(entry.probedAt) >= probeFreshTTL {
				staleServers = append(staleServers, server)
			}
		}
		s.summaryMu.Unlock()
		if allHit {
			if len(staleServers) > 0 {
				s.refreshServersAsync(cfg, staleServers, runner, system)
			}
			return s.buildProbePayload(sc, path, probedAtStr, override, targets, skipped, results)
		}
		// Partial cache hit: keep fresh (<15s) entries and probe missing/stale ones.
		var toProbe []*pyjson.Object
		var toProbeIdx []int
		s.summaryMu.Lock()
		for i, server := range active {
			name := pyjson.Str(server.Value("name"))
			entry, ok := s.serverCache[name]
			if ok && now.Sub(entry.probedAt) < probeFreshTTL {
				results[i] = entry.result
			} else {
				results[i] = nil
				toProbe = append(toProbe, server)
				toProbeIdx = append(toProbeIdx, i)
			}
		}
		s.summaryMu.Unlock()
		if len(toProbe) > 0 {
			freshResults, err := s.runServerProbes(cfg, toProbe, runner, system, override)
			if err != nil {
				return nil, err
			}
			nowTime := clock.Now()
			probedAtStr = clock.Format(nowTime)
			s.upsertProbeResults(freshResults, nowTime, probedAtStr, false)
			for j, idx := range toProbeIdx {
				results[idx] = freshResults[j]
			}
		}
		if probedAtStr == "" {
			probedAtStr = clock.UTCNow()
		}
		return s.buildProbePayload(sc, path, probedAtStr, override, targets, skipped, results)
	}

	probed, err := s.runServerProbes(cfg, active, runner, system, override)
	if err != nil {
		return nil, err
	}
	nowTime := clock.Now()
	probedAtStr = clock.Format(nowTime)
	s.upsertProbeResults(probed, nowTime, probedAtStr, false)
	return s.buildProbePayload(sc, path, probedAtStr, override, targets, skipped, probed)
}

func (s *Service) runServerProbes(cfg *pyjson.Object, active []*pyjson.Object, runner, system Runner, override int64) ([]*pyjson.Object, error) {
	results := make([]*pyjson.Object, len(active))
	errs := make([]error, len(active))
	slots := make(chan struct{}, min(maxParallelProbes, len(active)))
	var wg sync.WaitGroup
	for i, server := range active {
		wg.Add(1)
		go func(i int, server *pyjson.Object) {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			limit := intOr(server.Value("timeout_seconds"), 8)
			capVal := int64(maxTimeoutSeconds)
			if override != 0 {
				capVal = override
			}
			results[i], errs[i] = s.probeShared(server, runner, int(max(minTimeoutSeconds, min(limit, capVal))), system,
				DataPaths(cfg, pyjson.Str(server.Value("name"))))
		}(i, server)
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			return nil, err
		}
	}
	return results, nil
}

func (s *Service) refreshServersAsync(cfg *pyjson.Object, servers []*pyjson.Object, runner, system Runner) {
	if len(servers) == 0 {
		return
	}
	names := make([]string, len(servers))
	for i, srv := range servers {
		names[i] = pyjson.Str(srv.Value("name"))
	}
	sort.Strings(names)
	key := strings.Join(names, "\x00")
	s.bgRefreshMu.Lock()
	if s.bgRefresh == nil {
		s.bgRefresh = map[string]bool{}
	}
	if s.bgRefresh[key] {
		s.bgRefreshMu.Unlock()
		return
	}
	s.bgRefresh[key] = true
	s.bgRefreshMu.Unlock()

	go func() {
		defer func() {
			_ = recover()
			s.bgRefreshMu.Lock()
			delete(s.bgRefresh, key)
			s.bgRefreshMu.Unlock()
		}()
		results, err := s.runServerProbes(cfg, servers, runner, system, 0)
		if err == nil && len(results) > 0 {
			nowTime := clock.Now()
			s.upsertProbeResults(results, nowTime, clock.Format(nowTime), false)
		}
	}()
}

func (s *Service) buildProbePayload(sc Scope, path, probedAtStr string, override int64, targets []*pyjson.Object, skipped []any, results []*pyjson.Object) (*pyjson.Object, error) {
	ranked, err := RankGPUs(results)
	if err != nil {
		return nil, err
	}
	var okCount, gpus int64
	resultList := make([]any, len(results))
	for i, r := range results {
		if pyjson.Truthy(r.Value("ok")) {
			okCount++
		}
		if list, ok := r.Value("gpus").([]any); ok {
			gpus += int64(len(list))
		}
		resultList[i] = r
	}
	var timeout any
	if override != 0 {
		timeout = override
	}
	payload := pyjson.NewObject("enabled", true, "read_only", true, "config_path", path,
		"probed_at", probedAtStr, "timeout_seconds", timeout, "servers", resultList, "skipped", skipped,
		"ranked", ranked, "summary", pyjson.NewObject("configured", int64(len(targets)),
			"probed", int64(len(results)), "ok", okCount, "failed", int64(len(results))-okCount,
			"gpus", gpus, "free_gpus", int64(len(ranked))))
	if !sc.Admin {
		memberProbe(payload)
	}
	return payload, nil
}

// mergePartialProbeResult preserves host-level system metrics and storage from
// an earlier full probe when a lightweight queue allocation probe updates a server.
func mergePartialProbeResult(prev, next *pyjson.Object) *pyjson.Object {
	if prev == nil || next == nil || !pyjson.Truthy(next.Value("ok")) {
		return next
	}
	out := next.Copy()
	if !out.Has("storage") && prev.Has("storage") {
		out.Set("storage", prev.Value("storage"))
	}
	prevSys, prevOK := prev.Value("system").(*pyjson.Object)
	if prevOK && prevSys != nil {
		nextSys, nextOK := out.Value("system").(*pyjson.Object)
		if !nextOK || nextSys == nil {
			out.Set("system", prevSys)
		} else {
			mergedSys := nextSys.Copy()
			for _, field := range []string{"load1", "load5", "load15", "cores", "cpu_load_pct", "cpu_percent",
				"memory_total_mb", "memory_used_mb", "memory_free_mb", "memory_available_mb"} {
				if mergedSys.Value(field) == nil && prevSys.Value(field) != nil {
					mergedSys.Set(field, prevSys.Value(field))
				}
			}
			out.Set("system", mergedSys)
		}
	}
	return out
}

func (s *Service) upsertProbeResults(results []*pyjson.Object, probedAt time.Time, probedAtStr string, partial bool) {
	if len(results) == 0 {
		return
	}
	s.summaryMu.Lock()
	defer s.summaryMu.Unlock()
	if s.serverCache == nil {
		s.serverCache = map[string]serverProbeEntry{}
	}
	for _, r := range results {
		if r == nil {
			continue
		}
		name := pyjson.Str(r.Value("server"))
		if name == "" {
			continue
		}
		prev, existed := s.serverCache[name]
		stored := r
		if partial && existed {
			stored = mergePartialProbeResult(prev.result, r)
		}
		s.serverCache[name] = serverProbeEntry{result: stored, probedAt: probedAt, probedAtStr: probedAtStr}
		if !existed {
			s.serverOrder = append(s.serverOrder, name)
		}
	}
	s.lastProbedAtStr = probedAtStr
	all := make([]*pyjson.Object, 0, len(s.serverOrder))
	var gpus int64
	for _, name := range s.serverOrder {
		if entry, ok := s.serverCache[name]; ok && entry.result != nil {
			all = append(all, entry.result)
			if list, ok := entry.result.Value("gpus").([]any); ok {
				gpus += int64(len(list))
			}
		}
	}
	ranked, _ := RankGPUs(all)
	s.LastProbeSummary = pyjson.NewObject("probed_at", probedAtStr, "free_gpus", int64(len(ranked)), "gpus", gpus)
}

// NeedsProbeRefresh reports whether any enabled server in sc is missing from
// the per-server cache or has a cached probe older than maxAge.  Never opens SSH.
func (s *Service) NeedsProbeRefresh(sc Scope, maxAge time.Duration) bool {
	st := s.inspect()
	if st.fatal != nil || !s.enabled(st.config) || st.config == nil {
		return false
	}
	all, _ := st.config.Value("servers").([]any)
	scoped := sc.filter(all)
	now := clock.Now()
	s.summaryMu.Lock()
	defer s.summaryMu.Unlock()
	for _, item := range scoped {
		srv, ok := item.(*pyjson.Object)
		if !ok || !serverEnabled(srv) {
			continue
		}
		name := pyjson.Str(srv.Value("name"))
		entry, cached := s.serverCache[name]
		if !cached || now.Sub(entry.probedAt) >= maxAge {
			return true
		}
	}
	return false
}

// LastProbe is GpuService.last_probe: nil until an explicit probe, then
// {"probed_at", "servers": [per-server probe results]}.  Never probes
// (resources.GPUSource, the Resources graph on feat/go-backend-cli).
func (s *Service) LastProbe() *pyjson.Object {
	s.summaryMu.Lock()
	defer s.summaryMu.Unlock()
	if len(s.serverCache) == 0 {
		return nil
	}
	servers := make([]any, 0, len(s.serverOrder))
	for _, name := range s.serverOrder {
		if entry, ok := s.serverCache[name]; ok && entry.result != nil {
			servers = append(servers, entry.result)
		}
	}
	return pyjson.NewObject("probed_at", s.lastProbedAtStr, "servers", servers)
}

// LastProbeFor is LastProbe with only the servers the scope allows, without
// addresses for non-admins.
func (s *Service) LastProbeFor(sc Scope) *pyjson.Object {
	s.summaryMu.Lock()
	defer s.summaryMu.Unlock()
	if len(s.serverCache) == 0 {
		return nil
	}
	out := []any{}
	var newestAt time.Time
	var newestStr any
	for _, name := range s.serverOrder {
		entry, ok := s.serverCache[name]
		if !ok || entry.result == nil || !sc.Allows(name) {
			continue
		}
		var item any = entry.result
		if !sc.Admin {
			item = memberProbeResult(entry.result)
		}
		out = append(out, item)
		if newestStr == nil || entry.probedAt.After(newestAt) {
			newestAt = entry.probedAt
			newestStr = entry.probedAtStr
		}
	}
	return pyjson.NewObject("probed_at", newestStr, "servers", out)
}

// QueueJobs is the resources graph's queue read: the "jobs" of
// queue_list(project=id, status="starting,running", limit=200), only when
// the queue already exists (never creates it or starts the worker); else
// (nil, nil).  resources.GPUSource.
func (s *Service) QueueJobs(projectID string) ([]any, error) {
	q := s.QueueIfStarted()
	if q == nil {
		return nil, nil
	}
	out, err := q.List(ListFilters{Project: projectID, Status: "starting,running", Limit: int64(200)})
	if err != nil {
		return nil, asGpuError(err, "queue_invalid")
	}
	jobs, _ := out.Value("jobs").([]any)
	return jobs, nil
}

// Summary returns last_probe_summary (nil before the first probe).
func (s *Service) Summary() *pyjson.Object {
	s.summaryMu.Lock()
	defer s.summaryMu.Unlock()
	return s.LastProbeSummary
}

// QueueListWithActive fetches active jobs (queued, starting, running; up to
// 200) and merges/dedupes them with the most recent recentLimit jobs so
// long-running jobs older than recent short jobs never disappear.
func (s *Service) QueueListWithActive(project string, recentLimit int64) (*pyjson.Object, error) {
	if recentLimit <= 0 {
		recentLimit = 50
	}
	activeOut, err := s.QueueList(ListFilters{Project: project, Status: "queued,starting,running", Limit: int64(200)})
	if err != nil {
		return nil, err
	}
	recentOut, err := s.QueueList(ListFilters{Project: project, Limit: recentLimit})
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	merged := make([]any, 0)
	addList := func(raw any) {
		items, _ := raw.([]any)
		for _, item := range items {
			obj, ok := item.(*pyjson.Object)
			if !ok {
				continue
			}
			id := pyjson.Str(obj.Value("id"))
			if id != "" {
				if seen[id] {
					continue
				}
				seen[id] = true
			}
			merged = append(merged, obj)
		}
	}
	addList(activeOut.Value("jobs"))
	addList(recentOut.Value("jobs"))
	return pyjson.NewObject("jobs", merged, "count", int64(len(merged)),
		"queue_enabled", pyjson.Truthy(recentOut.Value("queue_enabled"))), nil
}

// Dashboard is GpuService.dashboard(project=...).
func (s *Service) Dashboard(project string) (*pyjson.Object, error) {
	return s.DashboardFor(Unscoped(), project)
}

// DashboardFor is Dashboard over SWR-cached ProbeFor; the scoped reply carries
// "registration" at the top level.
func (s *Service) DashboardFor(sc Scope, project string) (*pyjson.Object, error) {
	return s.DashboardForFresh(sc, project, false)
}

// DashboardForFresh is DashboardFor with explicit control over SWR cache bypass.
func (s *Service) DashboardForFresh(sc Scope, project string, fresh bool) (*pyjson.Object, error) {
	probe, err := s.probeFor(sc, pyjson.NewObject(), project, fresh)
	if err != nil {
		return nil, err
	}
	jobs, err := s.QueueListWithActive(project, 200)
	if err != nil {
		return nil, err
	}
	list := jobs.Value("jobs")
	if list == nil {
		list = []any{}
	}
	out := pyjson.NewObject("checked_at", clock.UTCNow(), "probe", probe, "jobs", list,
		"queue_enabled", pyjson.Truthy(jobs.Value("queue_enabled")))
	if !sc.All {
		reg := probe.Value("registration")
		if reg == nil {
			cfg, _, _ := s.requireEnabled()
			reg = s.registration(sc, cfg, project)
		}
		probe.Delete("registration")
		out.Set("registration", reg)
	}
	return out, nil
}

func queueConfig(cfg *pyjson.Object) *pyjson.Object {
	if cfg == nil {
		return nil
	}
	q, _ := cfg.Value("queue").(*pyjson.Object)
	return q
}

// AutoVisibleServers returns the names of enabled servers in gpu_servers.yaml
// that are automatically visible to projectID without per-project Setup
// registration (default scope "all" or matching server.projects).
func (s *Service) AutoVisibleServers(projectID string) []string {
	st := s.inspect()
	if st.fatal != nil || st.config == nil || !s.enabled(st.config) {
		return nil
	}
	servers, _ := st.config.Value("servers").([]any)
	var out []string
	for _, item := range servers {
		srv, ok := item.(*pyjson.Object)
		if !ok {
			continue
		}
		if ServerAutoVisibleForProject(srv, st.config, projectID) {
			if name := pyjson.Str(srv.Value("name")); name != "" {
				out = append(out, name)
			}
		}
	}
	return out
}

// WarmupAsync triggers a non-blocking single-flight probe for enabled servers
// (all enabled servers if filterNames is empty, otherwise only matching names)
// that are not yet freshly cached.  No-op in Replay mode.
func (s *Service) WarmupAsync(filterNames ...string) {
	if s.Replay {
		return
	}
	st := s.inspect()
	if st.fatal != nil || st.config == nil || !s.enabled(st.config) {
		return
	}
	all, _ := st.config.Value("servers").([]any)
	want := map[string]bool{}
	for _, n := range filterNames {
		if k := scopeKey(n); k != "" {
			want[k] = true
		}
	}
	now := clock.Now()
	var targets []*pyjson.Object
	s.summaryMu.Lock()
	for _, item := range all {
		srv, ok := item.(*pyjson.Object)
		if !ok || !serverEnabled(srv) {
			continue
		}
		name := pyjson.Str(srv.Value("name"))
		if len(want) > 0 && !want[scopeKey(name)] {
			continue
		}
		if entry, cached := s.serverCache[name]; cached && now.Sub(entry.probedAt) < probeFreshTTL {
			continue
		}
		targets = append(targets, srv)
	}
	s.summaryMu.Unlock()
	if len(targets) == 0 {
		return
	}
	runner, system := s.Runner, s.SystemRunner
	if runner == nil {
		runner = RunRemote
		if system == nil {
			system = RunRemoteSystem
		}
	}
	s.refreshServersAsync(st.config, targets, runner, system)
}

func (s *Service) evictServerCache(name string) {
	if name == "" {
		return
	}
	s.summaryMu.Lock()
	defer s.summaryMu.Unlock()
	if s.serverCache == nil {
		return
	}
	delete(s.serverCache, name)
	kept := s.serverOrder[:0]
	for _, n := range s.serverOrder {
		if n != name {
			kept = append(kept, n)
		}
	}
	s.serverOrder = kept
}

// StartConfiguredQueue is GpuService.start_configured_queue (server start).
func (s *Service) StartConfiguredQueue() bool {
	st := s.inspect()
	if s.enabled(st.config) && !s.Replay {
		s.WarmupAsync()
	}
	q := queueConfig(st.config)
	if !s.enabled(st.config) || q == nil || !pyjson.Truthy(q.Value("enabled")) {
		return false
	}
	if _, err := s.queueService(); err != nil {
		s.mu.Lock()
		s.startError = err.Error()
		s.mu.Unlock()
		return false
	}
	s.mu.Lock()
	s.startError = nil
	s.mu.Unlock()
	return true
}

func (s *Service) queueService() (*Queue, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.queue == nil {
		q, err := NewQueue(s.ConfigPath())
		if err != nil {
			return nil, err
		}
		q.allowed = s.AllowedFor
		q.OnFinished = s.OnFinished
		q.WorkerBridge = s.WorkerBridge
		q.AdapterEnv = s.AdapterEnv
		q.onProbe = func(results []*pyjson.Object) {
			nowTime := clock.Now()
			s.upsertProbeResults(results, nowTime, clock.Format(nowTime), true)
		}
		if !s.Replay {
			q.Start()
		}
		s.queue = q
	}
	return s.queue, nil
}

// QueueIfStarted returns the queue when one exists (replay ticks).
func (s *Service) QueueIfStarted() *Queue {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.queue
}

// QueueStatus is GpuService.queue_status().
func (s *Service) QueueStatus() (*pyjson.Object, error) { return s.QueueStatusFor(Unscoped()) }

// QueueStatusFor is QueueStatus; non-admins get no config path, path map or
// worker error text.
func (s *Service) QueueStatusFor(sc Scope) (*pyjson.Object, error) {
	st := s.inspect()
	if st.fatal != nil {
		return nil, st.fatal
	}
	q := queueConfig(st.config)
	s.mu.Lock()
	started, startErr := s.queue != nil, s.startError
	s.mu.Unlock()
	policy := pyjson.NewObject("allow_colocation", false, "max_jobs_per_gpu", nil, "max_utilization_pct", nil,
		"min_free_memory_mb", nil, "path_map", []any{})
	if q != nil {
		policy = pyjson.NewObject("allow_colocation", pyjson.Truthy(q.Value("allow_colocation")),
			"max_jobs_per_gpu", q.Value("max_jobs_per_gpu"), "max_utilization_pct", q.Value("max_utilization_pct"),
			"min_free_memory_mb", q.Value("min_free_memory_mb"), "path_map", q.Value("path_map"))
	}
	out := pyjson.NewObject("available", true, "enabled", q != nil && pyjson.Truthy(q.Value("enabled")),
		"worker_started", started, "worker_error", startErr, "config_path", st.path,
		"config_present", st.present, "config_error", errOrNil(st.err), "policy", policy,
		"checked_at", clock.UTCNow())
	if !sc.Admin {
		out.Delete("config_path")
		policy.Set("path_map", []any{})
		if st.err != "" {
			out.Set("config_error", memberConfigError)
		}
		if startErr != nil {
			out.Set("worker_error", memberQueueError)
		}
	}
	return out, nil
}

func asGpuError(err error, code string) error {
	var qe *QueueError
	if errors.As(err, &qe) {
		return &Error{qe.Status, qe.Msg, code}
	}
	return err
}

// QueueSubmit is GpuService.queue_submit.
func (s *Service) QueueSubmit(body *pyjson.Object, owner, project, session, task string) (*pyjson.Object, error) {
	return s.QueueSubmitFor(Unscoped(), body, owner, project, session, task)
}

// QueueSubmitFor is QueueSubmit for one project: a named server the project
// does not register is refused (404) before validation; a valid job of a
// project that registers no server is refused (403).  The worker places a
// job only on its project's registered servers (Queue.allowed).
func (s *Service) QueueSubmitFor(sc Scope, body *pyjson.Object, owner, project, session, task string) (*pyjson.Object, error) {
	return s.QueueSubmitWake(sc, body, owner, project, session, task, Wake{})
}

// QueueSubmitWake is QueueSubmitFor that records whom the job's end wakes
// (wake.go).
func (s *Service) QueueSubmitWake(sc Scope, body *pyjson.Object, owner, project, session, task string, wake Wake) (*pyjson.Object, error) {
	if body != nil && !sc.All {
		if name := pytext.Strip(strField(body, "server")); name != "" && !sc.Allows(name) {
			return nil, errNotRegistered(name)
		}
	}
	payload := pyjson.NewObject()
	if body != nil {
		payload = body.Copy()
	}
	payload.Set("owner", owner).Set("project", project).Set("session", session)
	if task != "" {
		payload.Set("task", task)
	}
	q, err := s.queueService()
	if err != nil {
		return nil, err
	}
	var check func(cfg *pyjson.Object) error
	if !sc.All {
		check = func(cfg *pyjson.Object) error {
			servers, _ := cfg.Value("servers").([]any)
			if len(sc.filter(servers)) == 0 {
				return errNoneRegistered()
			}
			return nil
		}
		if name := pytext.Strip(strField(payload, "server")); name != "" {
			if cfg, err := q.loadConfig(); err == nil {
				servers, _ := cfg.Value("servers").([]any)
				payload.Set("server", sc.canonical(name, servers))
			}
		}
	}
	job, err := q.SubmitWake(payload, !s.Replay, check, wake)
	return job, asGpuError(err, "queue_invalid")
}

// QueueSubmitWorkflow submits a multi-step DAG workflow with default unscoped access.
func (s *Service) QueueSubmitWorkflow(body *pyjson.Object, owner, project, session, task string) (*pyjson.Object, error) {
	return s.QueueSubmitWorkflowWake(Unscoped(), body, owner, project, session, task, Wake{})
}

// QueueSubmitWorkflowWake submits a multi-step DAG workflow within project scope.
func (s *Service) QueueSubmitWorkflowWake(sc Scope, body *pyjson.Object, owner, project, session, task string, wake Wake) (*pyjson.Object, error) {
	payload := pyjson.NewObject()
	if body != nil {
		payload = body.Copy()
	}
	if !sc.All {
		if name := pytext.Strip(strField(payload, "server")); name != "" && !sc.Allows(name) {
			return nil, errNotRegistered(name)
		}
		if steps, ok := payload.Value("steps").([]any); ok {
			for _, item := range steps {
				if step, isObj := item.(*pyjson.Object); isObj && step != nil {
					if name := pytext.Strip(strField(step, "server")); name != "" && !sc.Allows(name) {
						return nil, errNotRegistered(name)
					}
				}
			}
		}
	}
	payload.Set("owner", owner).Set("project", project).Set("session", session)
	if task != "" {
		payload.Set("task", task)
	}
	if steps, ok := payload.Value("steps").([]any); ok {
		cleanSteps := make([]any, len(steps))
		for i, item := range steps {
			if step, isObj := item.(*pyjson.Object); isObj && step != nil {
				scCopy := step.Copy()
				scCopy.Set("owner", owner).Set("project", project).Set("session", session)
				cleanSteps[i] = scCopy
			} else {
				cleanSteps[i] = item
			}
		}
		payload.Set("steps", cleanSteps)
	}
	q, err := s.queueService()
	if err != nil {
		return nil, err
	}
	var check func(cfg *pyjson.Object) error
	if !sc.All {
		check = func(cfg *pyjson.Object) error {
			servers, _ := cfg.Value("servers").([]any)
			if len(sc.filter(servers)) == 0 {
				return errNoneRegistered()
			}
			return nil
		}
		if cfg, err := q.loadConfig(); err == nil {
			servers, _ := cfg.Value("servers").([]any)
			if name := pytext.Strip(strField(payload, "server")); name != "" {
				payload.Set("server", sc.canonical(name, servers))
			}
			if steps, ok := payload.Value("steps").([]any); ok {
				for _, item := range steps {
					if step, isObj := item.(*pyjson.Object); isObj && step != nil {
						if name := pytext.Strip(strField(step, "server")); name != "" {
							step.Set("server", sc.canonical(name, servers))
						}
					}
				}
			}
		}
	}
	out, err := q.SubmitWorkflowWake(payload, !s.Replay, check, wake)
	return out, asGpuError(err, "queue_invalid")
}

// QueueList is GpuService.queue_list.
func (s *Service) QueueList(f ListFilters) (*pyjson.Object, error) {
	q, err := s.queueService()
	if err != nil {
		return nil, err
	}
	out, err := q.List(f)
	return out, asGpuError(err, "queue_invalid")
}

// QueueGet is GpuService.queue_get.
func (s *Service) QueueGet(id string) (*pyjson.Object, error) {
	q, err := s.queueService()
	if err != nil {
		return nil, err
	}
	out, err := q.Get(id)
	return out, asGpuError(err, "queue_not_found")
}

// QueueCancel is GpuService.queue_cancel.
func (s *Service) QueueCancel(id string) (*pyjson.Object, error) {
	q, err := s.queueService()
	if err != nil {
		return nil, err
	}
	out, err := q.Cancel(id)
	return out, asGpuError(err, "queue_not_found")
}

// QueueLogs is GpuService.queue_logs.
func (s *Service) QueueLogs(id string, limit int64) (*pyjson.Object, error) {
	q, err := s.queueService()
	if err != nil {
		return nil, err
	}
	out, err := q.Logs(id, limit)
	return out, asGpuError(err, "queue_not_found")
}

// Close is GpuService.close.
func (s *Service) Close() {
	s.mu.Lock()
	q := s.queue
	s.queue = nil
	s.mu.Unlock()
	if q != nil {
		q.Close()
		q.db.Close() //nolint:errcheck
	}
}

// PrepareDispatch is GpuService.prepare_dispatch.
func (s *Service) PrepareDispatch(body *pyjson.Object) (*pyjson.Object, error) {
	return s.PrepareDispatchFor(Unscoped(), body)
}

// PrepareDispatchFor is PrepareDispatch over the registered servers only; a
// non-admin reply has no transport address, SSH preview or config path.
func (s *Service) PrepareDispatchFor(sc Scope, body *pyjson.Object) (*pyjson.Object, error) {
	cfg, path, err := s.requireEnabled()
	if err != nil {
		return nil, sc.redactErr(err)
	}
	if body == nil {
		body = pyjson.NewObject()
	}
	servers, _ := cfg.Value("servers").([]any)
	if !sc.All {
		if v := body.Value("server"); pyjson.Truthy(v) {
			name := pytext.Strip(pyjson.Str(v))
			if !sc.Allows(name) {
				return nil, errNotRegistered(name)
			}
			if canon := sc.canonical(name, servers); canon != name {
				body = body.Copy().Set("server", canon)
			}
		}
		scoped := sc.filter(servers)
		if len(servers) > 0 && len(scoped) == 0 {
			return nil, errNoneRegistered()
		}
		servers = scoped
	}
	request, err := BuildRequest(body, servers, clock.UTCNow())
	if err != nil {
		var de *DispatchError
		if errors.As(err, &de) {
			return nil, &Error{400, de.Error(), "dispatch_invalid"}
		}
		return nil, err
	}
	request.Set("config_path", path).Set("prepared_by", "ARK Studio GPU adapter")
	if !sc.Admin {
		request.Delete("config_path")
		request.Delete("ssh_preview")
		if t, ok := request.Value("transport").(*pyjson.Object); ok {
			t.Delete("host")
			t.Delete("port")
			t.Delete("user")
		}
		if srv, ok := request.Value("server").(*pyjson.Object); ok {
			request.Set("server", memberServer(srv))
		}
	}
	return request, nil
}

// Overview is overview.gpu_summary(gpu, project=...).
func (s *Service) Overview(project string) *pyjson.Object { return s.OverviewFor(Unscoped(), project) }

// OverviewFor is Overview for one project: the registered servers are counted,
// and free_gpus / gpus / probed_at are computed directly from the per-server
// cache for the requested scope so multi-project probes never wipe summaries.
func (s *Service) OverviewFor(sc Scope, project string) *pyjson.Object {
	out := pyjson.NewObject("available", false, "configured", false, "enabled", false, "queue_enabled", false,
		"servers", int64(0), "jobs", pyjson.NewObject(), "free_gpus", nil, "gpus", nil, "probed_at", nil)
	st := s.inspect()
	if st.fatal != nil {
		return out // except Exception: Home renders without GPU support
	}
	cfg := st.config
	out.Set("available", true)
	out.Set("configured", st.present && st.err == "")
	out.Set("enabled", cfg != nil && s.enabled(cfg))
	if cfg != nil {
		servers, _ := cfg.Value("servers").([]any)
		out.Set("servers", int64(len(sc.filter(servers))))
	}
	q := queueConfig(cfg)
	out.Set("queue_enabled", q != nil && pyjson.Truthy(q.Value("enabled")))
	if freeGPUs, totalGPUs, probedAt, ok := s.scopedCacheSummary(sc); ok {
		out.Set("free_gpus", freeGPUs).Set("gpus", totalGPUs).Set("probed_at", probedAt)
	}
	if out.Value("queue_enabled") == true && out.Value("enabled") == true {
		var jobs []any
		if list, err := s.QueueListWithActive(project, 200); err == nil {
			jobs, _ = list.Value("jobs").([]any)
		}
		counts := pyjson.NewObject()
		for _, item := range jobs {
			job := item.(*pyjson.Object)
			key := orStr(job.Value("status"), orStr(job.Value("state"), "unknown"))
			n, _ := counts.Value(key).(int64)
			counts.Set(key, n+1)
		}
		out.Set("jobs", counts)
	}
	return out
}

func (s *Service) scopedCacheSummary(sc Scope) (freeGPUs, totalGPUs int64, probedAtStr string, ok bool) {
	s.summaryMu.Lock()
	var results []*pyjson.Object
	var newestAt time.Time
	for _, name := range s.serverOrder {
		entry, exists := s.serverCache[name]
		if !exists || entry.result == nil || !sc.Allows(name) {
			continue
		}
		results = append(results, entry.result)
		if !ok || entry.probedAt.After(newestAt) {
			newestAt = entry.probedAt
			probedAtStr = entry.probedAtStr
			ok = true
		}
	}
	s.summaryMu.Unlock()
	if !ok {
		return 0, 0, "", false
	}
	for _, r := range results {
		if list, listOK := r.Value("gpus").([]any); listOK {
			totalGPUs += int64(len(list))
		}
	}
	ranked, _ := RankGPUs(results)
	return int64(len(ranked)), totalGPUs, probedAtStr, true
}
