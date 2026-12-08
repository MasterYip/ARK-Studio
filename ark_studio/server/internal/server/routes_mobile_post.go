// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Mobile POST routes: pair creation/claim, mobile login, project switch, permission & merge (split from routes_mobile.go).

import (
	"net"
	"os"
	"strconv"
	"strings"

	"arkstudio/go/internal/auth"
	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
	"arkstudio/go/internal/mobile"
	"arkstudio/go/internal/org"
	"arkstudio/go/internal/platform/pyerr"
	"arkstudio/go/internal/project"
	"arkstudio/go/internal/qr"
)

func (c *reqCtx) mobilePost(path string, body *pyjson.Object) (bool, error) {
	switch {
	case path == "/api/mobile/pair":
		host, port := c.requestHostPort()
		return true, c.createPairing(body, host, port, c.requestScheme())
	case path == "/api/mobile/pair/claim":
		result, err := c.claimPairing(body)
		if err != nil {
			return true, err
		}
		var headers headerList
		if token := pyjson.Str(result.Value("mobile_token")); token != "" {
			expires, _ := result.Value("expires_in").(int64)
			parts := []string{"ark_mobile=" + token, "Path=" + c.externalPrefix(), "HttpOnly", "SameSite=Lax",
				"Max-Age=" + strconv.FormatInt(expires, 10)}
			if c.secure() {
				parts = append(parts, "Secure")
			}
			headers = headerList{{"Set-Cookie", strings.Join(parts, "; ")}}
			result.Set("mobile_user", strOrEmptyAny(result.Value("user")))
		}
		payload := pyjson.NewObject("ok", true)
		for _, k := range result.Keys() {
			payload.Set(k, result.Value(k))
		}
		c.sendJSON(200, payload, headers)
		return true, nil
	case path == "/api/mobile/login":
		return true, c.mobileLogin(body)
	case path == "/api/mobile/session/invite":
		s := c.mobileSession
		if s == nil || s.User == "" || c.app.Auth() == nil || s.Permission != "full" {
			return true, apiErr(403, "Accept invitations with a signed-in account.", "MOBILE_SCOPE")
		}
		pair := c.app.Mobile.PairingFor(s)
		if pair == nil || pair.Source != "password" {
			return true, apiErr(403, "Sign in with your account to join a project.", "MOBILE_SCOPE")
		}
		ip := c.clientIP()
		if c.app.invites.over("bad:"+ip, inviteBadLimit, inviteBadWindow) {
			return true, inviteRateLimited()
		}
		res, err := c.app.Org.AcceptInvite(c.ctx, pytext.Strip(strOrEmpty(body.Value("token"))), s.User)
		if err != nil {
			if oe, ok := err.(*org.Error); ok && strings.HasPrefix(oe.Code, "INVITE_") {
				c.app.invites.add("bad:"+ip, inviteBadWindow)
			}
			return true, orgErr(err)
		}
		c.recordInviteActivity(res.Activity...)
		c.ok(res.Object())
		return true, nil
	case path == "/api/mobile/session/projects":
		if !c.mobileCanCreateProject() {
			return true, apiErr(403, "Project creation requires an authorized account sign-in.", "MOBILE_SCOPE")
		}
		// Let the usual switch endpoint move the phone only after creation succeeds.
		// Use server-managed storage. No host filesystem path is accepted here.
		p, err := c.createProjectRecord(pyjson.NewObject("name", body.Value("name"),
			"description", body.Value("description"), "template", body.Value("template")))
		if err == nil {
			c.ok(pyjson.NewObject("project", pyjson.NewObject("id", p.ID(), "name", body.Value("name"))))
		}
		return true, err
	case path == "/api/mobile/session/project":
		out, err := c.mobileSwitchProject(body)
		if err == nil {
			c.ok(out)
		}
		return true, err
	case path == mobileMergePath:
		return true, c.mobileMerge(body)
	case path == mobileStalePath:
		return true, c.mobileStale(body)
	case reMobileRevoke.MatchString(path):
		// A person revokes their own devices (a pairing is the user's, not a
		// project's); audited in the org log.
		revoked, err := c.app.Mobile.RevokeOwned(reMobileRevoke.FindStringSubmatch(path)[1], c.actor(), c.app.Auth() == nil)
		if err != nil {
			return true, mobileErr(err)
		}
		if err := c.auditPair("mobile.pair.revoke", revoked); err != nil {
			return true, err
		}
		c.ok(pyjson.NewObject("revoked", revoked, "pairs", c.userDevices()))
		return true, nil
	}
	return false, nil
}

