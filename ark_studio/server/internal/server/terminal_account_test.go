// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"arkstudio/go/internal/linuxacct"
	"arkstudio/go/internal/workspace"
)

// Tests never depend on whether the account running them can use sudo.
func init() { serverCanSudo = func() bool { return false } }

func stubVar[T any](t *testing.T, p *T, v T) {
	old := *p
	*p = v
	t.Cleanup(func() { *p = old })
}

// ownAccounts makes bob and carol linkable on any host; everything else
// goes through the real checks (root and system accounts are refused).
func ownAccounts(t *testing.T) {
	stubVar(t, &ownAccountsPossible, func() bool { return true })
	stubVar(t, &validateOwnAccount, func(account string) (*linuxacct.Info, error) {
		if account == "bob" || account == "carol" {
			return &linuxacct.Info{Account: account, UID: 1500, Home: "/home/" + account}, nil
		}
		return linuxacct.ValidateOwn(account)
	})
}

func linkAccount(t *testing.T, app *App, team, user, account string) gpuReply {
	t.Helper()
	return gpuCall(t, app, "POST", terminalAccountPath, map[string]any{"account": account}, as(app, user, team))
}

func linkState(t *testing.T, r gpuReply) map[string]any {
	t.Helper()
	if r.code != 200 {
		t.Fatalf("link: %d %s", r.code, r.raw)
	}
	return r.body["terminal_account"].(map[string]any)
}

func TestAttemptLimiter(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	l := attemptLimiter{now: func() time.Time { return now }}
	for range 4 {
		l.add(signInWindow, "member:ana", "account:bob")
	}
	if l.wait(5, signInWindow, "member:ana") != 0 {
		t.Fatal("blocked after 4 failures")
	}
	l.add(signInWindow, "member:ana", "account:bob")
	if d := l.wait(5, signInWindow, "member:ana"); d != signInWindow {
		t.Fatalf("wait %v", d)
	}
	// Another member trying the same account is blocked too.
	if l.wait(5, signInWindow, "member:vic", "account:bob") == 0 {
		t.Fatal("the account key did not block")
	}
	now = now.Add(10 * time.Minute)
	if d := l.wait(5, signInWindow, "member:ana"); d != 5*time.Minute {
		t.Fatalf("wait after 10 min %v", d)
	}
	now = now.Add(5 * time.Minute)
	if l.wait(5, signInWindow, "member:ana") != 0 {
		t.Fatal("still blocked after the window")
	}
	l.add(signInWindow, "member:ana")
	l.reset("member:ana")
	if len(l.events["member:ana"]) != 0 {
		t.Fatal("reset kept events")
	}
}

