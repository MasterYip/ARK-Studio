// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package gpu

// queue.go is vendor/gpu_server_probe/queue.py: the opt-in bare-metal GPU
// job queue (SQLite file next to the server list, one placement worker).

import (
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
	// OnEvent is told about non-terminal lifecycle events matching notify_on
	// (started, status_change, queue_stall) for external_watch / queue jobs.
	OnEvent func(job *pyjson.Object, wake Wake, ev JobEvent) error
	// onProbe, when attached by Service, feeds queue probe results back into
	// the shared per-server cache.
	onProbe         func(results []*pyjson.Object)
	notifyMu        sync.Mutex
	cbLimiter       callbackRateLimiter
	leaseMu         sync.Mutex
	holderID        string
	leaseFile       *os.File
	leaseTTL        time.Duration
	gcMu            sync.Mutex
	lastStateGC     time.Time
	stateGCInterval time.Duration
	gcCleaned       map[string]bool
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
                resource_spec_json TEXT NOT NULL DEFAULT '{}',
                idempotency_key TEXT NOT NULL DEFAULT '',
                payload_hash TEXT NOT NULL DEFAULT '',
                attempt INTEGER NOT NULL DEFAULT 0,
                dispatch_token TEXT NOT NULL DEFAULT '',
                pgid INTEGER,
                cancel_requested_at TEXT,
                retry_of TEXT NOT NULL DEFAULT '',
                max_retries INTEGER NOT NULL DEFAULT 0,
                poll_failures INTEGER NOT NULL DEFAULT 0,
                poll_error TEXT NOT NULL DEFAULT '',
                last_heartbeat_at TEXT,
                provider TEXT NOT NULL DEFAULT '',
                external_ref_json TEXT NOT NULL DEFAULT '{}',
                status_detail TEXT NOT NULL DEFAULT '',
                notify_on_json TEXT NOT NULL DEFAULT '["terminal"]',
                notified_events_json TEXT NOT NULL DEFAULT '{}',
                callback_token_hash TEXT NOT NULL DEFAULT '',
                callback_expires_at TEXT,
                poll_interval_s INTEGER NOT NULL DEFAULT 0,
                last_poll_at TEXT)`

const queueLeasesDDL = `CREATE TABLE IF NOT EXISTS gpu_queue_leases (
                name TEXT PRIMARY KEY,
                holder_id TEXT NOT NULL,
                pid INTEGER NOT NULL,
                host TEXT NOT NULL,
                acquired_at TEXT NOT NULL,
                expires_at TEXT NOT NULL)`

// NewQueue is GpuQueue(config_path, environ=os.environ).
func NewQueue(configPath string) (*Queue, error) {
	configPath = pathStr(pyos.ExpandUser(configPath))
	dbPath := pytext.Strip(os.Getenv("ARK_GPU_QUEUE_DB"))
	if dbPath == "" {
		dbPath = configPath + ".queue.sqlite3"
	}
	q := &Queue{ConfigPath: configPath, DBPath: pathStr(pyos.ExpandUser(dbPath)),
		ProbeRunner: RunRemoteAllocation, CommandRunner: RunRemoteCommand,
		holderID: newHolderID()}
	if err := q.ensureDB(); err != nil {
		return nil, err
	}
	return q, nil
}

func (q *Queue) ensureDB() error {
	if err := os.MkdirAll(filepath.Dir(q.DBPath), 0o755); err != nil {
		return err
	}
	db, err := sqlitedb.Open(q.DBPath, sqlitedb.Options{Journal: "WAL", Readers: 2, BusyTimeoutMS: 15000})
	if err != nil {
		return err
	}
	q.db = db
	return q.writeImmediate(func(ctx context.Context, tx sqlitedb.Querier) error {
		if _, err := tx.ExecContext(ctx, queueDDL); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, queueLeasesDDL); err != nil {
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
			{"resource_spec_json", "TEXT NOT NULL DEFAULT '{}'"},
			// T-0595: submission idempotency, CAS fencing token, PGID tracking, retry lineage, heartbeats.
			{"idempotency_key", "TEXT NOT NULL DEFAULT ''"},
			{"payload_hash", "TEXT NOT NULL DEFAULT ''"},
			{"attempt", "INTEGER NOT NULL DEFAULT 0"},
			{"dispatch_token", "TEXT NOT NULL DEFAULT ''"},
			{"pgid", "INTEGER"},
			{"cancel_requested_at", "TEXT"},
			{"retry_of", "TEXT NOT NULL DEFAULT ''"},
			{"max_retries", "INTEGER NOT NULL DEFAULT 0"},
			{"poll_failures", "INTEGER NOT NULL DEFAULT 0"},
			{"poll_error", "TEXT NOT NULL DEFAULT ''"},
			{"last_heartbeat_at", "TEXT"},
			// T-0936: unified queue third-party external_watch metadata, scoped callback token hash, and phase wake dedupe.
			{"provider", "TEXT NOT NULL DEFAULT ''"},
			{"external_ref_json", "TEXT NOT NULL DEFAULT '{}'"},
			{"status_detail", "TEXT NOT NULL DEFAULT ''"},
			{"notify_on_json", `TEXT NOT NULL DEFAULT '["terminal"]'`},
			{"notified_events_json", "TEXT NOT NULL DEFAULT '{}'"},
			{"callback_token_hash", "TEXT NOT NULL DEFAULT ''"},
			{"callback_expires_at", "TEXT"},
			{"poll_interval_s", "INTEGER NOT NULL DEFAULT 0"},
			{"last_poll_at", "TEXT"}} {
			if !existing[col[0]] {
				if _, err := tx.ExecContext(ctx, "ALTER TABLE gpu_jobs ADD COLUMN "+col[0]+" "+col[1]); err != nil {
					if !strings.Contains(strings.ToLower(err.Error()), "duplicate column") {
						return err
					}
				}
			}
		}
		for _, ddl := range []string{
			"CREATE INDEX IF NOT EXISTS gpu_jobs_status ON gpu_jobs(status, created_at)",
			"CREATE INDEX IF NOT EXISTS gpu_jobs_project_created ON gpu_jobs(project, created_at DESC, id DESC)",
			"CREATE INDEX IF NOT EXISTS gpu_jobs_project_status ON gpu_jobs(project, status, created_at DESC, id DESC)",
			"CREATE INDEX IF NOT EXISTS gpu_jobs_project_name ON gpu_jobs(project, job, created_at DESC, id DESC)",
			"CREATE INDEX IF NOT EXISTS gpu_jobs_group ON gpu_jobs(group_id, created_at)",
			"CREATE UNIQUE INDEX IF NOT EXISTS gpu_jobs_project_idem_uq ON gpu_jobs(project, idempotency_key) WHERE idempotency_key != ''",
			"CREATE INDEX IF NOT EXISTS gpu_jobs_retry_of ON gpu_jobs(retry_of) WHERE retry_of != ''",
			"CREATE INDEX IF NOT EXISTS gpu_jobs_mode_status ON gpu_jobs(execution_mode, status, created_at)",
			"CREATE VIEW IF NOT EXISTS queue_jobs AS SELECT * FROM gpu_jobs",
		} {
			if _, err := tx.ExecContext(ctx, ddl); err != nil {
				return err
			}
		}
		return nil
	})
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
	return q.writeImmediate(func(ctx context.Context, tx sqlitedb.Querier) error {
		_, err := tx.ExecContext(ctx, sql, args...)
		return err
	})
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
	data.Set("external_ref", loadsOr("external_ref_json", "{}"))
	data.Set("notify_on", loadsOr("notify_on_json", `["terminal"]`))
	data.Set("callback_enabled", strings.TrimSpace(pyjson.Str(orEmpty(data.Value("callback_token_hash")))) != "")
	data.Set("waiting_on", []any{})
	data.Delete("env_json")
	data.Delete("tags_json")
	data.Delete("depends_on_json")
	data.Delete("resource_spec_json")
	data.Delete("external_ref_json")
	data.Delete("notify_on_json")
	data.Delete("notified_events_json")
	data.Delete("callback_token_hash")
	data.Delete("wake") // wake.go: server-side routing, not part of the job
	data.Delete("notified")
	data.Delete("payload_hash")
	data.Delete("dispatch_token")
	data.Delete("max_retries")
	if warning := pollWarning(row); warning != "" {
		data.Set("status_detail", warning)
	}
	data.Delete("poll_failures")
	data.Delete("poll_error")
	data.Delete("last_heartbeat_at")
	for _, k := range []string{"idempotency_key", "retry_of", "cancel_requested_at", "callback_expires_at", "last_poll_at"} {
		if !pyjson.Truthy(data.Value(k)) {
			data.Delete(k)
		}
	}
	for _, k := range []string{"attempt", "pgid", "poll_interval_s"} {
		if n, ok := data.Value(k).(int64); !ok || n == 0 {
			data.Delete(k)
		}
	}
	data.Set("name", orDefault(data, "job", ""))
	data.Set("log_tail", logTail(pyjson.Str(orDefault(data, "log", "")), 20))
	if code := data.Value("exit_code"); code != nil && code != int64(0) && !pyjson.Truthy(data.Value("error")) {
		data.Set("error", "remote process exited with code "+pyjson.Str(code))
	}
	return data
}

// pollWarning explains why an active job's status may be stale. It is derived on
// read and never stored in status_detail, so it disappears once polling recovers.
func pollWarning(row sqlitedb.Row) string {
	failures := row.Int("poll_failures")
	status := row.Str("status")
	if failures < unknownPollFailureLimit || (status != "queued" && status != "running") {
		return ""
	}
	reason := row.Str("poll_error")
	if reason == "" {
		reason = "unknown error"
	}
	return pytext.Prefix("Status may be out of date: "+strconv.FormatInt(int64(failures), 10)+" status checks in a row failed ("+reason+")", 500)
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
	q.releaseLease()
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

// loadConfigOptional returns an empty synthetic queue config when
// gpu_servers.yaml is absent so external_watch jobs work without any local
// SSH GPU servers configured.
func (q *Queue) loadConfigOptional() (*pyjson.Object, error) {
	cfg, err := LoadConfig(q.ConfigPath)
	if err != nil {
		var ce *ConfigError
		if errors.As(err, &ce) {
			if ce.NotFound {
				if q.WorkerBridge != nil {
					if merged, ok := mergeWorkerNodesIntoConfig(nil, q.WorkerBridge); ok {
						return merged, nil
					}
				}
				return pyjson.NewObject(
					"servers", []any{},
					"queue", pyjson.NewObject("enabled", false, "poll_seconds", int64(5)),
				), nil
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
