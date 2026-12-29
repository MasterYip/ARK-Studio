// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

// Switching the model account of a session that ran out of usage (D-0064,
// modelaccounts/switching.go).  When a turn ends with an error that says
// the account's usage is used up (modelaccounts.QuotaExhausted):
//
//   - the account (or the server's own setup) cools down until the reset
//     time the error names (modelaccounts.NoteQuotaError);
//   - Hooks.ModelAccountSwitch says what the platform's policy is.  "ask"
//     and "never" leave the session as it is (the page offers a fork with
//     another account for "ask").  "auto" names the next account the
//     session's owner may use: the session takes it and continues by
//     itself with a fresh run seeded with the previous output (another
//     account cannot resume the first one's conversation).
//
// The switch is in the transcript (an ARK notice) and in the session's
// meta: account_switches [{from, from_label, to, to_label, at, turn,
// reason, resets_at}].  account_switch_tried keeps the accounts this run
// of switches used, so a chain stops once every account was tried; a turn
// the person starts clears it.

import (
	"os"
	"path/filepath"
	"strings"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/modelaccounts"
)

// accountSwitchPrompt is the message of the turn after a switch.
const accountSwitchPrompt = "The previous model account ran out of usage, so this run uses another account. " +
	"Continue the task from where the previous output stopped; do not redo finished steps."

// maxSwitchStop bounds the wait for a long-lived process to stop.
const maxSwitchStop = 20 * time.Second

// quotaTextLocked is the error text of a turn that ran out of usage (""
// when the last turn did not); caller holds m.mu.
func quotaTextLocked(meta *pyjson.Object) string {
	if te, ok := meta.Value("turn_end").(*pyjson.Object); ok && strOr(te.Value("outcome")) == "error" {
		if t := strOr(te.Value("reason")); modelaccounts.QuotaExhausted(t) {
			return t
		}
	}
	status := strOr(meta.Value("status"))
	if status == "errored" || status == "failed" {
		if t := strOr(meta.Value("error")); modelaccounts.QuotaExhausted(t) {
			return t
		}
	}
	return ""
}

// lastFailureText is the error the agent reported last in a session's log
// (Codex `error` / `turn.failed`, a Claude Code `result` with is_error),
// for a turn whose process only said its exit code.
func lastFailureText(s *Session) string {
	path := filepath.Join(s.Folder, "stdout.jsonl")
	fh, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer fh.Close()
	fi, err := fh.Stat()
	if err != nil {
		return ""
	}
	const tail = 64 << 10
	off := fi.Size() - tail
	if off < 0 {
		off = 0
	}
	buf := make([]byte, fi.Size()-off)
	if _, err := fh.ReadAt(buf, off); err != nil && len(buf) == 0 {
		return ""
	}
	found := ""
	for _, row := range strings.Split(string(buf), "\n") {
		if strings.Contains(row, `"kind":"input"`) || strings.Contains(row, `"kind": "input"`) || strings.Contains(row, "› ") {
			if entry, ok := parseObject(strings.TrimSpace(row)); ok {
				if strOr(entry.Value("kind")) == "input" || strings.HasPrefix(strOr(entry.Value("line")), "› ") {
					found = ""
					continue
				}
			}
		}
		if !strings.Contains(row, "error") && !strings.Contains(row, "failed") {
			continue
		}
		entry, ok := parseObject(strings.TrimSpace(row))
		if !ok {
			continue
		}
		obj, ok := jsonLineObject(strOr(entry.Value("line")))
		if !ok {
			continue
		}
		switch strOr(obj.Value("type")) {
		case "error":
			if t := strOr(obj.Value("message")); t != "" {
				found = t
			} else if t := opencodeErrorText(obj.Value("error")); t != "" {
				found = t
			}
		case "turn.failed":
			if t := strOr(objOr(obj.Value("error")).Value("message")); t != "" {
				found = t
			}
		case "result":
			if pyjson.Truthy(obj.Value("is_error")) && !pyjson.Truthy(obj.Value("parent_tool_use_id")) {
				if t := strOr(obj.Value("result")); t != "" {
					found = t
				}
			}
		}
	}
	return limit(strings.TrimSpace(found), 600)
}

// afterQuotaTurn runs the switching after a turn ended (in the background:
// the turn's end is not held up).
func (m *Manager) afterQuotaTurn(s *Session) {
	m.mu.Lock()
	run := false
	if !s.stopRequested && !pyjson.Truthy(s.Meta.Value("closed")) {
		run = quotaTextLocked(s.Meta) != "" || turnErrorTextLocked(s.Meta) != ""
	}
	m.mu.Unlock()
	if run {
		go m.afterTurnAutoRecovery(s)
	}
}

