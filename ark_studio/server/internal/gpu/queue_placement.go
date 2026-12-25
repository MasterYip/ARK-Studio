// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package gpu

// GPU/CPU/RAM occupancy accounting, server probing, and placement selection (split from queue.go).

import (
	"context"
	"sync"

	"arkstudio/go/internal/compat/pyjson"
)

type gpuKey struct {
	server string
	index  int64
}

func indicesOf(raw any) []int64 {
	text := pyjson.Str(raw)
	if !pyjson.Truthy(raw) {
		text = "[]"
	}
	v, err := pyjson.Loads(text)
	if err != nil {
		return nil
	}
	list, _ := v.([]any)
	var out []int64
	for _, item := range list {
		switch x := item.(type) {
		case int64:
			out = append(out, x)
		case float64:
			out = append(out, int64(x))
		}
	}
	return out
}

func (q *Queue) activeByGPU() (map[gpuKey]int64, error) {
	rows, err := q.query("SELECT server, gpu_indices FROM gpu_jobs WHERE status IN ('starting','running') AND execution_mode != 'external_watch'")
	if err != nil {
		return nil, err
	}
	active := map[gpuKey]int64{}
	for _, r := range rows {
		for _, index := range indicesOf(r.Get("gpu_indices")) {
			active[gpuKey{pyjson.Str(orEmpty(r.Get("server"))), index}]++
		}
	}
	return active, nil
}

type jobGPU struct {
	server string
	index  int64
	job    string
}

func (q *Queue) reservedByGPU(results []*pyjson.Object) (map[gpuKey]int64, error) {
	observed := map[jobGPU]int64{}
	for _, result := range results {
		system, _ := result.Value("system").(*pyjson.Object)
		if system == nil {
			continue
		}
		procs, _ := system.Value("processes").([]any)
		for _, item := range procs {
			p := item.(*pyjson.Object)
			if !pyjson.Truthy(p.Value("job_id")) || p.Value("gpu_index") == nil {
				continue
			}
			mem, _ := p.Value("memory_mb").(int64)
			key := jobGPU{pyjson.Str(result.Value("server")), p.Value("gpu_index").(int64), pyjson.Str(p.Value("job_id"))}
			observed[key] += max(0, mem)
		}
	}
	rows, err := q.query("SELECT id, server, gpu_indices, min_free_memory_mb FROM gpu_jobs " +
		"WHERE status IN ('starting','running') AND execution_mode != 'external_watch'")
	if err != nil {
		return nil, err
	}
	reserved := map[gpuKey]int64{}
	for _, r := range rows {
		for _, index := range indicesOf(r.Get("gpu_indices")) {
			key := gpuKey{pyjson.Str(orEmpty(r.Get("server"))), index}
			claim, _ := r.Get("min_free_memory_mb").(int64)
			reserved[key] += max(0, claim-observed[jobGPU{key.server, index, pyjson.Str(r.Get("id"))}])
		}
	}
	return reserved, nil
}

func (q *Queue) activeCPUAndReservedRAM() (map[string]int64, map[string]int64, error) {
	rows, err := q.query("SELECT server, status, gpu_count, min_free_ram_mb FROM gpu_jobs WHERE status IN ('starting','running') AND execution_mode != 'external_watch'")
	if err != nil {
		return nil, nil, err
	}
	activeCPU := map[string]int64{}
	reservedRAM := map[string]int64{}
	for _, r := range rows {
		srv := pyjson.Str(orEmpty(r.Get("server")))
		if srv == "" {
			continue
		}
		if gc, _ := r.Get("gpu_count").(int64); gc == 0 {
			activeCPU[srv]++
		}
		if pyjson.Str(orEmpty(r.Get("status"))) == "starting" {
			if ram, _ := r.Get("min_free_ram_mb").(int64); ram > 0 {
				reservedRAM[srv] += ram
			}
		}
	}
	return activeCPU, reservedRAM, nil
}

func (q *Queue) probe(cfg *pyjson.Object) ([]*pyjson.Object, error) {
	servers, _ := cfg.Value("servers").([]any)
	var active []*pyjson.Object
	for _, item := range servers {
		server := item.(*pyjson.Object)
		if v, ok := server.Get("enabled"); ok && !pyjson.Truthy(v) {
			continue
		}
		active = append(active, server)
	}
	if len(active) == 0 {
		return nil, nil
	}
	results := make([]*pyjson.Object, len(active))
	errs := make([]error, len(active))
	slots := make(chan struct{}, min(maxParallelProbes, len(active)))
	var wg sync.WaitGroup
	for i, server := range active {
		wg.Add(1)
		go func(i int, server *pyjson.Object) {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			timeout, _ := server.Value("timeout_seconds").(int64)
			b := q.backendFor(server)
			if mb, ok := b.(mountAwareQueueBackend); ok {
				paths := DataPaths(cfg, pyjson.Str(server.Value("name")))
				results[i], errs[i] = mb.ProbeForQueueWithPaths(context.Background(), server, int(timeout), paths)
			} else {
				results[i], errs[i] = b.ProbeForQueue(context.Background(), server, int(timeout))
			}
		}(i, server)
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			return nil, err
		}
	}
	if q.onProbe != nil {
		q.onProbe(results)
	}
	return results, nil
}

