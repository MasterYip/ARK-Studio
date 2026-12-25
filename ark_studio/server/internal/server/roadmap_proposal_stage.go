// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Shared roadmap proposal staging for all three producers (T-0866): the
// scheduled task, the coding-agent HTTP endpoint and the interactive
// Assistant tool all build the same review card content and call
// Store.StageRoadmapProposal, which validates/stages transactionally.

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"arkstudio/go/internal/chat"
	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
	"arkstudio/go/internal/platform/clock"
	"arkstudio/go/internal/project"
	"arkstudio/go/internal/schedules"
	"arkstudio/go/internal/store"
)

type roadmapProposalStageRequest struct {
	ID           string
	SourceKind   string
	SourceID     string
	SourceName   string
	Scope        string
	BaseRevision int64
	Doc          *pyjson.Object
	Scopes       []store.RoadmapProposalScope
	Summary      string
	Proposals    []any
	Assignee     string
	Actor        string
	Who          store.Who
}

type roadmapProposalStageResult struct {
	Proposal *store.RoadmapProposal
	Unit     *pyjson.Object
	Warnings []string
	Created  bool
}

func roadmapProposalOp(scope string, base int64, doc *pyjson.Object) *pyjson.Object {
	return pyjson.NewObject("op", "save_roadmap", "args",
		pyjson.NewObject("base_revision", base, "scope", scope, "roadmap", doc))
}

func roadmapSummaryForScope(scope string, base int64, doc *pyjson.Object) string {
	if doc == nil {
		return ""
	}
	return summarizeProposals([]any{roadmapProposalOp(scope, base, doc)})
}

// roadmapProposalScopesFromOps reads the latest save_roadmap per scope from a
// scheduled run's proposals, keeping the original raw scope for primary
// selection and the doc/base for staging.
func roadmapProposalScopesFromOps(proposals []any) ([]store.RoadmapProposalScope, string, int64, string) {
	ops := latestRoadmapProposals(proposals)
	var scopes []store.RoadmapProposalScope
	primaryRaw := ""
	primaryBase := int64(0)
	hasPrimary := false
	for _, o := range ops {
		args, _ := o.Value("args").(*pyjson.Object)
		doc, base, msg := roadmapArgs(args)
		if msg != "" || doc == nil {
			continue
		}
		raw := strings.TrimSpace(roadmapScopeArg(args))
		scopes = append(scopes, store.RoadmapProposalScope{Scope: raw, BaseRevision: base, Doc: doc})
		if raw == "" || !hasPrimary {
			if !hasPrimary || raw == "" {
				primaryRaw, primaryBase, hasPrimary = raw, base, true
			}
		}
	}
	return scopes, primaryRaw, primaryBase, summarizeProposals(proposals)
}

func roadmapProposalUnitTitle(kind, sourceName string) string {
	name := singleLineText(sourceName)
	if name == "" {
		name = "ARK"
	}
	date := clock.Now().UTC().Format("2006-01-02")
	if kind == store.RoadmapSourceSchedule {
		return truncate(fmt.Sprintf("定时任务建议：%s · %s", name, date), 240)
	}
	return truncate(fmt.Sprintf("路线图修改建议：%s · %s", name, date), 240)
}

func roadmapProposalUnitNote(kind, sourceName string) string {
	name := truncate(singleLineText(sourceName), 60)
	if name == "" {
		name = "ARK"
	}
	if kind == store.RoadmapSourceSchedule {
		return fmt.Sprintf("看 [建议的改动](#changes)：定时任务「%s」生成了路线图更新建议（尚未写入）；请到「地图 › 路线图」页对照当前与建议路线图，点击「接受并更新路线图」一键写入；退回或批注可通过该审阅节点进行。", name)
	}
	return fmt.Sprintf("看 [改动摘要](#changes)：%s 提交了路线图修改建议（尚未写入）；请到「地图 › 路线图」页对照当前与建议路线图，点击「接受并更新路线图」确认。退回或归档即拒绝该建议。", name)
}

func roadmapProposalUnitBody(req roadmapProposalStageRequest, scopes []store.RoadmapProposalScope) string {
	var b strings.Builder
	if req.SourceKind == store.RoadmapSourceSchedule {
		b.WriteString("## 建议的改动 {#changes}\n\n")
	} else {
		b.WriteString("## 改动摘要 {#changes}\n\n")
	}
	summary := strings.TrimSpace(req.Summary)
	if summary == "" {
		summary = "建议更新路线图（尚未写入）。"
	}
	b.WriteString(summary)
	b.WriteString("\n\n")
	if len(scopes) > 0 {
		for _, sc := range scopes {
			if sc.Doc == nil {
				continue
			}
			op := roadmapProposalOp(sc.Scope, sc.BaseRevision, sc.Doc)
			b.WriteString(fmt.Sprintf("- %s（基于修订 %d；尚未写入）\n", proposalLine(op), sc.BaseRevision))
			writeRoadmapProposalPreview(&b, op)
		}
		b.WriteString("\n## 完整路线图文档 {#roadmap}\n\n```json\n")
		list := make([]any, 0, len(scopes))
		for _, sc := range scopes {
			if sc.Doc == nil {
				continue
			}
			list = append(list, pyjson.NewObject("scope", sc.Scope, "base_revision", sc.BaseRevision, "roadmap", sc.Doc))
		}
		b.Write(pyjson.Dumps(list))
		b.WriteString("\n```\n")
	}
	if req.SourceKind == store.RoadmapSourceSchedule && len(req.Proposals) > 0 {
		b.WriteString("\n## 全部建议 {#proposals}\n\n")
		for i, op := range req.Proposals {
			b.WriteString(fmt.Sprintf("%d. %s\n", i+1, proposalLine(op)))
		}
	}
	return truncate(b.String(), 190_000)
}

