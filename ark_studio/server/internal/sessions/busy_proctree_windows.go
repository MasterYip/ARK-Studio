// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
//go:build windows

package sessions

import (
	"errors"
	"runtime"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const windowsStillActive = 259

// processAlive reports whether pid is currently running on Windows.
func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	var code uint32
	return windows.GetExitCodeProcess(h, &code) == nil && code == windowsStillActive
}

func readWindowsProcessCmdline(h windows.Handle) string {
	// NtQueryInformationProcess(ProcessCommandLineInformation) returns a
	// UNICODE_STRING header followed inline by its UTF-16LE buffer, and works
	// with PROCESS_QUERY_LIMITED_INFORMATION (Windows 8.1+, no VM_READ/admin).
	const maxBufBytes = 1 << 20
	bufSize := uint32(512)
	for attempt := 0; attempt < 4; attempt++ {
		words := (bufSize + 7) / 8
		buf := make([]uint64, words)
		byteLen := uint32(len(buf) * 8)
		var retLen uint32
		err := windows.NtQueryInformationProcess(
			h,
			windows.ProcessCommandLineInformation,
			unsafe.Pointer(&buf[0]),
			byteLen,
			&retLen,
		)
		if err == nil {
			us := (*windows.NTUnicodeString)(unsafe.Pointer(&buf[0]))
			var out string
			if us.Length > 0 && us.Buffer != nil {
				out = strings.TrimSpace(us.String())
			}
			runtime.KeepAlive(buf)
			if out != "" {
				return out
			}
			break
		}
		if errors.Is(err, windows.STATUS_INFO_LENGTH_MISMATCH) ||
			errors.Is(err, windows.STATUS_BUFFER_TOO_SMALL) ||
			errors.Is(err, windows.STATUS_BUFFER_OVERFLOW) {
			if retLen > byteLen && retLen <= maxBufBytes {
				bufSize = retLen
				continue
			}
			if bufSize < maxBufBytes {
				bufSize *= 2
				continue
			}
		}
		break
	}
	// Fallback to the full executable path if command line query is unavailable.
	var pathBuf [windows.MAX_PATH]uint16
	n := uint32(len(pathBuf))
	if windows.QueryFullProcessImageName(h, 0, &pathBuf[0], &n) == nil && n > 0 {
		return windows.UTF16ToString(pathBuf[:n])
	}
	return ""
}

func windowsProcessDetails(pid int) (alive bool, accessDenied bool, creationNS int64, cmdline string) {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return false, errors.Is(err, windows.ERROR_ACCESS_DENIED), 0, ""
	}
	defer windows.CloseHandle(h)
	var code uint32
	if windows.GetExitCodeProcess(h, &code) != nil || code != windowsStillActive {
		return false, false, 0, ""
	}
	var ctime, etime, ktime, utime windows.Filetime
	if windows.GetProcessTimes(h, &ctime, &etime, &ktime, &utime) == nil {
		creationNS = ctime.Nanoseconds()
	}
	cmdline = readWindowsProcessCmdline(h)
	return true, false, creationNS, cmdline
}

// inspectSessionProcessTree snapshots Windows processes via Toolhelp32 and
// inspects descendants of rootPID using Win32/NT APIs (no subprocesses, no CGO).
// It validates STILL_ACTIVE and process creation times against rootPID to avoid
// false descendants caused by recycled Windows PIDs.
func inspectSessionProcessTree(rootPID int) proctreeSnapshot {
	if rootPID <= 0 {
		return proctreeSnapshot{}
	}
	rootAlive, _, rootCreationNS, rootCmd := windowsProcessDetails(rootPID)
	if !rootAlive {
		return proctreeSnapshot{}
	}
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return proctreeSnapshot{}
	}
	defer windows.CloseHandle(snap)

	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	rawComm := make(map[int]string, 128)
	rawPPID := make(map[int]int, 128)
	rawChildren := make(map[int][]int, 128)
	for err = windows.Process32First(snap, &entry); err == nil; err = windows.Process32Next(snap, &entry) {
		pid := int(entry.ProcessID)
		if pid <= 0 {
			continue
		}
		ppid := int(entry.ParentProcessID)
		rawComm[pid] = windows.UTF16ToString(entry.ExeFile[:])
		rawPPID[pid] = ppid
		if ppid != pid {
			rawChildren[ppid] = append(rawChildren[ppid], pid)
		}
	}

	nowNS := time.Now().UnixNano()
	byPID := make(map[int]procNode, 16)
	byPID[rootPID] = procNode{
		pid:     rootPID,
		ppid:    rawPPID[rootPID],
		comm:    rawComm[rootPID],
		cmdline: rootCmd,
		alive:   true,
	}

	visited := map[int]bool{rootPID: true}
	queue := append([]int(nil), rawChildren[rootPID]...)
	for len(queue) > 0 {
		pid := queue[0]
		queue = queue[1:]
		if visited[pid] {
			continue
		}
		visited[pid] = true

		alive, denied, creationNS, cmdline := windowsProcessDetails(pid)
		if !alive && !denied {
			continue
		}
		// Reject stale orphaned processes whose ParentProcessID was recycled by
		// rootPID (allow 1s slack for system timer granularity / clock jitter).
		if alive && rootCreationNS > 0 && creationNS > 0 && creationNS+int64(time.Second) < rootCreationNS {
			continue
		}
		var elapsed int64
		if creationNS > 0 && nowNS > creationNS {
			elapsed = (nowNS - creationNS) / int64(time.Second)
		}
		byPID[pid] = procNode{
			pid:         pid,
			ppid:        rawPPID[pid],
			comm:        rawComm[pid],
			cmdline:     cmdline,
			alive:       true,
			elapsedSecs: elapsed,
		}
		queue = append(queue, rawChildren[pid]...)
	}

	return buildProctreeSnapshot(rootPID, byPID, nil)
}
