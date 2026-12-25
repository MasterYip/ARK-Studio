// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package store

// Acceptance, rejection and write-guard side of roadmap proposals (T-0866).
// Only ApplyRoadmapProposal (and the controlled internal close helper for
// legacy rows) may write project_roadmap or mark a proposal card done.

import (
	"context"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
	"arkstudio/go/internal/platform/clock"
	"arkstudio/go/internal/sqlitedb"
)

type roadmapInternalCtxKey struct{}

func withRoadmapProposalInternal(ctx context.Context) context.Context {
	return context.WithValue(ctx, roadmapInternalCtxKey{}, true)
}

func roadmapProposalInternal(ctx context.Context) bool {
	v, _ := ctx.Value(roadmapInternalCtxKey{}).(bool)
	return v
}

// roadmapProposalUnitUnapplied reports whether a unit carrying
// meta.roadmap_proposal is still unapplied (true when no table/row exists or
// when no applied proposal references it).
func roadmapProposalUnitUnapplied(ctx context.Context, q sqlitedb.Querier, uid string) (bool, error) {
	has, err := hasRoadmapProposalsTable(ctx, q)
	if err != nil || !has {
		return true, err
	}
	_, ok, err := sqlitedb.QueryOne(ctx, q,
		"SELECT 1 FROM roadmap_proposals WHERE review_unit=? AND status=? LIMIT 1", uid, RoadmapStatusApplied)
	if err != nil {
		return false, err
	}
	return !ok, nil
}

func roadmapProposalMarkUnitRejectedTx(w *wtx, uid string) error {
	has, err := hasRoadmapProposalsTable(w.ctx, w.q)
	if err != nil || !has {
		return err
	}
	_, err = w.q.ExecContext(w.ctx,
		"UPDATE roadmap_proposals SET status=?, updated_at=? WHERE review_unit=? AND status=?",
		RoadmapStatusRejected, roadmapProposalTimestamp(), uid, RoadmapStatusPending)
	return err
}

// RejectRoadmapProposalForUnit marks pending proposals for a unit rejected
// (used when a card is archived, which bypasses updateUnitTx).
func (s *Store) RejectRoadmapProposalForUnit(ctx context.Context, uid string) error {
	uid = strings.TrimSpace(uid)
	if uid == "" {
		return nil
	}
	return s.write(ctx, func(w *wtx) error {
		return roadmapProposalMarkUnitRejectedTx(w, uid)
	})
}

// roadmapProposalWriteGuard is called inside updateUnitTx for every generic
// unit update.  It blocks external status->done and meta tampering on
// unapplied roadmap proposal cards; send-back transitions are allowed and
// mark the proposal rejected.  Internal acceptance sets the context marker.
func roadmapProposalWriteGuard(w *wtx, row sqlitedb.Row, patch *pyjson.Object) error {
	if roadmapProposalInternal(w.ctx) {
		return nil
	}
	if roadmapProposalMetaJSON(row.Get("meta_json")) == nil {
		return nil
	}
	uid := row.Str("uid")
	unapplied, err := roadmapProposalUnitUnapplied(w.ctx, w.q, uid)
	if err != nil || !unapplied {
		return err
	}
	oldStatus := strings.ToLower(row.Str("status"))
	newStatus := oldStatus
	if patch.Has("status") {
		newStatus = strings.ToLower(pytext.Strip(pyjson.Str(patch.Value("status"))))
	}
	if patch.Has("meta") {
		return &RoadmapProposalError{
			Status:  409,
			Code:    RoadmapUseAcceptCardCode,
			Message: "This is a roadmap proposal card; preview and accept it on Map > Roadmap instead of editing its metadata.",
		}
	}
	if newStatus == "done" && oldStatus != "done" {
		return &RoadmapProposalError{
			Status:  409,
			Code:    RoadmapUseAcceptCardCode,
			Message: "This is a roadmap proposal: preview it and accept it on Map > Roadmap; use Send back or Archive to reject it.",
		}
	}
	if oldStatus == "review" && newStatus != "review" && newStatus != "done" {
		if err := roadmapProposalMarkUnitRejectedTx(w, uid); err != nil {
			return err
		}
	}
	return nil
}

