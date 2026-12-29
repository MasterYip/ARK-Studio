// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Compatibility adapter for roadmap proposals (T-0866): Web and shipped
// Android T-0822 clients discover pending proposals through
// GET /api/project/schedules runs[] and accept them through
// POST accept_roadmap.  This file merges stored proposals into the old
// schedules.json payload shape and idempotently backfills legacy pending
// runs from schedules.json + logs/schedules/<id>.proposals.json.

import (
	"context"
	"os"
	"strings"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/project"
	"arkstudio/go/internal/schedules"
	"arkstudio/go/internal/store"
)

type roadmapUnitInfo struct {
	exists   bool
	status   string
	archived bool
}

type roadmapPendingProposal struct {
	Proposal *store.RoadmapProposal
}

func roadmapProposalFromLegacyRun(p *project.Project, run schedules.Run) *store.RoadmapProposal {
	if !run.CanApplyRoadmap || run.Review == "" || run.AppliedAt != "" {
		return nil
	}
	if run.Status != "ok" && run.Status != "stopped" {
		return nil
	}
	raw, err := os.ReadFile(scheduleProposalsPath(p.Path, run.ID))
	if err != nil {
		return nil
	}
	parsed, err := pyjson.Loads(string(raw))
	if err != nil {
		return nil
	}
	list, _ := parsed.([]any)
	var scopes []store.RoadmapProposalScope
	primaryRaw := ""
	primaryBase := int64(0)
	hasPrimary := false
	for _, o := range latestRoadmapProposals(list) {
		args, _ := o.Value("args").(*pyjson.Object)
		doc, base, msg := roadmapArgs(args)
		if msg != "" || doc == nil {
			continue
		}
		sraw := strings.TrimSpace(roadmapScopeArg(args))
		scopes = append(scopes, store.RoadmapProposalScope{Scope: sraw, BaseRevision: base, Doc: doc})
		if sraw == "" || !hasPrimary {
			if !hasPrimary || sraw == "" {
				primaryRaw, primaryBase, hasPrimary = sraw, base, true
			}
		}
	}
	if len(scopes) == 0 {
		return nil
	}
	primaryDoc := scopes[0].Doc
	for _, sc := range scopes {
		if strings.TrimSpace(sc.Scope) == primaryRaw {
			primaryDoc = sc.Doc
			break
		}
	}
	created := run.StartedAt
	if created == "" {
		created = run.FinishedAt
	}
	return &store.RoadmapProposal{
		ID: run.ID, SourceKind: store.RoadmapSourceSchedule, SourceID: run.Task, SourceName: run.Name,
		Scope: primaryRaw, BaseRevision: primaryBase, Doc: primaryDoc, Summary: run.ProposalSummary,
		ReviewUnit: run.Review, Scopes: scopes, CreatedAt: created, UpdatedAt: created,
		Status: store.RoadmapStatusPending,
	}
}

// backfillLegacyRoadmapProposals copies legacy pending schedule runs into
// roadmap_proposals once (idempotent by run id).
func backfillLegacyRoadmapProposals(ctx context.Context, p *project.Project) {
	if p == nil || p.Store == nil {
		return
	}
	f, err := schedules.Load(p.Path)
	if err != nil || len(f.Runs) == 0 {
		return
	}
	var items []*store.RoadmapProposal
	for _, run := range f.Runs {
		if !run.CanApplyRoadmap || run.Review == "" || run.AppliedAt != "" {
			continue
		}
		if u, err := p.Store.GetUnit(ctx, run.Review); err != nil || u == nil || pyjson.Truthy(u.Value("archived")) ||
			!strings.EqualFold(pyjson.Str(u.Value("status")), "review") {
			continue
		}
		if item := roadmapProposalFromLegacyRun(p, run); item != nil {
			items = append(items, item)
		}
	}
	if len(items) == 0 {
		return
	}
	_ = p.Store.BackfillRoadmapProposals(ctx, items)
}

func (c *reqCtx) roadmapCompatSnapshot(ctx context.Context, p *project.Project, f *schedules.File) ([]roadmapPendingProposal, map[string]roadmapUnitInfo, map[string]string) {
	backfillLegacyRoadmapProposals(ctx, p)
	unitInfo := map[string]roadmapUnitInfo{}
	proposalStatus := map[string]string{}
	addUnit := func(uid string) {
		uid = strings.TrimSpace(uid)
		if uid == "" {
			return
		}
		if _, ok := unitInfo[uid]; ok {
			return
		}
		u, err := p.Store.GetUnit(ctx, uid)
		if err != nil || u == nil {
			unitInfo[uid] = roadmapUnitInfo{}
			return
		}
		unitInfo[uid] = roadmapUnitInfo{exists: true, status: strings.ToLower(pyjson.Str(u.Value("status"))),
			archived: pyjson.Truthy(u.Value("archived"))}
	}
	var pending []roadmapPendingProposal
	rows, err := p.Store.ListPendingRoadmapProposals(ctx)
	if err == nil {
		for _, pr := range rows {
			addUnit(pr.ReviewUnit)
			info := unitInfo[pr.ReviewUnit]
			if pr.ReviewUnit == "" || !info.exists || info.archived || info.status != "review" {
				continue
			}
			pending = append(pending, roadmapPendingProposal{Proposal: pr})
			proposalStatus[pr.ID] = store.RoadmapStatusPending
		}
	}
	for _, run := range f.Runs {
		if run.Review != "" {
			addUnit(run.Review)
		}
		if run.CanApplyRoadmap || run.Review != "" {
			if pr, ok, err := p.Store.GetRoadmapProposal(ctx, run.ID); err == nil && ok {
				proposalStatus[run.ID] = pr.Status
			}
		}
	}
	return pending, unitInfo, proposalStatus
}

