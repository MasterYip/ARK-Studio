// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

// Independent session cgroup scope lifecycle, full subtree + /dev/shm
// reclamation (A1, A3, A6, B1, D-0561 Option B), non-relayed shutdown, and
// orphan scope sweeping.

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/platform/cgroup"
)

const (
	defaultSessionScopePrefix = "ark-session-"
	postExitReclaimGrace      = 1500 * time.Millisecond
	stopReclaimGrace          = 2 * time.Second
)

type reclaimState struct {
	mu          sync.Mutex
	scopePrefix string
	scopeSlice  string
	ownerTag    string
	seq         atomic.Uint64
}

// SetScopePrefixForTest overrides the transient scope unit prefix for isolated
// tests (must start with "ark-test-" to allow SweepOrphanScopes during go test).
func (m *Manager) SetScopePrefixForTest(prefix string) {
	m.reclaim.mu.Lock()
	m.reclaim.scopePrefix = strings.TrimSpace(prefix)
	m.reclaim.mu.Unlock()
}

// SetScopeOwnerForTest overrides the ARK_SCOPE_OWNER tag for isolated tests.
func (m *Manager) SetScopeOwnerForTest(owner string) {
	m.reclaim.mu.Lock()
	m.reclaim.ownerTag = strings.TrimSpace(owner)
	m.reclaim.mu.Unlock()
}

func (m *Manager) scopeSlice() string {
	m.reclaim.mu.Lock()
	s := m.reclaim.scopeSlice
	m.reclaim.mu.Unlock()
	if s != "" {
		return s
	}
	return cgroup.SessionsSlice
}

func (m *Manager) scopePrefix() string {
	m.reclaim.mu.Lock()
	p := m.reclaim.scopePrefix
	m.reclaim.mu.Unlock()
	if p != "" {
		return p
	}
	if testing.Testing() {
		return fmt.Sprintf("ark-test-sess-%d-", os.Getpid())
	}
	return defaultSessionScopePrefix
}

func (m *Manager) scopeOwnerTag() string {
	m.reclaim.mu.Lock()
	tag := m.reclaim.ownerTag
	m.reclaim.mu.Unlock()
	if tag != "" {
		return tag
	}
	return cgroup.OwnerTag(m.Root)
}

func (m *Manager) nextScopeSpec(sessionID string) cgroup.Spec {
	seq := m.reclaim.seq.Add(1)
	safeID := cgroup.SafeUnitToken(sessionID)
	prefix := m.scopePrefix()
	unit := fmt.Sprintf("%s%s-%d", prefix, safeID, seq)
	shmName := fmt.Sprintf("ark-sess-%d-%s", os.Getuid(), safeID)
	if testing.Testing() {
		shmName = fmt.Sprintf("ark-test-sess-%d-%d-%s-%d", os.Getuid(), os.Getpid(), safeID, seq)
	}
	return cgroup.Spec{
		Slice:  m.scopeSlice(),
		Unit:   unit,
		SHMDir: filepath.Join("/dev/shm", shmName),
	}
}

func (m *Manager) sessionLinuxAccount(s *Session) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s == nil || s.Meta == nil {
		return ""
	}
	return strOr(s.Meta.Value("linux_account"))
}

func (m *Manager) recordScopeMeta(s *Session, sc cgroup.Scope) {
	if s == nil || s.Meta == nil {
		return
	}
	m.mu.Lock()
	changed := false
	if sc.Unit != "" {
		s.Meta.Set("scope_unit", sc.Unit)
		changed = true
	}
	if sc.CgroupPath != "" {
		s.Meta.Set("cgroup_path", sc.CgroupPath)
		changed = true
	}
	if sc.SHMDir != "" {
		s.Meta.Set("shm_dir", sc.SHMDir)
		changed = true
	}
	if changed {
		m.saveLocked(s)
	}
	m.mu.Unlock()
}

func (m *Manager) clearScopeMeta(s *Session) {
	if s == nil || s.Meta == nil {
		return
	}
	m.mu.Lock()
	changed := false
	for _, k := range []string{"scope_unit", "cgroup_path", "shm_dir"} {
		if s.Meta.Has(k) {
			s.Meta.Delete(k)
			changed = true
		}
	}
	if changed {
		m.saveLocked(s)
	}
	m.mu.Unlock()
}

