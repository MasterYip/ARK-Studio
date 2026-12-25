// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Mobile paired-device session lookup, binding, and route permission guards (split from routes_mobile.go).

import (
	"strings"

	"arkstudio/go/internal/mobile"
	"arkstudio/go/internal/project"
)

// ----------------------------------------------------------- guards

// mobileSessionForProject is Handler._mobile_session_for_project.  A
// paired phone is signed in as its user (not into one project): the session
// is valid while the account can read some project, and mobileProjectOf
// moves it off a project that is gone or no longer readable.
func (c *reqCtx) mobileSessionForProject() *mobile.Session {
	token := c.mobileToken()
	if token == "" {
		return nil
	}
	s := c.app.Mobile.SessionForToken(token)
	if s == nil {
		return nil
	}
	if c.app.Auth() != nil && s.User == "" {
		return nil
	}
	if p, err := c.mobileProjectOf(s); err != nil || p == nil {
		return nil
	}
	return s
}

// mobileProjectOf is the project a phone's session is on: its current
// project while the account may read it, otherwise the account's first
// readable project (the session moves there), or nil when there is none.
func (c *reqCtx) mobileProjectOf(s *mobile.Session) (*project.Project, error) {
	p, err := c.projectByID(s.ProjectID)
	if err != nil {
		return nil, err
	}
	if c.app.Auth() == nil {
		if p == nil {
			c.app.mu.Lock()
			p = c.app.project
			c.app.mu.Unlock()
		}
		return p, nil
	}
	readable := func(q *project.Project) (bool, error) {
		if q == nil || q.ID() == demoID {
			return false, nil
		}
		perm, err := c.app.Org.ProjectPermission(c.ctx, s.User, q.ID())
		return perm != "", err
	}
	ok, err := readable(p)
	if err != nil || ok {
		return p, err
	}
	if c.app.Mobile.IsDesktopLink(s) {
		return nil, nil
	}
	visible, err := c.app.Org.VisibleProjectIDs(c.ctx, s.User)
	if err != nil {
		return nil, err
	}
	for _, summary := range c.app.Projects.ListProjects() {
		id, _ := summary.Value("id").(string)
		if id == demoID || !visible[id] {
			continue
		}
		q, err := c.projectByID(id)
		if err != nil {
			return nil, err
		}
		ok, err := readable(q)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		if err := c.app.Mobile.Move(s, q.ID(), q.Name()); err != nil {
			return nil, nil
		}
		return q, nil
	}
	return nil, nil
}

func (c *reqCtx) bindMobile(user string, s *mobile.Session) {
	c.user = user
	c.forcedProject = s.ProjectID
	// Allow a paired phone to act on another project explicitly named via
	// X-ARK-Project (e.g. from My Board #/myboard) without switching the phone's
	// pinned project. Keep /api/bootstrap bound to the phone's session project
	// so a WebView tab carrying a stale X-ARK-Project reconciles after a switch.
	// Desktop links stay scoped; checkProjectAccess still enforces the account's
	// grant and read-only phone restrictions on the target.
	if !c.app.Mobile.IsDesktopLink(s) && c.path != "/api/bootstrap" {
		if wanted := c.tabProjectID(); wanted != "" && wanted != s.ProjectID {
			c.forcedProject = wanted
		}
	}
	c.mobileSession = s
	c.resolved = false
}

