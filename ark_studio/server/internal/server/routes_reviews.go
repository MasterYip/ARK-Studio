// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Review requests and review groups (Go only; store/reviewrounds.go,
// store/reviewgroups.go, docs/agents/working-mode.md).
//
//   GET  /api/units/{ref}/review                    rounds, note, anchors, changes since the last review
//   GET  /api/reviews[?status=review|sent-back]     review groups
//   POST /api/reviews                               create a group {title, summary, review_note, members}
//   GET  /api/reviews/{id}                          one group
//   POST /api/reviews/{id}                          update / resubmit (status review) / close (status closed)
//   POST /api/reviews/{id}/decide                   {action: accept|send_back, note, members: {uid: ...}}
//   POST /api/reviews/{id}/comments                 {body}
//   POST /api/reviews/{id}/comments/{cid}/resolve   {resolved}
//
// The agent API has the same routes under /api/agent/v1/ except decide
// (only a person accepts or sends back).

import (
	"strconv"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/org"
	"arkstudio/go/internal/project"
	"arkstudio/go/internal/store"
)

var (
	reUnitReview        = pyRe(`^/api/units/([^/]+)/review$`, false)
	reUnitClaimChecks   = pyRe(`^/api/units/([^/]+)/claim-checks$`, false)
	reReviews           = pyRe(`^/api/reviews$`, false)
	reReview            = pyRe(`^/api/reviews/([^/]+)$`, false)
	reReviewDecide      = pyRe(`^/api/reviews/([^/]+)/decide$`, false)
	reReviewComments    = pyRe(`^/api/reviews/([^/]+)/comments$`, false)
	reReviewResolve     = pyRe(`^/api/reviews/([^/]+)/comments/(\d+)/resolve$`, false)
	reAgentUnitReview   = pyRe(`^/api/agent/v1/units/([^/]+)/review$`, false)
	reAgentUnitClaims   = pyRe(`^/api/agent/v1/units/([^/]+)/claim-checks$`, false)
	reAgentReviews      = pyRe(`^/api/agent/v1/reviews$`, false)
	reAgentReview       = pyRe(`^/api/agent/v1/reviews/([^/]+)$`, false)
	reAgentReviewCmts   = pyRe(`^/api/agent/v1/reviews/([^/]+)/comments$`, false)
	reAgentReviewSolved = pyRe(`^/api/agent/v1/reviews/([^/]+)/comments/(\d+)/resolve$`, false)
)

// reviewRoutesGoOnly are the Go-only ids of this file (GoOnlyRoutes).
var reviewRoutesGoOnly = []PortedRoute{
	{`goonly:regex:^/api/units/([^/]+)/review$`, "GET,HEAD"},
	{`goonly:regex:^/api/units/([^/]+)/claim-checks$`, "GET,HEAD"},
	{`goonly:regex:^/api/reviews$`, "GET,HEAD,POST"},
	{`goonly:regex:^/api/reviews/([^/]+)$`, "GET,HEAD,POST"},
	{`goonly:regex:^/api/reviews/([^/]+)/decide$`, "POST"},
	{`goonly:regex:^/api/reviews/([^/]+)/comments$`, "POST"},
	{`goonly:regex:^/api/reviews/([^/]+)/comments/(\d+)/resolve$`, "POST"},
	{`goonly:regex:^/api/agent/v1/units/([^/]+)/review$`, "GET,HEAD"},
	{`goonly:regex:^/api/agent/v1/units/([^/]+)/claim-checks$`, "GET,HEAD"},
	{`goonly:regex:^/api/agent/v1/reviews$`, "GET,HEAD,POST"},
	{`goonly:regex:^/api/agent/v1/reviews/([^/]+)$`, "GET,HEAD,POST"},
	{`goonly:regex:^/api/agent/v1/reviews/([^/]+)/comments$`, "POST"},
	{`goonly:regex:^/api/agent/v1/reviews/([^/]+)/comments/(\d+)/resolve$`, "POST"},
}

func reviewsGetPath(path string) bool {
	return reUnitReview.MatchString(path) || reUnitClaimChecks.MatchString(path) ||
		reReviews.MatchString(path) || reReview.MatchString(path)
}

// reviewsGet answers the GET routes of the web API.
func (c *reqCtx) reviewsGet(path string) error {
	p, err := c.require("read")
	if err != nil {
		return err
	}
	return c.reviewsRead(p, path, reUnitReview, reUnitClaimChecks, reReviews, reReview)
}

