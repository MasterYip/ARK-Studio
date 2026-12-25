// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Package gpu is the HTTP side of the GPU service: /api/gpu/*, the agent and
// task-agent GPU job routes (a port of the matching branches of
// arkstudio/server.py over internal/gpu, the port of gpu_probe.py and
// vendor/gpu_server_probe).  internal/server registers it (router.go).
package gpu

import (
	"errors"
	"regexp"
	"strings"

	"arkstudio/go/internal/api"
	"arkstudio/go/internal/compat/pyjson"
	gpudom "arkstudio/go/internal/gpu"
	"arkstudio/go/internal/platform/pyerr"
	"arkstudio/go/internal/project"
	"arkstudio/go/internal/sessions"
)

// Handlers answers the GPU routes for one server.
type Handlers struct {
	// Svc is App.gpu (one GpuService per server).
	Svc func() *gpudom.Service
	// Scope is the GPU server scope of project p for this request's viewer
	// (T-0018: the servers p's setup registers; connection details only for
	// the server admin/owner or local mode).  nil: unscoped (unit tests).
	Scope func(p *project.Project) (gpudom.Scope, error)
	// ScopeByID is Scope for a project id (task-agent jobs name their
	// project); nil: unscoped.
	ScopeByID func(projectID string) (gpudom.Scope, error)
	// Wake is whom a job queued by this request wakes when it ends (the
	// requesting ARK session or agent; gpu/wake.go).  session is the body's
	// "session".  nil: nobody.
	Wake func(c api.Ctx, projectID, session string) gpudom.Wake
	// IsAdmin reports whether the viewer is an org admin or local single-user
	// owner (required for admin GPU config read/write endpoints).
	IsAdmin func() (bool, error)
	// IsProjectAdmin reports whether the viewer is an org owner/admin, local
	// single-user owner, or explicit admin of project p (allowed to manage
	// other members' GPU jobs and view their logs).
	IsProjectAdmin func(p *project.Project) (bool, error)
	// AuthRequired reports whether multi-user auth mode is enabled.
	AuthRequired func() bool
	// PublicBaseURL optionally returns the externally reachable base URL
	// (e.g. "https://ark.example.com:8443") for constructing callback_url.
	PublicBaseURL func() string
}

func (h Handlers) authRequired() bool {
	return h.AuthRequired != nil && h.AuthRequired()
}

func (h Handlers) isJobManager(c api.Ctx, p *project.Project) (bool, error) {
	if h.IsAdmin != nil {
		ok, err := h.IsAdmin()
		if err != nil || ok {
			return ok, err
		}
	}
	if h.IsProjectAdmin != nil {
		ok, err := h.IsProjectAdmin(p)
		if err != nil || ok {
			return ok, err
		}
	}
	if h.IsAdmin == nil && h.IsProjectAdmin == nil {
		if _, err := c.Require("admin"); err == nil {
			return true, nil
		}
	}
	return false, nil
}

func jobOwnedBy(job *pyjson.Object, actor string) bool {
	if job == nil {
		return false
	}
	a := strings.ToLower(strings.TrimSpace(actor))
	o := strings.ToLower(strings.TrimSpace(api.StrOr(job.Value("owner"))))
	return a != "" && o != "" && a == o
}

func (h Handlers) requireJobOwnerOrAdmin(c api.Ctx, p *project.Project, job *pyjson.Object, action string) error {
	mgr, err := h.isJobManager(c, p)
	if err != nil {
		return err
	}
	if mgr || jobOwnedBy(job, c.Actor()) {
		return nil
	}
	return api.Err(403, "Only the job owner or a project/organization admin can "+action+".", "FORBIDDEN")
}

func redactForeignJob(job *pyjson.Object) *pyjson.Object {
	if job == nil {
		return nil
	}
	out := job.Copy()
	out.Set("command", "")
	out.Set("work_dir", "")
	out.Set("env", pyjson.NewObject())
	out.Set("log", "")
	out.Set("log_tail", "")
	out.Set("log_path", "")
	out.Set("redacted", true)
	return out
}

