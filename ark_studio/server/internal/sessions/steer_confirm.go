// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"arkstudio/go/internal/compat/pyjson"
)

// Steer confirmation (T-0741, D-0619).  A person's steer written into a
// running Claude Code stream-json turn gets a short tag ("s3", unique per
// session: meta.steer_tag_seq) and a marker asking the agent to write
// "done: steer s3" once it handled it (steerMarker).  The steer record keeps
//
//   tag             the steer's tag
//   confirm         "pending" (waiting for the tag), "confirmed",
//                   "not_confirmed" (no tag after the resends, the turn was
//                   stopped / failed, the resend turn could not be written,
//                   or the server restarted / the process exited: never
//                   resent automatically), "resend_queued" (the person
//                   pressed Resend while a turn runs).  "unknown" is only
//                   accepted as a legacy value of older saved sessions.
//   confirmed_at    when ARK saw the tag
//   resends         automatic resends so far (at most steerResendLimit)
//   confirm_reason  why it is not confirmed: "limit", "stopped", "failed",
//                   "send_failed", "restarted", "process_exited"
//
// Detection: the main agent's own assistant text (and its result) is
// scanned while tags are pending (observeSteerConfirm); sub-agent lines
// (parent_tool_use_id), tool results and user lines are never read, and a
// text line that quotes a marker (or starts with ">") does not count.  Only
// the tags pending in this server process are remembered (steerConfirms).
//
// At the end of the turn a steer was taken into (mid_turn), or of the turn
// it started by itself (new_turn), or of a resend's turn, an unconfirmed
// steer is resent once more as one turn listing only the unconfirmed steers
// (steerResendText).  After steerResendLimit resends it is "not_confirmed"
// and the steer panel offers Resend (POST /steer/<id>, SendSteerNow ->
// resendSteer).  A stopped or failed turn resends nothing.

const (
	confirmPending      = "pending"
	confirmDone         = "confirmed"
	confirmNot          = "not_confirmed"
	confirmQueued       = "resend_queued"
	confirmUnknown      = "unknown"
	steerResendLimit    = 2
	steerMarkerAskShort = "handle this before finishing the turn"
)

// steerMarker opens a person's steer written into a running turn.
func steerMarker(tag string) string {
	return "[User steer " + tag + " — " + steerMarkerAskShort + `, then write "done: steer ` + tag + `"]`
}

// steerDoneRe finds a confirmation tag; tolerant of case, spacing and
// punctuation ("Done: steer s3", "done — steer S3", "**done:steer s3**").
var steerDoneRe = regexp.MustCompile(`(?i)\bdone\W{0,4}steer\W{0,4}(s\d{1,6})\b`)

// steerMarkerQuoteRe strips the quoted confirmation instruction inside an
// echoed steer marker without slicing the original string with byte offsets
// from strings.ToLower (which can panic or shift on UTF-8 case-expanding runes
// like U+023A Ⱥ / U+023E Ⱦ or shrinking runes like U+0130 İ / U+212A K).
var steerMarkerQuoteRe = regexp.MustCompile(`(?i),\s*then write[^\]]*\]`)

// confirmTags lists the tags confirmed in a piece of the main agent's text.
func confirmTags(text string) []string {
	var out []string
	for _, line := range strings.Split(text, "\n") {
		l := strings.TrimSpace(line)
		if strings.HasPrefix(l, ">") {
			continue // a quote of the steer, its marker or the resend
		}
		clean := l
		if strings.Contains(strings.ToLower(clean), steerMarkerAskShort) {
			// The marker quotes the requested confirmation itself. Remove every
			// quoted segment while preserving any real confirmation appended later
			// on the same line.
			clean = steerMarkerQuoteRe.ReplaceAllString(clean, "")
		}
		for _, m := range steerDoneRe.FindAllStringSubmatch(clean, -1) {
			out = append(out, strings.ToLower(m[1]))
		}
	}
	return out
}

