// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package gpu

// queue_retry.go implements Queue.Retry and the pre-retry termination gate
// VerifyDeadOrKill (T-0595), ensuring a retried job can NEVER run concurrently
// with a still-alive or unverifiable previous attempt.

import (
	"context"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
	"arkstudio/go/internal/platform/clock"
	"arkstudio/go/internal/sqlitedb"
)

// VerifyDeadOrKill verifies that a previous job instance on its host/backend
// is terminated before allowing a retry. If the instance is still alive, it
// invokes backend.Cancel (SIGTERM -> SIGKILL PGID) and re-polls to confirm
// termination. If the instance remains alive or the host/backend is
// unreachable/unverifiable, it returns a 409 QueueError (GPU_OLD_INSTANCE_ALIVE).
func (q *Queue) VerifyDeadOrKill(ctx context.Context, cfg *pyjson.Object, job *pyjson.Object) error {
	if job == nil {
		return nil
	}
	id := pyjson.Str(orEmpty(job.Value("id")))
	serverName := pyjson.Str(orEmpty(job.Value("server")))
	_, hasPID := pidOf(job)
	_, hasPGID := pgidOf(job)
	extID := pyjson.Str(orEmpty(job.Value("external_id")))
	attempt, _ := job.Value("attempt").(int64)
	hasCancelPending := pyjson.Truthy(job.Value("cancel_requested_at"))

	// Never dispatched to any server (e.g. canceled while queued).
	if serverName == "" && !hasPID && !hasPGID && extID == "" && attempt == 0 && !hasCancelPending {
		return nil
	}

	server := findServer(cfg, serverName)
	if server == nil {
		return &QueueError{
			Status: 409,
			Msg:    "cannot retry job " + id + ": old instance on server " + pyjson.Repr(serverName) + " cannot be verified dead (server not configured)",
		}
	}
	backend := q.backendFor(server)

	pollRes, pollErr := backend.Poll(ctx, server, job, cfg)
	if pollErr != nil {
		return &QueueError{
			Status: 409,
			Msg:    "cannot retry job " + id + ": old instance cannot be verified dead (" + pollErr.Error() + ")",
		}
	}
	if pollRes.Unknown {
		detail := pollRes.Error
		if detail == "" {
			detail = "host or worker unreachable"
		}
		return &QueueError{
			Status: 409,
			Msg:    "cannot retry job " + id + ": old instance cannot be verified dead (" + detail + ")",
		}
	}

	if pollRes.Status == "running" || pollRes.Status == "starting" || pollRes.Status == "queued" {
		killJob := job.Copy()
		if pollRes.PID > 0 {
			killJob.Set("pid", pollRes.PID)
			if !hasPGID {
				killJob.Set("pgid", pollRes.PID)
			}
		}
		if cancelErr := backend.Cancel(ctx, server, killJob, cfg); cancelErr != nil {
			return &QueueError{
				Status: 409,
				Msg:    "cannot retry job " + id + ": old instance is still alive and could not be terminated (" + cancelErr.Error() + ")",
			}
		}
		poll2, pollErr2 := backend.Poll(ctx, server, killJob, cfg)
		if pollErr2 != nil {
			return &QueueError{
				Status: 409,
				Msg:    "cannot retry job " + id + ": old instance could not be verified dead after kill (" + pollErr2.Error() + ")",
			}
		}
		if poll2.Unknown || poll2.Status == "running" || poll2.Status == "starting" || poll2.Status == "queued" {
			return &QueueError{
				Status: 409,
				Msg:    "cannot retry job " + id + ": old instance is still alive after termination attempt",
			}
		}
	}

	if hasCancelPending {
		_ = q.exec("UPDATE gpu_jobs SET cancel_requested_at=NULL WHERE id=?", id)
	}
	return nil
}

// Retry creates a linked retry job for an errored or canceled job after
// verifying the previous attempt is dead (or terminating it via SIGTERM->SIGKILL).
func (q *Queue) Retry(id string, sc Scope) (*pyjson.Object, error) {
	return q.RetryWake(id, sc, false, Wake{})
}

