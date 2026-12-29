// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Unified SSH-equivalent external tunnel device routes (T-0929 / D-0775 / D-0776):
//
//   GET    /api/agent/v1/devices                         list all authorized external devices (with preferred flag)
//   POST   /api/agent/v1/devices/{id}/exec               run a short synchronous SSH-equivalent command
//   POST   /api/agent/v1/devices/{id}/jobs               launch a detached setsid background job
//   GET    /api/agent/v1/devices/{id}/jobs/{job_id}      poll detached job state
//   GET    /api/agent/v1/devices/{id}/jobs/{job_id}/logs fetch detached job logs
//   POST   /api/agent/v1/devices/{id}/jobs/{job_id}/cancel cancel detached job
//   GET    /api/agent/v1/devices/{id}/fs?op=stat|list|read sandboxed on-demand file inspection/read
//   POST   /api/agent/v1/devices/{id}/fs                 sandboxed on-demand file write
//
// Browser-authenticated mirrors are exposed under /api/devices... plus:
//   DELETE /api/devices/{id}                             forget an offline device record
//   POST   /api/agent-sessions/{id}/devices              hot-update soft preferred_devices without restarting session

import (
	"context"
	"log"
	"strconv"
	"strings"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/project"
	"arkstudio/go/internal/remoteworker"
	"arkstudio/go/internal/sessions"
)

const (
	devicesPath      = "/api/devices"
	agentDevicesPath = "/api/agent/v1/devices"
)

var (
	reDeviceExec      = pyRe(`^/api/(?:agent/v1/)?devices/([A-Za-z0-9._-]+)/exec$`, false)
	reDeviceJobs      = pyRe(`^/api/(?:agent/v1/)?devices/([A-Za-z0-9._-]+)/jobs$`, false)
	reDeviceJob       = pyRe(`^/api/(?:agent/v1/)?devices/([A-Za-z0-9._-]+)/jobs/([A-Za-z0-9._-]+)$`, false)
	reDeviceJobLogs   = pyRe(`^/api/(?:agent/v1/)?devices/([A-Za-z0-9._-]+)/jobs/([A-Za-z0-9._-]+)/logs$`, false)
	reDeviceJobCancel = pyRe(`^/api/(?:agent/v1/)?devices/([A-Za-z0-9._-]+)/jobs/([A-Za-z0-9._-]+)/cancel$`, false)
	reDeviceFS        = pyRe(`^/api/(?:agent/v1/)?devices/([A-Za-z0-9._-]+)/fs$`, false)
	reDeviceDelete    = pyRe(`^/api/devices/([A-Za-z0-9._-]+)$`, false)
	reSessDevices     = pyRe(`^/api/agent-sessions/([^/]+)/devices$`, false)

	devicesRoutesGoOnly = []PortedRoute{
		{"goonly:exact:" + agentDevicesPath, "GET,HEAD"},
		{"goonly:exact:" + devicesPath, "GET,HEAD"},
		{`goonly:regex:^/api/(?:agent/v1/)?devices/([A-Za-z0-9._-]+)/exec$`, "POST"},
		{`goonly:regex:^/api/(?:agent/v1/)?devices/([A-Za-z0-9._-]+)/jobs$`, "POST"},
		{`goonly:regex:^/api/(?:agent/v1/)?devices/([A-Za-z0-9._-]+)/jobs/([A-Za-z0-9._-]+)$`, "GET,HEAD"},
		{`goonly:regex:^/api/(?:agent/v1/)?devices/([A-Za-z0-9._-]+)/jobs/([A-Za-z0-9._-]+)/logs$`, "GET,HEAD"},
		{`goonly:regex:^/api/(?:agent/v1/)?devices/([A-Za-z0-9._-]+)/jobs/([A-Za-z0-9._-]+)/cancel$`, "POST"},
		{`goonly:regex:^/api/(?:agent/v1/)?devices/([A-Za-z0-9._-]+)/fs$`, "GET,HEAD,POST"},
		{`goonly:regex:^/api/devices/([A-Za-z0-9._-]+)$`, "DELETE"},
		{`goonly:regex:^/api/agent-sessions/([^/]+)/devices$`, "POST"},
	}
)

func init() { GoOnlyRoutes = append(GoOnlyRoutes, devicesRoutesGoOnly...) }

