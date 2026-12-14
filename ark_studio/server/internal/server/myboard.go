// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Go only: the person's message board across projects.
//
//   GET /api/me/board[?project=<id>][&fresh=1]
//
// answers {generated_at, scope, projects: [...], totals: {total, new}}.
// Each project is {id, name, may_review, counts: {total, new, decision,
// review, reply, session, assigned}, groups: {decision, review, reply,
// session, assigned}}; without ?project only projects with something in
// them are listed, those with new items first.  An item carries `new`
// (the person has not opened it yet, the per-person seen store of
// project_reviews.go / session_notices.go) and what the board needs to act
// on it without opening the project:
//   decision  {key, keys, uid, type, title, excerpt, body, lines, assignee, by, since, new}
//   review    {key, keys, kind (review | auto_group | review_group), uid,
//              type, title, excerpt, lines, assignee, by, since, count, new}
//   reply     replies to the person's comments (replyEntries)
//   session   the person's agent sessions waiting for them:
//             {id, state (approval | error | waiting | done), title, at, reason,
//              preview: {text, prompt}, approvals: [{id, tool, description}],
//              platform, model, effort, access_mode, new; questions when
//              waiting: the lines its last message asks, sessions/waiting.go,
//              and decisions: [{uid, title, open}] it names (open ones are
//              already listed as decisions)}
//   assigned  units others assigned to the person (one per unit)
// Replies, sessions and assignments carry the `lines` of their unit.
//
// Permissions are those of GET /api/notifications: the person's projects
// (notifyProjects), reviews and decisions only where they may write,
// sessions only their own.  Cost: the cached Needs you cards per project
// (needsFor), one pass over the session list and a cached transcript tail
// per waiting session; replies are kept for boardCacheTTL per person and
// query unless fresh=1 (the board asks fresh after an action).

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/org"
	"arkstudio/go/internal/platform/clock"
	"arkstudio/go/internal/sessions"
	"arkstudio/go/internal/setup"
	"arkstudio/go/internal/store"
)

const (
	meBoardPath      = "/api/me/board"
	boardCacheTTL    = 4 * time.Second
	boardSessionDays = 7
	boardPreviewMax  = 6000 // the end of the last answer (excerptTail): its conclusion and questions
	boardGroupMax    = 60
)

var meBoardGoOnly = []PortedRoute{{"goonly:exact:" + meBoardPath, "GET,HEAD"}}

type boardCacheEntry struct {
	at   time.Time
	body *pyjson.Object
}

type boardFlight struct {
	done chan struct{}
	body *pyjson.Object
	err  error
}

var boardCache = struct {
	mu       sync.Mutex
	entries  map[string]boardCacheEntry
	inflight map[string]*boardFlight
}{entries: map[string]boardCacheEntry{}, inflight: map[string]*boardFlight{}}

func boardCached(key string, now time.Time) *pyjson.Object {
	boardCache.mu.Lock()
	defer boardCache.mu.Unlock()
	if e, ok := boardCache.entries[key]; ok && now.Sub(e.at) < boardCacheTTL {
		return e.body
	}
	return nil
}

func boardBeginFlight(key string) (*boardFlight, bool) {
	boardCache.mu.Lock()
	defer boardCache.mu.Unlock()
	if f, ok := boardCache.inflight[key]; ok {
		return f, false
	}
	f := &boardFlight{done: make(chan struct{})}
	boardCache.inflight[key] = f
	return f, true
}

func boardEndFlight(key string, f *boardFlight, body *pyjson.Object, err error) {
	boardCache.mu.Lock()
	if boardCache.inflight[key] == f {
		delete(boardCache.inflight, key)
	}
	if err == nil && body != nil {
		if len(boardCache.entries) > 256 {
			boardCache.entries = map[string]boardCacheEntry{}
		}
		boardCache.entries[key] = boardCacheEntry{at: clock.Now().UTC(), body: body}
	}
	f.body, f.err = body, err
	close(f.done)
	boardCache.mu.Unlock()
}

