// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package agentwatch

// Routing (Go only, 2026-11-26): who an update is meant for.  Every item of
// the feed says so ("for_you", "reason", "audience", "target_sessions"), and
// the wake-ups (the session nudger, `agent watch --until-update`, the
// watcher scripts) wake only for items meant for the agent.
//
//   - A person's answer on a unit (comment, Accept, Send back, decision,
//     status, importance, delete, move) goes to the single active agent that
//     currently owns the unit, in strict handoff precedence: the one that last
//     handed it to review, else the one that last edited it, else the one that
//     created it.  When another session takes over and submits a new round,
//     previous creators/editors are no longer woken unless the latest owner
//     ended.  Writers are told apart by the ARK session, else the agent's own
//     session id (X-ARK-Agent-Session), else the token and device (store.Writer).
//   - A reply goes to the writer of the comment it answers.
//   - When no such writer is known, or every ARK session among them ended,
//     the update goes to the project as before (audience "project"): it is
//     for every agent of the account whose units it concerns.
//   - Messages, finished GPU jobs, mentions, assignments and setup
//     confirmations keep their own addressing.
//   - A unit filed from the Inbox (unit.create by "inbox:<source>") is for
//     no agent: the Inbox hands it to the one session the person chose
//     itself (server/inbox_deliver.go), so its creation (the "new task …
//     assigned to you" item) wakes no session.  Later edits by people
//     route as usual.
//
// The feed itself still lists every update; for_you only marks the ones to
// act on.

import (
	"regexp"
	"strconv"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/store"
)

var reSessionIDMention = regexp.MustCompile(`(?i)(?:^|[^A-Za-z0-9_.+@-])@(s_[0-9]{14}[0-9a-f]{6,10})\b`)

// Audiences of an item.
const (
	AudienceSession = "session" // the agents that wrote the unit or comment
	AudienceProject = "project" // every agent of the account (no writer known)
)

// owner is one writer an update is routed to and why.
type owner struct {
	w   store.Writer
	why string // "submitted", "created", "last edited", "comment"
}

// is reports whether the viewer is the writer w.
func (v Viewer) is(w store.Writer) bool {
	me := v.Self
	switch {
	case w.Session != "":
		return me.Session == w.Session
	case me.Session != "":
		return false // an ARK session did not write it
	case w.AgentSession != "" && me.AgentSession != "":
		return me.AgentSession == w.AgentSession
	case w.Token != "":
		return me.Token == w.Token && (w.Host == "" || me.Host == "" || strings.EqualFold(w.Host, me.Host))
	}
	return false
}

// alive reports whether a writer can still be reached: an ARK session that
// ended cannot; an agent outside ARK is taken to be there.
func (v Viewer) alive(w store.Writer) bool {
	if !w.Known() {
		return false
	}
	return w.Session == "" || v.SessionAlive == nil || v.SessionAlive(w.Session)
}

// owners are the writers an update on r goes to (nil: the project).
func (v Viewer) owners(r store.UpdateRow) []owner {
	uw := r.Writers
	if uw == nil {
		return nil
	}
	if c := r.Comment; c != nil && c.ReplyTo != 0 && r.Action == "comment.create" {
		if w, ok := uw.Comments[c.ReplyTo]; ok && v.alive(w) {
			return []owner{{w, "comment"}}
		}
	}
	// Strict single-owner precedence ("谁最后一轮提交反给谁"):
	// 1. Latest review submitter (`uw.Review`)
	// 2. Latest editor (`uw.Edited`) — preserving "created" reason when still the creator
	// 3. Creator (`uw.Created`) — fallback only when submitter/editor is no longer alive
	for _, o := range []owner{{uw.Review, "submitted"}, {uw.Edited, "last edited"}, {uw.Created, "created"}} {
		if !v.alive(o.w) {
			continue
		}
		if o.why == "last edited" && o.w == uw.Created {
			o.why = "created"
		}
		return []owner{o}
	}
	return nil
}

// owns reports whether the viewer is one of the writers an update on r goes to.
func (v Viewer) owns(r store.UpdateRow) bool {
	for _, o := range v.owners(r) {
		if v.is(o.w) {
			return true
		}
	}
	return false
}

// unitRouted are the kinds routed to the unit's writers.
var unitRouted = map[string]bool{KindComment: true, KindReply: true, KindSentBack: true, KindAccepted: true,
	KindDecided: true, KindReopened: true, KindStatus: true, KindImportance: true, KindArchived: true, KindMoved: true}

// rowCommentBody returns the human-authored comment body for comment.create
// and review.group.comment rows ("" for agent replies or other actions).
func rowCommentBody(r store.UpdateRow) string {
	switch r.Action {
	case "comment.create":
		if r.Comment == nil || strings.HasPrefix(r.Comment.Author, "agent:") {
			return ""
		}
		return r.Comment.Body
	case "review.group.comment":
		if pyjson.Str(r.Detail.Value("kind")) == "agent_reply" {
			return ""
		}
		return pyjson.Str(r.Detail.Value("body"))
	}
	return ""
}

