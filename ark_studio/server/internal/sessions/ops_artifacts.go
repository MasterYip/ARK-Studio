// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

// Session logs, paged transcripts, workspace index, and artifact read/download helpers (split from ops.go).

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
	"arkstudio/go/internal/compat/pyurl"
	"arkstudio/go/internal/platform/pyerr"
)

func readLogLines(path string) ([]string, bool) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	text := strings.ReplaceAll(strings.ReplaceAll(pyurl.DecodeReplace(raw), "\r\n", "\n"), "\r", "\n")
	return pytext.SplitLines(text, false), true
}

// Logs is SessionManager.logs.
func (m *Manager) Logs(id, stream string, offset, lim int) (*pyjson.Object, error) {
	s, err := m.Get(id)
	if err != nil {
		return nil, err
	}
	if stream != "stdout" && stream != "stderr" {
		return nil, serr("stream must be stdout or stderr", 400, "")
	}
	path := filepath.Join(s.Folder, stream+".jsonl")
	entries := []any{}
	total := 0
	if fi, err := os.Stat(path); err == nil && fi.Mode().IsRegular() {
		s.logMu.Lock()
		lines, _ := readLogLines(path)
		s.logMu.Unlock()
		total = len(lines)
		offset = max(0, min(offset, total))
		lim = max(1, min(lim, maxLogLimit))
		end := min(offset+lim, total)
		for _, raw := range lines[offset:end] {
			if o, ok := parseObject(raw); ok {
				entries = append(entries, o)
			}
		}
	}
	return pyjson.NewObject("session", id, "stream", stream, "entries", entries,
		"offset", int64(offset+len(entries)), "total", int64(total), "status", m.Public(s, false).Value("status")), nil
}

func (m *Manager) allLogEntries(s *Session, stream string) []*pyjson.Object {
	path := filepath.Join(s.Folder, stream+".jsonl")
	if fi, err := os.Stat(path); err != nil || !fi.Mode().IsRegular() {
		return nil
	}
	s.logMu.Lock()
	lines, ok := readLogLines(path)
	s.logMu.Unlock()
	if !ok {
		return nil
	}
	if len(lines) > MaxSourceLines {
		lines = lines[len(lines)-MaxSourceLines:]
	}
	var out []*pyjson.Object
	for _, raw := range lines {
		if o, ok := parseObject(raw); ok {
			out = append(out, o)
		}
	}
	return out
}

// Transcript is SessionManager.transcript.
func (m *Manager) Transcript(id string) (*pyjson.Object, error) {
	return m.TranscriptPage(id, TranscriptOptions{})
}

// TranscriptPage is Transcript through the session's cached builder,
// shaped by `o` (a page of items, an unchanged marker, or one item).
func (m *Manager) TranscriptPage(id string, o TranscriptOptions) (*pyjson.Object, error) {
	s, err := m.Get(id)
	if err != nil {
		return nil, err
	}
	payload := m.Public(s, true)
	m.mu.Lock()
	platform := strOr(s.Meta.Value("platform"))
	m.mu.Unlock()
	cached, found := m.cachedTranscript(s, TranscriptInput{SessionID: s.ID, Status: pyjson.Str(payload.Value("status")),
		Prompt: strOr(payload.Value("prompt")), PromptAt: or(payload.Value("started_at"), payload.Value("created_at")),
		Error: strOr(payload.Value("error")), Platform: platform, Notice: strOr(payload.Value("notice")),
		Waiting: m.streamTurnState(s) == "waiting", Forkable: true}, o.Item)
	if o.Item != "" {
		return shapeTranscript(cached, found, o), nil
	}
	// The cached reply is shared: permission items and stats are copied
	// before they are updated.
	data := cached.Copy()
	data.Set("stats", objOr(cached.Value("stats")).Copy())
	list := make([]any, 0, len(objects(cached.Value("items"))))
	for _, it := range objects(cached.Value("items")) {
		if it.Value("type") == "permission" {
			it = it.Copy()
		}
		list = append(list, it)
	}
	data.Set("items", list)
	approvals := objOr(payload.Value("approvals"))
	recorded := map[string]*pyjson.Object{}
	for _, item := range objects(approvals.Value("items")) {
		recorded[pyjson.Str(item.Value("id"))] = item
	}
	items := objects(data.Value("items"))
	for _, item := range items {
		if item.Value("type") != "permission" {
			continue
		}
		record := recorded[strOr(item.Value("request_id"))]
		if record == nil {
			if !pyjson.Truthy(data.Value("active")) {
				item.Set("status", "expired")
			}
			continue
		}
		item.Set("status", or(record.Value("status"), item.Value("status")))
		item.Set("decision", or(record.Value("decision"), "")).Set("scope", or(record.Value("scope"), "")).
			Set("auto", pyjson.Truthy(record.Value("auto"))).Set("message", or(record.Value("message"), "")).
			Set("mode", or(record.Value("mode"), "")).Set("decided_at", record.Value("decided_at")).
			Set("decided_by", or(record.Value("decided_by"), ""))
		for _, key := range []string{"kind", "tool", "command", "path", "description"} {
			if v := record.Value(key); pyjson.Truthy(v) {
				item.Set(key, v)
			}
		}
	}
	pending := int64(0)
	for _, item := range items {
		if item.Value("type") == "permission" && item.Value("status") == "pending" {
			pending++
		}
	}
	data.Value("stats").(*pyjson.Object).Set("pending_permissions", pending)
	data.Set("approvals", approvals)
	data.Set("permission_mode", or(payload.Value("permission_mode"), payload.Value("access_mode")))
	data.Set("permission_label", or(payload.Value("permission_label"), payload.Value("access_label")))
	data.Set("permission_history", or(payload.Value("permission_history"), []any{}))
	data.Set("permission_modes", or(payload.Value("permission_modes"), []any{}))
	data.Set("supports_approval", pyjson.Truthy(approvals.Value("supported")))
	data.Set("turn", or(payload.Value("turn"), int64(1)))
	data.Set("signature", strings.Join([]string{pyjson.Str(data.Value("signature")), pyjson.Str(data.Value("permission_mode")),
		pyjson.Str(pending), permissionSignature(items)}, "|"))
	data.Set("counts", objOr(payload.Value("counts")))
	data.Set("raw_status", or(payload.Value("raw_status"), payload.Value("status")))
	if tp := payload.Value("throughput"); tp != nil {
		data.Set("throughput", tp)
	}
	return shapeTranscript(data, nil, o), nil
}

