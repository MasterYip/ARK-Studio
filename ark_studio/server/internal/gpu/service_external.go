// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package gpu

// service_external.go hosts Service entry points for unified queue external_watch
// jobs (cancel/unwatch options, scoped cbsec_* webhook ingestion, and queue DB
// presence checks) to keep service.go within architecture line budgets.

import (
	"os"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pyos"
	"arkstudio/go/internal/compat/pytext"
)

func (s *Service) hasQueueDBOnDisk() bool {
	dbPath := pytext.Strip(os.Getenv("ARK_GPU_QUEUE_DB"))
	if dbPath == "" {
		dbPath = pathStr(pyos.ExpandUser(s.ConfigPath())) + ".queue.sqlite3"
	}
	_, err := os.Stat(pathStr(pyos.ExpandUser(dbPath)))
	return err == nil
}

// QueueCancel is GpuService.queue_cancel.
func (s *Service) QueueCancel(id string) (*pyjson.Object, error) {
	return s.QueueCancelWithOptions(id, false)
}

// QueueCancelWithOptions cancels or unwatches a queue job.
func (s *Service) QueueCancelWithOptions(id string, unwatchOnly bool) (*pyjson.Object, error) {
	q, err := s.queueService()
	if err != nil {
		return nil, err
	}
	out, err := q.CancelWithOptions(id, unwatchOnly)
	return out, asGpuError(err, "queue_not_found")
}

// QueueApplyCallback ingests a scoped cbsec_* external webhook update.
func (s *Service) QueueApplyCallback(id, rawToken string, body *pyjson.Object) (*pyjson.Object, error) {
	q, err := s.queueService()
	if err != nil {
		return nil, err
	}
	out, err := q.ApplyExternalCallback(id, rawToken, body)
	return out, asGpuError(err, CodeCallbackUnauthorized)
}

// skipLocalServerScopeCheck reports whether body is an external_watch
// submission without a pinned local/adapter server.
func skipLocalServerScopeCheck(body *pyjson.Object) bool {
	if !IsExternalWatchBody(body) {
		return false
	}
	return body == nil || pytext.Strip(strField(body, "server")) == ""
}

// dashboardFallbackForExternalJobs builds a valid unified-queue dashboard
// when no local GPU servers are configured (config_missing / disabled /
// no_servers) yet the project has queue jobs (e.g. external_watch).
func (s *Service) dashboardFallbackForExternalJobs(project string, probeErr error) (*pyjson.Object, error) {
	if probeErr == nil {
		return nil, nil
	}
	jobs, jerr := s.QueueListWithActive(project, 200)
	if jerr != nil {
		return nil, probeErr
	}
	list, _ := jobs.Value("jobs").([]any)
	if len(list) == 0 {
		return nil, probeErr
	}
	emptyProbe := pyjson.NewObject(
		"enabled", false, "read_only", true, "servers", []any{}, "skipped", []any{}, "ranked", []any{},
		"summary", pyjson.NewObject("configured", int64(0), "probed", int64(0), "ok", int64(0),
			"failed", int64(0), "gpus", int64(0), "free_gpus", int64(0)),
	)
	return pyjson.NewObject("checked_at", "", "probe", emptyProbe, "jobs", list,
		"queue_enabled", pyjson.Truthy(jobs.Value("queue_enabled"))), nil
}
