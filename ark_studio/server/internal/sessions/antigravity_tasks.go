// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

// Antigravity CLI background tasks (T-0221 / C-0005, checked against agy 1.5.21).
//
// When agy's `run_command` exceeds WaitMsBeforeAsync (or runs with IsDaemon),
// stream-json keeps step_index N in state ACTIVE until the background command
// exits, while agy writes its background task record immediately on disk to:
//
//   <geminiDir>/antigravity-cli/brain/<convID>/.system_generated/logs/transcript.jsonl
//
// as a GENERIC line with status RUNNING and content:
//   "Tool is running as a background task with task id: <convID>/task-<N>"
// and streams live command output to:
//
//   <brainDir>/.system_generated/tasks/task-<N>.log
//
// When the command finishes, transcript.jsonl records a SYSTEM_MESSAGE from
// sender=<convID>/task-<N> ("Task id \"...\" finished with result:...") and/or
// a DONE/ERROR update for step_index N.
//
// Like codex_rollout.go, ARK follows transcript.jsonl incrementally via
// rolloutTail + rolloutCache and appends deduplicated `ark_agy_bg_task` lines
// to stdout.jsonl so the transcript builder attaches/updates the `task` record
// on tool item `agy-<convID>-<step>` (and marks leftover running tasks stopped
// when the agy process exits at turn end).

import (
	"encoding/json"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pyos"
	"arkstudio/go/internal/compat/pytext"
	"arkstudio/go/internal/providers"
	"arkstudio/go/internal/secretredact"
)

// agyBgTask is one background task started by an Antigravity CLI turn.
type agyBgTask struct {
	ConvID      string
	StepIndex   int64
	TaskID      string
	Description string
	Status      string // running | completed | failed | stopped
	StartedAt   string
	EndedAt     string
	LastOutput  string
	Summary     string
	OutputFile  string
	ExitCode    *int
}

type agyBrainLine struct {
	StepIndex   *int64 `json:"step_index"`
	Source      string `json:"source"`
	Type        string `json:"type"`
	Status      string `json:"status"`
	CreatedAt   string `json:"created_at"`
	CompletedAt string `json:"completed_at"`
	Sender      string `json:"sender"`
	Content     string `json:"content"`
}

var (
	agyBgTaskStartRe   = regexp.MustCompile(`(?i)Tool is running as a background task with task id:\s*([^\s"'<>]+)`)
	agyTaskDescRe      = regexp.MustCompile(`(?m)^Task Description:\s*(.+)$`)
	agyCreatedAtRe     = regexp.MustCompile(`(?m)^Created At:\s*(.+)$`)
	agyCompletedAtRe   = regexp.MustCompile(`(?m)^Completed At:\s*(.+)$`)
	agyMsgTimestampRe  = regexp.MustCompile(`\btimestamp=([^\s]+)`)
	agyMsgSenderRe     = regexp.MustCompile(`\bsender=([^\s]+)`)
	agyTaskFinishedRe  = regexp.MustCompile(`(?i)Task id "([^"]+)" finished with result:(?s:(.*))`)
	agyTaskCancelledRe = regexp.MustCompile(`(?i)Task "([^"]+)" (?:cancel+ed|killed)\.?`)
	agyCmdExitRe       = regexp.MustCompile(`(?i)Command exited with code (-?\d+)`)
	agyTaskLogNameRe   = regexp.MustCompile(`(?:^|/)(task-(\d+))$`)
	agyTaskIDConvRe    = regexp.MustCompile(`^([A-Za-z0-9._:-]{8,120})/task-(\d+)$`)
	agyManageTaskIDRe  = regexp.MustCompile(`(?im)^Task:\s*([^\s]+)`)
	agyManageStatusRe  = regexp.MustCompile(`(?im)^Status:\s*([A-Za-z_]+)`)
	agyManageLogRe     = regexp.MustCompile(`(?im)^Log:\s*(?:file://)?([^\s]+)`)
	agyManageLogOutRe  = regexp.MustCompile(`(?im)^Log output:[ \t]*\r?\n?(?s:(.*))`)
)

// agyBrainDir is <geminiDir>/antigravity-cli/brain/<convID>, or "" when invalid.
func agyBrainDir(geminiDir, convID string) string {
	if !nativeIDRe.MatchString(convID) {
		return ""
	}
	dir := strings.TrimSpace(geminiDir)
	if dir == "" {
		if home := pyos.Home(); home != "" {
			dir = providers.AntigravityDir(home)
		}
	}
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, "antigravity-cli", "brain", convID)
}