func (c *reqCtx) reviewsRead(p *project.Project, path string, unitRe, claimsRe, listRe, oneRe interface {
	FindStringSubmatch(string) []string
}) error {
	s := p.Store
	var out *pyjson.Object
	var err error
	if m := unitRe.FindStringSubmatch(path); m != nil {
		if out, err = s.ReviewInfo(c.ctx, m[1]); err == nil {
			c.attachUnitClaimChecks(p, m[1], out)
		}
	} else if m := claimsRe.FindStringSubmatch(path); m != nil {
		note := firstOrEmpty(c.query["review_note"])
		var rep *pyjson.Object
		if rep, err = s.VerifyUnitClaims(c.ctx, m[1], note, c.claimCheckOptions(p)); err == nil {
			out = pyjson.NewObject("uid", m[1], "claim_checks", rep)
		}
	} else if m := listRe.FindStringSubmatch(path); m != nil {
		status := strings.TrimSpace(firstOrEmpty(c.query["status"]))
		unit := strings.TrimSpace(firstOrEmpty(c.query["unit"]))
		q := strings.TrimSpace(firstOrEmpty(c.query["q"]))
		slimRaw := strings.TrimSpace(firstOrEmpty(c.query["slim"]))
		compactRaw := strings.TrimSpace(firstOrEmpty(c.query["compact"]))
		limitRaw := strings.TrimSpace(firstOrEmpty(c.query["limit"]))
		offsetRaw := strings.TrimSpace(firstOrEmpty(c.query["offset"]))

		hasNewParams := unit != "" || q != "" || slimRaw != "" || compactRaw != "" || limitRaw != "" || offsetRaw != ""
		if !hasNewParams {
			var groups []any
			if groups, err = s.ReviewGroups(c.ctx, status); err == nil {
				for _, raw := range groups {
					if g, ok := raw.(*pyjson.Object); ok {
						c.attachGroupClaimChecks(p, g)
					}
				}
				out = pyjson.NewObject("reviews", groups)
			}
		} else {
			slim := false
			if slimRaw != "" {
				slim = parseReviewQueryBool(slimRaw)
			} else if compactRaw != "" {
				slim = parseReviewQueryBool(compactRaw)
			}
			limit := 0
			if limitRaw != "" {
				n, perr := strconv.Atoi(limitRaw)
				if perr != nil || n < 0 {
					return apiErr(400, "limit must be a non-negative integer", "")
				}
				limit = n
			}
			offset := 0
			if offsetRaw != "" {
				n, perr := strconv.Atoi(offsetRaw)
				if perr != nil || n < 0 {
					return apiErr(400, "offset must be a non-negative integer", "")
				}
				offset = n
			}
			var page store.ReviewGroupsPage
			if page, err = s.ReviewGroupsQuery(c.ctx, store.ReviewGroupsOptions{
				Status: status,
				Unit:   unit,
				Query:  q,
				Slim:   slim,
				Limit:  limit,
				Offset: offset,
			}); err == nil {
				if !slim {
					for _, raw := range page.Groups {
						if g, ok := raw.(*pyjson.Object); ok {
							c.attachGroupClaimChecks(p, g)
						}
					}
				}
				out = pyjson.NewObject("reviews", page.Groups)
				if slim {
					out.Set("slim", true)
				}
				if limitRaw != "" || offsetRaw != "" {
					out.Set("total", int64(page.Total)).Set("offset", int64(page.Offset)).Set("has_more", page.HasMore)
				}
			}
		}
	} else if m := oneRe.FindStringSubmatch(path); m != nil {
		var g *pyjson.Object
		if g, err = s.ReviewGroup(c.ctx, m[1]); err == nil {
			c.attachGroupClaimChecks(p, g)
			out = pyjson.NewObject("review", g)
		}
	} else {
		return apiErr(404, "Unknown endpoint: "+path, "")
	}
	if err != nil {
		return err
	}
	c.ok(out)
	return nil
}

func firstOrEmpty(v []string) string {
	if len(v) == 0 {
		return ""
	}
	return v[0]
}

