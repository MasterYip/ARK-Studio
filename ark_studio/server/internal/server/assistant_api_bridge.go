// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// In-process Assistant API bridge & Tier 2 proposal confirmation (T-0582 / D-0384).
//
// Connects the interactive Assistant (ark_api_list, ark_api_call, and shortcut
// tools) directly to App.ServeHTTP using a context-bound clone of the caller's
// live authenticated identity (never forgeable over HTTP). Enforces:
//   - authoritative default-deny routeSafetyTier(method, path)
//   - live T-0571 capabilities, org roles, mobile read_only, Desktop Link, and
//     archived-project guards
//   - secret redaction (secretredact.Text) and response size caps (~20 KB)
//   - Tier 2 confirmation staging in App.Proposals + single-use owner-bound
//     live re-dispatch on POST /api/chat/proposals/{id}/confirm

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"arkstudio/go/internal/assistcfg"
	"arkstudio/go/internal/auth"
	"arkstudio/go/internal/chat"
	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/mobile"
	"arkstudio/go/internal/platform/pyerr"
	"arkstudio/go/internal/project"
	"arkstudio/go/internal/secretredact"
	"arkstudio/go/internal/sessions"
)

const (
	// maxAssistantAPIResponseBytes caps text/JSON payloads returned to the LLM
	// so large graphs or logs never blow up the model context window.
	maxAssistantAPIResponseBytes = 20 * 1024
	// maxAssistantRecorderBytes caps in-memory capture from a single in-process
	// HTTP response before truncation.
	maxAssistantRecorderBytes = 2 * 1024 * 1024
	// maxProposalPreviewChars caps string fields stored in a Tier 2 card preview.
	maxProposalPreviewChars = 400
)

type assistantDispatchCtxKey struct{}

// assistantDispatchState carries the caller's cloned authentication identity
// across an in-process App.ServeHTTP call. Stored exclusively in Go context so
// external HTTP clients can never forge or inject it.
type assistantDispatchState struct {
	session       *auth.Session
	user          string
	token         *personalToken
	mobileSession *mobile.Session
	forcedProject string
	task          *sessions.Session
	localSession  *auth.Session
	actorLabel    string
	trustedLocal  bool
}

// assistantResponseRecorder is a lightweight, bounded http.ResponseWriter used
// for in-process Assistant API dispatch (avoids importing net/http/httptest in
// production server code).
type assistantResponseRecorder struct {
	header   http.Header
	code     int
	body     bytes.Buffer
	overflow bool
}

func newAssistantResponseRecorder() *assistantResponseRecorder {
	return &assistantResponseRecorder{header: make(http.Header), code: http.StatusOK}
}

func (r *assistantResponseRecorder) Header() http.Header { return r.header }

func (r *assistantResponseRecorder) WriteHeader(statusCode int) {
	if statusCode > 0 {
		r.code = statusCode
	}
}

func (r *assistantResponseRecorder) Write(p []byte) (int, error) {
	remain := maxAssistantRecorderBytes - r.body.Len()
	if remain <= 0 {
		r.overflow = true
		return len(p), nil
	}
	if len(p) > remain {
		r.body.Write(p[:remain])
		r.overflow = true
		return len(p), nil
	}
	return r.body.Write(p)
}

func (r *assistantResponseRecorder) Flush() {}

type assistantAPIBridge struct {
	base          *reqCtx
	curProject    *project.Project
	lockedProject string
	origHost      string
	trustedLocal  bool
}

// assistantAPIBridge builds the tiered in-process APIBridge for an interactive
// Assistant request c, bound to runCtx (safe after HTTP disconnect).
func (c *reqCtx) assistantAPIBridge(runCtx context.Context, cur *project.Project) chat.APIBridge {
	if c == nil || c.app == nil || cur == nil {
		return nil
	}
	origHost := ""
	trustedLocal := false
	if c.r != nil {
		origHost = c.r.Host
		trustedLocal = c.trustedLocal()
	}
	lockedProject := ""
	if s := c.mobileSession; s != nil {
		if c.app.Mobile != nil && c.app.Mobile.IsDesktopLink(s) {
			lockedProject = s.ProjectID
		}
	} else if c.forcedProject != "" {
		lockedProject = c.forcedProject
	}
	return &assistantAPIBridge{
		base:          c.detached(runCtx),
		curProject:    cur,
		lockedProject: lockedProject,
		origHost:      origHost,
		trustedLocal:  trustedLocal,
	}
}

