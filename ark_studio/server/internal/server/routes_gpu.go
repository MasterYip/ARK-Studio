// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// GPU routes (services module): /api/gpu/*, the agent and task-agent GPU job
// routes and the overview gpu_summary, answered by internal/gpu (a port of
// arkstudio/gpu_probe.py and vendor/gpu_server_probe).

import (
	"context"
	"os"
	"strconv"
	"strings"
	"sync"

	"arkstudio/go/internal/api"
	gpuapi "arkstudio/go/internal/api/gpu"
	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
	"arkstudio/go/internal/gpu"
	"arkstudio/go/internal/org"
	"arkstudio/go/internal/project"
	"arkstudio/go/internal/resources"
	"arkstudio/go/internal/sqlitedb"
)

var gpuPorted = []PortedRoute{
	{"exact:/api/gpu/status", "GET,HEAD"},
	{"exact:/api/gpu/servers", "GET,HEAD"},
	{"exact:/api/gpu/queue", "GET,HEAD"},
	{"exact:/api/gpu/dashboard", "GET,HEAD"},
	{"exact:/api/gpu/jobs", "GET,HEAD,POST"},
	{"exact:/api/gpu/workflows", "POST"},
	{"regex:^/api/gpu/jobs/([^/]+)$", "GET,HEAD"},
	{"regex:^/api/gpu/jobs/([^/]+)/logs$", "GET,HEAD"},
	{"regex:^/api/gpu/jobs/([^/]+)/cancel$", "POST"},
	{"exact:/api/gpu/probe", "POST"},
	{"exact:/api/gpu/dispatch/prepare", "POST"},
	{"exact:/api/agent/v1/gpu/jobs", "GET,HEAD,POST"},
	{"exact:/api/agent/v1/gpu/workflows", "POST"},
	{"regex:^/api/agent/v1/gpu/jobs/([^/]+)(/logs)?$", "GET,HEAD"},
	{"regex:^/api/agent/v1/gpu/jobs/([^/]+)/cancel$", "POST"},
	{"exact:/api/task-agent/v1/gpu/jobs", "GET,HEAD,POST"},
	{"exact:/api/task-agent/v1/gpu/workflows", "POST"},
	{"regex:^/api/task-agent/v1/gpu/jobs/([^/]+)$", "GET,HEAD"},
	{"regex:^/api/task-agent/v1/gpu/jobs/([^/]+)/logs$", "GET,HEAD"},
	{"regex:^/api/task-agent/v1/gpu/jobs/([^/]+)/cancel$", "POST"},
}

