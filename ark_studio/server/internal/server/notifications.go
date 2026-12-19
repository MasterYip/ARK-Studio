// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Go only: the person's notification feed for the Android app.
//
//   GET /api/notifications[?since=<cursor>]
//
// answers {cursor, scope, projects, items, active}:
//   items    what needs the person, newest first; with since, only what
//            entered that state after the cursor
//   active   the ids of every item that still needs them, whatever since
//            says (the app withdraws a notification whose id is gone, e.g.
//            a review the person already opened in the browser)
//   cursor   the value to send as since next time (a little before now, so
//            an item committed while this request ran is not lost; the app
//            drops ids it already posted)
//   scope    "account" (every project the person may open) or "project"
//            (a phone paired by QR code stays on its project, like
//            GET /api/projects)
//
// An item is {id, project: {id, name}, kind, priority, title, body,
// deep_link: {type, ref, unit_type, project_id, route}, created_at, count}.
// Kinds and sources:
//   review    Needs you cards with something new for the person (the seen
//             model of project_reviews.go / org/reviewseen.go: what they
//             opened in the browser does not notify).  One item per card:
//             a review group or an automatic delivery group counts once.
//             Projects the person may only read have none, reviews the
//             person opened on their own work neither (ownOrElsewhere).
//   decision  open decisions in the same cards (high priority)
//   assigned  units someone else assigned to the person (store/
//             assignments.go): one item per batch, "Ana assigned you 3
//             nodes", with by / by_name (who assigned them).  Read once the
//             person opened the unit or the item was shown in Needs you
//             (seen keys a:<uid>); read-only members get them too.
//   reply     replies by someone else (a person or an agent) to the
//             person's comments that they have not read (store/replies.go;
//             seen keys c:<id>, read once the unit was opened), with by /
//             by_name (who replied); read-only members get them too
//   approval  pending approval requests of the person's agent sessions
//             (high priority)
//   session_error  the person's sessions whose main turn failed, or that ARK
//             stopped when it restarted, in the last notifySessionWindow
//             (high); body: the short reason
//   session_done   the person's sessions whose main turn ended cleanly and
//             that wait for them (sessionItems; sessions from before
//             turn_end: ended normally, low)
//   session_waiting  the person's sessions whose main turn ended cleanly
//             but whose last message asks them something (sessions/
//             waiting.go; high); body "等你回复：<first question>"
//   All three only until the person opens the session (session_notices.go) and
//   only while their switches in Settings › Personal are on.
// Agents' progress, other comments and the person's own actions (assigning
// yourself included) are not items.
//
// Cost: the cached Needs you cards per project (needsCardsFor) and one pass
// over the session list; no per-project activity reads.

import (
	"arkstudio/go/internal/mobile"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/org"
	"arkstudio/go/internal/platform/clock"
	"arkstudio/go/internal/sessions"
	"arkstudio/go/internal/store"
)

const (
	notificationsPath   = "/api/notifications"
	notifyOverlap       = 2 * time.Minute
	notifySessionWindow = 24 * time.Hour
	notifyMaxItems      = 200
	// notifyViewGrace: a finish waits this long before the phone hears of it,
	// so the browser that shows the session can mark it seen first.
	notifyViewGrace = 20 * time.Second
)

var notificationsGoOnly = []PortedRoute{{"goonly:exact:" + notificationsPath, "GET,HEAD"}}

type notifyProject struct {
	id, name, path string
	perm           string
	review         bool // may decide reviews (write or more)
}

type notifyItem struct {
	id, kind, priority, title, body string
	by, byName                      string       // assigned: who assigned
	actor                           string       // assigned, reply: the activity actor (an agent's: labelNotice)
	writer                          store.Writer // and its session (agents only)
	project                         notifyProject
	link                            *pyjson.Object
	at                              time.Time
	count                           int
}