func (h Handlers) redactJobForViewer(c api.Ctx, p *project.Project, job *pyjson.Object) (*pyjson.Object, error) {
	mgr, err := h.isJobManager(c, p)
	if err != nil {
		return nil, err
	}
	if mgr || jobOwnedBy(job, c.Actor()) {
		return job, nil
	}
	return redactForeignJob(job), nil
}

func (h Handlers) redactJobsPayload(c api.Ctx, p *project.Project, payload *pyjson.Object) (*pyjson.Object, error) {
	if payload == nil {
		return nil, nil
	}
	mgr, err := h.isJobManager(c, p)
	if err != nil {
		return nil, err
	}
	if mgr {
		return payload, nil
	}
	raw, ok := payload.Value("jobs").([]any)
	if !ok || len(raw) == 0 {
		return payload, nil
	}
	actor := c.Actor()
	redacted := make([]any, len(raw))
	for i, item := range raw {
		if job, isObj := item.(*pyjson.Object); isObj && !jobOwnedBy(job, actor) {
			redacted[i] = redactForeignJob(job)
		} else {
			redacted[i] = item
		}
	}
	out := payload.Copy()
	out.Set("jobs", redacted)
	return out, nil
}

func (h Handlers) requireAdmin() error {
	if h.IsAdmin == nil {
		return api.Err(403, "GPU server configuration requires an admin.", "GPU_ADMIN_REQUIRED")
	}
	ok, err := h.IsAdmin()
	if err != nil {
		return err
	}
	if !ok {
		return api.Err(403, "GPU server configuration requires an admin.", "GPU_ADMIN_REQUIRED")
	}
	return nil
}

// scope is the read-permitted current project and its GPU scope.
func (h Handlers) scope(c api.Ctx, level string) (*project.Project, gpudom.Scope, error) {
	p, err := c.Require(level)
	if err != nil {
		return nil, gpudom.Scope{}, err
	}
	if h.Scope == nil {
		return p, gpudom.Unscoped(), nil
	}
	sc, err := h.Scope(p)
	return p, sc, err
}

var (
	reJob         = api.PyRe(`^/api/(?:gpu|queue)/jobs/([^/]+)$`, false)
	reLogs        = api.PyRe(`^/api/(?:gpu|queue)/jobs/([^/]+)/logs$`, false)
	reCancel      = api.PyRe(`^/api/(?:gpu|queue)/jobs/([^/]+)/cancel$`, false)
	reRetry       = api.PyRe(`^/api/(?:gpu|queue)/jobs/([^/]+)/retry$`, false)
	reTaskLogs    = api.PyRe(`^/api/task-agent/v1/(?:gpu|queue)/jobs/([^/]+)/logs$`, false)
	reTaskJob     = api.PyRe(`^/api/task-agent/v1/(?:gpu|queue)/jobs/([^/]+)$`, false)
	reTaskCancel  = api.PyRe(`^/api/task-agent/v1/(?:gpu|queue)/jobs/([^/]+)/cancel$`, false)
	reTaskRetry   = api.PyRe(`^/api/task-agent/v1/(?:gpu|queue)/jobs/([^/]+)/retry$`, false)
	reAgentJob    = api.PyRe(`^/api/agent/v1/(?:gpu|queue)/jobs/([^/]+)(/logs)?$`, false)
	reAgentCancel = api.PyRe(`^/api/agent/v1/(?:gpu|queue)/jobs/([^/]+)/cancel$`, false)
	reAgentRetry  = api.PyRe(`^/api/agent/v1/(?:gpu|queue)/jobs/([^/]+)/retry$`, false)
	reDigits      = regexp.MustCompile(`\A[0-9]+\z`)
)

// IsAgentJobPath reports a GET /api/agent/v1/(gpu|queue)/jobs/<id>[/logs] path.
func IsAgentJobPath(path string) bool {
	if path == "/api/agent/v1/gpu/jobs/watch" || path == "/api/agent/v1/queue/jobs/watch" {
		return false
	}
	return reAgentJob.MatchString(path)
}