var gpuAdminGoOnly = []PortedRoute{
	{"goonly:exact:/api/gpu/admin/servers", "GET,HEAD"},
	{"goonly:exact:/api/gpu/servers/upsert", "POST"},
	{"goonly:exact:/api/gpu/servers/toggle", "POST"},
	{"goonly:regex:^/api/gpu/jobs/([^/]+)/retry$", "POST"},
	{"goonly:regex:^/api/agent/v1/gpu/jobs/([^/]+)/retry$", "POST"},
	{"goonly:exact:/api/gpu/jobs/watch", "POST"},
	{"goonly:exact:/api/agent/v1/gpu/jobs/watch", "POST"},
	// Unified Queue canonical routes (T-0936 / D-0784)
	{"goonly:exact:/api/queue/status", "GET,HEAD"},
	{"goonly:exact:/api/queue/dashboard", "GET,HEAD"},
	{"goonly:exact:/api/queue/jobs", "GET,HEAD,POST"},
	{"goonly:exact:/api/queue/jobs/watch", "POST"},
	{"goonly:exact:/api/queue/workflows", "POST"},
	{"goonly:regex:^/api/queue/jobs/([^/]+)$", "GET,HEAD"},
	{"goonly:regex:^/api/queue/jobs/([^/]+)/logs$", "GET,HEAD"},
	{"goonly:regex:^/api/queue/jobs/([^/]+)/cancel$", "POST"},
	{"goonly:regex:^/api/queue/jobs/([^/]+)/retry$", "POST"},
	{"goonly:exact:/api/agent/v1/queue/jobs", "GET,HEAD,POST"},
	{"goonly:exact:/api/agent/v1/queue/jobs/watch", "POST"},
	{"goonly:exact:/api/agent/v1/queue/workflows", "POST"},
	{"goonly:regex:^/api/agent/v1/queue/jobs/([^/]+)(/logs)?$", "GET,HEAD"},
	{"goonly:regex:^/api/agent/v1/queue/jobs/([^/]+)/cancel$", "POST"},
	{"goonly:regex:^/api/agent/v1/queue/jobs/([^/]+)/retry$", "POST"},
	{"goonly:exact:/api/task-agent/v1/queue/jobs", "GET,HEAD,POST"},
	{"goonly:exact:/api/task-agent/v1/queue/jobs/watch", "POST"},
	{"goonly:exact:/api/task-agent/v1/queue/workflows", "POST"},
	{"goonly:regex:^/api/task-agent/v1/queue/jobs/([^/]+)$", "GET,HEAD"},
	{"goonly:regex:^/api/task-agent/v1/queue/jobs/([^/]+)/logs$", "GET,HEAD"},
	{"goonly:regex:^/api/task-agent/v1/queue/jobs/([^/]+)/cancel$", "POST"},
	{"goonly:regex:^/api/callbacks/queue/((?:gpu|job)_[A-Za-z0-9_-]{1,64})$", "POST"},
	{"goonly:regex:^/api/callbacks/gpu/((?:gpu|job)_[A-Za-z0-9_-]{1,64})$", "POST"},
}

func init() { GoOnlyRoutes = append(GoOnlyRoutes, gpuAdminGoOnly...) }

var (
	gpuServices      sync.Map // *App -> *gpu.Service (App.gpu)
	gpuAccessLookups sync.Map // *App -> func(context.Context, string) (GPUAccessPolicy, bool, error)
)

// GPUAccessPolicy holds optional per-user GPU capability overrides (e.g. from
// org capabilities) evaluated inside gpuAccessContext.
type GPUAccessPolicy struct {
	CanUseGPU         bool
	AllowedGPUServers []string
}

// SetGPUAccessLookup installs an optional per-user GPU capability lookup hook
// on App (pass nil to clear). Used to connect org-level user capabilities or
// test overrides without coupling internal/gpu to internal/org.
func (a *App) SetGPUAccessLookup(fn func(ctx context.Context, actor string) (GPUAccessPolicy, bool, error)) {
	if fn == nil {
		gpuAccessLookups.Delete(a)
		return
	}
	gpuAccessLookups.Store(a, fn)
}

// gpu is App.gpu (GpuService), created with the App.
func (a *App) gpu() *gpu.Service {
	if s, ok := gpuServices.Load(a); ok {
		return s.(*gpu.Service)
	}
	s, _ := gpuServices.LoadOrStore(a, &gpu.Service{
		ConfigPathOverride: a.Cfg.GPUConfigPath,
		Replay:             os.Getenv("ARK_REPLAY_CLOCK") == "1",
		AllowedFor:         a.gpuQueueScope,
		OnFinished:         a.gpuJobFinished,
		OnEvent:            a.gpuJobEvent,
		WorkerBridge:       &workerHubBridge{app: a},
		AdapterEnv:         a.gpuAdapterEnv,
	})
	return s.(*gpu.Service)
}

// gpuAdapterEnv builds the trusted loopback environment injected into
// admin-configured external_script compute adapters (never exposed to users
// or job payloads).
func (a *App) gpuAdapterEnv() []string {
	var env []string
	if a.Port > 0 {
		host := "127.0.0.1"
		if a.BindHost == "::1" || a.BindHost == "[::1]" {
			host = "[::1]"
		}
		env = append(env, "ARK_URL=http://"+host+":"+strconv.Itoa(a.Port))
	}
	if tok := strings.TrimSpace(a.AgentToken()); tok != "" {
		env = append(env, "ARK_SERVER_AGENT_TOKEN="+tok)
	}
	return env
}

