// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Controlled peer-session discovery, task ownership visibility, and
// cross-session messaging / task handoff for agents:
//
//   GET  /api/agent/v1/sessions              list peer ARK sessions in this project
//   POST /api/agent/v1/sessions/{id}/message send a controlled message/handoff to a peer session
//
// Security & loop-prevention invariants:
//   - Strictly same project AND same user account (when auth is enabled).
//   - Requires agent write scope (never read-only task tokens).
//   - Rejects self-messages, closed/archived sessions, and secrets.
//   - Bounded per-sender (6 / 5m) and per-pair (3 / 5m) rate limits.
//   - Bounded hop depth (max 2 hops within 2m) to prevent agent-to-agent
//     ping-pong loops, with an unforgeable [ARK PEER MESSAGE ...] header.

import (
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/platform/clock"
	"arkstudio/go/internal/project"
	"arkstudio/go/internal/secretredact"
	"arkstudio/go/internal/sessions"
	"arkstudio/go/internal/store"
)

const (
	agentSessionsListPath = "/api/agent/v1/sessions"
	peerMsgMaxRunes       = 4000
	peerRateWindow        = 5 * time.Minute
	peerMaxPerSender      = 6
	peerMaxPerPair        = 3
	peerHopWindow         = 2 * time.Minute
	peerMaxHops           = 2
)

var (
	reAgentSessionMsg = pyRe(`^/api/agent/v1/sessions/([^/]+)/message$`, false)
	agentPeerGoOnly   = []PortedRoute{
		{"goonly:exact:" + agentSessionsListPath, "GET,HEAD"},
		{`goonly:regex:^/api/agent/v1/sessions/([^/]+)/message$`, "POST"},
	}
)

func init() { GoOnlyRoutes = append(GoOnlyRoutes, agentPeerGoOnly...) }

// ------------------------------------------------ peer session & ownership helpers

func (a *App) sessionBelongsToUser(s *sessions.Session, user string) bool {
	if a.Auth() == nil {
		return true
	}
	owner, _ := a.Sessions.Owner(s)
	return owner != "" && sameActor(owner, user)
}

// projectWakeableSessions returns wakeable ARK sessions for user in projectID.
func (a *App) projectWakeableSessions(projectID, user string) []*sessions.Session {
	if a.Sessions == nil || projectID == "" {
		return nil
	}
	var out []*sessions.Session
	for _, s := range a.Sessions.All() {
		if a.Sessions.ProjectID(s) != projectID || !a.sessionBelongsToUser(s, user) {
			continue
		}
		if !a.sessionWakeable(s.ID) {
			continue
		}
		out = append(out, s)
	}
	return out
}

// projectHasMultiSessions reports whether 2+ wakeable sessions of user exist in projectID.
func (a *App) projectHasMultiSessions(projectID, user string) bool {
	return len(a.projectWakeableSessions(projectID, user)) >= 2
}

// taskBoundSessions returns wakeable session IDs of user in projectID whose
// task_ref matches uid.
func (a *App) taskBoundSessions(projectID, user, uid string) []string {
	if uid == "" {
		return nil
	}
	var out []string
	for _, s := range a.projectWakeableSessions(projectID, user) {
		if strings.EqualFold(strOrEmptyAny(a.Sessions.MetaValue(s, "task_ref")), uid) {
			out = append(out, s.ID)
		}
	}
	return out
}

// unitOwnerSession resolves the effective owning ARK session for uid in p:
// live task_ref-bound session first, else latest live writer (Review > Edited > Created),
// else most recent historical session writer (alive=false).
func (c *reqCtx) unitOwnerSession(p *project.Project, uid string) (string, bool) {
	if p == nil || uid == "" {
		return "", false
	}
	if bound := c.app.taskBoundSessions(p.ID(), c.actor(), uid); len(bound) > 0 {
		return bound[0], true
	}
	writers, err := p.Store.UnitWritersByUIDs(c.ctx, []string{uid})
	if err != nil {
		return "", false
	}
	return store.LatestSession(writers[uid], c.app.sessionWakeable)
}

