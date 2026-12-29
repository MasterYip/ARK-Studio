// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

// Antigravity sub-agent transcript reconciliation, background task matching, and AgentTranscript serving.

import (
	"strings"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
)

// ------------------------------------------------------------ AgentTranscript

// agyChildRef identifies an Antigravity sub-agent from its invoke_subagent call.
type agyChildRef struct {
	convID string
	logURI string
}

// antigravityChildRef extracts the sub-agent reference of an invoke_subagent
// call in a session's transcript (including historical Antigravity turns after
// switching to another harness).
func antigravityChildRef(platform string, call *pyjson.Object) (agyChildRef, bool) {
	if call == nil {
		return agyChildRef{}, false
	}
	id := strOr(call.Value("id"))
	name := pytext.Lower(strOr(call.Value("name")))
	task, _ := call.Value("task").(*pyjson.Object)
	input := objOr(call.Value("input"))
	// Never hijack sub-agent calls belonging to Codex, Claude, Gemini, or DSH.
	if name == "spawn_agent" || strings.HasPrefix(id, "codex-") || strings.HasPrefix(id, "toolu_") ||
		strings.HasPrefix(id, "gemini-") || strings.HasPrefix(id, "dsh-") {
		return agyChildRef{}, false
	}
	if task != nil && strOr(task.Value("subagent_type")) == "Codex sub-agent" {
		return agyChildRef{}, false
	}
	if (name == "agent" || name == "task") && !strings.HasPrefix(id, "agy-") {
		return agyChildRef{}, false
	}
	isAgyPlatform := pytext.Lower(platform) == PlatformAntigravity
	isAgyID := strings.HasPrefix(id, "agy-")
	hasAgyRef := input.Has("conversation_id") || input.Has("log_uri") || (task != nil && task.Has("log_uri"))
	isAgentTask := task != nil && pytext.Lower(strOr(task.Value("type"))) == "agent"
	isSubagent := name == "invoke_subagent" ||
		(name == "subagents" && (isAgyPlatform || isAgyID || hasAgyRef)) ||
		(isAgentTask && (isAgyPlatform || isAgyID || hasAgyRef))
	if !isSubagent {
		return agyChildRef{}, false
	}
	convID := strOr(input.Value("conversation_id"))
	if convID == "" && task != nil {
		if tid := strOr(task.Value("id")); nativeIDRe.MatchString(tid) && !strings.HasPrefix(tid, "agy-") {
			convID = tid
		}
	}
	logURI := strOr(input.Value("log_uri"))
	if logURI == "" && task != nil {
		logURI = strOr(task.Value("log_uri"))
	}
	return agyChildRef{convID: convID, logURI: logURI}, true
}

func (m *Manager) antigravityProcessAlive(s *Session) (bool, time.Time) {
	m.mu.Lock()
	platform := pytext.Lower(strOr(s.Meta.Value("platform")))
	p := s.proc
	acpSt := agyACPStateLocked(s)
	procStart := maxRFC3339Time(
		strOr(s.Meta.Value("started_at")),
		strOr(s.Meta.Value("continued_at")),
		strOr(s.Meta.Value("resumed_natively_at")),
	)
	m.mu.Unlock()
	if platform != PlatformAntigravity || p == nil || !p.running() {
		return false, time.Time{}
	}
	// In ACP mode the server process stays alive across turn boundaries and
	// continues owning async sub-agents and daemon background tasks until the
	// process itself exits. Use process start time (not per-turn turnAt) as the
	// staleness floor so sub-agents spawned in turn N remain live in turn N+1.
	if acpSt != nil {
		if !procStart.IsZero() {
			return true, procStart
		}
		var at time.Time
		if v, ok := agyLive.Load(s); ok {
			st := v.(*agyLiveState)
			st.mu.Lock()
			if st.proc == p {
				at = st.turnAt
			}
			st.mu.Unlock()
		}
		return true, at
	}
	var at time.Time
	if v, ok := agyLive.Load(s); ok {
		st := v.(*agyLiveState)
		st.mu.Lock()
		if st.proc == p {
			at = st.turnAt
		}
		st.mu.Unlock()
	}
	if at.IsZero() {
		at = procStart
	}
	return true, at
}

