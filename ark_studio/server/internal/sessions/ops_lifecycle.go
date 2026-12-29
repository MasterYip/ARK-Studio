// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

// Session continuation, forking, relaunch, archiving, and deletion lifecycle operations (split from ops.go).

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
	"arkstudio/go/internal/providers"
)

type ContinueOptions struct {
	Platform, Model, Effort, AccessMode, ModelAccount any
	Context                                           any
	Actor                                             string
	Resume                                            bool
	ProjectManage                                     *bool
	KeepQueue                                         bool // send-now: other queued messages stay queued
	// Fresh: seeded new conversation (never native resume); AccountSwitch: auto switch.
	Fresh, AccountSwitch bool
	// WorkerID / WorkerExplicit attach or detach a remote worker mirror (T-0262).
	WorkerID          string
	WorkerExplicit    bool
	PreferredDevices  []string
	PreferredExplicit bool
	ExpectedStopGen   *uint64 // atomic manual-stop guard for auto recovery (F-0461)
}

func isNoneOrEmpty(v any) bool { return v == nil || v == "" }

// ContinueSession is SessionManager.continue_session.
func (m *Manager) ContinueSession(h *Hooks, id, text string, o ContinueOptions) (*pyjson.Object, error) {
	text = WithoutPastedTokens(text) // preamble.go: the session has its own token
	s, err := m.Get(id)
	if err != nil {
		return nil, err
	}
	actor := o.Actor
	if !s.continueMu.TryLock() {
		return nil, serr("another continuation is in progress", 409, "")
	}
	defer s.continueMu.Unlock()
	if err := m.checkPreTurnBudget(s, actor, "continue"); err != nil {
		return nil, err
	}
	if err := m.lockAndCheckContinueStopGuard(s, o); err != nil {
		return nil, err
	}
	if actor == "" {
		actor = strOr(s.Meta.Value("actor"))
	}
	platformNow := s.Meta.Value("platform")
	curWorkerObj, _ := s.Meta.Value("remote_worker").(*pyjson.Object)
	if curWorkerObj != nil {
		curWorkerObj = curWorkerObj.Copy()
	}
	curWorkerID := ""
	if curWorkerObj != nil {
		curWorkerID = strOr(curWorkerObj.Value("id"))
	}
	curWorktreeMeta, _ := s.Meta.Value("worktree").(*pyjson.Object)
	hasWorktree := curWorktreeMeta != nil && pyjson.Truthy(curWorktreeMeta.Value("path"))
	m.mu.Unlock()
	if o.WorkerExplicit {
		o.WorkerID = limit(pytext.Strip(o.WorkerID), 80)
	}
	workerChanged := o.WorkerExplicit && o.WorkerID != curWorkerID
	var resolvedWorker *pyjson.Object
	if workerChanged && o.WorkerID != "" {
		if hasWorktree {
			return nil, serr("cannot combine worktree and remote worker_id in the same session", 400, "")
		}
		if h == nil || h.ResolveWorker == nil {
			return nil, serr("remote worker bridge is not configured on this server", 503, "")
		}
		mirrorDir, wName, wOS, wAllowExec, ok := h.ResolveWorker(actor, o.WorkerID)
		if !ok || !isDir(mirrorDir) {
			return nil, serr("remote worker is offline or not found: "+o.WorkerID, 409, "WORKER_OFFLINE")
		}
		resolvedWorker = pyjson.NewObject(
			"id", o.WorkerID, "name", wName, "os", wOS,
			"mirror_dir", mirrorDir, "allow_exec", wAllowExec,
		)
	}
	if workerChanged {
		// Switching working directories requires a fresh process with handoff,
		// not a provider-native resume tied to the previous cwd.
		o.Resume = false
	}
	// A long-lived Claude Code session that ended (idle, stopped, crashed,
	// server restart) continues its own conversation.
	if !o.Resume && !o.Fresh && !workerChanged && pyEq(platformNow, "claude") && m.streamEnabled() && m.Resumable(s) && !m.IsActive(s) &&
		(isNoneOrEmpty(o.Platform) || pyEq(o.Platform, "claude")) {
		o.Resume = true
	}
	// Gemini CLI continues its own conversation with --resume (gemini.go),
	// Antigravity CLI with --conversation (antigravity.go), Codex its thread
	// with `codex exec resume <id>`, DSH headless with `--session-id <id>`,
	// and OpenCode with `opencode run --session <id>`.
	for _, p := range []string{"gemini", PlatformAntigravity, "codex", "dsh", "opencode"} {
		if !o.Resume && !o.Fresh && !workerChanged && pyEq(platformNow, p) && m.Resumable(s) && !m.IsActive(s) &&
			(isNoneOrEmpty(o.Platform) || pyEq(o.Platform, p)) {
			o.Resume = true
		}
	}
	if o.Resume {
		if !m.Resumable(s) {
			return nil, serr("this session has no provider session id to resume", 409, "SESSION_NOT_RESUMABLE")
		}
		if !isNoneOrEmpty(o.Platform) && !pyEq(o.Platform, platformNow) {
			return nil, serr("a provider-native resume keeps the original platform", 400, "SESSION_RESUME_PLATFORM")
		}
	}
	text = pytext.Strip(text)
	if err := checkPrompt("the message", text); err != nil {
		return nil, err
	}
	if o.ExpectedStopGen == nil {
		text, _ = m.ConsumePendingNotes(s, text)
	}
	if m.IsActive(s) {
		if o.ExpectedStopGen != nil {
			return nil, serr("session was active during guarded automatic continuation", 409, "SESSION_STOPPED")
		}
		// Values equal to the session's own are not a change.
		m.mu.Lock()
		changes := func(v any, key string) bool {
			return !isNoneOrEmpty(v) && pytext.Strip(strOr(v)) != strOr(s.Meta.Value(key))
		}
		accountOverride := false
		if o.ModelAccount != nil {
			reqAcct := pytext.Strip(strOr(o.ModelAccount))
			curAcct := strOr(s.Meta.Value("model_account"))
			switch reqAcct {
			case "":
				// Explicitly requested "follow policy" — check below once stopped if needed.
				accountOverride = curAcct != ""
			case AccountServer:
				accountOverride = curAcct != ""
			default:
				accountOverride = reqAcct != curAcct
			}
		}
		pmChanged := o.ProjectManage != nil && *o.ProjectManage != pyjson.Truthy(s.Meta.Value("project_manage"))
		overrides := changes(o.Platform, "platform") || changes(o.Model, "model") || changes(o.Effort, "effort") || changes(o.AccessMode, "access_mode") || pmChanged || accountOverride || workerChanged
		waitingStream := isStream(s) && s.Meta.Value("turn_state") == "waiting"
		m.mu.Unlock()
		if overrides && waitingStream {
			// A parked long-lived process between turns can be recycled cleanly
			// so a provider/account/model/effort/worker change takes effect on this turn.
			m.stopStream(s)
			deadline := time.Now().Add(5 * time.Second)
			for m.IsActive(s) && time.Now().Before(deadline) {
				time.Sleep(50 * time.Millisecond)
			}
			if m.IsActive(s) {
				return nil, serr("stop the running session before changing provider or access", 409, "")
			}
			// Preserve native resume when only model/effort/access changed on the same platform.
			if !o.Resume && !o.Fresh && !workerChanged && m.Resumable(s) && (isNoneOrEmpty(o.Platform) || pyEq(o.Platform, platformNow)) {
				o.Resume = true
			}
		} else if overrides {
			return nil, serr("stop the running session before changing provider or access", 409, "")
		} else {
			m.mu.Lock()
			followup := pyjson.Truthy(s.Meta.Value("followup"))
			m.mu.Unlock()
			if followup {
				m.Reopen(s)
				return m.SendInput(h, id, text, o.Context)
			}
			return nil, serr("stop the running one-shot session before correcting it", 409, "")
		}
	}
	entries, err := m.contextEntries(h, s, o.Context)
	if err != nil {
		return nil, err
	}
	if text == "" && len(entries) == 0 {
		return nil, serr("correction text or attached context is required", 400, "")
	}
	newPlatform := pytext.Strip(strOr(or(o.Platform, platformNow)))
	preset, err := m.Preset(newPlatform, AgentOverrides(h, actor))
	if err != nil {
		return nil, err
	}
	if !providers.Available(preset) {
		return nil, serr(pyjson.Str(preset.Value("label"))+" is not installed or configured", 400, "")
	}
	switching := newPlatform != strOr(platformNow)
	if switching && newPlatform == "shell" {
		return nil, serr("select a model provider to continue this conversation", 400, "")
	}
	var accountID, accountLabel string
	accountSwitched := false
	if switching {
		account, err := m.startAccount(h, actor, newPlatform, strOr(o.ModelAccount))
		if err != nil {
			return nil, err
		}
		if account != nil {
			accountID, accountLabel = account.ID, account.Label
		}
	} else if o.ModelAccount != nil {
		m.mu.Lock()
		curAccount := strOr(s.Meta.Value("model_account"))
		m.mu.Unlock()
		account, err := m.startAccount(h, actor, newPlatform, strOr(o.ModelAccount))
		if err != nil {
			return nil, err
		}
		if account != nil {
			accountID, accountLabel = account.ID, account.Label
		}
		if accountID != curAccount {
			accountSwitched = true
			o.Resume = false
		}
	} else if _, err := m.spawnAccount(h, s, actor, newPlatform); err != nil {
		return nil, accountError(err)
	}
	m.mu.Lock()
	accessIn := o.AccessMode
	if isNoneOrEmpty(accessIn) {
		accessIn = s.Meta.Value("access_mode")
	}
	prevModel := pytext.Strip(strOr(s.Meta.Value("model")))
	prevEffort := pytext.Strip(strOr(s.Meta.Value("effort")))
	newEffort := prevEffort
	if switching || o.Effort != nil {
		newEffort = limit(pytext.Strip(strOr(o.Effort)), 40)
	}
	modelIn := o.Model
	if modelIn == nil {
		modelIn = ""
		if !switching {
			modelIn = prevModel
		}
	}
	newModel := limit(pytext.Strip(pyjson.Str(modelIn)), 80)
	original := pytext.Strip(strOr(s.Meta.Value("prompt")))
	awaitingFirst := pyjson.Truthy(s.Meta.Value("awaiting_first"))
	needsHandoff := switching || accountSwitched || (workerChanged && !awaitingFirst) || o.Fresh || (!o.Resume && pyjson.Truthy(s.Meta.Value("provider_switched")))
	m.mu.Unlock()
	if switching && newModel != "" && newModel == prevModel && !m.presetSupportsModel(preset, newModel) {
		newModel = ""
	}
	newAccess, err := m.validatePermissionMode(accessIn, preset)
	if err != nil {
		return nil, err
	}
	if switching && newEffort != "" && newEffort == prevEffort && m.checkEffort(preset, newModel, newEffort) != nil {
		newEffort = ""
	}
	if err := m.checkEffort(preset, newModel, newEffort); err != nil {
		return nil, err
	}
	var handoff, tail string
	if needsHandoff {
		handoff, err = m.handoffContext(s, s.Folder)
	} else if !o.Resume && !awaitingFirst {
		tail, err = m.outputTail(s, 4000)
	}
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	var queued []string
	var queueEntries []*pyjson.Object
	var queuedMedia []any
	if !o.KeepQueue {
		for _, entry := range objects(s.Meta.Value("steer_queue")) {
			if entry.Value("status") != "delivered" {
				queueEntries = append(queueEntries, entry)
				if msg := strOr(entry.Value("text")); strings.TrimSpace(msg) != "" {
					queued = append(queued, msg)
				}
				queuedMedia = append(queuedMedia, steerContextLocked(entry)...)
			}
		}
	}
	m.mu.Unlock()
	// The images of queued messages go with this turn too.
	for _, e := range m.steerEntries(s, queuedMedia) {
		dup := false
		for _, have := range entries {
			dup = dup || (have.Value("kind") == "media" && have.Value("path") == e.Value("path"))
		}
		if !dup {
			e.Set("id", "ctx-"+strconv.Itoa(len(entries)+1))
			entries = append(entries, e)
		}
	}
	var prompt string
	if o.Resume || needsHandoff {
		prompt = text
		if len(queued) > 0 {
			prompt += "\n\n## Queued interventions\n" + strings.Join(queued, "\n\n")
		}
		if len(entries) > 0 {
			prompt += renderContext(entries)
		}
		prompt = pytext.Strip(prompt)
		if needsHandoff {
			m.mu.Lock()
			projSnap := objOr(deepCopy(s.Meta.Value("project")))
			m.mu.Unlock()
			anchor := m.handoffRulesAnchor(h, s, preset, projSnap, actor)
			if anchor != "" {
				prompt = handoff + "\n\n" + anchor + "\n\n## Next user message\n" + prompt
			} else {
				prompt = handoff + "\n\n## Next user message\n" + prompt
			}
		}
	} else if awaitingFirst {
		prompt = text
		if len(entries) > 0 {
			prompt += renderContext(entries)
		}
		prompt = pytext.Strip(prompt)
	} else {
		prompt = original
		if tail != "" {
			prompt += "\n\n## Previous output\n" + tail
		}
		if len(queued) > 0 {
			prompt += "\n\n## Queued interventions\n" + strings.Join(queued, "\n\n")
		}
		if len(entries) > 0 {
			prompt += renderContext(entries)
		}
		if text != "" {
			prompt += "\n\n## User correction\n" + text
		}
	}
	if err := checkPrompt("the message with its context", prompt); err != nil {
		return nil, err
	}
	m.mu.Lock()
	worktreeMeta, _ := s.Meta.Value("worktree").(*pyjson.Object)
	allowShared := pyjson.Truthy(s.Meta.Value("allow_shared_worktree"))
	cwdMeta := or(s.Meta.Value("cwd"), "")
	m.mu.Unlock()
	var effectiveWorker *pyjson.Object
	if workerChanged {
		effectiveWorker = resolvedWorker
	} else if curWorkerObj != nil && curWorkerID != "" {
		effectiveWorker = curWorkerObj.Copy()
	}
	var worktree *pyjson.Object
	cwd := ""
	if effectiveWorker != nil {
		if !isDir(strOr(effectiveWorker.Value("mirror_dir"))) {
			return nil, serr("remote worker is offline or not found: "+strOr(effectiveWorker.Value("id")), 409, "WORKER_OFFLINE")
		}
		cwd = "."
	} else if worktreeMeta != nil && pyjson.Truthy(worktreeMeta.Value("path")) {
		if worktree, err = m.resolveWorktree(h, pyjson.Str(worktreeMeta.Value("path")), allowShared, s.ID); err != nil {
			return nil, err
		}
		cwd = "."
	} else if workerChanged {
		cwd = ""
	} else if cwd, err = safeRelative(cwdMeta, "cwd"); err != nil {
		return nil, err
	}
	if err := m.lockAndCheckContinueStopGuard(s, o); err != nil {
		return nil, err
	}
	if o.ExpectedStopGen != nil {
		text, _ = m.drainPendingNotesLocked(s, text)
	}
	m.clearClosedForManualContinueLocked(s, o)
	if m.expirePendingLocked(s, "a new turn started before a decision") > 0 {
		m.saveLocked(s)
	}
	meta := s.Meta
	for _, entry := range queueEntries {
		entry.Set("status", "delivered").Set("delivered_at", NowISO()).Set("channel", "continue").Set("error", "")
	}
	if needsHandoff {
		meta.Set("fresh_handoff", true)
	}
	if switching || accountSwitched {
		if switching {
			meta.Set("provider_switched", true)
		}
		meta.Delete("native_session_id")
		meta.Delete("resume_native_id")
		meta.Delete("resumed_natively_at")
		meta.Delete("model_account")
		meta.Delete("model_account_label")
		if accountID != "" {
			meta.Set("model_account", accountID).Set("model_account_label", accountLabel)
		}
	}
	if workerChanged {
		meta.Delete("native_session_id")
		meta.Delete("resume_native_id")
		meta.Delete("resumed_natively_at")
		meta.Set("worker_switched", true)
		if resolvedWorker != nil {
			meta.Set("remote_worker", resolvedWorker.Copy()).Set("session_type", "remote_worker").Set("cwd", ".")
		} else {
			meta.Delete("remote_worker")
			meta.Set("session_type", "standard").Set("cwd", ".")
		}
	}
	if o.PreferredExplicit {
		SetPreferredDevices(meta, o.PreferredDevices)
	}
	turn := intOr(meta.Value("turn"), 1) + 1
	nextPM := nextProjectManageFlag(meta, newAccess, o.ProjectManage)
	meta.Set("platform", preset.Value("id")).Set("platform_label", preset.Value("label")).Set("actor", actor).
		Set("model", newModel).Set("effort", newEffort).Set("access_mode", newAccess).Set("permission_mode", newAccess).
		Set("project_manage", nextPM).Set("turn", turn)
	history, ok := meta.Value("permission_history").([]any)
	if !ok {
		history = []any{}
	}
	meta.Set("permission_history", append(history, pyjson.NewObject("mode", newAccess, "at", NowISO(), "turn", turn, "source", "continue")))
	if !o.AccountSwitch {
		resetAutoRecoveryTried(meta) // a turn the person started: reset tried accounts and fallback steps
	}
	meta.Set("followup", pyjson.Truthy(preset.Value("followup")))
	if worktree != nil {
		meta.Set("worktree", worktree.Copy())
	} else {
		meta.Set("worktree", meta.Value("worktree"))
	}
	meta.Set("status", "starting").Set("error", "").Set("notice", "").Set("ended_at", nil).Set("exit_code", nil).
		Set("pid", nil).Set("started_at", nil).Set("last_activity_at", NowISO())
	meta.Delete("turn_end")
	if o.Resume {
		meta.Set("resume_native_id", strOr(meta.Value("native_session_id"))).Set("resumed_natively_at", NowISO())
	}
	s.stopRequested = false
	s.proc = nil
	projectRef := objOr(deepCopy(meta.Value("project")))
	apiBase := strOr(objOr(meta.Value("api")).Value("base"))
	readToken := strOr(meta.Value("read_token"))
	if readToken == "" {
		// The previous run's token was revoked when it ended: a fresh one.
		readToken = newReadToken()
		meta.Set("read_token", readToken)
	}
	meta.Set("read_token_issued_at", NowISO())
	m.mu.Unlock()
	m.recordContinueInput(s, text, entries)
	workspace := s.Workspace()
	artifacts := filepath.Join(workspace, "artifacts")
	_ = os.MkdirAll(artifacts, 0o755)
	var cwdDir string
	if effectiveWorker != nil {
		cwdDir = strOr(effectiveWorker.Value("mirror_dir"))
	} else if worktree != nil {
		cwdDir = pyjson.Str(worktree.Value("path"))
	} else {
		cwdDir = workspace
		if cwd != "" {
			cwdDir = filepath.Join(workspace, filepath.FromSlash(cwd))
		}
		_ = os.MkdirAll(cwdDir, 0o755)
	}
	label := cwd
	if label == "" {
		label = "."
	}
	m.refreshWorkspacePermission(s, preset, workspace, projectRef, apiBase, label)
	if o.Resume || preset.Value("id") == "gemini" {
		// A resumed Claude Code session gets the pasted images as image
		// blocks, Gemini as @ references (gemini.go).
		m.mu.Lock()
		for _, e := range entries {
			if e.Value("kind") == "media" {
				s.pendingEntries = append(s.pendingEntries, e)
			}
		}
		m.mu.Unlock()
	}
	if err := m.spawn(h, s, preset, prompt, cwdDir, workspace, artifacts, projectRef, apiBase, readToken, false, actor); err != nil {
		return nil, err
	}
	m.mu.Lock()
	s.Meta.Delete("provider_switched")
	s.Meta.Delete("fresh_handoff")
	s.Meta.Set("continued_at", NowISO())
	m.saveLocked(s)
	m.mu.Unlock()
	if switching && accountID != "" && h != nil && h.OnModelAccountUse != nil {
		h.OnModelAccountUse(actor, s.ID, accountID, newPlatform)
	}
	return m.Public(s, true), nil
}