// steerConfirmTrack remembers the tags pending in this server process
// (tag -> seen in the main agent's text); bounded by the steers pending.
type steerConfirmTrack struct {
	mu        sync.Mutex
	tags      map[string]bool
	restarted map[string]bool // materialized from meta after a restart: unseen = not known
}

var steerConfirms sync.Map // *Session -> *steerConfirmTrack

func confirmTrackOf(s *Session) *steerConfirmTrack {
	t, _ := steerConfirms.LoadOrStore(s, &steerConfirmTrack{tags: map[string]bool{}})
	return t.(*steerConfirmTrack)
}

func (t *steerConfirmTrack) await(tag string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.tags[tag] = false
	delete(t.restarted, tag)
}

// state reports whether tag was seen, and whether it is known here at all.
func (t *steerConfirmTrack) state(tag string) (seen, known bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	seen, known = t.tags[tag]
	if !seen && t.restarted[tag] {
		known = false // only remembered from meta: the restart lost the track
	}
	return seen, known
}

func (t *steerConfirmTrack) forget(tag string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.tags, tag)
	delete(t.restarted, tag)
}

func (t *steerConfirmTrack) waiting() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, seen := range t.tags {
		if !seen {
			return true
		}
	}
	return false
}

// pendingConfirmTags returns the tags of steers in meta.steer_queue still
// awaiting confirmation.  Used when a server restart cleared steerConfirms
// while a cgroup-backed session process kept running.
func (m *Manager) pendingConfirmTags(s *Session) map[string]bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	var tags map[string]bool
	for _, e := range objects(s.Meta.Value("steer_queue")) {
		if c := e.Value("confirm"); c == confirmPending || c == confirmQueued {
			if tag := strOr(e.Value("tag")); tag != "" {
				if tags == nil {
					tags = map[string]bool{}
				}
				tags[tag] = true
			}
		}
	}
	return tags
}

// observeSteerConfirm reads the main agent's text of an assistant or result
// line (never a sub-agent's: observeSteerLine skips those) for tags.
func (m *Manager) observeSteerConfirm(s *Session, text string) {
	if !strings.Contains(strings.ToLower(text), "steer") {
		return
	}
	obj, ok := jsonLineObject(text)
	if !ok || pyjson.Truthy(obj.Value("parent_tool_use_id")) {
		return
	}
	var said strings.Builder
	switch obj.Value("type") {
	case "assistant":
		msg, _ := obj.Value("message").(*pyjson.Object)
		if msg == nil {
			return
		}
		blocks, _ := msg.Value("content").([]any)
		for _, c := range objects(blocks) {
			if c.Value("type") == "text" { // not tool_use input, not thinking
				said.WriteString(strOr(c.Value("text")) + "\n")
			}
		}
	case "result":
		said.WriteString(strOr(obj.Value("result")))
	default:
		return
	}
	m.observeSteerConfirmText(s, said.String())
}

// observeSteerConfirmText records the tags confirmed in main-agent text.
// Both aggregated assistant/result lines and (T-0783) the partial
// stream_event text_delta stream feed it: Opus 5.5 may write the marker only
// in the streamed text while the aggregated summary omits it.
func (m *Manager) observeSteerConfirmText(s *Session, text string) {
	if !strings.Contains(strings.ToLower(text), "steer") {
		return
	}
	var tr *steerConfirmTrack
	var pending map[string]bool
	if t, ok := steerConfirms.Load(s); ok {
		tr = t.(*steerConfirmTrack)
	}
	if tr == nil || !tr.waiting() {
		pending = m.pendingConfirmTags(s)
		if len(pending) == 0 {
			return
		}
	}
	tags := confirmTags(text)
	if len(tags) == 0 {
		return
	}
	if tr == nil {
		tr = confirmTrackOf(s)
	}
	tr.mu.Lock()
	defer tr.mu.Unlock()
	for _, tag := range tags {
		if _, awaiting := tr.tags[tag]; awaiting || pending[tag] {
			tr.tags[tag] = true
		}
	}
}

