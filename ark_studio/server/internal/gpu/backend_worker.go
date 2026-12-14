// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package gpu

// backend_worker.go implements the `worker_tunnel` compute Backend (F-0055 / D-0202),
// connecting ARK Studio's unified GPU/compute queue and dashboard directly to
// outbound-dialing ARK Workers running in `--mode compute` or `--mode hybrid`
// without requiring inbound SSH access.

import (
	"context"
	"errors"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
)

// WorkerGPU describes one GPU reported by a compute tunnel worker.
type WorkerGPU struct {
	Index          int
	Name           string
	MemoryUsedMB   int64
	MemoryTotalMB  int64
	MemoryFreeMB   int64
	UtilizationPct int64
	TemperatureC   int64
}

// WorkerDisk describes disk capacity on a compute worker's whitelisted work root.
type WorkerDisk struct {
	Path    string
	TotalGB float64
	FreeGB  float64
	UsedPct float64
}

// WorkerTelemetry is a compute worker's live hardware & job telemetry snapshot.
type WorkerTelemetry struct {
	CapturedAt string
	HasGPU     bool
	GPUs       []WorkerGPU
	CPUCores   int
	Load1      float64
	CPUPct     float64
	RAMTotalMB int64
	RAMUsedMB  int64
	RAMFreeMB  int64
	Disks      []WorkerDisk
	Error      string
}

// WorkerNode describes one registered compute/hybrid ARK Worker.
type WorkerNode struct {
	WorkerID    string
	Name        string
	Owner       string
	Mode        string
	Scope       string
	Online      bool
	AllowExec   bool
	HasGPU      bool
	Labels      []string
	WorkRoots   []string
	Telemetry   *WorkerTelemetry
	TelemetryAt time.Time
}

// WorkerJobLaunch is the detached job launch request sent across the worker tunnel.
type WorkerJobLaunch struct {
	JobID      string
	Script     string
	Command    string
	WorkDir    string
	Env        map[string]string
	GPUIndices []int
	TimeoutMin int
	Mode       string
}

// WorkerJobLaunched is the worker's response to launching a detached job.
type WorkerJobLaunched struct {
	JobID   string
	Status  string
	PID     int64
	PGID    int64
	LogPath string
	Error   string
}

// WorkerJobState is the worker's response to polling a detached job.
type WorkerJobState struct {
	JobID    string
	Status   string
	PID      int64
	ExitCode *int64
	Error    string
	LogPath  string
	LogTail  string
}

// WorkerJobLogs is the worker's response to fetching detached job logs.
type WorkerJobLogs struct {
	LogPath string
	Text    string
	Error   string
}

// WorkerTunnelBridge decouples internal/gpu from internal/remoteworker so the
// server package can wire remoteworker.Hub into gpu.Service without import cycles.
type WorkerTunnelBridge interface {
	ListComputeNodes() []WorkerNode
	GetComputeNode(workerID string) (WorkerNode, bool)
	ProbeComputeNode(ctx context.Context, workerID string) (WorkerTelemetry, error)
	LaunchComputeJob(ctx context.Context, workerID string, req WorkerJobLaunch) (WorkerJobLaunched, error)
	PollComputeJob(ctx context.Context, workerID, jobID string) (WorkerJobState, error)
	CancelComputeJob(ctx context.Context, workerID, jobID string, graceSec int) error
	ComputeJobLogs(ctx context.Context, workerID, jobID string, tail int) (WorkerJobLogs, error)
}

var workerNameSanitizeRE = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// WorkerServerName derives the canonical GPU server name for a compute tunnel worker.
func WorkerServerName(node WorkerNode) string {
	raw := strings.TrimSpace(node.Name)
	if raw == "" {
		raw = strings.TrimSpace(node.WorkerID)
	}
	clean := workerNameSanitizeRE.ReplaceAllString(raw, "-")
	clean = strings.Trim(clean, "._-")
	if len(clean) > 60 {
		clean = clean[:60]
		clean = strings.TrimRight(clean, "._-")
	}
	if clean == "" {
		clean = workerNameSanitizeRE.ReplaceAllString(strings.TrimSpace(node.WorkerID), "-")
		clean = strings.Trim(clean, "._-")
	}
	if len(clean) > 60 {
		clean = clean[:60]
	}
	if clean == "" {
		return "worker-node"
	}
	return clean
}