func pyEq(a, b any) bool { return pyjson.Str(a) == pyjson.Str(b) && sameKind(a, b) }

func sameKind(a, b any) bool {
	_, as := a.(string)
	_, bs := b.(string)
	return as == bs
}

func (m *Manager) forkContext(parent *Session) (string, error) {
	m.mu.Lock()
	title := pyjson.Str(or(parent.Meta.Value("title"), "untitled"))
	status := pyjson.Str(or(parent.Meta.Value("status"), "unknown"))
	mode := permissionLabels[pyjson.Str(or(parent.Meta.Value("access_mode"), "read_only"))]
	m.mu.Unlock()
	if mode == "" {
		mode = "read-only"
	}
	lines := []string{
		"## Side chat context",
		"You are a side chat branched from ARK session `" + parent.ID + "` (" + title + ").",
		"- The parent process keeps running independently; this side chat is a new process " +
			"with its own private workspace. Files are not shared with the parent.",
		"- Parent status: " + status,
		"- Parent permission mode: " + mode,
		"- Use the parent context below to answer; do not assume you can see the parent's files.",
	}
	if data, err := m.Transcript(parent.ID); err == nil {
		var messages []*pyjson.Object
		for _, item := range objects(data.Value("items")) {
			if item.Value("type") == "message" && pytext.Strip(strOr(item.Value("text"))) != "" {
				messages = append(messages, item)
			}
		}
		if len(messages) > 0 {
			lines = append(lines, "### Recent parent conversation")
			if len(messages) > 6 {
				messages = messages[len(messages)-6:]
			}
			for _, item := range messages {
				text := pytext.Strip(strOr(item.Value("text")))
				lines = append(lines, "**"+pyjson.Str(or(item.Value("role"), "assistant"))+":** "+cutMarked(text, 900))
			}
		}
	}
	tail, err := m.outputTail(parent, 1200)
	if err != nil {
		return "", err
	}
	if tail != "" {
		lines = append(lines, "### Latest parent output\n```\n"+tail+"\n```")
	}
	return "\n\n" + cutMarked(strings.Join(lines, "\n\n"), maxForkContext), nil
}

