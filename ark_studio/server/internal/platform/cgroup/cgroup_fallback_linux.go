// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

//go:build linux

package cgroup

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

type procEntry struct {
	pid, ppid, pgid, sid int
}

func scanProcTree(rootPID int) []int {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil
	}
	byPID := make(map[int]procEntry, len(entries))
	children := make(map[int][]int)
	for _, e := range entries {
		pid, convErr := strconv.Atoi(e.Name())
		if convErr != nil || pid <= 1 {
			continue
		}
		raw, rerr := os.ReadFile(filepath.Join("/proc", e.Name(), "stat"))
		if rerr != nil {
			continue
		}
		pe, ok := parseProcStatLine(raw)
		if !ok {
			continue
		}
		byPID[pe.pid] = pe
		children[pe.ppid] = append(children[pe.ppid], pe.pid)
	}
	selfPID := os.Getpid()
	selfPgrp := syscall.Getpgrp()
	found := map[int]bool{}
	var queue []int
	add := func(pid int) {
		if pid <= 1 || pid == selfPID || found[pid] {
			return
		}
		if pe, ok := byPID[pid]; ok && pe.pgid == selfPgrp && pid != rootPID {
			return
		}
		found[pid] = true
		queue = append(queue, pid)
	}
	if _, ok := byPID[rootPID]; ok {
		add(rootPID)
	}
	for _, pe := range byPID {
		if pe.pgid == rootPID || pe.sid == rootPID {
			add(pe.pid)
		}
	}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, ch := range children[cur] {
			add(ch)
		}
	}
	out := make([]int, 0, len(found))
	for pid := range found {
		out = append(out, pid)
	}
	return out
}

func parseProcStatLine(raw []byte) (procEntry, bool) {
	open := bytes.IndexByte(raw, '(')
	closeIdx := bytes.LastIndexByte(raw, ')')
	if open < 0 || closeIdx <= open || closeIdx+2 >= len(raw) {
		return procEntry{}, false
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw[:open])))
	if err != nil || pid <= 0 {
		return procEntry{}, false
	}
	fields := strings.Fields(string(raw[closeIdx+2:]))
	if len(fields) < 4 {
		return procEntry{}, false
	}
	// fields[0]=state, [1]=ppid, [2]=pgrp, [3]=session
	ppid, e1 := strconv.Atoi(fields[1])
	pgid, e2 := strconv.Atoi(fields[2])
	sid, e3 := strconv.Atoi(fields[3])
	if e1 != nil || e2 != nil || e3 != nil {
		return procEntry{}, false
	}
	return procEntry{pid: pid, ppid: ppid, pgid: pgid, sid: sid}, true
}