func isDevicesGetPath(p string) bool {
	return p == devicesPath || strings.HasPrefix(p, devicesPath+"/")
}

func isDevicesPostPath(p string) bool {
	return strings.HasPrefix(p, devicesPath+"/")
}

// requireDeviceWriteAccess enforces D-0776 and T-0985 security policy:
// read-only agent sessions, task read tokens, read-only mobile pairings, and
// org viewers may NEVER execute commands or write files on devices.
func (c *reqCtx) requireDeviceWriteAccess() error {
	return c.requireDeviceCallerAllowed(true)
}

func (c *reqCtx) deviceAccessScope(projectID string) remoteworker.DeviceAccessScope {
	return c.deviceAccessScopeFor(projectID, false)
}

func (c *reqCtx) callerPreferredSet() map[string]bool {
	sid := strings.TrimSpace(c.header("X-ARK-Session"))
	if sid == "" || c.app.Sessions == nil {
		return nil
	}
	ids := c.app.Sessions.PreferredDevicesOf(sid)
	if len(ids) == 0 {
		return nil
	}
	out := make(map[string]bool, len(ids))
	for _, id := range ids {
		out[id] = true
	}
	return out
}

func (c *reqCtx) formatDevicesList(sc remoteworker.DeviceAccessScope) []any {
	if c.app.Workers == nil {
		return []any{}
	}
	items := c.app.Workers.ListVisibleWorkers(sc)
	pref := c.callerPreferredSet()
	rawMode := c.r != nil && strings.TrimSpace(c.r.URL.Query().Get("raw")) == "1"
	if rawMode {
		out := make([]any, 0, len(items))
		for _, item := range items {
			raw := toPyValue(item)
			if obj, ok := raw.(*pyjson.Object); ok {
				obj.Set("preferred", pref != nil && pref[item.ID])
				out = append(out, obj)
			}
		}
		return out
	}
	grouped := remoteworker.GroupWorkers(items)
	out := make([]any, 0, len(grouped))
	for _, gw := range grouped {
		info := gw.ToWorkerInfo()
		raw := toPyValue(info)
		if obj, ok := raw.(*pyjson.Object); ok {
			isPref := false
			if pref != nil {
				for _, mid := range gw.MemberIDs {
					if pref[mid] {
						isPref = true
						break
					}
				}
			}
			paths := make([]any, 0, len(gw.Members))
			for _, m := range gw.Members {
				paths = append(paths, pyjson.NewObject(
					"id", m.ID,
					"root_name", m.RootName,
					"online", m.Online,
					"synced_files", int64(m.SyncedFiles),
					"allow_exec", m.AllowExec,
					"read_only", m.ReadOnly,
				))
			}
			rootsAny := make([]any, 0, len(gw.Roots))
			for _, r := range gw.Roots {
				rootsAny = append(rootsAny, r)
			}
			mIDs := make([]any, 0, len(gw.MemberIDs))
			for _, id := range gw.MemberIDs {
				mIDs = append(mIDs, id)
			}
			offIDs := make([]any, 0, len(gw.OfflineIDs))
			for _, id := range gw.OfflineIDs {
				offIDs = append(offIDs, id)
			}
			obj.Set("preferred", isPref).
				Set("roots", rootsAny).
				Set("root_count", int64(len(gw.Roots))).
				Set("member_ids", mIDs).
				Set("offline_ids", offIDs).
				Set("paths", paths)
			out = append(out, obj)
		}
	}
	return out
}

// annotateContextWithDevices adds visible external tunnel devices into
// /api/agent/v1/context and /api/agent/v1/setup so every agent discovers them
// by default without explicit device attachment (T-0929).
func (c *reqCtx) annotateContextWithDevices(p *project.Project, out *pyjson.Object) {
	if c.app.Workers == nil || out == nil {
		return
	}
	pid := ""
	if p != nil {
		pid = p.ID()
	}
	if devs := c.formatDevicesList(c.deviceAccessScope(pid)); len(devs) > 0 {
		out.Set("devices", devs)
	}
}

