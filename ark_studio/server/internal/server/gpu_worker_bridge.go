// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// gpu_worker_bridge.go connects App.Workers (remoteworker.Hub) to internal/gpu
// via gpu.WorkerTunnelBridge so compute/hybrid ARK Workers automatically appear
// as worker_tunnel nodes in /api/gpu/* without import cycles (F-0055 / D-0202).

import (
	"context"
	"errors"
	"strings"

	"arkstudio/go/internal/gpu"
	"arkstudio/go/internal/remoteworker"
)

type workerHubBridge struct {
	app *App
}

func (b *workerHubBridge) hub() *remoteworker.Hub {
	if b == nil || b.app == nil {
		return nil
	}
	return b.app.Workers
}

func toGPUWorkerNode(s remoteworker.ComputeWorkerSnapshot) gpu.WorkerNode {
	node := gpu.WorkerNode{
		WorkerID:    s.Info.ID,
		Name:        s.Info.Name,
		Owner:       s.Info.Owner,
		Mode:        s.Info.Mode,
		Scope:       s.Info.Scope,
		Online:      s.Info.Online,
		AllowExec:   s.Info.AllowExec,
		TelemetryAt: s.TelemetryAt,
	}
	if s.Capabilities != nil {
		node.HasGPU = s.Capabilities.HasGPU
		node.Labels = append([]string(nil), s.Capabilities.Labels...)
		node.WorkRoots = append([]string(nil), s.Capabilities.WorkRoots...)
	}
	if s.Telemetry != nil {
		t := toGPUWorkerTelemetry(*s.Telemetry)
		node.Telemetry = &t
		if t.HasGPU || len(t.GPUs) > 0 {
			node.HasGPU = true
		}
	}
	return node
}

func toGPUWorkerTelemetry(rep remoteworker.TelemetryReportPayload) gpu.WorkerTelemetry {
	out := gpu.WorkerTelemetry{
		CapturedAt: rep.CapturedAt,
		HasGPU:     rep.HasGPU,
		CPUCores:   rep.CPUCores,
		Load1:      rep.Load1,
		CPUPct:     rep.CPUPct,
		RAMTotalMB: rep.RAMTotalMB,
		RAMUsedMB:  rep.RAMUsedMB,
		RAMFreeMB:  rep.RAMFreeMB,
		Error:      rep.Error,
	}
	if len(rep.GPUs) > 0 {
		out.GPUs = make([]gpu.WorkerGPU, len(rep.GPUs))
		for i, g := range rep.GPUs {
			out.GPUs[i] = gpu.WorkerGPU{
				Index:          g.Index,
				Name:           g.Name,
				MemoryUsedMB:   g.MemoryUsedMB,
				MemoryTotalMB:  g.MemoryTotalMB,
				MemoryFreeMB:   g.MemoryFreeMB,
				UtilizationPct: g.UtilizationPct,
				TemperatureC:   g.TemperatureC,
			}
		}
	}
	if len(rep.Disks) > 0 {
		out.Disks = make([]gpu.WorkerDisk, len(rep.Disks))
		for i, d := range rep.Disks {
			out.Disks[i] = gpu.WorkerDisk{
				Path:    d.Path,
				TotalGB: d.TotalGB,
				FreeGB:  d.FreeGB,
				UsedPct: d.UsedPct,
			}
		}
	}
	return out
}

func (b *workerHubBridge) ListComputeNodes() []gpu.WorkerNode {
	h := b.hub()
	if h == nil {
		return nil
	}
	snaps := h.ListComputeWorkers()
	out := make([]gpu.WorkerNode, 0, len(snaps))
	for _, s := range snaps {
		out = append(out, toGPUWorkerNode(s))
	}
	return out
}

func (b *workerHubBridge) GetComputeNode(workerID string) (gpu.WorkerNode, bool) {
	h := b.hub()
	if h == nil {
		return gpu.WorkerNode{}, false
	}
	snap, ok := h.GetComputeWorker(workerID)
	if !ok {
		return gpu.WorkerNode{}, false
	}
	return toGPUWorkerNode(snap), true
}

func (b *workerHubBridge) ProbeComputeNode(ctx context.Context, workerID string) (gpu.WorkerTelemetry, error) {
	h := b.hub()
	if h == nil {
		return gpu.WorkerTelemetry{}, errors.New("worker hub unavailable")
	}
	rep, err := h.ProbeComputeWorker(ctx, workerID)
	if err != nil {
		return gpu.WorkerTelemetry{}, err
	}
	return toGPUWorkerTelemetry(rep), nil
}