// switchAccountAfterQuota applies the policy to a session whose turn ran
// out of usage.  Returns the account it switched to ("server" for the
// server's own setup; "" when it did not switch).
func (m *Manager) switchAccountAfterQuota(s *Session) string {
	if m.detaching.Load() {
		return ""
	}
	key := "switch:" + s.ID
	m.mu.Lock()
	if m.draining == nil {
		m.draining = map[string]bool{}
	}
	text := quotaTextLocked(s.Meta)
	if text == "" || m.draining[key] || s.stopRequested || pyjson.Truthy(s.Meta.Value("closed")) {
		m.mu.Unlock()
		return ""
	}
	m.draining[key] = true
	platform := strOr(s.Meta.Value("platform"))
	current := strOr(s.Meta.Value("model_account"))
	currentLabel := strOr(s.Meta.Value("model_account_label"))
	actor := strOr(s.Meta.Value("actor"))
	var tried []string
	for _, v := range anyList(s.Meta.Value("account_switch_tried")) {
		tried = append(tried, pyjson.Str(v))
	}
	turn := intOr(s.Meta.Value("turn"), 1)
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		delete(m.draining, key)
		m.mu.Unlock()
	}()
	resets := modelaccounts.NoteQuotaError(modelaccounts.CooldownKey(platform, current), text)
	var h *Hooks
	if m.TurnHooks != nil {
		h = m.TurnHooks(s)
	}
	if h == nil || h.ModelAccountSwitch == nil {
		return ""
	}
	mode, next, label := h.ModelAccountSwitch(actor, platform, current, tried)
	m.mu.Lock()
	s.Meta.Set("account_switch_mode", mode)
	m.saveLocked(s)
	m.mu.Unlock()
	if mode != modelaccounts.SwitchAuto {
		return ""
	}
	if next == "" {
		m.appendNotice(s, "warning", "The model account ran out of usage and no other account is free; the session waits.")
		return ""
	}
	if m.IsActive(s) { // a long-lived process waits for its next turn: stop it first
		_, _ = m.RequestStop(s.ID)
		deadline := time.Now().Add(maxSwitchStop)
		for m.IsActive(s) && time.Now().Before(deadline) {
			time.Sleep(50 * time.Millisecond)
		}
		if m.IsActive(s) {
			return ""
		}
		m.mu.Lock()
		s.stopRequested = false
		m.mu.Unlock()
	}
	fromName := currentLabel
	if current == "" {
		fromName = "the server's own setup"
	}
	toName := label
	toID := next
	if next == modelaccounts.AccountServer {
		toID, toName = "", "the server's own setup"
	}
	record := pyjson.NewObject("from", current, "from_label", currentLabel, "to", toID, "to_label", label,
		"at", NowISO(), "turn", int64(turn), "reason", limit(text, 300))
	if !resets.IsZero() {
		record.Set("resets_at", resets.Format(time.RFC3339))
	}
	m.mu.Lock()
	history := anyList(s.Meta.Value("account_switches"))
	s.Meta.Set("account_switches", append(history, record))
	tried = append(tried, current)
	triedAny := []any{}
	for _, id := range tried {
		triedAny = append(triedAny, id)
	}
	s.Meta.Set("account_switch_tried", triedAny)
	if toID == "" {
		s.Meta.Delete("model_account")
		s.Meta.Delete("model_account_label")
	} else {
		s.Meta.Set("model_account", toID).Set("model_account_label", label)
	}
	m.saveLocked(s)
	m.mu.Unlock()
	m.appendNotice(s, "info", "Switched model account: "+fromName+" → "+toName+" (usage limit reached). Continuing.")
	if toID != "" && h.OnModelAccountUse != nil {
		h.OnModelAccountUse(actor, s.ID, toID, platform)
	}
	if _, err := m.ContinueSession(h, s.ID, accountSwitchPrompt, ContinueOptions{Actor: actor, Fresh: true, AccountSwitch: true}); err != nil {
		m.appendNotice(s, "warning", "The session could not continue with "+toName+": "+err.Error())
		return ""
	}
	return next
}

// appendNotice adds an ARK notice to the transcript.
func (m *Manager) appendNotice(s *Session, level, text string) {
	line := arkEventPrefix + " " + string(pyjson.Dumps(pyjson.NewObject("type", "notice", "level", level, "text", text)))
	m.appendEvent(s, "stdout", line, "")
}

func anyList(v any) []any {
	if list, ok := v.([]any); ok {
		return list
	}
	return []any{}
}
