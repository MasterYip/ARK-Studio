// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
	"arkstudio/go/internal/compat/pyurl"
)

// Go only: "finished, but waiting on you".  An agent that ends its turn
// normally may still be blocked on the person ("Waiting on you: … should I
// release it?").  WaitingOn reads the end of the turn's last assistant
// message with a cheap, transparent heuristic (no model call) and returns the
// open questions; a turn that ends with some is classified "waiting"
// (finish.go) instead of "done".
//
// The heuristic, on the last waitWindow characters of the message:
//  1. fenced code blocks and quoted lines ("> …") are dropped, and inline
//     code or double / CJK quotes that hold a "?" are blanked, so a "?"
//     there never counts;
//  2. a section headed like "Waiting on you", "Still open", "Open questions",
//     "Questions for you", "待你决定", "需要你", "等你确认" (a line of its
//     own, Markdown heading or bold allowed, text may follow a colon): its
//     items are the questions — the text after the colon split after each
//     "?", then the list items and "?" lines below it, up to the next
//     heading.  "none" / "无" items do not count;
//  3. otherwise the last paragraph: its lines that end with "?" / "？", and
//     sentences that start like "Should I", "Shall I", "Do you want",
//     "Want me to", "要不要", "是否需要", "需要我" and end with a question mark.
//
// At least one item is needed.  Limits: a question in the middle of the
// message, or one phrased without a question mark outside a known heading,
// is missed; a rhetorical question on the last line of the message counts.
// External agents (not launched by ARK) are not read: for them the agent
// rule "questions go into ARK as open decisions" is the mechanism.

const (
	waitWindow      = 1500
	waitMaxItems    = 5
	waitItemMax     = 200
	waitTailBytes   = 256 << 10
	waitDecisionMax = 10
)

var (
	waitHeadingRe = regexp.MustCompile(`(?i)^(?:#{1,6}\s*)?(?:\d+[.)]\s*)?(` +
		`waiting (?:on|for) (?:you|your (?:input|answers?|decisions?|reply|go-ahead))|` +
		`still open|open questions?|open items?|open decisions?|questions? for you|` +
		`needs? your (?:input|decisions?|answers?|call)|needs you|for you to decide|decisions? needed|` +
		`pending (?:your )?decisions?|blocked on you|` +
		`待你决定|待你确认|待你回复|待你处理|等你确认|等你决定|等你回复|需要你决定|需要你确认|需要你|还需要你|` +
		`未决问题|待决问题|待定问题|待确认|仍待决定` +
		`)(?:的?(?:事项?|问题|事情|决定))?\s*(?:[(（]\s*\d+\s*[)）])?\s*(?:[:：]\s*(.*))?$`)
	waitBulletRe   = regexp.MustCompile(`^(?:[-*+•]|\d+[.)、]|[a-z][.)])\s+`)
	waitAnyHeadRe  = regexp.MustCompile(`^(?:#{1,6}\s|\*\*[^*]+\*\*\s*[:：]?\s*$)`)
	waitInlineCode = regexp.MustCompile("`[^`\n]*[?？][^`\n]*`")
	waitQuotedRe   = regexp.MustCompile(`"[^"\n]*[?？][^"\n]*"|“[^”\n]*[?？][^”\n]*”|「[^」\n]*[?？][^」\n]*」|『[^』\n]*[?？][^』\n]*』`)
	waitAnyQuoteRe = regexp.MustCompile(`"[^"\n]*"|“[^”\n]*”|「[^」\n]*」|『[^』\n]*』|` + "`[^`\n]*`")
	waitEmphRe     = regexp.MustCompile(`\*\*|__`)
	waitAskRe      = regexp.MustCompile(`(?i)(?:^|[.!。！;；]\s*)((?:should i|shall i|do you want|would you like|want me to|may i|can i go ahead|ok to|要不要|是否需要|需要我|要我)[^?？]*[?？])`)
	waitApproveRe  = regexp.MustCompile(`(?i)(?:请审阅|待你审阅|待你审批|方案如下.{0,12}确认后|同意后(?:我)?再(?:改代码|开工|执行|继续)|确认(?:后|无误).{0,8}(?:开工|执行|改代码|继续)|请确认(?:方案|计划|无误).{0,10}(?:开工|执行|改代码|继续)?|awaiting your approval|please review(?: and approve)?|let me know if approved|ready for your (?:review|approval))`)
	waitNoneRe     = regexp.MustCompile(`(?i)^(?:none|nothing|n/?a|no|无|没有|暂无)[.。!！]?$`)
	waitSplitQRe   = regexp.MustCompile(`[^?？]*[?？]+`)
	decisionUIDRe  = regexp.MustCompile(`\bD-\d{2,6}\b`)
)

// Waiting is what WaitingOn found: the questions (at most waitMaxItems) and
// the decision uids the message names.
type Waiting struct {
	Questions []string
	Decisions []string
}