func (b *workerHubBridge) LaunchComputeJob(ctx context.Context, workerID string, req gpu.WorkerJobLaunch) (gpu.WorkerJobLaunched, error) {
	h := b.hub()
	if h == nil {
		return gpu.WorkerJobLaunched{}, errors.New("worker hub unavailable")
	}
	resp, err := h.LaunchManagedJob(ctx, workerID, remoteworker.JobLaunchPayload{
		JobID:      req.JobID,
		Script:     req.Script,
		Command:    req.Command,
		WorkDir:    req.WorkDir,
		Env:        req.Env,
		GPUIndices: req.GPUIndices,
		TimeoutMin: req.TimeoutMin,
		Mode:       req.Mode,
	})
	return gpu.WorkerJobLaunched{
		JobID:   resp.JobID,
		Status:  resp.Status,
		PID:     int64(resp.PID),
		PGID:    int64(resp.PGID),
		LogPath: resp.LogPath,
		Error:   resp.Error,
	}, err
}

func (b *workerHubBridge) PollComputeJob(ctx context.Context, workerID, jobID string) (gpu.WorkerJobState, error) {
	h := b.hub()
	if h == nil {
		return gpu.WorkerJobState{}, errors.New("worker hub unavailable")
	}
	st, err := h.PollManagedJob(ctx, workerID, jobID)
	if err != nil {
		return gpu.WorkerJobState{}, err
	}
	var code *int64
	if st.ExitCode != nil {
		v := int64(*st.ExitCode)
		code = &v
	}
	return gpu.WorkerJobState{
		JobID:    st.JobID,
		Status:   st.Status,
		PID:      int64(st.PID),
		ExitCode: code,
		Error:    st.Error,
		LogPath:  st.LogPath,
		LogTail:  st.LogTail,
	}, nil
}

func (b *workerHubBridge) CancelComputeJob(ctx context.Context, workerID, jobID string, graceSec int) error {
	h := b.hub()
	if h == nil {
		return errors.New("worker hub unavailable")
	}
	_, err := h.CancelManagedJob(ctx, workerID, jobID, graceSec)
	return err
}

func (b *workerHubBridge) ComputeJobLogs(ctx context.Context, workerID, jobID string, tail int) (gpu.WorkerJobLogs, error) {
	h := b.hub()
	if h == nil {
		return gpu.WorkerJobLogs{}, errors.New("worker hub unavailable")
	}
	resp, err := h.ManagedJobLogs(ctx, workerID, jobID, tail)
	if err != nil {
		return gpu.WorkerJobLogs{}, err
	}
	return gpu.WorkerJobLogs{
		LogPath: resp.LogPath,
		Text:    resp.Text,
		Error:   resp.Error,
	}, nil
}

// visibleComputeWorkerNames returns the canonical GPU server names for connected
// compute tunnel workers visible to owner (their own personal workers + org-scoped
// workers, or all compute workers in local no-auth mode).
func (a *App) visibleComputeWorkerNames(owner string) []string {
	return a.visibleComputeWorkerNamesFor(owner, true)
}

// visibleComputeWorkerNamesFor returns connected compute worker names visible to
// owner, including org-scoped workers only when allowOrgWorkers is true.
func (a *App) visibleComputeWorkerNamesFor(owner string, allowOrgWorkers bool) []string {
	if a == nil || a.Workers == nil {
		return nil
	}
	snaps := a.Workers.ListComputeWorkers()
	if len(snaps) == 0 {
		return nil
	}
	noAuth := a.Auth() == nil
	ownerLow := strings.ToLower(strings.TrimSpace(owner))
	var out []string
	for _, s := range snaps {
		isPersonalOwner := ownerLow != "" && strings.ToLower(strings.TrimSpace(s.Info.Owner)) == ownerLow
		isAllowedOrg := allowOrgWorkers && (s.Info.Scope == remoteworker.ScopeOrg || s.Info.Scope == remoteworker.ScopeProject)
		if noAuth || isAllowedOrg || isPersonalOwner {
			out = append(out, gpu.WorkerServerName(toGPUWorkerNode(s)))
		}
	}
	return out
}
