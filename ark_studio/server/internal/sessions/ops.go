// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

// Session stop, context validation/composition, approval policy, and native session ID tracking.

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pyre"
	"arkstudio/go/internal/compat/pytext"
	"arkstudio/go/internal/compat/pyurl"
)

var (
	driveRe     = regexp.MustCompile(`\A[A-Za-z]:`)
	contextUID  = regexp.MustCompile(`\A[A-Za-z][A-Za-z0-9_-]{1,63}\z`)
	linkedUnit  = regexp.MustCompile(`\A[A-Za-z0-9_.:-]+\z`)
	nativeIDRe  = regexp.MustCompile(`\A[A-Za-z0-9._:-]{8,120}\z`)
	codexHeader = pyrePattern(`^\s*session id:\s*([A-Za-z0-9._:-]{8,120})\s*$`, pyre.FlagIgnoreCase)
)

// RequestStop is SessionManager.request_stop.
func (m *Manager) RequestStop(id string) (*pyjson.Object, error) {
	s, err := m.Get(id)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	s.stopGen++ // manual stop generation; prevents auto-recovery from swallowing it (T-0937 / F-0459)
	s.stopRequested = true
	p := s.proc
	if p == nil || !p.running() {
		active := activeStatuses[strOr(s.Meta.Value("status"))]
		m.mu.Unlock()
		// A1: always reclaim any recorded scope/SHM even after leader exit.
		m.reclaimSession(s, p, stopReclaimGrace)
		if active {
			var code *int
			if p != nil {
				// poll() of an exited child; the monitor finishes it too.
				code = nil
			}
			m.finish(s, code)
		}
		return m.Public(s, false), nil
	}
	if strOr(s.Meta.Value("status")) == "stopping" {
		out := m.publicLocked(s, false)
		m.mu.Unlock()
		return out, nil
	}
	if isStream(s) {
		m.mu.Unlock()
		m.stopStream(s)
		return m.Public(s, false), nil
	}
	s.Meta.Set("status", "stopping")
	m.saveLocked(s)
	m.mu.Unlock()
	go m.terminate(p)
	return m.Public(s, false), nil
}

func contextPublic(e *pyjson.Object) *pyjson.Object {
	return pyjson.NewObject("id", e.Value("id"), "kind", e.Value("kind"), "label", e.Value("label"),
		"uid", or(e.Value("uid"), ""), "path", or(e.Value("path"), ""), "chars", intOr(e.Value("chars"), 0))
}

func (m *Manager) guess(name string) string {
	if m.GuessType != nil {
		return m.GuessType(name)
	}
	return ""
}

