// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Package secretredact ports arkstudio/secret_redact.py: credential shapes
// and caller-supplied literals in text become "[REDACTED:<kind>]".
//
// All patterns execute on Go's linear-time RE2 regexp engine while preserving
// Python's Unicode \b, \w, \s, \d and (?i) semantics via explicit Unicode
// character classes and rune-level boundary checks.
package secretredact

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"arkstudio/go/internal/compat/pyjson"
)

func mark(kind string) string { return "[REDACTED:" + kind + "]" }

const pyWordClass = `\p{L}\p{N}_`

type pattern struct {
	kind       string
	needles    []string // at least one literal substring must appear in text
	re         *regexp.Regexp
	leadGroup  bool // group 1 is the secret (preceded by ^ or [^\p{L}\p{N}_])
	checkBound bool // verify Unicode \b at both match start and match end
	hasDash    bool // body may contain '-', affecting retry advance on failed boundary
}

var (
	privateKeyRe = regexp.MustCompile(`(?s)-----BEGIN (?:RSA |EC |OPENSSH |DSA |ENCRYPTED )?PRIVATE KEY-----.*?` +
		`(?:-----END (?:RSA |EC |OPENSSH |DSA |ENCRYPTED )?PRIVATE KEY-----|$)`)

	patterns = []pattern{
		{kind: "ark_token", needles: []string{"arka_"}, re: regexp.MustCompile(`(?:^|[^` + pyWordClass + `])(arka_[A-Za-z0-9_-]{16,})`), leadGroup: true},
		{kind: "anthropic_key", needles: []string{"sk-ant-"}, re: regexp.MustCompile(`(?:^|[^` + pyWordClass + `])(sk-ant-[A-Za-z0-9_-]{12,})`), leadGroup: true},
		{kind: "openai_key", needles: []string{"sk-"}, re: regexp.MustCompile(`(?:^|[^` + pyWordClass + `])(sk-(?:proj-)?[A-Za-z0-9_-]{20,})`), leadGroup: true},
		{kind: "github_token", needles: []string{"ghp_", "gho_", "ghu_", "ghs_", "ghr_", "github_pat_"}, re: regexp.MustCompile(`(?:^|[^` + pyWordClass + `])((?:gh[pousr]_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{30,}))`), leadGroup: true},
		{kind: "aws_key", needles: []string{"AKIA", "ASIA"}, re: regexp.MustCompile(`(?:AKIA|ASIA)[A-Z0-9]{16}`), checkBound: true},
		{kind: "slack_token", needles: []string{"xox"}, re: regexp.MustCompile(`(?:^|[^` + pyWordClass + `])(xox[abposr]-[A-Za-z0-9-]{10,})`), leadGroup: true},
		{kind: "google_key", needles: []string{"AIza"}, re: regexp.MustCompile(`AIza[0-9A-Za-z_-]{35}`), checkBound: true, hasDash: true},
		{kind: "jwt", needles: []string{"eyJ"}, re: regexp.MustCompile(`(?:^|[^` + pyWordClass + `])(eyJ[A-Za-z0-9_-]{8,}\.eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,})`), leadGroup: true},
	}

	placeholder = regexp.MustCompile(`(?i)^(?:\[REDACTED|<|\$\{?|env:|\*{3,}|x{6,}|\.\.\.)`)
)

// matchFoldedASCII matches lowercase ASCII letters pat against s[pos:]
// using Python's exact Unicode re.IGNORECASE fold set (i/İ/ı, k/K, s/ſ).
func matchFoldedASCII(s string, pos int, pat string) (int, bool) {
	for i := 0; i < len(pat); i++ {
		if pos >= len(s) {
			return 0, false
		}
		want := pat[i]
		b := s[pos]
		if b < 0x80 {
			if (b | 0x20) != want {
				return 0, false
			}
			pos++
			continue
		}
		r, sz := utf8.DecodeRuneInString(s[pos:])
		if !((want == 's' && r == '\u017f') ||
			(want == 'k' && r == '\u212a') ||
			(want == 'i' && (r == '\u0130' || r == '\u0131'))) {
			return 0, false
		}
		pos += sz
	}
	return pos, true
}

