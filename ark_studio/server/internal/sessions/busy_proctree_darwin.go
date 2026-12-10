// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
//go:build darwin

package sessions

import (
	"bytes"
	"errors"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// darwinSZOMB is SZOMB from <sys/proc.h> on macOS (zombie process state).
const darwinSZOMB = 5

func cStringBytes(b []byte) string {
	if i := bytes.IndexByte(b, 0); i >= 0 {
		b = b[:i]
	}
	return string(b)
}

func readDarwinProcCmdline(pid int) string {
	if raw, err := unix.SysctlRaw("kern.procargs2", pid); err == nil && len(raw) > 0 {
		if cmd := parseDarwinProcArgs2(raw); cmd != "" {
			return cmd
		}
	} else if errors.Is(err, unix.ENOENT) {
		if out, psErr := exec.Command("ps", "-o", "args=", "-p", strconv.Itoa(pid)).Output(); psErr == nil {
			return strings.TrimSpace(string(out))
		}
	}
	return ""
}

// processAlive reports whether pid is currently alive and non-zombie on macOS.
func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	kp, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err == nil && kp != nil && int(kp.Proc.P_pid) == pid {
		return kp.Proc.P_stat != darwinSZOMB
	}
	if errors.Is(err, unix.EPERM) || errors.Is(err, unix.EACCES) {
		err2 := syscall.Kill(pid, 0)
		return err2 == nil || errors.Is(err2, syscall.EPERM)
	}
	return false
}

// inspectSessionProcessTree queries macOS sysctl (kern.proc.all + kern.procargs2)
// without CGO or subprocess forks to find live, non-plumbing child processes
// belonging to rootPID (descendants or members of rootPID's process group).
func inspectSessionProcessTree(rootPID int) proctreeSnapshot {
	if rootPID <= 0 {
		return proctreeSnapshot{}
	}
	rootKP, err := unix.SysctlKinfoProc("kern.proc.pid", rootPID)
	if err != nil || rootKP == nil || int(rootKP.Proc.P_pid) != rootPID || rootKP.Proc.P_stat == darwinSZOMB {
		return proctreeSnapshot{}
	}
	kps, err := unix.SysctlKinfoProcSlice("kern.proc.all")
	if err != nil {
		return proctreeSnapshot{}
	}
	nowSec := time.Now().Unix()
	byPID := make(map[int]procNode, len(kps))
	for i := range kps {
		kp := &kps[i]
		pid := int(kp.Proc.P_pid)
		if pid <= 0 || kp.Proc.P_stat == darwinSZOMB {
			continue
		}
		var elapsed int64
		if startSec := int64(kp.Proc.P_starttime.Sec); startSec > 0 && nowSec > startSec {
			elapsed = nowSec - startSec
		}
		byPID[pid] = procNode{
			pid:         pid,
			ppid:        int(kp.Eproc.Ppid),
			pgrp:        int(kp.Eproc.Pgid),
			comm:        cStringBytes(kp.Proc.P_comm[:]),
			alive:       true,
			elapsedSecs: elapsed,
		}
	}
	return buildProctreeSnapshot(rootPID, byPID, readDarwinProcCmdline)
}