// sessionExternalDevices bridges App.Workers into sessions.Manager so every
// launched session's preamble and ARK-TASK.md automatically include visible
// external tunnel devices (T-0929).
func (a *App) sessionExternalDevices(projectID, actor string) []sessions.ExternalDeviceSummary {
	if a == nil || a.Workers == nil {
		return nil
	}
	sc := a.sessionDeviceAccessScope(context.Background(), actor, projectID)
	grouped := remoteworker.GroupWorkers(a.Workers.ListVisibleWorkers(sc))
	out := make([]sessions.ExternalDeviceSummary, 0, len(grouped))
	for _, gw := range grouped {
		w := gw.ToWorkerInfo()
		hasGPU := false
		gpuCount := 0
		var labels, roots []string
		if w.Capabilities != nil {
			hasGPU = w.Capabilities.HasGPU
			labels = append([]string(nil), w.Capabilities.Labels...)
			roots = append([]string(nil), w.Capabilities.WorkRoots...)
		}
		if w.Telemetry != nil && (w.Telemetry.HasGPU || len(w.Telemetry.GPUs) > 0) {
			hasGPU = true
			gpuCount = len(w.Telemetry.GPUs)
		}
		out = append(out, sessions.ExternalDeviceSummary{
			ID:                  w.ID,
			Name:                w.Name,
			OS:                  w.OS,
			Arch:                w.Arch,
			Mode:                w.Mode,
			Scope:               w.Scope,
			Online:              w.Online,
			AllowExec:           w.AllowExec,
			AllowUnrestrictedFS: w.AllowUnrestrictedFS,
			ReadOnly:            w.ReadOnly,
			HasGPU:              hasGPU,
			GPUCount:            gpuCount,
			Labels:              labels,
			WorkRoots:           roots,
			HomeDir:             w.HomeDir,
		})
	}
	return out
}

func (c *reqCtx) agentDevicesGet(path string) (bool, error) {
	if path != agentDevicesPath && !strings.HasPrefix(path, agentDevicesPath+"/") {
		return false, nil
	}
	return true, c.devicesGet(path)
}

func (c *reqCtx) agentDevicesPost(path string, body *pyjson.Object) (bool, error) {
	if !strings.HasPrefix(path, agentDevicesPath+"/") {
		return false, nil
	}
	return true, c.devicesPost(path, body)
}

