// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Go only: an agent asks the person in one call.
//
//   POST /api/agent/v1/ask  {"task": "T-0057", "questions": [
//                             {"title": "Release 2.1.10?",
//                              "context": "one or two lines",
//                              "options": ["Release now", "Wait for the next batch"]}]}
//
// creates one open decision unit per question (type decision, status open;
// body: the context and an "## Options" list, which Needs you turns into
// one-click choices), links each part_of and derived_from the task, and
// answers {decisions: [{uid, title}], line}.  line is the sentence for the
// agent's last message ("Waiting on you: D-0012, D-0013"), so the session
// list can link the question to the cards (sessions/waiting.go).  This is
// the agent rule "questions go into ARK" in one request; plain
// POST /api/agent/v1/units + /links do the same.

import (
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/store"
)

const (
	agentAskPath     = "/api/agent/v1/ask"
	agentAskMax      = 10
	agentAskTitleMax = 200
	agentAskOptions  = 8
)

var agentAskGoOnly = []PortedRoute{{"goonly:exact:" + agentAskPath, "POST"}}

// agentAskBody is the decision body of one question.
func agentAskBody(context string, options []string) string {
	var b strings.Builder
	if context = strings.TrimSpace(context); context != "" {
		b.WriteString(context)
		b.WriteString("\n\n")
	}
	if len(options) > 0 {
		b.WriteString("## Options\n")
		for _, o := range options {
			b.WriteString("- " + o + "\n")
		}
	}
	return strings.TrimSpace(b.String())
}

// agentAsk answers POST /api/agent/v1/ask.
func (c *reqCtx) agentAsk(s *store.Store, body *pyjson.Object, actor string, who store.Who) error {
	task := strings.TrimSpace(pyjson.Str(body.Value("task")))
	if task == "" {
		return apiErr(400, "task is required: the uid of the task the questions belong to", "")
	}
	raw, ok := body.Value("questions").([]any)
	if !ok || len(raw) == 0 || len(raw) > agentAskMax {
		return apiErr(400, "questions must be a list of 1 to 10 {title, context?, options?}", "")
	}
	if _, _, _, err := s.UnitBrief(c.ctx, task); err != nil {
		return apiErr(404, "unit not found: "+task, "UNIT_NOT_FOUND")
	}
	type question struct {
		title, body string
	}
	var qs []question
	for _, v := range raw {
		q, ok := v.(*pyjson.Object)
		if !ok {
			return apiErr(400, "each question is {title, context?, options?}", "")
		}
		title := strings.TrimSpace(pyjson.Str(q.Value("title")))
		if title == "" || len([]rune(title)) > agentAskTitleMax {
			return apiErr(400, "each question needs a title of at most 200 characters", "")
		}
		var options []string
		if list, ok := q.Value("options").([]any); ok {
			for _, o := range list {
				if s := strings.TrimSpace(strings.ReplaceAll(pyjson.Str(o), "\n", " ")); s != "" {
					options = append(options, s)
				}
			}
		}
		if len(options) > agentAskOptions {
			return apiErr(400, "at most 8 options per question", "")
		}
		context := ""
		if v, ok := q.Value("context").(string); ok { // absent: no lead ("None" otherwise)
			context = v
		}
		qs = append(qs, question{title, agentAskBody(context, options)})
	}
	out := []any{}
	uids := []string{}
	for _, q := range qs {
		unit, err := s.CreateUnit(c.ctx, pyjson.NewObject("type", "decision", "status", "open", "title", q.title,
			"body", q.body), actor, who)
		if err != nil {
			return err
		}
		uid := pyjson.Str(unit.Value("uid"))
		for _, rel := range []string{"part_of", "derived_from"} {
			if _, err := s.CreateLink(c.ctx, uid, task, rel, "", actor); err != nil {
				return err
			}
		}
		invalidateBoardCache()
		if p := c.optionalCurrentProject(); p != nil {
			c.app.onUnitNeedsReview(p, unit, c.actor())
		}
		uids = append(uids, uid)
		out = append(out, pyjson.NewObject("uid", uid, "title", q.title))
	}
	c.ok(pyjson.NewObject("decisions", out, "line", "Waiting on you: "+strings.Join(uids, ", ")))
	return nil
}
