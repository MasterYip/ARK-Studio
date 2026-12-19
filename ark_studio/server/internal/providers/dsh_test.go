// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package providers

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"arkstudio/go/internal/assistcfg"
	"arkstudio/go/internal/compat/pyjson"
)

// dshTestRunner is a fake Catalog runner for DSH discovery: no CLI calls, and
// HTTPGet records the requested URLs and headers for assertions.
type dshTestRunner struct {
	get     func(string, [][2]string) HTTPResult
	urls    []string
	headers [][][2]string
}

func (r *dshTestRunner) Version(string) RunResult { return RunResult{} }
func (r *dshTestRunner) List([]string) RunResult  { return RunResult{} }
func (r *dshTestRunner) HTTPGet(u string, h [][2]string) HTTPResult {
	r.urls = append(r.urls, u)
	r.headers = append(r.headers, h)
	if r.get != nil {
		return r.get(u, h)
	}
	return HTTPResult{Error: "unreachable"}
}

// dshTestEnv isolates a DSH test from the host's assistant config and keys.
func dshTestEnv(t *testing.T) string {
	t.Helper()
	private := t.TempDir()
	t.Setenv("ARK_PRIVATE_DIR", private)
	for _, name := range []string{"DEEPSEEK_API_KEY", "ARK_DEEPSEEK_API_KEY", "DEEPSEEK_BASE_URL",
		"DEEPSEEK_MODEL", "TENCENTHUB_API_KEY", "DSH_API_KEY", "ARK_DISABLE_PROVIDER_PROBES"} {
		t.Setenv(name, "")
	}
	return private
}

