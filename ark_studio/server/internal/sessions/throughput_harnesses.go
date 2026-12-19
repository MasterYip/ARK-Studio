// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

// Harness-specific wire-event observers for the real-time throughput engine
// (T-0720 Phase 1 & Phase 2). Covers all 7 harness categories:
//   1. Claude Code (partial stream_event in-memory bypass + standard stream-json)
//   2. Codex (app-server JSON-RPC item/*/delta & thread/tokenUsage/updated + exec --json)
//   3. Gemini CLI (stream-json delta:true + native ms timestamps + tool_use freeze)
//   4. OpenCode (run --format json step_finish + retry/background_wait freeze + reasoning rule)
//   5. Antigravity (ACP agent_message_chunk & agent_thought_chunk + `-p` cumulative diff)
//   6. DSH (step_start/step_end + tool_call/tool_result freeze)
//   7. Generic ACP (acp:<id>, shares ACP observer with graceful estimated fallback)

import (
	"math"
	"strings"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
)

// isClaudeStreamEventLine quickly identifies Claude `--include-partial-messages`
// stream_event lines so process.go can consume them in-memory without writing stdout.jsonl.
func isClaudeStreamEventLine(text string) bool {
	trimmed := strings.TrimSpace(text)
	if !strings.HasPrefix(trimmed, "{") || !strings.Contains(trimmed, `"stream_event"`) {
		return false
	}
	obj, ok := jsonLineObject(trimmed)
	return ok && strOr(obj.Value("type")) == "stream_event"
}

// observeThroughputRaw consumes one raw stdout line for the session's throughput
// tracker. proto is "codex_app", "acp", "claude_stream", or "" (auto-detect).
func (m *Manager) observeThroughputRaw(s *Session, proto, text string) {
	trimmed := strings.TrimSpace(text)
	if !strings.HasPrefix(trimmed, "{") {
		return
	}
	obj, ok := jsonLineObject(trimmed)
	if !ok {
		return
	}
	var summary *pyjson.Object
	switch proto {
	case "codex_app":
		summary = m.observeCodexAppThroughput(s, obj)
	case "acp":
		summary = m.observeACPThroughput(s, obj)
	case "claude_stream":
		summary = m.observeClaudeStreamEvent(s, obj)
	default:
		summary = m.observeGenericThroughput(s, obj)
	}
	if summary != nil {
		m.persistThroughputSummary(s, summary)
	}
}

func (m *Manager) observeClaudeStreamEvent(s *Session, obj *pyjson.Object) *pyjson.Object {
	if pyjson.Truthy(obj.Value("parent_tool_use_id")) {
		return nil
	}
	ev := objOr(obj.Value("event"))
	if ev == nil || ev.Len() == 0 {
		return nil
	}
	tr := m.getThroughputTracker(s, true)
	tr.mu.Lock()
	defer tr.mu.Unlock()
	wallNow := tr.now()
	eff := tr.resolveTime(wallNow, time.Time{})
	tr.setHarnessModel("claude", strOr(objOr(ev.Value("message")).Value("model")))
	switch strOr(ev.Value("type")) {
	case "message_start":
		tr.ensureTurnLocked(eff, wallNow)
		if tr.phase == "tool_executing" {
			tr.leaveToolLocked(eff, wallNow, "")
		}
		tr.claudePartialOut = 0
		tr.stepStart, tr.stepToolNs = eff, 0
	case "content_block_delta":
		delta := objOr(ev.Value("delta"))
		var chunk string
		switch strOr(delta.Value("type")) {
		case "text_delta":
			chunk = strOr(delta.Value("text"))
		case "thinking_delta":
			chunk = strOr(delta.Value("thinking"))
		case "input_json_delta":
			chunk = strOr(delta.Value("partial_json"))
		}
		if chunk != "" {
			tr.claudeSawPartial = true
			tr.onStreamDeltaLocked(eff, wallNow, chunk, true)
		}
	case "message_delta":
		if u, ok := ev.Value("usage").(*pyjson.Object); ok {
			if out, ok := pyIntValue(u.Value("output_tokens")); ok && out > tr.claudePartialOut {
				delta := out - tr.claudePartialOut
				tr.claudePartialOut = out
				tr.claudeSawPartial = true
				tr.onReportedStepLocked(eff, wallNow, delta, 0, false)
			}
		}
		if strOr(objOr(ev.Value("delta")).Value("stop_reason")) == "tool_use" {
			tr.enterToolLocked(eff, wallNow, "claude_tool_use")
		}
	case "message_stop":
		tr.claudePartialOut = 0
	}
	return nil
}