// WorkspaceIndex is SessionManager.workspace_index.
func (m *Manager) WorkspaceIndex(id string) (*pyjson.Object, error) {
	s, err := m.Get(id)
	if err != nil {
		return nil, err
	}
	index := IndexWorkspace(s.Workspace(), m.guess)
	out := pyjson.NewObject("session", s.ID)
	for _, k := range index.Keys() {
		out.Set(k, index.Value(k))
	}
	return out, nil
}

// artifactTarget is SessionManager._artifact_target.
func (m *Manager) artifactTarget(s *Session, rel string) (string, string, error) {
	raw := pytext.Strip(strings.ReplaceAll(rel, "\\", "/"))
	if strings.HasPrefix(raw, "/") || driveRe.MatchString(raw) {
		return "", "", serr("absolute paths are not allowed", 400, "")
	}
	var parts []string
	for _, p := range strings.Split(raw, "/") {
		if p == "" || p == "." {
			continue
		}
		if p == ".." {
			return "", "", serr("path traversal is not allowed", 400, "")
		}
		parts = append(parts, p)
	}
	root := resolvePath(s.Workspace())
	target := root
	if len(parts) > 0 {
		target = resolvePath(filepath.Join(append([]string{root}, parts...)...))
	}
	if target != root && !strings.HasPrefix(target, root+string(filepath.Separator)) {
		return "", "", serr("path is outside the session workspace", 403, "")
	}
	if isSymlink(target) {
		return "", "", serr("symlinks are not served", 400, "")
	}
	return target, strings.Join(parts, "/"), nil
}

// ListArtifacts is SessionManager.list_artifacts.
func (m *Manager) ListArtifacts(id, rel string) (*pyjson.Object, error) {
	s, err := m.Get(id)
	if err != nil {
		return nil, err
	}
	target, relPath, err := m.artifactTarget(s, rel)
	if err != nil {
		return nil, err
	}
	fi, err := os.Stat(target)
	if err != nil {
		return nil, serr("folder not found", 404, "")
	}
	if !fi.IsDir() {
		return nil, serr("not a folder", 400, "")
	}
	children, err := sortedChildren(target)
	if err != nil {
		return nil, serr("cannot list folder: "+err.Error(), 400, "")
	}
	entries := []any{}
	truncated := false
	for _, child := range children {
		if len(entries) >= maxArtifactEntries {
			truncated = true
			break
		}
		path := filepath.Join(target, child.Name())
		if isSymlink(path) {
			continue
		}
		st, err := os.Stat(path)
		if err != nil {
			continue
		}
		dir := st.IsDir()
		p := child.Name()
		if relPath != "" {
			p = relPath + "/" + child.Name()
		}
		kind, size, language := "file", st.Size(), LanguageFor(child.Name())
		if dir {
			kind, size, language = "dir", 0, ""
		}
		entries = append(entries, pyjson.NewObject("name", child.Name(), "path", p, "type", kind, "size", size,
			"mtime", isoMtime(st.ModTime()), "text", !dir && textSuffixes[pytext.Lower(pySuffix(child.Name()))],
			"language", language))
	}
	var parent any
	if relPath != "" {
		parts := strings.Split(relPath, "/")
		parent = strings.Join(parts[:len(parts)-1], "/")
	}
	return pyjson.NewObject("session", id, "path", relPath, "parent", parent, "entries", entries,
		"truncated", truncated, "count", int64(len(entries))), nil
}

