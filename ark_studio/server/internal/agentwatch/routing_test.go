// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package agentwatch

import (
	"testing"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/store"
)

func commentRow(w *store.UnitWriters, replyTo int64) store.UpdateRow {
	r := unitRow(10, "comment.create", "alice", detail("comment_id", int64(50)))
	r.Comment = &store.UpdateComment{ID: 50, Author: "alice", Kind: "comment", Body: "why lr 3e-4?", ReplyTo: replyTo}
	r.Writers = w
	return r
}

func routed(t *testing.T, v Viewer, r store.UpdateRow) *pyjson.Object {
	t.Helper()
	items := Items([]store.UpdateRow{r}, v, nil)
	if len(items) != 1 {
		t.Fatalf("items: %v", items)
	}
	return items[0]
}

// The writer of a unit is told apart by ARK session, else agent session id,
// else token and device; every viewer still gets the item.
func TestRoutingMatchesTheWriter(t *testing.T) {
	sessionA := store.Writer{Session: "s_aaaaaaaa", Token: "tok_s"}
	outside := store.Writer{Token: "tok_1", Host: "laptop"}
	cases := []struct {
		name   string
		writer store.Writer
		self   store.Writer
		want   bool
	}{
		{"same ARK session", sessionA, store.Writer{Session: "s_aaaaaaaa"}, true},
		{"other ARK session", sessionA, store.Writer{Session: "s_bbbbbbbb"}, false},
		{"outside agent, same token and device", outside, store.Writer{Token: "tok_1", Host: "laptop"}, true},
		{"outside agent, no device on the watcher", outside, store.Writer{Token: "tok_1"}, true},
		{"outside agent, other device", outside, store.Writer{Token: "tok_1", Host: "desktop"}, false},
		{"outside agent, other token", outside, store.Writer{Token: "tok_2", Host: "laptop"}, false},
		{"ARK session reading an outside agent's unit", outside, store.Writer{Session: "s_aaaaaaaa", Token: "tok_1"}, false},
		{"agent session ids differ on one token", store.Writer{Token: "tok_1", AgentSession: "cc-1"},
			store.Writer{Token: "tok_1", AgentSession: "cc-2"}, false},
		{"agent session id matches", store.Writer{Token: "tok_1", AgentSession: "cc-1"},
			store.Writer{Token: "tok_1", AgentSession: "cc-1"}, true},
	}
	for _, c := range cases {
		w := &store.UnitWriters{Created: c.writer, Edited: c.writer}
		it := routed(t, Viewer{User: "alice", Self: c.self}, commentRow(w, 0))
		if it.Value("for_you") != c.want || it.Value("audience") != AudienceSession {
			t.Errorf("%s: for_you %v audience %v", c.name, it.Value("for_you"), it.Value("audience"))
		}
	}
}

