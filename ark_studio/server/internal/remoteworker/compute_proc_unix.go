// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

//go:build !windows

package remoteworker

import (
	"bytes"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"syscall"
)

func detachProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}

func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || err == syscall.EPERM
}

// processGroupAlive reports whether any live (non-zombie on Linux) process belongs
// to process group pgid.
func processGroupAlive(pgid int) bool {
	if pgid <= 0 {
		return false
	}
	err := syscall.Kill(-pgid, 0)
	if err != nil && err != syscall.EPERM {
		return false
	}
	if runtime.GOOS != "linux" {
		return true
	}
	live, sawAny, ok := linuxProcessGroupMembers(pgid)
	if !ok {
		return true
	}
	if len(live) > 0 {
		return true
	}
	if err == syscall.EPERM && !sawAny {
		return true
	}
	return false
}

// jobProcessGroupAlive checks whether process group pgid is alive AND belongs to
// jobID (by inspecting /proc/*/environ for ARK_GPU_JOB_ID=<jobID> on Linux when
// readable, defeating PID/PGID reuse). Falls back cleanly to processGroupAlive
// when jobID is empty or /proc is unavailable.
func jobProcessGroupAlive(pgid int, jobID string) bool {
	if pgid <= 0 {
		return false
	}
	if !processGroupAlive(pgid) {
		return false
	}
	wantID := sanitizeID(jobID, "")
	if wantID == "" || runtime.GOOS != "linux" {
		return true
	}
	live, _, ok := linuxProcessGroupMembers(pgid)
	if !ok {
		return true
	}
	if len(live) == 0 {
		return false
	}
	readableCount := 0
	for _, pid := range live {
		matched, readable := procHasJobEnv(pid, wantID)
		if readable {
			readableCount++
			if matched {
				return true
			}
		}
	}
	if readableCount > 0 {
		return false
	}
	return true
}

// processAliveForJob reports whether pid is a live (non-zombie on Linux) process
// belonging to jobID when /proc/<pid>/environ is readable.
func processAliveForJob(pid int, jobID string) bool {
	if !processAlive(pid) {
		return false
	}
	if runtime.GOOS != "linux" {
		return true
	}
	state, _, ok := readLinuxProcStat(pid)
	if ok && (state == 'Z' || state == 'X' || state == 'x') {
		return false
	}
	wantID := sanitizeID(jobID, "")
	if wantID == "" {
		return true
	}
	matched, readable := procHasJobEnv(pid, wantID)
	if readable {
		return matched
	}
	return true
}

func linuxProcessGroupMembers(pgid int) (livePIDs []int, sawAny bool, ok bool) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, false, false
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		name := e.Name()
		if len(name) == 0 || name[0] < '0' || name[0] > '9' {
			continue
		}
		pid, err := strconv.Atoi(name)
		if err != nil || pid <= 0 {
			continue
		}
		state, pgrp, statOK := readLinuxProcStat(pid)
		if !statOK || pgrp != pgid {
			continue
		}
		sawAny = true
		if state != 'Z' && state != 'X' && state != 'x' {
			livePIDs = append(livePIDs, pid)
		}
	}
	return livePIDs, sawAny, true
}

func readLinuxProcStat(pid int) (state byte, pgrp int, ok bool) {
	raw, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return 0, 0, false
	}
	s := string(raw)
	rp := strings.LastIndexByte(s, ')')
	if rp < 0 || rp+2 >= len(s) {
		return 0, 0, false
	}
	fields := strings.Fields(s[rp+1:])
	if len(fields) < 3 || len(fields[0]) == 0 {
		return 0, 0, false
	}
	pgrp, err = strconv.Atoi(fields[2])
	if err != nil {
		return 0, 0, false
	}
	return fields[0][0], pgrp, true
}

func procHasJobEnv(pid int, wantJobID string) (matched bool, readable bool) {
	raw, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/environ")
	if err != nil {
		return false, false
	}
	target := []byte("ARK_GPU_JOB_ID=" + wantJobID)
	for _, kv := range bytes.Split(raw, []byte{0}) {
		if bytes.Equal(kv, target) {
			return true, true
		}
	}
	return false, true
}

func signalProcessGroup(pgid int, sig syscall.Signal) error {
	if pgid <= 0 {
		return nil
	}
	return syscall.Kill(-pgid, sig)
}

func terminateProcessGroup(pgid int) error {
	return signalProcessGroup(pgid, syscall.SIGTERM)
}

func killProcessGroup(pgid int) error {
	return signalProcessGroup(pgid, syscall.SIGKILL)
}

func diskFreeStats(path string) (totalGB, freeGB, usedPct float64, ok bool) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil || st.Blocks == 0 {
		return 0, 0, 0, false
	}
	bsize := float64(st.Bsize)
	total := float64(st.Blocks) * bsize
	free := float64(st.Bavail) * bsize
	used := total - float64(st.Bfree)*bsize
	pct := 0.0
	if total > 0 {
		pct = (used / total) * 100.0
	}
	const gib = 1024.0 * 1024.0 * 1024.0
	return total / gib, free / gib, pct, true
}
