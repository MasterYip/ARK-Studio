// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"arkstudio/go/internal/auth"
	"arkstudio/go/internal/compat/pyjson"
)

const raPassword = "Correct-Horse-42"

type raReply struct {
	code    int
	body    map[string]any
	raw     string
	cookies []string
}

func (r raReply) errCode() string {
	e, _ := r.body["error"].(map[string]any)
	s, _ := e["code"].(string)
	return s
}

func (r raReply) cookie(name string) string {
	for _, c := range r.cookies {
		if strings.HasPrefix(c, name+"=") {
			return c
		}
	}
	return ""
}

func raDo(t *testing.T, h http.Handler, r *http.Request) raReply {
	t.Helper()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	out := raReply{code: w.Code, raw: w.Body.String(), cookies: w.Result().Header.Values("Set-Cookie")}
	_ = json.Unmarshal(w.Body.Bytes(), &out.body)
	return out
}

func raRequest(method, target string, body any, headers map[string]string) *http.Request {
	var data []byte
	if body != nil {
		data, _ = json.Marshal(body)
	}
	r := httptest.NewRequest(method, target, bytes.NewReader(data))
	if body != nil {
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Content-Length", strconv.Itoa(len(data)))
	}
	for k, v := range headers {
		r.Header.Set(k, v)
	}
	return r
}

// raLocal is a request of this computer's own window (loopback, same origin).
func raLocal(t *testing.T, app *App, method, target string, body any, headers map[string]string) raReply {
	t.Helper()
	r := raRequest(method, target, body, headers)
	r.Host = "127.0.0.1:8765"
	r.RemoteAddr = "127.0.0.1:50000"
	if body != nil {
		r.Header.Set("Origin", "http://127.0.0.1:8765")
	}
	return raDo(t, app, r)
}

// raRemote is a request through the Cloudflare Tunnel from address ip.
func raRemote(t *testing.T, app *App, method, target, ip string, body []byte, headers map[string]string) raReply {
	t.Helper()
	r := httptest.NewRequest(method, target, bytes.NewReader(body))
	r.Host = testTunnelHost
	r.RemoteAddr = "127.0.0.1:50123"
	r.Header.Set("Cf-Connecting-Ip", ip)
	r.Header.Set("Cf-Ray", "8f00000000000000-HKG")
	if body != nil {
		r.Header.Set("Content-Length", strconv.Itoa(len(body)))
	}
	for k, v := range headers {
		r.Header.Set(k, v)
	}
	return raDo(t, app.TunnelHandler(), r)
}

func raEnable(t *testing.T, app *App, username, password string) raReply {
	t.Helper()
	r := raLocal(t, app, "POST", remoteAccessPath, map[string]any{"action": "enable_accounts",
		"username": username, "password": password}, map[string]string{"Sec-Fetch-Site": "same-origin"})
	if r.code != 200 {
		t.Fatalf("enable accounts: %d %s", r.code, r.raw)
	}
	return r
}

// raLogin signs in through the tunnel and returns the session cookie value.
func raLogin(t *testing.T, app *App, ip, username, password string) raReply {
	t.Helper()
	form := url.Values{"username": {username}, "password": {password}, "csrf": {app.Auth().LoginCSRF()}, "next": {"/"}}
	return raRemote(t, app, "POST", "/login", ip, []byte(form.Encode()), map[string]string{
		"Content-Type": "application/x-www-form-urlencoded", "Origin": "https://" + testTunnelHost})
}

func cookieValue(setCookie string) string {
	v := strings.SplitN(setCookie, ";", 2)[0]
	return v[strings.Index(v, "=")+1:]
}

