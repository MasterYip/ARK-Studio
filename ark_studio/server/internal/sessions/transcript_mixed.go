// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"regexp"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
)

var (
	agyBrokenRe            = regexp.MustCompile(`^\{\s*"event"\s*:\s*"(?:init|step_update|result|ark_agy_subagent|ark_agy_bg_task|user|warning)"`)
	dshBrokenOnlyTypeRe    = regexp.MustCompile(`^\{\s*"type"\s*:\s*"(?:session|text|final)"`)
	agyUniversalNoiseRe    = regexp.MustCompile(`^(?:AGY_ERROR:|Waiting for authentication|Or, paste the authorization code|Fetching available models|Error: authentication interrupted)`)
	geminiUniversalNoiseRe = regexp.MustCompile(`^(?:Warning: (?:Windows \d+ detected|Basic terminal detected|256-color support|True ?color)|Ripgrep is not available|Loaded cached credentials|YOLO mode is enabled|Error when talking to Gemini API)`)
	codexBannerRe          = regexp.MustCompile(`(?i)^\s*OpenAI Codex v`)
)

func (b *transcriptBuilder) defaultHarness() string {
	switch {
	case b.codexMode:
		return "codex"
	case b.geminiMode:
		return "gemini"
	case b.antigravityMode:
		return PlatformAntigravity
	case b.dshMode:
		return "dsh"
	case b.opencodeMode:
		return "opencode"
	default:
		return ""
	}
}

// resetTurnState clears per-turn streaming and harness tracking state at a new
// user input boundary so prior turns never bleed into subsequent turns or
// switched harnesses.
func (b *transcriptBuilder) resetTurnState() {
	b.reasoningStream = false
	b.turnHarness = ""
	b.codexDone = false
	b.codexSpeaker = ""
	b.codexUsageNumber = false
	b.agy.open = nil
	b.agy.said = false
	b.geminiOpen = nil
	b.dshResetOpen()
	b.opencodeResetStderrTool()
}

// platformEventLine dispatches a stdout JSON event line through strictly
// guarded harness parsers so any N×N harness switch parses identically with no
// cross-protocol mis-consumption or raw JSON leakage.
func (b *transcriptBuilder) platformEventLine(line string, at any) bool {
	text := pytext.Strip(line)
	if !strings.HasPrefix(text, "{") {
		return false
	}
	obj, ok := jsonLineObject(text)
	if !ok {
		return b.brokenEventLine(text, at)
	}
	if b.antigravityEventObj(obj, at) {
		return true
	}
	if b.opencodeEventObj(obj, at) {
		return true
	}
	if b.codexEventObj(obj, at) {
		return true
	}
	if b.claudeStreamObj(obj, at) {
		return true
	}
	if b.geminiEventObj(obj, at) {
		return true
	}
	if b.dshEventObj(obj, at) {
		return true
	}
	return false
}

// brokenEventLine handles JSON event lines truncated by the log line limit in
// specificity order (Antigravity → Codex → Gemini → DSH → Claude) so no broad
// regex intercepts another harness's truncated tool_result.
func (b *transcriptBuilder) brokenEventLine(text string, at any) bool {
	if agyBrokenRe.MatchString(text) || (b.antigravityMode && strings.HasPrefix(text, `{"event":`)) {
		b.seenAgy = true
		b.turnHarness = PlatformAntigravity
		return true
	}
	if codexBrokenRe.MatchString(text) {
		b.seenCodex = true
		b.turnHarness = "codex"
		if m := codexBrokenIDRe.FindStringSubmatch(text); m != nil {
			if tool := b.tools["codex-"+m[1]]; tool != nil && tool.Value("status") == "running" {
				tool.Set("status", "ok").Set("output", "(output too long; see the raw log)").Set("completed_at", at)
			}
		}
		return true
	}
	if b.opencodeBrokenLine(text, at) {
		return true
	}
	if geminiBrokenRe.MatchString(text) {
		hasGeminiID := geminiBrokenIDRe.MatchString(text)
		hasGeminiHint := hasGeminiID || strings.Contains(text, `"tool_name"`) ||
			strings.Contains(text, `"timestamp"`) || strings.Contains(text, `"delta"`)
		hasOtherID := dshBrokenCallIDRe.MatchString(text) || brokenToolUseRe.MatchString(text)
		if hasGeminiHint || (!hasOtherID && (b.turnHarness == "gemini" || (b.turnHarness == "" && b.geminiMode))) {
			b.seenGemini = true
			b.turnHarness = "gemini"
			if m := geminiBrokenIDRe.FindStringSubmatch(text); m != nil {
				if tool := b.tools["gemini-"+m[1]]; tool != nil && tool.Value("status") == "running" &&
					strings.Contains(text, `"tool_result"`) {
					tool.Set("status", "ok").Set("output", "(output too long; see the raw log)").Set("completed_at", at)
				}
			}
			return true
		}
	}
	if dshBrokenRe.MatchString(text) {
		hasDSHHint := dshBrokenCallIDRe.MatchString(text) || strings.Contains(text, `"sessionId"`) ||
			strings.Contains(text, `"phase"`) || dshBrokenOnlyTypeRe.MatchString(text)
		hasOtherID := geminiBrokenIDRe.MatchString(text) || brokenToolUseRe.MatchString(text)
		if hasDSHHint || (!hasOtherID && (b.turnHarness == "dsh" || (b.turnHarness == "" && b.dshMode))) {
			b.seenDsh = true
			b.turnHarness = "dsh"
			if m := dshBrokenCallIDRe.FindStringSubmatch(text); m != nil {
				if tool := b.tools["dsh-"+m[1]]; tool != nil && tool.Value("status") == "running" &&
					strings.Contains(text, `"tool_result"`) {
					tool.Set("status", "ok").Set("output", "(output too long; see the raw log)").Set("completed_at", at)
				}
			}
			return true
		}
	}
	if streamLineRe.MatchString(text) {
		b.seenClaude = true
		if b.turnHarness == "" {
			b.turnHarness = "claude"
		}
		b.brokenStreamLine(text, at)
		return true
	}
	return false
}