func strOrEmptyAny(v any) string {
	if !pyjson.Truthy(v) {
		return ""
	}
	return pyjson.Str(v)
}

// createPairing is App.create_pairing.
func (c *reqCtx) createPairing(body *pyjson.Object, requestHost string, requestPort int, scheme string) error {
	p, err := c.require("read")
	if err != nil {
		return err
	}
	// "full" is all the account may do in each project (its role there
	// still applies), so a viewer may pair a full-access phone too.
	permission := pytext.Lower(pytext.Strip(strOrEmptyAny(body.Value("permission"))))
	if permission == "" {
		permission = mobile.DefaultPermission
	}
	actor := c.actor()
	overrideHost := strOrEmptyAny(body.Value("tunnel_host"))
	if overrideHost == "" {
		overrideHost = strOrEmptyAny(body.Value("advertised_host"))
	}
	overrideHost = pytext.Strip(overrideHost)
	overridePort := body.Value("tunnel_port")
	if !pyjson.Truthy(overridePort) {
		overridePort = body.Value("advertised_port")
	}
	overrideBase := pytext.Strip(strOrEmptyAny(body.Value("public_url")))
	base, source, err := c.app.resolvePairingBase(overrideHost, overridePort, overrideBase, requestHost, requestPort, scheme)
	if err != nil {
		return mobileErr(err)
	}
	if base == "" {
		if source == "lan_unresolved" {
			return apiErr(409, "ARK is reachable on a non-loopback interface but no usable "+
				"address could be selected. Set --public-url/ARK_PUBLIC_URL, "+
				"or use the loopback SSH tunnel with a tunnel host.", "MOBILE_LAN_UNRESOLVED")
		}
		return apiErr(409, "ARK is loopback-only. Start the SSH tunnel on a phone-reachable "+
			"computer and enter that computer's LAN address, or expose ARK "+
			"with --expose/--public-url and account authentication. A phone "+
			"cannot run SSH by itself.", "MOBILE_LOOPBACK_ONLY")
	}
	pair, err := c.app.Mobile.Create(p.ID(), p.Name(), permission, body.Value("expires_in"), body.Value("session_ttl"),
		"desktop", actor, "qr")
	if err != nil {
		return mobileErr(err)
	}
	pairingURL, err := mobile.BuildPairingURL(base, pyjson.Str(pair.Value("token")))
	if err != nil {
		return mobileErr(err)
	}
	svg, err := qr.SVG(pairingURL)
	if err != nil {
		return &pyerr.InternalError{Message: err.Error()}
	}
	c.app.allowAdvertisedURL(base)
	// A pairing code changes nothing in the project: it is audited in the
	// org log only.  A project activity row would bump the project revision,
	// and every open tab of the project would refetch and repaint (Settings
	// generated a code on each paint, so it repainted every ~2 s).  Claiming
	// the code (a device joins) is logged in the project.
	actorID, err := c.app.Org.UserIDFor(c.ctx, actor)
	if err != nil {
		return err
	}
	if err := c.app.Org.Log(c.ctx, actorID, "mobile.pair.create", p.ID(), pyjson.NewObject("pair", pair.Value("id"),
		"permission", pair.Value("permission"))); err != nil {
		return err
	}
	user := pair.Value("user")
	if !pyjson.Truthy(user) {
		user = actor
	}
	summary, err := p.Summary()
	if err != nil {
		return err
	}
	c.ok(pyjson.NewObject("pair", pyjson.NewObject("id", pair.Value("id"), "permission", pair.Value("permission"),
		"project", pair.Value("project_name"), "user", user, "created_at", pair.Value("created_at"),
		"expires_at", pair.Value("expires_at"), "expires_in", pair.Value("expires_in"),
		"session_permanent", pair.Value("session_permanent"), "session_ttl", pair.Value("session_ttl")),
		"code", pair.Value("token"), "pairing_url", pairingURL, "payload", pairingURL, "qr_svg", svg,
		"base_url", base, "base_source", source, "auto", overrideHost == "" && overrideBase == "",
		"auth_required", c.app.Auth() != nil, "requires_login", c.app.Auth() != nil, "project", summary))
	return nil
}

