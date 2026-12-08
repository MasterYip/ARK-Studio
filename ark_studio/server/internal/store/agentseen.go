// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package store

// Go only (D-0060): when an external agent (a token agent ARK did not start)
// last called the agent API of the project.  One row per agent: its token,
// the device it runs on (X-ARK-Host) and its own session id
// (X-ARK-Agent-Session), for one owner (the account the token acts for).
// The Sessions sidebar lists the owner's agents before the first message
// (GET /api/agent-conversations) and the Home card shows them with their
// online state (GET /api/project/support).
//
// Like agent_messages the table is created on first use: it is not part of
// the Python schema, so projects no agent watched keep the frozen schema.
// The server throttles the writes (routes_agentseen.go).

import (
	"context"
	"strings"

	"arkstudio/go/internal/sqlitedb"
)

// MaxAgentsSeen bounds a read of seen agents.
const MaxAgentsSeen = 200

const agentSeenSchema = `CREATE TABLE IF NOT EXISTS agent_seen(
  owner TEXT NOT NULL,
  token_id TEXT NOT NULL DEFAULT '',
  host TEXT NOT NULL DEFAULT '',
  agent_session TEXT NOT NULL DEFAULT '',
  actor TEXT NOT NULL,
  label TEXT NOT NULL DEFAULT '',
  host_name TEXT NOT NULL DEFAULT '',
  first_seen TEXT NOT NULL,
  last_seen TEXT NOT NULL,
  PRIMARY KEY(owner, token_id, host, agent_session)
);
CREATE INDEX IF NOT EXISTS agent_seen_owner ON agent_seen(owner, last_seen);`

// AgentSeen is one external agent of the project.
type AgentSeen struct {
	Owner        string // the account the token acts for
	Token        string // personal token id ("" for the server token)
	Host         string // X-ARK-Host device id ("" when not sent)
	AgentSession string // X-ARK-Agent-Session ("" when not sent)
	Actor        string // its write actor, agent:<user>[/<name>]
	Label        string // the token's label
	HostName     string // the device's name in setup ("" when unknown)
	FirstSeen    string
	LastSeen     string
}

// Key is the agent's identity within the project.
func (a AgentSeen) Key() string {
	return strings.ToLower(a.Owner) + "\x00" + a.Token + "\x00" + a.Host + "\x00" + a.AgentSession
}

// NoteAgentSeen records that the agent called the API at `at` (ISO): a new
// row, or the newer last_seen, actor and labels of a known one.  An empty
// HostName keeps the stored one.
func (s *Store) NoteAgentSeen(ctx context.Context, a AgentSeen, at string) error {
	if a.Owner == "" || a.Actor == "" {
		return nil
	}
	return s.write(ctx, func(w *wtx) error {
		w.noTouch = true
		if _, err := w.q.ExecContext(ctx, agentSeenSchema); err != nil {
			return err
		}
		_, err := w.q.ExecContext(ctx, `INSERT INTO agent_seen(owner, token_id, host, agent_session, actor, label, host_name, first_seen, last_seen)
              VALUES(?,?,?,?,?,?,?,?,?)
              ON CONFLICT(owner, token_id, host, agent_session) DO UPDATE SET
                actor=excluded.actor, label=excluded.label,
                host_name=CASE WHEN excluded.host_name<>'' THEN excluded.host_name ELSE agent_seen.host_name END,
                last_seen=MAX(agent_seen.last_seen, excluded.last_seen)`,
			a.Owner, a.Token, a.Host, a.AgentSession, a.Actor, a.Label, a.HostName, at, at)
		return err
	})
}

// AgentsSeen lists the agents of owner ("" = every owner) seen at or after
// since (ISO), the latest first, at most limit.
func (s *Store) AgentsSeen(ctx context.Context, owner, since string, limit int) ([]AgentSeen, error) {
	if limit <= 0 || limit > MaxAgentsSeen {
		limit = MaxAgentsSeen
	}
	var out []AgentSeen
	err := s.read(ctx, func(q sqlitedb.Querier) error {
		if ok, err := hasTable(ctx, q, "agent_seen"); err != nil || !ok {
			return err
		}
		where, args := "last_seen>=?", []any{since}
		if owner != "" {
			where += " AND owner=? COLLATE NOCASE"
			args = append(args, owner)
		}
		rows, err := sqlitedb.Query(ctx, q, "SELECT * FROM agent_seen WHERE "+where+
			" ORDER BY last_seen DESC, first_seen DESC LIMIT ?", append(args, limit)...)
		if err != nil {
			return err
		}
		for _, r := range rows {
			out = append(out, AgentSeen{Owner: r.Str("owner"), Token: r.Str("token_id"), Host: r.Str("host"),
				AgentSession: r.Str("agent_session"), Actor: r.Str("actor"), Label: r.Str("label"),
				HostName: r.Str("host_name"), FirstSeen: r.Str("first_seen"), LastSeen: r.Str("last_seen")})
		}
		return nil
	})
	return out, err
}