func TestTerminalAccountLinking(t *testing.T) {
	app, team := adminApp(t)
	ctx := context.Background()

	// Off Linux there is nothing to link.
	stubVar(t, &ownAccountsPossible, func() bool { return false })
	if r := linkAccount(t, app, team, "ana", "bob"); r.code != 400 || r.errCode() != "TERMINAL_ACCOUNT_UNSUPPORTED" {
		t.Fatalf("off Linux: %d %s", r.code, r.raw)
	}
	ownAccounts(t)

	r := gpuCall(t, app, "GET", terminalAccountPath, nil, as(app, "ana", team))
	if got := linkState(t, r); got["account"] != "" || got["supported"] != true {
		t.Fatalf("empty: %v", got)
	}
	for _, bad := range []string{"root", "daemon", "nobody", "Bob", "-x"} {
		if r := linkAccount(t, app, team, "ana", bad); r.code != 400 {
			t.Fatalf("%q linked: %d %s", bad, r.code, r.raw)
		}
	}
	if got := linkState(t, linkAccount(t, app, team, "ana", "bob")); got["account"] != "bob" || got["status"] != "linked" {
		t.Fatalf("ana: %v", got)
	}
	// bob is ana's: vic's claim waits for an admin.
	if got := linkState(t, linkAccount(t, app, team, "vic", "bob")); got["status"] != "pending" {
		t.Fatalf("vic: %v", got)
	}
	// An isolation account assigned to someone else is claimed too.
	ownerID, _ := app.Org.UserIDFor(ctx, "owner")
	if err := app.Org.DB.Exec("INSERT INTO linux_accounts(user_id,account,assigned_by,created_at) VALUES('" + ownerID +
		"','carol','','2026-11-30T00:00:00+00:00')"); err != nil {
		t.Fatal(err)
	}
	if got := linkState(t, linkAccount(t, app, team, "ana", "carol")); got["status"] != "pending" {
		t.Fatalf("ana carol: %v", got)
	}
	if got := linkState(t, linkAccount(t, app, team, "ana", "bob")); got["status"] != "linked" {
		t.Fatalf("ana back to bob: %v", got)
	}

	// The admin view lists links; only organization admins decide.
	if r := gpuCall(t, app, "POST", terminalSettingsPath, map[string]any{"link": map[string]any{"username": "vic", "approve": true}},
		sessionCookie(app, "ana")); r.code != 403 {
		t.Fatalf("ana approved: %d %s", r.code, r.raw)
	}
	got := setTerminals(t, app, map[string]any{})
	links := got["links"].([]any)
	if len(links) != 2 {
		t.Fatalf("links %v", links)
	}
	vic := links[1].(map[string]any)
	if vic["username"] != "vic" || vic["status"] != "pending" || len(vic["claimed_by"].([]any)) != 1 {
		t.Fatalf("vic's link %v", vic)
	}
	got = setTerminals(t, app, map[string]any{"link": map[string]any{"username": "vic", "account": "bob", "approve": true}})
	if got["links"].([]any)[1].(map[string]any)["status"] != "linked" {
		t.Fatalf("approved: %v", got["links"])
	}
	setTerminals(t, app, map[string]any{"link": map[string]any{"username": "vic", "approve": false}})
	if l, _ := app.Org.TerminalLinkFor(ctx, "vic"); l.Account != "" {
		t.Fatalf("removed link still there: %+v", l)
	}

	// Unlink; agent tokens cannot touch it.
	if got := linkState(t, linkAccount(t, app, team, "ana", "")); got["account"] != "" {
		t.Fatalf("unlink: %v", got)
	}
	tok := map[string]string{"X-ARK-Token": app.AgentToken(), "X-ARK-Project": team}
	if r := gpuCall(t, app, "POST", terminalAccountPath, map[string]any{"account": "bob"}, tok); r.code < 400 {
		t.Fatalf("agent token: %d %s", r.code, r.raw)
	}

	var actions []string
	for _, row := range orgRows(t, app, "SELECT action, detail_json FROM audit WHERE action LIKE '%terminal_account%' ORDER BY rowid") {
		actions = append(actions, row.Str("action"))
		if strings.Contains(strings.ToLower(row.Str("detail_json")), "password") {
			t.Fatalf("audit mentions a password: %s", row.Str("detail_json"))
		}
	}
	want := "personal.terminal_account.link personal.terminal_account.link personal.terminal_account.link " +
		"personal.terminal_account.link org.terminal_account.approve org.terminal_account.remove personal.terminal_account.unlink"
	if strings.Join(actions, " ") != want {
		t.Fatalf("audit %v", actions)
	}

	// Ten changes an hour.
	for i := 0; ; i++ {
		r := linkAccount(t, app, team, "owner", "")
		if r.code == 429 {
			if i != linkMaxChanges || r.errCode() != "TERMINAL_ACCOUNT_RATE_LIMITED" {
				t.Fatalf("limited after %d: %s", i, r.raw)
			}
			break
		}
		if i > linkMaxChanges {
			t.Fatal("link changes are not limited")
		}
	}
}

