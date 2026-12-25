// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessionnudge

import (
	"context"
	"strings"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

type fake struct {
	sessions []Session
	epoch    string
	rows     []int64 // update ids with an item each
	sent     map[string]string
}

func (f *fake) deps() Deps {
	return Deps{
		Sessions: func() []Session { return f.sessions },
		Top: func(context.Context, string) (string, int64, error) {
			top := int64(0)
			for _, r := range f.rows {
				top = max(top, r)
			}
			return f.epoch, top, nil
		},
		Since: func(_ context.Context, _ Session, after int64) (Batch, error) {
			b := Batch{Epoch: f.epoch, Top: after}
			for _, r := range f.rows {
				if r > after {
					b.Items = append(b.Items, pyjson.NewObject("summary", "alice commented on T-0001"))
					b.Top = max(b.Top, r)
				}
			}
			return b, nil
		},
		Send: func(s Session, text string) error { f.sent[s.ID] = text; return nil },
	}
}

func TestNudgeOnlyIdleSessionsWithNewUpdates(t *testing.T) {
	f := &fake{epoch: "e1", rows: []int64{1, 2}, sent: map[string]string{}}
	f.sessions = []Session{{ID: "s1", ProjectID: "p", Idle: true, Accepts: true}}
	n := &Nudger{D: f.deps()}
	ctx := context.Background()
	if got := n.Tick(ctx); len(got) != 0 {
		t.Fatal("first sight starts at now")
	}
	f.rows = append(f.rows, 3)
	f.sessions[0].Idle = false
	if got := n.Tick(ctx); len(got) != 0 {
		t.Fatal("a busy session is not nudged")
	}
	f.sessions[0].Idle = true
	if got := n.Tick(ctx); len(got) != 1 || !strings.Contains(f.sent["s1"], "1 new update") || !strings.Contains(f.sent["s1"], "/api/agent/v1/updates") {
		t.Fatalf("nudge: %v %q", got, f.sent["s1"])
	}
	if got := n.Tick(ctx); len(got) != 0 {
		t.Fatal("no repeat without new updates")
	}
	f.epoch = "e2"
	if got := n.Tick(ctx); len(got) != 0 {
		t.Fatal("a new history epoch restarts at now")
	}
	// A finished, resumable session is continued with the nudge.
	f.sessions = []Session{{ID: "s2", ProjectID: "p", Stopped: true}}
	n.Tick(ctx)
	f.rows = append(f.rows, 9)
	if got := n.Tick(ctx); len(got) != 1 || got[0] != "s2" {
		t.Fatalf("stopped session: %v", got)
	}
	f.sessions = nil
	n.Tick(ctx)
	if len(n.cursor) != 0 {
		t.Fatal("cursors of ended sessions are dropped")
	}
}

func TestTextListsAtMostFive(t *testing.T) {
	var items []*pyjson.Object
	for i := 0; i < 7; i++ {
		items = append(items, pyjson.NewObject("summary", "x"))
	}
	if s := Text(Session{ID: "s1", ProjectID: "p"}, "", items); !strings.Contains(s, "and 2 more") || strings.Count(s, "- x") != 5 {
		t.Fatal(s)
	}
}

// One format for the watcher's messages and ARK's reminders (T-0053).
func TestTextFormat(t *testing.T) {
	s := Text(Session{ID: "ses_1", ProjectID: "prj_x"}, "BrainStorm", []*pyjson.Object{pyjson.NewObject("summary", "alice replied")})
	for _, want := range []string{"ARK UPDATE for ARK session ses_1, ARK project BrainStorm (prj_x): 1 new update(s)",
		"- alice replied", "If you are not working on ARK project BrainStorm (prj_x) in this session, ignore this message."} {
		if !strings.Contains(s, want) {
			t.Fatalf("lacks %q:\n%s", want, s)
		}
	}
}

// D-0062: images a person attached are listed under the update.
func TestTextAttachments(t *testing.T) {
	it := pyjson.NewObject("summary", "ana commented", "attachments",
		[]any{pyjson.NewObject("id", int64(4), "url", "/api/agent/v1/media/4/raw")})
	s := Text(Session{ID: "s1", ProjectID: "p"}, "", []*pyjson.Object{it})
	if !strings.Contains(s, "- ana commented\n  attachment (image; download it with your ARK token, then open it): GET /api/agent/v1/media/4/raw\n") {
		t.Fatal(s)
	}
}

// A session whose own watcher waits on the feed is not reminded as well;
// its cursor follows the feed, so it is not reminded of those updates later.
func TestNudgeSkipsSessionsWithTheirOwnWatcher(t *testing.T) {
	f := &fake{epoch: "e1", rows: []int64{1}, sent: map[string]string{}}
	f.sessions = []Session{{ID: "s1", ProjectID: "p", Idle: true, Accepts: true, Watching: true}}
	n := &Nudger{D: f.deps()}
	ctx := context.Background()
	n.Tick(ctx)
	f.rows = append(f.rows, 2)
	if got := n.Tick(ctx); len(got) != 0 {
		t.Fatalf("nudged a session with its own watcher: %v", got)
	}
	f.sessions[0].Watching = false
	if got := n.Tick(ctx); len(got) != 0 {
		t.Fatal("reminded of updates its watcher already delivered")
	}
	f.rows = append(f.rows, 3)
	if got := n.Tick(ctx); len(got) != 1 {
		t.Fatalf("after the watcher stopped: %v", got)
	}
}

// The cursor is saved as it moves; a new nudger (a server restart) goes on
// from the saved one, so updates held back while a turn ran are delivered.
func TestNudgeCursorSurvivesRestart(t *testing.T) {
	f := &fake{epoch: "e1", rows: []int64{1}, sent: map[string]string{}}
	saved := map[string]cursor{}
	d := f.deps()
	d.Load = func(id string) (string, int64, bool) { c, ok := saved[id]; return c.epoch, c.after, ok }
	d.Save = func(id, epoch string, after int64) { saved[id] = cursor{epoch, after} }
	f.sessions = []Session{{ID: "s1", ProjectID: "p", Accepts: true}} // a turn runs
	ctx := context.Background()
	(&Nudger{D: d}).Tick(ctx)
	if saved["s1"] != (cursor{"e1", 1}) {
		t.Fatalf("first sight saved: %+v", saved)
	}
	f.rows = append(f.rows, 2, 3)
	restarted := &Nudger{D: d}
	restarted.Tick(ctx) // still in its turn
	f.sessions[0].Idle = true
	if got := restarted.Tick(ctx); len(got) != 1 || !strings.Contains(f.sent["s1"], "2 new update") {
		t.Fatalf("after the restart: %v %q", got, f.sent["s1"])
	}
	if saved["s1"] != (cursor{"e1", 3}) {
		t.Fatalf("delivered cursor saved: %+v", saved)
	}
}

// Background work that finished while the session rests is told once, in
// one message with people's updates; never while a turn runs; the ack runs
// only after the message was sent; and not more often than bgEvery.
func TestBackgroundNoticesCoalesce(t *testing.T) {
	f := &fake{epoch: "e1", rows: []int64{1}, sent: map[string]string{}}
	f.sessions = []Session{{ID: "s1", ProjectID: "p", Accepts: true}}
	var pending []Notice
	acked := 0
	d := f.deps()
	d.Background = func(s Session) ([]Notice, func()) {
		if len(pending) == 0 {
			return nil, nil
		}
		return pending, func() { acked += len(pending); pending = nil }
	}
	n := &Nudger{D: d}
	ctx := context.Background()
	n.Tick(ctx) // first sight
	pending = []Notice{{Line: `Background task sh_1 "Train" completed (exit 0)`, Tail: "epoch 9 loss 0.1\nsaved model.pt"},
		{Line: `Sub-agent ag_2 "Review" completed`}}
	f.rows = append(f.rows, 2)
	if got := n.Tick(ctx); len(got) != 0 || acked != 0 {
		t.Fatal("told while a turn runs")
	}
	f.sessions[0].Idle = true
	if got := n.Tick(ctx); len(got) != 1 || acked != 2 {
		t.Fatalf("not told at rest: %v %d", got, acked)
	}
	msg := f.sent["s1"]
	for _, want := range []string{"1 new update(s) from people while you were idle; 2 background task(s) of this session finished:",
		`- Background task sh_1 "Train" completed (exit 0)`, "    saved model.pt", `- Sub-agent ag_2 "Review" completed`,
		"do not poll"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("lacks %q:\n%s", want, msg)
		}
	}
	if strings.Count(msg, "ARK UPDATE") != 1 {
		t.Fatal("not one message")
	}
	pending = []Notice{{Line: "Background task sh_3 completed"}}
	if got := n.Tick(ctx); len(got) != 0 {
		t.Fatal("background notices are spaced")
	}
	n.lastBg["s1"] = n.lastBg["s1"].Add(-bgEvery)
	failSend := d
	failSend.Send = func(Session, string) error { return context.Canceled }
	n.D = failSend
	if n.Tick(ctx); acked != 2 {
		t.Fatal("acked although the message was not sent")
	}
	n.D = d
	if got := n.Tick(ctx); len(got) != 1 || acked != 3 || strings.Contains(f.sent["s1"], "from people") {
		t.Fatalf("background-only: %v %q", got, f.sent["s1"])
	}
}