func boardStore(key string, now time.Time, body *pyjson.Object) {
	boardCache.mu.Lock()
	defer boardCache.mu.Unlock()
	if len(boardCache.entries) > 256 {
		boardCache.entries = map[string]boardCacheEntry{}
	}
	boardCache.entries[key] = boardCacheEntry{at: now, body: body}
}

func invalidateBoardCache() {
	boardCache.mu.Lock()
	boardCache.entries = map[string]boardCacheEntry{}
	boardCache.mu.Unlock()
}

type boardProject struct {
	p        notifyProject
	groups   map[string][]any
	news     map[string]int
	latest   time.Time
	overview *pyjson.Object
}

var boardKinds = []string{"decision", "review", "reply", "session", "assigned"}

func newBoardProject(p notifyProject) *boardProject {
	ip := &boardProject{p: p, groups: map[string][]any{}, news: map[string]int{}}
	for _, k := range boardKinds {
		ip.groups[k] = []any{}
	}
	return ip
}

func (ip *boardProject) add(kind string, item *pyjson.Object, fresh bool, at time.Time) {
	if len(ip.groups[kind]) >= boardGroupMax {
		return
	}
	ip.groups[kind] = append(ip.groups[kind], item)
	if fresh {
		ip.news[kind]++
	}
	if at.After(ip.latest) {
		ip.latest = at
	}
}

func (ip *boardProject) total() int {
	n := 0
	for _, k := range boardKinds {
		n += len(ip.groups[k])
	}
	return n
}

func (ip *boardProject) fresh() int {
	n := 0
	for _, k := range boardKinds {
		n += ip.news[k]
	}
	return n
}

func boardStrings(values []string) []any {
	out := make([]any, 0, len(values))
	for _, v := range values {
		out = append(out, v)
	}
	return out
}

// boardCards adds the decision and review cards of one project.
func boardCards(ip *boardProject, cards []store.NeedsCard, seen store.NeedsSeen, user string, auth bool) {
	for _, card := range cards {
		var at time.Time
		keys := make([]any, 0, len(card.Items))
		fresh, by := false, ""
		var writer store.Writer
		for _, m := range card.Items {
			keys = append(keys, m.Key)
			if seen.Pending(m) && !(auth && ownOrElsewhere(card.Kind, m, user)) {
				fresh = true
			}
			if t := store.ParseTime(m.Since); t.After(at) {
				at, by, writer = t, m.By, m.Writer
			}
		}
		title := card.Title
		if title == "" {
			title = card.Ref
		}
		var since any
		if !at.IsZero() {
			since = store.MarkTimeOf(at)
		}
		item := pyjson.NewObject("key", keys[0], "keys", keys, "kind", card.Kind, "uid", card.Ref, "type", card.RefType,
			"title", title, "excerpt", card.Excerpt, "lines", boardStrings(card.Lines), "assignee", card.Assignee, "by", by,
			"since", since, "count", int64(len(card.Items)), "new", fresh,
			"media_count", card.MediaCount, "comments", card.Comments)
		if len(card.Members) > 0 {
			members := make([]any, 0, len(card.Members))
			for _, m := range card.Members {
				mo := pyjson.NewObject("uid", m.UID, "type", m.Type, "title", m.Title, "status", m.Status,
					"review_kind", m.ReviewKind, "review_note", m.ReviewNote, "excerpt", m.Excerpt,
					"assignee", m.Assignee, "media_count", m.MediaCount, "comments", m.Comments)
				members = append(members, mo)
			}
			item.Set("members", members)
		}
		if len(card.Media) > 0 {
			mediaList := make([]any, 0, len(card.Media))
			for _, mm := range card.Media {
				mediaList = append(mediaList, mm)
			}
			item.Set("media", mediaList)
		}
		store.SetWriter(item, writer) // labelled after the workers (labelBoard)
		kind := "review"
		if card.Kind == "decision" {
			kind = "decision"
			item.Set("body", card.Body)
		} else if card.ReviewKind != "" {
			item.Set("review_kind", card.ReviewKind)
		}
		ip.add(kind, item, fresh, at)
	}
}

