// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// The Inbox (Go only, 2026-11-28; org/inbox.go has the tables).
//
// Push API, authenticated only by an Inbox push token (arki_...):
//
//	GET  /api/inbox/v1/ping         the token works; its label and limits
//	POST /api/inbox/v1/items        create an item (idempotent by key)
//	GET  /api/inbox/v1/items/{id}   status of an item this token created
//
// Nothing else answers to a push token: it is not an agent token
// (bindPersonalToken takes arka_ only), so every other route treats the
// request as signed out.  The push API ignores cookies and sessions.
//
// Signed-in API (the person's own Inbox, also from a phone signed in to the
// account; agent and task tokens are refused):
//
//	GET  /api/inbox                       items, counts, settings, projects
//	GET  /api/inbox/count                 open and unseen counts (top bar)
//	POST /api/inbox                       add an item by hand
//	POST /api/inbox/seen                  mark items read ({ids}; none: every item)
//	POST /api/inbox/triage                ask the Assistant for proposals now
//	POST /api/inbox/prefs                 auto-apply settings
//	POST /api/inbox/accept                bulk accept {ids}
//	POST /api/inbox/items/{id}/{accept|reject|reopen|delete|triage|unseen}
//	GET|POST /api/personal/inbox-tokens   list / create push tokens
//	DELETE /api/personal/inbox-tokens/{id}

import (
	"context"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
	"arkstudio/go/internal/org"
	"arkstudio/go/internal/platform/clock"
	"arkstudio/go/internal/project"
	"arkstudio/go/internal/secretredact"
	"arkstudio/go/internal/sessions"
	"arkstudio/go/internal/sqlitedb"
)

const (
	inboxPushPrefix   = "/api/inbox/v1/"
	inboxPath         = "/api/inbox"
	inboxCountPath    = "/api/inbox/count"
	inboxSeenPath     = "/api/inbox/seen"
	inboxTriagePath   = "/api/inbox/triage"
	inboxPrefsPath    = "/api/inbox/prefs"
	inboxAcceptPath   = "/api/inbox/accept"
	inboxTokensPath   = "/api/personal/inbox-tokens"
	inboxTokenDelBase = "/api/personal/inbox-tokens/"
)

var (
	reInboxPushItem = regexp.MustCompile(`\A/api/inbox/v1/items/(inb_[0-9a-f]{1,32})\z`)
	reInboxItemOp   = regexp.MustCompile(`\A/api/inbox/items/(inb_[0-9a-f]{1,32})/(accept|reject|reopen|delete|triage|unseen)\z`)
	reInboxID       = regexp.MustCompile(`\Ainb_[0-9a-f]{1,32}\z`)
	reInboxTokenDel = regexp.MustCompile(`\A/api/personal/inbox-tokens/(itk_[0-9a-f]{1,32})\z`)
)

// inboxGoOnly are the Go-only ids of this file (GoOnlyRoutes).
var inboxGoOnly = []PortedRoute{
	{"goonly:exact:/api/inbox/v1/ping", "GET,HEAD"},
	{"goonly:exact:/api/inbox/v1/items", "POST"},
	{"goonly:regex:^/api/inbox/v1/items/([^/]+)$", "GET,HEAD"},
	{"goonly:exact:" + inboxPath, "GET,HEAD,POST"},
	{"goonly:exact:" + inboxCountPath, "GET,HEAD"},
	{"goonly:exact:" + inboxSeenPath, "POST"},
	{"goonly:exact:" + inboxTriagePath, "POST"},
	{"goonly:exact:" + inboxPrefsPath, "POST"},
	{"goonly:exact:" + inboxAcceptPath, "POST"},
	{"goonly:regex:^/api/inbox/items/([^/]+)/(accept|reject|reopen|delete|triage|unseen)$", "POST"},
	{"goonly:exact:" + inboxTokensPath, "GET,HEAD,POST"},
	{"goonly:regex:^/api/personal/inbox-tokens/([^/]+)$", "DELETE"},
}

// inboxState is the App's Inbox memory: push rate limits, failed token
// guesses, the debounced triage timers.
type inboxState struct {
	mu       sync.Mutex
	recent   map[string][]time.Time // token id -> pushes in the last minute
	timers   map[string]*time.Timer // user id -> pending triage
	running  map[string]bool        // user id -> triage running
	dirty    map[string]bool        // user id -> new items arrived while triage was running
	tried    map[string]time.Time   // item id -> last triage attempt
	acceptMu sync.Mutex
	failures *failureLimiter
}

func (s *inboxState) init() {
	if s.recent == nil {
		s.recent = map[string][]time.Time{}
		s.timers = map[string]*time.Timer{}
		s.running = map[string]bool{}
		s.dirty = map[string]bool{}
		s.tried = map[string]time.Time{}
		s.failures = &failureLimiter{buckets: map[string][]float64{}}
	}
}

