// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
)

// Images and files pasted into a session composer, and "send now" for a
// queued message.

const (
	maxUploadBytes = 20 << 20
	sendNowWait    = 20 * time.Second
)

var (
	uploadNameRe = regexp.MustCompile(`[^A-Za-z0-9._-]+`)
	uploadSeq    atomic.Uint64
)

var blockedFileExts = map[string]bool{
	".exe": true, ".bat": true, ".cmd": true, ".com": true,
	".msi": true, ".scr": true, ".vbs": true, ".dll": true, ".ps1": true,
}

func (m *Manager) writeUploadBlob(s *Session, base, data string, imagesOnly bool) (string, error) {
	if i := strings.Index(data, ","); strings.HasPrefix(data, "data:") && i > 0 {
		data = data[i+1:]
	}
	if base64.StdEncoding.DecodedLen(len(data)) > maxUploadBytes+3 {
		return "", serr("the attachment is larger than "+strconv.Itoa(maxUploadBytes>>20)+" MB", 413, "UPLOAD_TOO_LARGE")
	}
	blob, err := base64.StdEncoding.DecodeString(strings.TrimSpace(data))
	if err != nil || len(blob) == 0 {
		return "", serr("the attachment data is not valid base64", 400, "")
	}
	if len(blob) > maxUploadBytes {
		return "", serr("the attachment is larger than "+strconv.Itoa(maxUploadBytes>>20)+" MB", 413, "UPLOAD_TOO_LARGE")
	}
	clean := uploadNameRe.ReplaceAllString(filepath.Base(pytext.Strip(base)), "-")
	clean = strings.Trim(clean, "-.")
	if clean == "" {
		if imagesOnly {
			clean = "image.png"
		} else {
			clean = "attachment.bin"
		}
	}
	ext := strings.ToLower(filepath.Ext(clean))
	if imagesOnly {
		if !map[string]bool{".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true, ".bmp": true, ".svg": true}[ext] {
			return "", serr("only images can be pasted (png, jpg, gif, webp, bmp, svg)", 400, "")
		}
	} else if blockedFileExts[ext] {
		return "", serr("executable file type is not allowed as an attachment: "+ext, 400, "")
	}
	dir := filepath.Join(s.Workspace(), "uploads")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", serr("cannot save the attachment: "+err.Error(), 500, "")
	}
	seq := uploadSeq.Add(1)
	rel := "uploads/" + time.Now().UTC().Format("20060102-150405") + "-" + strconv.FormatUint(seq, 10) + "-" + limit(clean, 80)
	if err := os.WriteFile(filepath.Join(s.Workspace(), filepath.FromSlash(rel)), blob, 0o644); err != nil {
		return "", serr("cannot save the attachment: "+err.Error(), 500, "")
	}
	return rel, nil
}

// saveUpload stores a pasted image (base64, optionally a data: URL) in the
// session workspace under uploads/ and returns its unique workspace path.
func (m *Manager) saveUpload(s *Session, name, data string) (string, error) {
	return m.writeUploadBlob(s, name, data, true)
}

// saveFileUpload stores a general attached file (base64 / data: URL) in the
// session workspace under uploads/ and returns its unique workspace path.
func (m *Manager) saveFileUpload(s *Session, name, data string) (string, error) {
	return m.writeUploadBlob(s, name, data, false)
}

// recordMedia notes the media sent with a message, so the transcript shows
// them with that turn.
func (m *Manager) recordMedia(s *Session, entries []*pyjson.Object) {
	if len(entries) == 0 {
		return
	}
	// The visible transcript shows attachment labels. Preserve the material
	// actually supplied on this turn for a later provider handoff.
	s.logMu.Lock()
	appendHandoffRecord(s, pyjson.NewObject("t", NowISO(), "context", renderContext(entries)))
	s.logMu.Unlock()
	var paths []any
	for _, e := range entries {
		if e.Value("kind") == "media" {
			paths = append(paths, e.Value("path"))
		}
	}
	if len(paths) > 0 {
		m.appendEvent(s, "stdout", string(pyjson.Dumps(paths)), "media")
	}
}

