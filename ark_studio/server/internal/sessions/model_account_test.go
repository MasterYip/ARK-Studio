// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/modelaccounts"
)

func TestWithAccountEnvAndArgs(t *testing.T) {
	env := []string{"PATH=/bin", "OPENAI_API_KEY=old", "HTTPS_PROXY=http://server.example:1", "CODEX_HOME=/srv/.codex"}
	l := &modelaccounts.Launch{Unset: []string{"OPENAI_API_KEY", "HTTPS_PROXY"},
		Env:  [][2]string{{"CODEX_HOME", "/acct"}, {"HTTPS_PROXY", "http://proxy.example:2"}},
		Args: []string{"-c", `model_provider="ark-x"`}}
	got := strings.Join(withAccountEnv(env, l), "|")
	if strings.Contains(got, "OPENAI_API_KEY") || strings.Contains(got, "/srv/.codex") || strings.Contains(got, "server.example") ||
		!strings.Contains(got, "CODEX_HOME=/acct") || !strings.Contains(got, "HTTPS_PROXY=http://proxy.example:2") ||
		!strings.Contains(got, "PATH=/bin") {
		t.Fatalf("env: %s", got)
	}
	if strings.Join(withAccountEnv(env, nil), "|") != strings.Join(env, "|") {
		t.Fatal("no account: unchanged")
	}
	argv := withAccountArgs([]string{"codex", "exec", "--json", "hi"}, "codex", l)
	if strings.Join(argv, " ") != `codex exec -c model_provider="ark-x" --json hi` {
		t.Fatalf("argv: %v", argv)
	}
	if got := withAccountArgs([]string{"claude", "-p"}, "claude", l); len(got) != 2 {
		t.Fatalf("claude takes no -c: %v", got)
	}
}

func TestStartAccountResolution(t *testing.T) {
	m := &Manager{}
	var asked []string
	h := &Hooks{
		ModelAccount: func(actor, platform, id string, isolated bool) (*modelaccounts.Launch, error) {
			asked = append(asked, platform+":"+id)
			if isolated {
				return nil, modelaccounts.ErrIsolated(modelaccounts.Account{Label: id})
			}
			if id == "ma_gone" {
				return nil, &modelaccounts.Error{Message: "gone", Status: 409, Code: "MODEL_ACCOUNT_NOT_FOUND"}
			}
			return &modelaccounts.Launch{ID: id, Label: "L-" + id}, nil
		},
		ModelAccountDefault: func(actor, platform string) string {
			if platform == "codex" {
				return "ma_default"
			}
			return ""
		},
	}
	l, err := m.startAccount(h, "ann", "codex", "")
	if err != nil || l == nil || l.ID != "ma_default" {
		t.Fatalf("project default: %+v %v", l, err)
	}
	if l, err := m.startAccount(h, "ann", "codex", AccountServer); err != nil || l != nil {
		t.Fatalf("server setup: %+v %v", l, err)
	}
	if l, err := m.startAccount(h, "ann", "claude", ""); err != nil || l != nil {
		t.Fatalf("no default: %+v %v", l, err)
	}
	if l, err := m.startAccount(h, "ann", "codex", "ma_x"); err != nil || l.ID != "ma_x" {
		t.Fatalf("chosen: %+v %v", l, err)
	}
	_, err = m.startAccount(h, "ann", "codex", "ma_gone")
	var se *Error
	if !errors.As(err, &se) || se.Code != "MODEL_ACCOUNT_NOT_FOUND" || se.Status != 409 {
		t.Fatalf("refusal becomes a session error: %v", err)
	}
	if _, err := m.startAccount(h, "ann", "echo", "ma_x"); err == nil {
		t.Fatal("echo has no accounts")
	}
	if l, err := m.startAccount(h, "ann", "echo", ""); err != nil || l != nil {
		t.Fatal("echo without an account")
	}
	// Isolated members: the hook refuses subscription accounts.
	h.LinuxAccount = func(string) (string, error) { return "ann", nil }
	if _, err := m.startAccount(h, "ann", "codex", "ma_x"); !errors.As(err, &se) || se.Code != "MODEL_ACCOUNT_ISOLATED" {
		t.Fatalf("isolated: %v", err)
	}
	if _, err := m.startAccount(nil, "ann", "codex", "ma_x"); err == nil {
		t.Fatal("no hooks: an account cannot be honoured")
	}
	if l, err := m.startAccount(nil, "ann", "codex", ""); l != nil || err != nil {
		t.Fatal("no hooks, no account")
	}
}

