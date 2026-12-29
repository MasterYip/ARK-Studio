// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package xmind

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func buildZip(t *testing.T, entries map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("create zip entry %s: %v", name, err)
		}
		if _, err := w.Write(body); err != nil {
			t.Fatalf("write zip entry %s: %v", name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("close zip: %v", err)
	}
	return buf.Bytes()
}

func TestParseValidWorkbookAndSanitization(t *testing.T) {
	content := `[
		{
			"id": "sh-1",
			"title": "Architecture",
			"theme": {"id": "theme-ark"},
			"rootTopic": {
				"id": "root-1",
				"title": "ARK XMind",
				"notes": {"plain": {"content": "Root note\nLine 2"}},
				"labels": ["mvp", " readonly "],
				"markers": [{"markerId": "priority-1"}],
				"href": "https://example.com/spec",
				"summaries": [{"id": "sum-1"}],
				"boundaries": [{"id": "bnd-1"}],
				"image": {"src": "xap:resources/demo.png"},
				"children": {
					"attached": [
						{
							"id": "c-1",
							"title": "Safe <script>alert(1)</script>",
							"href": "javascript:alert(1)",
							"branch": "folded",
							"children": {"attached": [{"id": "c-1-1", "title": "Leaf"}]}
						}
					],
					"detached": [
						{"id": "f-1", "title": "Floating note"}
					]
				}
			},
			"relationships": [{"id": "r-1", "title": "relates", "end1Id": "c-1", "end2Id": "f-1"}]
		},
		{
			"id": "sh-2",
			"title": "Roadmap",
			"theme": "classic",
			"rootTopic": {"id": "root-2", "title": "Phases"}
		}
	]`
	meta := `{"creator":{"name":"XMind","version":"2026"}}`
	raw := buildZip(t, map[string][]byte{
		"content.json":  []byte(content),
		"metadata.json": []byte(meta),
	})
	path := filepath.Join(t.TempDir(), "sample.xmind")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	before := sha256.Sum256(raw)

	wb, err := ParseFile(path)
	if err != nil {
		t.Fatalf("ParseFile failed: %v", err)
	}
	if wb.Format != "xmind-json" || wb.Creator != "XMind 2026" {
		t.Fatalf("unexpected header: %+v", wb)
	}
	if wb.Stats.Sheets != 2 || wb.Stats.Topics != 5 || wb.Stats.MaxDepth != 2 || wb.Stats.Relationships != 1 {
		t.Fatalf("unexpected stats: %+v", wb.Stats)
	}
	s0 := wb.Sheets[0]
	if s0.ThemeID != "theme-ark" || wb.Sheets[1].ThemeID != "classic" {
		t.Fatalf("unexpected themes: %q / %q", s0.ThemeID, wb.Sheets[1].ThemeID)
	}
	if s0.RootTopic.Href != "https://example.com/spec" {
		t.Fatalf("expected https href preserved, got %q", s0.RootTopic.Href)
	}
	if s0.RootTopic.Children[0].Href != "" {
		t.Fatalf("expected javascript href stripped, got %q", s0.RootTopic.Children[0].Href)
	}
	if !s0.RootTopic.Children[0].Folded {
		t.Fatalf("expected folded child preserved")
	}
	if len(s0.FloatingTopics) != 1 || s0.RootTopic.SummaryCount != 1 || s0.RootTopic.BoundaryCount != 1 || !s0.RootTopic.HasImage {
		t.Fatalf("expected metadata summaries preserved: %+v", s0.RootTopic)
	}
	if len(wb.Warnings) < 4 {
		t.Fatalf("expected phase-1 summary warnings, got %v", wb.Warnings)
	}

	afterBytes, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if sha256.Sum256(afterBytes) != before {
		t.Fatalf("input file was modified during read")
	}
}

func TestParseLegacyXMLAndCorrupt(t *testing.T) {
	legacy := buildZip(t, map[string][]byte{"content.xml": []byte("<xmap-content/>")})
	if _, err := ParseBytes(legacy); !IsCode(err, "XMIND_LEGACY_XML") {
		t.Fatalf("expected XMIND_LEGACY_XML, got %v", err)
	}
	missing := buildZip(t, map[string][]byte{"readme.txt": []byte("nope")})
	if _, err := ParseBytes(missing); !IsCode(err, "XMIND_INVALID_FORMAT") {
		t.Fatalf("expected XMIND_INVALID_FORMAT, got %v", err)
	}
	if _, err := ParseBytes([]byte("not a zip")); !IsCode(err, "XMIND_INVALID_ARCHIVE") {
		t.Fatalf("expected XMIND_INVALID_ARCHIVE, got %v", err)
	}
}

