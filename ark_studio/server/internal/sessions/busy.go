// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"regexp"
	"strconv"
	"strings"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
	"arkstudio/go/internal/platform/clock"
)

// Background work of a long-lived Claude Code session between turns
// (2026-11-22): its sub-agents and background tasks (Bash with
// run_in_background, monitors) that still run, and the ARK sessions
// started as its sub-agents.  While any runs the session is busy: the
// client shows it as running ("Running · 2 sub-agents") and the nudger
// leaves it alone.  The ARK watcher (the update feed listener) is plumbing
// and does not count.

// Busy is the running background work of one session.
type Busy struct {
	Subagents       int
	NativeSubagents int
	Background      int
	Processes       []LiveBgProcess
}

// Any reports whether anything runs.
func (b Busy) Any() bool { return b.Subagents+b.Background > 0 }

func (b Busy) public() *pyjson.Object {
	obj := pyjson.NewObject("subagents", int64(b.Subagents), "native_subagents", int64(b.NativeSubagents), "background", int64(b.Background))
	if len(b.Processes) > 0 {
		list := make([]any, 0, len(b.Processes))
		for _, p := range b.Processes {
			item := pyjson.NewObject("pid", int64(p.PID), "ppid", int64(p.PPID), "command", p.Command)
			if p.ElapsedSeconds > 0 {
				item.Set("elapsed_seconds", p.ElapsedSeconds)
			}
			list = append(list, item)
		}
		obj.Set("processes", list)
	}
	return obj
}

type busyStats struct {
	busy                 Busy
	activeForegroundCmds int
	inProcessTimers      int
}

var (
	inspectProcTree        = inspectSessionProcessTree
	busyStaleGrace         = 45 * time.Second
	busySubagentStaleGrace = 5 * time.Minute
	// busyScanWindow bounds the transcript tail Busy() scans.  Live sub-agents
	// and background tasks are in the tail; older entries are settled or, when
	// still real, covered by the OS process tree below.  Without the bound a
	// 150 MB session rescanned every item on each new line (T-0541).
	busyScanWindow = 4000
)

// busyWindow returns the items Busy() scans: the last busyScanWindow.
func busyWindow(items []*pyjson.Object) []*pyjson.Object {
	if len(items) <= busyScanWindow {
		return items
	}
	return items[len(items)-busyScanWindow:]
}

// watcherRe matches the ARK update watcher by its command or description.
var watcherRe = regexp.MustCompile(`(?i)ark[-_ ]?watch|ark[-_ ]?server(?:\.exe)?["']?\s+agent\s+watch|/api/agent/v1/updates|agentwatch|ark_wake`)

// IsWatcher reports whether a background command is the ARK watcher.
func IsWatcher(texts ...string) bool {
	for _, t := range texts {
		if t != "" && watcherRe.MatchString(t) {
			return true
		}
	}
	return false
}

func taskRunning(status string) bool {
	switch pytext.Lower(pytext.Strip(status)) {
	case "running", "started", "in_progress", "pending", "queued", "async_launched", "launched":
		return true
	}
	return false
}

// busyFromItems counts the running tasks of a transcript (its tool calls
// with a task record, the hidden {type: "task"} items, and tool-only running
// sub-agents / background commands such as Gemini CLI or Antigravity swarm).
func busyFromItems(items []*pyjson.Object) Busy {
	return busyStatsFromItems(items).busy
}

