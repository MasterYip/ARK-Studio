// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package store

// Which agent session wrote something that is not an activity row (Go only,
// 2026-12-01): an agent's reply to a person's message, and who put a Needs
// you card or assignment in place.  The server names agents
// "Person/SessionShortName" from these (server/agent_labels.go).

import (
	"context"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/sqlitedb"
)

// ActivityWriter is the writer agent writes under ctx record in their
// activity detail (WithActivitySession, WithActivityAgent); the zero
// value for people or when nothing is known.
func ActivityWriter(ctx context.Context, actor string) Writer {
	return WriterOf(withActivitySession(ctx, actor, nil))
}

// SetWriter sets the detail keys of w on o (WriterOf reads them back).
func SetWriter(o *pyjson.Object, w Writer) {
	for _, kv := range [][2]string{{"session", w.Session}, {"agent_session", w.AgentSession},
		{"agent_token", w.Token}, {"agent_host", w.Host}} {
		if kv[1] != "" {
			o.Set(kv[0], kv[1])
		}
	}
}

// copyWriter copies the writer keys of from to o.
func copyWriter(o, from *pyjson.Object) {
	SetWriter(o, WriterOf(from))
}

// writerNear is the writer of actor's activity row on unit unitID closest
// in time to at (its latest row when at is ""): who wrote a comment,
// opened a review round or assigned a unit.  Only agents have one.
func writerNear(ctx context.Context, q sqlitedb.Querier, actor string, unitID int64, at string) (Writer, error) {
	if !isAgent(actor) || unitID == 0 {
		return Writer{}, nil
	}
	order := "id DESC"
	args := []any{unitID, actor}
	if at != "" {
		order = "abs(julianday(at)-julianday(?)), id DESC"
		args = append(args, at)
	}
	r, ok, err := sqlitedb.QueryOne(ctx, q, "SELECT detail_json FROM activity WHERE unit_id=? AND actor=? ORDER BY "+order+" LIMIT 1", args...)
	if err != nil || !ok {
		return Writer{}, err
	}
	return WriterOf(parseDetail(r.Get("detail_json"))), nil
}

// writerNearUID is writerNear for a unit uid.
func writerNearUID(ctx context.Context, q sqlitedb.Querier, actor, uid, at string) (Writer, error) {
	if !isAgent(actor) || uid == "" {
		return Writer{}, nil
	}
	r, ok, err := sqlitedb.QueryOne(ctx, q, "SELECT id FROM units WHERE uid=?", uid)
	if err != nil || !ok {
		return Writer{}, err
	}
	return writerNear(ctx, q, actor, r.Int("id"), at)
}
