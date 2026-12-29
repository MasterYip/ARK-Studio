// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package org

// Agent tokens for sessions ARK launches (T-0053, 2026-11-20).  In account
// mode the agent API takes only personal tokens, so a session gets its own
// personal token of the person who launched it: write scope for full
// access, read scope otherwise, a short lifetime, revoked when the session
// ends.  It does not count against the person's limit of active tokens and
// is labelled with the session id in their token list.

import (
	"context"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/rnd"
	"arkstudio/go/internal/sqlitedb"
)

// SessionTokenLabel prefixes the label of a session's token.
const SessionTokenLabel = "ARK session "

// sessionSecretSchema caches the sealed secret of each (user_id, session_id, scope)
// token so turns, wakes, and server restarts reuse one token instead of minting
// duplicates (T-1056).
const sessionSecretSchema = `CREATE TABLE IF NOT EXISTS session_token_secrets(
  user_id TEXT NOT NULL,
  session_id TEXT NOT NULL,
  scope TEXT NOT NULL,
  token_id TEXT NOT NULL,
  secret TEXT NOT NULL,
  created_at TEXT NOT NULL,
  PRIMARY KEY(user_id, session_id, scope)
);
CREATE INDEX IF NOT EXISTS session_token_secrets_token ON session_token_secrets(token_id);
`

func sessionTokenAAD(userID, sessionID, scope, tokenID string) string {
	return "ark-session-token\x00" + userID + "\x00" + sessionID + "\x00" + scope + "\x00" + tokenID
}

func insertSessionTokenRow(ctx context.Context, q sqlitedb.Querier, userID, sessionID, scope string, ttl time.Duration) (string, string, error) {
	secret := tokenPrefix + rnd.URLSafe("agent_tokens", 30)
	now := TokenClock()
	id := "tok_" + rnd.Hex("agent_tokens", 8)
	label := SessionTokenLabel + sessionID
	if len(label) > maxTokenLabel {
		label = label[:maxTokenLabel]
	}
	var expiresAt any
	if ttl != 0 {
		expiresAt = isoAt(now + ttl.Seconds())
	}
	if _, err := q.ExecContext(ctx, "INSERT INTO agent_tokens(id,user_id,label,token_hash,prefix,scope,created_at,expires_at,last_used_at,revoked_at) "+
		"VALUES(?,?,?,?,?,?,?,?,NULL,NULL)", id, userID, label, tokenHashOf(secret), secret[:len(tokenPrefix)+4], scope,
		isoAt(now), expiresAt); err != nil {
		return "", "", err
	}
	return secret, id, nil
}

// CreateSessionToken issues a fresh token for one session; it returns the secret
// (never stored unsealed) and the token id.
func (m *Manager) CreateSessionToken(ctx context.Context, username, sessionID, scope string, ttl time.Duration) (string, string, error) {
	user, err := m.userOrError(ctx, username)
	if err != nil {
		return "", "", err
	}
	if scope != "read" && scope != "write" {
		return "", "", orgErr(400, "scope must be read or write", "AGENT_TOKEN_SCOPE_INVALID")
	}
	var secret, id string
	if err := m.DB.Write(ctx, func(q sqlitedb.Querier) error {
		var err error
		secret, id, err = insertSessionTokenRow(ctx, q, user.Str("id"), sessionID, scope, ttl)
		return err
	}, nil); err != nil {
		return "", "", err
	}
	if err := m.Log(ctx, user.Str("id"), "session.agent_token.create", "", pyjson.NewObject("token", id, "scope", scope,
		"session", sessionID)); err != nil {
		return "", "", err
	}
	return secret, id, nil
}