func TestRemoteAccessAccountsRequireSignInRemotely(t *testing.T) {
	app := tunnelTestApp(t)
	st := raLocal(t, app, "GET", remoteAccessPath, nil, nil)
	if st.code != 200 || st.body["available"] != true {
		t.Fatalf("status: %d %s", st.code, st.raw)
	}
	if acc := st.body["accounts"].(map[string]any); acc["enabled"] != false {
		t.Fatalf("accounts on before enabling: %v", acc)
	}
	// Starting remote access needs the account first.
	if r := raLocal(t, app, "POST", remoteAccessPath, map[string]any{"action": "start"}, nil); r.code != 409 || r.errCode() != "ACCOUNT_REQUIRED" {
		t.Fatalf("start without account: %d %s", r.code, r.raw)
	}
	for pw, code := range map[string]string{"short1A!": "PASSWORD_TOO_SHORT", "lowercasewords": "PASSWORD_WEAK",
		"aaaaaaaaaaaaaaaa": "PASSWORD_REPETITIVE", "Alice-2026-secret": "PASSWORD_HAS_USERNAME", "MyPassword-2026!": "PASSWORD_COMMON"} {
		r := raLocal(t, app, "POST", remoteAccessPath, map[string]any{"action": "enable_accounts", "username": "alice", "password": pw}, nil)
		if r.code != 400 || r.errCode() != code {
			t.Fatalf("password %q: %d %s", pw, r.code, r.raw)
		}
	}
	if app.Auth() != nil {
		t.Fatal("a rejected password switched accounts on")
	}
	on := raEnable(t, app, "alice", raPassword)
	if acc := on.body["accounts"].(map[string]any); acc["enabled"] != true || acc["owner"] != "alice" {
		t.Fatalf("accounts after enabling: %v", acc)
	}
	// The window that turned it on is signed in as the owner (plain http).
	local := on.cookie(auth.CookieName)
	if local == "" || strings.Contains(local, "Secure") {
		t.Fatalf("local session cookie: %q", local)
	}
	if app.Auth() == nil || !app.personalOn() {
		t.Fatal("account mode is off")
	}
	if role, ok, _ := app.Org.RoleFor(context.Background(), "alice"); !ok || role != "owner" {
		t.Fatalf("alice role %q", role)
	}

	// The computer's window: signed in with its cookie, or as a browser
	// page without one; agent CLIs and scripts act as the owner.
	sess := raLocal(t, app, "GET", "/api/auth/session", nil, map[string]string{"Cookie": auth.CookieName + "=" + cookieValue(local)})
	if sess.body["authenticated"] != true || sess.body["user"] != "alice" || sess.body["local"] != false {
		t.Fatalf("local session: %s", sess.raw)
	}
	page := raLocal(t, app, "GET", "/api/auth/session", nil, map[string]string{"Sec-Fetch-Site": "same-origin"})
	if page.body["user"] != "alice" || page.cookie(auth.CookieName) == "" {
		t.Fatalf("browser page without cookie: %s %v", page.raw, page.cookies)
	}
	if r := raLocal(t, app, "GET", "/api/projects", nil, nil); r.code != 200 {
		t.Fatalf("local script: %d %s", r.code, r.raw)
	}
	if r := raLocal(t, app, "GET", "/api/projects", nil, nil); r.cookie(auth.CookieName) != "" {
		t.Fatal("a script got a session cookie")
	}
	// A request that came through Cloudflare is never the computer.
	if r := raLocal(t, app, "GET", "/api/projects", nil, map[string]string{"Cf-Ray": "8f00-HKG"}); r.code != 401 {
		t.Fatalf("cloudflare-forwarded request on the app port: %d %s", r.code, r.raw)
	}

	// Remote: nothing without signing in.
	if r := raRemote(t, app, "GET", "/api/projects", "203.0.113.7", nil, nil); r.code != 401 {
		t.Fatalf("remote API without sign-in: %d %s", r.code, r.raw)
	}
	if r := raRemote(t, app, "GET", "/", "203.0.113.7", nil, map[string]string{"Sec-Fetch-Site": "none"}); r.code != 302 {
		t.Fatalf("remote page without sign-in: %d %s", r.code, r.raw)
	}
	if r := raRemote(t, app, "GET", "/login", "203.0.113.7", nil, nil); r.code != 200 || !strings.Contains(r.raw, "served over HTTPS") {
		t.Fatalf("remote login page: %d", r.code)
	}
	if r := raLogin(t, app, "203.0.113.7", "alice", "wrong-password-1"); r.code != 401 {
		t.Fatalf("wrong password: %d", r.code)
	}
	in := raLogin(t, app, "203.0.113.7", "alice", raPassword)
	remote := in.cookie(auth.CookieName)
	if in.code != 303 || remote == "" || !strings.Contains(remote, "Secure") {
		t.Fatalf("remote sign-in: %d %v", in.code, in.cookies)
	}
	withCookie := map[string]string{"Cookie": auth.CookieName + "=" + cookieValue(remote)}
	if r := raRemote(t, app, "GET", "/api/projects", "203.0.113.7", nil, withCookie); r.code != 200 {
		t.Fatalf("remote API signed in: %d %s", r.code, r.raw)
	}
	// Remote clients never manage remote access, signed in or not.
	if r := raRemote(t, app, "GET", remoteAccessPath, "203.0.113.7", nil, withCookie); r.body["available"] != false {
		t.Fatalf("remote status: %s", r.raw)
	}
	stop, _ := json.Marshal(map[string]any{"action": "disable_accounts"})
	headers := map[string]string{"Content-Type": "application/json", "Origin": "https://" + testTunnelHost,
		"Cookie": withCookie["Cookie"]}
	if r := raRemote(t, app, "POST", remoteAccessPath, "203.0.113.7", stop, headers); r.code != 403 {
		t.Fatalf("remote disable: %d %s", r.code, r.raw)
	}
	// Invite links point at the tunnel while it runs.
	if got := app.personalPublicURL(); got != "https://"+testTunnelHost+"/" {
		t.Fatalf("public URL %q", got)
	}
	st = raLocal(t, app, "GET", remoteAccessPath, nil, nil)
	if acc := st.body["accounts"].(map[string]any); acc["sessions"].(float64) < 2 {
		t.Fatalf("sessions: %v", acc)
	}
}