func writeDSHAssistant(t *testing.T, private, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(private, "assistant.json"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func dshHeaders(h [][2]string, name string) string {
	for _, kv := range h {
		if strings.EqualFold(kv[0], name) {
			return kv[1]
		}
	}
	return ""
}

func dshOption(t *testing.T, merged *pyjson.Object, id string) *pyjson.Object {
	t.Helper()
	for _, x := range merged.Value("options").([]any) {
		if o := x.(*pyjson.Object); pyjson.Str(o.Value("id")) == id {
			return o
		}
	}
	t.Fatalf("option %q missing from %s", id, string(pyjson.Dumps(merged)))
	return nil
}

func dshOptionIDs(merged *pyjson.Object) []string {
	var ids []string
	for _, x := range merged.Value("options").([]any) {
		ids = append(ids, pyjson.Str(x.(*pyjson.Object).Value("id")))
	}
	return ids
}

func dshMethods(merged *pyjson.Object) []string {
	return stringsOf(merged.Value("methods"))
}

func TestDSHParseModelsVariants(t *testing.T) {
	cases := []struct {
		name string
		body string
		want []string
		ok   bool
	}{
		{"data objects with duplicate and secret", `{"data":[{"id":"alpha"},{"id":"beta"},{"id":"alpha"},{"id":"sk-123456789012345678901234567890"}]}`, []string{"alpha", "beta"}, true},
		{"models objects with name prefix", `{"models":[{"name":"models/gamma"},{"id":"delta"},{"name":"epsilon"}]}`, []string{"gamma", "delta", "epsilon"}, true},
		{"root array of strings and objects", `["one",{"id":"two"},{"name":"models/three"},"bad id","three"]`, []string{"one", "two", "three"}, true},
		{"empty data list", `{"data":[]}`, nil, true},
		{"malformed json", `{not json`, nil, false},
		{"object without list", `{"object":"list"}`, nil, false},
		{"data not a list", `{"data":{"id":"x"}}`, nil, false},
	}
	for _, c := range cases {
		got, ok := dshParseModels(c.body)
		if ok != c.ok {
			t.Fatalf("%s: ok=%v want %v", c.name, ok, c.ok)
		}
		var ids []string
		for _, m := range got {
			ids = append(ids, pyjson.Str(m.Value("id")))
			if m.Value("source") != "detected" || m.Value("via") != "api" {
				t.Fatalf("%s: entry source/via: %s", c.name, string(pyjson.Dumps(m)))
			}
		}
		if strings.Join(ids, ",") != strings.Join(c.want, ",") {
			t.Fatalf("%s: ids=%v want %v", c.name, ids, c.want)
		}
	}
}

func TestDSHEndpointResolution(t *testing.T) {
	private := dshTestEnv(t)
	writeDSHAssistant(t, private, `{"base_url":"https://relay.example/v1/","api_key":"sk-file-secret","model":"Default-Model"}`)
	t.Setenv("TENCENTHUB_API_KEY", "sk-env-ignored")
	base, key := dshEndpoint()
	if base != "https://relay.example/v1" || key != "sk-file-secret" {
		t.Fatalf("assistant config: base=%q key=%q", base, key)
	}

	// A config without its own key falls back to the assistant env variables.
	writeDSHAssistant(t, private, `{"base_url":"https://relay.example/v1"}`)
	t.Setenv("DEEPSEEK_API_KEY", "sk-deepseek-env")
	base, key = dshEndpoint()
	if base != "https://relay.example/v1" || key != "sk-deepseek-env" {
		t.Fatalf("assistant env key: base=%q key=%q", base, key)
	}

	// No file: the base URL env variable and the DSH key variables still work.
	if err := os.Remove(filepath.Join(private, "assistant.json")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DEEPSEEK_API_KEY", "")
	t.Setenv("TENCENTHUB_API_KEY", "sk-tencenthub-env")
	t.Setenv("DEEPSEEK_BASE_URL", "https://env.example/v1/")
	base, key = dshEndpoint()
	if base != "https://env.example/v1" || key != "sk-tencenthub-env" {
		t.Fatalf("env fallback: base=%q key=%q", base, key)
	}
	t.Setenv("TENCENTHUB_API_KEY", "")
	t.Setenv("DSH_API_KEY", "sk-dsh-env")
	base, key = dshEndpoint()
	if base != "https://env.example/v1" || key != "sk-dsh-env" {
		t.Fatalf("dsh env fallback: base=%q key=%q", base, key)
	}
	t.Setenv("DEEPSEEK_BASE_URL", "")
	base, _ = dshEndpoint()
	if base != assistcfg.DefaultBaseURL {
		t.Fatalf("no base fallback: %q want %q", base, assistcfg.DefaultBaseURL)
	}
}

func TestDSHAPIModelsRequestAndFallback(t *testing.T) {
	const key = "sk-dsh-secret-key-123456"
	okBody := `{"data":[{"id":"alpha"},{"id":"beta"}]}`
	headerCheck := func(t *testing.T, h [][2]string) {
		t.Helper()
		if got := dshHeaders(h, "Authorization"); got != "Bearer "+key {
			t.Fatalf("Authorization=%q", got)
		}
		if got := dshHeaders(h, "Accept"); got != "application/json" {
			t.Fatalf("Accept=%q", got)
		}
	}

	// Versioned base URL: one request to {base_url}/models, bearer auth.
	r := &dshTestRunner{get: func(string, [][2]string) HTTPResult {
		return HTTPResult{Status: intp(200), Body: okBody}
	}}
	d := dshAPIModels("https://relay.example/relay/v1/", key, r.HTTPGet)
	if d.err != "" || !d.fullList || len(d.models) != 2 || d.models[0].Value("id") != "alpha" {
		t.Fatalf("versioned base: %+v %s", d, string(pyjson.Dumps(resultObject(d))))
	}
	if strings.Join(r.urls, ",") != "https://relay.example/relay/v1/models" {
		t.Fatalf("versioned urls: %v", r.urls)
	}
	headerCheck(t, r.headers[0])

	// Base URL without a version suffix: /models 404 falls back to /v1/models.
	r = &dshTestRunner{get: func(u string, _ [][2]string) HTTPResult {
		if strings.HasSuffix(u, "/v1/models") {
			return HTTPResult{Status: intp(200), Body: `{"models":[{"id":"gamma"}]}`}
		}
		return HTTPResult{Status: intp(404), Error: "HTTP 404"}
	}}
	d = dshAPIModels("https://relay.example/", key, r.HTTPGet)
	if d.err != "" || len(d.models) != 1 || d.models[0].Value("id") != "gamma" || !d.fullList {
		t.Fatalf("v1 fallback: %+v", d)
	}
	if strings.Join(r.urls, ",") != "https://relay.example/models,https://relay.example/v1/models" {
		t.Fatalf("fallback urls: %v", r.urls)
	}
	headerCheck(t, r.headers[0])
	headerCheck(t, r.headers[1])

	// A path prefix without a version suffix falls back under that prefix.
	r = &dshTestRunner{get: func(u string, _ [][2]string) HTTPResult {
		if u == "https://relay.example/api/v1/models" {
			return HTTPResult{Status: intp(200), Body: `["delta"]`}
		}
		return HTTPResult{Status: intp(404), Error: "HTTP 404"}
	}}
	d = dshAPIModels("https://relay.example/api", key, r.HTTPGet)
	if d.err != "" || len(d.models) != 1 || d.models[0].Value("id") != "delta" {
		t.Fatalf("prefixed fallback: %+v", d)
	}
	if strings.Join(r.urls, ",") != "https://relay.example/api/models,https://relay.example/api/v1/models" {
		t.Fatalf("prefixed urls: %v", r.urls)
	}

	// A 404 on a versioned base URL does not retry.
	r = &dshTestRunner{get: func(string, [][2]string) HTTPResult {
		return HTTPResult{Status: intp(404), Error: "HTTP 404"}
	}}
	d = dshAPIModels("https://relay.example/v1", key, r.HTTPGet)
	if d.err == "" || !strings.Contains(d.err, "HTTP 404") || len(r.urls) != 1 {
		t.Fatalf("versioned 404: %+v urls=%v", d, r.urls)
	}

	// Unauthorized / offline answers do not retry the /v1 form.
	r = &dshTestRunner{get: func(string, [][2]string) HTTPResult {
		return HTTPResult{Status: intp(401), Error: "HTTP 401"}
	}}
	d = dshAPIModels("https://relay.example", key, r.HTTPGet)
	if d.err == "" || !strings.Contains(d.err, "HTTP 401") || len(r.urls) != 1 {
		t.Fatalf("unauthorized: %+v urls=%v", d, r.urls)
	}

	// A 404 answer with only Status set also triggers the fallback.
	r = &dshTestRunner{get: func(u string, _ [][2]string) HTTPResult {
		if strings.HasSuffix(u, "/v1/models") {
			return HTTPResult{Status: intp(200), Body: okBody}
		}
		return HTTPResult{Status: intp(404)}
	}}
	d = dshAPIModels("https://relay.example", key, r.HTTPGet)
	if d.err != "" || len(d.models) != 2 {
		t.Fatalf("status-only 404: %+v", d)
	}

	// No key for a remote endpoint means no request and no error.
	r = &dshTestRunner{}
	d = dshAPIModels("https://relay.example/v1", "", r.HTTPGet)
	if d.err != "" || len(d.models) != 0 || len(r.urls) != 0 {
		t.Fatalf("no key: %+v urls=%v", d, r.urls)
	}
	// Loopback relays may omit the key (local mocks).
	r = &dshTestRunner{get: func(string, [][2]string) HTTPResult {
		return HTTPResult{Status: intp(200), Body: okBody}
	}}
	d = dshAPIModels("http://127.0.0.1:8765/v1", "", r.HTTPGet)
	if d.err != "" || len(d.models) != 2 || len(r.urls) != 1 || dshHeaders(r.headers[0], "Authorization") != "" {
		t.Fatalf("loopback: %+v urls=%v headers=%v", d, r.urls, r.headers)
	}

	// Empty endpoint and disabled probes add nothing and raise no error.
	r = &dshTestRunner{}
	if d := dshAPIModels("", key, r.HTTPGet); d.err != "no endpoint configured" || len(r.urls) != 0 {
		t.Fatalf("empty base: %+v", d)
	}
	r = &dshTestRunner{get: func(string, [][2]string) HTTPResult {
		return HTTPResult{Error: "probing disabled"}
	}}
	if d := dshAPIModels("https://relay.example/v1", key, r.HTTPGet); d.err != "" || len(d.models) != 0 {
		t.Fatalf("probing disabled: %+v", d)
	}
}

func TestDSHAPIModelsRedactsKey(t *testing.T) {
	const key = "sk-dsh-very-secret-key"
	r := &dshTestRunner{get: func(string, [][2]string) HTTPResult {
		return HTTPResult{Error: "dial failed using " + key}
	}}
	d := dshAPIModels("https://relay.example/v1", key, r.HTTPGet)
	if d.err == "" || strings.Contains(d.err, key) || !strings.Contains(d.err, "[redacted]") {
		t.Fatalf("redaction: %q", d.err)
	}
	// Even a short key is not echoed in an error.
	if got := redactDSHSecret("boom abc", "abc"); strings.Contains(got, "abc") {
		t.Fatalf("short redaction: %q", got)
	}
}

func dshTestPreset() *pyjson.Object {
	return pyjson.NewObject("id", "dsh", "label", "DeepSeek Harness")
}

func TestDSHConfigModelsAndMerge(t *testing.T) {
	private := dshTestEnv(t)
	writeDSHAssistant(t, private, `{"base_url":"https://relay.example/v1","api_key":"sk-test-key",`+
		`"model":"Default-Model","models":["Curated-B","Default-Model","Curated-A","bad id"]}`)
	cfg := dshConfigModels("")
	if cfg.method != "config:ARK assistant" || cfg.def != "Default-Model" || cfg.err != "" {
		t.Fatalf("config discovery: %+v", cfg)
	}
	var cfgIDs []string
	for _, m := range cfg.models {
		cfgIDs = append(cfgIDs, pyjson.Str(m.Value("id")))
	}
	if strings.Join(cfgIDs, ",") != "Default-Model,Curated-B,Curated-A" {
		t.Fatalf("config models: %v", cfgIDs)
	}

	r := &dshTestRunner{get: func(string, [][2]string) HTTPResult {
		return HTTPResult{Status: intp(200), Body: `{"data":[{"id":"Default-Model"},{"id":"Curated-A"},{"id":"Remote-C"},{"id":"Remote-C"}]}`}
	}}
	c := &Catalog{Home: t.TempDir(), Runner: r, remote: map[string]discovery{}}
	merged := c.discoverModels(dshTestPreset(), "/usr/local/bin/dsh")
	if got := strings.Join(dshOptionIDs(merged), ","); got != "Default-Model,Curated-B,Curated-A,Remote-C" {
		t.Fatalf("merged ids: %s", got)
	}
	if merged.Value("default") != "Default-Model" {
		t.Fatalf("default: %v", merged.Value("default"))
	}
	if merged.Value("full_list") != true || merged.Value("source") != "detected" {
		t.Fatalf("source/full_list: %v %v", merged.Value("source"), merged.Value("full_list"))
	}
	if def := dshOption(t, merged, "Default-Model"); def.Value("default") != true || def.Value("via") != "config" {
		t.Fatalf("default option: %s", string(pyjson.Dumps(def)))
	}
	if curated := dshOption(t, merged, "Curated-B"); curated.Value("via") != "config" || curated.Value("source") != "detected" {
		t.Fatalf("curated option: %s", string(pyjson.Dumps(curated)))
	}
	if remote := dshOption(t, merged, "Remote-C"); remote.Value("via") != "api" || remote.Value("source") != "detected" {
		t.Fatalf("remote option: %s", string(pyjson.Dumps(remote)))
	}
	if got := strings.Join(dshMethods(merged), ","); got != "config:ARK assistant,api:GET /models" {
		t.Fatalf("methods: %s", got)
	}
	if opts := merged.Value("options").([]any); len(opts) != 4 {
		t.Fatalf("duplicate options: %d", len(opts))
	}
	caps := capabilities(dshTestPreset(), merged)
	if caps.Value("default_model") != "Default-Model" || strings.Join(stringsOf(caps.Value("models")), ",") != "Default-Model,Curated-B,Curated-A,Remote-C" {
		t.Fatalf("capabilities: %s", string(pyjson.Dumps(caps)))
	}

	// The legacy mergeModels assistantModel path does not duplicate the method.
	legacy := mergeModels(dshTestPreset(), []discovery{dshConfigModels("")}, nil, "Env-Model", true)
	if got := strings.Join(dshMethods(legacy), ","); got != "config:ARK assistant" {
		t.Fatalf("legacy methods: %s", got)
	}
	dshOption(t, legacy, "Env-Model")
}

func TestDSHDiscoveryFallbackWhenOfflineOrFailing(t *testing.T) {
	private := dshTestEnv(t)
	writeDSHAssistant(t, private, `{"base_url":"https://relay.example/v1","api_key":"sk-test-key",`+
		`"model":"Default-Model","models":["Curated-A"]}`)
	cases := []struct {
		name   string
		result HTTPResult
	}{
		{"offline", HTTPResult{Error: "unreachable"}},
		{"unauthorized", HTTPResult{Status: intp(401), Error: "HTTP 401"}},
		{"not found", HTTPResult{Status: intp(404), Error: "HTTP 404"}},
		{"malformed", HTTPResult{Status: intp(200), Body: `{not json`}},
		{"empty list", HTTPResult{Status: intp(200), Body: `{"data":[]}`}},
		{"probing disabled", HTTPResult{Error: "probing disabled"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.WriteFile(filepath.Join(private, "assistant.json"), []byte(`{"base_url":"https://relay.example/v1","api_key":"sk-test-key",`+
				`"model":"Default-Model","models":["Curated-A"]}`), 0o600); err != nil {
				t.Fatal(err)
			}
			r := &dshTestRunner{get: func(string, [][2]string) HTTPResult { return tc.result }}
			c := &Catalog{Home: t.TempDir(), Runner: r, remote: map[string]discovery{}}
			merged := c.discoverModels(dshTestPreset(), "/usr/local/bin/dsh")
			if got := strings.Join(dshOptionIDs(merged), ","); got != "Default-Model,Curated-A" {
				t.Fatalf("fallback ids: %s", got)
			}
			if merged.Value("default") != "Default-Model" || merged.Value("full_list") != false {
				t.Fatalf("fallback default/full_list: %v %v", merged.Value("default"), merged.Value("full_list"))
			}
			if tc.name == "probing disabled" {
				if merged.Value("error") != "" {
					t.Fatalf("disabled probes should not show an error: %v", merged.Value("error"))
				}
			} else if pyjson.Str(merged.Value("error")) == "" {
				t.Fatalf("expected an error for %s", tc.name)
			}
			if strings.Contains(string(pyjson.Dumps(merged)), "sk-test-key") {
				t.Fatalf("key leaked into the model record")
			}
		})
	}
}

func TestDSHDiscoveryCachingAndRefresh(t *testing.T) {
	private := dshTestEnv(t)
	writeDSHAssistant(t, private, `{"base_url":"https://relay.example/v1","api_key":"sk-first-key","model":"Default-Model"}`)
	version := 1
	r := &dshTestRunner{get: func(string, [][2]string) HTTPResult {
		if version == 1 {
			return HTTPResult{Status: intp(200), Body: `{"data":[{"id":"Remote-One"}]}`}
		}
		return HTTPResult{Status: intp(200), Body: `{"data":[{"id":"Remote-Two"}]}`}
	}}
	c := &Catalog{Home: t.TempDir(), Runner: r, remote: map[string]discovery{}}

	first := c.discoverModels(dshTestPreset(), "/usr/local/bin/dsh")
	if len(r.urls) != 1 || !strings.Contains(strings.Join(dshOptionIDs(first), ","), "Remote-One") {
		t.Fatalf("first look: urls=%v ids=%v", r.urls, dshOptionIDs(first))
	}
	// A normal (non-explicit) probe uses the cached remote list.
	version = 2
	second := c.discoverModels(dshTestPreset(), "/usr/local/bin/dsh")
	if len(r.urls) != 1 {
		t.Fatalf("non-explicit refresh should not query again: %v", r.urls)
	}
	if got := strings.Join(dshOptionIDs(second), ","); got != "Default-Model,Remote-One" {
		t.Fatalf("cached ids: %s", got)
	}
	// An explicit refresh fetches again and replaces the cached list.
	c.explicit = true
	refreshed := c.discoverModels(dshTestPreset(), "/usr/local/bin/dsh")
	c.explicit = false
	if len(r.urls) != 2 {
		t.Fatalf("explicit refresh: %v", r.urls)
	}
	if got := strings.Join(dshOptionIDs(refreshed), ","); got != "Default-Model,Remote-Two" {
		t.Fatalf("refreshed ids: %s", got)
	}
	// Changing the endpoint or key invalidates the cache key even without force.
	writeDSHAssistant(t, private, `{"base_url":"https://relay.example/v1","api_key":"sk-second-key","model":"Default-Model"}`)
	changed := c.discoverModels(dshTestPreset(), "/usr/local/bin/dsh")
	if len(r.urls) != 3 {
		t.Fatalf("key change should refetch: %v", r.urls)
	}
	if got := strings.Join(dshOptionIDs(changed), ","); got != "Default-Model,Remote-Two" {
		t.Fatalf("changed ids: %s", got)
	}
	// A changed base URL also invalidates the cached list.
	writeDSHAssistant(t, private, `{"base_url":"https://other.example/v1","api_key":"sk-second-key","model":"Default-Model"}`)
	_ = c.discoverModels(dshTestPreset(), "/usr/local/bin/dsh")
	if len(r.urls) != 4 || r.urls[3] != "https://other.example/v1/models" {
		t.Fatalf("base change should refetch: %v", r.urls)
	}
}

func dshFakeClock(t *testing.T, start float64) *float64 {
	t.Helper()
	old := now
	current := start
	now = func() float64 { return current }
	t.Cleanup(func() { now = old })
	return &current
}

func dshSnapshotCapabilities(t *testing.T, payload *pyjson.Object) *pyjson.Object {
	t.Helper()
	for _, x := range payload.Value("providers").([]any) {
		provider := x.(*pyjson.Object)
		if pyjson.Str(provider.Value("id")) != "dsh" {
			continue
		}
		caps, ok := provider.Value("capabilities").(*pyjson.Object)
		if !ok {
			t.Fatalf("dsh capabilities missing: %s", string(pyjson.Dumps(provider)))
		}
		return caps
	}
	t.Fatalf("dsh provider missing from snapshot: %s", string(pyjson.Dumps(payload)))
	return nil
}

func TestDSHDiscoveryAutoRefreshAfterTTL(t *testing.T) {
	private := dshTestEnv(t)
	writeDSHAssistant(t, private, `{"base_url":"https://relay.example/v1","api_key":"sk-first-key","model":"Default-Model"}`)
	current := dshFakeClock(t, 1000)

	version := 1
	fail := false
	r := &dshTestRunner{get: func(string, [][2]string) HTTPResult {
		if fail {
			return HTTPResult{Error: "unreachable"}
		}
		switch version {
		case 1:
			return HTTPResult{Status: intp(200), Body: `{"data":[{"id":"Remote-One"}]}`}
		case 2:
			return HTTPResult{Status: intp(200), Body: `{"data":[{"id":"Remote-One"},{"id":"Remote-Two"}]}`}
		default:
			return HTTPResult{Status: intp(200), Body: `{"data":[{"id":"Remote-Three"}]}`}
		}
	}}
	c := &Catalog{Home: t.TempDir(), Runner: r, remote: map[string]discovery{}, TTL: DefaultTTL}

	first := c.discoverModels(dshTestPreset(), "/usr/local/bin/dsh")
	if len(r.urls) != 1 || strings.Join(dshOptionIDs(first), ",") != "Default-Model,Remote-One" {
		t.Fatalf("first look: urls=%v ids=%v", r.urls, dshOptionIDs(first))
	}

	// Within the TTL the cached remote list is reused without another GET.
	*current += DefaultTTL.Seconds() / 2
	version = 2
	second := c.discoverModels(dshTestPreset(), "/usr/local/bin/dsh")
	if len(r.urls) != 1 {
		t.Fatalf("within TTL should not query again: %v", r.urls)
	}
	if got := strings.Join(dshOptionIDs(second), ","); got != "Default-Model,Remote-One" {
		t.Fatalf("within TTL ids: %s", got)
	}

	// Once the TTL has elapsed, a non-explicit probe re-queries /models and
	// surfaces the newly added model alongside the existing one.
	*current += DefaultTTL.Seconds() / 2
	auto := c.discoverModels(dshTestPreset(), "/usr/local/bin/dsh")
	if len(r.urls) != 2 || r.urls[1] != "https://relay.example/v1/models" {
		t.Fatalf("TTL expiry should refetch: %v", r.urls)
	}
	if got := strings.Join(dshOptionIDs(auto), ","); got != "Default-Model,Remote-One,Remote-Two" {
		t.Fatalf("auto-refreshed ids: %s", got)
	}

	// A failed automatic refresh keeps the last good remote list and backs off
	// for another TTL instead of hammering the endpoint.
	fail = true
	*current += DefaultTTL.Seconds()
	failed := c.discoverModels(dshTestPreset(), "/usr/local/bin/dsh")
	if len(r.urls) != 3 {
		t.Fatalf("expired cache should attempt refresh: %v", r.urls)
	}
	if got := strings.Join(dshOptionIDs(failed), ","); got != "Default-Model,Remote-One,Remote-Two" {
		t.Fatalf("failed auto-refresh should keep old remote list: %s", got)
	}
	if errText := pyjson.Str(failed.Value("error")); errText != "" {
		t.Fatalf("kept remote list should not surface a transient error: %q", errText)
	}
	fail = false
	version = 3
	*current += DefaultTTL.Seconds() / 2
	backoff := c.discoverModels(dshTestPreset(), "/usr/local/bin/dsh")
	if len(r.urls) != 3 {
		t.Fatalf("failed auto-refresh should back off within TTL: %v", r.urls)
	}
	if got := strings.Join(dshOptionIDs(backoff), ","); got != "Default-Model,Remote-One,Remote-Two" {
		t.Fatalf("backoff ids: %s", got)
	}

	// Explicit refresh still fetches immediately within the TTL.
	c.explicit = true
	refreshed := c.discoverModels(dshTestPreset(), "/usr/local/bin/dsh")
	c.explicit = false
	if len(r.urls) != 4 {
		t.Fatalf("explicit refresh: %v", r.urls)
	}
	if got := strings.Join(dshOptionIDs(refreshed), ","); got != "Default-Model,Remote-Three" {
		t.Fatalf("explicit refresh ids: %s", got)
	}

	// A key or base URL change invalidates the cache even within the TTL.
	writeDSHAssistant(t, private, `{"base_url":"https://relay.example/v1","api_key":"sk-second-key","model":"Default-Model"}`)
	changed := c.discoverModels(dshTestPreset(), "/usr/local/bin/dsh")
	if len(r.urls) != 5 {
		t.Fatalf("key change should refetch: %v", r.urls)
	}
	if got := strings.Join(dshOptionIDs(changed), ","); got != "Default-Model,Remote-Three" {
		t.Fatalf("key change ids: %s", got)
	}
	writeDSHAssistant(t, private, `{"base_url":"https://other.example/v1","api_key":"sk-second-key","model":"Default-Model"}`)
	_ = c.discoverModels(dshTestPreset(), "/usr/local/bin/dsh")
	if len(r.urls) != 6 || r.urls[5] != "https://other.example/v1/models" {
		t.Fatalf("base change should refetch: %v", r.urls)
	}
}

func TestDSHDiscoveryRetriesFailedProbeAfterTTL(t *testing.T) {
	private := dshTestEnv(t)
	writeDSHAssistant(t, private, `{"base_url":"https://relay.example/v1","api_key":"sk-test-key","model":"Default-Model"}`)
	current := dshFakeClock(t, 2000)

	online := false
	r := &dshTestRunner{get: func(string, [][2]string) HTTPResult {
		if !online {
			return HTTPResult{Error: "unreachable"}
		}
		return HTTPResult{Status: intp(200), Body: `{"data":[{"id":"Remote-One"}]}`}
	}}
	c := &Catalog{Home: t.TempDir(), Runner: r, remote: map[string]discovery{}, TTL: DefaultTTL}

	offline := c.discoverModels(dshTestPreset(), "/usr/local/bin/dsh")
	if len(r.urls) != 1 || strings.Join(dshOptionIDs(offline), ",") != "Default-Model" {
		t.Fatalf("offline fallback: urls=%v ids=%v", r.urls, dshOptionIDs(offline))
	}
	// The failed result is cached within the TTL.
	*current += DefaultTTL.Seconds() / 2
	_ = c.discoverModels(dshTestPreset(), "/usr/local/bin/dsh")
	if len(r.urls) != 1 {
		t.Fatalf("failed probe should be cached within TTL: %v", r.urls)
	}
	// After the TTL a non-explicit probe retries and discovers the model.
	online = true
	*current += DefaultTTL.Seconds() / 2
	recovered := c.discoverModels(dshTestPreset(), "/usr/local/bin/dsh")
	if len(r.urls) != 2 {
		t.Fatalf("failed probe should retry after TTL: %v", r.urls)
	}
	if got := strings.Join(dshOptionIDs(recovered), ","); got != "Default-Model,Remote-One" {
		t.Fatalf("recovered ids: %s", got)
	}
}

func TestDSHCatalogSnapshotAutoRefreshAfterTTL(t *testing.T) {
	private := dshTestEnv(t)
	writeDSHAssistant(t, private, `{"base_url":"https://relay.example/v1","api_key":"sk-test-key","model":"Default-Model"}`)
	current := dshFakeClock(t, 3000)

	fakeProgram := filepath.Join(t.TempDir(), "dsh")
	if err := os.WriteFile(fakeProgram, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	preset := pyjson.NewObject("id", "dsh", "label", "DeepSeek Harness", "command", []string{fakeProgram})

	version := 1
	r := &dshTestRunner{get: func(string, [][2]string) HTTPResult {
		switch version {
		case 1:
			return HTTPResult{Status: intp(200), Body: `{"data":[{"id":"Remote-One"}]}`}
		case 2:
			return HTTPResult{Status: intp(200), Body: `{"data":[{"id":"Remote-One"},{"id":"Remote-Two"}]}`}
		default:
			return HTTPResult{Status: intp(200), Body: `{"data":[{"id":"Remote-Three"}]}`}
		}
	}}
	c := &Catalog{Presets: []*pyjson.Object{preset}, Home: t.TempDir(), Runner: r,
		remote: map[string]discovery{}, TTL: DefaultTTL}

	first := c.Snapshot(false)
	if first.Value("cached") != false || len(r.urls) != 1 {
		t.Fatalf("first snapshot: cached=%v urls=%v", first.Value("cached"), r.urls)
	}
	if got := strings.Join(stringsOf(dshSnapshotCapabilities(t, first).Value("models")), ","); got != "Default-Model,Remote-One" {
		t.Fatalf("first snapshot models: %s", got)
	}

	// A second Snapshot inside the TTL returns the cached payload, no GET.
	version = 2
	*current += DefaultTTL.Seconds() / 2
	second := c.Snapshot(false)
	if second.Value("cached") != true || len(r.urls) != 1 {
		t.Fatalf("within-TTL snapshot: cached=%v urls=%v", second.Value("cached"), r.urls)
	}

	// After the catalog TTL expires, Snapshot(false) probes again and the new
	// /models entry appears without a manual refresh.
	*current += DefaultTTL.Seconds() / 2
	third := c.Snapshot(false)
	if third.Value("cached") != false || len(r.urls) != 2 {
		t.Fatalf("expired snapshot: cached=%v urls=%v", third.Value("cached"), r.urls)
	}
	if got := strings.Join(stringsOf(dshSnapshotCapabilities(t, third).Value("models")), ","); got != "Default-Model,Remote-One,Remote-Two" {
		t.Fatalf("expired snapshot models: %s", got)
	}

	// Manual refresh (force) still refetches immediately within the TTL.
	version = 3
	*current += DefaultTTL.Seconds() / 2
	refreshed := c.Refresh()
	if len(r.urls) != 3 {
		t.Fatalf("manual refresh: %v", r.urls)
	}
	if got := strings.Join(stringsOf(dshSnapshotCapabilities(t, refreshed).Value("models")), ","); got != "Default-Model,Remote-Three" {
		t.Fatalf("manual refresh models: %s", got)
	}
}

// resultObject is a small debugging helper for result assertions.
func resultObject(d discovery) *pyjson.Object {
	opts := make([]any, len(d.models))
	for i, m := range d.models {
		opts[i] = m
	}
	return pyjson.NewObject("method", d.method, "models", opts, "default", d.def, "error", d.err, "full_list", d.fullList)
}
