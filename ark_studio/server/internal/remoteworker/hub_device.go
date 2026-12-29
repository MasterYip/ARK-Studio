// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package remoteworker

// Scope-aware external device visibility and SSH-equivalent RPCs on Hub (T-0929):
//   - ListVisibleWorkers / GetVisibleWorker / ForgetDevice
//   - ExecRun (synchronous command execution)
//   - FSStat / FSList / FSRead / FSWrite (sandboxed on-demand file ops)
//   - LaunchDeviceJob / PollDeviceJob / CancelDeviceJob / DeviceJobLogs

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"
)

// DeviceAccessScope identifies who is querying or invoking external devices.
type DeviceAccessScope struct {
	Actor     string // authenticated username (or "local" / "" for loopback no-auth)
	ProjectID string // active ARK project ID (for scope=project devices)
	AllowOrg  bool   // whether scope=org shared devices are visible
	NoAuth    bool   // local no-auth mode sees all connected devices
}

func (w *workerState) visibleToLocked(sc DeviceAccessScope) bool {
	if sc.NoAuth {
		return true
	}
	if strings.TrimSpace(sc.Actor) == "" {
		return false
	}
	safeActor := sanitizeID(sc.Actor, "local")
	if w.owner == safeActor {
		return true
	}
	switch w.scope {
	case ScopeOrg:
		return sc.AllowOrg
	case ScopeProject:
		if strings.TrimSpace(sc.ProjectID) == "" {
			return false
		}
		return w.projectID != "" && w.projectID == strings.TrimSpace(sc.ProjectID)
	default:
		return false
	}
}

func (w *workerState) capabilitiesListLocked() []string {
	var caps []string
	if w.allowExec {
		caps = append(caps, "exec")
	}
	caps = append(caps, "fs")
	if w.allowUnrestrictedFS {
		caps = append(caps, "fs_unrestricted")
	}
	if w.mode == ModeDevice || w.mode == ModeCompute || w.mode == ModeHybrid {
		caps = append(caps, "jobs")
	}
	if w.mirrorDir != "" {
		caps = append(caps, "mirror")
	}
	if (w.capabilities != nil && w.capabilities.HasGPU) || (w.telemetry != nil && (w.telemetry.HasGPU || len(w.telemetry.GPUs) > 0)) {
		caps = append(caps, "gpu")
	}
	return caps
}

