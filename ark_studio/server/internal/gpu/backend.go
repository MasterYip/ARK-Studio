// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package gpu

// backend.go defines the compute Backend abstraction and the built-in process
// backends: ssh_gpu (default), ssh_exec (SSH without nvidia-smi), and
// local_exec (opt-in local host execution).

import (
	"context"
	"sort"
	"strconv"
	"strings"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
)

// LaunchResult describes the outcome of submitting/starting a job on a Backend.
type LaunchResult struct {
	Status         string // "running" | "queued" | "starting" | "errored"
	PID            int64
	ExternalID     string
	ExternalState  string
	LogPath        string
	LogTail        string
	Error          string
	TelemetryLevel string
}

// PollResult describes the live state of a launched job on a Backend.
type PollResult struct {
	Unknown       bool   // transient poll failure; caller keeps current status
	Status        string // "queued" | "starting" | "running" | "completed" | "errored" | "canceled"
	PID           int64
	ExternalState string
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
	lines = append(lines, `trap 'code=$?; [ -f "$ARK_GPU_JOB_STATUS" ] || echo "$code" > "$ARK_GPU_JOB_STATUS"' EXIT`)
	lines = append(lines, mapText(pyjson.Str(job.Value("command")), maps, serverName))
	lines = append(lines, "code=$?", `echo "$code" > "$ARK_GPU_JOB_STATUS"`, `exit "$code"`)
	return state, strings.Join(lines, "\n") + "\n"
}

type shellRunner func(ctx context.Context, command string, timeout int) CommandResult

func launchShellProcess(ctx context.Context, server, job, cfg *pyjson.Object, gpuIndices []int, telemetry string, run shellRunner) (LaunchResult, error) {
	state, body := buildJobScript(cfg, job, server, gpuIndices)
	logPath, pidPath, launchPath := state+"/job.log", state+"/pid", state+"/launch.sh"
	launcher := "#!/usr/bin/env bash\n" + "echo $$ > " + ShlexQuote(pidPath) + "\n" +
		"exec bash " + ShlexQuote(state) + "/job.sh\n"
	qs := ShlexQuote(state)
	cmd := "mkdir -p " + qs + " && " +
		"printf '%s' " + ShlexQuote(body) + " > " + qs + "/job.sh && " +
		"printf '%s' " + ShlexQuote(launcher) + " > " + ShlexQuote(launchPath) + " && " +
		"chmod +x " + qs + "/job.sh " + ShlexQuote(launchPath) + " && " +
		"setsid -f bash " + ShlexQuote(launchPath) + " </dev/null > " + ShlexQuote(logPath) + " 2>&1; " +
		"for i in $(seq 1 50); do [ -s " + ShlexQuote(pidPath) + " ] && break; sleep 0.1; done; " +
		"cat " + ShlexQuote(pidPath) + " 2>/dev/null || true"
	result := run(ctx, cmd, 20)
	var pid int64
	for _, token := range strings.FieldsFunc(result.Stdout, pytext.IsSpace) {
		if pytext.IsDigit(token) {
			n, err := pytext.Int(token)
			if err != nil {
				return LaunchResult{}, &ValueError{"invalid literal for int() with base 10: " + pyjson.Repr(token)}
			}
			pid = n
		}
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
		LogPath:        logPath,
		TelemetryLevel: telemetry,
	}, nil
}