// antigravityReconcileTranscript heals Antigravity invoke_subagent items in
// the cached transcript builder using the parent and child disk transcripts
// (fixes historical and ACP sessions where agy omitted rawOutput/subagent_info).
func (m *Manager) antigravityReconcileTranscript(s *Session, b *transcriptBuilder) bool {
	if s == nil || b == nil {
		return false
	}
	m.mu.Lock()
	platform := pytext.Lower(strOr(s.Meta.Value("platform")))
	parentConv := s.antigravity.native
	if platform == PlatformAntigravity {
		parentConv = firstNonEmpty(strOr(s.Meta.Value("native_session_id")), s.antigravity.native, strOr(s.Meta.Value("native_id")))
	}
	m.mu.Unlock()
	geminiDir := agyGeminiDir()
	alive, turnAt := m.antigravityProcessAlive(s)

	used := map[string]bool{}
	var itemWakes map[string]string
	var itemWakeIdx map[string]int
	itemWakes, itemWakeIdx, fallbackParentConv := agyCollectItemWakes(b.items, parentConv, parentConv, used)
	wakes := map[string]string{}
	for cid, at := range agyParentWakes(fallbackParentConv, geminiDir) {
		if cid != parentConv && cid != fallbackParentConv {
			wakes[cid] = at
		}
	}
	for cid, at := range itemWakes {
		agyMergeWakeTime(wakes, cid, at)
	}
	managed := agyManagedStatesFromItems(b.items)
	if pm := agyParentManagedStates(fallbackParentConv, geminiDir); len(pm) > 0 {
		agyMergeManagedStates(managed, pm)
	}
	changed := agySynthesizeOrphanSubagents(b, fallbackParentConv, geminiDir, wakes, managed, used, alive, turnAt)
	// Track the latest authoritative 0-active manage_subagents(list) snapshot and
	// explicit "Killed roles:" notices so even subagents whose conversation_id could
	// not be resolved from disk never stay stuck as running after being killed/cleared.
	lastZeroListIdx := -1
	lastZeroListAt := ""
	killedRoleIdx := map[string]int{}
	killedRoleAt := map[string]string{}
	for idx, it := range b.items {
		if it == nil || it.Value("type") != "tool" || pytext.Lower(strOr(it.Value("name"))) != "manage_subagents" || strOr(it.Value("status")) == "error" {
			continue
		}
		in := objOr(it.Value("input"))
		action := pytext.Lower(firstString(in, "Action", "action"))
		at := strOr(or(it.Value("completed_at"), it.Value("at")))
		outText := strOr(it.Value("output"))
		switch action {
		case "list", "":
			if rows, complete := agyParseManageSubagentsList(outText); complete && len(rows) == 0 {
				lastZeroListIdx = idx
				lastZeroListAt = at
			}
		case "kill":
			for _, role := range agyExtractKilledRoles(outText) {
				key := strings.ToLower(role)
				killedRoleIdx[key] = idx
				killedRoleAt[key] = at
			}
		case "kill_all":
			lastZeroListIdx = idx
			lastZeroListAt = at
		}
	}

	for idx, it := range b.items {
		typ := it.Value("type")
		isInvoke := typ == "tool" && pytext.Lower(strOr(it.Value("name"))) == "invoke_subagent"
		isSynthTask := typ == "task" && func() bool {
			t, _ := it.Value("task").(*pyjson.Object)
			return t != nil && pytext.Lower(strOr(t.Value("type"))) == "agent" && strings.HasPrefix(strOr(it.Value("id")), "agy-subagent-")
		}()
		if !isInvoke && !isSynthTask {
			continue
		}
		input := objOr(it.Value("input"))
		task, _ := it.Value("task").(*pyjson.Object)
		ref, _ := antigravityChildRef(PlatformAntigravity, it)

		// 1. Recover missing conversation_id / log_uri from parent transcript.jsonl.
		if isInvoke && ref.convID == "" && ref.logURI == "" {
			pConv := firstNonEmpty(agyConvFromToolID(strOr(it.Value("id"))), parentConv)
			var minCreatedAt time.Time
			if alive {
				if callAt, ok := agyParseTime(strOr(it.Value("at"))); ok {
					minCreatedAt = callAt.Add(-agySubagentResolveSlack)
				}
			}
			if entry, ok := agyResolveParentSubagentSince(pConv, geminiDir, input, used, minCreatedAt); ok {
				ref.convID = entry.ConversationID
				ref.logURI = entry.LogURI
				if ref.convID != "" {
					used[ref.convID] = true
					input.Set("conversation_id", ref.convID)
					if task != nil {
						task.Set("id", ref.convID)
					}
					b.agyRememberSubagent(ref.convID, it, task)
				}
				if ref.logURI != "" {
					input.Set("log_uri", ref.logURI)
					if task != nil {
						task.Set("log_uri", ref.logURI)
					}
				}
				if entry.Role != "" && strOr(input.Value("description")) == "" {
					input.Set("description", truncate(entry.Role, maxTaskText)).Set("role", truncate(entry.Role, maxTaskText))
					if task != nil {
						task.Set("description", truncate(entry.Role, maxTaskText))
					}
				}
				if entry.TypeName != "" && strOr(input.Value("subagent_type")) == "" {
					input.Set("subagent_type", truncate(entry.TypeName, 80)).Set("type_name", truncate(entry.TypeName, 80))
					if task != nil {
						task.Set("subagent_type", truncate(entry.TypeName, 80))
					}
				}
				changed = true
			}
		}

		// 2. Reconcile status & metrics from child disk transcript + manage_subagents + kill map.
		if task == nil {
			continue
		}
		ms, hasManaged := managed[ref.convID]
		if hasManaged && ms.LogURI != "" && ref.logURI == "" {
			ref.logURI = ms.LogURI
			input.Set("log_uri", ms.LogURI)
			task.Set("log_uri", ms.LogURI)
			changed = true
		}
		curStatus := agyNormalizeStatus(strOr(task.Value("status")))
		curReason := pytext.Lower(strOr(task.Value("reason")))
		wakeAt := wakes[ref.convID]
		effIdx := idx
		if wIdx, ok := itemWakeIdx[ref.convID]; ok && (isSynthTask || wIdx > effIdx) {
			effIdx = wIdx
		}
		childPath := agyChildPath(ref.logURI, ref.convID)
		prompt := firstString(input, "prompt", "Prompt")
		if !agyAllowChildReread(curStatus, curReason, wakeAt, childPath, ref.convID, prompt, task) {
			continue
		}
		// Check if manage_subagents killed this child before its conversation_id was known.
		if ref.convID != "" && b.agy.killed != nil {
			if killedAt, wasKilled := b.agy.killed[ref.convID]; wasKilled && !agyHasPostKillActivity(childPath, ref.convID, prompt, killedAt) {
				if curStatus != "stopped" || curReason != "killed" {
					task.Set("status", "stopped").Set("reason", "killed")
					if killedAt != nil && !pyjson.Truthy(task.Value("ended_at")) {
						task.Set("ended_at", killedAt)
					}
					changed = true
				}
				continue
			}
		}
		if childPath != "" {
			c := agyChildFor(childPath, ref.convID)
			c.mu.Lock()
			c.sync(firstString(input, "prompt", "Prompt"))
			cst := c.state()
			c.mu.Unlock()
			if hasManaged {
				agyApplyManagedStateWithWake(&cst, ms, wakeAt)
			}
			status, reason := agyEffectiveStatus(cst.Status, cst.LastAt, alive, turnAt)
			if reason == "" {
				reason = cst.Reason
			}
			if status != "" && status != curStatus {
				// Allow re-activating a terminal subagent back to running only
				// when the parent process is alive and the child transcript has
				// fresh SYSTEM_MESSAGE/USER_INPUT/PLANNER_RESPONSE activity newer
				// than ended_at.
				if curStatus != "" && curStatus != "running" && status == "running" {
					canReactivate := false
					if alive {
						if lastT, ok1 := agyParseTime(cst.LastActiveAt); ok1 {
							endedAtStr := strOr(task.Value("ended_at"))
							if endedAtStr == "" {
								if !turnAt.IsZero() && lastT.After(turnAt) {
									canReactivate = true
								}
							} else if endT, ok2 := agyParseTime(endedAtStr); ok2 && lastT.After(endT) {
								canReactivate = true
							}
						}
					}
					if !canReactivate {
						continue
					}
				}
				task.Set("status", status)
				if status == "running" {
					task.Delete("ended_at")
					task.Delete("reason")
				} else {
					ended := cst.EndedAt
					if ended == "" {
						ended = cst.LastAt
					}
					if ended != "" {
						task.Set("ended_at", ended)
					}
					if reason != "" {
						task.Set("reason", reason)
					} else if status == "completed" {
						task.Delete("reason")
					}
				}
				changed = true
			}
			if cst.Model != "" && strOr(task.Value("model")) != cst.Model {
				task.Set("model", cst.Model)
				input.Set("model", cst.Model)
				changed = true
			}
			if cst.TotalTokens > 0 && intOr(task.Value("total_tokens"), 0) != cst.TotalTokens {
				task.Set("total_tokens", cst.TotalTokens)
				changed = true
			}
			if cst.Last != "" {
				last := truncate(cst.Last, maxTaskText)
				if strOr(task.Value("last")) != last {
					task.Set("last", last)
					changed = true
				}
			}
			if cst.LastMessage != "" {
				sum := codexSummary(cst.LastMessage)
				if strOr(task.Value("summary")) != sum {
					task.Set("summary", sum)
					changed = true
				}
			}
		} else if hasManaged && ms.Status != "" && ms.Status != "running" {
			if ms.Status != curStatus {
				task.Set("status", ms.Status)
				if ended := firstNonEmpty(ms.LastAt, ms.ObservedAt); ended != "" {
					task.Set("ended_at", ended)
				}
				if ms.Detail != "" {
					task.Set("reason", ms.Detail)
				} else if ms.Status == "completed" {
					task.Delete("reason")
				}
				changed = true
			}
			if ms.Detail != "" {
				last := truncate(ms.Detail, maxTaskText)
				if strOr(task.Value("last")) != last {
					task.Set("last", last)
					changed = true
				}
			}
		} else if curStatus == "running" {
			stale := !alive
			reason := "interrupted"
			endedAt := ""
			if !stale && !turnAt.IsZero() {
				if stAt := strOr(or(task.Value("started_at"), it.Value("at"))); stAt != "" {
					if t, err := time.Parse(time.RFC3339Nano, stAt); err == nil && t.Before(turnAt.Add(-5*time.Second)) {
						stale = true
					}
				}
			}
			if !stale && effIdx < lastZeroListIdx {
				stale = true
				reason = "not_active"
				endedAt = lastZeroListAt
			}
			if !stale {
				roleKey := strings.ToLower(firstString(input, "Role", "role", "description"))
				if roleKey != "" {
					if kIdx, ok := killedRoleIdx[roleKey]; ok && effIdx < kIdx {
						stale = true
						reason = "killed"
						endedAt = killedRoleAt[roleKey]
					}
				}
			}
			if stale {
				task.Set("status", "stopped").Set("reason", reason)
				if !pyjson.Truthy(task.Value("ended_at")) {
					if endedAt == "" {
						if !turnAt.IsZero() {
							endedAt = turnAt.UTC().Format(time.RFC3339Nano)
						} else {
							endedAt = firstNonEmpty(strOr(task.Value("started_at")), strOr(it.Value("at")), NowISO())
						}
					}
					if endedAt != "" {
						task.Set("ended_at", endedAt)
					}
				}
				changed = true
			}
		}
	}

	// 3. Reconcile Antigravity background command tasks against disk transcript
	// and live process state so finished or prior-process tasks never linger as running.
	if m.reconcileAgyBgTasks(b, geminiDir, parentConv, alive, turnAt) {
		changed = true
	}
	if changed {
		b.childEvents++
	}
	return changed
}

