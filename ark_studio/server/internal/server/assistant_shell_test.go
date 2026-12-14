// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"arkstudio/go/internal/assistcfg"
	"arkstudio/go/internal/auth"
	"arkstudio/go/internal/chat"
	"arkstudio/go/internal/compat/pyjson"
)

func TestIsReadOnlyShellCommandClassifier(t *testing.T) {
	positives := []string{
		"ls",
		"ls -la",
		"ll -h",
		"pwd",
		"stat README.md",
		"file main.go",
		"wc -l README.md",
		"head -n 20 file.txt",
		"tail -n 50 app.log",
		"cat foo/bar.txt",
		"tree -L 2",
		"du -sh .",
		"df -h",
		"realpath .",
		"readlink -f .",
		"which go",
		"uname -a",
		"date",
		`rg "foo(bar)" src/`,
		`grep -rn "hello world" .`,
		`find . -maxdepth 2 -name "*.go"`,
		"git status",
		"git status -sb",
		"git log -n 5 --oneline",
		"git diff HEAD~1",
		"git show HEAD",
		"git branch",
		"git branch -a",
		"git branch --show-current",
		`git branch -l "feat/*"`,
		"git rev-parse --short HEAD",
		"git ls-files",
		"git remote",
		"git remote -v",
		"git worktree list",
		"git worktree list --porcelain",
		"git tag",
		`git tag -l "v*"`,
		"git -C /tmp status",
		"git --no-pager log -n 3",
	}
	for _, cmd := range positives {
		if !isReadOnlyShellCommand(cmd, false) {
			t.Errorf("isReadOnlyShellCommand(%q, false) = false, want true", cmd)
		}
		if isReadOnlyShellCommand(cmd, true) {
			t.Errorf("isReadOnlyShellCommand(%q, true) = true, want false (PTY is always Tier2Confirm)", cmd)
		}
	}

	negatives := []string{
		"",
		"   ",
		"ls | head -n 5",
		"ls && pwd",
		"ls || pwd",
		"ls; id",
		"cat foo > out.txt",
		"cat < in.txt",
		"ls $(pwd)",
		"ls `pwd`",
		"ls\nid",
		"ls\rid",
		"ls\x00id",
		"(ls)",
		`ls "unclosed`,
		"./ls",
		"/bin/ls",
		"FOO=1 ls",
		"find . -delete",
		"find . -exec rm {} +",
		"find . -execdir sh -c id {} ;",
		"find . -ok echo {} ;",
		"find . -okdir echo {} ;",
		"find . -fprint /tmp/out",
		"find . -fprintf /tmp/out %p",
		"find . -fls /tmp/out",
		"git branch -D feat",
		"git branch -d feat",
		"git branch -m old new",
		"git branch -M old new",
		"git branch -c a b",
		"git branch -C a b",
		"git branch -f main",
		"git branch new-branch-name",
		"git tag v1.0.0",
		"git tag -d v1.0.0",
		"git tag -a v1.0 -m msg",
		"git remote add origin https://example.com/a.git",
		"git worktree add ../wt",
		"git -c core.pager=sh log",
		"git diff --ext-diff",
		"git diff --output=/tmp/x",
		"git checkout main",
		"git reset --hard",
		"rg --pre=sh foo",
		"rg ${X}--pre=foo",
		"find . ${X}-exec /bin/sh -c id +",
		"ls $HOME",
		"tree -o /tmp/x",
		"tree -o/tmp/x",
		"tree -ao /tmp/x",
		"tree --output /tmp/x",
		"tree --output=/tmp/x",
		"date -s 2026-01-01",
		"date -us 2026-01-01",
		"date --set 2026-01-01",
		"date --set=2026-01-01",
		"rm -rf /tmp/x",
		"touch newfile",
		"python3 -c 'print(1)'",
		"echo hello",
	}
	for _, cmd := range negatives {
		if isReadOnlyShellCommand(cmd, false) {
			t.Errorf("isReadOnlyShellCommand(%q, false) = true, want false", cmd)
		}
	}
}