func synthesizeWorkerServer(node WorkerNode, name string) *pyjson.Object {
	tags := make([]any, 0, len(node.Labels)+1)
	seen := map[string]bool{}
	for _, lbl := range node.Labels {
		s := strings.TrimSpace(lbl)
		if s != "" && !seen[s] {
			seen[s] = true
			tags = append(tags, s)
		}
	}
	if !seen["tunnel"] {
		tags = append(tags, "tunnel")
	}
	hasGPU := node.HasGPU
	if node.Telemetry != nil && (node.Telemetry.HasGPU || len(node.Telemetry.GPUs) > 0) {
		hasGPU = true
	}
	note := "ARK Worker compute tunnel (" + node.WorkerID + ")"
	if !node.Online {
		note += " [offline]"
	}
	return pyjson.NewObject(
		"name", name,
		"host", "tunnel://"+node.WorkerID,
		"port", int64(0),
		"user", node.Owner,
		"tags", tags,
		"note", note,
		"enabled", true,
		"timeout_seconds", int64(10),
		"backend", "worker_tunnel",
		"gpu", hasGPU,
		"worker_id", node.WorkerID,
		"worker_owner", node.Owner,
		"worker_scope", node.Scope,
		"backend_config", pyjson.NewObject("worker_id", node.WorkerID),
	)
}

func defaultZeroConfigQueueConfig() *pyjson.Object {
	return pyjson.NewObject(
		"enabled", true,
		"defaults", pyjson.NewObject("port", int64(22), "user", nil, "timeout_seconds", int64(10)),
		"servers", []any{},
		"queue", pyjson.NewObject(
			"enabled", true,
			"state_dir", "/tmp/ark-gpu-queue",
			"poll_seconds", int64(5),
			"default_timeout_minutes", int64(240),
			"max_jobs_per_gpu", int64(1),
			"max_utilization_pct", int64(10),
			"min_free_memory_mb", int64(1024),
			"max_cpu_jobs_per_host", int64(0),
			"allow_colocation", false,
			"setup", nil,
			"path_map", []any{},
			"env", pyjson.NewObject(),
		),
	)
}

// mergeWorkerNodesIntoConfig appends active compute tunnel workers into cfg
// (creating an in-memory enabled config when gpu_servers.yaml is absent).
func mergeWorkerNodesIntoConfig(cfg *pyjson.Object, bridge WorkerTunnelBridge) (*pyjson.Object, bool) {
	if bridge == nil {
		return cfg, false
	}
	nodes := bridge.ListComputeNodes()
	if len(nodes) == 0 {
		return cfg, false
	}
	sortedNodes := append([]WorkerNode(nil), nodes...)
	sort.Slice(sortedNodes, func(i, j int) bool {
		return sortedNodes[i].WorkerID < sortedNodes[j].WorkerID
	})
	var out *pyjson.Object
	if cfg == nil {
		out = defaultZeroConfigQueueConfig()
	} else {
		out = cfg.Copy()
	}
	origServers, _ := out.Value("servers").([]any)
	servers := make([]any, 0, len(origServers)+len(sortedNodes))
	usedNames := map[string]bool{}
	usedWorkerIDs := map[string]bool{}
	for _, item := range origServers {
		servers = append(servers, item)
		if o, ok := item.(*pyjson.Object); ok {
			if n := scopeKey(pyjson.Str(o.Value("name"))); n != "" {
				usedNames[n] = true
			}
			if wid := workerIDOf(o); wid != "" {
				usedWorkerIDs[wid] = true
			}
		}
	}
	for _, node := range sortedNodes {
		if usedWorkerIDs[node.WorkerID] {
			continue
		}
		name := WorkerServerName(node)
		if usedNames[scopeKey(name)] {
			suffix := node.WorkerID
			if len(suffix) > 8 {
				suffix = suffix[len(suffix)-8:]
			}
			alt := name + "-" + suffix
			if len(alt) > 60 {
				alt = alt[len(alt)-60:]
			}
			name = alt
		}
		usedNames[scopeKey(name)] = true
		usedWorkerIDs[node.WorkerID] = true
		servers = append(servers, synthesizeWorkerServer(node, name))
	}
	out.Set("servers", servers)
	return out, true
}

