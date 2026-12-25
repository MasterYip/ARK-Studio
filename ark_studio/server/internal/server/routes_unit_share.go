// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

package server

// Go only (T-0958 / D-0798 Option A): Single-unit revocable anonymous read-only
// public share links and strictly unit-scoped anonymous media proxy.
//
//   GET  /api/units/{uid}/public-shares               list share links for unit (manage_project)
//   POST /api/units/{uid}/public-shares               create unit share link (manage_project)
//   POST /api/units/{uid}/public-shares/{id}/revoke   immediately revoke unit link (manage_project)
//   GET  /api/public/share/{token}/media/{media_id}   anonymous unit-scoped media proxy

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/platform/clock"
	"arkstudio/go/internal/project"
	"arkstudio/go/internal/publicshare"
)

var (
	reUnitPublicShares      = regexp.MustCompile(`\A/api/units/([^/]+)/public-shares\z`)
	reUnitPublicShareRevoke = regexp.MustCompile(`\A/api/units/([^/]+)/public-shares/(psh_[0-9a-f]{1,32})/revoke\z`)
	rePublicShareMedia      = regexp.MustCompile(`\A/api/public/share/(arks_[A-Za-z0-9_-]{8,96})/media/(\d+)\z`)
)

var unitShareRoutesGoOnly = []PortedRoute{
	{`goonly:regex:^/api/units/([^/]+)/public-shares$`, "GET,HEAD,POST"},
	{`goonly:regex:^/api/units/([^/]+)/public-shares/([^/]+)/revoke$`, "POST"},
	{`goonly:regex:^/api/public/share/([^/]+)/media/(\d+)$`, "GET,HEAD"},
}

func init() { GoOnlyRoutes = append(GoOnlyRoutes, unitShareRoutesGoOnly...) }

func isUnitPublicSharePath(p string) bool {
	return reUnitPublicShares.MatchString(p) || reUnitPublicShareRevoke.MatchString(p)
}

func (c *reqCtx) writePublicMethodNotAllowed() {
	c.w.Header().Set("Allow", "GET, HEAD")
	c.writePublicJSON(http.StatusMethodNotAllowed, map[string]any{
		"ok": false,
		"error": map[string]any{
			"status":  http.StatusMethodNotAllowed,
			"code":    "METHOD_NOT_ALLOWED",
			"message": "Public share endpoints are read-only",
		},
	})
}

func pyFloat64(v any) (float64, bool) {
	switch n := v.(type) {
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case float64:
		if math.IsNaN(n) || math.IsInf(n, 0) {
			return 0, false
		}
		return n, true
	case string:
		s := strings.TrimSpace(n)
		if s == "" {
			return 0, false
		}
		f, err := strconv.ParseFloat(s, 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return 0, false
		}
		return f, true
	default:
		return 0, false
	}
}

func pyInt64(v any) int64 {
	switch n := v.(type) {
	case int:
		return int64(n)
	case int64:
		return n
	case float64:
		return int64(n)
	case string:
		i, _ := strconv.ParseInt(strings.TrimSpace(n), 10, 64)
		return i
	default:
		return 0
	}
}

// resolveShareExpiry parses optional expires_at (RFC3339), expires_in_days, or expires_in_hours.
func resolveShareExpiry(body *pyjson.Object) (string, error) {
	if body == nil {
		return "", nil
	}
	if exp := strings.TrimSpace(strOrEmpty(body.Value("expires_at"))); exp != "" {
		if _, err := time.Parse(time.RFC3339, exp); err != nil {
			return "", errors.New("expires_at must be RFC3339 timestamp")
		}
		return exp, nil
	}
	if raw, ok := body.Get("expires_in_hours"); ok && raw != nil && strOrEmpty(raw) != "" {
		hours, ok := pyFloat64(raw)
		if !ok || hours < 0 || hours > 876000 {
			return "", errors.New("expires_in_hours must be a non-negative number")
		}
		if hours > 0 {
			dur := time.Duration(math.Round(hours * float64(time.Hour)))
			return clock.Now().UTC().Add(dur).Format(time.RFC3339), nil
		}
		return "", nil
	}
	if raw, ok := body.Get("expires_in_days"); ok && raw != nil && strOrEmpty(raw) != "" {
		days, ok := pyFloat64(raw)
		if !ok || days < 0 || days > 36500 {
			return "", errors.New("expires_in_days must be a non-negative number")
		}
		if days > 0 {
			dur := time.Duration(math.Round(days * 24 * float64(time.Hour)))
			return clock.Now().UTC().Add(dur).Format(time.RFC3339), nil
		}
	}
	return "", nil
}

