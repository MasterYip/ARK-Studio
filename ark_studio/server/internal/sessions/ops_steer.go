// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

// Session output observer, permission approval handlers, steer queue management, and SendInput (split from ops.go).

import (
	"strconv"
	"strings"
	"unicode/utf8"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
	"arkstudio/go/internal/rnd"
)

func (m *Manager) observeOutputLine(s *Session, line string) {
	if request := PermissionRequestFromLine(line); request != nil {
		m.registerPermissionRequest(s, request)
		return
	}
	resolution := PermissionResolutionFromLine(line)
	if resolution == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	record := findApprovalLocked(s, strOr(resolution.Value("request_id")))
	if record != nil && record.Value("status") == "pending" {
		record.Set("status", pyjson.Str(or(resolution.Value("status"), "resolved"))).
			Set("message", strOr(resolution.Value("message"))).Set("decided_at", NowISO()).Set("decided_by", "adapter")
		m.saveLocked(s)
	}
}

func (m *Manager) registerPermissionRequest(s *Session, request *pyjson.Object) {
	request = request.Copy()
	requestID := pytext.Strip(strOr(request.Value("request_id")))
	m.mu.Lock()
	resolvedID, proceed := resolveApprovalRequestIDLocked(s, requestID)
	if !proceed {
		m.mu.Unlock()
		return
	}
	requestID = resolvedID
	request.Set("request_id", requestID)
	if st := codexStateLocked(s); st != nil {
		st.Delete("waiting_on_approval_at")
	}
	input := request.Value("input")
	encoded := string(pyjson.Dumps(input))
	if n := utf8.RuneCountInString(encoded); n > 8000 {
		input = pyjson.NewObject("truncated", limit(encoded, 8000), "original_chars", int64(n))
	}
	now := NowISO()
	record := pyjson.NewObject("id", requestID, "kind", pyjson.Str(or(request.Value("kind"), "other")),
		"tool", strOr(request.Value("tool")), "command", strOr(request.Value("command")),
		"path", strOr(request.Value("path")), "description", strOr(request.Value("description")),
		"input", input, "protocol", pyjson.Str(or(request.Value("protocol"), ApprovalProtocol)),
		"native_id", strOr(request.Value("native_id")), "run_turn", intOr(s.Meta.Value("turn"), 0),
		"status", "pending", "decision", "", "scope", "",
		"auto", false, "message", "", "mode", pyjson.Str(or(s.Meta.Value("access_mode"), "read_only")),
		"requested_at", now, "decided_at", nil, "decided_by", "")
	if request.Has("acp_options") && request.Value("acp_options") != nil {
		record.Set("acp_options", request.Value("acp_options"))
	}
	approvals, ok := s.Meta.Value("approvals").([]any)
	if !ok {
		approvals = []any{}
	}
	if len(approvals) >= maxApprovals {
		removed := false
		for i, old := range approvals {
			if o, ok := old.(*pyjson.Object); !ok || o.Value("status") != "pending" {
				approvals = append(approvals[:i:i], approvals[i+1:]...)
				removed = true
				break
			}
		}
		if !removed {
			approvals = approvals[1:]
		}
	}
	approvals = append(approvals, record)
	s.Meta.Set("approvals", approvals)
	s.Meta.Set("last_activity_at", NowISO())
	decision, scope, reason := approvalPolicyLocked(s, record)
	if decision != "" {
		status := "denied"
		if decision == "allow" {
			status = "allowed"
		}
		record.Set("status", status).Set("decision", decision).Set("scope", scope).Set("auto", true).
			Set("message", reason).Set("decided_at", NowISO()).Set("decided_by", "policy")
	}
	m.saveLocked(s)
	m.mu.Unlock()
	if decision != "" {
		if !m.deliverPermissionResponse(s, record, decision, scope, reason) {
			m.mu.Lock()
			record.Set("status", "failed").Set("message",
				strings.Trim(reason+"; the response could not be written to adapter stdin", "; "))
			m.saveLocked(s)
			m.mu.Unlock()
		}
	}
}

// Approvals is SessionManager.approvals.
func (m *Manager) Approvals(id string) (*pyjson.Object, error) {
	s, err := m.Get(id)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	items, pending, rules := approvalState(deepCopy(s.Meta).(*pyjson.Object))
	status := m.publicLocked(s, false).Value("status")
	return pyjson.NewObject("session", s.ID, "status", status, "items", items, "pending", pending,
		"rules", rules, "protocol", ApprovalProtocol), nil
}