func busyStatsFromItems(items []*pyjson.Object) busyStats {
	killedIdx := map[string]int{}
	latestTaskRunning := map[string]bool{}
	lastWakeIdx := map[string]int{}
	for _, it := range items {
		if task, _ := it.Value("task").(*pyjson.Object); task != nil {
			if tid := strOr(task.Value("id")); tid != "" {
				latestTaskRunning[tid] = taskRunning(strOr(task.Value("status")))
			}
		}
	}
	isSettled := func(id string, effIdx ...int) bool {
		if id == "" {
			return false
		}
		if running, ok := latestTaskRunning[id]; ok && !running {
			return true
		}
		kIdx, killed := killedIdx[id]
		if !killed {
			return false
		}
		if len(effIdx) > 0 {
			return effIdx[0] < kIdx
		}
		return true
	}
	lastKillAllIdx := -1
	lastZeroListIdx := -1
	killedRoleIdx := map[string]int{}
	type subListSnapshot struct {
		idx     int
		present map[string]bool
	}
	var subLists []subListSnapshot
	for idx, it := range items {
		if it.Value("type") != "tool" || it.Value("status") == "error" {
			continue
		}
		name := pytext.Lower(strOr(it.Value("name")))
		in, _ := it.Value("input").(*pyjson.Object)
		if in == nil {
			continue
		}
		switch {
		case killTools[name]:
			if id := firstString(in, "shell_id", "bash_id", "task_id", "agent_id", "job_id", "id"); id != "" {
				killedIdx[id] = idx
			}
			for _, id := range busyStringSlice(in.Value("receivers")) {
				killedIdx[id] = idx
			}
		case name == "send_message" || name == "sendmessage":
			if id := firstString(in, "Recipient", "recipient", "to"); id != "" {
				lastWakeIdx[id] = idx
			}
		case name == "codex.send_input" || name == "send_input" || name == "codex.resume_agent" || name == "resume_agent":
			for _, id := range busyStringSlice(in.Value("receivers")) {
				lastWakeIdx[id] = idx
			}
			if id := firstString(in, "agent_id", "id", "resume"); id != "" {
				lastWakeIdx[id] = idx
			}
		case name == "manage_task":
			if pytext.Lower(firstString(in, "Action", "action")) == "kill" {
				if id := firstString(in, "TaskId", "task_id", "taskId", "id"); id != "" {
					killedIdx[id] = idx
				}
			}
		case name == "manage_subagents":
			action := pytext.Lower(firstString(in, "Action", "action"))
			if action == "kill" {
				for _, key := range []string{"ConversationIds", "conversation_ids", "conversationIds"} {
					for _, id := range busyStringSlice(in.Value(key)) {
						killedIdx[id] = idx
					}
				}
				if id := firstString(in, "ConversationId", "conversation_id", "conversationId", "id"); id != "" {
					killedIdx[id] = idx
				}
				for _, role := range agyExtractKilledRoles(strOr(it.Value("output"))) {
					killedRoleIdx[strings.ToLower(role)] = idx
				}
			} else if action == "kill_all" {
				lastKillAllIdx = idx
			} else if action == "list" || action == "" {
				if rows, complete := agyParseManageSubagentsList(strOr(it.Value("output"))); complete {
					if len(rows) == 0 {
						lastZeroListIdx = idx
					} else {
						present := make(map[string]bool, len(rows))
						for _, elem := range rows {
							cid := firstString(elem, "conversationId", "conversation_id", "id")
							st := agyMapManageSubagentState(firstString(elem, "state", "status"))
							if cid != "" && (st == "" || st == "running") {
								present[cid] = true
							}
						}
						subLists = append(subLists, subListSnapshot{idx: idx, present: present})
					}
				}
			}
		case isSwarmKill(name, in):
			if wid := swarmWorkerTaskID(in, ""); wid != "" {
				killedIdx[wid] = idx
			}
		}
	}
	effectiveIdxOf := func(idx int, it *pyjson.Object, tid string) int {
		eff := idx
		if tid != "" {
			if wIdx, ok := lastWakeIdx[tid]; ok {
				if it.Value("type") == "task" && strings.HasPrefix(strOr(it.Value("id")), "agy-subagent-") {
					return wIdx
				}
				if wIdx > eff {
					eff = wIdx
				}
			}
		}
		return eff
	}
	subSettledByManage := func(idx int, it *pyjson.Object, tid string) bool {
		effIdx := effectiveIdxOf(idx, it, tid)
		if effIdx < lastKillAllIdx {
			return true
		}
		isAgySub := pytext.Lower(strOr(it.Value("name"))) == "invoke_subagent" ||
			(it.Value("type") == "task" && strings.HasPrefix(strOr(it.Value("id")), "agy-subagent-"))
		if !isAgySub {
			return false
		}
		if effIdx < lastZeroListIdx {
			return true
		}
		in, _ := it.Value("input").(*pyjson.Object)
		if role := strings.ToLower(firstString(in, "Role", "role", "description")); role != "" {
			if kIdx, ok := killedRoleIdx[role]; ok && effIdx < kIdx {
				return true
			}
		}
		if tid != "" {
			for i := len(subLists) - 1; i >= 0; i-- {
				if effIdx < subLists[i].idx && !subLists[i].present[tid] {
					return true
				}
			}
		}
		return false
	}
	var stats busyStats
	for idx, it := range items {
		task, _ := it.Value("task").(*pyjson.Object)
		if task != nil {
			tid := strOr(task.Value("id"))
			effIdx := effectiveIdxOf(idx, it, tid)
			if !taskRunning(strOr(task.Value("status"))) || isSettled(tid, effIdx) {
				continue
			}
			agent := isSubagentToolItem(it)
			if agent {
				if subSettledByManage(idx, it, tid) {
					continue
				}
				stats.busy.Subagents++
				stats.busy.NativeSubagents++
				continue
			}
			name := pytext.Lower(strOr(it.Value("name")))
			if it.Value("type") == "tool" && activityCommandTool[name] && !isBackgroundToolItem(it) {
				stats.activeForegroundCmds++
				continue
			}
			if bg, hasBg := task.Get("background"); hasBg && !pyjson.Truthy(bg) {
				continue
			}
			in, _ := it.Value("input").(*pyjson.Object)
			var command, desc, cmdLine, summary string
			if in != nil {
				command, desc = strOr(in.Value("command")), strOr(in.Value("description"))
				cmdLine, summary = strOr(in.Value("CommandLine")), strOr(in.Value("toolSummary"))
			}
			if IsWatcher(command, desc, cmdLine, summary, strOr(task.Value("description"))) {
				continue
			}
			stats.busy.Background++
			if name == "schedule" {
				stats.inProcessTimers++
			}
			continue
		}
		// Tool-only running sub-agents or background commands (no attached task object).
		if it.Value("type") != "tool" {
			continue
		}
		name := pytext.Lower(strOr(it.Value("name")))
		itemStatus := pytext.Lower(strOr(it.Value("status")))
		if itemStatus == "running" && activityCommandTool[name] && !isBackgroundToolItem(it) {
			stats.activeForegroundCmds++
		}
		kind := toolActivityKindGo(it)
		if kind == "" {
			continue
		}
		in, _ := it.Value("input").(*pyjson.Object)
		if kind == "subagent" {
			cid := firstString(in, "conversation_id", "conversationId")
			if cid == "" {
				if meta, _ := it.Value("meta").(*pyjson.Object); meta != nil {
					cid = firstString(meta, "conversationId", "conversation_id", "agentId", "agent_id", "task_id")
				}
			}
			if subSettledByManage(idx, it, cid) {
				continue
			}
			if isSwarmAdd(name, in) {
				wid := swarmWorkerTaskID(in, strOr(it.Value("id")))
				if itemStatus == "error" || isSettled(wid) {
					continue
				}
			} else {
				if itemStatus == "error" {
					continue
				}
				// Do not treat completed tool-only calls as running solely due to
				// input.run_in_background; require running status or explicit async meta.
				asyncSub := isAsyncMeta(it)
				if itemStatus != "running" && !asyncSub {
					continue
				}
				if isSettled(strOr(it.Value("id"))) {
					continue
				}
				if meta, _ := it.Value("meta").(*pyjson.Object); meta != nil {
					if isSettled(firstString(meta, "agentId", "agent_id", "task_id", "conversationId", "conversation_id")) {
						continue
					}
				}
				if isSettled(firstString(in, "conversation_id", "conversationId")) {
					continue
				}
			}
			stats.busy.Subagents++
			stats.busy.NativeSubagents++
			continue
		}
		// kind == "background" without task record
		if itemStatus == "error" {
			continue
		}
		// Completed tool-only commands with run_in_background/is_background input
		// (no task record, no async meta, no live BG output) must never stay stuck.
		bgRunning := itemStatus == "running" || isAsyncMeta(it) || name == "schedule" ||
			(activityCommandTool[name] && agyDirectBgOutputRe.MatchString(strings.TrimSpace(strOr(it.Value("output"))))) ||
			(name == "run_shell_command" && hasGeminiBackgroundPIDs(strOr(it.Value("output"))))
		if !bgRunning {
			continue
		}
		if isSettled(strOr(it.Value("id"))) {
			continue
		}
		if meta, _ := it.Value("meta").(*pyjson.Object); meta != nil {
			if isSettled(firstString(meta, "backgroundTaskId", "background_task_id", "shellId", "bash_id", "task_id")) {
				continue
			}
		}
		if m := agyDirectBgOutputRe.FindStringSubmatch(strings.TrimSpace(strOr(it.Value("output")))); m != nil && isSettled(strings.TrimRight(m[1], ".,;")) {
			continue
		}
		var command, desc, cmdLine, summary string
		if in != nil {
			command, desc = strOr(in.Value("command")), strOr(in.Value("description"))
			cmdLine, summary = strOr(in.Value("CommandLine")), strOr(in.Value("toolSummary"))
		}
		if IsWatcher(command, desc, cmdLine, summary) {
			continue
		}
		stats.busy.Background++
		if name == "schedule" {
			stats.inProcessTimers++
		}
	}
	return stats
}

