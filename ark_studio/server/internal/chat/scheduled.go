// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package chat

// Scheduled assistant tasks (Go only, Q-0003 follow-up, 2026-11-26): one
// unattended run of a fixed prompt with the Assistant's tool-call loop.
// The server (internal/server/routes_schedules.go) supplies the project,
// the creating admin's model config, extra tools and the caps.  In suggest
// mode (dry run) no write tool changes the project: each call becomes a
// proposal, like the ai:chat permission of view plugins (plugin.go), and the
// server files them as one review unit.

import (
	"strconv"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
)

// ExtraTool is a tool the server adds to a scheduled run.
type ExtraTool struct {
	Name  string
	Spec  *pyjson.Object // fnSpec(...)
	Write bool           // changes the project (a proposal in suggest mode)
	// ProposalOnly tools never change the project directly, even in apply
	// mode: every call becomes a proposal for a person to review (T-0866:
	// roadmap changes always stage a human-confirmed acceptance card).
	ProposalOnly bool
	Run          func(args *pyjson.Object) (*pyjson.Object, error)
	// Check vets a write in suggest mode before it becomes a proposal: an
	// answer with "error" goes back to the model (so it can correct the
	// call) and is neither recorded nor counted; any other answer is
	// recorded and its fields are added to the model's answer (warnings);
	// nil accepts the call as it is.
	Check func(args *pyjson.Object) *pyjson.Object
}

// ScheduledRequest is one run.
type ScheduledRequest struct {
	Name, Prompt string
	Suggest      bool  // dry run: writes become proposals
	MaxSteps     int   // model calls
	MaxWrites    int   // writes (or proposals)
	MaxTokens    int64 // total tokens the provider reports (0: no cap)
	Extra        []ExtraTool
	// ExtraOnly offers only the Extra tools (no project tools), and System
	// replaces the system prompt: a run that is not about one project, such
	// as the Inbox triage (Go only, 2026-11-28).
	ExtraOnly bool
	System    string
	// MaxOutput raises the completion limit of each model call (0: the
	// default).  A reply cut off at the limit loses its last tool call.
	MaxOutput int64
	// WrapUpPrompt, when non-empty in suggest mode with MinProposals > 0,
	// triggers one final write-only (proposal-only) turn if the run nears
	// MaxSteps/MaxTokens or tries to finish early with fewer than MinProposals
	// proposals (T-0410: prevents Inbox triage from hitting budget before proposing).
	WrapUpPrompt string
	MinProposals int
}

// ScheduledResult is what a run did.
type ScheduledResult struct {
	Message    string
	Proposals  []any    // suggest mode: {op, ...}
	Writes     []any    // apply mode: {name, args, ok}
	Reads      int      // read tool calls
	Touched    []string // uids written (apply) or named by proposals
	Steps      int
	Tokens     int64
	Stopped    string // "" | "steps" | "tokens" (a cap ended the run)
	Transcript []any  // the messages, for the run log
	Model      string
}

var scheduledReadTools = map[string]bool{"get_context": true, "search_units": true, "list_units": true, "get_unit": true}
var scheduledWriteTools = map[string]bool{"create_unit": true, "update_unit": true, "link_units": true}

func (e *Env) scheduledSystemPrompt(req ScheduledRequest) string {
	if req.System != "" {
		return req.System + "\n\nTask:\n" + req.Prompt
	}
	lines := []string{
		"You are the ARK Studio Assistant running the scheduled task \"" + req.Name + "\" on the ARK project " + e.ProjectName + ". Nobody is watching: work only from the task below and the tools.",
		"Read the project with the read tools before you change anything. Do not invent UIDs, units or links.",
		"Never remove tags, links or units unless the task says so. Prefer few, precise changes.",
	}
	if req.Suggest {
		lines = append(lines, "This is a dry run: the write tools do NOT change the project. Each call is a proposal that a person reviews in ARK afterwards. "+
			"create_unit answers with a ref such as $n1; use that ref in link_units for the new unit.")
	} else {
		for _, t := range req.Extra {
			if t.ProposalOnly {
				lines = append(lines, "Some tools only stage proposals for a person to confirm ("+t.Name+"): even in apply mode they never change the live data directly; their call becomes a review card for a person to accept in ARK.")
			}
		}
	}
	lines = append(lines, "Finish with a short summary in the language of the task: what you found and what you changed (or proposed), with UIDs.",
		"", "Task:", req.Prompt)
	return strings.Join(lines, "\n")
}

