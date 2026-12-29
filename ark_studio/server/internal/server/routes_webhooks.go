// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

package server

// Go only (T-0762 / P1-2): signed GitHub & Gitea Webhook gateway, encrypted-at-rest
// secrets (org.SealSecret/OpenSecret + secretredact), 3-priority PR -> unit matching,
// multi-PR all-merged check, SSRF-safe outbound delivery + persistent retry queue,
// and strict non-auto-done governance (NEVER auto-approves review or sets done).
//
//   POST   /api/webhooks/inbound/{project_id}/{github|gitea}  signed inbound gateway
//   GET    /api/project/webhooks                              list rules, deliveries & inbound URLs
//   POST   /api/project/webhooks/rules                        create/update rule (seals secret)
//   DELETE /api/project/webhooks/rules/{id}                   delete rule
//   POST   /api/project/webhooks/deliveries/{id}/retry        retry failed outbound delivery

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/org"
	"arkstudio/go/internal/platform/clock"
	"arkstudio/go/internal/platform/netguard"
	"arkstudio/go/internal/project"
	"arkstudio/go/internal/secretredact"
	"arkstudio/go/internal/store"
)

const (
	webhookInboundPrefix    = "/api/webhooks/inbound/"
	projectWebhooksPath     = "/api/project/webhooks"
	projectWebhookRulesPath = "/api/project/webhooks/rules"
	maxWebhookBodyBytes     = 1 << 20 // 1 MiB
	webhookPerMinuteLimit   = 120
	webhookOutboundMaxTries = 3
)

var (
	reWebhookInbound       = regexp.MustCompile(`\A/api/webhooks/inbound/([^/]+)/(github|gitea)\z`)
	reWebhookRuleDelete    = regexp.MustCompile(`\A/api/project/webhooks/rules/(whr_[0-9a-f]{1,32})\z`)
	reWebhookDeliveryRetry = regexp.MustCompile(`\A/api/project/webhooks/deliveries/(whd_[0-9a-f]{1,32})/retry\z`)
)

var webhookRoutesGoOnly = []PortedRoute{
	{"goonly:regex:^/api/webhooks/inbound/([^/]+)/(github|gitea)$", "POST"},
	{"goonly:exact:" + projectWebhooksPath, "GET,HEAD"},
	{"goonly:exact:" + projectWebhookRulesPath, "POST"},
	{"goonly:regex:^/api/project/webhooks/rules/([^/]+)$", "DELETE"},
	{"goonly:regex:^/api/project/webhooks/deliveries/([^/]+)/retry$", "POST"},
}

func init() { GoOnlyRoutes = append(GoOnlyRoutes, webhookRoutesGoOnly...) }

// webhookState holds inbound sliding-window rate limits, HMAC failure limiting,
// and an optional test override for outbound SSRF options.
type webhookState struct {
	mu           sync.Mutex
	recent       map[string][]time.Time // projectID -> timestamps within 1m
	failures     *failureLimiter
	outboundOpts *netguard.Options // nil in production (strict HTTPS + public IP only)
}

func (s *webhookState) init() {
	if s.recent == nil {
		s.recent = map[string][]time.Time{}
		s.failures = &failureLimiter{buckets: map[string][]float64{}}
	}
}

func (s *webhookState) allow(projectID string, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.init()
	keep := s.recent[projectID][:0]
	for _, t := range s.recent[projectID] {
		if now.Sub(t) < time.Minute {
			keep = append(keep, t)
		}
	}
	s.recent[projectID] = keep
	if len(keep) >= webhookPerMinuteLimit {
		return false
	}
	s.recent[projectID] = append(keep, now)
	return true
}

func (s *webhookState) failureLimiter() *failureLimiter {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.init()
	return s.failures
}

func (s *webhookState) netOpts() netguard.Options {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.outboundOpts != nil {
		return *s.outboundOpts
	}
	return netguard.Options{}
}

func webhookSecretAAD(projectID, ruleID string) string {
	return "webhook_rule:" + strings.TrimSpace(projectID) + ":" + strings.TrimSpace(ruleID)
}

