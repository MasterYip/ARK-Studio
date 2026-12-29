// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

// DeepSeek Harness subagent lifecycle reconciliation (T-0831).
//
// The stream bridge forwards the parent Session's durable subagent facts:
// `subagent/catalog` (childId <-> name/label), the Cordis `subagent/end`
// settlement edge, the cold-resume `subagent/start` edge, and the parent
// `subagent-settled` user message. These helpers keep each subagent tool
// item's task record in sync so activity/sidebar/busy counters settle finished
// children without waiting for a model-issued `list_agents` snapshot.

import (
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
)

// dshSubagentEnd is the terminal state reported by a DSH subagent settlement
// event, kept so a start receipt that arrives after the settlement cannot
// resurrect the child.
type dshSubagentEnd struct {
	status     string
	stopReason string
	summary    string
	at         any
}

func dshSubagentNameFromTask(task *pyjson.Object) string {
	if task == nil {
		return ""
	}
	if id := strOr(task.Value("id")); strings.HasPrefix(id, "dsh-agent:") {
		return strings.TrimPrefix(id, "dsh-agent:")
	}
	return ""
}

func (b *transcriptBuilder) dshAgentSettledFor(childID, name string) (dshSubagentEnd, bool) {
	if b.dsh.agentSettled == nil {
		return dshSubagentEnd{}, false
	}
	if childID != "" {
		if end, ok := b.dsh.agentSettled[childID]; ok {
			return end, true
		}
	}
	if name != "" {
		if end, ok := b.dsh.agentSettled[name]; ok {
			return end, true
		}
		if cid := b.dsh.agentChildIDs[name]; cid != "" {
			if end, ok := b.dsh.agentSettled[cid]; ok {
				return end, true
			}
		}
	}
	return dshSubagentEnd{}, false
}

func (b *transcriptBuilder) dshApplySubagentEnd(task *pyjson.Object, end dshSubagentEnd) {
	if task == nil {
		return
	}
	task.Set("status", end.status)
	if end.at != nil {
		task.Set("ended_at", end.at)
	}
	if end.stopReason != "" {
		task.Set("stop_reason", end.stopReason)
	}
	if end.summary != "" {
		task.Set("summary", truncate(end.summary, maxTaskText))
	}
}

func (b *transcriptBuilder) dshRememberSubagentEnd(childID, name string, end dshSubagentEnd) {
	if b.dsh.agentSettled == nil {
		b.dsh.agentSettled = map[string]dshSubagentEnd{}
	}
	if childID != "" {
		b.dsh.agentSettled[childID] = end
	}
	if name != "" {
		b.dsh.agentSettled[name] = end
	}
}

func (b *transcriptBuilder) dshClearSubagentEnd(childID, name string) {
	if b.dsh.agentSettled == nil {
		return
	}
	if childID != "" {
		delete(b.dsh.agentSettled, childID)
	}
	if name != "" {
		delete(b.dsh.agentSettled, name)
	}
	if cid := b.dsh.agentChildIDs[name]; cid != "" {
		delete(b.dsh.agentSettled, cid)
	}
}

func (b *transcriptBuilder) dshRememberSubagent(childID, name string) {
	if childID == "" || name == "" {
		return
	}
	if b.dsh.agentNames == nil {
		b.dsh.agentNames = map[string]string{}
	}
	if b.dsh.agentChildIDs == nil {
		b.dsh.agentChildIDs = map[string]string{}
	}
	b.dsh.agentNames[childID] = name
	b.dsh.agentChildIDs[name] = childID
}

// dshSubagentTaskFor finds the task record of a DSH child by its catalog
// childId or model-facing name (the task id is `dsh-agent:<name>`).
func (b *transcriptBuilder) dshSubagentTaskFor(name, childID string) *pyjson.Object {
	for i := len(b.items) - 1; i >= 0; i-- {
		it := b.items[i]
		if it == nil {
			continue
		}
		typ := it.Value("type")
		isSubTool := typ == "tool" && pytext.Lower(strOr(it.Value("name"))) == "subagent"
		if !isSubTool && typ != "task" {
			continue
		}
		task, _ := it.Value("task").(*pyjson.Object)
		if task == nil {
			continue
		}
		if childID != "" && strOr(task.Value("child_id")) == childID {
			return task
		}
		if name != "" && ((isSubTool && dshSubagentName(it) == name) || strOr(task.Value("id")) == "dsh-agent:"+name) {
			return task
		}
	}
	return nil
}