func TestQuotaExhaustedFlag(t *testing.T) {
	meta := pyjson.NewObject("turn_end", pyjson.NewObject("outcome", "error", "reason", "You've hit your usage limit."))
	if !quotaExhaustedLocked(meta, "idle") {
		t.Fatal("turn end")
	}
	meta = pyjson.NewObject("error", "429 Too Many Requests")
	if !quotaExhaustedLocked(meta, "errored") || quotaExhaustedLocked(meta, "done") {
		t.Fatal("error")
	}
	if quotaExhaustedLocked(pyjson.NewObject("error", "exit status 1"), "errored") {
		t.Fatal("plain failure")
	}
}

func TestAccountUsageFromLogs(t *testing.T) {
	root := t.TempDir()
	m := &Manager{sessions: map[string]*Session{}}
	add := func(id, account, log string) {
		dir := filepath.Join(root, id)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "stdout.jsonl"), []byte(log), 0o644); err != nil {
			t.Fatal(err)
		}
		s := &Session{ID: id, Folder: dir, m: m, Meta: pyjson.NewObject("model_account", account, "last_activity_at", "2026-11-30T0"+id[len(id)-1:]+":00:00Z")}
		m.sessions[id] = s
		m.order = append(m.order, id)
	}
	line := func(t, obj string) string {
		b := pyjson.Dumps(pyjson.NewObject("t", t, "line", obj))
		return string(b) + "\n"
	}
	add("s1", "ma_a", line("2026-11-30T01:00:00Z", `{"type":"turn.completed","usage":{"input_tokens":100,"cached_input_tokens":50,"output_tokens":20}}`)+
		line("2026-11-30T01:05:00Z", `{"type":"turn.completed","usage":{"input_tokens":10,"output_tokens":5}}`))
	add("s2", "ma_a", line("2026-11-30T02:00:00Z", `{"type":"result","subtype":"success","result":"ok","usage":{"input_tokens":7,"output_tokens":3}}`)+
		line("2026-11-30T02:00:01Z", `{"type":"result","parent_tool_use_id":"x","usage":{"input_tokens":1000,"output_tokens":1000}}`)+
		line("2026-11-30T02:00:02Z", `{"type":"rate_limit_event","rate_limit_info":{"status":"allowed","rateLimitType":"five_hour","utilization":0.5}}`))
	add("s3", "", line("2026-11-30T03:00:00Z", `{"type":"turn.completed","usage":{"input_tokens":999,"output_tokens":999}}`))
	got := m.AccountUsage()
	u := got["ma_a"]
	if len(got) != 1 || u == nil || u.Sessions != 2 || u.InputTokens != 117 || u.OutputTokens != 28 || u.Total != 145 ||
		u.LastUsed != "2026-11-30T02:00:00Z" {
		t.Fatalf("usage: %+v", u)
	}
	if u.RateLimits == nil || u.RateLimits.Value("source") != "claude" {
		t.Fatalf("limits: %+v", u.RateLimits)
	}
	// Cached by size: the same answer without reading again.
	if again := m.AccountUsage()["ma_a"]; again.Total != 145 {
		t.Fatal("cached")
	}
}

func TestSessionProblem(t *testing.T) {
	meta := pyjson.NewObject("error", "Gemini exited: This client is no longer supported for Gemini Code Assist for individuals.")
	if p := sessionProblemLocked(meta); p == nil || p.Code != modelaccounts.ProblemGoogleRetired {
		t.Fatalf("google retired: %+v", p)
	}
	meta = pyjson.NewObject("error", "", "turn_end", pyjson.NewObject("outcome", "error", "reason", "API key group platform is not gemini"))
	if p := sessionProblemLocked(meta); p == nil || p.Code != modelaccounts.ProblemRelayPlatform {
		t.Fatalf("relay: %+v", p)
	}
	if sessionProblemLocked(pyjson.NewObject("error", "exit 1")) != nil {
		t.Fatal("other errors")
	}
	if !accountPlatform("gemini") || !accountPlatform("opencode") || accountPlatform("echo") || accountPlatform("shell") {
		t.Fatal("platforms with accounts")
	}
}