func parseReviewQueryBool(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func isReviewsPostPath(path string) bool {
	return reReviews.MatchString(path) || reReview.MatchString(path) || reReviewDecide.MatchString(path) ||
		reReviewComments.MatchString(path) || reReviewResolve.MatchString(path)
}

// reviewsPost answers the POST routes of the web API.
func (c *reqCtx) reviewsPost(path string) error {
	p, err := c.require("write")
	if err != nil {
		return err
	}
	if err := c.requireCap(org.CapEditGraph); err != nil {
		return err
	}
	s := p.Store
	body := c.body
	if body == nil {
		body = pyjson.NewObject()
	}
	switch {
	case reReviews.MatchString(path):
		g, err := s.CreateReviewGroup(c.ctx, body, c.writer)
		if err == nil {
			c.app.onReviewGroupSubmitted(p, g, c.actor())
		}
		return c.reviewReply(g, err)
	case reReviewDecide.MatchString(path):
		g, err := s.DecideReviewGroup(c.ctx, reReviewDecide.FindStringSubmatch(path)[1], body, c.actor(), c.writer, c.who(p))
		if err == nil {
			c.autoReleaseReviewGroup(p, g, c.actor(), false)
			if c.app.AutoApprove != nil {
				c.app.resetUserConsecutiveAuto(c.ctx, c.actor())
			}
		}
		return c.reviewReply(g, err)
	case reReviewComments.MatchString(path):
		return c.reviewReply(s.AddReviewGroupComment(c.ctx, reReviewComments.FindStringSubmatch(path)[1], body.Value("body"), c.actor(), c.writer))
	case reReviewResolve.MatchString(path):
		m := reReviewResolve.FindStringSubmatch(path)
		return c.reviewResolve(s, m[1], m[2], body, c.writer)
	case reReview.MatchString(path):
		g, err := s.UpdateReviewGroup(c.ctx, reReview.FindStringSubmatch(path)[1], body, c.writer)
		if err == nil {
			c.app.onReviewGroupSubmitted(p, g, c.actor())
		}
		return c.reviewReply(g, err)
	}
	return apiErr(404, "Unknown endpoint: "+path, "")
}

func (c *reqCtx) reviewResolve(s *store.Store, ref, cid string, body *pyjson.Object, actor string) error {
	id, err := strconv.ParseInt(cid, 10, 64)
	if err != nil {
		return apiErr(400, "comment id must be an integer", "")
	}
	resolved := true
	if v, ok := body.Get("resolved"); ok && v == false {
		resolved = false
	}
	return c.reviewReply(s.ResolveReviewGroupComment(c.ctx, ref, id, resolved, actor))
}

// reviewReply answers {review, warnings} (or {closed} once a group is gone).
func (c *reqCtx) reviewReply(g *pyjson.Object, err error) error {
	if err != nil {
		return err
	}
	invalidateBoardCache()
	out := pyjson.NewObject("review", g)
	if w, ok := g.Get("warnings"); ok {
		out.Set("warnings", w)
	} else {
		out.Set("warnings", []any{})
	}
	if v, ok := g.Get("closed"); ok {
		out.Set("closed", v)
	}
	c.ok(out)
	return nil
}

// agentReviewsGet answers the agent API's review GET routes (handled false
// for other paths).
func (c *reqCtx) agentReviewsGet(p *project.Project, path string) (bool, error) {
	if !reAgentUnitReview.MatchString(path) && !reAgentUnitClaims.MatchString(path) &&
		!reAgentReviews.MatchString(path) && !reAgentReview.MatchString(path) {
		return false, nil
	}
	return true, c.reviewsRead(p, path, reAgentUnitReview, reAgentUnitClaims, reAgentReviews, reAgentReview)
}

// agentReviewsPost answers the agent API's review POST routes.
func (c *reqCtx) agentReviewsPost(p *project.Project, path string, body *pyjson.Object, actor string) (bool, error) {
	s := p.Store
	switch {
	case reAgentReviews.MatchString(path):
		g, err := s.CreateReviewGroup(c.ctx, body, actor)
		if err == nil {
			c.autoReleaseReviewGroup(p, g, actor, true)
			c.app.onReviewGroupSubmitted(p, g, c.actor())
		}
		return true, c.reviewReply(g, err)
	case reAgentReviewCmts.MatchString(path):
		return true, c.reviewReply(s.AddReviewGroupComment(c.ctx, reAgentReviewCmts.FindStringSubmatch(path)[1], body.Value("body"), "", agentActor(actor)))
	case reAgentReviewSolved.MatchString(path):
		m := reAgentReviewSolved.FindStringSubmatch(path)
		return true, c.reviewResolve(s, m[1], m[2], body, agentActor(actor))
	case reAgentReview.MatchString(path):
		if v, ok := body.Get("action"); ok && v != nil {
			return true, apiErr(403, "only a person accepts or sends back a review group", "")
		}
		g, err := s.UpdateReviewGroup(c.ctx, reAgentReview.FindStringSubmatch(path)[1], body, actor)
		if err == nil {
			c.autoReleaseReviewGroup(p, g, actor, true)
			c.app.onReviewGroupSubmitted(p, g, c.actor())
		}
		return true, c.reviewReply(g, err)
	}
	return false, nil
}

// withReviewWarnings adds the unresolved anchors of a review_note set in a
// unit write to its reply ({unit, review_warnings}).
func (c *reqCtx) withReviewWarnings(s *store.Store, ref string, body *pyjson.Object, out *pyjson.Object) {
	note, ok := body.Get("review_note")
	text, isStr := note.(string)
	if !ok || !isStr || text == "" {
		return
	}
	if warnings, err := s.ReviewNoteWarnings(c.ctx, ref, text); err == nil {
		if warnings == nil {
			warnings = []any{}
		}
		out.Set("review_warnings", warnings)
	}
}
