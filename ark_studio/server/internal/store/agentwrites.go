// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package store

import (
	"context"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/sqlitedb"
)

// AgentWrite is one activity row an agent logged on a unit, with the
// writer its detail records (WithActivitySession, WithActivityAgent).
type AgentWrite struct {
	ID     int64
	At     string
	Actor  string
	Action string
	Detail *pyjson.Object
	Writer Writer
}

// UnitAgentWrites lists the agent activity rows of a unit (by row id),
// latest first, at most limit (Go only, 2026-11-30): who worked on the node
// and which session wrote each agent comment.  An index read
// (activity_unit).
func (s *Store) UnitAgentWrites(ctx context.Context, unitID int64, limit int) ([]AgentWrite, error) {
	out := []AgentWrite{}
	if unitID == 0 {
		return out, nil
	}
	if limit <= 0 {
		limit = 200
	}
	err := s.read(ctx, func(q sqlitedb.Querier) error {
		rows, err := sqlitedb.Query(ctx, q, `SELECT id, at, actor, action, detail_json FROM activity
             WHERE unit_id=? AND actor LIKE 'agent:%' ORDER BY id DESC LIMIT ?`, unitID, limit)
		if err != nil {
			return err
		}
		for _, r := range rows {
			d := parseDetail(r.Get("detail_json"))
			out = append(out, AgentWrite{ID: r.Int("id"), At: r.Str("at"), Actor: r.Str("actor"), Action: r.Str("action"),
				Detail: d, Writer: WriterOf(d)})
		}
		return nil
	})
	return out, err
}