type selection struct {
	server *pyjson.Object
	gpus   []*pyjson.Object
}

func tagsSubset(job []any, server *pyjson.Object) bool {
	have := map[string]bool{}
	if list, ok := server.Value("tags").([]any); ok {
		for _, t := range list {
			have[pyjson.Str(t)] = true
		}
	}
	for _, t := range job {
		if !have[pyjson.Str(t)] {
			return false
		}
	}
	return true
}

func hostCPURAMMetrics(result *pyjson.Object) (cores int64, hasCores bool, cpuPct float64, hasCPU bool, availRAM float64, hasRAM bool) {
	sys, _ := result.Value("system").(*pyjson.Object)
	if sys == nil {
		return
	}
	if c, ok := sys.Value("cores").(int64); ok && c > 0 {
		cores, hasCores = c, true
	}
	if v, ok := optFloat(sys.Value("cpu_percent")); ok {
		cpuPct, hasCPU = v, true
	} else if v, ok := optFloat(sys.Value("cpu_load_pct")); ok {
		cpuPct, hasCPU = v, true
	}
	if v, ok := optFloat(sys.Value("memory_available_mb")); ok {
		availRAM, hasRAM = v, true
	} else if v, ok := optFloat(sys.Value("memory_free_mb")); ok {
		availRAM, hasRAM = v, true
	}
	return
}

func hostSatisfiesCPURAM(job, queue, server, result *pyjson.Object, activeCPU, reservedRAM map[string]int64, enforceCPUJobCap bool) (bool, float64, float64) {
	name := pyjson.Str(server.Value("name"))
	if enforceCPUJobCap {
		if capJobs := QueueMaxCPUJobsPerHost(queue); capJobs > 0 && activeCPU[name] >= capJobs {
			return false, 0, 0
		}
	}
	needCores, _ := job.Value("cpu_cores").(int64)
	needRAM, _ := job.Value("min_free_ram_mb").(int64)
	maxCPUPct, okMax := job.Value("max_cpu_pct").(int64)
	if !okMax || maxCPUPct <= 0 {
		maxCPUPct = 100
	}
	cores, hasCores, cpuPct, hasCPU, availRAM, hasRAM := hostCPURAMMetrics(result)
	freeRAM := availRAM - float64(reservedRAM[name])
	if freeRAM < 0 {
		freeRAM = 0
	}
	if needCores > 0 && (!hasCores || cores < needCores) {
		return false, 0, 0
	}
	if needRAM > 0 && (!hasRAM || freeRAM < float64(needRAM)) {
		return false, 0, 0
	}
	if maxCPUPct < 100 && (!hasCPU || cpuPct > float64(maxCPUPct)) {
		return false, 0, 0
	}
	if !hasCPU {
		cpuPct = 0
	}
	return true, cpuPct, freeRAM
}

func isExternalBackend(server *pyjson.Object) bool {
	b := ServerBackend(server)
	return b == "slurm" || b == "external_script"
}

// selectGPUs is GpuQueue._select (backward-compatible wrapper around selectPlacement).
func selectGPUs(job *pyjson.Object, cfg *pyjson.Object, results []*pyjson.Object, active, reserved map[gpuKey]int64) *selection {
	return selectPlacement(job, cfg, results, active, reserved, nil, nil)
}

