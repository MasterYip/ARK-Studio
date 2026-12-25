// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Map > Roadmap compatibility routes for stored proposals plus the legacy
// schedules.json / logs/schedules fallback (T-0866).

import (
	"errors"
	"os"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/platform/clock"
	"arkstudio/go/internal/project"
	"arkstudio/go/internal/schedules"
	"arkstudio/go/internal/store"
)

func roadmapScopeList(scopes []store.RoadmapProposalScope) []any {
	out := make([]any, 0, len(scopes))
	for _, sc := range scopes {
		out = append(out, pyjson.NewObject("scope", sc.Scope, "base_revision", sc.BaseRevision))
	}
	return out
}

func (c *reqCtx) roadmapPreviewStored(p *project.Project, prop *store.RoadmapProposal, wantScope string) (*pyjson.Object, error) {
	want := strings.TrimSpace(wantScope)
	scopes := prop.Scopes
	if len(scopes) == 0 && prop.Doc != nil {
		scopes = []store.RoadmapProposalScope{{Scope: prop.Scope, BaseRevision: prop.BaseRevision, Doc: prop.Doc}}
	}
	var chosen *store.RoadmapProposalScope
	wantCanonical := ""
	wantResolved := false
	if want != "" {
		if cur, err := p.Store.ScopedRoadmap(c.ctx, want); err == nil {
			wantCanonical = pyjson.Str(cur.Value("scope"))
			wantResolved = true
		}
		for i := range scopes {
			if scopes[i].Scope == want || (wantResolved && scopes[i].Scope == wantCanonical) {
				chosen = &scopes[i]
				break
			}
		}
		if chosen == nil {
			return nil, apiErr(404, "no roadmap proposal for scope "+want, "")
		}
	} else {
		for i := range scopes {
			if scopes[i].Scope == "" {
				chosen = &scopes[i]
				break
			}
		}
		if chosen == nil && len(scopes) > 0 {
			chosen = &scopes[0]
		}
	}
	if chosen == nil || chosen.Doc == nil {
		return nil, apiErr(400, "this run contains no roadmap proposal", "")
	}
	cur, err := p.Store.ScopedRoadmap(c.ctx, chosen.Scope)
	if err != nil {
		return nil, err
	}
	curScope := pyjson.Str(cur.Value("scope"))
	curRev, _ := cur.Value("revision").(int64)
	stale := chosen.BaseRevision != curRev
	var appliedAt any
	if prop.AppliedAt != "" {
		appliedAt = prop.AppliedAt
	}
	var reviewStatus any
	if prop.Status == store.RoadmapStatusSuperseded || prop.Status == store.RoadmapStatusRejected {
		reviewStatus = prop.Status
	} else if prop.ReviewUnit != "" {
		if u, uerr := p.Store.GetUnit(c.ctx, prop.ReviewUnit); uerr == nil && u != nil {
			if pyjson.Truthy(u.Value("archived")) {
				reviewStatus = "archived"
			} else {
				reviewStatus = pyjson.Str(u.Value("status"))
			}
		}
	}
	out := pyjson.NewObject(
		"run", prop.ID, "task", prop.SourceID, "task_name", prop.SourceName, "source_kind", prop.SourceKind,
		"scope", curScope, "base_revision", chosen.BaseRevision, "current_revision", curRev,
		"stale", stale, "applied_at", appliedAt, "applied_revision", prop.AppliedRevision,
		"review_unit", prop.ReviewUnit, "review_status", reviewStatus,
		"current", pyjson.NewObject("revision", curRev, "roadmap", cur.Value("roadmap")),
		"proposed", pyjson.NewObject("base_revision", chosen.BaseRevision, "roadmap", chosen.Doc),
	)
	if len(scopes) > 1 {
		out.Set("scopes", roadmapScopeList(scopes))
	}
	return out, nil
}

func roadmapAcceptError(err error) error {
	switch {
	case errors.Is(err, store.ErrRoadmapStale):
		return apiErr(409, err.Error(), "ROADMAP_CHANGED")
	case errors.Is(err, store.ErrRoadmapReviewClosed):
		return apiErr(409, err.Error(), codeRoadmapReviewClosed)
	case errors.Is(err, store.ErrRoadmapProposalSupersededOrRejected):
		return apiErr(409, err.Error(), codeRoadmapSuperseded)
	case errors.Is(err, store.ErrRoadmapProposalNotFound):
		return apiErr(404, "scheduled run not found", "")
	}
	return err
}