func (m *Manager) observeCodexAppThroughput(s *Session, obj *pyjson.Object) *pyjson.Object {
	method := strOr(obj.Value("method"))
	if method == "" {
		return nil
	}
	p := objOr(obj.Value("params"))
	if thread := strOr(p.Value("threadId")); thread != "" {
		m.mu.Lock()
		st := codexStateLocked(s)
		main := ""
		if st != nil {
			main = strOr(st.Value("thread"))
		}
		m.mu.Unlock()
		if main != "" && thread != main {
			return nil // ignore sub-agent thread
		}
	}
	tr := m.getThroughputTracker(s, true)
	tr.mu.Lock()
	defer tr.mu.Unlock()
	wallNow := tr.now()
	eff := tr.resolveTime(wallNow, time.Time{})
	tr.setHarnessModel("codex", "")

	if obj.Has("id") && strings.Contains(strings.ToLower(method), "approval") {
		tr.enterToolLocked(eff, wallNow, "approval_"+pyjson.Str(obj.Value("id")))
		return nil
	}
	switch method {
	case "turn/started":
		tr.beginTurnLocked(eff, wallNow)
	case "item/agentMessage/delta", "item/reasoning/textDelta", "item/reasoning/summaryTextDelta":
		tr.onStreamDeltaLocked(eff, wallNow, strOr(p.Value("delta")), true)
	case "item/started":
		it := objOr(p.Value("item"))
		if isCodexToolItemType(strOr(it.Value("type"))) {
			tr.enterToolLocked(eff, wallNow, strOr(it.Value("id")))
		}
	case "item/completed":
		it := objOr(p.Value("item"))
		itType := strOr(it.Value("type"))
		if isCodexToolItemType(itType) {
			tr.leaveToolLocked(eff, wallNow, strOr(it.Value("id")))
		} else if !tr.sawStreamDelta && (itType == "agentMessage" || itType == "reasoning") {
			if txt := strOr(it.Value("text")); txt != "" {
				raw := estimateTokensRaw(txt)
				tr.turnRawEstOut += raw
				tr.stepRawEstOut += raw
				tr.turnEstOut += raw * tr.calibFactor
				tr.hasAnyActivity = true
			}
		}
	case "serverRequest/resolved":
		tr.leaveToolLocked(eff, wallNow, "approval_"+pyjson.Str(p.Value("requestId")))
	case "thread/tokenUsage/updated":
		last := objOr(objOr(p.Value("tokenUsage")).Value("last"))
		// Codex outputTokens already includes reasoningOutputTokens.
		if out, ok := pyIntValue(last.Value("outputTokens")); ok && out > 0 {
			tr.onReportedStepLocked(eff, wallNow, out, 0, true)
		}
	case "turn/completed":
		turn := objOr(p.Value("turn"))
		st := strOr(turn.Value("status"))
		partial := st == "interrupted" || st == "failed"
		return tr.settleTurnLocked(eff, wallNow, tr.turnReportedOut, tr.turnReportedOut > 0, partial)
	}
	return nil
}

