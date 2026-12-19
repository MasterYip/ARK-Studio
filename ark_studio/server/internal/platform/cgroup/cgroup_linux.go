// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

//go:build linux

package cgroup

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const cgroupV2Root = "/sys/fs/cgroup"

var (
	systemdDetectMu       sync.Mutex
	systemdDetectDone     bool
	systemdDetectResult   bool
	systemdDetectOverride *bool

	// sudoKillRunner is overridable in tests for A3 linuxacct kill fallback.
	sudoKillRunner = defaultSudoKillRunner
)

// SetSystemdUserAvailableForTest overrides SystemdUserAvailable for unit tests.
// Pass nil to restore live detection.
func SetSystemdUserAvailableForTest(v *bool) {
	systemdDetectMu.Lock()
	defer systemdDetectMu.Unlock()
	systemdDetectOverride = v
	systemdDetectDone = false
}

func platformAvailable() bool { return systemdUserAvailable() }

func systemdUserAvailable() bool {
	if strings.TrimSpace(os.Getenv("ARK_CGROUP_DISABLE")) == "1" {
		return false
	}
	systemdDetectMu.Lock()
	if systemdDetectOverride != nil {
		v := *systemdDetectOverride
		systemdDetectMu.Unlock()
		return v
	}
	if systemdDetectDone {
		v := systemdDetectResult
		systemdDetectMu.Unlock()
		return v
	}
	systemdDetectMu.Unlock()

	ok := probeSystemdUser()

	systemdDetectMu.Lock()
	systemdDetectResult = ok
	systemdDetectDone = true
	systemdDetectMu.Unlock()
	return ok
}

func probeSystemdUser() bool {
	if _, err := exec.LookPath("systemd-run"); err != nil {
		return false
	}
	if userCgroupRoot() == "" {
		return false
	}
	// Verify the user systemd manager is reachable over D-Bus.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "systemctl", "--user", "show-environment")
	cmd.Env = ensureSystemdEnv(os.Environ())
	if err := cmd.Run(); err != nil {
		return false
	}
	return true
}

func resolveSelfExecutable() (string, error) {
	if target, err := os.Readlink("/proc/self/exe"); err == nil && target != "" {
		clean := strings.TrimSuffix(target, " (deleted)")
		if clean != "" && clean != "/proc/self/exe" {
			if fi, statErr := os.Stat(clean); statErr == nil && !fi.IsDir() {
				return clean, nil
			}
		}
	}
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	clean := strings.TrimSuffix(exe, " (deleted)")
	if real, rerr := filepath.EvalSymlinks(clean); rerr == nil && real != "" {
		clean = real
	}
	if clean == "" || clean == "/proc/self/exe" {
		return "", errors.New("cgroup: cannot resolve concrete executable path")
	}
	return clean, nil
}

func ensureSystemdEnv(env []string) []string {
	hasXDG, hasBus := false, false
	xdgVal := ""
	for _, kv := range env {
		if k, v, ok := strings.Cut(kv, "="); ok {
			switch k {
			case "XDG_RUNTIME_DIR":
				if v != "" {
					hasXDG = true
					xdgVal = v
				}
			case "DBUS_SESSION_BUS_ADDRESS":
				if v != "" {
					hasBus = true
				}
			}
		}
	}
	out := env
	if !hasXDG {
		xdgVal = os.Getenv("XDG_RUNTIME_DIR")
		if xdgVal == "" {
			candidate := "/run/user/" + strconv.Itoa(os.Getuid())
			if fi, err := os.Stat(filepath.Join(candidate, "bus")); err == nil && fi.Mode()&os.ModeSocket != 0 {
				xdgVal = candidate
			}
		}
		if xdgVal != "" {
			out = WithEnvVar(out, "XDG_RUNTIME_DIR", xdgVal)
		}
	}
	if !hasBus {
		bus := os.Getenv("DBUS_SESSION_BUS_ADDRESS")
		if bus == "" && xdgVal != "" {
			busPath := filepath.Join(xdgVal, "bus")
			if fi, err := os.Stat(busPath); err == nil && fi.Mode()&os.ModeSocket != 0 {
				bus = "unix:path=" + busPath
			}
		}
		if bus != "" {
			out = WithEnvVar(out, "DBUS_SESSION_BUS_ADDRESS", bus)
		}
	}
	return out
}

