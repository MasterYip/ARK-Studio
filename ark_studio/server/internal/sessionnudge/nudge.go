// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Package sessionnudge reminds an agent that ARK launched (Run panel,
// session sidebar) of people's replies in ARK while the agent sits idle
// (T-0053, 2026-11-19).  An external agent watches the update feed itself
// (GET /api/agent/v1/updates, the watcher scripts); a session ARK started
// is woken from here: a running, idle session that takes follow-up input
// gets the people's updates since the last look as one short input turn,
// and a finished one-shot run (claude -p, codex exec) that can be resumed
// natively is continued with it.  These are people's replies, not idle
// reminders, so no project setting turns them off (T-0109): the session was
// told at launch (ARK_WAKE=ark) that ARK wakes it and starts no watcher.
//
// The package knows nothing about the server: the caller supplies the
// sessions, the update feed and the way to send input (Deps).
package sessionnudge

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"arkstudio/go/internal/compat/pyjson"
)

// Session is one ARK-launched session as the nudger sees it.
type Session struct {
	ID            string
	ProjectID     string
	ExtraProjects []string // non-home projects this session wrote to (T-0481)
	User          string   // the account it acts for
	Idle          bool     // running and quiet for a while (between turns, even while its sub-agents or background tasks run)
	Accepts       bool     // takes follow-up input
	LiveSteer     bool     // running and accepts direct mid-turn updates without waiting for turn end
	Stopped       bool     // finished recently and can be resumed with a new turn
	Watching      bool     // a watcher of its own is waiting on the update feed
}

// Batch is the people's updates after a cursor.
type Batch struct {
	Items []*pyjson.Object
	Epoch string
	Top   int64
	More  bool // true when the activity feed still has more rows after Top
}

// Deps connects the nudger to the server.
type Deps struct {
	Sessions func() []Session
	Top      func(ctx context.Context, projectID string) (epoch string, top int64, err error)
	Since    func(ctx context.Context, s Session, after int64) (Batch, error)
	// SinceProject reads updates for an explicit target projectID (optional;
	// used for ExtraProjects cross-project watches).
	SinceProject func(ctx context.Context, s Session, projectID string, after int64) (Batch, error)
	Send         func(s Session, text string) error
	// ProjectName names the project in the message (optional).
	ProjectName func(projectID string) string
	// Load and Save keep a session's cursor across server restarts
	// (optional): updates held back before a restart are still delivered.
	Load func(sessionID string) (epoch string, after int64, ok bool)
	Save func(sessionID, epoch string, after int64)
	// LoadProject and SaveProject persist per-project cursors for ExtraProjects
	// (optional).
	LoadProject func(sessionID, projectID string) (epoch string, after int64, ok bool)
	SaveProject func(sessionID, projectID, epoch string, after int64)
	// Background is the session's own background work (background shell
	// commands, sub-agents) that finished while it rested and that the CLI
	// did not take up itself (optional).  ack marks them told; it is called
	// only after the message was sent.
	Background func(s Session) (notices []Notice, ack func())
}

// Notice is one finished piece of a session's background work.
type Notice struct {
	Line string // "Background task sh_1 \"Train\" finished (exit 0)"
	Tail string // the last lines of its output ("" when unknown)
}

// bgEvery spaces background notices of one session.
const bgEvery = time.Minute

// Bounded catch-up limits when a long-idle session wakes up behind many
// unrelated activity rows (T-0894): drain up to 25 pages (5,000 rows) per tick
// without blocking indefinitely or flooding one message.
const (
	maxCatchupPages = 25
	maxCatchupItems = 200
)

type cursor struct {
	epoch string
	after int64
}

type cursorKey struct {
	sessionID string
	projectID string
}

// Nudger keeps one feed cursor per session (plus per-project cursors for
// cross-project watches in Session.ExtraProjects) and bounds transient Send retries.
type Nudger struct {
	D           Deps
	mu          sync.Mutex
	cursor      map[string]cursor
	extraCursor map[cursorKey]cursor
	lastBg      map[string]time.Time
	retries     map[string]*retryState
}