// claimPairing is Handler._claim_pairing.
func (c *reqCtx) claimPairing(body *pyjson.Object) (*pyjson.Object, error) {
	tokenArg := body.Value("token")
	if !pyjson.Truthy(tokenArg) {
		tokenArg = body.Value("code")
	}
	token := strOrEmptyAny(tokenArg)
	record := c.app.Mobile.Find(token)
	if record == nil {
		if _, err := c.app.Mobile.Claim(token, "", c.clientIP(), c.header("User-Agent")); err != nil {
			return nil, mobileErr(err)
		}
		return nil, apiErr(401, "The pairing code is invalid or has expired.", "PAIRING_INVALID")
	}
	p, err := c.projectByID(record.ProjectID)
	if err != nil {
		return nil, err
	}
	if p == nil {
		return nil, apiErr(404, "The paired project is no longer available.", "MOBILE_WRONG_PROJECT")
	}
	current := ""
	if c.app.Auth() != nil {
		current = c.actor()
	}
	if current != "" && record.User != "" && strings.ToLower(current) != strings.ToLower(record.User) {
		return nil, apiErr(403, "This pairing code belongs to a different ARK account.", "PAIRING_WRONG_USER")
	}
	if c.app.Auth() != nil {
		if record.User == "" {
			return nil, apiErr(403, "This pairing code has no bound account.", "PAIRING_UNBOUND")
		}
		if _, err := c.app.Org.RequireProjectPermission(c.ctx, record.User, p.ID(), "read"); err != nil {
			return nil, err
		}
	}
	ua := c.header("User-Agent")
	if device := pytext.Prefix(pytext.Strip(strOrEmptyAny(body.Value("device"))), 80); device != "" {
		ua = device + " · " + ua
	}
	result, err := c.app.Mobile.ClaimDevice(token, p.ID(), c.clientIP(), ua, c.clientDeviceID(body))
	if err != nil {
		return nil, mobileErr(err)
	}
	if err := p.Store.LogActivity(c.ctx, "mobile:pair", "mobile.pair.claim", nil, pyjson.NewObject("pair", result.Value("pairing_id"),
		"permission", result.Value("permission"))); err != nil {
		return nil, err
	}
	userID, err := c.app.Org.UserIDFor(c.ctx, record.User)
	if err != nil {
		return nil, err
	}
	if err := c.app.Org.Log(c.ctx, userID, "mobile.pair.claim", p.ID(), pyjson.NewObject("pair", result.Value("pairing_id"),
		"permission", result.Value("permission"))); err != nil {
		return nil, err
	}
	result.Set("user", record.User).Set("scope", "user").Set("project_id", p.ID())
	return result, nil
}