func (m *Manager) observeACPThroughput(s *Session, obj *pyjson.Object) *pyjson.Object {
	method := strOr(obj.Value("method"))
	tr := m.getThroughputTracker(s, true)
	if method == "" && obj.Has("id") {
		id, ok := pyIntValue(obj.Value("id"))
		if !ok {
			return nil
		}
		key := itoa(int(id))
		m.mu.Lock()
		st := agyACPStateLocked(s)
		reqMethod := ""
		if st != nil {
			if note, ok := agyACPPendingLocked(st).Value(key).(*pyjson.Object); ok {
				reqMethod = strOr(note.Value("method"))
			}
		}
		m.mu.Unlock()
		if reqMethod != "session/prompt" {
			return nil
		}
		tr.mu.Lock()
		defer tr.mu.Unlock()
		wallNow := tr.now()
		eff := tr.resolveTime(wallNow, time.Time{})
		res := objOr(obj.Value("result"))
		partial := obj.Has("error") || strOr(res.Value("stopReason")) == "cancelled"
		var outTokens int64
		hasRep := false
		if u, ok := res.Value("usage").(*pyjson.Object); ok {
			// ACP outputTokens already includes thoughtTokens.
			if n, ok := pyIntValue(u.Value("outputTokens")); ok && n > 0 {
				outTokens, hasRep = n, true
			}
		}
		return tr.settleTurnLocked(eff, wallNow, outTokens, hasRep, partial)
	}

	tr.mu.Lock()
	defer tr.mu.Unlock()
	wallNow := tr.now()
	eff := tr.resolveTime(wallNow, time.Time{})
	switch method {
	case "session/request_permission":
		tr.enterToolLocked(eff, wallNow, "perm_"+pyjson.Str(obj.Value("id")))
	case "session/update":
		upd := objOr(objOr(obj.Value("params")).Value("update"))
		switch strOr(upd.Value("sessionUpdate")) {
		case "agent_message_chunk", "agent_thought_chunk":
			text := strOr(objOr(upd.Value("content")).Value("text"))
			if text == "" {
				text = strOr(upd.Value("text"))
			}
			tr.onStreamDeltaLocked(eff, wallNow, text, true)
		case "tool_call", "tool_call_update":
			callID := strOr(upd.Value("toolCallId"))
			switch pytext.Lower(strOr(upd.Value("status"))) {
			case "completed", "done", "success", "failed", "error", "cancelled", "canceled":
				tr.leaveToolLocked(eff, wallNow, callID)
			default:
				tr.enterToolLocked(eff, wallNow, callID)
			}
		case "usage_update":
			u := objOr(upd.Value("usage"))
			if u.Len() == 0 {
				u = upd
			}
			if n, ok := pyIntValue(u.Value("outputTokens")); ok && n > 0 {
				tr.onReportedStepLocked(eff, wallNow, n, 0, false)
			}
		}
	}
	return nil
}

func (m *Manager) observeGenericThroughput(s *Session, obj *pyjson.Object) *pyjson.Object {
	m.mu.Lock()
	platform := normalizeThroughputHarness(strOr(s.Meta.Value("platform")))
	m.mu.Unlock()

	if evName := strOr(obj.Value("event")); evName != "" && (platform == PlatformAntigravity || evName == "step_update") {
		return m.observeAntigravityStreamThroughput(s, obj, evName)
	}
	evType := strOr(obj.Value("type"))
	if evType == "" {
		return nil
	}
	switch {
	case platform == "gemini" || (evType == "message" && obj.Has("delta")) || (evType == "result" && obj.Has("stats")):
		return m.observeGeminiThroughput(s, obj, evType)
	case platform == "opencode" || evType == "step_start" || evType == "step_finish" || evType == "background_wait" || evType == "retry":
		return m.observeOpenCodeThroughput(s, obj, evType)
	case platform == "dsh" || evType == "status" || evType == "tool_call" || evType == "final":
		return m.observeDSHThroughput(s, obj, evType)
	case platform == "codex" || strings.HasPrefix(evType, "turn.") || strings.HasPrefix(evType, "item."):
		return m.observeCodexExecThroughput(s, obj, evType)
	default:
		return m.observeClaudeThroughput(s, obj, evType)
	}
}

