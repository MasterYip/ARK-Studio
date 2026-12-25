// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package gpu

// backend.go defines the compute Backend abstraction and the built-in process
// backends: ssh_gpu (default), ssh_exec (SSH without nvidia-smi), and
// local_exec (opt-in local host execution).

import (
	"context"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
)

// LaunchResult describes the outcome of submitting/starting a job on a Backend.
type LaunchResult struct {
	Status         string // "running" | "queued" | "starting" | "errored" | "completed" | "canceled"
	PID            int64
	PGID           int64
	ExternalID     string
	ExternalState  string
	GPUIndices     []int
	ExitCode       *int64
	LogPath        string
	LogTail        string
	Error          string
	TelemetryLevel string
	Reconciled     bool
	TimedOut       bool
}

// PollResult describes the live state of a launched job on a Backend.
type PollResult struct {
	Unknown       bool   // transient poll failure; caller keeps current status
	Status        string // "queued" | "starting" | "running" | "completed" | "errored" | "canceled"
	PID           int64
	ExternalID    string
	ExternalState string
	StatusDetail  string
	GPUIndices    []int
	ExitCode      *int64
	Error         string
	LogTail       string
	LogPath       string
}

// BackendDeps carries injectable command/probe runners so unit tests can mock
// SSH, local bash, and external script execution cleanly.
type BackendDeps struct {
	ProbeRunner   Runner
	SystemRunner  ContextRunner
	AllocRunner   Runner
	CommandRunner func(ctx context.Context, server *pyjson.Object, command string, timeout int) CommandResult
	LocalRunner   func(ctx context.Context, command string, timeout int) CommandResult
	ExecRunner    func(ctx context.Context, name string, args []string, stdin []byte, timeout int) CommandResult
	ExecEnvRunner func(ctx context.Context, name string, args []string, stdin []byte, extraEnv []string, timeout int) CommandResult
	AdapterEnv    func() []string
	WorkerBridge  WorkerTunnelBridge
}

func (d BackendDeps) runRemote(ctx context.Context, server *pyjson.Object, command string, timeout int) CommandResult {
	if d.CommandRunner != nil {
		return d.CommandRunner(ctx, server, command, timeout)
	}
	return RunRemoteCommandContext(ctx, server, command, timeout)
}

func (d BackendDeps) runLocal(ctx context.Context, command string, timeout int) CommandResult {
	if d.LocalRunner != nil {
		return d.LocalRunner(ctx, command, timeout)
	}
	return RunLocalCommandContext(ctx, command, timeout)
}

func (d BackendDeps) runExec(ctx context.Context, name string, args []string, stdin []byte, timeout int) CommandResult {
	return d.runExecWithEnv(ctx, name, args, stdin, nil, timeout)
}

func (d BackendDeps) runExecWithEnv(ctx context.Context, name string, args []string, stdin []byte, extraEnv []string, timeout int) CommandResult {
	if d.ExecEnvRunner != nil {
		return d.ExecEnvRunner(ctx, name, args, stdin, extraEnv, timeout)
	}
	if d.ExecRunner != nil {
		return d.ExecRunner(ctx, name, args, stdin, timeout)
	}
	return RunExecCommandEnvContext(ctx, name, args, stdin, extraEnv, timeout)
}

// Backend is the narrow execution & telemetry contract for one compute target.
type Backend interface {
	Kind() string
	TelemetryLevel(server *pyjson.Object) string
	Probe(ctx context.Context, server *pyjson.Object, timeout int, dataPaths ...string) (*pyjson.Object, error)
	ProbeForQueue(ctx context.Context, server *pyjson.Object, timeout int) (*pyjson.Object, error)
	Launch(ctx context.Context, server, job, cfg *pyjson.Object, gpuIndices []int) (LaunchResult, error)
	Poll(ctx context.Context, server, job, cfg *pyjson.Object) (PollResult, error)
	Cancel(ctx context.Context, server, job, cfg *pyjson.Object) error
	Logs(ctx context.Context, server, job, cfg *pyjson.Object, tail int) (*pyjson.Object, error)
}

