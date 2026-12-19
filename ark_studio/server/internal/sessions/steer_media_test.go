// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"strings"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

// The images pasted onto a message that waits in the queue reach the agent
// with the message: at the end of the turn, by "Send now", and when a
// stopped session continues with an image only.

const testPNG = "iVBORw0KGgoAAAANSUhEUgAAAAIAAAACCAYAAABytg0kAAAAFElEQVR4nGP8z8DwnwEKmBgYGBgAJAABBCBlDwAAAABJRU5ErkJggg=="

func steerImage() []any {
	return []any{pyjson.NewObject("kind", "image_data", "name", "shot.png", "data", testPNG)}
}

func lastUserTurn(t *testing.T, m *Manager, s *Session) *pyjson.Object {
	t.Helper()
	tr, err := m.Transcript(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	var found *pyjson.Object
	for _, x := range tr.Value("items").([]any) {
		it := x.(*pyjson.Object)
		if it.Value("type") == "message" && it.Value("role") == "user" {
			found = it
		}
	}
	if found == nil {
		t.Fatalf("no user turn: %s", pyjson.Dumps(tr))
	}
	return found
}

func TestClaudeStreamQueuedSteerKeepsImage(t *testing.T) {
	t.Parallel()
	m := streamManager(t)
	s, err := m.Start(nil, pyjson.NewObject("platform", "claude", "prompt", "hello"), "http://127.0.0.1:1", "eve")
	if err != nil {
		t.Fatal(err)
	}
	defer killSession(m, s)
	waitFor(t, "waiting", func() bool { return metaOf(m, s, "turn_state") == "waiting" })
	if _, err := m.Steer(nil, s.ID, "slow work", nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "slow turn", func() bool { return strings.Contains(logText(m, s), "echo: slow work") })

	// An image only while the turn runs with explicit Queue: it waits for the next turn.
	queued, err := m.SteerWithOptions(nil, s.ID, "", steerImage(), SteerOptions{Queue: true})
	if err != nil {
		t.Fatal(err)
	}
	if st := queued.Value("steer").(*pyjson.Object).Value("status"); st != "queued" {
		t.Fatalf("mid-turn: %v", st)
	}
	// The queue keeps where the image is, never its data.
	id := pyjson.Str(queued.Value("steer").(*pyjson.Object).Value("id"))
	m.mu.Lock()
	stored := ""
	for _, e := range objects(s.Meta.Value("steer_queue")) {
		if strOr(e.Value("id")) == id {
			stored = string(pyjson.Dumps(e.Value("context")))
		}
	}
	m.mu.Unlock()
	if !strings.Contains(stored, `"uploads/`) || strings.Contains(stored, testPNG) || strings.Contains(stored, "\"text\"") {
		t.Fatalf("queued context: %s", stored)
	}

	waitFor(t, "image turn", func() bool { return strings.Contains(logText(m, s), "echo: Use the attached context. (images: 1)") })
	text := logText(m, s)
	input := strings.Index(text, "› Use the attached context.")
	media := strings.Index(text, `["uploads/`)
	if input < 0 || media < input {
		t.Fatalf("the media follows its input line:\n%s", text)
	}
	turn := lastUserTurn(t, m, s)
	if !strings.Contains(strOr(turn.Value("text")), "Use the attached context.") || len(turn.Value("images").([]any)) != 1 {
		t.Fatalf("transcript user turn: %v", turn)
	}
}

func TestClaudeStreamSendNowKeepsImage(t *testing.T) {
	m := streamManager(t)
	s, err := m.Start(nil, pyjson.NewObject("platform", "claude", "prompt", "hello"), "http://127.0.0.1:1", "fay")
	if err != nil {
		t.Fatal(err)
	}
	defer killSession(m, s)
	waitFor(t, "waiting", func() bool { return metaOf(m, s, "turn_state") == "waiting" })
	if _, err := m.Steer(nil, s.ID, "slow work", nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "slow turn", func() bool { return strings.Contains(logText(m, s), "echo: slow work") })
	queued, err := m.SteerWithOptions(nil, s.ID, "", steerImage(), SteerOptions{Queue: true})
	if err != nil {
		t.Fatal(err)
	}
	res, err := m.SendSteerNow(nil, s.ID, pyjson.Str(queued.Value("steer").(*pyjson.Object).Value("id")), "fay")
	if err != nil || res.Value("mode") != "stdin" {
		t.Fatalf("send now: %v %v", res, err)
	}
	waitFor(t, "mid-turn image", func() bool {
		return strings.Contains(logText(m, s), "mid-turn: Use the attached context. (images: 1)")
	})
	turn := lastUserTurn(t, m, s)
	if len(turn.Value("images").([]any)) != 1 {
		t.Fatalf("transcript user turn: %v", turn)
	}
}

func TestContinueSessionImageOnlyRecordsMedia(t *testing.T) {
	m := streamManager(t)
	s, err := m.Start(nil, pyjson.NewObject("platform", "claude", "prompt", "hello"), "http://127.0.0.1:1", "gus")
	if err != nil {
		t.Fatal(err)
	}
	defer killSession(m, s)
	waitFor(t, "waiting", func() bool { return metaOf(m, s, "turn_state") == "waiting" })
	if _, err := m.RequestStop(s.ID); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "stopped", func() bool { return !m.IsActive(s) })
	if _, err := m.ContinueSession(nil, s.ID, "", ContinueOptions{Actor: "gus", Context: steerImage()}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "image turn", func() bool { return strings.Contains(logText(m, s), "(images: 1)") })
	text := logText(m, s)
	if !strings.Contains(text, "› Use the attached context.") || !strings.Contains(text, `["uploads/`) {
		t.Fatalf("the image-only turn is recorded:\n%s", text)
	}
	turn := lastUserTurn(t, m, s)
	if len(turn.Value("images").([]any)) != 1 {
		t.Fatalf("transcript user turn: %v", turn)
	}
}

