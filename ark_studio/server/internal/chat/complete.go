// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package chat

import (
	"context"
	"strings"

	"arkstudio/go/internal/assistcfg"
	"arkstudio/go/internal/compat/pyjson"
)

const (
	// jsonModeConfigKey enables OpenAI-compatible response_format: json_object
	// on a completion call (automatically stripped on 400/422 if unsupported).
	jsonModeConfigKey = "_ark_json_mode"
	// tightJSONCapThreshold drops reasoning_effort only when a tight output
	// cap is explicitly requested (e.g. economy tier <= 2000 tokens).
	tightJSONCapThreshold = 2000
	// unlimitedJSONRetryTimeoutSecs ensures an automatic unlimited retry has
	// enough headroom to finish reasoning + JSON output.
	unlimitedJSONRetryTimeoutSecs = 60
)

// applyOptionalBodyFlags attaches reasoning_effort, max_tokens, response_format,
// and tool definitions to a /chat/completions request payload. Extracted from
// deepseek.go to keep deepseek.go under its architecture-ratchet line limit.
func applyOptionalBodyFlags(body *pyjson.Object, config *pyjson.Object, tools []any) {
	if eff := strings.TrimSpace(pyjson.Str(config.Value("reasoning_effort"))); eff != "" && !strings.EqualFold(eff, "none") && !strings.EqualFold(eff, "off") {
		body.Set("reasoning_effort", eff)
	}
	if raw := config.Value("max_output_tokens"); pyjson.Truthy(raw) {
		if v, err := assistcfg.PyInt(raw); err == nil && v > 0 {
			body.Set("max_tokens", v)
		}
	}
	if pyjson.Truthy(config.Value(jsonModeConfigKey)) {
		body.Set("response_format", pyjson.NewObject("type", "json_object"))
	}
	if len(tools) > 0 {
		body.Set("tools", tools)
		body.Set("tool_choice", "auto")
	}
}

// stripUnsupportedParam removes an optional request parameter rejected by an
// OpenAI-compatible endpoint (HTTP 400/422) so request() can retry cleanly.
func stripUnsupportedParam(payload *pyjson.Object, detail string) (*pyjson.Object, bool) {
	low := strings.ToLower(detail)
	if _, has := payload.Get("response_format"); has && (strings.Contains(low, "response_format") || strings.Contains(low, "response format") || strings.Contains(low, "json_object")) {
		next := payload.Copy()
		next.Delete("response_format")
		return next, true
	}
	if _, has := payload.Get("reasoning_effort"); has && strings.Contains(low, "reasoning_effort") {
		next := payload.Copy()
		next.Delete("reasoning_effort")
		return next, true
	}
	if _, has := payload.Get("temperature"); has && strings.Contains(low, "temperature") {
		next := payload.Copy()
		next.Delete("temperature")
		return next, true
	}
	return payload, false
}

func prepareJSONConfig(config *pyjson.Object, maxOutput, timeoutSecs int) *pyjson.Object {
	cfg := pyjson.NewObject()
	for _, k := range config.Keys() {
		cfg.Set(k, config.Value(k))
	}
	if maxOutput > 0 {
		cfg.Set("max_output_tokens", int64(maxOutput))
	} else {
		// 0 means unlimited: omit max_tokens so reasoning models finish cleanly.
		cfg.Delete("max_output_tokens")
	}
	if timeoutSecs > 0 {
		cfg.Set("timeout", int64(timeoutSecs))
		cfg.Set("timeout_seconds", int64(timeoutSecs))
	}
	// Preserve reasoning_effort on unlimited/high budgets so gateways keep
	// their normal behavior; drop it only under tight output caps.
	if maxOutput > 0 && maxOutput <= tightJSONCapThreshold {
		cfg.Delete("reasoning_effort")
	}
	cfg.Set(jsonModeConfigKey, true)
	return cfg
}

// CompleteJSON runs a single non-streaming Assistant model completion with no
// tool loop (used for lightweight background classification such as session
// turn inspection and auto-approval evaluation). Passing maxOutput <= 0 omits
// max_tokens (unlimited). It remains 100% signature-compatible with existing
// callers.
func CompleteJSON(ctx context.Context, systemPrompt, userPrompt string, config *pyjson.Object, maxOutput int, timeoutSecs int) (string, int64, error) {
	content, _, tokens, err := CompleteJSONDetailed(ctx, systemPrompt, userPrompt, config, maxOutput, timeoutSecs)
	return content, tokens, err
}

