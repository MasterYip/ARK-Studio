// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

//go:build windows

package cgroup

import (
	"context"
	"os"
	"path/filepath"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"arkstudio/go/internal/platform/procx"
)

// JobObject holds a Windows Job Object configured with
// JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE so closing or terminating the job reclaims
// every descendant process.
type JobObject struct {
	handle windows.Handle
}

// NewJobObject creates a Windows Job Object with KILL_ON_JOB_CLOSE enabled.
func NewJobObject() (*JobObject, error) {
	h, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return nil, err
	}
	var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	_, err = windows.SetInformationJobObject(
		h,
		windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)),
		uint32(unsafe.Sizeof(info)),
	)
	if err != nil {
		_ = windows.CloseHandle(h)
		return nil, err
	}
	return &JobObject{handle: h}, nil
}

// Assign attaches a running process PID to the Job Object.
func (j *JobObject) Assign(pid int) error {
	if j == nil || j.handle == 0 || pid <= 0 {
		return nil
	}
	h, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(pid))
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	return windows.AssignProcessToJobObject(j.handle, h)
}

// Terminate kills all processes in the Job Object and closes the handle.
func (j *JobObject) Terminate() {
	if j == nil || j.handle == 0 {
		return
	}
	_ = windows.TerminateJobObject(j.handle, 1)
	_ = windows.CloseHandle(j.handle)
	j.handle = 0
}

// Close releases the Job Object handle (triggering KILL_ON_JOB_CLOSE).
func (j *JobObject) Close() {
	if j == nil || j.handle == 0 {
		return
	}
	_ = windows.CloseHandle(j.handle)
	j.handle = 0
}

func platformAvailable() bool    { return true }
func systemdUserAvailable() bool { return false }

func resolveSelfExecutable() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if real, rerr := filepath.EvalSymlinks(exe); rerr == nil && real != "" {
		return real, nil
	}
	return exe, nil
}

func wrapCommand(spec Spec, argv []string) ([]string, Scope, bool) {
	return argv, Scope{Slice: spec.Slice, StartedAt: time.Now()}, false
}

func ensureSystemdEnv(env []string) []string { return env }
func selfCgroupPath() string                 { return "" }
func processCgroupPath(int) string           { return "" }
func scopeCgroupPath(string, string) string  { return "" }

func reclaim(_ context.Context, scope Scope, grace time.Duration) ReclaimResult {
	var res ReclaimResult
	if scope.FallbackPID > 0 {
		res.Empty = procx.GracefulKillTree(scope.FallbackPID, grace)
	} else {
		res.Empty = true
	}
	return res
}

func listScopes(string, string) ([]ScopeInfo, error) { return nil, nil }
func enableSubreaper() error                         { return nil }
