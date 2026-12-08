// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package store

// Who wrote agent replies and agent comments (agentwriter.go).

import (
	"context"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/sqlitedb"
)

func TestReplyKeepsItsWriter(t *testing.T) {
	st := chatStore(t)
	ctx := context.Background()
	msg, err := st.CreateMessage(ctx, MessageInput{Sender: "ana", Owner: "ana", Target: "mine", Body: "Status?", Actor: "human:ana"})
	if err != nil {
		t.Fatal(err)
	}
	id, _ := msg.Value("id").(int64)
	agentCtx := WithActivitySession(ctx, func() (string, string) { return "s_0123456789abcdef", "token" })
	agentCtx = WithActivityAgent(agentCtx, func() ActivityAgent {
		return ActivityAgent{Token: "tok1", Host: "lab-pc", AgentSession: "cc-1234"}
	})
	out, err := st.ReplyMessage(agentCtx, id, "Done.", "agent:ana")
	if err != nil {
		t.Fatal(err)
	}
	thread := out.Value("thread").([]any)
	got := WriterOf(thread[0].(*pyjson.Object))
	if got != (Writer{Session: "s_0123456789abcdef", AgentSession: "cc-1234", Token: "tok1", Host: "lab-pc"}) {
		t.Fatalf("reply writer: %+v", got)
	}
	// People's replies and requests without a writer keep none.
	if w := ActivityWriter(ctx, "agent:ana"); w != (Writer{}) {
		t.Fatalf("no writer: %+v", w)
	}
	if w := ActivityWriter(agentCtx, "human:ana"); w != (Writer{}) {
		t.Fatalf("person: %+v", w)
	}
	// The conversation thread and the reply notices carry it.
	page, err := st.Thread(ctx, ThreadQuery{Owner: "ana", Sender: "ana", Target: "mine"})
	if err != nil {
		t.Fatal(err)
	}
	items := page.Value("items").([]any)
	if w := WriterOf(items[len(items)-1].(*pyjson.Object)); w.AgentSession != "cc-1234" {
		t.Fatalf("thread reply writer: %+v", w)
	}
	var cards []ReplyCard
	if err := st.DB.Read(ctx, func(q sqlitedb.Querier) error {
		var err error
		cards, err = ReplyCards(ctx, q)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if len(cards) != 1 || cards[0].Writer.Session != "s_0123456789abcdef" {
		t.Fatalf("reply cards: %+v", cards)
	}
}

func TestAgentCommentWriterNear(t *testing.T) {
	st := chatStore(t)
	ctx := context.Background()
	u, err := st.CreateUnit(ctx, pyjson.NewObject("type", "task", "title", "Sweep"), "human:ana", Who{})
	if err != nil {
		t.Fatal(err)
	}
	uid := pyjson.Str(u.Value("uid"))
	agentCtx := WithActivityAgent(ctx, func() ActivityAgent { return ActivityAgent{AgentSession: "cc-9999"} })
	if _, err := st.AddComment(agentCtx, uid, "@ana have a look", "agent_reply", nil, "agent:bob", "agent:bob"); err != nil {
		t.Fatal(err)
	}
	var cards []ReplyCard
	if err := st.DB.Read(ctx, func(q sqlitedb.Querier) error {
		var err error
		cards, err = ReplyCards(ctx, q)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if len(cards) != 1 || !cards[0].Mention || cards[0].Writer.AgentSession != "cc-9999" {
		t.Fatalf("mention writer: %+v", cards)
	}
}
