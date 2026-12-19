// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

//go:build linux

package sessions

import (
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"unsafe"

	"golang.org/x/sys/unix"
)

// The relay is a child subreaper (cgroup.EnableSubreaper), so orphans of the
// agent are re-parented to it.  It only waits on the agent itself, so without
// this reaper every exited orphan stays a zombie until the session ends
// (T-0736): process-group liveness checks (kill -0 -PGID) then report groups
// that are long dead.
//
// The reaper reaps on SIGCHLD every exited child of the relay EXCEPT:
//   - the agent (cmd.Wait must get its exit status), and
//   - the relay's own helper commands (e.g. `systemctl --user kill` run by
//     cgroup.Reclaim), recognised by sharing the relay's process group; their
//     exec.Cmd.Wait collects them.
//
// It peeks with waitid(P_ALL, WEXITED|WNOHANG|WNOWAIT), which leaves the
// zombie untouched, and only then reaps that one pid with wait4(pid, WNOHANG).
// When the peeked zombie is one it must leave alone, it falls back to scanning
// /proc for its other zombie children.

// sigchldInfo mirrors the head of the kernel siginfo_t for SIGCHLD: three
// ints, then the union (pointer-aligned) whose first field is si_pid.
type sigchldInfo struct {
	Signo, Errno, Code int32
	_                  [unsafe.Sizeof(uintptr(0)) - 4]byte
	Pid                int32
}

type orphanReaper struct {
	agent atomic.Int64 // the agent pid while cmd.Wait has not returned; 0 after
	pgrp  int          // the relay's own process group
	self  int
	kick  chan struct{}
}

// startOrphanReaper starts reaping adopted orphans; agentWaited must be called
// once cmd.Wait has returned (the agent pid is then free and no longer skipped).
func startOrphanReaper(agentPID int) (agentWaited func()) {
	r := &orphanReaper{pgrp: unix.Getpgrp(), self: os.Getpid(), kick: make(chan struct{}, 1)}
	r.agent.Store(int64(agentPID))
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGCHLD)
	go func() {
		for {
			select {
			case <-sig:
			case <-r.kick:
			}
			r.reap()
		}
	}()
	r.kick <- struct{}{} // orphans that ended before Notify
	return func() {
		r.agent.Store(0)
		select {
		case r.kick <- struct{}{}:
		default:
		}
	}
}

// reapable: an exited child the relay may collect itself.
func (r *orphanReaper) reapable(pid int) bool {
	if pid <= 0 || int64(pid) == r.agent.Load() {
		return false
	}
	pg, err := unix.Getpgid(pid)
	return err == nil && pg != r.pgrp
}

// reap collects every reapable exited child without blocking.
func (r *orphanReaper) reap() {
	for {
		var raw unix.Siginfo // full kernel-sized buffer; read through sigchldInfo
		err := unix.Waitid(unix.P_ALL, 0, &raw, unix.WEXITED|unix.WNOHANG|unix.WNOWAIT, nil)
		si := (*sigchldInfo)(unsafe.Pointer(&raw))
		if err == syscall.EINTR {
			continue
		}
		pid := int(si.Pid)
		if err != nil || pid == 0 {
			return // ECHILD or nothing exited
		}
		if !r.reapable(pid) {
			// The first waitable child is not ours to take; it is collected
			// elsewhere soon.  Take the others behind it now.
			for _, z := range zombieChildren(r.self) {
				if r.reapable(z) {
					r.wait(z)
				}
			}
			return
		}
		if !r.wait(pid) {
			return
		}
	}
}

func (r *orphanReaper) wait(pid int) bool {
	var ws unix.WaitStatus
	for {
		got, err := unix.Wait4(pid, &ws, unix.WNOHANG, nil)
		if err == syscall.EINTR {
			continue
		}
		return err == nil && got == pid
	}
}

// zombieChildren lists the zombie children of parent from /proc.
func zombieChildren(parent int) []int {
	stats, _ := filepath.Glob("/proc/[0-9]*/stat")
	var out []int
	for _, path := range stats {
		raw, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		s := string(raw)
		i := strings.LastIndexByte(s, ')')
		if i < 0 {
			continue
		}
		f := strings.Fields(s[i+1:]) // state ppid pgrp ...
		if len(f) < 2 || (f[0] != "Z" && f[0] != "X") || f[1] != strconv.Itoa(parent) {
			continue
		}
		if pid, err := strconv.Atoi(filepath.Base(filepath.Dir(path))); err == nil {
			out = append(out, pid)
		}
	}
	return out
}