// allow records one push of a token unless it is over the per-minute limit.
func (s *inboxState) allow(tokenID string, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.init()
	keep := s.recent[tokenID][:0]
	for _, t := range s.recent[tokenID] {
		if now.Sub(t) < time.Minute {
			keep = append(keep, t)
		}
	}
	s.recent[tokenID] = keep
	if len(keep) >= org.InboxPerMinute {
		return false
	}
	s.recent[tokenID] = append(keep, now)
	return true
}

func (s *inboxState) failureLimiter() *failureLimiter {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.init()
	return s.failures
}

// ------------------------------------------------------------- push API

func inboxBearer(c *reqCtx) string {
	h := c.header("Authorization")
	if len(h) > 7 && strings.EqualFold(h[:7], "bearer ") {
		return pytext.Strip(h[7:])
	}
	return ""
}

// inboxPush answers every request under /api/inbox/v1/.
func (c *reqCtx) inboxPush() error {
	if err := c.checkHost(); err != nil {
		return err
	}
	if c.app.Org == nil {
		return apiErr(503, "The Inbox is not available on this server.", "INBOX_UNAVAILABLE")
	}
	secret := inboxBearer(c)
	limiter := c.app.inbox.failureLimiter()
	client := c.clientIP()
	if !strings.HasPrefix(secret, org.InboxTokenPrefix) {
		if err := limiter.check(client); err != nil {
			return apiErr(429, "Too many failed attempts. Wait a few minutes and try again.", "INBOX_RATE_LIMITED")
		}
		if secret != "" {
			limiter.record(client)
		}
		return apiErr(401, "An Inbox push token is required: Authorization: Bearer arki_…", "INBOX_TOKEN_INVALID")
	}
	tok, ok, err := c.app.Org.AuthenticateInboxToken(c.ctx, secret, c.app.Auth() != nil)
	if err != nil {
		return err
	}
	if !ok {
		if err := limiter.check(client); err != nil {
			return apiErr(429, "Too many failed attempts. Wait a few minutes and try again.", "INBOX_RATE_LIMITED")
		}
		limiter.record(client)
		return apiErr(401, "The Inbox push token is invalid or revoked.", "INBOX_TOKEN_INVALID")
	}
	read := c.r.Method == "GET" || c.r.Method == "HEAD"
	switch {
	case c.path == inboxPushPrefix+"ping" && read:
		c.ok(pyjson.NewObject("label", tok.Label, "user", tok.Username, "project", nilIfEmpty(tok.ProjectID),
			"limits", inboxLimits()))
		return nil
	case c.path == inboxPushPrefix+"items" && c.r.Method == "POST":
		return c.inboxPushItem(tok)
	case reInboxPushItem.MatchString(c.path) && read:
		id := reInboxPushItem.FindStringSubmatch(c.path)[1]
		row, ok, err := c.app.Org.InboxItem(c.ctx, tok.UserID, id)
		if err != nil {
			return err
		}
		if !ok || row.Str("token_id") != tok.ID {
			return apiErr(404, "No such item for this token.", "INBOX_NOT_FOUND")
		}
		c.ok(pyjson.NewObject("id", row.Str("id"), "status", row.Str("status"), "title", row.Str("title"),
			"received_at", row.Get("received_at"), "updated_at", row.Get("updated_at"),
			"status_url", inboxPushPrefix+"items/"+id))
		return nil
	case c.path == inboxPushPrefix+"items" || c.path == inboxPushPrefix+"ping" || reInboxPushItem.MatchString(c.path):
		return apiErr(405, "Method not allowed", "INBOX_METHOD")
	}
	return apiErr(404, "Unknown Inbox endpoint. An Inbox push token can only create items and read their status.", "INBOX_NOT_FOUND")
}

func nilIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func inboxLimits() *pyjson.Object {
	return pyjson.NewObject("per_minute", int64(org.InboxPerMinute), "per_day", int64(org.InboxPerDay),
		"max_body_bytes", int64(org.InboxMaxRequest), "max_title", int64(org.InboxMaxTitle), "max_body", int64(org.InboxMaxBody))
}

func (c *reqCtx) inboxTooMany(retry int, message string) error {
	c.drainUnreadBody()
	c.sendJSON(429, pyjson.NewObject("ok", false, "error", pyjson.NewObject("status", int64(429),
		"code", "INBOX_RATE_LIMITED", "message", message)), headerList{{"Retry-After", strconv.Itoa(retry)}})
	return nil
}

// inboxReadBody reads the JSON body with the Inbox size limit and codes.
func (c *reqCtx) inboxReadBody() (*pyjson.Object, error) {
	if n, err := contentLength(c.header("Content-Length")); err == nil && n > org.InboxMaxRequest {
		return nil, apiErr(413, "The request is larger than 64 KB.", "INBOX_TOO_LARGE")
	}
	body, err := c.readJSON()
	if err != nil {
		if ae, ok := err.(*ApiError); ok && ae.Status == 413 {
			return nil, apiErr(413, "The request is larger than 64 KB.", "INBOX_TOO_LARGE")
		}
		return nil, apiErr(400, "The body must be a JSON object.", "INBOX_INVALID")
	}
	return body, nil
}