func TestParseSafetyLimits(t *testing.T) {
	// Path traversal and absolute paths.
	for _, bad := range []string{"../evil.txt", "/etc/passwd", `a\..\b`, `C:\win\a.txt`} {
		z := buildZip(t, map[string][]byte{bad: []byte("x"), "content.json": []byte(`[{"id":"s","rootTopic":{"id":"r","title":"t"}}]`)})
		if _, err := ParseBytes(z); !IsCode(err, "XMIND_UNSAFE_ARCHIVE") {
			t.Fatalf("expected XMIND_UNSAFE_ARCHIVE for %q, got %v", bad, err)
		}
	}

	// Symlink entry.
	var symBuf bytes.Buffer
	zw := zip.NewWriter(&symBuf)
	hdr := &zip.FileHeader{Name: "link"}
	hdr.SetMode(fs.ModeSymlink | 0o777)
	w, _ := zw.CreateHeader(hdr)
	_, _ = w.Write([]byte("/etc/passwd"))
	_ = zw.Close()
	if _, err := ParseBytes(symBuf.Bytes()); !IsCode(err, "XMIND_UNSAFE_ARCHIVE") {
		t.Fatalf("expected XMIND_UNSAFE_ARCHIVE for symlink, got %v", err)
	}

	// Compression ratio bomb (highly compressible 2 MiB zeros).
	bomb := buildZip(t, map[string][]byte{
		"content.json": []byte(`[{"id":"s","rootTopic":{"id":"r","title":"t"}}]`),
		"bomb.bin":     bytes.Repeat([]byte("A"), 2<<20),
	})
	if _, err := ParseBytes(bomb); !IsCode(err, "XMIND_LIMIT_EXCEEDED") {
		t.Fatalf("expected XMIND_LIMIT_EXCEEDED for zip bomb, got %v", err)
	}

	// Excessive depth (> MaxDepth).
	node := map[string]any{"id": "leaf", "title": "end"}
	for i := 0; i < MaxDepth+2; i++ {
		node = map[string]any{"id": fmt.Sprintf("n%d", i), "title": "x", "children": map[string]any{"attached": []any{node}}}
	}
	deepJSON, _ := json.Marshal([]map[string]any{{"id": "s", "title": "deep", "rootTopic": node}})
	deep := buildZip(t, map[string][]byte{"content.json": deepJSON})
	if _, err := ParseBytes(deep); !IsCode(err, "XMIND_LIMIT_EXCEEDED") {
		t.Fatalf("expected XMIND_LIMIT_EXCEEDED for deep tree, got %v", err)
	}

	// Excessive entry count.
	many := make(map[string][]byte, MaxEntries+2)
	for i := 0; i < MaxEntries+1; i++ {
		many[fmt.Sprintf("e/%d.txt", i)] = []byte("x")
	}
	many["content.json"] = []byte(`[{"id":"s","rootTopic":{"id":"r","title":"t"}}]`)
	if _, err := ParseBytes(buildZip(t, many)); !IsCode(err, "XMIND_LIMIT_EXCEEDED") {
		t.Fatalf("expected XMIND_LIMIT_EXCEEDED for too many entries, got %v", err)
	}

	// Non-regular file rejected.
	if _, err := ParseFile(t.TempDir()); !IsCode(err, "XMIND_UNSAFE_ARCHIVE") {
		t.Fatalf("expected XMIND_UNSAFE_ARCHIVE for dir, got %v", err)
	}

	// Verify ratio bomb check doesn't false-positive on normal JSON.
	normal := buildZip(t, map[string][]byte{"content.json": []byte(`[{"id":"s","title":"ok","rootTopic":{"id":"r","title":"` + strings.Repeat("hi ", 10) + `"}}]`)})
	if _, err := ParseBytes(normal); err != nil {
		t.Fatalf("expected normal small archive accepted, got %v", err)
	}
}