func workerIDOf(server *pyjson.Object) string {
	if server == nil {
		return ""
	}
	if wid, ok := server.Value("worker_id").(string); ok && strings.TrimSpace(wid) != "" {
		return strings.TrimSpace(wid)
	}
	if wid, ok := ServerBackendConfig(server).Value("worker_id").(string); ok && strings.TrimSpace(wid) != "" {
		return strings.TrimSpace(wid)
	}
	if host, ok := server.Value("host").(string); ok && strings.HasPrefix(host, "tunnel://") {
		return strings.TrimPrefix(host, "tunnel://")
	}
	return ""
}

// ------------------------------------------------ worker_tunnel backend

type workerTunnelBackend struct {
	deps BackendDeps
}

func (b *workerTunnelBackend) Kind() string { return "worker_tunnel" }

func (b *workerTunnelBackend) TelemetryLevel(server *pyjson.Object) string {
	if ServerHasGPU(server) {
		return "rich"
	}
	return "process"
}

func (b *workerTunnelBackend) Probe(ctx context.Context, server *pyjson.Object, timeout int, _ ...string) (*pyjson.Object, error) {
	started := time.Now()
	public := PublicServer(server)
	wid := workerIDOf(server)
	tl := b.TelemetryLevel(server)
	payload := pyjson.NewObject(
		"server", public.Value("name"),
		"host", public.Value("host"),
		"port", public.Value("port"),
		"user", public.Value("user"),
		"ok", false,
		"gpus", []any{},
		"warnings", []any{},
		"error", nil,
		"duration_ms", int64(0),
		"backend", "worker_tunnel",
		"telemetry_level", tl,
		"via", "tunnel",
		"worker_id", wid,
	)
	if owner, ok := server.Value("worker_owner").(string); ok && owner != "" {
		payload.Set("worker_owner", owner)
	}
	if scope, ok := server.Value("worker_scope").(string); ok && scope != "" {
		payload.Set("worker_scope", scope)
	}
	if b.deps.WorkerBridge == nil || wid == "" {
		payload.Set("duration_ms", time.Since(started).Milliseconds())
		payload.Set("error", pyjson.NewObject("kind", "worker_unavailable", "message", "worker tunnel bridge is not configured"))
		return payload, nil
	}
	node, ok := b.deps.WorkerBridge.GetComputeNode(wid)
	if !ok || !node.Online {
		payload.Set("duration_ms", time.Since(started).Milliseconds())
		payload.Set("error", pyjson.NewObject("kind", "worker_offline", "message", "compute worker is offline"))
		return payload, nil
	}

	var tel WorkerTelemetry
	if node.Telemetry != nil && !node.TelemetryAt.IsZero() && time.Since(node.TelemetryAt) <= 3*time.Second {
		tel = *node.Telemetry
	} else {
		limit := timeoutOf(server, timeout)
		probeCtx, cancel := context.WithTimeout(ctx, time.Duration(limit)*time.Second)
		defer cancel()
		fresh, err := b.deps.WorkerBridge.ProbeComputeNode(probeCtx, wid)
		if err != nil {
			payload.Set("duration_ms", time.Since(started).Milliseconds())
			payload.Set("error", pyjson.NewObject("kind", "worker_probe_failed", "message", err.Error()))
			return payload, nil
		}
		tel = fresh
	}

	gpus := make([]any, 0, len(tel.GPUs))
	for _, g := range tel.GPUs {
		total := float64(g.MemoryTotalMB)
		used := float64(g.MemoryUsedMB)
		free := float64(g.MemoryFreeMB)
		if free <= 0 && total > 0 && used <= total {
			free = total - used
		}
		util := float64(g.UtilizationPct)
		score := round1(free * (1.0 - math.Min(100.0, math.Max(0.0, util))/100.0))
		gpuObj := pyjson.NewObject(
			"index", int64(g.Index),
			"name", g.Name,
			"memory_total_mb", round1(total),
			"memory_used_mb", round1(used),
			"free_memory_mb", round1(free),
			"utilization_pct", round1(util),
			"utilization_memory_pct", nil,
			"temperature_c", round1(float64(g.TemperatureC)),
			"power_w", nil,
			"score", score,
		)
		gpuObj.Set("occupancy_pct", OccupancyPct(gpuObj))
		gpus = append(gpus, gpuObj)
	}

	if tel.HasGPU || len(gpus) > 0 {
		payload.Set("telemetry_level", "rich")
	} else {
		payload.Set("telemetry_level", "process")
	}

	sysObj := pyjson.NewObject(
		"load1", tel.Load1,
		"load5", nil,
		"load15", nil,
		"cores", int64(tel.CPUCores),
		"cpu_load_pct", tel.CPUPct,
		"cpu_percent", tel.CPUPct,
		"memory_total_mb", int64(tel.RAMTotalMB),
		"memory_used_mb", int64(tel.RAMUsedMB),
		"memory_free_mb", int64(tel.RAMFreeMB),
		"memory_available_mb", int64(tel.RAMFreeMB),
		"processes", []any{},
		"process_util_available", false,
		"error", nil,
	)

	if len(tel.Disks) > 0 {
		storage := make([]any, 0, len(tel.Disks))
		for _, d := range tel.Disks {
			storage = append(storage, pyjson.NewObject(
				"mount", d.Path,
				"total_gb", d.TotalGB,
				"free_gb", d.FreeGB,
				"used_pct", d.UsedPct,
				"data_paths", []any{d.Path},
			))
		}
		payload.Set("storage", storage)
	}

	payload.Set("ok", true)
	payload.Set("gpus", gpus)
	payload.Set("system", sysObj)
	payload.Set("duration_ms", time.Since(started).Milliseconds())
	return payload, nil
}