// contextEntries is SessionManager._context_entries.
func (m *Manager) contextEntries(h *Hooks, s *Session, attachments any) ([]*pyjson.Object, error) {
	if attachments == nil || attachments == "" {
		return nil, nil
	}
	list, ok := attachments.([]any)
	if !ok {
		return nil, serr("context must be a list", 400, "")
	}
	if len(list) == 0 {
		return nil, nil
	}
	if len(list) > maxContextItems {
		return nil, serr("at most "+strconv.Itoa(maxContextItems)+" context attachments are allowed", 400, "")
	}
	var entries []*pyjson.Object
	seen := map[string]bool{}
	total := 0
	for _, x := range list {
		raw, ok := x.(*pyjson.Object)
		if !ok {
			return nil, serr("each context attachment must be an object", 400, "")
		}
		kind := pytext.Lower(pytext.Strip(strOr(or(raw.Value("kind"), raw.Value("type")))))
		uid, relPath, content, label, text, key := "", "", "", "", "", ""
		switch kind {
		case "unit", "task":
			kind = "unit"
			uid = pytext.Strip(strOr(or(raw.Value("uid"), raw.Value("id"))))
			if !contextUID.MatchString(uid) {
				return nil, serr("a context unit needs a valid uid", 400, "")
			}
			var unit *pyjson.Object
			if h != nil && h.Unit != nil {
				if u, err := h.Unit(uid); err == nil {
					unit = u
				}
			}
			if unit != nil {
				if inner, ok := unit.Value("unit").(*pyjson.Object); ok {
					unit = inner
				}
			}
			if unit == nil || unit.Len() == 0 {
				return nil, serr("context unit "+uid+" was not found", 404, "")
			}
			title := pyjson.Str(or(unit.Value("title"), uid))
			shownUID := pyjson.Str(or(unit.Value("uid"), uid))
			label = limit(shownUID+" · "+title, 160)
			body := pytext.Strip(strOr(or(unit.Value("body"), unit.Value("excerpt"))))
			content = body
			lines := []string{"### Project unit `" + shownUID + "`", "- title: " + title,
				"- type: " + pyjson.Str(or(unit.Value("type"), "note")), "- status: " + pyjson.Str(or(unit.Value("status"), "—"))}
			if content != "" {
				lines = append(lines, "", content)
			}
			text = strings.Join(lines, "\n")
			key = "unit:" + uid
		case "file", "textfile":
			kind = "file"
			rawPath := pytext.Strip(strOr(raw.Value("path")))
			if rawPath == "" {
				return nil, serr("a context file needs a path", 400, "")
			}
			target, rel, err := m.artifactTarget(s, rawPath)
			if err != nil {
				return nil, err
			}
			relPath = rel
			fi, err := os.Stat(target)
			if err != nil || !fi.Mode().IsRegular() {
				return nil, serr("context file not found: "+relPath, 404, "")
			}
			if fi.Size() > maxTextArtifact {
				return nil, serr("context file is too large to attach: "+relPath, 413, "")
			}
			blob, err := os.ReadFile(target)
			if err != nil {
				return nil, serr("cannot read context file: "+err.Error(), 400, "")
			}
			if bytes.IndexByte(blob, 0) >= 0 {
				return nil, serr("binary file; attach it as media instead", 400, "")
			}
			content = pyurl.DecodeReplace(blob)
			label = relPath
			text = "### File `" + relPath + "`\n\n```" + LanguageFor(filepath.Base(target)) + "\n" + content + "\n```"
			key = "file:" + relPath
		case "image_data":
			if s == nil {
				return nil, serr("images can be attached once the session has a workspace", 400, "")
			}
			rel, err := m.saveUpload(s, strOr(raw.Value("name")), strOr(raw.Value("data")))
			if err != nil {
				return nil, err
			}
			raw = pyjson.NewObject("kind", "media", "path", rel)
			fallthrough
		case "file_data":
			if pytext.Lower(strOr(raw.Value("kind"))) == "file_data" {
				if s == nil {
					return nil, serr("files can be attached once the session has a workspace", 400, "")
				}
				rel, err := m.saveFileUpload(s, strOr(raw.Value("name")), strOr(raw.Value("data")))
				if err != nil {
					return nil, err
				}
				raw = pyjson.NewObject("kind", "media", "path", rel)
			}
			fallthrough
		case "media", "image", "video", "audio":
			kind = "media"
			rawPath := pytext.Strip(strOr(raw.Value("path")))
			if rawPath == "" {
				return nil, serr("a context media attachment needs a path", 400, "")
			}
			target, rel, err := m.artifactTarget(s, rawPath)
			if err != nil {
				return nil, err
			}
			relPath = rel
			fi, err := os.Stat(target)
			if err != nil || !fi.Mode().IsRegular() {
				return nil, serr("context media not found: "+relPath, 404, "")
			}
			label = relPath
			mime := m.guess(filepath.Base(target))
			if mime == "" {
				mime = "application/octet-stream"
			}
			size := strconv.FormatInt(fi.Size(), 10)
			content = mime + ", " + size + " bytes"
			text = "### Media `" + relPath + "`\n- file: " + target + "\n- mime: " + mime + "\n- size: " + size + " bytes\n" +
				"- The person attached this file to the message. Open it before you answer: " +
				"read the file at the path above (an image: Claude Code Read, Codex view_image) and look at it."
			key = "media:" + relPath
		case "text", "snippet":
			kind = "text"
			content = pytext.Strip(strOr(raw.Value("text")))
			if content == "" {
				return nil, serr("a text snippet cannot be empty", 400, "")
			}
			first := ""
			if lines := pytext.SplitLines(content, false); len(lines) > 0 {
				first = limit(pytext.Strip(lines[0]), 60)
			}
			label = limit(pytext.Strip(strOr(raw.Value("label"))), 80)
			if label == "" {
				label = first
			}
			if label == "" {
				label = "Text snippet"
			}
			text = "### Snippet `" + label + "`\n\n```text\n" + content + "\n```"
			key = "text:" + limit(content, 120)
		default:
			return nil, serr("context kind must be unit, file, media, or text", 400, "")
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		total += utf8.RuneCountInString(text)
		if total > maxContextTotal {
			return nil, tooLong("the attached context", total)
		}
		entries = append(entries, pyjson.NewObject("id", "ctx-"+strconv.Itoa(len(entries)+1), "kind", kind,
			"label", label, "uid", uid, "path", relPath, "chars", int64(utf8.RuneCountInString(content)), "text", text))
	}
	return entries, nil
}

// ValidateContext is SessionManager.validate_context.
func (m *Manager) ValidateContext(h *Hooks, id string, attachments any) (*pyjson.Object, error) {
	s, err := m.Get(id)
	if err != nil {
		return nil, err
	}
	entries, err := m.contextEntries(h, s, attachments)
	if err != nil {
		return nil, err
	}
	items := make([]any, len(entries))
	for i, e := range entries {
		items[i] = contextPublic(e)
	}
	return pyjson.NewObject("session", s.ID, "items", items, "count", int64(len(entries))), nil
}

func renderContext(entries []*pyjson.Object) string {
	if len(entries) == 0 {
		return ""
	}
	parts := make([]string, len(entries))
	for i, e := range entries {
		parts[i] = strOr(e.Value("text"))
	}
	return "\n\n## Attached context\n\n" + strings.Join(parts, "\n\n")
}

func contextMarker(entries []*pyjson.Object) string {
	if len(entries) == 0 {
		return ""
	}
	labels := make([]string, len(entries))
	for i, e := range entries {
		labels[i] = pyjson.Str(or(e.Value("label"), e.Value("kind")))
	}
	return "\n\n_[context attached: " + strconv.Itoa(len(entries)) + " item(s) — " + strings.Join(labels, ", ") + "]_"
}

func composeMessage(text string, entries []*pyjson.Object) string {
	body := strings.Trim(text, "\r\n")
	if body == "" && len(entries) > 0 {
		body = "Use the attached context."
	}
	return body + renderContext(entries)
}

func findApprovalLocked(s *Session, requestID string) *pyjson.Object {
	for _, r := range objects(s.Meta.Value("approvals")) {
		if pyjson.Str(r.Value("id")) == requestID {
			return r
		}
	}
	return nil
}

func matchApprovalRuleLocked(s *Session, record *pyjson.Object) *pyjson.Object {
	kind := strOr(record.Value("kind"))
	tool := pytext.Lower(pytext.Strip(strOr(record.Value("tool"))))
	for _, rule := range objects(s.Meta.Value("approval_rules")) {
		if strOr(rule.Value("kind")) != kind {
			continue
		}
		if pytext.Lower(pytext.Strip(strOr(rule.Value("tool")))) == tool {
			return rule
		}
	}
	return nil
}

func approvalPolicyLocked(s *Session, record *pyjson.Object) (string, string, string) {
	mode := pyjson.Str(or(s.Meta.Value("access_mode"), "read_only"))
	kind := pyjson.Str(or(record.Value("kind"), "other"))
	label := permissionLabels[mode]
	if label == "" {
		label = mode
	}
	if mode == "full_access" {
		return "allow", "auto", "full-access mode auto-approves mutating actions"
	}
	if isReadOnlyMode(mode) {
		return "deny", "auto", label + " mode denies mutating actions"
	}
	if isApprovalMode(mode) {
		if mode == "accept_edits" && editKinds[kind] {
			return "allow", "auto", "accept-edits mode auto-approves file edits"
		}
		if matchApprovalRuleLocked(s, record) != nil {
			return "allow", "always", "matched an always-allow rule for this tool"
		}
	}
	return "", "", ""
}

func (m *Manager) deliverPermissionResponse(s *Session, record *pyjson.Object, decision, scope, message string) bool {
	m.mu.Lock()
	if decision == "" {
		decision = strOr(record.Value("decision"))
	}
	decision = pytext.Lower(decision)
	if scope == "" {
		scope = pyjson.Str(or(record.Value("scope"), "once"))
	}
	frame := BuildPermissionResponse(deepCopy(record).(*pyjson.Object), decision, scope, message)
	if record.Value("protocol") == codexAppProtocol { // a JSON-RPC answer (codex_app.go)
		frame = codexApprovalFrame(record, decision == "allow", scope)
	} else if record.Value("protocol") == antigravityACPProtocol { // a JSON-RPC answer (antigravity_acp.go)
		frame = antigravityACPApprovalFrame(record, decision == "allow", scope)
	}
	m.mu.Unlock()
	if (decision != "allow" && decision != "deny") || frame == nil {
		return false
	}
	return m.writeInput(s, string(pyjson.Dumps(frame)), false, nil) == nil
}

// observeNativeID is SessionManager.observe_native_id.
func (m *Manager) observeNativeID(s *Session, line string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if pyjson.Truthy(s.Meta.Value("native_session_id")) {
		return
	}
	if p := strOr(s.Meta.Value("platform")); p == "gemini" || p == PlatformAntigravity || p == "dsh" {
		return // kept by platform-specific observer (gemini.go, antigravity.go, dsh.go)
	}
	if found := NativeSessionIDFromLine(line); found != "" {
		s.Meta.Set("native_session_id", found)
		m.saveLocked(s)
	}
}

func pyrePattern(p string, flags int) func(string) (string, bool) {
	re := pyre.MustCompile(p, flags)
	return func(text string) (string, bool) {
		m, s, ok := reSearch(re, text)
		if !ok {
			return "", false
		}
		return reGroup(m, s, 1), true
	}
}

// NativeSessionIDFromLine is native_session_id_from_line.
func NativeSessionIDFromLine(line string) string {
	text := pytext.Strip(line)
	if id, ok := codexHeader(text); ok {
		return id
	}
	obj, ok := jsonLineObject(text)
	if !ok {
		return ""
	}
	etype := strOr(obj.Value("type"))
	candidate := ""
	if etype == "thread.started" {
		candidate = strOr(obj.Value("thread_id"))
	} else if etype == "system" || etype == "result" || obj.Has("session_id") {
		candidate = strOr(obj.Value("session_id"))
	}
	if candidate == "" && (etype == "session" || etype == "final") {
		candidate = strOr(obj.Value("sessionId"))
	}
	if candidate == "" && obj.Has("sessionID") {
		candidate = strOr(obj.Value("sessionID"))
	}
	if nativeIDRe.MatchString(candidate) {
		return candidate
	}
	return ""
}

// Resumable is SessionManager.resumable.
func (m *Manager) Resumable(s *Session) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return pyjson.Truthy(s.Meta.Value("native_session_id")) && contains(NativeResumePlatforms, strOr(s.Meta.Value("platform")))
}

