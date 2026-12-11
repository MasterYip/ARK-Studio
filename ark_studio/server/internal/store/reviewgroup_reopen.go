// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package store

import (
	"context"
	"strconv"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/platform/clock"
	"arkstudio/go/internal/sqlitedb"
)

// openReviewGroupPendingUnitIDs returns unit IDs that are currently pending
// (non-accepted) members of an active review group (status='review').
// NeedsCards and needsYou use this to avoid showing duplicate solo cards for
// member units that are already represented by their open review group card.
func openReviewGroupPendingUnitIDs(ctx context.Context, q sqlitedb.Querier) (map[int64]bool, error) {
	out := map[int64]bool{}
	if has, err := hasReviewTables(ctx, q); err != nil || !has {
		return out, err
	}
	rows, err := sqlitedb.Query(ctx, q, `SELECT DISTINCT m.unit_id
                   FROM review_group_members m
                   JOIN review_groups g ON g.id=m.group_id
                   WHERE g.status='review' AND m.outcome!='accepted'`)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		out[r.Int("unit_id")] = true
	}
	return out, nil
}

// sentBackReviewKindForUnit resolves the review_kind to inherit when an agent
// resubmits a unit to status='review' without specifying review_kind.
// First checks any sent-back review group where this unit was sent back;
// falls back to the unit's latest closed sent-back review round.
func sentBackReviewKindForUnit(ctx context.Context, q sqlitedb.Querier, unitID int64) (string, error) {
	if has, err := hasReviewTables(ctx, q); err != nil || !has {
		return "", err
	}
	r, ok, err := sqlitedb.QueryOne(ctx, q, `SELECT g.kind
                   FROM review_group_members m
                   JOIN review_groups g ON g.id=m.group_id
                   WHERE m.unit_id=? AND g.status='sent-back' AND m.outcome='sent-back'
                   ORDER BY g.updated_at DESC, g.id DESC LIMIT 1`, unitID)
	if err != nil {
		return "", err
	}
	if ok && strings.TrimSpace(r.Str("kind")) != "" {
		return normalizeReviewKind(r.Str("kind")), nil
	}
	rr, ok, err := sqlitedb.QueryOne(ctx, q, `SELECT kind, outcome FROM review_rounds
                   WHERE unit_id=? AND closed_at IS NOT NULL
                   ORDER BY round DESC, id DESC LIMIT 1`, unitID)
	if err != nil || !ok {
		return "", err
	}
	if rr.Str("outcome") == "sent-back" && strings.TrimSpace(rr.Str("kind")) != "" {
		return normalizeReviewKind(rr.Str("kind")), nil
	}
	return "", nil
}

// syncSentBackReviewGroupsForUnit links single-unit resubmission back into any
// sent-back review group that owns this unit. When every non-archived sent-back
// member of a sent-back group has re-entered status='review', the group itself
// is automatically reopened into the next review round so it returns to Needs
// you under its original review_kind while accepted members remain accepted.
func syncSentBackReviewGroupsForUnit(w *wtx, unitID int64, uid, actor string, reviewNote *string) error {
	ctx, q := w.ctx, w.q
	if has, err := hasReviewTables(ctx, q); err != nil || !has {
		return err
	}
	groups, err := sqlitedb.Query(ctx, q, `SELECT g.*
                   FROM review_groups g
                   JOIN review_group_members m ON m.group_id=g.id
                   WHERE m.unit_id=? AND g.status='sent-back' AND m.outcome='sent-back'
                   ORDER BY g.id`, unitID)
	if err != nil || len(groups) == 0 {
		return err
	}
	now := clock.UTCNow()
	for _, g := range groups {
		gid := g.Int("id")
		rem, _, err := sqlitedb.QueryOne(ctx, q, `SELECT COUNT(*) n
                   FROM review_group_members m
                   JOIN units u ON u.id=m.unit_id
                   WHERE m.group_id=? AND u.archived=0 AND m.outcome='sent-back' AND u.status!='review'`, gid)
		if err != nil {
			return err
		}
		if rem.Int("n") > 0 {
			continue
		}
		pending, err := sqlitedb.Query(ctx, q, `SELECT m.unit_id FROM review_group_members m
                   JOIN units u ON u.id=m.unit_id
                   WHERE m.group_id=? AND u.archived=0 AND m.outcome!='accepted'`, gid)
		if err != nil {
			return err
		}
		for _, pm := range pending {
			row, err := unitRow(ctx, q, strconv.FormatInt(pm.Int("unit_id"), 10))
			if err != nil {
				return err
			}
			kind, at, body, media, err := memberBaseline(ctx, q, row)
			if err != nil {
				return err
			}
			if _, err := q.ExecContext(ctx, `UPDATE review_group_members SET outcome='', decided_at=NULL, decided_by=NULL,
                   base_kind=?, base_at=?, base_body=?, base_media=? WHERE group_id=? AND unit_id=?`,
				kind, at, body, media, gid, pm.Int("unit_id")); err != nil {
				return err
			}
		}
		note := g.Str("note")
		if reviewNote != nil && strings.TrimSpace(*reviewNote) != "" {
			note = strings.TrimSpace(*reviewNote)
		}
		round := g.Int("round") + 1
		reviewKind := normalizeReviewKind(g.Str("kind"))
		if _, err := q.ExecContext(ctx, `UPDATE review_groups SET note=?, status='review', round=?, opened_at=?, updated_at=? WHERE id=?`,
			note, round, now, now, gid); err != nil {
			return err
		}
		w.full = true
		if err := w.log(actor, "review.group.resubmit", nil, pyjson.NewObject("review", groupRef(gid), "title", g.Get("title"),
			"created_by", g.Get("created_by"), "round", round, "review_note", note, "review_kind", reviewKind,
			"auto_reopened_by", uid)); err != nil {
			return err
		}
	}
	return nil
}

// applyUnitReviewTransition inherits review_kind from prior sent-back rounds/groups,
// records the unit review round transition, and reopens any eligible sent-back review groups.
func applyUnitReviewTransition(w *wtx, unitID int64, uid, oldNeeds, needs, body, actor string, reviewNote, reviewKind *string) error {
	if needs == "review" && oldNeeds != "review" && reviewKind == nil {
		if inherited, err := sentBackReviewKindForUnit(w.ctx, w.q, unitID); err != nil {
			return err
		} else if inherited != "" {
			k := inherited
			reviewKind = &k
		}
	}
	if err := reviewTransition(w, unitID, oldNeeds, needs, body, actor, reviewNote, reviewKind); err != nil {
		return err
	}
	if needs == "review" && oldNeeds != "review" {
		return syncSentBackReviewGroupsForUnit(w, unitID, uid, actor, reviewNote)
	}
	return nil
}