func (b *assistantAPIBridge) reqFor(ctx context.Context) *reqCtx {
	if ctx != nil {
		return b.base.detached(ctx)
	}
	return b.base
}

func (b *assistantAPIBridge) permissionMode(rc *reqCtx) string {
	if rc == nil || rc.app == nil || rc.app.Org == nil {
		return assistcfg.DefaultPermissionMode
	}
	cfg, err := rc.effectiveAssistant()
	if err != nil || cfg == nil {
		return assistcfg.DefaultPermissionMode
	}
	return assistcfg.NormalizePermissionMode(strOrEmpty(cfg.Value("permission_mode")))
}

func (b *assistantAPIBridge) resolveProject(rc *reqCtx, rawRef string) (string, string, *project.Project, error) {
	ref := strings.TrimSpace(rawRef)
	pid := ""
	if ref == "" {
		if b.curProject != nil {
			pid = b.curProject.ID()
		}
	} else {
		scope := rc.assistantScope(b.curProject)
		if scope != nil && scope.Projects != nil {
			list, err := scope.Projects()
			if err != nil {
				return "", "", nil, err
			}
			if found, ok := chat.FindProject(list, ref); ok {
				pid = found.ID
			} else {
				return "", "", nil, &pyerr.ValueError{Message: "Project " + ref + " is not found or not accessible for this account."}
			}
		} else {
			pid = ref
		}
	}
	if b.lockedProject != "" && pid != "" && pid != b.lockedProject {
		return "", "", nil, &pyerr.ValueError{Message: "This session is scoped to its linked project; cross-project API access is not allowed."}
	}
	if pid == "" {
		return "", "", nil, nil
	}
	role, err := rc.assistantRole(pid)
	if err != nil {
		return "", "", nil, err
	}
	if role == "" {
		return "", "", nil, &pyerr.ValueError{Message: "Project not found or not accessible for this account."}
	}
	p := b.curProject
	if p == nil || p.ID() != pid {
		p, err = rc.projectByID(pid)
		if err != nil {
			return "", "", nil, err
		}
		if p == nil || p.ID() != pid {
			return "", "", nil, &pyerr.ValueError{Message: "Project not found or not accessible for this account."}
		}
	}
	return pid, p.Name(), p, nil
}

// sampleTemplatePath replaces {param} placeholders with safe sample tokens for
// policy/mobile path checks.
var reTemplateParam = regexp.MustCompile(`\{[^}]+\}`)

func sampleTemplatePath(tmpl string) string {
	return reTemplateParam.ReplaceAllString(tmpl, "123")
}