var (
	mobileDevicePrefixes = []string{"/api/bootstrap", "/api/project", "/api/revision", "/api/units",
		"/api/links", "/api/media", "/api/graph", "/api/timeline", "/api/topics",
		"/api/activity", "/api/chat", "/api/skills", "/api/infohub",
		"/api/import", "/api/export", "/api/assistant/insights",
		"/api/assistant/dispatch", "/api/assistant/apply",
		"/api/assistant/extract", "/api/agent-sessions", "/api/workspace",
		"/api/mobile/session", "/api/health", "/api/changes", "/api/events",
		"/api/unit-details",
		"/api/trash", // Go only: the recycle bin (routes_trash.go)
		// What a person does on a computer: Needs you, My Board, the Inbox,
		// messages to agents, review groups, prompts, search, session
		// contexts, hand-offs and the worktrees a new session can use.  Each
		// route checks the account's role and a read-only phone is refused
		// writes (mobile.Authenticate).
		"/api/needs", "/api/me/board", "/api/auto-approval", "/api/agent-messages", "/api/agent-conversations",
		"/api/agent-rules", "/api/reviews", "/api/presence", "/api/prompts", "/api/search",
		"/api/session-contexts", "/api/task-handoff", "/api/plugins/ai", "/api/worktrees", "/api/inbox",
		// The account's own computers (routes_workers.go lists only the
		// caller's): a phone picks one for a session and works with it.
		// Registering a computer (workersTokenPath) stays desktop only.
		"/api/workers"}
	mobileScopedGet = map[string]bool{"/api/org": true, "/api/projects": true, "/api/gpu/dashboard": true,
		notificationsPath:             true, // Go only (notifications.go)
		runtimeTokenSeriesPath:        true, // Go only (routes_token_series.go)
		modelAccountsQuotaSummaryPath: true, // Go only (routes_modelaccounts_quota_summary.go)
		"/api/mobile/apps":            true} // the app downloads (/download/android-apps.json lists them publicly)
)

// mobileDevicePathAllowed is server.mobile_device_path_allowed.
func mobileDevicePathAllowed(path, method string) bool {
	verb := strings.ToUpper(method)
	if path == "/api/me" || path == "/api/me/avatar" || path == "/api/me/password" || reAvatar.MatchString(path) {
		if path == "/api/me/password" {
			return false
		}
		return verb == "GET" || verb == "HEAD" || path == "/api/me" || path == "/api/me/avatar"
	}
	if mobileScopedGet[path] {
		return verb == "GET" || verb == "HEAD"
	}
	if path == workersTokenPath {
		return false
	}
	for _, prefix := range mobileDevicePrefixes {
		if path == prefix || strings.HasPrefix(path, prefix+"/") {
			return true
		}
	}
	return false
}

