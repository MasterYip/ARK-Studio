// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/project"
	"arkstudio/go/internal/schedules"
	"arkstudio/go/internal/store"
)

const roadmapSuggestWrapUpPrompt = "你已经收集了足够信息。请立即根据已读到的项目进展调用一次 save_roadmap 提交完整的路线图建议文档（base_revision 使用 get_roadmap 返回的 revision）；确实没有新增关键转折时再直接回复“路线图无需更新”并简要说明，不要再继续调研。"

func isRoadmapScheduleTask(t schedules.Task) bool {
	return t.Template == schedules.RoadmapTemplate || t.Template == schedules.LineRoadmapTemplate
}

func scheduleProposalsPath(projectPath, runID string) string {
	return filepath.Join(projectPath, "logs", "schedules", runID+".proposals.json")
}

func saveRunProposals(projectPath, runID string, proposals []any) {
	if len(proposals) == 0 {
		return
	}
	dir := filepath.Join(projectPath, "logs", "schedules")
	if os.MkdirAll(dir, 0o755) != nil {
		return
	}
	if raw := pyjson.Dumps(proposals); len(raw) > 0 {
		_ = os.WriteFile(scheduleProposalsPath(projectPath, runID), raw, 0o644)
	}
}

// latestRoadmapProposals keeps only the last save_roadmap proposal per scope so
// warning-driven refinements in a single suggest run supersede earlier drafts
// instead of self-conflicting on base_revision when applied.
func latestRoadmapProposals(proposals []any) []*pyjson.Object {
	idxByScope := map[string]int{}
	var out []*pyjson.Object
	for _, item := range proposals {
		o, _ := item.(*pyjson.Object)
		if o == nil || pyjson.Str(o.Value("op")) != "save_roadmap" {
			continue
		}
		args, _ := o.Value("args").(*pyjson.Object)
		scope := strings.TrimSpace(roadmapScopeArg(args))
		if pos, exists := idxByScope[scope]; exists {
			out[pos] = o
			continue
		}
		idxByScope[scope] = len(out)
		out = append(out, o)
	}
	return out
}

func hasRoadmapProposal(proposals []any) bool {
	return len(latestRoadmapProposals(proposals)) > 0
}

// summarizeProposals builds a concise human-readable line for the Runs panel.
func summarizeProposals(proposals []any) string {
	if len(proposals) == 0 {
		return ""
	}
	if rms := latestRoadmapProposals(proposals); len(rms) > 0 {
		o := rms[len(rms)-1]
		args, _ := o.Value("args").(*pyjson.Object)
		doc, _ := args.Value("roadmap").(*pyjson.Object)
		var lanes, points []any
		if doc != nil {
			lanes, _ = doc.Value("lanes").([]any)
			points, _ = doc.Value("points").([]any)
		}
		var names []string
		for _, lv := range lanes {
			if lo, ok := lv.(*pyjson.Object); ok {
				if n := strings.TrimSpace(pyjson.Str(lo.Value("name"))); n != "" {
					names = append(names, n)
				}
			}
		}
		where := "路线图"
		if scope := singleLineText(roadmapScopeArg(args)); scope != "" {
			where = fmt.Sprintf("路线图（%s）", scope)
		}
		if len(names) > 0 {
			preview := strings.Join(names[:min(4, len(names))], "、")
			if len(names) > 4 {
				preview += " 等"
			}
			return fmt.Sprintf("建议更新%s：%d 条主线（%s）、%d 个关键点", where, len(lanes), preview, len(points))
		}
		return fmt.Sprintf("建议更新%s：%d 行、%d 个点", where, len(lanes), len(points))
	}
	first := proposalLine(proposals[0])
	if len(proposals) == 1 {
		return first
	}
	return fmt.Sprintf("共 %d 项建议：%s 等", len(proposals), first)
}

