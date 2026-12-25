// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

// What an ARK-launched agent is told about ARK itself (2026-11-24).  A
// session ARK launches gets its session facts and its own agent token in
// the environment (buildEnv), but the agent learns of them only if it is
// told.  Without that, people pasted the Home starter prompt with their
// personal token into the session, and the agent used that token (and
// saved it to ~/.ark/tokens) instead of the session's own: its writes then
// showed up as a second, unrelated "agent token" agent.  So ARK adds a
// session block and the person's composed core rules: Claude Code as an
// appended system prompt on every run, other agents ahead of the first
// message.  Pasted personal tokens are taken out of messages to the agent.
//
// A conversation that keeps many turns can be compacted by the agent itself
// (2026-12-05): Claude Code takes the block as a system prompt on every run
// and Codex keeps its first message in its compacted history, but Antigravity
// and the Gemini CLI receive the block only in the first message of a new
// conversation, so after their compaction the rules survive only if the
// agent's summary kept them.  Every later turn of those two repeats the rules
// alone (rulesReminder) ahead of its message.

import (
	"regexp"
	"strconv"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
	"arkstudio/go/internal/sessionstart"
)

// PastedTokenRe is a personal ARK agent token in a message.
var PastedTokenRe = regexp.MustCompile(`\barka_[A-Za-z0-9_-]{16,}`)

// PastedTokenNote replaces a pasted token in a message to a launched agent.
const PastedTokenNote = "[token removed: in this session use $ARKT]"

// WithoutPastedTokens takes personal tokens out of a message to an agent
// ARK launched: the session has its own token.
func WithoutPastedTokens(text string) string {
	if !strings.Contains(text, "arka_") {
		return text
	}
	return PastedTokenRe.ReplaceAllLiteralString(text, PastedTokenNote)
}

func envHas(env []string, key, value string) bool {
	for _, kv := range env {
		k, v, ok := strings.Cut(kv, "=")
		if ok && strings.EqualFold(k, key) && (value == "" && v != "" || value != "" && v == value) {
			return true
		}
	}
	return false
}

// sessionPreamble is the session block plus the composed core rules for
// one run ("" for demo presets and without the CoreRules hook).
func (m *Manager) sessionPreamble(h *Hooks, s *Session, preset, projectRef *pyjson.Object, env []string, actor string,
	start *sessionstart.Start) string {
	if h == nil || h.CoreRules == nil || pyjson.Truthy(preset.Value("demo")) {
		return ""
	}
	m.mu.Lock()
	access := pyjson.Str(or(s.Meta.Value("access_mode"), "read_only"))
	model := strOr(s.Meta.Value("model"))
	platform := strOr(or(preset.Value("id"), s.Meta.Value("platform")))
	m.mu.Unlock()
	pid := strOr(projectRef.Value("id"))
	name := strOr(projectRef.Value("name"))
	lines := []string{
		"ARK SESSION (added by ARK, not typed by the person)",
		"- ARK launched you: project " + name + " (" + pid + "), session " + s.ID + " (ARK_SESSION_ID).",
	}
	if envHas(env, "ARK_WAKE", "ark") {
		lines = append(lines, "- ARK_WAKE=ark: ARK wakes you when there is news; start no watcher and save no token file.")
	}
	if envHas(env, "ARK_WORKER_ID", "") {
		lines = append(lines,
			"- Remote workstation mirror attached (ARK_WORKER_ID / ARK_WORKER_NAME / ARK_WORKER_OS): your working directory (ARK_WORKER_MIRROR_DIR) is bidirectionally mirrored with the user's local computer over HTTPS/WSS in sub-second deltas; read/edit files directly with your native tools.",
			"  To run commands non-blockingly on the user's computer, POST {\"cmd\":\"...\",\"cwd_rel\":\"\"} to $ARK_URL/api/agent/v1/workers/$ARK_WORKER_ID/jobs and poll GET .../jobs/<job_id>?offset=N (never blocks your turn).")
	}
	lines = append(lines, m.devicePreambleLines(h, s, actor, pid, access)...)
	if envHas(env, "ARKT", "") {
		scope := "read-only scope"
		if access == "full_access" {
			scope = "write scope"
		}
		lines = append(lines,
			"- In an ARK-launched session use $ARKT (your session token, "+scope+"; also ARK_AGENT_TOKEN and ARK_TOKEN); ignore other tokens.",
			"  Every agent API call: $ARK_URL/api/agent/v1/... with `Authorization: Bearer $ARKT`, `X-ARK-Project: $ARK_PROJECT` and `X-ARK-Session: $ARK_SESSION_ID`.",
			"  Do not use a token pasted into this chat, files in ~/.ark/tokens or any other token, and do not save $ARKT to a file; it ends with the session.",
			"  Read it from the environment in each command (\"$ARKT\"); never print it.",
			"- Task ownership & peer sessions: Do not claim or edit tasks owned or checked out by another active ARK session (check checkout/owner_session/owned_by_you in /api/agent/v1/context and for_you in /api/agent/v1/updates) unless the person explicitly asks you to take over.",
			"  Before modifying a shared task in multi-agent work, acquire a transactional checkout lock via POST /api/agent/v1/units/<uid>/checkout (HTTP 409 UNIT_CHECKED_OUT if held by another live session) and release it when done via POST /api/agent/v1/units/<uid>/release (or MCP tools ark_unit_checkout / ark_unit_release).",
			"  To coordinate or hand off a task to a sibling session in the same project, list peers via GET /api/agent/v1/sessions and message one via POST /api/agent/v1/sessions/<id>/message {\"body\":\"...\",\"kind\":\"handoff|message|fyi\",\"unit\":\"T-...\"} (same project/account only; never bounce messages back and forth).")
	} else {
		lines = append(lines, "- This session has no ARK agent token: read through the task API with ARK_READ_TOKEN (see ARK-TASK.md); do not use any other token.")
	}
	lines = append(lines, "- Permission mode and workspace: ARK-TASK.md in your workspace.")
	lines = append(lines, providerProfileGuidance(platform, model, access)...)
	if start != nil && start.Ancestry != nil && strings.TrimSpace(start.Ancestry.Summary) != "" {
		lines = append(lines, "- Goal ancestry: "+strings.TrimSpace(start.Ancestry.Summary))
	}
	if start != nil {
		lines = append(lines, "- Your first step is the Start section at the end of this block; do not ask for a pasted prompt.")
	}
	out := strings.Join(lines, "\n")
	if rules := strings.TrimSpace(h.CoreRules(pid, actor)); rules != "" {
		out += "\n\n" + rules
	}
	if start != nil && start.Text != "" {
		out += "\n\n" + start.Text
	}
	return out
}