// BackendFor returns the Backend implementation for a configured server.
func BackendFor(server *pyjson.Object, deps BackendDeps) Backend {
	switch ServerBackend(server) {
	case "ssh_exec":
		return &sshExecBackend{deps: deps}
	case "local_exec":
		return &localExecBackend{deps: deps}
	case "slurm":
		return &slurmBackend{deps: deps}
	case "external_script":
		return &externalScriptBackend{deps: deps}
	case "worker_tunnel":
		return &workerTunnelBackend{deps: deps}
	default:
		return &sshGPUBackend{deps: deps}
	}
}

// ------------------------------------------------ shared process helpers

func buildJobScript(cfg, job, server *pyjson.Object, gpuIndices []int) (string, string) {
	queue := cfg.Value("queue").(*pyjson.Object)
	maps := pathMaps(queue)
	serverName := pyjson.Str(server.Value("name"))
	id := pyjson.Str(job.Value("id"))
	state := ServerStateDir(server, queue) + "/" + id
	statusPath := state + "/status"
	env := pyjson.NewObject()
	if qe, ok := queue.Value("env").(*pyjson.Object); ok {
		env.Update(qe)
	}
	if je, ok := job.Value("env").(*pyjson.Object); ok {
		env.Update(je)
	}
	mapped := map[string]string{}
	for _, k := range env.Keys() {
		mapped[k] = mapText(pyjson.Str(env.Value(k)), maps, serverName)
	}
	mode := pyjson.Str(orEmpty(job.Value("execution_mode")))
	if mode == "" {
		mode = "managed"
	}
	if mode != "direct" {
		devices := make([]string, len(gpuIndices))
		for i, idx := range gpuIndices {
			devices[i] = strconv.Itoa(idx)
		}
		mapped["CUDA_VISIBLE_DEVICES"] = strings.Join(devices, ",")
	}
	mapped["ARK_GPU_JOB_ID"] = id
	mapped["ARK_GPU_JOB_STATUS"] = statusPath
	lines := []string{"#!/usr/bin/env bash", "set -o pipefail"}
	if setup := pyjson.Str(orEmpty(queue.Value("setup"))); setup != "" {
		lines = append(lines, mapText(setup, maps, serverName))
	}
	workDir := mapPath(pyjson.Str(orEmpty(job.Value("work_dir"))), maps, serverName)
	if workDir != "" {
		lines = append(lines, "cd "+ShlexQuote(workDir)+" || exit 86")
	}
	keys := make([]string, 0, len(mapped))
	for k := range mapped {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	exports := make([]string, len(keys))
	for i, k := range keys {
		exports[i] = k + "=" + ShlexQuote(mapped[k])
	}
	lines = append(lines, "export "+strings.Join(exports, " "))
	lines = append(lines, `export ARK_SHM_DIR="${ARK_SHM_DIR:-`+jobShmDirShellExpr(id)+`}"`)
	lines = append(lines, `trap 'code=$?; [ -f "$ARK_GPU_JOB_STATUS" ] || { tmp="${ARK_GPU_JOB_STATUS}.tmp.$$"; printf '\''%s\n'\'' "$code" > "$tmp" && mv -f "$tmp" "$ARK_GPU_JOB_STATUS"; }' EXIT`)
	lines = append(lines, mapText(pyjson.Str(job.Value("command")), maps, serverName))
	lines = append(lines, "code=$?", `tmp="${ARK_GPU_JOB_STATUS}.tmp.$$"; printf '%s\n' "$code" > "$tmp" && mv -f "$tmp" "$ARK_GPU_JOB_STATUS"`, `exit "$code"`)
	return state, strings.Join(lines, "\n") + "\n"
}

type shellRunner func(ctx context.Context, command string, timeout int) CommandResult

// killGraceDecisec is the SIGTERM -> SIGKILL wait in 0.1s units (default 50 = 5.0s).
var killGraceDecisec = 50

func parseLaunchPID(stdout string) (int64, error) {
	for _, line := range pytext.SplitLines(stdout, false) {
		trimmed := pytext.Strip(line)
		if strings.HasPrefix(trimmed, "__ARK_PID__:") {
			raw := pytext.Strip(strings.TrimPrefix(trimmed, "__ARK_PID__:"))
			if raw != "" && pytext.IsDigit(raw) {
				n, err := pytext.Int(raw)
				if err != nil {
					return 0, &ValueError{"invalid literal for int() with base 10: " + pyjson.Repr(raw)}
				}
				if n > 0 {
					return n, nil
				}
			}
		}
	}
	var pid int64
	for _, token := range strings.FieldsFunc(stdout, pytext.IsSpace) {
		if pytext.IsDigit(token) {
			n, err := pytext.Int(token)
			if err != nil {
				return 0, &ValueError{"invalid literal for int() with base 10: " + pyjson.Repr(token)}
			}
			pid = n
		}
	}
	return pid, nil
}

func launchShellProcess(ctx context.Context, server, job, cfg *pyjson.Object, gpuIndices []int, telemetry string, run shellRunner) (LaunchResult, error) {
	jobID := pyjson.Str(job.Value("id"))
	state, body := buildJobScript(cfg, job, server, gpuIndices)
	logPath := state + "/job.log"
	cmd := buildScopedLaunchCommand(state, jobID, body)
	result := run(ctx, cmd, 20)
	pid, err := parseLaunchPID(result.Stdout)
	if err != nil {
		return LaunchResult{}, err
	}
	if !result.OK() || pid == 0 {
		msg := result.Message
		if msg == "" {
			msg = "could not launch remote job"
		}
		return LaunchResult{
			Status:         "errored",
			LogPath:        logPath,
			LogTail:        logTail(result.Stdout+"\n"+result.Stderr, 20),
			Error:          pytext.Prefix(msg, 500),
			TelemetryLevel: telemetry,
		}, nil
	}
	return LaunchResult{
		Status:         "running",
		PID:            pid,
		PGID:           pid,
		LogPath:        logPath,
		TelemetryLevel: telemetry,
	}, nil
}

func pollShellProcess(ctx context.Context, server, job, cfg *pyjson.Object, run shellRunner) (PollResult, error) {
	queue := cfg.Value("queue").(*pyjson.Object)
	jobID := pyjson.Str(job.Value("id"))
	state := ServerStateDir(server, queue) + "/" + jobID
	statusPath := ShlexQuote(state + "/status")
	pidPath := ShlexQuote(state + "/pid")
	logPath := state + "/job.log"
	qNeedle := ShlexQuote("ARK_GPU_JOB_ID=" + jobID)
	failureTail := `printf '\n` + logTailMarker + `\n'; ` +
		"tail -n 20 " + ShlexQuote(logPath) + " 2>/dev/null | tail -c 8192"

	pid, hasPID := pidOf(job)
	var command string
	if hasPID {
		p := strconv.FormatInt(pid, 10)
		command = "if [ -f " + statusPath + " ]; then code=$(cat " + statusPath + " 2>/dev/null | tr -dc '0-9-'); echo \"__ARK_POLL__:DONE:$code\"; " +
			`if [ "$code" != 0 ]; then ` + failureTail + "; fi; " +
			"else p=" + p + `; if _pid_live "$p"; then ` +
			`if [ ! -r "/proc/$p/environ" ] || tr '\0' '\n' < "/proc/$p/environ" 2>/dev/null | grep -Fqx ` + qNeedle + `; then echo "__ARK_POLL__:RUNNING:$p"; else echo "__ARK_POLL__:LOST"; ` + failureTail + "; fi; " +
			`elif _pg_live "$p"; then echo "__ARK_POLL__:RUNNING:$p"; ` +
			`else echo "__ARK_POLL__:LOST"; ` + failureTail + "; fi; fi"
	} else {
		command = "if [ -f " + statusPath + " ]; then code=$(cat " + statusPath + " 2>/dev/null | tr -dc '0-9-'); echo \"__ARK_POLL__:DONE:$code\"; " +
			`if [ "$code" != 0 ]; then ` + failureTail + "; fi; " +
			"elif [ -s " + pidPath + " ]; then p=$(cat " + pidPath + " 2>/dev/null | tr -dc '0-9'); " +
			`if [ -n "$p" ] && _pid_live "$p"; then ` +
			`if [ ! -r "/proc/$p/environ" ] || tr '\0' '\n' < "/proc/$p/environ" 2>/dev/null | grep -Fqx ` + qNeedle + `; then echo "__ARK_POLL__:RUNNING:$p"; else echo "__ARK_POLL__:LOST"; ` + failureTail + "; fi; " +
			`elif [ -n "$p" ] && _pg_live "$p"; then echo "__ARK_POLL__:RUNNING:$p"; ` +
			`else echo "__ARK_POLL__:LOST"; ` + failureTail + "; fi; " +
			`else echo "__ARK_POLL__:LOST"; ` + failureTail + "; fi"
	}
	command = reclaimLiveHelpers + command // a zombie-only group has ended (T-0736)
	result := run(ctx, command, 12)
	if !result.OK() {
		return PollResult{Unknown: true, Error: result.Message, LogPath: logPath}, nil
	}
	output, log := result.Stdout, ""
	if i := strings.Index(output, logTailMarker); i >= 0 {
		output, log = output[:i], output[i+len(logTailMarker):]
	}
	protoLine := ""
	for _, line := range pytext.SplitLines(output, false) {
		trimmed := pytext.Strip(line)
		if strings.HasPrefix(trimmed, "__ARK_POLL__:") {
			protoLine = strings.TrimPrefix(trimmed, "__ARK_POLL__:")
		}
	}
	if protoLine == "" {
		protoLine = pytext.Strip(output)
	}
	log = logTail(pytext.Strip(log), 20)
	if protoLine == "RUNNING" {
		return PollResult{Status: "running", PID: pid, LogPath: logPath}, nil
	}
	if strings.HasPrefix(protoLine, "RUNNING:") {
		if parsedPID, err := pytext.Int(strings.TrimPrefix(protoLine, "RUNNING:")); err == nil && parsedPID > 0 {
			return PollResult{Status: "running", PID: parsedPID, LogPath: logPath}, nil
		}
	}
	if strings.HasPrefix(protoLine, "DONE:") {
		if n, err := pytext.Int(strings.TrimPrefix(protoLine, "DONE:")); err == nil {
			if n == 0 {
				return PollResult{Status: "completed", ExitCode: &n, LogTail: log, LogPath: logPath}, nil
			}
			errText := "remote process exited with code " + strconv.FormatInt(n, 10)
			if log != "" {
				lines := pytext.SplitLines(log, false)
				errText += ": " + lines[len(lines)-1]
			}
			return PollResult{Status: "errored", ExitCode: &n, Error: pytext.Prefix(errText, 500), LogTail: log, LogPath: logPath}, nil
		}
	}
	neg := int64(-1)
	errText := "remote process exited with code -1"
	if !hasPID {
		errText = "stale starting job: remote process not found"
	}
	if log != "" {
		lines := pytext.SplitLines(log, false)
		errText += ": " + lines[len(lines)-1]
	}
	return PollResult{Status: "errored", ExitCode: &neg, Error: pytext.Prefix(errText, 500), LogTail: log, LogPath: logPath}, nil
}

func killShellCommand(pid int64, pidPath, jobID string, graceDecisec int) string {
	stateDir := ""
	if pidPath != "" {
		stateDir = strings.TrimSuffix(pidPath, "/pid")
	}
	return reclaimShellCommand(pid, stateDir, jobID, graceDecisec)
}

func cancelShellProcess(ctx context.Context, server, job, cfg *pyjson.Object, run shellRunner) error {
	return reclaimShellProcess(ctx, server, job, cfg, killGraceDecisec, run)
}

func logsShellProcess(ctx context.Context, job *pyjson.Object, tail int, run shellRunner) (*pyjson.Object, error) {
	logPath := pyjson.Str(orEmpty(job.Value("log_path")))
	if logPath == "" {
		return nil, nil
	}
	result := run(ctx, "tail -n "+strconv.Itoa(tail)+" "+ShlexQuote(logPath)+" 2>/dev/null | tail -c 65536", 15)
	if result.OK() && result.Stdout != "" {
		return pyjson.NewObject("log", lastRunes(result.Stdout, 65536), "path", logPath, "cached", false), nil
	}
	return nil, nil
}

func probeSystemOnly(ctx context.Context, server *pyjson.Object, backend string, timeout int, run shellRunner, dataPaths []string) (*pyjson.Object, error) {
	started := time.Now()
	limit := timeoutOf(server, timeout)
	public := PublicServer(server)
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
		"backend", backend,
		"telemetry_level", "process",
	)
	cmd := SystemOnlyCommandForPaths(dataPaths)
	res := run(ctx, cmd, limit)
	payload.Set("duration_ms", max(res.DurationMS, time.Since(started).Milliseconds()))
	if IsProbeBusy(res.Stdout) {
		payload.Set("error", pyjson.NewObject("kind", "probe_busy", "message", probeBusyMessage))
		return payload, nil
	}
	if !res.OK() {
		kind, message := res.ErrorKind, res.Message
		if kind == "" {
			kind = "command_failed"
		}
		if message == "" {
			message = "system probe failed"
		}
		payload.Set("error", pyjson.NewObject("kind", kind, "message", message))
		return payload, nil
	}
	system, err := ParseSystem(res.Stdout)
	if err != nil {
		payload.Set("system", pyjson.NewObject("error", pytext.Prefix(errTypeName(err)+": "+err.Error(), 300)))
	} else {
		payload.Set("system", system)
	}
	if storage := ParseStorage(res.Stdout, dataPaths); len(storage) > 0 {
		payload.Set("storage", storage)
	}
	attachMountHealth(payload, res.Stdout)
	payload.Set("ok", true)
	return payload, nil
}