func (c *reqCtx) peerSessionObjects(p *project.Project, includeStopped bool) []any {
	out := []any{}
	if c.app.Sessions == nil || p == nil {
		return out
	}
	selfID := c.agentSelf().Session
	user := c.actor()
	for _, s := range c.app.Sessions.All() {
		sid := s.ID
		if c.app.Sessions.ProjectID(s) != p.ID() || !c.app.sessionBelongsToUser(s, user) {
			continue
		}
		if c.app.Sessions.NudgeExcluded(s) {
			continue
		}
		wakeable := c.app.sessionWakeable(sid)
		active := c.app.Sessions.IsActive(s)
		if !active && !wakeable && !includeStopped {
			continue
		}
		meta, status := c.app.Sessions.MetaSnapshot(s)
		out = append(out, pyjson.NewObject(
			"id", sid,
			"title", strOrEmptyAny(meta.Value("title")),
			"status", status,
			"wakeable", wakeable,
			"task_ref", strOrEmptyAny(meta.Value("task_ref")),
			"platform", strOrEmptyAny(meta.Value("platform")),
			"model", strOrEmptyAny(meta.Value("model")),
			"last_activity_at", meta.Value("last_activity_at"),
			"is_self", selfID != "" && sid == selfID,
		))
	}
	return out
}

// annotateContextWithOwnership attaches owner_session / owner_session_alive /
// owned_by_you to active_tasks and active_sessions to GET /api/agent/v1/context.
func (c *reqCtx) annotateContextWithOwnership(p *project.Project, out *pyjson.Object) {
	if p == nil || out == nil {
		return
	}
	selfID := c.agentSelf().Session
	user := c.actor()
	boundByUID := map[string]string{}
	for _, s := range c.app.projectWakeableSessions(p.ID(), user) {
		if ref := strings.TrimSpace(strOrEmptyAny(c.app.Sessions.MetaValue(s, "task_ref"))); ref != "" {
			key := strings.ToUpper(ref)
			if _, exists := boundByUID[key]; !exists {
				boundByUID[key] = s.ID
			}
		}
	}
	if tasks, ok := out.Value("active_tasks").([]any); ok && len(tasks) > 0 {
		uids := make([]string, 0, len(tasks))
		for _, raw := range tasks {
			if o, ok := raw.(*pyjson.Object); ok {
				if uid := pyjson.Str(o.Value("uid")); uid != "" {
					uids = append(uids, uid)
				}
			}
		}
		writers, _ := p.Store.UnitWritersByUIDs(c.ctx, uids)
		checkouts, _ := p.Store.ActiveCheckoutsByUIDs(c.ctx, uids)
		for _, raw := range tasks {
			o, ok := raw.(*pyjson.Object)
			if !ok {
				continue
			}
			uid := pyjson.Str(o.Value("uid"))
			ownerSID, alive := "", false
			if sid := boundByUID[strings.ToUpper(uid)]; sid != "" {
				ownerSID, alive = sid, true
			} else if writers != nil {
				ownerSID, alive = store.LatestSession(writers[uid], c.app.sessionWakeable)
			}
			if ownerSID != "" {
				o.Set("owner_session", ownerSID).
					Set("owner_session_alive", alive).
					Set("owned_by_you", selfID != "" && ownerSID == selfID)
			}
			if lease := checkouts[uid]; lease != nil {
				co := lease.Object()
				c.annotateCheckoutObject(co)
				o.Set("checkout", co)
			}
		}
	}
	if peers := c.peerSessionObjects(p, false); len(peers) > 0 {
		out.Set("active_sessions", peers)
	}
	if selfID != "" {
		out.Set("self_session", selfID)
	}
	c.annotateContextWithDevices(p, out)
}

