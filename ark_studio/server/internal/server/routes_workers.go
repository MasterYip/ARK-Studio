// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Remote workstation bridge routes (T-0247 / D-0104, Architecture 2):
//
//   GET  /api/agent/v1/workers/ws                          WebSocket for ark-worker / ark-server worker
//   GET  /api/agent/v1/workers                             list connected remote workers for this user
//   GET  /api/agent/v1/workers/{id}/jobs                   list non-blocking local jobs on one worker
//   GET  /api/agent/v1/workers/{id}/jobs/{job_id}?offset=  poll job status and streaming output
//   POST /api/agent/v1/workers/{id}/jobs                   submit a non-blocking local command job
//   POST /api/agent/v1/workers/{id}/jobs/{job_id}/kill     kill a running local job
//   POST /api/agent/v1/workers/{id}/sync                   push pending server edits to the worker now
//
// Browser-authenticated mirrors of the management endpoints are also exposed
// under /api/workers... for the ARK Web UI.

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"strconv"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/remoteworker"
	"arkstudio/go/internal/wsock"
)

const (
	workersPath        = "/api/workers"
	workersTokenPath   = "/api/workers/token"
	agentWorkersPath   = "/api/agent/v1/workers"
	agentWorkersWSPath = "/api/agent/v1/workers/ws"
)

var (
	reWorkerJobs       = pyRe(`^/api/(?:agent/v1/)?workers/([A-Za-z0-9._-]+)/jobs$`, false)
	reWorkerJob        = pyRe(`^/api/(?:agent/v1/)?workers/([A-Za-z0-9._-]+)/jobs/([A-Za-z0-9._-]+)$`, false)
	reWorkerJobKill    = pyRe(`^/api/(?:agent/v1/)?workers/([A-Za-z0-9._-]+)/jobs/([A-Za-z0-9._-]+)/kill$`, false)
	reWorkerSync       = pyRe(`^/api/(?:agent/v1/)?workers/([A-Za-z0-9._-]+)/sync$`, false)
	workerRoutesGoOnly = []PortedRoute{
		{"goonly:exact:" + agentWorkersWSPath, "GET"},
		{"goonly:exact:" + agentWorkersPath, "GET,HEAD"},
		{"goonly:exact:" + workersPath, "GET,HEAD"},
		{"goonly:exact:" + workersTokenPath, "POST"},
		{`goonly:regex:^/api/(?:agent/v1/)?workers/([A-Za-z0-9._-]+)/jobs$`, "GET,HEAD,POST"},
		{`goonly:regex:^/api/(?:agent/v1/)?workers/([A-Za-z0-9._-]+)/jobs/([A-Za-z0-9._-]+)$`, "GET,HEAD"},
		{`goonly:regex:^/api/(?:agent/v1/)?workers/([A-Za-z0-9._-]+)/jobs/([A-Za-z0-9._-]+)/kill$`, "POST"},
		{`goonly:regex:^/api/(?:agent/v1/)?workers/([A-Za-z0-9._-]+)/sync$`, "POST"},
	}
)

func init() { GoOnlyRoutes = append(GoOnlyRoutes, workerRoutesGoOnly...) }

func isWorkersGetPath(p string) bool {
	return p == workersPath || strings.HasPrefix(p, workersPath+"/")
}

func isWorkersPostPath(p string) bool {
	return strings.HasPrefix(p, workersPath+"/")
}

func (c *reqCtx) workerOwner() string {
	if u := strings.TrimSpace(c.user); u != "" {
		return u
	}
	return "local"
}

// trustedLoopbackServerAgent reports whether the request arrived over loopback
// (never via tunnel/proxy) presenting this server's own AgentToken (used by
// local external_script compute adapters via ARK_SERVER_AGENT_TOKEN).
func (c *reqCtx) trustedLoopbackServerAgent() bool {
	if !c.trustedLocal() || c.token != nil {
		return false
	}
	bearer := c.agentToken()
	serverTok := c.app.AgentToken()
	return bearer != "" && serverTok != "" && subtle.ConstantTimeCompare([]byte(bearer), []byte(serverTok)) == 1
}

func (c *reqCtx) workerRequestOwner(serverAgent bool) string {
	if serverAgent && strings.TrimSpace(c.user) == "" && c.app.Auth() == nil {
		return strings.TrimSpace(c.header("X-ARK-Worker-Owner"))
	}
	return c.workerOwner()
}

func toPyValue(v any) any {
	b, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	out, err := pyjson.Loads(string(b))
	if err != nil {
		return nil
	}
	return out
}

// agentWorkersGet handles GET /api/agent/v1/workers... and /api/agent/v1/devices... (before project lookup).
func (c *reqCtx) agentWorkersGet(path string) (bool, error) {
	if handled, err := c.agentDevicesGet(path); handled {
		return true, err
	}
	if path != agentWorkersPath && !strings.HasPrefix(path, agentWorkersPath+"/") {
		return false, nil
	}
	if path == agentWorkersWSPath {
		return true, c.workersWS()
	}
	return true, c.workersGet(path)
}

