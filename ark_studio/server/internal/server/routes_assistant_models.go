// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Go-only Assistant /models discovery endpoints (T-0727):
//   POST /api/assistant/config/models          (draft or caller's effective config)
//   POST /api/server/settings/assistant/models (server operator, draft or global config)

import (
	"errors"
	"net/url"
	"os"
	"strings"

	"arkstudio/go/internal/assistcfg"
	"arkstudio/go/internal/chat"
	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/settings"
)

const (
	assistantConfigModelsPath         = "/api/assistant/config/models"
	serverSettingsAssistantModelsPath = "/api/server/settings/assistant/models"
)

var assistantModelsGoOnly = []PortedRoute{
	{"goonly:exact:" + assistantConfigModelsPath, "POST"},
	{"goonly:exact:" + serverSettingsAssistantModelsPath, "POST"},
}

func init() { GoOnlyRoutes = append(GoOnlyRoutes, assistantModelsGoOnly...) }

func sameBaseOrigin(a, b string) bool {
	ua, errA := url.Parse(strings.TrimRight(strings.TrimSpace(a), "/"))
	ub, errB := url.Parse(strings.TrimRight(strings.TrimSpace(b), "/"))
	if errA != nil || errB != nil {
		return false
	}
	return strings.EqualFold(ua.Scheme, ub.Scheme) && strings.EqualFold(ua.Host, ub.Host)
}

func probeResultPayload(res chat.ProbeModelsResult) *pyjson.Object {
	out := pyjson.NewObject(
		"ok", res.OK,
		"protocol", res.Protocol,
		"endpoint", res.Endpoint,
		"models", assistcfg.ModelsToAny(res.Models),
		"latency_ms", res.LatencyMS,
		"supports_manual", res.SupportsManual,
	)
	if res.Error != "" {
		out.Set("error", res.Error)
	}
	return out
}

func mapProbeError(err error) error {
	var pe *chat.ProbeInputError
	if errors.As(err, &pe) {
		return apiErr(pe.Status, pe.Message, pe.Code)
	}
	return err
}

func optStrVal(v any) string {
	if s, ok := v.(string); ok {
		return strings.TrimSpace(s)
	}
	return ""
}

// assistantConfigModels answers POST /api/assistant/config/models.
func (c *reqCtx) assistantConfigModels() error {
	if c.app.Auth() != nil && c.actor() == "" {
		return apiErr(401, "Sign in with an ARK account to continue.", "AUTH_REQUIRED")
	}
	if p, err := c.currentProject(); err != nil {
		return err
	} else if p != nil {
		if _, err := c.require("read"); err != nil {
			return err
		}
	}
	cfg, err := c.effectiveAssistant()
	if err != nil {
		return uncaughtOrg(err)
	}
	effectiveBase := strings.TrimRight(optStrVal(cfg.Value("base_url")), "/")
	baseURL := effectiveBase
	apiKey := optStrVal(cfg.Value("api_key"))
	keySource := ""
	if sources, ok := cfg.Value("sources").(*pyjson.Object); ok && sources != nil {
		keySource = optStrVal(sources.Value("api_key"))
	}
	protocol := "auto"
	if c.body != nil {
		if v := optStrVal(c.body.Value("protocol")); v != "" {
			protocol = v
		}
		draftBase := strings.TrimRight(optStrVal(c.body.Value("base_url")), "/")
		draftKey := optStrVal(c.body.Value("api_key"))
		draftKeyEnv := optStrVal(c.body.Value("api_key_env"))
		clearKey := pyjson.Truthy(c.body.Value("clear_key")) || pyjson.Truthy(c.body.Value("clear_api_key"))
		if draftBase != "" {
			baseURL = draftBase
		}
		switch {
		case clearKey:
			apiKey = ""
		case draftKey != "":
			apiKey = draftKey
		case draftKeyEnv != "":
			if p, err := c.currentProject(); err != nil {
				return err
			} else if p != nil {
				if _, err := c.require("admin"); err != nil {
					return err
				}
			} else if err := c.requireServerOperator(); err != nil {
				return err
			}
			if !settings.AssistantKeyEnvAllowed(draftKeyEnv) {
				return apiErr(400, "api_key_env is not an allowed provider key environment variable", "INVALID_CONFIG")
			}
			apiKey = strings.TrimSpace(os.Getenv(draftKeyEnv))
		case draftBase != "" && !sameBaseOrigin(draftBase, effectiveBase) && keySource != "personal":
			// Never forward a shared project/global key to a user-supplied third-party origin.
			apiKey = ""
		}
	}
	u, _, err := chat.ValidateProbeBaseURL(baseURL)
	if err != nil {
		return mapProbeError(err)
	}
	if apiKey == "" && !chat.IsLoopbackHost(u.Hostname()) {
		return apiErr(409, "No ARK assistant credential is configured for this endpoint. Enter an API key first.", "PERSONAL_CONFIG_REQUIRED")
	}
	res, err := chat.ProbeModels(c.ctx, chat.ProbeModelsInput{
		BaseURL:  baseURL,
		APIKey:   apiKey,
		Protocol: protocol,
	})
	if err != nil {
		return mapProbeError(err)
	}
	c.ok(probeResultPayload(res))
	return nil
}

// serverSettingsAssistantModels answers POST /api/server/settings/assistant/models.
func (c *reqCtx) serverSettingsAssistantModels() error {
	if err := c.requireServerOperator(); err != nil {
		return err
	}
	cfg, err := assistcfg.Load()
	if err != nil {
		return err
	}
	baseURL := strings.TrimRight(optStrVal(cfg.Value("base_url")), "/")
	apiKey := optStrVal(cfg.Value("api_key"))
	protocol := "auto"
	if c.body != nil {
		if v := optStrVal(c.body.Value("protocol")); v != "" {
			protocol = v
		}
		if v := strings.TrimRight(optStrVal(c.body.Value("base_url")), "/"); v != "" {
			baseURL = v
		}
		if pyjson.Truthy(c.body.Value("clear_api_key")) || pyjson.Truthy(c.body.Value("clear_key")) {
			apiKey = ""
		} else if v := optStrVal(c.body.Value("api_key")); v != "" {
			apiKey = v
		}
	}
	u, _, err := chat.ValidateProbeBaseURL(baseURL)
	if err != nil {
		return mapProbeError(err)
	}
	if apiKey == "" && !chat.IsLoopbackHost(u.Hostname()) {
		return apiErr(409, "No global Assistant API key is configured. Enter an API key first.", "GLOBAL_CONFIG_REQUIRED")
	}
	res, err := chat.ProbeModels(c.ctx, chat.ProbeModelsInput{
		BaseURL:  baseURL,
		APIKey:   apiKey,
		Protocol: protocol,
	})
	if err != nil {
		return mapProbeError(err)
	}
	c.ok(probeResultPayload(res))
	return nil
}