// inboxParse validates an item and refuses text that looks like a secret.
func (c *reqCtx) inboxParse(body *pyjson.Object, userID, via string) (org.InboxInput, error) {
	in, err := org.ParseInboxInput(body)
	if err != nil {
		return in, err
	}
	for _, text := range in.InboxTexts() {
		if _, n := secretredact.Text(text, nil); n > 0 {
			_ = c.app.Org.Log(c.ctx, userID, "inbox.push.refused", "", pyjson.NewObject("reason", "secret", "via", via, "source", in.Source))
			return in, apiErr(422, "The item looks like it contains a secret (a token, key or password). Remove it and send again.", "INBOX_SECRET_REFUSED")
		}
	}
	return in, nil
}

func (c *reqCtx) inboxPushItem(tok org.InboxToken) error {
	now := clock.Now()
	if !c.app.inbox.allow(tok.ID, now) {
		return c.inboxTooMany(60, "Too many items in the last minute. Wait and send again with the same idempotency_key.")
	}
	if n, err := c.app.Org.InboxRecent(c.ctx, tok.ID, clock.Format(now.Add(-24*time.Hour))); err != nil {
		return err
	} else if n >= org.InboxPerDay {
		return c.inboxTooMany(3600, "This token reached its daily limit of 1000 items.")
	}
	body, err := c.inboxReadBody()
	if err != nil {
		return err
	}
	in, err := c.inboxParse(body, tok.UserID, tok.ID)
	if err != nil {
		return err
	}
	if in.ProjectID == "" && tok.ProjectID != "" {
		if c.app.inboxCanWrite(c.ctx, tok.Username, tok.ProjectID) {
			in.ProjectID = tok.ProjectID
		}
	} else if in.ProjectID != "" && !c.app.inboxCanWrite(c.ctx, tok.Username, in.ProjectID) {
		return apiErr(403, "This account cannot add to that project. Leave project empty to use the personal Inbox.", "INBOX_PROJECT_FORBIDDEN")
	}
	row, dup, err := c.app.Org.CreateInboxItem(c.ctx, tok.UserID, tok.ID, in)
	if err != nil {
		return err
	}
	id := row.Str("id")
	if !dup {
		_ = c.app.Org.Log(c.ctx, tok.UserID, "inbox.push", in.ProjectID, pyjson.NewObject("item", id, "token", tok.ID, "source", in.Source))
		c.app.inboxKick(tok.UserID)
	}
	status := 201
	if dup {
		status = 200
	}
	c.sendJSON(status, pyjson.NewObject("ok", true, "id", id, "status", row.Str("status"), "duplicate", dup,
		"received_at", row.Get("received_at"), "status_url", inboxPushPrefix+"items/"+id, "web_url", "/?inbox="+id), nil)
	return nil
}

// ------------------------------------------------------------ project access

// inboxCanWrite: the person may create units in the project.
func (a *App) inboxCanWrite(ctx context.Context, username, projectID string) bool {
	if projectID == "" || projectID == demoID {
		return false
	}
	if a.Auth() == nil {
		for _, s := range a.Projects.ListProjects() {
			if pyjson.Str(s.Value("id")) == projectID {
				return !pyjson.Truthy(s.Value("archived")) // routes_projectarchive.go
			}
		}
		return false
	}
	caps, err := a.Org.ProjectCapabilities(ctx, username, projectID)
	return err == nil && caps.EditGraph && !a.projectArchivedID(ctx, projectID)
}

type inboxProject struct {
	ID, Name, Desc string
	Alias          string // the project folder without .ark ("hoi-generation"), another name people use
}

// inboxFolderAlias is a project folder or path as a name ("…/hoi-generation.ark" -> "hoi-generation").
func inboxFolderAlias(path string) string {
	path = strings.TrimRight(strings.ReplaceAll(path, "\\", "/"), "/")
	if i := strings.LastIndex(path, "/"); i >= 0 {
		path = path[i+1:]
	}
	return strings.TrimSuffix(path, ".ark")
}