// mentionedLiveSessions extracts live ARK session IDs explicitly mentioned in
// a comment or review-group comment body (e.g. "@s_202612011527280dc2ee 请看下"),
// ignoring fenced and inline code blocks.
func (v Viewer) mentionedLiveSessions(r store.UpdateRow) []string {
	body := rowCommentBody(r)
	if body == "" {
		return nil
	}
	matches := reSessionIDMention.FindAllStringSubmatch(stripCodeBlocks(body), -1)
	if len(matches) == 0 {
		return nil
	}
	author := rowCommentAuthor(r)
	seen := map[string]bool{}
	var out []string
	for _, m := range matches {
		sid := m[1]
		if seen[sid] {
			continue
		}
		if v.SessionAlive != nil && !v.SessionAlive(sid) {
			continue
		}
		if v.CanMentionSession != nil && !v.CanMentionSession(author, sid) {
			continue
		}
		seen[sid] = true
		out = append(out, sid)
	}
	return out
}

// mentionedExternalAgent returns the first registered external agent handle
// explicitly @-mentioned in body (when IsExternalAgentHandle is wired).
func (v Viewer) mentionedExternalAgent(body string) string {
	if v.IsExternalAgentHandle == nil || body == "" {
		return ""
	}
	for _, h := range mentionHandles(body) {
		if isGenericAgentHandle(h) {
			continue
		}
		if v.IsExternalAgentHandle(h) {
			return h
		}
	}
	return ""
}