func (m *Manager) observeClaudeThroughput(s *Session, obj *pyjson.Object, evType string) *pyjson.Object {
	if pyjson.Truthy(obj.Value("parent_tool_use_id")) {
		return nil
	}
	tr := m.getThroughputTracker(s, true)
	tr.mu.Lock()
	defer tr.mu.Unlock()
	wallNow := tr.now()
	eff := tr.resolveTime(wallNow, time.Time{})
	tr.setHarnessModel("claude", "")

	switch evType {
	case "system":
		sub := strOr(obj.Value("subtype"))
		if sub == "init" {
			tr.setHarnessModel("claude", strOr(obj.Value("model")))
		} else if sub == "thinking_tokens" && !tr.claudeSawPartial {
			var delta int64
			if d, ok := pyIntValue(obj.Value("estimated_tokens_delta")); ok && d > 0 {
				delta = d
			} else if est, ok := pyIntValue(obj.Value("estimated_tokens")); ok && est > tr.claudeThinkingEst {
				delta, tr.claudeThinkingEst = est-tr.claudeThinkingEst, est
			}
			if delta > 0 {
				tr.onEstimatedCountLocked(eff, wallNow, float64(delta), true)
			}
		}
	case "assistant":
		msg := objOr(obj.Value("message"))
		if model := strOr(msg.Value("model")); model != "" {
			tr.setHarnessModel("claude", model)
		}
		if u, ok := msg.Value("usage").(*pyjson.Object); ok {
			if out, ok := pyIntValue(u.Value("output_tokens")); ok && out > 0 {
				msgID := strOr(msg.Value("id"))
				if msgID == "" {
					msgID = strOr(obj.Value("uuid"))
				}
				if prev := tr.claudeMsgOut[msgID]; out > prev {
					tr.claudeMsgOut[msgID] = out
					if !tr.claudeSawPartial {
						tr.onReportedStepLocked(eff, wallNow, out-prev, 0, true)
					}
				}
			}
		}
		sawTool := false
		for _, blk := range objects(msg.Value("content")) {
			if strOr(blk.Value("type")) == "tool_use" {
				if !sawTool {
					delete(tr.activeTools, "claude_tool_use")
					sawTool = true
				}
				tr.enterToolLocked(eff, wallNow, strOr(blk.Value("id")))
			}
		}
	case "user":
		msg := objOr(obj.Value("message"))
		for _, blk := range objects(msg.Value("content")) {
			if strOr(blk.Value("type")) == "tool_result" {
				delete(tr.activeTools, "claude_tool_use")
				tr.leaveToolLocked(eff, wallNow, strOr(blk.Value("tool_use_id")))
			}
		}
	case "result":
		var outTokens int64
		hasRep := false
		if u, ok := obj.Value("usage").(*pyjson.Object); ok {
			if n, ok := pyIntValue(u.Value("output_tokens")); ok && n > 0 {
				outTokens, hasRep = n, true
			}
		}
		return tr.settleTurnLocked(eff, wallNow, outTokens, hasRep, pyjson.Truthy(obj.Value("is_error")))
	}
	return nil
}

