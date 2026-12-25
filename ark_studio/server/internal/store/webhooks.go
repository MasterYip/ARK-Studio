// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

package store

// Go only (T-0762 / P1-2): persistent GitHub/Gitea webhook rules and delivery
// retry logs (external links, 3-priority PR resolution, and safe non-auto-done
// unit sync live in external_links.go).

import (
	"context"
	"errors"
	"strings"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/platform/clock"
	"arkstudio/go/internal/rnd"
	"arkstudio/go/internal/sqlitedb"
)

// Supported webhook providers, event types, and safe action modes.
const (
	WebhookProviderGitHub = "github"
	WebhookProviderGitea  = "gitea"

	WebhookActionLinkOnly     = "link_only"
	WebhookActionMoveToActive = "move_to_active"
	WebhookActionMoveToReview = "move_to_review"

	DeliveryStatusOK           = "ok"
	DeliveryStatusIgnored      = "ignored"
	DeliveryStatusFailed       = "failed"
	DeliveryStatusRetryPending = "retry_pending"
	DeliveryStatusDead         = "dead"
)

// ErrWebhookRuleExists is returned when inserting a duplicate (project_id, provider, event_type) rule.
var ErrWebhookRuleExists = errors.New("webhook rule already exists for this project, provider, and event_type")

// ErrWebhookForbiddenDone is returned if any caller attempts to auto-close/done a unit via webhook.
var ErrWebhookForbiddenDone = errors.New("webhooks are strictly forbidden from setting units to done or auto-approving review")

const webhooksSchema = `
CREATE TABLE IF NOT EXISTS webhook_rules (
  id TEXT PRIMARY KEY,
  project_id TEXT NOT NULL,
  provider TEXT NOT NULL,
  event_type TEXT NOT NULL,
  enabled INTEGER NOT NULL DEFAULT 1,
  repo_filter TEXT NOT NULL DEFAULT '',
  target_url TEXT NOT NULL DEFAULT '',
  secret_sealed TEXT NOT NULL DEFAULT '',
  secret_hint TEXT NOT NULL DEFAULT '',
  action_mode TEXT NOT NULL DEFAULT 'link_only',
  created_by TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  UNIQUE(project_id, provider, event_type)
);
CREATE INDEX IF NOT EXISTS idx_webhook_rules_proj_prov ON webhook_rules(project_id, provider);

CREATE TABLE IF NOT EXISTS external_links (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  unit_id INTEGER NOT NULL REFERENCES units(id) ON DELETE CASCADE,
  provider TEXT NOT NULL,
  kind TEXT NOT NULL,
  repo TEXT NOT NULL,
  number INTEGER NOT NULL,
  title TEXT NOT NULL DEFAULT '',
  state TEXT NOT NULL DEFAULT 'open',
  url TEXT NOT NULL DEFAULT '',
  author TEXT NOT NULL DEFAULT '',
  head_ref TEXT NOT NULL DEFAULT '',
  synced_at TEXT NOT NULL,
  UNIQUE(unit_id, provider, kind, repo, number)
);
CREATE INDEX IF NOT EXISTS idx_external_links_unit ON external_links(unit_id);
CREATE INDEX IF NOT EXISTS idx_external_links_lookup ON external_links(provider, kind, repo, number);

CREATE TABLE IF NOT EXISTS webhook_deliveries (
  id TEXT PRIMARY KEY,
  project_id TEXT NOT NULL,
  rule_id TEXT NOT NULL DEFAULT '',
  direction TEXT NOT NULL DEFAULT 'inbound',
  provider TEXT NOT NULL,
  event_type TEXT NOT NULL,
  delivery_key TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL,
  http_status INTEGER NOT NULL DEFAULT 0,
  attempts INTEGER NOT NULL DEFAULT 1,
  max_attempts INTEGER NOT NULL DEFAULT 3,
  next_retry_at TEXT NOT NULL DEFAULT '',
  unit_uid TEXT NOT NULL DEFAULT '',
  target_url TEXT NOT NULL DEFAULT '',
  summary TEXT NOT NULL DEFAULT '',
  payload_excerpt TEXT NOT NULL DEFAULT '',
  error_text TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_webhook_deliveries_created ON webhook_deliveries(created_at DESC);
CREATE INDEX IF NOT EXISTS idx_webhook_deliveries_retry ON webhook_deliveries(status, next_retry_at);
CREATE INDEX IF NOT EXISTS idx_webhook_deliveries_key ON webhook_deliveries(delivery_key);
`