// inboxProjects are the projects the person may file into.
func (a *App) inboxProjects(ctx context.Context, username string) []inboxProject {
	var out []inboxProject
	seen := map[string]bool{}
	for _, s := range a.Projects.ListProjects() {
		id := pyjson.Str(s.Value("id"))
		if id == "" || seen[id] || pyjson.Truthy(s.Value("demo")) || !a.inboxCanWrite(ctx, username, id) {
			continue
		}
		seen[id] = true
		out = append(out, inboxProject{ID: id, Name: pyjson.Str(s.Value("name")), Desc: pytext.Prefix(strOr(s.Value("description")), 300),
			Alias: inboxFolderAlias(pyjson.Str(s.Value("path")))})
	}
	if a.Auth() != nil {
		ids, err := a.Org.VisibleProjectIDs(ctx, username)
		if err == nil {
			for id := range ids {
				if seen[id] || !a.inboxCanWrite(ctx, username, id) {
					continue
				}
				row, ok, err := a.Org.ProjectRow(ctx, id)
				if err != nil || !ok {
					continue
				}
				seen[id] = true
				out = append(out, inboxProject{ID: id, Name: row.Str("name"), Alias: inboxFolderAlias(row.Str("path"))})
			}
		}
	}
	return out
}

func (a *App) inboxOpenProject(ctx context.Context, id string) *project.Project {
	return a.nudgeProject(ctx, id)
}

// ------------------------------------------------------------ signed-in API

// inboxGuard: the signed-in person (never an agent or task token).  A
// phone signed in to the account opens its Inbox as a computer does; the
// push tokens (/api/personal/inbox-tokens) and a linked desktop stay out.
func (c *reqCtx) inboxGuard() (string, string, error) {
	if c.token != nil || c.agentToken() != "" || c.header("X-ARK-Read-Token") != "" {
		return "", "", apiErr(403, "Agent and task tokens cannot open the Inbox.", "INBOX_AGENT_FORBIDDEN")
	}
	phone := c.mobileSession != nil
	if (c.mobileToken() != "" && !phone) || (phone && (strings.HasPrefix(c.path, "/api/personal/") ||
		c.app.Mobile.IsDesktopLink(c.mobileSession))) {
		return "", "", apiErr(403, "Open the Inbox in the browser.", "INBOX_MOBILE_FORBIDDEN")
	}
	user := c.actor()
	if user == "" || (c.app.Auth() != nil && c.session == nil && !phone) {
		return "", "", apiErr(401, "Sign in with the ARK account to continue.", "AUTH_REQUIRED")
	}
	id, err := c.app.Org.UserIDFor(c.ctx, user)
	if err != nil {
		return "", "", err
	}
	if id == "" {
		return "", "", apiErr(403, "The account is not available.", "ACCOUNT_UNAVAILABLE")
	}
	return user, id, nil
}

func jsonList(raw string) []any {
	v, err := pyjson.Loads(raw)
	if l, ok := v.([]any); err == nil && ok {
		return l
	}
	return []any{}
}

func jsonObj(raw string) *pyjson.Object {
	if raw == "" {
		return nil
	}
	v, err := pyjson.Loads(raw)
	if o, ok := v.(*pyjson.Object); err == nil && ok {
		return o
	}
	return nil
}

// inboxItemPublic is an item as the Inbox view shows it.
func inboxItemPublic(r sqlitedb.Row, names map[string]string, tokens map[string]string) *pyjson.Object {
	var proposal any
	if p := jsonObj(r.Str("proposal_json")); p != nil {
		proposal = p
	}
	return pyjson.NewObject("id", r.Str("id"), "title", r.Str("title"), "body", r.Str("body"), "kind", r.Str("kind"),
		"source", r.Str("source"), "source_ref", r.Str("source_ref"), "source_url", r.Str("source_url"),
		"channel", r.Str("channel"), "sender", r.Str("sender"), "due_at", r.Get("due_at"), "tags", jsonList(r.Str("tags_json")),
		"status", r.Str("status"), "project", nilIfEmpty(r.Str("project_id")), "project_name", names[r.Str("project_id")],
		"proposal", proposal, "filed_project", nilIfEmpty(r.Str("filed_project")), "filed_project_name", names[r.Str("filed_project")],
		"filed_uid", nilIfEmpty(r.Str("filed_uid")), "delivery", jsonObj(r.Str("delivery_json")), "via", tokens[r.Str("token_id")], "note", r.Str("note"),
		"guidance", inboxGuidancePublic(r.Str("guidance_json")),
		"received_at", r.Get("received_at"), "updated_at", r.Get("updated_at"), "decided_at", r.Get("decided_at"),
		"seen", r.Get("seen_at") != nil)
}

// inboxGuidancePublic lists the notes the person added when asking for a
// new proposal, oldest first.
func inboxGuidancePublic(raw string) []any {
	out := []any{}
	for _, o := range org.InboxGuidance(raw) {
		out = append(out, o)
	}
	return out
}

// inboxProposalBrief is the part of a proposal kept with a note: what the
// note answered.
func inboxProposalBrief(p *pyjson.Object) *pyjson.Object {
	if p == nil {
		return nil
	}
	out := pyjson.NewObject()
	for _, k := range []string{"project", "project_name", "parent", "parent_title", "line", "type", "title", "session", "agent", "confidence", "by", "unrelated"} {
		if v := p.Value(k); v != nil && v != "" {
			out.Set(k, v)
		}
	}
	return out
}