// Tick looks once at every session; it returns the sessions nudged.
func (n *Nudger) Tick(ctx context.Context) []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.cursor == nil {
		n.cursor = map[string]cursor{}
	}
	if n.extraCursor == nil {
		n.extraCursor = map[cursorKey]cursor{}
	}
	if n.lastBg == nil {
		n.lastBg = map[string]time.Time{}
	}
	var sent []string
	live := map[string]bool{}
	liveExtra := map[cursorKey]bool{}
	for _, s := range n.D.Sessions() {
		live[s.ID] = true
		for _, pid := range s.ExtraProjects {
			if pid != "" && pid != s.ProjectID {
				liveExtra[cursorKey{sessionID: s.ID, projectID: pid}] = true
			}
		}
		if s.ProjectID == "" {
			continue
		}
		deliverable := ((s.Idle || s.LiveSteer) && s.Accepts) || s.Stopped
		c, ok := n.cursor[s.ID]
		if !ok && n.D.Load != nil { // seen before a restart: go on from there
			if epoch, after, saved := n.D.Load(s.ID); saved {
				c, ok = cursor{epoch, after}, true
				n.cursor[s.ID] = c
			}
		}
		homeSent := false
		homeSendFailed := false
		if !ok { // first sight: the feed starts now
			if epoch, top, err := n.D.Top(ctx, s.ProjectID); err == nil {
				n.set(s.ID, cursor{epoch, top})
			}
		} else {
			// Deliver ARK updates directly while running when the harness supports
			// live mid-turn steer (s.LiveSteer), or between turns (s.Idle), or by
			// resuming a recently stopped session (s.Stopped).
			next, fetched := c, false
			var items []*pyjson.Object
			switch {
			case s.Watching: // its own watcher wakes it: one wake-up per update
				if epoch, top, err := n.D.Top(ctx, s.ProjectID); err == nil {
					n.set(s.ID, cursor{epoch, top})
				}
			case deliverable:
				res, nextCur, epochReset, okFetch := n.fetchSince(ctx, s, c, n.D.Since)
				if !okFetch {
					break
				}
				if epochReset { // history replaced: start again at now
					n.set(s.ID, nextCur)
					break
				}
				items, next, fetched = res, nextCur, true
			}
			// Background work of the session that finished while it rests
			// (the CLI did not wake itself): one message, at most every bgEvery.
			var notices []Notice
			var ack func()
			if s.Idle && s.Accepts && n.D.Background != nil && time.Since(n.lastBg[s.ID]) >= bgEvery {
				notices, ack = n.D.Background(s)
			}
			if len(items) == 0 && len(notices) == 0 {
				if fetched {
					n.set(s.ID, next)
				}
			} else {
				name := ""
				if n.D.ProjectName != nil {
					name = n.D.ProjectName(s.ProjectID)
				}
				if n.retries == nil {
					n.retries = map[string]*retryState{}
				}
				rs := n.retries[s.ID]
				if rs != nil && rs.lastAfter == next.after && rs.failures > MaxTransientRetry && time.Now().Before(rs.coolUntil) {
					homeSendFailed = true
				} else if err := n.D.Send(s, Compose(s, name, items, notices)); err != nil {
					homeSendFailed = true // bounded transient retry (max 2 retries before cooldown)
					if rs == nil || rs.lastAfter != next.after {
						rs = &retryState{lastAfter: next.after}
						n.retries[s.ID] = rs
					}
					rs.failures++
					if rs.failures > MaxTransientRetry {
						rs.coolUntil = time.Now().Add(5 * time.Minute)
					}
				} else {
					delete(n.retries, s.ID)
					if fetched {
						n.set(s.ID, next)
					}
					if len(notices) > 0 {
						n.lastBg[s.ID] = time.Now()
						if ack != nil {
							ack()
						}
					}
					sent = append(sent, s.ID)
					homeSent = true
				}
			}
		}
		if homeSent || homeSendFailed || len(s.ExtraProjects) == 0 || n.D.SinceProject == nil {
			continue
		}
		if n.tickExtraProjects(ctx, s, deliverable) {
			sent = append(sent, s.ID)
		}
	}
	for id := range n.cursor {
		if !live[id] {
			delete(n.cursor, id)
		}
	}
	for k := range n.extraCursor {
		if !live[k.sessionID] || !liveExtra[k] {
			delete(n.extraCursor, k)
		}
	}
	for id := range n.lastBg {
		if !live[id] {
			delete(n.lastBg, id)
		}
	}
	return sent
}

