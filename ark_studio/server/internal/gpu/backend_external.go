// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package gpu

// backend_external.go implements the admin-configured external_script backend
// for third-party schedulers (PBS, LSF, Kubernetes, Ray, custom wrappers).
//
// Security invariant: the adapter executable path MUST ONLY come from
// gpu_servers.yaml (server.backend_config.script), NEVER from job or API input.

import (
	"context"
	"errors"
	"math"
	"sort"
	"strings"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
)

type externalScriptBackend struct {
	deps BackendDeps
}

func (b *externalScriptBackend) Kind() string { return "external_script" }

func (b *externalScriptBackend) TelemetryLevel(server *pyjson.Object) string {
	bc := ServerBackendConfig(server)
	if tl, ok := bc.Value("telemetry_level").(string); ok && (tl == "external" || tl == "none") {
		return tl
	}
	if v, ok := bc.Get("probe"); ok && v != nil && !pyjson.Truthy(v) {
		return "none"
	}
	return "external"
}

func (b *externalScriptBackend) scriptPath(server *pyjson.Object) string {
	s, _ := ServerBackendConfig(server).Value("script").(string)
	s = strings.TrimSpace(s)
	if !cfgAbsNoDotDot(s) || cfgHasControl(s) {
		return ""
	}
	return s
}

func (b *externalScriptBackend) scriptTimeout(server *pyjson.Object, fallback int) int {
	if n, ok := ServerBackendConfig(server).Value("timeout_seconds").(int64); ok && n > 0 {
		return int(n)
	}
	if fallback > 0 {
		return fallback
	}
	return 30
}

func externalSubmitTimeout(server *pyjson.Object, fallback int) int {
	bc := ServerBackendConfig(server)
	if n, ok := bc.Value("submit_timeout_seconds").(int64); ok && n > 0 {
		return int(n)
	}
	if n, ok := bc.Value("timeout_seconds").(int64); ok && n > 0 {
		return int(n)
	}
	if fallback > 0 {
		return fallback
	}
	return 30
}

func parseGPUIndices(raw any) []int {
	seen := map[int]bool{}
	var out []int
	add := func(idx int) {
		if idx < 0 || seen[idx] {
			return
		}
		seen[idx] = true
		out = append(out, idx)
	}
	switch v := raw.(type) {
	case []int:
		for _, idx := range v {
			add(idx)
		}
	case []int64:
		for _, idx := range v {
			add(int(idx))
		}
	case []any:
		for _, item := range v {
			switch x := item.(type) {
			case int:
				add(x)
			case int64:
				add(int(x))
			case float64:
				if !math.IsNaN(x) && !math.IsInf(x, 0) && math.Trunc(x) == x {
					add(int(x))
				}
			}
		}
	}
	if len(out) == 0 {
		return nil
	}
	sort.Ints(out)
	return out
}

func scrubScriptPath(s, script string) string {
	if s == "" || script == "" {
		return s
	}
	return strings.ReplaceAll(s, script, "external_script adapter")
}

func (b *externalScriptBackend) adapterEnv(server *pyjson.Object) []string {
	if b.deps.AdapterEnv == nil {
		return nil
	}
	bc := ServerBackendConfig(server)
	if v, ok := bc.Get("inject_ark_env"); ok && v != nil && !pyjson.Truthy(v) {
		return nil
	}
	return b.deps.AdapterEnv()
}

func (b *externalScriptBackend) invoke(ctx context.Context, server *pyjson.Object, action string, req *pyjson.Object, timeout int) (*pyjson.Object, CommandResult) {
	script := b.scriptPath(server)
	if script == "" {
		return nil, CommandResult{ReturnCode: -1, ErrorKind: "config_invalid", Message: "external_script adapter path is not configured"}
	}
	effectiveTimeout := b.scriptTimeout(server, timeout)
	if action == "submit" {
		effectiveTimeout = externalSubmitTimeout(server, timeout)
	}
	stdin := pyjson.Dumps(req)
	res := b.deps.runExecWithEnv(ctx, script, []string{action}, stdin, b.adapterEnv(server), effectiveTimeout)
	res.Message = scrubScriptPath(res.Message, script)
	res.Stderr = scrubScriptPath(res.Stderr, script)
	if !res.OK() {
		res.Stdout = scrubScriptPath(res.Stdout, script)
		return nil, res
	}
	raw := strings.TrimSpace(res.Stdout)
	if raw == "" {
		return pyjson.NewObject(), res
	}
	obj, ok := pyjson.LoadsObject(raw)
	if !ok || obj == nil {
		return nil, CommandResult{ReturnCode: -1, ErrorKind: "command_failed",
			Message: "external_script adapter returned invalid JSON", Stdout: scrubScriptPath(res.Stdout, script), Stderr: res.Stderr, DurationMS: res.DurationMS}
	}
	return obj, res
}