func touch(list []string, uid string) []string {
	uid = pytext.Strip(uid)
	if uid == "" || strings.HasPrefix(uid, "$n") {
		return list
	}
	for _, x := range list {
		if x == uid {
			return list
		}
	}
	return append(list, uid)
}

// scheduledRunawaySteps is a hard circuit breaker used only when MaxSteps == 0
// (unlimited) so a broken model loop cannot spin forever.
const scheduledRunawaySteps = 200

// Guardrails against unbounded context bloat in scheduled runs:
//   - maxScheduledUnitBodyRunes bounds get_unit body text in scheduled tasks so
//     reading 20-50 units does not stuff 350KB+ of markdown into a 128K window.
//   - scheduledWrapUpContextChars / scheduledWrapUpMaxReads trigger WrapUpPrompt
//     before context saturates when MaxSteps == 0 (unlimited).
const (
	maxScheduledUnitBodyRunes   = 1500
	scheduledWrapUpContextChars = 100000
	scheduledWrapUpMaxReads     = 24
)

func scheduledMessagesChars(messages []any) int {
	total := 0
	for _, m := range messages {
		if o, ok := m.(*pyjson.Object); ok {
			total += len(orEmpty(o.Value("content")))
		}
	}
	return total
}

func clampScheduledUnitOutput(name string, out *pyjson.Object) *pyjson.Object {
	if name != "get_unit" || out == nil {
		return out
	}
	unit, ok := out.Value("unit").(*pyjson.Object)
	if !ok || unit == nil {
		return out
	}
	body := orEmpty(unit.Value("body"))
	if r := []rune(body); len(r) > maxScheduledUnitBodyRunes {
		unit.Set("body", string(r[:maxScheduledUnitBodyRunes])+"\n… [truncated for scheduled run]")
		unit.Set("body_truncated", true)
	}
	return out
}

func appendAssistantMsg(messages []any, content string, calls any, rawMsg *pyjson.Object) []any {
	msg := pyjson.NewObject("role", "assistant", "content", content)
	if calls != nil {
		msg.Set("tool_calls", calls)
		if rawMsg != nil {
			if rc := rawMsg.Value("reasoning_content"); pyjson.Truthy(rc) {
				msg.Set("reasoning_content", rc)
			}
		}
	}
	return append(messages, msg)
}