// notifyProjects is what the feed covers: the person's projects, or only
// the paired project of a phone paired by QR code.
func (c *reqCtx) notifyProjects() ([]notifyProject, string, error) {
	listed, err := c.visibleProjects()
	if err != nil {
		return nil, "", err
	}
	scope, only := "account", ""
	if s := c.mobileSession; s != nil {
		source := "qr"
		if r := c.app.Mobile.PairingFor(s); r != nil {
			source = r.Source
		}
		// Phones cover their account's projects (a pairing is the user's);
		// a linked desktop only its own.
		if source == mobile.SourceDesktop {
			scope, only = "project", s.ProjectID
		}
	}
	var out []notifyProject
	for _, raw := range listed {
		o, ok := raw.(*pyjson.Object)
		if !ok {
			continue
		}
		id := pyjson.Str(o.Value("id"))
		if id == "" || id == demoID || (only != "" && id != only) {
			continue
		}
		perm := pyjson.Str(o.Value("permission"))
		out = append(out, notifyProject{id: id, name: pyjson.Str(o.Value("name")), path: pyjson.Str(o.Value("path")),
			perm: perm, review: mayReview(perm)})
	}
	return out, scope, nil
}

// sameActor: an actor name ("ana", "human:ana", "human:web:ana") is user.
func sameActor(actor, user string) bool {
	a, u := strings.ToLower(strings.TrimSpace(actor)), strings.ToLower(strings.TrimSpace(user))
	if a == "" || u == "" {
		return false
	}
	if a == u {
		return true
	}
	i := strings.LastIndex(a, ":")
	return strings.HasPrefix(a, "human:") && i >= 0 && a[i+1:] == u
}

// ownOrElsewhere: the review is the person's own doing.  A unit's assignee
// defaults to its creator, so it says whose work it is, not who decides: a
// review counts as the person's own when they opened it, or opened it from
// the browser ("human:ui") on their own unit.  Agents' review requests and
// open decisions always notify.
func ownOrElsewhere(kind string, m store.NeedsMark, user string) bool {
	if kind == "decision" {
		return false
	}
	return sameActor(m.By, user) || (strings.HasPrefix(m.By, "human:") && sameActor(m.Assignee, user))
}

// webRoute is the web app route of a unit, or Home (Needs you) for a review
// group (web/js/app.js parseHash).
func webRoute(kind, ref string) string {
	if kind == "review_group" {
		return "#/home"
	}
	return "#/editor/" + strings.ReplaceAll(url.PathEscape("unit:"+ref), ":", "%3A")
}

func unitLink(p notifyProject, typ, ref, unitType string) *pyjson.Object {
	return pyjson.NewObject("type", typ, "ref", ref, "unit_type", unitType, "project_id", p.id, "route", webRoute(typ, ref))
}

// cardItems are the review and decision items of one project.
func cardItems(p notifyProject, cards []store.NeedsCard, seen store.NeedsSeen, user string, auth bool) []notifyItem {
	var out []notifyItem
	for _, card := range cards {
		var fresh []store.NeedsMark
		for _, m := range card.Items {
			if !seen.ItemNew(m) {
				continue
			}
			if auth && ownOrElsewhere(card.Kind, m, user) {
				continue
			}
			fresh = append(fresh, m)
		}
		if len(fresh) == 0 {
			continue
		}
		var at time.Time
		keys := make([]string, 0, len(fresh))
		for _, m := range fresh {
			keys = append(keys, m.Key+"@"+m.Since)
			if t := store.ParseTime(m.Since); t.After(at) {
				at = t
			}
		}
		sort.Strings(keys)
		item := notifyItem{project: p, kind: "review", priority: "default", title: card.Title, at: at,
			count: len(card.Items)}
		switch card.Kind {
		case "decision":
			item.kind, item.priority = "decision", "high"
			item.link = unitLink(p, "unit", card.Ref, card.RefType)
		case "review_group":
			item.link = unitLink(p, "review_group", card.Ref, "")
		default:
			item.link = unitLink(p, "unit", card.Ref, card.RefType)
		}
		if item.title == "" {
			item.title = card.Ref
		}
		item.id = item.kind + ":" + p.id + ":" + card.Ref + ":" + keys[len(keys)-1]
		if len(keys) > 1 {
			item.id = item.kind + ":" + p.id + ":" + card.Ref + ":" + strings.Join(keys, ",")
		}
		out = append(out, item)
	}
	return out
}