// awaitPendingConfirms materializes pending steer tags after a server
// restart (when the in-memory track was lost) so partial stream deltas can
// confirm them too.
func (m *Manager) awaitPendingConfirms(s *Session) {
	if t, ok := steerConfirms.Load(s); ok && t.(*steerConfirmTrack).waiting() {
		return
	}
	pending := m.pendingConfirmTags(s)
	if len(pending) == 0 {
		return
	}
	tr := confirmTrackOf(s)
	tr.mu.Lock()
	defer tr.mu.Unlock()
	if tr.restarted == nil {
		tr.restarted = map[string]bool{}
	}
	for tag := range pending {
		if _, ok := tr.tags[tag]; !ok {
			tr.tags[tag] = false
			tr.restarted[tag] = true
		}
	}
}

// nextSteerTagLocked hands out the session's next steer tag (caller holds m.mu).
func nextSteerTagLocked(s *Session) string {
	n := int64Of(s.Meta.Value("steer_tag_seq")) + 1
	s.Meta.Set("steer_tag_seq", n)
	return "s" + strconv.FormatInt(n, 10)
}

// confirmDueLocked lists the tagged steers whose confirmation is decided at
// this turn's end, before classifyUptakeLocked settles new ones: settled
// earlier (their own new turn, or a resend's turn), or a queued Resend.
func confirmDueLocked(s *Session) []*pyjson.Object {
	var out []*pyjson.Object
	for _, e := range objects(s.Meta.Value("steer_queue")) {
		c := e.Value("confirm")
		if (c == confirmPending && e.Value("uptake") != uptakePending) || c == confirmQueued {
			out = append(out, e)
		}
	}
	return out
}

// steerResendPlan is a steer the turn end wants to resend; auto is true when
// its automatic resend counter was incremented (so a failed write can undo it).
type steerResendPlan struct {
	item *pyjson.Object
	auto bool
}

// settleConfirmsLocked decides the due steers at a turn's end and returns
// the resend turn ("" none) with the steers it lists.  newTurn: a steer
// starts the next turn by itself, so the undecided wait for its end;
// stopped: the person stopped the turn or it failed (caller holds m.mu).
func settleConfirmsLocked(s *Session, due []*pyjson.Object, newTurn bool, stopped string) (string, []steerResendPlan) {
	tr := confirmTrackOf(s)
	now := NowISO()
	var resend []*pyjson.Object
	var plans []steerResendPlan
	notConfirmed := func(e *pyjson.Object, reason string) {
		e.Set("confirm", confirmNot).Set("confirm_reason", reason)
		tr.forget(strOr(e.Value("tag")))
	}
	for _, e := range due {
		tag := strOr(e.Value("tag"))
		queued := e.Value("confirm") == confirmQueued
		seen, known := tr.state(tag)
		switch {
		case seen:
			e.Set("confirm", confirmDone).Set("confirmed_at", now)
			e.Delete("confirm_reason")
			tr.forget(tag)
		case !known && !queued: // server restart lost the track: explicit, no auto resend
			notConfirmed(e, "restarted")
		case stopped != "":
			notConfirmed(e, stopped)
		case newTurn:
			// decided at the end of the turn Claude Code starts by itself
		case !queued && int64Of(e.Value("resends")) >= steerResendLimit:
			notConfirmed(e, "limit")
		default:
			if !queued {
				e.Set("resends", int64Of(e.Value("resends"))+1)
			}
			e.Set("confirm", confirmPending).Set("resent_at", now)
			e.Delete("confirm_reason")
			tr.await(tag)
			resend = append(resend, e)
			plans = append(plans, steerResendPlan{item: e, auto: !queued})
		}
	}
	if len(resend) == 0 {
		return "", nil
	}
	s.Meta.Set("steer_followup_at", now)
	return steerResendText(resend), plans
}