// A server account that can use sudo without a password is as good as
// root: only the organization owner gets a shell or a command as it.
func TestTerminalServerAccountPrivileged(t *testing.T) {
	stubVar(t, &serverCanSudo, func() bool { return true })
	app, team := adminApp(t)
	setIsolation(t, app, map[string]any{"enforced": false})
	setTerminals(t, app, map[string]any{"enabled": true})
	ana := as(app, "ana", team)
	if r := gpuCall(t, app, "POST", shellsPath, map[string]any{}, ana); r.code != 403 || r.errCode() != "TERMINAL_SERVER_PRIVILEGED" {
		t.Fatalf("ana's shell: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", "/api/workspace/terminals", map[string]any{"command": "id"}, ana); r.code != 403 ||
		r.errCode() != "TERMINAL_SERVER_PRIVILEGED" {
		t.Fatalf("ana's command: %d %s", r.code, r.raw)
	}
	if n := len(app.Shells.List(team, "ana").Value("terminals").([]any)); n != 0 {
		t.Fatalf("%d terminals started", n)
	}
	if got := setTerminals(t, app, map[string]any{}); got["server_can_sudo"] != true {
		t.Fatalf("settings %v", got)
	}
	// The owner may.
	shellsSupported(t)
	body := map[string]any{}
	if runtime.GOOS == "windows" {
		body["shell"] = "powershell"
	}
	r := gpuCall(t, app, "POST", shellsPath, body, as(app, "owner", team))
	if r.code != 200 {
		t.Fatalf("owner's shell: %d %s", r.code, r.raw)
	}
	s := app.Shells.Lookup(r.body["terminal"].(map[string]any)["id"].(string))
	app.Shells.Kill(s, "test")
	<-s.Done()
}

// Five failed sign-ins pause them, per member and per account; nothing
// starts while paused.
func TestOwnAccountSignInLocked(t *testing.T) {
	ownAccounts(t)
	stubVar(t, &lookupSignInTools, func(bool) (linuxacct.SignInTools, error) {
		return linuxacct.SignInTools{Su: "/nonexistent/su"}, nil
	})
	app, team := adminApp(t)
	setTerminals(t, app, map[string]any{"enabled": true})
	linkState(t, linkAccount(t, app, team, "ana", "bob"))
	for range signInMaxFailures {
		app.signIns.failures.add(signInWindow, signInKeys("ana", "bob")...)
	}
	r := gpuCall(t, app, "POST", shellsPath, map[string]any{}, as(app, "ana", team))
	if r.code != 429 || r.errCode() != "TERMINAL_SIGNIN_LOCKED" {
		t.Fatalf("locked: %d %s", r.code, r.raw)
	}
	if got := linkState(t, gpuCall(t, app, "GET", terminalAccountPath, nil, as(app, "ana", team))); got["locked_seconds"].(float64) <= 0 {
		t.Fatalf("lock not shown: %v", got)
	}
	if n := len(app.Shells.List(team, "ana").Value("terminals").([]any)); n != 0 {
		t.Fatalf("%d terminals started", n)
	}
}

// fakeSuScript stands in for su(1): the password is "open-sesame".
func fakeSuScript(t *testing.T) string {
	t.Helper()
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("sign-in terminals are for Linux servers")
	}
	path := filepath.Join(t.TempDir(), "su")
	script := "#!/bin/sh\nprintf 'Password: '\nstty -echo 2>/dev/null\nIFS= read -r pw\nstty echo 2>/dev/null\necho\n" +
		"[ \"$pw\" = open-sesame ] || { echo 'su: Authentication failure'; exit 1; }\nexec /bin/sh -c \"$3\"\n"
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func waitShell(t *testing.T, s *workspace.Shell, want string) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for {
		data, _, _ := s.ReadFrom(0, workspace.ShellScrollback)
		if strings.Contains(string(data), want) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("no %q in %q", want, data)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// The own account comes first, even under isolation without an assigned
// account; the terminal waits for the password, a wrong one ends it and
// is audited and counted, the right one opens the shell.
func TestOwnAccountTerminal(t *testing.T) {
	su := fakeSuScript(t)
	ownAccounts(t)
	stubVar(t, &lookupSignInTools, func(bool) (linuxacct.SignInTools, error) { return linuxacct.SignInTools{Su: su}, nil })
	app, team := adminApp(t)
	setIsolation(t, app, map[string]any{"enforced": true})
	setTerminals(t, app, map[string]any{"enabled": true})
	ana := as(app, "ana", team)
	if r := gpuCall(t, app, "POST", shellsPath, map[string]any{}, ana); r.code != 403 || r.errCode() != codeLinuxRequired {
		t.Fatalf("before linking: %d %s", r.code, r.raw)
	}
	linkState(t, linkAccount(t, app, team, "ana", "bob"))

	open := func() *workspace.Shell {
		t.Helper()
		r := gpuCall(t, app, "POST", shellsPath, map[string]any{}, ana)
		if r.code != 200 {
			t.Fatalf("open: %d %s", r.code, r.raw)
		}
		term := r.body["terminal"].(map[string]any)
		if term["account"] != "bob" || term["signin"] != "pending" {
			t.Fatalf("terminal %v", term)
		}
		s := app.Shells.Lookup(term["id"].(string))
		t.Cleanup(func() { app.Shells.Kill(s, "test"); <-s.Done() })
		return s
	}

	s := open()
	// One sign-in at a time.
	if r := gpuCall(t, app, "POST", shellsPath, map[string]any{}, ana); r.code != 409 || r.errCode() != "TERMINAL_SIGNIN_PENDING" {
		t.Fatalf("second sign-in: %d %s", r.code, r.raw)
	}
	waitShell(t, s, "Password:")
	s.Write([]byte("wrong\r"))
	select {
	case <-s.Done():
	case <-time.After(20 * time.Second):
		t.Fatal("a failed sign-in kept the terminal open")
	}
	waitAudit(t, app, "terminal.signin_failed")
	if d := app.signIns.failures.wait(1, signInWindow, "account:bob"); d == 0 {
		t.Fatal("the failure was not counted")
	}

	s = open()
	waitShell(t, s, "Password:")
	s.Write([]byte("open-sesame\r"))
	s.Write([]byte("echo SIGNED_$((20+22))\r"))
	waitShell(t, s, "SIGNED_42")
	waitAudit(t, app, "terminal.signin ")
	rows := strings.Join(auditRows(t, app), "\n")
	if !strings.Contains(rows, `"linux": "own"`) || strings.Contains(rows, "open-sesame") || strings.Contains(rows, "wrong") {
		t.Fatalf("audit:\n%s", rows)
	}
}

func TestProbePasswordlessSudo(t *testing.T) {
	if runtime.GOOS == "windows" {
		if probePasswordlessSudo() {
			t.Fatal("sudo on Windows")
		}
		return
	}
	dir := t.TempDir()
	for code, want := range map[string]bool{"0": true, "1": false} {
		path := filepath.Join(dir, "sudo"+code)
		if err := os.WriteFile(path, []byte("#!/bin/sh\n[ \"$1\" = -n ] && [ \"$2\" = true ] || exit 9\nexit "+code+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("ARK_SUDO_BINARY", path)
		if got := probePasswordlessSudo(); got != want {
			t.Fatalf("exit %s: %v", code, got)
		}
	}
}
