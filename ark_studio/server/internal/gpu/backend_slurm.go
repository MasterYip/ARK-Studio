// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package gpu

// backend_slurm.go implements the Slurm HPC scheduler backend over SSH to a
// Slurm login node (default) or locally on the login node (backend_config.local: true).

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
)

var slurmIDRE = regexp.MustCompile(`^[0-9]+(?:_[0-9]+)?(?:\.[A-Za-z0-9_+]+)?$`)

func validSlurmID(id string) bool {
	id = strings.TrimSpace(id)
	return len(id) > 0 && len(id) <= 64 && slurmIDRE.MatchString(id)
}

func sanitizeSlurmJobName(name string) string {
	var b strings.Builder
	for i := 0; i < len(name) && b.Len() < 64; i++ {
		c := name[i]
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '.' || c == '_' || c == '-' {
			b.WriteByte(c)
		} else {
			b.WriteByte('_')
		}
	}
	if b.Len() == 0 {
		return "ark-job"
	}
	return b.String()
}

func slurmTimeLimit(timeoutMinutes int64) string {
	if timeoutMinutes <= 0 {
		timeoutMinutes = 240
	}
	hours := timeoutMinutes / 60
	mins := timeoutMinutes % 60
	return fmt.Sprintf("%02d:%02d:00", hours, mins)
}

type slurmBackend struct {
	deps BackendDeps
}

func (b *slurmBackend) Kind() string                           { return "slurm" }
func (b *slurmBackend) TelemetryLevel(_ *pyjson.Object) string { return "external" }

func (b *slurmBackend) runCmd(ctx context.Context, server *pyjson.Object, command string, timeout int) CommandResult {
	if pyjson.Truthy(ServerBackendConfig(server).Value("local")) {
		return b.deps.runLocal(ctx, command, timeout)
	}
	return b.deps.runRemote(ctx, server, command, timeout)
}

func (b *slurmBackend) Probe(ctx context.Context, server *pyjson.Object, timeout int, _ ...string) (*pyjson.Object, error) {
	started := time.Now()
	public := PublicServer(server)
	bc := ServerBackendConfig(server)
	payload := pyjson.NewObject(
		"server", public.Value("name"),
		"host", public.Value("host"),
		"port", public.Value("port"),
		"user", public.Value("user"),
		"ok", true,
		"gpus", []any{},
		"warnings", []any{},
		"error", nil,
		"duration_ms", int64(0),
		"backend", "slurm",
		"telemetry_level", "external",
		"telemetry_note", "Managed by Slurm — live per-GPU utilization unavailable",
	)
	if !pyjson.Truthy(bc.Value("probe_sinfo")) {
		payload.Set("duration_ms", time.Since(started).Milliseconds())
		return payload, nil
	}
	limit := timeoutOf(server, timeout)
	res := b.runCmd(ctx, server, `sinfo -h -o "%P|%a|%t|%D|%G"`, limit)
	payload.Set("duration_ms", max(res.DurationMS, time.Since(started).Milliseconds()))
	if !res.OK() {
		payload.Set("ok", false)
		kind, msg := res.ErrorKind, res.Message
		if kind == "" {
			kind = "command_failed"
		}
		if msg == "" {
			msg = "sinfo probe failed"
		}
		payload.Set("error", pyjson.NewObject("kind", kind, "message", msg))
		return payload, nil
	}
	partitions := parseSinfoOutput(res.Stdout)
	payload.Set("slurm_partitions", partitions)
	if len(partitions) > 0 {
		var parts []string
		for _, item := range partitions {
			p := item.(*pyjson.Object)
			parts = append(parts, fmt.Sprintf("%s (%s %s nodes)", pyjson.Str(p.Value("partition")), pyjson.Str(p.Value("nodes")), pyjson.Str(p.Value("state"))))
			if len(parts) >= 4 {
				break
			}
		}
		payload.Set("telemetry_note", "Slurm partitions: "+strings.Join(parts, ", "))
	}
	return payload, nil
}