// writeRoadmapProposalPreview writes a readable Markdown breakdown of lanes
// and key points for save_roadmap proposals inside the review artifact.
func writeRoadmapProposalPreview(b *strings.Builder, op any) {
	o, _ := op.(*pyjson.Object)
	if o == nil || pyjson.Str(o.Value("op")) != "save_roadmap" {
		return
	}
	args, _ := o.Value("args").(*pyjson.Object)
	doc, _ := args.Value("roadmap").(*pyjson.Object)
	if doc == nil {
		return
	}
	lanes, _ := doc.Value("lanes").([]any)
	points, _ := doc.Value("points").([]any)
	byLane := map[string][]*pyjson.Object{}
	for _, pv := range points {
		if po, ok := pv.(*pyjson.Object); ok {
			lid := pyjson.Str(po.Value("lane"))
			byLane[lid] = append(byLane[lid], po)
		}
	}
	for _, lv := range lanes {
		lo, ok := lv.(*pyjson.Object)
		if !ok {
			continue
		}
		lid := pyjson.Str(lo.Value("id"))
		name := singleLineText(pyjson.Str(lo.Value("name")))
		nowTxt := singleLineText(pyjson.Str(lo.Value("now")))
		nextTxt := singleLineText(pyjson.Str(lo.Value("next")))
		pts := byLane[lid]
		b.WriteString(fmt.Sprintf("   - **%s**（%d 个点）", name, len(pts)))
		if nowTxt != "" {
			b.WriteString(" · 当前：" + truncate(nowTxt, 80))
		}
		if nextTxt != "" {
			b.WriteString(" · 下步：" + truncate(nextTxt, 80))
		}
		b.WriteString("\n")
		for i, po := range pts {
			if i >= 6 {
				b.WriteString(fmt.Sprintf("     - … 其余 %d 个点见下方完整 JSON\n", len(pts)-i))
				break
			}
			var extra string
			if bname := singleLineText(pyjson.Str(po.Value("branch_name"))); bname != "" {
				extra += fmt.Sprintf("（支线：%s）", truncate(bname, 24))
			}
			if fromList, _ := po.Value("from").([]any); len(fromList) >= 2 {
				var fids []string
				for _, fv := range fromList {
					if fs := singleLineText(pyjson.Str(fv)); fs != "" {
						fids = append(fids, fs)
					}
				}
				if len(fids) >= 2 {
					extra += " ← 合流自 " + strings.Join(fids, " + ")
				}
			}
			b.WriteString(fmt.Sprintf("     - `%s` [%s] %s%s\n",
				singleLineText(pyjson.Str(po.Value("date"))),
				singleLineText(pyjson.Str(po.Value("kind"))),
				truncate(singleLineText(pyjson.Str(po.Value("label"))), 80),
				extra))
		}
	}
}

// applyRoadmapProposal is the legacy Settings > Schedules apply_roadmap
// compatibility action (T-0822): it delegates to the same human-only
// acceptance path and closes the review unit instead of leaving it dangling.
func (c *reqCtx) applyRoadmapProposal(p *project.Project, runID string) (*pyjson.Object, error) {
	if err := c.requireHumanRoadmapConfirm(); err != nil {
		return nil, err
	}
	applied, _, err := c.acceptRoadmapProposalCore(p, runID, "")
	if err != nil {
		return nil, err
	}
	return applied, nil
}

// roadmapProposalMetaForRun records which run/scope/base revision a roadmap
// suggestion review unit belongs to (T-0818), so Home/Needs cards can jump to
// Map > Roadmap for acceptance instead of a generic review unit.
func roadmapProposalMetaForRun(t schedules.Task, run schedules.Run, proposals []any) *pyjson.Object {
	rms := latestRoadmapProposals(proposals)
	if len(rms) == 0 {
		return nil
	}
	scopes := []any{}
	primaryScope := ""
	primaryBase := int64(0)
	hasPrimary := false
	for _, o := range rms {
		args, _ := o.Value("args").(*pyjson.Object)
		doc, base, msg := roadmapArgs(args)
		if msg != "" || doc == nil {
			continue
		}
		scope := roadmapScopeArg(args)
		scopes = append(scopes, pyjson.NewObject("scope", scope, "base_revision", base))
		if scope == "" || !hasPrimary {
			primaryScope, primaryBase, hasPrimary = scope, base, true
		}
	}
	if len(scopes) == 0 {
		return nil
	}
	return pyjson.NewObject("run", run.ID, "task", t.ID, "scope", primaryScope, "base_revision", primaryBase, "scopes", scopes)
}

// unitRoadmapProposal returns the roadmap_proposal meta of a unit, when any.
func unitRoadmapProposal(unit *pyjson.Object) *pyjson.Object {
	if unit == nil {
		return nil
	}
	meta, _ := unit.Value("meta").(*pyjson.Object)
	if meta == nil {
		return nil
	}
	p, _ := meta.Value("roadmap_proposal").(*pyjson.Object)
	return p
}

// roadmapPreviewGet answers GET /api/project/schedules?action=roadmap_preview&run=.
func (c *reqCtx) roadmapPreviewGet(p *project.Project) error {
	out, err := c.roadmapPreview(p, c.query.First("run", ""), c.query.First("scope", ""))
	if err != nil {
		return err
	}
	c.ok(out)
	return nil
}

// roadmapPreview reads a run's stored proposal (new table first, legacy
// schedules.json + disk proposals fallback) and compares it with the current
// roadmap of its scope, without writing anything.
func (c *reqCtx) roadmapPreview(p *project.Project, runID, wantScope string) (*pyjson.Object, error) {
	runID = strings.TrimSpace(runID)
	if !strings.HasPrefix(runID, "sr_") || strings.ContainsAny(runID, `/\.`) {
		return nil, apiErr(400, "run is required", "")
	}
	backfillLegacyRoadmapProposals(c.ctx, p)
	if prop, ok, err := p.Store.GetRoadmapProposal(c.ctx, runID); err != nil {
		return nil, err
	} else if ok {
		return c.roadmapPreviewStored(p, prop, wantScope)
	}
	return c.roadmapPreviewLegacy(p, runID, wantScope)
}