// ------------------------------------------------ ssh_gpu backend

type sshGPUBackend struct {
	deps BackendDeps
}

func (b *sshGPUBackend) Kind() string { return "ssh_gpu" }

func (b *sshGPUBackend) TelemetryLevel(server *pyjson.Object) string {
	if !ServerHasGPU(server) {
		return "process"
	}
	return "rich"
}

func (b *sshGPUBackend) Probe(ctx context.Context, server *pyjson.Object, timeout int, dataPaths ...string) (*pyjson.Object, error) {
	if !ServerHasGPU(server) {
		return probeSystemOnly(ctx, server, "ssh_gpu", timeout, func(c context.Context, cmd string, limit int) CommandResult {
			if b.deps.SystemRunner != nil {
				return b.deps.SystemRunner(c, server, limit)
			}
			return b.deps.runRemote(c, server, cmd, limit)
		}, dataPaths)
	}
	runner := b.deps.ProbeRunner
	if runner == nil {
		runner = RunRemote
	}
	sysRunner := b.deps.SystemRunner
	return ProbeServerContext(ctx, server, runner, timeout, sysRunner, dataPaths...)
}

func (b *sshGPUBackend) ProbeForQueue(ctx context.Context, server *pyjson.Object, timeout int) (*pyjson.Object, error) {
	return b.ProbeForQueueWithPaths(ctx, server, timeout, nil)
}