func pollShellProcess(ctx context.Context, server, job, cfg *pyjson.Object, run shellRunner) (PollResult, error) {
	queue := cfg.Value("queue").(*pyjson.Object)
	state := ServerStateDir(server, queue) + "/" + pyjson.Str(job.Value("id"))
	statusPath := ShlexQuote(state + "/status")
	pidPath := ShlexQuote(state + "/pid")
	logPath := state + "/job.log"
	failureTail := `printf '\n` + logTailMarker + `\n'; ` +
		"tail -n 20 " + ShlexQuote(logPath) + " 2>/dev/null | tail -c 8192"

	pid, hasPID := pidOf(job)
	var command string
	if hasPID {
		p := strconv.FormatInt(pid, 10)
		command = "if [ -f " + statusPath + " ]; then code=$(cat " + statusPath + "); echo DONE:$code; " +
			`if [ "$code" != 0 ]; then ` + failureTail + "; fi; " +
			"elif kill -0 " + p + " 2>/dev/null; then echo RUNNING; " +
			"else echo LOST; " + failureTail + "; fi"
	} else {
		command = "if [ -f " + statusPath + " ]; then code=$(cat " + statusPath + "); echo DONE:$code; " +
			`if [ "$code" != 0 ]; then ` + failureTail + "; fi; " +
			"elif [ -s " + pidPath + " ]; then pid=$(cat " + pidPath + " 2>/dev/null | tr -dc '0-9'); " +
			`if [ -n "$pid" ] && kill -0 "$pid" 2>/dev/null; then echo RUNNING:$pid; else echo LOST; ` + failureTail + "; fi; " +
			"else echo LOST; " + failureTail + "; fi"
	}
	result := run(ctx, command, 12)
	if !result.OK() {
		return PollResult{Unknown: true, Error: result.Message, LogPath: logPath}, nil
	}
	output, log := result.Stdout, ""
	if i := strings.Index(output, logTailMarker); i >= 0 {
		output, log = output[:i], output[i+len(logTailMarker):]
	}
	output = pytext.Strip(output)
	log = logTail(pytext.Strip(log), 20)
	if output == "RUNNING" {
		return PollResult{Status: "running", PID: pid, LogPath: logPath}, nil
	}
	if strings.HasPrefix(output, "RUNNING:") {
		if parsedPID, err := pytext.Int(strings.TrimPrefix(output, "RUNNING:")); err == nil && parsedPID > 0 {
			return PollResult{Status: "running", PID: parsedPID, LogPath: logPath}, nil
		}
	}
	if strings.HasPrefix(output, "DONE:") {
		if n, err := pytext.Int(strings.TrimPrefix(output, "DONE:")); err == nil {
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
	res := run(ctx, SystemOnlyCommand, limit)
	payload.Set("duration_ms", max(res.DurationMS, time.Since(started).Milliseconds()))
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
	if !ServerHasGPU(server) {
		return probeSystemOnly(ctx, server, "ssh_gpu", timeout, func(c context.Context, cmd string, limit int) CommandResult {
			return b.deps.runRemote(c, server, cmd, limit)
		}, nil)
	}
	runner := b.deps.AllocRunner
	if runner == nil {
		runner = RunRemoteAllocation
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
	if pid, ok := pidOf(job); ok {
		b.deps.runRemote(ctx, server, killCommand(pid), 10)
	}
	return nil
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

func (b *sshExecBackend) Kind() string                                { return "ssh_exec" }
func (b *sshExecBackend) TelemetryLevel(_ *pyjson.Object) string      { return "process" }

func (b *sshExecBackend) Probe(ctx context.Context, server *pyjson.Object, timeout int, dataPaths ...string) (*pyjson.Object, error) {
	return probeSystemOnly(ctx, server, "ssh_exec", timeout, func(c context.Context, cmd string, limit int) CommandResult {
		if b.deps.SystemRunner != nil {
			return b.deps.SystemRunner(c, server, limit)
		}
		return b.deps.runRemote(c, server, cmd, limit)
	}, dataPaths)
}

func (b *sshExecBackend) ProbeForQueue(ctx context.Context, server *pyjson.Object, timeout int) (*pyjson.Object, error) {
	return probeSystemOnly(ctx, server, "ssh_exec", timeout, func(c context.Context, cmd string, limit int) CommandResult {
		if b.deps.SystemRunner != nil {
			return b.deps.SystemRunner(c, server, limit)
		}
		return b.deps.runRemote(c, server, cmd, limit)
	}, nil)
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
	if pid, ok := pidOf(job); ok {
		b.deps.runRemote(ctx, server, killCommand(pid), 10)
	}
	return nil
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
	return probeSystemOnly(ctx, server, "local_exec", timeout, func(c context.Context, cmd string, limit int) CommandResult {
		return b.deps.runLocal(c, cmd, limit)
	}, nil)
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
	if pid, ok := pidOf(job); ok {
		b.deps.runLocal(ctx, killCommand(pid), 10)
	}
	return nil
}

func (b *localExecBackend) Logs(ctx context.Context, server, job, cfg *pyjson.Object, tail int) (*pyjson.Object, error) {
	return logsShellProcess(ctx, job, tail, func(c context.Context, cmd string, limit int) CommandResult {
		return b.deps.runLocal(c, cmd, limit)
	})
}