// dshEnsureSubagentTask returns an existing DSH child task record or
// synthesizes a hidden {type: "task"} entry when the original `subagent` tool
// call is absent (e.g. cold resume).
func (b *transcriptBuilder) dshEnsureSubagentTask(name, childID string, at any) *pyjson.Object {
	if task := b.dshSubagentTaskFor(name, childID); task != nil {
		return task
	}
	tid := "dsh-agent:" + name
	if name == "" {
		tid = "dsh-agent:" + childID
	}
	task := pyjson.NewObject("id", tid, "type", "agent", "background", true, "status", "running")
	if childID != "" {
		task.Set("child_id", childID)
	}
	if name != "" {
		task.Set("description", truncate(name, maxTaskText))
	}
	if at != nil {
		task.Set("started_at", at)
	}
	b.items = append(b.items, pyjson.NewObject("id", b.nextID("k"), "type", "task", "task", task, "at", at, "source", "stdout"))
	if b.tasks == nil {
		b.tasks = map[string]*pyjson.Object{}
	}
	b.tasks[tid] = task
	return task
}

func (b *transcriptBuilder) dshSubagentRegistered(obj *pyjson.Object) {
	childID := pytext.Strip(firstString(obj, "childId", "child_id", "id"))
	name := pytext.Strip(firstString(obj, "name"))
	if childID == "" || name == "" {
		return
	}
	b.dshRememberSubagent(childID, name)
	if task := b.dshSubagentTaskFor(name, ""); task != nil {
		if !task.Has("child_id") {
			task.Set("child_id", childID)
		}
		if desc := pytext.Strip(firstString(obj, "label", "description")); desc != "" && !task.Has("description") {
			task.Set("description", truncate(desc, maxTaskText))
		}
	}
}

func (b *transcriptBuilder) dshSubagentStartedEvent(obj *pyjson.Object, at any) {
	childID := pytext.Strip(firstString(obj, "childId", "child_id", "id"))
	name := pytext.Strip(firstString(obj, "name"))
	if childID == "" && name == "" {
		return
	}
	if childID != "" && name != "" {
		b.dshRememberSubagent(childID, name)
	}
	if name == "" && childID != "" {
		name = b.dsh.agentNames[childID]
	}
	b.dshClearSubagentEnd(childID, name)
	task := b.dshEnsureSubagentTask(name, childID, at)
	task.Set("status", "running")
	task.Delete("ended_at")
	task.Delete("stop_reason")
	if childID != "" {
		task.Set("child_id", childID)
	}
	if at != nil && !task.Has("started_at") {
		task.Set("started_at", at)
	}
	b.childEvents++
}

func dshSubagentSettledStatus(stopReason string) string {
	switch pytext.Lower(pytext.Strip(stopReason)) {
	case "", "completed":
		return "completed"
	case "error", "max-tokens", "refusal":
		return "failed"
	case "aborted", "interrupted":
		return "stopped"
	case "inactive":
		return "inactive"
	default:
		return "completed"
	}
}

func (b *transcriptBuilder) dshSubagentSettled(obj *pyjson.Object, at any) {
	childID := pytext.Strip(firstString(obj, "childId", "child_id", "id"))
	name := pytext.Strip(firstString(obj, "name"))
	if childID != "" && name != "" {
		b.dshRememberSubagent(childID, name)
	}
	if name == "" && childID != "" {
		name = b.dsh.agentNames[childID]
	}
	stopReason := pytext.Strip(firstString(obj, "stopReason", "stop_reason", "status"))
	end := dshSubagentEnd{
		status:     dshSubagentSettledStatus(stopReason),
		stopReason: stopReason,
		summary:    pytext.Strip(firstString(obj, "summary", "detail")),
		at:         at,
	}
	b.dshRememberSubagentEnd(childID, name, end)
	task := b.dshEnsureSubagentTask(name, childID, at)
	if childID != "" {
		task.Set("child_id", childID)
	}
	b.dshApplySubagentEnd(task, end)
	b.childEvents++
}

// dshSettleRunningSubagents settles still-running DSH child tasks when the
// stream bridge signals a process boundary (`session`, where all old children
// are gone) or tree quiescence (`final`, which the bridge only emits after
// waitForTreeWork returns false).
func (b *transcriptBuilder) dshSettleRunningSubagents(at any, status string) {
	if status == "" {
		status = "stopped"
	}
	for _, it := range b.items {
		if it == nil || it.Value("type") != "tool" || pytext.Lower(strOr(it.Value("name"))) != "subagent" {
			continue
		}
		task, _ := it.Value("task").(*pyjson.Object)
		if task == nil || !taskRunning(strOr(task.Value("status"))) {
			continue
		}
		task.Set("status", status)
		if at != nil && !task.Has("ended_at") {
			task.Set("ended_at", at)
		}
		b.childEvents++
	}
}