func (c *reqCtx) devicesGet(path string) error {
	if c.app.Workers == nil {
		return apiErr(503, "External device hub is unavailable.", "DEVICES_UNAVAILABLE")
	}
	if c.app.Auth() != nil && c.user == "" && c.token == nil {
		return apiErr(401, "Sign in is required.", "AUTH_REQUIRED")
	}
	if err := c.requireDeviceCallerAllowed(false); err != nil {
		return err
	}
	sc := c.deviceAccessScopeFor("", false)
	if path == devicesPath || path == agentDevicesPath {
		c.ok(pyjson.NewObject("devices", c.formatDevicesList(sc)))
		return nil
	}
	if m := reDeviceJobLogs.FindStringSubmatch(path); m != nil {
		if err := c.requireDeviceTargetAllowed(sc, m[1], false); err != nil {
			return err
		}
		tail := 200
		if raw := strings.TrimSpace(c.r.URL.Query().Get("tail")); raw != "" {
			if n, err := strconv.Atoi(raw); err == nil && n > 0 {
				tail = n
			}
		}
		ctx, cancel := context.WithTimeout(c.ctx, 20*time.Second)
		defer cancel()
		var lastErr error
		for _, targetID := range c.groupedDeviceCandidateIDs(sc, m[1], false) {
			resp, err := c.app.Workers.DeviceJobLogs(ctx, sc, targetID, m[2], tail)
			if err == nil {
				c.ok(pyjson.NewObject("logs", toPyValue(resp)))
				return nil
			}
			lastErr = err
		}
		return deviceRPCError(lastErr)
	}
	if m := reDeviceJob.FindStringSubmatch(path); m != nil {
		if err := c.requireDeviceTargetAllowed(sc, m[1], false); err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(c.ctx, 20*time.Second)
		defer cancel()
		var lastErr error
		for _, targetID := range c.groupedDeviceCandidateIDs(sc, m[1], false) {
			st, err := c.app.Workers.PollDeviceJob(ctx, sc, targetID, m[2])
			if err == nil {
				c.ok(pyjson.NewObject("job", toPyValue(st)))
				return nil
			}
			lastErr = err
		}
		return deviceRPCError(lastErr)
	}
	if m := reDeviceFS.FindStringSubmatch(path); m != nil {
		if err := c.requireDeviceTargetAllowed(sc, m[1], false); err != nil {
			return err
		}
		q := c.r.URL.Query()
		op := strings.ToLower(strings.TrimSpace(q.Get("op")))
		if op == "" {
			op = "list"
		}
		remotePath := q.Get("path")
		candidates := c.groupedFSCandidateIDs(sc, m[1], remotePath, false)
		ctx, cancel := context.WithTimeout(c.ctx, 30*time.Second)
		defer cancel()
		switch op {
		case "stat":
			var resp remoteworker.FSStatRespPayload
			var err error
			for _, targetID := range candidates {
				resp, err = c.app.Workers.FSStat(ctx, sc, targetID, remoteworker.FSStatPayload{Path: remotePath})
				if !isOutsideAllowedRootsErr(err) {
					break
				}
			}
			if err != nil {
				return deviceRPCError(err)
			}
			c.ok(toPyObject(resp))
			return nil
		case "list":
			limit, _ := strconv.Atoi(strings.TrimSpace(q.Get("limit")))
			var resp remoteworker.FSListRespPayload
			var err error
			for _, targetID := range candidates {
				resp, err = c.app.Workers.FSList(ctx, sc, targetID, remoteworker.FSListPayload{Path: remotePath, Limit: limit})
				if !isOutsideAllowedRootsErr(err) {
					break
				}
			}
			if err != nil {
				return deviceRPCError(err)
			}
			c.ok(toPyObject(resp))
			return nil
		case "read":
			offset, _ := strconv.ParseInt(strings.TrimSpace(q.Get("offset")), 10, 64)
			maxBytes, _ := strconv.Atoi(strings.TrimSpace(q.Get("max_bytes")))
			var resp remoteworker.FSReadRespPayload
			var err error
			for _, targetID := range candidates {
				resp, err = c.app.Workers.FSRead(ctx, sc, targetID, remoteworker.FSReadPayload{
					Path: remotePath, Offset: offset, MaxBytes: maxBytes, Encoding: q.Get("encoding"),
				})
				if !isOutsideAllowedRootsErr(err) {
					break
				}
			}
			if err != nil {
				return deviceRPCError(err)
			}
			c.ok(toPyObject(resp))
			return nil
		default:
			return apiErr(400, "unsupported fs GET op (want stat, list, or read)", "DEVICE_FS_OP")
		}
	}
	return apiErr(404, "unknown device route", "")
}