// WebhookRule configures inbound/outbound GitHub or Gitea event handling.
type WebhookRule struct {
	ID           string `json:"id"`
	ProjectID    string `json:"project_id"`
	Provider     string `json:"provider"`   // github | gitea
	EventType    string `json:"event_type"` // pull_request | push | issues | issue_comment | *
	Enabled      bool   `json:"enabled"`
	RepoFilter   string `json:"repo_filter,omitempty"`
	TargetURL    string `json:"target_url,omitempty"`
	SecretSealed string `json:"-"` // NEVER serialized to API JSON
	SecretHint   string `json:"secret_hint,omitempty"`
	HasSecret    bool   `json:"has_secret"`
	ActionMode   string `json:"action_mode"` // link_only | move_to_active | move_to_review
	CreatedBy    string `json:"created_by,omitempty"`
	CreatedAt    string `json:"created_at"`
	UpdatedAt    string `json:"updated_at"`
}

// WebhookDelivery records one inbound or outbound webhook attempt and retry state.
type WebhookDelivery struct {
	ID             string `json:"id"`
	ProjectID      string `json:"project_id"`
	RuleID         string `json:"rule_id,omitempty"`
	Direction      string `json:"direction"` // inbound | outbound
	Provider       string `json:"provider"`
	EventType      string `json:"event_type"`
	DeliveryKey    string `json:"delivery_key,omitempty"`
	Status         string `json:"status"`
	HTTPStatus     int    `json:"http_status,omitempty"`
	Attempts       int    `json:"attempts"`
	MaxAttempts    int    `json:"max_attempts"`
	NextRetryAt    string `json:"next_retry_at,omitempty"`
	UnitUID        string `json:"unit_uid,omitempty"`
	TargetURL      string `json:"target_url,omitempty"`
	Summary        string `json:"summary,omitempty"`
	PayloadExcerpt string `json:"payload_excerpt,omitempty"`
	ErrorText      string `json:"error_text,omitempty"`
	CreatedAt      string `json:"created_at"`
	UpdatedAt      string `json:"updated_at"`
}

func hasWebhookTable(ctx context.Context, q sqlitedb.Querier, name string) (bool, error) {
	_, ok, err := sqlitedb.QueryOne(ctx, q, "SELECT 1 FROM sqlite_master WHERE type='table' AND name=?", name)
	return ok, err
}

func ensureWebhookTables(ctx context.Context, q sqlitedb.Querier) error {
	_, err := q.ExecContext(ctx, webhooksSchema)
	return err
}

// ValidateWebhookActionMode enforces the strict non-auto-done governance red line.
func ValidateWebhookActionMode(mode string) (string, error) {
	m := strings.ToLower(strings.TrimSpace(mode))
	if m == "" {
		return WebhookActionLinkOnly, nil
	}
	switch m {
	case WebhookActionLinkOnly, WebhookActionMoveToActive, WebhookActionMoveToReview:
		return m, nil
	case "done", "move_to_done", "auto_done", "approve", "auto_approve":
		return "", ErrWebhookForbiddenDone
	default:
		return "", storeErr("action_mode must be link_only, move_to_active, or move_to_review")
	}
}

