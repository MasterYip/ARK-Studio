// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

// Antigravity live sub-agent activity observer, background watcher loop, and post-turn settlement.

import (
	"encoding/json"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
)

// ------------------------------------------------------------ live watcher

type agyTrackedSubagent struct {
	CallID         string
	ConversationID string
	LogURI         string
	Role           string
	TypeName       string
	Prompt         string
	StartedAt      string
	Killed         bool
	Managed        agyManagedSubagentState
}

type agyLiveState struct {
	mu         sync.Mutex
	proc       *process
	turnAt     time.Time
	ended      bool
	watching   bool
	hasBgTools bool
	convID     string
	geminiDir  string
	agents     []*agyTrackedSubagent
	byCall     map[string]*agyTrackedSubagent
	byConv     map[string]*agyTrackedSubagent
	seen       map[string]string
}

var (
	agyLive sync.Map // *Session -> *agyLiveState
	// agyLiveEvery is how often a running Antigravity turn's sub-agents are polled.
	agyLiveEveryMu sync.Mutex
	agyLiveEvery   = 3 * time.Second
	// agyRolloutSettle gives agy a brief moment to flush final sub-agent lines on exit.
	agyRolloutSettle = 250 * time.Millisecond
)

func getAgyLiveEvery() time.Duration {
	agyLiveEveryMu.Lock()
	defer agyLiveEveryMu.Unlock()
	return agyLiveEvery
}

func setAgyLiveEvery(d time.Duration) time.Duration {
	agyLiveEveryMu.Lock()
	defer agyLiveEveryMu.Unlock()
	old := agyLiveEvery
	agyLiveEvery = d
	return old
}

func agySubagentLine(a *agyTrackedSubagent, st agyChildState, status, reason, endedAt string, live bool) string {
	ev := map[string]any{
		"event":             "ark_agy_subagent",
		"call_id":           a.CallID,
		"conversation_id":   a.ConversationID,
		"log_uri":           a.LogURI,
		"role":              a.Role,
		"type_name":         a.TypeName,
		"model":             st.Model,
		"status":            status,
		"reason":            reason,
		"last":              st.Last,
		"summary":           codexSummary(st.LastMessage),
		"input_tokens":      st.InputTokens,
		"output_tokens":     st.OutputTokens,
		"cache_read_tokens": st.CacheReadTokens,
		"total_tokens":      st.TotalTokens,
		"started_at":        strOr(or(st.StartedAt, a.StartedAt)),
		"ended_at":          endedAt,
	}
	if live {
		ev["live"] = true
	}
	raw, _ := json.Marshal(ev)
	return string(raw)
}

func getAgyLiveState(s *Session, p *process) *agyLiveState {
	if v, ok := agyLive.Load(s); ok {
		st := v.(*agyLiveState)
		st.mu.Lock()
		same := st.proc == p && !st.ended
		st.mu.Unlock()
		if same {
			return st
		}
	}
	st := &agyLiveState{
		proc:   p,
		turnAt: time.Now(),
		byCall: map[string]*agyTrackedSubagent{},
		byConv: map[string]*agyTrackedSubagent{},
		seen:   map[string]string{},
	}
	agyLive.Store(s, st)
	return st
}

