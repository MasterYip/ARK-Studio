// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

// Package cgroup provides unified OS-level process-tree isolation and full
// subtree + /dev/shm reclamation across platforms:
//   - Linux (cgroup v2 + user systemd): transient scopes via
//     `systemd-run --user --scope --collect --quiet`, atomic reclamation via
//     SIGTERM -> bounded wait -> cgroup.kill -> empty cgroup.procs confirmation,
//     plus owned unreferenced /dev/shm cleanup.
//   - Linux (non-systemd fallback): PR_SET_CHILD_SUBREAPER + /proc tree walk.
//   - Windows: Job Object (JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE) + taskkill /T.
//   - macOS / other POSIX: PGID/SID SIGTERM -> bounded wait -> SIGKILL.
package cgroup

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

const (
	// SessionsSlice holds independent agent session scopes (D-0561 Option B).
	SessionsSlice = "ark-sessions.slice"
	// TerminalsSlice holds interactive shell and command terminal scopes.
	TerminalsSlice = "ark-terminals.slice"
	// DefaultGrace is the default SIGTERM -> SIGKILL grace period.
	DefaultGrace = 5 * time.Second
	// OwnerEnvKey tags spawned scopes with a short opaque hash of the owning
	// server root so multiple ARK instances on one Linux account never sweep
	// each other's live scopes.
	OwnerEnvKey = "ARK_SCOPE_OWNER"
	// SHMDirEnvKey exports each task's dedicated /dev/shm subdirectory.
	SHMDirEnvKey = "ARK_SHM_DIR"
)

// Spec describes a transient scope for launching an isolated process subtree.
type Spec struct {
	Slice  string // e.g. SessionsSlice or TerminalsSlice
	Unit   string // unit name with or without ".scope"
	SHMDir string // optional dedicated /dev/shm directory
}

// Scope identifies an isolated process subtree for reclamation.
type Scope struct {
	Slice        string    // systemd slice name
	Unit         string    // canonical unit name ending in ".scope" (when scoped)
	CgroupPath   string    // absolute /sys/fs/cgroup/... path on Linux
	FallbackPID  int       // leader PID / PGID / SID for non-systemd or startup-race fallback
	LinuxAccount string    // optional sudo target account for A3 kill fallback
	SHMDir       string    // dedicated /dev/shm directory to remove on reclaim
	StartedAt    time.Time // task start time for safe owned+unreferenced /dev/shm sweep
	ExcludeSelf  bool      // true when reclaiming from inside the scope (session-relay)
}

// ReclaimResult summarizes what Reclaim observed and terminated.
type ReclaimResult struct {
	UsedCgroup     bool
	UsedCgroupKill bool
	UsedSudoKill   bool
	SentTERM       int
	SentKILL       int
	RemainingPIDs  []int
	SHMRemoved     int
	Empty          bool
}

// ScopeInfo describes one live transient scope returned by ListScopes.
type ScopeInfo struct {
	Slice      string
	Unit       string
	CgroupPath string
	CreatedAt  time.Time
	PIDs       []int
}

// OwnerTag returns a short, non-sensitive deterministic tag for a root folder
// so two ARK servers running under the same OS user never sweep each other.
func OwnerTag(root string) string {
	clean := strings.TrimSpace(root)
	if clean == "" {
		return ""
	}
	if abs, err := filepath.Abs(clean); err == nil {
		clean = abs
	}
	if real, err := filepath.EvalSymlinks(clean); err == nil {
		clean = real
	}
	sum := sha256.Sum256([]byte(clean))
	return hex.EncodeToString(sum[:6])
}

// SafeUnitToken normalizes an arbitrary ID into a systemd-unit-safe and
// filesystem-safe ASCII token.
func SafeUnitToken(raw string) string {
	var b strings.Builder
	for i := 0; i < len(raw) && b.Len() < 64; i++ {
		c := raw[i]
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '.' || c == '_' || c == '-' {
			b.WriteByte(c)
		} else {
			b.WriteByte('_')
		}
	}
	out := strings.Trim(b.String(), ".-")
	if out == "" {
		return "unit"
	}
	return out
}

// NormalizeUnit ensures a non-empty unit name ends with ".scope".
func NormalizeUnit(unit string) string {
	u := strings.TrimSpace(unit)
	if u == "" {
		return ""
	}
	if !strings.HasSuffix(u, ".scope") {
		u += ".scope"
	}
	return u
}

// UnitBase strips a trailing ".scope" suffix from a unit name.
func UnitBase(unit string) string {
	return strings.TrimSuffix(strings.TrimSpace(unit), ".scope")
}

// WithEnvVar returns a copy of env with key=value set (replacing any existing
// entry for key).
func WithEnvVar(env []string, key, value string) []string {
	if key == "" {
		return env
	}
	out := make([]string, 0, len(env)+1)
	prefix := key + "="
	replaced := false
	for _, kv := range env {
		if strings.HasPrefix(kv, prefix) {
			if !replaced {
				out = append(out, prefix+value)
				replaced = true
			}
			continue
		}
		out = append(out, kv)
	}
	if !replaced {
		out = append(out, prefix+value)
	}
	return out
}