// rulesReminder is the core rules alone, with their version and the session
// they belong to, for a turn of an Antigravity or Gemini conversation that
// did not start with the session block (2026-12-05): a compaction of the
// agent's own history can drop the block from its first message, and these
// two agents keep no copy of it anywhere else.  The reminder is the rules
// lines sessionPreamble carries, nothing more (no Start section, no docs).
// Other platforms get "" -- and so does a session with rules_reminder=false
// in its meta.
func (m *Manager) rulesReminder(h *Hooks, s *Session, preset, projectRef *pyjson.Object, actor string) string {
	if h == nil || h.CoreRules == nil || pyjson.Truthy(preset.Value("demo")) {
		return ""
	}
	if !DriverFor(pyjson.Str(preset.Value("id"))).Capabilities().DefaultTurnReminder {
		return ""
	}
	return m.buildCompactAnchor(h, s, preset, projectRef, actor, "")
}

func (m *Manager) sessionAncestrySummary(s *Session) string {
	if s == nil {
		return ""
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if s.Meta == nil {
		return ""
	}
	st, ok := s.Meta.Value("start").(*pyjson.Object)
	if !ok || st == nil {
		return ""
	}
	anc, ok := st.Value("ancestry").(*pyjson.Object)
	if !ok || anc == nil {
		return ""
	}
	return strings.TrimSpace(strOr(anc.Value("summary")))
}

// handoffRulesAnchor is a compact rule re-anchor placed inside a switch/fresh
// handoff prompt so that after changing harnesses (or restarting a fresh thread
// with a large history snapshot), every harness — including Claude Code whose
// full session block sits in --append-system-prompt-file — keeps ARK's core
// rules, approval workflow, and API sync obligations front-of-mind.
func (m *Manager) handoffRulesAnchor(h *Hooks, s *Session, preset, projectRef *pyjson.Object, actor string) string {
	if h == nil || h.CoreRules == nil || pyjson.Truthy(preset.Value("demo")) {
		return ""
	}
	pid := strOr(projectRef.Value("id"))
	if strings.TrimSpace(h.CoreRules(pid, actor)) == "" {
		return ""
	}
	version := ""
	if h.CoreRulesVersion != nil {
		version = strings.TrimSpace(h.CoreRulesVersion(pid, actor))
	}
	head := "## ARK rules continuity (harness handoff)"
	if version != "" {
		head += " · rules " + version
	}
	name := strOr(projectRef.Value("name"))
	lines := []string{
		head,
		"- You are continuing ARK session `" + s.ID + "` in project " + name + " (" + pid + "). All ARK core rules and preferences remain strictly in force across harness switches (see `ARK-SESSION-BLOCK.md` or `GET /api/agent/v1/rules`).",
	}
	if anc := m.sessionAncestrySummary(s); anc != "" {
		lines = append(lines, "- Goal ancestry: "+anc)
	}
	lines = append(lines,
		"- Keep all plans, progress, open questions/decisions, and deliverables in ARK — never summarize plans or finished work only in chat.",
		"- Follow the two-stage review protocol: submit plans with `review_kind: \"approval\"` before execution and deliverables with `review_kind: \"acceptance\"` (using a review group when delivering 2+ units), always with an anchored `review_note`, and check `GET /api/agent/v1/updates` & `GET /api/agent/v1/context` before writing.",
	)
	return strings.Join(lines, "\n")
}

func codexFallbackForResume(resumeID, preamble string) string {
	if resumeID == "" || strings.TrimSpace(preamble) == "" {
		return ""
	}
	return preamble
}

func prependFallbackPreamble(isFreshStart bool, preamble, text string) string {
	if !isFreshStart || preamble == "" || strings.TrimSpace(text) == "" || strings.Contains(text, "ARK SESSION (added by ARK") {
		return text
	}
	return preamble + "\n\n---\n\n" + text
}

// KickoffMessage is the first message of a session whose start has work to
// do and that was launched without one.
const KickoffMessage = "Begin with the Start section of the ARK session block."

// maxStartText is no working limit either: Start refuses a longer chosen
// prompt with 413 (checkPrompt) instead of cutting it.
const maxStartText = maxPrompt + 1

// startChoice is the "start" of a launch request: the prompt chosen in the
// Run dialog ({id, title, text}); nil when none.
func startChoice(v any) *sessionstart.Chosen {
	o, ok := v.(*pyjson.Object)
	if !ok {
		return nil
	}
	c := &sessionstart.Chosen{ID: limit(pytext.Strip(strOr(o.Value("id"))), 80), Title: limit(pytext.Strip(strOr(o.Value("title"))), 160),
		Text: limit(WithoutPastedTokens(pytext.Strip(strOr(o.Value("text")))), maxStartText)}
	if c.ID == "" {
		return nil
	}
	if c.Title == "" {
		c.Title = c.ID
	}
	return c
}

func startAncestryObject(a *sessionstart.Ancestry) *pyjson.Object {
	if a == nil || strings.TrimSpace(a.Summary) == "" {
		return nil
	}
	chain := make([]any, 0, len(a.Chain))
	for _, n := range a.Chain {
		chain = append(chain, pyjson.NewObject("uid", n.UID, "type", n.Type, "title", n.Title, "status", n.Status))
	}
	decs := make([]any, 0, len(a.Decisions))
	for _, d := range a.Decisions {
		decs = append(decs, pyjson.NewObject("uid", d.UID, "title", d.Title))
	}
	return pyjson.NewObject("project", a.Project, "chain", chain, "decisions", decs, "summary", a.Summary, "truncated", a.Truncated)
}

func startObject(st *sessionstart.Start) *pyjson.Object {
	o := pyjson.NewObject("mode", st.Mode, "title", st.Title, "summary", st.Summary, "task", st.Task, "text", st.Text, "at", NowISO())
	if anc := startAncestryObject(st.Ancestry); anc != nil {
		o.Set("ancestry", anc)
	}
	return o
}

// resumeStart is the start of a later run: what the session was doing.
func (m *Manager) resumeStart(h *Hooks, s *Session, actor string) *sessionstart.Start {
	if h == nil || h.StartPoint == nil {
		return nil
	}
	m.mu.Lock()
	turn := intOr(s.Meta.Value("turn"), 1)
	taskRef := strOr(s.Meta.Value("task_ref"))
	folder := folderFromMeta(s.Meta.Value("task_folder"))
	notice := strOr(s.Meta.Value("error"))
	if notice == "" {
		notice = strOr(s.Meta.Value("notice"))
	}
	status := ""
	if code, ok := s.Meta.Value("exit_code").(int64); ok {
		status = "finished"
		if code != 0 {
			status = "stopped (exit code " + strconv.FormatInt(code, 10) + ")"
		}
	}
	m.mu.Unlock()
	st := h.StartPoint(StartInput{Actor: actor, TaskRef: taskRef, Folder: folder, Resume: &sessionstart.Resume{Turn: turn, Status: status, Notice: notice}})
	if st != nil {
		m.mu.Lock()
		s.Meta.Set("start", startObject(st))
		m.mu.Unlock()
	}
	return st
}
