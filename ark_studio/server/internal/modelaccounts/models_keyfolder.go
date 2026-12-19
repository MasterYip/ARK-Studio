// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package modelaccounts

// The model list of a Codex key folder (T-0732, D-0598): the folder's relay
// is asked first for the models the installed Codex can use,
//
//	GET {base}/models?client_version=<codex x.y.z>  -> {"models": [{slug, display_name, visibility}]}
//
// (models with visibility "hide" are left out), then, when the relay has no
// such list, for its OpenAI-style list GET {base}/models -> {"data": [{id}]}.
// Both answers are read in either shape.  Without a known Codex version the
// first request is skipped.

import (
	"encoding/json"
	"net/url"
	"strings"
	"sync/atomic"

	"arkstudio/go/internal/providers"
)

// clientVersionProbe returns the installed version (x.y.z) of a harness's
// CLI, "" when unknown.  Atomic: every App sets it, also in parallel tests.
var clientVersionProbe atomic.Pointer[func(harness string) string]

// SetClientVersion sets the probe (the server: the provider catalog's); nil
// clears it.
func SetClientVersion(probe func(harness string) string) {
	if probe == nil {
		clientVersionProbe.Store(nil)
		return
	}
	clientVersionProbe.Store(&probe)
}

func clientVersion(harness string) string {
	probe := clientVersionProbe.Load()
	if probe == nil {
		return ""
	}
	return strings.TrimSpace((*probe)(harness))
}

type modelsGetter func(u string, headers [][2]string, parse func([]byte) []ListedModel) ([]ListedModel, string)

func discoverCodexRelay(base, key string, get modelsGetter) ([]ListedModel, string) {
	headers := [][2]string{{"Authorization", "Bearer " + key}}
	if v := clientVersion(HarnessCodex); v != "" {
		if models, errText := get(base+"/models?client_version="+url.QueryEscape(v), headers, parseRelayModels); errText == "" {
			return models, ""
		}
	}
	return get(base+"/models", headers, parseRelayModels)
}

// parseRelayModels reads a Codex model list ({"models": [...]}, in the
// relay's order) or an OpenAI one ({"data": [...]}).
func parseRelayModels(body []byte) []ListedModel {
	var doc struct {
		Models []struct {
			Slug        string `json:"slug"`
			ID          string `json:"id"`
			DisplayName string `json:"display_name"`
			Visibility  string `json:"visibility"`
		} `json:"models"`
	}
	if json.Unmarshal(body, &doc) != nil || len(doc.Models) == 0 {
		return parseDataModels(body)
	}
	var out []ListedModel
	seen := map[string]bool{}
	for _, m := range doc.Models {
		if strings.EqualFold(strings.TrimSpace(m.Visibility), "hide") {
			continue
		}
		raw := m.Slug
		if raw == "" {
			raw = m.ID
		}
		id := providers.CleanModelID(raw)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, ListedModel{ID: id, Label: cleanLabelText(m.DisplayName, id)})
	}
	return out
}