func reclaimFallbackTree(ctx context.Context, scope Scope, grace time.Duration, res *ReclaimResult) {
	rootPID := scope.FallbackPID
	selfPgrp := syscall.Getpgrp()
	pids := scanProcTree(rootPID)
	if len(pids) == 0 && syscall.Kill(rootPID, 0) != nil && syscall.Kill(-rootPID, 0) != nil {
		return
	}
	send := func(sig syscall.Signal, sigName string) {
		pgidSet := map[int]bool{}
		needSudo := false
		if rootPID > 1 && rootPID != selfPgrp {
			if err := syscall.Kill(-rootPID, sig); err == nil {
				pgidSet[rootPID] = true
			} else if errors.Is(err, syscall.EPERM) {
				needSudo = true
				pgidSet[rootPID] = true
			}
		}
		for _, pid := range scanProcTree(rootPID) {
			if pg, err := syscall.Getpgid(pid); err == nil && pg > 1 && pg != selfPgrp {
				pgidSet[pg] = true
			}
			if err := syscall.Kill(pid, sig); err == nil {
				if sig == syscall.SIGTERM {
					res.SentTERM++
				} else {
					res.SentKILL++
				}
			} else if errors.Is(err, syscall.EPERM) {
				needSudo = true
			}
		}
		if scope.LinuxAccount != "" && (needSudo || len(pgidSet) > 0) {
			pgids := make([]int, 0, len(pgidSet)+1)
			for pg := range pgidSet {
				pgids = append(pgids, pg)
			}
			if len(pgids) == 0 && rootPID > 1 {
				pgids = append(pgids, rootPID)
			}
			if runSudoKill(ctx, scope.LinuxAccount, sigName, pgids) {
				res.UsedSudoKill = true
			}
		}
	}

	send(syscall.SIGTERM, "TERM")
	deadline := time.Now().Add(grace)
	for time.Now().Before(deadline) && ctx.Err() == nil {
		if len(scanProcTree(rootPID)) == 0 && syscall.Kill(-rootPID, 0) == syscall.ESRCH && syscall.Kill(rootPID, 0) == syscall.ESRCH {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	for round := 0; round < 10; round++ {
		send(syscall.SIGKILL, "KILL")
		rem := scanProcTree(rootPID)
		if len(rem) == 0 && syscall.Kill(-rootPID, 0) == syscall.ESRCH && syscall.Kill(rootPID, 0) == syscall.ESRCH {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	res.RemainingPIDs = append(res.RemainingPIDs, scanProcTree(rootPID)...)
}

func listScopes(slice, prefix string) ([]ScopeInfo, error) {
	if !systemdUserAvailable() {
		return nil, nil
	}
	sliceName := strings.TrimSpace(slice)
	if sliceName == "" {
		sliceName = SessionsSlice
	}
	dir := sliceCgroupDir(sliceName)
	if dir != "" {
		entries, err := os.ReadDir(dir)
		if err == nil {
			out := make([]ScopeInfo, 0, len(entries))
			for _, e := range entries {
				name := e.Name()
				if !e.IsDir() || !strings.HasSuffix(name, ".scope") {
					continue
				}
				if prefix != "" && !strings.HasPrefix(name, prefix) {
					continue
				}
				cgPath := filepath.Join(dir, name)
				var created time.Time
				if fi, serr := os.Stat(cgPath); serr == nil {
					created = fi.ModTime()
				}
				pids, _ := readCgroupProcs(cgPath)
				out = append(out, ScopeInfo{
					Slice:      sliceName,
					Unit:       name,
					CgroupPath: cgPath,
					CreatedAt:  created,
					PIDs:       pids,
				})
			}
			return out, nil
		}
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
	}
	// Fallback: systemctl --user list-units when cgroup dir could not be read directly.
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "systemctl", "--user", "list-units", "--type=scope", "--no-legend", "--plain", prefix+"*")
	cmd.Env = ensureSystemdEnv(os.Environ())
	raw, err := cmd.Output()
	if err != nil {
		return nil, nil
	}
	var out []ScopeInfo
	for _, line := range strings.Split(string(raw), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 || !strings.HasSuffix(fields[0], ".scope") {
			continue
		}
		unit := fields[0]
		if prefix != "" && !strings.HasPrefix(unit, prefix) {
			continue
		}
		cg := scopeCgroupPath(sliceName, unit)
		pids, _ := readCgroupProcs(cg)
		out = append(out, ScopeInfo{Slice: sliceName, Unit: unit, CgroupPath: cg, PIDs: pids})
	}
	return out, nil
}

// hasConflictingOwner returns true if any live PID in pids carries an
// ARK_SCOPE_OWNER environment variable matching a different server instance.
func hasConflictingOwner(pids []int, ownerTag string) bool {
	if ownerTag == "" {
		return false
	}
	needlePrefix := []byte(OwnerEnvKey + "=")
	for _, pid := range pids {
		raw, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "environ"))
		if err != nil || len(raw) == 0 {
			continue
		}
		for _, kv := range bytes.Split(raw, []byte{0}) {
			if rest, ok := bytes.CutPrefix(kv, needlePrefix); ok {
				val := strings.TrimSpace(string(rest))
				if val != "" && val != ownerTag {
					return true
				}
			}
		}
	}
	return false
}

func enableSubreaper() error {
	return unix.Prctl(unix.PR_SET_CHILD_SUBREAPER, 1, 0, 0, 0)
}