// agentWorkersPost handles POST /api/agent/v1/workers... and /api/agent/v1/devices... (before project lookup).
func (c *reqCtx) agentWorkersPost(path string, body *pyjson.Object) (bool, error) {
	if handled, err := c.agentDevicesPost(path, body); handled {
		return true, err
	}
	if !strings.HasPrefix(path, agentWorkersPath+"/") {
		return false, nil
	}
	return true, c.workersPost(path, body)
}

func (c *reqCtx) workersWS() error {
	if c.app.Workers == nil {
		return apiErr(503, "Remote worker hub is unavailable.", "WORKERS_UNAVAILABLE")
	}
	if c.app.Auth() != nil {
		if err := c.requireDeviceWriteAccess(); err != nil {
			return err
		}
	}
	if !wsock.IsUpgrade(c.r) {
		c.w.Header().Set("Upgrade", "websocket")
		return apiErr(426, "A WebSocket upgrade is required.", "UPGRADE_REQUIRED")
	}
	conn, err := wsock.Accept(c.w, c.r)
	if err != nil {
		return nil
	}
	// Tie the long-lived worker connection to server shutdown (Streams), not the
	// HTTP request timeout.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if c.app.Streams != nil {
		go func() {
			select {
			case <-c.app.Streams.Done():
				cancel()
			case <-ctx.Done():
			}
		}()
	}
	_ = c.app.Workers.ServeConn(ctx, conn, c.workerOwner())
	return nil
}

func (c *reqCtx) workersGet(path string) error {
	if c.app.Workers == nil {
		return apiErr(503, "Remote worker hub is unavailable.", "WORKERS_UNAVAILABLE")
	}
	serverAgent := c.trustedLoopbackServerAgent()
	if c.app.Auth() != nil && c.user == "" && c.token == nil && !serverAgent {
		return apiErr(401, "Sign in is required.", "AUTH_REQUIRED")
	}
	owner := c.workerRequestOwner(serverAgent)
	if path == workersPath || path == agentWorkersPath {
		var items []remoteworker.WorkerInfo
		if serverAgent && c.app.Auth() != nil && c.user == "" {
			items = c.filterServerAgentWorkers(c.app.Workers.ListVisibleWorkers(remoteworker.DeviceAccessScope{NoAuth: true}))
		} else {
			items = c.app.Workers.ListVisibleWorkers(c.deviceAccessScopeFor("", false))
		}
		c.ok(pyjson.NewObject("workers", toPyValue(items)))
		return nil
	}
	if m := reWorkerJobs.FindStringSubmatch(path); m != nil {
		if serverAgent && c.app.Auth() != nil && c.user == "" {
			effOwner, ok := c.serverAgentWorkerAllowed(m[1])
			if !ok {
				return apiErr(404, "worker not found", "WORKER_NOT_FOUND")
			}
			owner = effOwner
		}
		jobs, err := c.app.Workers.ListJobs(owner, m[1])
		if err != nil {
			return apiErr(404, err.Error(), "WORKER_NOT_FOUND")
		}
		c.ok(pyjson.NewObject("jobs", toPyValue(jobs)))
		return nil
	}
	if m := reWorkerJob.FindStringSubmatch(path); m != nil {
		if serverAgent && c.app.Auth() != nil && c.user == "" {
			effOwner, ok := c.serverAgentWorkerAllowed(m[1])
			if !ok {
				return apiErr(404, "worker not found", "WORKER_NOT_FOUND")
			}
			owner = effOwner
		}
		offset := 0
		if raw := strings.TrimSpace(c.r.URL.Query().Get("offset")); raw != "" {
			if n, err := strconv.Atoi(raw); err == nil && n >= 0 {
				offset = n
			}
		}
		job, err := c.app.Workers.GetJob(owner, m[1], m[2], offset)
		if err != nil {
			return apiErr(404, err.Error(), "WORKER_JOB_NOT_FOUND")
		}
		c.ok(pyjson.NewObject("job", toPyValue(job)))
		return nil
	}
	return apiErr(404, "unknown worker route", "")
}

