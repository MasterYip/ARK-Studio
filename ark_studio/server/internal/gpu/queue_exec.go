// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package gpu

// GPU job launch, reap loop, dependency evaluation, and scheduler tick (split from queue.go).

import (
	"context"
	"strconv"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
	"arkstudio/go/internal/platform/clock"
	"arkstudio/go/internal/sqlitedb"
)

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
func (q *Queue) launch(job, server *pyjson.Object, gpus []*pyjson.Object, cfg *pyjson.Object, dispatchToken string) error {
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
	// One-shot reconcile on ambiguous launch failure: if the remote host or
	// worker actually started the job before transport failed, adopt it (or
	// cancel it below if Cancel() won the race while launch was in flight).
	if res.Status == "errored" && !res.Reconciled {
		kind := backend.Kind()
		if kind == "ssh_gpu" || kind == "ssh_exec" || kind == "local_exec" || kind == "worker_tunnel" || res.ExternalID != "" {
			pollJob := job.Copy()
			if res.ExternalID != "" {
				pollJob.Set("external_id", res.ExternalID)
			}
			if pollRes, pollErr := backend.Poll(context.Background(), server, pollJob, cfg); pollErr == nil && !pollRes.Unknown && pollRes.Status == "running" {
				res.Status = "running"
				if pollRes.PID > 0 {
					res.PID = pollRes.PID
					if res.PGID == 0 {
						res.PGID = pollRes.PID
					}
				}
				if pollRes.LogPath != "" {
					res.LogPath = pollRes.LogPath
				}
				res.Error = ""
			}
		}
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
		_, err := q.execAffected(`UPDATE gpu_jobs SET status='errored', updated_at=?, ended_at=?,
                              error=?, log_path=?, log=?, backend=?, telemetry_level=?
                              WHERE id=? AND status='starting' AND dispatch_token=?`,
			now, now, pytext.Prefix(msg, 500), res.LogPath, res.LogTail, backend.Kind(), tl, job.Value("id"), dispatchToken)
		return err
	}
	status := res.Status
	if status == "" {
		status = "running"
	}
	var startedAt any
	var heartbeatAt any
	if status == "running" {
		startedAt = now
		heartbeatAt = now
	}
	var pidVal any
	var pgidVal any
	if res.PID > 0 {
		pidVal = res.PID
		if res.PGID > 0 {
			pgidVal = res.PGID
		} else {
			pgidVal = res.PID
		}
	} else if res.PGID > 0 {
		pgidVal = res.PGID
	}
	n, err := q.execAffected(`UPDATE gpu_jobs SET status=?, updated_at=?, pid=?, pgid=?, started_at=?,
                          last_heartbeat_at=?, poll_failures=0, log_path=?, backend=?,
                          external_id=?, external_state=?, telemetry_level=?
                          WHERE id=? AND status='starting' AND dispatch_token=? AND cancel_requested_at IS NULL`,
		status, now, pidVal, pgidVal, startedAt, heartbeatAt, res.LogPath,
		backend.Kind(), res.ExternalID, res.ExternalState, tl, job.Value("id"), dispatchToken)
	if err != nil {
		return err
	}
	// Cancel-vs-Launch race: Cancel() transitioned the job while backend.Launch
	// was in flight. Kill the newly spawned process immediately so it never
	// runs as an orphan or resurrects a canceled job.
	if n == 0 && (status == "running" || res.ExternalID != "" || res.PID > 0) {
		cancelJob := job.Copy()
		if res.PID > 0 {
			cancelJob.Set("pid", res.PID)
		}
		if pgidVal != nil {
			cancelJob.Set("pgid", pgidVal)
		}
		if res.ExternalID != "" {
			cancelJob.Set("external_id", res.ExternalID)
		}
		if res.LogPath != "" {
			cancelJob.Set("log_path", res.LogPath)
		}
		cancelErr := backend.Cancel(context.Background(), server, cancelJob, cfg)
		if cancelErr == nil {
			_ = q.exec(`UPDATE gpu_jobs SET pid=COALESCE(pid, ?), pgid=COALESCE(pgid, ?),
				external_id=CASE WHEN external_id='' THEN ? ELSE external_id END,
				cancel_requested_at=NULL WHERE id=?`,
				pidVal, pgidVal, res.ExternalID, job.Value("id"))
		} else {
			_ = q.exec(`UPDATE gpu_jobs SET pid=COALESCE(pid, ?), pgid=COALESCE(pgid, ?),
				external_id=CASE WHEN external_id='' THEN ? ELSE external_id END,
				cancel_requested_at=COALESCE(cancel_requested_at, ?) WHERE id=?`,
				pidVal, pgidVal, res.ExternalID, now, job.Value("id"))
		}
	}
	return nil
}