// waitingStreamLocked: a live stream-input process between turns.
func waitingStreamLocked(s *Session) bool {
	return isStream(s) && s.proc != nil && s.proc.running() && s.Meta.Value("turn_state") == "waiting"
}

// activeProcessLocked: any live session process (during a turn or waiting between turns).
func activeProcessLocked(s *Session) bool {
	return s.proc != nil && s.proc.running() && activeStatuses[strOr(s.Meta.Value("status"))]
}

// transcriptInputLocked is the cached transcript's key for `s` (as in
// TranscriptPage).
func transcriptInputLocked(s *Session) TranscriptInput {
	meta := s.Meta
	return TranscriptInput{SessionID: s.ID, Prompt: strOr(or(meta.Value("prompt"), "")),
		PromptAt: or(meta.Value("started_at"), meta.Value("created_at")), Platform: strOr(meta.Value("platform"))}
}

// Busy is the live running sub-agents and background tasks of `s` (zero when
// the process is gone).  It reads only the log lines appended since the last
// look, and covers both active turns and waiting stream sessions across all
// providers so sidebar, Home runtime pulse, and transcript chips agree.
func parseActivityTime(v any) (time.Time, bool) {
	if t, ok := parseISO(v); ok {
		return t, true
	}
	s, ok := v.(string)
	if !ok || s == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

func (m *Manager) Busy(s *Session) Busy {
	m.mu.Lock()
	active := activeProcessLocked(s)
	in := transcriptInputLocked(s)
	rootPID := 0
	if active {
		rootPID = s.proc.pid()
	}
	turnState := pytext.Lower(strOr(s.Meta.Value("turn_state")))
	platform := pytext.Lower(strOr(s.Meta.Value("platform")))
	lastActivity, hasLastActivity := parseActivityTime(s.Meta.Value("last_activity_at"))
	if !hasLastActivity {
		lastActivity, hasLastActivity = parseActivityTime(s.Meta.Value("ended_at"))
	}
	m.mu.Unlock()
	var b Busy
	if active {
		var stats busyStats
		c := m.transcriptCacheFor(s.ID)
		c.mu.Lock()
		m.syncCacheLocked(c, s, in, "")
		if c.b != nil {
			reconciled := m.maybeReconcileAgyLocked(c, s, in, true)
			if reconciled {
				c.last = nil
			}
			itemsN := len(c.b.items)
			if !reconciled && c.busyValid && c.busyOutOff == c.outOff && c.busyErrOff == c.errOff && c.busyItemsN == itemsN {
				stats = c.busyStats
			} else {
				stats = busyStatsFromItems(busyWindow(c.b.items))
				c.busyStats = stats
				c.busyOutOff = c.outOff
				c.busyErrOff = c.errOff
				c.busyItemsN = itemsN
				c.busyValid = true
			}
			b = stats.busy
		}
		staleSubRecent := false
		if turnState == "waiting" && hasLastActivity && clock.Stamp().Sub(lastActivity) > busySubagentStaleGrace && c.b != nil && b.NativeSubagents > 0 {
			staleSubRecent = hasRecentSubagentActivity(busyWindow(c.b.items), platform, clock.Stamp(), busySubagentStaleGrace)
		}
		c.mu.Unlock()

		waiting := turnState == "waiting"
		idleAge := time.Duration(0)
		if waiting && hasLastActivity {
			idleAge = clock.Stamp().Sub(lastActivity)
		}
		staleBgIdle := waiting && hasLastActivity && idleAge > busyStaleGrace
		staleSubIdle := waiting && hasLastActivity && idleAge > busySubagentStaleGrace && !staleSubRecent

		// DSH internal sub-agents run their foreground commands as descendants
		// of the root DSH process, and those commands never appear in the
		// parent transcript. Counting OS descendants would misreport them as
		// background tasks; the stream bridge forwards job/registered and
		// job/settled for genuine run_in_background (or promoted) jobs, so the
		// verified task records are the source of truth for DSH (T-0821).
		// Keep verified jobs across idle waits; a new DSH `session` event or
		// job/settled settles any job left over from a dead process.
		isDSH := platform == "dsh"
		snap := proctreeSnapshot{}
		if !isDSH {
			snap = inspectProcTree(rootPID)
		}
		if isDSH {
			// structured DSH job tasks already set b.Background
		} else if snap.Supported {
			fg := stats.activeForegroundCmds
			if waiting {
				fg = 0
			}
			realOSBg := len(snap.Procs) - fg
			if realOSBg < 0 {
				realOSBg = 0
			}
			if realOSBg > 0 {
				b.Processes = snap.Procs
			}
			structuredNonTimer := b.Background - stats.inProcessTimers
			if structuredNonTimer < 0 {
				structuredNonTimer = 0
			}
			if realOSBg == 0 && staleBgIdle {
				structuredNonTimer = 0
			}
			bg := realOSBg
			if structuredNonTimer > bg {
				bg = structuredNonTimer
			}
			b.Background = bg + stats.inProcessTimers
		} else if staleBgIdle && b.Background > stats.inProcessTimers {
			b.Background = stats.inProcessTimers
		}

		if staleSubIdle && b.Background == 0 && b.NativeSubagents > 0 && (!snap.Supported || len(snap.Procs) == 0) {
			b.Subagents -= b.NativeSubagents
			if b.Subagents < 0 {
				b.Subagents = 0
			}
			b.NativeSubagents = 0
		}

		for _, child := range m.all() {
			if child == s {
				continue
			}
			m.mu.Lock()
			isChildRunning := false
			if strOr(child.Meta.Value("parent_id")) == s.ID && m.isActiveLocked(child) {
				waitingIdle := pytext.Lower(strOr(child.Meta.Value("turn_state"))) == "waiting" && !child.busy.Any()
				isChildRunning = !waitingIdle
			}
			m.mu.Unlock()
			if isChildRunning {
				b.Subagents++
			}
		}
	}
	m.mu.Lock()
	s.busy = b
	m.mu.Unlock()
	return b
}

// ------------------------------------------------- finished background work
//
// 2026-11-23: a long-lived Claude Code process reports a background command
// or sub-agent that finished (a task_notification event) and, while it
// waits, usually takes it up itself with a new turn (observeStreamLine).
// A notification that arrives while the process waits is kept in
// meta.bg_pending until a turn starts; when none started within a grace
// period, the session nudger tells the agent (internal/sessionnudge,
// Deps.Background).  The order of the stream decides, not time stamps.

// BackgroundDone is background work of a resting session that finished
// while it waited.
type BackgroundDone struct {
	ID, Name, Kind, Status string
	ExitCode               *int64
	Tail                   string // the last lines of its output file ("" when unknown)
}

const (
	bgMaxAge  = 2 * time.Hour
	bgTailMax = 4096
)

var exitCodeRe = regexp.MustCompile(`(?i)exit(?:ed with)?(?: code)?[ :]+(-?\d+)`)

// noteTaskNotificationLocked records a task_notification that arrived while
// the process waits (caller holds m.mu).
func noteTaskNotificationLocked(s *Session, taskID string) {
	if taskID == "" || !waitingStreamLocked(s) {
		return
	}
	pending, _ := s.Meta.Value("bg_pending").(*pyjson.Object)
	if pending == nil {
		pending = pyjson.NewObject()
	}
	if !pending.Has(taskID) {
		pending.Set(taskID, time.Now().UTC().Format(time.RFC3339Nano))
	}
	s.Meta.Set("bg_pending", pending)
}

// taskNotificationID is the task id of a task_notification stream line of
// the main conversation ("" for any other line).
func taskNotificationID(text string) string {
	if !strings.Contains(text, "task_notification") && !strings.Contains(text, "task-notification") {
		return ""
	}
	obj, ok := jsonLineObject(text)
	if !ok || pyjson.Truthy(obj.Value("parent_tool_use_id")) {
		return ""
	}
	switch strOr(obj.Value("type")) {
	case "system":
		if strOr(obj.Value("subtype")) == "task_notification" {
			return firstString(obj, "task_id", "task-id", "shell_id", "agent_id", "tool_use_id")
		}
	case "user":
		message, _ := obj.Value("message").(*pyjson.Object)
		if message == nil {
			return ""
		}
		var texts []string
		if t, ok := message.Value("content").(string); ok {
			texts = append(texts, t)
		}
		for _, blk := range blocks(message.Value("content")) {
			if strOr(blk.Value("type")) == "text" {
				texts = append(texts, strOr(blk.Value("text")))
			}
		}
		for _, t := range texts {
			if m := taskNotificationRe.FindStringSubmatch(t); m != nil {
				for _, tag := range taskTagRe.FindAllStringSubmatch(m[1], -1) {
					if tag[1] == "task-id" || tag[1] == "task_id" {
						return strings.TrimSpace(tag[2])
					}
				}
			}
		}
	}
	return ""
}

// RestingBackgroundDone lists the background tasks and sub-agents of `s`
// whose end was reported while it waited, at least `grace` ago, with no
// turn since.
func (m *Manager) RestingBackgroundDone(s *Session, grace time.Duration) []BackgroundDone {
	m.mu.Lock()
	waiting := waitingStreamLocked(s)
	due := map[string]bool{}
	var order []string
	if pending, ok := s.Meta.Value("bg_pending").(*pyjson.Object); ok && waiting {
		now := time.Now()
		for _, id := range pending.Keys() {
			at, err := time.Parse(time.RFC3339Nano, strOr(pending.Value(id)))
			if err != nil || now.Sub(at) > bgMaxAge {
				pending.Delete(id)
				continue
			}
			if now.Sub(at) >= grace {
				due[id] = true
				order = append(order, id)
			}
		}
	}
	in := transcriptInputLocked(s)
	m.mu.Unlock()
	if len(due) == 0 {
		return nil
	}
	tasks := map[string]*pyjson.Object{} // task id -> its transcript item
	c := m.transcriptCacheFor(s.ID)
	c.mu.Lock()
	m.syncCacheLocked(c, s, in, "")
	if c.b != nil {
		for _, it := range c.b.items {
			if task, _ := it.Value("task").(*pyjson.Object); task != nil {
				tasks[strOr(task.Value("id"))] = it
			}
		}
	}
	c.mu.Unlock()
	var out []BackgroundDone
	var watchers []string
	for _, id := range order {
		d := BackgroundDone{ID: id, Kind: "background task"}
		if it := tasks[id]; it != nil {
			task, _ := it.Value("task").(*pyjson.Object)
			in, _ := it.Value("input").(*pyjson.Object)
			var command, desc, cmdLine, summary string
			if in != nil {
				command, desc = strOr(in.Value("command")), strOr(in.Value("description"))
				cmdLine, summary = strOr(in.Value("CommandLine")), strOr(in.Value("toolSummary"))
			}
			if IsWatcher(command, desc, cmdLine, summary, strOr(task.Value("description"))) {
				watchers = append(watchers, id)
				continue
			}
			toolName := pytext.Lower(strOr(it.Value("name")))
			if pytext.Lower(strOr(task.Value("type"))) == "agent" || activityAgentTools[toolName] || toolName == "invoke_subagent" {
				d.Kind = "sub-agent"
			}
			for _, name := range []string{strOr(task.Value("description")), desc, summary, command, cmdLine} {
				if name != "" {
					d.Name = truncate(strings.TrimSpace(name), 80)
					break
				}
			}
			d.Status = strOr(task.Value("status"))
			if n, isInt := pyIntValue(task.Value("exit_code")); isInt {
				d.ExitCode = &n
			} else if mm := exitCodeRe.FindStringSubmatch(strOr(task.Value("summary"))); mm != nil {
				if n, err := strconv.ParseInt(mm[1], 10, 64); err == nil {
					d.ExitCode = &n
				}
			}
			d.Tail = outputTail(strOr(task.Value("output_file")))
		}
		out = append(out, d)
	}
	m.MarkBackgroundTold(s, watchers) // the ARK watcher is plumbing: never told
	return out
}

// MarkBackgroundTold forgets reported tasks the session was told about.
func (m *Manager) MarkBackgroundTold(s *Session, ids []string) {
	if len(ids) == 0 {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	pending, _ := s.Meta.Value("bg_pending").(*pyjson.Object)
	if pending == nil {
		return
	}
	for _, id := range ids {
		pending.Delete(id)
	}
	m.saveLocked(s)
}

// clearBackgroundPendingLocked: a turn starts, and the agent sees every
// notification in it (caller holds m.mu).
func clearBackgroundPendingLocked(s *Session) {
	if s.Meta.Has("bg_pending") {
		s.Meta.Delete("bg_pending")
	}
}

// Line is the notice line: `Background task sh_1 "Train" completed (exit 0)`.
func (d BackgroundDone) Line() string {
	var b strings.Builder
	b.WriteString(strings.ToUpper(d.Kind[:1]) + d.Kind[1:] + " " + d.ID)
	if d.Name != "" {
		b.WriteString(" " + strconv.Quote(d.Name))
	}
	status := d.Status
	if status == "" || taskRunning(status) {
		status = "finished"
	}
	b.WriteString(" " + status)
	if d.ExitCode != nil {
		b.WriteString(" (exit " + strconv.FormatInt(*d.ExitCode, 10) + ")")
	}
	return b.String()
}
