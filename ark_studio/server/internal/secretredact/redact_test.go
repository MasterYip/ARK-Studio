// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package secretredact

import (
	"bytes"
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"
	"unicode"

	"arkstudio/go/internal/compat/pyjson"
)

func TestAgainstCPython(t *testing.T) {
	raw, err := os.ReadFile("testdata/vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Text []struct {
			Text  string
			Extra []string
			Out   string
			N     int
		}
		Value struct {
			In, Out json.RawMessage
			N       int
		}
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	bad := 0
	for _, c := range doc.Text {
		out, n := Text(c.Text, c.Extra)
		if out != c.Out || n != c.N {
			bad++
			if bad < 10 {
				t.Errorf("Text(%q, %q) = %q, %d; want %q, %d", c.Text, c.Extra, out, n, c.Out, c.N)
			}
		}
	}
	in, _ := pyjson.Loads(string(doc.Value.In))
	want, _ := pyjson.Loads(string(doc.Value.Out))
	out, n := Value(in, []string{"supersecrettoken1"})
	if !bytes.Equal(pyjson.Dumps(out), pyjson.Dumps(want)) || n != doc.Value.N {
		t.Errorf("Value = %s, %d; want %s, %d", pyjson.Dumps(out), n, pyjson.Dumps(want), doc.Value.N)
	}
	t.Logf("%d text vectors, %d mismatches", len(doc.Text), bad)
}

func TestUnicodeClassesMatchPyre(t *testing.T) {
	wordRe := regexp.MustCompile(`^[` + pyWordClass + `]$`)
	for r := rune(0); r <= unicode.MaxRune; r++ {
		if r >= 0xD800 && r <= 0xDFFF {
			continue
		}
		s := string(r)
		wantWord := r == '_' || unicode.IsLetter(r) || unicode.IsNumber(r)
		if got := wordRe.MatchString(s); got != wantWord {
			t.Fatalf("word class mismatch for U+%04X: got %v want %v", r, got, wantWord)
		}
		if got := isPyWord(r); got != wantWord {
			t.Fatalf("isPyWord mismatch for U+%04X: got %v want %v", r, got, wantWord)
		}
		wantSpace := unicode.IsSpace(r) || r >= 0x1c && r <= 0x1f
		if got := isPySpace(r); got != wantSpace {
			t.Fatalf("isPySpace mismatch for U+%04X: got %v want %v", r, got, wantSpace)
		}
	}
}

