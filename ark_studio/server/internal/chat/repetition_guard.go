// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package chat

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
)

const (
	// MaxAssistantAnswerRunes caps a single assistant turn's text output (T-0672 / T-0673).
	MaxAssistantAnswerRunes = 64_000
	// MaxProseContinuations caps consecutive finish_reason="length" auto-continuations
	// per turn (higher than T-0432's 8 legitimate continuations while preventing infinite loops).
	MaxProseContinuations = 12
	// MaxHistoryMsgRunes caps any single historical message injected into the model prompt.
	MaxHistoryMsgRunes = 16_000
	// MaxHistoryTotalRunes caps the combined rune budget of historical prompt messages.
	MaxHistoryTotalRunes = 180_000
	// MaxStoredChatRunes caps persisted assistant chat message length (T-0674).
	MaxStoredChatRunes = 120_000
	// MaxDeliveredChatRunes caps delivered chat message length in GET /api/chat (T-0674).
	MaxDeliveredChatRunes = 64_000

	proseGuardTailRunes             = 6000
	proseGuardCheckStride           = 128
	proseSegmentMinRunes            = 8
	proseConsecutiveRepeatLimit     = 6
	proseWindowSize                 = 16
	proseWindowRepeatLimit          = 8
	prosePeriodMinRunes             = 12
	prosePeriodMaxRunes             = 240
	prosePeriodRepeatLimit          = 8
	proseCollapseKeep               = 2
	proseCollapseMinRepeats         = 4
	proseCollapsePeriodicMinRepeats = 6

	repetitionGuardNotice = "\n\n[已自动中断：检测到模型陷入重复输出循环，已折叠重复内容]"
	lengthCapNotice       = "\n\n[已自动截断：单次回复超过最大长度限制]"
	continuationCapNotice = "\n\n[已自动停止续写：单次回复连续续写次数达到上限]"
)

var (
	errProseRepetitionDetected = errors.New("assistant prose repetition detected")
	errAnswerLengthExceeded    = errors.New("assistant answer length exceeded")
)

// ProseGuard monitors streaming or non-streaming assistant prose in O(1) amortized
// time to abort degenerate repetition loops and runaway length before they blow up
// latency, context history, or storage.
type ProseGuard struct {
	totalRunes            int
	tail                  []rune
	runesSinceCheck       int
	lastContinuationNorm  string
	sameContinuationCount int
	tripped               error
}

// NewProseGuard constructs a fresh ProseGuard with bounded sliding tail storage.
func NewProseGuard() *ProseGuard {
	return &ProseGuard{tail: make([]rune, 0, proseGuardTailRunes)}
}

func newProseGuard() *ProseGuard { return NewProseGuard() }

// Err returns the sentinel error that tripped the guard, if any.
func (g *ProseGuard) Err() error {
	if g == nil {
		return nil
	}
	return g.tripped
}

// ResetWindow clears the sliding repetition window between distinct tool-progress
// rounds or mid-turn user steers while preserving totalRunes to enforce the
// overall single-turn length ceiling.
func (g *ProseGuard) ResetWindow() {
	if g == nil {
		return
	}
	g.tail = g.tail[:0]
	g.runesSinceCheck = 0
	g.lastContinuationNorm = ""
	g.sameContinuationCount = 0
	g.tripped = nil
}

// ResetForSteer clears the sliding repetition window between mid-turn user steers
// while preserving totalRunes to enforce the overall single-turn length ceiling.
func (g *ProseGuard) ResetForSteer() { g.ResetWindow() }

// Feed ingests an incremental prose delta and returns errProseRepetitionDetected
// or errAnswerLengthExceeded as soon as a guard condition trips.
func (g *ProseGuard) Feed(delta string) error {
	if g == nil {
		return nil
	}
	if g.tripped != nil {
		return g.tripped
	}
	if delta == "" {
		return nil
	}
	rs := []rune(delta)
	g.totalRunes += len(rs)
	if len(rs) >= proseGuardTailRunes {
		g.tail = append(g.tail[:0], rs[len(rs)-proseGuardTailRunes:]...)
	} else {
		if len(g.tail)+len(rs) > proseGuardTailRunes {
			drop := len(g.tail) + len(rs) - proseGuardTailRunes
			copy(g.tail, g.tail[drop:])
			g.tail = g.tail[:len(g.tail)-drop]
		}
		g.tail = append(g.tail, rs...)
	}
	g.runesSinceCheck += len(rs)
	if strings.ContainsRune(delta, '\n') || g.runesSinceCheck >= proseGuardCheckStride || g.totalRunes > MaxAssistantAnswerRunes {
		g.runesSinceCheck = 0
		if hasTailRepetition(g.tail) {
			g.tripped = errProseRepetitionDetected
			return g.tripped
		}
	}
	if g.totalRunes > MaxAssistantAnswerRunes {
		g.tripped = errAnswerLengthExceeded
		return g.tripped
	}
	return nil
}