// ForkSession is SessionManager.fork_session.
func (m *Manager) ForkSession(h *Hooks, id string, body *pyjson.Object, baseURL, actor string) (*Session, error) {
	parent, err := m.Get(id)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	pm := deepCopy(parent.Meta).(*pyjson.Object)
	m.mu.Unlock()
	if actor == "" {
		actor = strOr(pm.Value("actor"))
	}
	if pm.Value("status") == "archived" {
		return nil, serr("the parent session is archived", 400, "")
	}
	prompt := pytext.Strip(strOr(or(body.Value("prompt"), body.Value("text"))))
	if err := checkPrompt("the prompt", prompt); err != nil {
		return nil, err
	}
	relation := strings.ReplaceAll(pytext.Lower(pytext.Strip(pyjson.Str(or(body.Value("mode"), "side_chat")))), "-", "_")
	if relation != "side_chat" && relation != "fork" {
		return nil, serr("mode must be side_chat or fork", 400, "")
	}
	if prompt == "" && relation != "fork" {
		return nil, serr("a side-chat prompt is required", 400, "")
	}
	platform := strOr(or(body.Value("platform"), pm.Value("platform")))
	if platform == "shell" {
		return nil, serr("select a model provider to continue a conversation", 400, "")
	}
	preset, err := m.Preset(platform, AgentOverrides(h, actor))
	if err != nil {
		return nil, err
	}
	accessIn := body.Value("access_mode")
	if isNoneOrEmpty(accessIn) {
		accessIn = pm.Value("access_mode")
	}
	access, err := m.validatePermissionMode(accessIn, preset)
	if err != nil {
		return nil, err
	}
	samePlatform := platform == strOr(pm.Value("platform"))
	pick := func(key string, n int) string {
		var v any
		if bv, ok := body.Get(key); ok && bv != nil {
			v = bv
		} else if samePlatform {
			v = pm.Value(key)
		}
		return limit(pytext.Strip(strOr(v)), n)
	}
	model, effort := pick("model", 80), pick("effort", 40)
	if err := m.checkEffort(preset, model, effort); err != nil {
		return nil, err
	}
	label := "Side chat · "
	if relation == "fork" {
		label = "Fork · "
	}
	title := limit(pyjson.Str(or(body.Value("title"), label+pyjson.Str(or(pm.Value("title"), parent.ID)))), maxTitle)
	// The account: the one asked for, else the parent's on the same
	// platform (the server's own setup when it had none).  Only the same
	// account has the parent's native history.
	parentAccount := strOr(pm.Value("model_account"))
	account := limit(pytext.Strip(bodyStr(body, "model_account")), 40)
	if account == "" && samePlatform {
		account = parentAccount
		if account == "" {
			account = AccountServer
		}
	}
	sameAccount := account == parentAccount || (account == AccountServer && parentAccount == "")
	// A fork the provider can make itself starts with the parent's whole
	// conversation; otherwise it is seeded with a summary of it.
	native, nativeOK := "", false
	var point *forkPoint
	if body.Has("fork_at") {
		if relation != "fork" {
			return nil, serr("a message boundary requires fork mode", 400, "")
		}
		point, err = m.resolveForkPoint(parent, bodyStr(body, "fork_at"))
		if err != nil {
			return nil, err
		}
	}
	if relation == "fork" && sameAccount && point == nil {
		native, nativeOK = m.canForkNatively(parent, platform)
	}
	var composed string
	if nativeOK {
		composed = prompt
		if composed == "" && (platform == "codex" || platform == "opencode") {
			composed = nativeForkPrompt // codex exec fork / opencode run --fork needs a prompt
		}
	} else {
		if prompt == "" {
			prompt = nativeForkPrompt
		}
		composed = prompt
	}
	if relation == "side_chat" {
		forkCtx, err := m.forkContext(parent)
		if err != nil {
			return nil, err
		}
		composed = prompt + forkCtx // Start checks the length
	}
	var cwd any = ""
	if c := pm.Value("cwd"); c != nil && c != "" && c != "." {
		cwd = c
	}
	startBody := pyjson.NewObject("platform", platform, "title", title, "prompt", composed, "model", model,
		"effort", effort, "access_mode", access, "agent", strOr(or(body.Value("agent"), pm.Value("agent"))),
		"task", strOr(or(body.Value("task"), pm.Value("task_ref"))), "cwd", cwd, "parent_id", parent.ID,
		"model_account", account)
	if nativeOK {
		startBody.Set("fork_native_id", native)
	}
	var history func(string) (string, error)
	if relation == "fork" {
		history = func(folder string) (string, error) { return m.handoffAt(parent, folder, point) }
	}
	s, err := m.startWithHistory(h, startBody, baseURL, actor, history, nativeOK)
	if err != nil {
		return nil, err
	}
	method := "seeded"
	if nativeOK {
		method = "native"
	}
	m.SetMeta(s, "relation", relation, "side_chat_of", parent.ID, "forked_from", parent.ID,
		"forked_at", NowISO(), "fork_prompt", prompt, "fork_method", method)
	return s, nil
}