// assignedItems are the assignment items of one project: the person's
// assignment cards with a unit they have not read.
func assignedItems(p notifyProject, cards []store.AssignedCard, seen store.NeedsSeen, user string,
	nameOf func(string) string) []notifyItem {
	var out []notifyItem
	unread := store.NeedsSeen{Items: seen.Items} // only reading the item counts, not the list watermark
	for _, card := range store.AssignedTo(cards, user, seen) {
		var keys []string
		for _, m := range card.Marks() {
			if unread.ItemNew(m) {
				keys = append(keys, m.Key+"@"+m.Since)
			}
		}
		if len(keys) == 0 {
			continue
		}
		sort.Strings(keys)
		first := card.Units[0]
		name := nameOf(card.By)
		item := notifyItem{project: p, kind: "assigned", priority: "default", title: first.Title,
			by: card.By, byName: name, actor: card.Actor, writer: card.Writer, at: store.ParseTime(card.Latest()), count: len(card.Units)}
		if item.title == "" {
			item.title = first.UID
		}
		if len(card.Units) == 1 {
			item.body = "Assigned to you by " + name
			item.link = unitLink(p, "unit", first.UID, first.Type)
		} else {
			item.body = name + " assigned you " + strconv.Itoa(len(card.Units)) + " nodes"
			item.link = pyjson.NewObject("type", "needs", "ref", card.Batch, "unit_type", "", "project_id", p.id,
				"route", "#/home")
		}
		item.id = "assigned:" + p.id + ":" + card.Batch + ":" + strings.Join(keys, ",")
		out = append(out, item)
	}
	return out
}

// replyItems are the reply items of one project: replies to the person's
// comments they have not read.
func replyItems(p notifyProject, cards []store.ReplyCard, seen store.NeedsSeen, user string,
	nameOf func(string) string) []notifyItem {
	var out []notifyItem
	unread := store.NeedsSeen{Items: seen.Items}
	for _, r := range store.RepliesTo(cards, user, seen) {
		if !unread.ItemNew(r.Mark()) {
			continue
		}
		name := r.Author
		if a, ok := strings.CutPrefix(r.Author, "agent:"); ok {
			name = a
		} else if u := store.AssistantOwner(r.Author); u != "" {
			name = "Assistant (" + nameOf(u) + ")"
		} else {
			name = nameOf(r.Author)
		}
		title := r.Title
		if title == "" {
			title = r.UID
		}
		id, link := "reply:"+p.id+":"+strconv.FormatInt(r.ID, 10), unitLink(p, "unit", r.UID, r.Type)
		body := name + ": " + excerptText(r.Body, 160)
		if r.Action != "" {
			id = "op:" + p.id + ":" + strconv.FormatInt(r.ID, 10)
			verb := "acted on"
			switch r.Action {
			case "accepted":
				verb = "accepted"
			case "sent_back":
				verb = "sent back"
			case "decided":
				verb = "decided"
			}
			body = name + " " + verb + " " + r.UID
			if ex := excerptText(r.Body, 160); ex != "" {
				body += ": " + ex
			}
		} else if r.Type == "review_group" {
			id = "rgmention:" + p.id + ":" + strconv.FormatInt(r.ID, 10)
			link = unitLink(p, "review_group", r.UID, "review_group")
		} else if r.Agent { // an agent's reply to the person's message (store/agentconv.go)
			id = "agentreply:" + p.id + ":" + strconv.FormatInt(r.ID, 10) + ":" + r.Since
			if title == "" {
				title = name
			}
			if r.UID == "" {
				link = pyjson.NewObject("type", "needs", "ref", r.Key(), "unit_type", "", "project_id", p.id, "route", "#/home")
			}
		}
		out = append(out, notifyItem{id: id, kind: "reply",
			priority: "default", title: title, body: body, by: r.Author, byName: name,
			actor: r.Author, writer: r.Writer, project: p, link: link, at: store.ParseTime(r.Since), count: 1})
	}
	return out
}