// gpuErr maps the GPU package errors like do_GET / do_POST.
func Err(err error) error {
	var ge *gpudom.Error
	var qe *gpudom.QueueError
	var ve *gpudom.ValueError
	var ie *gpudom.InternalError
	var oe *gpudom.OverflowError
	var pe *gpudom.PythonError
	var re *gpudom.RecursionError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &ge):
		return api.Err(ge.Status, ge.Message, ge.Code)
	case errors.As(err, &qe):
		return api.Err(qe.Status, qe.Msg, gpudom.QueueErrorCode(qe, "queue_invalid"))
	case errors.As(err, &ve):
		return &pyerr.ValueError{Message: ve.Msg}
	case errors.As(err, &ie):
		return &pyerr.InternalError{Message: ie.Msg}
	case errors.As(err, &oe):
		return &pyerr.InternalError{Message: oe.Msg}
	case errors.As(err, &re):
		return &pyerr.InternalError{Message: re.Error()}
	case errors.As(err, &pe):
		if pe.Type == "ValueError" {
			return &pyerr.ValueError{Message: pe.Msg}
		}
		return &pyerr.InternalError{Message: pe.Msg}
	}
	return err
}

// gpuQueryInt is _gpu_query_int.
func queryInt(c api.Ctx, name string, def, low, high int64) (int64, error) {
	values, ok := c.Query()[name]
	if !ok {
		values = []string{itoa64(def)}
	}
	if len(values) != 1 || !reDigits.MatchString(values[0]) {
		return 0, api.Err(400, name+" must be an integer between "+itoa64(low)+" and "+itoa64(high), "")
	}
	n, ok := bigDigits(values[0])
	if !ok || n < low || n > high {
		return 0, api.Err(400, name+" must be between "+itoa64(low)+" and "+itoa64(high), "")
	}
	return n, nil
}

func itoa64(n int64) string { return pyjson.Str(n) }

// bigDigits parses ASCII digits; false when beyond int64 (then out of range).
func bigDigits(s string) (int64, bool) {
	s = strings.TrimLeft(s, "0")
	if len(s) > 18 {
		return 0, false
	}
	var n int64
	for i := 0; i < len(s); i++ {
		n = n*10 + int64(s[i]-'0')
	}
	return n, true
}

// gpuListQuery is _gpu_list_query.
func listQuery(c api.Ctx) (gpudom.ListFilters, error) {
	var f gpudom.ListFilters
	limit, err := queryInt(c, "limit", 100, 1, 500)
	if err != nil {
		return f, err
	}
	offset, err := queryInt(c, "offset", 0, 0, 1_000_000)
	if err != nil {
		return f, err
	}
	f.Limit, f.Offset = limit, offset
	for _, key := range []string{"name", "name_prefix", "since", "server", "group_id", "execution_mode", "provider"} {
		values, ok := c.Query()[key]
		if !ok {
			continue
		}
		if len(values) != 1 {
			return f, api.Err(400, key+" accepts one value", "")
		}
		switch key {
		case "name":
			f.Name = values[0]
		case "name_prefix":
			f.NamePrefix = values[0]
		case "since":
			f.Since = values[0]
		case "server":
			f.Server = values[0]
		case "group_id":
			f.GroupID = values[0]
		case "execution_mode":
			f.ExecutionMode = values[0]
		case "provider":
			f.Provider = values[0]
		}
	}
	if _, ok := c.Query()["status"]; ok {
		var parts []string
		for _, v := range api.QList(c.Query(), "status") {
			parts = append(parts, v.(string))
		}
		f.Status = strings.Join(parts, ",")
		if f.Status == "" {
			return f, api.Err(400, "status must contain at least one job state", "")
		}
	}
	if _, ok := c.Query()["ids"]; ok {
		f.HasIDs = true
		f.IDs = api.QList(c.Query(), "ids")
		if f.IDs == nil {
			f.IDs = []any{}
		}
	}
	return f, nil
}

// reply sends a service result: 200 with the object, or the mapped error.
func reply(c api.Ctx) func(*pyjson.Object, error) error {
	return func(out *pyjson.Object, err error) error {
		if err != nil {
			return Err(err)
		}
		c.OK(out)
		return nil
	}
}

