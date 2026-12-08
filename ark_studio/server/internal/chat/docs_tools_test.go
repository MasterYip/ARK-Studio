// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package chat

import (
	"context"
	"strings"
	"testing"
	"unicode/utf8"

	"arkstudio/go/internal/agentdocs"
	"arkstudio/go/internal/compat/pyjson"
)

func loadTestDocs(t *testing.T) *agentdocs.Set {
	t.Helper()
	set := agentdocs.Locate("")
	if set == nil || len(set.Docs) == 0 {
		t.Fatalf("expected repo docs to load via agentdocs.Locate(\"\"), got %v", set)
	}
	return set
}

func TestSearchArkDocsEnglishAndChinese(t *testing.T) {
	env := &Env{Ctx: context.Background(), Docs: loadTestDocs(t)}

	cases := []struct {
		name     string
		query    string
		section  string
		wantPath string
	}{
		{"chinese mobile pairing", "手机配对 二维码", "", "guide/mobile.md"},
		{"chinese simple mode appearance", "简单模式 外观主题", "", "guide/appearance.md"},
		{"chinese export backup", "导出备份", "guide", "guide/project-export.md"},
		{"english gpu queue", "gpu queue dispatch", "operations", "operations/gpu.md"},
		{"english topics guide", "topics storyline", "guide", "guide/topics.md"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			args := pyjson.NewObject("query", tc.query, "limit", int64(6))
			if tc.section != "" {
				args.Set("section", tc.section)
			}
			res, err := env.searchArkDocs(args)
			if err != nil {
				t.Fatalf("searchArkDocs(%q) err: %v", tc.query, err)
			}
			if res.Has("error") {
				t.Fatalf("unexpected error: %v", res.Value("error"))
			}
			hits, _ := res.Value("hits").([]any)
			if len(hits) == 0 {
				t.Fatalf("expected hits for %q, got 0", tc.query)
			}
			found := false
			var paths []string
			for _, raw := range hits {
				h := raw.(*pyjson.Object)
				p := pyjson.Str(h.Value("path"))
				paths = append(paths, p)
				if tc.section != "" && pyjson.Str(h.Value("section")) != tc.section {
					t.Errorf("hit %q violated section filter %q", p, tc.section)
				}
				if p == tc.wantPath {
					found = true
					if pyjson.Str(h.Value("title")) == "" || pyjson.Str(h.Value("snippet")) == "" {
						t.Errorf("hit %q missing title/snippet: %s", p, pyjson.Dumps(h))
					}
				}
			}
			if !found {
				t.Errorf("expected %q in top hits for %q, got %v", tc.wantPath, tc.query, paths)
			}
		})
	}
}

func TestReadArkDocFullSectionTruncationAndErrors(t *testing.T) {
	env := &Env{Ctx: context.Background(), Docs: loadTestDocs(t)}

	full, err := env.readArkDoc(pyjson.NewObject("path", "guide/mobile.md", "max_chars", int64(350)))
	if err != nil {
		t.Fatalf("readArkDoc err: %v", err)
	}
	if full.Has("error") {
		t.Fatalf("unexpected error: %v", full.Value("error"))
	}
	if pyjson.Str(full.Value("path")) != "guide/mobile.md" {
		t.Errorf("path = %v", full.Value("path"))
	}
	if truncated, _ := full.Value("truncated").(bool); !truncated {
		t.Errorf("expected guide/mobile.md to truncate at 350 chars")
	}
	content := pyjson.Str(full.Value("content"))
	if !utf8.ValidString(content) || !strings.Contains(content, "truncated") {
		t.Errorf("unexpected truncated content: %q", content)
	}
	headings, _ := full.Value("headings").([]any)
	if len(headings) < 2 {
		t.Fatalf("expected headings for guide/mobile.md, got %d", len(headings))
	}

	// Read a specific section by slug.
	slug := pyjson.Str(headings[1].(*pyjson.Object).Value("slug"))
	sec, err := env.readArkDoc(pyjson.NewObject("path", "guide/mobile.md", "section", slug))
	if err != nil {
		t.Fatalf("readArkDoc section err: %v", err)
	}
	if sec.Has("error") || pyjson.Str(sec.Value("section")) != slug || pyjson.Str(sec.Value("content")) == "" {
		t.Fatalf("unexpected section result: %s", pyjson.Dumps(sec))
	}

	// Path traversal and unknown doc are safely rejected.
	for _, bad := range []string{"../README.md", "guide/does-not-exist.md"} {
		res, err := env.readArkDoc(pyjson.NewObject("path", bad))
		if err != nil {
			t.Fatalf("readArkDoc(%q) unexpected err: %v", bad, err)
		}
		if !res.Has("error") {
			t.Errorf("expected error for bad path %q, got %s", bad, pyjson.Dumps(res))
		}
	}

	// Nil docs set falls back safely.
	nilEnv := &Env{Ctx: context.Background()}
	res, err := nilEnv.searchArkDocs(pyjson.NewObject("query", "mobile"))
	if err != nil || !res.Has("error") {
		t.Errorf("nil docs search expected clean error, got %v %v", res, err)
	}
	res, err = nilEnv.readArkDoc(pyjson.NewObject("path", "guide/mobile.md"))
	if err != nil || !res.Has("error") {
		t.Errorf("nil docs read expected clean error, got %v %v", res, err)
	}
}

func TestHeadingLineNumbersIgnoresIndentedCodeBlocksAndUnmatchedSentinel(t *testing.T) {
	md := strings.Join([]string{
		"# Intro",
		"Overview paragraph.",
		"",
		"    ## fake heading",
		"    body inside indented code block",
		"",
		"Line still under intro.",
		"## Real Section",
		"Target content under real section.",
		"## Final Section",
		"Closing line.",
	}, "\n")

	hs := agentdocs.Headings(md)
	if len(hs) != 3 {
		t.Fatalf("expected 3 real headings, got %d: %+v", len(hs), hs)
	}
	hLines := headingLineNumbers(md, hs)
	wantLines := []int{0, 7, 9}
	for i, want := range wantLines {
		if hLines[i] != want {
			t.Fatalf("hLines[%d] = %d, want %d (all=%v)", i, hLines[i], want, hLines)
		}
	}

	// Line 6 ("Line still under intro.") must belong to Intro, not Real Section.
	if text, slug := enclosingHeading(6, hs, hLines); text != "Intro" || slug != "intro" {
		t.Errorf("enclosingHeading(6) = (%q, %q), want (Intro, intro)", text, slug)
	}
	// Line 8 ("Target content under real section.") must belong to Real Section, not Final Section.
	if text, slug := enclosingHeading(8, hs, hLines); text != "Real Section" || slug != "real-section" {
		t.Errorf("enclosingHeading(8) = (%q, %q), want (Real Section, real-section)", text, slug)
	}

	// Unmatched heading slots initialized to -1 must never match as line 0.
	unmatched := []int{0, -1, -1}
	if text, slug := enclosingHeading(5, hs, unmatched); text != "Intro" || slug != "intro" {
		t.Errorf("enclosingHeading with -1 sentinels = (%q, %q), want (Intro, intro)", text, slug)
	}
}