// Check forces an immediate repetition and length scan on the buffered tail
// (used at round boundaries when the final delta was smaller than the stride).
func (g *ProseGuard) Check() error {
	if g == nil {
		return nil
	}
	if g.tripped != nil {
		return g.tripped
	}
	g.runesSinceCheck = 0
	if hasTailRepetition(g.tail) {
		g.tripped = errProseRepetitionDetected
		return g.tripped
	}
	if g.totalRunes > MaxAssistantAnswerRunes {
		g.tripped = errAnswerLengthExceeded
		return g.tripped
	}
	return nil
}

// ShouldStopContinuation reports whether a finish_reason="length" continuation
// must stop because repetition tripped, the round repeated verbatim, or the
// answer reached MaxAssistantAnswerRunes.
func (g *ProseGuard) ShouldStopContinuation(roundText string) bool {
	if g == nil {
		return false
	}
	if g.tripped != nil {
		return true
	}
	if err := g.Check(); err != nil {
		return true
	}
	if g.totalRunes >= MaxAssistantAnswerRunes {
		g.tripped = errAnswerLengthExceeded
		return true
	}
	norm := normalizeProseSegment(roundText)
	if isSubstantiveSegment(norm) {
		if norm == g.lastContinuationNorm {
			g.sameContinuationCount++
			if g.sameContinuationCount >= 2 {
				g.tripped = errProseRepetitionDetected
				return true
			}
		} else {
			g.lastContinuationNorm = norm
			g.sameContinuationCount = 1
		}
	}
	return false
}

func normalizeProseSegment(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func isSubstantiveRunes(rs []rune) bool {
	alnum := 0
	for _, r := range rs {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			alnum++
			if alnum >= 4 {
				return true
			}
		}
	}
	return false
}

func isSubstantiveSegment(norm string) bool {
	if utf8.RuneCountInString(norm) < proseSegmentMinRunes {
		return false
	}
	if strings.HasPrefix(norm, "```") || strings.HasPrefix(norm, "~~~") {
		return false
	}
	return isSubstantiveRunes([]rune(norm))
}

func runesContain(rs []rune, target rune) bool {
	for _, r := range rs {
		if r == target {
			return true
		}
	}
	return false
}

func runesEqual(a, b []rune) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func trimRightSpaceRunes(rs []rune) []rune {
	end := len(rs)
	for end > 0 && pytext.IsSpace(rs[end-1]) {
		end--
	}
	return rs[:end]
}

func hasTailRepetition(tail []rune) bool {
	if len(tail) == 0 {
		return false
	}
	if runesContain(tail, '\n') && hasSegmentRepetition(tail) {
		return true
	}
	if p, _ := findTrailingPeriodicRepetition(tail, prosePeriodMinRunes, prosePeriodMaxRunes, prosePeriodRepeatLimit); p > 0 {
		return true
	}
	trimmed := trimRightSpaceRunes(tail)
	if len(trimmed) < len(tail) {
		if p, _ := findTrailingPeriodicRepetition(trimmed, prosePeriodMinRunes, prosePeriodMaxRunes, prosePeriodRepeatLimit); p > 0 {
			return true
		}
	}
	return false
}