// EnsureSessionToken returns the active sealed token for (username, sessionID, scope)
// when it is still unrevoked, unexpired, and decryptable with this host's key;
// otherwise it mints a single replacement token and updates session_token_secrets.
// The third return value reports whether an existing token was reused.
func (m *Manager) EnsureSessionToken(ctx context.Context, username, sessionID, scope string, ttl time.Duration) (string, string, bool, error) {
	user, err := m.userOrError(ctx, username)
	if err != nil {
		return "", "", false, err
	}
	if scope != "read" && scope != "write" && scope != "write:manage" {
		return "", "", false, orgErr(400, "scope must be read, write or write:manage", "AGENT_TOKEN_SCOPE_INVALID")
	}
	uid := user.Str("id")
	var (
		secret string
		id     string
		reused bool
	)
	if err := m.DB.Write(ctx, func(q sqlitedb.Querier) error {
		stored, ok, err := sqlitedb.QueryOne(ctx, q,
			"SELECT token_id, secret FROM session_token_secrets WHERE user_id=? AND session_id=? AND scope=?",
			uid, sessionID, scope)
		if err != nil {
			return err
		}
		if ok {
			tokID := stored.Str("token_id")
			tok, found, err := sqlitedb.QueryOne(ctx, q,
				"SELECT * FROM agent_tokens WHERE id=? AND user_id=? AND revoked_at IS NULL",
				tokID, uid)
			if err != nil {
				return err
			}
			if found && !m.tokenExpired(tok) {
				if opened, err := OpenSecret(stored.Str("secret"), sessionTokenAAD(uid, sessionID, scope, tokID)); err == nil && opened != "" {
					secret = opened
					id = tokID
					reused = true
					return nil
				}
			}
		}
		secret, id, err = insertSessionTokenRow(ctx, q, uid, sessionID, scope, ttl)
		if err != nil {
			return err
		}
		sealed, err := SealSecret(secret, sessionTokenAAD(uid, sessionID, scope, id))
		if err != nil {
			return err
		}
		_, err = q.ExecContext(ctx,
			"INSERT INTO session_token_secrets(user_id,session_id,scope,token_id,secret,created_at) VALUES(?,?,?,?,?,?) "+
				"ON CONFLICT(user_id,session_id,scope) DO UPDATE SET token_id=excluded.token_id, secret=excluded.secret, created_at=excluded.created_at",
			uid, sessionID, scope, id, sealed, isoAt(TokenClock()))
		return err
	}, nil); err != nil {
		return "", "", false, err
	}
	if !reused {
		if err := m.Log(ctx, uid, "session.agent_token.create", "", pyjson.NewObject("token", id, "scope", scope,
			"session", sessionID)); err != nil {
			return "", "", false, err
		}
	}
	return secret, id, reused, nil
}

// IsSessionTokenID reports whether tokenID belongs to a real ARK-launched
// session recorded in session_token_secrets (preventing label spoofing by
// manually created personal agent tokens).
func (m *Manager) IsSessionTokenID(ctx context.Context, tokenID string) bool {
	if tokenID == "" || m == nil || m.DB == nil {
		return false
	}
	_, ok, err := m.row(ctx, "SELECT 1 AS ok FROM session_token_secrets WHERE token_id=?", tokenID)
	return err == nil && ok
}

// DeleteSessionTokenSecrets drops cached sealed secrets for one session on close/delete.
func (m *Manager) DeleteSessionTokenSecrets(ctx context.Context, sessionID string) error {
	if sessionID == "" {
		return nil
	}
	return m.exec(ctx, "DELETE FROM session_token_secrets WHERE session_id=?", sessionID)
}

// RevokeTokenID revokes a token by id, whoever owns it (session end), and drops
// any cached sealed secret referencing that token.
func (m *Manager) RevokeTokenID(ctx context.Context, tokenID string) error {
	return m.DB.Write(ctx, func(q sqlitedb.Querier) error {
		if _, err := q.ExecContext(ctx, "UPDATE agent_tokens SET revoked_at=? WHERE id=? AND revoked_at IS NULL", isoAt(TokenClock()), tokenID); err != nil {
			return err
		}
		_, err := q.ExecContext(ctx, "DELETE FROM session_token_secrets WHERE token_id=?", tokenID)
		return err
	}, nil)
}

// AgentTokenLabel is the label of a personal agent token ("" when unknown):
// agents without a session are named after it (server/agent_labels.go).
func (m *Manager) AgentTokenLabel(ctx context.Context, tokenID string) string {
	if tokenID == "" {
		return ""
	}
	row, ok, err := m.row(ctx, "SELECT label FROM agent_tokens WHERE id=?", tokenID)
	if err != nil || !ok {
		return ""
	}
	return row.Str("label")
}
