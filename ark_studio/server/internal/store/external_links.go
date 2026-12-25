// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

package store

// Go only (T-0762 / P1-2): external PR/Issue links hydrated onto units,
// 3-priority PR -> task matching, multi-PR all-merged check, and strict
// non-auto-done progress sync.

import (
	"context"
	"regexp"
	"strings"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/platform/clock"
	"arkstudio/go/internal/sqlitedb"
)

// ExternalLink attaches a GitHub/Gitea PR, Issue, or commit to an ARK unit.
type ExternalLink struct {
	ID       int64  `json:"id"`
	UnitID   int64  `json:"-"`
	UnitUID  string `json:"unit_uid,omitempty"`
	Provider string `json:"provider"` // github | gitea
	Kind     string `json:"kind"`     // pr | issue | commit
	Repo     string `json:"repo"`
	Number   int64  `json:"number"`
	Title    string `json:"title,omitempty"`
	State    string `json:"state"` // open | merged | closed
	URL      string `json:"url"`
	Author   string `json:"author,omitempty"`
	HeadRef  string `json:"head_ref,omitempty"`
	SyncedAt string `json:"synced_at"`
}

// Object encodes ExternalLink for unit hydration JSON.
func (l ExternalLink) Object() *pyjson.Object {
	o := pyjson.NewObject(
		"provider", l.Provider,
		"kind", l.Kind,
		"repo", l.Repo,
		"number", l.Number,
		"state", l.State,
		"url", l.URL,
		"synced_at", l.SyncedAt,
	)
	if l.Title != "" {
		o.Set("title", l.Title)
	}
	if l.Author != "" {
		o.Set("author", l.Author)
	}
	if l.HeadRef != "" {
		o.Set("head_ref", l.HeadRef)
	}
	return o
}

// UpsertExternalLink attaches or refreshes a PR/Issue/commit badge on unitRef.
func (s *Store) UpsertExternalLink(ctx context.Context, unitRef string, link ExternalLink, actor string) (ExternalLink, error) {
	now := clock.Now().UTC().Format(time.RFC3339)
	link.Provider = strings.ToLower(strings.TrimSpace(link.Provider))
	link.Kind = strings.ToLower(strings.TrimSpace(link.Kind))
	link.Repo = strings.TrimSpace(link.Repo)
	link.State = strings.ToLower(strings.TrimSpace(link.State))
	if link.State == "" {
		link.State = "open"
	}
	link.SyncedAt = now
	err := s.write(ctx, func(w *wtx) error {
		if err := ensureWebhookTables(ctx, w.q); err != nil {
			return err
		}
		row, err := unitRow(ctx, w.q, unitRef)
		if err != nil {
			return err
		}
		unitID := row.Int("id")
		link.UnitID = unitID
		link.UnitUID = row.Str("uid")
		_, err = w.q.ExecContext(ctx,
			`INSERT INTO external_links(unit_id, provider, kind, repo, number, title, state, url, author, head_ref, synced_at)
			 VALUES(?,?,?,?,?,?,?,?,?,?,?)
			 ON CONFLICT(unit_id, provider, kind, repo, number) DO UPDATE SET
			   title=CASE WHEN excluded.title<>'' THEN excluded.title ELSE external_links.title END,
			   state=excluded.state,
			   url=CASE WHEN excluded.url<>'' THEN excluded.url ELSE external_links.url END,
			   author=CASE WHEN excluded.author<>'' THEN excluded.author ELSE external_links.author END,
			   head_ref=CASE WHEN excluded.head_ref<>'' THEN excluded.head_ref ELSE external_links.head_ref END,
			   synced_at=excluded.synced_at`,
			unitID, link.Provider, link.Kind, link.Repo, link.Number, link.Title, link.State, link.URL, link.Author, link.HeadRef, link.SyncedAt)
		if err != nil {
			return err
		}
		w.units = append(w.units, unitID)
		return w.log(actor, "webhook.link", unitID, pyjson.NewObject(
			"uid", link.UnitUID, "provider", link.Provider, "kind", link.Kind,
			"repo", link.Repo, "number", link.Number, "state", link.State))
	})
	return link, err
}

