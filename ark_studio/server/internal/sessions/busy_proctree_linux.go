// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
//go:build linux

package sessions

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const linuxProcCacheTTL = 800 * time.Millisecond

var linuxProcCache = struct {
	mu    sync.Mutex
	at    time.Time
	byPID map[int]procNode
}{}

type procStatEntry struct {
	pid       int
	comm      string
	state     byte
	ppid      int
	pgrp      int
	startTick uint64
}

func parseProcStat(raw []byte) (procStatEntry, bool) {
	open := bytes.IndexByte(raw, '(')
	closeIdx := bytes.LastIndexByte(raw, ')')
	if open < 0 || closeIdx <= open || closeIdx+2 >= len(raw) {
		return procStatEntry{}, false
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw[:open])))
	if err != nil || pid <= 0 {
		return procStatEntry{}, false
	}
	comm := string(raw[open+1 : closeIdx])
	fields := strings.Fields(string(raw[closeIdx+2:]))
	// fields[0]=state, [1]=ppid, [2]=pgrp, ..., [19]=starttime
	if len(fields) < 20 {
		return procStatEntry{}, false
	}
	ppid, err1 := strconv.Atoi(fields[1])
	pgrp, err2 := strconv.Atoi(fields[2])
	startTick, err3 := strconv.ParseUint(fields[19], 10, 64)
	if err1 != nil || err2 != nil || err3 != nil {
		return procStatEntry{}, false
	}
	return procStatEntry{
		pid:       pid,
		comm:      comm,
		state:     fields[0][0],
		ppid:      ppid,
		pgrp:      pgrp,
		startTick: startTick,
	}, true
}

func readProcCmdline(pid int) string {
	b, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "cmdline"))
	if err != nil || len(b) == 0 {
		return ""
	}
	parts := bytes.Split(bytes.TrimRight(b, "\x00"), []byte{0})
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if len(p) > 0 {
			out = append(out, string(p))
		}
	}
	return strings.Join(out, " ")
}

func readUptimeSeconds() float64 {
	b, err := os.ReadFile("/proc/uptime")
	if err != nil {
		return 0
	}
	fields := strings.Fields(string(b))
	if len(fields) == 0 {
		return 0
	}
	v, err := strconv.ParseFloat(fields[0], 64)
	if err != nil {
		return 0
	}
	return v
}

// processAlive reports whether pid is currently alive and non-zombie on Linux.
func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	raw, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "stat"))
	if err != nil {
		return false
	}
	e, ok := parseProcStat(raw)
	return ok && e.state != 'Z' && e.state != 'X'
}

// inspectSessionProcessTree scans /proc to find all real, live, non-plumbing
// background child processes belonging to rootPID (either as a descendant in
// the parent-child tree or in rootPID's process group when Setpgid was used).
// The full /proc stat table is shared across sessions for linuxProcCacheTTL so
// multi-project board refreshes do not re-read thousands of /proc entries per
// session.
func inspectSessionProcessTree(rootPID int) proctreeSnapshot {
	if rootPID <= 0 {
		return proctreeSnapshot{}
	}
	byPID := snapshotLinuxProcTable(rootPID)
	if len(byPID) == 0 {
		return proctreeSnapshot{}
	}
	return buildProctreeSnapshot(rootPID, byPID, readProcCmdline)
}

func snapshotLinuxProcTable(rootPID int) map[int]procNode {
	now := time.Now()
	linuxProcCache.mu.Lock()
	if linuxProcCache.byPID != nil && now.Sub(linuxProcCache.at) < linuxProcCacheTTL {
		if root, ok := linuxProcCache.byPID[rootPID]; ok && root.alive {
			cached := linuxProcCache.byPID
			linuxProcCache.mu.Unlock()
			return cached
		}
	}
	linuxProcCache.mu.Unlock()

	rootRaw, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(rootPID), "stat"))
	if err != nil {
		return nil
	}
	root, ok := parseProcStat(rootRaw)
	if !ok || root.state == 'Z' || root.state == 'X' {
		return nil
	}
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil
	}
	uptime := readUptimeSeconds()
	const hz = 100.0
	byPID := make(map[int]procNode, len(entries))
	for _, de := range entries {
		name := de.Name()
		if len(name) == 0 || name[0] < '0' || name[0] > '9' {
			continue
		}
		pid, err := strconv.Atoi(name)
		if err != nil || pid <= 0 {
			continue
		}
		raw, err := os.ReadFile(filepath.Join("/proc", name, "stat"))
		if err != nil {
			continue
		}
		st, ok := parseProcStat(raw)
		if !ok || st.state == 'Z' || st.state == 'X' {
			continue
		}
		var elapsed int64
		if uptime > 0 && st.startTick > 0 {
			if diff := int64(uptime - float64(st.startTick)/hz); diff > 0 {
				elapsed = diff
			}
		}
		byPID[pid] = procNode{
			pid:         pid,
			ppid:        st.ppid,
			pgrp:        st.pgrp,
			comm:        st.comm,
			alive:       true,
			elapsedSecs: elapsed,
		}
	}
	linuxProcCache.mu.Lock()
	linuxProcCache.at = time.Now()
	linuxProcCache.byPID = byPID
	linuxProcCache.mu.Unlock()
	return byPID
}
