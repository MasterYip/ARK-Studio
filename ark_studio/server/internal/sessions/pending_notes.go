// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"fmt"
	"strings"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/rnd"
)

const (
	maxPendingNotes       = 30
	maxIdempotencyRecords = 100
)

// PendingNote is a zero-wakeup background note queued for a session.
// It does NOT trigger a new model turn or interrupt a running turn; instead it
// is silently prepended the next time the session is woken for real.
type PendingNote struct {
	ID             string
	At             string
	Author         string
	Kind           string
	Unit           string
	Body           string
	IdempotencyKey string
}

// CheckDeliveryIdempotency reports whether key was already accepted for session id.
func (m *Manager) CheckDeliveryIdempotency(id, key string) (*pyjson.Object, bool, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return nil, false, nil
	}
	s, err := m.Get(id)
	if err != nil {
		return nil, false, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, rec := range objects(s.Meta.Value("delivery_idempotency_keys")) {
		if strOr(rec.Value("key")) == key {
			return rec.Copy(), true, nil
		}
	}
	return nil, false, nil
}

// RecordDeliveryIdempotency persists a delivery idempotency key on session id.
func (m *Manager) RecordDeliveryIdempotency(id, key, mode, deliveryID string) error {
	key = strings.TrimSpace(key)
	if key == "" {
		return nil
	}
	s, err := m.Get(id)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.recordIdempotencyLocked(s, key, mode, deliveryID)
	m.saveLocked(s)
	return nil
}

func (m *Manager) recordIdempotencyLocked(s *Session, key, mode, deliveryID string) {
	if key == "" {
		return
	}
	list := objects(s.Meta.Value("delivery_idempotency_keys"))
	for _, rec := range list {
		if strOr(rec.Value("key")) == key {
			return
		}
	}
	rec := pyjson.NewObject(
		"key", key,
		"mode", mode,
		"delivery_id", deliveryID,
		"at", time.Now().UTC().Format(time.RFC3339),
	)
	out := make([]any, 0, len(list)+1)
	for _, e := range list {
		out = append(out, e)
	}
	out = append(out, rec)
	if len(out) > maxIdempotencyRecords {
		out = out[len(out)-maxIdempotencyRecords:]
	}
	s.Meta.Set("delivery_idempotency_keys", out)
}

// AppendNote stores a zero-wakeup note on session id. If idempotencyKey was
// already seen on this session, it returns (existing, true, nil) without duplicating.
func (m *Manager) AppendNote(id string, note PendingNote) (*pyjson.Object, bool, error) {
	note.Body = strings.TrimSpace(WithoutPastedTokens(note.Body))
	if note.Body == "" {
		return nil, false, serr("note body is required", 400, "")
	}
	s, err := m.Get(id)
	if err != nil {
		return nil, false, err
	}
	key := strings.TrimSpace(note.IdempotencyKey)

	m.mu.Lock()
	defer m.mu.Unlock()

	if key != "" {
		for _, existing := range objects(s.Meta.Value("pending_notes")) {
			if strOr(existing.Value("idempotency_key")) == key {
				return existing.Copy(), true, nil
			}
		}
		for _, rec := range objects(s.Meta.Value("delivery_idempotency_keys")) {
			if strOr(rec.Value("key")) == key {
				return rec.Copy(), true, nil
			}
		}
	}

	if note.ID == "" {
		note.ID = "note_" + rnd.Hex("sessions", 6)
	}
	if note.At == "" {
		note.At = time.Now().UTC().Format(time.RFC3339)
	}
	if note.Kind == "" {
		note.Kind = "note"
	}
	obj := pyjson.NewObject(
		"id", note.ID,
		"at", note.At,
		"author", note.Author,
		"kind", note.Kind,
		"unit", note.Unit,
		"body", note.Body,
	)
	if key != "" {
		obj.Set("idempotency_key", key)
	}

	list := objects(s.Meta.Value("pending_notes"))
	out := make([]any, 0, len(list)+1)
	for _, e := range list {
		out = append(out, e)
	}
	out = append(out, obj)
	if len(out) > maxPendingNotes {
		out = out[len(out)-maxPendingNotes:]
	}
	s.Meta.Set("pending_notes", out)
	if key != "" {
		m.recordIdempotencyLocked(s, key, "note", note.ID)
	}
	m.saveLocked(s)
	return obj.Copy(), false, nil
}

// ListNotes returns all currently unattached zero-wakeup notes for session id.
func (m *Manager) ListNotes(id string) ([]*pyjson.Object, error) {
	s, err := m.Get(id)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	list := objects(s.Meta.Value("pending_notes"))
	out := make([]*pyjson.Object, 0, len(list))
	for _, e := range list {
		out = append(out, e.Copy())
	}
	return out, nil
}

// DeleteNote removes one unattached note before it is delivered.
func (m *Manager) DeleteNote(id, noteID string) (bool, error) {
	s, err := m.Get(id)
	if err != nil {
		return false, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	list := objects(s.Meta.Value("pending_notes"))
	out := make([]any, 0, len(list))
	removed := false
	for _, e := range list {
		if strOr(e.Value("id")) == noteID {
			removed = true
			continue
		}
		out = append(out, e)
	}
	if !removed {
		return false, nil
	}
	s.Meta.Set("pending_notes", out)
	m.saveLocked(s)
	return true, nil
}

// ConsumePendingNotes drains any zero-wakeup notes queued on s and prepends
// them to text so they attach silently on the session's next real turn.
func (m *Manager) ConsumePendingNotes(s *Session, text string) (string, int) {
	if s == nil {
		return text, 0
	}
	m.mu.Lock()
	out, n := m.drainPendingNotesLocked(s, text)
	m.mu.Unlock()
	return out, n
}

func (m *Manager) drainPendingNotesLocked(s *Session, text string) (string, int) {
	if s == nil {
		return text, 0
	}
	list := objects(s.Meta.Value("pending_notes"))
	if len(list) == 0 {
		return text, 0
	}
	drained := make([]*pyjson.Object, 0, len(list))
	for _, e := range list {
		drained = append(drained, e.Copy())
	}
	s.Meta.Set("pending_notes", []any{})
	m.saveLocked(s)
	var b strings.Builder
	fmt.Fprintf(&b, "[ARK ATTACHED NOTES (%d) — queued without waking; consider alongside the message below]\n", len(drained))
	for i, n := range drained {
		header := fmt.Sprintf("%d. ", i+1)
		if at := strOr(n.Value("at")); at != "" {
			header += "(" + at + ") "
		}
		if author := strOr(n.Value("author")); author != "" {
			header += "from " + author + " "
		}
		if unit := strOr(n.Value("unit")); unit != "" {
			header += "[" + unit + "] "
		}
		b.WriteString(header)
		b.WriteString(strings.TrimSpace(strOr(n.Value("body"))))
		b.WriteByte('\n')
	}
	b.WriteString("[END ARK ATTACHED NOTES]\n\n")
	b.WriteString(text)
	return b.String(), len(drained)
}

func pendingNotesCountLocked(meta *pyjson.Object) int {
	return len(objects(meta.Value("pending_notes")))
}