// Review hand-off routes exclusively to the latest submitter (never waking the
// original creator while the submitter is alive); a reply goes to the comment's
// writer; when the submitter ends, routing falls back to the creator, and when
// all writers end, falls back to the project.
func TestRoutingReasonsAndFallback(t *testing.T) {
	a, b := store.Writer{Session: "s_aaaaaaaa"}, store.Writer{Session: "s_bbbbbbbb"}
	w := &store.UnitWriters{Created: b, Review: a, Edited: a, Comments: map[int64]store.Writer{42: b}}
	it := routed(t, Viewer{User: "alice", Self: a}, commentRow(w, 0))
	if it.Value("for_you") != true || it.Value("reason") != "you submitted T-0007" {
		t.Fatalf("submitter routing: for_you=%v reason=%v", it.Value("for_you"), it.Value("reason"))
	}
	targets, _ := it.Value("target_sessions").([]any)
	if len(targets) != 1 || targets[0] != a.Session {
		t.Fatalf("targets should contain only latest submitter %s: %v", a.Session, targets)
	}
	// Original creator b must NOT receive for_you while latest submitter a is alive.
	if it = routed(t, Viewer{User: "alice", Self: b}, commentRow(w, 0)); it.Value("for_you") != false || it.Value("reason") != "for the agent that submitted T-0007" {
		t.Fatalf("creator should not be woken after handoff: for_you=%v reason=%v", it.Value("for_you"), it.Value("reason"))
	}
	// If latest submitter a ends while creator b is still alive, fall back to creator b.
	onlyBAlive := func(sid string) bool { return sid == b.Session }
	if it = routed(t, Viewer{User: "alice", Self: b, SessionAlive: onlyBAlive}, commentRow(w, 0)); it.Value("for_you") != true || it.Value("reason") != "you created T-0007" {
		t.Fatalf("fallback to live creator when submitter ended: for_you=%v reason=%v", it.Value("for_you"), it.Value("reason"))
	}

	reply := commentRow(w, 42)
	reply.Comment.ReplyToAuthor = "agent:alice"
	if it = routed(t, Viewer{User: "alice", Self: b}, reply); it.Value("for_you") != true || it.Value("reason") != "reply to your comment #42" {
		t.Fatalf("reply for the comment's writer: %v %v", it.Value("for_you"), it.Value("reason"))
	}
	if it = routed(t, Viewer{User: "alice", Self: a}, reply); it.Value("for_you") != false {
		t.Fatal("a reply reached the unit's submitter instead of the comment's writer")
	}

	// Every writer session ended: the project, as before (alice's unit).
	dead := func(string) bool { return false }
	for _, self := range []store.Writer{a, b, {Session: "s_cccccccc"}} {
		it = routed(t, Viewer{User: "alice", AnyAgent: true, Self: self, SessionAlive: dead}, commentRow(w, 0))
		if it.Value("for_you") != true || it.Value("audience") != AudienceProject || it.Value("reason") != "fallback: no owner" {
			t.Fatalf("fallback for %v: %v %v %v", self, it.Value("for_you"), it.Value("audience"), it.Value("reason"))
		}
	}
	// No writer known at all.
	it = routed(t, Viewer{User: "alice", Self: a}, commentRow(&store.UnitWriters{Created: store.Writer{}}, 0))
	if it.Value("audience") != AudienceProject || it.Value("for_you") != true {
		t.Fatalf("no writer: %v %v", it.Value("audience"), it.Value("for_you"))
	}

	// for_you=1 drops the others' items; mine=1 keeps a unit the viewer
	// wrote even when another account's agent created it.
	if items := Items([]store.UpdateRow{commentRow(w, 0)}, Viewer{User: "alice", Self: store.Writer{Session: "s_cccccccc"}, ForYou: true}, nil); len(items) != 0 {
		t.Fatalf("for_you=1 kept another agent's item: %v", items)
	}
	other := commentRow(w, 0)
	other.Creator, other.Assignee = "agent:bob", "bob"
	if items := Items([]store.UpdateRow{other}, Viewer{User: "alice", Self: a, Mine: true}, nil); len(items) != 1 {
		t.Fatal("mine=1 dropped a unit the viewer submitted")
	}
}