// WaitingOn reads the end of an agent's final message (see the file note).
// nil when it does not wait on the person.
func WaitingOn(text string) *Waiting {
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	text = stripFences(text)
	if utf8.RuneCountInString(text) > waitWindow {
		r := []rune(text)
		text = string(r[len(r)-waitWindow:])
		if i := strings.IndexByte(text, '\n'); i >= 0 { // start at a whole line
			text = text[i+1:]
		}
	}
	var lines []string
	for _, line := range strings.Split(text, "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, ">") { // quoted text
			continue
		}
		// A "?" inside inline code or quotes is not the agent asking.
		t = waitInlineCode.ReplaceAllString(t, "`…`")
		t = waitQuotedRe.ReplaceAllString(t, "“…”")
		lines = append(lines, t)
	}
	items := sectionItems(lines)
	if items == nil {
		items = lastBlockQuestions(lines)
	}
	if len(items) == 0 {
		return nil
	}
	w := &Waiting{}
	for _, it := range items {
		if len(w.Questions) == waitMaxItems {
			break
		}
		w.Questions = append(w.Questions, limit(it, waitItemMax))
	}
	w.Decisions = ExtractDecisionUIDs(text)
	return w
}

// ExtractDecisionUIDs returns unique decision UIDs (D-xxxx) mentioned in text,
// capped at waitDecisionMax.
func ExtractDecisionUIDs(text string) []string {
	seen := map[string]bool{}
	var out []string
	for _, uid := range decisionUIDRe.FindAllString(text, -1) {
		if !seen[uid] && len(out) < waitDecisionMax {
			seen[uid] = true
			out = append(out, uid)
		}
	}
	return out
}