func mergeUniqueServerNames(groups ...[]string) []string {
	var out []string
	seen := map[string]bool{}
	for _, g := range groups {
		for _, name := range g {
			k := strings.ToLower(strings.TrimSpace(name))
			if k == "" || seen[k] {
				continue
			}
			seen[k] = true
			out = append(out, name)
		}
	}
	return out
}

// ---------------------------------------------------------- project scope
//
// T-0018 (Go only; docs/operations/gpu.md "Project scope"): the server list
// is server-wide, but a project sees, probes, dispatches to and queues on
// only the servers its setup registers (resources.RegisteredGPUServers).
// The same rule holds in local mode; there the viewer is the admin.

// gpuAdmin reports whether the viewer may see GPU connection details: local
// single-user mode without auth, or an organization owner/admin (the role
// org.requireOrgAdmin accepts).
func (c *reqCtx) gpuAdmin() (bool, error) {
	return c.app.isGPUOrgAdmin(c.ctx, c.actor())
}

func (a *App) isGPUOrgAdmin(ctx context.Context, actor string) (bool, error) {
	if a.Auth() == nil {
		return true, nil
	}
	actor = strings.TrimSpace(actor)
	if actor == "" || a.Org == nil {
		return false, nil
	}
	role, ok, err := a.Org.RoleFor(ctx, actor)
	if err != nil || !ok {
		return false, err
	}
	rank, known := org.RoleRank[role]
	return known && rank >= org.RoleRank["admin"], nil
}

// gpuProjectAdmin reports whether the viewer is an org owner/admin, local mode
// owner, or holds manage_project on project p (D-0366 方案 A; used for GPU job cancel/logs auth).
func (c *reqCtx) gpuProjectAdmin(p *project.Project) (bool, error) {
	if c.app.Auth() == nil {
		return true, nil
	}
	if admin, err := c.gpuAdmin(); err != nil || admin {
		return admin, err
	}
	if p == nil || p.ID() == demoID || c.app.Org == nil {
		return false, nil
	}
	if strings.TrimSpace(c.actor()) == "" {
		return false, nil
	}
	return c.projectCapsFor(p.ID()).ManageProject, nil
}