// roadmapUnitRowForUpdate is unitRowAny followed by the roadmap proposal
// write guard; it keeps unitwrites.go at its grandfathered line count.
func roadmapUnitRowForUpdate(ctx context.Context, q sqlitedb.Querier, w *wtx, ref any, patch *pyjson.Object) (sqlitedb.Row, error) {
	row, err := unitRowAny(ctx, q, ref)
	if err != nil {
		return row, err
	}
	if err := roadmapProposalWriteGuard(w, row, patch); err != nil {
		return row, err
	}
	return row, nil
}

// roadmapUnitRowForArchive resolves a unit and, when it is a pending roadmap
// proposal card, marks the proposal rejected in the same transaction.
func roadmapUnitRowForArchive(ctx context.Context, w *wtx, ref any) (sqlitedb.Row, error) {
	row, err := unitRowAny(ctx, w.q, ref)
	if err != nil {
		return row, err
	}
	_ = roadmapProposalMarkUnitRejectedTx(w, row.Str("uid"))
	return row, nil
}

// RoadmapApplied is the result of applying a stored roadmap proposal.
type RoadmapApplied struct {
	ID              string
	Revision        int64
	Scope           string
	AppliedAt       string
	AppliedRevision int64
	AppliedScope    string
	AlreadyApplied  bool
	SupersededIDs   []string
	SupersededUnits []string
	Proposal        *RoadmapProposal
}

func roadmapProposalTargetsAnyScope(prop *RoadmapProposal, scopes map[string]bool) bool {
	if prop == nil || len(scopes) == 0 {
		return false
	}
	if scopes[prop.Scope] {
		return true
	}
	for _, entry := range prop.Scopes {
		if scopes[entry.Scope] {
			return true
		}
	}
	return false
}

// supersedeCompetingRoadmapProposalsTx marks every other pending proposal
// targeting any scope updated by an accepted proposal as superseded and retires
// its pending review unit (status "review" -> "archived", closing its review
// round as dismissed).  Proposals targeting only unrelated scopes stay pending.
func (s *Store) supersedeCompetingRoadmapProposalsTx(ctx context.Context, w *wtx, acceptedID, acceptedUnit string, appliedScopes map[string]bool, now, actor string, who Who) ([]string, []string, error) {
	if len(appliedScopes) == 0 {
		return nil, nil, nil
	}
	rows, err := sqlitedb.Query(ctx, w.q,
		"SELECT * FROM roadmap_proposals WHERE status=? AND id<>?",
		RoadmapStatusPending, acceptedID)
	if err != nil {
		return nil, nil, err
	}
	var supersededIDs, supersededUnits []string
	for _, row := range rows {
		other := roadmapProposalFromRow(row)
		if !roadmapProposalTargetsAnyScope(other, appliedScopes) {
			continue
		}
		if _, err := w.q.ExecContext(ctx,
			"UPDATE roadmap_proposals SET status=?, updated_at=? WHERE id=?",
			RoadmapStatusSuperseded, now, other.ID); err != nil {
			return nil, nil, err
		}
		supersededIDs = append(supersededIDs, other.ID)
		if other.ReviewUnit == "" || other.ReviewUnit == acceptedUnit {
			continue
		}
		urow, uok, err := sqlitedb.QueryOne(ctx, w.q, "SELECT status, archived FROM units WHERE uid=?", other.ReviewUnit)
		if err != nil {
			return nil, nil, err
		}
		if uok && urow.Int("archived") == 0 && strings.EqualFold(urow.Str("status"), "review") {
			oldCtx := w.ctx
			w.ctx = withRoadmapProposalInternal(oldCtx)
			_, uerr := s.updateUnitTx(w, other.ReviewUnit, pyjson.NewObject("status", "archived"), actor, who, "Save text")
			w.ctx = oldCtx
			if uerr != nil {
				return nil, nil, uerr
			}
			supersededUnits = append(supersededUnits, other.ReviewUnit)
		}
	}
	return supersededIDs, supersededUnits, nil
}