// boardAssigned adds one item per unit assigned to the person.
func boardAssigned(ip *boardProject, cards []store.AssignedCard, seen store.NeedsSeen, user string, nameOf func(string) string, lines map[string][]string) {
	unread := store.NeedsSeen{Items: seen.Items}
	for _, card := range store.AssignedTo(cards, user, seen) {
		for _, u := range card.Units {
			m := store.NeedsMark{Key: u.Key(), Since: u.Since}
			fresh := unread.ItemNew(m)
			item := pyjson.NewObject("key", u.Key(), "uid", u.UID, "type", u.Type, "title", u.Title, "status", u.Status,
				"by", card.By, "by_name", nameOf(card.By), "actor", card.Actor, "since", u.Since, "new", fresh, "lines", boardStrings(lines[u.UID]))
			store.SetWriter(item, card.Writer) // labelled after the workers (labelBoard)
			ip.add("assigned", item, fresh, store.ParseTime(u.Since))
		}
	}
}

// boardDecisions are the decisions a waiting session names: {uid, title,
// open}; open ones wait in Needs you (and on the board) as decisions.
func boardDecisions(cards []store.NeedsCard, uids []string) []any {
	out := []any{}
	for _, uid := range uids {
		item := pyjson.NewObject("uid", uid, "title", "", "open", false)
		for _, card := range cards {
			if card.Kind == "decision" && strings.EqualFold(card.Ref, uid) {
				item.Set("title", card.Title).Set("open", true)
				break
			}
		}
		out = append(out, item)
	}
	return out
}

// sessionPreview is the last answer of a session and the message it answered.
func (c *reqCtx) sessionPreview(id string) *pyjson.Object {
	out := pyjson.NewObject("text", "", "prompt", "")
	if c.app.Sessions == nil {
		return out
	}
	data, err := c.app.Sessions.TranscriptPage(id, sessions.TranscriptOptions{Tail: 16})
	if err != nil || data == nil {
		return out
	}
	items, _ := data.Value("items").([]any)
	text, prompt := "", ""
	for i := len(items) - 1; i >= 0; i-- {
		it, ok := items[i].(*pyjson.Object)
		if !ok || pyjson.Str(it.Value("type")) != "message" {
			continue
		}
		role, body := pyjson.Str(it.Value("role")), strings.TrimSpace(pyjson.Str(it.Value("text")))
		if body == "" {
			continue
		}
		if role == "assistant" && text == "" && prompt == "" {
			text = body
		} else if role == "user" && prompt == "" {
			prompt = body
			break
		}
	}
	return out.Set("text", excerptTail(text, boardPreviewMax)).Set("prompt", excerptText(prompt, 240))
}

// boardSessions adds the person's sessions that wait for them.
func (c *reqCtx) boardSessions(byID map[string]*boardProject, user string, auth bool, now time.Time, snap *boardSessionSnap) error {
	if c.app.Sessions == nil {
		return nil
	}
	seen, prefs, all, alerts := c.resolveBoardSessionSnap(user, snap)
	unseen := map[string]sessions.Finish{}
	for _, f := range filterFinishesByPrefs(unseenFinishes(all, "", user, auth, seen), prefs) {
		if finishWithin(f, now, boardSessionDays*24*time.Hour) {
			unseen[f.ID] = f
		}
	}
	for _, a := range alerts {
		ip, ok := byID[a.ProjectID]
		if !ok || (auth && !sameActor(a.Owner, user)) {
			continue
		}
		state, reason, at := "", "", time.Time{}
		approvals := []any{}
		for _, ap := range a.Approvals {
			body := ap.Description
			if body == "" {
				body = strings.TrimSpace(ap.Tool + " " + firstNonEmpty(ap.Command, ap.Path))
			}
			approvals = append(approvals, pyjson.NewObject("id", ap.ID, "tool", ap.Tool, "description", body))
			if t := store.ParseTime(ap.RequestedAt); t.After(at) {
				at = t
			}
		}
		if len(approvals) > 0 {
			state = "approval"
		}
		var questions []any
		var decisionUIDs []string
		if f, ok := unseen[a.ID]; ok && len(approvals) == 0 {
			state, reason, at = f.Outcome, f.Reason, store.ParseTime(f.At)
			for _, q := range f.Questions { // a "waiting" finish (sessions/waiting.go)
				questions = append(questions, q)
			}
			decisionUIDs = f.Decisions
		}
		if state == "" {
			continue
		}
		title := a.Title
		if title == "" {
			title = a.ID
		}
		item := pyjson.NewObject("id", a.ID, "key", "s:"+a.ID, "state", state, "title", title, "reason", reason,
			"at", store.MarkTimeOf(at), "approvals", approvals, "preview", c.sessionPreview(a.ID), "new", true)
		if questions != nil {
			item.Set("questions", questions)
		}
		if s, err := c.app.Sessions.Get(a.ID); err == nil {
			for _, k := range []string{"platform", "model", "effort", "access_mode", "task_ref"} {
				item.Set(k, pyjson.Str(c.app.Sessions.MetaValue(s, k)))
			}
			if ip.p.path != "" {
				if e, ok := c.app.needsFor(c.ctx, ip.p.path); ok {
					if ref := pyjson.Str(item.Value("task_ref")); ref != "" {
						item.Set("lines", boardStrings(e.lines[ref]))
					}
					if len(decisionUIDs) > 0 {
						item.Set("decisions", boardDecisions(e.cards, decisionUIDs))
					}
				}
			}
		}
		ip.add("session", item, true, at)
	}
	return nil
}

