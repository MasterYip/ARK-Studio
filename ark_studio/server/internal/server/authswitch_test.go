// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Several signed-in accounts per browser (authswitch.go).

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"arkstudio/go/internal/auth"
	"arkstudio/go/internal/compat/pyjson"
)

// browserJar is one browser's cookies for the test server.
type browserJar map[string]string

func (j browserJar) header() string {
	var parts []string
	for k, v := range j {
		parts = append(parts, k+"="+v)
	}
	return strings.Join(parts, "; ")
}

func (j browserJar) store(setCookies []string) {
	for _, line := range setCookies {
		first := strings.SplitN(line, ";", 2)[0]
		name, value, _ := strings.Cut(first, "=")
		if value == "" || strings.Contains(line, "Max-Age=0") {
			delete(j, name)
		} else {
			j[name] = value
		}
	}
}

type jarReply struct {
	gpuReply
	location string
	cookies  []string
}

func jarCall(t *testing.T, app *App, jar browserJar, method, target, ctype string, body []byte, headers map[string]string) jarReply {
	t.Helper()
	r := httptest.NewRequest(method, target, bytes.NewReader(body))
	r.Host = "127.0.0.1:8765"
	r.RemoteAddr = "127.0.0.1:50000"
	if body != nil {
		r.Header.Set("Content-Type", ctype)
		r.Header.Set("Content-Length", strconv.Itoa(len(body)))
		r.Header.Set("Origin", "http://127.0.0.1:8765")
	}
	if c := jar.header(); c != "" {
		r.Header.Set("Cookie", c)
	}
	for k, v := range headers {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	app.ServeHTTP(w, r)
	out := jarReply{gpuReply: gpuReply{code: w.Code, raw: w.Body.String()}, location: w.Header().Get("Location"),
		cookies: w.Result().Header.Values("Set-Cookie")}
	_ = json.Unmarshal(w.Body.Bytes(), &out.body)
	jar.store(out.cookies)
	return out
}

func jarJSON(t *testing.T, app *App, jar browserJar, method, target string, body any) jarReply {
	t.Helper()
	var data []byte
	if body != nil {
		data, _ = json.Marshal(body)
	}
	return jarCall(t, app, jar, method, target, "application/json", data, nil)
}

func jarLogin(t *testing.T, app *App, jar browserJar, user string) jarReply {
	t.Helper()
	form := url.Values{"csrf": {app.Auth().LoginCSRF()}, "username": {user}, "password": {desktopPassword}, "next": {"/"}}
	r := jarCall(t, app, jar, "POST", "/login", "application/x-www-form-urlencoded", []byte(form.Encode()), nil)
	if r.code != 303 {
		t.Fatalf("login %s: %d %s", user, r.code, r.raw)
	}
	return r
}

func sessionUser(t *testing.T, app *App, jar browserJar) any {
	t.Helper()
	return jarJSON(t, app, jar, "GET", "/api/auth/session", nil).body["user"]
}

func accountNames(t *testing.T, app *App, jar browserJar) []string {
	t.Helper()
	r := jarJSON(t, app, jar, "GET", authAccountsPath, nil)
	if r.code != 200 {
		t.Fatalf("accounts: %d %s", r.code, r.raw)
	}
	var out []string
	for _, a := range r.body["accounts"].([]any) {
		card := a.(map[string]any)
		name := card["username"].(string)
		if card["current"] == true {
			name = "*" + name
		}
		out = append(out, name)
	}
	return out
}

func TestAccountSwitchTwoSignIns(t *testing.T) {
	t.Parallel()
	app, projectID := authDesktopApp(t)
	jar := browserJar{}
	jarLogin(t, app, jar, "owner")
	if jar[auth.AccountsCookieName] != "" {
		t.Errorf("one account needs no accounts cookie")
	}
	// Signed in, /login sends the browser on; ?add=1 shows the form.
	if r := jarCall(t, app, jar, "GET", "/login", "", nil, nil); r.code != 303 {
		t.Errorf("login while signed in: %d", r.code)
	}
	if r := jarCall(t, app, jar, "GET", "/login?add=1&next=/", "", nil, nil); r.code != 200 || !strings.Contains(r.raw, "login-form") {
		t.Errorf("add account page: %d", r.code)
	}
	r := jarLogin(t, app, jar, "ana")
	for _, line := range r.cookies {
		if strings.HasPrefix(line, auth.AccountsCookieName+"=") && (!strings.Contains(line, "HttpOnly") || !strings.Contains(line, "SameSite=Lax")) {
			t.Errorf("accounts cookie flags: %s", line)
		}
	}
	if got := strings.Join(accountNames(t, app, jar), ","); got != "*ana,owner" {
		t.Errorf("accounts after add: %s", got)
	}
	if u := sessionUser(t, app, jar); u != "ana" {
		t.Errorf("active after add: %v", u)
	}
	// The list carries profile cards, never a token.
	if raw := jarJSON(t, app, jar, "GET", authAccountsPath, nil).raw; strings.Contains(raw, "v1.") {
		t.Errorf("accounts list leaks a token: %s", raw)
	}
	// Audit: the second sign-in is recorded.
	if raw := string(pyjson.Dumps(mustAudit(t, app))); !strings.Contains(raw, "auth.account.add") {
		t.Errorf("no add audit: %s", raw)
	}

	// Switching changes the actor; the tab's project stays when readable.
	sw := jarCall(t, app, jar, "POST", authSwitchPath, "application/json", []byte(`{"username":"owner"}`),
		map[string]string{"X-ARK-Project": projectID})
	if sw.code != 200 || sw.body["user"] != "owner" || sw.body["project_id"] != projectID {
		t.Fatalf("switch: %d %s", sw.code, sw.raw)
	}
	if u := sessionUser(t, app, jar); u != "owner" {
		t.Errorf("active after switch: %v", u)
	}
	if me := jarJSON(t, app, jar, "GET", "/api/me", nil); !strings.Contains(me.raw, `"username": "owner"`) {
		t.Errorf("actor after switch: %s", me.raw)
	}
	if got := strings.Join(accountNames(t, app, jar), ","); got != "*owner,ana" {
		t.Errorf("accounts after switch: %s", got)
	}
	if raw := string(pyjson.Dumps(mustAudit(t, app))); !strings.Contains(raw, "auth.account.switch") {
		t.Errorf("no switch audit: %s", raw)
	}
	// Unknown account.
	if r := jarJSON(t, app, jar, "POST", authSwitchPath, map[string]any{"username": "vic"}); r.code != 404 ||
		r.errCode() != "AUTH_ACCOUNT_NOT_SIGNED_IN" {
		t.Errorf("switch to an account not signed in: %d %s", r.code, r.raw)
	}
}

func mustAudit(t *testing.T, app *App) []any {
	t.Helper()
	rows, err := app.Org.ListAudit(context.Background(), 50)
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func TestAccountSwitchRevokedAndExpired(t *testing.T) {
	t.Parallel()
	app, _ := authDesktopApp(t)
	jar := browserJar{}
	jarLogin(t, app, jar, "owner")
	jarLogin(t, app, jar, "ana")
	// A revoked session (password change, disabled account) cannot be switched to.
	app.Auth().RevokeUser("owner", "")
	if r := jarJSON(t, app, jar, "POST", authSwitchPath, map[string]any{"username": "owner"}); r.code != 404 {
		t.Errorf("switch to revoked: %d %s", r.code, r.raw)
	}
	if got := strings.Join(accountNames(t, app, jar), ","); got != "*ana" {
		t.Errorf("revoked account still listed: %s", got)
	}
	// An expired one neither.
	token, s := app.Auth().IssueSession("vic", false)
	jar[auth.AccountsCookieName] = token
	if got := strings.Join(accountNames(t, app, jar), ","); got != "*ana,vic" {
		t.Fatalf("remembered vic: %s", got)
	}
	s.ExpiresAt = int64(auth.Now()) - 1
	if r := jarJSON(t, app, jar, "POST", authSwitchPath, map[string]any{"username": "vic"}); r.code != 404 {
		t.Errorf("switch to expired: %d %s", r.code, r.raw)
	}
	// A forged token is ignored.
	jar[auth.AccountsCookieName] = "v1.forged.9999999999.sig"
	if got := strings.Join(accountNames(t, app, jar), ","); got != "*ana" {
		t.Errorf("forged token listed: %s", got)
	}
}

func TestAccountSignOutOneKeepsOther(t *testing.T) {
	t.Parallel()
	app, _ := authDesktopApp(t)
	jar := browserJar{}
	jarLogin(t, app, jar, "owner")
	jarLogin(t, app, jar, "ana")
	anaToken := jar[auth.CookieName]
	r := jarJSON(t, app, jar, "POST", "/api/auth/logout", map[string]any{})
	if r.code != 200 || r.body["logged_out"] != true || r.body["user"] != "owner" {
		t.Fatalf("sign out ana: %d %s", r.code, r.raw)
	}
	if s, _ := app.Auth().Authenticate(context.Background(), anaToken); s != nil {
		t.Errorf("ana's session survived sign-out")
	}
	if u := sessionUser(t, app, jar); u != "owner" {
		t.Errorf("active after signing out ana: %v", u)
	}
	if jar[auth.AccountsCookieName] != "" {
		t.Errorf("accounts cookie kept for one account")
	}
	// Sign out everyone.
	jarLogin(t, app, jar, "vic")
	tokens := []string{jar[auth.CookieName]}
	tokens = append(tokens, app.Auth().AccountTokens(jar[auth.AccountsCookieName])...)
	if len(tokens) != 3 {
		t.Fatalf("tokens: %d", len(tokens))
	}
	r = jarJSON(t, app, jar, "POST", "/api/auth/logout", map[string]any{"all": true})
	if _, has := r.body["user"]; r.code != 200 || has || len(jar) != 0 {
		t.Fatalf("sign out all: %d %s %v", r.code, r.raw, jar)
	}
	for _, token := range tokens {
		if s, _ := app.Auth().Authenticate(context.Background(), token); s != nil {
			t.Errorf("%s still signed in", s.Username)
		}
	}
}

func TestAccountSwitchCSRF(t *testing.T) {
	t.Parallel()
	app, _ := authDesktopApp(t)
	jar := browserJar{}
	jarLogin(t, app, jar, "owner")
	jarLogin(t, app, jar, "ana")
	body := []byte(`{"username":"owner"}`)
	for name, headers := range map[string]map[string]string{
		"origin":    {"Origin": "http://evil.example"},
		"fetchsite": {"Sec-Fetch-Site": "cross-site"},
	} {
		if r := jarCall(t, app, jar, "POST", authSwitchPath, "application/json", body, headers); r.code != 403 || r.errCode() != "AUTH_CSRF" {
			t.Errorf("%s: %d %s", name, r.code, r.raw)
		}
	}
	form := []byte("username=owner")
	if r := jarCall(t, app, jar, "POST", authSwitchPath, "application/x-www-form-urlencoded", form, nil); r.code != 415 {
		t.Errorf("form switch: %d %s", r.code, r.raw)
	}
	if u := sessionUser(t, app, jar); u != "ana" {
		t.Errorf("a rejected switch changed the account: %v", u)
	}
}

func TestAccountSwitchCap(t *testing.T) {
	t.Parallel()
	app, _ := authDesktopApp(t)
	ctx := context.Background()
	names := []string{"owner", "ana", "vic"}
	for _, name := range []string{"u4", "u5", "u6"} {
		if _, err := app.Org.CreateUser(ctx, "owner", pyjson.NewObject("username", name,
			"password", desktopPassword, "role", "member")); err != nil {
			t.Fatal(err)
		}
		names = append(names, name)
	}
	jar := browserJar{}
	var first string
	for i, name := range names {
		jarLogin(t, app, jar, name)
		if i == 0 {
			first = jar[auth.CookieName]
		}
	}
	got := accountNames(t, app, jar)
	if len(got) != auth.MaxAccounts || got[0] != "*u6" || strings.Contains(strings.Join(got, ","), "owner") {
		t.Errorf("capped accounts: %v", got)
	}
	if s, _ := app.Auth().Authenticate(ctx, first); s != nil {
		t.Errorf("the evicted account stayed signed in")
	}
	// Signing in again as a remembered account replaces its old session.
	jarLogin(t, app, jar, "ana")
	if got := accountNames(t, app, jar); len(got) != auth.MaxAccounts || got[0] != "*ana" {
		t.Errorf("re-sign-in: %v", got)
	}
}

func TestAccountsLocalMode(t *testing.T) {
	t.Parallel()
	app := docsApp(t)
	r := gpuCall(t, app, "GET", authAccountsPath, nil, nil)
	if r.code != 200 || r.body["enabled"] != false {
		t.Errorf("local accounts: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", authSwitchPath, map[string]any{"username": "x"}, nil); r.code != 404 {
		t.Errorf("local switch: %d %s", r.code, r.raw)
	}
}