var inboxStatusGroups = map[string][]string{
	"open": {"pending", "proposed"}, "filed": {"filed"}, "rejected": {"rejected"}, "all": nil,
}

func (c *reqCtx) inboxGet() error {
	user, userID, err := c.inboxGuard()
	if err != nil {
		return err
	}
	group := c.query.First("status", "open")
	statuses, ok := inboxStatusGroups[group]
	if !ok {
		return apiErr(400, "status must be open, filed, rejected or all", "INBOX_INVALID")
	}
	rows, err := c.app.Org.InboxItems(c.ctx, userID, org.InboxFilter{Statuses: statuses,
		ProjectID: pytext.Strip(c.query.First("project", "")), Source: pytext.Strip(c.query.First("source", "")),
		Limit: int(c.qInt("limit", 200, 1, 500))})
	if err != nil {
		return err
	}
	projects := c.app.inboxProjects(c.ctx, user)
	names := map[string]string{}
	plist := []any{}
	provs := c.app.inboxProviders()
	for _, p := range projects {
		names[p.ID] = p.Name
		plist = append(plist, pyjson.NewObject("id", p.ID, "name", p.Name, "can_launch", c.app.inboxCanLaunch(c.ctx, user, p.ID, provs)))
	}
	provList := []any{}
	for _, id := range provs {
		provList = append(provList, id)
	}
	tokens := map[string]string{}
	if list, err := c.app.Org.ListInboxTokens(c.ctx, user); err == nil {
		if l, ok := list.Value("tokens").([]any); ok {
			for _, t := range l {
				o := t.(*pyjson.Object)
				tokens[pyjson.Str(o.Value("id"))] = pyjson.Str(o.Value("label"))
			}
		}
	}
	items := []any{}
	sources := map[string]bool{}
	for _, r := range rows {
		items = append(items, inboxItemPublic(r, names, tokens))
		sources[r.Str("source")] = true
	}
	open, unseen, err := c.app.Org.InboxCounts(c.ctx, userID)
	if err != nil {
		return err
	}
	prefs, err := c.app.Org.GetInboxPrefs(c.ctx, userID)
	if err != nil {
		return err
	}
	srcList := []any{}
	for s := range sources {
		srcList = append(srcList, s)
	}
	c.ok(pyjson.NewObject("items", items, "open", open, "unseen", unseen, "projects", plist, "sources", srcList,
		"agents", c.app.inboxAgentOptions(c.ctx, user), "sessions", c.app.inboxSessionList(c.ctx, user, projects), "providers", provList,
		"prefs", pyjson.NewObject("auto_apply", prefs.AutoApply, "threshold", prefs.Threshold),
		"model", c.app.inboxHasModel(c.ctx, user)))
	return nil
}

// inboxAgentOptions: who a filed item can be handed to.  "" nobody,
// "mine" any of the person's agents, "label:<label>" the agents using one of
// the person's write tokens.
func (a *App) inboxAgentOptions(ctx context.Context, user string) []any {
	out := []any{pyjson.NewObject("value", "mine", "label", "")}
	list, err := a.Org.ListAgentTokens(ctx, user)
	if err != nil {
		return out
	}
	seen := map[string]bool{}
	if l, ok := list.Value("tokens").([]any); ok {
		for _, t := range l {
			o := t.(*pyjson.Object)
			label := pyjson.Str(o.Value("label"))
			if pyjson.Str(o.Value("scope")) != "write" || label == "" || seen[label] || pyjson.Truthy(o.Value("expired")) {
				continue
			}
			seen[label] = true
			out = append(out, pyjson.NewObject("value", "label:"+label, "label", label))
		}
	}
	return out
}

func (c *reqCtx) inboxCountGet() error {
	_, userID, err := c.inboxGuard()
	if err != nil {
		return err
	}
	open, unseen, err := c.app.Org.InboxCounts(c.ctx, userID)
	if err != nil {
		return err
	}
	c.ok(pyjson.NewObject("open", open, "unseen", unseen))
	return nil
}