// guardMobile is Handler._guard_mobile.
func (c *reqCtx) guardMobile() error {
	path := c.path
	if !strings.HasPrefix(path, "/api/") {
		return nil
	}
	if ds := c.assistantDispatch; ds != nil {
		ms := ds.mobileSession
		if ms == nil {
			return nil
		}
		if ms.Permission == "read_only" && c.r.Method != "GET" && c.r.Method != "HEAD" {
			return apiErr(403, "This paired device has read-only access.", "MOBILE_READ_ONLY")
		}
		if c.app.Mobile != nil && c.app.Mobile.IsDesktopLink(ms) {
			if !mobile.DesktopLinkPathAllowed(path, c.r.Method) {
				return apiErr(403, "A linked ARK Studio desktop may only list and create projects on this server.",
					"DESKTOP_LINK_SCOPE")
			}
			c.bindMobile(ds.user, ms)
			return nil
		}
		if !mobileDevicePathAllowed(path, c.r.Method) {
			return apiErr(403, "This route is not available to a paired mobile device.", "MOBILE_SCOPE")
		}
		c.bindMobile(ds.user, ms)
		return nil
	}
	if path == "/api/health" || path == "/api/mobile/pair/claim" || path == "/api/mobile/login" || (c.r.Method == "POST" && isQueueCallbackPath(path)) {
		return nil
	}
	if c.token != nil && c.personalAgentPathAllowed(path) {
		return nil
	}
	if strings.HasPrefix(path, "/api/task-agent/") && c.taskReadSession() != nil {
		return nil
	}
	if path == "/api/mobile/session" && c.r.Method != "DELETE" {
		return nil
	}
	token := c.mobileToken()
	var ms *mobile.Session
	var p *project.Project
	if token != "" {
		ms = c.app.Mobile.SessionForToken(token)
		if ms == nil {
			return apiErr(401, "The mobile session is invalid or has expired.", "MOBILE_TOKEN_INVALID")
		}
		var err error
		if p, err = c.mobileProjectOf(ms); err != nil {
			return err
		}
		if p == nil {
			return apiErr(404, "No project is available for this account yet. Ask an "+
				"organization admin for a project grant.", "NO_PROJECT_ACCESS")
		}
	}
	session, err := c.authSession()
	if err != nil {
		return err
	}
	local := c.trustedLocal()
	management := path == "/api/mobile/connection" || path == "/api/mobile/pair" || path == "/api/mobile/pairs" ||
		strings.HasPrefix(path, "/api/mobile/pairs/")
	if management {
		if ms != nil {
			return apiErr(403, "A paired phone cannot manage pairing codes.", "MOBILE_SCOPE")
		}
		if session == nil && !local {
			return apiErr(401, "Sign in to manage pairing codes.", "AUTH_REQUIRED")
		}
		return nil
	}
	if path == "/api/mobile/session" && c.r.Method == "DELETE" {
		if ms == nil {
			return apiErr(401, "The mobile session is invalid or has expired.", "MOBILE_TOKEN_INVALID")
		}
		c.session = session
		c.bindMobile(ms.User, ms)
		return nil
	}
	if ms != nil {
		summaryID := p.ID()
		if ms, err = c.app.Mobile.Authenticate(token, summaryID, c.r.Method, path); err != nil {
			return mobileErr(err)
		}
		// A project change in another window must never retarget stale edits.
		// GET session remains available to let the client reconcile its state.
		if expected := c.r.Header.Get("X-ARK-Expected-Project"); expected != "" && expected != ms.ProjectID {
			return apiErr(409, "The phone changed projects. Reopen this workspace.", "MOBILE_PROJECT_CHANGED")
		}
		c.mobileSession = ms
		user := ms.User
		if user == "" && session != nil {
			user = session.Username
		}
		if user == "" && c.app.Auth() != nil {
			user = c.app.Auth().Username
		}
		if session != nil && user != "" && strings.ToLower(session.Username) != strings.ToLower(user) {
			return apiErr(403, "This mobile session belongs to another account.", "PAIRING_WRONG_USER")
		}
		c.session = session
		c.bindMobile(user, ms)
		if id := c.clientDeviceID(nil); id != "" {
			c.app.Mobile.AdoptDevice(ms, id)
		}
		// A desktop link (Go only, mobile/desktop.go) lists and creates
		// projects, nothing else.
		if c.app.Mobile.IsDesktopLink(ms) {
			if !mobile.DesktopLinkPathAllowed(path, c.r.Method) {
				return apiErr(403, "A linked ARK Studio desktop may only list and create projects on this server.",
					"DESKTOP_LINK_SCOPE")
			}
			return nil
		}
		switch {
		case path == "/api/open":
			return apiErr(403, "A paired phone cannot open files or applications on the host.", "MOBILE_HOST_ACTION_BLOCKED")
		case path == "/api/projects/open":
			// The web app's project list: the session moves (switchProject).
			return nil
		}
		if !mobileDevicePathAllowed(path, c.r.Method) {
			return apiErr(403, "This API is not available to a paired device. Use the "+
				"desktop ARK window to manage the organization, personal "+
				"credentials or providers.", "MOBILE_SCOPE")
		}
		return nil
	}
	if session != nil {
		c.session, c.user = session, session.Username
		return nil
	}
	if !local {
		return apiErr(401, "Pair this phone from ARK Settings → Mobile on the desktop. "+
			"The pairing link was opened without its one-time code.", "MOBILE_TOKEN_REQUIRED")
	}
	return nil
}
