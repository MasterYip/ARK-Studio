// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

package server

// Go only (T-0765 / P2-2): Revocable anonymous read-only public project/roadmap
// share links and default-off optional Quest claim view.
//
//   GET  /api/project/public-shares               list share links (manage_project)
//   POST /api/project/public-shares               create revocable link (manage_project)
//   POST /api/project/public-shares/{id}/revoke   immediately revoke link (manage_project)
//   GET  /share/{token}                           anonymous standalone read-only HTML shell
//   GET  /api/public/share/{token}                anonymous whitelisted & scrubbed JSON payload

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/oauth"
	"arkstudio/go/internal/project"
	"arkstudio/go/internal/publicshare"
)

const (
	publicSharesManagePath = "/api/project/public-shares"
	publicSharePagePrefix  = "/share/"
	publicShareAPIPrefix   = "/api/public/share/"
)

var (
	rePublicShareRevoke = regexp.MustCompile(`\A/api/project/public-shares/(psh_[0-9a-f]{1,32})/revoke\z`)
	rePublicSharePage   = regexp.MustCompile(`\A/share/(arks_[A-Za-z0-9_-]{8,96})\z`)
	rePublicShareAPI    = regexp.MustCompile(`\A/api/public/share/(arks_[A-Za-z0-9_-]{8,96})\z`)

	// publicShareAssets are the minimal static assets required by /share/{token}
	// when Auth() != nil so anonymous viewers never hit a 302 redirect to /login.
	publicShareAssets = set(
		"/css/pm-wave3.css",
		"/js/public-share-app.js",
		"/js/public-share-model.js",
		"/js/graph-roadmap-model.js",
		"/js/timeline-lanes-model.js",
		"/favicon.svg",
	)
)

var publicShareRoutesGoOnly = []PortedRoute{
	{"goonly:exact:" + publicSharesManagePath, "GET,HEAD,POST"},
	{"goonly:regex:^/api/project/public-shares/([^/]+)/revoke$", "POST"},
	{"goonly:regex:^/share/([^/]+)$", "GET,HEAD"},
	{"goonly:regex:^/api/public/share/([^/]+)$", "GET,HEAD"},
}

func init() { GoOnlyRoutes = append(GoOnlyRoutes, publicShareRoutesGoOnly...) }

type publicShareRuntimeState struct {
	once         sync.Once
	store        *publicshare.Store
	openErr      error
	limiter      *oauth.Limiter
	mediaLimiter *oauth.Limiter
}

func (a *App) publicShareStore() (*publicshare.Store, error) {
	a.shareState.once.Do(func() {
		a.shareState.limiter = oauth.NewLimiter(90, time.Minute, 16)
		a.shareState.mediaLimiter = oauth.NewLimiter(240, time.Minute, 48)
		a.shareState.store, a.shareState.openErr = publicshare.Open(filepath.Join(a.Root, ".public-shares.sqlite3"))
	})
	return a.shareState.store, a.shareState.openErr
}

func (a *App) closePublicShares() {
	if a.shareState.store != nil {
		_ = a.shareState.store.Close()
	}
}

func isPublicShareReadPath(path string) bool {
	return strings.HasPrefix(path, publicSharePagePrefix) || strings.HasPrefix(path, publicShareAPIPrefix)
}

func (c *reqCtx) publicSharesListGet() error {
	p, err := c.requireSessionManage()
	if err != nil {
		return err
	}
	st, err := c.app.publicShareStore()
	if err != nil {
		return err
	}
	list, err := st.ListByProject(c.ctx, p.ID())
	if err != nil {
		return err
	}
	items := make([]any, 0, len(list))
	for _, l := range list {
		items = append(items, shareLinkToPy(l))
	}
	c.ok(pyjson.NewObject(
		"project_id", p.ID(),
		"share_base_url", c.requestOrigin()+publicSharePagePrefix,
		"shares", items,
	))
	return nil
}

