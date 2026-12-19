// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package modelaccounts

import (
	"strings"
	"testing"
)

func TestDSHModelAccountListsModels(t *testing.T) {
	old := HTTPGet
	t.Cleanup(func() { HTTPGet = old })
	var seen []string
	HTTPGet = func(raw string, headers [][2]string, proxy string, direct bool) (int, []byte, error) {
		seen = append(seen, raw)
		auth := ""
		for _, h := range headers {
			if strings.EqualFold(h[0], "Authorization") {
				auth = h[1]
			}
		}
		switch raw {
		case "https://relay.example/v1/models":
			if auth != "Bearer sk-dsh-test-key" {
				return 401, []byte(`{"error":{"message":"bad key"}}`), nil
			}
			return 200, []byte(`{"data":[{"id":"model-b"},{"id":"model-a"}]}`), nil
		case "https://plain.example/models":
			return 404, []byte(`{"error":{"message":"not found"}}`), nil
		case "https://plain.example/v1/models":
			if auth != "Bearer sk-dsh-test-key" {
				return 401, []byte(`{"error":{"message":"bad key"}}`), nil
			}
			return 200, []byte(`{"data":[{"id":"fallback-model"}]}`), nil
		case "https://nocase.example/models":
			return 401, []byte(`{"error":{"message":"unauthorized"}}`), nil
		}
		return 404, []byte(`{"error":{"message":"unexpected"}}`), nil
	}
	env := func(k string) string {
		if k == "DEEPSEEK_API_KEY" {
			return "sk-dsh-test-key"
		}
		return ""
	}
	const id = "ma_dsh00001"
	t.Cleanup(func() { ForgetModels(id) })

	if !ListsModels(Account{Harness: HarnessDSH, Method: MethodAPIKey}) {
		t.Fatal("a DSH API-key account lists its relay models")
	}
	spec, ok := SpecOf(HarnessDSH)
	if !ok || !spec.BaseURL || spec.BaseURLEnv != "DEEPSEEK_BASE_URL" || spec.ModelAPI != modelAPIOpenAI || spec.DefaultBase == "" {
		t.Fatalf("DSH spec: %+v", spec)
	}
	pub := SpecPublic(HarnessDSH)
	if pub.Value("base_url") != true || pub.Value("lists_models") != true || pub.Value("subscription") != false {
		t.Fatalf("DSH public spec: %v", pub)
	}

	d := Data{}
	a := Account{ID: id, Label: "DSH relay", Harness: HarnessDSH, Method: MethodAPIKey,
		KeyEnv: "DEEPSEEK_API_KEY", BaseURL: "https://relay.example/v1"}
	ml := RefreshModels(d, a, env)
	if ml.Error != "" || len(ml.Models) != 2 || ml.Models[0].ID != "model-a" || ml.Models[1].ID != "model-b" {
		t.Fatalf("DSH relay list: %+v", ml)
	}
	if len(seen) != 1 || seen[0] != "https://relay.example/v1/models" {
		t.Fatalf("DSH relay urls: %v", seen)
	}
	if got, ok := CachedModels(a); !ok || len(got.Models) != 2 || !strings.Contains(got.Models[0].ID, "model-") {
		t.Fatalf("DSH cached list: %+v ok=%v", got, ok)
	}

	// A base URL without a version suffix falls back from /models to /v1/models.
	seen = nil
	plain := Account{ID: "ma_dsh00002", Label: "DSH plain", Harness: HarnessDSH, Method: MethodAPIKey,
		KeyEnv: "DEEPSEEK_API_KEY", BaseURL: "https://plain.example"}
	t.Cleanup(func() { ForgetModels(plain.ID) })
	ml = RefreshModels(d, plain, env)
	if ml.Error != "" || len(ml.Models) != 1 || ml.Models[0].ID != "fallback-model" {
		t.Fatalf("DSH fallback list: %+v", ml)
	}
	if strings.Join(seen, ",") != "https://plain.example/models,https://plain.example/v1/models" {
		t.Fatalf("DSH fallback urls: %v", seen)
	}

	// An unauthorized answer is reported once, without retrying /v1/models.
	seen = nil
	noCase := Account{ID: "ma_dsh00003", Label: "DSH denied", Harness: HarnessDSH, Method: MethodAPIKey,
		KeyEnv: "DEEPSEEK_API_KEY", BaseURL: "https://nocase.example"}
	t.Cleanup(func() { ForgetModels(noCase.ID) })
	ml = RefreshModels(d, noCase, env)
	if !strings.Contains(ml.Error, "unauthorized") || len(seen) != 1 {
		t.Fatalf("DSH denied: %+v urls=%v", ml, seen)
	}
}

func TestDSHAccountBaseURLAndLaunch(t *testing.T) {
	a, err := Normalize(Account{Label: "DSH", Harness: HarnessDSH, Method: MethodAPIKey,
		KeyEnv: "RELAY_KEY", BaseURL: "https://relay.example/v1/"})
	if err != nil {
		t.Fatal(err)
	}
	if a.BaseURL != "https://relay.example/v1" || a.KeyTarget() != "DEEPSEEK_API_KEY" || a.KeyKind != "DEEPSEEK_API_KEY" {
		t.Fatalf("normalized DSH account: %+v", a)
	}
	get := func(k string) string {
		if k == "RELAY_KEY" {
			return "sk-value"
		}
		return ""
	}
	l, err := LaunchFor("", a, "", false, get)
	if err != nil {
		t.Fatal(err)
	}
	env := envOf(l)
	if env["DEEPSEEK_API_KEY"] != "sk-value" || env["DEEPSEEK_BASE_URL"] != "https://relay.example/v1" {
		t.Fatalf("DSH launch env: %+v", env)
	}
	if !has(l.Unset, "RELAY_KEY") || !has(l.Unset, "DEEPSEEK_BASE_URL") {
		t.Fatalf("DSH launch unset: %v", l.Unset)
	}
	// A TENCENTHUB key target and an empty base URL pass through as well.
	b, err := Normalize(Account{Label: "DSH TH", Harness: HarnessDSH, Method: MethodAPIKey,
		KeyEnv: "TH_KEY", KeyKind: "TENCENTHUB_API_KEY", BaseURL: "https://hub.example/v1"})
	if err != nil {
		t.Fatal(err)
	}
	l, err = LaunchFor("", b, "", false, func(k string) string {
		if k == "TH_KEY" {
			return "sk-th"
		}
		return ""
	})
	if err != nil {
		t.Fatal(err)
	}
	env = envOf(l)
	if env["TENCENTHUB_API_KEY"] != "sk-th" || env["DEEPSEEK_BASE_URL"] != "https://hub.example/v1" {
		t.Fatalf("DSH TENCENTHUB launch env: %+v", env)
	}
}
