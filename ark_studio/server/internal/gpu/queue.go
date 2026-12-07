package gpu

// queue.go is vendor/gpu_server_probe/queue.py: the opt-in bare-metal GPU
// job queue (SQLite file next to the server list, one placement worker).

import (
	"arkstudio/go/internal/platform/clock"
	"context"
	"errors"
	"math/big"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pyos"
	"arkstudio/go/internal/compat/pytext"
	"arkstudio/go/internal/rnd"
	"arkstudio/go/internal/sqlitedb"
)

var jobStatuses = map[string]bool{"queued": true, "starting": true, "running": true, "completed": true,
	"errored": true, "canceled": true}

const logTailMarker = "__ARK_QUEUE_LOG_TAIL_V1__"

// QueueError is queue.QueueError (a ValueError with an HTTP status).
type QueueError struct {
	Msg    string
	Status int
}

func (e *QueueError) Error() string { return e.Msg }

func qerr(msg string) error { return &QueueError{msg, 400} }

// logTail is queue._log_tail.
func logTail(value string, lines int) string {
	parts := pytext.SplitLines(value, false)
	if len(parts) > lines {
		parts = parts[len(parts)-lines:]
	}
	return lastRunes(strings.Join(parts, "\n"), 8192)
}

func lastRunes(s string, n int) string {
	if pytext.Len(s) <= n {
		return s
	}
	return pytext.SliceFrom(s, pytext.Len(s)-n)
}

// pyIntArg is int(value) for a decoded JSON value: (value, typeOrValueError, err).
func pyIntArg(value any) (*big.Int, bool, error) {
	switch x := value.(type) {
	case int64:
		return big.NewInt(x), true, nil
	case *big.Int:
		return x, true, nil
	case float64:
		n, err := floatToInt(x)
		if err != nil {
			if _, isValue := err.(*ValueError); isValue {
				return nil, false, nil
			}
			return nil, false, err
		}
		switch v := n.(type) {
		case int64:
			return big.NewInt(v), true, nil
		case *big.Int:
			return v, true, nil
		}
	case string:
		if n, err := pytext.Int(x); err == nil {
			return big.NewInt(n), true, nil
		}
		if b, ok := bigIntText(x); ok {
			return b, true, nil
		}
	}
	return nil, false, nil
}

// bigIntText accepts int() text beyond int64 (ASCII digits only).
func bigIntText(s string) (*big.Int, bool) {
	t := strings.ReplaceAll(pytext.Strip(s), "_", "")
	if t == "" {
		return nil, false
	}
	b, ok := new(big.Int).SetString(t, 10)
	return b, ok
}

// queueInt is queue._int.
func queueInt(value any, label string, low, high, def int64) (int64, error) {
	if value == nil || value == "" {
		return def, nil
	}
	if _, isBool := value.(bool); isBool {
		return 0, qerr(label + " must be an integer")
	}
	n, ok, err := pyIntArg(value)
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, qerr(label + " must be an integer")
	}
	if n.Cmp(big.NewInt(low)) < 0 || n.Cmp(big.NewInt(high)) > 0 {
		return 0, qerr(label + " must be between " + strconv.FormatInt(low, 10) + " and " + strconv.FormatInt(high, 10))
	}
	return n.Int64(), nil
}

// jobLabel is JOB_RE.match (full=false: "$" also before a final "\n") or
// JOB_RE.fullmatch.
func jobLabel(s string, full bool) bool {
	if !full && strings.HasSuffix(s, "\n") {
		s = s[:len(s)-1]
	}
	if len(s) < 1 || len(s) > 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '.' || c == '_' || c == '-') {
			return false
		}
	}
	return true
}

type pathMap struct {
	from, to string
	servers  []string
}

func pathMaps(queue *pyjson.Object) []pathMap {
	raw, _ := queue.Value("path_map").([]any)
	var out []pathMap
	for _, item := range raw {
		o, ok := item.(*pyjson.Object)
		if !ok {
			continue
		}
		m := pathMap{from: pyjson.Str(orEmpty(o.Value("from"))), to: pyjson.Str(orEmpty(o.Value("to")))}
		if list, ok := o.Value("servers").([]any); ok {
			for _, s := range list {
				m.servers = append(m.servers, pyjson.Str(s))
			}
		}
		out = append(out, m)
	}
	sort.SliceStable(out, func(i, j int) bool { return pytext.Len(out[i].from) > pytext.Len(out[j].from) })
	return out
}

func skipMap(m pathMap, serverName string) bool {
	if len(m.servers) == 0 || serverName == "" {
		return false
	}
	for _, s := range m.servers {
		if s == serverName {
			return false
		}
	}
	return true
}

// mapPath is queue._map_path.
func mapPath(path string, maps []pathMap, serverName string) string {
	if path == "" {
		return path
	}
	for _, m := range maps {
		if m.from == "" || skipMap(m, serverName) {
			continue
		}
		if path == m.from || strings.HasPrefix(path, m.from+"/") {
			return m.to + path[len(m.from):]
		}
	}
	return path
}

// mapText is queue._map_text.
func mapText(text string, maps []pathMap, serverName string) string {
	if text == "" {
		return text
	}
	for _, m := range maps {
		if skipMap(m, serverName) {
			continue
		}
		text = pyReplace(text, m.from, m.to)
	}
	return text
}

// pyReplace is str.replace (an empty old inserts between every code point).
func pyReplace(s, old, repl string) string {
	if old != "" {
		return strings.ReplaceAll(s, old, repl)
	}
	var b strings.Builder
	b.WriteString(repl)
	for _, r := range s {
		b.WriteRune(r)
		b.WriteString(repl)
	}
	return b.String()
}

// Queue is queue.GpuQueue.
type Queue struct {
	ConfigPath    string
	DBPath        string
	ProbeRunner   Runner
	CommandRunner func(server *pyjson.Object, command string, timeout int) CommandResult
	LocalRunner   func(ctx context.Context, command string, timeout int) CommandResult
	ExecRunner    func(ctx context.Context, name string, args []string, stdin []byte, timeout int) CommandResult
	ExecEnvRunner func(ctx context.Context, name string, args []string, stdin []byte, extraEnv []string, timeout int) CommandResult
	AdapterEnv    func() []string
	WorkerBridge  WorkerTunnelBridge
	mu            sync.Mutex
	tickMu        sync.Mutex
	db            *sqlitedb.DB
	stop          chan struct{}
	running       bool
	wg            sync.WaitGroup
	// allowed is the per-job server scope (project id, owner): the worker
	// places a job only on servers its project registers (T-0018, scope.go).
	// nil: every configured server.
	allowed func(projectID, owner string) Scope
	// OnFinished is told once about every job that reached a terminal state
	// (completed, errored, canceled) and names someone to wake (wake.go).
	// An error leaves the job to the next look.
	OnFinished func(job *pyjson.Object, wake Wake) error
	// onProbe, when attached by Service, feeds queue probe results back into
	// the shared per-server cache.
	onProbe  func(results []*pyjson.Object)
	notifyMu sync.Mutex
}