// gpuGet answers GET /api/gpu/* (Handler._api_get).
func (h Handlers) Get(c api.Ctx, path string) (bool, error) {
	svc := h.Svc()
	switch path {
	case "/api/gpu/admin/servers":
		if err := h.requireAdmin(); err != nil {
			return true, err
		}
		return true, reply(c)(svc.AdminServersFor(h.authRequired()))
	case "/api/gpu/status", "/api/gpu/servers", "/api/gpu/queue", "/api/gpu/dashboard",
		"/api/queue/status", "/api/queue/dashboard":
		p, sc, err := h.scope(c, "read")
		if err != nil {
			return true, err
		}
		switch path {
		case "/api/gpu/status":
			return true, reply(c)(svc.StatusFor(sc))
		case "/api/gpu/servers":
			return true, reply(c)(svc.ServersFor(sc, p.ID()))
		case "/api/gpu/queue", "/api/queue/status":
			return true, reply(c)(svc.QueueStatusFor(sc))
		}
		out, err := svc.DashboardFor(sc, p.ID())
		if err != nil {
			return true, Err(err)
		}
		out, err = h.redactJobsPayload(c, p, out)
		if err != nil {
			return true, err
		}
		c.OK(out)
		return true, nil
	case "/api/gpu/jobs", "/api/queue/jobs":
		p, err := c.Require("read")
		if err != nil {
			return true, err
		}
		f, err := listQuery(c)
		if err != nil {
			return true, err
		}
		f.Project = p.ID()
		out, err := svc.QueueList(f)
		if err != nil {
			return true, Err(err)
		}
		out, err = h.redactJobsPayload(c, p, out)
		if err != nil {
			return true, err
		}
		c.OK(out)
		return true, nil
	}
	if m := reJob.FindStringSubmatch(path); m != nil {
		p, job, err := h.projectJobWithProject(c, m[1], "read")
		if err != nil {
			return true, err
		}
		job, err = h.redactJobForViewer(c, p, job)
		if err != nil {
			return true, err
		}
		c.OK(pyjson.NewObject("job", job))
		return true, nil
	}
	if m := reLogs.FindStringSubmatch(path); m != nil {
		p, job, err := h.projectJobWithProject(c, m[1], "read")
		if err != nil {
			return true, err
		}
		if err := h.requireJobOwnerOrAdmin(c, p, job, "view logs for another member's GPU job"); err != nil {
			return true, err
		}
		tail, err := queryInt(c, "tail", 200, 1, 500)
		if err != nil {
			return true, err
		}
		return true, reply(c)(svc.QueueLogs(m[1], tail))
	}
	return false, nil
}

// projectJobWithProject is Handler._project_gpu_job returning both project and job.
func (h Handlers) projectJobWithProject(c api.Ctx, id, permission string) (*project.Project, *pyjson.Object, error) {
	p, err := c.Require(permission)
	if err != nil {
		return nil, nil, err
	}
	job, err := h.Svc().QueueGet(id)
	if err != nil {
		return nil, nil, Err(err)
	}
	if pyjson.Str(orStrAny(job.Value("project"))) != p.ID() {
		return nil, nil, api.Err(404, "GPU job not found", "GPU_JOB_NOT_FOUND")
	}
	return p, job, nil
}

func orStrAny(v any) any {
	if !pyjson.Truthy(v) {
		return ""
	}
	return v
}

func withIdempotencyHeader(c api.Ctx, body *pyjson.Object) *pyjson.Object {
	hdr := strings.TrimSpace(c.Header("Idempotency-Key"))
	if hdr == "" {
		return body
	}
	if body != nil {
		if strings.TrimSpace(api.StrOr(body.Value("idempotency_key"))) != "" ||
			strings.TrimSpace(api.StrOr(body.Value("client_request_id"))) != "" {
			return body
		}
		out := body.Copy()
		out.Set("idempotency_key", hdr)
		return out
	}
	return pyjson.NewObject("idempotency_key", hdr)
}

