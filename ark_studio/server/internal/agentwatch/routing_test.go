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