// boardSetup appends a setup confirmation card to ip.groups["review"] when
// the project has a setup folder with valid unconfirmed changes ("draft",
// "stale", or "proposed") that the viewing user can confirm.
func (c *reqCtx) boardSetup(ip *boardProject) {
	if ip.p.path == "" {
		return
	}
	if _, err := os.Stat(filepath.Join(ip.p.path, setup.ProfileDir)); err != nil {
		return
	}
	v := c.setupViewerFromPerm(ip.p.perm, "", "server")
	if v == nil || v.Legacy || !v.CanWrite {
		return
	}
	pending, err := c.setupEnvPath(ip.p.path).PendingConfirm(v)
	if err != nil || len(pending) == 0 {
		return
	}
	layers := make([]any, 0, len(pending))
	states := make([]any, 0, len(pending))
	digests := make([]any, 0, len(pending))
	digestParts := make([]string, 0, len(pending))
	resSeen := map[string]bool{}
	resources := []any{}
	summaries := []string{}
	hasProject, hasUser := false, false
	totalChanges := 0
	var latest time.Time
	var latestRaw, by string
	for _, pl := range pending {
		layers = append(layers, pl.Layer)
		states = append(states, pl.State)
		digests = append(digests, pl.Digest)
		digestParts = append(digestParts, pl.Layer+":"+pl.Digest)
		if pl.Layer == "project" {
			hasProject = true
		} else if pl.Layer == "user" {
			hasUser = true
		}
		totalChanges += pl.ChangeCount
		for _, rn := range pl.ResourceNames {
			if rn != "" && !resSeen[rn] && len(resources) < 6 {
				resSeen[rn] = true
				resources = append(resources, rn)
			}
		}
		if pl.Summary != "" {
			summaries = append(summaries, pl.Summary)
		}
		if t := store.ParseTime(pl.UpdatedAt); t.After(latest) {
			latest = t
			latestRaw = pl.UpdatedAt
			by = pl.UpdatedBy
		} else if latestRaw == "" && pl.UpdatedAt != "" {
			latestRaw = pl.UpdatedAt
			if by == "" {
				by = pl.UpdatedBy
			}
		} else if by == "" && pl.UpdatedBy != "" {
			by = pl.UpdatedBy
		}
	}
	title := "Confirm project setup"
	if hasProject && hasUser {
		title = "Confirm project & personal setup"
	} else if hasUser {
		title = "Confirm personal setup"
	}
	summary := strings.Join(summaries, " · ")
	if summary == "" {
		summary = "Setup changes waiting for your confirmation"
	}
	var since any = latestRaw
	if !latest.IsZero() {
		since = store.MarkTimeOf(latest)
	}
	key := "setup:" + ip.p.id + ":" + strings.Join(digestParts, "+")
	item := pyjson.NewObject(
		"key", key,
		"keys", []any{key},
		"kind", "setup",
		"target_kind", "setup",
		"review_kind", store.ReviewKindApproval,
		"layers", layers,
		"states", states,
		"digests", digests,
		"change_count", int64(totalChanges),
		"resources", resources,
		"title", title,
		"summary", summary,
		"excerpt", summary,
		"lines", []any{},
		"by", by,
		"updated_by", by,
		"since", since,
		"updated_at", since,
		"count", int64(len(pending)),
		"new", true,
	)
	ip.add("review", item, true, latest)
}