func (b *sshGPUBackend) ProbeForQueueWithPaths(ctx context.Context, server *pyjson.Object, timeout int, dataPaths []string) (*pyjson.Object, error) {
	if !ServerHasGPU(server) {
		return probeSystemOnly(ctx, server, "ssh_gpu", timeout, func(c context.Context, cmd string, limit int) CommandResult {
			return b.deps.runRemote(c, server, cmd, limit)
		}, dataPaths)
	}
	runner := b.deps.AllocRunner
	if runner == nil || (len(dataPaths) > 0 && reflect.ValueOf(runner).Pointer() == reflect.ValueOf(RunRemoteAllocation).Pointer()) {
		if len(dataPaths) > 0 {
			cmd := AllocationCommandForPaths(dataPaths)
			runner = func(srv *pyjson.Object, limit int) CommandResult {
				return b.deps.runRemote(ctx, srv, cmd, limit)
			}
		} else {
			runner = RunRemoteAllocation
		}
	}
	return ProbeServerContext(ctx, server, runner, timeout, nil)
}

func (b *sshGPUBackend) Launch(ctx context.Context, server, job, cfg *pyjson.Object, gpuIndices []int) (LaunchResult, error) {
	return launchShellProcess(ctx, server, job, cfg, gpuIndices, b.TelemetryLevel(server), func(c context.Context, cmd string, limit int) CommandResult {
		return b.deps.runRemote(c, server, cmd, limit)
	})
}