func (a *App) userTeams(ctx context.Context, actor string) []string {
	actor = strings.TrimSpace(actor)
	if actor == "" || a.Org == nil || a.Org.DB == nil {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	_ = a.Org.DB.Read(ctx, func(tx sqlitedb.Querier) error {
		rows, err := sqlitedb.Query(ctx, tx,
			"SELECT t.id, t.name FROM teams t JOIN team_members tm ON tm.team_id=t.id JOIN users u ON u.id=tm.user_id WHERE LOWER(u.username)=LOWER(?)",
			actor)
		if err != nil {
			return err
		}
		for _, r := range rows {
			for _, val := range []string{strings.TrimSpace(r.Str("id")), strings.TrimSpace(r.Str("name"))} {
				if k := strings.ToLower(val); k != "" && !seen[k] {
					seen[k] = true
					out = append(out, val)
				}
			}
		}
		return nil
	})
	return out
}

// gpuAccessContext builds the authoritative GPU server policy context for
// (projectID, actor). In local mode, access is open; in multi-user auth mode,
// non-admin members default to CanUseGPU=false unless granted by the optional
// capability lookup hook (or matched by explicit owner/users server policy).
func (a *App) gpuAccessContext(ctx context.Context, projectID, actor string) (gpu.AccessContext, error) {
	authRequired := a.Auth() != nil
	isAdmin, err := a.isGPUOrgAdmin(ctx, actor)
	if err != nil {
		return gpu.AccessContext{}, err
	}
	var teams []string
	if authRequired && strings.TrimSpace(actor) != "" {
		teams = a.userTeams(ctx, actor)
	}
	canUseGPU := !authRequired || isAdmin
	var allowedServers []string
	if authRequired && !isAdmin && strings.TrimSpace(actor) != "" {
		if raw, ok := gpuAccessLookups.Load(a); ok {
			if fn, ok := raw.(func(context.Context, string) (GPUAccessPolicy, bool, error)); ok && fn != nil {
				pol, found, err := fn(ctx, actor)
				if err != nil {
					return gpu.AccessContext{}, err
				}
				if found {
					canUseGPU = pol.CanUseGPU
					allowedServers = pol.AllowedGPUServers
				}
			}
		} else if a.Org != nil && strings.TrimSpace(projectID) != "" {
			caps, err := a.Org.ProjectCapabilities(ctx, actor, projectID)
			if err != nil {
				return gpu.AccessContext{}, err
			}
			canUseGPU = caps.UseGPU
			allowedServers = caps.AllowedGPUServers
		}
	}
	return gpu.AccessContext{
		Actor:             strings.TrimSpace(actor),
		IsOrgAdmin:        isAdmin,
		UserTeams:         teams,
		ProjectID:         projectID,
		AuthRequired:      authRequired,
		CanUseGPU:         canUseGPU,
		AllowedGPUServers: allowedServers,
	}, nil
}

func (a *App) eligibleSetupGPUServers(projectPath, actor string, ac gpu.AccessContext) []string {
	if projectPath == "" {
		return nil
	}
	if !ac.AuthRequired || ac.IsOrgAdmin {
		projReg, actorReg := resources.RegisteredGPUServersFor(projectPath, actor)
		return mergeUniqueServerNames(projReg, actorReg)
	}
	return resources.ConfirmedProjectGPUServers(projectPath)
}

// gpuScopeFor enforces gpu_servers.yaml policy as a HARD UPPER BOUND over
// Setup registrations: Setup can only activate "project"-scoped servers (and
// for non-admins only when project.json is admin-confirmed), never bypassing
// "owner", "users", or "projects" restrictions.
func (a *App) gpuScopeFor(ctx context.Context, projectID, projectPath, actor string) (gpu.Scope, error) {
	ac, err := a.gpuAccessContext(ctx, projectID, actor)
	if err != nil {
		return gpu.Scope{}, err
	}
	eligibleSetup := a.eligibleSetupGPUServers(projectPath, actor, ac)
	configured := a.gpu().AllowedConfiguredServers(ac, eligibleSetup)
	allowOrgWorkers := !ac.AuthRequired || ac.IsOrgAdmin || ac.CanUseGPU
	workers := a.visibleComputeWorkerNamesFor(actor, allowOrgWorkers)
	registered := mergeUniqueServerNames(configured, workers)
	canSubmit := !ac.AuthRequired || ac.IsOrgAdmin || ac.CanUseGPU || len(registered) > 0
	return gpu.Scope{
		Registered:   registered,
		Admin:        ac.IsOrgAdmin,
		AuthRequired: ac.AuthRequired,
		CanSubmit:    canSubmit,
		CanSubmitSet: true,
	}, nil
}

// gpuScope is the GPU scope of project p for this request's viewer.
func (c *reqCtx) gpuScope(p *project.Project) (gpu.Scope, error) {
	projectID, projectPath := "", ""
	if p != nil {
		projectID, projectPath = p.ID(), p.Path
	}
	return c.app.gpuScopeFor(c.ctx, projectID, projectPath, c.actor())
}

// gpuDiscoverScope is the Setup discovery/verify scope of project p for this
// request's viewer: non-admins never enumerate hidden owner-only, other-project,
// or unconfirmed project-scoped servers.
func (c *reqCtx) gpuDiscoverScope(p *project.Project) (gpu.Scope, error) {
	projectID, projectPath := "", ""
	if p != nil {
		projectID, projectPath = p.ID(), p.Path
	}
	ac, err := c.app.gpuAccessContext(c.ctx, projectID, c.actor())
	if err != nil {
		return gpu.Scope{}, err
	}
	eligibleSetup := c.app.eligibleSetupGPUServers(projectPath, c.actor(), ac)
	discoverable := c.app.gpu().DiscoverableServers(ac, eligibleSetup)
	return gpu.Scope{
		Registered:   discoverable,
		Admin:        ac.IsOrgAdmin,
		AuthRequired: ac.AuthRequired,
	}, nil
}

// gpuScopeByID is gpuScope for a project id (an unknown id registers nothing).
func (c *reqCtx) gpuScopeByID(id string) (gpu.Scope, error) {
	p, err := c.projectByID(id)
	if err != nil {
		return gpu.Scope{}, err
	}
	return c.gpuScope(p)
}

// gpuQueueScope is the queue worker's and session brief's scope for (projectID, owner):
// enforces the exact same gpu_servers.yaml policy and personal worker scoping as HTTP.
func (a *App) gpuQueueScope(projectID, owner string) gpu.Scope {
	path := a.projectPathByID(context.Background(), projectID, owner)
	sc, err := a.gpuScopeFor(context.Background(), projectID, path, owner)
	if err != nil {
		return gpu.Scope{AuthRequired: a.Auth() != nil, CanSubmit: false, CanSubmitSet: true}
	}
	return sc
}

// projectPathByID is projectByID without a request: the org registry, then
// the projects folder; the demo project is the owner's own copy.
func (a *App) projectPathByID(ctx context.Context, id, owner string) string {
	id = pytext.Strip(id)
	if id == "" {
		return ""
	}
	if id == demoID {
		if owner == "" {
			owner = org.LocalUsername
		}
		return project.DemoUserPath(a.Root, owner)
	}
	if a.Org != nil {
		if row, ok, err := a.Org.ProjectRow(ctx, id); err == nil && ok {
			return row.Str("path")
		}
	}
	if a.Projects != nil {
		for _, s := range a.Projects.ListProjects() {
			if pyjson.Str(s.Value("id")) == id || pyjson.Str(s.Value("folder")) == id {
				return pyjson.Str(s.Value("path"))
			}
		}
	}
	return ""
}

// GPU exposes App.gpu.  *gpu.Service implements resources.GPUSource
// (Servers, LastProbe, QueueJobs; none of them probes, opens SSH or starts
// the queue worker); the Resources graph reads it (routes_resources.go).
func (a *App) GPU() *gpu.Service { return a.gpu() }

// StartGPUQueue is serve()'s app.gpu.start_configured_queue().
func (a *App) StartGPUQueue() bool { return a.gpu().StartConfiguredQueue() }

// replayGPUTick runs one queue tick before a request that carries
// X-Replay-GpuTick (ARK_REPLAY_CLOCK=1 only; replayclock.py does the same).
func (a *App) replayGPUTick() {
	if q := a.gpu().QueueIfStarted(); q != nil {
		q.Tick() //nolint:errcheck // like the worker loop
	}
}

// gpuHandlers is the GPU/Queue handler package bound to this server.
func (c *reqCtx) gpuHandlers() gpuapi.Handlers {
	return gpuapi.Handlers{
		Svc:            c.app.gpu,
		Scope:          c.gpuScope,
		ScopeByID:      c.gpuScopeByID,
		IsAdmin:        c.gpuAdmin,
		IsProjectAdmin: c.gpuProjectAdmin,
		AuthRequired:   func() bool { return c.app.Auth() != nil },
		Wake:           func(_ api.Ctx, projectID, session string) gpu.Wake { return c.gpuWake(projectID, session) },
		PublicBaseURL:  c.publicOriginBaseURL,
	}
}

func (c *reqCtx) publicOriginBaseURL() string {
	if c == nil || c.r == nil {
		return ""
	}
	host := strings.TrimSpace(c.header("X-Forwarded-Host"))
	if host == "" {
		host = strings.TrimSpace(c.r.Host)
	}
	if host == "" {
		return ""
	}
	scheme := strings.ToLower(strings.TrimSpace(c.header("X-Forwarded-Proto")))
	if scheme != "http" && scheme != "https" {
		if c.r.TLS != nil {
			scheme = "https"
		} else {
			scheme = "http"
		}
	}
	return scheme + "://" + host
}
