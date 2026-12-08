// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"arkstudio/go/internal/compat/pyjson"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestForkAtSelectedMessageExcludesFuture(t *testing.T) {
	m := &Manager{}
	s := &Session{ID: "source", Folder: t.TempDir(), Meta: pyjson.NewObject("platform", "claude", "prompt", "original", "status", "stopped", "error", "terminal error")}
	if err := os.Mkdir(s.Workspace(), 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"first.png", "future.png"} {
		if err := os.WriteFile(filepath.Join(s.Workspace(), name), []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
	}
	m.appendEvent(s, "stdout", "first user", "input")
	m.recordMedia(s, []*pyjson.Object{pyjson.NewObject("kind", "media", "path", "first.png", "text", "first attachment")})
	// Claude puts a message and the following tool call into a single packet.
	m.appendEvent(s, "stdout", `{"type":"assistant","message":{"content":[{"type":"text","text":"checkpoint answer"},{"type":"tool_use","id":"late-tool","name":"Bash","input":{"command":"after-selected"}}]}}`, "")
	m.appendEvent(s, "stdout", "future question", "input")
	m.recordMedia(s, []*pyjson.Object{pyjson.NewObject("kind", "media", "path", "future.png", "text", "future attachment")})
	in := transcriptInputLocked(s)
	in.Forkable = true
	in.Error = "terminal error"
	data, _ := m.cachedTranscript(s, in, "")
	for _, it := range objects(data.Value("items")) {
		if it.Value("type") != "message" && it.Value("type") != "error" {
			continue
		}
		p, err := m.resolveForkPoint(s, strOr(it.Value("fork_at")))
		if err != nil {
			t.Fatal(err)
		}
		dest := t.TempDir()
		if err := os.Mkdir(filepath.Join(dest, "workspace"), 0700); err != nil {
			t.Fatal(err)
		}
		out, err := m.handoffAt(s, dest, p)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out, strOr(it.Value("text"))) {
			t.Fatalf("missing selected item %v", it.Value("text"))
		}
		switch it.Value("text") {
		case "original", "first user", "checkpoint answer":
			for _, future := range []string{"after-selected", "late-tool", "future question", "future.png", "future attachment", "terminal error"} {
				if strings.Contains(out, future) {
					t.Fatalf("cut at %v leaked %q", it.Value("text"), future)
				}
			}
			if it.Value("text") != "original" && !strings.Contains(out, "first.png") {
				t.Fatal("missing prior/selected attachment")
			}
		}
	}
	if _, err := m.resolveForkPoint(s, "m-1.deadbeef"); err == nil {
		t.Fatal("invalid message hash was accepted")
	}
}
