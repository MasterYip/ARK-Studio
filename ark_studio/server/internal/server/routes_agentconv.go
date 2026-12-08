// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Go only (T-0044 follow-up): conversations with agents ARK did not start,
// for the Sessions sidebar.  A conversation is the signed-in person's
// messages to one target and what came back (store/agentconv.go).  Sending
// is POST /api/agent-messages (routes_agentwatch.go), with "refs".
//
//   GET /api/agent-conversations                    the person's conversations
//   GET /api/agent-conversations/thread?target=&before=&limit=&known=&seen=1
//        one page of a conversation, oldest first; known = the version of
//        the last reply (unchanged: true when nothing changed); seen=1 marks
//        the agent's replies as looked at
//
// Same permissions as /api/agent-messages: a signed-in person (no agent
// token, no read-only device), read access to the project.

import (
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
	"arkstudio/go/internal/platform/clock"
	"arkstudio/go/internal/project"
	"arkstudio/go/internal/store"
)

const (
	conversationsPath      = "/api/agent-conversations"
	conversationThreadPath = "/api/agent-conversations/thread"
)

// agentConvGoOnly are the Go-only ids of this file (GoOnlyRoutes).
var agentConvGoOnly = []PortedRoute{
	{"goonly:exact:" + conversationsPath, "GET,HEAD"},
	{"goonly:exact:" + conversationThreadPath, "GET,HEAD"},
}

// conversationsGet answers GET /api/agent-conversations.
func (c *reqCtx) conversationsGet() error {
	user, err := c.messageSender()
	if err != nil {
		return err
	}
	p, err := c.require("read")
	if err != nil {
		return err
	}
	list, err := p.Store.Conversations(c.ctx, user, user)
	if err != nil {
		return err
	}
	// D-0060: the person's agents that called ARK recently, also before the
	// first message (routes_agentseen.go).
	seen, err := c.seenAgentsOf(p, user, clock.Now().Add(-agentSeenHideAfter))
	if err != nil {
		return err
	}
	list = mergeSeenConversations(list, seen)
	for _, x := range list { // the last reply's agent by its session (agent_labels.go)
		if conv, _ := x.(*pyjson.Object); conv != nil {
			last, _ := conv.Value("last").(*pyjson.Object)
			c.labelWriterRow(p.ID(), last, "by", "by_label")
		}
	}
	c.ok(pyjson.NewObject("conversations", list, "total", int64(len(list))))
	return nil
}

// conversationThreadGet answers GET /api/agent-conversations/thread.
func (c *reqCtx) conversationThreadGet() error {
	user, err := c.messageSender()
	if err != nil {
		return err
	}
	p, err := c.require("read")
	if err != nil {
		return err
	}
	target := pytext.Strip(c.query.First("target", ""))
	if !validMessageTarget(target) || pytext.Len(target) > 120 {
		return apiErr(400, "target must be mine, token:<id>, label:<label>, actor:agent:<user>[/<name>] or host:<device id>", "BAD_TARGET")
	}
	actor := ""
	if a, ok := strings.CutPrefix(target, "actor:"); ok {
		actor = a
	}
	page, err := p.Store.Thread(c.ctx, store.ThreadQuery{Owner: user, Sender: user, Target: target,
		Before: c.qInt("before", 0, 0, 1<<53), Limit: int(c.qInt("limit", store.ConversationPage, 1, store.MaxConversationPage)),
		Actor: actor})
	if err != nil {
		return err
	}
	if c.qTrue("seen") && c.qInt("before", 0, 0, 1<<53) == 0 {
		if err := p.Store.MarkConversationRead(c.ctx, user, target); err != nil {
			return err
		}
		if err := c.readConversationNotices(p, user, target); err != nil {
			return err
		}
	}
	page.Set("target", target)
	items, _ := page.Value("items").([]any)
	for _, x := range items { // replies, comments and questions by session (agent_labels.go)
		if it, _ := x.(*pyjson.Object); it != nil && it.Value("kind") != "message" {
			c.labelWriterRow(p.ID(), it, "by", "author_label")
		}
	}
	if known := pytext.Strip(c.query.First("known", "")); known != "" && known == page.Value("version") {
		c.ok(pyjson.NewObject("target", target, "version", known, "unchanged", true))
		return nil
	}
	c.ok(page)
	return nil
}

// readConversationNotices marks the agents' replies of the conversation
// read in Needs you, the board and the feed ("am:<id>" notices), when one
// is unread: reading the conversation is reading them.
func (c *reqCtx) readConversationNotices(p *project.Project, user, target string) error {
	if c.app.Org == nil {
		return nil
	}
	marks, err := p.Store.ConversationReplyMarks(c.ctx, user, target)
	if err != nil || len(marks) == 0 {
		return err
	}
	all, err := c.app.Org.ReviewSeen(c.ctx, user)
	if err != nil {
		return err
	}
	unread := store.NeedsSeen{Items: all[p.ID()].Items}
	items := map[string]string{}
	for _, m := range marks {
		if unread.ItemNew(m) {
			items[m.Key] = m.Since
		}
	}
	return c.app.Org.MarkReviewItemsSeen(c.ctx, user, p.ID(), items, store.MarkTimeOf(clock.Now()))
}