func normalizeWebhookProvider(p string) (string, error) {
	s := strings.ToLower(strings.TrimSpace(p))
	if s != WebhookProviderGitHub && s != WebhookProviderGitea {
		return "", storeErr("provider must be github or gitea")
	}
	return s, nil
}

func normalizeWebhookEventType(e string) (string, error) {
	s := strings.ToLower(strings.TrimSpace(e))
	switch s {
	case "pull_request", "push", "issues", "issue_comment", "*":
		return s, nil
	default:
		return "", storeErr("event_type must be pull_request, push, issues, issue_comment, or *")
	}
}

func webhookRuleFromRow(r sqlitedb.Row) WebhookRule {
	sealed := r.Str("secret_sealed")
	return WebhookRule{
		ID: r.Str("id"), ProjectID: r.Str("project_id"), Provider: r.Str("provider"),
		EventType: r.Str("event_type"), Enabled: r.Int("enabled") != 0,
		RepoFilter: r.Str("repo_filter"), TargetURL: r.Str("target_url"),
		SecretSealed: sealed, SecretHint: r.Str("secret_hint"), HasSecret: sealed != "",
		ActionMode: r.Str("action_mode"), CreatedBy: r.Str("created_by"),
		CreatedAt: r.Str("created_at"), UpdatedAt: r.Str("updated_at"),
	}
}