func selfCgroupPath() string { return processCgroupPath(os.Getpid()) }

func processCgroupPath(pid int) string {
	if pid <= 0 {
		return ""
	}
	raw, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "cgroup"))
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if rel, ok := strings.CutPrefix(strings.TrimSpace(line), "0::"); ok {
			rel = strings.TrimSpace(rel)
			if rel == "" {
				return ""
			}
			full := filepath.Join(cgroupV2Root, rel)
			if fi, statErr := os.Stat(full); statErr == nil && fi.IsDir() {
				return full
			}
		}
	}
	return ""
}

// userCgroupRoot discovers the current user's systemd user@<uid>.service cgroup
// v2 root dynamically from /proc/self/cgroup (never hardcodes a UID).
func userCgroupRoot() string {
	uidStr := strconv.Itoa(os.Getuid())
	marker := "/user@" + uidStr + ".service"
	if self := selfCgroupPath(); self != "" {
		if idx := strings.Index(self, marker); idx >= 0 {
			root := self[:idx+len(marker)]
			if isCgroupV2Dir(root) {
				return root
			}
		}
	}
	fallback := filepath.Join(cgroupV2Root, "user.slice", "user-"+uidStr+".slice", "user@"+uidStr+".service")
	if isCgroupV2Dir(fallback) {
		return fallback
	}
	return ""
}

func isCgroupV2Dir(dir string) bool {
	if dir == "" {
		return false
	}
	_, err := os.Stat(filepath.Join(dir, "cgroup.controllers"))
	return err == nil
}

// sliceCgroupDir converts a systemd slice name (e.g. "ark-sessions.slice") into
// its hierarchical cgroup v2 path under userCgroupRoot() (e.g.
// "<userRoot>/ark.slice/ark-sessions.slice").
func sliceCgroupDir(slice string) string {
	root := userCgroupRoot()
	if root == "" {
		return ""
	}
	s := strings.TrimSpace(slice)
	if s == "" {
		s = "app.slice"
	}
	if !strings.HasSuffix(s, ".slice") {
		s += ".slice"
	}
	base := strings.TrimSuffix(s, ".slice")
	parts := strings.Split(base, "-")
	cur := root
	var prefix string
	for i, part := range parts {
		if part == "" {
			continue
		}
		if i == 0 || prefix == "" {
			prefix = part
		} else {
			prefix += "-" + part
		}
		cur = filepath.Join(cur, prefix+".slice")
	}
	return cur
}

func scopeCgroupPath(slice, unit string) string {
	u := NormalizeUnit(unit)
	if u == "" {
		return ""
	}
	dir := sliceCgroupDir(slice)
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, u)
}

func wrapCommand(spec Spec, argv []string) ([]string, Scope, bool) {
	scope := Scope{
		Slice:     spec.Slice,
		SHMDir:    spec.SHMDir,
		StartedAt: time.Now(),
	}
	if len(argv) == 0 || !systemdUserAvailable() {
		return argv, scope, false
	}
	slice := strings.TrimSpace(spec.Slice)
	if slice == "" {
		slice = SessionsSlice
	}
	unitBase := UnitBase(spec.Unit)
	if unitBase == "" {
		return argv, scope, false
	}
	unitFull := NormalizeUnit(unitBase)
	scope.Slice = slice
	scope.Unit = unitFull
	scope.CgroupPath = scopeCgroupPath(slice, unitFull)
	wrapped := make([]string, 0, len(argv)+12)
	wrapped = append(wrapped,
		"systemd-run", "--user", "--scope", "--collect", "--quiet",
		"--slice="+slice,
		"--unit="+unitBase,
		"-p", "MemoryAccounting=yes",
		"-p", "TasksAccounting=yes",
		"--",
	)
	wrapped = append(wrapped, argv...)
	return wrapped, scope, true
}

func readCgroupProcs(cgPath string) ([]int, bool) {
	if cgPath == "" {
		return nil, false
	}
	raw, err := os.ReadFile(filepath.Join(cgPath, "cgroup.procs"))
	if err != nil {
		return nil, false
	}
	var pids []int
	for _, field := range strings.Fields(string(raw)) {
		if pid, convErr := strconv.Atoi(field); convErr == nil && pid > 0 {
			pids = append(pids, pid)
		}
	}
	return pids, true
}