func firstNonBlank(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func (m *Manager) scopeForSession(s *Session, p *process) cgroup.Scope {
	var sc cgroup.Scope
	if p != nil {
		sc = p.scope
		if sc.FallbackPID <= 1 {
			sc.FallbackPID = p.pid()
		}
	}
	if s != nil && s.Meta != nil {
		m.mu.Lock()
		metaUnit := strOr(s.Meta.Value("scope_unit"))
		metaCg := strOr(s.Meta.Value("cgroup_path"))
		metaSHM := strOr(s.Meta.Value("shm_dir"))
		metaAcct := strOr(s.Meta.Value("linux_account"))
		metaStarted, _ := parseISO(s.Meta.Value("started_at"))
		metaPID := int(intOr(s.Meta.Value("pid"), 0))
		m.mu.Unlock()
		sc.Unit = cgroup.NormalizeUnit(firstNonBlank(sc.Unit, metaUnit))
		sc.CgroupPath = firstNonBlank(sc.CgroupPath, metaCg)
		sc.SHMDir = firstNonBlank(sc.SHMDir, metaSHM)
		sc.LinuxAccount = firstNonBlank(sc.LinuxAccount, metaAcct)
		if sc.StartedAt.IsZero() && !metaStarted.IsZero() {
			sc.StartedAt = metaStarted
		}
		if sc.FallbackPID <= 1 && metaPID > 1 {
			sc.FallbackPID = metaPID
		}
	}
	if sc.Slice == "" {
		sc.Slice = m.scopeSlice()
	}
	if sc.CgroupPath == "" && sc.Unit != "" {
		sc.CgroupPath = cgroup.ScopeCgroupPath(sc.Slice, sc.Unit)
	}
	return sc
}

func (m *Manager) scopeFromRelayInfo(s *Session, info relayInfo, r *relayReply) cgroup.Scope {
	var sc cgroup.Scope
	sc.Slice = m.scopeSlice()
	replyUnit, replyCg := "", ""
	if r != nil {
		replyUnit, replyCg = r.ScopeUnit, r.CgroupPath
	}
	sc.Unit = cgroup.NormalizeUnit(firstNonBlank(replyUnit, info.ScopeUnit))
	sc.CgroupPath = firstNonBlank(replyCg, info.CgroupPath)
	sc.LinuxAccount = strings.TrimSpace(info.LinuxAccount)
	sc.SHMDir = strings.TrimSpace(info.SHMDir)
	if t, ok := parseISO(info.StartedAt); ok {
		sc.StartedAt = t
	}
	if r != nil && r.ChildPID > 1 {
		sc.FallbackPID = r.ChildPID
	} else if info.ChildPID > 1 {
		sc.FallbackPID = info.ChildPID
	}
	// Merge with persisted metadata in case relay.json was v1 or partial.
	merged := m.scopeForSession(s, &process{scope: sc, childPID: sc.FallbackPID})
	return merged
}

// reclaimSession guarantees full cgroup/process-tree and /dev/shm reclamation
// for session s, even if the main leader process has already exited (A1),
// including every scope kept from earlier natural exits.  Only explicit ends
// call it: a person's Stop or Close, Delete, and forced stops (D-0651).
func (m *Manager) reclaimSession(s *Session, p *process, grace time.Duration) cgroup.ReclaimResult {
	sc := m.scopeForSession(s, p)
	m.reclaimRetainedScopes(s, grace)
	if sc.Unit == "" && sc.CgroupPath == "" && sc.SHMDir == "" && sc.FallbackPID <= 1 {
		return cgroup.ReclaimResult{Empty: true}
	}
	res := cgroup.Reclaim(context.Background(), sc, grace)
	if res.Empty {
		m.clearScopeMeta(s)
	}
	return res
}

// retainedScopesKey lists scopes whose agent exited on its own while
// processes it started (nohup/setsid training) were still running.
const retainedScopesKey = "retained_scopes"

// afterAgentExit runs when the agent process ended.  A session a person
// stopped or closed is reclaimed in full; otherwise background processes the
// agent started keep running and their scope is kept until the session is
// stopped, closed or deleted (D-0651).
func (m *Manager) afterAgentExit(s *Session, p *process) {
	m.mu.Lock()
	manual := s != nil && isManuallyStoppedMeta(s.Meta)
	m.mu.Unlock()
	if manual {
		m.reclaimSession(s, p, postExitReclaimGrace)
		return
	}
	m.retainScope(s, p)
}

// retainScope moves the session's current scope into its retained list when
// processes are still running in it, and clears the current scope fields so
// the next agent start records its own.
func (m *Manager) retainScope(s *Session, p *process) {
	if s == nil || s.Meta == nil {
		return
	}
	sc := m.scopeForSession(s, p)
	relayPID := 0 // the relay is still in the scope while it hands over the exit
	if info, ok := readRelayInfo(s.Folder); ok {
		relayPID = info.RelayPID
	}
	if sc.CgroupPath != "" && scopeHasProcesses(sc.CgroupPath, relayPID) {
		entry := pyjson.NewObject("scope_unit", sc.Unit, "cgroup_path", sc.CgroupPath,
			"shm_dir", sc.SHMDir, "linux_account", sc.LinuxAccount)
		m.mu.Lock()
		list := retainedScopeList(s.Meta)
		dup := false
		for _, e := range list {
			if strOr(e.Value("cgroup_path")) == sc.CgroupPath {
				dup = true
				break
			}
		}
		if !dup {
			items := make([]any, 0, len(list)+1)
			for _, e := range list {
				items = append(items, e)
			}
			s.Meta.Set(retainedScopesKey, append(items, entry))
			m.saveLocked(s)
		}
		m.mu.Unlock()
	} else {
		m.mu.Lock()
		kept := len(retainedScopeList(s.Meta)) > 0
		m.mu.Unlock()
		// Nothing runs any more: clean up now, unless a kept scope may still
		// use the session's /dev/shm directory.
		if !kept && (sc.Unit != "" || sc.CgroupPath != "" || sc.SHMDir != "") {
			cgroup.Reclaim(context.Background(), sc, postExitReclaimGrace)
		}
	}
	m.clearScopeMeta(s)
}

// reclaimRetainedScopes ends every retained scope of s and forgets them.
func (m *Manager) reclaimRetainedScopes(s *Session, grace time.Duration) {
	if s == nil || s.Meta == nil {
		return
	}
	m.mu.Lock()
	list := retainedScopeList(s.Meta)
	m.mu.Unlock()
	if len(list) == 0 {
		return
	}
	for _, e := range list {
		sc := cgroup.Scope{
			Slice:        m.scopeSlice(),
			Unit:         cgroup.NormalizeUnit(strOr(e.Value("scope_unit"))),
			CgroupPath:   strOr(e.Value("cgroup_path")),
			SHMDir:       strOr(e.Value("shm_dir")),
			LinuxAccount: strOr(e.Value("linux_account")),
		}
		cgroup.Reclaim(context.Background(), sc, grace)
	}
	m.mu.Lock()
	s.Meta.Delete(retainedScopesKey)
	m.saveLocked(s)
	m.mu.Unlock()
}

func retainedScopeList(meta *pyjson.Object) []*pyjson.Object {
	raw, _ := meta.Value(retainedScopesKey).([]any)
	out := make([]*pyjson.Object, 0, len(raw))
	for _, v := range raw {
		if o, ok := v.(*pyjson.Object); ok {
			out = append(out, o)
		}
	}
	return out
}

// scopeHasProcesses reports whether a process other than ignorePID runs in
// the cgroup.
func scopeHasProcesses(cgPath string, ignorePID int) bool {
	raw, err := os.ReadFile(filepath.Join(cgPath, "cgroup.procs"))
	if err != nil {
		return false
	}
	for _, f := range strings.Fields(string(raw)) {
		if f != strconv.Itoa(ignorePID) {
			return true
		}
	}
	return false
}

// ShutdownNonRelayed cleanly terminates and reclaims all non-relayed child
// sessions owned directly by this server (e.g. desktop/dev builds with
// Relay=false, A6). Relayed sessions are left alive in ark-sessions.slice.
func (m *Manager) ShutdownNonRelayed() {
	type target struct {
		s *Session
		p *process
	}
	var targets []target
	for _, s := range m.all() {
		m.mu.Lock()
		p := s.proc
		if p != nil && p.relay == nil {
			s.stopRequested = true
			targets = append(targets, target{s: s, p: p})
		}
		m.mu.Unlock()
	}
	var wg sync.WaitGroup
	for _, t := range targets {
		wg.Add(1)
		go func(t target) {
			defer wg.Done()
			m.reclaimSession(t.s, t.p, stopReclaimGrace)
			select {
			case <-t.p.done:
			case <-time.After(3 * time.Second):
			}
		}(t)
	}
	wg.Wait()
}

// reclaimStaleEndedScopes settles scope/shm metadata left behind on sessions
// that Open() already marked stopped after a crash or unclean exit: reclaimed
// when a person stopped the session, else kept like any natural exit.
func (m *Manager) reclaimStaleEndedScopes() {
	for _, s := range m.all() {
		m.mu.Lock()
		active := activeStatuses[strOr(s.Meta.Value("status"))] || s.proc != nil
		hasScope := strOr(s.Meta.Value("scope_unit")) != "" || strOr(s.Meta.Value("cgroup_path")) != "" || strOr(s.Meta.Value("shm_dir")) != ""
		m.mu.Unlock()
		if active || !hasScope {
			continue
		}
		m.afterAgentExit(s, nil)
	}
}

// SweepOrphanScopes reclaims any live transient session scopes matching this
// manager's slice/prefix/owner that belong to no existing session and are at
// least minAge old (D-0561 Option B).  Scopes kept after a natural agent exit
// belong to their session until it is stopped or deleted (D-0651).
func (m *Manager) SweepOrphanScopes(minAge time.Duration) (int, error) {
	keep := map[string]bool{}
	for _, s := range m.all() {
		m.mu.Lock()
		p := s.proc
		units := []string{strOr(s.Meta.Value("scope_unit"))}
		for _, e := range retainedScopeList(s.Meta) {
			units = append(units, strOr(e.Value("scope_unit")))
		}
		m.mu.Unlock()
		if p != nil && p.scope.Unit != "" {
			units = append(units, p.scope.Unit)
		}
		for _, u := range units {
			if u != "" {
				keep[cgroup.NormalizeUnit(u)] = true
			}
		}
	}
	return cgroup.SweepOrphans(context.Background(), m.scopeSlice(), m.scopePrefix(), keep, minAge, stopReclaimGrace, m.scopeOwnerTag())
}

// startScopedProcess starts a non-relayed session process inside a transient
// scope when available (with clean fallback when systemd user scopes are not
// available), exporting ARK_SHM_DIR and ARK_SCOPE_OWNER.
func startScopedProcess(spec cgroup.Spec, linuxAccount, ownerTag string, argv []string, dir string, env []string) (*process, error) {
	name, err := lookProgram(argv[0], env)
	if err != nil {
		return nil, err
	}
	resolvedArgv := append([]string{name}, argv[1:]...)
	childEnv := append([]string(nil), env...)
	shmDir := cgroup.EnsureSHMDir(spec.SHMDir)
	spec.SHMDir = shmDir
	if shmDir != "" {
		childEnv = cgroup.WithEnvVar(childEnv, cgroup.SHMDirEnvKey, shmDir)
	}
	if ownerTag != "" {
		childEnv = cgroup.WithEnvVar(childEnv, cgroup.OwnerEnvKey, ownerTag)
	}
	wrapped, scope, used := cgroup.WrapCommand(spec, resolvedArgv)
	scope.LinuxAccount = linuxAccount
	scope.SHMDir = shmDir
	if used {
		childEnv = cgroup.EnsureSystemdEnv(childEnv)
		p, serr := startProcess(wrapped, dir, childEnv)
		if serr == nil {
			scope.FallbackPID = p.pid()
			p.scope = scope
			return p, nil
		}
	}
	p, err := startProcess(resolvedArgv, dir, childEnv)
	if err != nil {
		return nil, err
	}
	scope.Unit = ""
	scope.CgroupPath = ""
	scope.FallbackPID = p.pid()
	p.scope = scope
	return p, nil
}