func (c *reqCtx) acceptStoredRoadmapProposal(p *project.Project, prop *store.RoadmapProposal, unitRef string) (*pyjson.Object, *pyjson.Object, error) {
	reviewUID := strings.TrimSpace(prop.ReviewUnit)
	if unitRef != "" && reviewUID != "" && unitRef != reviewUID {
		return nil, nil, apiErr(409, "unit does not belong to this roadmap suggestion", codeRoadmapUnitMismatch)
	}
	if unitRef != "" && reviewUID == "" {
		return nil, nil, apiErr(409, "this run has no review unit", codeRoadmapUnitMismatch)
	}
	if reviewUID == "" {
		reviewUID = unitRef
	}
	var unit *pyjson.Object
	if reviewUID != "" {
		u, uerr := p.Store.GetUnit(c.ctx, reviewUID)
		if uerr != nil || u == nil {
			return nil, nil, apiErr(404, "review unit not found: "+reviewUID, "")
		}
		unit = u
		if meta := unitRoadmapProposal(unit); meta != nil {
			if metaRun := pyjson.Str(meta.Value("run")); metaRun != "" && metaRun != prop.ID {
				return nil, nil, apiErr(409, "unit belongs to another roadmap suggestion", codeRoadmapUnitMismatch)
			}
		}
	}
	if prop.Status == store.RoadmapStatusSuperseded || prop.Status == store.RoadmapStatusRejected {
		return nil, nil, apiErr(409, store.ErrRoadmapProposalSupersededOrRejected.Error(), codeRoadmapSuperseded)
	}
	wasReview := false
	if unit != nil {
		status := strings.ToLower(pyjson.Str(unit.Value("status")))
		if status != "" && status != "review" && status != "done" {
			return nil, nil, apiErr(409, "the review unit is not waiting for acceptance", codeRoadmapReviewClosed)
		}
		wasReview = status == "review"
	}
	applied, err := p.Store.ApplyRoadmapProposal(c.ctx, prop.ID, c.writeActor(), c.who(p))
	if err != nil {
		return nil, nil, roadmapAcceptError(err)
	}
	if prop.SourceKind == store.RoadmapSourceSchedule {
		now := applied.AppliedAt
		if now == "" {
			now = clock.Now().UTC().Format("2006-01-02T15:04:05Z")
		}
		_ = schedules.Update(p.Path, func(f *schedules.File) error {
			for i := range f.Runs {
				if f.Runs[i].ID == prop.ID || (reviewUID != "" && f.Runs[i].Review == reviewUID) {
					f.Runs[i].AppliedAt = now
					f.Runs[i].AppliedRevision = applied.Revision
					f.Runs[i].AppliedScope = applied.Scope
				}
			}
			return nil
		})
	}
	updatedUnit := unit
	if reviewUID != "" {
		if u, uerr := p.Store.GetUnit(c.ctx, reviewUID); uerr == nil && u != nil {
			updatedUnit = u
		}
	}
	if wasReview || len(applied.SupersededUnits) > 0 {
		invalidateBoardCache()
	}
	if wasReview {
		_ = p.Store.LogActivity(c.ctx, c.writeActor(), "schedule.accept_roadmap", nil,
			pyjson.NewObject("run", prop.ID, "unit", reviewUID))
	}
	return pyjson.NewObject("run", prop.ID, "revision", applied.Revision, "scope", applied.Scope), updatedUnit, nil
}

