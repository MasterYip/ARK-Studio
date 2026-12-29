// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

// Parent transcript indexing, managed subagent states, and parent-child matching (split from antigravity_subagents.go).

import (
	"encoding/json"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
)

// ------------------------------------------------------------ parent index

// agyParentSubagentEntry is one invoke_subagent launch recovered from the
// parent conversation's on-disk transcript.jsonl (needed because `agy acp`
// omits rawOutput/content on invoke_subagent tool_call_update notifications).
type agyParentSubagentEntry struct {
	Role           string
	TypeName       string
	Prompt         string
	ConversationID string
	LogURI         string
	CreatedAt      string
	CompletedAt    string
	StepIndex      int64
}

// agySubagentResolveSlack tolerates parallel invoke_subagent batches where
// earlier calls start 30-120s+ before agy flushes the batch's step_update events.
const agySubagentResolveSlack = 3 * time.Minute

var (
	agyActiveSubagentCountRe = regexp.MustCompile(`(?i)You have (\d+) active subagent`)
	agyKilledRolesRe         = regexp.MustCompile(`(?im)^Killed roles:\s*(.+)$`)
)

func agyEntryEffectiveTime(e agyParentSubagentEntry) (time.Time, bool) {
	tCreated, okC := agyParseTime(e.CreatedAt)
	tDone, okD := agyParseTime(e.CompletedAt)
	switch {
	case okC && okD:
		if tDone.After(tCreated) {
			return tDone, true
		}
		return tCreated, true
	case okD:
		return tDone, true
	case okC:
		return tCreated, true
	default:
		return time.Time{}, false
	}
}

// agyParseManageSubagentsList extracts subagent rows from manage_subagents(Action="list")
// output and reports whether the snapshot is authoritative/complete (i.e. not truncated
// and matches any declared active count).
func agyParseManageSubagentsList(text string) ([]*pyjson.Object, bool) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" || strings.Contains(trimmed, "<truncated") || strings.Contains(trimmed, "The tool's output was truncated") {
		return nil, false
	}
	raw := agyExtractJSONArray(trimmed)
	rows := make([]*pyjson.Object, 0, len(raw))
	for _, r := range raw {
		if elem, ok := r.(*pyjson.Object); ok {
			rows = append(rows, elem)
		}
	}
	if m := agyActiveSubagentCountRe.FindStringSubmatch(trimmed); m != nil {
		if expected, err := strconv.Atoi(m[1]); err == nil {
			return rows, len(rows) == expected
		}
	}
	if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
		return rows, true
	}
	return rows, false
}

func agyExtractKilledRoles(text string) []string {
	m := agyKilledRolesRe.FindStringSubmatch(text)
	if m == nil {
		return nil
	}
	parts := strings.Split(m[1], ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if r := strings.TrimSpace(p); r != "" {
			out = append(out, r)
		}
	}
	return out
}

type agyManagedSubagentState struct {
	Status     string // running | completed | failed | stopped
	Detail     string // stateDetail / error message
	LastAt     string // lastStepTime or tool result CreatedAt
	LogURI     string // transcript / log_uri if reported
	ObservedAt string // tool result CreatedAt when manage_subagents ran
}

type agyParentPending struct {
	name      string
	role      string
	typeName  string
	prompt    string
	action    string
	killIDs   []string
	recipient string
	createdAt string
}

type agyParentIndex struct {
	mu      sync.Mutex
	tail    rolloutTail
	pending []agyParentPending
	entries []agyParentSubagentEntry
	seenIDs map[string]bool
	states  map[string]agyManagedSubagentState
	wakes   map[string]string
}

var agyParentIndexes rolloutCache[agyParentIndex]

func agyParentIndexFor(path string) *agyParentIndex {
	return agyParentIndexes.get(path, func() *agyParentIndex {
		return &agyParentIndex{
			tail:    rolloutTail{path: path},
			seenIDs: map[string]bool{},
			states:  map[string]agyManagedSubagentState{},
			wakes:   map[string]string{},
		}
	})
}