// DecideApproval is SessionManager.decide_approval.
func (m *Manager) DecideApproval(id, requestID, decision, message, actor string) (*pyjson.Object, error) {
	s, err := m.Get(id)
	if err != nil {
		return nil, err
	}
	var allow bool
	var scope string
	switch modeToken(decision) {
	case "allow", "allow_once", "once", "approve":
		allow, scope = true, "once"
	case "always", "allow_always", "always_allow", "allow_for_session":
		allow, scope = true, "always"
	case "deny", "deny_once", "reject", "block":
		allow, scope = false, "once"
	default:
		return nil, serr("decision must be allow, always or deny", 400, "")
	}
	message = limit(pytext.Strip(message), maxApprovalMessage)
	m.mu.Lock()
	record := findApprovalLocked(s, requestID)
	if record == nil {
		m.mu.Unlock()
		return nil, serr("approval request not found", 404, "")
	}
	status := pyjson.Str(or(record.Value("status"), "pending"))
	if status != "pending" {
		m.mu.Unlock()
		return nil, serr("approval request was already "+status, 409, "")
	}
	if !m.isActiveLocked(s) {
		record.Set("status", "expired").Set("message", "the session is not running").
			Set("decided_at", NowISO()).Set("decided_by", actor)
		m.saveLocked(s)
		m.mu.Unlock()
		return nil, serr("the session is not running; the approval request expired", 409, "")
	}
	d := "deny"
	if allow {
		d = "allow"
	}
	msg := message
	if msg == "" {
		msg = "denied by user"
		if allow {
			msg = "approved by user"
		}
	}
	record.Set("status", "deciding").Set("decision", d).Set("scope", scope).Set("auto", false).
		Set("message", msg).Set("decided_at", NowISO()).Set("decided_by", actor)
	if scope == "always" && allow {
		rules, _ := s.Meta.Value("approval_rules").([]any)
		if !s.Meta.Has("approval_rules") {
			rules = []any{}
		}
		kind := pyjson.Str(or(record.Value("kind"), "other"))
		tool := strOr(record.Value("tool"))
		dup := false
		for _, r := range objects(rules) {
			dup = dup || (r.Value("kind") == kind && pytext.Lower(strOr(r.Value("tool"))) == pytext.Lower(tool))
		}
		if !dup {
			rules = append(rules, pyjson.NewObject("kind", kind, "tool", tool, "created_at", NowISO(), "created_by", actor))
			s.Meta.Set("approval_rules", rules)
		}
	}
	m.saveLocked(s)
	m.mu.Unlock()
	delivered := m.deliverPermissionResponse(s, record, d, scope, message)
	m.mu.Lock()
	if delivered {
		st := "denied"
		if allow {
			st = "allowed"
		}
		record.Set("status", st)
	} else {
		record.Set("status", "failed").Set("message", pytext.Strip(message+" — the decision could not be written to the adapter stdin"))
	}
	m.saveLocked(s)
	m.mu.Unlock()
	if !delivered {
		return nil, serr("the decision was recorded but could not be written to the adapter stdin", 409, "")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return pyjson.NewObject("session", m.publicLocked(s, true), "approval", approvalPublic(record),
		"decision", d, "scope", scope), nil
}

func (m *Manager) steerQueueLocked(s *Session) []any {
	q, _ := s.Meta.Value("steer_queue").([]any)
	return q
}

// steerMedia is what a queued message keeps of its media: kind, path and
// label only, never the pasted data (contextEntries already saved it under
// uploads/).  steerEntries rebuilds the entries when the message is sent.
func steerMedia(entries []*pyjson.Object) []any {
	var out []any
	for _, e := range entries {
		if e.Value("kind") == "media" {
			out = append(out, pyjson.NewObject("kind", "media", "path", e.Value("path"), "label", e.Value("label")))
		}
	}
	return out
}

// steerContextLocked is the stored media of a queued message (caller holds m.mu).
func steerContextLocked(item *pyjson.Object) []any {
	if item == nil {
		return nil
	}
	ctx, _ := item.Value("context").([]any)
	return append([]any(nil), ctx...)
}

// steerEntries rebuilds the media entries of a queued message; a file that
// is gone meanwhile is left out.  Caller does not hold m.mu.
func (m *Manager) steerEntries(s *Session, ctx []any) []*pyjson.Object {
	var out []*pyjson.Object
	for _, c := range objects(ctx) {
		got, err := m.contextEntries(nil, s, []any{pyjson.NewObject("kind", "media", "path", c.Value("path"))})
		if err != nil || len(got) == 0 {
			continue
		}
		got[0].Set("id", "ctx-"+strconv.Itoa(len(out)+1))
		out = append(out, got[0])
	}
	return out
}

// SteerOptions customizes how Steer delivers a message to an active session.
type SteerOptions struct {
	// Queue forces the message into the session's steer_queue to wait until the
	// running turn ends, even for stream sessions that support immediate live steer.
	Queue bool
	// User marks the person's own steer (the session composer, the inbox):
	// it gets SteerMarker mid-turn, uptake tracking, the follow-up guard and
	// its account's hold option (steer_turn.go, T-0733).
	User bool
	// Now is the person's "send now": it is never held for the next turn.
	Now bool
}

// CanLiveSteer reports whether s is currently running and can accept an
// immediate mid-turn message without interrupting or restarting the turn.
func (m *Manager) CanLiveSteer(s *Session) bool {
	if s == nil {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.isActiveLocked(s) {
		return false
	}
	if isStream(s) {
		return s.Meta.Value("turn_state") != "interrupting"
	}
	return pyjson.Truthy(s.Meta.Value("followup"))
}

// Steer is SessionManager.steer (delivers immediately by default when the
// session supports mid-turn live steer).
func (m *Manager) Steer(h *Hooks, id, text string, context any) (*pyjson.Object, error) {
	return m.SteerWithOptions(h, id, text, context, SteerOptions{})
}

// SteerWithOptions sends a steer message to a running session. By default
// stream sessions (Claude Code stream-json, Codex app server, Antigravity ACP,
// DSH stream) receive the message immediately mid-turn; set opts.Queue to true
// to queue it in steer_queue until the current turn ends.
func (m *Manager) SteerWithOptions(h *Hooks, id, text string, context any, opts SteerOptions) (*pyjson.Object, error) {
	text = WithoutPastedTokens(text) // preamble.go: the session has its own token
	s, err := m.Get(id)
	if err != nil {
		return nil, err
	}
	text = pytext.Strip(text)
	entries, err := m.contextEntries(h, s, context)
	if err != nil {
		return nil, err
	}
	if text == "" && len(entries) == 0 {
		return nil, serr("steer text or attached context is required", 400, "")
	}
	if n := utf8.RuneCountInString(text); n > maxSteerText {
		return nil, tooLong("the steer text", n)
	}
	if !m.IsActive(s) {
		return nil, serr("session is not running; send a continue message", 409, "")
	}
	payload := composeMessage(text, entries)
	if n := utf8.RuneCountInString(payload); n > maxPrompt {
		return nil, tooLong("the steer text plus attached context", n)
	}
	if !opts.Queue {
		if err := m.checkPreTurnBudget(s, "", "steer"); err != nil {
			return nil, err
		}
	}
	hold := opts.User && !opts.Now && !opts.Queue && m.steerHold(s) // the account holds steers (steer_turn.go)
	m.mu.Lock()
	followup := pyjson.Truthy(s.Meta.Value("followup"))
	codexLive := false
	agyLive := false
	dshLive := false
	// Queue mode always waits for the next turn.  So does a message for a turn
	// that is being interrupted: writing it to stdin would make the harness
	// mark the turn running again (stream_input.go) and lose the interrupt.
	if opts.Queue || s.Meta.Value("turn_state") == "interrupting" || (hold && isStream(s) && s.Meta.Value("turn_state") == "running") {
		followup = false
	} else if isStream(s) && s.Meta.Value("turn_state") != "waiting" {
		if isCodexAppLocked(s) {
			followup = false
			codexLive = true // a Codex app server takes it into the running turn
		} else if isAntigravityACPLocked(s) {
			followup = false
			agyLive = true
		} else if isDSHStreamLocked(s) {
			followup = false
			dshLive = true
		}
		// Claude Code stream-json keeps followup=true and writes immediately to stdin.
	}
	channel := "next_turn"
	if followup {
		channel = "stdin"
	}
	shown := text
	if shown == "" {
		shown = "Use the attached context."
	}
	item := pyjson.NewObject("id", "st_"+rnd.Hex("sessions", 4), "text", shown, "status", "queued",
		"channel", channel, "created_at", NowISO(), "delivered_at", nil, "error", "")
	if media := steerMedia(entries); len(media) > 0 {
		item.Set("context", media)
	}
	if opts.User {
		item.Set("source", "user")
	}
	queue := m.steerQueueLocked(s)
	if !s.Meta.Has("steer_queue") || queue == nil {
		queue = []any{}
	}
	if len(queue) >= maxSteerQueue {
		var kept []any
		for _, e := range queue {
			if o, ok := e.(*pyjson.Object); !ok || o.Value("status") != "delivered" {
				kept = append(kept, e)
			}
		}
		queue = kept
		if queue == nil {
			queue = []any{}
		}
	}
	if len(queue) >= maxSteerQueue {
		s.Meta.Set("steer_queue", queue)
		m.mu.Unlock()
		return nil, serr("the steer queue is full", 409, "")
	}
	queue = append(queue, item)
	clearedStop := clearStopOnFreshTurnLocked(s, followup)
	s.Meta.Set("steer_queue", queue).Set("last_activity_at", NowISO())
	m.saveLocked(s)
	m.mu.Unlock()
	if followup {
		display := shown + contextMarker(entries)
		var sendErr error
		handledItem := false
		if m.isAntigravityACP(s) {
			handledItem = true
			_, sendErr = m.antigravityACPSend(s, text, entries, display, item)
		} else if m.isCodexApp(s) {
			handledItem = true
			_, sendErr = m.codexAppSend(s, text, entries, display, item)
		} else if m.isDSHStream(s) {
			handledItem = true
			_, sendErr = m.dshStreamSend(s, text, entries, display, item)
		} else {
			handledItem = true // marker, uptake and delivered status (steer_turn.go)
			sendErr = m.deliverSteerStdin(s, item, text, entries, display)
		}
		if sendErr != nil {
			m.mu.Lock()
			if clearedStop {
				s.stopRequested = true
			}
			item.Set("status", "failed").Set("error", sendErr.Error())
			m.saveLocked(s)
			m.mu.Unlock()
			return nil, serr("steer queued but delivery failed: "+sendErr.Error(), 409, "")
		}
		if !handledItem {
			m.mu.Lock()
			item.Set("status", "delivered").Set("delivered_at", NowISO())
			m.saveLocked(s)
			m.mu.Unlock()
		}
	} else if codexLive {
		// turn/steer; when Codex cannot take it, it stays queued (codex_app.go).
		_, _ = m.codexAppSend(s, text, entries, shown+contextMarker(entries), item)
	} else if agyLive {
		// session/prompt mid-turn steer (antigravity_acp.go).
		_, _ = m.antigravityACPSend(s, text, entries, shown+contextMarker(entries), item)
	} else if dshLive {
		// next-step mid-turn steer (dsh_stream.go).
		_, _ = m.dshStreamSend(s, text, entries, shown+contextMarker(entries), item)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return pyjson.NewObject("session", m.publicLocked(s, true), "steer", steerPublic(item)), nil
}

// RemoveSteer is SessionManager.remove_steer.
func (m *Manager) RemoveSteer(id, steerID string) (*pyjson.Object, error) {
	s, err := m.Get(id)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	queue := m.steerQueueLocked(s)
	kept := []any{}
	for _, e := range queue {
		if o, ok := e.(*pyjson.Object); ok && store_eq(o.Value("id"), steerID) {
			continue
		}
		kept = append(kept, e)
	}
	if len(kept) == len(queue) {
		return nil, serr("steer message not found", 404, "")
	}
	s.Meta.Set("steer_queue", kept)
	m.saveLocked(s)
	return m.publicLocked(s, true), nil
}

// UpdateSteer is SessionManager.update_steer.
func (m *Manager) UpdateSteer(id, steerID, text string) (*pyjson.Object, error) {
	s, err := m.Get(id)
	if err != nil {
		return nil, err
	}
	text = pytext.Strip(text)
	if n := utf8.RuneCountInString(text); n > maxSteerText {
		return nil, tooLong("the steer text", n)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	var item *pyjson.Object
	for _, e := range objects(s.Meta.Value("steer_queue")) {
		if store_eq(e.Value("id"), steerID) {
			item = e
			break
		}
	}
	if item == nil {
		return nil, serr("steer message not found", 404, "")
	}
	if item.Value("status") == "delivered" {
		return nil, serr("this steer was already delivered to the process stdin; it cannot be edited", 409, "")
	}
	if text == "" {
		if len(steerContextLocked(item)) == 0 {
			return nil, serr("steer text is required", 400, "")
		}
		text = "Use the attached context."
	}
	item.Set("text", text).Set("edited_at", NowISO()).Set("status", "queued").Set("error", "")
	m.saveLocked(s)
	return m.publicLocked(s, true), nil
}

// ReorderSteer is SessionManager.reorder_steer.
func (m *Manager) ReorderSteer(id string, order any) (*pyjson.Object, error) {
	s, err := m.Get(id)
	if err != nil {
		return nil, err
	}
	if str, ok := order.(string); ok {
		var parts []any
		for _, p := range strings.Split(str, ",") {
			if p = pytext.Strip(p); p != "" {
				parts = append(parts, p)
			}
		}
		if parts == nil {
			parts = []any{}
		}
		order = parts
	}
	list, ok := order.([]any)
	if !ok {
		return nil, serr("order must be a list of steer ids", 400, "")
	}
	ids := make([]string, 0, len(list))
	for i, x := range list {
		if i == maxSteerQueue {
			break
		}
		ids = append(ids, pyjson.Str(x))
	}
	set := map[string]bool{}
	for _, x := range ids {
		set[x] = true
	}
	if len(set) != len(ids) {
		return nil, serr("order contains duplicate steer ids", 400, "")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	queue := objects(m.steerQueueLocked(s))
	queued := map[string]bool{}
	for _, e := range queue {
		if e.Value("status") != "delivered" {
			queued[pyjson.Str(e.Value("id"))] = true
		}
	}
	same := len(queued) == len(set)
	for k := range set {
		same = same && queued[k]
	}
	if !same {
		return nil, serr("order must list every queued steer message exactly once", 400, "")
	}
	byID := map[string]*pyjson.Object{}
	for _, e := range queue {
		byID[pyjson.Str(e.Value("id"))] = e
	}
	next := 0
	rebuilt := make([]any, 0, len(queue))
	for _, e := range queue {
		if e.Value("status") == "delivered" {
			rebuilt = append(rebuilt, e)
		} else {
			rebuilt = append(rebuilt, byID[ids[next]])
			next++
		}
	}
	s.Meta.Set("steer_queue", rebuilt)
	m.saveLocked(s)
	return m.publicLocked(s, true), nil
}

func (m *Manager) drainSteerLocked(s *Session) []string {
	var out []string
	now := NowISO()
	for _, e := range objects(s.Meta.Value("steer_queue")) {
		if e.Value("status") == "delivered" {
			continue
		}
		text := strOr(e.Value("text"))
		e.Set("status", "delivered").Set("delivered_at", now).Set("channel", "continue").Set("error", "")
		if pytext.Strip(text) != "" {
			out = append(out, text)
		}
	}
	return out
}

// SendInput is SessionManager.send_input.
func (m *Manager) SendInput(h *Hooks, id, text string, context any) (*pyjson.Object, error) {
	text = WithoutPastedTokens(text) // preamble.go: the session has its own token
	s, err := m.Get(id)
	if err != nil {
		return nil, err
	}
	text = pytext.Strip(text)
	entries, err := m.contextEntries(h, s, context)
	if err != nil {
		return nil, err
	}
	if text == "" && len(entries) == 0 {
		return nil, serr("input is required", 400, "")
	}
	if n := utf8.RuneCountInString(text); n > maxInput {
		return nil, tooLong("the input", n)
	}
	if !m.IsActive(s) {
		return nil, serr("session is not running", 409, "")
	}
	if err := m.checkPreTurnBudget(s, "", "input"); err != nil {
		return nil, err
	}
	m.mu.Lock()
	followup := pyjson.Truthy(s.Meta.Value("followup"))
	resetComplianceNudgesLocked(s, text)
	m.mu.Unlock()
	if !followup {
		return nil, serr("this platform does not accept follow-up input", 409, "")
	}
	text, _ = m.ConsumePendingNotes(s, text)
	payload := composeMessage(text, entries)
	if n := utf8.RuneCountInString(payload); n > maxPrompt {
		return nil, tooLong("the input plus attached context", n)
	}
	// Clear stopRequested only after all rejecting input checks pass (F-0482 P2).
	m.mu.Lock()
	clearedStop := clearStopOnFreshTurnLocked(s, followup)
	m.mu.Unlock()
	shown := text
	if shown == "" {
		shown = "Use the attached context."
	}
	display := shown + contextMarker(entries)
	if err := m.sendUserMessage(s, text, entries, display, true); err != nil {
		if clearedStop {
			m.mu.Lock()
			s.stopRequested = true
			m.mu.Unlock()
		}
		return nil, err
	}
	return m.Public(s, true), nil
}

// clearStopOnFreshTurnLocked resets stopRequested when a manual turn starts on a
// waiting stream session after an interrupt, without changing stopGen so stale
// fallback workers stay fenced (T-0937 / TestStreamTurnEnds).
func clearStopOnFreshTurnLocked(s *Session, followup bool) bool {
	if !followup || !s.stopRequested || !isStream(s) ||
		strOr(s.Meta.Value("status")) == "stopping" || strOr(s.Meta.Value("turn_state")) != "waiting" {
		return false
	}
	s.stopRequested = false
	return true
}

// readLogLines is path.read_text(errors="replace").splitlines().