func (b *workerTunnelBackend) ProbeForQueue(ctx context.Context, server *pyjson.Object, timeout int) (*pyjson.Object, error) {
	return b.Probe(ctx, server, timeout)
}

func (b *workerTunnelBackend) Launch(ctx context.Context, server, job, cfg *pyjson.Object, gpuIndices []int) (LaunchResult, error) {
	wid := workerIDOf(server)
	if b.deps.WorkerBridge == nil || wid == "" {
		return LaunchResult{Status: "errored", Error: "worker tunnel bridge is not configured"}, errors.New("worker tunnel bridge is not configured")
	}
	queue := cfg.Value("queue").(*pyjson.Object)
	maps := pathMaps(queue)
	serverName := pyjson.Str(server.Value("name"))
	jobID := pyjson.Str(job.Value("id"))

	envObj := pyjson.NewObject()
	if qe, ok := queue.Value("env").(*pyjson.Object); ok {
		envObj.Update(qe)
	}
	if je, ok := job.Value("env").(*pyjson.Object); ok {
		envObj.Update(je)
	}
	mappedEnv := map[string]string{}
	for _, k := range envObj.Keys() {
		mappedEnv[k] = mapText(pyjson.Str(envObj.Value(k)), maps, serverName)
	}
	mappedEnv["ARK_GPU_JOB_ID"] = jobID

	mode := pyjson.Str(orEmpty(job.Value("execution_mode")))
	if mode == "" {
		mode = "managed"
	}
	gpuList := make([]int, len(gpuIndices))
	copy(gpuList, gpuIndices)
	if mode != "direct" && len(gpuList) == 0 {
		mappedEnv["CUDA_VISIBLE_DEVICES"] = ""
	}
	workDir := mapPath(pyjson.Str(orEmpty(job.Value("work_dir"))), maps, serverName)
	cmdText := mapText(pyjson.Str(job.Value("command")), maps, serverName)

	var script string
	if setup := pyjson.Str(orEmpty(queue.Value("setup"))); setup != "" {
		lines := []string{
			"#!/usr/bin/env bash",
			"set -o pipefail",
			mapText(setup, maps, serverName),
		}
		if len(mappedEnv) > 0 {
			keys := make([]string, 0, len(mappedEnv))
			for k := range mappedEnv {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			parts := make([]string, len(keys))
			for i, k := range keys {
				parts[i] = k + "=" + ShlexQuote(mappedEnv[k])
			}
			lines = append(lines, "export "+strings.Join(parts, " "))
		}
		lines = append(lines, cmdText)
		script = strings.Join(lines, "\n") + "\n"
	}

	timeoutMin := int(intOr(job.Value("timeout_minutes"), 0))
	launchCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	resp, err := b.deps.WorkerBridge.LaunchComputeJob(launchCtx, wid, WorkerJobLaunch{
		JobID:      jobID,
		Script:     script,
		Command:    cmdText,
		WorkDir:    workDir,
		Env:        mappedEnv,
		GPUIndices: gpuList,
		TimeoutMin: timeoutMin,
		Mode:       mode,
	})
	if err != nil {
		// Reconcile once in case the worker started the job before the RPC dropped/timed out.
		pollCtx, pollCancel := context.WithTimeout(ctx, 5*time.Second)
		st, pollErr := b.deps.WorkerBridge.PollComputeJob(pollCtx, wid, jobID)
		pollCancel()
		if pollErr == nil && st.Status == "running" {
			pgid := st.PID
			return LaunchResult{
				Status:         "running",
				PID:            st.PID,
				PGID:           pgid,
				LogPath:        st.LogPath,
				TelemetryLevel: b.TelemetryLevel(server),
				Reconciled:     true,
			}, nil
		}
		msg := err.Error()
		if resp.Error != "" {
			msg = resp.Error
		}
		return LaunchResult{Status: "errored", Error: pytext.Prefix(msg, 500), TelemetryLevel: b.TelemetryLevel(server), Reconciled: true}, nil
	}
	st := resp.Status
	if st == "" {
		st = "running"
	}
	pgid := resp.PGID
	if pgid == 0 && resp.PID > 0 {
		pgid = resp.PID
	}
	return LaunchResult{
		Status:         st,
		PID:            resp.PID,
		PGID:           pgid,
		LogPath:        resp.LogPath,
		TelemetryLevel: b.TelemetryLevel(server),
	}, nil
}

func (b *workerTunnelBackend) Poll(ctx context.Context, server, job, _ *pyjson.Object) (PollResult, error) {
	wid := workerIDOf(server)
	jobID := pyjson.Str(job.Value("id"))
	logPath := pyjson.Str(orEmpty(job.Value("log_path")))
	if b.deps.WorkerBridge == nil || wid == "" {
		return PollResult{Unknown: true, LogPath: logPath}, nil
	}
	pollCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	st, err := b.deps.WorkerBridge.PollComputeJob(pollCtx, wid, jobID)
	if err != nil {
		// Transient disconnect or worker reconnect: keep job running until reconciliation.
		return PollResult{Unknown: true, Error: err.Error(), LogPath: logPath}, nil
	}
	if st.LogPath != "" {
		logPath = st.LogPath
	}
	switch st.Status {
	case "running":
		return PollResult{Status: "running", PID: st.PID, LogTail: st.LogTail, LogPath: logPath}, nil
	case "completed":
		code := int64(0)
		if st.ExitCode != nil {
			code = *st.ExitCode
		}
		return PollResult{Status: "completed", PID: st.PID, ExitCode: &code, LogTail: st.LogTail, LogPath: logPath}, nil
	case "canceled":
		return PollResult{Status: "canceled", PID: st.PID, ExitCode: st.ExitCode, Error: st.Error, LogTail: st.LogTail, LogPath: logPath}, nil
	case "errored":
		errMsg := st.Error
		if errMsg == "" && st.ExitCode != nil {
			errMsg = "remote process exited with code " + strconv.FormatInt(*st.ExitCode, 10)
		}
		return PollResult{Status: "errored", PID: st.PID, ExitCode: st.ExitCode, Error: pytext.Prefix(errMsg, 500), LogTail: st.LogTail, LogPath: logPath}, nil
	default:
		return PollResult{Unknown: true, Error: st.Error, LogPath: logPath}, nil
	}
}

func (b *workerTunnelBackend) Cancel(ctx context.Context, server, job, _ *pyjson.Object) error {
	wid := workerIDOf(server)
	jobID := pyjson.Str(job.Value("id"))
	if b.deps.WorkerBridge == nil || wid == "" {
		return nil
	}
	cancelCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	return b.deps.WorkerBridge.CancelComputeJob(cancelCtx, wid, jobID, 5)
}

func (b *workerTunnelBackend) Logs(ctx context.Context, server, job, _ *pyjson.Object, tail int) (*pyjson.Object, error) {
	wid := workerIDOf(server)
	jobID := pyjson.Str(job.Value("id"))
	if b.deps.WorkerBridge == nil || wid == "" {
		return nil, nil
	}
	if tail <= 0 {
		tail = 100
	}
	logsCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	resp, err := b.deps.WorkerBridge.ComputeJobLogs(logsCtx, wid, jobID, tail)
	if err != nil {
		return nil, nil
	}
	path := resp.LogPath
	if path == "" {
		path = pyjson.Str(orEmpty(job.Value("log_path")))
	}
	return pyjson.NewObject("log", lastRunes(resp.Text, 65536), "path", path, "cached", false), nil
}
