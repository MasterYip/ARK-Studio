// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package chat

import (
	"strings"

	"arkstudio/go/internal/api"
	"arkstudio/go/internal/assistcfg"
	"arkstudio/go/internal/compat/pyjson"
)

const requestedModelKey = "_requested_model"

// effectiveWithModel loads the caller's effective Assistant config and applies
// an optional per-turn `model` override from POST /api/chat or /api/chat/stream
// without mutating saved settings (D-0580).
func (h *Handlers) effectiveWithModel(c api.Ctx, body *pyjson.Object) (*pyjson.Object, error) {
	cfg, err := h.Effective(c)
	if err != nil {
		return nil, err
	}
	if body == nil || !body.Has("model") {
		return cfg, nil
	}
	return applyModelOverride(cfg, body.Value("model"))
}

func optTrimStr(v any) string {
	if s, ok := v.(string); ok {
		return strings.TrimSpace(s)
	}
	return ""
}

// applyModelOverride validates and applies a per-turn model override on a
// shallow copy of cfg. When the active API key is shared (not personal) and a
// models allowlist is configured, requested must match the default model or be
// present in models.
func applyModelOverride(cfg *pyjson.Object, raw any) (*pyjson.Object, error) {
	if raw == nil {
		return cfg, nil
	}
	s, ok := raw.(string)
	if !ok {
		return nil, api.Err(400, "model must be a string", "INVALID_MODEL")
	}
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return cfg, nil
	}
	model, err := assistcfg.ValidModelName(trimmed)
	if err != nil {
		return nil, api.Err(400, err.Error(), "INVALID_MODEL")
	}
	if cfg == nil {
		return nil, nil
	}
	keySource := ""
	if sources, ok := cfg.Value("sources").(*pyjson.Object); ok && sources != nil {
		keySource = optTrimStr(sources.Value("api_key"))
	}
	allowed := assistcfg.ReadModels(cfg.Value("models"))
	defaultModel := optTrimStr(cfg.Value("model"))
	if keySource != "personal" && len(allowed) > 0 {
		permitted := model == defaultModel
		if !permitted {
			for _, m := range allowed {
				if m == model {
					permitted = true
					break
				}
			}
		}
		if !permitted {
			return nil, api.Err(400, "requested model is not in the allowed models list for this shared API key", "MODEL_NOT_ALLOWED")
		}
	}
	cp := cfg.Copy()
	cp.Set("model", model)
	cp.Set(requestedModelKey, model)
	return cp, nil
}