// CreateWebhookRule inserts a new webhook rule, enforcing UNIQUE(project_id, provider, event_type).
func (s *Store) CreateWebhookRule(ctx context.Context, rule WebhookRule, actor string) (WebhookRule, error) {
	prov, err := normalizeWebhookProvider(rule.Provider)
	if err != nil {
		return WebhookRule{}, err
	}
	ev, err := normalizeWebhookEventType(rule.EventType)
	if err != nil {
		return WebhookRule{}, err
	}
	mode, err := ValidateWebhookActionMode(rule.ActionMode)
	if err != nil {
		return WebhookRule{}, err
	}
	pid := strings.TrimSpace(rule.ProjectID)
	if pid == "" {
		return WebhookRule{}, storeErr("project_id is required")
	}
	now := clock.Now().UTC().Format(time.RFC3339)
	if strings.TrimSpace(rule.ID) == "" {
		rule.ID = "whr_" + rnd.Hex("webhook-rule", 6)
	}
	rule.ProjectID, rule.Provider, rule.EventType, rule.ActionMode = pid, prov, ev, mode
	rule.RepoFilter, rule.TargetURL = strings.TrimSpace(rule.RepoFilter), strings.TrimSpace(rule.TargetURL)
	rule.CreatedBy, rule.CreatedAt, rule.UpdatedAt = strings.TrimSpace(actor), now, now
	rule.HasSecret = rule.SecretSealed != ""
	en := 0
	if rule.Enabled {
		en = 1
	}
	err = s.write(ctx, func(w *wtx) error {
		if err := ensureWebhookTables(ctx, w.q); err != nil {
			return err
		}
		_, dup, err := sqlitedb.QueryOne(ctx, w.q,
			"SELECT id FROM webhook_rules WHERE project_id=? AND provider=? AND event_type=?", pid, prov, ev)
		if err != nil {
			return err
		}
		if dup {
			return ErrWebhookRuleExists
		}
		_, err = w.q.ExecContext(ctx,
			`INSERT INTO webhook_rules(id, project_id, provider, event_type, enabled, repo_filter, target_url, secret_sealed, secret_hint, action_mode, created_by, created_at, updated_at)
			 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			rule.ID, rule.ProjectID, rule.Provider, rule.EventType, en, rule.RepoFilter, rule.TargetURL,
			rule.SecretSealed, rule.SecretHint, rule.ActionMode, rule.CreatedBy, rule.CreatedAt, rule.UpdatedAt)
		if err != nil {
			if strings.Contains(strings.ToLower(err.Error()), "unique") {
				return ErrWebhookRuleExists
			}
			return err
		}
		return w.log(actor, "webhook.rule.create", nil, pyjson.NewObject(
			"id", rule.ID, "provider", rule.Provider, "event_type", rule.EventType, "action_mode", rule.ActionMode))
	})
	return rule, err
}

// UpdateWebhookRule updates an existing webhook rule (preserving secret_sealed if empty).
func (s *Store) UpdateWebhookRule(ctx context.Context, rule WebhookRule, actor string) (WebhookRule, error) {
	if strings.TrimSpace(rule.ID) == "" {
		return WebhookRule{}, storeErr("rule id is required")
	}
	prov, err := normalizeWebhookProvider(rule.Provider)
	if err != nil {
		return WebhookRule{}, err
	}
	ev, err := normalizeWebhookEventType(rule.EventType)
	if err != nil {
		return WebhookRule{}, err
	}
	mode, err := ValidateWebhookActionMode(rule.ActionMode)
	if err != nil {
		return WebhookRule{}, err
	}
	now := clock.Now().UTC().Format(time.RFC3339)
	var out WebhookRule
	err = s.write(ctx, func(w *wtx) error {
		if err := ensureWebhookTables(ctx, w.q); err != nil {
			return err
		}
		curRow, ok, err := sqlitedb.QueryOne(ctx, w.q, "SELECT * FROM webhook_rules WHERE id=?", rule.ID)
		if err != nil {
			return err
		}
		if !ok {
			return storeErr("webhook rule not found: %s", rule.ID)
		}
		cur := webhookRuleFromRow(curRow)
		dupRow, dup, err := sqlitedb.QueryOne(ctx, w.q,
			"SELECT id FROM webhook_rules WHERE project_id=? AND provider=? AND event_type=? AND id<>?",
			cur.ProjectID, prov, ev, cur.ID)
		if err != nil {
			return err
		}
		if dup && dupRow.Str("id") != cur.ID {
			return ErrWebhookRuleExists
		}
		sealed, hint := cur.SecretSealed, cur.SecretHint
		if rule.SecretSealed != "" {
			sealed, hint = rule.SecretSealed, rule.SecretHint
		}
		en := 0
		if rule.Enabled {
			en = 1
		}
		_, err = w.q.ExecContext(ctx,
			`UPDATE webhook_rules SET provider=?, event_type=?, enabled=?, repo_filter=?, target_url=?,
			 secret_sealed=?, secret_hint=?, action_mode=?, updated_at=? WHERE id=?`,
			prov, ev, en, strings.TrimSpace(rule.RepoFilter), strings.TrimSpace(rule.TargetURL),
			sealed, hint, mode, now, cur.ID)
		if err != nil {
			return err
		}
		out = WebhookRule{
			ID: cur.ID, ProjectID: cur.ProjectID, Provider: prov, EventType: ev, Enabled: rule.Enabled,
			RepoFilter: strings.TrimSpace(rule.RepoFilter), TargetURL: strings.TrimSpace(rule.TargetURL),
			SecretSealed: sealed, SecretHint: hint, HasSecret: sealed != "", ActionMode: mode,
			CreatedBy: cur.CreatedBy, CreatedAt: cur.CreatedAt, UpdatedAt: now,
		}
		return w.log(actor, "webhook.rule.update", nil, pyjson.NewObject("id", out.ID, "provider", prov, "event_type", ev))
	})
	return out, err
}

// DeleteWebhookRule deletes a webhook rule by ID.
func (s *Store) DeleteWebhookRule(ctx context.Context, id, actor string) error {
	return s.write(ctx, func(w *wtx) error {
		has, err := hasWebhookTable(ctx, w.q, "webhook_rules")
		if err != nil || !has {
			return storeErr("webhook rule not found: %s", id)
		}
		res, err := w.q.ExecContext(ctx, "DELETE FROM webhook_rules WHERE id=?", strings.TrimSpace(id))
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		if n == 0 {
			return storeErr("webhook rule not found: %s", id)
		}
		return w.log(actor, "webhook.rule.delete", nil, pyjson.NewObject("id", id))
	})
}

// ListWebhookRules returns all webhook rules stored in this project.
func (s *Store) ListWebhookRules(ctx context.Context) ([]WebhookRule, error) {
	out := []WebhookRule{}
	err := s.read(ctx, func(q sqlitedb.Querier) error {
		has, err := hasWebhookTable(ctx, q, "webhook_rules")
		if err != nil || !has {
			return err
		}
		rows, err := sqlitedb.Query(ctx, q, "SELECT * FROM webhook_rules ORDER BY provider, event_type")
		if err != nil {
			return err
		}
		for _, r := range rows {
			out = append(out, webhookRuleFromRow(r))
		}
		return nil
	})
	return out, err
}

// FindMatchingWebhookRule returns the enabled rule matching (provider, eventType) or wildcard "*".
func (s *Store) FindMatchingWebhookRule(ctx context.Context, provider, eventType string) (*WebhookRule, error) {
	var found *WebhookRule
	err := s.read(ctx, func(q sqlitedb.Querier) error {
		has, err := hasWebhookTable(ctx, q, "webhook_rules")
		if err != nil || !has {
			return err
		}
		r, ok, err := sqlitedb.QueryOne(ctx, q,
			`SELECT * FROM webhook_rules WHERE provider=? AND event_type IN (?, '*') AND enabled=1
			 ORDER BY CASE WHEN event_type=? THEN 0 ELSE 1 END LIMIT 1`,
			strings.ToLower(provider), strings.ToLower(eventType), strings.ToLower(eventType))
		if err != nil || !ok {
			return err
		}
		rule := webhookRuleFromRow(r)
		found = &rule
		return nil
	})
	return found, err
}

// RecordWebhookDelivery persists an inbound or outbound webhook delivery log row.
func (s *Store) RecordWebhookDelivery(ctx context.Context, d WebhookDelivery) (WebhookDelivery, error) {
	now := clock.Now().UTC().Format(time.RFC3339)
	if strings.TrimSpace(d.ID) == "" {
		d.ID = "whd_" + rnd.Hex("webhook-delivery", 6)
	}
	if d.Direction == "" {
		d.Direction = "inbound"
	}
	if d.Attempts <= 0 {
		d.Attempts = 1
	}
	if d.MaxAttempts <= 0 {
		d.MaxAttempts = 3
	}
	d.CreatedAt, d.UpdatedAt = now, now
	err := s.write(ctx, func(w *wtx) error {
		if err := ensureWebhookTables(ctx, w.q); err != nil {
			return err
		}
		_, err := w.q.ExecContext(ctx,
			`INSERT INTO webhook_deliveries(
				id, project_id, rule_id, direction, provider, event_type, delivery_key, status,
				http_status, attempts, max_attempts, next_retry_at, unit_uid, target_url,
				summary, payload_excerpt, error_text, created_at, updated_at
			) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			d.ID, d.ProjectID, d.RuleID, d.Direction, d.Provider, d.EventType, d.DeliveryKey, d.Status,
			d.HTTPStatus, d.Attempts, d.MaxAttempts, d.NextRetryAt, d.UnitUID, d.TargetURL,
			d.Summary, d.PayloadExcerpt, d.ErrorText, d.CreatedAt, d.UpdatedAt)
		return err
	})
	return d, err
}

