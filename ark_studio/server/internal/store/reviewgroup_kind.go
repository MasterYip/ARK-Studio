// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package store

import (
	"context"

	"arkstudio/go/internal/sqlitedb"
)

// setOpenReviewRoundKind makes the group's review kind authoritative for the
// unit's currently open review round, creating one for legacy units that are
// in review without a round row (T-0542 / AUD-09).
func setOpenReviewRoundKind(ctx context.Context, q sqlitedb.Querier, unitID int64, kind, actor, now string, row sqlitedb.Row) error {
	if err := ensureReviewTables(ctx, q); err != nil {
		return err
	}
	res, err := q.ExecContext(ctx, "UPDATE review_rounds SET kind=? WHERE unit_id=? AND closed_at IS NULL", kind, unitID)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err == nil && n > 0 {
		return nil
	}
	r, ok, err := sqlitedb.QueryOne(ctx, q, "SELECT COALESCE(MAX(round),0) n FROM review_rounds WHERE unit_id=?", unitID)
	if err != nil {
		return err
	}
	if !ok {
		return storeErr("could not read review rounds")
	}
	media, err := maxMediaID(ctx, q, unitID)
	if err != nil {
		return err
	}
	_, err = q.ExecContext(ctx, `INSERT INTO review_rounds(unit_id,round,opened_at,opened_by,note,note_by,kind,base_kind,base_at,
                   base_body,base_media) VALUES(?,?,?,?,?,?,?,?,?,?,?)`,
		unitID, r.Int("n")+1, now, actor, "", "", kind, "entered", now, row.Str("body"), media)
	return err
}

func orEmptyString(v any) any {
	if v == nil {
		return ""
	}
	return v
}
