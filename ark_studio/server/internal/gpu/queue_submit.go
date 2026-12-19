// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package gpu

// GPU job validation, single/workflow submission, listing, cancellation, and log retrieval (split from queue.go).

import (
	"context"
	"strconv"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
	"arkstudio/go/internal/platform/clock"
	"arkstudio/go/internal/rnd"
	"arkstudio/go/internal/sqlitedb"
)

type jobSpec struct {
	id, job, project, owner, session, task, command, workDir, server string
	env                                                              *pyjson.Object
	gpuCount, minFree, maxUtil, timeout                              int64
	cpuCores, minFreeRAM, maxCPUPct                                  int64
	executionMode, groupID, dependPolicy                             string
	backend, telemetryLevel                                          string
	dependsOn                                                        []any
	resourceSpec                                                     *pyjson.Object
	tags                                                             []any
	idempotencyKey, payloadHash                                      string
	explicitJobID, dedupeActiveName                                  bool
	maxRetries                                                       int64
}

func strField(body *pyjson.Object, keys ...string) string {
	for _, k := range keys {
		if v := body.Value(k); pyjson.Truthy(v) {
			return pyjson.Str(v)
		}
	}
	return ""
}

func getDefault(body *pyjson.Object, key string, def any) any {
	if v, ok := body.Get(key); ok {
		return v
	}
	return def
}

func validateResourceSpec(raw any) (*pyjson.Object, error) {
	if raw == nil || raw == "" {
		return pyjson.NewObject(), nil
	}
	obj, ok := raw.(*pyjson.Object)
	if !ok || obj == nil {
		return nil, qerr("resource_spec must be an object")
	}
	for _, k := range obj.Keys() {
		if cfgSecretField(k) {
			return nil, qerr("credential field " + pyjson.Repr(k) + " is not allowed in resource_spec")
		}
		if s, isStr := obj.Value(k).(string); isStr && cfgHasControl(s) {
			return nil, qerr("resource_spec." + k + " must not contain control characters")
		}
	}
	if len(pyjson.Dumps(obj)) > 8192 {
		return nil, qerr("resource_spec must be at most 8192 bytes")
	}
	return obj, nil
}