func validExternalID(id string) bool {
	id = strings.TrimSpace(id)
	if len(id) < 1 || len(id) > 128 || cfgHasControl(id) {
		return false
	}
	return !strings.ContainsAny(id, "\r\n\t")
}

func (b *externalScriptBackend) Probe(ctx context.Context, server *pyjson.Object, timeout int, _ ...string) (*pyjson.Object, error) {
	started := time.Now()
	public := PublicServer(server)
	tl := b.TelemetryLevel(server)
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
		"backend", "external_script",
		"telemetry_level", tl,
	)
	bc := ServerBackendConfig(server)
	if v, ok := bc.Get("probe"); ok && v != nil && !pyjson.Truthy(v) {
		payload.Set("telemetry_note", "Managed by external scheduler — live GPU/CPU telemetry unavailable")
		payload.Set("duration_ms", time.Since(started).Milliseconds())
		return payload, nil
	}
	req := pyjson.NewObject("action", "probe", "server", public.Value("name"))
	obj, res := b.invoke(ctx, server, "probe", req, timeout)
	payload.Set("duration_ms", max(res.DurationMS, time.Since(started).Milliseconds()))
	if obj == nil {
		payload.Set("ok", false)
		kind := res.ErrorKind
		if kind == "" {
			kind = "command_failed"
		}
		msg := res.Message
		if msg == "" {
			msg = "external scheduler probe failed"
		}
		payload.Set("error", pyjson.NewObject("kind", kind, "message", msg))
		return payload, nil
	}
	if okVal, hasOK := obj.Get("ok"); hasOK {
		payload.Set("ok", pyjson.Truthy(okVal))
	}
	if gpus, ok := obj.Value("gpus").([]any); ok {
		payload.Set("gpus", gpus)
	}
	if sys, ok := obj.Value("system").(*pyjson.Object); ok && sys != nil {
		payload.Set("system", sys)
	}
	if respTL, ok := obj.Value("telemetry_level").(string); ok && (respTL == "rich" || respTL == "process" || respTL == "external" || respTL == "none") {
		payload.Set("telemetry_level", respTL)
	}
	if note, ok := obj.Value("note").(string); ok && strings.TrimSpace(note) != "" {
		payload.Set("telemetry_note", pytext.Prefix(strings.TrimSpace(note), 300))
	} else if note, ok := obj.Value("telemetry_note").(string); ok && strings.TrimSpace(note) != "" {
		payload.Set("telemetry_note", pytext.Prefix(strings.TrimSpace(note), 300))
	}
	if !pyjson.Truthy(payload.Value("ok")) {
		msg := scrubScriptPath(pyjson.Str(orEmpty(obj.Value("error"))), b.scriptPath(server))
		if msg == "" {
			msg = "external scheduler probe returned ok=false"
		}
		payload.Set("error", pyjson.NewObject("kind", "command_failed", "message", pytext.Prefix(msg, 300)))
	}
	return payload, nil
}

func (b *externalScriptBackend) ProbeForQueue(ctx context.Context, server *pyjson.Object, timeout int) (*pyjson.Object, error) {
	return b.Probe(ctx, server, timeout)
}