func (c *reqCtx) inboxPost(path string) error {
	user, userID, err := c.inboxGuard()
	if err != nil {
		return err
	}
	o := c.app.Org
	switch path {
	case inboxPath: // add by hand
		body := c.body
		if !body.Has("source") {
			body.Set("source", "ark")
		}
		in, err := c.inboxParse(body, userID, "ui")
		if err != nil {
			return err
		}
		if in.ProjectID != "" && !c.app.inboxCanWrite(c.ctx, user, in.ProjectID) {
			return apiErr(403, "You cannot add to that project.", "INBOX_PROJECT_FORBIDDEN")
		}
		row, _, err := o.CreateInboxItem(c.ctx, userID, "", in)
		if err != nil {
			return err
		}
		c.app.inboxKick(userID)
		c.ok(pyjson.NewObject("item", inboxItemPublic(row, nil, nil)))
		return nil
	case inboxSeenPath:
		// {ids}: the items the person looked at; without ids every item.
		if raw, has := c.body.Value("ids").([]any); has {
			ids := []string{}
			for _, v := range raw {
				if id, ok := v.(string); ok && reInboxID.MatchString(id) {
					ids = append(ids, id)
				}
			}
			if err := o.MarkInboxItemsSeen(c.ctx, userID, ids); err != nil {
				return err
			}
		} else if err := o.MarkInboxSeen(c.ctx, userID); err != nil {
			return err
		}
		c.ok(pyjson.NewObject("seen", true))
		return nil
	case inboxTriagePath:
		started := c.app.inboxTriageSoon(userID, 0)
		c.ok(pyjson.NewObject("started", started, "model", c.app.inboxHasModel(c.ctx, user)))
		return nil
	case inboxPrefsPath:
		prefs, err := o.GetInboxPrefs(c.ctx, userID)
		if err != nil {
			return err
		}
		if v, ok := c.body.Value("auto_apply").(bool); ok {
			prefs.AutoApply = v
		}
		switch v := c.body.Value("threshold").(type) {
		case nil:
		case float64:
			prefs.Threshold = v
		case int64:
			prefs.Threshold = float64(v)
		default:
			return apiErr(400, "threshold must be a number between 0.4 and 1", "INBOX_INVALID")
		}
		if err := o.SetInboxPrefs(c.ctx, userID, prefs); err != nil {
			return err
		}
		c.ok(pyjson.NewObject("prefs", pyjson.NewObject("auto_apply", prefs.AutoApply, "threshold", prefs.Threshold)))
		return nil
	case inboxAcceptPath:
		ids, _ := c.body.Value("ids").([]any)
		if len(ids) == 0 || len(ids) > 100 {
			return apiErr(400, "ids must list 1 to 100 items", "INBOX_INVALID")
		}
		results := []any{}
		filed := int64(0)
		for _, v := range ids {
			id, _ := v.(string)
			res := pyjson.NewObject("id", id)
			unit, err := c.app.inboxAccept(c.ctx, user, userID, id, pyjson.NewObject(), user, c.r.Host)
			if err != nil {
				msg := err.Error()
				if ae, ok := err.(*ApiError); ok {
					msg = ae.Message
				}
				res.Set("ok", false).Set("error", msg)
			} else {
				filed++
				res.Set("ok", true).Set("uid", unit.Value("uid")).Set("project", unit.Value("project"))
			}
			results = append(results, res)
		}
		c.ok(pyjson.NewObject("results", results, "filed", filed))
		return nil
	}
	m := reInboxItemOp.FindStringSubmatch(path)
	if m == nil {
		return apiErr(404, "Unknown endpoint: "+path, "")
	}
	id, op := m[1], m[2]
	row, ok, err := o.InboxItem(c.ctx, userID, id)
	if err != nil {
		return err
	}
	if !ok {
		return apiErr(404, "No such Inbox item.", "INBOX_NOT_FOUND")
	}
	var done bool
	switch op {
	case "accept":
		unit, err := c.app.inboxAccept(c.ctx, user, userID, id, c.body, user, c.r.Host)
		if err != nil {
			return err
		}
		c.ok(pyjson.NewObject("unit", unit, "item", c.app.inboxItemReload(c.ctx, user, userID, id)))
		return nil
	case "reject":
		done, err = o.RejectInboxItem(c.ctx, userID, id, user, pyjson.Str(orDefault(c.body.Value("note"), "")), pyjson.Truthy(c.body.Value("if_unrelated")))
	case "reopen":
		done, err = o.ReopenInboxItem(c.ctx, userID, id)
	case "unseen": // "Mark unread"
		done, err = o.MarkInboxUnseen(c.ctx, userID, id)
	case "delete":
		done, err = o.DeleteInboxItem(c.ctx, userID, id)
		if err == nil && done {
			c.ok(pyjson.NewObject("deleted", true))
			return nil
		}
	case "triage":
		if row.Str("status") != "pending" && row.Str("status") != "proposed" {
			return apiErr(409, "Only open items can be sorted again.", "INBOX_CLOSED")
		}
		if _, err := c.app.Org.AddInboxGuidance(c.ctx, userID, id, user, pyjson.Str(orDefault(c.body.Value("note"), "")),
			inboxProposalBrief(jsonObj(row.Str("proposal_json")))); err != nil {
			return err
		}
		// The model often needs longer than a request may take: it runs on
		// its own deadline and stores its suggestion even when this answer
		// went out first (the Inbox follows through the event stream).
		ctx, running := c.app.inboxTriageItem(c.ctx, userID, id)
		out := pyjson.NewObject("item", c.app.inboxItemReload(ctx, user, userID, id))
		if running {
			out.Set("running", true)
		}
		c.ok(out)
		return nil
	}
	if err != nil {
		return err
	}
	if !done {
		return apiErr(409, "The item is no longer in a state that allows this.", "INBOX_CLOSED")
	}
	c.ok(pyjson.NewObject("item", c.app.inboxItemReload(c.ctx, user, userID, id)))
	return nil
}