func TestWithAccountEnvPreservesPersonalAPIKey(t *testing.T) {
	m := &Manager{}
	h := &Hooks{
		AgentConfig: func(actor string) (*pyjson.Object, error) {
			return pyjson.NewObject("presets", pyjson.NewObject("claude", pyjson.NewObject(
				"env", pyjson.NewObject("ANTHROPIC_API_KEY", "sk-personal-override"),
				"personal_env_keys", []any{"ANTHROPIC_API_KEY"},
			))), nil
		},
	}
	baseEnv := []string{"PATH=/bin", "ANTHROPIC_API_KEY=sk-personal-override", "ANTHROPIC_AUTH_TOKEN=srv-tok"}

	// Fallback (non-explicit) subscription account must NOT wipe user's personal ANTHROPIC_API_KEY,
	// while still unsetting unrelated server credentials like ANTHROPIC_AUTH_TOKEN.
	fallback := &modelaccounts.Launch{
		ID: "ma_srv", Scope: modelaccounts.ScopeServer, Subscription: true,
		Unset: []string{"ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN"},
		Env:   [][2]string{{"CLAUDE_CONFIG_DIR", "/srv/ma_srv"}},
	}
	sFallback := &Session{Meta: pyjson.NewObject("model_account", "ma_srv")}
	got := strings.Join(withAccountEnv(baseEnv, m.withPersonalPreserved(h, sFallback, "ana", "claude", fallback)), "|")
	if !strings.Contains(got, "ANTHROPIC_API_KEY=sk-personal-override") {
		t.Fatalf("fallback wiped personal API key: %s", got)
	}
	if strings.Contains(got, "ANTHROPIC_AUTH_TOKEN=srv-tok") {
		t.Fatalf("fallback kept unrelated server token: %s", got)
	}

	// Personal API-key account active: its own key wins cleanly and is never wiped.
	personalAcct := &modelaccounts.Launch{
		ID: "ma_per", Scope: modelaccounts.ScopePersonal, Method: modelaccounts.MethodAPIKey,
		Unset: []string{"ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN"},
		Env:   [][2]string{{"ANTHROPIC_API_KEY", "sk-personal-acct-key"}},
	}
	gotPersonal := strings.Join(withAccountEnv(baseEnv, m.withPersonalPreserved(h, sFallback, "ana", "claude", personalAcct)), "|")
	if !strings.Contains(gotPersonal, "ANTHROPIC_API_KEY=sk-personal-acct-key") || strings.Contains(gotPersonal, "sk-personal-override") {
		t.Fatalf("personal account key did not win cleanly: %s", gotPersonal)
	}

	// Explicit non-personal selection still unsets ANTHROPIC_API_KEY as requested.
	sExplicit := &Session{Meta: pyjson.NewObject("model_account", "ma_srv", "model_account_explicit", true)}
	gotExplicit := strings.Join(withAccountEnv(baseEnv, m.withPersonalPreserved(h, sExplicit, "ana", "claude", fallback)), "|")
	if strings.Contains(gotExplicit, "ANTHROPIC_API_KEY") {
		t.Fatalf("explicit server subscription should unset ANTHROPIC_API_KEY: %s", gotExplicit)
	}
}

func TestSessionPresetsUnionAndBoundary(t *testing.T) {
	m := &Manager{Presets: []*pyjson.Object{
		echoPreset("codex", "exec", "{prompt}"),
	}}
	h := &Hooks{
		AgentConfig: func(actor string) (*pyjson.Object, error) {
			return pyjson.NewObject("presets", pyjson.NewObject("codex", pyjson.NewObject(
				"enabled", false, "project_enabled", false, "personal_disabled", false, "disabled_by", "project",
			))), nil
		},
		ModelAccountOptions: func(actor, platform string) ([]any, string) {
			return []any{
				pyjson.NewObject("id", "ma_proj", "scope", modelaccounts.ScopeProject, "ready", true),
				pyjson.NewObject("id", "ma_srv", "scope", modelaccounts.ScopeServer, "ready", true),
				pyjson.NewObject("id", "ma_pers", "scope", modelaccounts.ScopePersonal, "ready", true),
			}, "ma_proj"
		},
		ModelAccount: func(actor, platform, id string, isolated bool) (*modelaccounts.Launch, error) {
			if id == "ma_pers" {
				return &modelaccounts.Launch{ID: "ma_pers", Scope: modelaccounts.ScopePersonal}, nil
			}
			return &modelaccounts.Launch{ID: id, Scope: modelaccounts.ScopeProject}, nil
		},
	}
	presets := m.PresetsPublic(h, "ana")
	if len(presets) != 1 {
		t.Fatalf("expected 1 preset, got %d", len(presets))
	}
	p := presets[0]
	if !pyjson.Truthy(p.Value("available")) || pyjson.Truthy(p.Value("project_enabled")) ||
		!pyjson.Truthy(p.Value("personal_available")) || p.Value("availability_source") != "personal" {
		t.Fatalf("unexpected preset union flags: %s", pyjson.Dumps(p))
	}
	if pyjson.Truthy(p.Value("account_server_allowed")) || p.Value("default_account") != "ma_pers" {
		t.Fatalf("unexpected account default/server_allowed: %s", pyjson.Dumps(p))
	}
	opts, _ := p.Value("account_options").([]any)
	if len(opts) != 1 || opts[0].(*pyjson.Object).Value("id") != "ma_pers" {
		t.Fatalf("non-personal account leaked: %s", pyjson.Dumps(p))
	}
	// Launch enforcement in startAccount: empty/server/project rejected; personal accepted.
	var se *Error
	for _, bad := range []string{"", AccountServer, "ma_proj"} {
		if _, err := m.startAccount(h, "ana", "codex", bad); !errors.As(err, &se) || se.Status != 403 {
			t.Fatalf("startAccount(%q): got %v, want 403", bad, err)
		}
	}
	if l, err := m.startAccount(h, "ana", "codex", "ma_pers"); err != nil || l == nil || l.ID != "ma_pers" {
		t.Fatalf("startAccount(ma_pers): got %+v %v", l, err)
	}
}