// A GPU job the session queued is listed with its log tail and the log link.
func TestComposeGPUJob(t *testing.T) {
	job := pyjson.NewObject("kind", "gpu_job_done", "summary", `GPU job gpu_1 "train" errored on h20 (exit 1)`,
		"log_tail", "Traceback\nCUDA out of memory", "link", "/api/agent/v1/gpu/jobs/gpu_1/logs")
	s := Compose(Session{ID: "ses_1", ProjectID: "prj_x"}, "Lab", []*pyjson.Object{job}, nil)
	for _, want := range []string{"ARK UPDATE for ARK session ses_1, ARK project Lab (prj_x): 1 GPU job(s) you queued ended:",
		`- GPU job gpu_1 "train" errored on h20 (exit 1)`, "  last 2 line(s) of output:\n    Traceback\n    CUDA out of memory",
		"full log: GET /api/agent/v1/gpu/jobs/gpu_1/logs"} {
		if !strings.Contains(s, want) {
			t.Fatalf("lacks %q:\n%s", want, s)
		}
	}
	if strings.Contains(s, "ignore this message") {
		t.Fatal("the session's own job is not someone else's project")
	}
}

// T-0481: ExtraProjects keeps independent per-project cursors, persists them
// across restarts, emits cross-project X-ARK-Project instructions, and delivers
// at most one project wake-up per session per tick without dropping others.
func TestNudgeCrossProjectCursorsAndRestart(t *testing.T) {
	ctx := context.Background()
	homeRows := []int64{1}
	extraRows := []int64{10}
	var sentMsgs []string
	savedHome := map[string]cursor{}
	savedExtra := map[cursorKey]cursor{
		{sessionID: "s1", projectID: "prj_a"}: {epoch: "ea", after: 10},
	}

	sess := []Session{{
		ID:            "s1",
		ProjectID:     "prj_b",
		ExtraProjects: []string{"prj_a"},
		Idle:          true,
		Accepts:       true,
	}}

	makeDeps := func() Deps {
		return Deps{
			Sessions: func() []Session { return sess },
			ProjectName: func(id string) string {
				if id == "prj_a" {
					return "ARK_Develop"
				}
				return "PredActorV2"
			},
			Top: func(_ context.Context, pid string) (string, int64, error) {
				if pid == "prj_a" {
					return "ea", extraRows[len(extraRows)-1], nil
				}
				return "eb", homeRows[len(homeRows)-1], nil
			},
			Since: func(_ context.Context, _ Session, after int64) (Batch, error) {
				b := Batch{Epoch: "eb", Top: after}
				for _, r := range homeRows {
					if r > after {
						b.Items = append(b.Items, pyjson.NewObject("summary", "home update", "audience", "session"))
						b.Top = max(b.Top, r)
					}
				}
				return b, nil
			},
			SinceProject: func(_ context.Context, _ Session, pid string, after int64) (Batch, error) {
				if pid != "prj_a" {
					t.Fatalf("unexpected project %s", pid)
				}
				b := Batch{Epoch: "ea", Top: after}
				for _, r := range extraRows {
					if r > after {
						b.Items = append(b.Items, pyjson.NewObject("summary", "MasterYip sent back F-0084", "audience", "session", "reason", "you submitted F-0084"))
						b.Top = max(b.Top, r)
					}
				}
				return b, nil
			},
			Load: func(id string) (string, int64, bool) {
				c, ok := savedHome[id]
				return c.epoch, c.after, ok
			},
			Save: func(id, epoch string, after int64) {
				savedHome[id] = cursor{epoch, after}
			},
			LoadProject: func(id, pid string) (string, int64, bool) {
				c, ok := savedExtra[cursorKey{id, pid}]
				return c.epoch, c.after, ok
			},
			SaveProject: func(id, pid, epoch string, after int64) {
				savedExtra[cursorKey{id, pid}] = cursor{epoch, after}
			},
			Send: func(_ Session, text string) error {
				sentMsgs = append(sentMsgs, text)
				return nil
			},
		}
	}

	n := &Nudger{D: makeDeps()}
	if got := n.Tick(ctx); len(got) != 0 {
		t.Fatalf("prime tick should send nothing: %v", got)
	}

	// Cross-project update arrives while home project is quiet.
	extraRows = append(extraRows, 11)
	if got := n.Tick(ctx); len(got) != 1 || got[0] != "s1" {
		t.Fatalf("cross-project wake failed: %v", got)
	}
	if len(sentMsgs) != 1 {
		t.Fatalf("expected 1 message, got %d", len(sentMsgs))
	}
	for _, want := range []string{
		"ARK UPDATE for ARK session s1 (home project PredActorV2 (prj_b)), cross-project ARK project ARK_Develop (prj_a)",
		"MasterYip sent back F-0084 (you submitted F-0084)",
		"X-ARK-Project: prj_a",
	} {
		if !strings.Contains(sentMsgs[0], want) {
			t.Fatalf("missing %q in:\n%s", want, sentMsgs[0])
		}
	}
	if got := n.Tick(ctx); len(got) != 0 {
		t.Fatalf("duplicate wake without new events: %v", got)
	}

	// Simulate restart: both home and extra updates arrive; delivered across two ticks with 0 loss & 0 dupes.
	homeRows = append(homeRows, 2)
	extraRows = append(extraRows, 12)
	restarted := &Nudger{D: makeDeps()}
	if got := restarted.Tick(ctx); len(got) != 1 || len(sentMsgs) != 2 || !strings.Contains(sentMsgs[1], "home update") {
		t.Fatalf("first post-restart tick should deliver home update: got=%v msgs=%v", got, sentMsgs)
	}
	if got := restarted.Tick(ctx); len(got) != 1 || len(sentMsgs) != 3 || !strings.Contains(sentMsgs[2], "F-0084") {
		t.Fatalf("second post-restart tick should deliver queued cross-project update: got=%v msgs=%v", got, sentMsgs)
	}
	if got := restarted.Tick(ctx); len(got) != 0 {
		t.Fatalf("unexpected repeat after restart: %v", got)
	}

	// Removing prj_a from ExtraProjects drops its in-memory cursor.
	sess[0].ExtraProjects = nil
	restarted.Tick(ctx)
	if len(restarted.extraCursor) != 0 {
		t.Fatalf("stale extraCursor not pruned: %+v", restarted.extraCursor)
	}
}