// ScheduledRun runs one scheduled task.  A provider error ends it with the
// error; a cap ends it with Stopped set and the work done so far.
func (e *Env) ScheduledRun(req ScheduledRequest) (*ScheduledResult, error) {
	config := e.Config
	if config == nil || !pyjson.Truthy(config.Value("api_key")) {
		return nil, ErrNoModel
	}
	stepLimit := req.MaxSteps
	if stepLimit <= 0 {
		stepLimit = scheduledRunawaySteps
	}
	if req.MaxOutput > 0 {
		config = config.Copy()
		config.Set("max_output_tokens", req.MaxOutput)
	}
	extra := map[string]ExtraTool{}
	var tools []any
	for _, spec := range toolSpecs() {
		if req.ExtraOnly {
			break
		}
		name := pyjson.Str(spec.(*pyjson.Object).Value("function").(*pyjson.Object).Value("name"))
		if scheduledReadTools[name] || scheduledWriteTools[name] {
			tools = append(tools, spec)
		}
	}
	for _, t := range req.Extra {
		extra[t.Name] = t
		tools = append(tools, t.Spec)
	}
	var writeOnlyTools []any
	if req.Suggest && req.WrapUpPrompt != "" {
		for _, t := range req.Extra {
			if t.Write {
				writeOnlyTools = append(writeOnlyTools, t.Spec)
			}
		}
	}
	res := &ScheduledResult{Model: orEmpty(config.Value("model")), Proposals: []any{}, Writes: []any{}}
	messages := []any{pyjson.NewObject("role", "system", "content", e.scheduledSystemPrompt(req)),
		pyjson.NewObject("role", "user", "content", "Run the task now.")}
	refs, known := 0, map[string]bool{}
	writes := 0
	wrappedUp := false
	lengthRetries := 0
	lastContent := ""
	finish := func(message string) *ScheduledResult {
		res.Message = message
		res.Transcript = messages
		return res
	}
	needWrapUp := func() bool {
		return !wrappedUp && req.Suggest && req.WrapUpPrompt != "" && len(writeOnlyTools) > 0 &&
			req.MinProposals > 0 && len(res.Proposals) < req.MinProposals
	}
	for {
		wrapAt := stepLimit - 1
		if stepLimit >= 3 {
			wrapAt = stepLimit - 2
		}
		nearSteps := res.Steps >= wrapAt
		overTokens := req.MaxTokens > 0 && res.Tokens >= req.MaxTokens
		nearTokens := req.MaxTokens > 0 && res.Tokens >= req.MaxTokens*75/100
		nearContext := req.MaxSteps <= 0 && (res.Reads >= scheduledWrapUpMaxReads || scheduledMessagesChars(messages) >= scheduledWrapUpContextChars)

		var roundTools []any
		if (nearSteps || overTokens || nearTokens || nearContext) && needWrapUp() {
			wrappedUp = true
			roundTools = writeOnlyTools
			messages = append(messages, pyjson.NewObject("role", "user", "content", req.WrapUpPrompt))
		} else {
			if res.Steps >= stepLimit {
				if wrappedUp && len(res.Proposals) >= req.MinProposals {
					return finish(lastContent), nil
				}
				res.Stopped = "steps"
				return finish("Stopped at the step limit (" + strconv.Itoa(stepLimit) + " model calls)."), nil
			}
			if overTokens {
				res.Stopped = "tokens"
				return finish("Stopped at the token limit (" + pyjson.Str(req.MaxTokens) + ")."), nil
			}
			roundTools = tools
			if res.Steps == stepLimit-1 {
				roundTools = nil // the last call must answer
			}
		}
		message, tokens, finishReason, err := deepseekChatFull(e.Ctx, messages, roundTools, config)
		res.Steps++
		res.Tokens += tokens
		if err != nil {
			res.Transcript = messages
			return res, err
		}
		m, ok := message.(*pyjson.Object)
		if !ok {
			return res, deepseekErr("DeepSeek returned an unexpected response")
		}
		content := pytext.Strip(orEmpty(m.Value("content")))
		var calls []any
		callsV := m.Value("tool_calls")
		if pyjson.Truthy(callsV) {
			if calls, err = iterate(callsV); err != nil {
				return res, err
			}
		} else {
			calls, content = parseDSMLToolCalls(content)
		}
		content = stripDSML(content)
		// A reply cut off at the output limit ends in a call whose arguments
		// are not JSON.  It is dropped (sent back, the provider refuses the
		// whole conversation) and the model is asked to repeat it.
		calls, cut := dropCutCalls(calls)
		if cut > 0 && roundTools != nil {
			if len(calls) == 0 {
				messages = append(messages, pyjson.NewObject("role", "assistant", "content", content),
					pyjson.NewObject("role", "user", "content", cutNotice(cut)))
				continue
			}
		}
		// A reasoning model hitting finish_reason=length before emitting any
		// content or tool call must not silently pass as a clean finish.
		if len(calls) == 0 && content == "" && finishReason == "length" && roundTools != nil && lengthRetries < 1 && res.Steps < stepLimit {
			lengthRetries++
			messages = append(messages, pyjson.NewObject("role", "user", "content",
				"Your previous reply hit the output length limit before emitting a tool call or summary. Keep reasoning concise and call the required tool directly now."))
			continue
		}
		if len(calls) == 0 || roundTools == nil {
			messages = append(messages, pyjson.NewObject("role", "assistant", "content", content))
			if len(calls) == 0 && needWrapUp() && res.Steps < stepLimit {
				wrappedUp = true
				messages = append(messages, pyjson.NewObject("role", "user", "content", req.WrapUpPrompt))
				// Execute one forced write-only round via writeOnlyTools.
				wMsg, wTok, wFinish, wErr := deepseekChatFull(e.Ctx, messages, writeOnlyTools, config)
				res.Steps++
				res.Tokens += wTok
				if wErr != nil {
					res.Transcript = messages
					return res, wErr
				}
				if wm, ok := wMsg.(*pyjson.Object); ok {
					wContent := pytext.Strip(orEmpty(wm.Value("content")))
					var wCalls []any
					wCallsV := wm.Value("tool_calls")
					if pyjson.Truthy(wCallsV) {
						wCalls, _ = iterate(wCallsV)
					} else {
						wCalls, wContent = parseDSMLToolCalls(wContent)
					}
					wContent = stripDSML(wContent)
					wCalls, _ = dropCutCalls(wCalls)
					if len(wCalls) > 0 {
						messages = appendAssistantMsg(messages, wContent, wCalls, wm)
						for _, call := range wCalls {
							co, _ := call.(*pyjson.Object)
							if co == nil {
								co = pyjson.NewObject()
							}
							fn, _ := co.Value("function").(*pyjson.Object)
							if fn == nil {
								fn = pyjson.NewObject()
							}
							name, _ := fn.Value("name").(string)
							args := pyjson.NewObject()
							if raw, ok := fn.Value("arguments").(string); ok && raw != "" {
								if v, err := pyjson.Loads(raw); err == nil {
									if o, ok := v.(*pyjson.Object); ok {
										args = o
									}
								}
							} else if o, ok := fn.Value("arguments").(*pyjson.Object); ok {
								args = o
							}
							answer, terr := e.scheduledTool(req, res, extra, name, args, &writes, &refs, known)
							if terr != nil {
								res.Transcript = messages
								return res, terr
							}
							id := co.Value("id")
							if !pyjson.Truthy(id) {
								id = name
							}
							messages = append(messages, toolMessage(id, answer))
						}
						if wContent == "" {
							wContent = content
						}
						if len(res.Proposals) < req.MinProposals && res.Steps < stepLimit {
							lastContent = wContent
							continue
						}
						return finish(wContent), nil
					}
					if wContent != "" {
						messages = append(messages, pyjson.NewObject("role", "assistant", "content", wContent))
						content = wContent
					} else if wFinish == "length" {
						res.Stopped = "output_limit"
						return finish("Model reached the output token limit before submitting a proposal."), nil
					}
				}
			}
			if len(res.Proposals) == 0 && req.Suggest && req.MinProposals > 0 {
				if finishReason == "length" && content == "" {
					res.Stopped = "output_limit"
					return finish("Model reached the output token limit before submitting a proposal."), nil
				}
				if roundTools == nil {
					res.Stopped = "steps"
				} else if content == "" {
					res.Stopped = "empty"
					return finish("Model finished with an empty reply and no proposals."), nil
				}
			}
			return finish(content), nil
		}
		if content != "" {
			lastContent = content
		}
		var stored any = calls
		if pyjson.Truthy(callsV) && cut == 0 {
			stored = callsV
		}
		messages = appendAssistantMsg(messages, content, stored, m)
		for _, call := range calls {
			co, _ := call.(*pyjson.Object)
			if co == nil {
				co = pyjson.NewObject()
			}
			fn, _ := co.Value("function").(*pyjson.Object)
			if fn == nil {
				fn = pyjson.NewObject()
			}
			name, _ := fn.Value("name").(string)
			args := pyjson.NewObject()
			if raw, ok := fn.Value("arguments").(string); ok && raw != "" {
				if v, err := pyjson.Loads(raw); err == nil {
					if o, ok := v.(*pyjson.Object); ok {
						args = o
					}
				}
			} else if o, ok := fn.Value("arguments").(*pyjson.Object); ok {
				args = o
			}
			answer, err := e.scheduledTool(req, res, extra, name, args, &writes, &refs, known)
			if err != nil {
				res.Transcript = messages
				return res, err
			}
			id := co.Value("id")
			if !pyjson.Truthy(id) {
				id = name
			}
			messages = append(messages, toolMessage(id, answer))
		}
		if cut > 0 {
			messages = append(messages, pyjson.NewObject("role", "user", "content", cutNotice(cut)))
		}
	}
}