func matchAssignmentKeywordAt(s string, pos int) (int, bool) {
	b := s[pos]
	if b >= 0x80 {
		// Only 'ſ' (U+017F) starts a keyword outside ASCII.
		if b == 0xc5 && pos+1 < len(s) && s[pos+1] == 0xbf {
			return matchFoldedASCII(s, pos+2, "ecret")
		}
		return 0, false
	}
	switch b | 0x20 {
	case 'p':
		if end, ok := matchFoldedASCII(s, pos+1, "ass"); ok {
			if end2, ok2 := matchFoldedASCII(s, end, "word"); ok2 {
				return end2, true
			}
			return matchFoldedASCII(s, end, "wd")
		}
	case 'a':
		if end, ok := matchFoldedASCII(s, pos+1, "pi"); ok {
			if end < len(s) && (s[end] == '_' || s[end] == '-') {
				end++
			}
			return matchFoldedASCII(s, end, "key")
		}
		if end, ok := matchFoldedASCII(s, pos+1, "ccess"); ok {
			if end < len(s) && (s[end] == '_' || s[end] == '-') {
				end++
			}
			return matchFoldedASCII(s, end, "token")
		}
		if end, ok := matchFoldedASCII(s, pos+1, "uth"); ok {
			if end < len(s) && (s[end] == '_' || s[end] == '-') {
				end++
			}
			return matchFoldedASCII(s, end, "token")
		}
	case 's':
		return matchFoldedASCII(s, pos+1, "ecret")
	case 'r':
		if end, ok := matchFoldedASCII(s, pos+1, "efresh"); ok {
			if end < len(s) && (s[end] == '_' || s[end] == '-') {
				end++
			}
			return matchFoldedASCII(s, end, "token")
		}
	}
	return 0, false
}

func hasAnyNeedle(text string, needles []string) bool {
	for _, n := range needles {
		if strings.Contains(text, n) {
			return true
		}
	}
	return false
}

func isPySpace(r rune) bool {
	return unicode.IsSpace(r) || r >= 0x1c && r <= 0x1f
}

func isAssignmentValueStop(r rune) bool {
	if isPySpace(r) {
		return true
	}
	switch r {
	case '"', '\'', '`', ',', ';', '}', '{':
		return true
	}
	return false
}

func isPyWord(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsNumber(r)
}

func isPyWordBefore(s string, pos int) bool {
	if pos <= 0 {
		return false
	}
	r, _ := utf8.DecodeLastRuneInString(s[:pos])
	return isPyWord(r)
}

func isPyWordBoundary(s string, pos int) bool {
	prev := isPyWordBefore(s, pos)
	next := false
	if pos < len(s) {
		r, _ := utf8.DecodeRuneInString(s[pos:])
		next = isPyWord(r)
	}
	return prev != next
}

func isBearerTokenChar(b byte) bool {
	return (b >= 'A' && b <= 'Z') ||
		(b >= 'a' && b <= 'z') ||
		(b >= '0' && b <= '9') ||
		b == '.' || b == '_' || b == '~' || b == '+' || b == '/' || b == '=' || b == '-'
}

func hasDigitAndASCIILetter(s string) bool {
	hasDigit, hasLetter := false, false
	for _, r := range s {
		if !hasDigit && unicode.Is(unicode.Nd, r) {
			hasDigit = true
		}
		if !hasLetter && r < 128 && (r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z') {
			hasLetter = true
		}
		if hasDigit && hasLetter {
			return true
		}
	}
	return false
}

func redactPrivateKeys(text string) (string, int) {
	if !strings.Contains(text, "PRIVATE KEY-----") {
		return text, 0
	}
	// Python's $ matches either end-of-string or just before a single trailing '\n'.
	body, tail := text, ""
	if strings.HasSuffix(text, "\n") {
		body, tail = text[:len(text)-1], "\n"
	}
	matches := privateKeyRe.FindAllStringIndex(body, -1)
	if len(matches) == 0 {
		return text, 0
	}
	repl := mark("private_key")
	var out strings.Builder
	last := 0
	for _, m := range matches {
		out.WriteString(body[last:m[0]])
		out.WriteString(repl)
		last = m[1]
	}
	out.WriteString(body[last:])
	out.WriteString(tail)
	return out.String(), len(matches)
}

func redactBearer(text string) (string, int) {
	if len(text) < len("bearer ")+12 {
		return text, 0
	}
	repl := mark("bearer")
	var out strings.Builder
	last, n := 0, 0
	limit := len(text) - len("bearer ") - 12
	for i := 0; i <= limit; i++ {
		if (text[i] | 0x20) != 'b' {
			continue
		}
		tokStart, ok := matchFoldedASCII(text, i+1, "earer")
		if !ok || tokStart >= len(text) || text[tokStart] != ' ' {
			continue
		}
		tokStart++
		if i < last || isPyWordBefore(text, i) {
			continue
		}
		end := tokStart
		for end < len(text) && isBearerTokenChar(text[end]) {
			end++
		}
		if end-tokStart < 12 {
			continue
		}
		if n == 0 {
			out.Grow(len(text))
		}
		out.WriteString(text[last:tokStart])
		out.WriteString(repl)
		last = end
		n++
		i = end - 1
	}
	if n == 0 {
		return text, 0
	}
	out.WriteString(text[last:])
	return out.String(), n
}