// ReadArtifact is SessionManager.read_artifact.
func (m *Manager) ReadArtifact(id, rel string) (*pyjson.Object, error) {
	s, err := m.Get(id)
	if err != nil {
		return nil, err
	}
	target, relPath, err := m.artifactTarget(s, rel)
	if err != nil {
		return nil, err
	}
	fi, err := os.Stat(target)
	if err != nil || !fi.Mode().IsRegular() {
		return nil, serr("file not found", 404, "")
	}
	if fi.Size() > maxTextArtifact {
		return nil, serr("file is too large to preview; download it instead", 413, "")
	}
	raw, err := os.ReadFile(target)
	if err != nil {
		return nil, serr("cannot read file: "+err.Error(), 400, "")
	}
	if bytes.IndexByte(raw, 0) >= 0 {
		return nil, serr("binary file; download it instead", 415, "")
	}
	text := strings.TrimLeft(pyurl.DecodeReplace(raw), string(rune(0xFEFF)))
	lines := 0
	if text != "" {
		lines = len(pytext.SplitLines(text, false))
	}
	name := filepath.Base(target)
	mime := m.guess(name)
	if mime == "" {
		mime = "text/plain"
	}
	return pyjson.NewObject("session", id, "path", relPath, "name", name, "content", text, "size", fi.Size(),
		"mime", mime, "language", LanguageFor(name), "lines", int64(lines), "truncated", false), nil
}

// ArtifactDownload is SessionManager.artifact_download: (path, type, name).
func (m *Manager) ArtifactDownload(id, rel string) (string, string, string, error) {
	s, err := m.Get(id)
	if err != nil {
		return "", "", "", err
	}
	target, _, err := m.artifactTarget(s, rel)
	if err != nil {
		return "", "", "", err
	}
	fi, err := os.Stat(target)
	if err != nil || !fi.Mode().IsRegular() {
		return "", "", "", serr("file not found", 404, "")
	}
	if fi.Size() > maxDownload {
		return "", "", "", serr("file is too large to download", 413, "")
	}
	name := filepath.Base(target)
	ctype := m.guess(name)
	if ctype == "" {
		ctype = "application/octet-stream"
	}
	return target, ctype, name, nil
}

// ArtifactFile is SessionManager.artifact_file.
func (m *Manager) ArtifactFile(id, rel string) (string, error) {
	s, err := m.Get(id)
	if err != nil {
		return "", err
	}
	target, _, err := m.artifactTarget(s, rel)
	if err != nil {
		return "", err
	}
	if fi, err := os.Stat(target); err != nil || !fi.Mode().IsRegular() {
		return "", serr("file not found", 404, "")
	}
	return target, nil
}

// outputTail is SessionManager._output_tail.
//
// A log line that is valid JSON but not an object raises AttributeError in
// Python (entry.get), which reaches the caller as a 500; it is returned as
// an error here.
func (m *Manager) outputTail(s *Session, lim int) (string, error) {
	path := filepath.Join(s.Folder, "stdout.jsonl")
	if fi, err := os.Stat(path); err != nil || !fi.Mode().IsRegular() {
		return "", nil
	}
	lines, ok := readLogLines(path)
	if !ok {
		return "", nil
	}
	if len(lines) > 80 {
		lines = lines[len(lines)-80:]
	}
	var chunks []string
	size := 0
	for i := len(lines) - 1; i >= 0; i-- {
		v, err := pyjson.Loads(lines[i])
		if err != nil {
			continue
		}
		entry, ok := v.(*pyjson.Object)
		if !ok {
			return "", errors.New("'" + pyerr.TypeName(v) + "' object has no attribute 'get'")
		}
		if entry.Value("kind") == "input" {
			continue
		}
		line := pytext.RStrip(strOr(entry.Value("line")))
		if line == "" {
			continue
		}
		chunks = append(chunks, line)
		size += utf8.RuneCountInString(line) + 1
		if size >= lim {
			break
		}
	}
	for i, j := 0, len(chunks)-1; i < j; i, j = i+1, j-1 {
		chunks[i], chunks[j] = chunks[j], chunks[i]
	}
	text := []rune(strings.Join(chunks, "\n"))
	if len(text) > lim {
		text = text[len(text)-lim:]
	}
	return string(text), nil
}

// ContinueOptions are the optional overrides of continue_session (nil =
// None, i.e. keep the session's value).