// UpdateWebhookDelivery updates delivery status, retry count, and next_retry_at.
func (s *Store) UpdateWebhookDelivery(ctx context.Context, id, status string, httpStatus, attempts int, nextRetryAt, errorText string) error {
	now := clock.Now().UTC().Format(time.RFC3339)
	return s.write(ctx, func(w *wtx) error {
		has, err := hasWebhookTable(ctx, w.q, "webhook_deliveries")
		if err != nil || !has {
			return storeErr("webhook delivery not found: %s", id)
		}
		_, err = w.q.ExecContext(ctx,
			`UPDATE webhook_deliveries SET status=?, http_status=?, attempts=?, next_retry_at=?, error_text=?, updated_at=? WHERE id=?`,
			status, httpStatus, attempts, nextRetryAt, errorText, now, id)
		return err
	})
}

func deliveryFromRow(r sqlitedb.Row) WebhookDelivery {
	return WebhookDelivery{
		ID: r.Str("id"), ProjectID: r.Str("project_id"), RuleID: r.Str("rule_id"),
		Direction: r.Str("direction"), Provider: r.Str("provider"), EventType: r.Str("event_type"),
		DeliveryKey: r.Str("delivery_key"), Status: r.Str("status"),
		HTTPStatus: int(r.Int("http_status")), Attempts: int(r.Int("attempts")),
		MaxAttempts: int(r.Int("max_attempts")), NextRetryAt: r.Str("next_retry_at"),
		UnitUID: r.Str("unit_uid"), TargetURL: r.Str("target_url"), Summary: r.Str("summary"),
		PayloadExcerpt: r.Str("payload_excerpt"), ErrorText: r.Str("error_text"),
		CreatedAt: r.Str("created_at"), UpdatedAt: r.Str("updated_at"),
	}
}