func parseSinfoOutput(stdout string) []any {
	out := []any{}
	for _, line := range pytext.SplitLines(stdout, false) {
		raw := strings.TrimSpace(line)
		if raw == "" {
			continue
		}
		fields := strings.Split(raw, "|")
		if len(fields) < 5 {
			continue
		}
		partName := strings.TrimSuffix(strings.TrimSpace(fields[0]), "*")
		isDefault := strings.HasSuffix(strings.TrimSpace(fields[0]), "*")
		nodes, _ := strconv.ParseInt(strings.TrimSpace(fields[3]), 10, 64)
		out = append(out, pyjson.NewObject(
			"partition", partName,
			"default", isDefault,
			"avail", strings.TrimSpace(fields[1]),
			"state", strings.TrimSpace(fields[2]),
			"nodes", nodes,
			"gres", strings.TrimSpace(fields[4]),
		))
	}
	return out
}

func (b *slurmBackend) ProbeForQueue(ctx context.Context, server *pyjson.Object, timeout int) (*pyjson.Object, error) {
	return b.Probe(ctx, server, timeout)
}

func buildSlurmBatchScript(cfg, job, server *pyjson.Object) (stateDir, logPath, script string, err error) {
	queue := cfg.Value("queue").(*pyjson.Object)
	maps := pathMaps(queue)
	bc := ServerBackendConfig(server)
	serverName := pyjson.Str(server.Value("name"))
	id := pyjson.Str(job.Value("id"))
	stateDir = ServerStateDir(server, queue) + "/" + id
	logPath = stateDir + "/job.log"
	if strings.ContainsAny(logPath, " \t\r\n") || cfgHasControl(logPath) {
		return "", "", "", qerr("Slurm log_path must not contain whitespace or control characters")
	}

	resSpec, _ := job.Value("resource_spec").(*pyjson.Object)
	if resSpec == nil {
		resSpec = pyjson.NewObject()
	}

	strOpt := func(key string) (string, error) {
		var raw any
		if v, ok := resSpec.Get(key); ok && v != nil && v != "" {
			raw = v
		} else if v, ok := bc.Get(key); ok && v != nil && v != "" {
			raw = v
		}
		if raw == nil {
			return "", nil
		}
		s := strings.TrimSpace(pyjson.Str(raw))
		if s == "" {
			return "", nil
		}
		if !slurmTokenRE.MatchString(s) {
			return "", qerr("invalid Slurm " + key + " value")
		}
		return s, nil
	}

	intOpt := func(key string, low, high int64) (int64, error) {
		v, ok := resSpec.Get(key)
		if !ok || v == nil || v == "" {
			return 0, nil
		}
		return queueInt(v, "resource_spec."+key, low, high, 0)
	}

	partition, err := strOpt("partition")
	if err != nil {
		return "", "", "", err
	}
	account, err := strOpt("account")
	if err != nil {
		return "", "", "", err
	}
	qos, err := strOpt("qos")
	if err != nil {
		return "", "", "", err
	}
	gres, err := strOpt("gres")
	if err != nil {
		return "", "", "", err
	}
	constraint, err := strOpt("constraint")
	if err != nil {
		return "", "", "", err
	}
	exclude, err := strOpt("exclude")
	if err != nil {
		return "", "", "", err
	}
	nodes, err := intOpt("nodes", 1, 1024)
	if err != nil {
		return "", "", "", err
	}
	ntasks, err := intOpt("ntasks", 1, 4096)
	if err != nil {
		return "", "", "", err
	}

	jobName := sanitizeSlurmJobName(pyjson.Str(orEmpty(job.Value("job"))))
	lines := []string{
		"#!/usr/bin/env bash",
		"#SBATCH --job-name=" + jobName,
		"#SBATCH --output=" + logPath,
		"#SBATCH --error=" + logPath,
	}
	workDir := mapPath(pyjson.Str(orEmpty(job.Value("work_dir"))), maps, serverName)
	timeoutMin, _ := job.Value("timeout_minutes").(int64)
	lines = append(lines, "#SBATCH --time="+slurmTimeLimit(timeoutMin))

	if partition != "" {
		lines = append(lines, "#SBATCH --partition="+partition)
	}
	if account != "" {
		lines = append(lines, "#SBATCH --account="+account)
	}
	if qos != "" {
		lines = append(lines, "#SBATCH --qos="+qos)
	}
	if nodes > 0 {
		lines = append(lines, "#SBATCH --nodes="+strconv.FormatInt(nodes, 10))
	}
	if ntasks > 0 {
		lines = append(lines, "#SBATCH --ntasks="+strconv.FormatInt(ntasks, 10))
	}
	gpuCount, _ := job.Value("gpu_count").(int64)
	if gres != "" {
		lines = append(lines, "#SBATCH --gres="+gres)
	} else if gpuCount > 0 {
		lines = append(lines, "#SBATCH --gres=gpu:"+strconv.FormatInt(gpuCount, 10))
	}
	if cpuCores, _ := job.Value("cpu_cores").(int64); cpuCores > 0 {
		lines = append(lines, "#SBATCH --cpus-per-task="+strconv.FormatInt(cpuCores, 10))
	}
	if minRAM, _ := job.Value("min_free_ram_mb").(int64); minRAM > 0 {
		lines = append(lines, "#SBATCH --mem="+strconv.FormatInt(minRAM, 10)+"M")
	}
	if constraint != "" {
		lines = append(lines, "#SBATCH --constraint="+constraint)
	}
	if exclude != "" {
		lines = append(lines, "#SBATCH --exclude="+exclude)
	}
	if extraArgs, ok := bc.Value("sbatch_args").([]any); ok {
		for _, a := range extraArgs {
			if s, isStr := a.(string); isStr && strings.HasPrefix(s, "-") && !strings.ContainsAny(s, "\r\n;`$|&<>") {
				lines = append(lines, "#SBATCH "+s)
			}
		}
	}

	lines = append(lines, "", "set -o pipefail")
	if workDir != "" {
		lines = append(lines, "cd "+ShlexQuote(workDir)+" || exit 86")
	}
	if setup := pyjson.Str(orEmpty(queue.Value("setup"))); setup != "" {
		lines = append(lines, mapText(setup, maps, serverName))
	}
	env := pyjson.NewObject()
	if qe, ok := queue.Value("env").(*pyjson.Object); ok {
		env.Update(qe)
	}
	if je, ok := job.Value("env").(*pyjson.Object); ok {
		env.Update(je)
	}
	mapped := map[string]string{
		"ARK_GPU_JOB_ID": id,
	}
	for _, k := range env.Keys() {
		mapped[k] = mapText(pyjson.Str(env.Value(k)), maps, serverName)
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
	lines = append(lines, mapText(pyjson.Str(job.Value("command")), maps, serverName))
	return stateDir, logPath, strings.Join(lines, "\n") + "\n", nil
}

func (b *slurmBackend) Launch(ctx context.Context, server, job, cfg *pyjson.Object, _ []int) (LaunchResult, error) {
	stateDir, logPath, body, err := buildSlurmBatchScript(cfg, job, server)
	if err != nil {
		return LaunchResult{
			Status:         "errored",
			Error:          pytext.Prefix(err.Error(), 500),
			LogPath:        logPath,
			TelemetryLevel: "external",
		}, nil
	}
	scriptPath := stateDir + "/slurm.sbatch"
	cmd := "mkdir -p " + ShlexQuote(stateDir) + " && " +
		"printf '%s' " + ShlexQuote(body) + " > " + ShlexQuote(scriptPath) + " && " +
		"chmod +x " + ShlexQuote(scriptPath) + " && " +
		"sbatch --parsable " + ShlexQuote(scriptPath)
	res := b.runCmd(ctx, server, cmd, 30)
	if !res.OK() {
		msg := res.Message
		if msg == "" {
			msg = "sbatch submission failed"
		}
		return LaunchResult{
			Status:         "errored",
			Error:          pytext.Prefix(msg, 500),
			LogPath:        logPath,
			LogTail:        logTail(res.Stdout+"\n"+res.Stderr, 20),
			TelemetryLevel: "external",
		}, nil
	}
	rawID := strings.TrimSpace(res.Stdout)
	if nl := strings.IndexByte(rawID, '\n'); nl >= 0 {
		rawID = strings.TrimSpace(rawID[:nl])
	}
	if semi := strings.IndexByte(rawID, ';'); semi >= 0 {
		rawID = strings.TrimSpace(rawID[:semi])
	}
	if !validSlurmID(rawID) {
		return LaunchResult{
			Status:         "errored",
			Error:          pytext.Prefix("sbatch returned unexpected job id: "+rawID, 500),
			LogPath:        logPath,
			LogTail:        logTail(res.Stdout+"\n"+res.Stderr, 20),
			TelemetryLevel: "external",
		}, nil
	}
	return LaunchResult{
		Status:         "queued",
		ExternalID:     rawID,
		ExternalState:  "PENDING",
		LogPath:        logPath,
		TelemetryLevel: "external",
	}, nil
}

// mapSlurmState maps a raw Slurm job state to an ARK compute queue status.
func mapSlurmState(state string) string {
	s := strings.ToUpper(strings.TrimSpace(state))
	// sacct sometimes returns "CANCELLED by 1000"
	if idx := strings.IndexByte(s, ' '); idx >= 0 {
		s = s[:idx]
	}
	s = strings.TrimSuffix(s, "+")
	switch {
	case s == "PENDING" || s == "PD" || s == "REQUEUED" || s == "RESV_DEL_HOLD":
		return "queued"
	case s == "CONFIGURING" || s == "CF" || s == "STAGE_OUT":
		return "starting"
	case s == "RUNNING" || s == "R" || s == "COMPLETING" || s == "CG" || s == "SUSPENDED" || s == "S":
		return "running"
	case s == "COMPLETED" || s == "CD":
		return "completed"
	case strings.HasPrefix(s, "CANCELLED") || s == "CA":
		return "canceled"
	case s == "FAILED" || s == "F" || s == "TIMEOUT" || s == "TO" || s == "OUT_OF_MEMORY" || s == "OOM" ||
		s == "NODE_FAIL" || s == "NF" || s == "BOOT_FAIL" || s == "BF" || s == "DEADLINE" || s == "DL" ||
		s == "PREEMPTED" || s == "PR":
		return "errored"
	default:
		return ""
	}
}

func parseSlurmExitCode(raw string) *int64 {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	if colon := strings.IndexByte(raw, ':'); colon >= 0 {
		raw = raw[:colon]
	}
	if n, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64); err == nil {
		return &n
	}
	return nil
}