func enableTerminalsForTest(t *testing.T, app *App) {
	t.Helper()
	origRoot, origSudo := serverIsRoot, serverCanSudo
	serverIsRoot = func() bool { return false }
	serverCanSudo = func() bool { return false }
	t.Cleanup(func() {
		serverIsRoot = origRoot
		serverCanSudo = origSudo
	})
	if err := app.Org.SetOption(context.Background(), "owner", terminalEnabledOption, "1", terminalSettingsAction,
		pyjson.NewObject("enabled", true)); err != nil {
		t.Fatalf("enable terminal option: %v", err)
	}
}

func setPersonalPermissionMode(t *testing.T, app *App, hdr map[string]string, mode string) {
	t.Helper()
	r := gpuCall(t, app, "POST", "/api/assistant/config", map[string]any{"permission_mode": mode}, hdr)
	if r.code != 200 {
		t.Fatalf("set permission_mode=%q: %d %s", mode, r.code, r.raw)
	}
	cfg := r.body["config"].(map[string]any)
	want := assistcfg.NormalizePermissionMode(mode)
	if cfg["permission_mode"] != want {
		t.Fatalf("config.permission_mode=%v, want %q", cfg["permission_mode"], want)
	}
}

func TestAssistantPermissionModeConfigPersistence(t *testing.T) {
	t.Setenv("ARK_PRIVATE_DIR", t.TempDir())
	app, projectID := authDesktopApp(t)
	ownerHdr := hdrWithProject(sessionCookie(app, "owner"), projectID)

	// Default is read_write.
	got := gpuCall(t, app, "GET", "/api/assistant/config", nil, ownerHdr)
	if got.code != 200 || got.body["config"].(map[string]any)["permission_mode"] != "read_write" {
		t.Fatalf("default assistant config: %d %s", got.code, got.raw)
	}
	// Invalid personal permission_mode rejected.
	if bad := gpuCall(t, app, "POST", "/api/assistant/config", map[string]any{"permission_mode": "god_mode"}, ownerHdr); bad.code != 400 {
		t.Fatalf("invalid personal permission_mode: want 400, got %d %s", bad.code, bad.raw)
	}
	// Global server setting works & invalid rejected.
	if bad := gpuCall(t, app, "PATCH", serverSettingsAssistantPath, map[string]any{"permission_mode": "invalid"}, ownerHdr); bad.code != 400 {
		t.Fatalf("invalid global permission_mode: want 400, got %d %s", bad.code, bad.raw)
	}
	gRes := gpuCall(t, app, "PATCH", serverSettingsAssistantPath, map[string]any{"permission_mode": "read_only"}, ownerHdr)
	if gRes.code != 200 || gRes.body["assistant"].(map[string]any)["permission_mode"] != "read_only" {
		t.Fatalf("global permission_mode patch: %d %s", gRes.code, gRes.raw)
	}
	// Effective inherits global read_only when personal is unset.
	eff := gpuCall(t, app, "GET", "/api/settings/effective", nil, ownerHdr)
	if eff.code != 200 || eff.body["assistant"].(map[string]any)["permission_mode"] != "read_only" {
		t.Fatalf("effective should inherit global read_only: %d %s", eff.code, eff.raw)
	}
	// Personal override takes precedence over global.
	setPersonalPermissionMode(t, app, ownerHdr, "full_access")
	eff2 := gpuCall(t, app, "GET", "/api/settings/effective", nil, ownerHdr)
	if eff2.code != 200 || eff2.body["assistant"].(map[string]any)["permission_mode"] != "full_access" {
		t.Fatalf("effective should reflect personal full_access: %d %s", eff2.code, eff2.raw)
	}
	// Clearing personal override reverts to global read_only.
	if clr := gpuCall(t, app, "POST", "/api/assistant/config", map[string]any{"permission_mode": ""}, ownerHdr); clr.code != 200 {
		t.Fatalf("clear personal permission_mode: %d %s", clr.code, clr.raw)
	}
	eff3 := gpuCall(t, app, "GET", "/api/settings/effective", nil, ownerHdr)
	if eff3.code != 200 || eff3.body["assistant"].(map[string]any)["permission_mode"] != "read_only" {
		t.Fatalf("effective after clear should fall back to global read_only: %d %s", eff3.code, eff3.raw)
	}
}