// getMeBoard answers GET /api/me/board.
func (c *reqCtx) getMeBoard() error {
	user := c.actor()
	auth := c.app.Auth() != nil
	if auth && user == "" {
		return apiErr(401, "Sign in with the ARK account to continue.", "AUTH_REQUIRED")
	}
	only := strings.TrimSpace(c.query.First("project", ""))
	pw := parsePulseWindow(c.query.First("pulse_window", "")).Label
	now := clock.Now().UTC()
	key := strings.ToLower(user) + "\x00" + only + "\x00" + pw
	var flight *boardFlight
	if c.query.First("fresh", "") == "" {
		if body := boardCached(key, now); body != nil {
			c.ok(body)
			return nil
		}
		var leader bool
		flight, leader = boardBeginFlight(key)
		if !leader {
			select {
			case <-flight.done:
				if flight.err != nil {
					return flight.err
				}
				c.ok(flight.body)
				return nil
			case <-c.ctx.Done():
				return c.ctx.Err()
			}
		}
	}
	var body *pyjson.Object
	var err error
	if flight != nil {
		// Detach leader context so one client navigating away cannot poison
		// coalesced followers, and guarantee flight cleanup even on panic.
		savedCtx := c.ctx
		buildCtx, cancel := context.WithTimeout(context.WithoutCancel(savedCtx), 20*time.Second)
		c.ctx = buildCtx
		finished := false
		defer func() {
			cancel()
			c.ctx = savedCtx
			if !finished {
				boardEndFlight(key, flight, nil, apiErr(500, "Board build aborted unexpectedly.", "BOARD_BUILD_ABORTED"))
			}
		}()
		body, err = c.buildMeBoard(user, auth, only, now)
		finished = true
		boardEndFlight(key, flight, body, err)
	} else {
		body, err = c.buildMeBoard(user, auth, only, now)
		if err == nil {
			boardStore(key, clock.Now().UTC(), body)
		}
	}
	if err != nil {
		return err
	}
	c.ok(body)
	return nil
}

