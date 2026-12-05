package server

// Agent tokens of sessions ARK launches (T-0053, 2026-11-20).  Account
// mode: the agent API takes only personal tokens, and the shared server
// token was refused (401), so each run gets a personal token of the person
// who launched it: write scope for full access, read scope otherwise, valid
// for up to 6 months (180 days) so long-running sessions do not expire
// mid-work, and revoked when the run finishes or the session is deleted.
// Local mode keeps the shared server token for full-access runs.

import (
	"context"
	"time"

	"arkstudio/go/internal/sessions"
)

const sessionTokenTTL = 180 * 24 * time.Hour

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
	}
	return a.Org.CreateSessionToken(context.Background(), actor, sessionID, scope, sessionTokenTTL)
}

// revokeEndedSessionTokens revokes the agent tokens of every session that
// is not running, at start (D-0043): runs that ended while ARK was down, or
// before revocation on end existed, keep no live token.
func (a *App) revokeEndedSessionTokens() int {
	if a.Sessions == nil || a.Org == nil {
		return 0
	}
	n := 0
	for _, s := range a.Sessions.Sessions() {
		if a.Sessions.IsActive(s) {
			continue
		}
		ids := a.Sessions.TakeAgentTokenIDs(s)
		for _, id := range ids {
			_ = a.Org.RevokeTokenID(context.Background(), id)
		}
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
}
