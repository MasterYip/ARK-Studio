// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import "arkstudio/go/internal/remoteworker"

// groupPulseWorkers delegates to remoteworker.GroupWorkers so Home Devices
// pulse, /api/devices, Agent preamble, and sibling routing share one rule.
func groupPulseWorkers(workers []remoteworker.WorkerInfo) []groupedPulseWorker {
	grouped := remoteworker.GroupWorkers(workers)
	out := make([]groupedPulseWorker, 0, len(grouped))
	for _, g := range grouped {
		out = append(out, groupedPulseWorker{
			primary:    g.Primary,
			online:     g.Online,
			activeJobs: g.ActiveJobs,
			roots:      g.Roots,
			legacyIDs:  g.LegacyIDs,
			allIDs:     g.MemberIDs,
			lastSeenAt: g.LastSeenAt,
		})
	}
	return out
}

type groupedPulseWorker struct {
	primary    remoteworker.WorkerInfo
	online     bool
	activeJobs int
	roots      []string
	legacyIDs  []string
	allIDs     []string
	lastSeenAt string
}
