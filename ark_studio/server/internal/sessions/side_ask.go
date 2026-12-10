// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/rnd"
)

const (
	sideAskFileName    = "side_asks.json"
	maxSideAskEntries  = 50
	defaultSideMaxChar = 18000
)

var sideAskFileMu sync.Mutex

// SideAskRecord is one persisted read-only Q&A exchange in a session's Side Chat.
// It is stored in side_asks.json completely separate from stdout.jsonl and meta.json
// so asking a side question never mutates the main session context or CLI process.
type SideAskRecord struct {
	ID              string `json:"id"`
	At              string `json:"at"`
	Author          string `json:"author,omitempty"`
	Question        string `json:"question"`
	Answer          string `json:"answer"`
	Model           string `json:"model,omitempty"`
	Tokens          int64  `json:"tokens,omitempty"`
	SessionStatus   string `json:"session_status,omitempty"`
	TranscriptItems int    `json:"transcript_items,omitempty"`
}

// SideAskSnapshotResult carries a read-only summary of a session's current state
// and recent transcript items for answering Side Chat questions without tools.
type SideAskSnapshotResult struct {
	SessionID       string
	Title           string
	Platform        string
	Status          string
	TranscriptItems int
	SnapshotText    string
}

// SideAskCount returns how many persisted side-ask records a session has.
func (m *Manager) SideAskCount(s *Session) int {
	if s == nil {
		return 0
	}
	items := readSideAsksFile(filepath.Join(s.Folder, sideAskFileName))
	return len(items)
}

// ListSideAsks returns the persisted Side Chat Q&A entries for a session.
func (m *Manager) ListSideAsks(id string) ([]SideAskRecord, error) {
	s, err := m.Get(id)
	if err != nil {
		return nil, err
	}
	return readSideAsksFile(filepath.Join(s.Folder, sideAskFileName)), nil
}

// AppendSideAsk persists a new Side Chat entry without touching main session state.
func (m *Manager) AppendSideAsk(id string, rec SideAskRecord) (SideAskRecord, []SideAskRecord, error) {
	s, err := m.Get(id)
	if err != nil {
		return rec, nil, err
	}
	if rec.ID == "" {
		rec.ID = "sa_" + rnd.Hex("sessions", 6)
	}
	if rec.At == "" {
		rec.At = time.Now().UTC().Format(time.RFC3339)
	}
	path := filepath.Join(s.Folder, sideAskFileName)
	sideAskFileMu.Lock()
	defer sideAskFileMu.Unlock()
	items := readSideAsksUnlocked(path)
	items = append(items, rec)
	if len(items) > maxSideAskEntries {
		items = items[len(items)-maxSideAskEntries:]
	}
	if err := writeSideAsksUnlocked(path, items); err != nil {
		return rec, nil, err
	}
	return rec, items, nil
}