// agyTaskLogPath is <brainDir>/.system_generated/tasks/task-<step>.log.
func agyTaskLogPath(brainDir, taskID string, step int64) string {
	name := ""
	if m := agyTaskLogNameRe.FindStringSubmatch(taskID); m != nil {
		name = m[1]
	} else if step >= 0 {
		name = "task-" + strconv.FormatInt(step, 10)
	}
	if name == "" || brainDir == "" {
		return ""
	}
	return filepath.Join(brainDir, ".system_generated", "tasks", name+".log")
}

// agyParentTasks incrementally scans one conversation's brain transcript.jsonl.
type agyParentTasks struct {
	mu       sync.Mutex
	brainDir string
	convID   string
	tail     rolloutTail
	tasks    []agyBgTask
	byID     map[string]int
	byStep   map[int64]int
}

var agyTasksCache rolloutCache[agyParentTasks]

func matchGroup(re *regexp.Regexp, text string) string {
	if m := re.FindStringSubmatch(text); m != nil {
		return strings.TrimSpace(m[1])
	}
	return ""
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

// agyNormalizeTaskStatus maps Antigravity task status spellings to ARK's
// canonical statuses: running | completed | failed | stopped.
func agyNormalizeTaskStatus(raw string) string {
	switch pytext.Lower(pytext.Strip(raw)) {
	case "running", "started", "in_progress", "pending", "queued", "async_launched", "launched":
		return "running"
	case "done", "completed", "complete", "success", "succeeded", "ok", "finished", "exited":
		return "completed"
	case "failed", "error", "errored", "failure", "timeout", "timed_out":
		return "failed"
	case "cancelled", "canceled", "killed", "stopped", "interrupted", "aborted":
		return "stopped"
	}
	return ""
}

// agyResultStatus derives status and exit code from a task result body.
func agyResultStatus(body string) (string, *int) {
	if m := agyCmdExitRe.FindStringSubmatch(body); m != nil {
		if code, err := strconv.Atoi(m[1]); err == nil {
			if code == 0 {
				return "completed", &code
			}
			return "failed", &code
		}
	}
	if m := exitCodeRe.FindStringSubmatch(body); m != nil {
		if code, err := strconv.Atoi(m[1]); err == nil {
			if code == 0 {
				return "completed", &code
			}
			return "failed", &code
		}
	}
	low := strings.ToLower(body)
	if strings.Contains(low, "cancelled") || strings.Contains(low, "canceled") || strings.Contains(low, "killed") {
		return "stopped", nil
	}
	if strings.Contains(low, "timed out") || strings.Contains(low, "error:") || strings.Contains(low, "failed") {
		return "failed", nil
	}
	return "completed", nil
}

var agySummaryTagRe = regexp.MustCompile(`(?i)</?[a-z_-]+>`)

// agyTaskSummary extracts a redacted single-line summary from a task result body.
func agyTaskSummary(body string, exitCode *int) string {
	cleaned, _ := agyOutputHeader(cleanOutput(body))
	cleaned = agySummaryTagRe.ReplaceAllString(cleaned, "\n")
	cleaned, _ = secretredact.Text(cleaned, nil)
	if line := lastLine(cleaned, maxTaskText); line != "" {
		return line
	}
	if exitCode != nil {
		return "Command exited with code " + strconv.Itoa(*exitCode)
	}
	return ""
}

// sync reads the lines transcript.jsonl gained since the last look (p.mu held).
func (p *agyParentTasks) sync() {
	lines, reset := p.tail.read()
	if reset {
		p.tasks, p.byID, p.byStep = nil, nil, nil
	}
	if p.byID == nil {
		p.byID = map[string]int{}
	}
	if p.byStep == nil {
		p.byStep = map[int64]int{}
	}
	for _, raw := range lines {
		var rec agyBrainLine
		if json.Unmarshal(raw, &rec) != nil {
			continue
		}
		// 1. Background task launch record (GENERIC status RUNNING with task id).
		// Require GENERIC + RUNNING and a valid <this-convID>/task-<N> ID so
		// quoted command output (e.g. printed logs or subagent messages) never
		// creates phantom running tasks or corrupted IDs.
		if strings.EqualFold(rec.Type, "GENERIC") && strings.EqualFold(rec.Status, "RUNNING") {
			if m := agyBgTaskStartRe.FindStringSubmatch(rec.Content); m != nil {
				taskID := strings.TrimRight(strings.TrimSpace(m[1]), ".,;")
				if cm := agyTaskIDConvRe.FindStringSubmatch(taskID); cm == nil || (p.convID != "" && cm[1] != p.convID) {
					continue
				}
				step := int64(-1)
				if rec.StepIndex != nil {
					step = *rec.StepIndex
				} else if sm := agyTaskLogNameRe.FindStringSubmatch(taskID); sm != nil {
					if n, err := strconv.ParseInt(sm[2], 10, 64); err == nil {
						step = n
					}
				}
				desc := matchGroup(agyTaskDescRe, rec.Content)
				if desc != "" {
					desc, _ = secretredact.Text(desc, nil)
					desc = truncate(desc, maxTaskText)
				}
				startedAt := firstNonEmpty(rec.CreatedAt, matchGroup(agyCreatedAtRe, rec.Content))
				outFile := agyTaskLogPath(p.brainDir, taskID, step)
				if idx, known := p.byID[taskID]; known {
					t := &p.tasks[idx]
					if t.StepIndex < 0 && step >= 0 {
						t.StepIndex = step
						p.byStep[step] = idx
					}
					if t.Description == "" && desc != "" {
						t.Description = desc
					}
					if t.StartedAt == "" && startedAt != "" {
						t.StartedAt = startedAt
					}
					if t.OutputFile == "" && outFile != "" {
						t.OutputFile = outFile
					}
					continue
				}
				idx := len(p.tasks)
				p.tasks = append(p.tasks, agyBgTask{
					ConvID:      p.convID,
					StepIndex:   step,
					TaskID:      taskID,
					Description: desc,
					Status:      "running",
					StartedAt:   startedAt,
					OutputFile:  outFile,
				})
				p.byID[taskID] = idx
				if step >= 0 {
					p.byStep[step] = idx
				}
				continue
			}
		}

		// 1b. manage_task status report in GENERIC output (e.g. "Task: <id>\nStatus: DONE").
		if strings.EqualFold(rec.Type, "GENERIC") {
			if mtID := matchGroup(agyManageTaskIDRe, rec.Content); mtID != "" {
				if idx, ok := p.byID[mtID]; ok {
					if norm := agyNormalizeTaskStatus(matchGroup(agyManageStatusRe, rec.Content)); norm != "" && !taskRunning(norm) {
						t := &p.tasks[idx]
						t.Status = norm
						if endedAt := firstNonEmpty(rec.CompletedAt, rec.CreatedAt, matchGroup(agyCompletedAtRe, rec.Content)); endedAt != "" {
							t.EndedAt = endedAt
						}
						continue
					}
				}
			}
		}

		// 2. Completion notification via SYSTEM_MESSAGE (or finished-with-result text).
		if strings.EqualFold(rec.Type, "SYSTEM_MESSAGE") || agyTaskFinishedRe.MatchString(rec.Content) {
			taskID, body := "", ""
			if m := agyTaskFinishedRe.FindStringSubmatch(rec.Content); m != nil {
				taskID = strings.TrimSpace(m[1])
				body = strings.TrimSpace(m[2])
			} else if rec.Sender != "" {
				if _, ok := p.byID[rec.Sender]; ok {
					taskID = rec.Sender
					body = strings.TrimSpace(rec.Content)
				}
			} else if sender := matchGroup(agyMsgSenderRe, rec.Content); sender != "" {
				if _, ok := p.byID[sender]; ok {
					taskID = sender
					body = strings.TrimSpace(rec.Content)
				}
			}
			if idx, ok := p.byID[taskID]; ok {
				status, code := agyResultStatus(body)
				endedAt := firstNonEmpty(rec.CompletedAt, rec.CreatedAt, matchGroup(agyCompletedAtRe, rec.Content), matchGroup(agyMsgTimestampRe, rec.Content))
				t := &p.tasks[idx]
				t.Status = status
				if code != nil {
					t.ExitCode = code
				}
				if endedAt != "" {
					t.EndedAt = endedAt
				}
				if sum := agyTaskSummary(body, code); sum != "" {
					t.Summary = sum
				}
				continue
			}
		}

		// 3. Cancellation notice (e.g. from manage_task kill).
		if m := agyTaskCancelledRe.FindStringSubmatch(rec.Content); m != nil {
			if idx, ok := p.byID[strings.TrimSpace(m[1])]; ok {
				t := &p.tasks[idx]
				t.Status = "stopped"
				if endedAt := firstNonEmpty(rec.CompletedAt, rec.CreatedAt, matchGroup(agyCompletedAtRe, rec.Content)); endedAt != "" {
					t.EndedAt = endedAt
				}
				t.Summary = "Cancelled"
				continue
			}
		}

		// 4. Subsequent GENERIC (or same step_index) terminal update (DONE/ERROR/CANCELLED).
		if rec.StepIndex != nil {
			if idx, ok := p.byStep[*rec.StepIndex]; ok {
				norm := agyNormalizeTaskStatus(rec.Status)
				if norm == "" || taskRunning(norm) {
					continue
				}
				t := &p.tasks[idx]
				var code *int
				status := norm
				if norm == "completed" {
					if strings.TrimSpace(rec.Content) != "" {
						status, code = agyResultStatus(rec.Content)
					} else if !taskRunning(t.Status) {
						// Do not overwrite an earlier failure/stop with an empty DONE.
						status = t.Status
					}
				} else if norm == "failed" {
					_, code = agyResultStatus(rec.Content)
				}
				t.Status = status
				if code != nil {
					t.ExitCode = code
				}
				if endedAt := firstNonEmpty(rec.CompletedAt, rec.CreatedAt, matchGroup(agyCompletedAtRe, rec.Content)); endedAt != "" {
					t.EndedAt = endedAt
				}
				if sum := agyTaskSummary(rec.Content, code); sum != "" {
					t.Summary = sum
				}
			}
		}
	}
}

// agyBgTasks returns the background tasks of conversation `convID` in start
// order, with redacted tail lines read from each task's log file.
func agyBgTasks(geminiDir, convID string) []agyBgTask {
	brainDir := agyBrainDir(geminiDir, convID)
	if brainDir == "" {
		return nil
	}
	path := agyParentTranscriptPath(geminiDir, convID)
	if path == "" {
		path = filepath.Join(brainDir, ".system_generated", "logs", "transcript.jsonl")
	}
	p := agyTasksCache.get(path, func() *agyParentTasks {
		return &agyParentTasks{brainDir: brainDir, convID: convID, tail: rolloutTail{path: path}}
	})
	p.mu.Lock()
	p.sync()
	out := append([]agyBgTask(nil), p.tasks...)
	p.mu.Unlock()
	for i := range out {
		if out[i].OutputFile != "" {
			if tail := outputTail(out[i].OutputFile); tail != "" {
				out[i].LastOutput = lastLine(cleanOutput(tail), maxTaskText)
			}
		}
	}
	return out
}

// agyBgTaskLine encodes one background task snapshot as a synthetic agy
// stream-json event line (`{"event":"ark_agy_bg_task",...}`).  `live` marks a
// line written while the turn runs; non-live lines written after turn end
// treat any still-running task as stopped.
func agyBgTaskLine(t agyBgTask, live bool) string {
	ev := map[string]any{
		"event":           "ark_agy_bg_task",
		"conversation_id": t.ConvID,
		"step_index":      t.StepIndex,
		"task_id":         t.TaskID,
		"status":          t.Status,
	}
	if t.Description != "" {
		ev["description"] = t.Description
	}
	if t.StartedAt != "" {
		ev["started_at"] = t.StartedAt
	}
	if t.EndedAt != "" {
		ev["ended_at"] = t.EndedAt
	}
	if t.LastOutput != "" {
		ev["last_output"] = t.LastOutput
	}
	if t.Summary != "" {
		ev["summary"] = t.Summary
	}
	if t.OutputFile != "" {
		ev["output_file"] = t.OutputFile
	}
	if t.ExitCode != nil {
		ev["exit_code"] = *t.ExitCode
	}
	if live {
		ev["live"] = true
	}
	raw, _ := json.Marshal(ev)
	return string(raw)
}

// agyToolKeyFromTaskID maps "<convID>/task-<step>" to its tool key "agy-<convID>-<step>".
func agyToolKeyFromTaskID(taskID string) string {
	m := agyTaskIDConvRe.FindStringSubmatch(taskID)
	if m == nil {
		return ""
	}
	step, err := strconv.ParseInt(m[2], 10, 64)
	if err != nil {
		return ""
	}
	return agyToolKey(m[1], step)
}

// attachAgyTask returns the task record for (taskID, toolID), attaching it to
// the matching tool item if present (and dropping any earlier orphan task item
// that referred to the same record).
func attachAgyTask(b *transcriptBuilder, taskID, toolID string, started any) *pyjson.Object {
	task := b.taskFor(taskID, toolID, started)
	if toolID != "" {
		if tool := b.tools[toolID]; tool != nil && tool.Value("task") == nil {
			tool.Set("task", task)
			for i := len(b.items) - 1; i >= 0; i-- {
				if b.items[i].Value("type") == "task" && b.items[i].Value("task") == task {
					b.items = append(b.items[:i], b.items[i+1:]...)
					break
				}
			}
		}
	}
	return task
}

func agyBgToolCandidate(b *transcriptBuilder, it *pyjson.Object, taskID string) bool {
	if it == nil || it.Value("type") != "tool" {
		return false
	}
	name := pytext.Lower(strOr(it.Value("name")))
	if name != "run_command" && name != "schedule" && name != "run_workflow" {
		return false
	}
	if existing, ok := it.Value("task").(*pyjson.Object); ok && existing != nil {
		eid := strOr(existing.Value("id"))
		if eid == taskID && taskID != "" {
			return true
		}
		// Skip tools already bound to a different real disk task ID.
		if eid != "" && b.agy.boundTasks != nil && b.agy.boundTasks[eid] {
			return false
		}
		return true
	}
	// Exclude completed foreground run_command items (status != "running",
	// task == nil, not IsDaemon) so a disk bg task never hijacks an unrelated
	// finished command.
	if name == "run_command" && pytext.Lower(strOr(it.Value("status"))) != "running" {
		in, _ := it.Value("input").(*pyjson.Object)
		isDaemon := in != nil && (pyjson.Truthy(in.Value("IsDaemon")) || pyjson.Truthy(in.Value("is_daemon")))
		if !isDaemon {
			return false
		}
	}
	return true
}

func agyBgToolDescCandidates(it *pyjson.Object) []string {
	if it == nil {
		return nil
	}
	in, _ := it.Value("input").(*pyjson.Object)
	task, _ := it.Value("task").(*pyjson.Object)
	raws := make([]string, 0, 7)
	if task != nil {
		raws = append(raws, strOr(task.Value("description")))
	}
	if in != nil {
		raws = append(raws,
			strOr(in.Value("toolSummary")),
			strOr(in.Value("CommandLine")),
			strOr(in.Value("command")),
			strOr(in.Value("description")),
			strOr(in.Value("Description")),
			strOr(in.Value("Prompt")),
		)
	}
	cands := make([]string, 0, len(raws))
	for _, raw := range raws {
		if c := strings.ToLower(strings.TrimSpace(raw)); c != "" {
			cands = append(cands, c)
		}
	}
	return cands
}

func agyBgToolDescExact(it *pyjson.Object, normDesc string) bool {
	if normDesc == "" {
		return false
	}
	for _, c := range agyBgToolDescCandidates(it) {
		if c == normDesc {
			return true
		}
	}
	return false
}

func agyBgToolDescSubstr(it *pyjson.Object, normDesc string) bool {
	if normDesc == "" {
		return false
	}
	for _, c := range agyBgToolDescCandidates(it) {
		if (len(c) >= 6 && strings.Contains(normDesc, c)) || (len(normDesc) >= 6 && strings.Contains(c, normDesc)) {
			return true
		}
	}
	return false
}

func agyBgToolDescCompatible(it *pyjson.Object, desc string) bool {
	normDesc := strings.ToLower(strings.TrimSpace(desc))
	if normDesc == "" {
		return true
	}
	cands := agyBgToolDescCandidates(it)
	if len(cands) == 0 {
		return true
	}
	for _, c := range cands {
		if c == normDesc || (len(c) >= 6 && strings.Contains(normDesc, c)) || (len(normDesc) >= 6 && strings.Contains(c, normDesc)) {
			return true
		}
	}
	return false
}

// agyFindMatchingBgTool finds an existing ACP run_command / schedule /
// run_workflow tool item to correlate with a disk `ark_agy_bg_task` event when
// ACP's synthetic step_seq does not match the brain transcript's step_index.
func agyFindMatchingBgTool(b *transcriptBuilder, taskID, desc string) *pyjson.Object {
	if b == nil {
		return nil
	}
	isUnresolvedRunning := func(it *pyjson.Object) bool {
		if task, ok := it.Value("task").(*pyjson.Object); ok && task != nil {
			return taskRunning(strOr(task.Value("status")))
		}
		return pytext.Lower(strOr(it.Value("status"))) == "running"
	}
	// Pass 0: already carrying this exact taskID.
	if taskID != "" {
		for _, it := range b.items {
			if it == nil || it.Value("type") != "tool" {
				continue
			}
			if existing, ok := it.Value("task").(*pyjson.Object); ok && existing != nil && strOr(existing.Value("id")) == taskID {
				return it
			}
		}
	}
	normDesc := strings.ToLower(strings.TrimSpace(desc))
	// Pass 1a: exact description/summary match (oldest-first among unresolved
	// running candidates so concurrent same-summary tasks bind in FIFO order).
	if normDesc != "" {
		var exactFallback *pyjson.Object
		for _, it := range b.items {
			if !agyBgToolCandidate(b, it, taskID) || !agyBgToolDescExact(it, normDesc) {
				continue
			}
			if isUnresolvedRunning(it) {
				return it
			}
			if exactFallback == nil {
				exactFallback = it
			}
		}
		if exactFallback != nil {
			return exactFallback
		}
		// Pass 1b: substring description/summary match (oldest-first).
		var substrFallback *pyjson.Object
		for _, it := range b.items {
			if !agyBgToolCandidate(b, it, taskID) || !agyBgToolDescSubstr(it, normDesc) {
				continue
			}
			if isUnresolvedRunning(it) {
				return it
			}
			if substrFallback == nil {
				substrFallback = it
			}
		}
		if substrFallback != nil {
			return substrFallback
		}
	}
	// Pass 2: oldest unresolved running background tool candidate.
	for _, it := range b.items {
		if !agyBgToolCandidate(b, it, taskID) {
			continue
		}
		if isUnresolvedRunning(it) {
			return it
		}
	}
	return nil
}

// applyAgyBgTaskEvent applies one `ark_agy_bg_task` event to the matching
// `agy-<conv>-<step>` tool item (or a hidden task item when the call is not in
// this transcript).
func applyAgyBgTaskEvent(b *transcriptBuilder, obj *pyjson.Object, at any) {
	if b == nil || obj == nil {
		return
	}
	convID := strOr(obj.Value("conversation_id"))
	step, hasStep := pyIntValue(obj.Value("step_index"))
	taskID := firstString(obj, "task_id", "id")
	// Drop malformed task IDs (e.g. historical stdout.jsonl lines that captured
	// escaped "\nTask" text or subagent task IDs belonging to another conversation).
	if taskID != "" {
		if strings.ContainsAny(taskID, "\r\n\t \\") {
			return
		}
		if cm := agyTaskIDConvRe.FindStringSubmatch(taskID); cm != nil && convID != "" && cm[1] != convID {
			return
		}
	}
	toolID := ""
	if convID != "" && hasStep && step >= 0 {
		toolID = agyToolKey(convID, step)
	} else if taskID != "" {
		toolID = agyToolKeyFromTaskID(taskID)
	}
	if taskID == "" && toolID == "" {
		return
	}
	status := agyNormalizeTaskStatus(strOr(obj.Value("status")))
	if status == "" {
		status = "running"
	}
	if taskRunning(status) && !pyjson.Truthy(obj.Value("live")) {
		status = "stopped"
	}
	started := or(nilIfEmpty(firstString(obj, "started_at")), at)
	desc := firstString(obj, "description")
	var matchedTool *pyjson.Object
	if toolID != "" {
		if cand := b.tools[toolID]; cand != nil {
			existing, _ := cand.Value("task").(*pyjson.Object)
			alreadySame := existing != nil && taskID != "" && strOr(existing.Value("id")) == taskID
			if agyBgToolCandidate(b, cand, taskID) && (alreadySame || agyBgToolDescCompatible(cand, desc)) {
				matchedTool = cand
			} else {
				// Direct toolID collides with a non-bg tool (e.g. read_file/invoke_subagent),
				// another bound task, a completed foreground command, or an unrelated description.
				toolID = ""
			}
		}
	}
	// In ACP mode, step_index in stdout.jsonl is ACP's synthetic sequence rather
	// than the brain transcript's step_index; correlate with an existing
	// run_command / schedule / run_workflow tool item and re-key its task so we
	// never double-count or orphan the disk task.
	if (taskID == "" || b.tasks == nil || b.tasks[taskID] == nil) && matchedTool == nil {
		if cand := agyFindMatchingBgTool(b, taskID, desc); cand != nil {
			matchedTool = cand
			toolID = strOr(cand.Value("id"))
			if existing, ok := cand.Value("task").(*pyjson.Object); ok && existing != nil && taskID != "" {
				if oldID := strOr(existing.Value("id")); oldID != "" && oldID != taskID && b.tasks != nil && b.tasks[oldID] == existing {
					delete(b.tasks, oldID)
				}
				existing.Set("id", taskID)
				if b.tasks == nil {
					b.tasks = map[string]*pyjson.Object{}
				}
				b.tasks[taskID] = existing
			}
		}
	}
	task := attachAgyTask(b, taskID, toolID, started)
	if taskID != "" {
		if b.agy.boundTasks == nil {
			b.agy.boundTasks = map[string]bool{}
		}
		b.agy.boundTasks[taskID] = true
	}
	b.childEvents++
	if matchedTool != nil && pytext.Lower(strOr(matchedTool.Value("name"))) == "run_workflow" {
		task.Set("type", "agent")
	} else if !task.Has("type") || pytext.Lower(strOr(task.Value("type"))) != "agent" {
		task.Set("type", "command")
	}
	task.Set("background", true)
	task.Set("status", status)
	if desc := firstString(obj, "description"); desc != "" {
		task.Set("description", truncate(desc, maxTaskText))
	} else if !task.Has("description") && toolID != "" {
		if tool := b.tools[toolID]; tool != nil {
			if in, _ := tool.Value("input").(*pyjson.Object); in != nil {
				if fallback := firstString(in, "toolSummary", "description", "CommandLine", "command"); fallback != "" {
					task.Set("description", truncate(firstLineOf(fallback), maxTaskText))
				}
			}
		}
	}
	if last := firstString(obj, "last_output", "last"); last != "" {
		task.Set("last", truncate(last, maxTaskText))
	}
	if sum := firstString(obj, "summary"); sum != "" {
		task.Set("summary", truncate(sum, maxTaskText))
	}
	if s := firstString(obj, "started_at"); s != "" {
		task.Set("started_at", s)
	} else if !task.Has("started_at") && at != nil {
		task.Set("started_at", at)
	}
	if taskRunning(status) {
		task.Delete("ended_at")
	} else if ended := or(nilIfEmpty(firstString(obj, "ended_at")), at); ended != nil {
		task.Set("ended_at", ended)
	}
	if outFile := firstString(obj, "output_file"); outFile != "" {
		task.Set("output_file", truncate(outFile, maxTaskText))
	}
	if code, ok := pyIntValue(obj.Value("exit_code")); ok {
		task.Set("exit_code", code)
	}
}

// applyAgyManageTask updates a tracked background task from a completed
// `manage_task` tool call (`Action: "status"` or `Action: "kill"`).
func applyAgyManageTask(b *transcriptBuilder, input *pyjson.Object, output string, failed bool, at any) {
	if b == nil || failed {
		return
	}
	action := ""
	taskID := ""
	if input != nil {
		action = pytext.Lower(firstString(input, "Action", "action"))
		taskID = firstString(input, "TaskId", "task_id", "taskId", "id")
	}
	if taskID == "" {
		taskID = firstNonEmpty(matchGroup(agyManageTaskIDRe, output), matchGroup(agyTaskCancelledRe, output))
	}
	if taskID == "" {
		return
	}
	if action == "" {
		switch {
		case agyTaskCancelledRe.MatchString(output):
			action = "kill"
		case agyManageStatusRe.MatchString(output):
			action = "status"
		}
	}
	if action != "kill" && action != "status" {
		return
	}
	toolID := agyToolKeyFromTaskID(taskID)
	var started any = at
	if toolID != "" {
		if tool := b.tools[toolID]; tool != nil && tool.Value("at") != nil {
			started = tool.Value("at")
		}
	}
	task := attachAgyTask(b, taskID, toolID, started)
	task.Set("type", "command")
	task.Set("background", true)
	b.childEvents++

	switch action {
	case "kill":
		task.Set("status", "stopped")
		if at != nil {
			task.Set("ended_at", at)
		}
		task.Set("summary", "Cancelled")
	case "status":
		st := agyNormalizeTaskStatus(matchGroup(agyManageStatusRe, output))
		if st != "" {
			task.Set("status", st)
			if taskRunning(st) {
				task.Delete("ended_at")
			} else if at != nil {
				task.Set("ended_at", at)
			}
		}
		if logPath := matchGroup(agyManageLogRe, output); logPath != "" {
			task.Set("output_file", truncate(logPath, maxTaskText))
		}
		if m := agyManageLogOutRe.FindStringSubmatch(output); m != nil {
			cleaned, _ := secretredact.Text(cleanOutput(m[1]), nil)
			if line := lastLine(cleaned, maxTaskText); line != "" {
				task.Set("last", line)
				if st != "" && !taskRunning(st) {
					task.Set("summary", line)
				}
			}
		}
	}
}

type agyTaskSeenState struct {
	mu   sync.Mutex
	seen map[string]string
}

var agyTasksSeen sync.Map // *Session -> *agyTaskSeenState

func agyTaskSeenFor(s *Session) *agyTaskSeenState {
	if v, ok := agyTasksSeen.Load(s); ok {
		return v.(*agyTaskSeenState)
	}
	st := &agyTaskSeenState{seen: map[string]string{}}
	actual, _ := agyTasksSeen.LoadOrStore(s, st)
	return actual.(*agyTaskSeenState)
}

// maxRFC3339Time returns the latest valid RFC3339 timestamp among candidates.
func maxRFC3339Time(candidates ...string) time.Time {
	var best time.Time
	for _, s := range candidates {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
			if ts, err := time.Parse(layout, s); err == nil {
				if best.IsZero() || ts.After(best) {
					best = ts
				}
				break
			}
		}
	}
	return best
}

