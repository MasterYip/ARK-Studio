// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package org

import (
	"encoding/json"
	"sort"
)

// capabilitiesUpgrade reports whether invite grants at least one boolean capability
// (or broader GPU server allowlist) that cur does not already have.
func capabilitiesUpgrade(cur, invite Capabilities) bool {
	if (invite.EditGraph && !cur.EditGraph) ||
		(invite.EditFiles && !cur.EditFiles) ||
		(invite.RunAgents && !cur.RunAgents) ||
		(invite.UseGPU && !cur.UseGPU) ||
		(invite.ManageProject && !cur.ManageProject) ||
		(invite.ManageMembers && !cur.ManageMembers) {
		return true
	}
	if invite.UseGPU && cur.UseGPU && len(cur.AllowedGPUServers) > 0 {
		if len(invite.AllowedGPUServers) == 0 {
			return true
		}
		have := map[string]bool{}
		for _, s := range cur.AllowedGPUServers {
			have[s] = true
		}
		for _, s := range invite.AllowedGPUServers {
			if !have[s] {
				return true
			}
		}
	}
	return false
}

// mergeUpgradedCapabilitiesJSON computes the minimal capabilities_json overrides on top
// of basePerm representing the union of existing and invited capabilities.
func mergeUpgradedCapabilitiesJSON(cur, invite Capabilities, basePerm string) string {
	merged := Capabilities{
		EditGraph:     cur.EditGraph || invite.EditGraph,
		EditFiles:     cur.EditFiles || invite.EditFiles,
		RunAgents:     cur.RunAgents || invite.RunAgents,
		UseGPU:        cur.UseGPU || invite.UseGPU,
		ManageProject: cur.ManageProject || invite.ManageProject,
		ManageMembers: cur.ManageMembers || invite.ManageMembers,
	}
	if merged.UseGPU {
		switch {
		case cur.UseGPU && len(cur.AllowedGPUServers) == 0:
		case invite.UseGPU && len(invite.AllowedGPUServers) == 0:
		default:
			seen := map[string]bool{}
			for _, s := range cur.AllowedGPUServers {
				seen[s] = true
			}
			for _, s := range invite.AllowedGPUServers {
				seen[s] = true
			}
			for s := range seen {
				merged.AllowedGPUServers = append(merged.AllowedGPUServers, s)
			}
			sort.Strings(merged.AllowedGPUServers)
		}
	}
	defaults := DefaultCapabilities(basePerm)
	ov := CapabilityOverrides{}
	if merged.EditGraph != defaults.EditGraph {
		v := merged.EditGraph
		ov.EditGraph = &v
	}
	if merged.EditFiles != defaults.EditFiles {
		v := merged.EditFiles
		ov.EditFiles = &v
	}
	if merged.RunAgents != defaults.RunAgents {
		v := merged.RunAgents
		ov.RunAgents = &v
	}
	if merged.UseGPU != defaults.UseGPU {
		v := merged.UseGPU
		ov.UseGPU = &v
	}
	if merged.ManageProject != defaults.ManageProject {
		v := merged.ManageProject
		ov.ManageProject = &v
	}
	if merged.ManageMembers != defaults.ManageMembers {
		v := merged.ManageMembers
		ov.ManageMembers = &v
	}
	if merged.UseGPU && len(merged.AllowedGPUServers) > 0 {
		list := append([]string(nil), merged.AllowedGPUServers...)
		ov.AllowedGPUServers = &list
	}
	raw, err := json.Marshal(ov)
	if err != nil {
		return "{}"
	}
	return string(raw)
}