// T-0530: running sessions with LiveSteer=true receive ARK updates directly
// without waiting for turn end, while resting background notices still wait for Idle.
func TestNudgeLiveSteerDeliversWhileRunning(t *testing.T) {
	f := &fake{epoch: "e1", rows: []int64{1}, sent: map[string]string{}}
	f.sessions = []Session{{ID: "s1", ProjectID: "p", Idle: false, Accepts: true, LiveSteer: true}}
	bgCalls := 0
	d := f.deps()
	d.Background = func(Session) ([]Notice, func()) {
		bgCalls++
		return []Notice{{Line: "Background task sh_1 completed"}}, func() {}
	}
	n := &Nudger{D: d}
	ctx := context.Background()
	if got := n.Tick(ctx); len(got) != 0 {
		t.Fatalf("first sight: %v", got)
	}
	f.rows = append(f.rows, 2)
	if got := n.Tick(ctx); len(got) != 1 || got[0] != "s1" {
		t.Fatalf("live-steer running session should receive ARK updates directly: %v", got)
	}
	if !strings.Contains(f.sent["s1"], "1 new update") {
		t.Fatalf("unexpected message: %q", f.sent["s1"])
	}
	if bgCalls != 0 {
		t.Fatalf("background notices should wait until Idle=true, got %d calls", bgCalls)
	}
}