func (q *Queue) backendFor(server *pyjson.Object) Backend {
	deps := BackendDeps{
		AllocRunner:   q.ProbeRunner,
		LocalRunner:   q.LocalRunner,
		ExecRunner:    q.ExecRunner,
		ExecEnvRunner: q.ExecEnvRunner,
		AdapterEnv:    q.AdapterEnv,
		WorkerBridge:  q.WorkerBridge,
	}
	if q.CommandRunner != nil {
		cmdRun := q.CommandRunner
		deps.CommandRunner = func(_ context.Context, srv *pyjson.Object, command string, timeout int) CommandResult {
			return cmdRun(srv, command, timeout)
		}
	}
	return BackendFor(server, deps)
}

const queueDDL = `CREATE TABLE IF NOT EXISTS gpu_jobs (
                id TEXT PRIMARY KEY, status TEXT NOT NULL, created_at TEXT NOT NULL,
                updated_at TEXT NOT NULL, server TEXT, gpu_indices TEXT NOT NULL DEFAULT '[]',
                job TEXT NOT NULL, project TEXT NOT NULL, owner TEXT NOT NULL,
                session TEXT NOT NULL, task TEXT NOT NULL DEFAULT '', command TEXT NOT NULL, work_dir TEXT NOT NULL,
                env_json TEXT NOT NULL, timeout_minutes INTEGER NOT NULL,
                gpu_count INTEGER NOT NULL DEFAULT 1,
                min_free_memory_mb INTEGER NOT NULL DEFAULT 1024,
                max_utilization_pct INTEGER NOT NULL DEFAULT 10,
                tags_json TEXT NOT NULL DEFAULT '[]',
                pid INTEGER, exit_code INTEGER, error TEXT NOT NULL DEFAULT '',
                log TEXT NOT NULL DEFAULT '', log_path TEXT NOT NULL DEFAULT '',
                started_at TEXT, ended_at TEXT, wake TEXT NOT NULL DEFAULT '',
                notified INTEGER NOT NULL DEFAULT 1,
                cpu_cores INTEGER NOT NULL DEFAULT 0,
                min_free_ram_mb INTEGER NOT NULL DEFAULT 0,
                max_cpu_pct INTEGER NOT NULL DEFAULT 100,
                execution_mode TEXT NOT NULL DEFAULT 'managed',
                group_id TEXT NOT NULL DEFAULT '',
                depends_on_json TEXT NOT NULL DEFAULT '[]',
                depend_policy TEXT NOT NULL DEFAULT 'all_ok',
                backend TEXT NOT NULL DEFAULT 'ssh_gpu',
                external_id TEXT NOT NULL DEFAULT '',
                external_state TEXT NOT NULL DEFAULT '',
                telemetry_level TEXT NOT NULL DEFAULT 'rich',
                resource_spec_json TEXT NOT NULL DEFAULT '{}')`

// NewQueue is GpuQueue(config_path, environ=os.environ).
func NewQueue(configPath string) (*Queue, error) {
	configPath = pathStr(pyos.ExpandUser(configPath))
	dbPath := pytext.Strip(os.Getenv("ARK_GPU_QUEUE_DB"))
	if dbPath == "" {
		dbPath = configPath + ".queue.sqlite3"
	}
	q := &Queue{ConfigPath: configPath, DBPath: pathStr(pyos.ExpandUser(dbPath)),
		ProbeRunner: RunRemoteAllocation, CommandRunner: RunRemoteCommand}
	if err := q.ensureDB(); err != nil {
		return nil, err
	}
	return q, nil
}

func (q *Queue) ensureDB() error {
	if err := os.MkdirAll(filepath.Dir(q.DBPath), 0o755); err != nil {
		return err
	}
	db, err := sqlitedb.Open(q.DBPath, sqlitedb.Options{Journal: "DELETE", Readers: 2, BusyTimeoutMS: 15000})
	if err != nil {
		return err
	}
	q.db = db
	ctx := context.Background()
	return db.Write(ctx, func(tx sqlitedb.Querier) error {
		if _, err := tx.ExecContext(ctx, queueDDL); err != nil {
			return err
		}
		rows, err := sqlitedb.Query(ctx, tx, "PRAGMA table_info(gpu_jobs)")
		if err != nil {
			return err
		}
		existing := map[string]bool{}
		for _, r := range rows {
			existing[pyjson.Str(r.Vals[1])] = true
		}
		for _, col := range [][2]string{{"gpu_count", "INTEGER NOT NULL DEFAULT 1"},
			{"min_free_memory_mb", "INTEGER NOT NULL DEFAULT 1024"},
			{"max_utilization_pct", "INTEGER NOT NULL DEFAULT 10"},
			{"tags_json", "TEXT NOT NULL DEFAULT '[]'"}, {"task", "TEXT NOT NULL DEFAULT ''"},
			// wake.go: jobs from before the column are not announced (DEFAULT 1).
			{"wake", "TEXT NOT NULL DEFAULT ''"}, {"notified", "INTEGER NOT NULL DEFAULT 1"},
			// T-0353: unified compute queue (CPU, mixed constraints, direct mode, DAG, external schedulers).
			{"cpu_cores", "INTEGER NOT NULL DEFAULT 0"},
			{"min_free_ram_mb", "INTEGER NOT NULL DEFAULT 0"},
			{"max_cpu_pct", "INTEGER NOT NULL DEFAULT 100"},
			{"execution_mode", "TEXT NOT NULL DEFAULT 'managed'"},
			{"group_id", "TEXT NOT NULL DEFAULT ''"},
			{"depends_on_json", "TEXT NOT NULL DEFAULT '[]'"},
			{"depend_policy", "TEXT NOT NULL DEFAULT 'all_ok'"},
			{"backend", "TEXT NOT NULL DEFAULT 'ssh_gpu'"},
			{"external_id", "TEXT NOT NULL DEFAULT ''"},
			{"external_state", "TEXT NOT NULL DEFAULT ''"},
			{"telemetry_level", "TEXT NOT NULL DEFAULT 'rich'"},
			{"resource_spec_json", "TEXT NOT NULL DEFAULT '{}'"}} {
			if !existing[col[0]] {
				if _, err := tx.ExecContext(ctx, "ALTER TABLE gpu_jobs ADD COLUMN "+col[0]+" "+col[1]); err != nil {
					return err
				}
			}
		}
		for _, ddl := range []string{
			"CREATE INDEX IF NOT EXISTS gpu_jobs_status ON gpu_jobs(status, created_at)",
			"CREATE INDEX IF NOT EXISTS gpu_jobs_project_created ON gpu_jobs(project, created_at DESC, id DESC)",
			"CREATE INDEX IF NOT EXISTS gpu_jobs_project_status ON gpu_jobs(project, status, created_at DESC, id DESC)",
			"CREATE INDEX IF NOT EXISTS gpu_jobs_project_name ON gpu_jobs(project, job, created_at DESC, id DESC)",
			"CREATE INDEX IF NOT EXISTS gpu_jobs_group ON gpu_jobs(group_id, created_at)",
		} {
			if _, err := tx.ExecContext(ctx, ddl); err != nil {
				return err
			}
		}
		return nil
	}, nil)
}