// observeAntigravityActivity inspects Antigravity stdout lines to track
// launched sub-agents and run a lightweight watcher that mirrors their disk
// transcript progress onto the session log while the turn runs.
func (m *Manager) observeAntigravityActivity(s *Session, line string) {
	if !strings.Contains(line, `"init"`) && !strings.Contains(line, `"invoke_subagent"`) &&
		!strings.Contains(line, `"send_message"`) &&
		!strings.Contains(line, `"subagent_info"`) && !strings.Contains(line, `"manage_subagents"`) &&
		!strings.Contains(line, `"run_command"`) && !strings.Contains(line, `"schedule"`) &&
		!strings.Contains(line, `"run_workflow"`) && !strings.Contains(line, `"swarm"`) &&
		!strings.Contains(line, `"manage_task"`) {
		return
	}
	m.mu.Lock()
	ours := strings.EqualFold(strOr(s.Meta.Value("platform")), PlatformAntigravity)
	p := s.proc
	m.mu.Unlock()
	if !ours {
		return
	}
	obj, ok := jsonLineObject(pytext.Strip(line))
	if !ok {
		return
	}
	switch pytext.Lower(strOr(obj.Value("event"))) {
	case "init":
		// Record turn start time and conversation id for sub-agent and background-task scans.
		st := getAgyLiveState(s, p)
		st.mu.Lock()
		if cid := strOr(obj.Value("conversation_id")); cid != "" {
			st.convID = cid
		}
		if st.geminiDir == "" {
			st.geminiDir = agyGeminiDir()
		}
		st.mu.Unlock()
	case "step_update":
		su, _ := obj.Value("step_update").(*pyjson.Object)
		if su == nil {
			return
		}
		stepType := pytext.Lower(strOr(su.Value("step_type")))
		info, _ := su.Value("tool_info").(*pyjson.Object)
		name := pytext.Lower(strOr(su.Value("tool_name")))
		if name == "" && info != nil {
			name = pytext.Lower(strOr(info.Value("name")))
		}
		state := pytext.Upper(strOr(su.Value("state")))

		isBgCapable := name == "run_command" || name == "schedule" || name == "run_workflow" || name == "swarm"
		if (isBgCapable && state != "ERROR") || (name == "manage_task" && (state == "ACTIVE" || state == "DONE")) {
			st := getAgyLiveState(s, p)
			st.mu.Lock()
			if isBgCapable {
				st.hasBgTools = true
			}
			if cid := strOr(su.Value("conversation_id")); cid != "" {
				st.convID = cid
			}
			if st.geminiDir == "" {
				st.geminiDir = agyGeminiDir()
			}
			convID, geminiDir := st.convID, st.geminiDir
			alive := st.proc != nil && st.proc.running() && !st.ended
			if convID != "" && (st.hasBgTools || len(st.agents) > 0) && !st.watching && alive {
				st.watching = true
				go m.watchAntigravitySubagents(s, st)
			}
			st.mu.Unlock()
			if name == "manage_task" && state == "DONE" && convID != "" && alive {
				go m.antigravityTasksScan(s, convID, geminiDir, true)
			}
			return
		}

		if stepType == "subagent" || name == "invoke_subagent" {
			sub, _ := su.Value("subagent_info").(*pyjson.Object)
			var list []any
			if sub != nil {
				list, _ = sub.Value("subagents").([]any)
			}
			if len(list) == 0 {
				// agy acp omits subagent_info/rawOutput on invoke_subagent; still
				// register the call from parameters so watchAntigravitySubagents
				// resolves its child conversation_id from parent transcript.jsonl.
				if state == "ERROR" {
					return
				}
				var params *pyjson.Object
				if info != nil {
					params, _ = info.Value("parameters").(*pyjson.Object)
				}
				list = []any{pyjson.NewObject(
					"role", firstString(params, "Role", "role", "description"),
					"type_name", firstString(params, "TypeName", "type_name", "subagent_type"),
					"initial_prompt", firstString(params, "Prompt", "prompt", "initial_prompt"),
				)}
			}
			conv := strOr(su.Value("conversation_id"))
			stepIdx, _ := pyIntValue(su.Value("step_index"))
			st := getAgyLiveState(s, p)
			st.mu.Lock()
			if conv != "" && st.convID == "" {
				st.convID = conv
			}
			if st.geminiDir == "" {
				st.geminiDir = agyGeminiDir()
			}
			startWatcher := false
			for i, raw := range list {
				sa, ok := raw.(*pyjson.Object)
				if !ok {
					continue
				}
				callID := agySubagentKey(conv, stepIdx, i)
				tr := st.byCall[callID]
				if tr == nil {
					tr = &agyTrackedSubagent{CallID: callID, StartedAt: NowISO()}
					st.byCall[callID] = tr
					st.agents = append(st.agents, tr)
				}
				if v := strOr(sa.Value("role")); v != "" {
					tr.Role = v
				}
				if v := strOr(sa.Value("type_name")); v != "" {
					tr.TypeName = v
				}
				if v := strOr(sa.Value("initial_prompt")); v != "" {
					tr.Prompt = v
				}
				if v := strOr(sa.Value("conversation_id")); v != "" {
					tr.ConversationID = v
					st.byConv[v] = tr
				}
				if v := strOr(sa.Value("log_uri")); v != "" {
					tr.LogURI = v
				}
				if state == "ERROR" {
					tr.Killed = true
				}
				if (tr.ConversationID != "" || tr.LogURI != "" || st.convID != "") && state != "ERROR" {
					startWatcher = true
				}
			}
			if startWatcher && !st.watching && st.proc != nil && st.proc.running() && !st.ended {
				st.watching = true
				go m.watchAntigravitySubagents(s, st)
			}
			st.mu.Unlock()
			return
		}

		if name == "send_message" && state != "ERROR" && info != nil {
			params, _ := info.Value("parameters").(*pyjson.Object)
			recipient := firstString(params, "Recipient", "recipient", "to")
			conv := strOr(su.Value("conversation_id"))
			if recipient == "" || !nativeIDRe.MatchString(recipient) || (conv != "" && recipient == conv) {
				return
			}
			childPath := agyChildPath("", recipient)
			if childPath == "" {
				return
			}
			st := getAgyLiveState(s, p)
			st.mu.Lock()
			if conv != "" && st.convID == "" {
				st.convID = conv
			}
			if st.geminiDir == "" {
				st.geminiDir = agyGeminiDir()
			}
			if st.convID != "" && recipient == st.convID {
				st.mu.Unlock()
				return
			}
			sendAt := firstNonEmpty(strOr(su.Value("created_at")), strOr(obj.Value("at")), NowISO())
			sendT, okSendT := agyParseTime(sendAt)
			tr := st.byConv[recipient]
			if tr == nil {
				tr = &agyTrackedSubagent{
					CallID:         "agy-subagent-" + recipient,
					ConversationID: recipient,
					LogURI:         (&url.URL{Scheme: "file", Path: filepath.ToSlash(childPath)}).String(),
					StartedAt:      sendAt,
				}
				if entry, ok := agyParentEntryForConv(st.convID, st.geminiDir, recipient); ok {
					if entry.Role != "" {
						tr.Role = entry.Role
					}
					if entry.TypeName != "" {
						tr.TypeName = entry.TypeName
					}
					if entry.Prompt != "" {
						tr.Prompt = entry.Prompt
					}
					if entry.LogURI != "" {
						tr.LogURI = entry.LogURI
					}
					if entry.CreatedAt != "" {
						tr.StartedAt = entry.CreatedAt
					}
				}
				st.byCall[tr.CallID] = tr
				st.byConv[recipient] = tr
				st.agents = append(st.agents, tr)
			} else {
				prevAt := firstNonEmpty(tr.Managed.ObservedAt, tr.Managed.LastAt)
				prevT, okPrevT := agyParseTime(prevAt)
				newer := prevAt == "" || (okSendT && okPrevT && sendT.After(prevT)) || (!okPrevT && sendAt != "")
				if tr.Killed && newer {
					tr.Killed = false
				}
				if tr.Managed.Status != "" && tr.Managed.Status != "running" && newer {
					tr.Managed = agyManagedSubagentState{}
				}
				key := tr.CallID
				if key == "" {
					key = recipient
				}
				delete(st.seen, key)
			}
			if !st.watching && st.proc != nil && st.proc.running() && !st.ended {
				st.watching = true
				go m.watchAntigravitySubagents(s, st)
			}
			st.mu.Unlock()
			return
		}

		if name == "manage_subagents" && state == "DONE" && info != nil {
			params, _ := info.Value("parameters").(*pyjson.Object)
			action := pytext.Lower(firstString(params, "Action", "action"))
			v, ok := agyLive.Load(s)
			if !ok {
				return
			}
			st := v.(*agyLiveState)
			st.mu.Lock()
			switch action {
			case "kill":
				for _, cid := range agyParamStrings(params, "ConversationIds", "conversation_ids", "conversationIds", "ConversationId", "conversation_id", "conversationId") {
					if tr := st.byConv[cid]; tr != nil {
						tr.Killed = true
					}
				}
			case "kill_all":
				for _, tr := range st.agents {
					tr.Killed = true
				}
			case "list":
				out, _ := agyToolOutput(info)
				nowAt := NowISO()
				for _, raw := range agyExtractJSONArray(out) {
					elem, ok := raw.(*pyjson.Object)
					if !ok {
						continue
					}
					cid := firstString(elem, "conversationId", "conversation_id", "id")
					if tr := st.byConv[cid]; tr != nil {
						if uri := firstString(elem, "transcript", "log_uri", "logAbsoluteUri"); uri != "" && tr.LogURI == "" {
							tr.LogURI = uri
						}
						if mapped := agyMapManageSubagentState(firstString(elem, "state", "status")); mapped != "" {
							tr.Managed = agyManagedSubagentState{
								Status:     mapped,
								Detail:     firstString(elem, "stateDetail", "state_detail", "error"),
								LastAt:     firstNonEmpty(firstString(elem, "lastStepTime", "last_step_time"), nowAt),
								LogURI:     tr.LogURI,
								ObservedAt: nowAt,
							}
						}
					}
				}
			}
			st.mu.Unlock()
		}
	}
}