func (a *App) inboxItemReload(ctx context.Context, user, userID, id string) any {
	row, ok, err := a.Org.InboxItem(ctx, userID, id)
	if err != nil || !ok {
		return nil
	}
	names := map[string]string{}
	for _, p := range a.inboxProjects(ctx, user) {
		names[p.ID] = p.Name
	}
	return inboxItemPublic(row, names, nil)
}

// ------------------------------------------------------------ push tokens

func (c *reqCtx) inboxTokensGet() error {
	user, _, err := c.inboxGuard()
	if err != nil {
		return err
	}
	out, err := c.app.Org.ListInboxTokens(c.ctx, user)
	if err != nil {
		return err
	}
	c.ok(out)
	return nil
}

func (c *reqCtx) inboxTokensPost() error {
	user, _, err := c.inboxGuard()
	if err != nil {
		return err
	}
	project := pytext.Strip(pyjson.Str(orDefault(c.body.Value("project"), "")))
	if project != "" && !c.app.inboxCanWrite(c.ctx, user, project) {
		return apiErr(403, "You cannot add to that project.", "INBOX_PROJECT_FORBIDDEN")
	}
	out, err := c.app.Org.CreateInboxToken(c.ctx, user, pyjson.Str(orDefault(c.body.Value("label"), "")), project)
	if err != nil {
		return err
	}
	c.ok(out)
	return nil
}

func (c *reqCtx) inboxTokenDelete(m []string) error {
	user, _, err := c.inboxGuard()
	if err != nil {
		return err
	}
	out, err := c.app.Org.RevokeInboxToken(c.ctx, user, m[1])
	if err != nil {
		return err
	}
	c.ok(out)
	return nil
}

// ------------------------------------------------------------ filing

var inboxAgentRe = regexp.MustCompile(`\A(mine|label:.{1,80}|token:tok_[0-9a-f]{1,32})\z`)