func hasSegmentRepetition(tail []rune) bool {
	lines := strings.Split(string(tail), "\n")
	window := make([]string, 0, proseWindowSize)
	for i := len(lines) - 1; i >= 0 && len(window) < proseWindowSize; i-- {
		norm := normalizeProseSegment(lines[i])
		if norm == "" {
			continue
		}
		window = append(window, norm)
	}
	if len(window) < proseConsecutiveRepeatLimit {
		return false
	}
	run := 1
	for i := 1; i < len(window); i++ {
		if window[i] == window[i-1] && isSubstantiveSegment(window[i]) {
			run++
			if run >= proseConsecutiveRepeatLimit {
				return true
			}
		} else {
			run = 1
		}
	}
	if len(window) >= proseWindowRepeatLimit {
		counts := make(map[string]int, len(window))
		for _, seg := range window {
			if !isSubstantiveSegment(seg) {
				continue
			}
			counts[seg]++
			if counts[seg] >= proseWindowRepeatLimit && counts[seg]*2 >= len(window) {
				return true
			}
		}
	}
	return false
}

func findTrailingPeriodicRepetition(rs []rune, minPeriod, maxPeriod, minRepeats int) (int, int) {
	n := len(rs)
	if n < minPeriod*minRepeats {
		return 0, 0
	}
	maxP := maxPeriod
	if limit := n / minRepeats; limit < maxP {
		maxP = limit
	}
	for p := minPeriod; p <= maxP; p++ {
		if rs[n-1] != rs[n-1-p] || rs[n-p/2-1] != rs[n-p/2-1-p] || rs[n-p] != rs[n-2*p] {
			continue
		}
		unit := rs[n-p : n]
		if !isSubstantiveRunes(unit) {
			continue
		}
		matched := 1
		for offset := n - 2*p; offset >= 0; offset -= p {
			if !runesEqual(rs[offset:offset+p], unit) {
				break
			}
			matched++
		}
		if matched >= minRepeats {
			return p, matched
		}
	}
	return 0, 0
}

type proseSeg struct {
	rawIdx int
	norm   string
}

func collapseRepeatingSegments(rawLines []string, segs []proseSeg) (out string, blockFirst string, changed bool) {
	m := len(segs)
	if m < proseCollapseMinRepeats {
		return "", "", false
	}
	for k := 1; k <= 8 && k*proseCollapseMinRepeats <= m; k++ {
		block := segs[m-k : m]
		hasSub := false
		for _, s := range block {
			if isSubstantiveSegment(s.norm) {
				hasSub = true
				break
			}
		}
		if !hasSub {
			continue
		}
		repeats := 1
		for pos := m - 2*k; pos >= 0; pos -= k {
			match := true
			for j := 0; j < k; j++ {
				if segs[pos+j].norm != block[j].norm {
					match = false
					break
				}
			}
			if !match {
				break
			}
			repeats++
		}
		if repeats >= proseCollapseMinRepeats {
			startSeg := m - repeats*k
			keepEndSeg := startSeg + proseCollapseKeep*k - 1
			endRaw := segs[keepEndSeg].rawIdx
			res := strings.TrimRightFunc(strings.Join(rawLines[:endRaw+1], "\n"), pytext.IsSpace)
			return res, block[0].norm, true
		}
	}
	return "", "", false
}

// CollapseTrailingRepetition strips runaway trailing repeated lines/paragraphs
// and/or trailing periodic substrings, keeping at most 2 copies of the repeated unit.
func CollapseTrailingRepetition(text string) (string, bool) {
	if text == "" {
		return text, false
	}
	out := text
	changed := false

	if strings.ContainsRune(out, '\n') {
		rawLines := strings.Split(out, "\n")
		segs := make([]proseSeg, 0, min(len(rawLines), 64))
		for i, line := range rawLines {
			if norm := normalizeProseSegment(line); norm != "" {
				segs = append(segs, proseSeg{rawIdx: i, norm: norm})
			}
		}
		if res, _, ok := collapseRepeatingSegments(rawLines, segs); ok {
			out = res
			changed = true
		} else if len(segs) >= proseCollapseMinRepeats+1 {
			last := segs[len(segs)-1].norm
			if res, first, ok := collapseRepeatingSegments(rawLines, segs[:len(segs)-1]); ok && strings.HasPrefix(first, last) {
				out = res
				changed = true
			}
		}
	}

	trimmed := strings.TrimRightFunc(out, pytext.IsSpace)
	rs := []rune(trimmed)
	if p, matched := findTrailingPeriodicRepetition(rs, prosePeriodMinRunes, prosePeriodMaxRunes, proseCollapsePeriodicMinRepeats); p > 0 {
		drop := (matched - proseCollapseKeep) * p
		out = string(rs[:len(rs)-drop])
		changed = true
	}

	return out, changed
}