func validateDependsList(raw any) ([]string, error) {
	if raw == nil || raw == "" {
		return nil, nil
	}
	list, ok := raw.([]any)
	if !ok {
		return nil, qerr("depends_on must be a list of job IDs")
	}
	if len(list) > 32 {
		return nil, qerr("depends_on can have at most 32 entries")
	}
	out := make([]string, 0, len(list))
	seen := map[string]bool{}
	for _, item := range list {
		s, isStr := item.(string)
		if !isStr {
			return nil, qerr("depends_on entries must be strings")
		}
		s = pytext.Strip(s)
		if s == "" || !jobLabel(s, true) {
			return nil, qerr("invalid depends_on entry " + pyjson.Repr(s))
		}
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out, nil
}

func newJobID() string {
	b := rnd.Bytes("gpu", 16)
	b[6] = b[6]&0x0f | 0x40
	return "gpu_" + hexString(b)[:16]
}

func newWorkflowGroupID() string {
	b := rnd.Bytes("wf", 12)
	b[6] = b[6]&0x0f | 0x40
	return "wf_" + hexString(b)[:12]
}

// validate is GpuQueue._validate.
func (q *Queue) validate(body *pyjson.Object, cfg *pyjson.Object) (*jobSpec, error) {
	return q.validateStep(body, cfg, nil, "")
}

func (q *Queue) validateStep(body *pyjson.Object, cfg *pyjson.Object, symbolicSteps map[string]string, preID string) (*jobSpec, error) {
	queue := cfg.Value("queue").(*pyjson.Object)
	if !pyjson.Truthy(queue.Value("enabled")) {
		return nil, &QueueError{"GPU queue is disabled; set queue.enabled: true in the server list", 403}
	}
	command, err := DispatchCommand(body.Value("command"))
	if err != nil {
		return nil, qerr(err.Error())
	}
	workDir, err := DispatchWorkDir(body.Value("work_dir"))
	if err != nil {
		return nil, qerr(err.Error())
	}
	env, err := DispatchEnv(body.Value("env"))
	if err != nil {
		return nil, qerr(err.Error())
	}
	job := pytext.Strip(orStr(body.Value("job"), orStr(body.Value("step_id"), "ark-job")))
	project := pytext.Strip(orStr(body.Value("project"), "ark"))
	if !jobLabel(job, false) {
		return nil, qerr("job must be a short label using letters, digits, dot, dash or underscore")
	}
	if !jobLabel(project, false) {
		return nil, qerr("project must be a short label using letters, digits, dot, dash or underscore")
	}
	execMode := pytext.Lower(pytext.Strip(orStr(body.Value("execution_mode"), "managed")))
	if execMode != "managed" && execMode != "direct" {
		return nil, qerr("execution_mode must be 'managed' or 'direct'")
	}
	dependPolicy := pytext.Lower(pytext.Strip(orStr(body.Value("depend_policy"), "all_ok")))
	if dependPolicy != "all_ok" && dependPolicy != "all_done" {
		return nil, qerr("depend_policy must be 'all_ok' or 'all_done'")
	}
	groupID := pytext.Strip(strField(body, "group_id"))
	if groupID != "" && !jobLabel(groupID, true) {
		return nil, qerr("group_id must be a short label using letters, digits, dot, dash or underscore")
	}
	spec := &jobSpec{
		job: job, project: project, command: command, workDir: workDir, env: env,
		executionMode: execMode, dependPolicy: dependPolicy, groupID: groupID,
		backend: "ssh_gpu", telemetryLevel: "rich",
	}
	spec.server = pytext.Strip(strField(body, "server"))
	var pinnedServer *pyjson.Object
	if spec.server != "" {
		pinnedServer = findServer(cfg, spec.server)
		if pinnedServer == nil {
			return nil, qerr("unknown server " + pyjson.Repr(spec.server))
		}
		if ServerNoDispatch(pinnedServer) {
			return nil, &QueueError{
				Msg:    "server " + pyjson.Repr(spec.server) + " is marked no_dispatch and does not accept queued jobs",
				Status: 409,
			}
		}
		spec.backend = ServerBackend(pinnedServer)
		spec.telemetryLevel = q.backendFor(pinnedServer).TelemetryLevel(pinnedServer)
	}
	if execMode == "direct" && spec.telemetryLevel == "rich" {
		spec.telemetryLevel = "process"
	}
	defaultGPUs := int64(1)
	if execMode == "direct" || (pinnedServer != nil && !ServerHasGPU(pinnedServer)) {
		defaultGPUs = 0
	}
	rawGPUs := getDefault(body, "gpu_count", body.Value("gpus"))
	if spec.gpuCount, err = queueInt(rawGPUs, "gpu_count", 0, 8, defaultGPUs); err != nil {
		return nil, err
	}
	if spec.cpuCores, err = queueInt(body.Value("cpu_cores"), "cpu_cores", 0, 1024, 0); err != nil {
		return nil, err
	}
	if spec.minFreeRAM, err = queueInt(body.Value("min_free_ram_mb"), "min_free_ram_mb", 0, 4194304, 0); err != nil {
		return nil, err
	}
	if spec.maxCPUPct, err = queueInt(body.Value("max_cpu_pct"), "max_cpu_pct", 1, 100, 100); err != nil {
		return nil, err
	}
	claim := body.Value("min_free_memory_mb")
	if claim == nil {
		claim = getDefault(body, "gpu_memory_mb", body.Value("memory_mb"))
	}
	if spec.minFree, err = queueInt(claim, "min_free_memory_mb", 0, 1_000_000, intOr(queue.Value("min_free_memory_mb"), 1024)); err != nil {
		return nil, err
	}
	if spec.maxUtil, err = queueInt(body.Value("max_utilization_pct"), "max_utilization_pct", 0, 100,
		intOr(queue.Value("max_utilization_pct"), 10)); err != nil {
		return nil, err
	}
	if spec.timeout, err = queueInt(body.Value("timeout_minutes"), "timeout_minutes", 1, 1440,
		intOr(queue.Value("default_timeout_minutes"), 240)); err != nil {
		return nil, err
	}
	resSpec, err := validateResourceSpec(body.Value("resource_spec"))
	if err != nil {
		return nil, err
	}
	spec.resourceSpec = resSpec
	rawDeps, err := validateDependsList(body.Value("depends_on"))
	if err != nil {
		return nil, err
	}
	spec.dependsOn = make([]any, 0, len(rawDeps))
	var externalDeps []any
	for _, dep := range rawDeps {
		if symbolicSteps != nil {
			if resolved, ok := symbolicSteps[dep]; ok {
				spec.dependsOn = append(spec.dependsOn, resolved)
				continue
			}
		}
		if !validJobID(dep) {
			return nil, qerr("unknown dependency " + pyjson.Repr(dep))
		}
		spec.dependsOn = append(spec.dependsOn, dep)
		externalDeps = append(externalDeps, dep)
	}
	if len(externalDeps) > 0 {
		found, err := q.jobDepInfoMap(externalDeps)
		if err != nil {
			return nil, err
		}
		for _, dep := range externalDeps {
			id := pyjson.Str(dep)
			info, ok := found[id]
			if !ok || info.status == "" || info.project != spec.project {
				return nil, qerr("unknown dependency job " + pyjson.Repr(id))
			}
		}
	}
	tagsRaw := body.Value("tags")
	if !pyjson.Truthy(tagsRaw) {
		tagsRaw = []any{}
	}
	tags, ok := tagsRaw.([]any)
	if !ok {
		return nil, qerr("tags must be a list")
	}
	spec.tags = []any{}
	for _, tag := range tags {
		if s := pytext.Strip(pyjson.Str(tag)); s != "" && len(spec.tags) < 8 {
			spec.tags = append(spec.tags, s)
		}
	}
	idemKey, clientJobID, dedupeActive, maxRetries, err := parseSubmitIdempotencyFields(body)
	if err != nil {
		return nil, err
	}
	if preID != "" {
		spec.id = preID
	} else if clientJobID != "" {
		spec.id = clientJobID
		spec.explicitJobID = true
	} else {
		spec.id = newJobID()
	}
	spec.idempotencyKey = idemKey
	spec.dedupeActiveName = dedupeActive
	spec.maxRetries = maxRetries
	spec.owner = pytext.Prefix(pytext.Strip(strField(body, "owner")), 80)
	spec.session = pytext.Prefix(pytext.Strip(strField(body, "session")), 80)
	spec.task = pytext.Prefix(pytext.Strip(strField(body, "task", "task_ref")), 80)
	spec.payloadHash = jobPayloadHash(spec)
	return spec, nil
}

func hexString(b []byte) string {
	const digits = "0123456789abcdef"
	out := make([]byte, len(b)*2)
	for i, c := range b {
		out[2*i], out[2*i+1] = digits[c>>4], digits[c&15]
	}
	return string(out)
}

func orStr(v any, def string) string {
	if pyjson.Truthy(v) {
		return pyjson.Str(v)
	}
	return def
}

// intOr is int(value or def) for a validated config integer.
func intOr(v any, def int64) int64 {
	if n, ok := v.(int64); ok && n != 0 {
		return n
	}
	return def
}

func findServer(cfg *pyjson.Object, name any) *pyjson.Object {
	servers, _ := cfg.Value("servers").([]any)
	for _, s := range servers {
		if o := s.(*pyjson.Object); o.Value("name") == name {
			return o
		}
	}
	return nil
}

// Submit is GpuQueue.submit.
func (q *Queue) Submit(body *pyjson.Object, start bool) (*pyjson.Object, error) {
	return q.SubmitChecked(body, start, nil)
}

// SubmitChecked is Submit with check(config) run after validation (the
// project scope: Service.QueueSubmitFor).
func (q *Queue) SubmitChecked(body *pyjson.Object, start bool, check func(cfg *pyjson.Object) error) (*pyjson.Object, error) {
	return q.SubmitWake(body, start, check, Wake{})
}

const insertJobSQL = `INSERT INTO gpu_jobs
                (id,status,created_at,updated_at,server,gpu_indices,job,project,owner,
                 session,task,command,work_dir,env_json,timeout_minutes,gpu_count,
                 min_free_memory_mb,max_utilization_pct,tags_json,error,log,log_path,wake,notified,
                 cpu_cores,min_free_ram_mb,max_cpu_pct,execution_mode,group_id,
                 depends_on_json,depend_policy,backend,external_id,external_state,
                 telemetry_level,resource_spec_json,idempotency_key,payload_hash,max_retries)
                VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`

func insertJobArgs(job *jobSpec, now string, wake Wake) []any {
	return []any{
		job.id, "queued", now, now, job.server, "[]", job.job, job.project, job.owner, job.session, job.task,
		job.command, job.workDir, string(pyjson.Dumps(job.env)), job.timeout, job.gpuCount, job.minFree,
		job.maxUtil, string(pyjson.DumpsASCII(job.tags)), "", "", "", wake.encode(), boolInt(wake.IsZero()),
		job.cpuCores, job.minFreeRAM, job.maxCPUPct, job.executionMode, job.groupID,
		string(pyjson.DumpsASCII(job.dependsOn)), job.dependPolicy, job.backend, "", "",
		job.telemetryLevel, string(pyjson.Dumps(job.resourceSpec)),
		job.idempotencyKey, job.payloadHash, job.maxRetries,
	}
}

// SubmitWake is SubmitChecked that records whom to wake when the job ends
// (wake.go).  The body cannot set it.
func (q *Queue) SubmitWake(body *pyjson.Object, start bool, check func(cfg *pyjson.Object) error, wake Wake) (*pyjson.Object, error) {
	cfg, err := q.loadConfig()
	if err != nil {
		return nil, err
	}
	job, err := q.validate(body, cfg)
	if err != nil {
		return nil, err
	}
	if check != nil {
		if err := check(cfg); err != nil {
			return nil, err
		}
	}
	now := clock.UTCNow()
	out, _, err := q.insertJobIdempotent(job, now, wake)
	if err != nil {
		return nil, err
	}
	if start {
		q.Start()
	}
	return out, nil
}

// SubmitWorkflow validates an acyclic multi-step DAG workflow and inserts all
// steps atomically with a shared group_id.
func (q *Queue) SubmitWorkflow(body *pyjson.Object, start bool) (*pyjson.Object, error) {
	return q.SubmitWorkflowWake(body, start, nil, Wake{})
}

// SubmitWorkflowWake is SubmitWorkflow with project-scope check and wake metadata.
func (q *Queue) SubmitWorkflowWake(body *pyjson.Object, start bool, check func(cfg *pyjson.Object) error, wake Wake) (*pyjson.Object, error) {
	cfg, err := q.loadConfig()
	if err != nil {
		return nil, err
	}
	queue := cfg.Value("queue").(*pyjson.Object)
	if !pyjson.Truthy(queue.Value("enabled")) {
		return nil, &QueueError{"GPU queue is disabled; set queue.enabled: true in the server list", 403}
	}
	if body == nil {
		return nil, qerr("workflow payload is required")
	}
	stepsRaw, ok := body.Value("steps").([]any)
	if !ok || len(stepsRaw) == 0 {
		return nil, qerr("steps must be a non-empty list")
	}
	if len(stepsRaw) > 64 {
		return nil, qerr("workflow can have at most 64 steps")
	}
	wfIdemKey, err := parseIdempotencyKey(body)
	if err != nil {
		return nil, err
	}
	explicitGroupID := pytext.Strip(strField(body, "group_id"))
	groupID := explicitGroupID
	if groupID == "" {
		groupID = newWorkflowGroupID()
	} else if !jobLabel(groupID, true) {
		return nil, qerr("group_id must be a short label using letters, digits, dot, dash or underscore")
	}
	defaultOwner := pytext.Strip(strField(body, "owner"))
	defaultProject := pytext.Strip(orStr(body.Value("project"), "ark"))
	defaultSession := pytext.Strip(strField(body, "session"))
	defaultTask := pytext.Strip(strField(body, "task", "task_ref"))
	defaultWorkDir := body.Value("work_dir")
	defaultServer := body.Value("server")

	stepObjs := make([]*pyjson.Object, len(stepsRaw))
	stepIDs := make([]string, len(stepsRaw))
	preJobIDs := make([]string, len(stepsRaw))
	symbolicToJobID := map[string]string{}
	for i, raw := range stepsRaw {
		obj, ok := raw.(*pyjson.Object)
		if !ok || obj == nil {
			return nil, qerr("steps[" + strconv.Itoa(i+1) + "] must be an object")
		}
		stepID := pytext.Strip(strField(obj, "step_id"))
		if stepID == "" {
			stepID = "step-" + strconv.Itoa(i+1)
		}
		if !jobLabel(stepID, true) {
			return nil, qerr("step_id " + pyjson.Repr(stepID) + " must use letters, digits, dot, dash or underscore")
		}
		if _, dup := symbolicToJobID[stepID]; dup {
			return nil, qerr("duplicate step_id " + pyjson.Repr(stepID))
		}
		jid := newJobID()
		stepObjs[i] = obj
		stepIDs[i] = stepID
		preJobIDs[i] = jid
		symbolicToJobID[stepID] = jid
	}

	// Cycle detection (Kahn's algorithm) across intra-workflow depends_on edges.
	inDegree := map[string]int{}
	adj := map[string][]string{}
	rawStepDeps := make([][]string, len(stepObjs))
	for _, sid := range stepIDs {
		inDegree[sid] = 0
	}
	for i, obj := range stepObjs {
		sid := stepIDs[i]
		deps, err := validateDependsList(obj.Value("depends_on"))
		if err != nil {
			return nil, err
		}
		rawStepDeps[i] = deps
		for _, dep := range deps {
			if dep == sid {
				return nil, qerr("workflow contains a dependency cycle involving " + pyjson.Repr(sid))
			}
			if _, internal := symbolicToJobID[dep]; internal {
				adj[dep] = append(adj[dep], sid)
				inDegree[sid]++
			}
		}
	}
	var readyQueue []string
	for _, sid := range stepIDs {
		if inDegree[sid] == 0 {
			readyQueue = append(readyQueue, sid)
		}
	}
	visited := 0
	for len(readyQueue) > 0 {
		curr := readyQueue[0]
		readyQueue = readyQueue[1:]
		visited++
		for _, nxt := range adj[curr] {
			inDegree[nxt]--
			if inDegree[nxt] == 0 {
				readyQueue = append(readyQueue, nxt)
			}
		}
	}
	if visited != len(stepIDs) {
		return nil, qerr("workflow contains a dependency cycle")
	}

	specs := make([]*jobSpec, len(stepObjs))
	for i, rawObj := range stepObjs {
		stepCopy := rawObj.Copy()
		stepCopy.Set("owner", defaultOwner)
		stepCopy.Set("project", defaultProject)
		stepCopy.Set("session", defaultSession)
		if !stepCopy.Has("task") && !stepCopy.Has("task_ref") && defaultTask != "" {
			stepCopy.Set("task", defaultTask)
		}
		if !stepCopy.Has("work_dir") && defaultWorkDir != nil {
			stepCopy.Set("work_dir", defaultWorkDir)
		}
		if !stepCopy.Has("server") && defaultServer != nil {
			stepCopy.Set("server", defaultServer)
		}
		if !stepCopy.Has("job") {
			stepCopy.Set("job", stepIDs[i])
		}
		stepCopy.Set("group_id", groupID)
		spec, err := q.validateStep(stepCopy, cfg, symbolicToJobID, preJobIDs[i])
		if err != nil {
			return nil, err
		}
		specs[i] = spec
	}

	if check != nil {
		if err := check(cfg); err != nil {
			return nil, err
		}
	}

	now := clock.UTCNow()
	wfHash := workflowPayloadHash(explicitGroupID, specs, stepIDs, rawStepDeps)
	replayOut, replayed, err := q.insertWorkflowIdempotent(defaultProject, wfIdemKey, wfHash, specs, now, wake)
	if err != nil {
		return nil, err
	}
	if start {
		q.Start()
	}
	if replayed {
		return replayOut, nil
	}
	jobsOut := make([]any, 0, len(specs))
	jobObjs := make([]*pyjson.Object, 0, len(specs))
	for _, spec := range specs {
		j, err := q.Get(spec.id)
		if err != nil {
			return nil, err
		}
		jobObjs = append(jobObjs, j)
		jobsOut = append(jobsOut, j)
	}
	q.enrichWaitingOn(jobObjs)
	return pyjson.NewObject("ok", true, "group_id", groupID, "jobs", jobsOut), nil
}

// Get is GpuQueue.get.
func (q *Queue) Get(id string) (*pyjson.Object, error) {
	rows, err := q.query("SELECT * FROM gpu_jobs WHERE id=?", id)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, &QueueError{"GPU job not found", 404}
	}
	job := public(rows[0])
	q.enrichWaitingOn([]*pyjson.Object{job})
	return job, nil
}