func filterPIDs(pids []int, excludeSelf bool) []int {
	if !excludeSelf {
		return pids
	}
	self := os.Getpid()
	out := make([]int, 0, len(pids))
	for _, pid := range pids {
		if pid != self {
			out = append(out, pid)
		}
	}
	return out
}

func writeCgroupKill(cgPath string) bool {
	if cgPath == "" {
		return false
	}
	f, err := os.OpenFile(filepath.Join(cgPath, "cgroup.kill"), os.O_WRONLY, 0)
	if err != nil {
		return false
	}
	_, werr := f.WriteString("1")
	cerr := f.Close()
	return werr == nil && cerr == nil
}

func systemctlKill(ctx context.Context, unit, sig string) {
	if unit == "" || !systemdUserAvailable() {
		return
	}
	tctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(tctx, "systemctl", "--user", "kill", "--kill-who=all", "-s", sig, NormalizeUnit(unit))
	cmd.Env = ensureSystemdEnv(os.Environ())
	_ = cmd.Run()
}

func defaultSudoKillRunner(ctx context.Context, argv []string) error {
	if len(argv) == 0 {
		return nil
	}
	tctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	return exec.CommandContext(tctx, argv[0], argv[1:]...).Run()
}

func findSudoBinary() string {
	if o := strings.TrimSpace(os.Getenv("ARK_SUDO_BINARY")); o != "" {
		return o
	}
	if p, err := exec.LookPath("sudo"); err == nil {
		return p
	}
	return "sudo"
}

func runSudoKill(ctx context.Context, account, sig string, pgids []int) bool {
	if account == "" || len(pgids) == 0 {
		return false
	}
	sudoBin := findSudoBinary()
	seen := map[int]bool{}
	used := false
	for _, pgid := range pgids {
		if pgid <= 1 || seen[pgid] {
			continue
		}
		seen[pgid] = true
		argv := SudoKillCommand(sudoBin, account, sig, pgid)
		if len(argv) > 0 {
			_ = sudoKillRunner(ctx, argv)
			used = true
		}
	}
	return used
}

func resolveReclaimCgroupPath(scope Scope) string {
	if scope.CgroupPath != "" {
		if _, ok := readCgroupProcs(scope.CgroupPath); ok {
			return scope.CgroupPath
		}
	}
	if scope.Unit != "" && scope.Slice != "" {
		candidate := scopeCgroupPath(scope.Slice, scope.Unit)
		if candidate != "" {
			if _, ok := readCgroupProcs(candidate); ok {
				return candidate
			}
		}
	}
	if scope.FallbackPID > 0 && scope.Unit != "" {
		if p := processCgroupPath(scope.FallbackPID); p != "" && strings.HasSuffix(p, "/"+NormalizeUnit(scope.Unit)) {
			return p
		}
	}
	if scope.CgroupPath != "" {
		return scope.CgroupPath
	}
	if scope.Unit != "" && scope.Slice != "" {
		return scopeCgroupPath(scope.Slice, scope.Unit)
	}
	return ""
}