func (idx *agyParentIndex) sync() {
	lines, reset := idx.tail.read()
	if reset {
		idx.pending = nil
		idx.entries = nil
		idx.seenIDs = map[string]bool{}
		idx.states = map[string]agyManagedSubagentState{}
		idx.wakes = map[string]string{}
	}
	if idx.states == nil {
		idx.states = map[string]agyManagedSubagentState{}
	}
	if idx.wakes == nil {
		idx.wakes = map[string]string{}
	}
	for _, raw := range lines {
		var rec agyTranscriptStep
		if json.Unmarshal(raw, &rec) != nil {
			continue
		}
		switch strings.ToUpper(strings.TrimSpace(rec.Type)) {
		case "PLANNER_RESPONSE":
			idx.pending = nil
			for _, tc := range rec.ToolCalls {
				args := agyUnquoteArgs(tc.Args)
				action := ""
				var killIDs []string
				recipient := ""
				if strings.EqualFold(tc.Name, "manage_subagents") {
					action = strings.ToLower(firstString(args, "Action", "action"))
					killIDs = agyParamStrings(args, "ConversationIds", "conversation_ids", "conversationIds", "ConversationId", "conversation_id", "conversationId")
				} else if strings.EqualFold(tc.Name, "send_message") {
					recipient = firstString(args, "Recipient", "recipient", "to")
				}
				idx.pending = append(idx.pending, agyParentPending{
					name:      tc.Name,
					role:      firstString(args, "Role", "role", "description"),
					typeName:  firstString(args, "TypeName", "type_name", "subagent_type"),
					prompt:    firstString(args, "Prompt", "prompt", "initial_prompt"),
					action:    action,
					killIDs:   killIDs,
					recipient: recipient,
					createdAt: rec.CreatedAt,
				})
			}
		case "GENERIC":
			looksSub := strings.Contains(rec.Content, `"conversationId"`) && strings.Contains(rec.Content, `"logAbsoluteUri"`)
			var p agyParentPending
			hasPending := len(idx.pending) > 0
			if looksSub {
				matchedIdx := -1
				for i, cand := range idx.pending {
					if strings.EqualFold(cand.name, "invoke_subagent") {
						matchedIdx = i
						break
					}
				}
				if matchedIdx >= 0 {
					p = idx.pending[matchedIdx]
					idx.pending = append(idx.pending[:matchedIdx], idx.pending[matchedIdx+1:]...)
				} else {
					hasPending = false
				}
			} else if hasPending {
				matchedIdx := -1
				for i, cand := range idx.pending {
					if !strings.EqualFold(cand.name, "invoke_subagent") {
						matchedIdx = i
						break
					}
				}
				if matchedIdx < 0 {
					matchedIdx = 0
				}
				p = idx.pending[matchedIdx]
				idx.pending = append(idx.pending[:matchedIdx], idx.pending[matchedIdx+1:]...)
			}
			isSub := strings.EqualFold(p.name, "invoke_subagent") || looksSub
			if isSub {
				saInfo := agyACPSubagentInfo(nil, nil, rec.Content)
				if saInfo == nil {
					continue
				}
				list, _ := saInfo.Value("subagents").([]any)
				for _, item := range list {
					sa, ok := item.(*pyjson.Object)
					if !ok {
						continue
					}
					cid := strOr(sa.Value("conversation_id"))
					uri := strOr(sa.Value("log_uri"))
					if cid == "" && uri == "" {
						continue
					}
					if cid != "" && idx.seenIDs[cid] {
						continue
					}
					if cid != "" {
						idx.seenIDs[cid] = true
					}
					idx.entries = append(idx.entries, agyParentSubagentEntry{
						Role:           p.role,
						TypeName:       p.typeName,
						Prompt:         p.prompt,
						ConversationID: cid,
						LogURI:         uri,
						CreatedAt:      rec.CreatedAt,
						CompletedAt:    matchGroup(agyCompletedAtRe, rec.Content),
						StepIndex:      rec.StepIndex,
					})
				}
				continue
			}
			if strings.EqualFold(p.name, "send_message") {
				if !agyIsErrorStepStatus(rec.Status) && p.recipient != "" && nativeIDRe.MatchString(p.recipient) {
					wakeAt := firstNonEmpty(rec.CreatedAt, p.createdAt)
					if prev := idx.wakes[p.recipient]; prev == "" {
						idx.wakes[p.recipient] = wakeAt
					} else if wt, okW := agyParseTime(wakeAt); okW {
						if pt, okP := agyParseTime(prev); !okP || wt.After(pt) {
							idx.wakes[p.recipient] = wakeAt
						}
					}
				}
				continue
			}
			isManage := strings.EqualFold(p.name, "manage_subagents") ||
				(!hasPending && strings.Contains(rec.Content, `"conversationId"`) && strings.Contains(rec.Content, `"state"`))
			if !isManage || agyIsErrorStepStatus(rec.Status) {
				continue
			}
			switch p.action {
			case "kill":
				for _, cid := range p.killIDs {
					idx.states[cid] = agyManagedSubagentState{
						Status:     "stopped",
						Detail:     "killed",
						LastAt:     rec.CreatedAt,
						ObservedAt: rec.CreatedAt,
					}
				}
			case "kill_all":
				for _, e := range idx.entries {
					if e.ConversationID == "" {
						continue
					}
					if prev, ok := idx.states[e.ConversationID]; !ok || prev.Status == "" || prev.Status == "running" {
						idx.states[e.ConversationID] = agyManagedSubagentState{
							Status:     "stopped",
							Detail:     "killed",
							LastAt:     rec.CreatedAt,
							ObservedAt: rec.CreatedAt,
						}
					}
				}
			default: // "list" or ""
				rows, complete := agyParseManageSubagentsList(rec.Content)
				if !complete && len(rows) == 0 {
					for _, rawElem := range agyExtractJSONArray(rec.Content) {
						if elem, ok := rawElem.(*pyjson.Object); ok {
							rows = append(rows, elem)
						}
					}
				}
				present := make(map[string]bool, len(rows))
				for _, elem := range rows {
					cid := firstString(elem, "conversationId", "conversation_id", "id")
					st := agyMapManageSubagentState(firstString(elem, "state", "status"))
					if cid != "" {
						present[cid] = true
					}
					if cid == "" || st == "" {
						continue
					}
					detail := firstString(elem, "stateDetail", "state_detail", "error")
					lastAt := firstString(elem, "lastStepTime", "last_step_time")
					uri := firstString(elem, "transcript", "log_uri", "logAbsoluteUri")
					idx.states[cid] = agyManagedSubagentState{
						Status:     st,
						Detail:     detail,
						LastAt:     firstNonEmpty(lastAt, rec.CreatedAt),
						LogURI:     uri,
						ObservedAt: rec.CreatedAt,
					}
				}
				if complete {
					for _, e := range idx.entries {
						if e.ConversationID == "" || present[e.ConversationID] {
							continue
						}
						if prev, ok := idx.states[e.ConversationID]; !ok || prev.Status == "" || prev.Status == "running" {
							idx.states[e.ConversationID] = agyManagedSubagentState{
								Status:     "stopped",
								Detail:     "not_active",
								LastAt:     rec.CreatedAt,
								ObservedAt: rec.CreatedAt,
							}
						}
					}
				}
			}
		}
	}
}

