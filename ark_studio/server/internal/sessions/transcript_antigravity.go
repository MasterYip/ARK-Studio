// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

// Antigravity CLI `--output-format stream-json` events (2026-11-30, agy
// 1.5.20).  ARK runs agy headless (antigravity.go); every stdout line is one
// event, named by its "event" field:
//
//   init         {conversation_id, init {cwd, tools, permission_mode, model}}
//   step_update  {step_update {conversation_id, step_index, state ACTIVE|DONE|ERROR,
//                 step_type, tool_name, text_delta, usage, tool_info
//                 {name, parameters, output, error {type, message}},
//                 subagent_info {subagents [{type_name, role, ...}]}}}
//   result       {result {conversation_id, status, response, error, usage}}
//
// step_type user_input repeats the prompt ARK sent (ARK shows the person's
// own message), agent_response carries the answer in text_delta pieces
// (ACTIVE pieces, then the DONE piece) that join into one Markdown message
// per step, tool steps become tool items (ACTIVE when they start, DONE with
// the output) keyed by their step index, and checkpoint / error_message
// steps are bookkeeping.  Token usage is taken from the result only (the
// steps' usage is part of it).  A turn run with --conversation reports the
// whole conversation (agy 1.5.21), so a later result of the same
// conversation counts only what it adds.  A run whose output is not JSON (a slash
// command agy answers itself, such as /model) shows as plain text.  stderr
// repeats errors ("error: ...", "AGY_ERROR: {...}") and prints the sign-in
// prompt; antigravityStderrKind sorts it.

import (
	"regexp"
	"strconv"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
)

// agyState is the antigravity part of the transcript builder.
type agyState struct {
	open      *pyjson.Object // the assistant message of the step below
	openStep  int64
	said      bool                        // this turn showed answer text
	reported  map[string]map[string]int64 // the last result's usage per conversation
	byConv     map[string]*pyjson.Object // child conversation_id -> invoke_subagent tool item
	killed     map[string]any            // child conversation_id -> kill timestamp (for ACP late-resolved children)
	boundTasks map[string]bool           // disk task_ids already correlated to a tool item (ACP step_index != brain step_index)
	runEpoch   int                       // incremented when an ACP restart resets step_index
	seenStep  bool
	afterInit bool
	maxStep   int64
}

// agyTurnUsage is what a result adds to the conversation's usage: agy's
// numbers cover the whole conversation, so the previous result of the same
// conversation is taken off when every number grew (otherwise the result is
// counted as it is).
func (b *transcriptBuilder) agyTurnUsage(conversation string, u *pyjson.Object) *pyjson.Object {
	cur := map[string]int64{}
	for _, k := range u.Keys() {
		if n, ok := pyIntValue(u.Value(k)); ok && n >= 0 {
			cur[k] = n
		}
	}
	prev := b.agy.reported[conversation]
	if conversation != "" {
		if b.agy.reported == nil {
			b.agy.reported = map[string]map[string]int64{}
		}
		b.agy.reported[conversation] = cur
	}
	grew := prev != nil && cur["total_tokens"] > prev["total_tokens"]
	for k, n := range prev {
		if cur[k] < n {
			grew = false
		}
	}
	if !grew {
		return agyUsage(u)
	}
	out := pyjson.NewObject()
	for _, k := range u.Keys() {
		if n, ok := cur[k]; ok {
			out.Set(k, n-prev[k])
		}
	}
	return agyUsage(out)
}

func agyToolKey(conversation string, step int64) string {
	return "agy-" + conversation + "-" + strconv.FormatInt(step, 10)
}

func (b *transcriptBuilder) agyStepToolKey(conversation string, step int64) string {
	if b.agy.runEpoch <= 0 {
		return agyToolKey(conversation, step)
	}
	return "agy-" + conversation + "-r" + strconv.Itoa(b.agy.runEpoch) + "-" + strconv.FormatInt(step, 10)
}

func (b *transcriptBuilder) agyAdvanceEpoch(conversation string, step int64, toolName string) {
	if b.agy.afterInit {
		candidate := b.agyStepToolKey(conversation, step)
		collision := false
		if existing := b.tools[candidate]; existing != nil {
			prevName := pytext.Lower(strOr(existing.Value("name")))
			if prevName != pytext.Lower(toolName) || strOr(existing.Value("status")) != "running" {
				collision = true
			}
		}
		if step <= b.agy.maxStep || collision {
			b.agy.runEpoch++
			b.agy.maxStep = 0
		}
		b.agy.afterInit = false
	}
	b.agy.seenStep = true
	if step > b.agy.maxStep {
		b.agy.maxStep = step
	}
}