// externalLinksFor hydrates external_links onto units during Store.hydrateWith.
func externalLinksFor(ctx context.Context, q sqlitedb.Querier, idList []any) (map[int64][]any, error) {
	out := map[int64][]any{}
	if len(idList) == 0 {
		return out, nil
	}
	has, err := hasWebhookTable(ctx, q, "external_links")
	if err != nil || !has {
		return out, err
	}
	rows, err := groupRows(ctx, q, "SELECT * FROM external_links WHERE unit_id IN ({marks}) ORDER BY id ASC", idList)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		uid := r.Int("unit_id")
		l := ExternalLink{
			ID: r.Int("id"), UnitID: uid, Provider: r.Str("provider"), Kind: r.Str("kind"),
			Repo: r.Str("repo"), Number: r.Int("number"), Title: r.Str("title"),
			State: r.Str("state"), URL: r.Str("url"), Author: r.Str("author"),
			HeadRef: r.Str("head_ref"), SyncedAt: r.Str("synced_at"),
		}
		out[uid] = append(out[uid], l.Object())
	}
	return out, nil
}

// AllPRsMergedForUnit inspects every PR external_link attached to unitRef and
// reports (totalPRs, mergedPRs, allMerged).
func (s *Store) AllPRsMergedForUnit(ctx context.Context, unitRef string) (totalPRs, mergedPRs int, allMerged bool, err error) {
	err = s.read(ctx, func(q sqlitedb.Querier) error {
		has, err := hasWebhookTable(ctx, q, "external_links")
		if err != nil || !has {
			return err
		}
		row, err := unitRow(ctx, q, unitRef)
		if err != nil {
			return err
		}
		rows, err := sqlitedb.Query(ctx, q,
			"SELECT state FROM external_links WHERE unit_id=? AND kind='pr'", row.Int("id"))
		if err != nil {
			return err
		}
		totalPRs = len(rows)
		for _, r := range rows {
			if strings.EqualFold(r.Str("state"), "merged") {
				mergedPRs++
			}
		}
		allMerged = totalPRs > 0 && mergedPRs == totalPRs
		return nil
	})
	return totalPRs, mergedPRs, allMerged, err
}

var (
	reARKUID   = regexp.MustCompile(`\b([A-Z]{1,3}-\d{1,6})\b`)
	reIssueRef = regexp.MustCompile(`(?i)(?:close[sd]?|fix(?:e[sd])?|resolve[sd]?)\s+#(\d+)|#(\d+)`)
)

// ResolveWebhookUnit implements 3-priority PR/Issue -> ARK unit resolution:
//
//	Priority 1: Explicit ARK UID (e.g. T-0762) in branch name, title, or body/commit text
//	Priority 2: Referenced issue number (#N / Fixes #N) mapped via external_links(kind='issue')
//	Priority 3: Existing external_links(provider, kind, repo, number) already bound to a unit
func (s *Store) ResolveWebhookUnit(ctx context.Context, provider, kind, repo string, number int64, headRef, title, bodyText string) (unitUID string, priority int, err error) {
	err = s.read(ctx, func(q sqlitedb.Querier) error {
		for _, text := range []string{headRef, title, bodyText} {
			for _, m := range reARKUID.FindAllStringSubmatch(text, 10) {
				cand := strings.ToUpper(m[1])
				row, ok, qerr := sqlitedb.QueryOne(ctx, q,
					"SELECT uid FROM units WHERE upper(uid)=? AND COALESCE(archived,0)=0", cand)
				if qerr == nil && ok {
					unitUID, priority = row.Str("uid"), 1
					return nil
				}
			}
		}
		has, herr := hasWebhookTable(ctx, q, "external_links")
		if herr != nil || !has {
			return herr
		}
		for _, text := range []string{title, bodyText} {
			for _, m := range reIssueRef.FindAllStringSubmatch(text, 10) {
				numStr := m[1]
				if numStr == "" {
					numStr = m[2]
				}
				if numStr == "" {
					continue
				}
				r, ok, qerr := sqlitedb.QueryOne(ctx, q,
					`SELECT u.uid FROM external_links e JOIN units u ON u.id=e.unit_id
					 WHERE e.provider=? AND e.kind='issue' AND e.repo=? AND e.number=CAST(? AS INTEGER)
					   AND COALESCE(u.archived,0)=0 LIMIT 1`,
					strings.ToLower(provider), repo, numStr)
				if qerr == nil && ok {
					unitUID, priority = r.Str("uid"), 2
					return nil
				}
			}
		}
		if number > 0 {
			r, ok, qerr := sqlitedb.QueryOne(ctx, q,
				`SELECT u.uid FROM external_links e JOIN units u ON u.id=e.unit_id
				 WHERE e.provider=? AND e.kind=? AND e.repo=? AND e.number=?
				   AND COALESCE(u.archived,0)=0 LIMIT 1`,
				strings.ToLower(provider), strings.ToLower(kind), repo, number)
			if qerr == nil && ok {
				unitUID, priority = r.Str("uid"), 3
				return nil
			}
		}
		return nil
	})
	return unitUID, priority, err
}