func agyParentManagedStates(parentConvID, geminiDir string) map[string]agyManagedSubagentState {
	if parentConvID == "" {
		return nil
	}
	if geminiDir == "" {
		geminiDir = agyGeminiDir()
	}
	path := agyParentTranscriptPath(geminiDir, parentConvID)
	if path == "" {
		return nil
	}
	if fi, err := os.Stat(path); err != nil || !fi.Mode().IsRegular() {
		return nil
	}
	idx := agyParentIndexFor(path)
	idx.mu.Lock()
	idx.sync()
	var out map[string]agyManagedSubagentState
	if len(idx.states) > 0 {
		out = make(map[string]agyManagedSubagentState, len(idx.states))
		for k, v := range idx.states {
			out[k] = v
		}
	}
	idx.mu.Unlock()
	return out
}

func agyParentWakes(parentConvID, geminiDir string) map[string]string {
	if parentConvID == "" {
		return nil
	}
	if geminiDir == "" {
		geminiDir = agyGeminiDir()
	}
	path := agyParentTranscriptPath(geminiDir, parentConvID)
	if path == "" {
		return nil
	}
	if fi, err := os.Stat(path); err != nil || !fi.Mode().IsRegular() {
		return nil
	}
	idx := agyParentIndexFor(path)
	idx.mu.Lock()
	idx.sync()
	var raw map[string]string
	if len(idx.wakes) > 0 {
		raw = make(map[string]string, len(idx.wakes))
		for k, v := range idx.wakes {
			raw[k] = v
		}
	}
	idx.mu.Unlock()
	if len(raw) == 0 {
		return nil
	}
	var out map[string]string
	for cid, at := range raw {
		if cid == "" || cid == parentConvID || !nativeIDRe.MatchString(cid) {
			continue
		}
		if agyChildPath("", cid) == "" {
			continue
		}
		if out == nil {
			out = map[string]string{}
		}
		out[cid] = at
	}
	return out
}