// SudoKillCommand constructs the A3 sudo kill fallback argv for a process group
// owned by another Linux account.
func SudoKillCommand(sudoBin, account, sig string, pgid int) []string {
	account = strings.TrimSpace(account)
	if account == "" || pgid <= 1 {
		return nil
	}
	if strings.TrimSpace(sudoBin) == "" {
		sudoBin = "sudo"
	}
	sig = strings.TrimPrefix(strings.TrimSpace(sig), "-")
	if sig == "" {
		sig = "TERM"
	}
	return []string{sudoBin, "-n", "-u", account, "--", "/bin/kill", "-" + sig, "--", "-" + strconv.Itoa(pgid)}
}

// SweepOrphans reclaims live transient scopes in slice whose unit name starts
// with prefix, is not in keepUnits, is at least minAge old, and does not carry
// a conflicting ARK_SCOPE_OWNER tag. prefix must be non-empty.
func SweepOrphans(ctx context.Context, slice, prefix string, keepUnits map[string]bool, minAge, grace time.Duration, ownerTag string) (int, error) {
	prefix = strings.TrimSpace(prefix)
	if prefix == "" {
		return 0, errors.New("cgroup: SweepOrphans requires a non-empty unit prefix")
	}
	// Live-host safety: automated tests must never sweep default production prefixes.
	if testing.Testing() && !strings.HasPrefix(prefix, "ark-test-") {
		return 0, nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	scopes, err := ListScopes(slice, prefix)
	if err != nil || len(scopes) == 0 {
		return 0, err
	}
	swept := 0
	for _, sc := range scopes {
		if ctx.Err() != nil {
			break
		}
		if keepUnits[sc.Unit] || keepUnits[UnitBase(sc.Unit)] {
			continue
		}
		if minAge > 0 && !sc.CreatedAt.IsZero() && time.Since(sc.CreatedAt) < minAge {
			continue
		}
		if ownerTag != "" && hasConflictingOwner(sc.PIDs, ownerTag) {
			continue
		}
		Reclaim(ctx, Scope{
			Slice:      sc.Slice,
			Unit:       sc.Unit,
			CgroupPath: sc.CgroupPath,
		}, grace)
		swept++
	}
	return swept, nil
}

// Available reports whether OS-level subtree isolation is available on this host.
func Available() bool { return platformAvailable() }

// SystemdUserAvailable reports whether Linux user systemd + cgroup v2 transient
// scopes are usable for the current user.
func SystemdUserAvailable() bool { return systemdUserAvailable() }

// ResolveSelfExecutable returns a concrete filesystem path for the running
// binary (never raw "/proc/self/exe"), safe to pass after `systemd-run --`.
func ResolveSelfExecutable() (string, error) { return resolveSelfExecutable() }

// WrapCommand wraps argv in a transient scope launcher when available.
// When scoping is unavailable, returns the original argv and used=false.
func WrapCommand(spec Spec, argv []string) ([]string, Scope, bool) {
	return wrapCommand(spec, argv)
}

// EnsureSystemdEnv adds XDG_RUNTIME_DIR and DBUS_SESSION_BUS_ADDRESS when
// missing on Linux so `systemd-run --user` can reach the user manager.
func EnsureSystemdEnv(env []string) []string { return ensureSystemdEnv(env) }

// EnsureSHMDir creates a dedicated per-task directory under /dev/shm on Linux
// and returns its path (empty on non-Linux or when /dev/shm is unavailable).
func EnsureSHMDir(shmDir string) string { return ensureSHMDir(shmDir) }

// SelfCgroupPath returns the current process's unified cgroup v2 directory path
// on Linux (empty elsewhere).
func SelfCgroupPath() string { return selfCgroupPath() }

// ProcessCgroupPath returns pid's unified cgroup v2 directory path on Linux.
func ProcessCgroupPath(pid int) string { return processCgroupPath(pid) }

// ScopeCgroupPath computes the expected cgroup v2 directory for slice + unit.
func ScopeCgroupPath(slice, unit string) string { return scopeCgroupPath(slice, unit) }

// Reclaim terminates every process in scope (SIGTERM -> wait -> cgroup.kill /
// SIGKILL -> confirm empty) and cleans safe /dev/shm artifacts.
func Reclaim(ctx context.Context, scope Scope, grace time.Duration) ReclaimResult {
	if ctx == nil {
		ctx = context.Background()
	}
	if grace <= 0 {
		grace = DefaultGrace
	}
	return reclaim(ctx, scope, grace)
}

// ListScopes enumerates live scopes in slice whose unit starts with prefix.
func ListScopes(slice, prefix string) ([]ScopeInfo, error) { return listScopes(slice, prefix) }

// CleanupSHM removes a task's dedicated SHMDir and any owned unreferenced
// /dev/shm files created at or after startedAt.
func CleanupSHM(shmDir string, startedAt time.Time) int { return cleanupSHM(shmDir, startedAt) }

// EnableSubreaper enables Linux PR_SET_CHILD_SUBREAPER on the current process
// (no-op on other operating systems).
func EnableSubreaper() error { return enableSubreaper() }