// mobileLogin is Handler._mobile_login.
func (c *reqCtx) mobileLogin(body *pyjson.Object) error {
	if c.app.Auth() == nil {
		return apiErr(400, "This ARK server has no account sign-in. Pair the phone with the "+
			"QR code from Settings → Mobile instead.", "AUTH_NOT_CONFIGURED")
	}
	ctype := pytext.Lower(pytext.Strip(strings.SplitN(c.header("Content-Type"), ";", 2)[0]))
	if ctype != "application/json" {
		return apiErr(415, "Send the sign-in as application/json.", "UNSUPPORTED_MEDIA_TYPE")
	}
	client := c.clientIP()
	user, err := c.app.Auth().VerifyCredentials(c.ctx, strOrEmptyAny(body.Value("username")), strOrEmptyAny(body.Value("password")), client)
	if err != nil {
		if ae, ok := err.(*auth.Error); ok {
			var headers headerList
			if ae.Status == 429 {
				headers = headerList{{"Retry-After", strconv.Itoa(max(1, ae.RetryAfter))}}
			}
			c.sendJSON(ae.Status, pyjson.NewObject("ok", false, "error", pyjson.NewObject("status", int64(ae.Status),
				"code", ae.Code, "message", ae.Message)), headers)
			return nil
		}
		return err
	}
	c.user = user
	c.resolved = false
	wanted := pytext.Strip(strOrEmptyAny(body.Value("project_id")))
	var p *project.Project
	if wanted != "" {
		p, err = c.projectByID(wanted)
	} else {
		p, err = c.defaultProjectFor(user)
	}
	if err != nil {
		return err
	}
	account, err := c.mobileAccountPermission(user, p)
	if err != nil {
		return err
	}
	if p == nil || account == "" {
		if wanted != "" {
			return apiErr(404, "No project is available for this account yet. Ask an "+
				"organization admin for a project grant.", "PROJECT_NOT_ACCESSIBLE")
		}
		return apiErr(409, "No project is available for this account yet. Ask an "+
			"organization admin for a project grant.", "NO_PROJECT_ACCESS")
	}
	permission, err := devicePermission(body.Value("permission"), account)
	if err != nil {
		return err
	}
	agent := c.header("User-Agent")
	device := pytext.Prefix(pytext.Strip(strOrEmptyAny(body.Value("device"))), 80)
	pair, err := c.app.Mobile.Create(p.ID(), p.Name(), permission, int64(60), body.Value("session_ttl"), "login:"+client, user, "password")
	if err != nil {
		return mobileErr(err)
	}
	ua := agent
	if device != "" {
		ua = device + " · " + agent
	}
	result, err := c.app.Mobile.ClaimDevice(pyjson.Str(pair.Value("token")), p.ID(), "login:"+client, ua, c.clientDeviceID(body))
	if err != nil {
		return mobileErr(err)
	}
	if err := p.Store.LogActivity(c.ctx, "human:mobile", "mobile.login", nil, pyjson.NewObject("pair", pair.Value("id"),
		"permission", permission)); err != nil {
		return err
	}
	userID, err := c.app.Org.UserIDFor(c.ctx, user)
	if err != nil {
		return err
	}
	if err := c.app.Org.Log(c.ctx, userID, "mobile.login", p.ID(), pyjson.NewObject("pair", pair.Value("id"), "permission", permission)); err != nil {
		return err
	}
	projects, err := c.mobileProjectList(user)
	if err != nil {
		return err
	}
	result.Set("source", "password").Set("project_id", p.ID()).Set("account_permission", account).Set("projects", projects)
	c.ok(result)
	return nil
}

// mobileSwitchProject moves a phone to another project of its account
// (native project switcher).  Every paired phone may switch, QR or password:
// the pairing is the user's.  The device permission does not change; the
// account's role in the new project applies.
func (c *reqCtx) mobileSwitchProject(body *pyjson.Object) (*pyjson.Object, error) {
	s := c.mobileSession
	if s == nil {
		return nil, apiErr(401, "A mobile session is required.", "MOBILE_TOKEN_REQUIRED")
	}
	p, err := c.projectByID(strOrEmptyAny(body.Value("project_id")))
	if err != nil {
		return nil, err
	}
	if p == nil || p.ID() == demoID {
		return nil, apiErr(404, "Project not found or not accessible for this account.", "PROJECT_NOT_ACCESSIBLE")
	}
	if c.app.Auth() != nil {
		account, err := c.mobileAccountPermission(s.User, p)
		if err != nil {
			return nil, err
		}
		if account == "" {
			return nil, apiErr(404, "Project not found or not accessible for this account.", "PROJECT_NOT_ACCESSIBLE")
		}
	}
	if err := c.moveMobile(p); err != nil {
		return nil, err
	}
	if err := p.Store.LogActivity(c.ctx, "human:mobile", "mobile.switch_project", nil, pyjson.NewObject("pair", s.PairingID,
		"permission", s.Permission)); err != nil {
		return nil, err
	}
	return pyjson.NewObject("project_id", p.ID(), "project", p.Name(), "permission", s.Permission,
		"read_only", s.Permission == "read_only", "access", c.mobileAccess(s, p)), nil
}