// submitProjectGPUJob is Handler._submit_project_gpu_job.
func (h Handlers) submitProjectJob(c api.Ctx, body *pyjson.Object) error {
	body = withIdempotencyHeader(c, body)
	if body != nil && body.Has("steps") {
		return h.submitProjectWorkflow(c, body)
	}
	p, sc, err := h.scope(c, "write")
	if err != nil {
		return err
	}
	isExtWatchNoServer := gpudom.IsExternalWatchBody(body) &&
		(body == nil || strings.TrimSpace(api.StrOr(body.Value("server"))) == "")
	if !isExtWatchNoServer && !sc.MaySubmit() {
		return api.Err(403, "GPU job submission is not permitted for your account.", gpudom.CodeForbidden)
	}
	task := api.StrOr(body.Value("task"))
	if task == "" {
		task = api.StrOr(body.Value("task_ref"))
	}
	var wake gpudom.Wake
	if h.Wake != nil {
		wake = h.Wake(c, p.ID(), api.StrOr(body.Value("session")))
	}
	job, err := h.Svc().QueueSubmitWake(sc, body, c.Actor(), p.ID(), api.StrOr(body.Value("session")), task, wake)
	if err != nil {
		return Err(err)
	}
	resp := pyjson.NewObject("job", job)
	if pyjson.Truthy(job.Value("idempotent_replay")) {
		resp.Set("idempotent_replay", true)
	}
	if cbTok := api.StrOr(job.Value("callback_token")); cbTok != "" {
		cbPath := api.StrOr(job.Value("callback_path"))
		resp.Set("callback_token", cbTok)
		resp.Set("callback_path", cbPath)
		if h.PublicBaseURL != nil {
			if base := strings.TrimRight(strings.TrimSpace(h.PublicBaseURL()), "/"); base != "" {
				cbURL := base + cbPath
				job.Set("callback_url", cbURL)
				resp.Set("callback_url", cbURL)
			}
		}
	}
	c.OK(resp)
	return nil
}

func (h Handlers) submitExternalWatchJob(c api.Ctx, body *pyjson.Object) error {
	patched := pyjson.NewObject()
	if body != nil {
		patched = body.Copy()
	}
	patched.Set("execution_mode", gpudom.ExecutionModeExternalWatch)
	return h.submitProjectJob(c, patched)
}

// submitProjectWorkflow submits a multi-step DAG workflow for the current project.
func (h Handlers) submitProjectWorkflow(c api.Ctx, body *pyjson.Object) error {
	body = withIdempotencyHeader(c, body)
	p, sc, err := h.scope(c, "write")
	if err != nil {
		return err
	}
	if !sc.MaySubmit() {
		return api.Err(403, "GPU job submission is not permitted for your account.", gpudom.CodeForbidden)
	}
	task := api.StrOr(body.Value("task"))
	if task == "" {
		task = api.StrOr(body.Value("task_ref"))
	}
	var wake gpudom.Wake
	if h.Wake != nil {
		wake = h.Wake(c, p.ID(), api.StrOr(body.Value("session")))
	}
	out, err := h.Svc().QueueSubmitWorkflowWake(sc, body, c.Actor(), p.ID(), api.StrOr(body.Value("session")), task, wake)
	if err != nil {
		return Err(err)
	}
	c.OK(out)
	return nil
}

func (h Handlers) cancelProjectJob(c api.Ctx, id string, body *pyjson.Object) error {
	p, job, err := h.projectJobWithProject(c, id, "write")
	if err != nil {
		return err
	}
	if err := h.requireJobOwnerOrAdmin(c, p, job, "cancel another member's GPU job"); err != nil {
		return err
	}
	unwatchOnly := body != nil && pyjson.Truthy(body.Value("unwatch_only"))
	canceled, err := h.Svc().QueueCancelWithOptions(id, unwatchOnly)
	if err != nil {
		return Err(err)
	}
	c.OK(pyjson.NewObject("job", canceled))
	return nil
}

