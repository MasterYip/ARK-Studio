// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package gpu

// service_retry.go exposes GPU queue retry methods on Service (split from
// service.go to respect the architecture ratchet ceiling).

import "arkstudio/go/internal/compat/pyjson"

// QueueRetry retries an errored or canceled GPU job with unscoped access.
func (s *Service) QueueRetry(id string) (*pyjson.Object, error) {
	return s.QueueRetryWake(Unscoped(), id, Wake{})
}

// QueueRetryFor retries an errored or canceled GPU job within a project scope.
func (s *Service) QueueRetryFor(sc Scope, id string) (*pyjson.Object, error) {
	return s.QueueRetryWake(sc, id, Wake{})
}

// QueueRetryWake retries an errored or canceled GPU job within a project scope
// and records wake routing for the new attempt.
func (s *Service) QueueRetryWake(sc Scope, id string, wake Wake) (*pyjson.Object, error) {
	q, err := s.queueService()
	if err != nil {
		return nil, err
	}
	out, err := q.RetryWake(id, sc, !s.Replay, wake)
	return out, asGpuError(err, "queue_invalid")
}