// dropCutCalls removes the tool calls whose arguments are a string that is
// not a JSON object (a reply cut off at the output limit) and counts them.
func dropCutCalls(calls []any) ([]any, int) {
	keep := calls[:0:0]
	cut := 0
	for _, call := range calls {
		if co, ok := call.(*pyjson.Object); ok {
			if fn, ok := co.Value("function").(*pyjson.Object); ok {
				if raw, ok := fn.Value("arguments").(string); ok && pytext.Strip(raw) != "" {
					if v, err := pyjson.Loads(raw); err != nil {
						cut++
						continue
					} else if _, ok := v.(*pyjson.Object); !ok {
						cut++
						continue
					}
				}
			}
		}
		keep = append(keep, call)
	}
	return keep, cut
}

func cutNotice(n int) string {
	return "Your last reply was cut off at the output limit; " + strconv.Itoa(n) +
		" tool call(s) at its end were incomplete and were not run. Make them again, with fewer calls per reply."
}

func (e *Env) scheduledTool(req ScheduledRequest, res *ScheduledResult, extra map[string]ExtraTool, name string, args *pyjson.Object,
	writes, refs *int, known map[string]bool) (*pyjson.Object, error) {
	t, isExtra := extra[name]
	proposalOnly := isExtra && t.ProposalOnly
	isWrite := (scheduledWriteTools[name] && !req.ExtraOnly) || (isExtra && t.Write)
	switch {
	case scheduledReadTools[name] && req.ExtraOnly:
		return pyjson.NewObject("error", "Unknown tool: "+name), nil
	case scheduledReadTools[name]:
		res.Reads++
		out, _, err := e.executeTool(name, args)
		return clampScheduledUnitOutput(name, out), err
	case isExtra && !t.Write:
		res.Reads++
		out, err := t.Run(args)
		if err != nil {
			if toolCaught(err) {
				return pyjson.NewObject("error", errMessage(err)), nil
			}
			return nil, err
		}
		return out, nil
	case !isWrite:
		return pyjson.NewObject("error", "Unknown tool: "+name), nil
	case req.MaxWrites > 0 && *writes >= req.MaxWrites:
		return pyjson.NewObject("error", "the write limit of this task ("+strconv.Itoa(req.MaxWrites)+") is reached; summarise and stop"), nil
	}
	var checked *pyjson.Object
	if (req.Suggest || proposalOnly) && isExtra && t.Check != nil {
		if checked = t.Check(args); checked != nil && checked.Has("error") {
			return checked, nil
		}
	}
	*writes++
	if req.Suggest || proposalOnly {
		var op, answer *pyjson.Object
		if isExtra {
			op = pyjson.NewObject("op", name, "args", args)
			note := "Not changed yet: a person confirms it in ARK."
			if proposalOnly && !req.Suggest {
				note = "Not changed: this proposal always waits for a person to confirm it in ARK."
			}
			answer = pyjson.NewObject("proposed", true, "note", note)
			if checked != nil {
				for _, k := range checked.Keys() {
					answer.Set(k, checked.Value(k))
				}
			}
		} else {
			op, answer = proposal(name, args, refs, known)
		}
		if op != nil {
			res.Proposals = append(res.Proposals, op)
			for _, k := range []string{"uid", "source", "target", "ref"} {
				if v, ok := op.Value(k).(string); ok {
					res.Touched = touch(res.Touched, v)
				}
			}
			if a, ok := op.Value("args").(*pyjson.Object); ok {
				res.Touched = touch(res.Touched, orEmpty(a.Value("ref")))
				res.Touched = touch(res.Touched, orEmpty(a.Value("unit")))
			}
		}
		return answer, nil
	}
	var out *pyjson.Object
	var err error
	if isExtra {
		out, err = t.Run(args)
		if err != nil {
			if !toolCaught(err) {
				return nil, err
			}
			out = pyjson.NewObject("error", errMessage(err))
		}
	} else if out, _, err = e.executeTool(name, args); err != nil {
		return nil, err
	}
	ok := !out.Has("error")
	res.Writes = append(res.Writes, pyjson.NewObject("name", name, "args", args, "ok", ok))
	if ok {
		res.Touched = touch(res.Touched, orEmpty(out.Value("uid")))
		for _, k := range []string{"ref", "source", "target", "unit"} {
			res.Touched = touch(res.Touched, orEmpty(args.Value(k)))
		}
	}
	return out, nil
}