func (b *externalScriptBackend) Launch(ctx context.Context, server, job, cfg *pyjson.Object, gpuIndices []int) (LaunchResult, error) {
	queue := cfg.Value("queue").(*pyjson.Object)
	stateDir := ServerStateDir(server, queue) + "/" + pyjson.Str(job.Value("id"))
	idxAny := make([]any, len(gpuIndices))
	for i, idx := range gpuIndices {
		idxAny[i] = int64(idx)
	}
	resSpec, _ := job.Value("resource_spec").(*pyjson.Object)
	if resSpec == nil {
		resSpec = pyjson.NewObject()
	}
	req := pyjson.NewObject(
		"action", "submit",
		"server", server.Value("name"),
		"job", job,
		"resource_spec", resSpec,
		"gpu_indices", idxAny,
		"state_dir", stateDir,
	)
	tl := b.TelemetryLevel(server)
	obj, res := b.invoke(ctx, server, "submit", req, 30)
	if obj == nil {
		msg := res.Message
		if msg == "" {
			msg = "external_script submit failed"
		}
		return LaunchResult{
			Status:         "errored",
			Error:          pytext.Prefix(msg, 500),
			LogTail:        logTail(res.Stdout+"\n"+res.Stderr, 20),
			TelemetryLevel: tl,
			TimedOut:       res.ErrorKind == "timeout",
		}, nil
	}
	extID := strings.TrimSpace(pyjson.Str(orEmpty(obj.Value("external_id"))))
	if !validExternalID(extID) {
		msg := scrubScriptPath(strings.TrimSpace(pyjson.Str(orEmpty(obj.Value("error")))), b.scriptPath(server))
		if msg == "" {
			msg = "external_script submit did not return a valid external_id"
		}
		return LaunchResult{
			Status:         "errored",
			Error:          pytext.Prefix(msg, 500),
			TelemetryLevel: tl,
		}, nil
	}
	extState := strings.TrimSpace(pyjson.Str(orEmpty(obj.Value("external_state"))))
	if extState == "" {
		extState = strings.TrimSpace(pyjson.Str(orEmpty(obj.Value("state"))))
	}
	status := strings.ToLower(strings.TrimSpace(pyjson.Str(orEmpty(obj.Value("status")))))
	if status == "" || !jobStatuses[status] {
		status = "running"
		if strings.EqualFold(extState, "PENDING") || strings.EqualFold(extState, "QUEUED") {
			status = "queued"
		}
	}
	if respTL, ok := obj.Value("telemetry_level").(string); ok && (respTL == "rich" || respTL == "process" || respTL == "external" || respTL == "none") {
		tl = respTL
	}
	logPath := strings.TrimSpace(pyjson.Str(orEmpty(obj.Value("log_path"))))
	gpuIDs := parseGPUIndices(obj.Value("gpu_indices"))
	return LaunchResult{
		Status:         status,
		ExternalID:     extID,
		ExternalState:  pytext.Prefix(extState, 120),
		GPUIndices:     gpuIDs,
		LogPath:        logPath,
		TelemetryLevel: tl,
	}, nil
}