// stripFences drops fenced code blocks (``` or ~~~), an unclosed one to the end.
func stripFences(text string) string {
	var out []string
	fence := ""
	for _, line := range strings.Split(text, "\n") {
		t := strings.TrimSpace(line)
		if fence != "" {
			if strings.HasPrefix(t, fence) {
				fence = ""
			}
			continue
		}
		if strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~") {
			fence = t[:3]
			continue
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}

// sectionItems are the items of the last "waiting" section (nil: none).
func sectionItems(lines []string) []string {
	at, inline := -1, ""
	for i, line := range lines {
		plain := strings.TrimSpace(waitEmphRe.ReplaceAllString(line, ""))
		plain = strings.TrimSpace(waitBulletRe.ReplaceAllString(plain, ""))
		if m := waitHeadingRe.FindStringSubmatch(plain); m != nil {
			at, inline = i, strings.TrimSpace(m[2])
		}
	}
	if at < 0 {
		return nil
	}
	items := []string{}
	add := func(s string) {
		s = strings.TrimSpace(strings.Trim(strings.TrimSpace(s), "*_;；,，"))
		if s == "" || waitNoneRe.MatchString(s) || utf8.RuneCountInString(s) < 2 {
			return
		}
		items = append(items, s)
	}
	if inline != "" {
		parts := waitSplitQRe.FindAllString(inline, -1)
		rest := strings.TrimSpace(waitSplitQRe.ReplaceAllString(inline, ""))
		for _, p := range parts {
			add(p)
		}
		if strings.Trim(rest, ".…。 ") != "" {
			add(rest)
		}
	}
	for _, line := range lines[at+1:] {
		if line == "" {
			continue
		}
		if waitAnyHeadRe.MatchString(line) {
			break
		}
		bare := strings.TrimSpace(waitEmphRe.ReplaceAllString(line, ""))
		if waitBulletRe.MatchString(bare) {
			add(waitBulletRe.ReplaceAllString(bare, ""))
		} else if endsWithQuestion(bare) {
			add(bare)
		}
	}
	return items
}

// lastBlockQuestions are the questions of the last paragraph.
func lastBlockQuestions(lines []string) []string {
	end := len(lines)
	for end > 0 && lines[end-1] == "" {
		end--
	}
	start := end
	for start > 0 && lines[start-1] != "" {
		start--
	}
	var items []string
	for _, line := range lines[start:end] {
		bare := strings.TrimSpace(waitBulletRe.ReplaceAllString(strings.TrimSpace(waitEmphRe.ReplaceAllString(line, "")), ""))
		if endsWithQuestion(bare) {
			items = append(items, bare)
			continue
		}
		matched := false
		for _, m := range waitAskRe.FindAllStringSubmatch(bare, -1) {
			items = append(items, strings.TrimSpace(m[1]))
			matched = true
		}
		if !matched && !waitNoneRe.MatchString(bare) {
			unquoted := waitAnyQuoteRe.ReplaceAllString(bare, "")
			if waitApproveRe.MatchString(unquoted) {
				items = append(items, bare)
			}
		}
	}
	return items
}

func endsWithQuestion(s string) bool {
	s = strings.TrimRight(s, " *_)）]】.…")
	return strings.HasSuffix(s, "?") || strings.HasSuffix(s, "？")
}

func isBrokenProtocolJSONLine(line string) bool {
	trimmed := strings.TrimSpace(line)
	if !strings.HasPrefix(trimmed, "{") {
		return false
	}
	if opencodeBrokenRe.MatchString(trimmed) {
		return true
	}
	return strings.HasPrefix(trimmed, `{"type":`) || strings.HasPrefix(trimmed, `{ "type":`) || strings.HasSuffix(trimmed, "…[truncated]")
}

// lastAssistantText is the main conversation's last assistant message in
// the session's stdout log (the last kilobytes only): a Claude `result`
// text when there is one, else the trailing structured assistant messages,
// else the current turn's plain-text stdout lines.
func lastAssistantText(s *Session) string {
	path := filepath.Join(s.Folder, "stdout.jsonl")
	s.logMu.Lock()
	raw := readTail(path, waitTailBytes)
	s.logMu.Unlock()
	if len(raw) == 0 {
		return ""
	}
	text := strings.ReplaceAll(pyurl.DecodeReplace(raw), "\r\n", "\n")
	var parts []string
	var plainParts []string
	result := ""
	resetTurn := func() {
		result = ""
		parts = nil
		plainParts = nil
	}
	handleEvents := func(events []*pyjson.Object) {
		for _, ev := range events {
			switch {
			case ev.Value("event") == "message" && ev.Value("role") == "user":
				resetTurn()
			case ev.Value("event") == "message" && ev.Value("role") == "assistant":
				parts = append(parts, strOr(ev.Value("text")))
				result = ""
				plainParts = nil
			case ev.Value("event") == "usage" || ev.Value("event") == "reasoning" || ev.Value("event") == "notice":
			default:
				parts = nil
				plainParts = nil
			}
		}
	}
	for _, row := range pytext.SplitLines(text, false) {
		entry, ok := parseObject(row)
		if !ok {
			continue
		}
		kind := strOr(entry.Value("kind"))
		line := strOr(entry.Value("line"))
		if kind == "media" {
			continue
		}
		if kind == "input" || strings.HasPrefix(line, "› ") {
			resetTurn()
			continue
		}
		if strings.Contains(line, `"parent_tool_use_id":"`) || strings.Contains(line, `"parent_tool_use_id": "`) {
			continue
		}
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			if len(plainParts) > 0 && plainParts[len(plainParts)-1] != "" {
				plainParts = append(plainParts, "")
			}
			continue
		}
		if obj, ok := jsonLineObject(line); ok {
			if obj.Has("sessionID") {
				result = ""
				plainParts = nil
				switch obj.Value("type") {
				case "text":
					if part, ok := obj.Value("part").(*pyjson.Object); ok {
						if txt := pytext.Strip(strOr(part.Value("text"))); txt != "" {
							parts = append(parts, txt)
						}
					}
				case "step_start", "step_finish", "reasoning", "retry", "background_wait":
				default:
					parts = nil
				}
				continue
			}
			switch obj.Value("type") {
			case "result":
				if r, ok := obj.Value("result").(string); ok {
					result = r
				}
				parts = nil
				plainParts = nil
				continue
			case "final":
				if r, ok := obj.Value("text").(string); ok && obj.Has("sessionId") {
					result = r
					parts = nil
					plainParts = nil
					continue
				}
			}
			handleEvents(eventsFromLine(line))
			continue
		}
		if strings.HasPrefix(trimmed, arkEventPrefix) {
			handleEvents(eventsFromLine(line))
			continue
		}
		if opencodeBrokenRe.MatchString(trimmed) && opencodeBrokenSIDRe.MatchString(trimmed) {
			result = ""
			plainParts = nil
			if strings.Contains(trimmed, `"type":"tool_use"`) || strings.Contains(trimmed, `"type": "tool_use"`) ||
				strings.Contains(trimmed, `"type":"error"`) || strings.Contains(trimmed, `"type": "error"`) {
				parts = nil
			}
			continue
		}
		if isBrokenProtocolJSONLine(trimmed) {
			continue
		}
		if cleaned := cleanLine(line); strings.TrimSpace(cleaned) != "" {
			plainParts = append(plainParts, cleaned)
			result = ""
		}
	}
	if result != "" {
		return result
	}
	if len(parts) > 0 {
		return strings.Join(parts, "\n\n")
	}
	return strings.TrimSpace(strings.Join(plainParts, "\n"))
}

// readTail reads the last n bytes of a file (from a whole line).
func readTail(path string, n int64) []byte {
	fh, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer fh.Close()
	fi, err := fh.Stat()
	if err != nil || !fi.Mode().IsRegular() {
		return nil
	}
	off := fi.Size() - n
	if off < 0 {
		off = 0
	}
	if _, err := fh.Seek(off, io.SeekStart); err != nil {
		return nil
	}
	raw, err := io.ReadAll(fh)
	if err != nil {
		return nil
	}
	if off > 0 {
		if i := bytes.IndexByte(raw, '\n'); i >= 0 {
			raw = raw[i+1:]
		}
	}
	return raw
}