func TestRemoteAccessDisableReverts(t *testing.T) {
	app := tunnelTestApp(t)
	raEnable(t, app, "alice", raPassword)
	app.cfTunnel.mu.Lock()
	app.cfTunnel.settings.Enabled = true
	app.cfTunnel.mu.Unlock()
	remote := raLogin(t, app, "203.0.113.7", "alice", raPassword).cookie(auth.CookieName)
	if remote == "" {
		t.Fatal("no remote session")
	}
	off := raLocal(t, app, "POST", remoteAccessPath, map[string]any{"action": "disable_accounts"}, nil)
	if off.code != 200 || off.body["remote_access"] != false {
		t.Fatalf("disable: %d %s", off.code, off.raw)
	}
	acc := off.body["accounts"].(map[string]any)
	if acc["enabled"] != false || acc["dormant"] != true || acc["previous_owner"] != "alice" {
		t.Fatalf("accounts after disabling: %v", acc)
	}
	if app.Auth() != nil || app.personalOn() || app.tunnelHost() != "" {
		t.Fatal("account mode or the tunnel is still on")
	}
	if s := app.personalSettings(context.Background()); s.Enabled || s.Owner != "alice" {
		t.Fatalf("stored option: %+v", s)
	}
	// Local mode again: the window needs no session, the old cookie is gone.
	if r := raLocal(t, app, "GET", "/api/auth/session", nil, nil); r.body["local"] != true {
		t.Fatalf("session after disabling: %s", r.raw)
	}
	fakeTunnelUp(t, app, testTunnelHost) // a phone tunnel of local mode
	if r := raRemote(t, app, "GET", "/api/projects", "203.0.113.7", nil,
		map[string]string{"Cookie": auth.CookieName + "=" + cookieValue(remote)}); r.code != 401 {
		t.Fatalf("old remote session after disabling: %d %s", r.code, r.raw)
	}
	// Turning it on again keeps the owner and sets the new password.
	raEnable(t, app, "alice", "Battery-Staple-77")
	if r := raLogin(t, app, "203.0.113.8", "alice", raPassword); r.code != 401 {
		t.Fatalf("old password after re-enabling: %d", r.code)
	}
	if r := raLogin(t, app, "203.0.113.8", "alice", "Battery-Staple-77"); r.code != 303 {
		t.Fatalf("new password: %d %s", r.code, r.raw)
	}
	if r := raRemote(t, app, "GET", "/api/projects", "203.0.113.7", nil,
		map[string]string{"Cookie": auth.CookieName + "=" + cookieValue(remote)}); r.code != 401 {
		t.Fatalf("a session of the earlier server mode came back: %d", r.code)
	}
}

func TestRemoteAccessOnlyTunnelHost(t *testing.T) {
	app := tunnelTestApp(t)
	raEnable(t, app, "alice", raPassword)
	r := httptest.NewRequest("GET", "/api/health", nil)
	r.Host, r.RemoteAddr = "evil.example.com", "127.0.0.1:50123"
	if got := raDo(t, app.TunnelHandler(), r); got.code != 403 || got.errCode() != "HOST_REJECTED" {
		t.Fatalf("tunnel listener, other host: %d %s", got.code, got.raw)
	}
	r = httptest.NewRequest("GET", "/api/health", nil)
	r.Host, r.RemoteAddr = testTunnelHost, "127.0.0.1:50000"
	if got := raDo(t, app, r); got.code != 403 || got.errCode() != "HOST_REJECTED" {
		t.Fatalf("app port, tunnel host: %d %s", got.code, got.raw)
	}
	if got := raRemote(t, app, "GET", "/api/health", "203.0.113.7", nil, nil); got.code != 200 {
		t.Fatalf("tunnel host on the tunnel: %d %s", got.code, got.raw)
	}
}