func (c *reqCtx) publicSharesCreatePost() error {
	p, err := c.requireSessionManage()
	if err != nil {
		return err
	}
	st, err := c.app.publicShareStore()
	if err != nil {
		return err
	}
	includeRoadmap := true
	if v, ok := c.body.Get("include_roadmap"); ok {
		includeRoadmap = pyjson.Truthy(v)
	}
	includePublicUnits := true
	if v, ok := c.body.Get("include_public_units"); ok {
		includePublicUnits = pyjson.Truthy(v)
	}
	// Default-off posture: Quest mode is ALWAYS false unless explicitly opted in.
	questEnabled := false
	if v, ok := c.body.Get("quest_enabled"); ok {
		questEnabled = pyjson.Truthy(v)
	}
	expiresAt, err := resolveShareExpiry(c.body)
	if err != nil {
		return apiErr(400, err.Error(), "INVALID_SHARE")
	}
	link, rawTok, err := st.Create(c.ctx, publicshare.CreateOptions{
		ProjectID:          p.ID(),
		Scope:              publicshare.ScopeProject,
		Label:              strOrEmpty(c.body.Value("label")),
		IncludeRoadmap:     includeRoadmap,
		IncludePublicUnits: includePublicUnits,
		QuestEnabled:       questEnabled,
		ExpiresAt:          expiresAt,
		CreatedBy:          c.actor(),
	})
	if err != nil {
		return apiErr(400, err.Error(), "INVALID_SHARE")
	}
	origin := c.requestOrigin()
	c.ok(pyjson.NewObject(
		"share", shareLinkToPy(link),
		"token", rawTok,
		"share_url", origin+publicSharePagePrefix+rawTok,
		"api_url", origin+publicShareAPIPrefix+rawTok,
	))
	return nil
}

func (c *reqCtx) publicSharesRevokePost(m []string) error {
	p, err := c.requireSessionManage()
	if err != nil {
		return err
	}
	st, err := c.app.publicShareStore()
	if err != nil {
		return err
	}
	if err := st.Revoke(c.ctx, p.ID(), m[1]); err != nil {
		if errors.Is(err, publicshare.ErrShareNotFound) {
			return apiErr(404, "Public share link not found", "SHARE_NOT_FOUND")
		}
		return err
	}
	c.ok(pyjson.NewObject("revoked", true, "id", m[1]))
	return nil
}

func shareLinkToPy(l publicshare.ShareLink) *pyjson.Object {
	scope := l.Scope
	if scope == "" {
		scope = publicshare.ScopeProject
	}
	return pyjson.NewObject(
		"id", l.ID,
		"project_id", l.ProjectID,
		"scope", scope,
		"unit_uid", l.UnitUID,
		"token_hint", l.TokenHint,
		"label", l.Label,
		"include_roadmap", l.IncludeRoadmap,
		"include_public_units", l.IncludePublicUnits,
		"quest_enabled", l.QuestEnabled,
		"include_attachments", l.IncludeAttachments,
		"include_comments", l.IncludeComments,
		"scrub_sensitive", l.ScrubSensitive,
		"expires_at", l.ExpiresAt,
		"revoked_at", l.RevokedAt,
		"created_by", l.CreatedBy,
		"created_at", l.CreatedAt,
		"last_accessed_at", l.LastAccessedAt,
		"access_count", l.AccessCount,
	)
}

// handlePublicShareGet serves anonymous read-only /share/{token}, /api/public/share/{token},
// and /api/public/share/{token}/media/{media_id}.
func (c *reqCtx) handlePublicShareGet() (bool, error) {
	if m := rePublicSharePage.FindStringSubmatch(c.path); m != nil {
		return true, c.servePublicSharePage(m[1])
	}
	if strings.HasPrefix(c.path, publicSharePagePrefix) {
		c.writePublicShareErrorHTML(http.StatusNotFound, "Share Link Not Found", "This public share link is invalid or unavailable.")
		return true, nil
	}
	if m := rePublicShareMedia.FindStringSubmatch(c.path); m != nil {
		return true, c.servePublicShareMedia(m[1], m[2])
	}
	if m := rePublicShareAPI.FindStringSubmatch(c.path); m != nil {
		return true, c.servePublicShareAPI(m[1])
	}
	if strings.HasPrefix(c.path, publicShareAPIPrefix) {
		c.writePublicJSON(http.StatusNotFound, map[string]any{"ok": false, "error": map[string]any{"status": 404, "code": "SHARE_NOT_FOUND", "message": "Public share link not found"}})
		return true, nil
	}
	return false, nil
}

func (c *reqCtx) writePublicHeaders() {
	c.w.Header().Set("Cache-Control", "no-store")
	c.w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	c.w.Header().Set("Referrer-Policy", "no-referrer")
	c.w.Header().Set("X-Content-Type-Options", "nosniff")
}