// boundSessions returns live ARK session IDs explicitly bound to uid (via task_ref).
func (v Viewer) boundSessions(uid string) []string {
	if v.TaskSessions == nil || uid == "" {
		return nil
	}
	raw := v.TaskSessions(uid)
	if len(raw) == 0 {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	for _, sid := range raw {
		if sid == "" || seen[sid] {
			continue
		}
		if v.SessionAlive != nil && !v.SessionAlive(sid) {
			continue
		}
		seen[sid] = true
		out = append(out, sid)
	}
	return out
}

// deadOwnerSession returns the most recent historical ARK session recorded on uw
// when no live writer remains.
func deadOwnerSession(uw *store.UnitWriters) string {
	if uw == nil {
		return ""
	}
	for _, sid := range []string{uw.Review.Session, uw.Edited.Session, uw.Created.Session} {
		if sid != "" {
			return sid
		}
	}
	return ""
}

func routeToSessionIDs(selfSession string, sids []string, matchReason, otherReason string, set func(bool, string, string, []any)) {
	targets := make([]any, 0, len(sids))
	matched := false
	for _, sid := range sids {
		targets = append(targets, sid)
		if selfSession != "" && selfSession == sid {
			matched = true
		}
	}
	if matched {
		set(true, matchReason, AudienceSession, targets)
		return
	}
	set(false, otherReason, AudienceSession, targets)
}

func (v Viewer) routeToOwners(r store.UpdateRow, owners []owner, set func(bool, string, string, []any)) {
	var targets []any
	seen := map[string]bool{}
	for _, o := range owners {
		id := o.w.Session
		if id == "" {
			id = o.w.AgentSession
		}
		if id != "" && !seen[id] {
			seen[id] = true
			targets = append(targets, id)
		}
	}
	for _, o := range owners {
		if v.is(o.w) {
			set(true, o.reason(r, true), AudienceSession, targets)
			return
		}
	}
	set(false, owners[0].reason(r, false), AudienceSession, targets)
}

// annotate sets for_you, reason, audience and target_sessions on an item of row r.
func (v Viewer) annotate(r store.UpdateRow, it *pyjson.Object) {
	kind := pyjson.Str(it.Value("kind"))
	set := func(forYou bool, reason, audience string, targets []any) {
		if targets == nil {
			targets = []any{}
		}
		it.Set("for_you", forYou).Set("reason", reason).Set("audience", audience).Set("target_sessions", targets)
	}
	if InboxFiling(r) && kind != KindMessage {
		set(false, "filed from the Inbox", AudienceProject, nil)
		return
	}
	switch kind {
	case KindMessage:
		set(true, "message to you", AudienceSession, nil)
		return
	case KindGPUJobDone:
		set(true, "GPU job you queued", AudienceSession, nil)
		return
	case KindQueueJobEvent:
		set(true, "queue job event", AudienceSession, nil)
		return
	case KindSetupConfirmed:
		set(true, "project setup", AudienceProject, nil)
		return
	}
	// Precedence 1: Explicit live ARK session ID (@s_...) routes ONLY to the
	// named wakeable session(s) so other sessions do not hijack it.
	if mentioned := v.mentionedLiveSessions(r); len(mentioned) > 0 {
		routeToSessionIDs(v.sessionID(), mentioned,
			"mentions your session", "mentions another session ("+mentioned[0]+")", set)
		return
	}
	// Precedence 2: Explicit named external agent mention (@<AgentName>,
	// @<AgentActor>, @<TokenLabel>, NOT generic @agent/@agents) routes directly
	// to the named agent without being hijacked by a unit's ARK session owner
	// or dropped by MultiSession, and suppresses double-waking the ARK owner.
	if body := rowCommentBody(r); body != "" {
		if v.explicitExternalMention(body) {
			set(true, "mentions you", AudienceSession, nil)
			return
		}
		if ext := v.mentionedExternalAgent(body); ext != "" {
			set(false, "mentions another agent (@"+ext+")", AudienceSession, nil)
			return
		}
	}
	// Precedence 3: Generic @agent / @agents mentions and task assignments keep
	// owner -> bound-session -> solo-session routing (anti-hijack when MultiSession).
	if kind == KindMention || kind == KindAssigned {
		if owners := v.owners(r); len(owners) > 0 {
			v.routeToOwners(r, owners, set)
			return
		}
		if bound := v.boundSessions(r.UID); len(bound) > 0 {
			routeToSessionIDs(v.sessionID(), bound,
				"bound to "+r.UID, "for the session working on "+r.UID, set)
			return
		}
		if v.MultiSession {
			set(false, "unassigned to a specific session (multiple active sessions)", AudienceProject, nil)
			return
		}
		if kind == KindMention {
			set(true, "mentions you", AudienceProject, nil)
		} else {
			set(true, "assigned to you", AudienceProject, nil)
		}
		return
	}
	isGroup := strings.HasPrefix(r.Action, "review.group.")
	if !unitRouted[kind] || (r.UnitID == 0 && !isGroup) {
		set(v.legacyForYou(r), "project update", AudienceProject, nil)
		return
	}
	if owners := v.owners(r); len(owners) > 0 {
		v.routeToOwners(r, owners, set)
		return
	}
	if bound := v.boundSessions(r.UID); len(bound) > 0 {
		routeToSessionIDs(v.sessionID(), bound,
			"bound to "+r.UID, "for the session working on "+r.UID, set)
		return
	}
	if v.MultiSession {
		if dead := deadOwnerSession(r.Writers); dead != "" {
			set(false, "previous owner session ended ("+dead+")", AudienceSession, []any{dead})
			return
		}
		set(false, "unassigned to a specific session (multiple active sessions)", AudienceProject, nil)
		return
	}
	set(v.legacyForYou(r), "fallback: no owner", AudienceProject, nil)
}

// InboxFiling reports the creation of a unit filed from the Inbox.
func InboxFiling(r store.UpdateRow) bool {
	return r.Action == "unit.create" && strings.HasPrefix(strings.ToLower(r.Actor), "inbox:")
}

// reason says why the update goes to this owner: "you submitted X-0065",
// "reply to your comment #142"; for another agent, "for the agent that
// submitted X-0065".
func (o owner) reason(r store.UpdateRow, you bool) string {
	if o.why == "comment" {
		ref := "#" + strconv.FormatInt(r.Comment.ReplyTo, 10)
		if you {
			return "reply to your comment " + ref
		}
		return "reply to another agent's comment " + ref
	}
	ref := r.UID
	if ref == "" && r.Detail != nil {
		ref = pyjson.Str(r.Detail.Value("review"))
	}
	if you {
		return "you " + o.why + " " + ref
	}
	return "for the agent that " + o.why + " " + ref
}

// legacyForYou is the project-wide rule: the update concerns units of the
// viewer's account (what --mine and the wake-ups always used).
func (v Viewer) legacyForYou(r store.UpdateRow) bool {
	if strings.HasPrefix(r.Action, "review.group.") {
		creator := pyjson.Str(r.Detail.Value("created_by"))
		return v.ownAgent(creator) || (v.User != "" && strings.EqualFold(creator, "human:"+v.User))
	}
	if strings.HasPrefix(r.Action, "setup.") {
		return true
	}
	if v.mine(r) {
		return true
	}
	if r.Action == "unit.update" { // the assignee changed away from the viewer's user
		if a, ok := r.Detail.Value("assignee").(*pyjson.Object); ok && v.isUser(pyjson.Str(a.Value("from"))) {
			return true
		}
	}
	return false
}

// ForYouCount counts the items meant for the viewer.
func ForYouCount(items []*pyjson.Object) int64 {
	var n int64
	for _, it := range items {
		if it.Value("for_you") == true {
			n++
		}
	}
	return n
}
