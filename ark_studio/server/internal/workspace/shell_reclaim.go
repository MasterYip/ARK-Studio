// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package workspace

// Interactive WebSocket shell cgroup scope isolation, full subtree + /dev/shm
// reclamation (A5), and D-0567 5x limits with ARK_SHELL_MAX_* env overrides.

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"arkstudio/go/internal/platform/cgroup"
)

// Interactive shell concurrency caps (bumped 5x per D-0567; explicit <= 0 via
// ARK_SHELL_MAX_PER_USER / ARK_SHELL_MAX_TOTAL disables the cap).
var (
	ShellMaxPerUser = envShellLimit("ARK_SHELL_MAX_PER_USER", 40)
	ShellMaxTotal   = envShellLimit("ARK_SHELL_MAX_TOTAL", 320)
)

func envShellLimit(name string, def int) int {
	raw, ok := os.LookupEnv(name)
	if !ok {
		return def
	}
	v, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return def
	}
	if v <= 0 {
		return 0
	}
	return v
}

func checkShellLimits(mine, all int) error {
	if ShellMaxPerUser > 0 && mine >= ShellMaxPerUser {
		return werr(409, "you already have %d open terminals; close one first", ShellMaxPerUser)
	}
	if ShellMaxTotal > 0 && all >= ShellMaxTotal {
		return werr(409, "this server already runs %d terminals; close one first", ShellMaxTotal)
	}
	return nil
}

type shellReclaimCfg struct {
	mu          sync.Mutex
	scopePrefix string
	ownerTag    string
}

// SetScopePrefixForTest overrides the transient scope unit prefix for isolated
// tests (must start with "ark-test-" to allow SweepOrphanScopes during go test).
func (m *ShellManager) SetScopePrefixForTest(prefix string) {
	m.reclaim.mu.Lock()
	m.reclaim.scopePrefix = strings.TrimSpace(prefix)
	m.reclaim.mu.Unlock()
}

// SetOwnerRoot binds shell scopes to a server root hash (ARK_SCOPE_OWNER).
func (m *ShellManager) SetOwnerRoot(root string) {
	m.reclaim.mu.Lock()
	m.reclaim.ownerTag = cgroup.OwnerTag(root)
	m.reclaim.mu.Unlock()
}

func (m *ShellManager) scopePrefix() string {
	m.reclaim.mu.Lock()
	p := m.reclaim.scopePrefix
	m.reclaim.mu.Unlock()
	if p != "" {
		return p
	}
	if testing.Testing() {
		return fmt.Sprintf("ark-test-term-%d-", os.Getpid())
	}
	return defaultTermScopePrefix
}

func (m *ShellManager) scopeOwnerTag() string {
	m.reclaim.mu.Lock()
	tag := m.reclaim.ownerTag
	m.reclaim.mu.Unlock()
	return tag
}

func (m *ShellManager) nextShellScopeSpec(shellID string) cgroup.Spec {
	safeID := cgroup.SafeUnitToken(shellID)
	unit := m.scopePrefix() + safeID
	shmName := fmt.Sprintf("ark-term-%d-%s", os.Getuid(), safeID)
	if testing.Testing() {
		shmName = fmt.Sprintf("ark-test-term-%d-%d-%s", os.Getuid(), os.Getpid(), safeID)
	}
	return cgroup.Spec{
		Slice:  cgroup.TerminalsSlice,
		Unit:   unit,
		SHMDir: filepath.Join("/dev/shm", shmName),
	}
}

func (m *ShellManager) openScopedShellPTY(shellID string, spec ShellSpec, argv []string, dir string, env []string, cols, rows int) (ptyConn, cgroup.Scope, error) {
	scopeSpec := m.nextShellScopeSpec(shellID)
	shmDir := cgroup.EnsureSHMDir(scopeSpec.SHMDir)
	scopeSpec.SHMDir = shmDir

	childEnv := append([]string(nil), env...)
	if shmDir != "" {
		childEnv = cgroup.WithEnvVar(childEnv, cgroup.SHMDirEnvKey, shmDir)
	}
	if owner := m.scopeOwnerTag(); owner != "" {
		childEnv = cgroup.WithEnvVar(childEnv, cgroup.OwnerEnvKey, owner)
	}

	if runtime.GOOS != "windows" && cgroup.SystemdUserAvailable() && len(argv) > 0 {
		if err := verifyExecutableExists(argv[0]); err != nil {
			return nil, cgroup.Scope{}, err
		}
		wrapped, sc, used := cgroup.WrapCommand(scopeSpec, argv)
		if used {
			sc.LinuxAccount = spec.Account
			sc.SHMDir = shmDir
			conn, err := openShellPTY(wrapped, dir, cgroup.EnsureSystemdEnv(childEnv), cols, rows)
			if err == nil {
				sc.FallbackPID = conn.Pid()
				return conn, sc, nil
			}
		}
	}
	conn, err := openShellPTY(argv, dir, childEnv, cols, rows)
	if err != nil {
		return nil, cgroup.Scope{}, err
	}
	return conn, cgroup.Scope{
		Slice:        scopeSpec.Slice,
		FallbackPID:  conn.Pid(),
		LinuxAccount: spec.Account,
		SHMDir:       shmDir,
		StartedAt:    time.Now(),
	}, nil
}

func (m *ShellManager) reclaimShell(s *Shell, grace time.Duration) {
	if s == nil {
		return
	}
	sc := s.scope
	if sc.FallbackPID <= 1 && s.conn != nil {
		sc.FallbackPID = s.conn.Pid()
	}
	if sc.Unit == "" && sc.CgroupPath == "" && sc.SHMDir == "" && sc.FallbackPID <= 1 {
		return
	}
	cgroup.Reclaim(context.Background(), sc, grace)
}

func (m *ShellManager) killShell(s *Shell, reason string) {
	s.mu.Lock()
	if s.killing || s.exitCode != nil {
		s.mu.Unlock()
		go m.reclaimShell(s, ShellKillGrace)
		m.remove(s)
		return
	}
	s.killing = true
	s.reason = reason
	s.mu.Unlock()
	go func() {
		s.conn.Kill(ShellKillGrace)
		m.reclaimShell(s, ShellKillGrace)
		<-s.done
		m.remove(s)
	}()
}

// ActiveScopeUnits returns the scope unit names of all currently running shells.
func (m *ShellManager) ActiveScopeUnits() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []string
	for _, s := range m.shells {
		if s.Running() && s.scope.Unit != "" {
			out = append(out, s.scope.Unit)
		}
	}
	return out
}

// SweepOrphanScopes reclaims orphaned shell scopes under ark-terminals.slice.
func (m *ShellManager) SweepOrphanScopes(minAge time.Duration, extraKeep ...string) (int, error) {
	keep := map[string]bool{}
	for _, u := range extraKeep {
		if n := cgroup.NormalizeUnit(u); n != "" {
			keep[n] = true
		}
	}
	for _, u := range m.ActiveScopeUnits() {
		keep[cgroup.NormalizeUnit(u)] = true
	}
	return cgroup.SweepOrphans(context.Background(), cgroup.TerminalsSlice, m.scopePrefix(), keep, minAge, ShellKillGrace, m.scopeOwnerTag())
}