// roadmapSaveScopeInTx checks and writes one scope's roadmap inside an open
// write transaction, reusing the same validation/stale/retention rules as
// SaveScopedRoadmap.
func (s *Store) roadmapSaveScopeInTx(ctx context.Context, w *wtx, scope string, doc *pyjson.Object, base int64, actor string) (RoadmapResult, error) {
	if doc == nil {
		return RoadmapResult{}, storeErr("roadmap is required: {goal, lanes, points}")
	}
	clean, err := cleanRoadmap(doc)
	if err != nil {
		return RoadmapResult{}, err
	}
	if err := roadmapTable(ctx, w.q); err != nil {
		return RoadmapResult{}, err
	}
	sc, err := s.roadmapScopeIn(ctx, w.q, scope)
	if err != nil {
		return RoadmapResult{}, err
	}
	warnings, err := checkRoadmapIn(ctx, w.q, sc, clean, base)
	if err != nil {
		return RoadmapResult{}, err
	}
	res, err := w.q.ExecContext(ctx, "INSERT INTO project_roadmap(doc,created_by,created_at,scope) VALUES(?,?,?,?)",
		string(pyjson.Dumps(clean)), actor, clock.UTCNow(), sc.key)
	if err != nil {
		return RoadmapResult{}, err
	}
	revision, err := res.LastInsertId()
	if err != nil {
		return RoadmapResult{}, err
	}
	if _, err := w.q.ExecContext(ctx, `DELETE FROM project_roadmap WHERE scope=? AND revision NOT IN
		(SELECT revision FROM project_roadmap WHERE scope=? ORDER BY revision DESC LIMIT ?)`,
		sc.key, sc.key, roadmapKeep); err != nil {
		return RoadmapResult{}, err
	}
	detail := pyjson.NewObject("revision", revision, "points", int64(len(clean.Value("points").([]any))))
	if sc.key != "" {
		detail.Set("scope", sc.key)
	}
	if err := w.log(actor, "roadmap.update", nil, detail); err != nil {
		return RoadmapResult{}, err
	}
	return RoadmapResult{Revision: revision, Scope: sc.key, Warnings: warnings}, nil
}