// steerResendText is the turn that resends the unconfirmed steers, verbatim
// with their tags.
func steerResendText(items []*pyjson.Object) string {
	var b strings.Builder
	b.WriteString("These messages from the person were not confirmed as handled:\n")
	for _, e := range items {
		b.WriteString("\n[steer " + strOr(e.Value("tag")) + "]\n")
		for _, line := range strings.Split(strings.TrimSpace(strOr(e.Value("text"))), "\n") {
			b.WriteString("> " + line + "\n")
		}
	}
	b.WriteString("\nIf a message is already handled, just write \"done: steer <id>\"; otherwise handle it now and then write it.")
	return b.String()
}

// resendSteer is the person's Resend of a not-confirmed steer: the resend
// turn now when the session waits, else at the end of the running turn.
// It does not count as an automatic resend: unconfirmed again, the steer
// goes back to "not_confirmed".
func (m *Manager) resendSteer(s *Session, item *pyjson.Object) (*pyjson.Object, error) {
	m.mu.Lock()
	if !claudeStreamLocked(s) || !m.isActiveLocked(s) {
		m.mu.Unlock()
		return nil, serr("session is not running; send a continue message", 409, "")
	}
	// SendSteerNow checked "not confirmed" before releasing the lock; a
	// second press in that gap must not send the steer again.  "unknown" is
	// the legacy T-0800 saved value, offered Resend as well.
	if c := item.Value("confirm"); c != confirmNot && c != confirmUnknown {
		m.mu.Unlock()
		return nil, serr("this message is already being resent", 409, "")
	}
	tag := strOr(item.Value("tag"))
	tr := confirmTrackOf(s)
	tr.await(tag)
	item.Set("resends", max(int64Of(item.Value("resends")), steerResendLimit))
	item.Delete("confirm_reason")
	mode, text := "next_turn", ""
	if s.Meta.Value("turn_state") == "waiting" {
		mode, text = "stdin", steerResendText([]*pyjson.Object{item})
		item.Set("confirm", confirmPending).Set("resent_at", NowISO())
	} else {
		item.Set("confirm", confirmQueued)
	}
	m.saveLocked(s)
	m.mu.Unlock()
	if text != "" {
		if err := m.sendUserMessage(s, text, nil, text, true); err != nil {
			m.mu.Lock()
			tr.forget(tag)
			item.Set("confirm", confirmNot).Set("confirm_reason", "send_failed")
			item.Delete("resent_at")
			m.saveLocked(s)
			m.mu.Unlock()
			var se *Error
			if errors.As(err, &se) && se.Status == 402 {
				return nil, err
			}
			return nil, serr("could not send the message: "+err.Error(), 409, "")
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return pyjson.NewObject("session", m.publicLocked(s, true), "steer", steerPublic(item), "mode", "resend_"+mode), nil
}

// failSteerResendsLocked marks the resend turn that could not be written as
// not_confirmed instead of leaving the steers pending forever, undoing the
// automatic resend counters of the resends that were never sent.
func (m *Manager) failSteerResendsLocked(s *Session, plans []steerResendPlan) {
	tr := confirmTrackOf(s)
	for _, p := range plans {
		if p.item.Value("confirm") != confirmPending {
			continue
		}
		if p.auto {
			if n := int64Of(p.item.Value("resends")); n > 0 {
				p.item.Set("resends", n-1)
			}
		}
		p.item.Set("confirm", confirmNot).Set("confirm_reason", "send_failed")
		p.item.Delete("resent_at")
		tr.forget(strOr(p.item.Value("tag")))
	}
	s.Meta.Delete("steer_followup_at")
}

// forgetConfirmsLocked drops the undecided confirmations when the process
// exits (caller holds m.mu).
func forgetConfirmsLocked(s *Session) bool {
	changed := false
	for _, e := range objects(s.Meta.Value("steer_queue")) {
		if c := e.Value("confirm"); c == confirmPending || c == confirmQueued {
			e.Set("confirm", confirmNot).Set("confirm_reason", "process_exited")
			e.Delete("resent_at")
			changed = true
		}
	}
	steerConfirms.Delete(s)
	return changed
}