// CompleteJSONDetailed is CompleteJSON plus the completion's finish_reason.
// It enables response_format: {"type": "json_object"} (auto-stripped on 400/422
// when unsupported) and, when a capped call (maxOutput > 0) returns
// finish_reason=="length", empty content, or no JSON object, retries once with
// maxOutput=0 (unlimited) and at least 60s timeout.
func CompleteJSONDetailed(ctx context.Context, systemPrompt, userPrompt string, config *pyjson.Object, maxOutput int, timeoutSecs int) (string, string, int64, error) {
	if config == nil {
		return "", "", 0, deepseekErr("assistant config is missing")
	}
	messages := []any{
		pyjson.NewObject("role", "system", "content", systemPrompt),
		pyjson.NewObject("role", "user", "content", userPrompt),
	}
	call := func(capOut, tSec int) (string, string, int64, error) {
		cfg := prepareJSONConfig(config, capOut, tSec)
		raw, tokens, finishReason, err := deepseekChatFull(ctx, messages, nil, cfg)
		if err != nil {
			return "", finishReason, tokens, err
		}
		msg, ok := raw.(*pyjson.Object)
		if !ok {
			return "", finishReason, tokens, deepseekErr("assistant returned an unexpected message")
		}
		content := strings.TrimSpace(CleanMessage(pyjson.Str(msg.Value("content"))))
		return content, finishReason, tokens, nil
	}
	content, finishReason, tokens, err := call(maxOutput, timeoutSecs)
	if err != nil {
		return content, finishReason, tokens, err
	}
	if maxOutput > 0 && (finishReason == "length" || content == "" || !strings.Contains(content, "{")) {
		retryTimeout := timeoutSecs
		if retryTimeout < unlimitedJSONRetryTimeoutSecs {
			retryTimeout = unlimitedJSONRetryTimeoutSecs
		}
		rc, rfr, rtok, rerr := call(0, retryTimeout)
		tokens += rtok
		if rerr != nil {
			return content, finishReason, tokens, nil
		}
		return rc, rfr, tokens, nil
	}
	return content, finishReason, tokens, nil
}

// SideAskTurn is one prior question/answer pair in a non-intrusive Side Chat
// thread over an agent session's read-only transcript snapshot.
type SideAskTurn struct {
	Question string
	Answer   string
}

// CompleteSideAsk runs a strictly read-only (tools=nil) single or multi-turn
// completion for Side Chat (旁白追问) using the configured Assistant model.
func CompleteSideAsk(ctx context.Context, systemPrompt string, history []SideAskTurn, question string, config *pyjson.Object, maxOutput int, timeoutSecs int) (string, string, int64, error) {
	if config == nil {
		return "", "", 0, deepseekErr("assistant config is missing")
	}
	cfg := pyjson.NewObject()
	for _, k := range config.Keys() {
		cfg.Set(k, config.Value(k))
	}
	if maxOutput > 0 {
		cfg.Set("max_output_tokens", int64(maxOutput))
	}
	if timeoutSecs > 0 {
		cfg.Set("timeout", int64(timeoutSecs))
		cfg.Set("timeout_seconds", int64(timeoutSecs))
	}
	cfg.Delete("reasoning_effort")

	messages := []any{
		pyjson.NewObject("role", "system", "content", systemPrompt),
	}
	if len(history) > 8 {
		history = history[len(history)-8:]
	}
	for _, turn := range history {
		if strings.TrimSpace(turn.Question) != "" {
			messages = append(messages, pyjson.NewObject("role", "user", "content", turn.Question))
		}
		if strings.TrimSpace(turn.Answer) != "" {
			messages = append(messages, pyjson.NewObject("role", "assistant", "content", turn.Answer))
		}
	}
	messages = append(messages, pyjson.NewObject("role", "user", "content", strings.TrimSpace(question)))

	raw, tokens, _, err := deepseekChatFull(ctx, messages, nil, cfg)
	model := pyjson.Str(cfg.Value("model"))
	if err != nil {
		return "", model, tokens, err
	}
	msg, ok := raw.(*pyjson.Object)
	if !ok {
		return "", model, tokens, deepseekErr("assistant returned an unexpected message")
	}
	content := strings.TrimSpace(CleanMessage(pyjson.Str(msg.Value("content"))))
	return content, model, tokens, nil
}
