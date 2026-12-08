// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"arkstudio/go/internal/compat/pyjson"
)

func TestHandoffPreservesBoundaryToolsAndAncestors(t *testing.T) {
	m := &Manager{}
	newSession := func(id string) *Session {
		s := &Session{ID: id, Folder: t.TempDir(), Meta: pyjson.NewObject("prompt", "original intake", "platform", "claude", "read_token", "original-private-token")}
		if err := os.Mkdir(s.Workspace(), 0700); err != nil {
			t.Fatal(err)
		}
		return s
	}
	parent, child, grandchild := newSession("parent"), newSession("child"), newSession("grandchild")
	toolResult := "old-tool-response " + strings.Repeat("审批", 8000) + " command-result-end"
	m.appendEvent(parent, "stdout", toolResult, "tool")
	m.appendEvent(parent, "stderr", "original-private-token error-tail", "")
	m.recordMedia(parent, []*pyjson.Object{pyjson.NewObject("kind", "text", "text", "attached text body")})
	if err := os.WriteFile(filepath.Join(parent.Workspace(), "photo.png"), []byte("image bytes"), 0600); err != nil {
		t.Fatal(err)
	}
	m.recordMedia(parent, []*pyjson.Object{pyjson.NewObject("kind", "media", "path", "photo.png")})
	seed, err := m.handoffContext(parent, child.Folder)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(seed, "next_offset") || strings.Contains(seed, toolResult) {
		t.Fatal("long histories must be paged")
	}
	m.appendEvent(parent, "stdout", "after-fork", "input")
	children, err := m.handoffContext(child, grandchild.Folder)
	if err != nil || !strings.Contains(children, "next_offset") {
		t.Fatal(err)
	}
	attachment, err := os.ReadFile(filepath.Join(grandchild.Workspace(), "ARK-fork-media", "parent", "photo.png"))
	if err != nil || string(attachment) != "image bytes" {
		t.Fatal("missing inherited attachment", err)
	}
	var content strings.Builder
	for offset := int64(0); ; {
		page, err := HandoffPage(grandchild, "fork", offset)
		if err != nil {
			t.Fatal(err)
		}
		piece := strOr(page.Value("text"))
		if !utf8.ValidString(piece) {
			t.Fatal("page split a rune")
		}
		content.WriteString(piece)
		if page.Value("done") == true {
			break
		}
		offset = intOr(page.Value("next_offset"), 0)
	}
	for _, want := range []string{"original intake", toolResult, "error-tail", "attached text body"} {
		if !strings.Contains(content.String(), want) {
			t.Fatalf("snapshot missing %s", cutMarked(want, 30))
		}
	}
	for _, excluded := range []string{"after-fork", "original-private-token"} {
		if strings.Contains(content.String(), excluded) {
			t.Fatal("unexpected data", excluded)
		}
	}
	if _, err := HandoffPage(parent, "fork", 0); err == nil {
		t.Fatal("parent could read child's private snapshot")
	}
	if _, err := HandoffPage(child, "../meta.json", 0); err == nil {
		t.Fatal("accepted invalid snapshot name")
	}
	locals, err := filepath.Glob(filepath.Join(grandchild.Workspace(), "ARK-history-*.txt"))
	if err != nil || len(locals) != 1 {
		t.Fatal(locals, err)
	}
	b, err := os.ReadFile(locals[0])
	if err != nil || string(b) != content.String() {
		t.Fatal("workspace file differs from paged snapshot", err)
	}
}