func stageRoadmapProposal(ctx context.Context, p *project.Project, req roadmapProposalStageRequest) (*roadmapProposalStageResult, error) {
	scopes := req.Scopes
	if len(scopes) == 0 && req.Doc != nil {
		scopes = []store.RoadmapProposalScope{{Scope: req.Scope, BaseRevision: req.BaseRevision, Doc: req.Doc}}
	}
	if req.Summary == "" && len(scopes) > 0 {
		primary := scopes[0]
		for _, sc := range scopes {
			if strings.TrimSpace(sc.Scope) == "" {
				primary = sc
				break
			}
		}
		req.Summary = roadmapSummaryForScope(primary.Scope, primary.BaseRevision, primary.Doc)
	}
	if req.SourceName == "" {
		req.SourceName = req.SourceID
	}
	origin := req.SourceKind
	if origin != store.RoadmapSourceSchedule && origin != store.RoadmapSourceAgent && origin != store.RoadmapSourceAssistant {
		origin = store.RoadmapSourceAssistant
	}
	req.Scopes = scopes
	stage := store.RoadmapProposalStage{
		ID: req.ID, SourceKind: req.SourceKind, SourceID: req.SourceID, SourceName: req.SourceName,
		Scope: req.Scope, BaseRevision: req.BaseRevision, Doc: req.Doc, Scopes: scopes,
		Summary:   strings.TrimSpace(req.Summary),
		UnitTitle: roadmapProposalUnitTitle(req.SourceKind, req.SourceName),
		UnitBody:  roadmapProposalUnitBody(req, scopes),
		UnitNote:  roadmapProposalUnitNote(req.SourceKind, req.SourceName),
		Assignee:  strings.TrimSpace(req.Assignee),
		Actor:     req.Actor, Who: req.Who, Origin: origin,
	}
	res, err := p.Store.StageRoadmapProposal(ctx, stage)
	if err != nil {
		if errors.Is(err, store.ErrRoadmapStale) {
			return nil, apiErr(409, err.Error(), "ROADMAP_CHANGED")
		}
		return nil, err
	}
	return &roadmapProposalStageResult{
		Proposal: res.Proposal, Unit: res.Unit, Warnings: res.Warnings, Created: res.Created,
	}, nil
}

// agentRoadmapSource identifies the coding-agent caller for deduplication:
// the ARK session, else its own agent session header, else its personal token
// row, else the actor label.
func (c *reqCtx) agentRoadmapSource() (string, string) {
	id, _ := c.agentSessionLink()
	if id == "" && c.r != nil {
		if h := pytext.Strip(c.header(AgentSessionHeader)); reAgentSessionID.MatchString(h) {
			id = h
		}
	}
	if id == "" && c.token != nil {
		id = fmt.Sprintf("token:%d", c.token.row.Int("id"))
	}
	if id == "" {
		id = c.actor()
	}
	if id == "" {
		id = c.writeActor()
	}
	name := id
	if strings.HasPrefix(name, "token:") {
		name = c.writeActor()
	}
	return id, name
}

func scheduleOwnerAssignee(owner string, who store.Who) string {
	name := strings.TrimSpace(owner)
	if name == "" {
		return ""
	}
	if who.Resolve != nil {
		resolved, err := who.Resolve(name)
		if err != nil {
			return ""
		}
		return strings.TrimSpace(resolved)
	}
	return name
}

func stageScheduledRoadmapProposal(ctx context.Context, p *project.Project, t schedules.Task, run schedules.Run,
	r *chat.ScheduledResult, actor string, who store.Who) (*roadmapProposalStageResult, error) {
	scopes, primaryRaw, primaryBase, summary := roadmapProposalScopesFromOps(r.Proposals)
	if len(scopes) == 0 {
		return nil, nil
	}
	primaryDoc := scopes[0].Doc
	for _, sc := range scopes {
		if strings.TrimSpace(sc.Scope) == primaryRaw {
			primaryDoc = sc.Doc
			break
		}
	}
	return stageRoadmapProposal(ctx, p, roadmapProposalStageRequest{
		ID: run.ID, SourceKind: store.RoadmapSourceSchedule, SourceID: t.ID, SourceName: t.Name,
		Scope: primaryRaw, BaseRevision: primaryBase, Doc: primaryDoc, Scopes: scopes,
		Summary: summary, Proposals: r.Proposals, Assignee: scheduleOwnerAssignee(t.Owner, who),
		Actor: actor, Who: who,
	})
}