// agyText adds a piece of a step's answer.
func (b *transcriptBuilder) agyText(step int64, text string, at any) {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	if text == "" {
		return
	}
	if open := b.agy.open; open != nil && b.openAssistant == open && b.agy.openStep == step {
		open.Set("text", truncate(strOr(open.Value("text"))+text, maxTextChars))
		b.markForkPoint(open)
		return
	}
	if pytext.Strip(text) == "" {
		return
	}
	item := pyjson.NewObject("id", b.nextID("m"), "type", "message", "role", "assistant",
		"text", truncate(strings.TrimLeft(text, "\n"), maxTextChars), "at", at, "markdown", true, "source", "stdout")
	b.items = append(b.items, item)
	b.markForkPoint(item)
	b.openAssistant, b.agy.open, b.agy.openStep = item, item, step
	b.agy.said = true
}

// agyUsage maps agy's usage onto the usage numbers.
func agyUsage(u *pyjson.Object) *pyjson.Object {
	out := pyjson.NewObject()
	for _, k := range [][2]string{{"input_tokens", "input_tokens"}, {"output_tokens", "output_tokens"},
		{"total_tokens", "total_tokens"}, {"cache_read_tokens", "cache_read_input_tokens"},
		{"thinking_tokens", "reasoning_tokens"}} {
		if n, ok := pyIntValue(u.Value(k[0])); ok && n >= 0 {
			out.Set(k[1], n)
		}
	}
	if !out.Has("total_tokens") && (out.Has("input_tokens") || out.Has("output_tokens")) {
		in, _ := out.Value("input_tokens").(int64)
		o, _ := out.Value("output_tokens").(int64)
		out.Set("total_tokens", in+o)
	}
	return out
}

// agyErrorOnce adds an error unless it repeats the last one.
func (b *transcriptBuilder) agyErrorOnce(text string, at any) {
	text = pytext.Strip(text)
	if text == "" {
		return
	}
	for i := len(b.items) - 1; i >= 0; i-- {
		it := b.items[i]
		if it.Value("type") == "error" {
			if pytext.Strip(strOr(it.Value("text"))) == text {
				return
			}
			break
		}
		if it.Value("type") == "message" || it.Value("type") == "tool" {
			break
		}
	}
	b.addError(text, at, "stdout")
}

// agy 1.5.21 puts a header before a tool's output: "Created At: ...",
// "Completed At: ..." and, for commands, "Command exited with code N." and
// "Command output:".  A failed command has no error object, only its code.
var (
	agyOutputTimeRe = regexp.MustCompile(`^(?:Created|Completed) At: [^\n]*(?:\n|$)`)
	agyExitCodeRe   = regexp.MustCompile(`^Command exited with code (-?\d+)\.[ \t]*(?:\n|$)`)
	agyCmdOutputRe  = regexp.MustCompile(`^\n*Command output:[ \t]*(?:\n|$)`)
)

// agyOutputHeader strips that header: the output and the exit code (-1: none).
func agyOutputHeader(output string) (string, int) {
	for {
		loc := agyOutputTimeRe.FindStringIndex(output)
		if loc == nil {
			break
		}
		output = output[loc[1]:]
	}
	m := agyExitCodeRe.FindStringSubmatchIndex(output)
	if m == nil {
		return output, -1
	}
	code, err := strconv.Atoi(output[m[2]:m[3]])
	if err != nil {
		code = 1
	}
	output = output[m[1]:]
	if loc := agyCmdOutputRe.FindStringIndex(output); loc != nil {
		output = output[loc[1]:]
	}
	return output, code
}

// agyToolOutput is a tool step's output text.
func agyToolOutput(info *pyjson.Object) (string, bool) {
	output, code := agyOutputHeader(cleanOutput(strOr(info.Value("output"))))
	failed := code > 0
	if failed {
		output = strings.TrimLeft(strings.TrimRight(output, "\n")+"\nexit code "+strconv.Itoa(code), "\n")
	}
	if e, ok := info.Value("error").(*pyjson.Object); ok && e.Len() > 0 {
		failed = true
		if msg := strOr(e.Value("message")); msg != "" && !strings.Contains(output, msg) {
			output = strings.TrimSpace(output + "\n" + msg)
		}
	} else if msg := strOr(info.Value("error")); msg != "" {
		failed = true
		output = strings.TrimSpace(output + "\n" + msg)
	}
	return output, failed
}

// agySubagentSummary describes one sub-agent entry from subagent_info.
func agySubagentSummary(sa *pyjson.Object) string {
	line := strOr(or(sa.Value("type_name"), sa.Value("role")))
	if role := strOr(sa.Value("role")); role != "" && role != line {
		line += ": " + role
	}
	if id := strOr(sa.Value("conversation_id")); id != "" {
		line += " (" + id + ")"
	}
	return line
}