func agyParentEntryForConv(parentConvID, geminiDir, convID string) (agyParentSubagentEntry, bool) {
	if parentConvID == "" || convID == "" {
		return agyParentSubagentEntry{}, false
	}
	if geminiDir == "" {
		geminiDir = agyGeminiDir()
	}
	path := agyParentTranscriptPath(geminiDir, parentConvID)
	if path == "" {
		return agyParentSubagentEntry{}, false
	}
	if fi, err := os.Stat(path); err != nil || !fi.Mode().IsRegular() {
		return agyParentSubagentEntry{}, false
	}
	idx := agyParentIndexFor(path)
	idx.mu.Lock()
	idx.sync()
	for i := len(idx.entries) - 1; i >= 0; i-- {
		if idx.entries[i].ConversationID == convID {
			e := idx.entries[i]
			idx.mu.Unlock()
			return e, true
		}
	}
	idx.mu.Unlock()
	return agyParentSubagentEntry{}, false
}

func agyMergeManagedStates(dst, src map[string]agyManagedSubagentState) {
	for cid, ms := range src {
		if cid == "" || ms.Status == "" {
			continue
		}
		cur, exists := dst[cid]
		if !exists {
			dst[cid] = ms
			continue
		}
		tNew, okNew := agyParseTime(firstNonEmpty(ms.ObservedAt, ms.LastAt))
		tCur, okCur := agyParseTime(firstNonEmpty(cur.ObservedAt, cur.LastAt))
		replace := false
		switch {
		case okNew && okCur:
			if tNew.After(tCur) {
				replace = true
			} else if tNew.Equal(tCur) && cur.Status == "running" && ms.Status != "running" {
				replace = true
			}
		case !okCur && okNew:
			replace = true
		case cur.Status == "running" && ms.Status != "running":
			replace = true
		}
		if replace {
			if ms.LogURI == "" {
				ms.LogURI = cur.LogURI
			}
			dst[cid] = ms
		} else if cur.LogURI == "" && ms.LogURI != "" {
			cur.LogURI = ms.LogURI
			dst[cid] = cur
		}
	}
}