func (b *externalScriptBackend) Poll(ctx context.Context, server, job, _ *pyjson.Object) (PollResult, error) {
	extID := strings.TrimSpace(pyjson.Str(orEmpty(job.Value("external_id"))))
	jobID := strings.TrimSpace(pyjson.Str(orEmpty(job.Value("id"))))
	adoptMode := !validExternalID(extID)
	if adoptMode && jobID == "" {
		return PollResult{Unknown: true, Error: "missing external_id"}, nil
	}
	req := pyjson.NewObject(
		"action", "poll",
		"server", server.Value("name"),
		"job_id", jobID,
		"external_id", extID,
		"log_path", orEmpty(job.Value("log_path")),
	)
	if pyjson.Str(orEmpty(job.Value("execution_mode"))) == ExecutionModeExternalWatch {
		req.Set("watch_only", true)
		if prov := strings.TrimSpace(pyjson.Str(orEmpty(job.Value("provider")))); prov != "" {
			req.Set("provider", prov)
		}
		if ref, ok := job.Value("external_ref").(*pyjson.Object); ok && ref != nil {
			req.Set("external_ref", ref)
		}
	}
	if adoptMode {
		req.Set("adopt", true)
	}
	obj, res := b.invoke(ctx, server, "poll", req, 20)
	if obj == nil {
		errMsg := res.Message
		// A failing adapter explains itself in its JSON reply; the exit status alone does not.
		if reply, ok := pyjson.LoadsObject(strings.TrimSpace(res.Stdout)); ok && reply != nil {
			if detail := strings.TrimSpace(pyjson.Str(orEmpty(reply.Value("error")))); detail != "" {
				errMsg += ": " + detail
			}
		}
		return PollResult{Unknown: true, Error: pytext.Prefix(errMsg, 500)}, nil
	}
	respExtID := strings.TrimSpace(pyjson.Str(orEmpty(obj.Value("external_id"))))
	if !validExternalID(respExtID) {
		respExtID = ""
	}
	if adoptMode && respExtID == "" {
		errMsg := scrubScriptPath(strings.TrimSpace(pyjson.Str(orEmpty(obj.Value("error")))), b.scriptPath(server))
		if errMsg == "" {
			errMsg = "external_script adopt poll did not return a valid external_id"
		}
		return PollResult{Unknown: true, Error: pytext.Prefix(errMsg, 500)}, nil
	}
	status := strings.ToLower(strings.TrimSpace(pyjson.Str(orEmpty(obj.Value("status")))))
	if !jobStatuses[status] {
		return PollResult{Unknown: true, Error: "external_script poll returned unknown status"}, nil
	}
	var exitCode *int64
	if rawCode := obj.Value("exit_code"); rawCode != nil {
		switch x := rawCode.(type) {
		case int64:
			v := x
			exitCode = &v
		case float64:
			v := int64(x)
			exitCode = &v
		}
	}
	extState := pytext.Prefix(strings.TrimSpace(pyjson.Str(orEmpty(obj.Value("external_state")))), 120)
	if extState == "" {
		extState = pytext.Prefix(strings.TrimSpace(pyjson.Str(orEmpty(obj.Value("external_status")))), 120)
	}
	statusDetail := pytext.Prefix(scrubScriptPath(strings.TrimSpace(pyjson.Str(orEmpty(obj.Value("status_detail")))), b.scriptPath(server)), 500)
	errText := pytext.Prefix(scrubScriptPath(strings.TrimSpace(pyjson.Str(orEmpty(obj.Value("error")))), b.scriptPath(server)), 500)
	tailText := logTail(scrubScriptPath(pyjson.Str(orEmpty(obj.Value("log_tail"))), b.scriptPath(server)), 20)
	logPath := strings.TrimSpace(pyjson.Str(orEmpty(obj.Value("log_path"))))
	resolvedExtID := respExtID
	if resolvedExtID == "" {
		resolvedExtID = extID
	}
	gpuIDs := parseGPUIndices(obj.Value("gpu_indices"))
	if status == "errored" && errText == "" {
		if exitCode != nil {
			errText = "external job exited with code " + pyjson.Str(*exitCode)
		} else {
			errText = "external job failed"
		}
	}
	return PollResult{
		Status:        status,
		ExternalID:    resolvedExtID,
		ExternalState: extState,
		StatusDetail:  statusDetail,
		GPUIndices:    gpuIDs,
		ExitCode:      exitCode,
		Error:         errText,
		LogTail:       tailText,
		LogPath:       logPath,
	}, nil
}

func (b *externalScriptBackend) Cancel(ctx context.Context, server, job, _ *pyjson.Object) error {
	extID := strings.TrimSpace(pyjson.Str(orEmpty(job.Value("external_id"))))
	if !validExternalID(extID) {
		return nil
	}
	req := pyjson.NewObject(
		"action", "cancel",
		"server", server.Value("name"),
		"job_id", job.Value("id"),
		"external_id", extID,
	)
	obj, res := b.invoke(ctx, server, "cancel", req, 15)
	if obj == nil {
		msg := res.Message
		if msg == "" {
			msg = "external_script cancel failed"
		}
		return errors.New(msg)
	}
	return nil
}

func (b *externalScriptBackend) Logs(ctx context.Context, server, job, _ *pyjson.Object, tail int) (*pyjson.Object, error) {
	extID := strings.TrimSpace(pyjson.Str(orEmpty(job.Value("external_id"))))
	if !validExternalID(extID) {
		return nil, nil
	}
	req := pyjson.NewObject(
		"action", "logs",
		"server", server.Value("name"),
		"job_id", job.Value("id"),
		"external_id", extID,
		"log_path", orEmpty(job.Value("log_path")),
		"tail", int64(tail),
	)
	obj, _ := b.invoke(ctx, server, "logs", req, 20)
	if obj == nil {
		return nil, nil
	}
	logText := pyjson.Str(orEmpty(obj.Value("log")))
	if logText == "" {
		return nil, nil
	}
	logPath := strings.TrimSpace(pyjson.Str(orEmpty(obj.Value("log_path"))))
	if logPath == "" {
		logPath = pyjson.Str(orEmpty(job.Value("log_path")))
	}
	out := pyjson.NewObject("log", lastRunes(logText, 65536), "path", logPath, "cached", false)
	if v, ok := obj.Get("truncated"); ok {
		out.Set("truncated", pyjson.Truthy(v))
	}
	return out, nil
}