func TestRemoteAccessLoginLockout(t *testing.T) {
	app := tunnelTestApp(t)
	raEnable(t, app, "alice", raPassword)
	for i := 0; i < auth.LoginLimitDefault; i++ {
		if r := raLogin(t, app, "198.51.100."+strconv.Itoa(i+1), "alice", "Wrong-Guess-"+strconv.Itoa(i)); r.code != 401 {
			t.Fatalf("attempt %d: %d", i, r.code)
		}
	}
	if r := raLogin(t, app, "198.51.100.200", "alice", raPassword); r.code != 429 {
		t.Fatalf("after %d failures: %d", auth.LoginLimitDefault, r.code)
	}
	// The computer's own window is not locked out.
	if r := raLocal(t, app, "GET", "/api/projects", nil, nil); r.code != 200 {
		t.Fatalf("local window during a lockout: %d", r.code)
	}
	// One address is throttled by the tunnel before the account limit.
	app2 := tunnelTestApp(t)
	raEnable(t, app2, "bob", raPassword)
	limited := false
	for i := 0; i < tunnelPerClient+1; i++ {
		if r := raLogin(t, app2, "198.51.100.9", "bob", "Wrong-Guess-x"); r.code == 429 {
			limited = true
		}
	}
	if !limited {
		t.Fatal("no throttle for one address")
	}
}

func TestRemoteAccessTunnelStartStop(t *testing.T) {
	app := tunnelTestApp(t)
	raEnable(t, app, "alice", raPassword)
	app.cfTunnel.mu.Lock()
	app.cfTunnel.settings.Binary = filepath.Join(t.TempDir(), "no-cloudflared") // fails fast, nothing downloaded
	app.cfTunnel.mu.Unlock()
	if r := raLocal(t, app, "POST", remoteAccessPath, map[string]any{"action": "start", "mode": "named", "hostname": "ark.example.com"}, nil); r.code != 400 || r.errCode() != "TUNNEL_TOKEN_REQUIRED" {
		t.Fatalf("named without token: %d %s", r.code, r.raw)
	}
	r := raLocal(t, app, "POST", remoteAccessPath, map[string]any{"action": "start", "mode": "quick"}, nil)
	if r.code != 200 || r.body["remote_access"] != true {
		t.Fatalf("start: %d %s", r.code, r.raw)
	}
	r = raLocal(t, app, "POST", remoteAccessPath, map[string]any{"action": "stop"}, nil)
	if r.code != 200 || r.body["remote_access"] != false || app.tunnelHost() != "" {
		t.Fatalf("stop: %d %s", r.code, r.raw)
	}
	if app.Auth() == nil {
		t.Fatal("stopping the tunnel turned accounts off")
	}
}

func TestRemoteAccessUnavailableOnServers(t *testing.T) {
	root := t.TempDir()
	hash, _ := auth.HashPassword(raPassword, 1000)
	m, err := auth.NewManager("owner", hash, auth.SessionTTLDefault)
	if err != nil {
		t.Fatal(err)
	}
	app, err := NewApp(Config{Root: filepath.Join(root, "projects"), NoDemo: true,
		SessionsRoot: filepath.Join(root, "sessions")}, m)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(app.Close)
	app.Bind("127.0.0.1", 8765)
	if ok, reason := app.personalAvailable(); ok || reason != "accounts" {
		t.Fatalf("server with accounts: %v %q", ok, reason)
	}
	if err := app.enablePersonal(context.Background(), "owner", "eve", raPassword); err == nil {
		t.Fatal("server mode on a server with accounts")
	}
	// Loopback requests of a real server are not the owner.
	if r := raLocal(t, app, "GET", "/api/projects", nil, nil); r.code != 401 {
		t.Fatalf("loopback on an account server: %d", r.code)
	}
}

