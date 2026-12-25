// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package gpu

// queue_idempotency.go implements submission idempotency keys, deterministic
// payload hashing, concurrent active-name deduplication, conflict error code
// mapping, and race-safe cancellation for the GPU queue (T-0595).

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"sort"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
	"arkstudio/go/internal/platform/clock"
	"arkstudio/go/internal/rnd"
	"arkstudio/go/internal/sqlitedb"
)

const (
	// CodeIdempotencyConflict indicates an idempotency_key or explicit job_id
	// was reused with a different job specification (or owned by another project).
	CodeIdempotencyConflict = "GPU_IDEMPOTENCY_CONFLICT"
	// CodeActiveJobNameConflict indicates dedupe_active_name rejected a submission
	// because an active job with the same name already exists in the project.
	CodeActiveJobNameConflict = "GPU_ACTIVE_JOB_NAME_CONFLICT"
	// CodeOldInstanceAlive indicates Retry refused to spawn a new attempt because
	// the previous job instance could not be verified dead.
	CodeOldInstanceAlive = "GPU_OLD_INSTANCE_ALIVE"
	// CodeJobNotRetryable indicates Retry was requested for a job whose status
	// is neither errored nor canceled.
	CodeJobNotRetryable = "GPU_JOB_NOT_RETRYABLE"
	// CodeServerNoDispatch indicates an explicit submit targeted a server
	// configured with no_dispatch: true (T-0722 C2).
	CodeServerNoDispatch = "GPU_SERVER_NO_DISPATCH"
)

// QueueErrorCode derives the structured API error code for a *QueueError.
func QueueErrorCode(qe *QueueError, fallback string) string {
	if qe == nil {
		return fallback
	}
	if qe.Status == 403 && strings.Contains(strings.ToLower(qe.Msg), "callback") {
		return CodeCallbackUnauthorized
	}
	if qe.Status == 429 && strings.Contains(strings.ToLower(qe.Msg), "callback") {
		return CodeCallbackRateLimited
	}
	if qe.Status == 409 {
		lower := strings.ToLower(qe.Msg)
		switch {
		case strings.Contains(lower, "terminal state"):
			return CodeCallbackConflict
		case strings.Contains(lower, "old instance") || strings.Contains(lower, "still alive"):
			return CodeOldInstanceAlive
		case strings.Contains(lower, "active job"):
			return CodeActiveJobNameConflict
		case strings.Contains(lower, "idempotency") || strings.Contains(lower, "job_id") || strings.Contains(lower, "already exists"):
			return CodeIdempotencyConflict
		case strings.Contains(lower, "cannot retry") || strings.Contains(lower, "not retryable"):
			return CodeJobNotRetryable
		case strings.Contains(lower, "no_dispatch"):
			return CodeServerNoDispatch
		}
	}
	return fallback
}

func pgidOf(job *pyjson.Object) (int64, bool) {
	pgid, ok := job.Value("pgid").(int64)
	return pgid, ok && pgid != 0
}

func newDispatchToken() string {
	return "dt_" + hexString(rnd.Bytes("dt", 12))
}

