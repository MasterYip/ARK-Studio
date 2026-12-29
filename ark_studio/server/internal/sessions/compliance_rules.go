// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"path/filepath"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
	"arkstudio/go/internal/compat/pyurl"
)

const maxEditedCodeFiles = 5

var codeEditToolNames = map[string]bool{
	"edit":               true,
	"write":              true,
	"multiedit":          true,
	"notebookedit":       true,
	"edit_file":          true,
	"write_file":         true,
	"replace_in_file":    true,
	"apply_patch":        true,
	"str_replace_editor": true,
	"str_replace":        true,
	"patch_file":         true,
	"create_file":        true,
}

var nonCodeExts = map[string]bool{
	".md":       true,
	".markdown": true,
	".txt":      true,
	".rst":      true,
	".log":      true,
}

var codeEditPathKeys = []string{"file_path", "path", "TargetFile", "AbsolutePath", "filepath", "file"}

func isLikelySourcePath(p string) bool {
	p = strings.TrimSpace(p)
	if p == "" {
		return false
	}
	norm := strings.ToLower(strings.ReplaceAll(p, "\\", "/"))
	for _, skip := range []string{"/ark-tasks/", "/docs/", "/artifacts/", "/.git/"} {
		if strings.Contains(norm, skip) {
			return false
		}
	}
	if strings.HasPrefix(norm, "ark-tasks/") || strings.HasPrefix(norm, "docs/") || strings.HasPrefix(norm, "artifacts/") {
		return false
	}
	base := strings.ToLower(filepath.Base(norm))
	if strings.HasPrefix(base, "readme") || strings.HasPrefix(base, "changelog") {
		return false
	}
	ext := strings.ToLower(filepath.Ext(norm))
	if nonCodeExts[ext] {
		return false
	}
	return true
}

func extractToolPath(args any) string {
	switch v := args.(type) {
	case *pyjson.Object:
		for _, k := range codeEditPathKeys {
			if s := strings.TrimSpace(strOr(v.Value(k))); s != "" {
				return s
			}
		}
	case string:
		if obj, ok := parseObject(v); ok {
			return extractToolPath(obj)
		}
	}
	return ""
}

func isCodeEditToolName(name string) bool {
	n := strings.ToLower(strings.TrimSpace(name))
	if codeEditToolNames[n] {
		return true
	}
	// Match namespaced tools such as "default_api:edit_file" or "functions.apply_patch".
	if idx := strings.LastIndexAny(n, ":./"); idx >= 0 && idx+1 < len(n) {
		return codeEditToolNames[n[idx+1:]]
	}
	return false
}

// DetectTurnCodeEdits scans the current (latest) main-turn slice of stdout.jsonl
// and returns up to maxEditedCodeFiles unique source-code paths modified by
// edit/write tool calls. Docs, markdown, and task-artifact directories are
// ignored so plan drafts do not trigger false-positive edit_without_approval
// warnings (T-1141 Wave 2).
func DetectTurnCodeEdits(s *Session) []string {
	if s == nil || s.Folder == "" {
		return nil
	}
	path := filepath.Join(s.Folder, "stdout.jsonl")
	s.logMu.Lock()
	raw := readTail(path, waitTailBytes)
	s.logMu.Unlock()
	if len(raw) == 0 {
		return nil
	}
	return detectTurnCodeEditsFromText(pyurl.DecodeReplace(raw))
}

func detectTurnCodeEditsFromText(text string) []string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	var edits []string
	seen := map[string]bool{}
	reset := func() {
		edits = nil
		seen = map[string]bool{}
	}
	record := func(toolName string, args any) {
		if !isCodeEditToolName(toolName) {
			return
		}
		p := extractToolPath(args)
		if p == "" {
			if strings.Contains(strings.ToLower(toolName), "patch") {
				p = "<patch>"
			} else {
				return
			}
		} else if !isLikelySourcePath(p) {
			return
		}
		if seen[p] || len(edits) >= maxEditedCodeFiles {
			return
		}
		seen[p] = true
		edits = append(edits, p)
	}
	inspectEvents := func(events []*pyjson.Object) {
		for _, ev := range events {
			if ev.Value("event") == "message" && ev.Value("role") == "user" {
				reset()
				continue
			}
			evType := strOr(ev.Value("event"))
			if evType == "tool" || evType == "tool_call" || evType == "tool_use" {
				name := strOr(ev.Value("name"))
				if name == "" {
					name = strOr(ev.Value("tool"))
				}
				args := ev.Value("input")
				if args == nil {
					args = ev.Value("args")
				}
				if args == nil {
					args = ev.Value("parameters")
				}
				record(name, args)
			}
		}
	}
	for _, row := range pytext.SplitLines(text, false) {
		entry, ok := parseObject(row)
		if !ok {
			continue
		}
		kind := strOr(entry.Value("kind"))
		line := strOr(entry.Value("line"))
		if kind == "input" || strings.HasPrefix(line, "› ") {
			reset()
			continue
		}
		if strings.Contains(line, `"parent_tool_use_id":"`) || strings.Contains(line, `"parent_tool_use_id": "`) {
			continue
		}
		if obj, ok := jsonLineObject(line); ok {
			// Claude assistant message with tool_use blocks
			if strOr(obj.Value("type")) == "assistant" {
				if msg, ok := obj.Value("message").(*pyjson.Object); ok {
					if content, ok := msg.Value("content").([]any); ok {
						for _, blk := range content {
							bo, ok := blk.(*pyjson.Object)
							if ok && strOr(bo.Value("type")) == "tool_use" {
								record(strOr(bo.Value("name")), bo.Value("input"))
							}
						}
					}
				}
				continue
			}
			// Gemini / OpenCode tool_use
			if strOr(obj.Value("type")) == "tool_use" {
				if name := strOr(obj.Value("tool_name")); name != "" {
					record(name, obj.Value("parameters"))
					continue
				}
				if part, ok := obj.Value("part").(*pyjson.Object); ok {
					args := part.Value("input")
					if state, ok := part.Value("state").(*pyjson.Object); ok && state.Value("input") != nil {
						args = state.Value("input")
					}
					record(strOr(part.Value("tool")), args)
					continue
				}
				record(strOr(obj.Value("name")), obj.Value("input"))
				continue
			}
			// Codex file_change / function_call
			if item, ok := obj.Value("item").(*pyjson.Object); ok && strOr(item.Value("type")) == "file_change" {
				if changes, ok := item.Value("changes").([]any); ok {
					for _, ch := range changes {
						if co, ok := ch.(*pyjson.Object); ok {
							record("edit_file", co)
						}
					}
				} else {
					record("edit_file", item)
				}
				continue
			}
			inspectEvents(eventsFromLine(line))
			continue
		}
		if strings.HasPrefix(strings.TrimSpace(line), arkEventPrefix) {
			inspectEvents(eventsFromLine(line))
		}
	}
	return edits
}