func agyManagedStatesFromItems(items []*pyjson.Object) map[string]agyManagedSubagentState {
	out := map[string]agyManagedSubagentState{}
	var seenOrder []string
	seen := map[string]bool{}
	for _, it := range items {
		if it == nil || it.Value("type") != "tool" {
			continue
		}
		name := pytext.Lower(strOr(it.Value("name")))
		if name == "invoke_subagent" {
			if ref, ok := antigravityChildRef(PlatformAntigravity, it); ok && ref.convID != "" && !seen[ref.convID] {
				seen[ref.convID] = true
				seenOrder = append(seenOrder, ref.convID)
			}
			continue
		}
		if name != "manage_subagents" || strOr(it.Value("status")) == "error" {
			continue
		}
		in := objOr(it.Value("input"))
		action := pytext.Lower(firstString(in, "Action", "action"))
		at := strOr(or(it.Value("completed_at"), it.Value("at")))
		switch action {
		case "kill":
			for _, cid := range agyParamStrings(in, "ConversationIds", "conversation_ids", "conversationIds", "ConversationId", "conversation_id", "conversationId") {
				out[cid] = agyManagedSubagentState{
					Status:     "stopped",
					Detail:     "killed",
					LastAt:     at,
					ObservedAt: at,
				}
			}
		case "kill_all":
			for _, cid := range seenOrder {
				if prev, ok := out[cid]; !ok || prev.Status == "" || prev.Status == "running" {
					out[cid] = agyManagedSubagentState{
						Status:     "stopped",
						Detail:     "killed",
						LastAt:     at,
						ObservedAt: at,
					}
				}
			}
		case "list", "":
			outText := strOr(it.Value("output"))
			rows, complete := agyParseManageSubagentsList(outText)
			if !complete && len(rows) == 0 {
				for _, rawElem := range agyExtractJSONArray(outText) {
					if elem, ok := rawElem.(*pyjson.Object); ok {
						rows = append(rows, elem)
					}
				}
			}
			present := make(map[string]bool, len(rows))
			for _, elem := range rows {
				cid := firstString(elem, "conversationId", "conversation_id", "id")
				st := agyMapManageSubagentState(firstString(elem, "state", "status"))
				if cid != "" {
					present[cid] = true
				}
				if cid == "" || st == "" {
					continue
				}
				detail := firstString(elem, "stateDetail", "state_detail", "error")
				lastAt := firstString(elem, "lastStepTime", "last_step_time")
				uri := firstString(elem, "transcript", "log_uri", "logAbsoluteUri")
				out[cid] = agyManagedSubagentState{
					Status:     st,
					Detail:     detail,
					LastAt:     firstNonEmpty(lastAt, at),
					LogURI:     uri,
					ObservedAt: at,
				}
			}
			if complete {
				for _, cid := range seenOrder {
					if present[cid] {
						continue
					}
					if prev, ok := out[cid]; !ok || prev.Status == "" || prev.Status == "running" {
						out[cid] = agyManagedSubagentState{
							Status:     "stopped",
							Detail:     "not_active",
							LastAt:     at,
							ObservedAt: at,
						}
					}
				}
			}
		}
	}
	return out
}

func agyChildNewerThanManaged(childLastAt string, ms agyManagedSubagentState) bool {
	ct, okC := agyParseTime(childLastAt)
	mt, okM := agyParseTime(firstNonEmpty(ms.ObservedAt, ms.LastAt))
	return okC && okM && ct.After(mt.Add(time.Second))
}

func agyApplyManagedState(cst *agyChildState, ms agyManagedSubagentState) {
	agyApplyManagedStateWithWake(cst, ms, "")
}

func agyApplyManagedStateWithWake(cst *agyChildState, ms agyManagedSubagentState, wakeAt string) {
	if ms.Status == "" || ms.Status == "running" {
		return
	}
	if cst.Status != "" && cst.Status != "running" {
		return
	}
	if wakeAt != "" {
		mt, okM := agyParseTime(firstNonEmpty(ms.ObservedAt, ms.LastAt))
		wt, okW := agyParseTime(wakeAt)
		ct, okC := agyParseTime(firstNonEmpty(cst.LastActiveAt, cst.LastAt))
		if okM && okW && !wt.Before(mt) && okC && ct.After(mt) {
			return
		}
	}
	if agyChildNewerThanManaged(cst.LastAt, ms) {
		return
	}
	cst.Status = ms.Status
	if cst.EndedAt == "" {
		cst.EndedAt = firstNonEmpty(ms.LastAt, ms.ObservedAt, cst.LastAt)
	}
	if ms.Detail != "" {
		if cst.Reason == "" {
			cst.Reason = ms.Detail
		}
		if ms.Status == "failed" || cst.Last == "" {
			cst.Last = ms.Detail
		}
	}
}

func agyPromptMatch(a, b string) bool {
	a, b = strings.TrimSpace(a), strings.TrimSpace(b)
	if a == "" || b == "" {
		return false
	}
	n := len(a)
	if len(b) < n {
		n = len(b)
	}
	if n > 120 {
		n = 120
	}
	return a[:n] == b[:n]
}