// ListEndpoints implements chat.APIBridge.ListEndpoints (ark_api_list).
func (b *assistantAPIBridge) ListEndpoints(ctx context.Context, projectRef, domain, query string, includeWrite bool) (*pyjson.Object, error) {
	rc := b.reqFor(ctx)
	pid, pname, p, err := b.resolveProject(rc, projectRef)
	if err != nil {
		return nil, err
	}
	role, err := rc.assistantRole(pid)
	if err != nil {
		return nil, err
	}
	caps := rc.projectCapsFor(pid)
	archived := p != nil && p.Store != nil && p.Store.Archived()
	mobileRO := rc.mobileSession != nil && rc.mobileSession.Permission == "read_only"
	isViewer := false
	if rc.app.Auth() != nil && rc.actor() != "" {
		if orgRole, ok, _ := rc.app.Org.RoleFor(rc.ctx, rc.actor()); ok && orgRole == "viewer" {
			isViewer = true
		}
	}
	permMode := b.permissionMode(rc)
	domFilter := strings.ToLower(strings.TrimSpace(domain))
	qFilter := strings.ToLower(strings.TrimSpace(query))

	endpoints := []any{}
	domains := map[string]bool{}
	for _, ep := range AssistantAPICatalog() {
		if ep.Tier == Tier3Deny {
			continue
		}
		if ep.Tier > Tier0Read {
			if !includeWrite || mobileRO || isViewer || permMode == assistcfg.PermissionReadOnly {
				continue
			}
			if archived && ep.ProjectScope && ep.Path != "/api/project/unarchive" {
				continue
			}
			if ep.Capability == "admin" {
				if role != "admin" {
					continue
				}
			} else if ep.Capability != "" {
				if !caps.Has(ep.Capability) {
					continue
				}
			}
		}
		if rc.mobileSession != nil {
			sample := sampleTemplatePath(ep.Path)
			if rc.app.Mobile != nil && rc.app.Mobile.IsDesktopLink(rc.mobileSession) {
				if !mobile.DesktopLinkPathAllowed(sample, ep.Method) {
					continue
				}
			} else if !mobileDevicePathAllowed(sample, ep.Method) {
				continue
			}
		}
		domains[ep.Domain] = true
		if domFilter != "" && strings.ToLower(ep.Domain) != domFilter && !strings.Contains(strings.ToLower(ep.Domain), domFilter) {
			continue
		}
		if qFilter != "" {
			hay := strings.ToLower(ep.Method + " " + ep.Path + " " + ep.Domain + " " + ep.Description)
			matched := true
			for _, tok := range strings.Fields(qFilter) {
				if !strings.Contains(hay, tok) {
					matched = false
					break
				}
			}
			if !matched {
				continue
			}
		}
		item := pyjson.NewObject(
			"method", ep.Method,
			"path", ep.Path,
			"tier", int64(ep.Tier),
			"tier_label", ep.Tier.String(),
			"domain", ep.Domain,
			"description", ep.Description,
		)
		if ep.Capability != "" {
			item.Set("capability", ep.Capability)
		}
		endpoints = append(endpoints, item)
	}
	domList := make([]string, 0, len(domains))
	for d := range domains {
		domList = append(domList, d)
	}
	sort.Strings(domList)
	domAny := make([]any, len(domList))
	for i, d := range domList {
		domAny[i] = d
	}
	return pyjson.NewObject(
		"project", pid,
		"project_name", pname,
		"role", role,
		"permission_mode", permMode,
		"archived", archived,
		"capabilities", caps.Object(),
		"domains", domAny,
		"total", int64(len(endpoints)),
		"endpoints", endpoints,
	), nil
}