// A unit filed from the Inbox wakes no session: the Inbox hands it to the
// one session the person chose.  The feed still lists it; a person's later
// edit on it routes as before, and so does a person creating a unit.
func TestRoutingInboxFilingIsForNoAgent(t *testing.T) {
	v := Viewer{User: "alice", Mine: true, Self: store.Writer{Session: "s_aaaaaaaa"}}
	for _, typ := range []string{"task", "decision", "idea"} {
		filed := unitRow(1, "unit.create", "inbox:infohub", detail("assignee", "alice"))
		filed.Type, filed.Creator = typ, "inbox:infohub"
		if !InboxFiling(filed) {
			t.Fatal("not seen as an Inbox filing")
		}
		listed := Items([]store.UpdateRow{filed}, v, nil)
		for _, it := range listed {
			if it.Value("for_you") != false || it.Value("reason") != "filed from the Inbox" {
				t.Fatalf("%s: for_you %v reason %v", typ, it.Value("for_you"), it.Value("reason"))
			}
		}
		if typ != "idea" && len(listed) != 1 {
			t.Fatalf("%s: the feed should still list it: %v", typ, kinds(listed))
		}
		forYou := v
		forYou.ForYou = true
		if got := Items([]store.UpdateRow{filed}, forYou, nil); len(got) != 0 {
			t.Fatalf("%s: woke a session: %v", typ, kinds(got))
		}
	}
	forYou := v
	forYou.ForYou = true
	edit := unitRow(2, "unit.update", "human:alice", detail("fields", []any{"status"}, "status", detail("from", "open", "to", "done")))
	edit.Creator = "inbox:infohub"
	if got := Items([]store.UpdateRow{edit}, forYou, nil); len(got) != 1 {
		t.Fatalf("a person's edit of a filed unit: %v", kinds(got))
	}
	created := unitRow(3, "unit.create", "human:ui", detail("assignee", "alice"))
	created.Creator = "human:ui"
	if got := Items([]store.UpdateRow{created}, forYou, nil); len(got) != 1 || pyjson.Str(got[0].Value("kind")) != KindAssigned {
		t.Fatalf("a person's new task: %v", kinds(got))
	}
}

// Anti-hijack routing: in multi-session projects, unassigned tasks, mentions,
// and dead-owner units do NOT broadcast for_you=true to every sibling session;
// bound task_ref sessions and explicit session-ID mentions route exclusively.
func TestRoutingAntiHijackMultiSession(t *testing.T) {
	s1 := "s_20261205120000111111"
	s2 := "s_20261205120000222222"
	sDead := "s_20261205120000dead00"
	alive := func(id string) bool { return id == s1 || id == s2 }

	// 1. Assigned task bound to s1 via task_ref routes ONLY to s1.
	assigned := unitRow(20, "unit.create", "human:alice", detail("assignee", "alice"))
	assigned.Creator = "human:alice"
	taskBound := func(uid string) []string {
		if uid == "T-0007" {
			return []string{s1}
		}
		return nil
	}
	v1 := Viewer{User: "alice", Self: store.Writer{Session: s1}, SessionAlive: alive, TaskSessions: taskBound, MultiSession: true}
	v2 := Viewer{User: "alice", Self: store.Writer{Session: s2}, SessionAlive: alive, TaskSessions: taskBound, MultiSession: true}
	if it := routed(t, v1, assigned); it.Value("for_you") != true || it.Value("audience") != AudienceSession {
		t.Fatalf("bound session s1 should receive assigned task: %v %v", it.Value("for_you"), it.Value("reason"))
	}
	if it := routed(t, v2, assigned); it.Value("for_you") != false || it.Value("audience") != AudienceSession {
		t.Fatalf("unbound session s2 must NOT receive s1-bound task: %v %v", it.Value("for_you"), it.Value("reason"))
	}

	// 2. Unowned assigned task with MultiSession=true wakes NEITHER sibling automatically.
	v1Unbound := Viewer{User: "alice", Self: store.Writer{Session: s1}, SessionAlive: alive, MultiSession: true}
	v2Unbound := Viewer{User: "alice", Self: store.Writer{Session: s2}, SessionAlive: alive, MultiSession: true}
	if it := routed(t, v1Unbound, assigned); it.Value("for_you") != false {
		t.Fatalf("multi-session unowned assigned task should not broadcast to s1: %v %v", it.Value("for_you"), it.Value("reason"))
	}
	if it := routed(t, v2Unbound, assigned); it.Value("for_you") != false {
		t.Fatalf("multi-session unowned assigned task should not broadcast to s2: %v %v", it.Value("for_you"), it.Value("reason"))
	}

	// 3. Dead-owner unit with MultiSession=true must NOT wake unrelated s1/s2.
	deadWriters := &store.UnitWriters{Created: store.Writer{Session: sDead}, Edited: store.Writer{Session: sDead}}
	deadComment := commentRow(deadWriters, 0)
	if it := routed(t, v1Unbound, deadComment); it.Value("for_you") != false || it.Value("audience") != AudienceSession {
		t.Fatalf("dead-owner unit must not broadcast in multi-session project: %v %v", it.Value("for_you"), it.Value("reason"))
	}

	// 4. Explicit @session ID mention in comment routes ONLY to that session.
	mentionSess := commentRow(deadWriters, 0)
	mentionSess.Comment.Body = "Please have @" + s2 + " take over this task."
	if it := routed(t, v2Unbound, mentionSess); it.Value("for_you") != true || it.Value("audience") != AudienceSession {
		t.Fatalf("explicitly mentioned session s2 should be woken: %v %v", it.Value("for_you"), it.Value("reason"))
	}
	if it := routed(t, v1Unbound, mentionSess); it.Value("for_you") != false {
		t.Fatalf("unmentioned session s1 must not wake: %v %v", it.Value("for_you"), it.Value("reason"))
	}
}