func (b *sshGPUBackend) Poll(ctx context.Context, server, job, cfg *pyjson.Object) (PollResult, error) {
	return pollShellProcess(ctx, server, job, cfg, func(c context.Context, cmd string, limit int) CommandResult {
		return b.deps.runRemote(c, server, cmd, limit)
	})
}

func (b *sshGPUBackend) Cancel(ctx context.Context, server, job, cfg *pyjson.Object) error {
	return cancelShellProcess(ctx, server, job, cfg, func(c context.Context, cmd string, limit int) CommandResult {
		return b.deps.runRemote(c, server, cmd, limit)
	})
}

func (b *sshGPUBackend) Reclaim(ctx context.Context, server, job, cfg *pyjson.Object) error {
	return reclaimShellProcess(ctx, server, job, cfg, reclaimGraceDecisec, func(c context.Context, cmd string, limit int) CommandResult {
		return b.deps.runRemote(c, server, cmd, limit)
	})
}

func (b *sshGPUBackend) Logs(ctx context.Context, server, job, cfg *pyjson.Object, tail int) (*pyjson.Object, error) {
	return logsShellProcess(ctx, job, tail, func(c context.Context, cmd string, limit int) CommandResult {
		return b.deps.runRemote(c, server, cmd, limit)
	})
}