func (h Handlers) retryProjectJob(c api.Ctx, id string) error {
	p, job, err := h.projectJobWithProject(c, id, "write")
	if err != nil {
		return err
	}
	if err := h.requireJobOwnerOrAdmin(c, p, job, "retry another member's GPU job"); err != nil {
		return err
	}
	_, sc, err := h.scope(c, "write")
	if err != nil {
		return err
	}
	if !sc.MaySubmit() {
		return api.Err(403, "GPU job submission is not permitted for your account.", gpudom.CodeForbidden)
	}
	var wake gpudom.Wake
	if h.Wake != nil {
		wake = h.Wake(c, p.ID(), api.StrOr(job.Value("session")))
	}
	retried, err := h.Svc().QueueRetryWake(sc, id, wake)
	if err != nil {
		return Err(err)
	}
	c.OK(pyjson.NewObject("job", retried))
	return nil
}

// gpuPost answers POST /api/gpu/* (do_POST, after the JSON body).
func (h Handlers) Post(c api.Ctx, path string, body *pyjson.Object) (bool, error) {
	switch path {
	case "/api/gpu/servers/upsert":
		if err := h.requireAdmin(); err != nil {
			return true, err
		}
		return true, reply(c)(h.Svc().UpsertServer(body))
	case "/api/gpu/servers/toggle":
		if err := h.requireAdmin(); err != nil {
			return true, err
		}
		return true, reply(c)(h.Svc().ToggleServer(body))
	case "/api/gpu/jobs", "/api/queue/jobs":
		return true, h.submitProjectJob(c, body)
	case "/api/gpu/jobs/watch", "/api/queue/jobs/watch":
		return true, h.submitExternalWatchJob(c, body)
	case "/api/gpu/workflows", "/api/queue/workflows":
		return true, h.submitProjectWorkflow(c, body)
	case "/api/gpu/probe", "/api/gpu/dispatch/prepare":
		p, sc, err := h.scope(c, "read")
		if err != nil {
			return true, err
		}
		if path == "/api/gpu/probe" {
			return true, reply(c)(h.Svc().ProbeFor(sc, body, p.ID()))
		}
		return true, reply(c)(h.Svc().PrepareDispatchFor(sc, body))
	}
	if m := reCancel.FindStringSubmatch(path); m != nil {
		return true, h.cancelProjectJob(c, m[1], body)
	}
	if m := reRetry.FindStringSubmatch(path); m != nil {
		return true, h.retryProjectJob(c, m[1])
	}
	return false, nil
}

// agentGPUGet answers GET /api/agent/v1/(gpu|queue)/jobs[/<id>[/logs]].
func (h Handlers) AgentGet(c api.Ctx, path string, projectID string) error {
	if path == "/api/agent/v1/gpu/jobs" || path == "/api/agent/v1/queue/jobs" {
		p, err := c.Require("read")
		if err != nil {
			return err
		}
		f, err := listQuery(c)
		if err != nil {
			return err
		}
		f.Project = projectID
		out, err := h.Svc().QueueList(f)
		if err != nil {
			return Err(err)
		}
		out, err = h.redactJobsPayload(c, p, out)
		if err != nil {
			return err
		}
		c.OK(out)
		return nil
	}
	m := reAgentJob.FindStringSubmatch(path)
	p, job, err := h.projectJobWithProject(c, m[1], "read")
	if err != nil {
		return err
	}
	if m[2] == "" {
		job, err = h.redactJobForViewer(c, p, job)
		if err != nil {
			return err
		}
		c.OK(pyjson.NewObject("job", job))
		return nil
	}
	if err := h.requireJobOwnerOrAdmin(c, p, job, "view logs for another member's GPU job"); err != nil {
		return err
	}
	tail, err := queryInt(c, "tail", 200, 1, 500)
	if err != nil {
		return err
	}
	return reply(c)(h.Svc().QueueLogs(pyjson.Str(job.Value("id")), tail))
}