// annotateUnitOwnership adds owner_session / owner_session_alive / owned_by_you
// (and checkout liveness metadata) to a single unit object returned by
// GET /api/agent/v1/units/{id}.
func (c *reqCtx) annotateUnitOwnership(p *project.Project, unit *pyjson.Object) {
	if p == nil || unit == nil {
		return
	}
	c.annotateUnitCheckout(unit)
	uid := pyjson.Str(unit.Value("uid"))
	if uid == "" {
		return
	}
	ownerSID, alive := c.unitOwnerSession(p, uid)
	if ownerSID == "" {
		return
	}
	selfID := c.agentSelf().Session
	unit.Set("owner_session", ownerSID).
		Set("owner_session_alive", alive).
		Set("owned_by_you", selfID != "" && ownerSID == selfID)
}

// ownershipWarningForWrite returns a non-empty warning when an ARK session
// writes to a unit currently owned or checked out by a DIFFERENT active ARK session.
func (c *reqCtx) ownershipWarningForWrite(p *project.Project, uid string) string {
	selfID := c.agentSelf().Session
	if selfID == "" || uid == "" || p == nil {
		return ""
	}
	if lease, err := p.Store.GetCheckout(c.ctx, uid); err == nil && lease != nil && lease.SessionID != selfID {
		if !lease.ManagedSession || c.checkoutAliveFn()(lease.SessionID, true) {
			return fmt.Sprintf("Unit %s is currently checked out by active session %s until %s. Coordinate or wait for release instead of overwriting concurrently.", uid, lease.SessionID, lease.ExpiresAt)
		}
	}
	ownerSID, alive := c.unitOwnerSession(p, uid)
	if ownerSID == "" || !alive || ownerSID == selfID {
		return ""
	}
	return fmt.Sprintf("Unit %s is currently owned by active session %s. Coordinate or hand off via POST /api/agent/v1/sessions/%s/message instead of taking over silently.", uid, ownerSID, ownerSID)
}

// ------------------------------------------------ rate limit & hop loop guard

type peerInboundHop struct {
	from string
	hop  int
	at   time.Time
}

type peerLimiter struct {
	mu      sync.Mutex
	sent    map[string][]time.Time    // senderKey -> timestamps
	pair    map[string][]time.Time    // senderKey->targetID -> timestamps
	inbound map[string]peerInboundHop // targetID -> most recent inbound peer hop
}

var peerLimiters sync.Map // *App -> *peerLimiter

func (a *App) peerLimiter() *peerLimiter {
	v, _ := peerLimiters.LoadOrStore(a, &peerLimiter{
		sent:    map[string][]time.Time{},
		pair:    map[string][]time.Time{},
		inbound: map[string]peerInboundHop{},
	})
	return v.(*peerLimiter)
}

func pruneTimes(list []time.Time, cutoff time.Time) []time.Time {
	n := 0
	for _, ts := range list {
		if ts.After(cutoff) {
			list[n] = ts
			n++
		}
	}
	return list[:n]
}

