// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

package oauth

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func makePKCE(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func TestOAuthPKCECodeReplayAndRefreshReuseRevocation(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), ".oauth.sqlite3"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer st.Close()
	ctx := context.Background()

	// Reject non-loopback http redirect URI.
	if _, _, err := st.RegisterClient(ctx, RegisterClientRequest{
		ClientName:   "Bad Client",
		RedirectURIs: []string{"http://evil.example/cb"},
	}); !errors.Is(err, ErrInvalidRedirect) {
		t.Fatalf("expected ErrInvalidRedirect for non-loopback http, got %v", err)
	}

	client, _, err := st.RegisterClient(ctx, RegisterClientRequest{
		ClientName:   "Cursor Remote MCP",
		RedirectURIs: []string{"http://127.0.0.1:43210/callback", "cursor://ark/oauth"},
	})
	if err != nil {
		t.Fatalf("RegisterClient: %v", err)
	}

	verifier := "abcdefghijklmnopqrstuvwxyz0123456789_ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	challenge := makePKCE(verifier)

	// Reject plain PKCE method.
	if _, err := st.CreateAuthCode(ctx, AuthCodeRequest{
		ClientID:            client.ClientID,
		UserID:              "alice",
		ProjectID:           "prj_alpha",
		Scope:               "mcp:read mcp:write",
		RedirectURI:         "http://127.0.0.1:43210/callback",
		CodeChallenge:       challenge,
		CodeChallengeMethod: "plain",
	}); !errors.Is(err, ErrInvalidPKCE) {
		t.Fatalf("expected ErrInvalidPKCE for plain method, got %v", err)
	}

	code, err := st.CreateAuthCode(ctx, AuthCodeRequest{
		ClientID:            client.ClientID,
		UserID:              "alice",
		ProjectID:           "prj_alpha",
		Scope:               "mcp:read mcp:write",
		RedirectURI:         "http://127.0.0.1:43210/callback",
		CodeChallenge:       challenge,
		CodeChallengeMethod: "S256",
	})
	if err != nil {
		t.Fatalf("CreateAuthCode: %v", err)
	}

	// Wrong verifier rejected.
	if _, _, err := st.ExchangeAuthCode(ctx, ExchangeCodeRequest{
		ClientID:     client.ClientID,
		Code:         code,
		RedirectURI:  "http://127.0.0.1:43210/callback",
		CodeVerifier: "wrong_verifier_wrong_verifier_wrong_verifier_1234567890",
	}); !errors.Is(err, ErrInvalidPKCE) {
		t.Fatalf("expected ErrInvalidPKCE for bad verifier, got %v", err)
	}

	// Valid exchange succeeds.
	pair1, grant1, err := st.ExchangeAuthCode(ctx, ExchangeCodeRequest{
		ClientID:     client.ClientID,
		Code:         code,
		RedirectURI:  "http://127.0.0.1:43210/callback",
		CodeVerifier: verifier,
	})
	if err != nil {
		t.Fatalf("ExchangeAuthCode: %v", err)
	}
	if grant1.ProjectID != "prj_alpha" || !grant1.AllowsWrite() {
		t.Fatalf("unexpected grant1: %+v", grant1)
	}

	// Access token validates.
	if _, err := st.VerifyAccessToken(ctx, pair1.AccessToken, true); err != nil {
		t.Fatalf("VerifyAccessToken pair1: %v", err)
	}

	// Replaying the same auth code MUST fail AND revoke the already-issued token family!
	if _, _, err := st.ExchangeAuthCode(ctx, ExchangeCodeRequest{
		ClientID:     client.ClientID,
		Code:         code,
		RedirectURI:  "http://127.0.0.1:43210/callback",
		CodeVerifier: verifier,
	}); !errors.Is(err, ErrCodeReplayed) {
		t.Fatalf("expected ErrCodeReplayed on second use, got %v", err)
	}
	if _, err := st.VerifyAccessToken(ctx, pair1.AccessToken, false); !errors.Is(err, ErrTokenRevoked) {
		t.Fatalf("expected pair1 access token revoked after code replay, got %v", err)
	}

	// Now test refresh token rotation + reuse detection on a fresh code.
	code2, err := st.CreateAuthCode(ctx, AuthCodeRequest{
		ClientID:            client.ClientID,
		UserID:              "alice",
		ProjectID:           "prj_alpha",
		Scope:               "mcp:read",
		RedirectURI:         "cursor://ark/oauth",
		CodeChallenge:       challenge,
		CodeChallengeMethod: "S256",
	})
	if err != nil {
		t.Fatalf("CreateAuthCode 2: %v", err)
	}
	pair2, grant2, err := st.ExchangeAuthCode(ctx, ExchangeCodeRequest{
		ClientID:     client.ClientID,
		Code:         code2,
		RedirectURI:  "cursor://ark/oauth",
		CodeVerifier: verifier,
	})
	if err != nil {
		t.Fatalf("ExchangeAuthCode 2: %v", err)
	}
	if grant2.AllowsWrite() {
		t.Fatalf("expected read-only grant2")
	}

	// Cannot escalate scope on refresh.
	if _, _, err := st.RotateRefreshToken(ctx, RefreshRequest{
		ClientID:     client.ClientID,
		RefreshToken: pair2.RefreshToken,
		Scope:        "mcp:write",
	}); !errors.Is(err, ErrInvalidScope) {
		t.Fatalf("expected ErrInvalidScope on scope escalation, got %v", err)
	}

	// Normal rotation issues pair3 and invalidates pair2.
	pair3, _, err := st.RotateRefreshToken(ctx, RefreshRequest{
		ClientID:     client.ClientID,
		RefreshToken: pair2.RefreshToken,
	})
	if err != nil {
		t.Fatalf("RotateRefreshToken: %v", err)
	}
	if _, err := st.VerifyAccessToken(ctx, pair3.AccessToken, false); err != nil {
		t.Fatalf("pair3 should be valid: %v", err)
	}

	// Reusing old pair2 refresh token triggers reuse detection and revokes pair3 too!
	if _, _, err := st.RotateRefreshToken(ctx, RefreshRequest{
		ClientID:     client.ClientID,
		RefreshToken: pair2.RefreshToken,
	}); !errors.Is(err, ErrRefreshReused) {
		t.Fatalf("expected ErrRefreshReused, got %v", err)
	}
	if _, err := st.VerifyAccessToken(ctx, pair3.AccessToken, false); !errors.Is(err, ErrTokenRevoked) {
		t.Fatalf("expected pair3 revoked after refresh reuse, got %v", err)
	}
}

func TestLimiterRateAndConcurrency(t *testing.T) {
	lim := NewLimiter(2, time.Minute, 1)
	if !lim.Allow("k") || !lim.Allow("k") || lim.Allow("k") {
		t.Fatalf("expected 2 requests allowed, 3rd rejected")
	}
	rel, ok := lim.Acquire("k")
	if !ok {
		t.Fatalf("expected 1st concurrent slot")
	}
	if _, ok2 := lim.Acquire("k"); ok2 {
		t.Fatalf("expected 2nd concurrent slot rejected")
	}
	rel()
	rel2, ok3 := lim.Acquire("k")
	if !ok3 {
		t.Fatalf("expected slot freed after release")
	}
	rel2()
}