func (q *Queue) query(sql string, args ...any) ([]sqlitedb.Row, error) {
	var rows []sqlitedb.Row
	err := q.db.Read(context.Background(), func(tx sqlitedb.Querier) error {
		var err error
		rows, err = sqlitedb.Query(context.Background(), tx, sql, args...)
		return err
	})
	return rows, err
}

func (q *Queue) exec(sql string, args ...any) error {
	ctx := context.Background()
	return q.db.Write(ctx, func(tx sqlitedb.Querier) error {
		_, err := tx.ExecContext(ctx, sql, args...)
		return err
	}, nil)
}

// public is GpuQueue._public.
func public(row sqlitedb.Row) *pyjson.Object {
	data := pyjson.NewObject()
	for i, col := range row.Cols {
		data.Set(col, row.Vals[i])
	}
	loadsOr := func(key, def string) any {
		text := pyjson.Str(data.Value(key))
		if !pyjson.Truthy(data.Value(key)) {
			text = def
		}
		v, err := pyjson.Loads(text)
		if err != nil {
			v, _ = pyjson.Loads(def)
		}
		return v
	}
	data.Set("gpu_indices", loadsOr("gpu_indices", "[]"))
	data.Set("env", loadsOr("env_json", "{}"))
	data.Set("tags", loadsOr("tags_json", "[]"))
	data.Set("depends_on", loadsOr("depends_on_json", "[]"))
	data.Set("resource_spec", loadsOr("resource_spec_json", "{}"))
	data.Set("waiting_on", []any{})
	data.Delete("env_json")
	data.Delete("tags_json")
	data.Delete("depends_on_json")
	data.Delete("resource_spec_json")
	data.Delete("wake") // wake.go: server-side routing, not part of the job
	data.Delete("notified")
	data.Set("name", orDefault(data, "job", ""))
	data.Set("log_tail", logTail(pyjson.Str(orDefault(data, "log", "")), 20))
	if code := data.Value("exit_code"); code != nil && code != int64(0) && !pyjson.Truthy(data.Value("error")) {
		data.Set("error", "remote process exited with code "+pyjson.Str(code))
	}
	return data
}

func (q *Queue) enrichWaitingOn(jobs []*pyjson.Object) {
	depIDs := map[string]bool{}
	for _, j := range jobs {
		if j.Value("status") != "queued" {
			continue
		}
		deps, _ := j.Value("depends_on").([]any)
		for _, d := range deps {
			if s := pyjson.Str(d); s != "" {
				depIDs[s] = true
			}
		}
	}
	if len(depIDs) == 0 {
		return
	}
	ids := make([]any, 0, len(depIDs))
	for id := range depIDs {
		ids = append(ids, id)
	}
	statuses, err := q.jobStatusMap(ids)
	if err != nil {
		return
	}
	for _, j := range jobs {
		if j.Value("status") != "queued" {
			continue
		}
		deps, _ := j.Value("depends_on").([]any)
		if len(deps) == 0 {
			continue
		}
		waiting := []any{}
		for _, d := range deps {
			id := pyjson.Str(d)
			st := statuses[id]
			if st == "" || st == "queued" || st == "starting" || st == "running" {
				waiting = append(waiting, id)
			}
		}
		j.Set("waiting_on", waiting)
	}
}

type jobDepInfo struct {
	status  string
	project string
}

func (q *Queue) jobDepInfoMap(ids []any) (map[string]jobDepInfo, error) {
	out := map[string]jobDepInfo{}
	if len(ids) == 0 {
		return out, nil
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	rows, err := q.query("SELECT id, status, project FROM gpu_jobs WHERE id IN ("+placeholders+")", ids...)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		out[pyjson.Str(r.Get("id"))] = jobDepInfo{
			status:  pyjson.Str(r.Get("status")),
			project: pyjson.Str(orEmpty(r.Get("project"))),
		}
	}
	return out, nil
}

func (q *Queue) jobStatusMap(ids []any) (map[string]string, error) {
	out := map[string]string{}
	if len(ids) == 0 {
		return out, nil
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	rows, err := q.query("SELECT id, status FROM gpu_jobs WHERE id IN ("+placeholders+")", ids...)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		out[pyjson.Str(r.Get("id"))] = pyjson.Str(r.Get("status"))
	}
	return out, nil
}

func orDefault(o *pyjson.Object, key string, def any) any {
	if v, ok := o.Get(key); ok {
		return v
	}
	return def
}

// Start is GpuQueue.start: the worker loop.
func (q *Queue) Start() {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.running {
		return
	}
	q.running = true
	q.stop = make(chan struct{})
	q.wg.Add(1)
	go q.loop(q.stop)
}

// Close is GpuQueue.close.
func (q *Queue) Close() {
	q.mu.Lock()
	stop := q.stop
	running := q.running
	q.running = false
	q.mu.Unlock()
	if running {
		close(stop)
		done := make(chan struct{})
		go func() { q.wg.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
		}
	}
}

func (q *Queue) loop(stop chan struct{}) {
	defer q.wg.Done()
	for {
		select {
		case <-stop:
			return
		default:
		}
		q.Tick() //nolint:errcheck // a queue failure must not kill ARK
		interval := int64(5)
		if cfg, err := q.loadConfig(); err == nil {
			if n, ok := cfg.Value("queue").(*pyjson.Object).Value("poll_seconds").(int64); ok {
				interval = n
			}
		}
		select {
		case <-stop:
			return
		case <-time.After(time.Duration(max(1, interval)) * time.Second):
		}
	}
}