func (c *reqCtx) devicesPost(path string, body *pyjson.Object) error {
	if c.app.Workers == nil {
		return apiErr(503, "External device hub is unavailable.", "DEVICES_UNAVAILABLE")
	}
	if c.app.Auth() != nil && c.user == "" && c.token == nil {
		return apiErr(401, "Sign in is required.", "AUTH_REQUIRED")
	}
	if err := c.requireDeviceWriteAccess(); err != nil {
		return err
	}
	sc := c.deviceAccessScopeFor("", true)
	if m := reDeviceExec.FindStringSubmatch(path); m != nil {
		if err := c.requireDeviceTargetAllowed(sc, m[1], true); err != nil {
			return err
		}
		var req remoteworker.ExecRunPayload
		if body != nil {
			req.Cmd = strOrEmpty(body.Value("cmd"))
			req.Cwd = strOrEmpty(body.Value("cwd"))
			req.TimeoutSec = pyIntOr(body.Value("timeout_sec"), 0)
			req.MaxBytes = pyIntOr(body.Value("max_bytes"), 0)
			req.Env = pyStringMap(body.Value("env"))
		}
		timeout := 75 * time.Second
		if req.TimeoutSec > 0 {
			timeout = time.Duration(min(req.TimeoutSec, 300)+15) * time.Second
		}
		ctx, cancel := context.WithTimeout(c.ctx, timeout)
		defer cancel()
		candidates := c.groupedExecCandidateIDs(sc, m[1], req.Cwd)
		var resp remoteworker.ExecRunRespPayload
		var err error
		targetID := candidates[0]
		for _, cid := range candidates {
			targetID = cid
			resp, err = c.app.Workers.ExecRun(ctx, sc, cid, req)
			if !isOutsideAllowedRootsErr(err) {
				break
			}
		}
		log.Printf("[ark-device-audit] actor=%s session=%s device=%s routed=%s op=exec exit=%d err=%v cmd=%q",
			sc.Actor, strings.TrimSpace(c.header("X-ARK-Session")), m[1], targetID, resp.ExitCode, err, truncateAudit(req.Cmd, 120))
		if err != nil {
			return deviceRPCError(err)
		}
		c.ok(toPyObject(resp))
		return nil
	}
	if m := reDeviceJobs.FindStringSubmatch(path); m != nil {
		if err := c.requireDeviceTargetAllowed(sc, m[1], true); err != nil {
			return err
		}
		var req remoteworker.JobLaunchPayload
		if body != nil {
			req.JobID = strOrEmpty(body.Value("job_id"))
			req.Command = firstNonEmptyStr(strOrEmpty(body.Value("command")), strOrEmpty(body.Value("cmd")))
			req.Script = strOrEmpty(body.Value("script"))
			req.WorkDir = firstNonEmptyStr(strOrEmpty(body.Value("work_dir")), strOrEmpty(body.Value("cwd")))
			req.TimeoutMin = pyIntOr(body.Value("timeout_minutes"), 0)
			req.Env = pyStringMap(body.Value("env"))
		}
		ctx, cancel := context.WithTimeout(c.ctx, 30*time.Second)
		defer cancel()
		candidates := c.groupedExecCandidateIDs(sc, m[1], req.WorkDir)
		var resp remoteworker.JobLaunchedPayload
		var err error
		targetID := candidates[0]
		for _, cid := range candidates {
			targetID = cid
			resp, err = c.app.Workers.LaunchDeviceJob(ctx, sc, cid, req)
			if !isOutsideAllowedRootsErr(err) {
				break
			}
		}
		log.Printf("[ark-device-audit] actor=%s session=%s device=%s routed=%s op=job.launch job=%s err=%v cmd=%q",
			sc.Actor, strings.TrimSpace(c.header("X-ARK-Session")), m[1], targetID, resp.JobID, err, truncateAudit(req.Command, 120))
		if err != nil {
			return deviceRPCError(err)
		}
		c.ok(pyjson.NewObject("job", toPyValue(resp)))
		return nil
	}
	if m := reDeviceJobCancel.FindStringSubmatch(path); m != nil {
		if err := c.requireDeviceTargetAllowed(sc, m[1], true); err != nil {
			return err
		}
		grace := 5
		if body != nil {
			grace = pyIntOr(body.Value("grace_sec"), 5)
		}
		ctx, cancel := context.WithTimeout(c.ctx, 20*time.Second)
		defer cancel()
		var lastErr error
		for _, targetID := range c.groupedDeviceCandidateIDs(sc, m[1], true) {
			resp, err := c.app.Workers.CancelDeviceJob(ctx, sc, targetID, m[2], grace)
			if err == nil {
				c.ok(toPyObject(resp))
				return nil
			}
			lastErr = err
		}
		return deviceRPCError(lastErr)
	}
	if m := reDeviceFS.FindStringSubmatch(path); m != nil {
		if err := c.requireDeviceTargetAllowed(sc, m[1], true); err != nil {
			return err
		}
		op := "write"
		if body != nil && strings.TrimSpace(strOrEmpty(body.Value("op"))) != "" {
			op = strings.ToLower(strings.TrimSpace(strOrEmpty(body.Value("op"))))
		}
		if op != "write" {
			return apiErr(400, "unsupported fs POST op (want write)", "DEVICE_FS_OP")
		}
		var req remoteworker.FSWritePayload
		if body != nil {
			req.Path = strOrEmpty(body.Value("path"))
			req.Content = strOrEmpty(body.Value("content"))
			req.ContentB64 = strOrEmpty(body.Value("content_b64"))
			req.Mode = uint32(pyIntOr(body.Value("mode"), 0))
			req.MkdirAll = pyjson.Truthy(body.Value("mkdir_all"))
			req.Append = pyjson.Truthy(body.Value("append"))
		}
		ctx, cancel := context.WithTimeout(c.ctx, 45*time.Second)
		defer cancel()
		candidates := c.groupedFSCandidateIDs(sc, m[1], req.Path, true)
		var resp remoteworker.FSWriteRespPayload
		var err error
		targetID := candidates[0]
		for _, cid := range candidates {
			targetID = cid
			resp, err = c.app.Workers.FSWrite(ctx, sc, cid, req)
			if !isOutsideAllowedRootsErr(err) {
				break
			}
		}
		log.Printf("[ark-device-audit] actor=%s session=%s device=%s routed=%s op=fs.write path=%q bytes=%d err=%v",
			sc.Actor, strings.TrimSpace(c.header("X-ARK-Session")), m[1], targetID, req.Path, resp.BytesWritten, err)
		if err != nil {
			return deviceRPCError(err)
		}
		c.ok(toPyObject(resp))
		return nil
	}
	return apiErr(404, "unknown device route", "")
}