// ------------------------------------------------ ssh_exec backend

type sshExecBackend struct {
	deps BackendDeps
}

func (b *sshExecBackend) Kind() string                           { return "ssh_exec" }
func (b *sshExecBackend) TelemetryLevel(_ *pyjson.Object) string { return "process" }

func (b *sshExecBackend) Probe(ctx context.Context, server *pyjson.Object, timeout int, dataPaths ...string) (*pyjson.Object, error) {
	return probeSystemOnly(ctx, server, "ssh_exec", timeout, func(c context.Context, cmd string, limit int) CommandResult {
		if b.deps.SystemRunner != nil {
			return b.deps.SystemRunner(c, server, limit)
		}
		return b.deps.runRemote(c, server, cmd, limit)
	}, dataPaths)
}

func (b *sshExecBackend) ProbeForQueue(ctx context.Context, server *pyjson.Object, timeout int) (*pyjson.Object, error) {
	return b.ProbeForQueueWithPaths(ctx, server, timeout, nil)
}

func (b *sshExecBackend) ProbeForQueueWithPaths(ctx context.Context, server *pyjson.Object, timeout int, dataPaths []string) (*pyjson.Object, error) {
	return probeSystemOnly(ctx, server, "ssh_exec", timeout, func(c context.Context, cmd string, limit int) CommandResult {
		if b.deps.SystemRunner != nil {
			return b.deps.SystemRunner(c, server, limit)
		}
		return b.deps.runRemote(c, server, cmd, limit)
	}, dataPaths)
}

func (b *sshExecBackend) Launch(ctx context.Context, server, job, cfg *pyjson.Object, gpuIndices []int) (LaunchResult, error) {
	return launchShellProcess(ctx, server, job, cfg, nil, "process", func(c context.Context, cmd string, limit int) CommandResult {
		return b.deps.runRemote(c, server, cmd, limit)
	})
}