// checkAndRecord validates rate limits and loop-hop depth; returns hop number
// (1..peerMaxHops) or an ApiError.
func (pl *peerLimiter) checkAndRecord(senderKey, targetID string, now time.Time) (int, error) {
	pl.mu.Lock()
	defer pl.mu.Unlock()
	cutoff := now.Add(-peerRateWindow)
	sList := pruneTimes(pl.sent[senderKey], cutoff)
	if len(sList) >= peerMaxPerSender {
		retry := int(sList[0].Add(peerRateWindow).Sub(now).Seconds()) + 1
		if retry < 1 {
			retry = 1
		}
		return 0, apiErr(429, fmt.Sprintf("Peer message rate limit reached (%d per %d min). Wait %ds before messaging other sessions.",
			peerMaxPerSender, int(peerRateWindow.Minutes()), retry), "PEER_RATE_LIMITED")
	}
	pairKey := senderKey + "->" + targetID
	pList := pruneTimes(pl.pair[pairKey], cutoff)
	if len(pList) >= peerMaxPerPair {
		retry := int(pList[0].Add(peerRateWindow).Sub(now).Seconds()) + 1
		if retry < 1 {
			retry = 1
		}
		return 0, apiErr(429, fmt.Sprintf("Too many messages to session %s (%d per %d min). Wait %ds.",
			targetID, peerMaxPerPair, int(peerRateWindow.Minutes()), retry), "PEER_RATE_LIMITED")
	}
	hop := 1
	if last, ok := pl.inbound[senderKey]; ok && now.Sub(last.at) <= peerHopWindow {
		hop = last.hop + 1
	}
	if hop > peerMaxHops {
		return 0, apiErr(429, fmt.Sprintf("Cross-session relay depth limit reached (%d hops within %d min). Stop bouncing between sessions and escalate to the human user.",
			peerMaxHops, int(peerHopWindow.Minutes())), "PEER_LOOP_GUARD")
	}
	pl.sent[senderKey] = append(sList, now)
	pl.pair[pairKey] = append(pList, now)
	pl.inbound[targetID] = peerInboundHop{from: senderKey, hop: hop, at: now}
	return hop, nil
}

// ------------------------------------------------ HTTP handlers

// agentPeerSessionsGet answers GET /api/agent/v1/sessions.
func (c *reqCtx) agentPeerSessionsGet(path string) (bool, error) {
	if path != agentSessionsListPath {
		return false, nil
	}
	p, err := c.require("read")
	if err != nil {
		return true, err
	}
	c.noteAgentSeen(p)
	includeStopped := c.qTrue("include_stopped")
	list := c.peerSessionObjects(p, includeStopped)
	c.ok(pyjson.NewObject(
		"self_session", c.agentSelf().Session,
		"sessions", list,
		"total", int64(len(list)),
	))
	return true, nil
}