func (c *reqCtx) unitSharesListGet(m []string) error {
	p, err := c.requireManage()
	if err != nil {
		return err
	}
	unit, err := p.Store.GetUnit(c.ctx, m[1])
	if err != nil {
		return err
	}
	unitUID := pyjson.Str(unit.Value("uid"))
	st, err := c.app.publicShareStore()
	if err != nil {
		return err
	}
	list, err := st.ListByUnit(c.ctx, p.ID(), unitUID)
	if err != nil {
		return err
	}
	items := make([]any, 0, len(list))
	for _, l := range list {
		items = append(items, shareLinkToPy(l))
	}
	c.ok(pyjson.NewObject(
		"project_id", p.ID(),
		"unit_uid", unitUID,
		"share_base_url", c.requestOrigin()+publicSharePagePrefix,
		"shares", items,
	))
	return nil
}

func (c *reqCtx) unitSharesCreatePost(m []string) error {
	p, err := c.requireManage()
	if err != nil {
		return err
	}
	unit, err := p.Store.GetUnit(c.ctx, m[1])
	if err != nil {
		return err
	}
	if pyjson.Truthy(unit.Value("archived")) {
		return apiErr(404, "Unit not found", "UNIT_NOT_FOUND")
	}
	unitUID := pyjson.Str(unit.Value("uid"))
	st, err := c.app.publicShareStore()
	if err != nil {
		return err
	}
	expiresAt, err := resolveShareExpiry(c.body)
	if err != nil {
		return apiErr(400, err.Error(), "INVALID_SHARE")
	}
	// D-0798 Option A defaults: include_attachments=true, include_comments=false, scrub_sensitive=true.
	includeAttachments := true
	if v, ok := c.body.Get("include_attachments"); ok && v != nil {
		includeAttachments = pyjson.Truthy(v)
	}
	includeComments := false
	if v, ok := c.body.Get("include_comments"); ok && v != nil {
		includeComments = pyjson.Truthy(v)
	}
	scrubSensitive := true
	if v, ok := c.body.Get("scrub_sensitive"); ok && v != nil {
		scrubSensitive = pyjson.Truthy(v)
	}
	label := strings.TrimSpace(strOrEmpty(c.body.Value("label")))
	if label == "" {
		label = strings.TrimSpace(pyjson.Str(unit.Value("title")))
		if r := []rune(label); len(r) > 120 {
			label = string(r[:120])
		}
	}
	if label == "" {
		label = unitUID
	}
	link, rawTok, err := st.Create(c.ctx, publicshare.CreateOptions{
		ProjectID:          p.ID(),
		Scope:              publicshare.ScopeUnit,
		UnitUID:            unitUID,
		Label:              label,
		IncludeAttachments: &includeAttachments,
		IncludeComments:    &includeComments,
		ScrubSensitive:     &scrubSensitive,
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

func (c *reqCtx) unitSharesRevokePost(m []string) error {
	p, err := c.requireManage()
	if err != nil {
		return err
	}
	unit, err := p.Store.GetUnit(c.ctx, m[1])
	if err != nil {
		return err
	}
	unitUID := pyjson.Str(unit.Value("uid"))
	st, err := c.app.publicShareStore()
	if err != nil {
		return err
	}
	if err := st.RevokeForUnit(c.ctx, p.ID(), unitUID, m[2]); err != nil {
		if errors.Is(err, publicshare.ErrShareNotFound) {
			return apiErr(404, "Public share link not found", "SHARE_NOT_FOUND")
		}
		return err
	}
	c.ok(pyjson.NewObject("revoked", true, "id", m[2], "unit_uid", unitUID))
	return nil
}

func (c *reqCtx) shareForbiddenLiterals(p *project.Project) []string {
	extraForbidden := []string{filepath.Clean(p.Path), filepath.Clean(c.app.Root)}
	if hn, err := os.Hostname(); err == nil && len(strings.TrimSpace(hn)) >= 4 {
		extraForbidden = append(extraForbidden, strings.TrimSpace(hn))
	}
	return extraForbidden
}

func mediaBaseFilename(rawURL string) string {
	clean, _, _ := strings.Cut(strings.TrimSpace(rawURL), "?")
	clean, _, _ = strings.Cut(clean, "#")
	clean = strings.ReplaceAll(clean, `\`, "/")
	base := path.Base(clean)
	if base == "" || base == "." || base == "/" {
		return "attachment"
	}
	return base
}

func (c *reqCtx) servePublicUnitShareAPI(p *project.Project, link publicshare.ShareLink, token string) error {
	unit, err := p.Store.GetUnit(c.ctx, link.UnitUID)
	if err != nil || unit == nil || pyjson.Truthy(unit.Value("archived")) {
		c.writePublicJSON(http.StatusNotFound, map[string]any{
			"ok":    false,
			"error": map[string]any{"status": 404, "code": "UNIT_NOT_FOUND", "message": "Shared unit unavailable"},
		})
		return nil
	}

	extraSecrets := c.app.assistantExtraSecrets()
	extraForbidden := c.shareForbiddenLiterals(p)
	scrub := func(s string) string {
		if !link.ScrubSensitive {
			return s
		}
		clean, _ := publicshare.ScrubText(s, extraSecrets, extraForbidden)
		return clean
	}

	allowedMediaIDs := map[int64]bool{}
	var pubMedia []publicshare.PublicUnitMedia
	if rawMedia, ok := unit.Value("media").([]any); ok {
		for _, item := range rawMedia {
			mo, ok := item.(*pyjson.Object)
			if !ok || mo == nil {
				continue
			}
			mid := pyInt64(mo.Value("id"))
			if mid <= 0 {
				continue
			}
			allowedMediaIDs[mid] = true
			if !link.IncludeAttachments {
				continue
			}
			rawURL := pyjson.Str(mo.Value("url"))
			fname := mediaBaseFilename(rawURL)
			mime := guessType(fname)
			if link.ScrubSensitive {
				fname = scrub(fname)
			}
			isImg := pyjson.Truthy(mo.Value("is_image")) || strings.HasPrefix(mime, "image/")
			pubMedia = append(pubMedia, publicshare.PublicUnitMedia{
				ID:        mid,
				URL:       publicShareAPIPrefix + token + "/media/" + strconv.FormatInt(mid, 10),
				Filename:  fname,
				Mime:      mime,
				Kind:      pyjson.Str(mo.Value("kind")),
				Caption:   scrub(pyjson.Str(mo.Value("caption"))),
				IsImage:   isImg,
				CreatedAt: pyjson.Str(mo.Value("created_at")),
			})
		}
	}

	rawBody := pyjson.Str(unit.Value("body"))
	rewrittenBody := publicshare.RewriteUnitBodyMediaURLs(rawBody, token, allowedMediaIDs, link.IncludeAttachments)
	body := scrub(rewrittenBody)
	tags := publicshare.FilterUnitShareTags(pyAnyToStrings(unit.Value("tags")), link.ScrubSensitive, extraSecrets, extraForbidden)

	var pubComments []publicshare.PublicUnitComment
	if link.IncludeComments {
		if rawComments, ok := unit.Value("comments").([]any); ok {
			for _, item := range rawComments {
				co, ok := item.(*pyjson.Object)
				if !ok || co == nil {
					continue
				}
				author := strings.TrimSpace(scrub(pyjson.Str(co.Value("author"))))
				if author == "" {
					author = "Anonymous"
				}
				pubComments = append(pubComments, publicshare.PublicUnitComment{
					Author:    author,
					CreatedAt: pyjson.Str(co.Value("created_at")),
					Body:      scrub(pyjson.Str(co.Value("body"))),
				})
			}
		}
	}

	snap := p.Store.Manifest.Snapshot()
	payload := publicshare.PublicUnitSharePayload{
		Scope:              publicshare.ScopeUnit,
		ShareLabel:         scrub(link.Label),
		ReadOnly:           true,
		ProjectName:        scrub(pyjson.Str(snap.Value("name"))),
		ExpiresAt:          link.ExpiresAt,
		IncludeAttachments: link.IncludeAttachments,
		IncludeComments:    link.IncludeComments,
		ScrubSensitive:     link.ScrubSensitive,
		Unit: publicshare.PublicUnitDetail{
			UID:        pyjson.Str(unit.Value("uid")),
			Type:       pyjson.Str(unit.Value("type")),
			Title:      scrub(pyjson.Str(unit.Value("title"))),
			Status:     pyjson.Str(unit.Value("status")),
			Importance: pyjson.Str(unit.Value("importance")),
			Tags:       tags,
			Body:       body,
			CreatedAt:  pyjson.Str(unit.Value("created_at")),
			UpdatedAt:  pyjson.Str(unit.Value("updated_at")),
			Media:      pubMedia,
			Comments:   pubComments,
		},
	}

	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	if link.ScrubSensitive {
		if hits := publicshare.ScanLeaks(string(raw), extraForbidden); len(hits) > 0 {
			c.writePublicJSON(http.StatusInternalServerError, map[string]any{
				"ok":    false,
				"error": map[string]any{"status": 500, "code": "SHARE_SANITIZE_FAILED", "message": "Public projection failed safety verification"},
			})
			return nil
		}
	}

	c.writePublicHeaders()
	c.w.Header().Set("Content-Type", "application/json")
	c.w.WriteHeader(http.StatusOK)
	_, _ = c.w.Write(raw)
	return nil
}

func (c *reqCtx) servePublicShareMedia(token, mediaIDText string) error {
	st, err := c.app.publicShareStore()
	if err != nil {
		return err
	}
	if !c.app.shareState.mediaLimiter.Allow("share-media:" + c.clientIP()) {
		c.w.Header().Set("Retry-After", "60")
		c.writePublicJSON(http.StatusTooManyRequests, map[string]any{
			"ok":    false,
			"error": map[string]any{"status": 429, "code": "RATE_LIMITED", "message": "Rate limit exceeded"},
		})
		return nil
	}
	link, err := st.Lookup(c.ctx, token, false)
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
	if link.Scope != publicshare.ScopeUnit || strings.TrimSpace(link.UnitUID) == "" {
		c.writePublicJSON(http.StatusNotFound, map[string]any{"ok": false, "error": map[string]any{"status": 404, "code": "MEDIA_NOT_FOUND", "message": "Media not found"}})
		return nil
	}
	if !link.IncludeAttachments {
		c.writePublicJSON(http.StatusForbidden, map[string]any{"ok": false, "error": map[string]any{"status": 403, "code": "ATTACHMENTS_DISABLED", "message": "Attachments are disabled for this share link"}})
		return nil
	}
	p, err := c.projectByID(link.ProjectID)
	if err != nil || p == nil {
		c.writePublicJSON(http.StatusNotFound, map[string]any{"ok": false, "error": map[string]any{"status": 404, "code": "PROJECT_NOT_FOUND", "message": "Shared project unavailable"}})
		return nil
	}
	unit, err := p.Store.GetUnit(c.ctx, link.UnitUID)
	if err != nil || unit == nil || pyjson.Truthy(unit.Value("archived")) {
		c.writePublicJSON(http.StatusNotFound, map[string]any{"ok": false, "error": map[string]any{"status": 404, "code": "UNIT_NOT_FOUND", "message": "Shared unit unavailable"}})
		return nil
	}
	mediaID, err := strconv.ParseInt(mediaIDText, 10, 64)
	if err != nil || mediaID <= 0 {
		c.writePublicJSON(http.StatusNotFound, map[string]any{"ok": false, "error": map[string]any{"status": 404, "code": "MEDIA_NOT_FOUND", "message": "Media not found"}})
		return nil
	}
	item, ok, err := p.Store.MediaInfo(c.ctx, mediaID)
	if err != nil || !ok || pyjson.Str(item.Value("unit")) != link.UnitUID {
		// Strict unit isolation: cross-unit media IDs MUST return 404, never leak existence or bytes.
		c.writePublicJSON(http.StatusNotFound, map[string]any{"ok": false, "error": map[string]any{"status": 404, "code": "MEDIA_NOT_FOUND", "message": "Media not found"}})
		return nil
	}
	filePath, ctype, err := c.resolveMediaURL(p, pyjson.Str(item.Value("url")))
	if err != nil {
		var ae *ApiError
		if errors.As(err, &ae) && ae.Status == http.StatusFound {
			if safe := publicshare.SafePublicHTTPS(ae.Message); safe != "" {
				c.writePublicHeaders()
				http.Redirect(c.w, c.r, safe, http.StatusFound)
				return nil
			}
		}
		c.writePublicJSON(http.StatusNotFound, map[string]any{"ok": false, "error": map[string]any{"status": 404, "code": "MEDIA_NOT_FOUND", "message": "Media file unavailable"}})
		return nil
	}
	d := c.query.First("download", "")
	return c.sendPublicMediaFile(filePath, ctype, d == "1" || d == "true")
}

// sendPublicMediaFile streams a verified unit-scoped attachment with Range support
// and strict no-store / noindex / sandbox CSP headers.
func (c *reqCtx) sendPublicMediaFile(filePath, ctype string, download bool) error {
	f, err := os.Open(filePath)
	if err != nil {
		c.writePublicJSON(http.StatusNotFound, map[string]any{"ok": false, "error": map[string]any{"status": 404, "code": "MEDIA_NOT_FOUND", "message": "Media file unavailable"}})
		return nil
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() {
		c.writePublicJSON(http.StatusNotFound, map[string]any{"ok": false, "error": map[string]any{"status": 404, "code": "MEDIA_NOT_FOUND", "message": "Media file unavailable"}})
		return nil
	}
	ctype, headers := fileHeaders(filepath.Base(filePath), ctype, download)
	h := c.w.Header()
	securityHeaders(h, headers)
	h.Set("Content-Type", ctype)
	// Enforce public-share privacy headers (overrides any cache defaults; zero modtime avoids 304 across revocations).
	c.writePublicHeaders()
	c.detachFromRequestLimits()
	http.ServeContent(c.w, c.r, filepath.Base(filePath), time.Time{}, f)
	return nil
}

// scrubPublicShareTitle redacts sensitive paths/secrets from HTML <title> when applicable.
func (c *reqCtx) scrubPublicShareTitle(link publicshare.ShareLink) string {
	label := strings.TrimSpace(link.Label)
	if label == "" {
		return "ARK Public Share"
	}
	if link.Scope == publicshare.ScopeUnit && !link.ScrubSensitive {
		return label
	}
	var extraForbidden []string
	if p, err := c.projectByID(link.ProjectID); err == nil && p != nil {
		extraForbidden = c.shareForbiddenLiterals(p)
	}
	clean, _ := publicshare.ScrubText(label, c.app.assistantExtraSecrets(), extraForbidden)
	if strings.TrimSpace(clean) == "" {
		return fmt.Sprintf("ARK Public Share")
	}
	return clean
}