// T-0894: when a long-idle session trails behind hundreds of unrelated activity
// rows, a single Tick drains consecutive pages (More=true) and delivers the
// send-back immediately without waiting for multiple 30s ticks or repeating.
func TestNudgeCatchupDrainsMultiplePagesInOneTick(t *testing.T) {
	ctx := context.Background()
	var savedAfter int64 = 10
	var sentMsgs []string
	pagesFetched := 0
	n := &Nudger{
		D: Deps{
			Sessions: func() []Session {
				return []Session{{ID: "s_old", ProjectID: "p", Stopped: true, Accepts: true}}
			},
			Load: func(id string) (string, int64, bool) { return "e1", savedAfter, true },
			Save: func(id, epoch string, after int64) { savedAfter = after },
			Since: func(_ context.Context, _ Session, after int64) (Batch, error) {
				pagesFetched++
				switch after {
				case 10:
					return Batch{Epoch: "e1", Top: 210, More: true}, nil
				case 210:
					return Batch{Epoch: "e1", Top: 410, More: true}, nil
				case 410:
					return Batch{
						Epoch: "e1",
						Top:   610,
						More:  true,
						Items: []*pyjson.Object{pyjson.NewObject("kind", "sent_back", "summary", "MasterYip sent back T-0042")},
					}, nil
				case 610:
					return Batch{Epoch: "e1", Top: 650, More: false}, nil
				default:
					return Batch{Epoch: "e1", Top: after, More: false}, nil
				}
			},
			Send: func(_ Session, text string) error {
				sentMsgs = append(sentMsgs, text)
				return nil
			},
		},
	}

	if got := n.Tick(ctx); len(got) != 1 || got[0] != "s_old" {
		t.Fatalf("expected s_old to be woken in a single catch-up tick, got %v", got)
	}
	if pagesFetched != 4 {
		t.Fatalf("expected 4 pages drained in one tick, got %d", pagesFetched)
	}
	if savedAfter != 650 {
		t.Fatalf("cursor did not advance to final top 650: got %d", savedAfter)
	}
	if len(sentMsgs) != 1 || !strings.Contains(sentMsgs[0], "MasterYip sent back T-0042") {
		t.Fatalf("unexpected sent messages: %v", sentMsgs)
	}
	if got := n.Tick(ctx); len(got) != 0 {
		t.Fatalf("duplicate wake after catch-up: %v", got)
	}
}