func TestRoutingMentionPrecedenceAndExternalAgents(t *testing.T) {
	s1 := "s_20261205120000111111"
	s2 := "s_20261205120000222222"
	alive := func(id string) bool { return id == s1 || id == s2 }
	ownedByS1 := &store.UnitWriters{Created: store.Writer{Session: s1}, Edited: store.Writer{Session: s1}}

	// 1. Named external agent (@coder / @agent:alice/coder / @laptop) on a unit
	// owned by ARK session s1 in a MultiSession project is NOT hijacked by s1
	// and NOT dropped by MultiSession or Mine.
	for _, body := range []string{"@coder please review", "@agent:alice/coder please review", "@laptop please review"} {
		row := commentRow(ownedByS1, 0)
		row.Creator, row.Assignee = "bob", "bob"
		row.Comment.Body = body
		vExt := Viewer{
			User: "alice", AgentName: "coder", AgentActor: "agent:alice/coder", TokenLabel: "laptop",
			Mine: true, MultiSession: true, SessionAlive: alive,
		}
		it := routed(t, vExt, row)
		if pyjson.Str(it.Value("kind")) != KindMention || it.Value("for_you") != true || it.Value("audience") != AudienceSession {
			t.Fatalf("%q: got kind=%v for_you=%v audience=%v reason=%v", body, it.Value("kind"), it.Value("for_you"), it.Value("audience"), it.Value("reason"))
		}
	}

	// 2. Explicit @s2 overrides unit owner s1 AND bypasses Mine on another user's unit.
	crossSess := commentRow(ownedByS1, 0)
	crossSess.Creator, crossSess.Assignee = "bob", "bob"
	crossSess.Comment.Body = "@" + s2 + " please take over"
	vS1 := Viewer{User: "alice", Session: s1, Self: store.Writer{Session: s1}, Mine: true, SessionAlive: alive, MultiSession: true}
	vS2 := Viewer{User: "alice", Session: s2, Self: store.Writer{Session: s2}, Mine: true, SessionAlive: alive, MultiSession: true}
	itS2 := routed(t, vS2, crossSess)
	if pyjson.Str(itS2.Value("kind")) != KindMention || itS2.Value("for_you") != true || itS2.Value("audience") != AudienceSession {
		t.Fatalf("@s2 should route exclusively to s2 as KindMention: %s", pyjson.Dumps(itS2))
	}
	itS1 := routed(t, vS1, crossSess)
	if itS1.Value("for_you") != false || itS1.Value("audience") != AudienceSession {
		t.Fatalf("owner s1 must not hijack @s2 mention: %s", pyjson.Dumps(itS1))
	}

	// 3. Generic @agent keeps owner / anti-hijack routing and wakes solo session across Mine.
	genericRow := commentRow(nil, 0)
	genericRow.Creator, genericRow.Assignee = "bob", "bob"
	genericRow.Comment.Body = "@agent please help"
	vSolo := Viewer{User: "alice", Session: s1, Self: store.Writer{Session: s1}, Mine: true, SessionAlive: alive, MultiSession: false}
	itSolo := routed(t, vSolo, genericRow)
	if pyjson.Str(itSolo.Value("kind")) != KindMention || itSolo.Value("for_you") != true || itSolo.Value("audience") != AudienceProject {
		t.Fatalf("solo session should wake on generic @agent: %s", pyjson.Dumps(itSolo))
	}
	if items := Items([]store.UpdateRow{genericRow}, vS1, nil); len(items) != 0 {
		t.Fatalf("multi-session unowned generic @agent with Mine=true should not wake s1: %v", items)
	}

	// 4. Session ID inside inline/fenced code must NOT hijack routing away from unit owner s1.
	codeSess := commentRow(ownedByS1, 0)
	codeSess.Comment.Body = "Look at `" + s2 + "` in logs"
	if it := routed(t, vS1, codeSess); it.Value("for_you") != true {
		t.Fatalf("code-quoted session id should still route to owner s1: %s", pyjson.Dumps(it))
	}
	if it := routed(t, vS2, codeSess); it.Value("for_you") != false {
		t.Fatalf("code-quoted session id must not wake s2: %s", pyjson.Dumps(it))
	}

	// 5. Cross-user generic @agent on another user's unowned unit must NOT bypass Mine into Alice's solo session.
	bobGeneric := commentRow(nil, 0)
	bobGeneric.Actor = "bob"
	bobGeneric.Comment.Author = "bob"
	bobGeneric.Creator, bobGeneric.Assignee = "bob", "bob"
	bobGeneric.Comment.Body = "@agent please help"
	if items := Items([]store.UpdateRow{bobGeneric}, vSolo, nil); len(items) != 0 {
		t.Fatalf("Bob's generic @agent on Bob's unowned unit must not wake Alice's solo session: %v", items)
	}

	// 6. Dead/non-resumable session ID must NOT bypass Mine or leak as for_you.
	deadID := "s_20261205090000dead0001"
	deadRow := commentRow(nil, 0)
	deadRow.Actor, deadRow.Comment.Author = "bob", "bob"
	deadRow.Creator, deadRow.Assignee = "bob", "bob"
	deadRow.Comment.Body = "@" + deadID + " wake up"
	vDead := Viewer{User: "alice", Session: deadID, Self: store.Writer{Session: deadID}, Mine: true, SessionAlive: alive, MultiSession: false}
	if items := Items([]store.UpdateRow{deadRow}, vDead, nil); len(items) != 0 {
		t.Fatalf("dead session should not receive mention bypassing Mine: %v", items)
	}
}