func (c *reqCtx) roadmapPreviewLegacy(p *project.Project, runID, wantScope string) (*pyjson.Object, error) {
	runID = strings.TrimSpace(runID)
	if !strings.HasPrefix(runID, "sr_") || strings.ContainsAny(runID, `/\.`) {
		return nil, apiErr(400, "run is required", "")
	}
	f, err := schedules.Load(p.Path)
	if err != nil {
		return nil, err
	}
	var targetRun *schedules.Run
	for i := range f.Runs {
		if f.Runs[i].ID == runID {
			targetRun = &f.Runs[i]
			break
		}
	}
	if targetRun == nil {
		return nil, apiErr(404, "scheduled run not found: "+runID, "")
	}
	raw, err := os.ReadFile(scheduleProposalsPath(p.Path, runID))
	if err != nil {
		return nil, apiErr(404, "no saved roadmap proposal for this run", "")
	}
	parsed, err := pyjson.Loads(string(raw))
	if err != nil {
		return nil, apiErr(400, "invalid saved proposal data", "")
	}
	list, _ := parsed.([]any)
	ops := latestRoadmapProposals(list)
	if len(ops) == 0 {
		return nil, apiErr(400, "this run contains no roadmap proposal", "")
	}
	wantScope = strings.TrimSpace(wantScope)
	var chosen *pyjson.Object
	scopes := []any{}
	for _, o := range ops {
		args, _ := o.Value("args").(*pyjson.Object)
		doc, base, msg := roadmapArgs(args)
		if msg != "" || doc == nil {
			continue
		}
		scope := roadmapScopeArg(args)
		scopes = append(scopes, pyjson.NewObject("scope", scope, "base_revision", base))
		if wantScope != "" {
			if chosen == nil && scope == wantScope {
				chosen = o
			}
		} else if scope == "" && chosen == nil {
			chosen = o
		}
	}
	if wantScope != "" && chosen == nil {
		return nil, apiErr(404, "no roadmap proposal for scope "+wantScope, "")
	}
	if chosen == nil && len(ops) > 0 {
		chosen = ops[0]
	}
	if chosen == nil {
		return nil, apiErr(400, "this run contains no roadmap proposal", "")
	}
	args, _ := chosen.Value("args").(*pyjson.Object)
	doc, base, msg := roadmapArgs(args)
	if msg != "" {
		return nil, apiErr(400, msg, "")
	}
	scope := roadmapScopeArg(args)
	cur, err := p.Store.ScopedRoadmap(c.ctx, scope)
	if err != nil {
		return nil, err
	}
	curScope := pyjson.Str(cur.Value("scope"))
	curRev, _ := cur.Value("revision").(int64)
	stale := base != curRev
	var appliedAt any
	if targetRun.AppliedAt != "" {
		appliedAt = targetRun.AppliedAt
	}
	var reviewStatus any
	if targetRun.Review != "" {
		if u, uerr := p.Store.GetUnit(c.ctx, targetRun.Review); uerr == nil && u != nil {
			if pyjson.Truthy(u.Value("archived")) {
				reviewStatus = "archived"
			} else {
				reviewStatus = pyjson.Str(u.Value("status"))
			}
		}
	}
	out := pyjson.NewObject(
		"run", runID, "task", targetRun.Task, "task_name", targetRun.Name, "source_kind", store.RoadmapSourceSchedule,
		"scope", curScope, "base_revision", base, "current_revision", curRev,
		"stale", stale, "applied_at", appliedAt, "applied_revision", targetRun.AppliedRevision,
		"review_unit", targetRun.Review, "review_status", reviewStatus,
		"current", pyjson.NewObject("revision", curRev, "roadmap", cur.Value("roadmap")),
		"proposed", pyjson.NewObject("base_revision", base, "roadmap", doc),
	)
	if len(scopes) > 1 {
		out.Set("scopes", scopes)
	}
	return out, nil
}

// acceptRoadmapProposal is the dedicated Map > Roadmap acceptance for a
// roadmap proposal: only a real human surface may call it (T-0866); it
// applies every scope atomically, closes the review unit and syncs
// schedules.json for schedule runs.  Repeating it is idempotent.
func (c *reqCtx) acceptRoadmapProposal(p *project.Project, runID, unitRef string) (*pyjson.Object, *pyjson.Object, error) {
	if err := c.requireHumanRoadmapConfirm(); err != nil {
		return nil, nil, err
	}
	return c.acceptRoadmapProposalCore(p, runID, unitRef)
}