func (c *reqCtx) workersPost(path string, body *pyjson.Object) error {
	if c.app.Workers == nil {
		return apiErr(503, "Remote worker hub is unavailable.", "WORKERS_UNAVAILABLE")
	}
	serverAgent := c.trustedLoopbackServerAgent()
	if c.app.Auth() != nil && c.user == "" && c.token == nil && !serverAgent {
		return apiErr(401, "Sign in is required.", "AUTH_REQUIRED")
	}
	owner := c.workerRequestOwner(serverAgent)
	if path == workersTokenPath {
		return c.workersIssueToken(owner, body)
	}
	if err := c.requireDeviceWriteAccess(); err != nil {
		if !(serverAgent && c.app.Auth() != nil && c.user == "") {
			return err
		}
	}
	if m := reWorkerJobs.FindStringSubmatch(path); m != nil {
		if serverAgent && c.app.Auth() != nil && c.user == "" {
			effOwner, ok := c.serverAgentWorkerAllowed(m[1])
			if !ok {
				return apiErr(404, "worker not found", "WORKER_NOT_FOUND")
			}
			owner = effOwner
		}
		var req remoteworker.StartJobRequest
		if body != nil {
			req.Cmd = strOrEmpty(body.Value("cmd"))
			req.CwdRel = strOrEmpty(body.Value("cwd_rel"))
			if v, ok := body.Value("timeout_sec").(float64); ok && v > 0 {
				req.TimeoutSec = int(v)
			} else if v, ok := body.Value("timeout_sec").(int64); ok && v > 0 {
				req.TimeoutSec = int(v)
			}
			if envObj, ok := body.Value("env").(*pyjson.Object); ok && envObj != nil {
				req.Env = map[string]string{}
				for _, k := range envObj.Keys() {
					req.Env[k] = strOrEmpty(envObj.Value(k))
				}
			}
		}
		job, err := c.app.Workers.StartJob(owner, m[1], req)
		if err != nil {
			code := 400
			if strings.Contains(err.Error(), "not found") {
				code = 404
			} else if strings.Contains(err.Error(), "offline") {
				code = 409
			} else if strings.Contains(err.Error(), "disabled") {
				code = 403
			}
			return apiErr(code, err.Error(), "WORKER_JOB_ERROR")
		}
		c.ok(pyjson.NewObject("job", toPyValue(job)))
		return nil
	}
	if m := reWorkerJobKill.FindStringSubmatch(path); m != nil {
		if serverAgent && c.app.Auth() != nil && c.user == "" {
			effOwner, ok := c.serverAgentWorkerAllowed(m[1])
			if !ok {
				return apiErr(404, "worker not found", "WORKER_NOT_FOUND")
			}
			owner = effOwner
		}
		if err := c.app.Workers.KillJob(owner, m[1], m[2]); err != nil {
			return apiErr(404, err.Error(), "WORKER_JOB_NOT_FOUND")
		}
		c.ok(pyjson.NewObject("killed", true))
		return nil
	}
	if m := reWorkerSync.FindStringSubmatch(path); m != nil {
		if serverAgent && c.app.Auth() != nil && c.user == "" {
			effOwner, ok := c.serverAgentWorkerAllowed(m[1])
			if !ok {
				return apiErr(404, "worker not found", "WORKER_NOT_FOUND")
			}
			owner = effOwner
		}
		puts, dels, err := c.app.Workers.TriggerSync(owner, m[1])
		if err != nil {
			code := 409
			if strings.Contains(err.Error(), "not found") {
				code = 404
			}
			return apiErr(code, err.Error(), "WORKER_SYNC_ERROR")
		}
		c.ok(pyjson.NewObject("pushed", int64(puts), "deleted", int64(dels)))
		return nil
	}
	return apiErr(404, "unknown worker route", "")
}

// workersIssueToken mints a revocable personal agent token so ARK Desktop (or
// a one-click command generator) can start `ark-server worker` without asking
// the user to manually create and paste an ARK_TOKEN.
func (c *reqCtx) workersIssueToken(owner string, body *pyjson.Object) error {
	name := ""
	workerID := ""
	if body != nil {
		name = strings.TrimSpace(strOrEmpty(body.Value("name")))
		workerID = strings.TrimSpace(strOrEmpty(body.Value("worker_id")))
	}
	if name == "" {
		name = "computer"
	}
	if len(name) > 48 {
		name = name[:48]
	}
	token := ""
	var tokenID any
	if c.app.Auth() != nil {
		if c.user == "" || c.app.Org == nil {
			return apiErr(401, "Sign in with a user account to connect a remote computer.", "AUTH_REQUIRED")
		}
		if err := c.requireDeviceWriteAccess(); err != nil {
			return err
		}
		tokObj, err := c.app.Org.CreateAgentToken(c.ctx, c.user, pyjson.NewObject(
			"label", "worker:"+name,
			"expires_days", int64(90),
		))
		if err != nil {
			return apiErr(500, "Could not issue worker token: "+err.Error(), "WORKER_TOKEN_ERROR")
		}
		token = strOrEmpty(tokObj.Value("token"))
		tokenID = tokObj.Value("id")
	}
	c.ok(pyjson.NewObject(
		"ok", true,
		"token", token,
		"token_id", tokenID,
		"owner", owner,
		"name", name,
		"worker_id", workerID,
	))
	return nil
}
