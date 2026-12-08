// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package modelaccounts

// Problems of an account that are not a sign-in state: answers of the
// model service that say this account cannot be used at all.  They are
// recognized in a session's error, a relay's model list answer and the
// output of a login terminal, and shown on the account's row.
//
//	google_individual_retired  Gemini CLI's Google sign-in of a personal
//	                           account: "This client is no longer supported
//	                           for Gemini Code Assist for individuals ...
//	                           migrate to the Antigravity suite"
//	relay_platform             a relay key group for another model family:
//	                           "API key group platform is not gemini"

import (
	"regexp"
	"strings"
	"sync"
	"time"

	"arkstudio/go/internal/compat/pyjson"
)

// Problem codes.
const (
	ProblemGoogleRetired = "google_individual_retired"
	ProblemRelayPlatform = "relay_platform"
)

// Problem is a recognized refusal.
type Problem struct {
	Code    string
	Message string
	Source  string // "session", "models", "login"
	At      string
}

var (
	googleRetiredRe = wordsRe("no longer supported for gemini code assist for individuals", "migrate to the antigravity")
	relayPlatformRe = regexp.MustCompile(`(?i)api[\s|]*key[\s|]*group[\s|]*platform[\s|]*is[\s|]*not[\s|]*[a-z0-9_.-]+`)
	ansiRe          = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(\x07|\x1b\\)|\x1b[()][0-9A-Za-z]`)
	boxRe           = regexp.MustCompile(`[\x{2500}-\x{257F}\x{2580}-\x{259F}]`)
)

// wordsRe matches any of the phrases with white space or a box border
// ("|") between their words, case-insensitively.
func wordsRe(phrases ...string) *regexp.Regexp {
	var alts []string
	for _, p := range phrases {
		var words []string
		for _, w := range strings.Fields(p) {
			words = append(words, regexp.QuoteMeta(w))
		}
		alts = append(alts, strings.Join(words, `[\s|]*`))
	}
	return regexp.MustCompile(`(?i)` + strings.Join(alts, "|"))
}

// PlainText is terminal output as text: escapes and box drawing removed,
// white space folded (so a message wrapped inside a box reads as one).
// An escape becomes a space: a terminal moves the cursor where the text
// has a line break or a run of spaces.
func PlainText(s string) string {
	s = ansiRe.ReplaceAllString(s, " ")
	s = boxRe.ReplaceAllString(s, " ")
	return strings.Join(strings.Fields(s), " ")
}

// ProblemOf recognizes a problem in an error text (nil when none).
func ProblemOf(text, source string) *Problem {
	text = PlainText(text)
	if text == "" {
		return nil
	}
	if loc := googleRetiredRe.FindStringIndex(text); loc != nil {
		return &Problem{Code: ProblemGoogleRetired, Message: sentenceAround(text, loc), Source: source}
	}
	if m := relayPlatformRe.FindString(text); m != "" {
		m = strings.Join(strings.Fields(strings.ReplaceAll(m, "|", " ")), " ")
		return &Problem{Code: ProblemRelayPlatform, Message: m, Source: source}
	}
	return nil
}

// sentenceAround is the sentence of text around loc (at most 240 runes).
func sentenceAround(text string, loc []int) string {
	start := strings.LastIndexAny(text[:loc[0]], ".!?\n")
	if start < 0 || loc[0]-start > 160 {
		start = loc[0] - 1
		for start > 0 && loc[0]-start < 60 && text[start] != ' ' {
			start--
		}
	}
	start++
	end := len(text)
	if i := strings.IndexAny(text[loc[1]:], ".!?"); i >= 0 {
		end = loc[1] + i + 1
		// the next sentence too when it names the way out
		if j := strings.IndexAny(text[end:], ".!?"); j >= 0 && strings.Contains(strings.ToLower(text[end:end+j]), "antigravity") {
			end = end + j + 1
		}
	}
	s := strings.Join(strings.Fields(strings.ReplaceAll(text[start:end], "|", " ")), " ")
	if r := []rune(s); len(r) > 240 {
		s = string(r[:240]) + "…"
	}
	return s
}

// Public is the JSON of a problem (nil when none).
func (p *Problem) Public() any {
	if p == nil {
		return nil
	}
	return pyjson.NewObject("code", p.Code, "message", p.Message, "source", p.Source, "at", p.At)
}

// Problems noted outside sessions (a login terminal), per account id; the
// server's own setup of a harness is "server:<harness>".
var noted = struct {
	sync.Mutex
	m map[string]*Problem
}{m: map[string]*Problem{}}

// NoteProblem keeps a problem for id (nil forgets it).
func NoteProblem(id string, p *Problem) {
	noted.Lock()
	defer noted.Unlock()
	if p == nil {
		delete(noted.m, id)
		return
	}
	if p.At == "" {
		p.At = Now().Format(time.RFC3339)
	}
	noted.m[id] = p
}

// NotedProblem is the problem kept for id.
func NotedProblem(id string) *Problem {
	noted.Lock()
	defer noted.Unlock()
	return noted.m[id]
}

// Newest is the most recent of the problems (by At).
func Newest(ps ...*Problem) *Problem {
	var best *Problem
	for _, p := range ps {
		if p != nil && (best == nil || p.At > best.At) {
			best = p
		}
	}
	return best
}

// ModelsProblem is the problem of an account's last model list answer.
func ModelsProblem(ml ModelList) *Problem {
	if ml.Error == "" {
		return nil
	}
	p := ProblemOf(ml.Error, "models")
	if p != nil {
		p.At = ml.At
	}
	return p
}
