// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Agent tokens of sessions ARK launches (T-0053, 2026-11-20; T-0470).
// Account mode: the agent API takes only personal tokens, so each launched
// session gets a personal token of the person who launched it: write scope for
// full access, read scope otherwise. Session tokens do not expire on a timer
// and survive turns, background inspections, and server restarts; they are
// revoked only when the session is explicitly closed or deleted (or when the
// person manually revokes them). Local mode keeps the shared server token for
// full-access runs.

import (
	"context"
	"time"

	"arkstudio/go/internal/sessions"
)

const sessionTokenTTL time.Duration = 0

func (a *App) sessionAgentToken(actor, sessionID, access string) (string, string, error) {
	if a.Auth() == nil {
		if access == "full_access" {
			return a.AgentToken(), "", nil
		}
		return "", "", nil
	}
	if actor == "" || a.Org == nil {
		return "", "", nil
	}
	scope := "read"
	if access == "full_access" {
		scope = "write"
		if a.Sessions != nil && sessionID != "" {
			if s, err := a.Sessions.Get(sessionID); err == nil && s != nil && a.Sessions.ProjectManage(s) {
				scope = scopeSessionWriteManage
			}
		}
	}
	secret, id, _, err := a.Org.EnsureSessionToken(context.Background(), actor, sessionID, scope, sessionTokenTTL)
	return secret, id, err
}

// revokeEndedSessionTokens revokes the agent tokens of sessions that were
// explicitly closed (closed=true), at start: open/idle/stopped sessions keep
// their live tokens across server restarts (T-0470).
func (a *App) revokeEndedSessionTokens() int {
	if a.Sessions == nil || a.Org == nil {
		return 0
	}
	n := 0
	for _, s := range a.Sessions.Sessions() {
		if !a.Sessions.IsClosed(s) {
			continue
		}
		ids := a.Sessions.TakeAgentTokenIDs(s)
		for _, id := range ids {
			_ = a.Org.RevokeTokenID(context.Background(), id)
		}
		_ = a.Org.DeleteSessionTokenSecrets(context.Background(), s.ID)
		n += len(ids)
	}
	return n
}

func (a *App) revokeSessionTokens(s *sessions.Session) {
	if a.Sessions == nil || a.Org == nil {
		return
	}
	for _, id := range a.Sessions.TakeAgentTokenIDs(s) {
		_ = a.Org.RevokeTokenID(context.Background(), id)
	}
	_ = a.Org.DeleteSessionTokenSecrets(context.Background(), s.ID)
}