// agentGPUPost answers POST /api/agent/v1/(gpu|queue)/jobs, /jobs/watch, /workflows, .../cancel and .../retry.
func (h Handlers) AgentPost(c api.Ctx, path string, body *pyjson.Object) (bool, error) {
	if path == "/api/agent/v1/gpu/jobs" || path == "/api/agent/v1/queue/jobs" {
		return true, h.submitProjectJob(c, body)
	}
	if path == "/api/agent/v1/gpu/jobs/watch" || path == "/api/agent/v1/queue/jobs/watch" {
		return true, h.submitExternalWatchJob(c, body)
	}
	if path == "/api/agent/v1/gpu/workflows" || path == "/api/agent/v1/queue/workflows" {
		return true, h.submitProjectWorkflow(c, body)
	}
	if m := reAgentCancel.FindStringSubmatch(path); m != nil {
		return true, h.cancelProjectJob(c, m[1], body)
	}
	if m := reAgentRetry.FindStringSubmatch(path); m != nil {
		return true, h.retryProjectJob(c, m[1])
	}
	return false, nil
}

func taskRef(s *sessions.Session) string {
	ref, _ := s.Meta.Value("project").(*pyjson.Object)
	if ref == nil {
		return ""
	}
	return api.StrOr(ref.Value("id"))
}

// taskGPUJob is the queue_get plus project/session check of the task-agent routes.
func (h Handlers) taskJob(s *sessions.Session, id string) (*pyjson.Object, error) {
	job, err := h.Svc().QueueGet(id)
	if err != nil {
		return nil, Err(err)
	}
	if api.StrOr(job.Value("project")) != taskRef(s) || api.StrOr(job.Value("session")) != s.ID {
		return nil, api.Err(404, "GPU job not found", "GPU_JOB_NOT_FOUND")
	}
	return job, nil
}

// taskGPUGet answers GET /api/task-agent/v1/(gpu|queue)/... (false: unknown path).
func (h Handlers) TaskGet(c api.Ctx, path string, s *sessions.Session) (bool, error) {
	if path == "/api/task-agent/v1/gpu/jobs" || path == "/api/task-agent/v1/queue/jobs" {
		f, err := listQuery(c)
		if err != nil {
			return true, err
		}
		f.Owner, f.Project, f.Session = api.StrOr(s.Meta.Value("actor")), taskRef(s), s.ID
		return true, reply(c)(h.Svc().QueueList(f))
	}
	if m := reTaskLogs.FindStringSubmatch(path); m != nil {
		if _, err := h.taskJob(s, m[1]); err != nil {
			return true, err
		}
		tail, err := queryInt(c, "tail", 200, 1, 500)
		if err != nil {
			return true, err
		}
		return true, reply(c)(h.Svc().QueueLogs(m[1], tail))
	}
	if m := reTaskJob.FindStringSubmatch(path); m != nil {
		job, err := h.taskJob(s, m[1])
		if err != nil {
			return true, err
		}
		c.OK(pyjson.NewObject("job", job))
		return true, nil
	}
	return false, nil
}

// taskGPUPost is do_POST's task-agent GPU/queue block (before the same-origin
// check); handled false for other paths.
func (h Handlers) TaskPost(c api.Ctx, path string) (bool, error) {
	cancel := reTaskCancel.FindStringSubmatch(path)
	retry := reTaskRetry.FindStringSubmatch(path)
	if path != "/api/task-agent/v1/gpu/jobs" && path != "/api/task-agent/v1/gpu/workflows" &&
		path != "/api/task-agent/v1/queue/jobs" && path != "/api/task-agent/v1/queue/jobs/watch" &&
		path != "/api/task-agent/v1/queue/workflows" && cancel == nil && retry == nil {
		return false, nil
	}
	if _, err := c.RequireTaskAgent(); err != nil {
		return true, err
	}
	// A session's read token only reads (D-0043, 2026-11-28): it never
	// submits or cancels GPU jobs, whatever the session's access mode.
	// Full-access sessions use their write-scoped agent token on
	// /api/agent/v1/gpu/jobs (ARK-TASK.md says so).
	return true, api.Err(403, "A session read token cannot submit or cancel GPU jobs. Use the session's write token: "+
		"POST /api/agent/v1/gpu/jobs with Authorization: Bearer $ARK_AGENT_TOKEN and X-ARK-Project: $ARK_PROJECT "+
		"(full-access sessions only).", "GPU_WRITE_TOKEN_REQUIRED")
}
