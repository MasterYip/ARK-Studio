// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

// Structured compact handoff summary builder (T-0941).
// Prevents multi-megabyte raw JSONL + base64 dumps from drowning out ARK rules
// during cross-harness/model switches by producing a <=16 KB structured summary
// plus base64-stripped handoff log snapshots.
package sessions

import (
	"regexp"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
)

const maxStructuredHandoffBytes = 16 * 1024

var base64DataRe = regexp.MustCompile(`"data"\s*:\s*"[A-Za-z0-9+/=]{256,}"`)
var dataURIRe = regexp.MustCompile(`data:image/[a-zA-Z0-9.+-]+;base64,[A-Za-z0-9+/=]{128,}`)

// HandoffSummaryBuilder formats a bounded, high-signal handoff summary for
// cross-harness and model-switch continuations.
type HandoffSummaryBuilder interface {
	BuildSummary(s *Session, recentTurns []HandoffTurn, rawLogPath string) string
}

// HandoffTurn is one distilled user or assistant turn for structured handoffs.
type HandoffTurn struct {
	Role string
	Text string
}

type defaultHandoffSummaryBuilder struct{}

// StripHandoffBase64 removes embedded base64 payloads from raw handoff lines so
// switch snapshots do not balloon to tens of megabytes.
func StripHandoffBase64(line string) string {
	if !strings.Contains(line, "base64") && !strings.Contains(line, `"data"`) {
		return line
	}
	line = base64DataRe.ReplaceAllString(line, `"data":"[base64-omitted]"`)
	line = dataURIRe.ReplaceAllString(line, `data:image/omitted;base64,[omitted]`)
	return line
}

// BuildSummary produces a <=16 KB structured handoff block preserving active
// task/branch/rules identity and recent plain-text turns without raw JSONL bloat.
func (defaultHandoffSummaryBuilder) BuildSummary(s *Session, recentTurns []HandoffTurn, rawLogPath string) string {
	var b strings.Builder
	b.WriteString("## Structured Session Handoff (compact <=16 KB)\n")
	if s != nil && s.Meta != nil {
		if sid := s.ID; sid != "" {
			b.WriteString("- Session ID: `" + sid + "`\n")
		}
		if title := strOr(s.Meta.Value("title")); title != "" {
			b.WriteString("- Title: " + title + "\n")
		}
		if task := strOr(s.Meta.Value("task_ref")); task != "" {
			b.WriteString("- Active task: `" + task + "`\n")
		}
		if plat := strOr(s.Meta.Value("platform")); plat != "" {
			b.WriteString("- Previous harness: `" + plat + "`\n")
		}
		if anc := extractAncestryLine(s.Meta); anc != "" {
			b.WriteString("- Goal ancestry: " + anc + "\n")
		}
	}
	if rawLogPath != "" {
		b.WriteString("- Full raw transcript (read on demand only, do not dump whole file): `" + rawLogPath + "`\n")
	}
	if len(recentTurns) > 0 {
		b.WriteString("\n### Recent Conversation Turns\n")
		// Keep up to the last 10 turns, bounded cleanly under maxStructuredHandoffBytes.
		start := 0
		if len(recentTurns) > 10 {
			start = len(recentTurns) - 10
		}
		for _, t := range recentTurns[start:] {
			txt := strings.TrimSpace(StripHandoffBase64(t.Text))
			if txt == "" {
				continue
			}
			if len(txt) > 900 {
				txt = txt[:900] + " ...[truncated]"
			}
			entry := "- **" + t.Role + "**: " + txt + "\n"
			if b.Len()+len(entry) > maxStructuredHandoffBytes-256 {
				b.WriteString("- ...[older turns omitted; read raw transcript on demand]\n")
				break
			}
			b.WriteString(entry)
		}
	}
	out := b.String()
	if len(out) > maxStructuredHandoffBytes {
		out = out[:maxStructuredHandoffBytes-32] + "\n...[truncated]\n"
	}
	return out
}

func extractAncestryLine(meta *pyjson.Object) string {
	if meta == nil {
		return ""
	}
	st, ok := meta.Value("start").(*pyjson.Object)
	if !ok || st == nil {
		return ""
	}
	anc, ok := st.Value("ancestry").(*pyjson.Object)
	if !ok || anc == nil {
		return ""
	}
	return strings.TrimSpace(strOr(anc.Value("summary")))
}