func TestEdgeCases(t *testing.T) {
	cases := []struct {
		name  string
		text  string
		extra []string
		want  string
		n     int
	}{
		{"bearer_start", "bearer 1234567890ab", nil, "bearer [REDACTED:bearer]", 1},
		{"bearer_after_word", "mybearer 1234567890ab", nil, "mybearer 1234567890ab", 0},
		{"bearer_after_cjk", "中bearer 1234567890ab", nil, "中bearer 1234567890ab", 0},
		{"bearer_chained_short", "bearer bearer 1234567890ab", nil, "bearer bearer [REDACTED:bearer]", 1},
		{"bearer_overlap_dash", "bearer ------------bearer 1234567890ab", nil, "bearer [REDACTED:bearer] 1234567890ab", 1},
		{"bearer_adjacent", "Bearer abcdef123456 Bearer 654321fedcba", nil, "Bearer [REDACTED:bearer] Bearer [REDACTED:bearer]", 2},
		{"private_key_rsa_closed", "x\n-----BEGIN RSA PRIVATE KEY-----\nabc\n-----END RSA PRIVATE KEY-----\ny", nil, "x\n[REDACTED:private_key]\ny", 1},
		{"private_key_unclosed", "prefix -----BEGIN OPENSSH PRIVATE KEY-----\nbody", nil, "prefix [REDACTED:private_key]", 1},
		{"private_key_trailing_newline", "-----BEGIN RSA PRIVATE KEY-----\nabc\n", nil, "[REDACTED:private_key]\n", 1},
		{"private_key_double_newline", "-----BEGIN RSA PRIVATE KEY-----\nabc\n\n", nil, "[REDACTED:private_key]\n", 1},
		{"aws_boundary_fail", "AKIAABCDEFGHIJKLMNOPQ", nil, "AKIAABCDEFGHIJKLMNOPQ", 0},
		{"aws_two_adjacent", "AKIAABCDEFGHIJKLMNOP ASIA0123456789ABCDEF", nil, "[REDACTED:aws_key] [REDACTED:aws_key]", 2},
		{"google_key_retry_after_dash", "AIza012345678901234567890123456789-AIza0123456789abcdefghijklmnopqrstuvwxy", nil, "AIza012345678901234567890123456789-[REDACTED:google_key]", 1},
		{"google_key_cjk_prefix", "中AIza0123456789abcdefghijklmnopqrstu", nil, "中AIza0123456789abcdefghijklmnopqrstu", 0},
		{"ark_token_retry_after_dash", "xarka_------------arka_0123456789abcdef", nil, "xarka_------------[REDACTED:ark_token]", 1},
		{"ark_token_adversarial_linear", "x" + strings.Repeat("arka_", 2000), nil, "x" + strings.Repeat("arka_", 2000), 0},
		{"assignment_leading_dot", ".password=abc1234567", nil, ".password=[REDACTED:credential]", 1},
		{"assignment_leading_dash", "--password=abc1234567", nil, "--password=[REDACTED:credential]", 1},
		{"assignment_json_adjacent", `{"password":"abc1234567","api_key":"xyz1234567"}`, nil, `{"password":"[REDACTED:credential]","api_key":"[REDACTED:credential]"}`, 2},
		{"assignment_env_yaml", "API_KEY=abc1234567\napi-key: 'xyz1234567'", nil, "API_KEY=[REDACTED:credential]\napi-key: '[REDACTED:credential]'", 2},
		{"assignment_placeholder_then_real", "password=onlyletters,password=abc1234567", nil, "password=onlyletters,password=[REDACTED:credential]", 1},
		{"assignment_unicode_fold", "ſecret=abc1234567", nil, "ſecret=[REDACTED:credential]", 1},
		{"assignment_unicode_fold_turkish_kelvin", "apİ_key=abc1234567 auth_to\u212aen=xyz1234567", nil, "apİ_key=[REDACTED:credential] auth_to\u212aen=[REDACTED:credential]", 2},
		{"assignment_cjk_around", "备注 password=\"abc1234567\" 完成", nil, "备注 password=\"[REDACTED:credential]\" 完成", 1},
		{"assignment_nbsp_sep", "password\u00a0=\u00a0abc1234567", nil, "password\u00a0=\u00a0[REDACTED:credential]", 1},
		{"assignment_refs_skipped", "secret=${ENV_VAR1} token=process.env.TOK1 auth_token=os.getenv(X12345)", nil, "secret=${ENV_VAR1} token=process.env.TOK1 auth_token=os.getenv(X12345)", 0},
		{"extra_unicode_len", "abcde中12", []string{"abcde中12", "short"}, "[REDACTED:server_token]", 1},
		{"extra_short_unicode", "abc中12", []string{"abc中12"}, "abc中12", 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			out, n := Text(c.text, c.extra)
			if out != c.want || n != c.n {
				t.Fatalf("Text(%q, %q) = %q, %d; want %q, %d", c.text, c.extra, out, n, c.want, c.n)
			}
		})
	}
}

func BenchmarkSecretRedactText100KB(b *testing.B) {
	line := "2026-12-28T12:00:00Z INFO running task step=42 status=ok output=processed 128 items in 14ms\n"
	clean := strings.Repeat(line, (100*1024)/len(line)+1)[:100*1024]
	mixed := clean[:50000] + "Authorization: Bearer abcdefghijklmnop123 password=\"hunter2abc9\" " + clean[50000:]
	b.Run("clean", func(b *testing.B) {
		b.SetBytes(int64(len(clean)))
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			Text(clean, nil)
		}
	})
	b.Run("mixed", func(b *testing.B) {
		b.SetBytes(int64(len(mixed)))
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			Text(mixed, nil)
		}
	})
}