// sessionItems are the approval and session items of the projects.  A
// session with a turn_end (sessions/finish.go) notifies once per finish
// while its owner has not opened it (session_notices.go unseenFinishes),
// after notifyViewGrace so a person watching it in the browser marks it seen
// first; older sessions keep the process-end rule.  prefs are the person's
// switches (Settings › Personal).
func sessionItems(alerts []sessions.Alert, unseen map[string]sessions.Finish, finished map[string]bool,
	prefs org.SessionNotifyPrefs, projects map[string]notifyProject, user string, auth bool, now time.Time) []notifyItem {
	var out []notifyItem
	for _, a := range alerts {
		p, ok := projects[a.ProjectID]
		if !ok || (auth && !sameActor(a.Owner, user)) {
			continue
		}
		title := a.Title
		if title == "" {
			title = a.ID
		}
		link := pyjson.NewObject("type", "session", "ref", a.ID, "unit_type", "", "project_id", p.id,
			"route", "#/execute/sessions")
		for _, ap := range a.Approvals {
			body := ap.Description
			if body == "" {
				body = strings.TrimSpace(ap.Tool + " " + firstNonEmpty(ap.Command, ap.Path))
			}
			out = append(out, notifyItem{id: "approval:" + a.ID + ":" + ap.ID, kind: "approval", priority: "high",
				title: title, body: body, project: p, link: link, at: store.ParseTime(ap.RequestedAt), count: 1})
		}
		if finished[a.ID] {
			f, ok := unseen[a.ID]
			at := store.ParseTime(f.At)
			if !ok || now.Sub(at) < notifyViewGrace || !finishWithin(f, now, notifySessionWindow) {
				continue
			}
			if f.Outcome == "error" && prefs.Error {
				out = append(out, notifyItem{id: "session_error:" + a.ID + ":" + f.At, kind: "session_error",
					priority: "high", title: title, body: f.Reason, project: p, link: link, at: at, count: 1})
			} else if f.Outcome == "waiting" && prefs.Waiting {
				out = append(out, notifyItem{id: "session_waiting:" + a.ID + ":" + f.At, kind: "session_waiting",
					priority: "high", title: title, body: waitingBody(f), project: p, link: link, at: at, count: 1})
			} else if f.Outcome == "done" && prefs.Done && prefs.DoneUnread && prefs.ShowDoneUnread {
				out = append(out, notifyItem{id: "session_done:" + a.ID + ":" + f.At, kind: "session_done",
					priority: "default", title: title, project: p, link: link, at: at, count: 1})
			}
			continue
		}
		ended := store.ParseTime(a.EndedAt)
		if ended.IsZero() || now.Sub(ended) > notifySessionWindow {
			continue
		}
		switch {
		case (a.Status == "errored" || a.Restarted) && prefs.Error:
			body := a.Error
			if a.Restarted {
				body = a.Notice
			}
			out = append(out, notifyItem{id: "session_error:" + a.ID + ":" + a.EndedAt, kind: "session_error",
				priority: "high", title: title, body: body, project: p, link: link, at: ended, count: 1})
		case a.Status == "stopped" && a.ExitCode == int64(0) && prefs.Done:
			out = append(out, notifyItem{id: "session_done:" + a.ID + ":" + a.EndedAt, kind: "session_done",
				priority: "low", title: title, project: p, link: link, at: ended, count: 1})
		}
	}
	return out
}