// RetryWake is Retry with optional worker loop start and wake routing.
func (q *Queue) RetryWake(id string, sc Scope, start bool, wake Wake) (*pyjson.Object, error) {
	cfg, err := q.loadConfig()
	if err != nil {
		return nil, err
	}
	queueCfg := cfg.Value("queue").(*pyjson.Object)
	if !pyjson.Truthy(queueCfg.Value("enabled")) {
		return nil, &QueueError{Msg: "GPU queue is disabled; set queue.enabled: true in the server list", Status: 403}
	}
	if !sc.MaySubmit() {
		return nil, &Error{Status: 403, Message: "GPU job submission is not permitted for your account.", Code: CodeForbidden}
	}

	rows, err := q.query("SELECT * FROM gpu_jobs WHERE id=?", id)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, &QueueError{Msg: "GPU job not found", Status: 404}
	}
	row := rows[0]
	status := row.Str("status")
	if status != "errored" && status != "canceled" {
		return nil, &QueueError{
			Status: 409,
			Msg:    "cannot retry job " + id + " in status " + pyjson.Repr(status) + "; only errored or canceled jobs can be retried",
		}
	}

	oldServer := pytext.Strip(row.Str("server"))
	if !sc.All {
		servers, _ := cfg.Value("servers").([]any)
		if oldServer != "" {
			if !sc.Allows(oldServer) {
				return nil, errNotRegistered(oldServer)
			}
			oldServer = sc.canonical(oldServer, servers)
		} else if len(sc.filter(servers)) == 0 {
			return nil, errNoneRegistered()
		}
	}

	// Pre-retry termination gate: refuse if old instance is still alive or unverifiable.
	oldJob := public(row)
	if oldAttempt := row.Int("attempt"); oldAttempt > 0 {
		oldJob.Set("attempt", oldAttempt)
	}
	if cancelAt := row.Str("cancel_requested_at"); cancelAt != "" {
		oldJob.Set("cancel_requested_at", cancelAt)
	}
	if err := q.VerifyDeadOrKill(context.Background(), cfg, oldJob); err != nil {
		return nil, err
	}

	newID := newJobID()
	now := clock.UTCNow()
	nextAttempt := row.Int("attempt") + 1
	effectiveWake := wake
	if effectiveWake.IsZero() {
		effectiveWake = decodeWake(row.Str("wake"))
	}

	err = q.writeImmediate(func(ctx context.Context, tx sqlitedb.Querier) error {
		activeRetry, found, err := sqlitedb.QueryOne(ctx, tx,
			"SELECT id FROM gpu_jobs WHERE retry_of=? AND status IN ('queued','starting','running') LIMIT 1",
			id)
		if err != nil {
			return err
		}
		if found {
			return conflictIdemErr("idempotency conflict: an active retry for " + id + " already exists (" + activeRetry.Str("id") + ")")
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO gpu_jobs
			(id,status,created_at,updated_at,server,gpu_indices,job,project,owner,
			 session,task,command,work_dir,env_json,timeout_minutes,gpu_count,
			 min_free_memory_mb,max_utilization_pct,tags_json,error,log,log_path,wake,notified,
			 cpu_cores,min_free_ram_mb,max_cpu_pct,execution_mode,group_id,
			 depends_on_json,depend_policy,backend,external_id,external_state,
			 telemetry_level,resource_spec_json,idempotency_key,payload_hash,attempt,retry_of,max_retries)
			VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			newID, "queued", now, now, oldServer, "[]", row.Str("job"), row.Str("project"), row.Str("owner"),
			row.Str("session"), row.Str("task"), row.Str("command"), row.Str("work_dir"), row.Str("env_json"),
			row.Int("timeout_minutes"), row.Int("gpu_count"), row.Int("min_free_memory_mb"),
			row.Int("max_utilization_pct"), row.Str("tags_json"), "", "", "",
			effectiveWake.encode(), boolInt(effectiveWake.IsZero()),
			row.Int("cpu_cores"), row.Int("min_free_ram_mb"), row.Int("max_cpu_pct"),
			row.Str("execution_mode"), row.Str("group_id"), row.Str("depends_on_json"),
			row.Str("depend_policy"), row.Str("backend"), "", "",
			row.Str("telemetry_level"), row.Str("resource_spec_json"),
			"", row.Str("payload_hash"), nextAttempt, id, row.Int("max_retries"),
		)
		return err
	})
	if err != nil {
		return nil, err
	}
	if start {
		q.Start()
	}
	return q.Get(newID)
}