// ListVisibleWorkers returns all registered devices visible under sc.
func (h *Hub) ListVisibleWorkers(sc DeviceAccessScope) []WorkerInfo {
	h.mu.RLock()
	defer h.mu.RUnlock()
	out := make([]WorkerInfo, 0, len(h.workers))
	for _, w := range h.workers {
		w.mu.Lock()
		if w.visibleToLocked(sc) {
			out = append(out, w.infoLocked())
		}
		w.mu.Unlock()
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Online != out[j].Online {
			return out[i].Online
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// LookupVisibleWorker resolves one device if visible under sc.
func (h *Hub) LookupVisibleWorker(sc DeviceAccessScope, deviceID string) (*workerState, bool) {
	h.mu.RLock()
	deviceID = h.resolveWorkerIDLocked(deviceID)
	w, ok := h.workers[deviceID]
	h.mu.RUnlock()
	if !ok {
		return nil, false
	}
	w.mu.Lock()
	vis := w.visibleToLocked(sc)
	w.mu.Unlock()
	if !vis {
		return nil, false
	}
	return w, true
}

// GetVisibleWorker returns the public snapshot of one visible device.
func (h *Hub) GetVisibleWorker(sc DeviceAccessScope, deviceID string) (WorkerInfo, bool) {
	w, ok := h.LookupVisibleWorker(sc, deviceID)
	if !ok {
		return WorkerInfo{}, false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.infoLocked(), true
}

// WorkerMeta returns the owner, scope, and project ID of a registered device
// for server-side authorization checks.
func (h *Hub) WorkerMeta(deviceID string) (owner, scope, projectID string, ok bool) {
	h.mu.RLock()
	deviceID = h.resolveWorkerIDLocked(deviceID)
	w, found := h.workers[deviceID]
	h.mu.RUnlock()
	if !found {
		return "", "", "", false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.owner, w.scope, w.projectID, true
}

// ForgetDevice removes an offline device record owned by actor from memory and disk.
func (h *Hub) ForgetDevice(owner, deviceID string) error {
	safeOwner := ""
	if strings.TrimSpace(owner) != "" {
		safeOwner = sanitizeID(owner, "local")
	}
	h.mu.Lock()
	resolvedID := h.resolveWorkerIDLocked(deviceID)
	w, ok := h.workers[resolvedID]
	if !ok {
		h.mu.Unlock()
		return errors.New("device not found")
	}
	w.mu.Lock()
	if safeOwner != "" && w.owner != safeOwner {
		w.mu.Unlock()
		h.mu.Unlock()
		return errors.New("device belongs to another user")
	}
	if w.online {
		w.mu.Unlock()
		h.mu.Unlock()
		return errors.New("cannot forget an online device; disconnect the tunnel first")
	}
	w.mu.Unlock()
	delete(h.workers, resolvedID)
	h.removeLegacyRedirectsLocked(resolvedID)
	h.mu.Unlock()
	h.saveRegistry()
	return nil
}

// ExecRun runs a short synchronous SSH-equivalent command on a visible device.
func (h *Hub) ExecRun(ctx context.Context, sc DeviceAccessScope, deviceID string, req ExecRunPayload) (ExecRunRespPayload, error) {
	if strings.TrimSpace(req.Cmd) == "" {
		return ExecRunRespPayload{}, errors.New("cmd is required")
	}
	w, ok := h.LookupVisibleWorker(sc, deviceID)
	if !ok {
		return ExecRunRespPayload{}, errors.New("device not found")
	}
	w.mu.Lock()
	allowExec := w.allowExec
	w.mu.Unlock()
	if !allowExec {
		return ExecRunRespPayload{}, errors.New("remote command execution is disabled on this device")
	}
	resp, err := h.callRPC(ctx, w, MsgExecRun, req)
	if err != nil {
		return ExecRunRespPayload{}, err
	}
	var out ExecRunRespPayload
	if err := json.Unmarshal(resp.Payload, &out); err != nil {
		return ExecRunRespPayload{}, err
	}
	return out, nil
}

// FSStat fetches remote file/directory metadata on a visible device.
func (h *Hub) FSStat(ctx context.Context, sc DeviceAccessScope, deviceID string, req FSStatPayload) (FSStatRespPayload, error) {
	w, ok := h.LookupVisibleWorker(sc, deviceID)
	if !ok {
		return FSStatRespPayload{}, errors.New("device not found")
	}
	resp, err := h.callRPC(ctx, w, MsgFSStat, req)
	if err != nil {
		return FSStatRespPayload{}, err
	}
	var out FSStatRespPayload
	if err := json.Unmarshal(resp.Payload, &out); err != nil {
		return FSStatRespPayload{}, err
	}
	if out.Error != "" {
		return out, errors.New(out.Error)
	}
	return out, nil
}

// FSList lists directory contents on a visible device.
func (h *Hub) FSList(ctx context.Context, sc DeviceAccessScope, deviceID string, req FSListPayload) (FSListRespPayload, error) {
	w, ok := h.LookupVisibleWorker(sc, deviceID)
	if !ok {
		return FSListRespPayload{}, errors.New("device not found")
	}
	resp, err := h.callRPC(ctx, w, MsgFSList, req)
	if err != nil {
		return FSListRespPayload{}, err
	}
	var out FSListRespPayload
	if err := json.Unmarshal(resp.Payload, &out); err != nil {
		return FSListRespPayload{}, err
	}
	if out.Error != "" {
		return out, errors.New(out.Error)
	}
	return out, nil
}

// FSRead reads a slice of a remote file on a visible device.
func (h *Hub) FSRead(ctx context.Context, sc DeviceAccessScope, deviceID string, req FSReadPayload) (FSReadRespPayload, error) {
	w, ok := h.LookupVisibleWorker(sc, deviceID)
	if !ok {
		return FSReadRespPayload{}, errors.New("device not found")
	}
	resp, err := h.callRPC(ctx, w, MsgFSRead, req)
	if err != nil {
		return FSReadRespPayload{}, err
	}
	var out FSReadRespPayload
	if err := json.Unmarshal(resp.Payload, &out); err != nil {
		return FSReadRespPayload{}, err
	}
	if out.Error != "" {
		return out, errors.New(out.Error)
	}
	return out, nil
}

// FSWrite writes or appends to a remote file on a visible device.
func (h *Hub) FSWrite(ctx context.Context, sc DeviceAccessScope, deviceID string, req FSWritePayload) (FSWriteRespPayload, error) {
	w, ok := h.LookupVisibleWorker(sc, deviceID)
	if !ok {
		return FSWriteRespPayload{}, errors.New("device not found")
	}
	w.mu.Lock()
	ro := w.readOnly
	w.mu.Unlock()
	if ro {
		return FSWriteRespPayload{}, errors.New("device is read-only")
	}
	resp, err := h.callRPC(ctx, w, MsgFSWrite, req)
	if err != nil {
		return FSWriteRespPayload{}, err
	}
	var out FSWriteRespPayload
	if err := json.Unmarshal(resp.Payload, &out); err != nil {
		return FSWriteRespPayload{}, err
	}
	if out.Error != "" {
		return out, errors.New(out.Error)
	}
	return out, nil
}

// LaunchDeviceJob launches a detached setsid background job on any visible device.
func (h *Hub) LaunchDeviceJob(ctx context.Context, sc DeviceAccessScope, deviceID string, req JobLaunchPayload) (JobLaunchedPayload, error) {
	w, ok := h.LookupVisibleWorker(sc, deviceID)
	if !ok {
		return JobLaunchedPayload{}, errors.New("device not found")
	}
	w.mu.Lock()
	allowExec := w.allowExec
	w.mu.Unlock()
	if !allowExec {
		return JobLaunchedPayload{}, errors.New("remote command execution is disabled on this device")
	}
	if strings.TrimSpace(req.JobID) == "" {
		req.JobID = randomID("dj_")
	}
	return h.LaunchManagedJob(ctx, w.id, req)
}

// PollDeviceJob checks the live status of a detached job on a visible device.
func (h *Hub) PollDeviceJob(ctx context.Context, sc DeviceAccessScope, deviceID, jobID string) (ManagedJobState, error) {
	w, ok := h.LookupVisibleWorker(sc, deviceID)
	if !ok {
		return ManagedJobState{}, errors.New("device not found")
	}
	return h.PollManagedJob(ctx, w.id, jobID)
}

// CancelDeviceJob terminates a detached job on a visible device.
func (h *Hub) CancelDeviceJob(ctx context.Context, sc DeviceAccessScope, deviceID, jobID string, graceSec int) (JobCanceledPayload, error) {
	w, ok := h.LookupVisibleWorker(sc, deviceID)
	if !ok {
		return JobCanceledPayload{}, errors.New("device not found")
	}
	return h.CancelManagedJob(ctx, w.id, jobID, graceSec)
}

// DeviceJobLogs fetches the tail of a detached job's log on a visible device.
func (h *Hub) DeviceJobLogs(ctx context.Context, sc DeviceAccessScope, deviceID, jobID string, tail int) (JobLogsRespPayload, error) {
	w, ok := h.LookupVisibleWorker(sc, deviceID)
	if !ok {
		return JobLogsRespPayload{}, errors.New("device not found")
	}
	return h.ManagedJobLogs(ctx, w.id, jobID, tail)
}

func isSupervisedMode(mode string) bool {
	return mode == ModeDevice || mode == ModeCompute || mode == ModeHybrid
}

func cloneCapabilities(in *ComputeCapabilities) *ComputeCapabilities {
	if in == nil {
		return nil
	}
	cp := *in
	if in.WorkRoots != nil {
		cp.WorkRoots = append([]string(nil), in.WorkRoots...)
	}
	if in.GPUAllow != nil {
		cp.GPUAllow = append([]int(nil), in.GPUAllow...)
	}
	if in.Labels != nil {
		cp.Labels = append([]string(nil), in.Labels...)
	}
	return &cp
}

func cloneTelemetry(in *TelemetryReportPayload) *TelemetryReportPayload {
	if in == nil {
		return nil
	}
	cp := *in
	if in.GPUs != nil {
		cp.GPUs = make([]GPUDeviceTelemetry, len(in.GPUs))
		for i, g := range in.GPUs {
			cp.GPUs[i] = g
			if g.Processes != nil {
				cp.GPUs[i].Processes = append([]GPUProcessTelemetry(nil), g.Processes...)
			}
		}
	}
	if in.Disks != nil {
		cp.Disks = append([]DiskTelemetry(nil), in.Disks...)
	}
	if in.ActiveJobs != nil {
		cp.ActiveJobs = append([]ManagedJobState(nil), in.ActiveJobs...)
	}
	if in.Envs != nil {
		cp.Envs = append([]EnvInfo(nil), in.Envs...)
	}
	return &cp
}