func TestUpdateSteerKeepsContext(t *testing.T) {
	m := &Manager{sessions: map[string]*Session{}}
	id := "s_20261205120000abcdef"
	s := &Session{ID: id, Folder: t.TempDir(), m: m, Meta: pyjson.NewObject("id", id, "status", "running",
		"steer_queue", []any{pyjson.NewObject("id", "st_1", "text", "Use the attached context.", "status", "queued",
			"context", []any{pyjson.NewObject("kind", "media", "path", "uploads/a.png", "label", "uploads/a.png")})})}
	m.sessions[id] = s
	if _, err := m.UpdateSteer(id, "st_1", "look closer"); err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	item := objects(s.Meta.Value("steer_queue"))[0]
	ctx, _ := item.Value("context").([]any)
	m.mu.Unlock()
	if len(ctx) != 1 || objects(ctx)[0].Value("path") != "uploads/a.png" || item.Value("text") != "look closer" {
		t.Fatalf("editing keeps the image: %v", item)
	}
	// Clearing the text of an image-attached steer falls back to the image-only prompt.
	if _, err := m.UpdateSteer(id, "st_1", "   "); err != nil {
		t.Fatalf("clearing text with attached media should succeed: %v", err)
	}
	m.mu.Lock()
	clearedText := strOr(objects(s.Meta.Value("steer_queue"))[0].Value("text"))
	m.mu.Unlock()
	if clearedText != "Use the attached context." {
		t.Fatalf("cleared text = %q", clearedText)
	}
}

func TestCodexQueueLockedPreservesMediaContext(t *testing.T) {
	s := &Session{ID: "s_20261205120000fedcba", Folder: t.TempDir(), Meta: pyjson.NewObject("id", "s_20261205120000fedcba")}
	entries := []*pyjson.Object{
		pyjson.NewObject("kind", "media", "path", "uploads/1-shot.png", "label", "uploads/1-shot.png", "text", "base64-should-not-be-stored"),
	}
	item := codexQueueLocked(s, "", "deferred", entries...)
	if got := strOr(item.Value("text")); got != "Use the attached context." {
		t.Fatalf("queued text = %q", got)
	}
	ctx := steerContextLocked(item)
	if len(ctx) != 1 || strOr(objects(ctx)[0].Value("path")) != "uploads/1-shot.png" {
		t.Fatalf("queued context = %v", ctx)
	}
	if strings.Contains(string(pyjson.Dumps(ctx)), "base64-should-not-be-stored") {
		t.Fatalf("stored context leaked payload: %s", pyjson.Dumps(ctx))
	}
}

func TestSendSteerNowStoppedSessionKeepsImage(t *testing.T) {
	m := streamManager(t)
	s, err := m.Start(nil, pyjson.NewObject("platform", "claude", "prompt", "hello"), "http://127.0.0.1:1", "hal")
	if err != nil {
		t.Fatal(err)
	}
	defer killSession(m, s)
	waitFor(t, "waiting", func() bool { return metaOf(m, s, "turn_state") == "waiting" })
	if _, err := m.Steer(nil, s.ID, "slow work", nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "slow turn", func() bool { return strings.Contains(logText(m, s), "echo: slow work") })
	queued, err := m.SteerWithOptions(nil, s.ID, "", steerImage(), SteerOptions{Queue: true})
	if err != nil {
		t.Fatal(err)
	}
	killSession(m, s)
	steerID := pyjson.Str(queued.Value("steer").(*pyjson.Object).Value("id"))
	res, err := m.SendSteerNow(nil, s.ID, steerID, "hal")
	if err != nil || res.Value("mode") != "next_turn" {
		t.Fatalf("send now on stopped session: %v %v", res, err)
	}
	waitFor(t, "continued image turn", func() bool { return strings.Contains(logText(m, s), "(images: 1)") })
	turn := lastUserTurn(t, m, s)
	if len(turn.Value("images").([]any)) != 1 {
		t.Fatalf("transcript user turn after continue: %v", turn)
	}
}

func TestContinueSessionMergesQueuedSteerMedia(t *testing.T) {
	m := streamManager(t)
	s, err := m.Start(nil, pyjson.NewObject("platform", "claude", "prompt", "hello"), "http://127.0.0.1:1", "ivy")
	if err != nil {
		t.Fatal(err)
	}
	defer killSession(m, s)
	waitFor(t, "waiting", func() bool { return metaOf(m, s, "turn_state") == "waiting" })
	if _, err := m.Steer(nil, s.ID, "slow work", nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "slow turn", func() bool { return strings.Contains(logText(m, s), "echo: slow work") })
	if _, err := m.SteerWithOptions(nil, s.ID, "first queued", steerImage(), SteerOptions{Queue: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.SteerWithOptions(nil, s.ID, "second queued", steerImage(), SteerOptions{Queue: true}); err != nil {
		t.Fatal(err)
	}
	killSession(m, s)
	if _, err := m.ContinueSession(nil, s.ID, "resume now", ContinueOptions{Actor: "ivy"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "merged 2 images", func() bool { return strings.Contains(logText(m, s), "(images: 2)") })
	turn := lastUserTurn(t, m, s)
	if got := len(turn.Value("images").([]any)); got != 2 {
		t.Fatalf("expected 2 merged images, got %d: %v", got, turn)
	}
}