func (c *reqCtx) buildMeBoard(user string, auth bool, only string, now time.Time) (*pyjson.Object, error) {
	projects, scope, err := c.notifyProjects()
	if err != nil {
		return nil, err
	}
	var list []*boardProject
	byID := map[string]*boardProject{}
	for _, p := range projects {
		if only != "" && p.id != only {
			continue
		}
		ip := newBoardProject(p)
		list = append(list, ip)
		byID[p.id] = ip
	}
	if only != "" && len(list) == 0 {
		return nil, apiErr(404, "Project not found or not shared with you.", "PROJECT_NOT_FOUND")
	}
	if c.app.Org != nil {
		seen, err := c.app.Org.ReviewSeen(c.ctx, user)
		if err != nil {
			return nil, err
		}
		others := c.app.Org.HighlightOthers(c.ctx, user)
		jobs := make(chan *boardProject)
		var wg sync.WaitGroup
		for w := 0; w < min(activityWorkers, max(1, len(list))); w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for ip := range jobs {
					c.boardSetup(ip)
					e, ok := c.app.needsFor(c.ctx, ip.p.path)
					if !ok {
						continue
					}
					ip.overview = e.overview
					mine := org.Viewer(seen, ip.p.id, user, others)
					if ip.p.review {
						boardCards(ip, e.cards, mine, user, auth)
					}
					replies := store.RepliesTo(e.replies, user, mine)
					for i, entry := range replyEntries(replies, mine, c.displayNameOf) {
						item := entry.(*pyjson.Object)
						item.Set("lines", boardStrings(e.lines[replies[i].UID]))
						ip.add("reply", item, item.Value("new") == true, store.ParseTime(replies[i].Since))
					}
					boardAssigned(ip, e.assigned, mine, user, c.displayNameOf, e.lines)
				}
			}()
		}
		for _, ip := range list {
			if ip.p.path != "" {
				jobs <- ip
			}
		}
		close(jobs)
		wg.Wait()
		for _, ip := range list {
			c.labelBoard(ip)
			c.attachBoardClaimChecks(ip)
		}
	} else {
		for _, ip := range list {
			c.boardSetup(ip)
		}
	}
	snap := c.captureBoardSessionSnap(user)
	if err := c.boardSessions(byID, user, auth, now, snap); err != nil {
		return nil, err
	}
	pulses := map[string]*pyjson.Object{}
	for _, ip := range list {
		var gpuOv *pyjson.Object
		if c.app.gpu() != nil {
			if gsc, err := c.gpuScopeByID(ip.p.id); err == nil {
				gpuOv = c.app.gpu().OverviewFor(gsc, ip.p.id)
			}
		}
		det := pulseNeedsDetail{
			hasCardMetrics:  true,
			hasAgentMetrics: true,
			snap:            snap,
		}
		for _, raw := range ip.groups["review"] {
			o, ok := raw.(*pyjson.Object)
			if !ok {
				continue
			}
			isNew := o.Value("new") == true
			if strings.EqualFold(pyjson.Str(o.Value("review_kind")), store.ReviewKindApproval) {
				det.approvalTotal++
				if isNew {
					det.approvalUnread++
				}
			} else {
				det.acceptanceTotal++
				if isNew {
					det.acceptanceUnread++
				}
			}
		}
		det.decisionTotal = int64(len(ip.groups["decision"]))
		det.decisionUnread = int64(ip.news["decision"])
		det.repliesTotal = int64(len(ip.groups["reply"]))
		det.repliesUnread = int64(ip.news["reply"])
		det.assignedTotal = int64(len(ip.groups["assigned"]))
		det.assignedUnread = int64(ip.news["assigned"])
		det.agentTotal = int64(len(ip.groups["session"]))
		det.agentUnread = int64(ip.news["session"])
		needs := append([]any(nil), ip.groups["review"]...)
		needs = append(needs, ip.groups["decision"]...)
		pulses[ip.p.id] = c.buildRuntimePulseWithDetail(ip.p.id, gpuOv, needs, det.repliesUnread, 0, 0, det)
	}
	boardTS := aggregateBoardTokenSeries(list, pulses, parsePulseWindow(c.query.First("pulse_window", "")), now)
	if only == "" {
		kept := list[:0]
		for _, ip := range list {
			pulse := pulses[ip.p.id]
			activeRuntime := false
			if pulse != nil {
				ag, _ := pulse.Value("agents").(*pyjson.Object)
				gp, _ := pulse.Value("gpu").(*pyjson.Object)
				activeRuntime = (ag != nil && (int64Of(ag.Value("running")) > 0 || int64Of(ag.Value("waiting")) > 0 || int64Of(ag.Value("errored")) > 0)) ||
					(gp != nil && (int64Of(gp.Value("running")) > 0 || int64Of(gp.Value("queued")) > 0 || int64Of(gp.Value("failed")) > 0))
			}
			if ip.total() > 0 || activeRuntime {
				kept = append(kept, ip)
			}
		}
		list = kept
		sort.SliceStable(list, func(i, j int) bool {
			if (list[i].fresh() > 0) != (list[j].fresh() > 0) {
				return list[i].fresh() > 0
			}
			return list[i].latest.After(list[j].latest)
		})
	}
	out := []any{}
	total, fresh := 0, 0
	for _, ip := range list {
		counts := pyjson.NewObject("total", int64(ip.total()), "new", int64(ip.fresh()))
		groups := pyjson.NewObject()
		for _, k := range boardKinds {
			counts.Set(k, int64(len(ip.groups[k])))
			groups.Set(k, ip.groups[k])
		}
		total += ip.total()
		fresh += ip.fresh()
		entry := pyjson.NewObject("id", ip.p.id, "name", ip.p.name, "may_review", ip.p.review,
			"counts", counts, "groups", groups)
		if pulse := pulses[ip.p.id]; pulse != nil {
			entry.Set("pulse", pulse)
		}
		if ip.overview != nil {
			entry.Set("overview", ip.overview)
		}
		out = append(out, entry)
	}
	body := pyjson.NewObject("generated_at", store.MarkTimeOf(now), "scope", scope, "projects", out, "token_series", boardTS,
		"totals", pyjson.NewObject("total", int64(total), "new", int64(fresh)),
		"session_prefs", pyjson.NewObject("done_unread", snap.prefs.DoneUnread, "show_done_unread", snap.prefs.ShowDoneUnread))
	return body, nil
}

