// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Non-intrusive Side Chat (旁白追问) and Zero-Wakeup Notes (零唤醒注记) routes
// for agent sessions (Go only; ids in GoOnlyRoutes):
//
//   GET    /api/agent-sessions/{id}/side-asks
//   POST   /api/agent-sessions/{id}/side-ask
//   DELETE /api/agent-sessions/{id}/side-asks
//   GET    /api/agent-sessions/{id}/notes
//   POST   /api/agent-sessions/{id}/notes
//   DELETE /api/agent-sessions/{id}/notes/{noteId}

import (
	"context"
	"strings"
	"unicode/utf8"

	"arkstudio/go/internal/chat"
	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/sessions"
)

var (
	reSessSideAsks   = pyRe(`^/api/agent-sessions/([^/]+)/side-asks$`, false)
	reSessSideAsk    = pyRe(`^/api/agent-sessions/([^/]+)/side-ask$`, false)
	reSessNotes      = pyRe(`^/api/agent-sessions/([^/]+)/notes$`, false)
	reSessNoteDelete = pyRe(`^/api/agent-sessions/([^/]+)/notes/([^/]+)$`, false)
)

var sessionSideAskNotesGoOnly = []PortedRoute{
	{`goonly:regex:^/api/agent-sessions/([^/]+)/side-asks$`, "GET,HEAD,DELETE"},
	{`goonly:regex:^/api/agent-sessions/([^/]+)/side-ask$`, "POST"},
	{`goonly:regex:^/api/agent-sessions/([^/]+)/notes$`, "GET,HEAD,POST"},
	{`goonly:regex:^/api/agent-sessions/([^/]+)/notes/([^/]+)$`, "DELETE"},
}

// sideAskCompleter is injectable in tests to avoid live network LLM calls.
var sideAskCompleter = chat.CompleteSideAsk

func isSessionSideAskOrNoteGetPath(path string) bool {
	return reSessSideAsks.MatchString(path) || reSessNotes.MatchString(path)
}

func isSessionSideAskOrNotePostPath(path string) bool {
	return reSessSideAsk.MatchString(path) || reSessNotes.MatchString(path)
}

func isSessionSideAskOrNoteDeletePath(path string) bool {
	return reSessSideAsks.MatchString(path) || reSessNoteDelete.MatchString(path)
}

func (c *reqCtx) sessionSideAskOrNoteGet(path string) error {
	if c.app.Sessions == nil {
		return apiErr(503, "Agent sessions are not available on this server.", "SESSIONS_UNAVAILABLE")
	}
	if m := reSessSideAsks.FindStringSubmatch(path); m != nil {
		id := m[1]
		if err := c.guardSessionAccess(id, "read"); err != nil {
			return err
		}
		items, err := c.app.Sessions.ListSideAsks(id)
		if err != nil {
			return err
		}
		cfg, _ := c.effectiveAssistant()
		configured := cfg != nil && strings.TrimSpace(pyjson.Str(cfg.Value("api_key"))) != ""
		model := ""
		if cfg != nil {
			model = pyjson.Str(cfg.Value("model"))
		}
		c.ok(pyjson.NewObject(
			"session_id", id,
			"items", sideAskRecordsJSON(items),
			"model_configured", configured,
			"model", model,
		))
		return nil
	}
	if m := reSessNotes.FindStringSubmatch(path); m != nil {
		id := m[1]
		if err := c.guardSessionAccess(id, "read"); err != nil {
			return err
		}
		notes, err := c.app.Sessions.ListNotes(id)
		if err != nil {
			return err
		}
		out := make([]any, 0, len(notes))
		for _, n := range notes {
			out = append(out, n)
		}
		c.ok(pyjson.NewObject("session_id", id, "notes", out, "count", int64(len(out))))
		return nil
	}
	return apiErr(404, "Unknown endpoint: "+path, "")
}