// Relaunch is SessionManager.relaunch.
func (m *Manager) Relaunch(h *Hooks, id, baseURL, actor string) (*Session, error) {
	old, err := m.Get(id)
	if err != nil {
		return nil, err
	}
	if m.IsActive(old) {
		return nil, serr("stop the session before relaunching it", 409, "")
	}
	m.mu.Lock()
	meta := deepCopy(old.Meta).(*pyjson.Object)
	m.mu.Unlock()
	if actor == "" {
		actor = strOr(meta.Value("actor"))
	}
	prompt := pytext.Strip(strOr(meta.Value("prompt")))
	if prompt == "" {
		return nil, serr("this session has no original prompt; launch a new session", 400, "")
	}
	worktree, _ := meta.Value("worktree").(*pyjson.Object)
	if worktree == nil {
		worktree = pyjson.NewObject()
	}
	var cwd any = ""
	if c := meta.Value("cwd"); c != nil && c != "" && c != "." {
		cwd = c
	}
	body := pyjson.NewObject("platform", meta.Value("platform"), "title", meta.Value("title"), "model", meta.Value("model"),
		"effort", or(meta.Value("effort"), ""), "access_mode", or(meta.Value("access_mode"), "read_only"),
		"project_manage", pyjson.Truthy(meta.Value("project_manage")),
		"agent", meta.Value("agent"), "task", meta.Value("task_ref"), "cwd", cwd,
		"worktree", strOr(worktree.Value("path")), "allow_shared_worktree", pyjson.Truthy(meta.Value("allow_shared_worktree")),
		"prompt", prompt, "parent_id", or(meta.Value("parent_id"), ""),
		"model_account", or(meta.Value("model_account"), AccountServer))
	s, err := m.Start(h, body, baseURL, actor)
	if err != nil {
		return nil, err
	}
	m.SetMeta(s, "relaunched_from", id)
	_, _ = m.Archive(id)
	return s, nil
}