func TestSpawnAccountEnforcesPersonalDisabledAndProjectDisabledPolicy(t *testing.T) {
	m := &Manager{}
	personalDisabled := false
	projectEnabled := false
	h := &Hooks{
		AgentConfig: func(actor string) (*pyjson.Object, error) {
			return pyjson.NewObject("presets", pyjson.NewObject("codex", pyjson.NewObject(
				"project_enabled", projectEnabled,
				"personal_disabled", personalDisabled,
			))), nil
		},
		ModelAccount: func(actor, platform, id string, isolated bool) (*modelaccounts.Launch, error) {
			if id == "ma_pers" {
				return &modelaccounts.Launch{ID: id, Scope: modelaccounts.ScopePersonal}, nil
			}
			return &modelaccounts.Launch{ID: id, Scope: modelaccounts.ScopeProject}, nil
		},
	}

	var se *Error
	// 1. Project disabled: empty (server) model_account -> 403 MODEL_ACCOUNT_PERSONAL_REQUIRED.
	sEmpty := &Session{Meta: pyjson.NewObject("model_account", "")}
	if _, err := m.spawnAccount(h, sEmpty, "ana", "codex"); !errors.As(err, &se) || se.Status != 403 || se.Code != "MODEL_ACCOUNT_PERSONAL_REQUIRED" {
		t.Fatalf("spawnAccount(empty, project disabled): got %v, want 403 MODEL_ACCOUNT_PERSONAL_REQUIRED", err)
	}
	// 2. Project disabled: project-scoped model_account -> 403 MODEL_ACCOUNT_PERSONAL_REQUIRED.
	sProj := &Session{Meta: pyjson.NewObject("model_account", "ma_proj")}
	if _, err := m.spawnAccount(h, sProj, "ana", "codex"); !errors.As(err, &se) || se.Status != 403 || se.Code != "MODEL_ACCOUNT_PERSONAL_REQUIRED" {
		t.Fatalf("spawnAccount(ma_proj, project disabled): got %v, want 403 MODEL_ACCOUNT_PERSONAL_REQUIRED", err)
	}
	// 3. Project disabled: personal-scoped model_account -> allowed!
	sPers := &Session{Meta: pyjson.NewObject("model_account", "ma_pers")}
	if l, err := m.spawnAccount(h, sPers, "ana", "codex"); err != nil || l == nil || l.ID != "ma_pers" {
		t.Fatalf("spawnAccount(ma_pers, project disabled): got %+v %v", l, err)
	}
	// 4. Personal disabled: even personal-scoped model_account -> 403 AGENT_DISABLED_PERSONAL.
	personalDisabled = true
	if _, err := m.spawnAccount(h, sPers, "ana", "codex"); !errors.As(err, &se) || se.Status != 403 || se.Code != "AGENT_DISABLED_PERSONAL" {
		t.Fatalf("spawnAccount(ma_pers, personal disabled): got %v, want 403 AGENT_DISABLED_PERSONAL", err)
	}
}