func (n *Nudger) tickExtraProjects(ctx context.Context, s Session, resting bool) bool {
	for _, pid := range s.ExtraProjects {
		if pid == "" || pid == s.ProjectID {
			continue
		}
		key := cursorKey{sessionID: s.ID, projectID: pid}
		ec, ok := n.extraCursor[key]
		if !ok && n.D.LoadProject != nil {
			if epoch, after, saved := n.D.LoadProject(s.ID, pid); saved {
				ec, ok = cursor{epoch, after}, true
				n.extraCursor[key] = ec
			}
		}
		if !ok {
			if epoch, top, err := n.D.Top(ctx, pid); err == nil {
				n.setExtra(key, cursor{epoch, top})
			}
			continue
		}
		if s.Watching || !resting {
			continue
		}
		items, next, epochReset, okFetch := n.fetchSince(ctx, s, ec, func(ctx context.Context, s Session, after int64) (Batch, error) {
			return n.D.SinceProject(ctx, s, pid, after)
		})
		if !okFetch {
			continue
		}
		if epochReset {
			n.setExtra(key, next)
			continue
		}
		if len(items) == 0 {
			n.setExtra(key, next)
			continue
		}
		targetName, homeName := "", ""
		if n.D.ProjectName != nil {
			targetName = n.D.ProjectName(pid)
			homeName = n.D.ProjectName(s.ProjectID)
		}
		if err := n.D.Send(s, ComposeProject(s, pid, targetName, homeName, items, nil)); err != nil {
			return false // retry next tick without advancing cursor
		}
		n.setExtra(key, next)
		return true // at most one wake-up turn per session per tick
	}
	return false
}

// fetchSince drains up to maxCatchupPages consecutive pages when a session's
// cursor trails behind many unrelated activity rows, stopping early on epoch
// reset, error, end of feed, or once maxCatchupItems matching updates accrue.
func (n *Nudger) fetchSince(
	ctx context.Context,
	s Session,
	start cursor,
	fn func(ctx context.Context, s Session, after int64) (Batch, error),
) (items []*pyjson.Object, next cursor, epochReset bool, ok bool) {
	cur := start
	for page := 0; page < maxCatchupPages; page++ {
		b, err := fn(ctx, s, cur.after)
		if err != nil {
			if page == 0 {
				return nil, cur, false, false
			}
			return items, cur, false, true
		}
		if b.Epoch != cur.epoch {
			return nil, cursor{b.Epoch, b.Top}, true, true
		}
		if len(b.Items) > 0 {
			items = append(items, b.Items...)
		}
		progressed := b.Top > cur.after
		cur = cursor{cur.epoch, b.Top}
		if !b.More || !progressed || len(items) >= maxCatchupItems {
			break
		}
	}
	return items, cur, false, true
}

// set moves a session's cursor and saves it when it changed (caller holds n.mu).
func (n *Nudger) set(id string, c cursor) {
	if old, ok := n.cursor[id]; ok && old == c {
		return
	}
	n.cursor[id] = c
	if n.D.Save != nil {
		n.D.Save(id, c.epoch, c.after)
	}
}