func (m *Manager) observeCodexExecThroughput(s *Session, obj *pyjson.Object, evType string) *pyjson.Object {
	tr := m.getThroughputTracker(s, true)
	tr.mu.Lock()
	defer tr.mu.Unlock()
	wallNow := tr.now()
	eff := tr.resolveTime(wallNow, time.Time{})
	tr.setHarnessModel("codex", "")

	switch evType {
	case "turn.started":
		tr.beginTurnLocked(eff, wallNow)
	case "item.started":
		it := objOr(obj.Value("item"))
		if isCodexToolItemType(strOr(it.Value("type"))) {
			tr.enterToolLocked(eff, wallNow, strOr(it.Value("id")))
		}
	case "item.completed":
		it := objOr(obj.Value("item"))
		itType := strOr(it.Value("type"))
		if isCodexToolItemType(itType) {
			tr.leaveToolLocked(eff, wallNow, strOr(it.Value("id")))
		} else if itType == "agent_message" || itType == "reasoning" {
			if txt := strOr(it.Value("text")); txt != "" {
				tr.ensureTurnLocked(eff, wallNow)
				raw := estimateTokensRaw(txt)
				tr.turnRawEstOut += raw
				tr.turnEstOut += raw * tr.calibFactor
				tr.hasAnyActivity = true
				tr.lastWallEventAt, tr.updatedMs = wallNow, wallNow.UnixMilli()
			}
		}
	case "turn.completed":
		var outTokens int64
		hasRep := false
		if u, ok := obj.Value("usage").(*pyjson.Object); ok {
			// output_tokens already includes reasoning_output_tokens.
			if n, ok := pyIntValue(u.Value("output_tokens")); ok && n > 0 {
				outTokens, hasRep = n, true
			}
		}
		return tr.settleTurnLocked(eff, wallNow, outTokens, hasRep, false)
	case "turn.failed", "turn.interrupted":
		return tr.settleTurnLocked(eff, wallNow, 0, false, true)
	}
	return nil
}

func (m *Manager) observeGeminiThroughput(s *Session, obj *pyjson.Object, evType string) *pyjson.Object {
	tr := m.getThroughputTracker(s, true)
	tr.mu.Lock()
	defer tr.mu.Unlock()
	wallNow := tr.now()
	eff := tr.resolveTime(wallNow, parseNativeTimestamp(obj.Value("timestamp")))
	tr.setHarnessModel("gemini", strOr(obj.Value("model")))

	switch evType {
	case "init":
		tr.setHarnessModel("gemini", strOr(obj.Value("model")))
	case "message":
		switch strOr(obj.Value("role")) {
		case "user":
			tr.beginTurnLocked(eff, wallNow)
		case "assistant":
			if content := strOr(obj.Value("content")); content != "" {
				tr.onStreamDeltaLocked(eff, wallNow, content, pyjson.Truthy(obj.Value("delta")))
			}
		}
	case "tool_use":
		tr.enterToolLocked(eff, wallNow, strOr(obj.Value("tool_id")))
	case "tool_result":
		tr.leaveToolLocked(eff, wallNow, strOr(obj.Value("tool_id")))
	case "result":
		stats := objOr(obj.Value("stats"))
		var outTokens int64
		hasRep := false
		if n, ok := pyIntValue(stats.Value("output_tokens")); ok && n > 0 {
			outTokens, hasRep = n, true
		}
		return tr.settleTurnLocked(eff, wallNow, outTokens, hasRep, pytext.Lower(strOr(obj.Value("status"))) == "error")
	}
	return nil
}