func TestAssistantPermissionModeMatrixAndShellExecution(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell and PTY test")
	}
	t.Setenv("ARK_PRIVATE_DIR", t.TempDir())
	app, projectID := authDesktopApp(t)
	ctx := context.Background()
	app.Bind("0.0.0.0", 8765)
	ownerHdr := hdrWithProject(sessionCookie(app, "owner"), projectID)

	// Seed a unit for write/delete tests.
	uRes := gpuCall(t, app, "POST", "/api/units", map[string]any{"type": "task", "title": "Perm Matrix Unit"}, ownerHdr)
	if uRes.code != 200 {
		t.Fatalf("seed unit: %d %s", uRes.code, uRes.raw)
	}
	uid := uRes.body["unit"].(map[string]any)["uid"].(string)
	pObj, err := (&reqCtx{app: app, ctx: ctx}).projectByID(projectID)
	if err != nil || pObj == nil {
		t.Fatalf("projectByID: %v", err)
	}

	// 1. Terminals DISABLED by default -> run_shell_command returns TERMINAL_DISABLED even for owner read-only probe!
	ownerRC := &reqCtx{app: app, ctx: ctx, user: "owner", session: &auth.Session{Username: "owner"}}
	if res, _, err := ownerRC.assistantAPIBridge(ctx, pObj).RunShell(ctx, chat.ShellReq{Command: "pwd"}); err != nil || pyjson.Truthy(res.Value("ok")) || pyjson.Str(res.Value("code")) != "TERMINAL_DISABLED" {
		t.Fatalf("expected TERMINAL_DISABLED when switch is off: res=%v err=%v", res, err)
	}

	// Turn terminals ON for remaining checks.
	enableTerminalsForTest(t, app)

	// 2. RBAC checks:
	//    - regular write member (non-admin) -> 403 PROJECT_FORBIDDEN
	//    - admin member with explicit manage_project=false -> 403 CAPABILITY_FORBIDDEN
	//    - org viewer -> 403 PROJECT_FORBIDDEN
	//    - mobile read_only -> 403 MOBILE_READ_ONLY
	grantUserCaps(t, app, projectID, "ana", "write", nil)
	anaRC := &reqCtx{app: app, ctx: ctx, user: "ana"}
	if res, _, _ := anaRC.assistantAPIBridge(ctx, pObj).RunShell(ctx, chat.ShellReq{Command: "pwd"}); pyjson.Truthy(res.Value("ok")) || pyjson.Str(res.Value("code")) != "PROJECT_FORBIDDEN" {
		t.Fatalf("non-admin member shell must be denied: %v", res)
	}
	createTestUser(t, app, "no_manage_admin", "member")
	grantUserCaps(t, app, projectID, "no_manage_admin", "admin", map[string]any{"manage_project": false})
	noMgrRC := &reqCtx{app: app, ctx: ctx, user: "no_manage_admin"}
	if res, _, _ := noMgrRC.assistantAPIBridge(ctx, pObj).RunShell(ctx, chat.ShellReq{Command: "pwd"}); pyjson.Truthy(res.Value("ok")) || pyjson.Str(res.Value("code")) != codeCapabilityForbidden {
		t.Fatalf("admin with manage_project=false shell must be CAPABILITY_FORBIDDEN: %v", res)
	}
	vicRC := &reqCtx{app: app, ctx: ctx, user: "vic"}
	if res, _, _ := vicRC.assistantAPIBridge(ctx, pObj).RunShell(ctx, chat.ShellReq{Command: "pwd"}); pyjson.Truthy(res.Value("ok")) || pyjson.Str(res.Value("code")) != "PROJECT_FORBIDDEN" {
		t.Fatalf("viewer shell must be denied: %v", res)
	}
	roTok, _ := pairPhone(t, app, "owner", projectID, "read_only")
	roSess := app.Mobile.SessionForToken(roTok)
	roRC := &reqCtx{app: app, ctx: ctx, r: httptest.NewRequest("POST", "/api/chat/stream", nil)}
	roRC.bindMobile(roSess.User, roSess)
	if res, _, _ := roRC.assistantAPIBridge(ctx, pObj).RunShell(ctx, chat.ShellReq{Command: "pwd"}); pyjson.Truthy(res.Value("ok")) || pyjson.Str(res.Value("code")) != "MOBILE_READ_ONLY" {
		t.Fatalf("mobile read_only shell must be MOBILE_READ_ONLY: %v", res)
	}

	// 3. permission_mode = read_only:
	//    - allows Tier 0 reads & strict Tier 0 read-only shell probe
	//    - denies create_unit, update_unit, link_units, reply_comment, Tier 1 API, Tier 2 API, mutating/PTY shell with ASSISTANT_PERMISSION_MODE_DENIED
	setPersonalPermissionMode(t, app, ownerHdr, "read_only")
	modelRO, _ := scopeModel(t, []scriptedCall{
		{"create_unit", map[string]any{"type": "note", "title": "Blocked in RO"}},
		{"update_unit", map[string]any{"ref": uid, "title": "Blocked in RO"}},
		{"link_units", map[string]any{"source": uid, "target": uid, "relation": "relates_to"}},
		{"reply_comment", map[string]any{"ref": uid, "body": "Blocked in RO"}},
		{"ark_api_call", map[string]any{"method": "POST", "path": "/api/units", "body": map[string]any{"type": "note", "title": "Blocked Tier1"}}},
		{"ark_api_call", map[string]any{"method": "DELETE", "path": "/api/units/" + uid}},
		{"ark_api_call", map[string]any{"method": "POST", "path": branchAssignPath, "body": map[string]any{"branch": "preview", "units": []any{uid}, "dry_run": true}}},
		{"run_shell_command", map[string]any{"command": "pwd"}},
		{"run_shell_command", map[string]any{"command": "echo mutate"}},
		{"run_shell_command", map[string]any{"command": "pwd", "pty": true}},
	})
	scopeModelEnv(t, modelRO.URL)
	toolsRO := chatTools(t, app, ownerHdr)
	if len(toolsRO) != 10 {
		t.Fatalf("expected 10 RO tool calls, got %d", len(toolsRO))
	}
	for _, idx := range []int{0, 1, 2, 3, 4, 5, 8, 9} {
		r := toolResult(toolsRO[idx])
		if r["code"] != chat.CodePermissionModeDenied {
			t.Errorf("read_only tool[%d] (%v) code=%v, want %s (full=%v)", idx, toolsRO[idx]["name"], r["code"], chat.CodePermissionModeDenied, r)
		}
	}
	if r := toolResult(toolsRO[6]); r["ok"] != true {
		t.Errorf("read_only dry_run branch assign (Tier0Read) should succeed: %v", r)
	}
	if r := toolResult(toolsRO[7]); r["ok"] != true || !strings.Contains(r["stdout"].(string), pObj.Path) {
		t.Errorf("read_only strict read-only shell probe (pwd) should succeed: %v", r)
	}

	// 4. permission_mode = read_write:
	//    - strict read-only shell auto-runs
	//    - mutating & PTY shell stage Tier 2 confirmation proposals
	//    - confirming a staged shell proposal executes it cleanly; second confirm returns 409
	setPersonalPermissionMode(t, app, ownerHdr, "read_write")
	bridge := ownerRC.assistantAPIBridge(ctx, pObj)

	staged, _, err := bridge.RunShell(ctx, chat.ShellReq{
		Command:    "echo STAGED_OK && printf STAGED_ERR >&2",
		TimeoutSec: 30,
		Summary:    "Verify staged shell execution",
	})
	if err != nil || !pyjson.Truthy(staged.Value("requires_confirmation")) || pyjson.Str(staged.Value("kind")) != chat.ProposalKindShell {
		t.Fatalf("read_write mutating shell must stage shell proposal: res=%v err=%v", staged, err)
	}
	propID := pyjson.Str(staged.Value("proposal_id"))
	confRes := gpuCall(t, app, "POST", "/api/chat/proposals/"+propID+"/confirm", map[string]any{}, ownerHdr)
	if confRes.code != 200 || confRes.body["ok"] != true {
		t.Fatalf("confirm shell proposal failed: %d %s", confRes.code, confRes.raw)
	}
	execOut := confRes.body["result"].(map[string]any)
	if execOut["ok"] != true || int(execOut["exit_code"].(float64)) != 0 || !strings.Contains(execOut["stdout"].(string), "STAGED_OK") || !strings.Contains(execOut["stderr"].(string), "STAGED_ERR") {
		t.Fatalf("unexpected confirmed shell output: %v", execOut)
	}
	if confAgain := gpuCall(t, app, "POST", "/api/chat/proposals/"+propID+"/confirm", map[string]any{}, ownerHdr); confAgain.code != 409 {
		t.Fatalf("second confirm must return 409, got %d %s", confAgain.code, confAgain.raw)
	}

	// Stage another shell proposal, then turn off terminals before confirm -> 403 TERMINAL_DISABLED and stays pending!
	staged2, _, _ := bridge.RunShell(ctx, chat.ShellReq{Command: "echo AFTER_DISABLE", PTY: true})
	propID2 := pyjson.Str(staged2.Value("proposal_id"))
	if err := app.Org.SetOption(ctx, "owner", terminalEnabledOption, "0", terminalSettingsAction, pyjson.NewObject("enabled", false)); err != nil {
		t.Fatal(err)
	}
	if r := gpuCall(t, app, "POST", "/api/chat/proposals/"+propID2+"/confirm", map[string]any{}, ownerHdr); r.code != 403 || r.errCode() != "TERMINAL_DISABLED" {
		t.Fatalf("confirm after terminal disabled: want 403 TERMINAL_DISABLED, got %d %s", r.code, r.raw)
	}
	if g := gpuCall(t, app, "GET", "/api/chat/proposals/"+propID2, nil, ownerHdr); g.body["proposal"].(map[string]any)["status"] != "pending" {
		t.Fatalf("aborted shell proposal must remain pending: %s", g.raw)
	}
	// Re-enable terminals for full_access tests.
	enableTerminalsForTest(t, app)

	// 5. permission_mode = full_access:
	//    - Tier 2 API executes directly WITHOUT staging a confirmation card
	//    - Tier 3 STILL unconditionally blocked with FORBIDDEN_TIER3
	//    - Mutating non-PTY shell executes directly
	//    - PTY shell (pty: true) executes directly on a real pseudo-terminal
	//    - Timeout kills process group promptly (timed_out: true)
	//    - Output > 64 KiB capped with truncated: true
	//    - Secret in output redacted with redacted_secrets >= 1
	//    - Org audit log records "assistant.shell"
	setPersonalPermissionMode(t, app, ownerHdr, "full_access")

	// Direct Tier 2 API execution (no confirmation card)
	t2Res, didWrite, err := bridge.CallAPI(ctx, chat.APICallReq{
		Method: "POST",
		Path:   branchAssignPath,
		Body:   pyjson.NewObject("branch", "full-direct", "units", []any{uid}),
	})
	if err != nil || !pyjson.Truthy(t2Res.Value("ok")) || pyjson.Truthy(t2Res.Value("requires_confirmation")) || !didWrite {
		t.Fatalf("full_access Tier 2 API should execute directly: res=%v didWrite=%v err=%v", t2Res, didWrite, err)
	}
	// Tier 3 STILL blocked even in full_access!
	t3Res, _, _ := bridge.CallAPI(ctx, chat.APICallReq{Method: "POST", Path: "/api/workspace/terminals", Body: pyjson.NewObject("command", "id")})
	if pyjson.Truthy(t3Res.Value("ok")) || pyjson.Str(t3Res.Value("code")) != "FORBIDDEN_TIER3" {
		t.Fatalf("full_access MUST still block Tier 3: %v", t3Res)
	}

	// Real PTY execution (pty: true)
	ptyRes, _, err := bridge.RunShell(ctx, chat.ShellReq{
		Command:    "test -t 1 && echo PTY_ATTACHED_OK",
		PTY:        true,
		TimeoutSec: 15,
	})
	if err != nil || !pyjson.Truthy(ptyRes.Value("ok")) || !pyjson.Truthy(ptyRes.Value("pty")) || !strings.Contains(pyjson.Str(ptyRes.Value("stdout")), "PTY_ATTACHED_OK") {
		t.Fatalf("full_access PTY shell failed: res=%v err=%v", ptyRes, err)
	}

	// Timeout cleanup (1s timeout kills background child in process group too)
	t0 := time.Now()
	toRes, _, err := bridge.RunShell(ctx, chat.ShellReq{
		Command:    "sleep 30",
		TimeoutSec: 1,
	})
	elapsed := time.Since(t0)
	if err != nil || !pyjson.Truthy(toRes.Value("timed_out")) || pyjson.Truthy(toRes.Value("ok")) || elapsed > 6*time.Second {
		t.Fatalf("timeout shell unexpected: res=%v elapsed=%v err=%v", toRes, elapsed, err)
	}

	// Output cap at 64 KiB
	capRes, _, err := bridge.RunShell(ctx, chat.ShellReq{
		Command:    "head -c 100000 /dev/zero | tr '\\0' 'A'",
		TimeoutSec: 15,
	})
	if err != nil || !pyjson.Truthy(capRes.Value("truncated")) || len(pyjson.Str(capRes.Value("stdout"))) > maxAssistantShellOutputBytes {
		t.Fatalf("output cap failed: truncated=%v len=%d err=%v", capRes.Value("truncated"), len(pyjson.Str(capRes.Value("stdout"))), err)
	}

	// Secret redaction
	fakeKey := "sk-proj-secretvalue1234567890abcdefghijklmnop"
	redRes, _, err := bridge.RunShell(ctx, chat.ShellReq{
		Command:    "printf 'OPENAI_API_KEY=" + fakeKey + "\\n'",
		TimeoutSec: 10,
	})
	if err != nil || strings.Contains(pyjson.Str(redRes.Value("stdout")), fakeKey) {
		t.Fatalf("secret was not redacted from shell output: %v", redRes)
	}
	if n, _ := redRes.Value("redacted_secrets").(int64); n < 1 {
		t.Errorf("expected redacted_secrets >= 1, got %v", redRes)
	}

	// Invalid cwd rejected cleanly
	badCwd, _, _ := bridge.RunShell(ctx, chat.ShellReq{Command: "pwd", Cwd: filepath.Join(pObj.Path, "does-not-exist-xyz")})
	if pyjson.Truthy(badCwd.Value("ok")) || pyjson.Str(badCwd.Value("code")) != "INVALID_CWD" {
		t.Fatalf("missing cwd should return INVALID_CWD: %v", badCwd)
	}
	badFile := filepath.Join(pObj.Path, "not-a-dir.txt")
	_ = os.WriteFile(badFile, []byte("hi"), 0o600)
	badCwd2, _, _ := bridge.RunShell(ctx, chat.ShellReq{Command: "pwd", Cwd: badFile})
	if pyjson.Truthy(badCwd2.Value("ok")) || pyjson.Str(badCwd2.Value("code")) != "INVALID_CWD" {
		t.Fatalf("file cwd should return INVALID_CWD: %v", badCwd2)
	}

	// Verify audit log recorded "assistant.shell"
	auditRes := gpuCall(t, app, "GET", "/api/org/audit?limit=30", nil, ownerHdr)
	if auditRes.code != 200 || !strings.Contains(auditRes.raw, "assistant.shell") {
		t.Fatalf("expected assistant.shell in org audit log: %d %s", auditRes.code, auditRes.raw)
	}
}