// isBeforeProcessStart reports whether a background task started before the
// current agy OS process launched (with a 5s clock-skew tolerance); a child
// command from an earlier process run cannot still be running after resume.
func isBeforeProcessStart(startedAt string, procStart time.Time) bool {
	if procStart.IsZero() || strings.TrimSpace(startedAt) == "" {
		return false
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
		if ts, err := time.Parse(layout, strings.TrimSpace(startedAt)); err == nil {
			return ts.Before(procStart.Add(-5 * time.Second))
		}
	}
	return false
}

// antigravityTasksScan reads the background tasks of `convID` from disk and
// appends any changed `ark_agy_bg_task` event lines to `s`'s stdout log.
// `live` is true while the agy process runs; false after the turn ends (any
// task still marked running is settled as stopped).
func (m *Manager) antigravityTasksScan(s *Session, convID, geminiDir string, live bool) {
	if m == nil || s == nil {
		return
	}
	m.mu.Lock()
	platform := strings.ToLower(strOr(s.Meta.Value("platform")))
	if convID == "" {
		convID = s.antigravity.native
	}
	if convID == "" {
		convID = strOr(s.Meta.Value("native_session_id"))
	}
	procStart := maxRFC3339Time(
		strOr(s.Meta.Value("started_at")),
		strOr(s.Meta.Value("continued_at")),
		strOr(s.Meta.Value("resumed_natively_at")),
	)
	m.mu.Unlock()
	if platform != PlatformAntigravity || convID == "" {
		return
	}
	tasks := agyBgTasks(geminiDir, convID)
	if len(tasks) == 0 {
		return
	}
	seen := agyTaskSeenFor(s)
	for _, t := range tasks {
		if taskRunning(t.Status) && (!live || isBeforeProcessStart(t.StartedAt, procStart)) {
			t.Status = "stopped"
		}
		line := agyBgTaskLine(t, live)
		key := t.TaskID
		if key == "" {
			key = "step:" + strconv.FormatInt(t.StepIndex, 10)
		}
		liveSig := t.Status + "\x00" + t.LastOutput + "\x00" + t.Summary
		seen.mu.Lock()
		var same bool
		if live {
			same = seen.seen["live:"+key] == liveSig
		} else {
			same = seen.seen["line:"+key] == line
		}
		seen.seen["live:"+key] = liveSig
		seen.seen["line:"+key] = line
		seen.mu.Unlock()
		if !same {
			m.appendEvent(s, "stdout", line, "")
		}
	}
}
