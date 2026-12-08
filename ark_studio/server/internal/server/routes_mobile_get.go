// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Mobile GET routes: pairing status, device list, mobile project visibility, and APK downloads (split from routes_mobile.go).

import (
	"regexp"
	"sort"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
	"arkstudio/go/internal/mobile"
	"arkstudio/go/internal/org"
	"arkstudio/go/internal/project"
	"arkstudio/go/internal/qr"
)

// ----------------------------------------------------------- routes

// androidApps lists the Android app.  Go-only: url is the APK asset of
// the latest GitHub release (app_release.go), or the release page when it
// cannot be resolved; qr_svg encodes url for a phone.  The APK always comes
// from GitHub: local is false (a server does not serve its own builds; the
// fields stay for older pages).
func (a *App) androidApps(rel *appRelease) *pyjson.Object {
	out := pyjson.NewObject()
	for _, item := range []struct{ key, path, appID, title string }{
		{"native", "/download/ARK-Studio-android.apk", "com.masteryip.arkstudio", "ARK Studio (native)"},
	} {
		url, file, direct := rel.url(item.key)
		svg, err := qr.SVG(url)
		if err != nil {
			svg = ""
		}
		out.Set(item.key, pyjson.NewObject("available", true, "url", url, "file", file, "direct", direct,
			"version", rel.Version, "qr_svg", svg, "app_id", item.appID, "title", item.title,
			"local", false, "local_url", "."+item.path, "size", int64(0), "updated", nil))
	}
	return out
}

// mobileGet handles the GET /api/mobile/* routes.
func (c *reqCtx) mobileGet(path string) (bool, error) {
	switch path {
	case "/api/mobile/apps":
		rel := c.app.appRelease.resolve(c.ctx)
		c.ok(pyjson.NewObject("apps", c.app.androidApps(rel), "version", rel.Version, "release_url", rel.Page))
		return true, nil
	case "/api/mobile/connection":
		info, _, err := c.app.connectionInfo(c.header("Host"), c.requestScheme())
		if err != nil {
			return true, mobileErr(err)
		}
		p, err := c.require("read")
		if err != nil {
			return true, err
		}
		info.Set("pairs_pending", c.app.Mobile.PendingCount(p.ID()))
		c.app.mu.Lock()
		hosts := make([]string, 0, len(c.app.allowedHosts))
		for h := range c.app.allowedHosts {
			hosts = append(hosts, h)
		}
		c.app.mu.Unlock()
		sort.Strings(hosts)
		info.Set("allowed_hosts", stringsToAny(hosts))
		c.ok(info)
		return true, nil
	case "/api/mobile/pairs":
		// The person's devices on every project (a pairing is the user's).
		c.ok(pyjson.NewObject("pairs", c.userDevices(), "scope", "user"))
		return true, nil
	case "/api/mobile/session/resources":
		if c.mobileSession == nil {
			return true, apiErr(401, "A mobile session is required.", "MOBILE_TOKEN_REQUIRED")
		}
		// Graph requires read access to the bound project and applies per-device
		// visibility and path redaction for the actor.
		return true, c.resourcesHandlers().Graph(c)
	case "/api/mobile/session/projects":
		out, err := c.mobileProjects()
		if err == nil {
			c.ok(out)
		}
		return true, err
	case "/api/mobile/session":
		if c.app.Auth() != nil {
			session, err := c.authSession()
			if err != nil {
				return true, err
			}
			if session == nil && c.mobileSessionForProject() == nil {
				c.ok(pyjson.NewObject("required", true, "authenticated", false, "token_present", c.mobileToken() != "",
					"reason", "login_required", "login_required", true, "permission", nil, "read_only", nil,
					"expires_at", nil, "project", nil, "auth_required", true, "auth_user", nil,
					"cache_id", nil, "cache_schema", clientCacheSchema, "connection", pyjson.NewObject("mode", "public", "loopback_only", false, "public_url", nil,
						"advertised_urls", []any{}, "auth_required", true)))
				return true, nil
			}
		}
		session, err := c.authSession()
		if err != nil {
			return true, err
		}
		required := !c.trustedLocal() && session == nil
		token := c.mobileToken()
		out, err := c.mobileStatus(token, required)
		if err == nil {
			// Refused for where it comes from, and not plausibly a phone:
			// the page names that reason instead of asking for a code.
			if required && token == "" && !c.phonePlausible() {
				out.Set("reason", "not_local")
			}
			c.ok(out)
		}
		return true, err
	}
	return false, nil
}