func validClientJobID(s string) bool {
	var rest string
	switch {
	case strings.HasPrefix(s, "gpu_"):
		rest = s[4:]
	case strings.HasPrefix(s, "job_"):
		rest = s[4:]
	default:
		return false
	}
	if len(rest) < 8 || len(rest) > 64 {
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

func parseIdempotencyKey(body *pyjson.Object) (string, error) {
	if body == nil {
		return "", nil
	}
	raw := pytext.Strip(strField(body, "idempotency_key", "client_request_id"))
	if raw == "" {
		return "", nil
	}
	if pytext.Len(raw) > 128 {
		return "", qerr("idempotency_key must be at most 128 characters")
	}
	if strings.ContainsFunc(raw, func(r rune) bool { return r < 32 || r == 127 }) {
		return "", qerr("idempotency_key must not contain control characters")
	}
	return raw, nil
}

func parseSubmitIdempotencyFields(body *pyjson.Object) (idemKey, clientJobID string, dedupeActive bool, maxRetries int64, err error) {
	if idemKey, err = parseIdempotencyKey(body); err != nil {
		return
	}
	if body == nil {
		return
	}
	if rawID := pytext.Strip(strField(body, "job_id")); rawID != "" {
		if !validClientJobID(rawID) {
			err = qerr("job_id must match ^(gpu|job)_[A-Za-z0-9_-]{8,64}$")
			return
		}
		clientJobID = rawID
	}
	if rawDedupe, ok := body.Get("dedupe_active_name"); ok && rawDedupe != nil {
		b, isBool := rawDedupe.(bool)
		if !isBool {
			err = qerr("dedupe_active_name must be a boolean")
			return
		}
		dedupeActive = b
	}
	if maxRetries, err = queueInt(body.Value("max_retries"), "max_retries", 0, 10, 0); err != nil {
		return
	}
	return
}

func canonicalValue(v any) any {
	switch x := v.(type) {
	case *pyjson.Object:
		if x == nil {
			return nil
		}
		keys := append([]string(nil), x.Keys()...)
		sort.Strings(keys)
		out := pyjson.NewObject()
		for _, k := range keys {
			out.Set(k, canonicalValue(x.Value(k)))
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = canonicalValue(item)
		}
		return out
	default:
		return v
	}
}

func canonicalSpecObject(spec *jobSpec, dependsOn []any) *pyjson.Object {
	obj := pyjson.NewObject(
		"command", spec.command,
		"cpu_cores", spec.cpuCores,
		"depend_policy", spec.dependPolicy,
		"depends_on", canonicalValue(dependsOn),
		"env", canonicalValue(spec.env),
		"execution_mode", spec.executionMode,
		"gpu_count", spec.gpuCount,
		"job", spec.job,
		"max_cpu_pct", spec.maxCPUPct,
		"max_utilization_pct", spec.maxUtil,
		"min_free_memory_mb", spec.minFree,
		"min_free_ram_mb", spec.minFreeRAM,
		"resource_spec", canonicalValue(spec.resourceSpec),
		"server", spec.server,
		"timeout_minutes", spec.timeout,
		"work_dir", spec.workDir,
	)
	if spec.executionMode == ExecutionModeExternalWatch {
		obj.Set("enable_callback", spec.enableCallback)
		obj.Set("external_id", spec.externalID)
		obj.Set("external_ref", canonicalValue(spec.externalRef))
		obj.Set("initial_status", spec.initialStatus)
		obj.Set("notify_on", canonicalValue(spec.notifyOn))
		obj.Set("poll_interval_s", spec.pollIntervalS)
		obj.Set("provider", spec.provider)
	}
	return obj
}

func jobPayloadHash(spec *jobSpec) string {
	obj := pyjson.NewObject("kind", "job", "spec", canonicalSpecObject(spec, spec.dependsOn))
	sum := sha256.Sum256(pyjson.Dumps(obj))
	return hex.EncodeToString(sum[:])
}

func workflowPayloadHash(explicitGroupID string, specs []*jobSpec, stepIDs []string, rawStepDeps [][]string) string {
	steps := make([]any, len(specs))
	for i, spec := range specs {
		deps := make([]any, len(rawStepDeps[i]))
		for j, d := range rawStepDeps[i] {
			deps[j] = d
		}
		steps[i] = pyjson.NewObject(
			"spec", canonicalSpecObject(spec, deps),
			"step_id", stepIDs[i],
		)
	}
	obj := pyjson.NewObject(
		"group_id", explicitGroupID,
		"kind", "workflow",
		"steps", steps,
	)
	sum := sha256.Sum256(pyjson.Dumps(obj))
	return hex.EncodeToString(sum[:])
}

func conflictIdemErr(msg string) error {
	return &QueueError{Msg: msg, Status: 409}
}

func (q *Queue) checkExistingForIdempotentJob(ctx context.Context, tx sqlitedb.Querier, spec *jobSpec) (sqlitedb.Row, bool, error) {
	if spec.idempotencyKey != "" {
		row, found, err := sqlitedb.QueryOne(ctx, tx,
			"SELECT * FROM gpu_jobs WHERE project=? AND idempotency_key=? LIMIT 1",
			spec.project, spec.idempotencyKey)
		if err != nil {
			return sqlitedb.Row{}, false, err
		}
		if found {
			if row.Str("payload_hash") != spec.payloadHash {
				return sqlitedb.Row{}, false, conflictIdemErr("idempotency conflict: idempotency_key " + pyjson.Repr(spec.idempotencyKey) + " was already used with a different job payload")
			}
			if spec.explicitJobID && row.Str("id") != spec.id {
				return sqlitedb.Row{}, false, conflictIdemErr("idempotency conflict: idempotency_key " + pyjson.Repr(spec.idempotencyKey) + " is already bound to job_id " + pyjson.Repr(row.Str("id")))
			}
			return row, true, nil
		}
	}
	if spec.explicitJobID {
		row, found, err := sqlitedb.QueryOne(ctx, tx,
			"SELECT * FROM gpu_jobs WHERE id=? LIMIT 1",
			spec.id)
		if err != nil {
			return sqlitedb.Row{}, false, err
		}
		if found {
			if row.Str("project") != spec.project {
				return sqlitedb.Row{}, false, conflictIdemErr("idempotency conflict: job_id " + pyjson.Repr(spec.id) + " is already in use")
			}
			if row.Str("payload_hash") != spec.payloadHash {
				return sqlitedb.Row{}, false, conflictIdemErr("idempotency conflict: job_id " + pyjson.Repr(spec.id) + " already exists with a different job payload")
			}
			if spec.idempotencyKey != "" && row.Str("idempotency_key") != spec.idempotencyKey {
				return sqlitedb.Row{}, false, conflictIdemErr("idempotency conflict: job_id " + pyjson.Repr(spec.id) + " is bound to a different idempotency_key")
			}
			return row, true, nil
		}
	}
	return sqlitedb.Row{}, false, nil
}

func (q *Queue) insertJobIdempotent(spec *jobSpec, now string, wake Wake) (*pyjson.Object, bool, error) {
	var replayedRow sqlitedb.Row
	var replayed bool

	err := q.writeImmediate(func(ctx context.Context, tx sqlitedb.Querier) error {
		replayed = false
		row, found, err := q.checkExistingForIdempotentJob(ctx, tx, spec)
		if err != nil {
			return err
		}
		if found {
			replayedRow = row
			replayed = true
			return nil
		}
		if spec.dedupeActiveName {
			activeRow, activeFound, err := sqlitedb.QueryOne(ctx, tx,
				"SELECT id FROM gpu_jobs WHERE project=? AND job=? AND status IN ('queued','starting','running') LIMIT 1",
				spec.project, spec.job)
			if err != nil {
				return err
			}
			if activeFound {
				return conflictIdemErr("active job name conflict: job " + pyjson.Repr(spec.job) + " is already active (" + activeRow.Str("id") + ")")
			}
		}
		_, err = tx.ExecContext(ctx, insertJobSQL, insertJobArgs(spec, now, wake)...)
		return err
	})
	if err != nil {
		if isSQLiteUniqueErr(err) && (spec.idempotencyKey != "" || spec.explicitJobID) {
			var resolved sqlitedb.Row
			var found bool
			rerr := q.db.Read(context.Background(), func(tx sqlitedb.Querier) error {
				var checkErr error
				resolved, found, checkErr = q.checkExistingForIdempotentJob(context.Background(), tx, spec)
				return checkErr
			})
			if rerr != nil {
				return nil, false, rerr
			}
			if found {
				out := public(resolved)
				q.enrichWaitingOn([]*pyjson.Object{out})
				out.Set("idempotent_replay", true)
				return out, true, nil
			}
			return nil, false, conflictIdemErr("idempotency conflict: concurrent submission with same key or job_id")
		}
		return nil, false, err
	}
	if replayed {
		out := public(replayedRow)
		q.enrichWaitingOn([]*pyjson.Object{out})
		out.Set("idempotent_replay", true)
		return out, true, nil
	}
	out, err := q.Get(spec.id)
	return out, false, err
}

func (q *Queue) loadWorkflowReplay(ctx context.Context, tx sqlitedb.Querier, project, wfIdemKey, wfHash string) (*pyjson.Object, bool, error) {
	if wfIdemKey == "" {
		return nil, false, nil
	}
	row, found, err := sqlitedb.QueryOne(ctx, tx,
		"SELECT id, group_id, payload_hash FROM gpu_jobs WHERE project=? AND idempotency_key=? LIMIT 1",
		project, wfIdemKey)
	if err != nil {
		return nil, false, err
	}
	if !found {
		return nil, false, nil
	}
	if row.Str("payload_hash") != wfHash || row.Str("group_id") == "" {
		return nil, false, conflictIdemErr("idempotency conflict: idempotency_key " + pyjson.Repr(wfIdemKey) + " was already used with a different workflow payload")
	}
	gid := row.Str("group_id")
	rows, err := sqlitedb.Query(ctx, tx,
		"SELECT * FROM gpu_jobs WHERE project=? AND group_id=? ORDER BY rowid ASC",
		project, gid)
	if err != nil {
		return nil, false, err
	}
	jobsOut := make([]any, 0, len(rows))
	jobObjs := make([]*pyjson.Object, 0, len(rows))
	for _, r := range rows {
		j := public(r)
		jobObjs = append(jobObjs, j)
		jobsOut = append(jobsOut, j)
	}
	return pyjson.NewObject("ok", true, "group_id", gid, "jobs", jobsOut, "idempotent_replay", true), true, nil
}

func (q *Queue) insertWorkflowIdempotent(project, wfIdemKey, wfHash string, specs []*jobSpec, now string, wake Wake) (*pyjson.Object, bool, error) {
	if wfIdemKey != "" && len(specs) > 0 {
		specs[0].idempotencyKey = wfIdemKey
		specs[0].payloadHash = wfHash
		for i := 1; i < len(specs); i++ {
			specs[i].idempotencyKey = ""
		}
	}
	var replayOut *pyjson.Object
	var replayed bool
	err := q.writeImmediate(func(ctx context.Context, tx sqlitedb.Querier) error {
		replayed = false
		if wfIdemKey != "" {
			out, found, err := q.loadWorkflowReplay(ctx, tx, project, wfIdemKey, wfHash)
			if err != nil {
				return err
			}
			if found {
				replayOut = out
				replayed = true
				return nil
			}
		}
		for _, spec := range specs {
			if _, err := tx.ExecContext(ctx, insertJobSQL, insertJobArgs(spec, now, wake)...); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		if isSQLiteUniqueErr(err) && wfIdemKey != "" {
			var resolved *pyjson.Object
			var found bool
			rerr := q.db.Read(context.Background(), func(tx sqlitedb.Querier) error {
				var checkErr error
				resolved, found, checkErr = q.loadWorkflowReplay(context.Background(), tx, project, wfIdemKey, wfHash)
				return checkErr
			})
			if rerr != nil {
				return nil, false, rerr
			}
			if found {
				enrichWorkflowJobs(q, resolved)
				return resolved, true, nil
			}
			return nil, false, conflictIdemErr("idempotency conflict: concurrent workflow submission with idempotency_key " + pyjson.Repr(wfIdemKey))
		}
		return nil, false, err
	}
	if replayed {
		enrichWorkflowJobs(q, replayOut)
		return replayOut, true, nil
	}
	return nil, false, nil
}

func enrichWorkflowJobs(q *Queue, wf *pyjson.Object) {
	if wf == nil {
		return
	}
	raw, _ := wf.Value("jobs").([]any)
	objs := make([]*pyjson.Object, 0, len(raw))
	for _, item := range raw {
		if o, ok := item.(*pyjson.Object); ok {
			objs = append(objs, o)
		}
	}
	q.enrichWaitingOn(objs)
}

// cancelJob implements Queue.Cancel with atomic status guards, cancel-vs-launch
// race protection, external_watch unwatch semantics, immediate cbsec_* revocation,
// and pending cancel tracking when a host/worker is unreachable.
func (q *Queue) cancelJob(id string, unwatchOnly bool) (*pyjson.Object, error) {
	for attempt := 0; attempt < 3; attempt++ {
		job, err := q.Get(id)
		if err != nil {
			return nil, err
		}
		status := pyjson.Str(orEmpty(job.Value("status")))
		switch status {
		case "completed", "errored", "canceled":
			return job, nil
		}
		now := clock.UTCNow()

		// 0. external_watch job: revoke callback token immediately; only invoke
		// external adapter cancel when a server is bound and unwatchOnly is false.
		if pyjson.Str(orEmpty(job.Value("execution_mode"))) == ExecutionModeExternalWatch {
			var cancelReq any
			msg := "unwatched by user"
			srvName := strings.TrimSpace(pyjson.Str(orEmpty(job.Value("server"))))
			if !unwatchOnly && srvName != "" {
				msg = "canceled by user"
				if cfg, cerr := q.loadConfigOptional(); cerr == nil {
					if server := findServer(cfg, srvName); server != nil {
						if cancelErr := q.backendFor(server).Cancel(context.Background(), server, job, cfg); cancelErr != nil {
							cancelReq = now
						}
					}
				}
			}
			_, err = q.execAffected(
				`UPDATE gpu_jobs SET status='canceled', updated_at=?, ended_at=?, error=?,
				 cancel_requested_at=?, callback_token_hash=''
				 WHERE id=? AND status IN ('queued','starting','running')`,
				now, now, msg, cancelReq, id)
			if err != nil {
				return nil, err
			}
			q.NotifyFinished()
			return q.Get(id)
		}

		cfg, err := q.loadConfig()
		if err != nil {
			return nil, err
		}

		// 1. Locally queued job (not yet submitted to any backend/external scheduler):
		// CAS directly to canceled so Tick() cannot dispatch it.
		if status == "queued" && pyjson.Str(orEmpty(job.Value("external_id"))) == "" {
			n, err := q.execAffected(
				"UPDATE gpu_jobs SET status='canceled', updated_at=?, ended_at=?, error=? WHERE id=? AND status='queued' AND external_id=''",
				now, now, "canceled by user", id)
			if err != nil {
				return nil, err
			}
			if n == 0 {
				// Status raced (e.g. Tick() claimed it to starting); loop and re-read.
				continue
			}
			q.NotifyFinished()
			return q.Get(id)
		}

		// 2. Starting job: transition DB FIRST with cancel_requested_at so any in-flight
		// launch() loses its fencing CAS and immediately kills the newly spawned process.
		if status == "starting" {
			n, err := q.execAffected(
				`UPDATE gpu_jobs SET status='canceled', updated_at=?, ended_at=?, error=?, cancel_requested_at=?
				 WHERE id=? AND status IN ('queued','starting','running')`,
				now, now, "canceled by user", now, id)
			if err != nil {
				return nil, err
			}
			if n == 0 {
				// Job reached a terminal state (e.g. completed) concurrently.
				return q.Get(id)
			}
			cur, err := q.Get(id)
			if err != nil {
				return nil, err
			}
			_, hasPID := pidOf(cur)
			_, hasPGID := pgidOf(cur)
			extID := pyjson.Str(orEmpty(cur.Value("external_id")))
			if hasPID || hasPGID || extID != "" {
				if server := findServer(cfg, cur.Value("server")); server != nil {
					if cancelErr := q.backendFor(server).Cancel(context.Background(), server, cur, cfg); cancelErr == nil {
						_ = q.exec("UPDATE gpu_jobs SET cancel_requested_at=NULL WHERE id=?", id)
					}
				}
			}
			q.NotifyFinished()
			return q.Get(id)
		}

		// 3. Running job: deliver kill to backend, record cancel_requested_at if
		// delivery failed, and guard DB transition so completed is never overwritten.
		var cancelReq any
		if server := findServer(cfg, job.Value("server")); server != nil {
			if cancelErr := q.backendFor(server).Cancel(context.Background(), server, job, cfg); cancelErr != nil {
				cancelReq = now
			}
		}
		_, err = q.execAffected(
			`UPDATE gpu_jobs SET status='canceled', updated_at=?, ended_at=?, error=?, cancel_requested_at=?
			 WHERE id=? AND status IN ('queued','starting','running')`,
			now, now, "canceled by user", cancelReq, id)
		if err != nil {
			return nil, err
		}
		q.NotifyFinished()
		return q.Get(id)
	}
	return q.Get(id)
}