func (c *reqCtx) writePublicJSON(status int, v any) {
	c.writePublicHeaders()
	c.w.Header().Set("Content-Type", "application/json")
	c.w.WriteHeader(status)
	_ = json.NewEncoder(c.w).Encode(v)
}

func (c *reqCtx) writePublicShareErrorHTML(status int, title, msg string) {
	c.writePublicHeaders()
	c.w.Header().Set("Content-Type", "text/html; charset=utf-8")
	c.w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; frame-ancestors 'none'")
	c.w.WriteHeader(status)
	_, _ = fmt.Fprintf(c.w, `<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><meta name="robots" content="noindex,nofollow"><title>%s — ARK Studio</title><style>body{margin:0;min-height:100vh;display:grid;place-items:center;background:#0e1116;color:#e6edf3;font-family:system-ui,sans-serif;padding:24px}.box{max-width:440px;background:#161b22;border:1px solid #30363d;border-radius:12px;padding:24px;text-align:center}h1{font-size:18px;margin:0 0 8px}p{font-size:13px;color:#8b949e;margin:0}</style></head><body><div class="box"><h1>%s</h1><p>%s</p></div></body></html>`,
		htmlEscape(title), htmlEscape(title), htmlEscape(msg))
}

func (c *reqCtx) servePublicSharePage(token string) error {
	st, err := c.app.publicShareStore()
	if err != nil {
		return err
	}
	if !c.app.shareState.limiter.Allow("share-page:" + c.clientIP()) {
		c.writePublicShareErrorHTML(http.StatusTooManyRequests, "Rate Limited", "Too many requests. Please try again in a minute.")
		return nil
	}
	link, err := st.Lookup(c.ctx, token, false)
	if err != nil {
		switch {
		case errors.Is(err, publicshare.ErrShareRevoked):
			c.writePublicShareErrorHTML(http.StatusForbidden, "Share Link Revoked", "This public share link has been revoked by the project owner.")
		case errors.Is(err, publicshare.ErrShareExpired):
			c.writePublicShareErrorHTML(http.StatusForbidden, "Share Link Expired", "This public share link has expired.")
		default:
			c.writePublicShareErrorHTML(http.StatusNotFound, "Share Link Not Found", "This public roadmap share link does not exist.")
		}
		return nil
	}

	c.writePublicHeaders()
	c.w.Header().Set("Content-Type", "text/html; charset=utf-8")
	c.w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; media-src 'self'; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'")
	c.w.WriteHeader(http.StatusOK)
	_, _ = fmt.Fprintf(c.w, `<!doctype html>
<html lang="en" data-theme="dark">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<meta name="robots" content="noindex,nofollow">
<meta name="ark-share-token" content="%s">
<link rel="icon" type="image/svg+xml" href="/favicon.svg">
<link rel="stylesheet" href="/css/pm-wave3.css">
<title>%s — ARK Public Share</title>
</head>
<body class="pub-share-body">
<div id="pub-share-root" class="pub-share-shell"><div class="pub-share-loading">Loading read-only view…</div></div>
<script type="module" src="/js/public-share-app.js"></script>
</body>
</html>`, htmlEscape(token), htmlEscape(c.scrubPublicShareTitle(link)))
	return nil
}