func (q *Queue) loadConfig() (*pyjson.Object, error) {
	cfg, err := LoadConfig(q.ConfigPath)
	if err != nil {
		var ce *ConfigError
		if errors.As(err, &ce) {
			if ce.NotFound && q.WorkerBridge != nil {
				if merged, ok := mergeWorkerNodesIntoConfig(nil, q.WorkerBridge); ok {
					return merged, nil
				}
			}
			return nil, &QueueError{"GPU queue config is invalid: " + ce.Error(), 422}
		}
		return nil, err
	}
	if q.WorkerBridge != nil {
		cfg, _ = mergeWorkerNodesIntoConfig(cfg, q.WorkerBridge)
	}
	return cfg, nil
}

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
	if preID != "" {
		spec.id = preID
	} else {
		spec.id = newJobID()
	}
	spec.owner = pytext.Prefix(pytext.Strip(strField(body, "owner")), 80)
	spec.session = pytext.Prefix(pytext.Strip(strField(body, "session")), 80)
	spec.task = pytext.Prefix(pytext.Strip(strField(body, "task", "task_ref")), 80)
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
                 telemetry_level,resource_spec_json)
                VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`

func insertJobArgs(job *jobSpec, now string, wake Wake) []any {
	return []any{
		job.id, "queued", now, now, job.server, "[]", job.job, job.project, job.owner, job.session, job.task,
		job.command, job.workDir, string(pyjson.Dumps(job.env)), job.timeout, job.gpuCount, job.minFree,
		job.maxUtil, string(pyjson.DumpsASCII(job.tags)), "", "", "", wake.encode(), boolInt(wake.IsZero()),
		job.cpuCores, job.minFreeRAM, job.maxCPUPct, job.executionMode, job.groupID,
		string(pyjson.DumpsASCII(job.dependsOn)), job.dependPolicy, job.backend, "", "",
		job.telemetryLevel, string(pyjson.Dumps(job.resourceSpec)),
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
	err = q.exec(insertJobSQL, insertJobArgs(job, now, wake)...)
	if err != nil {
		return nil, err
	}
	if start {
		q.Start()
	}
	return q.Get(job.id)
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
	groupID := pytext.Strip(strField(body, "group_id"))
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
	for _, sid := range stepIDs {
		inDegree[sid] = 0
	}
	for i, obj := range stepObjs {
		sid := stepIDs[i]
		deps, err := validateDependsList(obj.Value("depends_on"))
		if err != nil {
			return nil, err
		}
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
	ctx := context.Background()
	err = q.db.Write(ctx, func(tx sqlitedb.Querier) error {
		for _, spec := range specs {
			if _, err := tx.ExecContext(ctx, insertJobSQL, insertJobArgs(spec, now, wake)...); err != nil {
				return err
			}
		}
		return nil
	}, nil)
	if err != nil {
		return nil, err
	}
	if start {
		q.Start()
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
	p := strconv.FormatInt(pid, 10)
	return "kill -TERM -" + p + " 2>/dev/null || kill -TERM " + p + " 2>/dev/null || true"
}

func pidOf(job *pyjson.Object) (int64, bool) {
	pid, ok := job.Value("pid").(int64)
	return pid, ok && pid != 0
}

// Cancel is GpuQueue.cancel.
func (q *Queue) Cancel(id string) (*pyjson.Object, error) {
	job, err := q.Get(id)
	if err != nil {
		return nil, err
	}
	switch job.Value("status") {
	case "completed", "errored", "canceled":
		return job, nil
	}
	cfg, err := q.loadConfig()
	if err != nil {
		return nil, err
	}
	if server := findServer(cfg, job.Value("server")); server != nil {
		_ = q.backendFor(server).Cancel(context.Background(), server, job, cfg)
	}
	now := clock.UTCNow()
	if err := q.exec("UPDATE gpu_jobs SET status='canceled', updated_at=?, ended_at=?, error=? WHERE id=?",
		now, now, "canceled by user", id); err != nil {
		return nil, err
	}
	q.NotifyFinished()
	return q.Get(id)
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

type gpuKey struct {
	server string
	index  int64
}

func indicesOf(raw any) []int64 {
	text := pyjson.Str(raw)
	if !pyjson.Truthy(raw) {
		text = "[]"
	}
	v, err := pyjson.Loads(text)
	if err != nil {
		return nil
	}
	list, _ := v.([]any)
	var out []int64
	for _, item := range list {
		switch x := item.(type) {
		case int64:
			out = append(out, x)
		case float64:
			out = append(out, int64(x))
		}
	}
	return out
}

func (q *Queue) activeByGPU() (map[gpuKey]int64, error) {
	rows, err := q.query("SELECT server, gpu_indices FROM gpu_jobs WHERE status IN ('starting','running')")
	if err != nil {
		return nil, err
	}
	active := map[gpuKey]int64{}
	for _, r := range rows {
		for _, index := range indicesOf(r.Get("gpu_indices")) {
			active[gpuKey{pyjson.Str(orEmpty(r.Get("server"))), index}]++
		}
	}
	return active, nil
}

type jobGPU struct {
	server string
	index  int64
	job    string
}

func (q *Queue) reservedByGPU(results []*pyjson.Object) (map[gpuKey]int64, error) {
	observed := map[jobGPU]int64{}
	for _, result := range results {
		system, _ := result.Value("system").(*pyjson.Object)
		if system == nil {
			continue
		}
		procs, _ := system.Value("processes").([]any)
		for _, item := range procs {
			p := item.(*pyjson.Object)
			if !pyjson.Truthy(p.Value("job_id")) || p.Value("gpu_index") == nil {
				continue
			}
			mem, _ := p.Value("memory_mb").(int64)
			key := jobGPU{pyjson.Str(result.Value("server")), p.Value("gpu_index").(int64), pyjson.Str(p.Value("job_id"))}
			observed[key] += max(0, mem)
		}
	}
	rows, err := q.query("SELECT id, server, gpu_indices, min_free_memory_mb FROM gpu_jobs " +
		"WHERE status IN ('starting','running')")
	if err != nil {
		return nil, err
	}
	reserved := map[gpuKey]int64{}
	for _, r := range rows {
		for _, index := range indicesOf(r.Get("gpu_indices")) {
			key := gpuKey{pyjson.Str(orEmpty(r.Get("server"))), index}
			claim, _ := r.Get("min_free_memory_mb").(int64)
			reserved[key] += max(0, claim-observed[jobGPU{key.server, index, pyjson.Str(r.Get("id"))}])
		}
	}
	return reserved, nil
}

func (q *Queue) activeCPUAndReservedRAM() (map[string]int64, map[string]int64, error) {
	rows, err := q.query("SELECT server, status, gpu_count, min_free_ram_mb FROM gpu_jobs WHERE status IN ('starting','running')")
	if err != nil {
		return nil, nil, err
	}
	activeCPU := map[string]int64{}
	reservedRAM := map[string]int64{}
	for _, r := range rows {
		srv := pyjson.Str(orEmpty(r.Get("server")))
		if srv == "" {
			continue
		}
		if gc, _ := r.Get("gpu_count").(int64); gc == 0 {
			activeCPU[srv]++
		}
		if pyjson.Str(orEmpty(r.Get("status"))) == "starting" {
			if ram, _ := r.Get("min_free_ram_mb").(int64); ram > 0 {
				reservedRAM[srv] += ram
			}
		}
	}
	return activeCPU, reservedRAM, nil
}

func (q *Queue) probe(cfg *pyjson.Object) ([]*pyjson.Object, error) {
	servers, _ := cfg.Value("servers").([]any)
	var active []*pyjson.Object
	for _, item := range servers {
		server := item.(*pyjson.Object)
		if v, ok := server.Get("enabled"); ok && !pyjson.Truthy(v) {
			continue
		}
		active = append(active, server)
	}
	if len(active) == 0 {
		return nil, nil
	}
	results := make([]*pyjson.Object, len(active))
	errs := make([]error, len(active))
	slots := make(chan struct{}, min(maxParallelProbes, len(active)))
	var wg sync.WaitGroup
	for i, server := range active {
		wg.Add(1)
		go func(i int, server *pyjson.Object) {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			timeout, _ := server.Value("timeout_seconds").(int64)
			results[i], errs[i] = q.backendFor(server).ProbeForQueue(context.Background(), server, int(timeout))
		}(i, server)
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			return nil, err
		}
	}
	if q.onProbe != nil {
		q.onProbe(results)
	}
	return results, nil
}

type selection struct {
	server *pyjson.Object
	gpus   []*pyjson.Object
}

func tagsSubset(job []any, server *pyjson.Object) bool {
	have := map[string]bool{}
	if list, ok := server.Value("tags").([]any); ok {
		for _, t := range list {
			have[pyjson.Str(t)] = true
		}
	}
	for _, t := range job {
		if !have[pyjson.Str(t)] {
			return false
		}
	}
	return true
}

func hostCPURAMMetrics(result *pyjson.Object) (cores int64, hasCores bool, cpuPct float64, hasCPU bool, availRAM float64, hasRAM bool) {
	sys, _ := result.Value("system").(*pyjson.Object)
	if sys == nil {
		return
	}
	if c, ok := sys.Value("cores").(int64); ok && c > 0 {
		cores, hasCores = c, true
	}
	if v, ok := optFloat(sys.Value("cpu_percent")); ok {
		cpuPct, hasCPU = v, true
	} else if v, ok := optFloat(sys.Value("cpu_load_pct")); ok {
		cpuPct, hasCPU = v, true
	}
	if v, ok := optFloat(sys.Value("memory_available_mb")); ok {
		availRAM, hasRAM = v, true
	} else if v, ok := optFloat(sys.Value("memory_free_mb")); ok {
		availRAM, hasRAM = v, true
	}
	return
}

func hostSatisfiesCPURAM(job, queue, server, result *pyjson.Object, activeCPU, reservedRAM map[string]int64, enforceCPUJobCap bool) (bool, float64, float64) {
	name := pyjson.Str(server.Value("name"))
	if enforceCPUJobCap {
		if capJobs := QueueMaxCPUJobsPerHost(queue); capJobs > 0 && activeCPU[name] >= capJobs {
			return false, 0, 0
		}
	}
	needCores, _ := job.Value("cpu_cores").(int64)
	needRAM, _ := job.Value("min_free_ram_mb").(int64)
	maxCPUPct, okMax := job.Value("max_cpu_pct").(int64)
	if !okMax || maxCPUPct <= 0 {
		maxCPUPct = 100
	}
	cores, hasCores, cpuPct, hasCPU, availRAM, hasRAM := hostCPURAMMetrics(result)
	freeRAM := availRAM - float64(reservedRAM[name])
	if freeRAM < 0 {
		freeRAM = 0
	}
	if needCores > 0 && (!hasCores || cores < needCores) {
		return false, 0, 0
	}
	if needRAM > 0 && (!hasRAM || freeRAM < float64(needRAM)) {
		return false, 0, 0
	}
	if maxCPUPct < 100 && (!hasCPU || cpuPct > float64(maxCPUPct)) {
		return false, 0, 0
	}
	if !hasCPU {
		cpuPct = 0
	}
	return true, cpuPct, freeRAM
}

func isExternalBackend(server *pyjson.Object) bool {
	b := ServerBackend(server)
	return b == "slurm" || b == "external_script"
}

// selectGPUs is GpuQueue._select (backward-compatible wrapper around selectPlacement).
func selectGPUs(job *pyjson.Object, cfg *pyjson.Object, results []*pyjson.Object, active, reserved map[gpuKey]int64) *selection {
	return selectPlacement(job, cfg, results, active, reserved, nil, nil)
}

// selectPlacement chooses the best server (and GPU indices when gpu_count > 0
// in managed mode) for a queued job, handling GPU, CPU (gpu_count == 0),
// GPU+CPU mixed constraints, direct execution mode, and external schedulers.
func selectPlacement(job *pyjson.Object, cfg *pyjson.Object, results []*pyjson.Object,
	active, reserved map[gpuKey]int64, activeCPU, reservedRAM map[string]int64) *selection {
	queue := cfg.Value("queue").(*pyjson.Object)
	claim, _ := job.Value("min_free_memory_mb").(int64)
	maxUtil, _ := job.Value("max_utilization_pct").(int64)
	count, _ := job.Value("gpu_count").(int64)
	execMode := pyjson.Str(orEmpty(job.Value("execution_mode")))
	if execMode == "" {
		execMode = "managed"
	}
	needCores, _ := job.Value("cpu_cores").(int64)
	needRAM, _ := job.Value("min_free_ram_mb").(int64)
	maxCPUPct, okMax := job.Value("max_cpu_pct").(int64)
	if !okMax || maxCPUPct <= 0 {
		maxCPUPct = 100
	}
	hasCPUConstraints := needCores > 0 || needRAM > 0 || maxCPUPct < 100
	jobServer := job.Value("server")
	jobTags, _ := job.Value("tags").([]any)

	var best *selection
	var bestScore tuple
	for _, result := range results {
		probeOK := pyjson.Truthy(result.Value("ok"))
		if !probeOK {
			// Direct mode without CPU/RAM constraints can still launch arbitrary commands
			// on a reachable host whose nvidia-smi probe failed (e.g. NVML permission denied).
			if execMode != "direct" || hasCPUConstraints {
				continue
			}
			errObj, _ := result.Value("error").(*pyjson.Object)
			errKind := ""
			if errObj != nil {
				errKind = pyjson.Str(orEmpty(errObj.Value("kind")))
			}
			if errKind == "unreachable" || errKind == "timeout" || errKind == "auth_failed" {
				continue
			}
		}
		if pyjson.Truthy(jobServer) && result.Value("server") != jobServer {
			continue
		}
		server := findServer(cfg, result.Value("server"))
		if server == nil {
			continue
		}
		if len(jobTags) > 0 && !tagsSubset(jobTags, server) {
			continue
		}
		name := pyjson.Str(server.Value("name"))

		// 1. External schedulers (slurm / external_script): scheduler handles
		// resource placement directly, no host VRAM/CPU probe checks required.
		if isExternalBackend(server) {
			score := tuple{int64(2), 0.0, 0.0, name}
			if best == nil || tupleLt(score, bestScore) {
				best, bestScore = &selection{server: server}, score
			}
			continue
		}

		// 2. Direct arbitrary command mode: bypass GPU VRAM/slot placement.
		if execMode == "direct" {
			cpuPct, freeRAM := 0.0, 0.0
			tier := int64(0)
			if !probeOK {
				tier = 1
			}
			if hasCPUConstraints {
				ok, cp, fr := hostSatisfiesCPURAM(job, queue, server, result, activeCPU, reservedRAM, false)
				if !ok {
					continue
				}
				cpuPct, freeRAM = cp, fr
			} else if probeOK {
				_, _, cp, _, ar, _ := hostCPURAMMetrics(result)
				cpuPct, freeRAM = cp, max(0.0, ar-float64(reservedRAM[name]))
			}
			score := tuple{tier, cpuPct, -freeRAM, name}
			if best == nil || tupleLt(score, bestScore) {
				best, bestScore = &selection{server: server}, score
			}
			continue
		}

		// 3. Managed CPU-only job (gpu_count == 0): rank by CPU load / free RAM.
		if count <= 0 {
			ok, cpuPct, freeRAM := hostSatisfiesCPURAM(job, queue, server, result, activeCPU, reservedRAM, true)
			if !ok {
				continue
			}
			// Prefer dedicated non-GPU hosts slightly only on tie? Rank primarily by lowest CPU load & highest free RAM.
			score := tuple{int64(0), cpuPct, -freeRAM, name}
			if best == nil || tupleLt(score, bestScore) {
				best, bestScore = &selection{server: server}, score
			}
			continue
		}

		// 4. Managed GPU or GPU+CPU mixed job (gpu_count > 0):
		if !ServerHasGPU(server) {
			continue
		}
		if hasCPUConstraints {
			ok, _, _ := hostSatisfiesCPURAM(job, queue, server, result, activeCPU, reservedRAM, false)
			if !ok {
				continue
			}
		}
		type cand struct {
			key tuple
			gpu *pyjson.Object
		}
		var candidates []cand
		gpus, _ := result.Value("gpus").([]any)
		for _, item := range gpus {
			gpu := item.(*pyjson.Object)
			index, _ := gpu.Value("index").(int64)
			free, freeOK := optFloat(gpu.Value("free_memory_mb"))
			util, utilOK := optFloat(gpu.Value("utilization_pct"))
			if !freeOK || !utilOK {
				continue
			}
			key := gpuKey{name, index}
			available := free - float64(reserved[key])
			if available < float64(claim) {
				continue
			}
			if util > float64(maxUtil) {
				continue
			}
			used := active[key]
			limit, _ := queue.Value("max_jobs_per_gpu").(int64)
			if limit != 0 && used >= limit {
				continue
			}
			if v, ok := queue.Get("allow_colocation"); ok && !pyjson.Truthy(v) && used != 0 {
				continue
			}
			candidates = append(candidates, cand{tuple{util, -available, index}, gpu})
		}
		pySort(candidates, func(c cand) tuple { return c.key })
		if int64(len(candidates)) < count {
			continue
		}
		selected := candidates[:count]
		worst := selected[0].key
		for _, c := range selected[1:] {
			if tupleLt(worst, c.key) { // max(): replace when item > max
				worst = c.key
			}
		}
		score := append(tuple{int64(0)}, append(append(tuple{}, worst...), name)...)
		if best == nil || tupleLt(score, bestScore) {
			out := make([]*pyjson.Object, len(selected))
			for i, c := range selected {
				out[i] = c.gpu
			}
			best, bestScore = &selection{server, out}, score
		}
	}
	return best
}

// script is GpuQueue._script (retained for unit tests).
func script(cfg, job *pyjson.Object, gpus []*pyjson.Object, serverName string) (string, string) {
	indices := make([]int, len(gpus))
	for i, g := range gpus {
		if n, ok := g.Value("index").(int64); ok {
			indices[i] = int(n)
		}
	}
	return buildJobScript(cfg, job, pyjson.NewObject("name", serverName), indices)
}

// launch is GpuQueue._launch, delegated through the server's Backend.
func (q *Queue) launch(job, server *pyjson.Object, gpus []*pyjson.Object, cfg *pyjson.Object) error {
	indices := make([]int, len(gpus))
	for i, g := range gpus {
		if n, ok := g.Value("index").(int64); ok {
			indices[i] = int(n)
		}
	}
	backend := q.backendFor(server)
	res, err := backend.Launch(context.Background(), server, job, cfg, indices)
	if err != nil {
		return err
	}
	now := clock.UTCNow()
	tl := res.TelemetryLevel
	if tl == "" {
		tl = backend.TelemetryLevel(server)
	}
	if pyjson.Str(orEmpty(job.Value("execution_mode"))) == "direct" && tl == "rich" {
		tl = "process"
	}
	if res.Status == "errored" {
		msg := res.Error
		if msg == "" {
			msg = "could not launch remote job"
		}
		return q.exec(`UPDATE gpu_jobs SET status='errored', updated_at=?, ended_at=?,
                              error=?, log_path=?, log=?, backend=?, telemetry_level=? WHERE id=?`,
			now, now, pytext.Prefix(msg, 500), res.LogPath, res.LogTail, backend.Kind(), tl, job.Value("id"))
	}
	status := res.Status
	if status == "" {
		status = "running"
	}
	var startedAt any
	if status == "running" {
		startedAt = now
	}
	var pidVal any
	if res.PID > 0 {
		pidVal = res.PID
	}
	return q.exec(`UPDATE gpu_jobs SET status=?, updated_at=?, pid=?, started_at=?,
                          log_path=?, backend=?, external_id=?, external_state=?, telemetry_level=? WHERE id=?`,
		status, now, pidVal, startedAt, res.LogPath, backend.Kind(), res.ExternalID, res.ExternalState, tl, job.Value("id"))
}

const startingStaleAfter = 90 * time.Second

// reapStarting reconciles stale status='starting' jobs (without external_id,
// e.g. left behind by a server restart during launch) whose updated_at is older
// than startingStaleAfter.
func (q *Queue) reapStarting(cfg *pyjson.Object) error {
	rows, err := q.query("SELECT * FROM gpu_jobs WHERE status='starting' AND external_id=''")
	if err != nil || len(rows) == 0 {
		return err
	}
	nowTime := clock.Now()
	for _, row := range rows {
		job := public(row)
		stamp := pyjson.Str(orEmpty(job.Value("updated_at")))
		if stamp == "" {
			stamp = pyjson.Str(orEmpty(job.Value("started_at")))
		}
		if stamp == "" {
			stamp = pyjson.Str(orEmpty(job.Value("created_at")))
		}
		if ts, ok := parseISO(stamp); ok && nowTime.Sub(ts) < startingStaleAfter {
			continue
		}
		now := clock.UTCNow()
		server := findServer(cfg, job.Value("server"))
		if server == nil {
			if err := q.exec(`UPDATE gpu_jobs SET status='errored', exit_code=-1, updated_at=?, ended_at=?, error=?
				WHERE id=? AND status='starting'`,
				now, now, "stale starting job: server not configured", job.Value("id")); err != nil {
				return err
			}
			continue
		}
		res, err := q.backendFor(server).Poll(context.Background(), server, job, cfg)
		if err != nil {
			return err
		}
		if res.Unknown {
			msg := "stale starting job: launch interrupted"
			if res.Error != "" {
				msg += " (" + res.Error + ")"
			}
			if err := q.exec(`UPDATE gpu_jobs SET status='errored', exit_code=-1, updated_at=?, ended_at=?, error=?
				WHERE id=? AND status='starting'`,
				now, now, pytext.Prefix(msg, 500), job.Value("id")); err != nil {
				return err
			}
			continue
		}
		if res.Status == "running" && res.PID > 0 {
			if err := q.exec(`UPDATE gpu_jobs SET status='running', pid=?, started_at=COALESCE(started_at, ?), updated_at=?, log_path=?
				WHERE id=? AND status='starting'`,
				res.PID, now, now, res.LogPath, job.Value("id")); err != nil {
				return err
			}
			continue
		}
		code := int64(-1)
		if res.ExitCode != nil {
			code = *res.ExitCode
		}
		status := res.Status
		if status != "completed" && status != "canceled" {
			status = "errored"
		}
		errText := res.Error
		if status == "errored" && errText == "" {
			errText = "stale starting job: remote process not found"
		}
		if err := q.exec(`UPDATE gpu_jobs SET status=?, exit_code=?, updated_at=?, ended_at=?, error=?, log=?, log_path=?
			WHERE id=? AND status='starting'`,
			status, code, now, now, pytext.Prefix(errText, 500), res.LogTail, res.LogPath, job.Value("id")); err != nil {
			return err
		}
	}
	return nil
}

// reap is GpuQueue._reap: polls all running jobs and all external-scheduler
// tracked jobs through their configured Backend.
func (q *Queue) reap(cfg *pyjson.Object) error {
	rows, err := q.query("SELECT * FROM gpu_jobs WHERE status='running' OR (external_id != '' AND status IN ('queued','starting','running'))")
	if err != nil {
		return err
	}
	for _, row := range rows {
		job := public(row)
		server := findServer(cfg, job.Value("server"))
		if server == nil {
			continue
		}
		extID := pyjson.Str(orEmpty(job.Value("external_id")))
		_, hasPID := pidOf(job)
		if extID == "" && !hasPID {
			continue
		}
		backend := q.backendFor(server)
		res, err := backend.Poll(context.Background(), server, job, cfg)
		if err != nil {
			return err
		}
		if res.Unknown {
			continue
		}
		now := clock.UTCNow()
		if res.Status == "queued" || res.Status == "starting" || res.Status == "running" {
			prevStatus := pyjson.Str(orEmpty(job.Value("status")))
			// Enforce wall-clock timeout only for jobs already running with started_at stamped.
			if res.Status == "running" && prevStatus == "running" {
				if started, ok := parseISO(pyjson.Str(orEmpty(job.Value("started_at")))); ok {
					elapsed := clock.Now().Sub(started).Seconds()
					timeout, _ := job.Value("timeout_minutes").(int64)
					if timeout > 0 && elapsed > float64(timeout*60) {
						_ = backend.Cancel(context.Background(), server, job, cfg)
						if err := q.exec(`UPDATE gpu_jobs SET status='errored', exit_code=-1, updated_at=?, ended_at=?,
							external_state=?, error=? WHERE id=? AND status IN ('queued','starting','running')`,
							now, now, res.ExternalState, "remote process exited with code -1", job.Value("id")); err != nil {
							return err
						}
						continue
					}
				}
			}
			prevExtState := pyjson.Str(orEmpty(job.Value("external_state")))
			needStartedAt := res.Status == "running" && !pyjson.Truthy(job.Value("started_at"))
			if res.Status != prevStatus || res.ExternalState != prevExtState || needStartedAt || (res.LogPath != "" && res.LogPath != pyjson.Str(orEmpty(job.Value("log_path")))) {
				var startedAt any
				if needStartedAt {
					startedAt = now
				}
				logPath := res.LogPath
				if logPath == "" {
					logPath = pyjson.Str(orEmpty(job.Value("log_path")))
				}
				if err := q.exec(`UPDATE gpu_jobs SET status=?, external_state=?, log_path=?,
					started_at=COALESCE(?, started_at), updated_at=? WHERE id=? AND status IN ('queued','starting','running')`,
					res.Status, res.ExternalState, logPath, startedAt, now, job.Value("id")); err != nil {
					return err
				}
			}
			continue
		}

		// Terminal state: completed, errored, canceled.
		code := int64(0)
		if res.ExitCode != nil {
			code = *res.ExitCode
		} else if res.Status == "errored" {
			code = -1
		}
		errText := res.Error
		if res.Status == "errored" && errText == "" {
			errText = "remote process exited with code " + strconv.FormatInt(code, 10)
			if res.LogTail != "" {
				lines := pytext.SplitLines(res.LogTail, false)
				errText += ": " + lines[len(lines)-1]
			}
		}
		logPath := res.LogPath
		if logPath == "" {
			logPath = pyjson.Str(orEmpty(job.Value("log_path")))
		}
		if err := q.exec(`UPDATE gpu_jobs SET status=?, exit_code=?, external_state=?, updated_at=?,
			ended_at=?, error=?, log=?, log_path=? WHERE id=? AND status IN ('queued','starting','running')`,
			res.Status, code, res.ExternalState, now, now, pytext.Prefix(errText, 500), res.LogTail, logPath, job.Value("id")); err != nil {
			return err
		}
	}
	return q.reapStarting(cfg)
}

// evaluateDependencies checks depends_on for queued jobs, auto-canceling
// downstream steps whose upstream failed (when depend_policy == "all_ok"), and
// returns the subset of jobs ready for placement in this tick.
func (q *Queue) evaluateDependencies(rows []sqlitedb.Row) ([]*pyjson.Object, error) {
	jobs := make([]*pyjson.Object, len(rows))
	depIDSet := map[string]bool{}
	for i, r := range rows {
		j := public(r)
		jobs[i] = j
		deps, _ := j.Value("depends_on").([]any)
		for _, d := range deps {
			if s := pyjson.Str(d); s != "" {
				depIDSet[s] = true
			}
		}
	}
	if len(depIDSet) == 0 {
		return jobs, nil
	}
	ids := make([]any, 0, len(depIDSet))
	for id := range depIDSet {
		ids = append(ids, id)
	}
	statuses, err := q.jobStatusMap(ids)
	if err != nil {
		return nil, err
	}
	canceled := map[string]bool{}
	// Fixed-point loop so multi-hop failure cascades cancel cleanly in one tick.
	for {
		changed := false
		for _, job := range jobs {
			jid := pyjson.Str(job.Value("id"))
			if canceled[jid] {
				continue
			}
			deps, _ := job.Value("depends_on").([]any)
			if len(deps) == 0 {
				continue
			}
			policy := pyjson.Str(orEmpty(job.Value("depend_policy")))
			if policy == "" {
				policy = "all_ok"
			}
			if policy != "all_ok" {
				continue
			}
			for _, d := range deps {
				depID := pyjson.Str(d)
				st := statuses[depID]
				if st == "errored" || st == "canceled" || st == "" {
					reason := "upstream job " + depID + " " + st
					if st == "" {
						reason = "upstream job " + depID + " not found"
					}
					now := clock.UTCNow()
					if err := q.exec(`UPDATE gpu_jobs SET status='canceled', updated_at=?, ended_at=?, error=?
						WHERE id=? AND status='queued'`, now, now, pytext.Prefix(reason, 500), jid); err != nil {
						return nil, err
					}
					statuses[jid] = "canceled"
					canceled[jid] = true
					changed = true
					break
				}
			}
		}
		if !changed {
			break
		}
	}
	var ready []*pyjson.Object
	for _, job := range jobs {
		jid := pyjson.Str(job.Value("id"))
		if canceled[jid] {
			continue
		}
		deps, _ := job.Value("depends_on").([]any)
		if len(deps) == 0 {
			ready = append(ready, job)
			continue
		}
		allDone := true
		for _, d := range deps {
			st := statuses[pyjson.Str(d)]
			if st != "completed" && st != "errored" && st != "canceled" {
				allDone = false
				break
			}
		}
		if allDone {
			ready = append(ready, job)
		}
	}
	return ready, nil
}

// Tick is GpuQueue.tick.
func (q *Queue) Tick() error {
	if !q.tickMu.TryLock() {
		return nil
	}
	defer q.tickMu.Unlock()
	defer q.NotifyFinished() // wake.go: whoever waits for a job that ended
	cfg, err := q.loadConfig()
	if err != nil {
		return err
	}
	queue := cfg.Value("queue").(*pyjson.Object)
	if !pyjson.Truthy(queue.Value("enabled")) {
		return nil
	}
	if err := q.reap(cfg); err != nil {
		return err
	}
	rows, err := q.query("SELECT * FROM gpu_jobs WHERE status='queued' AND external_id='' ORDER BY created_at LIMIT 64")
	if err != nil || len(rows) == 0 {
		return err
	}
	readyJobs, err := q.evaluateDependencies(rows)
	if err != nil || len(readyJobs) == 0 {
		return err
	}
	results, err := q.probe(cfg)
	if err != nil {
		return err
	}
	active, err := q.activeByGPU()
	if err != nil {
		return err
	}
	reserved, err := q.reservedByGPU(results)
	if err != nil {
		return err
	}
	activeCPU, reservedRAM, err := q.activeCPUAndReservedRAM()
	if err != nil {
		return err
	}
	scopes := map[[2]string]Scope{}
	for _, job := range readyJobs {
		candidates := results
		if q.allowed != nil {
			key := [2]string{pyjson.Str(orEmpty(job.Value("project"))), pyjson.Str(orEmpty(job.Value("owner")))}
			sc, ok := scopes[key]
			if !ok {
				sc = q.allowed(key[0], key[1])
				scopes[key] = sc
			}
			if !sc.All {
				candidates = nil
				for _, r := range results {
					if sc.Allows(pyjson.Str(r.Value("server"))) {
						candidates = append(candidates, r)
					}
				}
			}
		}
		sel := selectPlacement(job, cfg, candidates, active, reserved, activeCPU, reservedRAM)
		if sel == nil {
			continue
		}
		indices := make([]any, len(sel.gpus))
		for i, g := range sel.gpus {
			indices[i] = g.Value("index")
		}
		now := clock.UTCNow()
		name := pyjson.Str(sel.server.Value("name"))
		backend := q.backendFor(sel.server)
		tl := backend.TelemetryLevel(sel.server)
		if pyjson.Str(orEmpty(job.Value("execution_mode"))) == "direct" && tl == "rich" {
			tl = "process"
		}
		if err := q.exec(`UPDATE gpu_jobs SET status='starting', server=?, gpu_indices=?,
                                  backend=?, telemetry_level=?,
                                  updated_at=?, started_at=NULL WHERE id=? AND status='queued'`,
			name, string(pyjson.Dumps(indices)), backend.Kind(), tl,
			now, job.Value("id")); err != nil {
			return err
		}
		claim, _ := job.Value("min_free_memory_mb").(int64)
		for _, g := range sel.gpus {
			key := gpuKey{name, g.Value("index").(int64)}
			active[key]++
			reserved[key] += claim
		}
		if gc, _ := job.Value("gpu_count").(int64); gc == 0 {
			activeCPU[name]++
		}
		if ram, _ := job.Value("min_free_ram_mb").(int64); ram > 0 {
			reservedRAM[name] += ram
		}
		if err := q.launch(job, sel.server, sel.gpus, cfg); err != nil {
			return err
		}
	}
	return nil
}