// CallAPI implements chat.APIBridge.CallAPI (ark_api_call + shortcut tools).
func (b *assistantAPIBridge) CallAPI(ctx context.Context, req chat.APICallReq) (*pyjson.Object, bool, error) {
	rc := b.reqFor(ctx)
	method := strings.ToUpper(strings.TrimSpace(req.Method))
	normPath, ok := normalizeAssistantAPIPath(req.Path)
	tier := routeSafetyTierWithBody(method, req.Path, req.Body)
	if !ok || tier == Tier3Deny {
		return pyjson.NewObject(
			"ok", false,
			"code", "FORBIDDEN_TIER3",
			"tier", int64(Tier3Deny),
			"error", fmt.Sprintf("Blocked by Assistant safety policy: %s %s is not permitted.", method, strings.TrimSpace(req.Path)),
		), false, nil
	}

	permMode := b.permissionMode(rc)
	if tier > Tier0Read && permMode == assistcfg.PermissionReadOnly {
		return pyjson.NewObject(
			"ok", false,
			"code", chat.CodePermissionModeDenied,
			"permission_mode", permMode,
			"tier", int64(tier),
			"error", fmt.Sprintf("Blocked by Assistant permission_mode (read_only): %s %s is not allowed.", method, normPath),
		), false, nil
	}

	pid, pname, _, err := b.resolveProject(rc, req.Project)
	if err != nil {
		return nil, false, err
	}
	query := cloneQueryMap(req.Query)
	if normPath == "/api/me/board" && req.Project != "" && pid != "" {
		if query == nil {
			query = map[string]string{}
		}
		query["project"] = pid
	}

	// Tier 2: in read_write mode stage a confirmation proposal and NEVER execute silently;
	// in full_access mode execute directly under live caller RBAC and hard Tier 3 floor.
	if tier == Tier2Confirm && permMode != assistcfg.PermissionFullAccess {
		if rc.mobileSession != nil && rc.mobileSession.Permission == "read_only" {
			return pyjson.NewObject(
				"ok", false,
				"code", "MOBILE_READ_ONLY",
				"status", int64(403),
				"error", "This paired device has read-only access and cannot stage write proposals.",
			), false, nil
		}
		if rc.app.Auth() != nil {
			if rc.actor() == "" {
				return pyjson.NewObject(
					"ok", false,
					"code", "AUTH_REQUIRED",
					"status", int64(401),
					"error", "Sign in with an ARK account to propose write actions.",
				), false, nil
			}
			if orgRole, ok, _ := rc.app.Org.RoleFor(rc.ctx, rc.actor()); ok && orgRole == "viewer" {
				return pyjson.NewObject(
					"ok", false,
					"code", "PROJECT_FORBIDDEN",
					"status", int64(403),
					"error", "Read-only viewer accounts cannot propose or execute write actions.",
				), false, nil
			}
		}
		extraSecrets := rc.app.assistantExtraSecrets()
		summary := strings.TrimSpace(req.Summary)
		if summary == "" {
			if pname != "" {
				summary = fmt.Sprintf("%s %s in %s", method, normPath, pname)
			} else {
				summary = fmt.Sprintf("%s %s", method, normPath)
			}
		}
		summary, _ = secretredact.Text(summary, extraSecrets)
		preview := buildProposalPreview(method, normPath, pid, pname, query, req.Body, extraSecrets)
		prop := rc.app.Proposals.Create(chat.ActionProposal{
			Kind:        chat.ProposalKindAPI,
			User:        rc.actor(),
			Project:     pid,
			ProjectName: pname,
			Method:      method,
			Path:        normPath,
			Query:       query,
			Body:        req.Body,
			Preview:     preview,
			Summary:     summary,
		})
		return prop.ToolResultObject(), false, nil
	}

	// Tier 0 (Safe Read), Tier 1 (Normal Scoped Write), and Tier 2 under full_access:
	// dispatch in-process through real route guards and live RBAC.
	actorLabel := "assistant:local"
	if u := rc.actor(); u != "" {
		actorLabel = "assistant:" + u
	}
	statusCode, resObj, _, _ := rc.dispatchAssistantInProcess(ctx, method, normPath, pid, query, req.Body, actorLabel, b.origHost, b.trustedLocal)
	didWrite := (tier == Tier1Write || tier == Tier2Confirm) && statusCode >= 200 && statusCode < 300
	return resObj, didWrite, nil
}