// TruncateWithNotice caps text to at most maxRunes (UTF-8 rune-safe), appending
// notice when truncation occurs while keeping the returned length <= maxRunes.
func TruncateWithNotice(text string, maxRunes int, notice string) (string, bool) {
	if maxRunes <= 0 {
		return "", text != ""
	}
	if utf8.RuneCountInString(text) <= maxRunes {
		return text, false
	}
	noticeRunes := utf8.RuneCountInString(notice)
	if noticeRunes >= maxRunes {
		return pytext.Prefix(notice, maxRunes), true
	}
	keep := maxRunes - noticeRunes
	head := strings.TrimRightFunc(pytext.Prefix(text, keep), pytext.IsSpace)
	if head == "" {
		return strings.TrimLeft(notice, "\n"), true
	}
	return head + notice, true
}

// TruncateHeadTail caps text to at most maxRunes (UTF-8 rune-safe) by preserving
// both head and tail around marker while keeping total runes <= maxRunes.
func TruncateHeadTail(text string, maxRunes int, marker string) (string, bool) {
	if maxRunes <= 0 {
		return "", text != ""
	}
	rs := []rune(text)
	if len(rs) <= maxRunes {
		return text, false
	}
	markerRs := []rune(marker)
	if len(markerRs) >= maxRunes {
		return string(markerRs[:maxRunes]), true
	}
	avail := maxRunes - len(markerRs)
	headLen := (avail * 3) / 5
	tailLen := avail - headLen
	return string(rs[:headLen]) + marker + string(rs[len(rs)-tailLen:]), true
}

func sanitizeSingleHistoryContent(content string) string {
	origRunes := utf8.RuneCountInString(content)
	if origRunes <= MaxHistoryMsgRunes {
		return content
	}
	out := content
	if collapsed, changed := CollapseTrailingRepetition(out); changed {
		out = collapsed
		if utf8.RuneCountInString(out) <= MaxHistoryMsgRunes {
			notice := fmt.Sprintf("\n\n[历史消息重复内容已折叠，原长 %d 字符]", origRunes)
			if utf8.RuneCountInString(out)+utf8.RuneCountInString(notice) <= MaxHistoryMsgRunes {
				return out + notice
			}
			truncated, _ := TruncateWithNotice(out, MaxHistoryMsgRunes, notice)
			return truncated
		}
	}
	marker := fmt.Sprintf("\n\n[历史消息过长已截断，原长 %d 字符]\n\n", origRunes)
	truncated, _ := TruncateHeadTail(out, MaxHistoryMsgRunes, marker)
	return truncated
}

type sanitizedHistoryEntry struct {
	role    string
	content string
	runes   int
}

// SanitizeHistoryMessages cleans stored chat rows (stripping DSML, collapsing/truncating
// oversized single messages to MaxHistoryMsgRunes, and keeping newest messages within
// MaxHistoryTotalRunes in chronological order) while never dropping currentText.
func SanitizeHistoryMessages(rows []*pyjson.Object, currentText string, strip bool) []any {
	entries := make([]sanitizedHistoryEntry, 0, len(rows))
	for _, item := range rows {
		if item == nil {
			continue
		}
		role, _ := item.Value("role").(string)
		if role != "user" && role != "assistant" {
			continue
		}
		content := stripDSML(orEmpty(item.Value("content")))
		if strip {
			content = pytext.Strip(content)
		}
		if content == "" {
			continue
		}
		content = sanitizeSingleHistoryContent(content)
		entries = append(entries, sanitizedHistoryEntry{
			role:    role,
			content: content,
			runes:   utf8.RuneCountInString(content),
		})
	}

	currentInTail := false
	if currentText != "" && len(entries) > 0 {
		last := entries[len(entries)-1]
		if last.role == "user" && last.content == currentText {
			currentInTail = true
		}
	}

	budget := MaxHistoryTotalRunes
	if currentText != "" && !currentInTail {
		curRunes := utf8.RuneCountInString(currentText)
		if curRunes < budget {
			budget -= curRunes
		} else {
			budget = 0
		}
	}

	startIdx := len(entries)
	usedRunes := 0
	for i := len(entries) - 1; i >= 0; i-- {
		r := entries[i].runes
		if i == len(entries)-1 && currentInTail {
			usedRunes += r
			startIdx = i
			continue
		}
		if usedRunes+r > budget {
			break
		}
		usedRunes += r
		startIdx = i
	}

	kept := entries[startIdx:]
	messages := make([]any, 0, len(kept)+1)
	found := false
	for _, e := range kept {
		if e.role == "user" && e.content == currentText {
			found = true
		}
		messages = append(messages, pyjson.NewObject("role", e.role, "content", e.content))
	}
	if !found {
		messages = append(messages, pyjson.NewObject("role", "user", "content", currentText))
	}
	return messages
}