func (m *Manager) observeOpenCodeThroughput(s *Session, obj *pyjson.Object, evType string) *pyjson.Object {
	tr := m.getThroughputTracker(s, true)
	tr.mu.Lock()
	defer tr.mu.Unlock()
	wallNow := tr.now()
	eff := tr.resolveTime(wallNow, parseNativeTimestamp(obj.Value("timestamp")))
	tr.setHarnessModel("opencode", "")
	part := objOr(obj.Value("part"))

	switch evType {
	case "step_start":
		tr.ensureTurnLocked(eff, wallNow)
		if tr.phase == "tool_executing" {
			tr.leaveToolLocked(eff, wallNow, "")
		}
		tr.stepStart, tr.stepToolNs, tr.stepRawEstOut = eff, 0, 0
	case "reasoning", "text":
		tr.ensureTurnLocked(eff, wallNow)
		if tr.phase == "tool_executing" {
			tr.leaveToolLocked(eff, wallNow, "")
		}
		if txt := strOr(part.Value("text")); txt != "" {
			raw := estimateTokensRaw(txt)
			tr.turnRawEstOut += raw
			tr.stepRawEstOut += raw
			tr.turnEstOut += raw * tr.calibFactor
			tr.hasAnyActivity = true
		}
		tr.lastWallEventAt, tr.updatedMs = wallNow, wallNow.UnixMilli()
	case "tool_use":
		callID := strOr(part.Value("id"))
		if callID == "" {
			callID = strOr(part.Value("partID"))
		}
		state := objOr(part.Value("state"))
		st := pytext.Lower(strOr(state.Value("status")))
		if st == "running" || st == "pending" || st == "" {
			tr.enterToolLocked(eff, wallNow, callID)
		} else {
			if tr.phase == "tool_executing" {
				tr.leaveToolLocked(eff, wallNow, callID)
			} else if tObj := objOr(state.Value("time")); tObj.Len() > 0 {
				t0, ok0 := pyIntValue(tObj.Value("start"))
				t1, ok1 := pyIntValue(tObj.Value("end"))
				if ok0 && ok1 && t1 > t0 {
					ns := (t1 - t0) * int64(time.Millisecond)
					tr.turnToolWaitNs += ns
					tr.stepToolNs += ns
				}
			} else if !tr.lastEventAt.IsZero() && eff.After(tr.lastEventAt) {
				ns := eff.Sub(tr.lastEventAt).Nanoseconds()
				tr.turnToolWaitNs += ns
				tr.stepToolNs += ns
			}
			tr.lastEventAt, tr.lastWallEventAt = eff, wallNow
		}
	case "retry", "background_wait":
		tr.enterToolLocked(eff, wallNow, evType)
	case "step_finish":
		if tr.phase == "tool_executing" {
			tr.leaveToolLocked(eff, wallNow, "")
		}
		if effOut := openCodeEffectiveOutput(objOr(part.Value("tokens"))); effOut > 0 {
			tr.onReportedStepLocked(eff, wallNow, effOut, 0, true)
		}
		switch pytext.Lower(strOr(part.Value("reason"))) {
		case "stop", "end_turn", "length":
			return tr.settleTurnLocked(eff, wallNow, tr.turnReportedOut, tr.turnReportedOut > 0, false)
		}
	case "error":
		return tr.settleTurnLocked(eff, wallNow, tr.turnReportedOut, tr.turnReportedOut > 0, true)
	}
	if evType == "step_start" || evType == "reasoning" || evType == "text" {
		tr.lastEventAt = eff
	}
	return nil
}