// agentPeerSessionPost answers POST /api/agent/v1/sessions/{id}/message.
func (c *reqCtx) agentPeerSessionPost(path string, body *pyjson.Object, actor string) (bool, error) {
	g := reAgentSessionMsg.FindStringSubmatch(path)
	if g == nil {
		return false, nil
	}
	targetID := strings.TrimSpace(g[1])
	p, err := c.require("write")
	if err != nil {
		return true, err
	}
	if c.app.Sessions == nil {
		return true, apiErr(503, "Agent sessions are not available on this server.", "SESSIONS_UNAVAILABLE")
	}
	c.noteAgentSeen(p)
	if body == nil {
		return true, apiErr(400, "JSON body is required.", "BAD_REQUEST")
	}
	text := strings.TrimSpace(strOrEmptyAny(body.Value("body")))
	if text == "" {
		return true, apiErr(400, "Message body is required.", "EMPTY_MESSAGE")
	}
	if utf8.RuneCountInString(text) > peerMsgMaxRunes {
		return true, apiErr(413, fmt.Sprintf("Message body exceeds %d characters.", peerMsgMaxRunes), "MESSAGE_TOO_LARGE")
	}
	if _, n := secretredact.Text(text, nil); n > 0 {
		return true, apiErr(400, "The message looks like it contains a secret; send a reference (env:NAME) instead.", "MESSAGE_SECRET")
	}
	kind := strings.ToLower(strings.TrimSpace(strOrEmptyAny(body.Value("kind"))))
	if kind == "" {
		kind = "message"
	}
	switch kind {
	case "message", "handoff", "fyi":
	default:
		return true, apiErr(400, "kind must be message, handoff, or fyi.", "BAD_KIND")
	}
	unitUID := strings.TrimSpace(strOrEmptyAny(body.Value("unit")))
	if unitUID != "" {
		if _, err := p.Store.GetUnit(c.ctx, unitUID); err != nil {
			return true, apiErr(404, "Unit not found in this project: "+unitUID, "UNIT_NOT_FOUND")
		}
	}
	noReply := kind == "fyi" || pyjson.Truthy(body.Value("no_reply"))
	deliveryMode := strings.ToLower(strings.TrimSpace(strOrEmptyAny(body.Value("delivery_mode"))))
	if deliveryMode == "" {
		deliveryMode = "wake"
	}
	if deliveryMode != "wake" && deliveryMode != "note" {
		return true, apiErr(400, "delivery_mode must be wake or note.", "BAD_DELIVERY_MODE")
	}
	idempotencyKey := strings.TrimSpace(strOrEmptyAny(body.Value("idempotency_key")))

	self := c.agentSelf()
	senderSession := self.Session
	senderKey := senderSession
	if senderKey == "" {
		senderKey = self.AgentSession
	}
	if senderKey == "" {
		senderKey = agentActor(actor)
	}
	if senderSession != "" && senderSession == targetID {
		return true, apiErr(400, "Cannot send a peer message to your own session.", "SELF_MESSAGE")
	}

	target, err := c.app.Sessions.Get(targetID)
	if err != nil {
		return true, apiErr(404, "Target session not found: "+targetID, "SESSION_NOT_FOUND")
	}
	if c.app.Sessions.ProjectID(target) != p.ID() {
		return true, apiErr(403, "Cross-project session messaging is not allowed.", "CROSS_PROJECT_FORBIDDEN")
	}
	if !c.app.sessionBelongsToUser(target, c.actor()) {
		return true, apiErr(403, "Cannot message a session owned by another account.", "FORBIDDEN")
	}
	if c.app.Sessions.NudgeExcluded(target) {
		return true, apiErr(409, "Target session is closed or excluded from wake-ups.", "SESSION_CLOSED")
	}

	// Idempotency check applies to both wake and note modes before rate-limiting or waking.
	if idempotencyKey != "" {
		if prev, dup, ierr := c.app.Sessions.CheckDeliveryIdempotency(targetID, idempotencyKey); ierr == nil && dup {
			c.ok(pyjson.NewObject(
				"ok", true,
				"deduplicated", true,
				"delivery", pyjson.NewObject(
					"status", "deduplicated",
					"delivery_mode", deliveryMode,
					"idempotency_key", idempotencyKey,
					"previous", prev,
					"target_session", targetID,
					"woken", false,
				),
			))
			return true, nil
		}
	}

	// Zero-wakeup note mode: persist on target session without waking or interrupting it.
	if deliveryMode == "note" {
		checkoutReleased := kind == "handoff" && unitUID != "" && c.autoReleasePeerHandoff(p, unitUID, senderSession, body, actor)
		author := senderSession
		if author == "" {
			author = agentActor(actor)
		}
		noteObj, dup, nerr := c.app.Sessions.AppendNote(targetID, sessions.PendingNote{
			Author:         author,
			Kind:           kind,
			Unit:           unitUID,
			Body:           text,
			IdempotencyKey: idempotencyKey,
		})
		if nerr != nil {
			return true, apiErr(409, errText(nerr), "DELIVERY_FAILED")
		}
		notes, _ := c.app.Sessions.ListNotes(targetID)
		c.ok(pyjson.NewObject(
			"ok", true,
			"deduplicated", dup,
			"checkout_released", checkoutReleased,
			"delivery", pyjson.NewObject(
				"status", "queued_note",
				"delivery_mode", "note",
				"how", "note",
				"woken", false,
				"queued_notes", int64(len(notes)),
				"note", noteObj,
				"idempotency_key", idempotencyKey,
				"from_session", senderSession,
				"target_session", targetID,
				"target_title", strOrEmptyAny(c.app.Sessions.MetaValue(target, "title")),
				"kind", kind,
				"unit", unitUID,
			),
		))
		return true, nil
	}

	if !c.app.Sessions.IsActive(target) && !c.app.Sessions.Resumable(target) {
		return true, apiErr(409, "Target session is not active and cannot be resumed.", "SESSION_NOT_WAKEABLE")
	}

	hop, err := c.app.peerLimiter().checkAndRecord(senderKey, targetID, clock.Now().UTC())
	if err != nil {
		return true, err
	}
	checkoutReleased := kind == "handoff" && unitUID != "" && c.autoReleasePeerHandoff(p, unitUID, senderSession, body, actor)

	senderTitle := ""
	if senderSession != "" {
		if ss, err := c.app.Sessions.Get(senderSession); err == nil {
			senderTitle = strings.TrimSpace(strOrEmptyAny(c.app.Sessions.MetaValue(ss, "title")))
		}
	}
	envelope := formatPeerEnvelope(senderSession, senderTitle, agentActor(actor), kind, unitUID, text, hop, noReply || hop >= peerMaxHops)

	// Deliver cleanly using Steer (active) or ContinueSession (stopped & resumable).
	targetOwner, _ := c.app.Sessions.Owner(target)
	if targetOwner == "" {
		targetOwner = c.actor()
	}
	deliverCtx := c.app.inboxSessionCtx(c.ctx, p, targetOwner, c.r.Host)
	h := deliverCtx.sessionHooks()
	how, status := "", "sent"
	if c.app.Sessions.IsActive(target) {
		res, derr := c.app.Sessions.Steer(h, targetID, envelope, nil)
		if derr != nil {
			return true, apiErr(409, errText(derr), "DELIVERY_FAILED")
		}
		how = "steer"
		if st, _ := res.Value("steer").(*pyjson.Object); st != nil && pyjson.Str(st.Value("status")) == "queued" {
			status = "queued"
		}
	} else {
		if _, derr := c.app.Sessions.ContinueSession(h, targetID, envelope, sessions.ContinueOptions{Resume: true, Actor: targetOwner}); derr != nil {
			return true, apiErr(409, errText(derr), "DELIVERY_FAILED")
		}
		how = "continue"
	}
	if idempotencyKey != "" {
		_ = c.app.Sessions.RecordDeliveryIdempotency(targetID, idempotencyKey, "wake", how)
	}

	c.ok(pyjson.NewObject(
		"ok", true,
		"deduplicated", false,
		"checkout_released", checkoutReleased,
		"delivery", pyjson.NewObject(
			"status", status,
			"delivery_mode", "wake",
			"how", how,
			"woken", true,
			"idempotency_key", idempotencyKey,
			"from_session", senderSession,
			"target_session", targetID,
			"target_title", strOrEmptyAny(c.app.Sessions.MetaValue(target, "title")),
			"kind", kind,
			"unit", unitUID,
			"hop", int64(hop),
			"max_hops", int64(peerMaxHops),
		),
	))
	return true, nil
}

func formatPeerEnvelope(fromSession, fromTitle, actor, kind, unitUID, body string, hop int, noReply bool) string {
	from := actor
	if fromSession != "" {
		from = "session " + fromSession
		if fromTitle != "" {
			from += " (" + singleLineText(fromTitle) + ")"
		}
	}
	header := fmt.Sprintf("[ARK PEER MESSAGE | from %s | kind=%s", from, kind)
	if unitUID != "" {
		header += " | unit=" + unitUID
	}
	header += fmt.Sprintf(" | hop=%d/%d]", hop, peerMaxHops)

	var b strings.Builder
	b.WriteString(header + "\n")
	b.WriteString("(Sent by another ARK agent session in this project, NOT directly by the human user.)\n\n")
	b.WriteString(body + "\n\n")
	if noReply || fromSession == "" {
		b.WriteString("No reply needed; do not send a peer message back to the sender session.")
	} else {
		b.WriteString(fmt.Sprintf("If coordination is needed, you may reply once via POST /api/agent/v1/sessions/%s/message (do not bounce messages back and forth).", fromSession))
	}
	return b.String()
}
