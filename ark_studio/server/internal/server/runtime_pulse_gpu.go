// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"math"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
)

type activeGPUJob struct {
	id         string
	externalID string
	server     string
	gpuIndices []int64
	label      string
	taskRef    string
}

type gpuSlotOwnership struct {
	ownMemMb      int64
	ownMemPct     int64
	ownUtilPct    int64
	utilEstimated bool
	isOurs        bool
	taskLabels    []any
}

// computeGPUSlotOwnership mirrors ark_studio/web/js/gpu-model.js gpuOwnership():
//   - matches processes on gpuIdx by canonical job.id (preferred) OR job.external_id,
//     always normalizing back to canonical job.id even when gpu_indices is empty;
//   - preserves allocated-only fallback when gpu_indices includes gpuIdx and no
//     host-visible processes are reported (e.g. containerized jobs).
func computeGPUSlotOwnership(gpuIdx, util, memUsed, memTot int64, procs []any, srvJobs []activeGPUJob, procUtilAvail bool) gpuSlotOwnership {
	allocatedByID := map[string]activeGPUJob{}
	lookupByKey := map[string]activeGPUJob{}
	for _, aj := range srvJobs {
		if containsInt64(aj.gpuIndices, gpuIdx) {
			allocatedByID[aj.id] = aj
		}
		if aj.id != "" {
			lookupByKey[aj.id] = aj
		}
	}
	for _, aj := range srvJobs {
		ext := strings.TrimSpace(aj.externalID)
		if ext != "" {
			if _, exists := lookupByKey[ext]; !exists {
				lookupByKey[ext] = aj
			}
		}
	}

	var ownMemMb int64
	var ownSMSum int64
	allSMMeasured := true
	ownedProcCount := 0
	ownedJobIDs := map[string]bool{}
	for _, praw := range procs {
		pr, ok := praw.(*pyjson.Object)
		if !ok {
			continue
		}
		if int64Of(pr.Value("gpu_index")) != gpuIdx {
			continue
		}
		rawKey := strings.TrimSpace(pyjson.Str(pr.Value("job_id")))
		if rawKey == "" {
			continue
		}
		aj, ok := lookupByKey[rawKey]
		if !ok {
			continue
		}
		ownedProcCount++
		ownedJobIDs[aj.id] = true
		if pr.Value("memory_mb") != nil {
			ownMemMb += int64Of(pr.Value("memory_mb"))
		}
		if pr.Value("sm_pct") == nil {
			allSMMeasured = false
		} else {
			ownSMSum += int64Of(pr.Value("sm_pct"))
		}
	}

	var ownUtilPct int64
	utilEstimated := false
	if procUtilAvail && ownedProcCount > 0 && allSMMeasured {
		ownUtilPct = clampPctInt(ownSMSum)
	} else if ownedProcCount > 0 {
		utilEstimated = true
		if memUsed > 0 {
			ratio := float64(ownMemMb) / float64(memUsed)
			if ratio > 1 {
				ratio = 1
			}
			ownUtilPct = clampPctInt(int64(math.Round(float64(util) * ratio)))
		}
	}

	ownMemPct := int64(0)
	if memTot > 0 && ownMemMb > 0 {
		ownMemPct = clampPctInt(int64(math.Round(float64(ownMemMb) * 100.0 / float64(memTot))))
	}

	taskLabels := []any{}
	seenLabel := map[string]bool{}
	addTaskLabel := func(lbl string) {
		lbl = strings.TrimSpace(lbl)
		if lbl != "" && !seenLabel[lbl] {
			seenLabel[lbl] = true
			taskLabels = append(taskLabels, lbl)
		}
	}
	for _, aj := range srvJobs {
		if ownedJobIDs[aj.id] {
			addTaskLabel(aj.label)
		}
	}
	if len(taskLabels) == 0 && len(allocatedByID) > 0 {
		for _, aj := range srvJobs {
			if _, ok := allocatedByID[aj.id]; ok {
				addTaskLabel(aj.label)
			}
		}
	}

	return gpuSlotOwnership{
		ownMemMb:      ownMemMb,
		ownMemPct:     ownMemPct,
		ownUtilPct:    ownUtilPct,
		utilEstimated: utilEstimated,
		isOurs:        ownedProcCount > 0 || len(allocatedByID) > 0,
		taskLabels:    taskLabels,
	}
}
