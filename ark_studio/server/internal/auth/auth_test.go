// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package auth

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

var defaultIterations = Iterations

func TestMain(m *testing.M) {
	// Capture the production default before lowering Iterations for fast tests.
	defaultIterations = Iterations
	Iterations = 1000
	os.Exit(m.Run())
}

func TestDefaultIterations(t *testing.T) {
	if defaultIterations != 260_000 {
		t.Fatalf("default Iterations = %d, want 260000", defaultIterations)
	}
}

func TestValidateUsername(t *testing.T) {
	t.Parallel()
	valid := []struct {
		in, want string
	}{
		{"alice", "alice"},
		{"  bob_1.2+dev@example-org  ", "bob_1.2+dev@example-org"},
		{strings.Repeat("a", 64), strings.Repeat("a", 64)},
	}
	for _, tc := range valid {
		got, err := ValidateUsername(tc.in)
		if err != nil {
			t.Fatalf("ValidateUsername(%q) unexpected error: %v", tc.in, err)
		}
		if got != tc.want {
			t.Fatalf("ValidateUsername(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	invalid := []string{
		"",
		"   ",
		"has space",
		"bad/slash",
		"bad!bang",
		strings.Repeat("a", 65),
	}
	for _, in := range invalid {
		_, err := ValidateUsername(in)
		var cfgErr *ConfigError
		if !errors.As(err, &cfgErr) {
			t.Fatalf("ValidateUsername(%q) err = %v, want *ConfigError", in, err)
		}
	}
}

func TestHashAndVerifyPassword(t *testing.T) {
	t.Parallel()
	hash, err := HashPassword("correct-horse-battery", 1000)
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	if !IsPasswordHash(hash) {
		t.Fatalf("IsPasswordHash(%q) = false, want true", hash)
	}
	if !VerifyPassword(hash, "correct-horse-battery") {
		t.Fatal("VerifyPassword returned false for matching password")
	}
	if VerifyPassword(hash, "wrong-password") {
		t.Fatal("VerifyPassword returned true for wrong password")
	}
	if VerifyPassword(hash, "") {
		t.Fatal("VerifyPassword returned true for empty password")
	}
	if VerifyPassword(hash, strings.Repeat("x", PasswordMaxLength+1)) {
		t.Fatal("VerifyPassword returned true for overlong password")
	}

	// Parameter validation.
	for _, tc := range []struct {
		name string
		pw   string
		iter int
	}{
		{"empty password", "", 1000},
		{"overlong password", strings.Repeat("密", PasswordMaxLength+1), 1000},
		{"iterations too low", "secret", 999},
		{"iterations too high", "secret", 2_000_001},
	} {
		if _, err := HashPassword(tc.pw, tc.iter); err == nil {
			t.Fatalf("HashPassword(%s) succeeded, want error", tc.name)
		}
	}

	// Malformed hashes.
	badHashes := []string{
		"",
		"plain-text",
		"sha256$1000$AAAA$BBBB",
		"pbkdf2_sha256$999$AAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
		"pbkdf2_sha256$notanint$AAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
		"pbkdf2_sha256$1000$short$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
		"pbkdf2_sha256$1000$AAAAAAAAAAA$short",
		"pbkdf2_sha256$1000$***bad***$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
	}
	for _, bad := range badHashes {
		if IsPasswordHash(bad) {
			t.Fatalf("IsPasswordHash(%q) = true, want false", bad)
		}
		if VerifyPassword(bad, "secret") {
			t.Fatalf("VerifyPassword(%q) = true, want false", bad)
		}
	}
}

func TestReadPasswordFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()

	goodPath := filepath.Join(dir, "pw.txt")
	if err := os.WriteFile(goodPath, []byte("s3cr3t!\r\n\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := ReadPasswordFile(goodPath)
	if err != nil {
		t.Fatalf("ReadPasswordFile(good): %v", err)
	}
	if got != "s3cr3t!" {
		t.Fatalf("ReadPasswordFile(good) = %q, want %q", got, "s3cr3t!")
	}

	emptyPath := filepath.Join(dir, "empty.txt")
	if err := os.WriteFile(emptyPath, []byte("\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadPasswordFile(emptyPath); err == nil || !strings.Contains(err.Error(), "empty") {
		t.Fatalf("ReadPasswordFile(empty) err = %v, want empty error", err)
	}

	longPath := filepath.Join(dir, "long.txt")
	if err := os.WriteFile(longPath, []byte(strings.Repeat("a", PasswordMaxLength+1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadPasswordFile(longPath); err == nil || !strings.Contains(err.Error(), "larger") {
		t.Fatalf("ReadPasswordFile(long) err = %v, want size limit error", err)
	}

	missingPath := filepath.Join(dir, "missing.txt")
	if _, err := ReadPasswordFile(missingPath); err == nil || !strings.Contains(err.Error(), "[Errno 2] No such file or directory:") {
		t.Fatalf("ReadPasswordFile(missing) err = %v, want Python Errno 2 message", err)
	}

	if _, err := ReadPasswordFile(dir); err == nil {
		t.Fatal("ReadPasswordFile(dir) succeeded, want error")
	} else if runtime.GOOS != "windows" && !strings.Contains(err.Error(), "[Errno 21] Is a directory:") {
		t.Fatalf("ReadPasswordFile(dir) err = %v, want Python Errno 21 message", err)
	}
}

func newTestAuthManager(t *testing.T, username, password string, ttl int) (*Manager, *float64) {
	t.Helper()
	hash, err := HashPassword(password, 1000)
	if err != nil {
		t.Fatal(err)
	}
	m, err := NewManager(username, hash, ttl)
	if err != nil {
		t.Fatal(err)
	}
	now := 1_700_000_000.0
	m.Clock = func() float64 { return now }
	return m, &now
}

func TestSessionLifecycleAndExpiry(t *testing.T) {
	t.Parallel()
	// NewManager validation and TTL clamping.
	hash, err := HashPassword("pw", 1000)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewManager("bad user", hash, 600); err == nil {
		t.Fatal("NewManager accepted invalid username")
	}
	if _, err := NewManager("alice", "not-a-hash", 600); err == nil {
		t.Fatal("NewManager accepted invalid password hash")
	}
	low, err := NewManager("alice", hash, 10)
	if err != nil || low.SessionTTL != SessionTTLMin {
		t.Fatalf("low SessionTTL = %d, err = %v, want %d", low.SessionTTL, err, SessionTTLMin)
	}
	high, err := NewManager("alice", hash, SessionTTLMax*2)
	if err != nil || high.SessionTTL != SessionTTLMax {
		t.Fatalf("high SessionTTL = %d, err = %v, want %d", high.SessionTTL, err, SessionTTLMax)
	}

	m, now := newTestAuthManager(t, "alice", "secret", 600)
	ctx := context.Background()

	tok1, s1 := m.IssueSession("alice", false)
	tok2, s2 := m.IssueSession("alice", true)
	if s1.ExpiresAt != int64(*now)+600 {
		t.Fatalf("short session ExpiresAt = %d, want %d", s1.ExpiresAt, int64(*now)+600)
	}
	if s2.ExpiresAt != int64(*now)+RememberTTL {
		t.Fatalf("remembered session ExpiresAt = %d, want %d", s2.ExpiresAt, int64(*now)+RememberTTL)
	}

	got, err := m.Authenticate(ctx, tok1)
	if err != nil || got == nil || got.SidHash != s1.SidHash {
		t.Fatalf("Authenticate(tok1) = (%v, %v), want session %s", got, err, s1.SidHash)
	}
	m.SetSessionProject(got, "proj-42")
	if got.ProjectID != "proj-42" {
		t.Fatalf("ProjectID = %q, want proj-42", got.ProjectID)
	}
	if active := m.ActiveSessions(); active["alice"] != 2 {
		t.Fatalf("ActiveSessions = %v, want alice:2", active)
	}

	// Tampered and malformed tokens are rejected.
	if s, err := m.Authenticate(ctx, tok1+"x"); err != nil || s != nil {
		t.Fatalf("tampered token = (%v, %v), want (nil, nil)", s, err)
	}
	if s, err := m.Authenticate(ctx, "invalid"); err != nil || s != nil {
		t.Fatalf("malformed token = (%v, %v), want (nil, nil)", s, err)
	}

	// RevokeUser preserves exceptSid.
	if removed := m.RevokeUser(" alice ", s2.SidHash); removed != 1 {
		t.Fatalf("RevokeUser removed = %d, want 1", removed)
	}
	if s, err := m.Authenticate(ctx, tok1); err != nil || s != nil {
		t.Fatalf("revoked tok1 = (%v, %v), want (nil, nil)", s, err)
	}
	if s, err := m.Authenticate(ctx, tok2); err != nil || s == nil {
		t.Fatalf("preserved tok2 = (%v, %v), want active session", s, err)
	}

	// Advance clock past expiry.
	*now += float64(RememberTTL + 1)
	if active := m.ActiveSessions(); len(active) != 0 {
		t.Fatalf("ActiveSessions after expiry = %v, want empty", active)
	}
	if s, err := m.Authenticate(ctx, tok2); err != nil || s != nil {
		t.Fatalf("expired tok2 = (%v, %v), want (nil, nil)", s, err)
	}

	// Revoke and RevokeAll.
	tok3, _ := m.IssueSession("alice", false)
	tok4, _ := m.IssueSession("alice", false)
	if !m.Revoke(tok3) {
		t.Fatal("Revoke(tok3) = false, want true")
	}
	if m.Revoke(tok3) {
		t.Fatal("second Revoke(tok3) = true, want false")
	}
	if n := m.RevokeAll(); n != 1 {
		t.Fatalf("RevokeAll = %d, want 1", n)
	}
	if s, err := m.Authenticate(ctx, tok4); err != nil || s != nil {
		t.Fatalf("tok4 after RevokeAll = (%v, %v), want (nil, nil)", s, err)
	}
}

type stubAccounts struct {
	users map[string]string
	err   error
}

func (s *stubAccounts) Account(_ context.Context, username string) (string, string, bool, error) {
	if s.err != nil {
		return "", "", false, s.err
	}
	hash, ok := s.users[username]
	if !ok {
		return "", "", false, nil
	}
	return username, hash, true, nil
}

func TestLoginRateLimitAndAccountsBackend(t *testing.T) {
	t.Parallel()
	m, now := newTestAuthManager(t, "admin", "admin-pw", 600)
	m.LoginLimit = 3
	m.LoginWindow = 120
	ctx := context.Background()

	bobHash, err := HashPassword("bob-pw", 1000)
	if err != nil {
		t.Fatal(err)
	}
	backend := &stubAccounts{users: map[string]string{"bob": bobHash}}
	m.SetAccounts(backend)

	// Valid login via accounts backend.
	tok, sess, err := m.Login(ctx, " bob ", "bob-pw", "10.0.0.1", false)
	if err != nil || tok == "" || sess == nil || sess.Username != "bob" {
		t.Fatalf("Login(bob) = (%q, %v, %v), want valid session", tok, sess, err)
	}

	// Disabling account invalidates existing session on next Authenticate.
	delete(backend.users, "bob")
	if got, err := m.Authenticate(ctx, tok); err != nil || got != nil {
		t.Fatalf("Authenticate(disabled bob) = (%v, %v), want (nil, nil)", got, err)
	}
	backend.users["bob"] = bobHash

	// Backend errors propagate.
	backend.err = errors.New("db offline")
	if _, _, err := m.Login(ctx, "bob", "bob-pw", "10.0.0.2", false); err == nil || !strings.Contains(err.Error(), "db offline") {
		t.Fatalf("Login with backend error = %v, want db offline", err)
	}
	backend.err = nil

	// Trigger rate limit (3 failures from same IP/user).
	for i := 0; i < 3; i++ {
		_, err := m.VerifyCredentials(ctx, "bob", "wrong", "10.0.0.9")
		var authErr *Error
		if !errors.As(err, &authErr) || authErr.Status != 401 || authErr.Code != "AUTH_INVALID" {
			t.Fatalf("attempt %d err = %v, want 401 AUTH_INVALID", i+1, err)
		}
	}
	// 4th attempt is rate-limited even with correct password (both IP and username tracked).
	_, err = m.VerifyCredentials(ctx, "BOB", "bob-pw", "10.0.0.10")
	var limitErr *Error
	if !errors.As(err, &limitErr) || limitErr.Status != 429 || limitErr.Code != "AUTH_RATE_LIMITED" || limitErr.RetryAfter < 1 {
		t.Fatalf("rate-limited user err = %v, want 429 AUTH_RATE_LIMITED", err)
	}
	_, err = m.VerifyCredentials(ctx, "other", "wrong", "10.0.0.9")
	if !errors.As(err, &limitErr) || limitErr.Status != 429 {
		t.Fatalf("rate-limited IP err = %v, want 429", err)
	}

	// Advancing past LoginWindow clears lockout.
	*now += 121
	name, err := m.VerifyCredentials(ctx, "bob", "bob-pw", "10.0.0.9")
	if err != nil || name != "bob" {
		t.Fatalf("VerifyCredentials after window = (%q, %v), want (bob, nil)", name, err)
	}
}

func TestPersistenceRoundTrip(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	m1, now1 := newTestAuthManager(t, "alice", "pw", 600)
	if err := m1.EnablePersistence(dir); err != nil {
		t.Fatalf("EnablePersistence(m1): %v", err)
	}

	shortTok, _ := m1.IssueSession("alice", false)
	remTok, remSess := m1.IssueSession("alice", true)
	m1.SetSessionProject(remSess, "项目-α")

	// Reload into a fresh manager at the same timestamp.
	m2, now2 := newTestAuthManager(t, "alice", "pw", 600)
	*now2 = *now1
	if err := m2.EnablePersistence(dir); err != nil {
		t.Fatalf("EnablePersistence(m2): %v", err)
	}

	ctx := context.Background()
	if got, err := m2.Authenticate(ctx, shortTok); err != nil || got != nil {
		t.Fatalf("non-remembered session survived reload: (%v, %v)", got, err)
	}
	got, err := m2.Authenticate(ctx, remTok)
	if err != nil || got == nil {
		t.Fatalf("remembered session failed reload: (%v, %v)", got, err)
	}
	if got.ProjectID != "项目-α" {
		t.Fatalf("reloaded ProjectID = %q, want 项目-α", got.ProjectID)
	}

	// Verify file on disk uses ASCII-escaped JSON (Python ensure_ascii=True parity).
	raw, err := os.ReadFile(filepath.Join(dir, ".auth-sessions.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range raw {
		if b >= 0x80 {
			t.Fatalf(".auth-sessions.json contains non-ASCII byte 0x%x", b)
		}
	}

	// Revoking persisted session removes it on disk for subsequent reloads.
	if !m2.Revoke(remTok) {
		t.Fatal("Revoke(remTok) = false")
	}
	m3, now3 := newTestAuthManager(t, "alice", "pw", 600)
	*now3 = *now2
	if err := m3.EnablePersistence(dir); err != nil {
		t.Fatal(err)
	}
	if got, err := m3.Authenticate(ctx, remTok); err != nil || got != nil {
		t.Fatalf("revoked remembered session survived reload: (%v, %v)", got, err)
	}
}

func TestLoginCSRF(t *testing.T) {
	t.Parallel()
	m, now := newTestAuthManager(t, "alice", "pw", 600)

	tok := m.LoginCSRF()
	if !m.VerifyLoginCSRF(tok) {
		t.Fatal("VerifyLoginCSRF(fresh) = false, want true")
	}
	if m.VerifyLoginCSRF("") || m.VerifyLoginCSRF(tok+"x") || m.VerifyLoginCSRF("v1.abc.123.sig") {
		t.Fatal("VerifyLoginCSRF accepted invalid token")
	}
	if m.VerifyLoginCSRF(strings.Repeat("a", 301)) {
		t.Fatal("VerifyLoginCSRF accepted overlong token")
	}
	*now += LoginCSRFTTL + 1
	if m.VerifyLoginCSRF(tok) {
		t.Fatal("VerifyLoginCSRF accepted expired token")
	}
}

func TestCookiesAndSafePaths(t *testing.T) {
	t.Parallel()
	m, _ := newTestAuthManager(t, "alice", "pw", 600)
	m.CookiePath = "/ark/"

	tok1, _ := m.IssueSession("alice", false)
	tok2, _ := m.IssueSession("alice", true)

	hdr := m.CookieHeader(tok1, true)
	for _, want := range []string{CookieName + "=" + tok1, "Path=/ark/", "HttpOnly", "SameSite=Lax", "Max-Age=600", "Secure"} {
		if !strings.Contains(hdr, want) {
			t.Fatalf("CookieHeader missing %q: %s", want, hdr)
		}
	}
	clearHdr := m.ClearCookieHeader(false)
	if !strings.Contains(clearHdr, "Max-Age=0") || strings.Contains(clearHdr, "Secure") {
		t.Fatalf("unexpected ClearCookieHeader: %s", clearHdr)
	}

	// Accounts cookie helpers.
	rawAccounts := tok1 + "~bad.token~" + tok1 + "~" + tok2
	parsed := m.AccountTokens(rawAccounts)
	if len(parsed) != 2 || parsed[0] != tok1 || parsed[1] != tok2 {
		t.Fatalf("AccountTokens = %v, want [tok1 tok2]", parsed)
	}
	if got := m.AccountTokens(strings.Repeat("a", maxAccountsCookie+1)); got != nil {
		t.Fatalf("overlong AccountTokens = %v, want nil", got)
	}
	accHdr := m.AccountsCookieHeader(parsed, true)
	if !strings.Contains(accHdr, AccountsCookieName+"="+tok1+"~"+tok2) || !strings.Contains(accHdr, "Secure") {
		t.Fatalf("unexpected AccountsCookieHeader: %s", accHdr)
	}
	if clearAcc := m.ClearAccountsCookieHeader(true); !strings.Contains(clearAcc, AccountsCookieName+"=") || !strings.Contains(clearAcc, "Max-Age=0") {
		t.Fatalf("unexpected ClearAccountsCookieHeader: %s", clearAcc)
	}

	// ParseCookie.
	cookieHeader := `foo=bar; ark_session="tok_quoted"; other=1`
	if got := ParseCookie(cookieHeader, CookieName); got != "tok_quoted" {
		t.Fatalf("ParseCookie(quoted) = %q, want tok_quoted", got)
	}
	if got := ParseCookie(cookieHeader, "foo"); got != "bar" {
		t.Fatalf("ParseCookie(foo) = %q, want bar", got)
	}
	if got := ParseCookie(cookieHeader, "missing"); got != "" {
		t.Fatalf("ParseCookie(missing) = %q, want empty", got)
	}

	// NormalizeCookiePath.
	for in, want := range map[string]string{
		"":              "/",
		"/ark":          "/ark/",
		"/ark/":         "/ark/",
		"relative":      "/",
		"//double":      "/",
		"/a/../b":       "/",
		"/bad;path":     "/",
		"/bad path":     "/",
		"/bad\r\n/path": "/",
	} {
		if got := NormalizeCookiePath(in); got != want {
			t.Errorf("NormalizeCookiePath(%q) = %q, want %q", in, got, want)
		}
	}

	// SafeNextPath.
	for in, want := range map[string]string{
		"/board?tab=1#top":              "/board?tab=1#top",
		"":                              "/home",
		"https://evil.example/x":        "/home",
		"//evil.example/x":              "/home",
		"/%2fevil.example":              "/home",
		"/%5cevil.example":              "/home",
		"/a/../secret":                  "/home",
		"/bad\nline":                    "/home",
		"/" + strings.Repeat("a", 2005): "/home",
	} {
		if got := SafeNextPath(in, "/home"); got != want {
			t.Errorf("SafeNextPath(%q) = %q, want %q", in, got, want)
		}
	}
}