// moveMobile points this request's phone session at p (the caller checked
// access).  Without accounts the server has one current project, which the
// phone's owner switches like on the desktop.
func (c *reqCtx) moveMobile(p *project.Project) error {
	s := c.mobileSession
	if _, err := c.app.Mobile.Rebind(c.mobileToken(), p.ID(), p.Name()); err != nil {
		return mobileErr(err)
	}
	if c.app.Auth() == nil {
		c.app.mu.Lock()
		c.app.project = p
		c.app.mu.Unlock()
	} else if userID, err := c.app.Org.UserIDFor(c.ctx, s.User); err != nil {
		return err
	} else if userID != "" {
		if err := c.app.Org.SetLastProject(c.ctx, userID, p.ID()); err != nil {
			return err
		}
	}
	c.forcedProject = p.ID()
	c.project, c.resolved = p, true
	return nil
}

// mobilePairPermission sets what one of the person's devices may do
// (Settings → Mobile): full access as the user or read-only.
func (c *reqCtx) mobilePairPermission(pairID string, body *pyjson.Object) error {
	if c.mobileSession != nil {
		return apiErr(403, "A paired phone cannot manage pairing codes.", "MOBILE_SCOPE")
	}
	changed, err := c.app.Mobile.SetPermission(pairID, c.actor(), c.app.Auth() == nil, body.Value("permission"))
	if err != nil {
		return mobileErr(err)
	}
	if err := c.auditPair("mobile.pair.permission", changed); err != nil {
		return err
	}
	c.ok(pyjson.NewObject("pair", changed, "pairs", c.userDevices()))
	return nil
}

// mobileMerge merges the person's devices into one (Settings → Mobile and
// the resources graph): {ids: [pair ids]} or {like: pair id} (every active
// device of the same type), dry_run previews.  The most recently used
// device stays signed in; the others are revoked.
func (c *reqCtx) mobileMerge(body *pyjson.Object) error {
	if c.mobileSession != nil {
		return apiErr(403, "A paired phone cannot manage pairing codes.", "MOBILE_SCOPE")
	}
	var ids []string
	if list, ok := body.Value("ids").([]any); ok {
		for _, v := range list {
			ids = append(ids, pyjson.Str(v))
		}
	}
	like := pytext.Strip(strOrEmptyAny(body.Value("like")))
	dryRun := pyjson.Truthy(body.Value("dry_run"))
	plan, err := c.app.Mobile.MergeDevices(c.actor(), c.app.Auth() == nil, ids, like, dryRun)
	if err != nil {
		return mobileErr(err)
	}
	if !dryRun {
		if revoked, ok := plan.Value("revoke").([]any); ok {
			for _, r := range revoked {
				if err := c.auditPair("mobile.pair.merge", r.(*pyjson.Object)); err != nil {
					return err
				}
			}
		}
	}
	plan.Set("pairs", c.userDevices())
	c.ok(plan)
	return nil
}