const (
	startingStaleAfter      = 90 * time.Second
	unknownPollFailureLimit = 3
)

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
		backend := q.backendFor(server)
		res, err := backend.Poll(context.Background(), server, job, cfg)
		if err != nil {
			return err
		}
		if res.Unknown {
			failures := row.Int("poll_failures") + 1
			if failures < unknownPollFailureLimit {
				if err := q.exec(`UPDATE gpu_jobs SET poll_failures=? WHERE id=? AND status='starting'`,
					failures, job.Value("id")); err != nil {
					return err
				}
				continue
			}
			// Best-effort cancel before declaring stale starting job errored.
			_ = backend.Cancel(context.Background(), server, job, cfg)
			msg := "stale starting job: launch interrupted"
			if res.Error != "" {
				msg += " (" + res.Error + ")"
			}
			if err := q.exec(`UPDATE gpu_jobs SET status='errored', exit_code=-1, poll_failures=?, updated_at=?, ended_at=?, error=?
				WHERE id=? AND status='starting'`,
				failures, now, now, pytext.Prefix(msg, 500), job.Value("id")); err != nil {
				return err
			}
			continue
		}
		if res.Status == "running" && res.PID > 0 {
			if err := q.exec(`UPDATE gpu_jobs SET status='running', pid=?, pgid=COALESCE(pgid, ?),
				started_at=COALESCE(started_at, ?), last_heartbeat_at=?, poll_failures=0, updated_at=?, log_path=?
				WHERE id=? AND status='starting'`,
				res.PID, res.PID, now, now, now, res.LogPath, job.Value("id")); err != nil {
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
		if err := q.exec(`UPDATE gpu_jobs SET status=?, exit_code=?, poll_failures=0, updated_at=?, ended_at=?, error=?, log=?, log_path=?
			WHERE id=? AND status='starting'`,
			status, code, now, now, pytext.Prefix(errText, 500), res.LogTail, res.LogPath, job.Value("id")); err != nil {
			return err
		}
	}
	return nil
}

// reapPendingCancels delivers deferred kill requests for jobs whose initial
// Cancel() ran while the job was starting or its host/worker was unreachable.
func (q *Queue) reapPendingCancels(cfg *pyjson.Object) error {
	rows, err := q.query("SELECT * FROM gpu_jobs WHERE cancel_requested_at IS NOT NULL AND status IN ('canceled','starting','running')")
	if err != nil || len(rows) == 0 {
		return err
	}
	for _, row := range rows {
		job := public(row)
		id := pyjson.Str(orEmpty(job.Value("id")))
		server := findServer(cfg, job.Value("server"))
		if server == nil {
			_ = q.exec("UPDATE gpu_jobs SET cancel_requested_at=NULL WHERE id=?", id)
			continue
		}
		if cancelErr := q.backendFor(server).Cancel(context.Background(), server, job, cfg); cancelErr != nil {
			continue
		}
		now := clock.UTCNow()
		if row.Str("status") != "canceled" {
			_, _ = q.execAffected(
				`UPDATE gpu_jobs SET status='canceled', updated_at=?, ended_at=?, error=?, cancel_requested_at=NULL
				 WHERE id=? AND status IN ('queued','starting','running')`,
				now, now, "canceled by user", id)
		} else {
			_ = q.exec("UPDATE gpu_jobs SET cancel_requested_at=NULL WHERE id=?", id)
		}
	}
	return nil
}