// agyResolveParentSubagent finds the child conversation_id and log_uri of an
// invoke_subagent call from the parent conversation's disk transcript.jsonl.
func agyResolveParentSubagent(parentConvID, geminiDir string, args *pyjson.Object, used map[string]bool) (agyParentSubagentEntry, bool) {
	return agyResolveParentSubagentSince(parentConvID, geminiDir, args, used, time.Time{})
}

// agyResolveParentSubagentSince resolves an invoke_subagent call against the
// parent conversation's disk transcript, scanning newest-first, skipping used
// conversation IDs, respecting minCreatedAt when non-zero, and never falling
// back to a TypeName-only match (which would hijack historical subagents).
func agyResolveParentSubagentSince(parentConvID, geminiDir string, args *pyjson.Object, used map[string]bool, minCreatedAt time.Time) (agyParentSubagentEntry, bool) {
	if parentConvID == "" {
		return agyParentSubagentEntry{}, false
	}
	if geminiDir == "" {
		geminiDir = agyGeminiDir()
	}
	path := agyParentTranscriptPath(geminiDir, parentConvID)
	if path == "" {
		return agyParentSubagentEntry{}, false
	}
	if fi, err := os.Stat(path); err != nil || !fi.Mode().IsRegular() {
		return agyParentSubagentEntry{}, false
	}
	idx := agyParentIndexFor(path)
	idx.mu.Lock()
	idx.sync()
	entries := append([]agyParentSubagentEntry(nil), idx.entries...)
	idx.mu.Unlock()
	if len(entries) == 0 {
		return agyParentSubagentEntry{}, false
	}
	role := firstString(args, "Role", "role", "description")
	typeName := firstString(args, "TypeName", "type_name", "subagent_type")
	prompt := firstString(args, "Prompt", "prompt", "initial_prompt")
	avail := func(e agyParentSubagentEntry) bool {
		if e.ConversationID != "" && used[e.ConversationID] {
			return false
		}
		if !minCreatedAt.IsZero() {
			if ts, ok := agyEntryEffectiveTime(e); ok && ts.Before(minCreatedAt) {
				return false
			}
		}
		return true
	}
	// Pass 1: Role + TypeName + Prompt prefix match (newest-first).
	if role != "" && prompt != "" {
		for i := len(entries) - 1; i >= 0; i-- {
			e := entries[i]
			if avail(e) && e.Role == role && (typeName == "" || e.TypeName == "" || e.TypeName == typeName) && agyPromptMatch(e.Prompt, prompt) {
				return e, true
			}
		}
	}
	// Pass 2: Role + TypeName match (newest-first, respecting minCreatedAt),
	// only when at least one side has no prompt so we never override an explicit
	// prompt mismatch.
	if role != "" {
		for i := len(entries) - 1; i >= 0; i-- {
			e := entries[i]
			if avail(e) && e.Role == role && (typeName == "" || e.TypeName == "" || e.TypeName == typeName) && (prompt == "" || e.Prompt == "") {
				return e, true
			}
		}
	}
	// Pass 3: Prompt prefix match alone (newest-first).
	if prompt != "" {
		for i := len(entries) - 1; i >= 0; i-- {
			e := entries[i]
			if avail(e) && agyPromptMatch(e.Prompt, prompt) {
				return e, true
			}
		}
	}
	return agyParentSubagentEntry{}, false
}

// agyConvFromToolID extracts the parent conversation_id from "agy-<convID>-<step>"
// or "agy-<convID>-r<epoch>-<step>".
func agyConvFromToolID(id string) string {
	if !strings.HasPrefix(id, "agy-") {
		return ""
	}
	rest := strings.TrimPrefix(id, "agy-")
	last := strings.LastIndexByte(rest, '-')
	if last <= 0 {
		return ""
	}
	cand := rest[:last]
	if i := strings.LastIndex(cand, "-r"); i > 0 && i+2 < len(cand) {
		allDigits := true
		for _, ch := range cand[i+2:] {
			if ch < '0' || ch > '9' {
				allDigits = false
				break
			}
		}
		if allDigits {
			cand = cand[:i]
		}
	}
	if nativeIDRe.MatchString(cand) {
		return cand
	}
	return ""
}