func formatGuardNotice(base, notice string) string {
	if pytext.Strip(base) == "" {
		return strings.TrimLeft(notice, "\n")
	}
	return notice
}

func buildChatResult(streamOrder bool, msg, reasoning string, used []any, refresh bool, harness any, uiActions, actionProposals []any) *pyjson.Object {
	var out *pyjson.Object
	if streamOrder {
		out = pyjson.NewObject("message", msg, "reasoning", reasoning, "tools", used,
			"refresh", refresh, "suggestions", suggestions(), "harness", harness)
	} else {
		out = pyjson.NewObject("message", msg, "tools", used, "refresh", refresh,
			"suggestions", suggestions(), "harness", harness, "reasoning", reasoning)
	}
	if len(uiActions) > 0 {
		out.Set("ui_actions", uiActions)
	}
	if len(actionProposals) > 0 {
		out.Set("action_proposals", actionProposals)
	}
	return out
}

func buildGuardedChatResult(streamOrder bool, answer, reasoning string, used []any, refresh bool, harness any,
	uiActions, actionProposals []any, guardErr error, continuationCapped bool, emit func(*pyjson.Object)) *pyjson.Object {
	var msg string
	var repGuard, truncated bool
	switch {
	case errors.Is(guardErr, errProseRepetitionDetected):
		collapsed, _ := CollapseTrailingRepetition(answer)
		maxBase := MaxAssistantAnswerRunes - utf8.RuneCountInString(repetitionGuardNotice)
		if utf8.RuneCountInString(collapsed) > maxBase {
			collapsed, _ = TruncateWithNotice(collapsed, maxBase, "")
		}
		notice := formatGuardNotice(collapsed, repetitionGuardNotice)
		msg = collapsed + notice
		if emit != nil {
			emit(pyjson.NewObject("type", "content", "text", notice))
		}
		repGuard = true
	case errors.Is(guardErr, errAnswerLengthExceeded):
		notice := formatGuardNotice(answer, lengthCapNotice)
		maxBase := MaxAssistantAnswerRunes - utf8.RuneCountInString(notice)
		base := answer
		if utf8.RuneCountInString(base) > maxBase {
			base = strings.TrimRightFunc(pytext.Prefix(base, maxBase), pytext.IsSpace)
		}
		notice = formatGuardNotice(base, lengthCapNotice)
		msg = base + notice
		if emit != nil {
			emit(pyjson.NewObject("type", "content", "text", notice))
		}
		truncated = true
	case continuationCapped:
		notice := formatGuardNotice(answer, continuationCapNotice)
		msg = answer + notice
		if utf8.RuneCountInString(msg) > MaxAssistantAnswerRunes {
			msg, _ = TruncateWithNotice(answer, MaxAssistantAnswerRunes, continuationCapNotice)
		}
		if emit != nil {
			emit(pyjson.NewObject("type", "content", "text", notice))
		}
		truncated = true
	default:
		msg = answer
	}
	out := buildChatResult(streamOrder, msg, reasoning, used, refresh, harness, uiActions, actionProposals)
	if repGuard {
		out.Set("repetition_guard", true)
	}
	if truncated {
		out.Set("answer_truncated", true)
	}
	return out
}

func appendGuardedDelta(answer, text string, guard *ProseGuard) (string, error) {
	if err := guard.Feed(text); err != nil {
		if errors.Is(err, errProseRepetitionDetected) {
			return answer + text, err
		}
		if rem := MaxAssistantAnswerRunes - pytext.Len(answer); rem > 0 {
			return answer + pytext.Prefix(text, rem), err
		}
		return answer, err
	}
	return answer + text, nil
}