// waitingBody is the text of a session_waiting item.
func waitingBody(f sessions.Finish) string {
	q := f.Reason
	if len(f.Questions) > 0 {
		q = f.Questions[0]
	}
	return "等你回复：" + q
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

// getNotifications answers GET /api/notifications.
func (c *reqCtx) getNotifications() error {
	user := c.actor()
	auth := c.app.Auth() != nil
	if auth && user == "" {
		return apiErr(401, "Sign in with the ARK account to continue.", "AUTH_REQUIRED")
	}
	var since time.Time
	if raw := strings.TrimSpace(c.query.First("since", "")); raw != "" {
		if since = store.ParseTime(raw); since.IsZero() {
			return apiErr(400, "since must be a cursor from an earlier reply", "INVALID_CURSOR")
		}
	}
	projects, scope, err := c.notifyProjects()
	if err != nil {
		return err
	}
	now := clock.Now().UTC()
	byID := map[string]notifyProject{}
	for _, p := range projects {
		byID[p.id] = p
	}
	var items []notifyItem
	cardsByProject := map[string][]store.NeedsCard{}
	if c.app.Org != nil {
		seen, err := c.app.Org.ReviewSeen(c.ctx, user)
		if err != nil {
			return err
		}
		lists := make([][]notifyItem, len(projects))
		projCards := make([][]store.NeedsCard, len(projects))
		jobs := make(chan int)
		var wg sync.WaitGroup
		for w := 0; w < min(activityWorkers, len(projects)); w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for i := range jobs {
					p := projects[i]
					e, ok := c.app.needsFor(c.ctx, p.path)
					if !ok {
						continue
					}
					projCards[i] = e.cards
					if p.review {
						lists[i] = cardItems(p, e.cards, seen[p.id], user, auth)
					}
					lists[i] = append(lists[i], assignedItems(p, e.assigned, seen[p.id], user, c.displayNameOf)...)
					lists[i] = append(lists[i], replyItems(p, e.replies, seen[p.id], user, c.displayNameOf)...)
				}
			}()
		}
		for i, p := range projects {
			if p.path != "" {
				jobs <- i
			}
		}
		close(jobs)
		wg.Wait()
		for i, l := range lists {
			items = append(items, l...)
			if len(projCards[i]) > 0 {
				cardsByProject[projects[i].id] = projCards[i]
			}
		}
	}
	if c.app.Sessions != nil {
		seen, prefs := map[string]string{}, org.SessionNotifyPrefs{Done: true, Error: true, Waiting: true}
		if c.app.Org != nil {
			if seen, prefs, err = c.app.Org.SessionSeen(c.ctx, user); err != nil {
				return err
			}
		}
		all := c.app.Sessions.Finishes()
		finished := map[string]bool{}
		for _, f := range all {
			finished[f.ID] = f.Outcome != ""
		}
		unseen := map[string]sessions.Finish{}
		for _, f := range filterWaitingCoveredByCards(unseenFinishes(all, "", user, auth, seen), cardsByProject) {
			unseen[f.ID] = f
		}
		items = append(items, sessionItems(c.app.Sessions.Alerts(), unseen, finished, prefs, byID, user, auth, now)...)
	}
	sort.SliceStable(items, func(i, j int) bool {
		if !items[i].at.Equal(items[j].at) {
			return items[i].at.After(items[j].at)
		}
		return items[i].id < items[j].id
	})
	active := []any{}
	list := []any{}
	for _, it := range items {
		active = append(active, it.id)
		if (!since.IsZero() && !it.at.After(since)) || len(list) >= notifyMaxItems {
			continue
		}
		var created any
		if !it.at.IsZero() {
			created = store.MarkTimeOf(it.at)
		}
		who, labelled := c.labelNotice(&it)
		list = append(list, pyjson.NewObject("id", it.id, "project", pyjson.NewObject("id", it.project.id, "name", it.project.name),
			"kind", it.kind, "priority", it.priority, "title", it.title, "body", it.body, "deep_link", it.link,
			"created_at", created, "count", int64(it.count)))
		if it.kind == "assigned" || it.kind == "reply" {
			o := list[len(list)-1].(*pyjson.Object).Set("by", it.by).Set("by_name", it.byName)
			if labelled {
				setWho(o, "by_label", who)
			}
		}
	}
	names := []any{}
	for _, p := range projects {
		names = append(names, pyjson.NewObject("id", p.id, "name", p.name))
	}
	c.ok(pyjson.NewObject("cursor", store.MarkTimeOf(now.Add(-notifyOverlap)), "server_time", store.MarkTimeOf(now),
		"scope", scope, "projects", names, "items", list, "active", active))
	return nil
}

// labelNotice names an agent's reply or assignment by its session
// (agent_labels.go): "MasterYip/Fonts" instead of "MasterYip" in the title,
// body and by_name.  Run outside the workers (labels read sessions through
// the request).
func (c *reqCtx) labelNotice(it *notifyItem) (agentWho, bool) {
	if !strings.HasPrefix(it.actor, "agent:") {
		return agentWho{}, false
	}
	who := c.agentWho(it.project.id, it.actor, it.writer)
	if !who.distinct(it.actor) || it.byName == "" {
		return who, false
	}
	if it.title == it.byName {
		it.title = who.Label
	}
	it.body = strings.Replace(it.body, it.byName, who.Label, 1)
	it.byName = who.Label
	return who, true
}

// displayNameOf is the account's display name, or the name itself.
func (c *reqCtx) displayNameOf(username string) string {
	if c.app.Org == nil || username == "" {
		return username
	}
	if row, ok, err := c.app.Org.UserByName(c.ctx, username); err == nil && ok {
		if d := strings.TrimSpace(row.Str("display_name")); d != "" {
			return d
		}
		return row.Str("username")
	}
	return username
}