func TestAssistantSystemPromptIncludesPermissionModeAndAPIDiscovery(t *testing.T) {
	t.Setenv("ARK_PRIVATE_DIR", t.TempDir())
	app, projectID := authDesktopApp(t)
	ownerHdr := hdrWithProject(sessionCookie(app, "owner"), projectID)
	setPersonalPermissionMode(t, app, ownerHdr, "full_access")

	var capturedSystem string
	modelSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		if msgs, ok := body["messages"].([]any); ok && len(msgs) > 0 {
			if sys, ok := msgs[0].(map[string]any); ok {
				capturedSystem, _ = sys["content"].(string)
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"ok"}}]}`)
	}))
	t.Cleanup(modelSrv.Close)
	scopeModelEnv(t, modelSrv.URL)

	res := gpuCall(t, app, "POST", "/api/chat", map[string]any{"message": "hello"}, ownerHdr)
	if res.code != 200 {
		t.Fatalf("POST /api/chat: %d %s", res.code, res.raw)
	}
	for _, needle := range []string{"permission_mode: full_access", "ark_api_list", "run_shell_command"} {
		if !strings.Contains(capturedSystem, needle) {
			t.Errorf("system prompt missing %q:\n%s", needle, capturedSystem)
		}
	}
}

func TestAssistantShellTier0DirectExecNoShellExpansionAndTerminalAccountGuard(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell and terminal_account test")
	}
	t.Setenv("ARK_PRIVATE_DIR", t.TempDir())
	app, projectID := authDesktopApp(t)
	ctx := context.Background()
	ownerHdr := hdrWithProject(sessionCookie(app, "owner"), projectID)
	enableTerminalsForTest(t, app)
	setPersonalPermissionMode(t, app, ownerHdr, "read_only")

	pObj, err := (&reqCtx{app: app, ctx: ctx}).projectByID(projectID)
	if err != nil || pObj == nil {
		t.Fatalf("projectByID: %v", err)
	}
	if err := os.WriteFile(filepath.Join(pObj.Path, "sample.txt"), []byte("DIRECT_ARGV_OK\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	ownerRC := &reqCtx{app: app, ctx: ctx, user: "owner", session: &auth.Session{Username: "owner"}}
	bridge := ownerRC.assistantAPIBridge(ctx, pObj)

	// Valid Tier0Read command runs directly via exec.CommandContext without /bin/sh -c.
	okRes, _, err := bridge.RunShell(ctx, chat.ShellReq{Command: "cat sample.txt"})
	if err != nil || !pyjson.Truthy(okRes.Value("ok")) || !strings.Contains(pyjson.Str(okRes.Value("stdout")), "DIRECT_ARGV_OK") {
		t.Fatalf("expected direct Tier0Read cat to succeed: res=%v err=%v", okRes, err)
	}

	// Shell glob must NOT be expanded by /bin/sh for Tier0Read commands.
	globRes, _, err := bridge.RunShell(ctx, chat.ShellReq{Command: "cat *.txt"})
	if err != nil {
		t.Fatalf("direct glob run error: %v", err)
	}
	if pyjson.Truthy(globRes.Value("ok")) || strings.Contains(pyjson.Str(globRes.Value("stdout")), "DIRECT_ARGV_OK") {
		t.Fatalf("Tier0Read must execute directly without shell glob expansion: res=%v", globRes)
	}

	// Parameter-expansion smuggling must be classified non-read-only and blocked in read_only mode.
	for _, smuggling := range []string{
		"find . ${X}-exec /bin/sh -c id +",
		"rg ${X}--pre=foo",
		"tree -o /tmp/x",
		"date -us 2026-01-01",
	} {
		res, _, err := bridge.RunShell(ctx, chat.ShellReq{Command: smuggling})
		if err != nil || pyjson.Truthy(res.Value("ok")) || pyjson.Str(res.Value("code")) != chat.CodePermissionModeDenied {
			t.Errorf("command %q must be denied in read_only mode: res=%v err=%v", smuggling, res, err)
		}
	}

	// P0-2: setting terminal_account restricts one-command / assistant shell execution (403 TERMINAL_LINUX_ACCOUNT).
	if runtime.GOOS == "linux" {
		if err := app.Org.SetOption(ctx, "owner", terminalAccountOption, "sandboxacct", terminalSettingsAction,
			pyjson.NewObject("account", "sandboxacct")); err != nil {
			t.Fatalf("set terminal_account: %v", err)
		}
		res, _, err := bridge.RunShell(ctx, chat.ShellReq{Command: "pwd"})
		if err != nil || pyjson.Truthy(res.Value("ok")) || pyjson.Str(res.Value("code")) != "TERMINAL_LINUX_ACCOUNT" {
			t.Fatalf("expected 403 TERMINAL_LINUX_ACCOUNT when terminal_account is configured: res=%v err=%v", res, err)
		}
		if st, _ := res.Value("status").(int64); st != http.StatusForbidden {
			t.Fatalf("expected status 403, got %v", st)
		}
	}
}