// ListFilters are the keyword arguments of GpuQueue.list.
type ListFilters struct {
	Owner, Project, Session, Status, NamePrefix, Since, Server, Name, GroupID string
	Limit, Offset                                                             any
	IDs                                                                       []any
	HasIDs                                                                    bool
}

// List is GpuQueue.list.
func (q *Queue) List(f ListFilters) (*pyjson.Object, error) {
	if f.Limit == nil {
		f.Limit = int64(100)
	}
	if f.Offset == nil {
		f.Offset = int64(0)
	}
	limit, err := queueInt(f.Limit, "limit", 1, 500, 100)
	if err != nil {
		return nil, err
	}
	offset, err := queueInt(f.Offset, "offset", 0, 1_000_000, 0)
	if err != nil {
		return nil, err
	}
	var clauses []string
	var values []any
	for _, kv := range [][2]string{{"owner", f.Owner}, {"project", f.Project}, {"session", f.Session},
		{"server", f.Server}, {"job", f.Name}, {"group_id", f.GroupID}} {
		if kv[1] == "" {
			continue
		}
		if pytext.Len(kv[1]) > 256 || strings.ContainsFunc(kv[1], func(r rune) bool { return r < 32 }) {
			return nil, qerr("invalid " + kv[0] + " filter")
		}
		clauses = append(clauses, kv[0]+"=?")
		values = append(values, kv[1])
	}
	if f.Status != "" {
		var states []string
		seen := map[string]bool{}
		bad := false
		for _, part := range strings.Split(f.Status, ",") {
			if p := pytext.Strip(part); p != "" && !seen[p] {
				seen[p] = true
				states = append(states, p)
				bad = bad || !jobStatuses[p]
			}
		}
		if len(states) == 0 || bad {
			return nil, qerr("status must contain queued, starting, running, completed, errored or canceled")
		}
		clauses = append(clauses, "status IN ("+strings.TrimSuffix(strings.Repeat("?,", len(states)), ",")+")")
		for _, s := range states {
			values = append(values, s)
		}
	}
	if f.NamePrefix != "" {
		if !jobLabel(f.NamePrefix, true) {
			return nil, qerr("name_prefix must be 1 to 64 letters, digits, dots, dashes or underscores")
		}
		clauses = append(clauses, "job GLOB ?")
		values = append(values, f.NamePrefix+"*")
	}
	if f.Since != "" {
		stamp, ok := sinceStamp(f.Since)
		if !ok {
			return nil, qerr("since must be an ISO timestamp with a timezone")
		}
		clauses = append(clauses, "created_at>=?")
		values = append(values, stamp)
	}
	if f.HasIDs {
		if len(f.IDs) < 1 || len(f.IDs) > 500 {
			return nil, qerr("ids must contain 1 to 500 GPU job IDs")
		}
		for _, v := range f.IDs {
			s, isStr := v.(string)
			if !isStr || !validJobID(s) {
				return nil, qerr("ids must contain 1 to 500 GPU job IDs")
			}
		}
		clauses = append(clauses, "id IN ("+strings.TrimSuffix(strings.Repeat("?,", len(f.IDs)), ",")+")")
		values = append(values, f.IDs...)
	}
	where := ""
	if len(clauses) > 0 {
		where = " WHERE " + strings.Join(clauses, " AND ")
	}
	var total int64
	var rows []sqlitedb.Row
	ctx := context.Background()
	err = q.db.Read(ctx, func(tx sqlitedb.Querier) error {
		if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM gpu_jobs"+where, values...).Scan(&total); err != nil {
			return err
		}
		var err error
		rows, err = sqlitedb.Query(ctx, tx, "SELECT * FROM gpu_jobs"+where+" ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?",
			append(append([]any{}, values...), limit, offset)...)
		return err
	})
	if err != nil {
		return nil, err
	}
	jobs := make([]any, len(rows))
	jobObjs := make([]*pyjson.Object, len(rows))
	for i, r := range rows {
		j := public(r)
		jobObjs[i] = j
		jobs[i] = j
	}
	q.enrichWaitingOn(jobObjs)
	hasMore := offset+int64(len(rows)) < total
	var next any
	if hasMore {
		next = offset + int64(len(rows))
	}
	cfg, err := q.loadConfig()
	if err != nil {
		return nil, err
	}
	return pyjson.NewObject("jobs", jobs, "total", total, "count", int64(len(rows)), "limit", limit,
		"offset", offset, "has_more", hasMore, "next_offset", next,
		"queue_enabled", pyjson.Truthy(cfg.Value("queue").(*pyjson.Object).Value("enabled"))), nil
}

