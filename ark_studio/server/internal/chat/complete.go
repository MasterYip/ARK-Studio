// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package chat

import (
	"context"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
)

// CompleteJSON runs a single non-streaming Assistant model completion with no
// tool loop (used for lightweight background classification such as session
// turn inspection). It inherits all provider/proxy/auth behavior of the
// configured Assistant API while clamping output tokens and timeout.
func CompleteJSON(ctx context.Context, systemPrompt, userPrompt string, config *pyjson.Object, maxOutput int, timeoutSecs int) (string, int64, error) {
	if config == nil {
		return "", 0, deepseekErr("assistant config is missing")
	}
	cfg := pyjson.NewObject()
	for _, k := range config.Keys() {
		cfg.Set(k, config.Value(k))
	}
	if maxOutput > 0 {
		cfg.Set("max_output_tokens", int64(maxOutput))
	}
	if timeoutSecs > 0 {
		cfg.Set("timeout_seconds", int64(timeoutSecs))
	}
	// Avoid slow reasoning traces on tiny single-shot classification calls.
	cfg.Delete("reasoning_effort")

	messages := []any{
		pyjson.NewObject("role", "system", "content", systemPrompt),
		pyjson.NewObject("role", "user", "content", userPrompt),
	}
	raw, tokens, _, err := deepseekChatFull(ctx, messages, nil, cfg)
	if err != nil {
		return "", tokens, err
	}
	msg, ok := raw.(*pyjson.Object)
	if !ok {
		return "", tokens, deepseekErr("assistant returned an unexpected message")
	}
	content := strings.TrimSpace(CleanMessage(pyjson.Str(msg.Value("content"))))
	return content, tokens, nil
}
