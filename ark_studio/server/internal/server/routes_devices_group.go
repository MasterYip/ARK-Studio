// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"strings"

	"arkstudio/go/internal/remoteworker"
)

// isOutsideAllowedRootsErr matches worker-side rejection errors raised before
// any filesystem mutation or command execution starts. Retrying an authorized
// sibling in the same physical-computer group is therefore side-effect-free.
func isOutsideAllowedRootsErr(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "is outside device allowed roots") ||
		strings.Contains(msg, "is outside allowed work_roots")
}

// groupedDeviceIDs resolves an authorized sibling target within the same
// physical-computer group as requestedID. Every candidate must independently
// pass requireDeviceTargetAllowed under sc, so cross-owner or cross-scope
// routing is never possible.
func (c *reqCtx) groupedDeviceCandidateIDs(sc remoteworker.DeviceAccessScope, requestedID string, write bool) []string {
	if c.app.Workers == nil {
		return []string{requestedID}
	}
	gw, ok := remoteworker.GroupForID(c.app.Workers.ListVisibleWorkers(sc), requestedID)
	if !ok {
		return []string{requestedID}
	}
	out := make([]string, 0, len(gw.MemberIDs))
	if c.requireDeviceTargetAllowed(sc, requestedID, write) == nil {
		out = append(out, requestedID)
	}
	for _, mid := range gw.MemberIDs {
		if mid == requestedID {
			continue
		}
		if c.requireDeviceTargetAllowed(sc, mid, write) == nil {
			out = append(out, mid)
		}
	}
	if len(out) == 0 {
		return []string{requestedID}
	}
	return out
}

// groupedExecCandidateIDs orders the best static match first (covering modern
// workers that report capabilities.work_roots), followed by remaining online,
// allow_exec, authorized siblings so legacy workers (caps=nil) also route
// transparently across roots on the same physical computer.
func (c *reqCtx) groupedExecCandidateIDs(sc remoteworker.DeviceAccessScope, requestedID, cwd string) []string {
	if c.app.Workers == nil {
		return []string{requestedID}
	}
	gw, ok := remoteworker.GroupForID(c.app.Workers.ListVisibleWorkers(sc), requestedID)
	if !ok {
		return []string{requestedID}
	}
	first := remoteworker.ResolveExecTarget(gw, requestedID, cwd, func(id string) bool {
		return c.requireDeviceTargetAllowed(sc, id, true) == nil
	})
	return orderGroupedCandidates(gw, first, func(m remoteworker.WorkerInfo) bool {
		return m.Online && m.AllowExec && c.requireDeviceTargetAllowed(sc, m.ID, true) == nil
	})
}

// groupedFSCandidateIDs orders the best static match first, followed by other
// online, authorized siblings (writable when write=true) so legacy workers
// without reported capabilities.work_roots transparently serve sibling roots.
func (c *reqCtx) groupedFSCandidateIDs(sc remoteworker.DeviceAccessScope, requestedID, rawPath string, write bool) []string {
	if c.app.Workers == nil {
		return []string{requestedID}
	}
	gw, ok := remoteworker.GroupForID(c.app.Workers.ListVisibleWorkers(sc), requestedID)
	if !ok {
		return []string{requestedID}
	}
	first := remoteworker.ResolveFSTarget(gw, requestedID, rawPath, write, func(id string) bool {
		return c.requireDeviceTargetAllowed(sc, id, write) == nil
	})
	return orderGroupedCandidates(gw, first, func(m remoteworker.WorkerInfo) bool {
		return m.Online && (!write || !m.ReadOnly) && c.requireDeviceTargetAllowed(sc, m.ID, write) == nil
	})
}

func orderGroupedCandidates(gw remoteworker.GroupedWorker, first string, eligible func(remoteworker.WorkerInfo) bool) []string {
	out := make([]string, 0, len(gw.Members))
	seen := map[string]bool{}
	if first != "" {
		for _, m := range gw.Members {
			if m.ID == first && eligible(m) {
				out = append(out, m.ID)
				seen[m.ID] = true
				break
			}
		}
	}
	for _, m := range gw.Members {
		if !seen[m.ID] && eligible(m) {
			out = append(out, m.ID)
			seen[m.ID] = true
		}
	}
	if len(out) == 0 && first != "" {
		return []string{first}
	}
	return out
}

func (c *reqCtx) resolveGroupedExecTarget(sc remoteworker.DeviceAccessScope, requestedID, cwd string) string {
	return c.groupedExecCandidateIDs(sc, requestedID, cwd)[0]
}

func (c *reqCtx) resolveGroupedFSTarget(sc remoteworker.DeviceAccessScope, requestedID, rawPath string, write bool) string {
	return c.groupedFSCandidateIDs(sc, requestedID, rawPath, write)[0]
}