// mobileUA matches phone and tablet browsers and the Android app.
var mobileUA = regexp.MustCompile(`(?i)android|iphone|ipad|ipod|mobile|harmonyos|arkstudioandroid`)

// phonePlausible reports whether a request that needs pairing may come
// from a phone: through the Cloudflare Tunnel, or from a phone browser to a
// server phones can reach (bound beyond loopback or with a public URL). A
// desktop browser, or the desktop window through a proxy, is not.
func (c *reqCtx) phonePlausible() bool {
	if viaTunnel(c.r) || cloudflareForwarded(c.r) {
		return true
	}
	bind := c.app.BindHost
	if (bind == "" || mobile.IsLoopbackHost(bind)) && pytext.Strip(c.app.mobilePublicURL()) == "" {
		return false
	}
	return mobileUA.MatchString(c.header("User-Agent"))
}

// mobileStatus is App.mobile_status.
func (c *reqCtx) mobileStatus(token string, required bool) (*pyjson.Object, error) {
	p, err := c.require("read")
	if err != nil {
		return nil, err
	}
	s := c.app.Mobile.SessionForToken(token)
	authenticated := s != nil
	if authenticated {
		if id := c.clientDeviceID(nil); id != "" {
			c.app.Mobile.AdoptDevice(s, id)
		}
	}
	reason := ""
	if token != "" && s == nil {
		reason = "invalid_or_expired"
	}
	info, _, err := c.app.connectionInfo(c.header("Host"), c.requestScheme())
	if err != nil {
		return nil, mobileErr(err)
	}
	var perm, readOnly, expires, source, user, access any
	switchable := false
	if authenticated {
		access = c.mobileAccess(s, p)
		switchable = !c.app.Mobile.IsDesktopLink(s)
		perm, readOnly, expires = s.Permission, s.Permission == "read_only", mobile.ISO(s.ExpiresAt)
		source = "qr"
		if r := c.app.Mobile.PairingFor(s); r != nil {
			source = r.Source
		}
		if s.User != "" {
			user = s.User
		}
	}
	var authUser any
	if c.app.Auth() != nil {
		authUser = c.actor()
	}
	return pyjson.NewObject("required", required, "authenticated", authenticated, "token_present", token != "",
		"reason", reason, "permission", perm, "read_only", readOnly, "expires_at", expires,
		"project", pyjson.NewObject("id", p.ID(), "name", p.Name()), "source", source, "user", user,
		"scope", "user", "switchable", switchable, "access", access,
		"auth_required", c.app.Auth() != nil, "auth_user", authUser,
		"cache_id", c.cacheIDOrNil(), "cache_schema", clientCacheSchema,
		"connection", pyjson.NewObject("mode", info.Value("mode"), "loopback_only", info.Value("loopback_only"),
			"public_url", info.Value("public_url"), "advertised_urls", info.Value("advertised_urls"),
			"auth_required", info.Value("auth_required"), "pwa_note", info.Value("pwa_note"))), nil
}

// mobileAccountPermission is Handler._mobile_account_permission.
func (c *reqCtx) mobileAccountPermission(user string, p *project.Project) (string, error) {
	if p == nil || user == "" || p.ID() == demoID {
		return "", nil
	}
	return c.app.Org.ProjectPermission(c.ctx, user, p.ID())
}