func (m *Manager) observeAntigravityStreamThroughput(s *Session, obj *pyjson.Object, evName string) *pyjson.Object {
	tr := m.getThroughputTracker(s, true)
	tr.mu.Lock()
	defer tr.mu.Unlock()
	wallNow := tr.now()
	eff := tr.resolveTime(wallNow, time.Time{})
	tr.setHarnessModel(PlatformAntigravity, "")

	switch evName {
	case "init":
		tr.setHarnessModel(PlatformAntigravity, strOr(objOr(obj.Value("init")).Value("model")))
	case "step_update":
		su := objOr(obj.Value("step_update"))
		stepType := pytext.Lower(strOr(su.Value("step_type")))
		state := strings.ToUpper(strOr(su.Value("state")))
		stepKey := "agy_" + pyjson.Str(su.Value("step_index"))
		switch stepType {
		case "user_input":
			tr.beginTurnLocked(eff, wallNow)
		case "agent_response", "thinking":
			if delta := strOr(su.Value("text_delta")); delta != "" {
				tr.onStreamDeltaLocked(eff, wallNow, delta, state == "ACTIVE")
			}
			if state == "DONE" {
				if u, ok := su.Value("usage").(*pyjson.Object); ok {
					// output_tokens already includes thinking_tokens.
					if out, ok := pyIntValue(u.Value("output_tokens")); ok && out > 0 {
						var hint time.Duration
						if ds, ok := pyFloatValue(su.Value("duration_seconds")); ok && ds > 0 && ds < 1800 {
							hint = time.Duration(ds * float64(time.Second))
						}
						tr.onReportedStepLocked(eff, wallNow, out, hint, true)
					}
				}
			}
		case "tool", "subagent":
			if state == "ACTIVE" {
				tr.enterToolLocked(eff, wallNow, stepKey)
			} else if state == "DONE" || state == "ERROR" {
				tr.leaveToolLocked(eff, wallNow, stepKey)
			}
		}
	case "result":
		res := objOr(obj.Value("result"))
		convID := strOr(res.Value("conversation_id"))
		if convID == "" {
			convID = "_default"
		}
		var turnOut int64
		hasRep := false
		if u, ok := res.Value("usage").(*pyjson.Object); ok {
			// `agy -p` result.usage is session-cumulative and output_tokens includes thinking_tokens.
			if cumOut, ok := pyIntValue(u.Value("output_tokens")); ok && cumOut > 0 {
				if prev := tr.agyConvCumOut[convID]; prev > 0 && cumOut >= prev {
					turnOut = cumOut - prev
				} else {
					turnOut = cumOut
				}
				tr.agyConvCumOut[convID] = cumOut
				hasRep = turnOut > 0
			}
		}
		st := strings.ToUpper(strOr(res.Value("status")))
		return tr.settleTurnLocked(eff, wallNow, turnOut, hasRep, st != "" && st != "SUCCESS")
	}
	return nil
}

func (m *Manager) observeDSHThroughput(s *Session, obj *pyjson.Object, evType string) *pyjson.Object {
	tr := m.getThroughputTracker(s, true)
	tr.mu.Lock()
	defer tr.mu.Unlock()
	wallNow := tr.now()
	eff := tr.resolveTime(wallNow, time.Time{})
	tr.setHarnessModel("dsh", "")

	switch pytext.Lower(evType) {
	case "status":
		switch pytext.Lower(strOr(obj.Value("phase"))) {
		case "turn_start":
			tr.beginTurnLocked(eff, wallNow)
		case "step_start":
			tr.ensureTurnLocked(eff, wallNow)
			if tr.phase == "tool_executing" {
				tr.leaveToolLocked(eff, wallNow, "")
			}
			tr.stepStart, tr.stepToolNs, tr.stepRawEstOut = eff, 0, 0
		case "step_end":
			if tr.phase == "tool_executing" {
				tr.leaveToolLocked(eff, wallNow, "")
			}
			if u, ok := obj.Value("usage").(*pyjson.Object); ok {
				// DSH outputTokens already includes reasoningTokens.
				if out, ok := pyIntValue(u.Value("outputTokens")); ok && out > 0 {
					tr.onReportedStepLocked(eff, wallNow, out, 0, true)
				}
			}
		case "turn_end":
			reasonKind := pytext.Lower(strOr(objOr(obj.Value("reason")).Value("kind")))
			return tr.settleTurnLocked(eff, wallNow, tr.turnReportedOut, tr.turnReportedOut > 0, reasonKind != "" && reasonKind != "completed")
		}
	case "thinking", "text":
		tr.ensureTurnLocked(eff, wallNow)
		if txt := strOr(obj.Value("text")); txt != "" {
			raw := estimateTokensRaw(txt)
			tr.turnRawEstOut += raw
			tr.stepRawEstOut += raw
			tr.turnEstOut += raw * tr.calibFactor
			tr.hasAnyActivity = true
		}
		tr.lastWallEventAt, tr.updatedMs = wallNow, wallNow.UnixMilli()
	case "tool_call":
		tr.enterToolLocked(eff, wallNow, strOr(obj.Value("callId")))
	case "tool_result":
		tr.leaveToolLocked(eff, wallNow, strOr(obj.Value("callId")))
	case "final":
		reasonKind := pytext.Lower(strOr(objOr(obj.Value("reason")).Value("kind")))
		return tr.settleTurnLocked(eff, wallNow, tr.turnReportedOut, tr.turnReportedOut > 0, reasonKind != "" && reasonKind != "completed")
	}
	return nil
}