func (n *Nudger) setExtra(k cursorKey, c cursor) {
	if old, ok := n.extraCursor[k]; ok && old == c {
		return
	}
	n.extraCursor[k] = c
	if n.D.SaveProject != nil {
		n.D.SaveProject(k.sessionID, k.projectID, c.epoch, c.after)
	}
}

// Run ticks until ctx ends.
func (n *Nudger) Run(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			n.Tick(ctx)
		}
	}
}

const (
	maxListed   = 5
	maxTailRows = 12
)

// Text is the input turn for people's updates (Compose without notices).
func Text(s Session, projectName string, items []*pyjson.Object) string {
	return Compose(s, projectName, items, nil)
}

// Compose is the input turn: what happened, then what to do.  It opens like
// the watcher's messages: "ARK UPDATE for <agent>, ARK project <name> (<id>)".
// Feed items of kind gpu_job_done (a GPU job the session queued ended) and
// background notices are listed apart from people's updates.
func Compose(s Session, projectName string, items []*pyjson.Object, notices []Notice) string {
	return ComposeProject(s, s.ProjectID, projectName, projectName, items, notices)
}

// ComposeProject builds the wake-up message for updates coming from
// targetProjectID. When targetProjectID differs from s.ProjectID, the message
// names both projects and instructs the session to pass X-ARK-Project so it
// reads and responds against the target project rather than its default project.
func ComposeProject(s Session, targetProjectID, targetProjectName, homeProjectName string, items []*pyjson.Object, notices []Notice) string {
	if targetProjectID == "" {
		targetProjectID = s.ProjectID
	}
	crossProject := targetProjectID != "" && s.ProjectID != "" && targetProjectID != s.ProjectID
	var people, jobs, jobEvents []*pyjson.Object
	for _, it := range items {
		switch pyjson.Str(it.Value("kind")) {
		case "gpu_job_done":
			jobs = append(jobs, it)
		case "queue_job_event":
			jobEvents = append(jobEvents, it)
		default:
			people = append(people, it)
		}
	}
	var b strings.Builder
	project := targetProjectID
	if targetProjectName != "" {
		project = targetProjectName + " (" + targetProjectID + ")"
	}
	homeProject := s.ProjectID
	if homeProjectName != "" {
		homeProject = homeProjectName + " (" + s.ProjectID + ")"
	}
	// exact: every update was routed to this session (agentwatch routing:
	// it wrote the unit or the comment); otherwise some went to the whole
	// project because no writer of the unit could be woken.
	exact := len(people) > 0
	for _, it := range people {
		exact = exact && pyjson.Str(it.Value("audience")) == "session"
	}
	var parts []string
	switch {
	case exact:
		parts = append(parts, fmt.Sprintf("%d new update(s) from people on units this session worked on, while you were idle", len(people)))
	case len(people) > 0:
		parts = append(parts, fmt.Sprintf("%d new update(s) from people while you were idle", len(people)))
	}
	if len(jobs) > 0 {
		parts = append(parts, fmt.Sprintf("%d GPU job(s) you queued ended", len(jobs)))
	}
	if len(jobEvents) > 0 {
		parts = append(parts, fmt.Sprintf("%d queue job update(s)", len(jobEvents)))
	}
	if len(notices) > 0 {
		parts = append(parts, fmt.Sprintf("%d background task(s) of this session finished", len(notices)))
	}
	if crossProject {
		fmt.Fprintf(&b, "ARK UPDATE for ARK session %s (home project %s), cross-project ARK project %s: %s:\n",
			s.ID, homeProject, project, strings.Join(parts, "; "))
	} else {
		fmt.Fprintf(&b, "ARK UPDATE for ARK session %s, ARK project %s: %s:\n", s.ID, project, strings.Join(parts, "; "))
	}
	for i, it := range people {
		if i == maxListed {
			fmt.Fprintf(&b, "- and %d more\n", len(people)-maxListed)
			break
		}
		line := pyjson.Str(it.Value("summary"))
		if pyjson.Str(it.Value("audience")) == "session" {
			if why := strValue(it.Value("reason")); why != "" {
				line += " (" + why + ")"
			}
		}
		fmt.Fprintf(&b, "- %s\n", line)
		writeAttachments(&b, it.Value("attachments"))
	}
	for i, it := range jobs {
		if i == maxListed {
			fmt.Fprintf(&b, "- and %d more GPU job(s): GET /api/agent/v1/gpu/jobs\n", len(jobs)-maxListed)
			break
		}
		fmt.Fprintf(&b, "- %s\n", pyjson.Str(it.Value("summary")))
		writeTail(&b, strValue(it.Value("log_tail")))
		if link := strValue(it.Value("link")); link != "" {
			fmt.Fprintf(&b, "  full log: GET %s\n", link)
		}
	}
	for i, it := range jobEvents {
		if i == maxListed {
			fmt.Fprintf(&b, "- and %d more queue job update(s): GET /api/agent/v1/queue/jobs\n", len(jobEvents)-maxListed)
			break
		}
		fmt.Fprintf(&b, "- %s\n", pyjson.Str(it.Value("summary")))
		writeTail(&b, strValue(it.Value("log_tail")))
		if link := strValue(it.Value("link")); link != "" {
			fmt.Fprintf(&b, "  details: GET %s\n", link)
		}
	}
	for i, nt := range notices {
		if i == maxListed {
			fmt.Fprintf(&b, "- and %d more\n", len(notices)-maxListed)
			break
		}
		fmt.Fprintf(&b, "- %s\n", nt.Line)
		writeTail(&b, nt.Tail)
	}
	if len(people) > 0 {
		if crossProject {
			fmt.Fprintf(&b, "This update is for your session %s on units you worked on in ARK project %s (your session's default project is %s). "+
				"Read GET /api/agent/v1/updates with header X-ARK-Project: %s, act on the items with for_you under the core rules (reply with reply_to, resolve, "+
				"record decisions, set review for what I must look at) using X-ARK-Project: %s, then go on. If you already handled them, say so in one line.",
				s.ID, project, homeProject, targetProjectID, targetProjectID)
		} else {
			b.WriteString("Read GET /api/agent/v1/updates, act on the items with for_you under the core rules (reply with reply_to, resolve, " +
				"record decisions, set review for what I must look at), then go on. If you already handled them, say so in one line.")
			if !exact {
				b.WriteString(" If you are not working on ARK project " + project + " in this session, ignore this message.")
			}
		}
	}
	if len(jobs)+len(notices) > 0 {
		if len(people) > 0 {
			b.WriteString(" ")
		}
		b.WriteString("Check the result of the work that ended and go on with what waited for it. " +
			"ARK tells you when such work ends: do not poll for it.")
	}
	return b.String()
}

func strValue(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

// writeTail adds the last lines of an output, indented.
// writeAttachments lists the images a person's comment or message refers to
// (D-0062): the agent downloads each with its ARK token and opens it.
func writeAttachments(b *strings.Builder, v any) {
	list, _ := v.([]any)
	for _, x := range list {
		a, ok := x.(*pyjson.Object)
		if !ok {
			continue
		}
		if url := strValue(a.Value("url")); url != "" {
			fmt.Fprintf(b, "  attachment (image; download it with your ARK token, then open it): GET %s\n", url)
		}
	}
}

func writeTail(b *strings.Builder, tail string) {
	tail = strings.TrimRight(strings.ReplaceAll(tail, "\r\n", "\n"), "\n ")
	if strings.TrimSpace(tail) == "" {
		return
	}
	lines := strings.Split(tail, "\n")
	if len(lines) > maxTailRows {
		lines = lines[len(lines)-maxTailRows:]
	}
	fmt.Fprintf(b, "  last %d line(s) of output:\n", len(lines))
	for _, l := range lines {
		if len(l) > 300 {
			l = l[:300] + "..."
		}
		fmt.Fprintf(b, "    %s\n", l)
	}
}