// ClearSideAsks removes a session's Side Chat history without affecting the main session.
func (m *Manager) ClearSideAsks(id string) error {
	s, err := m.Get(id)
	if err != nil {
		return err
	}
	path := filepath.Join(s.Folder, sideAskFileName)
	sideAskFileMu.Lock()
	defer sideAskFileMu.Unlock()
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// SideAskSnapshot builds a bounded, read-only text snapshot of a session's
// metadata and latest transcript items for non-intrusive Side Chat Q&A.
func (m *Manager) SideAskSnapshot(id string, maxChars int) (*SideAskSnapshotResult, error) {
	if maxChars <= 0 {
		maxChars = defaultSideMaxChar
	}
	s, err := m.Get(id)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	title := strOr(s.Meta.Value("title"))
	platform := strOr(s.Meta.Value("platform"))
	model := strOr(s.Meta.Value("model"))
	cwd := strOr(s.Meta.Value("cwd"))
	taskRef := strOr(s.Meta.Value("task_ref"))
	errMsg := strOr(s.Meta.Value("error"))
	status, _ := m.displayStatus(s.Meta)
	turn := intOr(s.Meta.Value("turn"), 1)
	m.mu.Unlock()

	page, err := m.TranscriptPage(id, TranscriptOptions{Tail: 40})
	if err != nil {
		page = pyjson.NewObject("items", []any{})
	}
	rawItems, _ := page.Value("items").([]any)

	var b strings.Builder
	fmt.Fprintf(&b, "Session ID: %s\n", id)
	if title != "" {
		fmt.Fprintf(&b, "Title: %s\n", title)
	}
	fmt.Fprintf(&b, "Platform: %s | Model: %s | Status: %s | Turn: %d\n", platform, model, status, turn)
	if cwd != "" {
		fmt.Fprintf(&b, "Working Directory: %s\n", cwd)
	}
	if taskRef != "" {
		fmt.Fprintf(&b, "Task Ref: %s\n", taskRef)
	}
	if errMsg != "" {
		fmt.Fprintf(&b, "Last Error: %s\n", errMsg)
	}
	b.WriteString("\n--- Latest Transcript Snapshot (read-only) ---\n")

	lines := make([]string, 0, len(rawItems))
	for _, raw := range rawItems {
		item, ok := raw.(*pyjson.Object)
		if !ok {
			continue
		}
		if line := formatSideAskItem(item); line != "" {
			lines = append(lines, line)
		}
	}
	// Keep as many trailing items as fit within maxChars.
	budget := maxChars - b.Len()
	if budget < 1000 {
		budget = 1000
	}
	var kept []string
	used := 0
	for i := len(lines) - 1; i >= 0; i-- {
		seg := lines[i]
		if len(seg) > 2000 {
			seg = seg[:2000] + "... [truncated]"
		}
		if used+len(seg)+1 > budget && len(kept) > 0 {
			break
		}
		kept = append(kept, seg)
		used += len(seg) + 1
	}
	// Reverse back to chronological order.
	for i, j := 0, len(kept)-1; i < j; i, j = i+1, j-1 {
		kept[i], kept[j] = kept[j], kept[i]
	}
	if len(kept) == 0 {
		b.WriteString("(No transcript messages recorded yet.)\n")
	} else {
		for _, seg := range kept {
			b.WriteString(seg)
			b.WriteByte('\n')
		}
	}

	return &SideAskSnapshotResult{
		SessionID:       id,
		Title:           title,
		Platform:        platform,
		Status:          status,
		TranscriptItems: len(rawItems),
		SnapshotText:    b.String(),
	}, nil
}

// SideAskSystemPrompt constructs the strict read-only side-chat system prompt
// modeled after DS-Bot's side.js / btw.js: never claim actions or tool execution.
func SideAskSystemPrompt(snapshot string) string {
	return "You are ARK Studio's read-only Side Chat assistant (旁白追问助手).\n" +
		"The user is inspecting a live or completed agent session and wants quick answers based ONLY on the read-only session snapshot below.\n" +
		"Strict rules:\n" +
		"1. You have NO tools and CANNOT run commands, edit files, or message/interrupt the running agent.\n" +
		"2. NEVER claim to have executed a command, modified a file, or changed the session state.\n" +
		"3. Answer directly, concisely, and accurately in the same language the user asks in, citing specific files, commands, errors, or tool calls seen in the snapshot.\n" +
		"4. If the snapshot does not contain the answer, clearly state what is missing instead of guessing.\n\n" +
		snapshot
}

func formatSideAskItem(item *pyjson.Object) string {
	kind := strings.ToLower(strings.TrimSpace(strOr(item.Value("kind"))))
	if kind == "" {
		kind = strings.ToLower(strings.TrimSpace(strOr(item.Value("type"))))
	}
	role := strings.ToLower(strings.TrimSpace(strOr(item.Value("role"))))
	text := strings.TrimSpace(strOr(item.Value("text")))
	if text == "" {
		text = strings.TrimSpace(strOr(item.Value("content")))
	}
	if text == "" {
		text = strings.TrimSpace(strOr(item.Value("summary")))
	}
	switch {
	case kind == "tool" || kind == "tool_call" || kind == "tool_use" || strOr(item.Value("tool")) != "":
		name := strOr(item.Value("tool"))
		if name == "" {
			name = strOr(item.Value("name"))
		}
		if name == "" {
			name = "tool"
		}
		input := strings.TrimSpace(strOr(item.Value("input")))
		if input == "" {
			input = strings.TrimSpace(strOr(item.Value("command")))
		}
		out := strings.TrimSpace(strOr(item.Value("output")))
		if out == "" {
			out = text
		}
		if len(input) > 300 {
			input = input[:300] + "..."
		}
		if len(out) > 400 {
			out = out[:400] + "..."
		}
		return fmt.Sprintf("[TOOL %s] in=%s | out=%s", name, input, out)
	case role == "user" || kind == "user":
		if text == "" {
			return ""
		}
		return "[USER] " + text
	case role == "assistant" || kind == "assistant" || kind == "message" || kind == "text":
		if text == "" {
			return ""
		}
		return "[ASSISTANT] " + text
	case kind == "error":
		if text == "" {
			return ""
		}
		return "[ERROR] " + text
	default:
		if text == "" {
			return ""
		}
		tag := kind
		if tag == "" {
			tag = role
		}
		if tag == "" {
			tag = "event"
		}
		return "[" + strings.ToUpper(tag) + "] " + text
	}
}

func readSideAsksFile(path string) []SideAskRecord {
	sideAskFileMu.Lock()
	defer sideAskFileMu.Unlock()
	return readSideAsksUnlocked(path)
}

func readSideAsksUnlocked(path string) []SideAskRecord {
	raw, err := os.ReadFile(path)
	if err != nil {
		return []SideAskRecord{}
	}
	var out []SideAskRecord
	if err := json.Unmarshal(raw, &out); err != nil {
		return []SideAskRecord{}
	}
	return out
}

func writeSideAsksUnlocked(path string, items []SideAskRecord) error {
	data, err := json.MarshalIndent(items, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