// reap is GpuQueue._reap: polls all running jobs and all external-scheduler
// tracked jobs through their configured Backend.
func (q *Queue) reap(cfg *pyjson.Object) error {
	if err := q.reapPendingCancels(cfg); err != nil {
		return err
	}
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
		now := clock.UTCNow()
		prevStatus := pyjson.Str(orEmpty(job.Value("status")))
		if res.Unknown {
			failures := row.Int("poll_failures") + 1
			if prevStatus == "running" && failures >= unknownPollFailureLimit {
				if started, ok := parseISO(pyjson.Str(orEmpty(job.Value("started_at")))); ok {
					elapsed := clock.Now().Sub(started).Seconds()
					timeout, _ := job.Value("timeout_minutes").(int64)
					if timeout > 0 && elapsed > float64(timeout*60) {
						msg := "job timed out while host was unreachable"
						if res.Error != "" {
							msg += " (" + res.Error + ")"
						}
						if err := q.exec(`UPDATE gpu_jobs SET status='errored', exit_code=-1, poll_failures=?,
							updated_at=?, ended_at=?, error=? WHERE id=? AND status IN ('queued','starting','running')`,
							failures, now, now, pytext.Prefix(msg, 500), job.Value("id")); err != nil {
							return err
						}
						continue
					}
				}
			}
			if err := q.exec(`UPDATE gpu_jobs SET poll_failures=? WHERE id=? AND status IN ('queued','starting','running')`,
				failures, job.Value("id")); err != nil {
				return err
			}
			continue
		}
		if res.Status == "queued" || res.Status == "starting" || res.Status == "running" {
			// Enforce wall-clock timeout only for jobs already running with started_at stamped.
			if res.Status == "running" && prevStatus == "running" {
				if started, ok := parseISO(pyjson.Str(orEmpty(job.Value("started_at")))); ok {
					elapsed := clock.Now().Sub(started).Seconds()
					timeout, _ := job.Value("timeout_minutes").(int64)
					if timeout > 0 && elapsed > float64(timeout*60) {
						var cancelReq any
						if cancelErr := backend.Cancel(context.Background(), server, job, cfg); cancelErr != nil {
							cancelReq = now
						}
						if err := q.exec(`UPDATE gpu_jobs SET status='errored', exit_code=-1, poll_failures=0, updated_at=?, ended_at=?,
							external_state=?, error=?, cancel_requested_at=COALESCE(?, cancel_requested_at)
							WHERE id=? AND status IN ('queued','starting','running')`,
							now, now, res.ExternalState, "remote process exited with code -1", cancelReq, job.Value("id")); err != nil {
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
					started_at=COALESCE(?, started_at), last_heartbeat_at=?, poll_failures=0, updated_at=?
					WHERE id=? AND status IN ('queued','starting','running')`,
					res.Status, res.ExternalState, logPath, startedAt, now, now, job.Value("id")); err != nil {
					return err
				}
			} else if res.Status == "running" {
				if err := q.exec(`UPDATE gpu_jobs SET poll_failures=0, last_heartbeat_at=?
					WHERE id=? AND status='running'`,
					now, job.Value("id")); err != nil {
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
		if err := q.exec(`UPDATE gpu_jobs SET status=?, exit_code=?, external_state=?, poll_failures=0, updated_at=?,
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
	cfg, err := q.loadConfig()
	if err != nil {
		return err
	}
	queue := cfg.Value("queue").(*pyjson.Object)
	if !pyjson.Truthy(queue.Value("enabled")) {
		return nil
	}
	// Cross-process / multi-instance single-writer dispatcher lease.
	held, err := q.acquireOrRenewLease()
	if err != nil {
		return err
	}
	if !held {
		return nil
	}
	defer q.NotifyFinished() // wake.go: whoever waits for a job that ended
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
		dispatchToken := newDispatchToken()
		affected, err := q.execAffected(`UPDATE gpu_jobs SET status='starting', server=?, gpu_indices=?,
                                  backend=?, telemetry_level=?,
                                  attempt=CASE WHEN retry_of != '' AND attempt > 0 THEN attempt ELSE attempt + 1 END,
                                  dispatch_token=?, updated_at=?, started_at=NULL WHERE id=? AND status='queued'`,
			name, string(pyjson.Dumps(indices)), backend.Kind(), tl,
			dispatchToken, now, job.Value("id"))
		if err != nil {
			return err
		}
		if affected == 0 {
			continue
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
		if err := q.launch(job, sel.server, sel.gpus, cfg, dispatchToken); err != nil {
			return err
		}
	}
	return nil
}