// agySubagents describes the sub-agents a step started.
func agySubagents(info *pyjson.Object) string {
	list, _ := info.Value("subagents").([]any)
	var lines []string
	for _, raw := range list {
		sa, ok := raw.(*pyjson.Object)
		if !ok {
			continue
		}
		if line := agySubagentSummary(sa); line != "" {
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, "\n")
}

// agyNormalizeStatus maps agy sub-agent / task spellings onto ARK's four states.
func agyNormalizeStatus(v string) string {
	switch pytext.Lower(pytext.Strip(v)) {
	case "running", "active", "started", "in_progress", "pending", "queued", "launched", "async_launched":
		return "running"
	case "completed", "complete", "done", "finished", "success", "succeeded", "ok":
		return "completed"
	case "failed", "error", "errored", "failure", "timeout", "timed_out":
		return "failed"
	case "stopped", "killed", "cancelled", "canceled", "interrupted", "aborted":
		return "stopped"
	}
	return ""
}

func agySubagentKey(conversation string, step int64, index int) string {
	base := agyToolKey(conversation, step)
	if index <= 0 {
		return base
	}
	return base + "-" + strconv.Itoa(index)
}

func (b *transcriptBuilder) agyStepSubagentKey(conversation string, step int64, index int) string {
	base := b.agyStepToolKey(conversation, step)
	if index <= 0 {
		return base
	}
	return base + "-" + strconv.Itoa(index)
}

func (b *transcriptBuilder) agyRememberSubagent(convID string, tool, task *pyjson.Object) {
	if convID == "" {
		return
	}
	if b.tasks == nil {
		b.tasks = map[string]*pyjson.Object{}
	}
	if task != nil {
		b.tasks[convID] = task
	}
	if tool != nil {
		if b.agy.byConv == nil {
			b.agy.byConv = map[string]*pyjson.Object{}
		}
		b.agy.byConv[convID] = tool
	}
}

// agySubagentStep handles an invoke_subagent / step_type=subagent update.
// agy launches sub-agents asynchronously: DONE means the sub-agent started
// (not that it finished), so its task stays "running" until manage_subagents,
// ark_agy_subagent, or turn end says otherwise.
func (b *transcriptBuilder) agySubagentStep(st, info, sub *pyjson.Object, conversation string, step int64, name string, done, stepFailed bool, at any) {
	if name == "" {
		name = "invoke_subagent"
	}
	var subs []*pyjson.Object
	if sub != nil {
		if list, ok := sub.Value("subagents").([]any); ok {
			for _, raw := range list {
				if sa, ok := raw.(*pyjson.Object); ok {
					subs = append(subs, sa)
				}
			}
		}
	}
	if len(subs) == 0 {
		subs = []*pyjson.Object{pyjson.NewObject()}
	}
	infoOut, infoFailed := "", false
	if done && info != nil {
		infoOut, infoFailed = agyToolOutput(info)
	}
	var rawParams *pyjson.Object
	if info != nil {
		if p, ok := safeJSON(info.Value("parameters")).(*pyjson.Object); ok {
			rawParams = p
		}
	}
	for i, sa := range subs {
		id := b.agyStepSubagentKey(conversation, step, i)
		typeName := strOr(sa.Value("type_name"))
		role := strOr(sa.Value("role"))
		prompt := strOr(sa.Value("initial_prompt"))
		model := strOr(sa.Value("model"))
		childID := strOr(sa.Value("conversation_id"))
		logURI := strOr(sa.Value("log_uri"))

		input := pyjson.NewObject()
		if existing := b.tools[id]; existing != nil {
			if prev, ok := existing.Value("input").(*pyjson.Object); ok {
				input = prev.Copy()
			}
		} else if rawParams != nil {
			input = rawParams.Copy()
		}
		// Fallback to PascalCase/snake_case invoke_subagent parameters (agy acp
		// omits rawOutput/subagent_info on tool_call_update, sending only args).
		if i == 0 {
			if typeName == "" {
				typeName = firstString(rawParams, "TypeName", "type_name", "subagent_type")
			}
			if typeName == "" {
				typeName = firstString(input, "TypeName", "type_name", "subagent_type")
			}
			if role == "" {
				role = firstString(rawParams, "Role", "role", "description")
			}
			if role == "" {
				role = firstString(input, "Role", "role", "description")
			}
			if prompt == "" {
				prompt = firstString(rawParams, "Prompt", "prompt", "initial_prompt")
			}
			if prompt == "" {
				prompt = firstString(input, "Prompt", "prompt", "initial_prompt")
			}
			if model == "" {
				model = firstString(rawParams, "Model", "model")
			}
			if model == "" {
				model = firstString(input, "Model", "model")
			}
		}
		desc := role
		if desc == "" {
			desc = typeName
		}
		if desc != "" {
			input.Set("description", truncate(desc, maxTaskText))
		}
		if typeName != "" {
			input.Set("subagent_type", truncate(typeName, 80))
			input.Set("type_name", truncate(typeName, 80))
		}
		if role != "" {
			input.Set("role", truncate(role, maxTaskText))
		}
		if prompt != "" {
			input.Set("prompt", truncate(prompt, maxToolInputString))
		}
		if model != "" && !strings.EqualFold(model, "inherit") {
			input.Set("model", truncate(model, 80))
		}
		if childID != "" {
			input.Set("conversation_id", childID)
		}
		if logURI != "" {
			input.Set("log_uri", logURI)
		}

		tool := b.addToolCall(pyjson.NewObject("id", id, "name", name, "input", input, "status", "running",
			"at", at, "source", "stdout"))
		task, _ := tool.Value("task").(*pyjson.Object)
		if task == nil {
			taskID := childID
			if taskID == "" {
				taskID = id
			}
			task = pyjson.NewObject("id", taskID, "type", "agent", "background", true, "status", "running", "started_at", at)
			tool.Set("task", task)
		}
		task.Set("type", "agent").Set("background", true)
		if desc != "" {
			task.Set("description", truncate(desc, maxTaskText))
		}
		if typeName != "" {
			task.Set("subagent_type", truncate(typeName, 80))
		}
		if childID != "" {
			task.Set("id", childID)
			b.agyRememberSubagent(childID, tool, task)
		}
		if logURI != "" {
			task.Set("log_uri", logURI)
		}
		if stepFailed || infoFailed {
			task.Set("status", "failed").Set("ended_at", at)
		} else if !pyjson.Truthy(task.Value("status")) {
			task.Set("status", "running")
		}
		b.childEvents++
		if !done {
			continue
		}
		output := infoOut
		if text := agySubagentSummary(sa); text != "" {
			output = strings.TrimSpace(output + "\n" + text)
		}
		status := "ok"
		if infoFailed || stepFailed {
			status = "error"
		}
		b.addToolResult(pyjson.NewObject("id", id, "name", name, "output", output, "status", status, "at", at))
	}
}

// agyExtractJSONArray parses a JSON array from text (directly or embedded).
func agyExtractJSONArray(text string) []any {
	s := strings.TrimSpace(text)
	if s == "" {
		return nil
	}
	if v, err := pyjson.Loads(s); err == nil {
		if arr, ok := v.([]any); ok {
			return arr
		}
	}
	start := strings.IndexByte(s, '[')
	end := strings.LastIndexByte(s, ']')
	if start >= 0 && end > start {
		if v, err := pyjson.Loads(s[start : end+1]); err == nil {
			if arr, ok := v.([]any); ok {
				return arr
			}
		}
	}
	return nil
}

// agyParamStrings extracts a list of strings from a parameter that may be a
// JSON array, a JSON-encoded array string, or a single string.
func agyParamStrings(params *pyjson.Object, keys ...string) []string {
	if params == nil {
		return nil
	}
	var out []string
	for _, k := range keys {
		v, ok := params.Get(k)
		if !ok || v == nil {
			continue
		}
		switch x := v.(type) {
		case []any:
			for _, item := range x {
				if s := pytext.Strip(strOr(item)); s != "" {
					out = append(out, s)
				}
			}
		case string:
			if arr := agyExtractJSONArray(x); len(arr) > 0 {
				for _, item := range arr {
					if s := pytext.Strip(strOr(item)); s != "" {
						out = append(out, s)
					}
				}
			} else if s := pytext.Strip(x); s != "" {
				out = append(out, s)
			}
		}
	}
	return out
}

// agyManageSubagents applies manage_subagents list / kill / kill_all results
// to tracked sub-agent tasks.
func (b *transcriptBuilder) agyManageSubagents(info *pyjson.Object, output string, at any) {
	var params *pyjson.Object
	if info != nil {
		params, _ = info.Value("parameters").(*pyjson.Object)
	}
	action := pytext.Lower(firstString(params, "Action", "action"))
	switch action {
	case "list", "":
		arr := agyExtractJSONArray(output)
		for _, raw := range arr {
			elem, ok := raw.(*pyjson.Object)
			if !ok {
				continue
			}
			cid := firstString(elem, "conversationId", "conversation_id", "id")
			if cid == "" {
				continue
			}
			task := b.tasks[cid]
			if task == nil {
				continue
			}
			if st := agyNormalizeStatus(firstString(elem, "state", "status")); st != "" {
				task.Set("status", st)
				if st == "running" {
					task.Delete("ended_at")
					task.Delete("reason")
				} else {
					if ended := firstString(elem, "lastStepTime", "last_step_time"); ended != "" {
						task.Set("ended_at", ended)
					} else if !pyjson.Truthy(task.Value("ended_at")) {
						task.Set("ended_at", at)
					}
				}
			}
			if detail := firstString(elem, "stateDetail", "state_detail"); detail != "" {
				task.Set("last", truncate(detail, maxTaskText))
			}
			if uri := firstString(elem, "transcript", "log_uri"); uri != "" {
				if !pyjson.Truthy(task.Value("log_uri")) {
					task.Set("log_uri", uri)
				}
				if b.agy.byConv != nil {
					if tool := b.agy.byConv[cid]; tool != nil {
						if in, ok := tool.Value("input").(*pyjson.Object); ok && !pyjson.Truthy(in.Value("log_uri")) {
							in.Set("log_uri", uri)
						}
					}
				}
			}
			b.childEvents++
		}
	case "kill":
		for _, cid := range agyParamStrings(params, "ConversationIds", "conversation_ids", "conversationIds", "ConversationId", "conversation_id", "conversationId") {
			if b.agy.killed == nil {
				b.agy.killed = map[string]any{}
			}
			b.agy.killed[cid] = at
			if task := b.tasks[cid]; task != nil {
				task.Set("status", "stopped").Set("ended_at", at).Set("reason", "killed")
				b.childEvents++
			}
		}
	case "kill_all":
		for _, task := range b.tasks {
			if task != nil && pytext.Lower(strOr(task.Value("type"))) == "agent" && task.Value("status") == "running" {
				task.Set("status", "stopped").Set("ended_at", at).Set("reason", "killed")
				b.childEvents++
			}
		}
	}
}

// agySubagentEvent applies a synthetic ark_agy_subagent line written by ARK's
// live scanner / post-turn hook (antigravity_subagents.go).
func (b *transcriptBuilder) agySubagentEvent(obj *pyjson.Object, at any) {
	callID := strOr(obj.Value("call_id"))
	cid := strOr(obj.Value("conversation_id"))
	if callID == "" && cid == "" {
		return
	}
	var tool *pyjson.Object
	isMatchingSubagentTool := func(cand *pyjson.Object) bool {
		if cand == nil || pytext.Lower(strOr(cand.Value("name"))) != "invoke_subagent" {
			return false
		}
		if cid != "" {
			if existingCID := strOr(objOr(cand.Value("input")).Value("conversation_id")); existingCID != "" && existingCID != cid {
				return false
			}
		}
		return true
	}
	if cid != "" && b.agy.byConv != nil {
		if cand := b.agy.byConv[cid]; isMatchingSubagentTool(cand) {
			tool = cand
		}
	}
	if tool == nil && callID != "" {
		if b.agy.runEpoch > 0 {
			if callConv := agyConvFromToolID(callID); callConv != "" {
				if idx := strings.LastIndexByte(callID, '-'); idx >= 0 {
					if step, err := strconv.ParseInt(callID[idx+1:], 10, 64); err == nil {
						epochKey := b.agyStepToolKey(callConv, step)
						if cand := b.tools[epochKey]; isMatchingSubagentTool(cand) {
							tool = cand
						}
					}
				}
			}
		}
		if tool == nil {
			if cand := b.tools[callID]; isMatchingSubagentTool(cand) {
				tool = cand
			}
		}
	}
	if tool == nil {
		// In ACP mode, step_update tool IDs include an epoch suffix
		// ("agy-<conv>-r<epoch>-<step>") while observeAntigravityActivity emits
		// "agy-<conv>-<step>". Match an existing unresolved invoke_subagent call
		// before creating a duplicate item.
		role := strOr(obj.Value("role"))
		typeName := strOr(obj.Value("type_name"))
		callConv := agyConvFromToolID(callID)
		callSuffix := ""
		if idx := strings.LastIndexByte(callID, '-'); idx >= 0 {
			callSuffix = callID[idx:]
		}
		for i := len(b.items) - 1; i >= 0; i-- {
			it := b.items[i]
			if it.Value("type") != "tool" || pytext.Lower(strOr(it.Value("name"))) != "invoke_subagent" {
				continue
			}
			in := objOr(it.Value("input"))
			if existingCID := strOr(in.Value("conversation_id")); existingCID != "" && existingCID != cid {
				continue
			}
			itID := strOr(it.Value("id"))
			if callConv != "" && callSuffix != "" && agyConvFromToolID(itID) == callConv && strings.HasSuffix(itID, callSuffix) {
				tool = it
				break
			}
			if role != "" && strings.EqualFold(firstString(in, "role", "Role", "description"), role) &&
				(typeName == "" || strings.EqualFold(firstString(in, "type_name", "TypeName", "subagent_type"), typeName)) {
				tool = it
				break
			}
		}
	}
	var task *pyjson.Object
	if tool != nil {
		task, _ = tool.Value("task").(*pyjson.Object)
	}
	if task == nil && cid != "" && b.tasks != nil {
		task = b.tasks[cid]
	}
	role := strOr(obj.Value("role"))
	typeName := strOr(obj.Value("type_name"))
	desc := role
	if desc == "" {
		desc = typeName
	}
	if desc == "" {
		desc = cid
	}
	if tool == nil && task == nil {
		id := callID
		if id == "" {
			id = "agy-subagent-" + cid
		}
		input := pyjson.NewObject("description", truncate(desc, maxTaskText))
		if typeName != "" {
			input.Set("subagent_type", truncate(typeName, 80)).Set("type_name", truncate(typeName, 80))
		}
		if role != "" {
			input.Set("role", truncate(role, maxTaskText))
		}
		if cid != "" {
			input.Set("conversation_id", cid)
		}
		if uri := strOr(obj.Value("log_uri")); uri != "" {
			input.Set("log_uri", uri)
		}
		if model := strOr(obj.Value("model")); model != "" {
			input.Set("model", model)
		}
		started := or(obj.Value("started_at"), at)
		tool = b.addToolCall(pyjson.NewObject("id", id, "name", "invoke_subagent", "input", input, "status", "ok",
			"at", started, "source", "stdout"))
		task = pyjson.NewObject("id", strOr(or(cid, id)), "type", "agent", "background", true,
			"description", truncate(desc, maxTaskText), "started_at", started)
		if typeName != "" {
			task.Set("subagent_type", truncate(typeName, 80))
		}
		tool.Set("task", task)
	} else if task == nil && tool != nil {
		task = pyjson.NewObject("id", strOr(or(cid, tool.Value("id"))), "type", "agent", "background", true,
			"started_at", or(obj.Value("started_at"), or(tool.Value("at"), at)))
		tool.Set("task", task)
	}
	if cid != "" {
		task.Set("id", cid)
		if tool != nil {
			if in, ok := tool.Value("input").(*pyjson.Object); ok && !pyjson.Truthy(in.Value("conversation_id")) {
				in.Set("conversation_id", cid)
			}
		}
		b.agyRememberSubagent(cid, tool, task)
	}
	st := agyNormalizeStatus(strOr(obj.Value("status")))
	reason := strOr(obj.Value("reason"))
	if !pyjson.Truthy(obj.Value("live")) && st == "running" {
		st, reason = "stopped", "interrupted"
	}
	if st != "" {
		task.Set("status", st)
		if st == "running" {
			task.Delete("ended_at")
			task.Delete("reason")
		} else {
			if ended := strOr(obj.Value("ended_at")); ended != "" {
				task.Set("ended_at", ended)
			} else if !pyjson.Truthy(task.Value("ended_at")) {
				task.Set("ended_at", at)
			}
			if reason != "" {
				task.Set("reason", reason)
			} else if st == "completed" {
				task.Delete("reason")
			}
		}
	}
	if started := strOr(obj.Value("started_at")); started != "" && !pyjson.Truthy(task.Value("started_at")) {
		task.Set("started_at", started)
	}
	if model := strOr(obj.Value("model")); model != "" {
		task.Set("model", model)
		if tool != nil {
			if in, ok := tool.Value("input").(*pyjson.Object); ok {
				in.Set("model", model)
			}
		}
	}
	if uri := strOr(obj.Value("log_uri")); uri != "" {
		task.Set("log_uri", uri)
		if tool != nil {
			if in, ok := tool.Value("input").(*pyjson.Object); ok {
				in.Set("log_uri", uri)
			}
		}
	}
	if last := strOr(obj.Value("last")); last != "" {
		task.Set("last", truncate(last, maxTaskText))
	}
	if summary := strOr(obj.Value("summary")); summary != "" {
		task.Set("summary", codexSummary(summary))
	}
	if n, ok := pyIntValue(obj.Value("total_tokens")); ok && n > 0 {
		task.Set("total_tokens", n)
	}
	b.childEvents++
}

// agySettleAgents marks sub-agents and background commands still shown running
// as stopped when a new agy process starts its turn (the previous process took
// its children with it).
func (b *transcriptBuilder) agySettleAgents(at any) {
	for _, it := range b.items {
		typ := it.Value("type")
		if typ != "tool" && typ != "task" {
			continue
		}
		task, _ := it.Value("task").(*pyjson.Object)
		if task == nil || !taskRunning(strOr(task.Value("status"))) {
			continue
		}
		kind := pytext.Lower(strOr(task.Value("type")))
		if kind != "" && kind != "agent" && kind != "command" && kind != "background" {
			continue
		}
		task.Set("status", "stopped").Set("reason", "interrupted")
		if at != nil && !pyjson.Truthy(task.Value("ended_at")) {
			task.Set("ended_at", at)
		}
		b.childEvents++
	}
}

// agyStep handles one step_update payload.
func (b *transcriptBuilder) agyStep(st *pyjson.Object, at any) {
	step, _ := pyIntValue(st.Value("step_index"))
	conversation := strOr(st.Value("conversation_id"))
	// agy 1.5.21 ends a refused or failed step with state ERROR (no DONE).
	state := pytext.Upper(strOr(st.Value("state")))
	stepFailed := state == "ERROR"
	done := state == "DONE" || stepFailed
	stepType := pytext.Lower(strOr(st.Value("step_type")))
	switch stepType {
	case "user_input":
		b.agy.open, b.agy.said = nil, false
		b.openAssistant = nil
	case "agent_response":
		b.agyText(step, strOr(st.Value("text_delta")), at)
	case "tool", "subagent":
		info, _ := st.Value("tool_info").(*pyjson.Object)
		sub, _ := st.Value("subagent_info").(*pyjson.Object)
		name := strOr(st.Value("tool_name"))
		if name == "" && info != nil {
			name = strOr(info.Value("name"))
		}
		if stepType == "subagent" || pytext.Lower(name) == "invoke_subagent" {
			b.agyAdvanceEpoch(conversation, step, "invoke_subagent")
			b.agySubagentStep(st, info, sub, conversation, step, name, done, stepFailed, at)
			return
		}
		if name == "" && sub != nil {
			name = "subagents"
		}
		if name == "" {
			name = "tool"
		}
		b.agyAdvanceEpoch(conversation, step, name)
		id := b.agyStepToolKey(conversation, step)
		var input any
		if info != nil && info.Value("parameters") != nil {
			input = safeJSON(info.Value("parameters"))
		}
		tool := b.addToolCall(pyjson.NewObject("id", id, "name", name, "input", input, "status", "running",
			"at", at, "source", "stdout"))
		lowerName := pytext.Lower(name)
		var inputObj *pyjson.Object
		if in, ok := input.(*pyjson.Object); ok {
			inputObj = in
		}
		if (lowerName == "run_command" || lowerName == "schedule") &&
			(lowerName == "schedule" || (inputObj != nil && (pyjson.Truthy(inputObj.Value("IsDaemon")) || pyjson.Truthy(inputObj.Value("is_daemon"))))) {
			taskID := conversation + "/task-" + strconv.FormatInt(step, 10)
			if conversation == "" {
				taskID = id
			}
			task := attachAgyTask(b, taskID, id, at)
			task.Set("type", "command").Set("background", true)
			if inputObj != nil {
				if desc := firstNonEmpty(strOr(inputObj.Value("toolSummary")), strOr(inputObj.Value("CommandLine")), strOr(inputObj.Value("Prompt"))); desc != "" && !pyjson.Truthy(task.Value("description")) {
					task.Set("description", truncate(desc, maxTaskText))
				}
			}
			if !pyjson.Truthy(task.Value("status")) {
				task.Set("status", "running")
			}
			b.childEvents++
		} else if lowerName == "run_workflow" {
			taskID := conversation + "/task-" + strconv.FormatInt(step, 10)
			if conversation == "" {
				taskID = id
			}
			task := attachAgyTask(b, taskID, id, at)
			task.Set("type", "agent").Set("background", true).Set("subagent_type", "workflow")
			if desc := firstNonEmpty(firstString(inputObj, "Description", "description", "ScriptPath"), "Workflow"); desc != "" && !pyjson.Truthy(task.Value("description")) {
				task.Set("description", truncate(desc, maxTaskText))
			}
			if !pyjson.Truthy(task.Value("status")) {
				task.Set("status", "running")
			}
			b.childEvents++
		} else if isSwarmAdd(lowerName, inputObj) {
			taskID := swarmWorkerTaskID(inputObj, id)
			task := attachAgyTask(b, taskID, id, at)
			task.Set("type", "agent").Set("background", true).Set("subagent_type", "swarm")
			if desc := firstNonEmpty(firstString(inputObj, "name", "Name", "brief", "Brief"), "swarm worker"); desc != "" && !pyjson.Truthy(task.Value("description")) {
				task.Set("description", truncate(desc, maxTaskText))
			}
			if !pyjson.Truthy(task.Value("status")) {
				task.Set("status", "running")
			}
			b.childEvents++
		}
		if !done {
			return
		}
		output, failed := "", false
		if info != nil {
			output, failed = agyToolOutput(info)
		}
		if sub != nil {
			if text := agySubagents(sub); text != "" {
				output = strings.TrimSpace(output + "\n" + text)
			}
		}
		status := "ok"
		if failed || stepFailed {
			status = "error"
		}
		b.addToolResult(pyjson.NewObject("id", id, "name", name, "output", output, "status", status, "at", at))
		if (lowerName == "run_command" || lowerName == "schedule" || lowerName == "run_workflow") && tool != nil {
			trimmedOut := strings.TrimSpace(output)
			if m := agyDirectBgOutputRe.FindStringSubmatch(trimmedOut); m != nil && status != "error" {
				realTaskID := strings.TrimRight(strings.TrimSpace(m[1]), ".,;")
				if realTaskID != "" {
					task, _ := tool.Value("task").(*pyjson.Object)
					if task == nil {
						task = attachAgyTask(b, realTaskID, id, at)
					} else {
						task.Set("id", realTaskID)
						if b.tasks == nil {
							b.tasks = map[string]*pyjson.Object{}
						}
						b.tasks[realTaskID] = task
					}
					if lowerName == "run_workflow" {
						task.Set("type", "agent").Set("background", true).Set("subagent_type", "workflow")
					} else {
						task.Set("type", "command").Set("background", true)
					}
					task.Set("status", "running")
					b.childEvents++
				}
			} else if task, ok := tool.Value("task").(*pyjson.Object); ok && task != nil && taskRunning(strOr(task.Value("status"))) {
				switch lowerName {
				case "run_command":
					isDaemon := inputObj != nil && (pyjson.Truthy(inputObj.Value("IsDaemon")) || pyjson.Truthy(inputObj.Value("is_daemon")))
					if status == "error" {
						task.Set("status", "failed").Set("ended_at", at)
						if output != "" {
							task.Set("summary", codexSummary(output))
						}
						b.childEvents++
					} else if isDaemon && trimmedOut == "" {
						// ACP omits rawOutput for daemon run_command; keep running until
						// brain transcript / manage_task reports completion or exit.
					} else {
						task.Set("status", "completed").Set("ended_at", at)
						if output != "" {
							task.Set("summary", codexSummary(output))
						}
						b.childEvents++
					}
				case "schedule":
					lowOut := strings.ToLower(trimmedOut)
					if status == "error" {
						task.Set("status", "failed").Set("ended_at", at)
						if output != "" {
							task.Set("summary", codexSummary(output))
						}
						b.childEvents++
					} else if strings.Contains(lowOut, "wait cancelled") || strings.Contains(lowOut, "wait canceled") ||
						strings.Contains(lowOut, "cancelled") || strings.Contains(lowOut, "canceled") {
						task.Set("status", "stopped").Set("ended_at", at)
						if output != "" {
							task.Set("summary", codexSummary(output))
						}
						b.childEvents++
					}
				case "run_workflow":
					if status == "error" {
						task.Set("status", "failed").Set("ended_at", at)
						if output != "" {
							task.Set("summary", codexSummary(output))
						}
						b.childEvents++
					} else if trimmedOut != "" {
						task.Set("status", "completed").Set("ended_at", at).Set("summary", codexSummary(output))
						b.childEvents++
					}
				}
			}
		}
		if isSwarmAdd(lowerName, inputObj) && tool != nil && status == "error" {
			if task, ok := tool.Value("task").(*pyjson.Object); ok && task != nil {
				task.Set("status", "failed").Set("ended_at", at)
				if output != "" {
					task.Set("summary", codexSummary(output))
				}
				b.childEvents++
			}
		}
		if isSwarmKill(lowerName, inputObj) && status == "ok" {
			if wid := swarmWorkerTaskID(inputObj, ""); wid != "" && b.tasks != nil {
				if task := b.tasks[wid]; task != nil {
					task.Set("status", "stopped").Set("ended_at", at).Set("reason", "killed")
					b.childEvents++
				}
			}
		}
		if lowerName == "manage_subagents" && status == "ok" {
			b.agyManageSubagents(info, output, at)
		}
		if lowerName == "manage_task" {
			applyAgyManageTask(b, inputObj, output, status == "error", at)
		}
	}
}

// antigravityEventLine handles one agy stream-json event; false when the
// line is not one.
func (b *transcriptBuilder) antigravityEventLine(line string, at any) bool {
	text := pytext.Strip(line)
	if !strings.HasPrefix(text, "{") {
		return false
	}
	obj, ok := jsonLineObject(text)
	if !ok {
		// Cut short by the log line limit: a step or a result.
		return strings.HasPrefix(text, `{"event":`)
	}
	switch pytext.Lower(strOr(obj.Value("event"))) {
	case "init":
		b.agySettleAgents(at)
		if b.agy.seenStep {
			b.agy.afterInit = true
		}
		b.agy.open, b.agy.said = nil, false
		return true
	case "step_update":
		if st, ok := obj.Value("step_update").(*pyjson.Object); ok {
			b.agyStep(st, at)
		}
		return true
	case "ark_agy_subagent":
		b.agySubagentEvent(obj, at)
		return true
	case "ark_agy_bg_task":
		applyAgyBgTaskEvent(b, obj, at)
		return true
	case "result":
		res, ok := obj.Value("result").(*pyjson.Object)
		if !ok {
			return true
		}
		if u, ok := res.Value("usage").(*pyjson.Object); ok {
			if n := b.agyTurnUsage(strOr(res.Value("conversation_id")), u); n.Len() > 0 && pyjson.Truthy(n.Value("total_tokens")) {
				b.handleEvents([]*pyjson.Object{usageEvent(n)}, at, "stdout")
			}
		}
		outcome, reason := antigravityResult(res)
		if outcome == "done" && !b.agy.said {
			// The answer only in the result (no text steps were seen).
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
		return true
	}
	return false
}

// antigravityStderr shows an agy stderr line (antigravityStderrKind).
func (b *transcriptBuilder) antigravityStderr(line string, at any) {
	switch antigravityStderrKind(line) {
	case "drop":
	case "signin":
		b.agyErrorOnce(antigravitySignInHint, at)
	case "error":
		b.agyErrorOnce(antigravityErrorText(line), at)
	default:
		b.codexWarning(pytext.Strip(line), at) // once per text
	}
}