func TestRemoteAccessRestoredOnStart(t *testing.T) {
	root := t.TempDir()
	t.Setenv("ARK_PRIVATE_DIR", filepath.Join(root, "private"))
	cfg := Config{Root: filepath.Join(root, "projects"), NoDemo: true, SessionsRoot: filepath.Join(root, "sessions")}
	app, err := NewApp(cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	app.Bind("127.0.0.1", 8765)
	if err := app.enablePersonal(context.Background(), "local", "alice", raPassword); err != nil {
		t.Fatal(err)
	}
	app.Close()
	again, err := NewApp(cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(again.Close)
	again.Bind("127.0.0.1", 8765)
	if !again.personalOn() || again.Auth().Username != "alice" {
		t.Fatal("server mode not restored")
	}
	if r := raLocal(t, again, "GET", "/api/projects", nil, nil); r.code != 200 {
		t.Fatalf("local window after restart: %d", r.code)
	}
}

// The same table as tests/js/remote_access_model.test.mjs (the form checks
// before sending).
func TestPasswordProblem(t *testing.T) {
	for pw, want := range map[string]string{
		"short1A!": "PASSWORD_TOO_SHORT", "lowercasewords": "PASSWORD_WEAK", "aaaaaaaaaaaaaaaa": "PASSWORD_REPETITIVE",
		"Alice-2026-secret": "PASSWORD_HAS_USERNAME", "MyPassword-2026!": "PASSWORD_COMMON", "Correct-Horse-42": "",
		"four random words here": "", "Zq9-wbx-Lmn": "PASSWORD_TOO_SHORT",
		strings.Repeat("x", 600) + strings.Repeat("é", 300): "PASSWORD_TOO_LONG",
		"远程访问密码abcdef12":                                    "PASSWORD_COMMON", "远程访问密码xyzw12": "",
	} {
		if code, _ := PasswordProblem("alice", pw); code != want {
			t.Fatalf("%q: %q, want %q", pw, code, want)
		}
	}
}

func TestRemoteAccessMembersReachProjectsNotTheComputer(t *testing.T) {
	app := tunnelTestApp(t)
	raEnable(t, app, "alice", raPassword)
	body := pyjson.NewObject("username", "bob", "password", "Member-Pass-77", "role", "admin")
	if _, err := app.Org.CreateUser(context.Background(), "alice", body); err != nil {
		t.Fatal(err)
	}
	cookieOf := func(user, pw string) map[string]string {
		in := raLogin(t, app, "203.0.113.20", user, pw)
		c := in.cookie(auth.CookieName)
		if in.code != 303 || c == "" {
			t.Fatalf("sign in %s: %d", user, in.code)
		}
		return map[string]string{"Cookie": auth.CookieName + "=" + cookieValue(c)}
	}
	bob, alice := cookieOf("bob", "Member-Pass-77"), cookieOf("alice", raPassword)
	if r := raRemote(t, app, "GET", "/api/projects", "203.0.113.20", nil, bob); r.code != 200 {
		t.Fatalf("member projects: %d %s", r.code, r.raw)
	}
	if r := raRemote(t, app, "GET", "/api/workspace/terminals", "203.0.113.20", nil, bob); r.code != 403 || r.errCode() != "HOST_ACCESS_OWNER_ONLY" {
		t.Fatalf("member terminals: %d %s", r.code, r.raw)
	}
	open, _ := json.Marshal(map[string]any{"url": "https://example.com/"})
	post := map[string]string{"Cookie": bob["Cookie"], "Content-Type": "application/json", "Origin": "https://" + testTunnelHost}
	if r := raRemote(t, app, "POST", "/api/open", "203.0.113.20", open, post); r.code != 403 || r.errCode() != "HOST_ACCESS_OWNER_ONLY" {
		t.Fatalf("member host open: %d %s", r.code, r.raw)
	}
	if r := raRemote(t, app, "GET", "/api/workspace/terminals", "203.0.113.20", nil, alice); r.code != 200 {
		t.Fatalf("owner terminals: %d %s", r.code, r.raw)
	}
	if r := raLocal(t, app, "GET", "/api/workspace/terminals", nil, nil); r.code != 200 {
		t.Fatalf("local terminals: %d %s", r.code, r.raw)
	}
}

func TestRemoteAccessTrayFile(t *testing.T) {
	app := tunnelTestApp(t)
	path := app.remoteAccessFile()
	if _, err := os.Stat(path); err == nil {
		t.Fatal("state file in local mode")
	}
	raEnable(t, app, "alice", raPassword)
	raw, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(raw), `"url":"https://`+testTunnelHost+`/"`) || !strings.Contains(string(raw), `"on":true`) {
		t.Fatalf("state file: %s %v", raw, err)
	}
	app.stopTunnel()
	if _, err := os.Stat(path); err == nil {
		t.Fatal("state file after the tunnel stopped")
	}
	fakeTunnelUp(t, app, testTunnelHost)
	if _, err := os.Stat(path); err != nil {
		t.Fatal("no state file with the tunnel up again")
	}
	raLocal(t, app, "POST", remoteAccessPath, map[string]any{"action": "disable_accounts"}, nil)
	if _, err := os.Stat(path); err == nil {
		t.Fatal("state file after turning server mode off")
	}
}