// GetWebhookDelivery retrieves a single delivery row by ID.
func (s *Store) GetWebhookDelivery(ctx context.Context, id string) (*WebhookDelivery, error) {
	var out *WebhookDelivery
	err := s.read(ctx, func(q sqlitedb.Querier) error {
		has, err := hasWebhookTable(ctx, q, "webhook_deliveries")
		if err != nil || !has {
			return err
		}
		r, ok, err := sqlitedb.QueryOne(ctx, q, "SELECT * FROM webhook_deliveries WHERE id=?", strings.TrimSpace(id))
		if err != nil || !ok {
			return err
		}
		d := deliveryFromRow(r)
		out = &d
		return nil
	})
	return out, err
}

// ListWebhookDeliveries returns the newest webhook delivery logs.
func (s *Store) ListWebhookDeliveries(ctx context.Context, limit int) ([]WebhookDelivery, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	out := []WebhookDelivery{}
	err := s.read(ctx, func(q sqlitedb.Querier) error {
		has, err := hasWebhookTable(ctx, q, "webhook_deliveries")
		if err != nil || !has {
			return err
		}
		rows, err := sqlitedb.Query(ctx, q, "SELECT * FROM webhook_deliveries ORDER BY created_at DESC LIMIT ?", limit)
		if err != nil {
			return err
		}
		for _, r := range rows {
			out = append(out, deliveryFromRow(r))
		}
		return nil
	})
	return out, err
}

// DueWebhookRetries returns outbound deliveries ready for retry at now.
func (s *Store) DueWebhookRetries(ctx context.Context, now time.Time, limit int) ([]WebhookDelivery, error) {
	if limit <= 0 {
		limit = 20
	}
	out := []WebhookDelivery{}
	nowStr := now.UTC().Format(time.RFC3339)
	err := s.read(ctx, func(q sqlitedb.Querier) error {
		has, err := hasWebhookTable(ctx, q, "webhook_deliveries")
		if err != nil || !has {
			return err
		}
		rows, err := sqlitedb.Query(ctx, q,
			`SELECT * FROM webhook_deliveries
			 WHERE direction='outbound' AND status=? AND attempts < max_attempts AND (next_retry_at='' OR next_retry_at <= ?)
			 ORDER BY created_at ASC LIMIT ?`,
			DeliveryStatusRetryPending, nowStr, limit)
		if err != nil {
			return err
		}
		for _, r := range rows {
			out = append(out, deliveryFromRow(r))
		}
		return nil
	})
	return out, err
}