func reclaim(ctx context.Context, scope Scope, grace time.Duration) ReclaimResult {
	var res ReclaimResult
	cgPath := resolveReclaimCgroupPath(scope)
	selfPID := os.Getpid()
	selfPgrp := syscall.Getpgrp()

	// Phase A: cgroup v2 reclamation.
	if cgPath != "" {
		if pids, exists := readCgroupProcs(cgPath); exists {
			targets := filterPIDs(pids, scope.ExcludeSelf)
			if len(targets) > 0 {
				res.UsedCgroup = true
				needSudo := false
				var pgids []int
				for _, pid := range targets {
					if pg, err := syscall.Getpgid(pid); err == nil && pg > 1 && pg != selfPgrp {
						pgids = append(pgids, pg)
					}
					if err := syscall.Kill(pid, syscall.SIGTERM); err == nil {
						res.SentTERM++
					} else if errors.Is(err, syscall.EPERM) {
						needSudo = true
					}
				}
				if !scope.ExcludeSelf && scope.Unit != "" && needSudo {
					systemctlKill(ctx, scope.Unit, "TERM")
				}
				if scope.LinuxAccount != "" && (needSudo || len(pgids) > 0) {
					if scope.FallbackPID > 1 {
						pgids = append(pgids, scope.FallbackPID)
					}
					if runSudoKill(ctx, scope.LinuxAccount, "TERM", pgids) {
						res.UsedSudoKill = true
					}
				}
				deadline := time.Now().Add(grace)
				for time.Now().Before(deadline) && ctx.Err() == nil {
					cur, still := readCgroupProcs(cgPath)
					if !still || len(filterPIDs(cur, scope.ExcludeSelf)) == 0 {
						break
					}
					time.Sleep(50 * time.Millisecond)
				}
				// Escalate to atomic cgroup.kill (or per-PID SIGKILL loop if ExcludeSelf).
				if cur, still := readCgroupProcs(cgPath); still {
					rem := filterPIDs(cur, scope.ExcludeSelf)
					if len(rem) > 0 {
						if !scope.ExcludeSelf && writeCgroupKill(cgPath) {
							res.UsedCgroupKill = true
						}
						for round := 0; round < 20; round++ {
							cur, still = readCgroupProcs(cgPath)
							if !still {
								break
							}
							rem = filterPIDs(cur, scope.ExcludeSelf)
							if len(rem) == 0 {
								break
							}
							var killPGIDs []int
							killEPERM := false
							for _, pid := range rem {
								if pg, err := syscall.Getpgid(pid); err == nil && pg > 1 && pg != selfPgrp {
									killPGIDs = append(killPGIDs, pg)
								}
								if err := syscall.Kill(pid, syscall.SIGKILL); err == nil {
									res.SentKILL++
								} else if errors.Is(err, syscall.EPERM) {
									killEPERM = true
								}
							}
							if !scope.ExcludeSelf {
								if writeCgroupKill(cgPath) {
									res.UsedCgroupKill = true
								}
								if killEPERM && scope.Unit != "" {
									systemctlKill(ctx, scope.Unit, "KILL")
								}
							}
							if scope.LinuxAccount != "" && (killEPERM || len(killPGIDs) > 0) {
								if scope.FallbackPID > 1 {
									killPGIDs = append(killPGIDs, scope.FallbackPID)
								}
								if runSudoKill(ctx, scope.LinuxAccount, "KILL", killPGIDs) {
									res.UsedSudoKill = true
								}
							}
							time.Sleep(50 * time.Millisecond)
						}
					}
				}
				// Final confirmation wait (up to 1s) for kernel task exit accounting.
				confirmEnd := time.Now().Add(time.Second)
				for time.Now().Before(confirmEnd) {
					cur, still := readCgroupProcs(cgPath)
					if !still {
						res.RemainingPIDs = nil
						break
					}
					rem := filterPIDs(cur, scope.ExcludeSelf)
					res.RemainingPIDs = rem
					if len(rem) == 0 {
						break
					}
					time.Sleep(25 * time.Millisecond)
				}
			}
		}
	}

	// Phase B: Non-systemd / startup-race / A3 cgroup-escape fallback via /proc walk.
	if scope.FallbackPID > 1 && scope.FallbackPID != selfPID && (!res.UsedCgroup || scope.LinuxAccount != "") {
		reclaimFallbackTree(ctx, scope, grace, &res)
		// If the process moved into its transient scope concurrently during startup,
		// ensure the scope is also terminated atomically.
		if cgPath != "" && !scope.ExcludeSelf {
			if cur, still := readCgroupProcs(cgPath); still && len(cur) > 0 {
				if writeCgroupKill(cgPath) {
					res.UsedCgroupKill = true
				}
				for _, pid := range cur {
					_ = syscall.Kill(pid, syscall.SIGKILL)
				}
			}
		}
	}

	if cgPath != "" {
		if cur, still := readCgroupProcs(cgPath); still {
			res.RemainingPIDs = filterPIDs(cur, scope.ExcludeSelf)
		} else {
			res.RemainingPIDs = nil
		}
	}
	res.Empty = len(res.RemainingPIDs) == 0

	// Phase C: Safe /dev/shm cleanup once processes are stopped.
	if scope.SHMDir != "" || !scope.StartedAt.IsZero() {
		res.SHMRemoved = cleanupSHM(scope.SHMDir, scope.StartedAt)
	}
	return res
}