func isCodexToolItemType(t string) bool {
	switch strings.ToLower(strings.TrimSpace(t)) {
	case "commandexecution", "command_execution", "filechange", "file_change",
		"mcptoolcall", "mcp_tool_call", "websearch", "web_search",
		"imagegeneration", "image_generation", "dynamictoolcall", "dynamic_tool_call",
		"collabagenttoolcall", "collab_agent_tool_call":
		return true
	}
	return false
}

// openCodeEffectiveOutput resolves whether OpenCode's `reasoning` is separate
// from or included within `output` via total self-consistency (design doc §2.1).
func openCodeEffectiveOutput(tokens *pyjson.Object) int64 {
	if tokens == nil || tokens.Len() == 0 {
		return 0
	}
	in, _ := pyIntValue(tokens.Value("input"))
	out, _ := pyIntValue(tokens.Value("output"))
	reas, _ := pyIntValue(tokens.Value("reasoning"))
	tot, _ := pyIntValue(tokens.Value("total"))
	cache := objOr(tokens.Value("cache"))
	cr, _ := pyIntValue(cache.Value("read"))
	cw, _ := pyIntValue(cache.Value("write"))
	if tot > 0 && out > 0 && reas > 0 {
		if diff := (in + out + reas + cr + cw) - tot; diff >= -2 && diff <= 2 {
			return out + reas
		}
	}
	if out >= reas {
		return out
	}
	return reas
}

func normalizeThroughputHarness(platform string) string {
	return strings.ToLower(strings.TrimSpace(platform))
}

func estimateTokensRaw(s string) float64 {
	var ascii, cjk, other float64
	for _, r := range s {
		switch {
		case r < 128:
			ascii++
		case isCJKRune(r):
			cjk++
		default:
			other++
		}
	}
	return ascii/4.0 + cjk*0.85 + other*0.65
}

func isCJKRune(r rune) bool {
	return (r >= 0x4E00 && r <= 0x9FFF) || (r >= 0x3400 && r <= 0x4DBF) ||
		(r >= 0x20000 && r <= 0x2A6DF) || (r >= 0xF900 && r <= 0xFAFF) ||
		(r >= 0x3000 && r <= 0x30FF) || (r >= 0xAC00 && r <= 0xD7AF) ||
		(r >= 0xFF00 && r <= 0xFFEF)
}

func parseNativeTimestamp(v any) time.Time {
	switch x := v.(type) {
	case int64:
		if x > 1_000_000_000_000 {
			return time.UnixMilli(x).UTC()
		}
		if x > 1_000_000_000 {
			return time.Unix(x, 0).UTC()
		}
	case float64:
		if x > 1e12 {
			return time.UnixMilli(int64(x)).UTC()
		}
		if x > 1e9 {
			return time.Unix(int64(x), 0).UTC()
		}
	case string:
		if s := strings.TrimSpace(x); s != "" {
			if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
				return t.UTC()
			}
			if t, err := time.Parse("2006-01-02T15:04:05.000", s); err == nil {
				return t.UTC()
			}
		}
	}
	return time.Time{}
}

func pyFloatValue(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return 0, false
		}
		return x, true
	case int64:
		return float64(x), true
	case int:
		return float64(x), true
	}
	return 0, false
}

func clampFloat(v, lo, hi float64) float64 { return math.Max(lo, math.Min(hi, v)) }
func round1(v float64) float64             { return math.Round(v*10) / 10 }
func round2(v float64) float64             { return math.Round(v*100) / 100 }
func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}
