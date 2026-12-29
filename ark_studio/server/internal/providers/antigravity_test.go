// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package providers

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

// agyModels is `agy models` of agy 1.5.20 (signed in), shortened.
const agyModels = "Fetching available models...\n" +
	"gemini-4-neon-high\tGemini 4 Neon (High)\n" +
	"gemini-4-neon-low\tGemini 4 Neon (Low)\n" +
	"gemini-3.8-flash-medium\tGemini 3.8 Flash (Medium)\n" +
	"gemini-3.1-pro-high\tGemini 3.1 Pro (High)\n"

const agySignIn = "Fetching available models...\nError: Please sign in to view available models. Launch the CLI without arguments to sign in.\n"

func agyHome(t *testing.T) string {
	t.Helper()
	home := fakeHome(t)
	t.Setenv("GEMINI_API_KEY", "")
	return home
}

func TestAntigravityAuth(t *testing.T) {
	home := agyHome(t)
	auth := func(listed string) *pyjson.Object { return antigravityAuth(home, listed) }
	if a := auth(""); a.Value("state") != "unknown" || !strings.Contains(strOr(a.Value("detail")), "agy") {
		t.Fatalf("nothing known: %v", string(pyjson.Dumps(a)))
	}
	if a := auth("signin"); a.Value("authenticated") != false {
		t.Fatalf("models say sign in: %v", string(pyjson.Dumps(a)))
	}
	if a := auth("ok"); a.Value("authenticated") != true || a.Value("method") != "cli" {
		t.Fatalf("models listed: %v", string(pyjson.Dumps(a)))
	}
	token := filepath.Join(home, ".gemini", "antigravity-cli", "antigravity-oauth-token")
	writeFile(t, token, "secret-token-value")
	a := auth("")
	if a.Value("method") != "credentials_file" || strings.Contains(string(pyjson.Dumps(a)), "secret-token-value") {
		t.Fatalf("token file: %v", string(pyjson.Dumps(a)))
	}
	if !AntigravitySignedIn(filepath.Join(home, ".gemini")) || !AntigravityLogin(filepath.Join(home, ".gemini")).SignedIn() {
		t.Fatal("signed in")
	}
	_ = os.Remove(token)
	// The API-key setup: modelProvider gemini plus the variable.
	writeFile(t, filepath.Join(home, ".gemini", "antigravity-cli", "settings.json"), `{"modelProvider": "gemini"}`)
	if a := auth("ok"); a.Value("authenticated") != false || !strings.Contains(strOr(a.Value("detail")), "GEMINI_API_KEY is not set") {
		t.Fatalf("provider without key: %v", string(pyjson.Dumps(a)))
	}
	t.Setenv("GEMINI_API_KEY", "AIzaSyTestValueNotReal")
	a = auth("")
	if a.Value("method") != "api_key" || strings.Contains(string(pyjson.Dumps(a)), "AIzaSyTestValueNotReal") {
		t.Fatalf("api key: %v", string(pyjson.Dumps(a)))
	}
}

func TestAntigravityCLIModels(t *testing.T) {
	code := 0
	r := &geminiRunner{list: RunResult{ReturnCode: &code, Stdout: agyModels}}
	d, state := antigravityCLIModels("agy", r.List)
	if state != "ok" || d.err != "" || !d.fullList || len(d.models) != 4 {
		t.Fatalf("list: %+v %s", d, state)
	}
	if got := strings.Join(r.calls[0][1:], " "); got != "models" {
		t.Fatalf("argv %q", got)
	}
	if d.models[2].Value("id") != "gemini-3.8-flash-medium" || d.models[2].Value("label") != "Gemini 3.8 Flash (Medium)" {
		t.Fatalf("models: %v", d.models)
	}
	bad := 1
	d, state = antigravityCLIModels("agy", (&geminiRunner{list: RunResult{ReturnCode: &bad, Stdout: agySignIn}}).List)
	if state != "signin" || len(d.models) != 0 || d.err == "" {
		t.Fatalf("not signed in: %+v %s", d, state)
	}
	d, state = antigravityCLIModels("agy", (&geminiRunner{list: RunResult{Error: "timed out"}}).List)
	if state != "error" || d.err == "" {
		t.Fatalf("failed: %+v %s", d, state)
	}
}