func (c *reqCtx) sessionSideAskOrNotePost(path string) error {
	if c.app.Sessions == nil {
		return apiErr(503, "Agent sessions are not available on this server.", "SESSIONS_UNAVAILABLE")
	}
	body := c.body
	if body == nil {
		body = pyjson.NewObject()
	}
	if m := reSessSideAsk.FindStringSubmatch(path); m != nil {
		id := m[1]
		if err := c.guardSessionAccess(id, "read"); err != nil {
			return err
		}
		question := strings.TrimSpace(pyjson.Str(body.Value("question")))
		if question == "" {
			return apiErr(400, "question is required.", "EMPTY_QUESTION")
		}
		if utf8.RuneCountInString(question) > 4000 {
			return apiErr(413, "question exceeds 4000 characters.", "QUESTION_TOO_LARGE")
		}
		cfg, cfgErr := c.effectiveAssistant()
		if cfgErr != nil || cfg == nil || strings.TrimSpace(pyjson.Str(cfg.Value("api_key"))) == "" {
			return apiErr(400, "Assistant model API key is not configured. Set it in Settings -> Assistant to use Side Chat.", "ASSISTANT_NOT_CONFIGURED")
		}
		snap, err := c.app.Sessions.SideAskSnapshot(id, 18000)
		if err != nil {
			return err
		}
		existing, _ := c.app.Sessions.ListSideAsks(id)
		history := make([]chat.SideAskTurn, 0, len(existing))
		for _, item := range existing {
			history = append(history, chat.SideAskTurn{Question: item.Question, Answer: item.Answer})
		}
		sysPrompt := sessions.SideAskSystemPrompt(snap.SnapshotText)
		answer, model, tokens, err := sideAskCompleter(c.ctx, sysPrompt, history, question, cfg, 1200, 45)
		if err != nil {
			if c.ctx.Err() == context.Canceled {
				return apiErr(499, "side-ask cancelled", "")
			}
			return apiErr(502, "Side Chat model call failed: "+err.Error(), "SIDE_ASK_FAILED")
		}
		rec, all, err := c.app.Sessions.AppendSideAsk(id, sessions.SideAskRecord{
			Author:          c.actor(),
			Question:        question,
			Answer:          answer,
			Model:           model,
			Tokens:          tokens,
			SessionStatus:   snap.Status,
			TranscriptItems: snap.TranscriptItems,
		})
		if err != nil {
			return err
		}
		c.ok(pyjson.NewObject(
			"session_id", id,
			"read_only", true,
			"entry", sideAskRecordJSON(rec),
			"items", sideAskRecordsJSON(all),
		))
		return nil
	}
	if m := reSessNotes.FindStringSubmatch(path); m != nil {
		id := m[1]
		if err := c.guardSessionAccess(id, "write"); err != nil {
			return err
		}
		text := strings.TrimSpace(pyjson.Str(body.Value("body")))
		if text == "" {
			return apiErr(400, "note body is required.", "EMPTY_NOTE")
		}
		if utf8.RuneCountInString(text) > 8000 {
			return apiErr(413, "note body exceeds 8000 characters.", "NOTE_TOO_LARGE")
		}
		noteObj, dup, err := c.app.Sessions.AppendNote(id, sessions.PendingNote{
			Author:         c.actor(),
			Kind:           strings.TrimSpace(pyjson.Str(body.Value("kind"))),
			Unit:           strings.TrimSpace(pyjson.Str(body.Value("unit"))),
			Body:           text,
			IdempotencyKey: strings.TrimSpace(pyjson.Str(body.Value("idempotency_key"))),
		})
		if err != nil {
			return err
		}
		notes, _ := c.app.Sessions.ListNotes(id)
		out := make([]any, 0, len(notes))
		for _, n := range notes {
			out = append(out, n)
		}
		c.ok(pyjson.NewObject(
			"session_id", id,
			"deduplicated", dup,
			"woken", false,
			"note", noteObj,
			"notes", out,
			"count", int64(len(out)),
		))
		return nil
	}
	return apiErr(404, "Unknown endpoint: "+path, "")
}

func (c *reqCtx) sessionSideAskOrNoteDelete(path string) error {
	if c.app.Sessions == nil {
		return apiErr(503, "Agent sessions are not available on this server.", "SESSIONS_UNAVAILABLE")
	}
	if m := reSessSideAsks.FindStringSubmatch(path); m != nil {
		id := m[1]
		if err := c.guardSessionAccess(id, "read"); err != nil {
			return err
		}
		if err := c.app.Sessions.ClearSideAsks(id); err != nil {
			return err
		}
		c.ok(pyjson.NewObject("session_id", id, "cleared", true, "items", []any{}))
		return nil
	}
	if m := reSessNoteDelete.FindStringSubmatch(path); m != nil {
		id, noteID := m[1], m[2]
		if err := c.guardSessionAccess(id, "write"); err != nil {
			return err
		}
		removed, err := c.app.Sessions.DeleteNote(id, noteID)
		if err != nil {
			return err
		}
		if !removed {
			return apiErr(404, "Pending note not found: "+noteID, "NOTE_NOT_FOUND")
		}
		notes, _ := c.app.Sessions.ListNotes(id)
		out := make([]any, 0, len(notes))
		for _, n := range notes {
			out = append(out, n)
		}
		c.ok(pyjson.NewObject("session_id", id, "deleted", noteID, "notes", out, "count", int64(len(out))))
		return nil
	}
	return apiErr(404, "Unknown endpoint: "+path, "")
}

func sideAskRecordJSON(r sessions.SideAskRecord) *pyjson.Object {
	return pyjson.NewObject(
		"id", r.ID,
		"at", r.At,
		"author", r.Author,
		"question", r.Question,
		"answer", r.Answer,
		"model", r.Model,
		"tokens", r.Tokens,
		"session_status", r.SessionStatus,
		"transcript_items", int64(r.TranscriptItems),
	)
}

func sideAskRecordsJSON(list []sessions.SideAskRecord) []any {
	out := make([]any, 0, len(list))
	for _, r := range list {
		out = append(out, sideAskRecordJSON(r))
	}
	return out
}