func computeHMACSHA256Hex(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

func verifyWebhookSignature(provider, secret string, body []byte, r *http.Request) bool {
	if secret == "" || r == nil {
		return false
	}
	expected := computeHMACSHA256Hex(secret, body)
	var got string
	switch provider {
	case store.WebhookProviderGitHub:
		sig := strings.TrimSpace(r.Header.Get("X-Hub-Signature-256"))
		if !strings.HasPrefix(strings.ToLower(sig), "sha256=") {
			return false
		}
		got = strings.ToLower(strings.TrimSpace(sig[len("sha256="):]))
	case store.WebhookProviderGitea:
		if sig := strings.TrimSpace(r.Header.Get("X-Gitea-Signature")); sig != "" {
			got = strings.ToLower(strings.TrimPrefix(sig, "sha256="))
		} else if sig2 := strings.TrimSpace(r.Header.Get("X-Hub-Signature-256")); strings.HasPrefix(strings.ToLower(sig2), "sha256=") {
			got = strings.ToLower(strings.TrimSpace(sig2[len("sha256="):]))
		} else {
			return false
		}
	default:
		return false
	}
	if len(got) != len(expected) {
		return false
	}
	return hmac.Equal([]byte(got), []byte(expected))
}

func redactWebhookText(text string, secrets ...string) string {
	clean, _ := secretredact.Text(text, secrets)
	return truncate(clean, 800)
}

// ------------------------------------------------------------ Inbound Gateway

// webhookInbound handles POST /api/webhooks/inbound/{project_id}/{github|gitea}.
// Intercepted before cookie/CSRF guards so raw request body bytes are verified
// with HMAC-SHA256 prior to JSON parsing.
func (c *reqCtx) webhookInbound() error {
	if err := c.checkHost(); err != nil {
		return err
	}
	if c.r.Method != "POST" {
		return apiErr(405, "Webhook inbound endpoint requires POST.", "WEBHOOK_METHOD")
	}
	m := reWebhookInbound.FindStringSubmatch(c.path)
	if m == nil {
		return apiErr(404, "Unknown webhook endpoint.", "WEBHOOK_NOT_FOUND")
	}
	projectID, provider := m[1], m[2]
	now := clock.Now().UTC()

	limiter := c.app.webhooks.failureLimiter()
	client := c.clientIP()
	if err := limiter.check(client); err != nil {
		return apiErr(429, "Too many invalid webhook signature attempts.", "WEBHOOK_RATE_LIMITED")
	}
	if !c.app.webhooks.allow(projectID, now) {
		c.w.Header().Set("Retry-After", "60")
		return apiErr(429, "Webhook rate limit exceeded for project.", "WEBHOOK_RATE_LIMITED")
	}

	p := c.app.nudgeProject(c.ctx, projectID)
	if p == nil {
		if cur, cerr := c.currentProject(); cerr == nil && cur != nil && cur.ID() == projectID {
			p = cur
		}
	}
	if p == nil {
		limiter.record(client)
		return apiErr(404, "Project not found.", "PROJECT_NOT_FOUND")
	}
	if p.Store.Archived() {
		return apiErr(409, "Project is archived and does not accept webhook writes.", "PROJECT_ARCHIVED")
	}

	rawBody, err := io.ReadAll(io.LimitReader(c.r.Body, maxWebhookBodyBytes+1))
	if err != nil {
		return apiErr(400, "Failed to read webhook body.", "WEBHOOK_BODY_INVALID")
	}
	if len(rawBody) > maxWebhookBodyBytes {
		return apiErr(413, "Webhook payload exceeds 1 MiB limit.", "WEBHOOK_BODY_TOO_LARGE")
	}

	eventType := strings.ToLower(strings.TrimSpace(c.r.Header.Get("X-GitHub-Event")))
	deliveryKey := strings.TrimSpace(c.r.Header.Get("X-GitHub-Delivery"))
	if provider == store.WebhookProviderGitea {
		if ev := strings.ToLower(strings.TrimSpace(c.r.Header.Get("X-Gitea-Event"))); ev != "" {
			eventType = ev
		}
		if dk := strings.TrimSpace(c.r.Header.Get("X-Gitea-Delivery")); dk != "" {
			deliveryKey = dk
		}
	}
	if eventType == "" {
		return apiErr(400, "Missing webhook event header (X-GitHub-Event / X-Gitea-Event).", "WEBHOOK_EVENT_MISSING")
	}

	rule, err := p.Store.FindMatchingWebhookRule(c.ctx, provider, eventType)
	if err != nil {
		return err
	}
	if rule == nil {
		_, _ = p.Store.RecordWebhookDelivery(c.ctx, store.WebhookDelivery{
			ProjectID: projectID, Direction: "inbound", Provider: provider, EventType: eventType,
			DeliveryKey: deliveryKey, Status: store.DeliveryStatusIgnored, HTTPStatus: 202,
			Summary: "No enabled webhook rule matched " + provider + "/" + eventType,
		})
		c.ok(pyjson.NewObject("accepted", true, "ignored", true, "reason", "no_matching_rule"))
		return nil
	}
	if rule.SecretSealed == "" {
		return apiErr(403, "Webhook rule has no signing secret configured.", "WEBHOOK_SECRET_REQUIRED")
	}
	secret, err := org.OpenSecret(rule.SecretSealed, webhookSecretAAD(projectID, rule.ID))
	if err != nil || secret == "" {
		return apiErr(500, "Webhook signing secret could not be decrypted.", "WEBHOOK_SECRET_ERROR")
	}
	if !verifyWebhookSignature(provider, secret, rawBody, c.r) {
		limiter.record(client)
		_, _ = p.Store.RecordWebhookDelivery(c.ctx, store.WebhookDelivery{
			ProjectID: projectID, RuleID: rule.ID, Direction: "inbound", Provider: provider, EventType: eventType,
			DeliveryKey: deliveryKey, Status: store.DeliveryStatusFailed, HTTPStatus: 401,
			Summary:   "Rejected: invalid or missing HMAC signature",
			ErrorText: redactWebhookText("invalid webhook HMAC signature", secret),
		})
		return apiErr(401, "Invalid or missing webhook HMAC signature.", "WEBHOOK_SIGNATURE_INVALID")
	}

	var payload map[string]any
	if err := json.Unmarshal(rawBody, &payload); err != nil {
		return apiErr(400, "Webhook payload must be valid JSON.", "WEBHOOK_JSON_INVALID")
	}
	excerpt := truncate(redactWebhookText(string(rawBody), secret), 320)

	if eventType == "ping" {
		_, _ = p.Store.RecordWebhookDelivery(c.ctx, store.WebhookDelivery{
			ProjectID: projectID, RuleID: rule.ID, Direction: "inbound", Provider: provider, EventType: eventType,
			DeliveryKey: deliveryKey, Status: store.DeliveryStatusOK, HTTPStatus: 200,
			Summary: "Ping verified", PayloadExcerpt: excerpt,
		})
		c.ok(pyjson.NewObject("ok", true, "event", "ping"))
		return nil
	}

	resObj, err := c.processSignedWebhookEvent(p, *rule, eventType, deliveryKey, payload, excerpt, secret)
	if err != nil {
		return err
	}
	c.ok(resObj)
	return nil
}

func (c *reqCtx) processSignedWebhookEvent(
	p *project.Project,
	rule store.WebhookRule,
	eventType, deliveryKey string,
	payload map[string]any,
	excerpt, secret string,
) (*pyjson.Object, error) {
	repo := mapStr(mapObj(payload, "repository"), "full_name")
	if rule.RepoFilter != "" && !strings.EqualFold(rule.RepoFilter, repo) {
		_, _ = p.Store.RecordWebhookDelivery(c.ctx, store.WebhookDelivery{
			ProjectID: p.ID(), RuleID: rule.ID, Direction: "inbound", Provider: rule.Provider, EventType: eventType,
			DeliveryKey: deliveryKey, Status: store.DeliveryStatusIgnored, HTTPStatus: 200,
			Summary: fmt.Sprintf("Ignored: repository %q does not match filter %q", repo, rule.RepoFilter), PayloadExcerpt: excerpt,
		})
		return pyjson.NewObject("accepted", true, "ignored", true, "reason", "repo_filter_mismatch"), nil
	}

	actor := fmt.Sprintf("webhook:%s", rule.Provider)
	stamp := clock.Now().UTC().Format("2006-01-02 15:04 UTC")
	var unitUID, summary, desiredStatus, reviewNote string
	var matchPriority int
	var allPRsMerged bool
	var totalPRs, mergedPRs int

	switch eventType {
	case "pull_request":
		pr := mapObj(payload, "pull_request")
		action := strings.ToLower(mapStr(payload, "action"))
		num := mapInt64(pr, "number")
		if num == 0 {
			num = mapInt64(payload, "number")
		}
		title := mapStr(pr, "title")
		bodyText := mapStr(pr, "body")
		htmlURL := mapStr(pr, "html_url")
		headRef := mapStr(mapObj(pr, "head"), "ref")
		author := mapStr(mapObj(pr, "user"), "login")
		merged := mapBool(pr, "merged")
		prState := strings.ToLower(mapStr(pr, "state"))
		if merged || (action == "closed" && mapStr(pr, "merged_at") != "") {
			prState = "merged"
			merged = true
		} else if prState == "" {
			prState = "open"
		}
		uid, prio, err := p.Store.ResolveWebhookUnit(c.ctx, rule.Provider, "pr", repo, num, headRef, title, bodyText)
		if err != nil {
			return nil, err
		}
		unitUID, matchPriority = uid, prio
		if unitUID != "" {
			_, err := p.Store.UpsertExternalLink(c.ctx, unitUID, store.ExternalLink{
				Provider: rule.Provider, Kind: "pr", Repo: repo, Number: num,
				Title: title, State: prState, URL: htmlURL, Author: author, HeadRef: headRef,
			}, actor)
			if err != nil {
				return nil, err
			}
			totalPRs, mergedPRs, allPRsMerged, _ = p.Store.AllPRsMergedForUnit(c.ctx, unitUID)
			switch {
			case action == "closed" && merged:
				if allPRsMerged {
					summary = fmt.Sprintf("%s · [%s] PR #%d merged (%s) — all %d linked PR(s) merged; ready for human acceptance review.",
						stamp, rule.Provider, num, title, totalPRs)
					if rule.ActionMode == store.WebhookActionMoveToReview {
						desiredStatus = "review"
						reviewNote = fmt.Sprintf("All %d linked PR(s) merged (latest PR #%d %s); awaiting human acceptance.", totalPRs, num, htmlURL)
					}
				} else {
					summary = fmt.Sprintf("%s · [%s] PR #%d merged (%s) — %d/%d linked PRs merged (waiting for remaining open PRs).",
						stamp, rule.Provider, num, title, mergedPRs, totalPRs)
				}
			case action == "opened" || action == "reopened":
				summary = fmt.Sprintf("%s · [%s] PR #%d %s: %s (%s)", stamp, rule.Provider, num, action, title, htmlURL)
				if rule.ActionMode == store.WebhookActionMoveToActive || rule.ActionMode == store.WebhookActionMoveToReview {
					desiredStatus = "active"
				}
			default:
				summary = fmt.Sprintf("%s · [%s] PR #%d (%s, state=%s): %s", stamp, rule.Provider, num, action, prState, title)
			}
		}

	case "issues":
		iss := mapObj(payload, "issue")
		action := strings.ToLower(mapStr(payload, "action"))
		num := mapInt64(iss, "number")
		title := mapStr(iss, "title")
		bodyText := mapStr(iss, "body")
		htmlURL := mapStr(iss, "html_url")
		author := mapStr(mapObj(iss, "user"), "login")
		state := strings.ToLower(mapStr(iss, "state"))
		if state == "" {
			state = "open"
		}
		uid, prio, err := p.Store.ResolveWebhookUnit(c.ctx, rule.Provider, "issue", repo, num, "", title, bodyText)
		if err != nil {
			return nil, err
		}
		unitUID, matchPriority = uid, prio
		if unitUID != "" {
			_, err := p.Store.UpsertExternalLink(c.ctx, unitUID, store.ExternalLink{
				Provider: rule.Provider, Kind: "issue", Repo: repo, Number: num,
				Title: title, State: state, URL: htmlURL, Author: author,
			}, actor)
			if err != nil {
				return nil, err
			}
			summary = fmt.Sprintf("%s · [%s] Issue #%d %s (%s): %s", stamp, rule.Provider, num, action, state, title)
		}

	case "issue_comment":
		iss := mapObj(payload, "issue")
		com := mapObj(payload, "comment")
		num := mapInt64(iss, "number")
		kind := "issue"
		if mapObj(iss, "pull_request") != nil {
			kind = "pr"
		}
		uid, prio, err := p.Store.ResolveWebhookUnit(c.ctx, rule.Provider, kind, repo, num, "", mapStr(iss, "title"), mapStr(com, "body"))
		if err != nil {
			return nil, err
		}
		unitUID, matchPriority = uid, prio
		if unitUID != "" {
			who := mapStr(mapObj(com, "user"), "login")
			snippet := redactWebhookText(mapStr(com, "body"), secret)
			if len(snippet) > 140 {
				snippet = snippet[:140] + "…"
			}
			summary = fmt.Sprintf("%s · [%s] Comment on #%d by %s: %s", stamp, rule.Provider, num, who, snippet)
		}

	case "push":
		ref := strings.TrimPrefix(mapStr(payload, "ref"), "refs/heads/")
		var commitMsgs []string
		if commits, ok := payload["commits"].([]any); ok {
			for _, raw := range commits {
				if cm, ok := raw.(map[string]any); ok {
					commitMsgs = append(commitMsgs, mapStr(cm, "message"))
				}
			}
		}
		joined := strings.Join(commitMsgs, "\n")
		uid, prio, err := p.Store.ResolveWebhookUnit(c.ctx, rule.Provider, "commit", repo, 0, ref, "", joined)
		if err != nil {
			return nil, err
		}
		unitUID, matchPriority = uid, prio
		if unitUID != "" {
			headCommit := mapObj(payload, "head_commit")
			sha := mapStr(headCommit, "id")
			if len(sha) > 8 {
				sha = sha[:8]
			}
			summary = fmt.Sprintf("%s · [%s] Push to %s (%d commit(s), head %s)", stamp, rule.Provider, ref, len(commitMsgs), sha)
			if rule.ActionMode == store.WebhookActionMoveToActive {
				desiredStatus = "active"
			}
		}
	}

	var syncRes store.WebhookSyncResult
	if unitUID != "" && summary != "" {
		res, err := p.Store.ApplyWebhookSync(c.ctx, unitUID, summary, desiredStatus, reviewNote, actor)
		if err != nil {
			return nil, err
		}
		syncRes = res
		invalidateBoardCache()
		if res.StatusChanged && res.NewStatus == "review" {
			if u, uerr := p.Store.GetUnit(c.ctx, unitUID); uerr == nil && u != nil {
				c.app.onUnitNeedsReview(p, u, "")
			}
		}
	}

	delivStatus := store.DeliveryStatusOK
	if unitUID == "" {
		delivStatus = store.DeliveryStatusIgnored
		summary = fmt.Sprintf("Verified %s/%s event; no matching ARK unit UID/issue/link found", rule.Provider, eventType)
	}
	deliv, _ := p.Store.RecordWebhookDelivery(c.ctx, store.WebhookDelivery{
		ProjectID: p.ID(), RuleID: rule.ID, Direction: "inbound", Provider: rule.Provider,
		EventType: eventType, DeliveryKey: deliveryKey, Status: delivStatus, HTTPStatus: 200,
		UnitUID: unitUID, Summary: redactWebhookText(summary, secret), PayloadExcerpt: excerpt,
	})

	// Optional outbound mirror/notification with strict SSRF protection & persistent retry.
	var outboundID string
	if unitUID != "" && strings.TrimSpace(rule.TargetURL) != "" {
		outBody, _ := json.Marshal(map[string]any{
			"event": eventType, "project_id": p.ID(), "unit_uid": unitUID,
			"status": syncRes.NewStatus, "summary": truncate(summary, 300), "all_prs_merged": allPRsMerged,
		})
		od, _ := c.app.dispatchOutboundWebhook(c.ctx, p, rule, eventType, unitUID, outBody, secret)
		outboundID = od.ID
	}

	out := pyjson.NewObject(
		"ok", true,
		"delivery_id", deliv.ID,
		"matched", unitUID != "",
		"unit_uid", unitUID,
		"match_priority", int64(matchPriority),
		"status", syncRes.NewStatus,
		"all_prs_merged", allPRsMerged,
		"total_prs", int64(totalPRs),
		"merged_prs", int64(mergedPRs),
		"summary", summary,
	)
	if outboundID != "" {
		out.Set("outbound_delivery_id", outboundID)
	}
	return out, nil
}

// dispatchOutboundWebhook delivers a signed outbound notification using netguard's
// strict SSRF HTTP client and records retry_pending in SQLite if transient failure occurs.
func (a *App) dispatchOutboundWebhook(ctx context.Context, p *project.Project, rule store.WebhookRule, eventType, unitUID string, body []byte, secret string) (store.WebhookDelivery, error) {
	opts := a.webhooks.netOpts()
	cleanOut, _ := secretredact.Text(string(body), []string{secret})
	deliv := store.WebhookDelivery{
		ProjectID: p.ID(), RuleID: rule.ID, Direction: "outbound", Provider: rule.Provider,
		EventType: eventType, UnitUID: unitUID, TargetURL: rule.TargetURL,
		MaxAttempts: webhookOutboundMaxTries, PayloadExcerpt: cleanOut,
	}
	if _, _, err := netguard.ValidateOutboundURL(ctx, rule.TargetURL, opts); err != nil {
		deliv.Status = store.DeliveryStatusDead
		deliv.ErrorText = redactWebhookText(err.Error(), secret)
		deliv.Summary = "Blocked by SSRF policy"
		return p.Store.RecordWebhookDelivery(ctx, deliv)
	}
	httpCode, sendErr := sendSignedOutbound(ctx, rule.TargetURL, eventType, body, secret, opts)
	deliv.HTTPStatus = httpCode
	if sendErr == nil {
		deliv.Status = store.DeliveryStatusOK
		deliv.Summary = fmt.Sprintf("Delivered outbound webhook (%d)", httpCode)
	} else {
		deliv.Status = store.DeliveryStatusRetryPending
		deliv.NextRetryAt = clock.Now().UTC().Add(30 * time.Second).Format(time.RFC3339)
		deliv.ErrorText = redactWebhookText(sendErr.Error(), secret)
		deliv.Summary = "Outbound delivery failed; queued for persistent retry"
	}
	return p.Store.RecordWebhookDelivery(ctx, deliv)
}

func sendSignedOutbound(ctx context.Context, targetURL, eventType string, body []byte, secret string, opts netguard.Options) (int, error) {
	req, err := http.NewRequestWithContext(ctx, "POST", targetURL, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-ARK-Event", eventType)
	if secret != "" {
		req.Header.Set("X-Hub-Signature-256", "sha256="+computeHMACSHA256Hex(secret, body))
	}
	client := netguard.SafeHTTPClient(8*time.Second, opts)
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return resp.StatusCode, fmt.Errorf("outbound HTTP %d", resp.StatusCode)
	}
	return resp.StatusCode, nil
}

// retryWebhookDelivery attempts one delivery retry (called by both manual retry endpoint and background ticker).
func (a *App) retryWebhookDelivery(ctx context.Context, p *project.Project, d store.WebhookDelivery) (store.WebhookDelivery, error) {
	opts := a.webhooks.netOpts()
	var secret string
	if d.RuleID != "" {
		if rules, err := p.Store.ListWebhookRules(ctx); err == nil {
			for _, r := range rules {
				if r.ID == d.RuleID && r.SecretSealed != "" {
					secret, _ = org.OpenSecret(r.SecretSealed, webhookSecretAAD(p.ID(), r.ID))
					break
				}
			}
		}
	}
	attempts := d.Attempts + 1
	if _, _, err := netguard.ValidateOutboundURL(ctx, d.TargetURL, opts); err != nil {
		errTxt := redactWebhookText(err.Error(), secret)
		_ = p.Store.UpdateWebhookDelivery(ctx, d.ID, store.DeliveryStatusDead, 0, attempts, "", errTxt)
		d.Status, d.Attempts, d.ErrorText, d.NextRetryAt = store.DeliveryStatusDead, attempts, errTxt, ""
		return d, err
	}
	code, err := sendSignedOutbound(ctx, d.TargetURL, d.EventType, []byte(d.PayloadExcerpt), secret, opts)
	if err == nil {
		_ = p.Store.UpdateWebhookDelivery(ctx, d.ID, store.DeliveryStatusOK, code, attempts, "", "")
		d.Status, d.HTTPStatus, d.Attempts, d.ErrorText, d.NextRetryAt = store.DeliveryStatusOK, code, attempts, "", ""
		return d, nil
	}
	nextStatus := store.DeliveryStatusRetryPending
	nextAt := clock.Now().UTC().Add(time.Duration(attempts) * time.Minute).Format(time.RFC3339)
	if attempts >= d.MaxAttempts {
		nextStatus = store.DeliveryStatusDead
		nextAt = ""
	}
	errTxt := redactWebhookText(err.Error(), secret)
	_ = p.Store.UpdateWebhookDelivery(ctx, d.ID, nextStatus, code, attempts, nextAt, errTxt)
	d.Status, d.HTTPStatus, d.Attempts, d.ErrorText, d.NextRetryAt = nextStatus, code, attempts, errTxt, nextAt
	return d, err
}

// tickWebhookRetries drains due persistent outbound retries across all projects.
func (a *App) tickWebhookRetries(ctx context.Context) {
	if a == nil || a.Org == nil {
		return
	}
	rows, err := a.Org.ListProjects(ctx)
	if err != nil {
		return
	}
	now := clock.Now().UTC()
	for _, row := range rows {
		p := a.nudgeProject(ctx, row.Str("id"))
		if p == nil || p.Store.Archived() {
			continue
		}
		due, err := p.Store.DueWebhookRetries(ctx, now, 10)
		if err != nil {
			continue
		}
		for _, d := range due {
			_, _ = a.retryWebhookDelivery(ctx, p, d)
		}
	}
}

// ------------------------------------------------------------ Management API

func (c *reqCtx) webhooksGet() error {
	p, err := c.require("read")
	if err != nil {
		return err
	}
	rules, err := p.Store.ListWebhookRules(c.ctx)
	if err != nil {
		return err
	}
	deliveries, err := p.Store.ListWebhookDeliveries(c.ctx, 50)
	if err != nil {
		return err
	}
	canEdit := c.refuseArchivedWrite(p, "write") == nil && c.sessionProjectManageCapsFor(p.ID()).Has(org.CapManageProject)
	c.ok(pyjson.NewObject(
		"project_id", p.ID(),
		"rules", toPyJSON(rules),
		"deliveries", toPyJSON(deliveries),
		"inbound_urls", pyjson.NewObject(
			"github", webhookInboundPrefix+p.ID()+"/github",
			"gitea", webhookInboundPrefix+p.ID()+"/gitea",
		),
		"can_edit", canEdit,
	))
	return nil
}

func (c *reqCtx) webhookRulesPost() error {
	p, err := c.requireSessionManage()
	if err != nil {
		return err
	}
	ruleID := optStr(c.body, "id")
	provider := strings.ToLower(optStr(c.body, "provider"))
	eventType := strings.ToLower(optStr(c.body, "event_type"))
	actionMode := strings.ToLower(optStr(c.body, "action_mode"))
	repoFilter := optStr(c.body, "repo_filter")
	targetURL := optStr(c.body, "target_url")
	plainSecret := optStr(c.body, "secret")
	enabled := true
	if v, ok := c.body.Get("enabled"); ok {
		enabled = pyjson.Truthy(v)
	}
	if _, err := store.ValidateWebhookActionMode(actionMode); err != nil {
		if err == store.ErrWebhookForbiddenDone {
			return apiErr(400, err.Error(), "WEBHOOK_FORBIDDEN_DONE")
		}
		return apiErr(400, err.Error(), "WEBHOOK_RULE_INVALID")
	}
	if targetURL != "" {
		if _, _, err := netguard.ValidateOutboundURL(c.ctx, targetURL, c.app.webhooks.netOpts()); err != nil {
			return apiErr(400, err.Error(), "WEBHOOK_SSRF_BLOCKED")
		}
	}
	isCreate := ruleID == ""
	if isCreate && plainSecret == "" {
		return apiErr(400, "A webhook signing secret is required.", "WEBHOOK_SECRET_REQUIRED")
	}
	var sealed, hint string
	if isCreate {
		ruleID = "whr_" + nextWebhookRuleHex()
	}
	if plainSecret != "" {
		sealed, err = org.SealSecret(plainSecret, webhookSecretAAD(p.ID(), ruleID))
		if err != nil {
			return err
		}
		hint = org.KeyHint(plainSecret)
	}
	rule := store.WebhookRule{
		ID: ruleID, ProjectID: p.ID(), Provider: provider, EventType: eventType,
		Enabled: enabled, RepoFilter: repoFilter, TargetURL: targetURL,
		SecretSealed: sealed, SecretHint: hint, ActionMode: actionMode,
	}
	var saved store.WebhookRule
	if isCreate {
		saved, err = p.Store.CreateWebhookRule(c.ctx, rule, c.writeActor())
	} else {
		saved, err = p.Store.UpdateWebhookRule(c.ctx, rule, c.writeActor())
	}
	if err != nil {
		if err == store.ErrWebhookRuleExists {
			return apiErr(409, err.Error(), "WEBHOOK_RULE_EXISTS")
		}
		if err == store.ErrWebhookForbiddenDone {
			return apiErr(400, err.Error(), "WEBHOOK_FORBIDDEN_DONE")
		}
		return apiErr(400, err.Error(), "WEBHOOK_RULE_INVALID")
	}
	c.ok(pyjson.NewObject("rule", toPyJSON(saved)))
	return nil
}

func (c *reqCtx) webhookRuleDelete(m []string) error {
	p, err := c.requireSessionManage()
	if err != nil {
		return err
	}
	if err := p.Store.DeleteWebhookRule(c.ctx, m[1], c.writeActor()); err != nil {
		return apiErr(404, err.Error(), "WEBHOOK_RULE_NOT_FOUND")
	}
	c.ok(pyjson.NewObject("deleted", m[1]))
	return nil
}

func (c *reqCtx) webhookDeliveryRetryPost(m []string) error {
	p, err := c.requireSessionManage()
	if err != nil {
		return err
	}
	d, err := p.Store.GetWebhookDelivery(c.ctx, m[1])
	if err != nil {
		return err
	}
	if d == nil {
		return apiErr(404, "Webhook delivery not found.", "WEBHOOK_DELIVERY_NOT_FOUND")
	}
	if d.Direction != "outbound" || d.TargetURL == "" {
		return apiErr(400, "Only outbound webhook deliveries with a target_url can be retried.", "WEBHOOK_RETRY_INVALID")
	}
	updated, retryErr := c.app.retryWebhookDelivery(c.ctx, p, *d)
	out := pyjson.NewObject("delivery", toPyJSON(updated), "ok", retryErr == nil)
	if retryErr != nil {
		out.Set("error", updated.ErrorText)
	}
	c.ok(out)
	return nil
}

func mapObj(m map[string]any, key string) map[string]any {
	if m == nil {
		return nil
	}
	o, _ := m[key].(map[string]any)
	return o
}

func mapStr(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	s, _ := m[key].(string)
	return strings.TrimSpace(s)
}

func mapBool(m map[string]any, key string) bool {
	if m == nil {
		return false
	}
	b, _ := m[key].(bool)
	return b
}

func mapInt64(m map[string]any, key string) int64 {
	if m == nil {
		return 0
	}
	switch x := m[key].(type) {
	case float64:
		return int64(x)
	case int64:
		return x
	case int:
		return int64(x)
	}
	return 0
}