func (m *Manager) watchAntigravitySubagents(s *Session, st *agyLiveState) {
	defer func() { _ = recover() }()
	tick := time.NewTicker(getAgyLiveEvery())
	defer tick.Stop()
	for range tick.C {
		alive, floor := m.antigravityProcessAlive(s)
		st.mu.Lock()
		if st.ended || st.proc == nil || !st.proc.running() || !alive || (len(st.agents) == 0 && !st.hasBgTools) {
			st.watching = false
			st.mu.Unlock()
			return
		}
		if floor.IsZero() {
			floor = st.turnAt
		}
		if len(st.agents) > 0 {
			m.antigravitySubagentsScanLocked(s, st, true, floor)
		}
		convID, geminiDir, hasBgTools := st.convID, st.geminiDir, st.hasBgTools
		st.mu.Unlock()
		if hasBgTools && convID != "" {
			m.antigravityTasksScan(s, convID, geminiDir, true)
		}
	}
}

// antigravityAfterACPTurn runs a live sub-agent and background-task scan when
// an ACP session/prompt turn completes while the ACP server process remains
// alive. Running async sub-agents and daemon tasks stay live across turn
// boundaries and are only settled to stopped/interrupted when the ACP process
// actually exits (via antigravityAfterTurn in process.go finish()).
func (m *Manager) antigravityAfterACPTurn(s *Session) {
	m.mu.Lock()
	ours := strings.EqualFold(strOr(s.Meta.Value("platform")), PlatformAntigravity)
	p := s.proc
	m.mu.Unlock()
	if !ours {
		return
	}
	if p == nil || !p.running() {
		m.antigravityAfterTurn(s)
		return
	}
	v, ok := agyLive.Load(s)
	if !ok {
		return
	}
	st := v.(*agyLiveState)
	_, floor := m.antigravityProcessAlive(s)
	st.mu.Lock()
	if st.ended || st.proc != p || !p.running() {
		st.mu.Unlock()
		return
	}
	if floor.IsZero() {
		floor = st.turnAt
	}
	hasAgents := len(st.agents) > 0
	hasBgTools := st.hasBgTools
	if hasAgents {
		m.antigravitySubagentsScanLocked(s, st, true, floor)
	}
	convID, geminiDir := st.convID, st.geminiDir
	if (hasAgents || (hasBgTools && convID != "")) && !st.watching && p.running() && !st.ended {
		st.watching = true
		go m.watchAntigravitySubagents(s, st)
	}
	st.mu.Unlock()
	if hasBgTools && convID != "" {
		m.antigravityTasksScan(s, convID, geminiDir, true)
	}
}