// selectPlacement chooses the best server (and GPU indices when gpu_count > 0
// in managed mode) for a queued job, handling GPU, CPU (gpu_count == 0),
// GPU+CPU mixed constraints, direct execution mode, and external schedulers.
func selectPlacement(job *pyjson.Object, cfg *pyjson.Object, results []*pyjson.Object,
	active, reserved map[gpuKey]int64, activeCPU, reservedRAM map[string]int64) *selection {
	queue := cfg.Value("queue").(*pyjson.Object)
	claim, _ := job.Value("min_free_memory_mb").(int64)
	maxUtil, _ := job.Value("max_utilization_pct").(int64)
	count, _ := job.Value("gpu_count").(int64)
	execMode := pyjson.Str(orEmpty(job.Value("execution_mode")))
	if execMode == "" {
		execMode = "managed"
	}
	needCores, _ := job.Value("cpu_cores").(int64)
	needRAM, _ := job.Value("min_free_ram_mb").(int64)
	maxCPUPct, okMax := job.Value("max_cpu_pct").(int64)
	if !okMax || maxCPUPct <= 0 {
		maxCPUPct = 100
	}
	hasCPUConstraints := needCores > 0 || needRAM > 0 || maxCPUPct < 100
	jobServer := job.Value("server")
	jobTags, _ := job.Value("tags").([]any)

	var best *selection
	var bestScore tuple
	for _, result := range results {
		probeOK := pyjson.Truthy(result.Value("ok"))
		if !probeOK {
			// Direct mode without CPU/RAM constraints can still launch arbitrary commands
			// on a reachable host whose nvidia-smi probe failed (e.g. NVML permission denied).
			if execMode != "direct" || hasCPUConstraints {
				continue
			}
			errObj, _ := result.Value("error").(*pyjson.Object)
			errKind := ""
			if errObj != nil {
				errKind = pyjson.Str(orEmpty(errObj.Value("kind")))
			}
			if errKind == "unreachable" || errKind == "timeout" || errKind == "auth_failed" ||
				errKind == "worker_offline" || errKind == "worker_unavailable" || errKind == "probe_busy" {
				continue
			}
		}
		if IsMountUnhealthy(result) {
			continue
		}
		if pyjson.Truthy(jobServer) && result.Value("server") != jobServer {
			continue
		}
		server := findServer(cfg, result.Value("server"))
		if server == nil || ServerNoDispatch(server) {
			continue
		}
		if len(jobTags) > 0 && !tagsSubset(jobTags, server) {
			continue
		}
		name := pyjson.Str(server.Value("name"))

		// 1. External schedulers (slurm / external_script): scheduler handles
		// resource placement directly, no host VRAM/CPU probe checks required.
		if isExternalBackend(server) {
			score := tuple{int64(2), 0.0, 0.0, name}
			if best == nil || tupleLt(score, bestScore) {
				best, bestScore = &selection{server: server}, score
			}
			continue
		}

		// 2. Direct arbitrary command mode: bypass GPU VRAM/slot placement.
		if execMode == "direct" {
			cpuPct, freeRAM := 0.0, 0.0
			tier := int64(0)
			if !probeOK {
				tier = 1
			}
			if hasCPUConstraints {
				ok, cp, fr := hostSatisfiesCPURAM(job, queue, server, result, activeCPU, reservedRAM, false)
				if !ok {
					continue
				}
				cpuPct, freeRAM = cp, fr
			} else if probeOK {
				_, _, cp, _, ar, _ := hostCPURAMMetrics(result)
				cpuPct, freeRAM = cp, max(0.0, ar-float64(reservedRAM[name]))
			}
			score := tuple{tier, cpuPct, -freeRAM, name}
			if best == nil || tupleLt(score, bestScore) {
				best, bestScore = &selection{server: server}, score
			}
			continue
		}

		// 3. Managed CPU-only job (gpu_count == 0): rank by CPU load / free RAM.
		if count <= 0 {
			ok, cpuPct, freeRAM := hostSatisfiesCPURAM(job, queue, server, result, activeCPU, reservedRAM, true)
			if !ok {
				continue
			}
			// Prefer dedicated non-GPU hosts slightly only on tie? Rank primarily by lowest CPU load & highest free RAM.
			score := tuple{int64(0), cpuPct, -freeRAM, name}
			if best == nil || tupleLt(score, bestScore) {
				best, bestScore = &selection{server: server}, score
			}
			continue
		}

		// 4. Managed GPU or GPU+CPU mixed job (gpu_count > 0):
		if !ServerHasGPU(server) {
			continue
		}
		if hasCPUConstraints {
			ok, _, _ := hostSatisfiesCPURAM(job, queue, server, result, activeCPU, reservedRAM, false)
			if !ok {
				continue
			}
		}
		type cand struct {
			key tuple
			gpu *pyjson.Object
		}
		var candidates []cand
		gpus, _ := result.Value("gpus").([]any)
		for _, item := range gpus {
			gpu := item.(*pyjson.Object)
			index, _ := gpu.Value("index").(int64)
			free, freeOK := optFloat(gpu.Value("free_memory_mb"))
			util, utilOK := optFloat(gpu.Value("utilization_pct"))
			if !freeOK || !utilOK {
				continue
			}
			key := gpuKey{name, index}
			available := free - float64(reserved[key])
			if available < float64(claim) {
				continue
			}
			if util > float64(maxUtil) {
				continue
			}
			used := active[key]
			limit, _ := queue.Value("max_jobs_per_gpu").(int64)
			if limit != 0 && used >= limit {
				continue
			}
			if v, ok := queue.Get("allow_colocation"); ok && !pyjson.Truthy(v) && used != 0 {
				continue
			}
			candidates = append(candidates, cand{tuple{util, -available, index}, gpu})
		}
		pySort(candidates, func(c cand) tuple { return c.key })
		if int64(len(candidates)) < count {
			continue
		}
		selected := candidates[:count]
		worst := selected[0].key
		for _, c := range selected[1:] {
			if tupleLt(worst, c.key) { // max(): replace when item > max
				worst = c.key
			}
		}
		score := append(tuple{int64(0)}, append(append(tuple{}, worst...), name)...)
		if best == nil || tupleLt(score, bestScore) {
			out := make([]*pyjson.Object, len(selected))
			for i, c := range selected {
				out[i] = c.gpu
			}
			best, bestScore = &selection{server, out}, score
		}
	}
	return best
}

// script is GpuQueue._script (retained for unit tests).