func (c *reqCtx) servePublicShareAPI(token string) error {
	st, err := c.app.publicShareStore()
	if err != nil {
		return err
	}
	if !c.app.shareState.limiter.Allow("share-api:" + c.clientIP()) {
		c.w.Header().Set("Retry-After", "60")
		c.writePublicJSON(http.StatusTooManyRequests, map[string]any{"ok": false, "error": map[string]any{"status": 429, "code": "RATE_LIMITED", "message": "Rate limit exceeded"}})
		return nil
	}
	link, err := st.Lookup(c.ctx, token, !c.app.Cfg.ReadOnly)
	if err != nil {
		switch {
		case errors.Is(err, publicshare.ErrShareRevoked):
			c.writePublicJSON(http.StatusForbidden, map[string]any{"ok": false, "error": map[string]any{"status": 403, "code": "SHARE_REVOKED", "message": err.Error()}})
		case errors.Is(err, publicshare.ErrShareExpired):
			c.writePublicJSON(http.StatusForbidden, map[string]any{"ok": false, "error": map[string]any{"status": 403, "code": "SHARE_EXPIRED", "message": err.Error()}})
		default:
			c.writePublicJSON(http.StatusNotFound, map[string]any{"ok": false, "error": map[string]any{"status": 404, "code": "SHARE_NOT_FOUND", "message": err.Error()}})
		}
		return nil
	}
	p, err := c.projectByID(link.ProjectID)
	if err != nil || p == nil {
		c.writePublicJSON(http.StatusNotFound, map[string]any{"ok": false, "error": map[string]any{"status": 404, "code": "PROJECT_NOT_FOUND", "message": "Shared project unavailable"}})
		return nil
	}

	if link.Scope == publicshare.ScopeUnit {
		return c.servePublicUnitShareAPI(p, link, token)
	}

	payload, raw, err := c.buildPublicSharePayload(p, link)
	if err != nil {
		c.writePublicJSON(http.StatusInternalServerError, map[string]any{"ok": false, "error": map[string]any{"status": 500, "code": "SHARE_SANITIZE_FAILED", "message": "Public projection failed safety verification"}})
		return nil
	}
	_ = payload
	c.writePublicHeaders()
	c.w.Header().Set("Content-Type", "application/json")
	c.w.WriteHeader(http.StatusOK)
	_, _ = c.w.Write(raw)
	return nil
}