// handleStderr filters self-identifying noise and reasoning blocks across all
// harnesses before dispatching remaining stderr lines to the current turn's
// harness (falling back to the session's active platform).
func (b *transcriptBuilder) handleStderr(line string, at any) {
	trimmed := pytext.Strip(line)
	if codexNoise(line) {
		b.seenCodex = true
		if b.turnHarness == "" {
			b.turnHarness = "codex"
		}
		return
	}
	if claudeUnrecognizedModelRe.MatchString(line) {
		b.seenClaude = true
		if b.turnHarness == "" {
			b.turnHarness = "claude"
		}
		return
	}
	if agyUniversalNoiseRe.MatchString(line) || agyUniversalNoiseRe.MatchString(trimmed) {
		b.seenAgy = true
		if b.turnHarness == "" {
			b.turnHarness = PlatformAntigravity
		}
		return
	}
	if geminiUniversalNoiseRe.MatchString(line) {
		b.seenGemini = true
		if b.turnHarness == "" {
			b.turnHarness = "gemini"
		}
		return
	}
	if opencodeStepHeaderRe.MatchString(line) {
		b.seenOpenCode = true
		b.turnHarness = "opencode"
		b.opencodeResetStderrTool()
		b.openAssistant = nil
		return
	}
	if reMatches(reasoningMarkerRe, line) {
		b.reasoningStream = true
		if strings.HasPrefix(strings.ToLower(trimmed), "dsh:") && b.turnHarness == "" {
			b.seenDsh = true
			b.turnHarness = "dsh"
		}
		return
	}
	if b.reasoningStream {
		m, s, ok := reSearch(dshEventRe, line)
		if ok && !reasoningTypes[pytext.Lower(reGroup(m, s, 1))] {
			b.reasoningStream = false
		} else {
			b.addNotice(line, at, "reasoning", "stderr")
			return
		}
	}
	if strings.HasPrefix(strings.ToLower(trimmed), "dsh:") {
		b.seenDsh = true
		if b.dshErrorAlreadyShown(line) {
			return
		}
		if b.turnHarness == "" {
			b.turnHarness = "dsh"
		}
	} else if codexBannerRe.MatchString(line) && b.turnHarness == "" {
		b.seenCodex = true
		b.turnHarness = "codex"
	}
	harness := b.turnHarness
	if harness == "" {
		harness = b.defaultHarness()
	}
	switch harness {
	case "codex":
		b.codexStderr(line, at)
	case "gemini":
		b.geminiStderr(line, at)
	case PlatformAntigravity:
		b.antigravityStderr(line, at)
	case "dsh":
		b.dshStderr(line, at, &b.reasoningStream)
	case "opencode":
		b.opencodeStderr(line, at)
	default:
		b.genericStderr(line, at)
	}
}

func (b *transcriptBuilder) codexStderr(line string, at any) {
	if codexNoise(line) {
		return
	}
	marker := pytext.Strip(line)
	low := pytext.Lower(marker)
	switch {
	case b.codexDone:
		return
	case b.codexUsageNumber && reMatches(codexNumberRe, marker):
		b.codexUsageNumber, b.codexDone = false, true
		return
	case low == "tokens used":
		b.codexUsageNumber = true
		return
	case low == "user":
		b.codexSpeaker = "user"
		return
	case low == "codex":
		b.codexSpeaker = "codex"
		return
	case reMatches(codexHeaderRe, line):
		return
	case reMatches(codexErrorRe, line):
		b.addError(line, at, "stderr")
		return
	case strings.HasPrefix(low, "warning:") || strings.HasPrefix(low, "thinking:") || strings.HasPrefix(low, "reasoning:"):
		b.addNotice(line, at, "reasoning", "stderr")
		return
	case b.codexSpeaker == "user":
		return
	case b.codexSpeaker == "codex":
		b.addMessage("assistant", line, at, "stderr", true)
	default:
		b.addNotice(line, at, "info", "stderr")
	}
}