func TestAntigravityProbe(t *testing.T) {
	home := agyHome(t)
	exe, _ := os.Executable()
	code := 0
	r := &geminiRunner{version: "1.5.20\n", list: RunResult{ReturnCode: &code, Stdout: agyModels}}
	c := &Catalog{Home: home, Runner: r, remote: map[string]discovery{}}
	preset := pyjson.NewObject("id", AntigravityID, "label", "Antigravity CLI", "command", []any{exe, "-p", "{prompt}"})
	// Signed in (no file: the keyring), so agy lists the account's models.
	got := c.probeOne(preset)
	if got.Value("status") != "ready" || got.Value("version") != "1.5.20" {
		t.Fatalf("installed: %v", string(pyjson.Dumps(got)))
	}
	caps := got.Value("capabilities").(*pyjson.Object)
	if strings.Join(stringsOf(caps.Value("efforts")), ",") != "low,medium,high,xhigh,max" ||
		!strings.Contains(string(pyjson.Dumps(caps)), "gemini-4-neon-high") {
		t.Fatalf("capabilities: %v", string(pyjson.Dumps(caps)))
	}
	// Not signed in: unauthenticated, the built-in families.
	bad := 1
	c2 := &Catalog{Home: home, Runner: &geminiRunner{version: "1.5.20", list: RunResult{ReturnCode: &bad, Stdout: agySignIn}},
		remote: map[string]discovery{}}
	got = c2.probeOne(preset)
	if got.Value("status") != "unauthenticated" {
		t.Fatalf("signed out: %v", string(pyjson.Dumps(got)))
	}
	if !strings.Contains(string(pyjson.Dumps(got.Value("capabilities"))), `"gemini-3.8-flash"`) {
		t.Fatalf("built-in models: %v", string(pyjson.Dumps(got.Value("capabilities"))))
	}
}

func TestAntigravityEffortSuffixes(t *testing.T) {
	for _, tc := range []struct {
		id   string
		want bool
	}{
		{"gemini-4-neon-high", true},
		{"gemini-3.8-flash-medium", true},
		{"Gemini-4-Neon-LOW", true},
		{"  gemini-3.1-pro-xhigh  ", true},
		{"gemini-3.1-pro-max", true},
		{"gemini-3.8-flash", false},
		{"gemini-4-neon", false},
	} {
		if got := AntigravityHasEffortSuffix(tc.id); got != tc.want {
			t.Errorf("AntigravityHasEffortSuffix(%q) = %v, want %v", tc.id, got, tc.want)
		}
	}
	preset := pyjson.NewObject("id", AntigravityID, "efforts", []string{})
	merged := mergeModels(preset, []discovery{
		result("cli:agy models", []*pyjson.Object{
			entry("gemini-4-neon-high", "detected", "cli", "Gemini 4 Neon (High)", nil, ""),
			entry("gemini-3.8-flash", "detected", "cli", "Gemini 3.8 Flash", nil, ""),
		}, "", "", "", true),
	}, nil, "", true)
	byID := map[string]*pyjson.Object{}
	for _, raw := range merged.Value("options").([]any) {
		obj := raw.(*pyjson.Object)
		byID[pyjson.Str(obj.Value("id"))] = obj
	}
	if !byID["gemini-4-neon-high"].Has("efforts") || len(stringsOf(byID["gemini-4-neon-high"].Value("efforts"))) != 0 {
		t.Fatalf("suffixed model should emit efforts: [], got %v", byID["gemini-4-neon-high"].Value("efforts"))
	}
	if got := strings.Join(stringsOf(byID["gemini-3.8-flash"].Value("efforts")), ","); got != "low,medium,high,xhigh,max" {
		t.Fatalf("unsuffixed model efforts = %q, want low,medium,high,xhigh,max", got)
	}
}

func TestAntigravityPreset(t *testing.T) {
	t.Setenv("ARK_TASK_ANTIGRAVITY_COMMAND", "")
	presets, err := DefaultPresets()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range presets {
		if p.Value("id") != AntigravityID {
			continue
		}
		if strings.Join(Command(p), " ") != "agy -p {prompt}" || p.Value("prompt_mode") != "arg" || p.Value("followup") != false {
			t.Fatalf("preset: %v", string(pyjson.Dumps(p)))
		}
		if strings.Join(stringsOf(p.Value("permission_modes")), ",") != "read_only,plan,full_access" {
			t.Fatalf("modes: %v", p.Value("permission_modes"))
		}
		return
	}
	t.Fatal("no antigravity preset")
}