func agyMatchDiskTaskByDesc(task *pyjson.Object, diskTasks []agyBgTask) (agyBgTask, bool) {
	desc := strings.TrimSpace(strOr(task.Value("description")))
	if len(desc) < 12 {
		return agyBgTask{}, false
	}
	probe := desc
	if len(probe) > 64 {
		probe = probe[:64]
	}
	probe = strings.ToLower(probe)
	for i := len(diskTasks) - 1; i >= 0; i-- {
		dt := diskTasks[i]
		dDesc := strings.ToLower(strings.TrimSpace(dt.Description))
		if dDesc == "" {
			continue
		}
		if strings.Contains(dDesc, probe) || strings.Contains(probe, dDesc) {
			return dt, true
		}
	}
	return agyBgTask{}, false
}

func (m *Manager) reconcileAgyBgTasks(b *transcriptBuilder, geminiDir, parentConv string, alive bool, turnAt time.Time) bool {
	var running []*pyjson.Object
	for _, it := range b.items {
		typ := it.Value("type")
		if typ != "tool" && typ != "task" {
			continue
		}
		task, _ := it.Value("task").(*pyjson.Object)
		if task == nil || !taskRunning(strOr(task.Value("status"))) {
			continue
		}
		name := pytext.Lower(strOr(it.Value("name")))
		if name == "invoke_subagent" {
			continue
		}
		kind := pytext.Lower(strOr(task.Value("type")))
		if kind == "agent" && name != "run_workflow" && name != "swarm" {
			continue
		}
		running = append(running, it)
	}
	if len(running) == 0 {
		return false
	}
	var diskTasks []agyBgTask
	var diskByID map[string]agyBgTask
	if parentConv != "" {
		if tasks := agyBgTasks(geminiDir, parentConv); len(tasks) > 0 {
			diskTasks = tasks
			diskByID = make(map[string]agyBgTask, len(tasks))
			for _, t := range tasks {
				if t.TaskID != "" {
					diskByID[t.TaskID] = t
				}
			}
		}
	}
	changed := false
	for _, it := range running {
		task, _ := it.Value("task").(*pyjson.Object)
		tid := strOr(task.Value("id"))
		dt, found := diskByID[tid]
		if !found && len(diskTasks) > 0 {
			dt, found = agyMatchDiskTaskByDesc(task, diskTasks)
			if found && dt.TaskID != "" && dt.TaskID != tid {
				if b.tasks != nil && b.tasks[tid] == task {
					delete(b.tasks, tid)
				}
				task.Set("id", dt.TaskID)
				if b.tasks == nil {
					b.tasks = map[string]*pyjson.Object{}
				}
				b.tasks[dt.TaskID] = task
				changed = true
			}
		}
		if found && !taskRunning(dt.Status) {
			task.Set("status", dt.Status)
			if dt.EndedAt != "" {
				task.Set("ended_at", dt.EndedAt)
			}
			if dt.ExitCode != nil {
				task.Set("exit_code", int64(*dt.ExitCode))
			}
			if dt.Summary != "" {
				task.Set("summary", truncate(dt.Summary, maxTaskText))
			}
			if dt.LastOutput != "" {
				task.Set("last", truncate(dt.LastOutput, maxTaskText))
			}
			changed = true
			continue
		}
		stale := !alive
		if !stale && !turnAt.IsZero() {
			if stAt := strOr(or(task.Value("started_at"), it.Value("at"))); stAt != "" {
				if t, err := time.Parse(time.RFC3339Nano, stAt); err == nil && t.Before(turnAt.Add(-5*time.Second)) {
					stale = true
				}
			}
		}
		if stale {
			task.Set("status", "stopped").Set("reason", "interrupted")
			changed = true
		}
	}
	if changed {
		b.childEvents++
	}
	return changed
}