// inboxAccept files an open item: it creates the unit in the chosen
// project (the request's fields override the proposal), links it under
// the parent, marks the item filed and sends it to the chosen session (or
// an ARK message to the agent target; inbox_deliver.go).  by is who
// decided ("assistant:inbox" for auto-apply); host is the request's (""
// for automatic filing).
func (a *App) inboxAccept(ctx context.Context, user, userID, id string, choice *pyjson.Object, by, host string) (*pyjson.Object, error) {
	a.inbox.acceptMu.Lock()
	defer a.inbox.acceptMu.Unlock()
	row, ok, err := a.Org.InboxItem(ctx, userID, id)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, apiErr(404, "No such Inbox item.", "INBOX_NOT_FOUND")
	}
	if st := row.Str("status"); st != "pending" && st != "proposed" {
		return nil, apiErr(409, "The item is already "+st+".", "INBOX_CLOSED")
	}
	proposal := jsonObj(row.Str("proposal_json"))
	if proposal == nil {
		proposal = pyjson.NewObject()
	}
	pick := func(key string) string {
		if choice != nil && choice.Has(key) {
			return pytext.Strip(pyjson.Str(orDefault(choice.Value(key), "")))
		}
		return pytext.Strip(pyjson.Str(orDefault(proposal.Value(key), "")))
	}
	if pyjson.Truthy(proposal.Value("unrelated")) && (choice == nil || !choice.Has("project")) {
		return nil, apiErr(400, "Choose a project first.", "INBOX_NO_PROJECT")
	}
	if by == "assistant:inbox" {
		prefs, err := a.Org.GetInboxPrefs(ctx, userID)
		if err != nil {
			return nil, err
		}
		if !inboxAutoEligible(proposal, prefs) {
			return nil, apiErr(409, "The suggestion requires confirmation.", "INBOX_CLOSED")
		}
	}
	projectID := pick("project")
	if projectID == "" {
		projectID = row.Str("project_id")
	}
	if projectID == "" {
		return nil, apiErr(400, "Choose a project first.", "INBOX_NO_PROJECT")
	}
	if !a.inboxCanWrite(ctx, user, projectID) {
		return nil, apiErr(403, "You cannot add to that project.", "INBOX_PROJECT_FORBIDDEN")
	}
	p := a.inboxOpenProject(ctx, projectID)
	if p == nil {
		return nil, apiErr(404, "The project is not available.", "INBOX_PROJECT_MISSING")
	}
	title := pick("title")
	if title == "" {
		title = row.Str("title")
	}
	body := row.Str("body")
	if choice != nil && choice.Has("body") {
		body = pyjson.Str(orDefault(choice.Value("body"), ""))
	}
	typeName := pick("type")
	if typeName == "" {
		typeName = org.InboxKinds[row.Str("kind")]
	}
	parent, line, agent := pick("parent"), pick("line"), pick("agent")
	if agent != "" && !inboxAgentRe.MatchString(agent) {
		return nil, apiErr(400, "agent must be mine, label:<label> or token:<id>", "INBOX_INVALID")
	}
	session, provider := pick("session"), pick("provider")
	if session != "" && session != inboxNewSession {
		if !sessions.IDRe.MatchString(session) {
			return nil, apiErr(400, "session must be a session id, new or empty", "INBOX_INVALID")
		}
		// A session the person picked must be theirs in this project; the
		// proposal's may have gone since (the delivery records that and
		// leaves an ARK message instead).
		if _, ok := a.inboxFindSessionForExplicit(ctx, user, projectID, session); !ok && choice != nil && choice.Has("session") {
			return nil, apiErr(400, "That session is not one of yours in this project, or it is closed.", "INBOX_SESSION_INVALID")
		}
	}
	if parent != "" {
		if _, err := p.Store.GetUnit(ctx, parent); err != nil {
			return nil, apiErr(400, "The parent node "+parent+" is not in that project.", "INBOX_INVALID")
		}
	}
	source := row.Str("source")
	label := inboxSourceLabel(source)
	// The tool that pushed it, when it is not the source itself ("InfoHub, WeChat").
	if via := a.Org.InboxTokenLabel(ctx, row.Str("token_id")); via != "" && !strings.EqualFold(via, label) {
		label = pytext.Prefix(via, 40) + ", " + label
	}
	tags := []any{"origin:inbox"}
	if line != "" {
		tags = append(tags, line)
	}
	data := pyjson.NewObject("type", typeName, "title", pytext.Prefix(title, 240), "body", inboxUnitBody(body, row, label),
		"status", "open", "importance", "p2", "origin", "inbox", "tags", tags,
		"source_ref", pytext.Prefix(inboxOr(row.Str("source_url"), "inbox:"+id), 400),
		"source_title", "via Inbox ("+label+")",
		"meta", pyjson.NewObject("inbox", pyjson.NewObject("id", id, "source", source, "source_ref", row.Str("source_ref"),
			"source_url", row.Str("source_url"), "sender", row.Str("sender"), "channel", row.Str("channel"),
			"received_at", row.Get("received_at"), "accepted_by", by)))
	if due := row.Str("due_at"); due != "" {
		data.Set("end_at", due)
	}
	if parent != "" {
		data.Set("links", []any{pyjson.NewObject("target", parent, "relation", "part_of")})
	}
	c := a.scheduleCtx(ctx, p, user)
	unit, err := p.Store.CreateUnit(ctx, data, "inbox:"+inboxOr(source, "api"), c.who(p))
	if err != nil {
		return nil, err
	}
	a.onUnitNeedsReview(p, unit, user)
	uid := pyjson.Str(unit.Value("uid"))
	if _, err := a.Org.FileInboxItem(ctx, userID, id, projectID, uid, by); err != nil {
		return nil, err
	}
	delivery := a.inboxDeliver(ctx, p, user, inboxDelivery{session: session, provider: provider, agent: agent,
		host: host, auto: by == "assistant:inbox"}, uid, title, body, row, label)
	if err := a.Org.SetInboxDelivery(ctx, userID, id, delivery); err == nil && pyjson.Str(delivery.Value("mode")) != "none" {
		_ = a.Org.Log(ctx, userID, "inbox.deliver", projectID, pyjson.NewObject("item", id, "uid", uid, "by", by,
			"mode", delivery.Value("mode"), "session", delivery.Value("session"), "status", delivery.Value("status"),
			"message", delivery.Value("message")))
	}
	unit.Set("project", projectID).Set("delivery", delivery)
	return unit, nil
}

func inboxOr(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

var inboxSourceNames = map[string]string{"infohub": "InfoHub", "wechat": "WeChat", "feishu": "Feishu", "lark": "Lark",
	"ark": "ARK", "api": "API", "email": "Email"}

func inboxSourceLabel(source string) string {
	if n, ok := inboxSourceNames[source]; ok {
		return n
	}
	if source == "" {
		return "API"
	}
	return source
}

// inboxUnitBody is the item body with a short source line.
func inboxUnitBody(body string, row sqlitedb.Row, label string) string {
	parts := []string{"via Inbox (" + label + ")"}
	if ch := row.Str("channel"); ch != "" {
		parts = append(parts, ch)
	}
	if s := row.Str("sender"); s != "" {
		parts = append(parts, s)
	}
	line := strings.Join(parts, " · ")
	if u := row.Str("source_url"); u != "" {
		line += " · [source](" + strings.ReplaceAll(u, ")", "%29") + ")"
	}
	body = strings.TrimSpace(body)
	if body == "" {
		return line
	}
	return pytext.Prefix(body, org.InboxMaxBody) + "\n\n---\n" + line
}

func init() { GoOnlyRoutes = append(GoOnlyRoutes, inboxGoOnly...) }