// T-0366: cross-user AnyAgent=false isolation, review group owner routing,
// strict @s_<id> prefix, CanMentionSession privacy gate, and external agent
// handle exclusivity.
func TestRoutingT0366Hardening(t *testing.T) {
	s1 := "s_20261206120000111111"
	s2 := "s_20261206120000222222"
	sBob := "s_20261206120000bbbbbb"
	sDead := "s_20261206120000dead99"
	alive := func(id string) bool { return id == s1 || id == s2 || id == sBob }
	ownedByS1 := &store.UnitWriters{Created: store.Writer{Session: s1}, Review: store.Writer{Session: s1}, Edited: store.Writer{Session: s1}}

	// 1. P0: AnyAgent=false prevents Alice's session from waking on Bob's dead-owner unit.
	bobUnit := commentRow(&store.UnitWriters{Created: store.Writer{Session: sDead}}, 0)
	bobUnit.Creator, bobUnit.Assignee = "agent:bob", "bob"
	vAliceNoAny := Viewer{User: "alice", AnyAgent: false, Mine: true, Session: s1, Self: store.Writer{Session: s1}, SessionAlive: alive, MultiSession: false, ForYou: true}
	if items := Items([]store.UpdateRow{bobUnit}, vAliceNoAny, nil); len(items) != 0 {
		t.Fatalf("AnyAgent=false should never wake Alice on Bob's unit: %v", items)
	}

	// 2. P0: Review group decide & comment route strictly to the group's owner session.
	rgDecide := store.UpdateRow{
		ID: 40, At: "2026-12-06T12:00:00Z", Actor: "human:alice", Action: "review.group.decide",
		Detail:  detail("review", "RG-7", "title", "Release bundle", "created_by", "agent:alice", "action", "accept", "note", "LGTM"),
		Writers: ownedByS1,
	}
	vS1 := Viewer{User: "alice", Session: s1, Self: store.Writer{Session: s1}, Mine: true, SessionAlive: alive, MultiSession: true}
	vS2 := Viewer{User: "alice", Session: s2, Self: store.Writer{Session: s2}, Mine: true, SessionAlive: alive, MultiSession: true}
	itS1 := routed(t, vS1, rgDecide)
	if itS1.Value("for_you") != true || itS1.Value("reason") != "you submitted RG-7" {
		t.Fatalf("RG owner s1 should wake with RG-7 reason: %s", pyjson.Dumps(itS1))
	}
	itS2 := routed(t, vS2, rgDecide)
	if itS2.Value("for_you") != false || itS2.Value("audience") != AudienceSession {
		t.Fatalf("sibling s2 must NOT wake on s1's RG-7 decide: %s", pyjson.Dumps(itS2))
	}
	// Dead-owner RG with MultiSession=true must not broadcast to unrelated sibling sessions.
	rgDead := rgDecide
	rgDead.Writers = &store.UnitWriters{Created: store.Writer{Session: sDead}, Review: store.Writer{Session: sDead}}
	if it := routed(t, vS2, rgDead); it.Value("for_you") != false {
		t.Fatalf("dead-owner RG must not wake unrelated sibling s2: %s", pyjson.Dumps(it))
	}
	// Review group comment carries author and respects isOwnCommentAuthor.
	rgCmt := store.UpdateRow{
		ID: 41, At: "2026-12-06T12:01:00Z", Actor: "human:bob", Action: "review.group.comment",
		Detail: detail("review", "RG-8", "title", "Bob RG", "created_by", "agent:bob", "comment_id", int64(99), "author", "bob", "kind", "comment", "body", "@agent please check"),
	}
	vAliceSolo := Viewer{User: "alice", Session: s1, Self: store.Writer{Session: s1}, Mine: true, SessionAlive: alive, MultiSession: false}
	if items := Items([]store.UpdateRow{rgCmt}, vAliceSolo, nil); len(items) != 0 {
		t.Fatalf("Bob's generic @agent in Bob's RG must not wake Alice's solo session: %v", items)
	}

	// 3. P2: Bare session ID without '@' must NOT hijack routing away from owner s1.
	bareRow := commentRow(ownedByS1, 0)
	bareRow.Comment.Body = "Compared logs against " + s2 + " and it looks fine."
	if it := routed(t, vS1, bareRow); it.Value("for_you") != true {
		t.Fatalf("bare session ID without '@' must keep routing to owner s1: %s", pyjson.Dumps(it))
	}
	if it := routed(t, vS2, bareRow); it.Value("for_you") != false {
		t.Fatalf("bare session ID without '@' must NOT wake s2: %s", pyjson.Dumps(it))
	}

	// 4. P2: CanMentionSession blocks hand-typed @s_<private> of another user.
	privateGate := func(author, sid string) bool {
		return !(author == "alice" && sid == sBob)
	}
	privRow := commentRow(ownedByS1, 0)
	privRow.Comment.Author = "alice"
	privRow.Comment.Body = "@" + sBob + " leak test"
	vBob := Viewer{User: "bob", Session: sBob, Self: store.Writer{Session: sBob}, Mine: true, SessionAlive: alive, CanMentionSession: privateGate}
	if items := Items([]store.UpdateRow{privRow}, vBob, nil); len(items) != 0 {
		t.Fatalf("CanMentionSession denial must prevent waking private sBob: %v", items)
	}
	vS1Gated := vS1
	vS1Gated.CanMentionSession = privateGate
	if it := routed(t, vS1Gated, privRow); it.Value("for_you") != true {
		t.Fatalf("denied @sBob mention must not hijack owner s1: %s", pyjson.Dumps(it))
	}

	// 5. P2: Explicit external agent handle suppresses double-waking ARK owner s1,
	// while human @username still wakes s1.
	isExt := func(h string) bool { return h == "coder" }
	vS1Ext := vS1
	vS1Ext.IsExternalAgentHandle = isExt
	extRow := commentRow(ownedByS1, 0)
	extRow.Comment.Body = "@coder please run benchmark"
	if it := routed(t, vS1Ext, extRow); it.Value("for_you") != false {
		t.Fatalf("explicit external @coder mention must suppress double-waking ARK owner s1: %s", pyjson.Dumps(it))
	}
	humanRow := commentRow(ownedByS1, 0)
	humanRow.Comment.Body = "@alice FYI look at this"
	if it := routed(t, vS1Ext, humanRow); it.Value("for_you") != true {
		t.Fatalf("human @alice mention must still wake ARK owner s1: %s", pyjson.Dumps(it))
	}
}