// antigravityAgentTranscript is AgentTranscript for an Antigravity sub-agent:
// its own transcript.jsonl rendered incrementally.
func (m *Manager) antigravityAgentTranscript(s *Session, agent string, ref agyChildRef, call *pyjson.Object, o TranscriptOptions) (*pyjson.Object, error) {
	input := objOr(call.Value("input"))
	task, _ := call.Value("task").(*pyjson.Object)
	prompt := firstString(input, "prompt", "Prompt")
	alive, turnAt := m.antigravityProcessAlive(s)
	if ref.convID == "" && ref.logURI == "" {
		m.mu.Lock()
		platform := pytext.Lower(strOr(s.Meta.Value("platform")))
		parentConv := s.antigravity.native
		if platform == PlatformAntigravity {
			parentConv = firstNonEmpty(strOr(s.Meta.Value("native_session_id")), s.antigravity.native, strOr(s.Meta.Value("native_id")))
		}
		m.mu.Unlock()
		parentConv = firstNonEmpty(agyConvFromToolID(strOr(call.Value("id"))), parentConv)
		var minCreatedAt time.Time
		if alive {
			if callAt, ok := agyParseTime(strOr(call.Value("at"))); ok {
				minCreatedAt = callAt.Add(-agySubagentResolveSlack)
			}
		}
		if entry, ok := agyResolveParentSubagentSince(parentConv, agyGeminiDir(), input, nil, minCreatedAt); ok {
			ref.convID = entry.ConversationID
			ref.logURI = entry.LogURI
		}
	}

	var data, found *pyjson.Object
	var st agyChildState
	status, reason := "", ""
	path := agyChildPath(ref.logURI, ref.convID)
	if path != "" {
		c := agyChildFor(path, ref.convID)
		c.mu.Lock()
		c.sync(prompt)
		st = c.state()
		status, reason = agyEffectiveStatus(st.Status, st.LastAt, alive, turnAt)
		// Respect terminal states already reconciled from manage_subagents (kill,
		// errored, idle->completed) while the parent process is still running.
		if status == "running" && task != nil {
			if ts := agyNormalizeStatus(strOr(task.Value("status"))); ts == "stopped" || ts == "failed" || ts == "completed" {
				r := strOr(task.Value("reason"))
				if ts == "failed" || ts == "completed" || r == "killed" {
					endedAt := strOr(task.Value("ended_at"))
					if !agyChildNewerThanManaged(st.LastAt, agyManagedSubagentState{Status: ts, LastAt: endedAt}) {
						status, reason = ts, r
					}
				}
			}
		}
		shown := "stopped"
		if status == "running" {
			shown = "running"
		}
		in := TranscriptInput{SessionID: s.ID, Status: shown, Platform: PlatformAntigravity}
		if c.lastObj == nil || c.lastKey != shown {
			c.lastObj, c.lastKey = c.b.finalize(in), shown
		}
		data = c.lastObj.Copy()
		if o.Item != "" && c.b.tools[o.Item] != nil {
			found = c.b.tools[o.Item].Copy()
			if urls := c.b.toolImages[o.Item]; len(urls) > 0 {
				list := make([]any, len(urls))
				for i, u := range urls {
					list[i] = u
				}
				found.Set("image_data", list)
			}
		}
		c.mu.Unlock()
	} else {
		if task != nil {
			st.Status = agyNormalizeStatus(strOr(task.Value("status")))
			st.LastMessage = strOr(task.Value("summary"))
			st.Reason = strOr(task.Value("reason"))
			st.Model = strOr(task.Value("model"))
		}
		status, reason = agyEffectiveStatus(st.Status, "", alive, turnAt)
		notice := "Antigravity's transcript file for this sub-agent is not on this server."
		shown := "stopped"
		if status == "running" {
			shown = "running"
			notice = "Waiting for Antigravity sub-agent transcript."
		}
		b := newTranscriptBuilder(TranscriptInput{Platform: PlatformAntigravity, Prompt: prompt})
		data = b.finalize(TranscriptInput{SessionID: s.ID, Status: shown, Platform: PlatformAntigravity, Notice: notice})
	}
	if reason == "" {
		reason = st.Reason
	}
	agentTask := pyjson.NewObject()
	if task != nil {
		agentTask = task.Copy()
	}
	agentTask.Set("status", status)
	if reason != "" {
		agentTask.Set("reason", reason)
	}
	if st.EndedAt != "" && status != "running" {
		agentTask.Set("ended_at", st.EndedAt)
	}
	if st.Model != "" {
		agentTask.Set("model", st.Model)
	}
	if st.TotalTokens > 0 {
		agentTask.Set("total_tokens", st.TotalTokens)
	}
	if st.Last != "" {
		agentTask.Set("last", truncate(st.Last, maxTaskText))
	}
	if st.LastMessage != "" {
		agentTask.Set("summary", codexSummary(st.LastMessage))
	}
	model := st.Model
	if model == "" {
		model = strOr(input.Value("model"))
	}
	descVal := input.Value("description")
	subTypeVal := input.Value("subagent_type")
	if task != nil {
		if strOr(descVal) == "" {
			descVal = task.Value("description")
		}
		if strOr(subTypeVal) == "" {
			subTypeVal = task.Value("subagent_type")
		}
	}
	data.Set("signature", strOr(data.Value("signature"))+"|"+status+"|"+reason)
	data.Set("agent", pyjson.NewObject("id", agent, "name", call.Value("name"), "description", descVal,
		"subagent_type", subTypeVal, "model", model, "status", status, "reason", reason,
		"conversation_id", ref.convID, "log_uri", ref.logURI, "task", agentTask, "output", lastChars(st.LastMessage, 4000)))
	return shapeTranscript(data, found, o), nil
}
