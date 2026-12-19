// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package gpu

// state_gc.go implements hourly batched TTL garbage collection of remote
// <state_dir>/<job_id> folders for terminal jobs older than
// queue.state_ttl_days (default 7 days), strictly excluding any active
// (queued/starting/running) job (T-0722 B6).

import (
	"context"
	"strings"
	"sync"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/platform/clock"
)

const (
	// DefaultStateTTLDays is the default retention for remote terminal job state folders.
	DefaultStateTTLDays      int64 = 7
	defaultStateGCInterval         = time.Hour
	maxStateGCBatchPerServer       = 200
	maxStateGCCleanedCache         = 10000
)

func buildStateGCCommand(stateDir string, jobIDs []string) string {
	dir := strings.TrimRight(strings.TrimSpace(stateDir), "/")
	if dir == "" || !strings.HasPrefix(dir, "/") || cfgContains(strings.Split(dir, "/"), "..") {
		return ""
	}
	targets := make([]string, 0, len(jobIDs))
	for _, id := range jobIDs {
		if !jobLabel(id, true) || strings.Contains(id, "/") || strings.Contains(id, "..") {
			continue
		}
		targets = append(targets, ShlexQuote(dir+"/"+id))
	}
	if len(targets) == 0 {
		return ""
	}
	return "rm -rf -- " + strings.Join(targets, " ")
}

func shellManagedBackend(server *pyjson.Object) bool {
	switch ServerBackend(server) {
	case "ssh_gpu", "ssh_exec", "local_exec":
		return true
	default:
		return false
	}
}

func (q *Queue) stateGCPeriod() time.Duration {
	if q.stateGCInterval > 0 {
		return q.stateGCInterval
	}
	return defaultStateGCInterval
}

// maybeRunStateGC runs hourly TTL GC from Tick() when the interval has elapsed.
func (q *Queue) maybeRunStateGC(cfg *pyjson.Object) {
	if cfg == nil {
		return
	}
	queueObj, _ := cfg.Value("queue").(*pyjson.Object)
	if QueueStateTTLDays(queueObj) <= 0 {
		return
	}
	now := clock.Now()
	q.gcMu.Lock()
	due := q.lastStateGC.IsZero() || now.Sub(q.lastStateGC) >= q.stateGCPeriod()
	if due {
		q.lastStateGC = now
	}
	q.gcMu.Unlock()
	if !due {
		return
	}
	_, _ = q.RunStateGC(cfg)
}

// RunStateGC deletes remote <state_dir>/<job_id> folders for terminal jobs
// older than queue.state_ttl_days (default 7), batched per server. Active
// jobs (queued/starting/running) are never touched.
func (q *Queue) RunStateGC(cfg *pyjson.Object) (int, error) {
	if cfg == nil || q.db == nil {
		return 0, nil
	}
	queueObj, _ := cfg.Value("queue").(*pyjson.Object)
	ttlDays := QueueStateTTLDays(queueObj)
	if ttlDays <= 0 {
		return 0, nil
	}
	cutoff := clock.Now().UTC().Add(-time.Duration(ttlDays) * 24 * time.Hour)

	activeRows, err := q.query("SELECT id FROM gpu_jobs WHERE status IN ('queued','starting','running')")
	if err != nil {
		return 0, err
	}
	activeIDs := make(map[string]bool, len(activeRows))
	for _, r := range activeRows {
		activeIDs[pyjson.Str(orEmpty(r.Get("id")))] = true
	}

	termRows, err := q.query("SELECT id, server, ended_at, updated_at, created_at FROM gpu_jobs " +
		"WHERE status IN ('completed','errored','canceled') ORDER BY COALESCE(ended_at, updated_at, created_at) ASC")
	if err != nil || len(termRows) == 0 {
		return 0, err
	}

	q.gcMu.Lock()
	if q.gcCleaned == nil {
		q.gcCleaned = map[string]bool{}
	}
	cleanedSnapshot := make(map[string]bool, len(q.gcCleaned))
	for k := range q.gcCleaned {
		cleanedSnapshot[k] = true
	}
	q.gcMu.Unlock()

	type serverBatch struct {
		server   *pyjson.Object
		stateDir string
		ids      []string
	}
	byServer := map[string]*serverBatch{}
	var order []string

	for _, r := range termRows {
		id := pyjson.Str(orEmpty(r.Get("id")))
		if id == "" || activeIDs[id] || cleanedSnapshot[id] || !jobLabel(id, true) {
			continue
		}
		stamp := pyjson.Str(orEmpty(r.Get("ended_at")))
		if stamp == "" {
			stamp = pyjson.Str(orEmpty(r.Get("updated_at")))
		}
		if stamp == "" {
			stamp = pyjson.Str(orEmpty(r.Get("created_at")))
		}
		ts, ok := parseISO(stamp)
		if !ok || !ts.Before(cutoff) {
			continue
		}
		srvName := pyjson.Str(orEmpty(r.Get("server")))
		if srvName == "" {
			continue
		}
		srv := findServer(cfg, srvName)
		if srv == nil || !shellManagedBackend(srv) {
			continue
		}
		batch, exists := byServer[srvName]
		if !exists {
			batch = &serverBatch{server: srv, stateDir: ServerStateDir(srv, queueObj)}
			byServer[srvName] = batch
			order = append(order, srvName)
		}
		if len(batch.ids) >= maxStateGCBatchPerServer {
			continue
		}
		batch.ids = append(batch.ids, id)
	}
	if len(order) == 0 {
		return 0, nil
	}

	results := make([]bool, len(order))
	slots := make(chan struct{}, min(maxParallelReap, len(order)))
	var wg sync.WaitGroup
	for i, name := range order {
		batch := byServer[name]
		cmd := buildStateGCCommand(batch.stateDir, batch.ids)
		if cmd == "" {
			continue
		}
		wg.Add(1)
		go func(i int, b *serverBatch, cmd string) {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			var res CommandResult
			if ServerBackend(b.server) == "local_exec" {
				if q.LocalRunner != nil {
					res = q.LocalRunner(context.Background(), cmd, 20)
				} else {
					res = RunLocalCommandContext(context.Background(), cmd, 20)
				}
			} else if q.CommandRunner != nil {
				res = q.CommandRunner(b.server, cmd, 20)
			} else {
				res = RunRemoteCommandContext(context.Background(), b.server, cmd, 20)
			}
			results[i] = res.OK()
		}(i, batch, cmd)
	}
	wg.Wait()

	totalDeleted := 0
	q.gcMu.Lock()
	if q.gcCleaned == nil {
		q.gcCleaned = map[string]bool{}
	}
	for i, name := range order {
		if !results[i] {
			continue
		}
		batch := byServer[name]
		for _, id := range batch.ids {
			q.gcCleaned[id] = true
			totalDeleted++
		}
	}
	if len(q.gcCleaned) > maxStateGCCleanedCache {
		q.gcCleaned = map[string]bool{}
	}
	q.gcMu.Unlock()
	return totalDeleted, nil
}