// antigravityAfterTurn runs a final sub-agent and background-task scan when an
// Antigravity turn ends (called from finish in process.go), settling any
// sub-agent or background task still marked running to "stopped" (interrupted).
func (m *Manager) antigravityAfterTurn(s *Session) {
	m.mu.Lock()
	ours := strings.EqualFold(strOr(s.Meta.Value("platform")), PlatformAntigravity)
	m.mu.Unlock()
	if !ours {
		return
	}
	v, ok := agyLive.Load(s)
	if !ok {
		return
	}
	st := v.(*agyLiveState)
	st.mu.Lock()
	st.ended = true
	hasAgents := len(st.agents) > 0
	convID, geminiDir := st.convID, st.geminiDir
	defer func() {
		st.mu.Unlock()
		agyLive.CompareAndDelete(s, st)
	}()
	if !hasAgents && convID == "" {
		return
	}
	if agyRolloutSettle > 0 {
		time.Sleep(agyRolloutSettle)
	}
	if hasAgents {
		m.antigravitySubagentsScanLocked(s, st, false, time.Time{})
	}
	if convID != "" {
		m.antigravityTasksScan(s, convID, geminiDir, false)
	}
}

// agyLiveSubagentIDs snapshots child conversation IDs already tracked by
// watchAntigravitySubagents for s without locking m.mu (preserving st.mu -> m.mu order).
func agyLiveSubagentIDs(s *Session) []string {
	if s == nil {
		return nil
	}
	v, ok := agyLive.Load(s)
	if !ok {
		return nil
	}
	lst := v.(*agyLiveState)
	lst.mu.Lock()
	defer lst.mu.Unlock()
	out := make([]string, 0, len(lst.agents)+len(lst.byConv))
	for _, a := range lst.agents {
		if a.ConversationID != "" {
			out = append(out, a.ConversationID)
		}
	}
	for cid := range lst.byConv {
		if cid != "" {
			out = append(out, cid)
		}
	}
	return out
}