// devicePermission is what a new device may do on every project: "full"
// (all its account may do in each project) unless read_only is asked for.
// The account's role in each project still applies (checkProjectAccess), so
// full never exceeds it.  An account without any project gets read_only.
func devicePermission(requested any, account string) (string, error) {
	text := mobile.DefaultPermission
	if pyjson.Truthy(requested) {
		text = pyjson.Str(requested)
	}
	wanted := strings.ReplaceAll(pytext.Lower(pytext.Strip(text)), "-", "_")
	if wanted != "read_only" && wanted != "full" {
		return "", apiErr(400, "permission must be read_only or full", "INVALID_PERMISSION")
	}
	if _, ok := org.PermissionRank[account]; !ok {
		return "read_only", nil
	}
	return wanted, nil
}

// mobileAccess is what the phone may do on p now: the account's role there
// ("read", "write", "admin"), read at most for a read-only device.
func (c *reqCtx) mobileAccess(s *mobile.Session, p *project.Project) any {
	if s == nil || p == nil {
		return nil
	}
	perm := "admin"
	if c.app.Auth() != nil {
		var err error
		if perm, err = c.mobileAccountPermission(s.User, p); err != nil || perm == "" {
			return nil
		}
	}
	if s.Permission == "read_only" {
		return "read"
	}
	return perm
}

// userDevices lists the pairings of the signed-in person (every pairing on
// a server without accounts).
func (c *reqCtx) userDevices() []any {
	return c.app.Mobile.UserDevices(c.actor(), c.app.Auth() == nil)
}

// mobileProjectList is Handler._mobile_project_list.
func (c *reqCtx) mobileProjectList(user string) ([]any, error) {
	if c.app.Auth() != nil {
		c.user = user
		c.resolved = false
	}
	visible, err := c.visibleProjects()
	if err != nil {
		return nil, err
	}
	out := []any{}
	for _, item := range visible {
		o := item.(*pyjson.Object)
		if o.Value("id") == demoID {
			continue
		}
		out = append(out, pyjson.NewObject("id", o.Value("id"), "name", o.Value("name"), "permission", o.Value("permission")))
	}
	return out, nil
}

// mobileProjects lists the projects a phone can switch to: every project
// its account can read (all projects on a server without accounts).
func (c *reqCtx) mobileProjects() (*pyjson.Object, error) {
	s := c.mobileSession
	if s == nil {
		return nil, apiErr(401, "A mobile session is required.", "MOBILE_TOKEN_REQUIRED")
	}
	source := "qr"
	if r := c.app.Mobile.PairingFor(s); r != nil {
		source = r.Source
	}
	switchable := !c.app.Mobile.IsDesktopLink(s)
	var projects []any
	if switchable {
		var err error
		if projects, err = c.mobileProjectList(s.User); err != nil {
			return nil, err
		}
	} else {
		projects = []any{pyjson.NewObject("id", s.ProjectID, "name", s.ProjectName, "permission", "read")}
	}
	if s.Permission == "read_only" {
		for _, item := range projects {
			item.(*pyjson.Object).Set("permission", "read")
		}
	}
	var user any
	if s.User != "" {
		user = s.User
	}
	return pyjson.NewObject("projects", projects, "current", s.ProjectID, "switchable", switchable,
		"permission", s.Permission, "source", source, "user", user, "scope", "user"), nil
}

// mobileCanCreateProject applies account-level creation rights to a phone
// signed in with that account. A paired or read-only device retains its scope.
func (c *reqCtx) mobileCanCreateProject() bool {
	s := c.mobileSession
	if s == nil || s.Permission != "full" || s.User == "" || c.app.Auth() == nil {
		return false
	}
	pairing := c.app.Mobile.PairingFor(s)
	if pairing == nil || pairing.Source != "password" {
		return false
	}
	role, _, err := c.app.Org.RoleFor(c.ctx, s.User)
	return err == nil && (role == "owner" || role == "admin" || role == "member")
}

// mobilePost handles the POST /api/mobile/* routes of do_POST.