func (b *slurmBackend) Poll(ctx context.Context, server, job, _ *pyjson.Object) (PollResult, error) {
	extID := strings.TrimSpace(pyjson.Str(orEmpty(job.Value("external_id"))))
	logPath := pyjson.Str(orEmpty(job.Value("log_path")))
	if !validSlurmID(extID) {
		return PollResult{Unknown: true, Error: "invalid slurm external_id"}, nil
	}
	// 1. Check active queue via squeue.
	sqCmd := `squeue -j ` + ShlexQuote(extID) + ` -h -o "%i|%T|%N|%r" 2>/dev/null || true`
	sqRes := b.runCmd(ctx, server, sqCmd, 15)
	if !sqRes.OK() {
		return PollResult{Unknown: true, Error: sqRes.Message, LogPath: logPath}, nil
	}
	for _, line := range pytext.SplitLines(sqRes.Stdout, false) {
		raw := strings.TrimSpace(line)
		if raw == "" {
			continue
		}
		parts := strings.Split(raw, "|")
		if len(parts) < 2 {
			continue
		}
		rowID := strings.TrimSpace(parts[0])
		if rowID != extID && !strings.HasPrefix(rowID, extID+"_") {
			continue
		}
		state := strings.TrimSpace(parts[1])
		reason := ""
		if len(parts) >= 4 {
			reason = strings.TrimSpace(parts[3])
		}
		extState := state
		if reason != "" && !strings.EqualFold(reason, "None") {
			if !strings.HasPrefix(reason, "(") {
				extState = state + " (" + reason + ")"
			} else {
				extState = state + " " + reason
			}
		}
		mapped := mapSlurmState(state)
		if mapped == "" {
			mapped = "running"
		}
		return PollResult{
			Status:        mapped,
			ExternalState: pytext.Prefix(extState, 120),
			LogPath:       logPath,
		}, nil
	}

	// 2. Not in squeue -> fall back to sacct for terminal state.
	sacctCmd := `sacct -j ` + ShlexQuote(extID) + ` -n -P -o JobIDRaw,State,ExitCode 2>/dev/null`
	acRes := b.runCmd(ctx, server, sacctCmd, 15)
	if !acRes.OK() {
		return PollResult{Unknown: true, Error: acRes.Message, LogPath: logPath}, nil
	}
	var chosenState, chosenExit string
	for _, line := range pytext.SplitLines(acRes.Stdout, false) {
		raw := strings.TrimSpace(line)
		if raw == "" {
			continue
		}
		parts := strings.Split(raw, "|")
		if len(parts) < 2 {
			continue
		}
		rowID := strings.TrimSpace(parts[0])
		st := strings.TrimSpace(parts[1])
		ec := ""
		if len(parts) >= 3 {
			ec = strings.TrimSpace(parts[2])
		}
		if rowID == extID {
			chosenState, chosenExit = st, ec
			break
		}
		if chosenState == "" && strings.HasPrefix(rowID, extID) {
			chosenState, chosenExit = st, ec
		}
	}
	if chosenState == "" {
		return PollResult{Unknown: true, Error: "slurm job not yet visible in sacct", LogPath: logPath}, nil
	}
	mapped := mapSlurmState(chosenState)
	if mapped == "" {
		return PollResult{Unknown: true, ExternalState: chosenState, LogPath: logPath}, nil
	}
	exitCode := parseSlurmExitCode(chosenExit)
	var tail, errText string
	if mapped == "errored" {
		if logPath != "" {
			if logRes := b.runCmd(ctx, server, "tail -n 20 "+ShlexQuote(logPath)+" 2>/dev/null | tail -c 8192", 10); logRes.OK() {
				tail = logTail(pytext.Strip(logRes.Stdout), 20)
			}
		}
		errText = "Slurm job " + extID + " ended with state " + chosenState
		if exitCode != nil && *exitCode != 0 {
			errText += " (exit " + strconv.FormatInt(*exitCode, 10) + ")"
		}
		if tail != "" {
			lines := pytext.SplitLines(tail, false)
			errText += ": " + lines[len(lines)-1]
		}
	} else if mapped == "canceled" {
		errText = "Slurm job " + extID + " " + chosenState
	}
	return PollResult{
		Status:        mapped,
		ExternalState: pytext.Prefix(chosenState, 120),
		ExitCode:      exitCode,
		Error:         pytext.Prefix(errText, 500),
		LogTail:       tail,
		LogPath:       logPath,
	}, nil
}

func (b *slurmBackend) Cancel(ctx context.Context, server, job, _ *pyjson.Object) error {
	extID := strings.TrimSpace(pyjson.Str(orEmpty(job.Value("external_id"))))
	if !validSlurmID(extID) {
		return nil
	}
	res := b.runCmd(ctx, server, "scancel "+ShlexQuote(extID), 15)
	if !res.OK() {
		msg := res.Message
		if msg == "" {
			msg = "scancel failed"
		}
		return errors.New(msg)
	}
	return nil
}

func (b *slurmBackend) Logs(ctx context.Context, server, job, _ *pyjson.Object, tail int) (*pyjson.Object, error) {
	return logsShellProcess(ctx, job, tail, func(c context.Context, cmd string, limit int) CommandResult {
		return b.runCmd(c, server, cmd, limit)
	})
}