// T-0894: draining multiple empty catch-up pages advances the persisted cursor
// cleanly without waking the sleeping session.
func TestNudgeCatchupEmptyPagesAdvanceCursorWithoutWake(t *testing.T) {
	ctx := context.Background()
	var savedAfter int64 = 100
	sendCalls := 0
	n := &Nudger{
		D: Deps{
			Sessions: func() []Session {
				return []Session{{ID: "s_old", ProjectID: "p", Stopped: true, Accepts: true}}
			},
			Load: func(id string) (string, int64, bool) { return "e1", savedAfter, true },
			Save: func(id, epoch string, after int64) { savedAfter = after },
			Since: func(_ context.Context, _ Session, after int64) (Batch, error) {
				if after < 500 {
					return Batch{Epoch: "e1", Top: after + 200, More: after+200 < 500}, nil
				}
				return Batch{Epoch: "e1", Top: after, More: false}, nil
			},
			Send: func(_ Session, _ string) error {
				sendCalls++
				return nil
			},
		},
	}
	if got := n.Tick(ctx); len(got) != 0 {
		t.Fatalf("empty catch-up should not wake session: %v", got)
	}
	if sendCalls != 0 {
		t.Fatalf("Send called %d times on empty catch-up", sendCalls)
	}
	if savedAfter != 500 {
		t.Fatalf("expected cursor to catch up to 500, got %d", savedAfter)
	}
}