func (c *reqCtx) deviceDelete(m []string) error {
	if c.app.Workers == nil {
		return apiErr(503, "External device hub is unavailable.", "DEVICES_UNAVAILABLE")
	}
	if c.app.Auth() != nil && c.user == "" {
		return apiErr(401, "Sign in is required.", "AUTH_REQUIRED")
	}
	if err := c.requireDeviceWriteAccess(); err != nil {
		return err
	}
	owner := c.workerOwner()
	if c.app.Auth() == nil {
		owner = ""
	}
	if err := c.app.Workers.ForgetDevice(owner, m[1]); err != nil {
		return deviceRPCError(err)
	}
	c.ok(pyjson.NewObject("deleted", true, "id", m[1]))
	return nil
}

// sessionDevicesPost handles POST /api/agent-sessions/{id}/devices to hot-update
// preferred_devices without restarting or interrupting the session.
func (c *reqCtx) sessionDevicesPost(m []string) error {
	if err := c.guardSessionAccess(m[1], "write"); err != nil {
		return err
	}
	pref, _ := sessions.ParsePreferredDevices(c.body)
	pub, err := c.app.Sessions.UpdatePreferredDevices(m[1], pref)
	if err != nil {
		return err
	}
	c.ok(pyjson.NewObject("session", pub))
	return nil
}

func deviceRPCError(err error) error {
	msg := err.Error()
	switch {
	case strings.Contains(msg, "not found"):
		return apiErr(404, msg, "DEVICE_NOT_FOUND")
	case strings.Contains(msg, "offline") || strings.Contains(msg, "disconnected") || strings.Contains(msg, "online device"):
		return apiErr(409, msg, "DEVICE_OFFLINE")
	case strings.Contains(msg, "disabled") || strings.Contains(msg, "read-only") || strings.Contains(msg, "outside") || strings.Contains(msg, "another user"):
		return apiErr(403, msg, "DEVICE_FORBIDDEN")
	default:
		return apiErr(400, msg, "DEVICE_ERROR")
	}
}

func toPyObject(v any) *pyjson.Object {
	if o, ok := toPyValue(v).(*pyjson.Object); ok && o != nil {
		return o
	}
	return pyjson.NewObject()
}

func pyIntOr(v any, def int) int {
	switch n := v.(type) {
	case float64:
		return int(n)
	case int64:
		return int(n)
	case int:
		return n
	}
	return def
}

func pyStringMap(v any) map[string]string {
	obj, ok := v.(*pyjson.Object)
	if !ok || obj == nil {
		return nil
	}
	out := make(map[string]string, obj.Len())
	for _, k := range obj.Keys() {
		out[k] = strOrEmpty(obj.Value(k))
	}
	return out
}

func applyContinueDeviceOpts(body *pyjson.Object, opts *sessions.ContinueOptions) {
	if body == nil || opts == nil {
		return
	}
	if body.Has("worker_id") || pyjson.Truthy(body.Value("worker_explicit")) {
		opts.WorkerExplicit = true
		opts.WorkerID = strings.TrimSpace(strOrEmpty(body.Value("worker_id")))
		if len(opts.WorkerID) > 80 {
			opts.WorkerID = opts.WorkerID[:80]
		}
	}
	if pref, ok := sessions.ParsePreferredDevices(body); ok {
		opts.PreferredExplicit = true
		opts.PreferredDevices = pref
	}
}

func truncateAudit(s string, maxLen int) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\n", " "))
	if len(s) > maxLen {
		return s[:maxLen] + "..."
	}
	return s
}