func cloneQueryMap(in map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func (a *App) assistantExtraSecrets() []string {
	if a == nil {
		return nil
	}
	if tok := strings.TrimSpace(a.AgentToken()); tok != "" {
		return []string{tok}
	}
	return nil
}

// buildProposalPreview creates a compact, secret-redacted preview object for
// Tier 2 confirmation UI cards without exposing sensitive values.
func buildProposalPreview(method, path, pid, pname string, query map[string]string, body *pyjson.Object, extraSecrets []string) *pyjson.Object {
	out := pyjson.NewObject("method", method, "path", path)
	if pid != "" {
		out.Set("project", pid)
	}
	if pname != "" {
		out.Set("project_name", pname)
	}
	if len(query) > 0 {
		qObj := pyjson.NewObject()
		keys := make([]string, 0, len(query))
		for k := range query {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			val, _ := secretredact.Text(query[k], extraSecrets)
			qObj.Set(k, truncateRunes(val, maxProposalPreviewChars))
		}
		out.Set("query", qObj)
	}
	if body != nil && body.Len() > 0 {
		bObj := pyjson.NewObject()
		for _, k := range body.Keys() {
			bObj.Set(k, redactPreviewValue(body.Value(k), extraSecrets, 0))
		}
		out.Set("body", bObj)
	}
	return out
}

func redactPreviewValue(v any, extraSecrets []string, depth int) any {
	if depth > 4 || v == nil {
		return v
	}
	switch x := v.(type) {
	case string:
		red, _ := secretredact.Text(x, extraSecrets)
		return truncateRunes(red, maxProposalPreviewChars)
	case *pyjson.Object:
		cp := pyjson.NewObject()
		for _, k := range x.Keys() {
			cp.Set(k, redactPreviewValue(x.Value(k), extraSecrets, depth+1))
		}
		return cp
	case []any:
		limit := len(x)
		if limit > 20 {
			limit = 20
		}
		cp := make([]any, limit)
		for i := 0; i < limit; i++ {
			cp[i] = redactPreviewValue(x[i], extraSecrets, depth+1)
		}
		return cp
	default:
		return v
	}
}

func truncateRunes(s string, maxR int) string {
	if maxR <= 0 || utf8.RuneCountInString(s) <= maxR {
		return s
	}
	rs := []rune(s)
	return string(rs[:maxR]) + "…"
}

func truncateUTF8Bytes(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}

// dispatchAssistantInProcess invokes App.ServeHTTP directly in-process using a
// context-bound clone of c's live authenticated identity, returning HTTP status,
// redacted/capped tool payload, error message, and error code.
func (c *reqCtx) dispatchAssistantInProcess(
	ctx context.Context,
	method, normPath, projectID string,
	query map[string]string,
	body *pyjson.Object,
	actorLabel, origHost string,
	trustedLocal bool,
) (statusCode int, result *pyjson.Object, errMsg string, errCode string) {
	if ctx == nil {
		ctx = context.Background()
	}
	target := normPath
	if len(query) > 0 {
		vals := url.Values{}
		keys := make([]string, 0, len(query))
		for k := range query {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			vals.Set(k, query[k])
		}
		if enc := vals.Encode(); enc != "" {
			target += "?" + enc
		}
	}

	var rawBody []byte
	if method != http.MethodGet && method != http.MethodHead {
		if body != nil {
			rawBody = pyjson.Dumps(body)
		} else if method == http.MethodPost || method == http.MethodPatch || method == http.MethodPut {
			rawBody = []byte("{}")
		}
	}

	ds := &assistantDispatchState{
		session:       c.session,
		user:          c.actor(),
		token:         c.token,
		mobileSession: c.mobileSession,
		forcedProject: c.forcedProject,
		task:          c.task,
		localSession:  c.localSession,
		actorLabel:    actorLabel,
		trustedLocal:  trustedLocal,
	}
	// Preserve Desktop Link / task lock, but allow normal web & QR mobile callers
	// to target the verified projectID via X-ARK-Project.
	if ds.mobileSession != nil && c.app.Mobile != nil && !c.app.Mobile.IsDesktopLink(ds.mobileSession) {
		ds.forcedProject = ""
	}
	reqCtxWithState := context.WithValue(ctx, assistantDispatchCtxKey{}, ds)

	var bodyReader *bytes.Reader
	if len(rawBody) > 0 {
		bodyReader = bytes.NewReader(rawBody)
	} else {
		bodyReader = bytes.NewReader(nil)
	}
	req, err := http.NewRequestWithContext(reqCtxWithState, method, "http://127.0.0.1"+target, bodyReader)
	if err != nil {
		return 400, pyjson.NewObject("ok", false, "status", int64(400), "error", err.Error()), err.Error(), ""
	}
	req.RequestURI = target
	if origHost != "" {
		req.Host = origHost
	} else if c.app.Port > 0 {
		req.Host = "127.0.0.1:" + strconv.Itoa(c.app.Port)
	} else {
		req.Host = "127.0.0.1"
	}
	if projectID != "" {
		req.Header.Set("X-ARK-Project", projectID)
	}
	if len(rawBody) > 0 {
		req.ContentLength = int64(len(rawBody))
		req.Header.Set("Content-Length", strconv.Itoa(len(rawBody)))
		req.Header.Set("Content-Type", "application/json")
	}

	rec := newAssistantResponseRecorder()
	c.app.ServeHTTP(rec, req)

	return formatAssistantAPIResponse(rec, c.app.assistantExtraSecrets())
}

func isTextLikeContentType(ct string) bool {
	low := strings.ToLower(strings.TrimSpace(strings.Split(ct, ";")[0]))
	if low == "" {
		return true
	}
	if strings.HasPrefix(low, "text/") {
		return true
	}
	if low == "application/json" || low == "application/xml" || low == "application/javascript" ||
		strings.HasSuffix(low, "+json") || strings.HasSuffix(low, "+xml") {
		return true
	}
	return false
}

func formatAssistantAPIResponse(rec *assistantResponseRecorder, extraSecrets []string) (int, *pyjson.Object, string, string) {
	code := rec.code
	ok := code >= 200 && code < 300
	ct := rec.header.Get("Content-Type")
	rawBytes := rec.body.Bytes()

	if !isTextLikeContentType(ct) {
		out := pyjson.NewObject(
			"ok", ok,
			"status", int64(code),
			"binary", true,
			"content_type", ct,
			"bytes", int64(len(rawBytes)),
		)
		if !ok {
			out.Set("error", fmt.Sprintf("HTTP %d binary response", code))
			return code, out, fmt.Sprintf("HTTP %d binary response", code), ""
		}
		return code, out, "", ""
	}

	redacted, redactedN := secretredact.Text(string(rawBytes), extraSecrets)

	if !ok {
		errMsg := fmt.Sprintf("HTTP %d", code)
		errCode := ""
		if parsed, err := pyjson.Loads(redacted); err == nil {
			if obj, isObj := parsed.(*pyjson.Object); isObj {
				if eObj, isEObj := obj.Value("error").(*pyjson.Object); isEObj && eObj != nil {
					if m := strings.TrimSpace(pyjson.Str(eObj.Value("message"))); m != "" {
						errMsg = m
					}
					errCode = strings.TrimSpace(pyjson.Str(eObj.Value("code")))
				} else if m := strings.TrimSpace(pyjson.Str(obj.Value("message"))); m != "" {
					errMsg = m
				}
			}
		} else if trimmed := strings.TrimSpace(redacted); trimmed != "" {
			errMsg = truncateRunes(trimmed, 400)
		}
		out := pyjson.NewObject("ok", false, "status", int64(code), "error", errMsg)
		if errCode != "" {
			out.Set("code", errCode)
		}
		if redactedN > 0 {
			out.Set("redacted_secrets", int64(redactedN))
		}
		return code, out, errMsg, errCode
	}

	if rec.overflow || len(redacted) > maxAssistantAPIResponseBytes {
		preview := truncateUTF8Bytes(redacted, maxAssistantAPIResponseBytes)
		out := pyjson.NewObject(
			"ok", true,
			"status", int64(code),
			"truncated", true,
			"total_bytes", int64(len(redacted)),
			"returned_bytes", int64(len(preview)),
			"body_preview", preview,
		)
		if redactedN > 0 {
			out.Set("redacted_secrets", int64(redactedN))
		}
		return code, out, "", ""
	}

	if parsed, err := pyjson.Loads(redacted); err == nil {
		out := pyjson.NewObject("ok", true, "status", int64(code), "data", parsed)
		if redactedN > 0 {
			out.Set("redacted_secrets", int64(redactedN))
		}
		return code, out, "", ""
	}
	out := pyjson.NewObject("ok", true, "status", int64(code), "text", redacted)
	if redactedN > 0 {
		out.Set("redacted_secrets", int64(redactedN))
	}
	return code, out, "", ""
}
