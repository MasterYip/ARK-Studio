// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package workspace

// Terminal cgroup scope isolation, full subtree + /dev/shm reclamation (A5),
// and unlimited default MaxTerminals with optional ARK_MAX_TERMINALS cap (D-0567).

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"arkstudio/go/internal/platform/cgroup"
	"arkstudio/go/internal/platform/procx"
	"arkstudio/go/internal/rnd"
)

const (
	defaultTermScopePrefix = "ark-term-"
	termPostExitGrace      = 1500 * time.Millisecond
	termStopReclaimGrace   = 2 * time.Second
)

// MaxTerminals caps concurrent one-shot command terminals. Default is 0
// (unlimited, per D-0567 once cgroup reclamation guarantees cleanup); set
// ARK_MAX_TERMINALS to a positive integer to enforce a cap.
var MaxTerminals = envOptionalLimit("ARK_MAX_TERMINALS", 0)

func envOptionalLimit(name string, def int) int {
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

func effectiveMaxTerminals() int {
	if MaxTerminals <= 0 {
		return 0
	}
	return MaxTerminals
}

type termManagerReclaim struct {
	mu          sync.Mutex
	scopePrefix string
	ownerTag    string
}

// SetScopePrefixForTest overrides the transient scope unit prefix for isolated
// tests (must start with "ark-test-" to enable SweepOrphanScopes during go test).
func (m *Manager) SetScopePrefixForTest(prefix string) {
	m.reclaim.mu.Lock()
	m.reclaim.scopePrefix = strings.TrimSpace(prefix)
	m.reclaim.mu.Unlock()
}

// SetOwnerRoot binds terminal scopes to a server root hash (ARK_SCOPE_OWNER)
// so multiple ARK instances on one Linux account never sweep each other.
func (m *Manager) SetOwnerRoot(root string) {
	m.reclaim.mu.Lock()
	m.reclaim.ownerTag = cgroup.OwnerTag(root)
	m.reclaim.mu.Unlock()
}

func (m *Manager) scopePrefix() string {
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

func (m *Manager) scopeOwnerTag() string {
	m.reclaim.mu.Lock()
	tag := m.reclaim.ownerTag
	m.reclaim.mu.Unlock()
	return tag
}

func (m *Manager) nextTermScopeSpec(id string) cgroup.Spec {
	safeID := cgroup.SafeUnitToken(id)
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

func (m *Manager) checkTerminalLimit() error {
	lim := effectiveMaxTerminals()
	if lim <= 0 {
		return nil
	}
	m.mu.Lock()
	active := 0
	for _, t := range m.sessions {
		if t.running() {
			active++
		}
	}
	m.mu.Unlock()
	if active >= lim {
		return werr(409, "too many running terminals (limit %d); stop one first", lim)
	}
	return nil
}

func verifyExecutableExists(program string) error {
	if strings.TrimSpace(program) == "" {
		return exec.ErrNotFound
	}
	if strings.ContainsRune(program, os.PathSeparator) || (runtime.GOOS == "windows" && strings.ContainsRune(program, '/')) {
		_, err := os.Stat(program)
		return err
	}
	_, err := exec.LookPath(program)
	return err
}

func (m *Manager) startScopedTerminal(t *Terminal, text, target string, o StartOptions, availability PTYInfo) (ptyProcess, error) {
	t.ID = "term_" + rnd.UUID4Hex()[:12]
	spec := m.nextTermScopeSpec(t.ID)
	shmDir := cgroup.EnsureSHMDir(spec.SHMDir)
	spec.SHMDir = shmDir
	owner := m.scopeOwnerTag()

	prepEnv := func(base []string) []string {
		out := append([]string(nil), base...)
		if shmDir != "" {
			out = cgroup.WithEnvVar(out, cgroup.SHMDirEnvKey, shmDir)
		}
		if owner != "" {
			out = cgroup.WithEnvVar(out, cgroup.OwnerEnvKey, owner)
		}
		return out
	}

	var ptyHandle ptyProcess
	if o.PTY && availability.Available {
		env := prepEnv(terminalEnv(true))
		var (
			sc  cgroup.Scope
			err error
		)
		ptyHandle, sc, err = startScopedPTY(spec, text, target, env, int(t.cols), int(t.rows))
		if err != nil {
			ptyHandle = nil
			t.ptyFallback = "PTY could not start (" + err.Error() + "); using stdio"
		} else {
			t.scope = sc
		}
	}
	if ptyHandle != nil {
		t.pty, t.ptyBackend, t.h, t.cmd = true, availability.Backend, ptyHandle, ptyHandle.command()
		return ptyHandle, nil
	}
	if err := t.startScopedStdio(spec, text, target, prepEnv(terminalEnv(false))); err != nil {
		return nil, werr(400, "could not start command: %s", osMessage(err))
	}
	return nil, nil
}

func (t *Terminal) startScopedStdio(spec cgroup.Spec, text, dir string, env []string) error {
	var (
		cmd   *exec.Cmd
		scope cgroup.Scope
	)
	if runtime.GOOS != "windows" && cgroup.SystemdUserAvailable() {
		argv := shellArgv(text)
		if err := verifyExecutableExists(argv[0]); err != nil {
			return err
		}
		wrapped, sc, used := cgroup.WrapCommand(spec, argv)
		if used {
			cmd = exec.Command(wrapped[0], wrapped[1:]...)
			setNewSession(cmd)
			cmd.Env = cgroup.EnsureSystemdEnv(env)
			scope = sc
		}
	}
	if cmd == nil {
		cmd = shellCommand(text)
		cmd.Env = env
		scope = cgroup.Scope{Slice: spec.Slice, SHMDir: spec.SHMDir, StartedAt: time.Now()}
	}
	cmd.Dir = dir
	if err := t.attachAndStartStdio(cmd); err != nil {
		// If systemd-run failed to spawn, retry directly once without scope wrap.
		if scope.Unit != "" {
			direct := shellCommand(text)
			direct.Dir = dir
			direct.Env = env
			if derr := t.attachAndStartStdio(direct); derr == nil {
				t.scope = cgroup.Scope{
					Slice:       spec.Slice,
					FallbackPID: direct.Process.Pid,
					SHMDir:      spec.SHMDir,
					StartedAt:   time.Now(),
				}
				return nil
			}
		}
		return err
	}
	scope.FallbackPID = cmd.Process.Pid
	t.scope = scope
	return nil
}

func (t *Terminal) attachAndStartStdio(cmd *exec.Cmd) error {
	stdinR, stdinW, err := os.Pipe()
	if err != nil {
		return err
	}
	outR, outW, err := os.Pipe()
	if err != nil {
		stdinR.Close()
		stdinW.Close()
		return err
	}
	errR, errW, err := os.Pipe()
	if err != nil {
		stdinR.Close()
		stdinW.Close()
		outR.Close()
		outW.Close()
		return err
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = stdinR, outW, errW
	err = cmd.Start()
	stdinR.Close()
	outW.Close()
	errW.Close()
	if err != nil {
		stdinW.Close()
		outR.Close()
		errR.Close()
		return err
	}
	t.cmd, t.stdin = cmd, stdinW
	t.h = &stdioHandle{cmd: cmd}
	t.pumps.Add(2)
	go t.pump("stdout", outR)
	go t.pump("stderr", errR)
	return nil
}

func (m *Manager) reclaimTerminal(t *Terminal, grace time.Duration) {
	if t == nil {
		return
	}
	sc := t.scope
	if sc.FallbackPID <= 1 && t.h != nil {
		sc.FallbackPID = t.h.pid()
	}
	if sc.Unit == "" && sc.CgroupPath == "" && sc.SHMDir == "" && sc.FallbackPID <= 1 {
		return
	}
	cgroup.Reclaim(context.Background(), sc, grace)
}

func (m *Manager) killAndReclaim(t *Terminal) {
	m.reclaimTerminal(t, termStopReclaimGrace)
	if !t.hasExited() {
		if t.h != nil {
			procx.GracefulKillTree(t.h.pid(), termStopReclaimGrace)
		}
		select {
		case <-t.exited:
		case <-time.After(3 * time.Second):
			if t.cmd != nil && t.cmd.Process != nil {
				_ = t.cmd.Process.Kill()
			}
		}
		m.reclaimTerminal(t, termPostExitGrace)
	}
}

// SweepOrphanScopes reclaims orphaned terminal scopes under ark-terminals.slice
// matching this manager's prefix and ownerTag that are not active.
func (m *Manager) SweepOrphanScopes(minAge time.Duration, extraKeep ...string) (int, error) {
	keep := map[string]bool{}
	for _, u := range extraKeep {
		if n := cgroup.NormalizeUnit(u); n != "" {
			keep[n] = true
		}
	}
	m.mu.Lock()
	for _, t := range m.sessions {
		if t.running() && t.scope.Unit != "" {
			keep[cgroup.NormalizeUnit(t.scope.Unit)] = true
		}
	}
	m.mu.Unlock()
	return cgroup.SweepOrphans(context.Background(), cgroup.TerminalsSlice, m.scopePrefix(), keep, minAge, termStopReclaimGrace, m.scopeOwnerTag())
}