func (c *reqCtx) schedulesPayloadWithRoadmap(ctx context.Context, p *project.Project, f *schedules.File, canEdit bool, keyReason, keyEnv string, now time.Time) *pyjson.Object {
	pending, unitInfo, proposalStatus := c.roadmapCompatSnapshot(ctx, p, f)
	payload := schedulesPayloadMerged(f, canEdit, keyReason, keyEnv, now, pending, unitInfo, proposalStatus)
	if c.app != nil && c.app.Auth() != nil && payload != nil {
		if runs, ok := payload.Value("runs").([]any); ok {
			viewer := c.actor()
			filtered := make([]any, 0, len(runs))
			for _, raw := range runs {
				if o, ok := raw.(*pyjson.Object); ok && o != nil &&
					pyjson.Truthy(o.Value("owner_only")) && !sameActor(viewer, pyjson.Str(o.Value("owner"))) {
					continue
				}
				filtered = append(filtered, raw)
			}
			payload.Set("runs", filtered)
		}
	}
	return payload
}

func isRoadmapProposalRunPending(o *pyjson.Object) bool {
	if o == nil {
		return false
	}
	if !pyjson.Truthy(o.Value("can_apply_roadmap")) {
		return false
	}
	if v := o.Value("applied_at"); v != nil && strings.TrimSpace(pyjson.Str(v)) != "" {
		return false
	}
	return true
}

func buildRoadmapRuns(f *schedules.File, pending []roadmapPendingProposal, unitInfo map[string]roadmapUnitInfo, proposalStatus map[string]string) []any {
	realByID := map[string]schedules.Run{}
	for _, run := range f.Runs {
		realByID[run.ID] = run
	}
	synthetic := map[string]bool{}
	runs := []any{}
	for _, pv := range pending {
		pr := pv.Proposal
		if pr == nil || pr.ID == "" || pr.ReviewUnit == "" {
			continue
		}
		var obj *pyjson.Object
		if real, ok := realByID[pr.ID]; ok {
			if converted, ok := scheduleJSON(real).(*pyjson.Object); ok {
				obj = converted
			}
		}
		if obj == nil {
			obj = pyjson.NewObject("id", pr.ID, "task", pr.SourceID, "name", pr.SourceName,
				"trigger", pr.SourceKind, "mode", "suggest", "status", "ok",
				"owner", pr.CreatedBy, "started_at", pr.CreatedAt, "finished_at", pr.UpdatedAt,
				"review", pr.ReviewUnit, "proposal_summary", pr.Summary,
				"can_apply_roadmap", true, "steps", int64(0), "tokens", int64(0),
				"writes", int64(0), "proposals", int64(1))
		}
		if pr.SourceID != "" {
			obj.Set("task", pr.SourceID)
		}
		if pr.SourceName != "" {
			obj.Set("name", pr.SourceName)
		}
		obj.Set("mode", "suggest").Set("status", "ok").Set("review", pr.ReviewUnit)
		if pr.Summary != "" || !pyjson.Truthy(obj.Value("proposal_summary")) {
			obj.Set("proposal_summary", pr.Summary)
		}
		obj.Set("can_apply_roadmap", true).Set("applied_at", nil).Set("applied_revision", int64(0))
		if strings.TrimSpace(pyjson.Str(obj.Value("started_at"))) == "" {
			obj.Set("started_at", pr.CreatedAt)
		}
		if strings.TrimSpace(pyjson.Str(obj.Value("finished_at"))) == "" {
			finished := pr.UpdatedAt
			if finished == "" {
				finished = pr.CreatedAt
			}
			obj.Set("finished_at", finished)
		}
		runs = append(runs, obj)
		synthetic[pr.ID] = true
	}
	compat := unitInfo != nil || proposalStatus != nil
	added := 0
	for i := len(f.Runs) - 1; i >= 0 && added < 30; i-- {
		run := f.Runs[i]
		if synthetic[run.ID] {
			continue
		}
		o, ok := scheduleJSON(run).(*pyjson.Object)
		if !ok {
			continue
		}
		if compat && run.Review != "" && isRoadmapProposalRunPending(o) {
			if st := proposalStatus[run.ID]; st != "" && st != store.RoadmapStatusPending {
				o.Set("can_apply_roadmap", false)
			} else if info, ok := unitInfo[run.Review]; !ok || !info.exists || info.archived || info.status != "review" {
				o.Set("can_apply_roadmap", false)
			}
		}
		runs = append(runs, o)
		added++
	}
	return runs
}
