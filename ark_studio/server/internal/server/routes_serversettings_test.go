package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Settings › Server: the global Assistant layer and the server environment,
// read-only, for organization admins and owners; never a key.
func TestServerSettings(t *testing.T) {
	private := t.TempDir()
	t.Setenv("ARK_PRIVATE_DIR", private)
	t.Setenv("DEEPSEEK_API_KEY", "sk-test-global-key-1234")
	t.Setenv("DEEPSEEK_MODEL", "")
	t.Setenv("OPENAI_API_KEY", "sk-openai-test")
	t.Setenv("ARK_PROJECT_ASSISTANT_KEY_ENVS", "")
	if err := os.WriteFile(filepath.Join(private, "assistant.json"), []byte(`{"model": "file-model"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	app, _ := authDesktopApp(t)
	r := gpuCall(t, app, "GET", serverSettingsPath, nil, sessionCookie(app, "owner"))
	if r.code != 200 {
		t.Fatalf("owner: %d %s", r.code, r.raw)
	}
	if strings.Contains(r.raw, "sk-test-global-key") || strings.Contains(r.raw, "sk-openai-test") || strings.Contains(r.raw, `"api_key"`) {
		t.Fatalf("a key leaked: %s", r.raw)
	}
	a, _ := r.body["assistant"].(map[string]any)
	src, _ := a["sources"].(map[string]any)
	if a["model"] != "file-model" || src["model"] != "file" || src["base_url"] != "default" ||
		a["has_key"] != true || a["key_source"] != "env" || a["key_env"] != "DEEPSEEK_API_KEY" || a["file_present"] != true {
		t.Fatalf("assistant layer: %+v", a)
	}
	env, _ := r.body["environment"].(map[string]any)
	if env["mode"] != "server" || env["private_dir"] != private {
		t.Fatalf("environment: %+v", env)
	}
	set := map[string]bool{}
	for _, item := range env["key_envs"].([]any) {
		m := item.(map[string]any)
		set[m["name"].(string)] = m["set"] == true
	}
	if !set["OPENAI_API_KEY"] || set["GEMINI_API_KEY"] {
		t.Fatalf("key envs: %+v", set)
	}
	// Members, project admins included, are refused.
	if r := gpuCall(t, app, "GET", serverSettingsPath, nil, sessionCookie(app, "ana")); r.code != 403 {
		t.Fatalf("member: %d %s", r.code, r.raw)
	}
}