// Archive is SessionManager.archive.
func (m *Manager) Archive(id string) (*pyjson.Object, error) {
	s, err := m.Get(id)
	if err != nil {
		return nil, err
	}
	if m.IsActive(s) {
		return nil, serr("stop the session before archiving it", 409, "")
	}
	m.mu.Lock()
	payload := m.publicLocked(s, true)
	archiveRoot := filepath.Join(m.Root, ".archived")
	dest := filepath.Join(archiveRoot, s.ID)
	if _, err := os.Stat(dest); err == nil {
		dest = filepath.Join(archiveRoot, s.ID+"-"+strconv.FormatInt(time.Now().Unix(), 10))
	}
	s.Meta.Set("status", "archived").Set("archived_at", NowISO()).Set("archived_path", dest)
	payload.Set("status", "archived").Set("raw_status", "archived")
	m.saveLocked(s)
	m.mu.Unlock()
	if err := os.Rename(s.Folder, dest); err != nil {
		return nil, serr("could not archive session: "+err.Error(), 400, "")
	}
	m.mu.Lock()
	m.removeLocked(s.ID)
	m.mu.Unlock()
	return payload, nil
}

func (m *Manager) removeLocked(id string) {
	delete(m.sessions, id)
	for i, x := range m.order {
		if x == id {
			m.order = append(m.order[:i:i], m.order[i+1:]...)
			break
		}
	}
}

// Delete is SessionManager.delete.
func (m *Manager) Delete(id string) (*pyjson.Object, error) {
	s, err := m.Get(id)
	if err != nil {
		return nil, err
	}
	if m.IsActive(s) {
		return nil, serr("stop the session before deleting it", 409, "")
	}
	folder := resolvePath(s.Folder)
	if filepath.Dir(folder) != m.Root || !IDRe.MatchString(filepath.Base(folder)) {
		return nil, serr("refusing to delete outside the session root", 400, "")
	}
	m.reclaimSession(s, nil, stopReclaimGrace)
	if err := os.RemoveAll(folder); err != nil {
		return nil, serr("could not delete session: "+err.Error(), 400, "")
	}
	m.mu.Lock()
	m.removeLocked(s.ID)
	m.mu.Unlock()
	m.notify(s, EventSessionDeleted)
	return pyjson.NewObject("deleted", s.ID), nil
}