func redactPattern(text string, p pattern) (string, int) {
	if !hasAnyNeedle(text, p.needles) {
		return text, 0
	}
	repl := mark(p.kind)
	if p.leadGroup {
		matches := p.re.FindAllStringSubmatchIndex(text, -1)
		if len(matches) == 0 {
			return text, 0
		}
		var out strings.Builder
		last := 0
		for _, m := range matches {
			out.WriteString(text[last:m[2]])
			out.WriteString(repl)
			last = m[3]
		}
		out.WriteString(text[last:])
		return out.String(), len(matches)
	}
	// checkBound patterns (aws_key, google_key): verify Unicode \b at both ends.
	var out strings.Builder
	last, n := 0, 0
	for pos := 0; pos <= len(text); {
		m := p.re.FindStringIndex(text[pos:])
		if m == nil {
			break
		}
		start, end := pos+m[0], pos+m[1]
		if !isPyWordBoundary(text, start) || !isPyWordBoundary(text, end) {
			if p.hasDash {
				if idx := strings.IndexByte(text[start+1:end], '-'); idx >= 0 {
					pos = start + 1 + idx + 1
					continue
				}
			}
			pos = end
			continue
		}
		if n == 0 {
			out.Grow(len(text))
		}
		out.WriteString(text[last:start])
		out.WriteString(repl)
		last = end
		pos = end
		n++
	}
	if n == 0 {
		return text, 0
	}
	out.WriteString(text[last:])
	return out.String(), n
}

func redactAssignments(text string) (string, int) {
	if !strings.ContainsAny(text, ":=") {
		return text, 0
	}
	repl := mark("credential")
	var out strings.Builder
	last, consumed, failedKeyEnd, n := 0, 0, 0, 0
	for k0 := 0; k0 < len(text); k0++ {
		if k0 < consumed || k0 < failedKeyEnd {
			continue
		}
		k1, ok := matchAssignmentKeywordAt(text, k0)
		if !ok {
			continue
		}
		// Expand key forward across [\w-]* plus optional ["'].
		keyEnd := k1
		for keyEnd < len(text) {
			r, sz := utf8.DecodeRuneInString(text[keyEnd:])
			if !isPyWord(r) && r != '-' {
				break
			}
			keyEnd += sz
		}
		if keyEnd < len(text) && (text[keyEnd] == '"' || text[keyEnd] == '\'') {
			keyEnd++
		}
		// Parse sep: \s*[:=]\s*.
		pos := keyEnd
		for pos < len(text) {
			r, sz := utf8.DecodeRuneInString(text[pos:])
			if !isPySpace(r) {
				break
			}
			pos += sz
		}
		if pos >= len(text) || (text[pos] != ':' && text[pos] != '=') {
			failedKeyEnd = keyEnd
			continue
		}
		pos++
		for pos < len(text) {
			r, sz := utf8.DecodeRuneInString(text[pos:])
			if !isPySpace(r) {
				break
			}
			pos += sz
		}
		// Optional quote: ["']?.
		if pos < len(text) && (text[pos] == '"' || text[pos] == '\'') {
			pos++
		}
		valStart := pos
		valEnd := pos
		valRunes := 0
		for valEnd < len(text) {
			r, sz := utf8.DecodeRuneInString(text[valEnd:])
			if isAssignmentValueStop(r) {
				break
			}
			valEnd += sz
			valRunes++
		}
		if valRunes < 8 {
			failedKeyEnd = keyEnd
			continue
		}
		consumed = valEnd
		sv := text[valStart:valEnd]
		if placeholder.MatchString(sv) || strings.Contains(sv, "(") ||
			strings.HasPrefix(sv, "process.") || strings.HasPrefix(sv, "os.") ||
			!hasDigitAndASCIILetter(sv) {
			continue
		}
		if n == 0 {
			out.Grow(len(text))
		}
		out.WriteString(text[last:valStart])
		out.WriteString(repl)
		last = valEnd
		n++
	}
	if n == 0 {
		return text, 0
	}
	out.WriteString(text[last:])
	return out.String(), n
}

// Text is redact_text(text, extra).
func Text(text string, extra []string) (string, int) {
	if text == "" {
		return text, 0
	}
	count := 0
	for _, literal := range extra {
		if len(literal) >= 8 && utf8.RuneCountInString(literal) >= 8 && strings.Contains(text, literal) {
			count += strings.Count(text, literal)
			text = strings.ReplaceAll(text, literal, mark("server_token"))
		}
	}
	var n int
	text, n = redactPrivateKeys(text)
	count += n
	text, n = redactBearer(text)
	count += n
	for _, p := range patterns {
		text, n = redactPattern(text, p)
		count += n
	}
	text, n = redactAssignments(text)
	count += n
	return text, count
}

// Value is redact_value(value, extra): every string inside a JSON-like
// value (object keys untouched).
func Value(value any, extra []string) (any, int) {
	switch v := value.(type) {
	case string:
		return Text(v, extra)
	case []any:
		total := 0
		out := make([]any, len(v))
		for i, item := range v {
			var n int
			out[i], n = Value(item, extra)
			total += n
		}
		return out, total
	case *pyjson.Object:
		total := 0
		out := pyjson.NewObject()
		for _, key := range v.Keys() {
			item, n := Value(v.Value(key), extra)
			out.Set(key, item)
			total += n
		}
		return out, total
	}
	return value, 0
}