func (m *Manager) recordAgyACPUsedSubagent(s *Session, cid string) {
	if m == nil || s == nil || cid == "" {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if acpSt := agyACPStateLocked(s); acpSt != nil {
		agyACPToolMetaLocked(acpSt, "used_subagents").Set(cid, true)
	}
}

func (m *Manager) agyACPUsedSubagentIDs(s *Session) []string {
	if m == nil || s == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	acpSt := agyACPStateLocked(s)
	if acpSt == nil {
		return nil
	}
	usedObj, _ := acpSt.Value("used_subagents").(*pyjson.Object)
	if usedObj == nil {
		return nil
	}
	keys := usedObj.Keys()
	out := make([]string, 0, len(keys))
	for _, k := range keys {
		if pyjson.Truthy(usedObj.Value(k)) {
			out = append(out, k)
		}
	}
	return out
}

// antigravitySubagentsScanLocked reads each tracked sub-agent's disk
// transcript and appends an `ark_agy_subagent` line when its state changed
// (st.mu held).
func (m *Manager) antigravitySubagentsScanLocked(s *Session, st *agyLiveState, live bool, turnAt time.Time) {
	if st.seen == nil {
		st.seen = map[string]string{}
	}
	used := map[string]bool{}
	for _, a := range st.agents {
		if a.ConversationID != "" {
			used[a.ConversationID] = true
		}
	}
	for _, cid := range m.agyACPUsedSubagentIDs(s) {
		if cid != "" {
			used[cid] = true
		}
	}
	parentManaged := agyParentManagedStates(st.convID, st.geminiDir)
	parentWakes := agyParentWakes(st.convID, st.geminiDir)
	for _, a := range st.agents {
		if a.ConversationID == "" && a.LogURI == "" && st.convID != "" {
			args := pyjson.NewObject("Role", a.Role, "TypeName", a.TypeName, "Prompt", a.Prompt)
			var minCreatedAt time.Time
			if live {
				if startedAt, ok := agyParseTime(a.StartedAt); ok {
					minCreatedAt = startedAt.Add(-agySubagentResolveSlack)
				}
			}
			if entry, ok := agyResolveParentSubagentSince(st.convID, st.geminiDir, args, used, minCreatedAt); ok {
				a.ConversationID = entry.ConversationID
				a.LogURI = entry.LogURI
				if a.ConversationID != "" {
					used[a.ConversationID] = true
					st.byConv[a.ConversationID] = a
					m.recordAgyACPUsedSubagent(s, a.ConversationID)
				}
			}
		}
		if a.ConversationID == "" && a.LogURI == "" {
			if live {
				continue
			}
			// Turn ended and no child transcript ever appeared: settle cleanly.
			line := agySubagentLine(a, agyChildState{}, "stopped", "interrupted", NowISO(), false)
			key := a.CallID
			if st.seen[key] != line {
				st.seen[key] = line
				m.appendEvent(s, "stdout", line, "")
			}
			continue
		}
		var cst agyChildState
		if path := agyChildPath(a.LogURI, a.ConversationID); path != "" {
			c := agyChildFor(path, a.ConversationID)
			c.mu.Lock()
			c.sync(a.Prompt)
			cst = c.state()
			c.mu.Unlock()
		}
		ms := a.Managed
		if pm, ok := parentManaged[a.ConversationID]; ok {
			merged := map[string]agyManagedSubagentState{}
			if ms.Status != "" {
				merged[a.ConversationID] = ms
			}
			agyMergeManagedStates(merged, map[string]agyManagedSubagentState{a.ConversationID: pm})
			ms = merged[a.ConversationID]
		}
		agyApplyManagedStateWithWake(&cst, ms, parentWakes[a.ConversationID])
		var status, reason string
		if a.Killed && (cst.Status == "" || cst.Status == "running") {
			status, reason = "stopped", "killed"
		} else {
			status, reason = agyEffectiveStatus(cst.Status, cst.LastAt, live, turnAt)
			if reason == "" {
				reason = cst.Reason
			}
		}
		endedAt := cst.EndedAt
		if status != "running" && endedAt == "" {
			endedAt = cst.LastAt
		}
		line := agySubagentLine(a, cst, status, reason, endedAt, live)
		key := a.CallID
		if key == "" {
			key = a.ConversationID
		}
		var sig string
		if live {
			sig = fmt.Sprintf("live|%s|%s|%d|%d|%d|%d|%s|%s", status, cst.Model, cst.InputTokens, cst.OutputTokens, cst.CacheReadTokens, cst.TotalTokens, cst.Last, codexSummary(cst.LastMessage))
		} else {
			sig = line
		}
		if st.seen[key] == sig {
			continue
		}
		st.seen[key] = sig
		m.appendEvent(s, "stdout", line, "")
	}
}