// WebhookSyncResult reports the exact safe mutation performed on a unit by a webhook.
type WebhookSyncResult struct {
	UnitUID       string
	PrevStatus    string
	NewStatus     string
	StatusChanged bool
}

// ApplyWebhookSync appends a dated progress line to unitRef and optionally performs
// a SAFE status transition (open -> active, or open|active -> review with review_note).
// HARD RED LINE: NEVER sets status to "done" and NEVER auto-approves a "review" unit.
func (s *Store) ApplyWebhookSync(ctx context.Context, unitRef, progressLine, desiredStatus, reviewNote, actor string) (WebhookSyncResult, error) {
	desired := strings.ToLower(strings.TrimSpace(desiredStatus))
	if desired == "done" || desired == "abandoned" || desired == "archived" {
		return WebhookSyncResult{}, ErrWebhookForbiddenDone
	}
	if desired != "" && desired != "active" && desired != "review" {
		return WebhookSyncResult{}, storeErr("invalid webhook target status: %s", desired)
	}
	u, err := s.GetUnit(ctx, unitRef)
	if err != nil {
		return WebhookSyncResult{}, err
	}
	uid := pyjson.Str(u.Value("uid"))
	curStatus := strings.ToLower(pyjson.Str(u.Value("status")))
	out := WebhookSyncResult{UnitUID: uid, PrevStatus: curStatus, NewStatus: curStatus}

	body := ""
	if b, ok := u.Value("body").(string); ok {
		body = b
	}
	if strings.TrimSpace(progressLine) != "" {
		line := "- " + strings.TrimSpace(progressLine)
		if strings.Contains(body, "## 进展") || strings.Contains(body, "## Progress") {
			body = strings.TrimRight(body, "\n") + "\n" + line + "\n"
		} else if strings.TrimSpace(body) == "" {
			body = "## Progress\n\n" + line + "\n"
		} else {
			body = strings.TrimRight(body, "\n") + "\n\n## Progress\n\n" + line + "\n"
		}
	}

	// Strictly forbid transitioning review/done/abandoned units via webhook.
	nextStatus := curStatus
	if curStatus == "open" && desired == "active" {
		nextStatus = "active"
	} else if (curStatus == "open" || curStatus == "active") && desired == "review" {
		nextStatus = "review"
	}
	patch := pyjson.NewObject()
	if strings.TrimSpace(progressLine) != "" {
		patch.Set("body", body)
	}
	if nextStatus != curStatus {
		out.NewStatus, out.StatusChanged = nextStatus, true
		patch.Set("status", nextStatus)
		if nextStatus == "review" {
			note := strings.TrimSpace(reviewNote)
			if note == "" {
				note = "All linked PRs merged via webhook; ready for human acceptance review."
			}
			patch.Set("review_note", note)
		}
	}
	if patch.Len() > 0 {
		if _, err := s.UpdateUnit(ctx, uid, patch, actor, Who{}); err != nil {
			return WebhookSyncResult{}, err
		}
	}
	_ = s.LogActivity(ctx, actor, "webhook.sync", nil, pyjson.NewObject(
		"uid", uid, "prev_status", curStatus, "new_status", out.NewStatus, "summary", strings.TrimSpace(progressLine)))
	return out, nil
}