// ApplyRoadmapProposal applies every scope of a stored proposal in one
// transaction, marks it applied and closes its review unit as accepted.
// Repeating it is idempotent.
func (s *Store) ApplyRoadmapProposal(ctx context.Context, id, actor string, who Who) (*RoadmapApplied, error) {
	id = strings.TrimSpace(id)
	var out RoadmapApplied
	err := s.write(ctx, func(w *wtx) error {
		if err := roadmapProposalsTable(ctx, w.q); err != nil {
			return err
		}
		row, ok, err := sqlitedb.QueryOne(ctx, w.q, "SELECT * FROM roadmap_proposals WHERE id=?", id)
		if err != nil {
			return err
		}
		if !ok {
			return ErrRoadmapProposalNotFound
		}
		prop := roadmapProposalFromRow(row)
		now := roadmapProposalTimestamp()
		if prop.Status == RoadmapStatusSuperseded || prop.Status == RoadmapStatusRejected {
			return ErrRoadmapProposalSupersededOrRejected
		}
		if prop.Status == RoadmapStatusApplied || prop.AppliedAt != "" {
			if prop.ReviewUnit != "" {
				if urow, uok, err := sqlitedb.QueryOne(ctx, w.q, "SELECT status, archived FROM units WHERE uid=?", prop.ReviewUnit); err != nil {
					return err
				} else if uok && urow.Int("archived") == 0 && strings.EqualFold(urow.Str("status"), "review") {
					oldCtx := w.ctx
					w.ctx = withRoadmapProposalInternal(oldCtx)
					_, uerr := s.updateUnitTx(w, prop.ReviewUnit, pyjson.NewObject("status", "done"), actor, who, "Save text")
					w.ctx = oldCtx
					if uerr != nil {
						return uerr
					}
				}
			}
			out = RoadmapApplied{ID: prop.ID, Revision: prop.AppliedRevision, Scope: prop.AppliedScope,
				AppliedAt: prop.AppliedAt, AppliedRevision: prop.AppliedRevision, AppliedScope: prop.AppliedScope,
				AlreadyApplied: true, Proposal: prop}
			return nil
		}
		if prop.ReviewUnit != "" {
			urow, uok, err := sqlitedb.QueryOne(ctx, w.q, "SELECT status, archived FROM units WHERE uid=?", prop.ReviewUnit)
			if err != nil {
				return err
			}
			if !uok {
				return storeErr("review unit not found: %s", prop.ReviewUnit)
			}
			status := strings.ToLower(urow.Str("status"))
			if urow.Int("archived") != 0 || (status != "" && status != "review" && status != "done") {
				return ErrRoadmapReviewClosed
			}
		}
		scopes := prop.Scopes
		if len(scopes) == 0 && prop.Doc != nil {
			scopes = []RoadmapProposalScope{{Scope: prop.Scope, BaseRevision: prop.BaseRevision, Doc: prop.Doc}}
		}
		if len(scopes) == 0 {
			return storeErr("this run contains no roadmap proposal")
		}
		var appliedRev int64
		var appliedScope string
		appliedScopes := map[string]bool{}
		for _, entry := range scopes {
			if entry.Doc == nil {
				continue
			}
			saved, err := s.roadmapSaveScopeInTx(ctx, w, entry.Scope, entry.Doc, entry.BaseRevision, actor)
			if err != nil {
				return err
			}
			appliedRev, appliedScope = saved.Revision, saved.Scope
			appliedScopes[saved.Scope] = true
		}
		if _, err := w.q.ExecContext(ctx, `UPDATE roadmap_proposals SET status=?, applied_at=?, applied_revision=?,
			applied_scope=?, updated_at=? WHERE id=?`,
			RoadmapStatusApplied, now, appliedRev, appliedScope, now, prop.ID); err != nil {
			return err
		}
		if prop.ReviewUnit != "" {
			urow, uok, err := sqlitedb.QueryOne(ctx, w.q, "SELECT status FROM units WHERE uid=?", prop.ReviewUnit)
			if err != nil {
				return err
			}
			if uok && strings.EqualFold(urow.Str("status"), "review") {
				oldCtx := w.ctx
				w.ctx = withRoadmapProposalInternal(oldCtx)
				_, uerr := s.updateUnitTx(w, prop.ReviewUnit, pyjson.NewObject("status", "done"), actor, who, "Save text")
				w.ctx = oldCtx
				if uerr != nil {
					return uerr
				}
			}
		}
		supersededIDs, supersededUnits, err := s.supersedeCompetingRoadmapProposalsTx(ctx, w, prop.ID, prop.ReviewUnit, appliedScopes, now, actor, who)
		if err != nil {
			return err
		}
		prop.Status, prop.AppliedAt, prop.AppliedRevision, prop.AppliedScope, prop.UpdatedAt = RoadmapStatusApplied, now, appliedRev, appliedScope, now
		out = RoadmapApplied{ID: prop.ID, Revision: appliedRev, Scope: appliedScope,
			AppliedAt: now, AppliedRevision: appliedRev, AppliedScope: appliedScope,
			SupersededIDs: supersededIDs, SupersededUnits: supersededUnits, Proposal: prop}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// CloseRoadmapProposalUnit closes a roadmap proposal review unit as accepted
// through the controlled internal path (legacy applied runs and idempotent
// repeats, or the acceptance transaction may call the internal helper).
func (s *Store) CloseRoadmapProposalUnit(ctx context.Context, uid, actor string, who Who) (*pyjson.Object, error) {
	uid = strings.TrimSpace(uid)
	if uid == "" {
		return nil, nil
	}
	err := s.write(ctx, func(w *wtx) error {
		oldCtx := w.ctx
		w.ctx = withRoadmapProposalInternal(oldCtx)
		_, err := s.updateUnitTx(w, uid, pyjson.NewObject("status", "done"), actor, who, "Save text")
		w.ctx = oldCtx
		return err
	})
	if err != nil {
		return nil, err
	}
	return s.GetUnit(ctx, uid)
}