// mobileStale lists (dry_run) or revokes the person's devices unseen for 30
// days.  Nothing is revoked without this call.
func (c *reqCtx) mobileStale(body *pyjson.Object) error {
	if c.mobileSession != nil {
		return apiErr(403, "A paired phone cannot manage pairing codes.", "MOBILE_SCOPE")
	}
	dryRun := pyjson.Truthy(body.Value("dry_run"))
	stale := c.app.Mobile.StaleDevices(c.actor(), c.app.Auth() == nil, dryRun)
	if !dryRun {
		for _, r := range stale {
			if err := c.auditPair("mobile.pair.revoke_stale", r.(*pyjson.Object)); err != nil {
				return err
			}
		}
	}
	c.ok(pyjson.NewObject("stale", stale, "dry_run", dryRun, "pairs", c.userDevices()))
	return nil
}

// auditPair writes a device change to the org log.
func (c *reqCtx) auditPair(action string, pair *pyjson.Object) error {
	actorID, err := c.app.Org.UserIDFor(c.ctx, c.actor())
	if err != nil {
		return err
	}
	return c.app.Org.Log(c.ctx, actorID, action, "", pyjson.NewObject("pair", pair.Value("id"),
		"permission", pair.Value("permission")))
}

// mobileDelete is DELETE /api/mobile/session.
func (c *reqCtx) mobileDelete() error {
	removed := c.app.Mobile.RevokeSession(c.mobileToken())
	parts := []string{"ark_mobile=", "Path=" + c.externalPrefix(), "HttpOnly", "SameSite=Lax", "Max-Age=0"}
	if c.secure() {
		parts = append(parts, "Secure")
	}
	c.sendJSON(200, pyjson.NewObject("ok", true, "logged_out", removed), headerList{{"Set-Cookie", strings.Join(parts, "; ")}})
	return nil
}

type apkInfo struct{ file, title string }

// apkByPath is ANDROID_APKS by download path.  The WebView app's old path
// (no longer built) serves the native app, so old links and QR codes still
// install ARK Studio.
var apkByPath = map[string]apkInfo{
	"/download/ARK-Studio-android.apk": {"ARK-Studio-android.apk", "ARK Studio (native)"},
	"/download/ark.apk":                {"ARK-Studio-android.apk", "ARK Studio (native)"},
	"/download/ARK-Studio-webapp.apk":  {"ARK-Studio-android.apk", "ARK Studio (native)"},
}

// sendAPK answers the old download paths (do_GET's ANDROID_APKS branch).
// Go-only: a 302 to the APK asset of the latest GitHub release, or to the
// release page when it cannot be resolved.  The server never serves an APK
// itself.
func (c *reqCtx) sendAPK(apk apkInfo) error {
	url, _, _ := c.app.appRelease.resolve(c.ctx).url("native")
	c.redirect(url, 302, nil)
	return nil
}

// remoteInfo is App.remote_info.
func (c *reqCtx) remoteInfo() error {
	p, err := c.require("read")
	if err != nil {
		return err
	}
	header := c.header("Host")
	host, port := "127.0.0.1", 8890
	if header != "" {
		if h := urlHostname(header); h != "" {
			host = h
		}
		if n, ok, valid := urlPort(header); valid && ok && n != 0 {
			port = n
		}
	}
	urls := []string{}
	seen := map[string]bool{}
	if name, err := os.Hostname(); err == nil {
		if ips, err := net.DefaultResolver.LookupIP(c.ctx, "ip4", name); err == nil {
			for _, ip := range ips {
				s := ip.String()
				if s != "" && !strings.HasPrefix(s, "127.") && !seen[s] {
					seen[s] = true
					urls = append(urls, "http://"+s+":"+strconv.Itoa(port)+"/")
				}
			}
		}
	}
	roots := []any{}
	for _, r := range c.app.mediaRoots() {
		roots = append(roots, r)
	}
	requestURL := ""
	if header != "" {
		requestURL = "http://" + header + "/"
	}
	c.ok(pyjson.NewObject("project", p.Name(), "path", p.Path, "host", host, "port", int64(port),
		"urls", stringsToAny(urls), "media_roots", roots, "request_url", requestURL))
	return nil
}