// UpdateContext is SessionManager.update_context.
func (m *Manager) UpdateContext(id string, body *pyjson.Object) (*pyjson.Object, error) {
	s, err := m.Get(id)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	if body.Has("title") {
		if title := limit(pytext.Strip(strOr(body.Value("title"))), maxTitle); title != "" {
			s.Meta.Set("title", title)
		}
	}
	if body.Has("linked_units") {
		links := body.Value("linked_units")
		if str, ok := links.(string); ok {
			var parts []any
			for _, p := range strings.Split(str, ",") {
				parts = append(parts, pytext.Strip(p))
			}
			links = parts
		}
		list, ok := links.([]any)
		if !ok {
			m.mu.Unlock()
			return nil, serr("linked_units must be a list of node ids", 400, "")
		}
		out := []any{}
		for _, uid := range list {
			text := pytext.Strip(pyjson.Str(uid))
			probe := text
			if probe == "" {
				probe = "-"
			}
			if linkedUnit.MatchString(probe) {
				out = append(out, limit(text, 40))
			}
		}
		if len(out) > 20 {
			out = out[:20]
		}
		s.Meta.Set("linked_units", out)
	}
	if body.Has("shared") {
		b, ok := body.Value("shared").(bool)
		if !ok {
			m.mu.Unlock()
			return nil, serr("shared must be true or false", 400, "SESSION_SHARED_INVALID")
		}
		s.Meta.Set("shared", b)
	}
	m.saveLocked(s)
	m.mu.Unlock()
	m.notify(s, EventSessionUpdated)
	return m.Public(s, false), nil
}

// observeOutputLine is SessionManager.observe_output_line.