// SendSteerNow delivers a queued message at once.  A session that reads
// follow-up input gets it now; any other running turn is stopped and the
// message starts the next turn.  Other queued messages stay queued, in order.
func (m *Manager) SendSteerNow(h *Hooks, id, steerID, actor string) (*pyjson.Object, error) {
	s, err := m.Get(id)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	var item *pyjson.Object
	for _, e := range objects(s.Meta.Value("steer_queue")) {
		if strOr(e.Value("id")) == steerID {
			item = e
		}
	}
	if item == nil {
		m.mu.Unlock()
		return nil, serr("queued message not found", 404, "")
	}
	if item.Value("status") == "delivered" && (item.Value("confirm") == confirmNot || item.Value("confirm") == confirmUnknown) { // Resend (steer_confirm.go; unknown = legacy T-0800)
		m.mu.Unlock()
		if err := m.checkPreTurnBudget(s, actor, "send_now"); err != nil {
			return nil, err
		}
		return m.resendSteer(s, item)
	}
	if st := item.Value("status"); st != "queued" && st != "failed" { // failed: a retry
		m.mu.Unlock()
		return nil, serr("this message was already sent", 409, "")
	}
	item.Set("error", "")
	text := strOr(item.Value("text"))
	media := steerContextLocked(item)
	followup := pyjson.Truthy(s.Meta.Value("followup"))
	m.mu.Unlock()
	if err := m.checkPreTurnBudget(s, actor, "send_now"); err != nil {
		return nil, err
	}
	entries := m.steerEntries(s, media) // the images pasted with it
	text, _ = m.ConsumePendingNotes(s, text)
	display := text + contextMarker(entries)
	mode := "next_turn"
	if m.IsActive(s) && m.isCodexApp(s) {
		// A Codex app server: turn/steer into the running turn, or the next
		// turn when it waits (codex_app.go).
		got, err := m.codexAppSend(s, text, entries, display, item)
		if err != nil {
			return nil, serr("could not send the message: "+err.Error(), 409, "")
		}
		m.mu.Lock()
		out := m.publicLocked(s, true)
		m.mu.Unlock()
		return pyjson.NewObject("session", out, "steer", steerPublic(item), "mode", got), nil
	}
	if m.IsActive(s) && m.isAntigravityACP(s) {
		// An Antigravity ACP server: non-destructive mid-turn session/prompt
		// steer, or starts the next turn when waiting (antigravity_acp.go).
		got, err := m.antigravityACPSend(s, text, entries, display, item)
		if err != nil {
			return nil, serr("could not send the message: "+err.Error(), 409, "")
		}
		m.mu.Lock()
		out := m.publicLocked(s, true)
		m.mu.Unlock()
		return pyjson.NewObject("session", out, "steer", steerPublic(item), "mode", got), nil
	}
	if m.IsActive(s) && m.isDSHStream(s) {
		// A long-lived DSH stream process: non-destructive mid-turn steer,
		// or starts the next turn when waiting (dsh_stream.go).
		got, err := m.dshStreamSend(s, text, entries, display, item)
		if err != nil {
			return nil, serr("could not send the message: "+err.Error(), 409, "")
		}
		m.mu.Lock()
		out := m.publicLocked(s, true)
		m.mu.Unlock()
		return pyjson.NewObject("session", out, "steer", steerPublic(item), "mode", got), nil
	}
	if m.IsActive(s) && followup {
		// Into the running turn (marker and uptake for the person's steer) or as the next turn (steer_turn.go).
		if err := m.deliverSteerStdin(s, item, text, entries, display); err != nil {
			return nil, serr("could not send the message: "+err.Error(), 409, "")
		}
		m.mu.Lock()
		out := m.publicLocked(s, true)
		m.mu.Unlock()
		return pyjson.NewObject("session", out, "steer", steerPublic(item), "mode", "stdin"), nil
	}
	if m.IsActive(s) {
		mode = "interrupt"
		if _, err := m.RequestStop(id); err != nil {
			return nil, err
		}
		deadline := time.Now().Add(sendNowWait)
		for m.IsActive(s) && time.Now().Before(deadline) {
			time.Sleep(100 * time.Millisecond)
		}
		if m.IsActive(s) {
			return nil, serr("the running turn did not stop in time; the message stays queued", 409, "")
		}
	}
	m.mu.Lock()
	item.Set("status", "delivered").Set("delivered_at", NowISO()).Set("channel", "continue")
	m.saveLocked(s)
	m.mu.Unlock()
	out, err := m.ContinueSession(h, id, text, ContinueOptions{Actor: actor, KeepQueue: true, Context: steerMedia(entries)})
	if err != nil {
		m.mu.Lock()
		item.Set("status", "queued").Set("delivered_at", nil).Set("channel", "next_turn").Set("error", err.Error())
		m.saveLocked(s)
		m.mu.Unlock()
		return nil, err
	}
	return pyjson.NewObject("session", out, "steer", steerPublic(item), "mode", mode), nil
}

// attachMedia adds the media paths of a "media" log line to the last user
// turn (`images`).
func (b *transcriptBuilder) attachMedia(line string) {
	list, err := pyjson.Loads(line)
	paths, ok := list.([]any)
	if err != nil || !ok {
		return
	}
	for i := len(b.items) - 1; i >= 0; i-- {
		it := b.items[i]
		if it.Value("type") == "message" && it.Value("role") == "user" {
			prev, _ := it.Value("images").([]any)
			it.Set("images", append(append([]any{}, prev...), paths...))
			return
		}
	}
}