// T-1040: non-terminal external_watch / unified queue events (KindQueueJobEvent)
// must be annotated as AudienceSession with for_you=true for the owning session
// even under MultiSession=true, and stay hidden from sibling sessions.
func TestQueueJobEventRoutesToOwningSessionInMultiSession(t *testing.T) {
	s1 := "s_20261227000000111111"
	s2 := "s_20261227000000222222"
	alive := func(id string) bool { return id == s1 || id == s2 }
	evRow := store.UpdateRow{
		ID:     42,
		Action: store.GPUJobEventAction,
		Actor:  store.GPUJobActor,
		Detail: pyjson.NewObject(
			"job", "gpu_ext_1",
			"name", "optx-v28-nb",
			"provider", "inspire",
			"execution_mode", "external_watch",
			"event", "started",
			"rule", "started",
			"prev_status", "queued",
			"status", "running",
			"owner", "alice",
			"session", s1,
			"token", "tok_sess1",
		),
	}
	vS1 := Viewer{User: "alice", Session: s1, Self: store.Writer{Session: s1}, Mine: true, MultiSession: true, SessionAlive: alive}
	vS2 := Viewer{User: "alice", Session: s2, Self: store.Writer{Session: s2}, Mine: true, MultiSession: true, SessionAlive: alive}
	it := routed(t, vS1, evRow)
	if pyjson.Str(it.Value("kind")) != KindQueueJobEvent || it.Value("for_you") != true || it.Value("audience") != AudienceSession {
		t.Fatalf("owning session must receive queue_job_event as AudienceSession for_you=true: %s", pyjson.Dumps(it))
	}
	if got := Items([]store.UpdateRow{evRow}, vS2, nil); len(got) != 0 {
		t.Fatalf("sibling session must not receive queue_job_event: %v", got)
	}
	// Watcher polling with the owning session token (Session == "") also gets for_you=true.
	vTok := Viewer{User: "alice", TokenID: "tok_sess1", Mine: true, MultiSession: true, SessionAlive: alive}
	itTok := routed(t, vTok, evRow)
	if itTok.Value("for_you") != true || itTok.Value("audience") != AudienceSession {
		t.Fatalf("owning token watcher must receive queue_job_event as AudienceSession for_you=true: %s", pyjson.Dumps(itTok))
	}
}