func validJobID(s string) bool {
	if !strings.HasPrefix(s, "gpu_") {
		return false
	}
	rest := s[4:]
	if len(rest) < 1 || len(rest) > 64 {
		return false
	}
	for i := 0; i < len(rest); i++ {
		c := rest[i]
		if !(c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_' || c == '-') {
			return false
		}
	}
	return true
}

func killCommand(pid int64) string {
	return killShellCommand(pid, "", "", killGraceDecisec)
}

func pidOf(job *pyjson.Object) (int64, bool) {
	pid, ok := job.Value("pid").(int64)
	return pid, ok && pid != 0
}

// Cancel is GpuQueue.cancel.
func (q *Queue) Cancel(id string) (*pyjson.Object, error) {
	return q.cancelJob(id)
}

// Logs is GpuQueue.logs.
func (q *Queue) Logs(id string, limit any) (*pyjson.Object, error) {
	n, err := queueInt(limit, "tail", 1, 500, 200)
	if err != nil {
		return nil, err
	}
	job, err := q.Get(id)
	if err != nil {
		return nil, err
	}
	logPath := pyjson.Str(orEmpty(job.Value("log_path")))
	cached := pyjson.NewObject("log", logTail(pyjson.Str(orDefault(job, "log", "")), int(n)), "path", logPath,
		"cached", true)
	if !pyjson.Truthy(job.Value("server")) {
		return cached, nil
	}
	cfg, err := q.loadConfig()
	if err != nil {
		return nil, err
	}
	server := findServer(cfg, job.Value("server"))
	if server == nil {
		return cached, nil
	}
	if out, err := q.backendFor(server).Logs(context.Background(), server, job, cfg, int(n)); err == nil && out != nil {
		return out, nil
	}
	return cached, nil
}