func (b *sshExecBackend) Poll(ctx context.Context, server, job, cfg *pyjson.Object) (PollResult, error) {
	return pollShellProcess(ctx, server, job, cfg, func(c context.Context, cmd string, limit int) CommandResult {
		return b.deps.runRemote(c, server, cmd, limit)
	})
}

func (b *sshExecBackend) Cancel(ctx context.Context, server, job, cfg *pyjson.Object) error {
	return cancelShellProcess(ctx, server, job, cfg, func(c context.Context, cmd string, limit int) CommandResult {
		return b.deps.runRemote(c, server, cmd, limit)
	})
}

func (b *sshExecBackend) Reclaim(ctx context.Context, server, job, cfg *pyjson.Object) error {
	return reclaimShellProcess(ctx, server, job, cfg, reclaimGraceDecisec, func(c context.Context, cmd string, limit int) CommandResult {
		return b.deps.runRemote(c, server, cmd, limit)
	})
}

func (b *sshExecBackend) Logs(ctx context.Context, server, job, cfg *pyjson.Object, tail int) (*pyjson.Object, error) {
	return logsShellProcess(ctx, job, tail, func(c context.Context, cmd string, limit int) CommandResult {
		return b.deps.runRemote(c, server, cmd, limit)
	})
}

// ------------------------------------------------ local_exec backend

type localExecBackend struct {
	deps BackendDeps
}

func (b *localExecBackend) Kind() string                           { return "local_exec" }
func (b *localExecBackend) TelemetryLevel(_ *pyjson.Object) string { return "process" }

func (b *localExecBackend) Probe(ctx context.Context, server *pyjson.Object, timeout int, dataPaths ...string) (*pyjson.Object, error) {
	return probeSystemOnly(ctx, server, "local_exec", timeout, func(c context.Context, cmd string, limit int) CommandResult {
		return b.deps.runLocal(c, cmd, limit)
	}, dataPaths)
}

func (b *localExecBackend) ProbeForQueue(ctx context.Context, server *pyjson.Object, timeout int) (*pyjson.Object, error) {
	return b.ProbeForQueueWithPaths(ctx, server, timeout, nil)
}

func (b *localExecBackend) ProbeForQueueWithPaths(ctx context.Context, server *pyjson.Object, timeout int, dataPaths []string) (*pyjson.Object, error) {
	return probeSystemOnly(ctx, server, "local_exec", timeout, func(c context.Context, cmd string, limit int) CommandResult {
		return b.deps.runLocal(c, cmd, limit)
	}, dataPaths)
}

func (b *localExecBackend) Launch(ctx context.Context, server, job, cfg *pyjson.Object, gpuIndices []int) (LaunchResult, error) {
	return launchShellProcess(ctx, server, job, cfg, nil, "process", func(c context.Context, cmd string, limit int) CommandResult {
		return b.deps.runLocal(c, cmd, limit)
	})
}

func (b *localExecBackend) Poll(ctx context.Context, server, job, cfg *pyjson.Object) (PollResult, error) {
	return pollShellProcess(ctx, server, job, cfg, func(c context.Context, cmd string, limit int) CommandResult {
		return b.deps.runLocal(c, cmd, limit)
	})
}

func (b *localExecBackend) Cancel(ctx context.Context, server, job, cfg *pyjson.Object) error {
	return cancelShellProcess(ctx, server, job, cfg, func(c context.Context, cmd string, limit int) CommandResult {
		return b.deps.runLocal(c, cmd, limit)
	})
}

func (b *localExecBackend) Reclaim(ctx context.Context, server, job, cfg *pyjson.Object) error {
	return reclaimShellProcess(ctx, server, job, cfg, reclaimGraceDecisec, func(c context.Context, cmd string, limit int) CommandResult {
		return b.deps.runLocal(c, cmd, limit)
	})
}

func (b *localExecBackend) Logs(ctx context.Context, server, job, cfg *pyjson.Object, tail int) (*pyjson.Object, error) {
	return logsShellProcess(ctx, job, tail, func(c context.Context, cmd string, limit int) CommandResult {
		return b.deps.runLocal(c, cmd, limit)
	})
}
