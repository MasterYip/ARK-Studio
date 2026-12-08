// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package auth

// Signed-in accounts of one browser (Go only): a second HttpOnly cookie,
// ark_accounts, keeps the session tokens of the other accounts that signed
// in on this browser, so the account menu can switch between them without a
// password.  Every entry is an ordinary session token: it is checked with
// Authenticate on each use, so expiry, sign-out, password changes and
// disabled accounts (RevokeUser) apply to it exactly as to ark_session.  The
// tokens never reach JavaScript.

import (
	"strconv"
	"strings"
)

const (
	// AccountsCookieName holds the remembered session tokens, most recent
	// first, separated by "~".
	AccountsCookieName = "ark_accounts"
	// MaxAccounts caps the accounts one browser keeps signed in.
	MaxAccounts = 5
	// maxAccountsCookie bounds what is parsed (a token is about 100 bytes).
	maxAccountsCookie = 2048
)

// AccountTokens returns the well-formed, correctly signed tokens of an
// ark_accounts cookie value, in order and without duplicates.  Whether a
// session is still valid is Authenticate's business.
func (m *Manager) AccountTokens(value string) []string {
	if value == "" || len(value) > maxAccountsCookie {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	for _, token := range strings.Split(value, "~") {
		if seen[token] {
			continue
		}
		if _, _, ok := m.tokenParts(token); !ok {
			continue
		}
		seen[token] = true
		out = append(out, token)
		if len(out) >= MaxAccounts*2 {
			break
		}
	}
	return out
}

// AccountsCookieHeader is the Set-Cookie value that remembers tokens (most
// recent first).  It lives as long as the longest-lived token.
func (m *Manager) AccountsCookieHeader(tokens []string, secure bool) string {
	var maxAge int64
	now := int64(m.Clock())
	for _, token := range tokens {
		if _, exp, ok := m.tokenParts(token); ok {
			maxAge = max(maxAge, exp-now)
		}
	}
	parts := []string{AccountsCookieName + "=" + strings.Join(tokens, "~"), "Path=" + m.CookiePath, "HttpOnly",
		"SameSite=Lax", "Max-Age=" + strconv.FormatInt(max(0, maxAge), 10)}
	if secure {
		parts = append(parts, "Secure")
	}
	return strings.Join(parts, "; ")
}

// ClearAccountsCookieHeader forgets the remembered accounts.
func (m *Manager) ClearAccountsCookieHeader(secure bool) string {
	parts := []string{AccountsCookieName + "=", "Path=" + m.CookiePath, "HttpOnly", "SameSite=Lax", "Max-Age=0",
		"Expires=Thu, 01 Jan 1970 00:00:00 GMT"}
	if secure {
		parts = append(parts, "Secure")
	}
	return strings.Join(parts, "; ")
}