// markAgyTask records a task object as Antigravity-owned for scoped settlement.
func (b *transcriptBuilder) markAgyTask(task *pyjson.Object) {
	if b == nil || task == nil {
		return
	}
	if b.agy.ownedTasks == nil {
		b.agy.ownedTasks = map[*pyjson.Object]bool{}
	}
	b.agy.ownedTasks[task] = true
}

func (b *transcriptBuilder) isAgyOwnedItem(it, task *pyjson.Object) bool {
	if task != nil && b.agy.ownedTasks != nil && b.agy.ownedTasks[task] {
		return true
	}
	if it != nil {
		if strings.HasPrefix(strOr(it.Value("id")), "agy-") ||
			strings.HasPrefix(strOr(it.Value("tool_use_id")), "agy-") {
			return true
		}
		if pytext.Lower(strOr(it.Value("name"))) == "invoke_subagent" {
			return true
		}
	}
	if task != nil {
		tid := strOr(task.Value("id"))
		if strings.HasPrefix(tid, "agy-") || strings.HasPrefix(tid, "swarm:") || strings.HasPrefix(tid, "swarm-") {
			return true
		}
	}
	return false
}

// antigravityEventObj parses one strictly guarded Antigravity stream-json
// event object across any active platform.
func (b *transcriptBuilder) antigravityEventObj(obj *pyjson.Object, at any) bool {
	if obj.Has("type") {
		return false
	}
	switch pytext.Lower(strOr(obj.Value("event"))) {
	case "init":
		if !obj.Has("init") && !obj.Has("conversation_id") && !b.antigravityMode {
			return false
		}
		b.seenAgy = true
		b.turnHarness = PlatformAntigravity
		b.agySettleAgents(at)
		if b.agy.seenStep {
			b.agy.afterInit = true
		}
		b.agy.open, b.agy.said = nil, false
		return true
	case "step_update":
		st, ok := obj.Value("step_update").(*pyjson.Object)
		if !ok {
			return false
		}
		b.seenAgy = true
		b.turnHarness = PlatformAntigravity
		b.agyStep(st, at)
		return true
	case "ark_agy_subagent":
		b.seenAgy = true
		b.turnHarness = PlatformAntigravity
		b.agySubagentEvent(obj, at)
		return true
	case "ark_agy_bg_task":
		b.seenAgy = true
		b.turnHarness = PlatformAntigravity
		applyAgyBgTaskEvent(b, obj, at)
		return true
	case "result":
		res, ok := obj.Value("result").(*pyjson.Object)
		if !ok {
			return false
		}
		b.seenAgy = true
		b.turnHarness = PlatformAntigravity
		if u, ok := res.Value("usage").(*pyjson.Object); ok {
			if n := b.agyTurnUsage(strOr(res.Value("conversation_id")), u); n.Len() > 0 && pyjson.Truthy(n.Value("total_tokens")) {
				b.handleEvents([]*pyjson.Object{usageEvent(n)}, at, "stdout")
			}
		}
		outcome, reason := antigravityResult(res)
		if outcome == "done" && !b.agy.said {
			if resp := strOr(res.Value("response")); pytext.Strip(resp) != "" {
				b.agyText(-1, resp, at)
			}
		}
		if outcome == "error" && reason != "interrupted" {
			b.agyErrorOnce(reason, at)
		}
		b.openAssistant, b.agy.open, b.agy.said = nil, nil, false
		return true
	case "user", "warning":
		if !obj.Has("conversation_id") && !b.antigravityMode && !b.seenAgy && !b.agy.seenStep {
			return false
		}
		b.seenAgy = true
		if b.turnHarness == "" {
			b.turnHarness = PlatformAntigravity
		}
		return true
	}
	return false
}

// settleFinishedHarnesses settles still-running tasks owned by the active
// harness once the session reaches a terminal state, and always settles
// historical tasks owned by harnesses that the session has switched away from.
func (b *transcriptBuilder) settleFinishedHarnesses(in TranscriptInput) {
	terminal := in.Status == "stopped" || in.Status == "errored"
	if (b.codexMode && terminal) || (!b.codexMode && b.seenCodex) {
		b.codexSettle(nil)
	}
	if (b.antigravityMode && terminal) || (!b.antigravityMode && b.seenAgy) {
		b.agySettleAgents(nil)
	}
	if (b.geminiMode && terminal) || (!b.geminiMode && b.seenGemini) {
		b.geminiSettleTasks(nil)
	}
}
