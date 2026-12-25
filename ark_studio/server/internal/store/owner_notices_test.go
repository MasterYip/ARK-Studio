// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package store

import (
	"context"
	"strings"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/sqlitedb"
)

func TestOwnerNoticeKeys(t *testing.T) {
	for key, want := range map[string]bool{
		"op:1":          true,
		"op:1000000001": true,
		"op:":           false,
		"op:abc":        false,
		"op:1a":         false,
		"x:op:1":        false,
	} {
		if IsReplyKey(key) != want || ValidNeedsKey(key) != want {
			t.Errorf("%s: IsReplyKey=%v ValidNeedsKey=%v want=%v", key, IsReplyKey(key), ValidNeedsKey(key), want)
		}
	}
}

func TestOwnerNoticeCards(t *testing.T) {
	ctx := context.Background()
	st := chatStore(t)

	readReplies := func() []ReplyCard {
		var out []ReplyCard
		if err := st.DB.Read(ctx, func(q sqlitedb.Querier) error {
			var err error
			out, err = ReplyCards(ctx, q)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return out
	}

	// 1. Unit owned by owner, collaborator ana accepts WITH a comment + status done.
	u1, err := st.CreateUnit(ctx, pyjson.NewObject(
		"type", "task", "title", "Experiment A", "body", "## Result\nok",
		"status", "review", "assignee", "owner",
	), "human:owner", Who{})
	if err != nil {
		t.Fatal(err)
	}
	uid1 := pyjson.Str(u1.Value("uid"))
	cAccept, err := st.AddComment(ctx, uid1, "Looks solid, shipping.", "accepted", nil, "ana", "human:ui")
	if err != nil {
		t.Fatal(err)
	}
	cAcceptID := cAccept.Value("id").(int64)
	if _, err := st.UpdateUnit(ctx, uid1, pyjson.NewObject("status", "done"), "human:ui", Who{
		Creator: func() string { return "ana" },
	}); err != nil {
		t.Fatal(err)
	}

	got := RepliesTo(readReplies(), "owner", NeedsSeen{})
	if len(got) != 1 {
		t.Fatalf("expected 1 deduplicated owner notice after comment+patch accept, got %+v", got)
	}
	if got[0].Action != "accepted" || got[0].Author != "ana" || got[0].UID != uid1 || got[0].ID != cAcceptID ||
		got[0].NoComment || got[0].Key() != "op:"+pyjson.Str(cAcceptID) {
		t.Fatalf("unexpected comment-backed accepted notice: %+v key=%q", got[0], got[0].Key())
	}
	// Collaborator does not receive their own action.
	if self := RepliesTo(readReplies(), "ana", NeedsSeen{}); len(self) != 0 {
		t.Fatalf("expected 0 notices for actor ana, got %+v", self)
	}

	// 2. Status-only accept (NO comment!) on owner's review unit -> op:<synthetic>.
	u2, err := st.CreateUnit(ctx, pyjson.NewObject(
		"type", "task", "title", "Status Only Accept", "body", "done",
		"status", "review", "assignee", "owner",
	), "human:owner", Who{})
	if err != nil {
		t.Fatal(err)
	}
	uid2 := pyjson.Str(u2.Value("uid"))
	if _, err := st.UpdateUnit(ctx, uid2, pyjson.NewObject("status", "done"), "human:ana", Who{}); err != nil {
		t.Fatal(err)
	}
	got = RepliesTo(readReplies(), "owner", NeedsSeen{})
	var statusOnly *ReplyCard
	for i := range got {
		if got[i].UID == uid2 {
			statusOnly = &got[i]
		}
	}
	if statusOnly == nil || statusOnly.Action != "accepted" || !statusOnly.NoComment ||
		statusOnly.Author != "ana" || !strings.HasPrefix(statusOnly.Key(), OwnerNoticePrefix) || !IsReplyKey(statusOnly.Key()) {
		t.Fatalf("expected status-only accepted notice for %s, got %+v", uid2, got)
	}

	// 3. Plan approval (review_kind=approval, review -> active without comment) -> action=accepted.
	uApp, err := st.CreateUnit(ctx, pyjson.NewObject(
		"type", "task", "title", "Plan Approval", "body", "# Plan\nstep 1",
		"status", "review", "review_kind", "approval", "assignee", "owner",
	), "human:owner", Who{})
	if err != nil {
		t.Fatal(err)
	}
	uidApp := pyjson.Str(uApp.Value("uid"))
	if _, err := st.UpdateUnit(ctx, uidApp, pyjson.NewObject("status", "active"), "human:ui", Who{
		Creator: func() string { return "ana" },
	}); err != nil {
		t.Fatal(err)
	}
	var appNotice *ReplyCard
	for _, c := range RepliesTo(readReplies(), "owner", NeedsSeen{}) {
		if c.UID == uidApp {
			cc := c
			appNotice = &cc
		}
	}
	if appNotice == nil || appNotice.Action != "accepted" || !appNotice.NoComment {
		t.Fatalf("expected approval status-only accepted notice for %s, got %+v", uidApp, appNotice)
	}

	// 4. Send back with comment + agent resolves the comment -> owner STILL receives it.
	u3, err := st.CreateUnit(ctx, pyjson.NewObject(
		"type", "task", "title", "Send Back Node", "body", "draft",
		"status", "review", "assignee", "owner",
	), "human:owner", Who{})
	if err != nil {
		t.Fatal(err)
	}
	uid3 := pyjson.Str(u3.Value("uid"))
	cBack, err := st.AddComment(ctx, uid3, "Missing baseline table", "sent_back", nil, "ana", "human:ui")
	if err != nil {
		t.Fatal(err)
	}
	cBackID := cBack.Value("id").(int64)
	if _, err := st.UpdateUnit(ctx, uid3, pyjson.NewObject("status", "active"), "human:ui", Who{
		Creator: func() string { return "ana" },
	}); err != nil {
		t.Fatal(err)
	}
	// Agent resolves the sent_back comment while fixing it.
	if _, err := st.ResolveComment(ctx, uid3, pyjson.Str(cBackID), true, "", "agent:worker"); err != nil {
		t.Fatal(err)
	}
	var backNotice *ReplyCard
	for _, c := range RepliesTo(readReplies(), "owner", NeedsSeen{}) {
		if c.UID == uid3 {
			cc := c
			backNotice = &cc
		}
	}
	if backNotice == nil || backNotice.Action != "sent_back" || backNotice.ID != cBackID {
		t.Fatalf("agent-resolved sent_back notice should remain for owner, got %+v", backNotice)
	}

	// 5. Decision decided WITHOUT comment -> action=decided, NoComment=true.
	uDec, err := st.CreateUnit(ctx, pyjson.NewObject(
		"type", "decision", "title", "Pick Strategy", "body", "Option A or B",
		"status", "open", "assignee", "owner",
	), "human:owner", Who{})
	if err != nil {
		t.Fatal(err)
	}
	uidDec := pyjson.Str(uDec.Value("uid"))
	if _, err := st.UpdateUnit(ctx, uidDec, pyjson.NewObject("status", "done"), "human:ui", Who{
		Creator: func() string { return "ana" },
	}); err != nil {
		t.Fatal(err)
	}
	var decNotice *ReplyCard
	for _, c := range RepliesTo(readReplies(), "owner", NeedsSeen{}) {
		if c.UID == uidDec {
			cc := c
			decNotice = &cc
		}
	}
	if decNotice == nil || decNotice.Action != "decided" || !decNotice.NoComment {
		t.Fatalf("expected status-only decided notice for %s, got %+v", uidDec, decNotice)
	}

	// 6. Self-action and agent action are ignored.
	uSelf, err := st.CreateUnit(ctx, pyjson.NewObject(
		"type", "task", "title", "Self Action", "body", "x",
		"status", "review", "assignee", "owner",
	), "human:owner", Who{})
	if err != nil {
		t.Fatal(err)
	}
	uidSelf := pyjson.Str(uSelf.Value("uid"))
	if _, err := st.AddComment(ctx, uidSelf, "Accepted by myself", "accepted", nil, "OWNER", "human:ui"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpdateUnit(ctx, uidSelf, pyjson.NewObject("status", "done"), "human:owner", Who{}); err != nil {
		t.Fatal(err)
	}
	uAgent, err := st.CreateUnit(ctx, pyjson.NewObject(
		"type", "task", "title", "Agent Action", "body", "x",
		"status", "active", "assignee", "owner",
	), "human:owner", Who{})
	if err != nil {
		t.Fatal(err)
	}
	uidAgent := pyjson.Str(uAgent.Value("uid"))
	if _, err := st.UpdateUnit(ctx, uidAgent, pyjson.NewObject("status", "done"), "agent:reviewer", Who{
		Creator: func() string { return "ana" },
	}); err != nil {
		t.Fatal(err)
	}
	for _, c := range RepliesTo(readReplies(), "owner", NeedsSeen{}) {
		if c.UID == uidSelf || c.UID == uidAgent {
			t.Fatalf("self or agent action must not emit owner notice: %+v", c)
		}
	}

	// 7. Dedup with @mention: if ana mentions @owner in an accepted comment,
	// owner receives ONLY m:<id> (no duplicate op:<id>) and status patch adds no op:.
	uMention, err := st.CreateUnit(ctx, pyjson.NewObject(
		"type", "task", "title", "Mentioned Accept", "body", "x",
		"status", "review", "assignee", "owner",
	), "human:owner", Who{})
	if err != nil {
		t.Fatal(err)
	}
	uidMention := pyjson.Str(uMention.Value("uid"))
	cM, err := st.AddComment(ctx, uidMention, "@owner accepted this for you!", "accepted", nil, "ana", "human:ui")
	if err != nil {
		t.Fatal(err)
	}
	cMID := cM.Value("id").(int64)
	if _, err := st.UpdateUnit(ctx, uidMention, pyjson.NewObject("status", "done"), "human:ui", Who{
		Creator: func() string { return "ana" },
	}); err != nil {
		t.Fatal(err)
	}
	var mentionMatches []ReplyCard
	for _, c := range RepliesTo(readReplies(), "owner", NeedsSeen{}) {
		if c.UID == uidMention {
			mentionMatches = append(mentionMatches, c)
		}
	}
	if len(mentionMatches) != 1 || !mentionMatches[0].Mention || mentionMatches[0].Action != "" || mentionMatches[0].ID != cMID {
		t.Fatalf("expected single m:<id> mention without duplicate op:<id>, got %+v", mentionMatches)
	}

	// 8. Inherited assignee via part_of receives cross-owner notice.
	uParent, err := st.CreateUnit(ctx, pyjson.NewObject(
		"type", "task", "title", "Parent Task", "body", "g", "assignee", "owner",
	), "human:owner", Who{})
	if err != nil {
		t.Fatal(err)
	}
	uChild, err := st.CreateUnit(ctx, pyjson.NewObject(
		"type", "task", "title", "Child Task", "body", "c", "status", "review", "assignee", nil,
		"links", []any{pyjson.NewObject("target", uParent.Value("uid"), "relation", "part_of")},
	), "human:owner", Who{})
	if err != nil {
		t.Fatal(err)
	}
	uidChild := pyjson.Str(uChild.Value("uid"))
	if _, err := st.UpdateUnit(ctx, uidChild, pyjson.NewObject("status", "done"), "human:ui", Who{
		Creator: func() string { return "ana" },
	}); err != nil {
		t.Fatal(err)
	}
	var childNotice *ReplyCard
	for _, c := range RepliesTo(readReplies(), "owner", NeedsSeen{}) {
		if c.UID == uidChild {
			cc := c
			childNotice = &cc
		}
	}
	if childNotice == nil || childNotice.Action != "accepted" || childNotice.Author != "ana" {
		t.Fatalf("expected inherited-assignee owner notice for %s, got %+v", uidChild, childNotice)
	}

	// 9. ReviewGroup accept by ana on owner's units emits accepted notice with group note.
	uRG1, err := st.CreateUnit(ctx, pyjson.NewObject(
		"type", "task", "title", "RG Member 1", "body", "## Summary\nok",
		"status", "review", "assignee", "owner",
	), "human:owner", Who{})
	if err != nil {
		t.Fatal(err)
	}
	uRG2, err := st.CreateUnit(ctx, pyjson.NewObject(
		"type", "task", "title", "RG Member 2", "body", "## Summary\nok",
		"status", "open", "assignee", "ana",
	), "human:ana", Who{})
	if err != nil {
		t.Fatal(err)
	}
	rg, err := st.CreateReviewGroup(ctx, pyjson.NewObject(
		"title", "Delivery RG", "summary", "Batch", "review_note", "See [Summary](#summary)",
		"members", []any{uRG1.Value("uid"), uRG2.Value("uid")},
	), "agent:worker")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.DecideReviewGroup(ctx, pyjson.Str(rg.Value("id")), pyjson.NewObject(
		"action", "accept", "note", "All checks green",
	), "ana", "human:ui", Who{Creator: func() string { return "ana" }}); err != nil {
		t.Fatal(err)
	}
	var rgNotice *ReplyCard
	for _, c := range RepliesTo(readReplies(), "owner", NeedsSeen{}) {
		if c.UID == pyjson.Str(uRG1.Value("uid")) {
			cc := c
			rgNotice = &cc
		}
	}
	if rgNotice == nil || rgNotice.Action != "accepted" || rgNotice.Body != "All checks green" {
		t.Fatalf("expected review group accept notice for owner on %v, got %+v", uRG1.Value("uid"), rgNotice)
	}
}

func TestUnitEffectiveAssigneesDirectAndInherited(t *testing.T) {
	ctx := context.Background()
	st := chatStore(t)

	create := func(obj *pyjson.Object) string {
		t.Helper()
		u, err := st.CreateUnit(ctx, obj, "human:owner", Who{})
		if err != nil {
			t.Fatal(err)
		}
		return pyjson.Str(u.Value("uid"))
	}

	uDirect := create(pyjson.NewObject("type", "task", "title", "Done Direct", "status", "done", "assignee", "MasterYip"))
	uParent := create(pyjson.NewObject("type", "task", "title", "Parent", "status", "active", "assignee", "Bob"))
	uChild := create(pyjson.NewObject("type", "task", "title", "Child", "status", "done", "assignee", nil,
		"links", []any{pyjson.NewObject("target", uParent, "relation", "part_of")}))
	uGrand := create(pyjson.NewObject("type", "task", "title", "Grandchild", "status", "active", "assignee", nil,
		"links", []any{pyjson.NewObject("target", uChild, "relation", "part_of")}))
	uUnassigned := create(pyjson.NewObject("type", "task", "title", "Unassigned", "status", "done", "assignee", nil))
	uArchived := create(pyjson.NewObject("type", "task", "title", "Archived", "status", "done", "assignee", "Charlie"))
	if _, err := st.ArchiveUnit(ctx, uArchived, "human:owner"); err != nil {
		t.Fatal(err)
	}

	var got map[string]string
	if err := st.DB.Read(ctx, func(q sqlitedb.Querier) error {
		var err error
		got, err = UnitEffectiveAssignees(ctx, q)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if got[uDirect] != "MasterYip" {
		t.Fatalf("direct done unit: got %q, want MasterYip", got[uDirect])
	}
	if got[uParent] != "Bob" || got[uChild] != "Bob" || got[uGrand] != "Bob" {
		t.Fatalf("inherited part_of chain: got parent=%q child=%q grand=%q, want Bob", got[uParent], got[uChild], got[uGrand])
	}
	if _, ok := got[uUnassigned]; ok {
		t.Fatalf("unassigned unit should be omitted, got %q", got[uUnassigned])
	}
	if _, ok := got[uArchived]; ok {
		t.Fatalf("archived unit should be omitted, got %q", got[uArchived])
	}
}