func (c *reqCtx) buildPublicSharePayload(p *project.Project, link publicshare.ShareLink) (publicshare.PublicSharePayload, []byte, error) {
	extraSecrets := c.app.assistantExtraSecrets()
	extraForbidden := []string{filepath.Clean(p.Path), filepath.Clean(c.app.Root)}
	if hn, err := os.Hostname(); err == nil && len(strings.TrimSpace(hn)) >= 4 {
		extraForbidden = append(extraForbidden, strings.TrimSpace(hn))
	}
	scrub := func(s string) string {
		clean, _ := publicshare.ScrubText(s, extraSecrets, extraForbidden)
		return clean
	}

	snap := p.Store.Manifest.Snapshot()
	out := publicshare.PublicSharePayload{
		Scope:        publicshare.ScopeProject,
		ShareLabel:   scrub(link.Label),
		ReadOnly:     true,
		ExpiresAt:    link.ExpiresAt,
		QuestEnabled: link.QuestEnabled,
		Project: publicshare.PublicProject{
			Name:        scrub(pyjson.Str(snap.Value("name"))),
			Description: scrub(pyjson.Str(snap.Value("description"))),
			UpdatedAt:   pyjson.Str(snap.Value("updated")),
			QuestMode:   link.QuestEnabled,
		},
		Units: []publicshare.PublicUnit{},
	}

	// Strictly whitelisted Roadmap projection (NO owner, NO assignee, NO comments, NO sessions).
	if link.IncludeRoadmap {
		if rmObj, err := p.Store.Roadmap(c.ctx); err == nil && rmObj != nil {
			if doc, ok := rmObj.Value("roadmap").(*pyjson.Object); ok && doc != nil {
				rev, _ := rmObj.Value("revision").(int64)
				pubRM := &publicshare.PublicRoadmap{
					Revision:  rev,
					UpdatedAt: pyjson.Str(rmObj.Value("updated_at")),
					Goal:      scrub(pyjson.Str(doc.Value("goal"))),
					Lanes:     []publicshare.PublicLane{},
					Points:    []publicshare.PublicPoint{},
				}
				if lanes, ok := doc.Value("lanes").([]any); ok {
					for _, rawLane := range lanes {
						lo, ok := rawLane.(*pyjson.Object)
						if !ok || lo == nil {
							continue
						}
						pubRM.Lanes = append(pubRM.Lanes, publicshare.PublicLane{
							ID:       pyjson.Str(lo.Value("id")),
							Name:     scrub(pyjson.Str(lo.Value("name"))),
							Question: scrub(pyjson.Str(lo.Value("question"))),
							Now:      scrub(pyjson.Str(lo.Value("now"))),
							Next:     scrub(pyjson.Str(lo.Value("next"))),
						})
					}
				}
				if pts, ok := doc.Value("points").([]any); ok {
					for _, rawPt := range pts {
						po, ok := rawPt.(*pyjson.Object)
						if !ok || po == nil {
							continue
						}
						pt := publicshare.PublicPoint{
							ID:     pyjson.Str(po.Value("id")),
							Lane:   pyjson.Str(po.Value("lane")),
							Branch: scrub(pyjson.Str(po.Value("branch"))),
							Date:   pyjson.Str(po.Value("date")),
							Kind:   pyjson.Str(po.Value("kind")),
							Label:  scrub(pyjson.Str(po.Value("label"))),
							Note:   scrub(pyjson.Str(po.Value("note"))),
							From:   pyAnyToStrings(po.Value("from")),
							Linked: pyAnyToStrings(po.Value("linked")),
						}
						if us, ok := po.Value("units").([]any); ok {
							for _, ru := range us {
								uo, ok := ru.(*pyjson.Object)
								if !ok || uo == nil {
									continue
								}
								pt.Units = append(pt.Units, publicshare.PublicPointUnit{
									UID:   pyjson.Str(uo.Value("uid")),
									Title: scrub(pyjson.Str(uo.Value("title"))),
								})
							}
						}
						pubRM.Points = append(pubRM.Points, pt)
					}
				}
				out.Roadmap = pubRM
			}
		}
	}

	// Strictly whitelisted Public Units & opt-in Quest cards.
	if link.IncludePublicUnits || link.QuestEnabled {
		units, err := p.Store.UnitsWithTags(c.ctx)
		if err != nil {
			return out, nil, err
		}
		for _, u := range units {
			tags := pyAnyToStrings(u.Value("tags"))
			isPublic, isQuest, isRecurring := false, false, false
			for _, t := range tags {
				if publicshare.IsPublicTag(t) {
					isPublic = true
				}
				if publicshare.IsQuestTag(t) {
					isQuest = true
				}
				if publicshare.IsRecurringTag(t) {
					isRecurring = true
				}
			}
			if !isPublic && !isQuest {
				continue
			}
			uid := pyjson.Str(u.Value("uid"))
			title := scrub(pyjson.Str(u.Value("title")))
			body := pyjson.Str(u.Value("body"))
			status := pyjson.Str(u.Value("status"))
			imp := pyjson.Str(u.Value("importance"))
			upd := pyjson.Str(u.Value("updated_at"))
			safeTags := publicshare.FilterPublicTags(tags)
			summary := publicshare.SanitizedSummary(body, 260, extraSecrets, extraForbidden)

			if link.IncludePublicUnits && isPublic {
				out.Units = append(out.Units, publicshare.PublicUnit{
					UID:        uid,
					Type:       pyjson.Str(u.Value("type")),
					Title:      title,
					Status:     status,
					Importance: imp,
					Summary:    summary,
					Tags:       safeTags,
					UpdatedAt:  upd,
				})
			}
			if link.QuestEnabled && isQuest {
				out.Quests = append(out.Quests, publicshare.PublicQuest{
					UID:        uid,
					Title:      title,
					Status:     status,
					Importance: imp,
					Recurring:  isRecurring,
					Summary:    summary,
					Checklist:  publicshare.ExtractChecklist(body, extraSecrets, extraForbidden),
					Tags:       safeTags,
					ClaimHint:  "/claim " + uid,
					UpdatedAt:  upd,
				})
			}
		}
		sort.SliceStable(out.Units, func(i, j int) bool { return out.Units[i].UID < out.Units[j].UID })
		sort.SliceStable(out.Quests, func(i, j int) bool { return out.Quests[i].UID < out.Quests[j].UID })
	}

	raw, err := json.Marshal(out)
	if err != nil {
		return out, nil, err
	}
	// Fail-closed Gate 3 zero-hit leak verification before returning any byte.
	if hits := publicshare.ScanLeaks(string(raw), extraForbidden); len(hits) > 0 {
		return out, nil, fmt.Errorf("public share leak scan failed: %s", strings.Join(hits, ", "))
	}
	return out, raw, nil
}

// pyAnyToStrings accepts both decoded JSON arrays ([]any) and hydrated unit
// tag lists ([]string, store/hydrate.go serialize), trimming empty entries.
func pyAnyToStrings(v any) []string {
	var xs []any
	switch vv := v.(type) {
	case []any:
		xs = vv
	case []string:
		xs = make([]any, len(vv))
		for i, s := range vv {
			xs[i] = s
		}
	default:
		return nil
	}
	out := make([]string, 0, len(xs))
	for _, x := range xs {
		if s := strings.TrimSpace(pyjson.Str(x)); s != "" {
			out = append(out, s)
		}
	}
	return out
}