// boardSessionSnap holds the session brief/alerts/finishes/seen snapshot
// captured once per /api/me/board request so N projects do not repeat Brief().
type boardSessionSnap struct {
	allSessions []*pyjson.Object
	seen        map[string]string
	prefs       org.SessionNotifyPrefs
	finishes    []sessions.Finish
	alerts      []sessions.Alert
}

func (c *reqCtx) captureBoardSessionSnap(user string) *boardSessionSnap {
	s := &boardSessionSnap{
		seen:  map[string]string{},
		prefs: org.SessionNotifyPrefs{Done: true, Error: true, Waiting: true, DoneUnread: false, ShowDoneUnread: false},
	}
	if c.app.Org != nil {
		if seen, prefs, err := c.app.Org.SessionSeen(c.ctx, user); err == nil {
			s.seen, s.prefs = seen, prefs
		}
	}
	if c.app.Sessions != nil {
		s.allSessions = c.app.Sessions.Brief()
		s.finishes = c.app.Sessions.Finishes()
		s.alerts = c.app.Sessions.Alerts()
	}
	return s
}

func (c *reqCtx) resolveBoardSessionSnap(user string, snap *boardSessionSnap) (map[string]string, org.SessionNotifyPrefs, []sessions.Finish, []sessions.Alert) {
	if snap != nil {
		return snap.seen, snap.prefs, snap.finishes, snap.alerts
	}
	seen := map[string]string{}
	prefs := org.SessionNotifyPrefs{Done: true, Error: true, Waiting: true, DoneUnread: false, ShowDoneUnread: false}
	if c.app.Org != nil {
		if s, p, err := c.app.Org.SessionSeen(c.ctx, user); err == nil {
			seen, prefs = s, p
		}
	}
	return seen, prefs, c.app.Sessions.Finishes(), c.app.Sessions.Alerts()
}

func (c *reqCtx) projectSessionsFromSnap(projectID string, snap *boardSessionSnap) []*pyjson.Object {
	var all []*pyjson.Object
	if snap != nil {
		all = snap.allSessions
	} else if c.app.Sessions != nil {
		all = c.app.Sessions.Brief()
	}
	var out []*pyjson.Object
	for _, item := range all {
		proj, _ := item.Value("project").(*pyjson.Object)
		if proj != nil && pyjson.Str(proj.Value("id")) == projectID {
			out = append(out, item)
		}
	}
	return out
}

// excerptTail keeps the end of a long text ("…" + the last n runes): an
// agent's answer ends with its conclusion and open questions.
func excerptTail(text string, n int) string {
	r := []rune(strings.TrimSpace(text))
	if len(r) <= n {
		return string(r)
	}
	return "…" + strings.TrimLeft(string(r[len(r)-n:]), " \n")
}

// labelBoard names the agents of a project's board items by session
// (agent_labels.go): who replied ("author_label"), assigned or handed in
// for review ("by_label").  Run after the workers: labels read sessions
// through the request.
func (c *reqCtx) labelBoard(ip *boardProject) {
	for kind, items := range ip.groups {
		for _, x := range items {
			item, _ := x.(*pyjson.Object)
			switch kind {
			case "reply":
				c.labelWriterRow(ip.p.id, item, "author", "author_label")
			case "assigned":
				c.labelWriterRow(ip.p.id, item, "actor", "by_label")
			case "review", "decision":
				c.labelWriterRow(ip.p.id, item, "by", "by_label")
			}
		}
	}
}