func (c *reqCtx) acceptLegacyRoadmapProposal(p *project.Project, runID, unitRef string) (*pyjson.Object, *pyjson.Object, error) {
	f, err := schedules.Load(p.Path)
	if err != nil {
		return nil, nil, err
	}
	var targetRun *schedules.Run
	for i := range f.Runs {
		if f.Runs[i].ID == runID {
			targetRun = &f.Runs[i]
			break
		}
	}
	if targetRun == nil {
		return nil, nil, apiErr(404, "scheduled run not found: "+runID, "")
	}
	reviewUID := strings.TrimSpace(targetRun.Review)
	if unitRef != "" && reviewUID != "" && unitRef != reviewUID {
		return nil, nil, apiErr(409, "unit does not belong to this roadmap suggestion", codeRoadmapUnitMismatch)
	}
	if unitRef != "" && reviewUID == "" {
		return nil, nil, apiErr(409, "this run has no review unit", codeRoadmapUnitMismatch)
	}
	if reviewUID == "" {
		reviewUID = unitRef
	}
	var unit *pyjson.Object
	if reviewUID != "" {
		u, uerr := p.Store.GetUnit(c.ctx, reviewUID)
		if uerr != nil || u == nil {
			return nil, nil, apiErr(404, "review unit not found: "+reviewUID, "")
		}
		unit = u
		if meta := unitRoadmapProposal(unit); meta != nil {
			if metaRun := pyjson.Str(meta.Value("run")); metaRun != "" && metaRun != runID {
				return nil, nil, apiErr(409, "unit belongs to another roadmap suggestion", codeRoadmapUnitMismatch)
			}
		}
	}
	if targetRun.AppliedAt != "" {
		if unit != nil && strings.EqualFold(pyjson.Str(unit.Value("status")), "review") {
			updated, uerr := p.Store.CloseRoadmapProposalUnit(c.ctx, reviewUID, c.writeActor(), c.who(p))
			if uerr != nil {
				return nil, nil, uerr
			}
			unit = updated
			invalidateBoardCache()
		}
		return pyjson.NewObject("run", runID, "revision", targetRun.AppliedRevision, "scope", targetRun.AppliedScope), unit, nil
	}
	if targetRun.Status == "running" || targetRun.Status == "failed" {
		return nil, nil, apiErr(409, "cannot apply proposals from a "+targetRun.Status+" run", "")
	}
	if unit != nil {
		status := strings.ToLower(pyjson.Str(unit.Value("status")))
		if status != "" && status != "review" && status != "done" {
			return nil, nil, apiErr(409, "the review unit is not waiting for acceptance", codeRoadmapReviewClosed)
		}
	}
	raw, err := os.ReadFile(scheduleProposalsPath(p.Path, runID))
	if err != nil {
		return nil, nil, apiErr(404, "no saved roadmap proposal for this run", "")
	}
	parsed, err := pyjson.Loads(string(raw))
	if err != nil {
		return nil, nil, apiErr(400, "invalid saved proposal data", "")
	}
	list, _ := parsed.([]any)
	roadmapOps := latestRoadmapProposals(list)
	if len(roadmapOps) == 0 {
		return nil, nil, apiErr(400, "this run contains no roadmap proposal", "")
	}
	var appliedRev int64
	var appliedScope string
	for _, o := range roadmapOps {
		args, _ := o.Value("args").(*pyjson.Object)
		doc, base, msg := roadmapArgs(args)
		if msg != "" {
			return nil, nil, apiErr(400, msg, "")
		}
		scope := roadmapScopeArg(args)
		saved, err := p.Store.SaveScopedRoadmap(c.ctx, scope, doc, base, c.writeActor())
		if errors.Is(err, store.ErrRoadmapStale) {
			return nil, nil, apiErr(409, err.Error(), "ROADMAP_CHANGED")
		}
		if err != nil {
			return nil, nil, err
		}
		appliedRev = saved.Revision
		appliedScope = saved.Scope
	}
	now := clock.Now().UTC().Format("2006-01-02T15:04:05Z")
	if err := schedules.Update(p.Path, func(f *schedules.File) error {
		for i := range f.Runs {
			if f.Runs[i].ID == runID {
				f.Runs[i].AppliedAt = now
				f.Runs[i].AppliedRevision = appliedRev
				f.Runs[i].AppliedScope = appliedScope
				break
			}
		}
		return nil
	}); err != nil {
		return nil, nil, err
	}
	closed := false
	if unit != nil && strings.EqualFold(pyjson.Str(unit.Value("status")), "review") {
		updated, uerr := p.Store.CloseRoadmapProposalUnit(c.ctx, reviewUID, c.writeActor(), c.who(p))
		if uerr != nil {
			return nil, nil, uerr
		}
		unit = updated
		closed = true
	}
	if closed {
		invalidateBoardCache()
	}
	_ = p.Store.LogActivity(c.ctx, c.writeActor(), "schedule.accept_roadmap", nil,
		pyjson.NewObject("run", runID, "unit", reviewUID))
	return pyjson.NewObject("run", runID, "revision", appliedRev, "scope", appliedScope), unit, nil
}

// acceptRoadmapProposalCore resolves the proposal from the new table first and
// falls back to legacy schedules.json/disk data.
func (c *reqCtx) acceptRoadmapProposalCore(p *project.Project, runID, unitRef string) (*pyjson.Object, *pyjson.Object, error) {
	runID = strings.TrimSpace(runID)
	unitRef = strings.TrimSpace(unitRef)
	if !strings.HasPrefix(runID, "sr_") || strings.ContainsAny(runID, `/\.`) {
		return nil, nil, apiErr(400, "run is required", "")
	}
	backfillLegacyRoadmapProposals(c.ctx, p)
	if prop, ok, err := p.Store.GetRoadmapProposal(c.ctx, runID); err != nil {
		return nil, nil, err
	} else if ok {
		return c.acceptStoredRoadmapProposal(p, prop, unitRef)
	}
	return c.acceptLegacyRoadmapProposal(p, runID, unitRef)
}
