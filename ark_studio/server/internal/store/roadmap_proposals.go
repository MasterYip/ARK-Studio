// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package store

// Roadmap proposals (Go only, T-0866): every change to the live roadmap,
// whether proposed by a scheduled task, the interactive Assistant or a
// coding agent, is first staged here together with a review artifact unit.
// A person accepts the card on Map > Roadmap; only the dedicated acceptance
// path writes project_roadmap and closes the unit.  The table is created
// lazily, like project_roadmap, so projects that never get a proposal keep
// the frozen schema.  Rollback of this version leaves proposals row-only and
// fail-closed: no live roadmap is changed by staging.

import (
	"context"
	"errors"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
	"arkstudio/go/internal/platform/clock"
	"arkstudio/go/internal/rnd"
	"arkstudio/go/internal/sqlitedb"
)

const (
	RoadmapSourceSchedule  = "schedule"
	RoadmapSourceAgent     = "agent"
	RoadmapSourceAssistant = "assistant"

	RoadmapStatusPending    = "pending"
	RoadmapStatusApplied    = "applied"
	RoadmapStatusSuperseded = "superseded"
	RoadmapStatusRejected   = "rejected"

	// AutoApproveNeverTag makes roadmap proposal cards human-only in the
	// personal auto-approval engine (defense in depth with the hard redline).
	AutoApproveNeverTag = "auto-approve:never"

	// RoadmapProposalKeep is how many finished proposals are kept per
	// (source_kind, source_id, scope).
	RoadmapProposalKeep = 100
)

// RoadmapProposal unit errors (HTTP 409 on the unit update routes).
const (
	RoadmapUseAcceptCardCode     = "ROADMAP_USE_ACCEPT_CARD"
	RoadmapProposalProtectedCode = "ROADMAP_PROPOSAL_PROTECTED"
)

// RoadmapProposalError is an external attempt to close or tamper with an
// unapplied roadmap proposal unit through the generic unit API.
type RoadmapProposalError struct {
	Status  int
	Code    string
	Message string
}

func (e *RoadmapProposalError) Error() string { return e.Message }

var (
	// ErrRoadmapProposalNotFound: no proposal row with that id (legacy fallback may still find it).
	ErrRoadmapProposalNotFound = errors.New("roadmap proposal not found")
	// ErrRoadmapProposalSupersededOrRejected: the proposal was replaced or rejected.
	ErrRoadmapProposalSupersededOrRejected = errors.New("this roadmap proposal was superseded or rejected; preview the current proposal on Map > Roadmap")
	// ErrRoadmapReviewClosed: the proposal's review unit is no longer waiting for acceptance.
	ErrRoadmapReviewClosed = errors.New("the review unit is not waiting for acceptance")
)

const roadmapProposalsSchema = `CREATE TABLE IF NOT EXISTS roadmap_proposals(
  id TEXT PRIMARY KEY,
  source_kind TEXT NOT NULL,
  source_id TEXT NOT NULL DEFAULT '',
  source_name TEXT NOT NULL DEFAULT '',
  scope TEXT NOT NULL DEFAULT '',
  base_revision INTEGER NOT NULL DEFAULT 0,
  doc TEXT NOT NULL,
  summary TEXT NOT NULL DEFAULT '',
  review_unit TEXT NOT NULL DEFAULT '',
  created_by TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL DEFAULT '',
  applied_at TEXT NOT NULL DEFAULT '',
  applied_revision INTEGER NOT NULL DEFAULT 0,
  applied_scope TEXT NOT NULL DEFAULT '',
  scopes_json TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL DEFAULT 'pending'
);
CREATE UNIQUE INDEX IF NOT EXISTS roadmap_proposals_pending_key
  ON roadmap_proposals(source_kind, source_id, scope) WHERE status='pending';
CREATE INDEX IF NOT EXISTS roadmap_proposals_review_unit
  ON roadmap_proposals(review_unit);
CREATE INDEX IF NOT EXISTS roadmap_proposals_status
  ON roadmap_proposals(status, updated_at);`

// RoadmapProposalScope is one scope/document pair of a proposal.  A schedule
// run may carry several scopes accepted atomically; agent and Assistant
// proposals carry one scope per record.
type RoadmapProposalScope struct {
	Scope        string
	BaseRevision int64
	Doc          *pyjson.Object
}

// RoadmapProposal is one row of roadmap_proposals.
type RoadmapProposal struct {
	ID              string
	SourceKind      string
	SourceID        string
	SourceName      string
	Scope           string
	BaseRevision    int64
	Doc             *pyjson.Object
	Summary         string
	ReviewUnit      string
	Scopes          []RoadmapProposalScope
	CreatedBy       string
	CreatedAt       string
	UpdatedAt       string
	AppliedAt       string
	AppliedRevision int64
	AppliedScope    string
	Status          string
}

// RoadmapProposalStage is the input of StageRoadmapProposal.  The server
// builds the unit title/body/note; the store creates or updates the review
// unit and the proposal row in one transaction, validating every scope
// against the live roadmap revision.
type RoadmapProposalStage struct {
	ID           string
	SourceKind   string
	SourceID     string
	SourceName   string
	Scope        string
	BaseRevision int64
	Doc          *pyjson.Object
	Scopes       []RoadmapProposalScope
	Summary      string
	UnitTitle    string
	UnitBody     string
	UnitNote     string
	Assignee     string
	Actor        string
	Who          Who
	Origin       string
}

// RoadmapProposalStageResult is what StageRoadmapProposal produced.
type RoadmapProposalStageResult struct {
	Proposal *RoadmapProposal
	Unit     *pyjson.Object
	Warnings []string
	Created  bool
}

func roadmapProposalTimestamp() string {
	return clock.Now().UTC().Format("2006-01-02T15:04:05Z")
}

func validRoadmapProposalID(id string) bool {
	return strings.HasPrefix(id, "sr_") && len(id) > 3 && !strings.ContainsAny(id, "/\\.")
}

func validRoadmapSourceKind(kind string) bool {
	switch kind {
	case RoadmapSourceSchedule, RoadmapSourceAgent, RoadmapSourceAssistant:
		return true
	}
	return false
}

func roadmapProposalsTable(ctx context.Context, q sqlitedb.Querier) error {
	_, err := q.ExecContext(ctx, roadmapProposalsSchema)
	return err
}

func hasRoadmapProposalsTable(ctx context.Context, q sqlitedb.Querier) (bool, error) {
	_, ok, err := sqlitedb.QueryOne(ctx, q, "SELECT 1 FROM sqlite_master WHERE type='table' AND name='roadmap_proposals'")
	return ok, err
}

func encodeRoadmapProposalScopes(scopes []RoadmapProposalScope) string {
	if len(scopes) == 0 {
		return ""
	}
	list := make([]any, 0, len(scopes))
	for _, sc := range scopes {
		list = append(list, pyjson.NewObject("scope", sc.Scope, "base_revision", sc.BaseRevision, "roadmap", sc.Doc))
	}
	return string(pyjson.Dumps(list))
}

func decodeRoadmapProposalScopes(raw string) []RoadmapProposalScope {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parsed, err := pyjson.Loads(raw)
	if err != nil {
		return nil
	}
	items, _ := parsed.([]any)
	out := make([]RoadmapProposalScope, 0, len(items))
	for _, item := range items {
		o, _ := item.(*pyjson.Object)
		if o == nil {
			continue
		}
		base, _ := o.Value("base_revision").(int64)
		doc, _ := o.Value("roadmap").(*pyjson.Object)
		out = append(out, RoadmapProposalScope{Scope: pyjson.Str(o.Value("scope")), BaseRevision: base, Doc: doc})
	}
	return out
}

func roadmapProposalFromRow(row sqlitedb.Row) *RoadmapProposal {
	p := &RoadmapProposal{
		ID:              row.Str("id"),
		SourceKind:      row.Str("source_kind"),
		SourceID:        row.Str("source_id"),
		SourceName:      row.Str("source_name"),
		Scope:           row.Str("scope"),
		BaseRevision:    row.Int("base_revision"),
		Summary:         row.Str("summary"),
		ReviewUnit:      row.Str("review_unit"),
		CreatedBy:       row.Str("created_by"),
		CreatedAt:       row.Str("created_at"),
		UpdatedAt:       row.Str("updated_at"),
		AppliedAt:       row.Str("applied_at"),
		AppliedRevision: row.Int("applied_revision"),
		AppliedScope:    row.Str("applied_scope"),
		Status:          row.Str("status"),
	}
	if doc, ok := pyjson.LoadsObject(row.Str("doc")); ok {
		p.Doc = doc
	}
	p.Scopes = decodeRoadmapProposalScopes(row.Str("scopes_json"))
	if len(p.Scopes) == 0 && p.Doc != nil {
		p.Scopes = []RoadmapProposalScope{{Scope: p.Scope, BaseRevision: p.BaseRevision, Doc: p.Doc}}
	}
	if p.Status == "" {
		p.Status = RoadmapStatusPending
	}
	return p
}

func roadmapProposalMetaFor(id, sourceKind, sourceID, scope string, base int64, scopes []RoadmapProposalScope) *pyjson.Object {
	list := make([]any, 0, len(scopes))
	for _, sc := range scopes {
		list = append(list, pyjson.NewObject("scope", sc.Scope, "base_revision", sc.BaseRevision))
	}
	meta := pyjson.NewObject("run", id, "task", sourceID, "source_kind", sourceKind,
		"scope", scope, "base_revision", base)
	if len(list) > 0 {
		meta.Set("scopes", list)
	}
	return pyjson.NewObject("roadmap_proposal", meta)
}

// GetRoadmapProposal reads one proposal by id.
func (s *Store) GetRoadmapProposal(ctx context.Context, id string) (*RoadmapProposal, bool, error) {
	var out *RoadmapProposal
	found := false
	err := s.read(ctx, func(q sqlitedb.Querier) error {
		has, err := hasRoadmapProposalsTable(ctx, q)
		if err != nil || !has {
			return err
		}
		row, ok, err := sqlitedb.QueryOne(ctx, q, "SELECT * FROM roadmap_proposals WHERE id=?", id)
		if err != nil || !ok {
			return err
		}
		out, found = roadmapProposalFromRow(row), true
		return nil
	})
	return out, found, err
}

// ListPendingRoadmapProposals lists proposals still awaiting human acceptance,
// newest first.
func (s *Store) ListPendingRoadmapProposals(ctx context.Context) ([]*RoadmapProposal, error) {
	var out []*RoadmapProposal
	err := s.read(ctx, func(q sqlitedb.Querier) error {
		has, err := hasRoadmapProposalsTable(ctx, q)
		if err != nil || !has {
			return err
		}
		rows, err := sqlitedb.Query(ctx, q, "SELECT * FROM roadmap_proposals WHERE status=? ORDER BY updated_at DESC, id DESC",
			RoadmapStatusPending)
		if err != nil {
			return err
		}
		out = make([]*RoadmapProposal, 0, len(rows))
		for _, row := range rows {
			out = append(out, roadmapProposalFromRow(row))
		}
		return nil
	})
	return out, err
}

// roadmapProposalNormalizedScope validates and clean-checks one scope/doc pair
// inside a write transaction.
func (s *Store) roadmapProposalNormalizedScope(ctx context.Context, q sqlitedb.Querier, rawScope string, base int64, doc *pyjson.Object) (RoadmapProposalScope, []string, error) {
	if doc == nil {
		return RoadmapProposalScope{}, nil, storeErr("roadmap is required: {goal, lanes, points}")
	}
	clean, err := cleanRoadmap(doc)
	if err != nil {
		return RoadmapProposalScope{}, nil, err
	}
	sc, err := s.roadmapScopeIn(ctx, q, rawScope)
	if err != nil {
		return RoadmapProposalScope{}, nil, err
	}
	warnings, err := checkRoadmapIn(ctx, q, sc, clean, base)
	if err != nil {
		return RoadmapProposalScope{}, nil, err
	}
	return RoadmapProposalScope{Scope: sc.key, BaseRevision: base, Doc: clean}, warnings, nil
}

func (s *Store) roadmapProposalUnitPatch(w *wtx, unitRef, title, body, note, assignee string, meta *pyjson.Object) (*pyjson.Object, error) {
	row, err := unitRowAny(w.ctx, w.q, unitRef)
	if err != nil {
		return nil, err
	}
	tags, err := tagsOfRow(w.ctx, w.q, row.Int("id"), false)
	if err != nil {
		return nil, err
	}
	if !containsString(tags, AutoApproveNeverTag) {
		tags = append(tags, AutoApproveNeverTag)
	}
	patch := pyjson.NewObject("meta", meta, "review_kind", ReviewKindAcceptance, "review_note", note, "tags", anyStrings(tags))
	if title != "" {
		patch.Set("title", title)
	}
	if body != "" {
		patch.Set("body", body)
	}
	if a := strings.TrimSpace(assignee); a != "" && strings.TrimSpace(row.Str("assignee")) == "" {
		patch.Set("assignee", a)
	}
	return patch, nil
}

// refreshOpenReviewRoundInTx advances the open review round's timestamp and
// metadata when a pending roadmap proposal is updated in place (T-0987), so
// Needs/MyBoard treat the refreshed proposal as new/unseen with a fresh since.
func refreshOpenReviewRoundInTx(w *wtx, unitID int64, body, actor, note, kind string) error {
	ctx, q := w.ctx, w.q
	if err := ensureReviewTables(ctx, q); err != nil {
		return err
	}
	open, ok, err := sqlitedb.QueryOne(ctx, q,
		"SELECT id FROM review_rounds WHERE unit_id=? AND closed_at IS NULL ORDER BY round DESC LIMIT 1", unitID)
	if err != nil {
		return err
	}
	cleanNote := pytext.Strip(strings.ReplaceAll(note, "\r\n", "\n"))
	if !ok {
		return openReviewRound(w, unitID, body, cleanNote, kind, actor, false)
	}
	noteBy := ""
	if cleanNote != "" {
		noteBy = actor
	}
	_, err = q.ExecContext(ctx,
		"UPDATE review_rounds SET opened_at=?, opened_by=?, note=?, note_by=?, kind=? WHERE id=?",
		clock.UTCNow(), actor, cleanNote, noteBy, normalizeReviewKind(kind), open.Int("id"))
	return err
}

// updateRoadmapProposalUnitInTx updates a review card in place through the
// controlled internal path (allowed to change meta/review note) and refreshes
// its open review round so clients see a fresh timestamp and unread state.
func (s *Store) updateRoadmapProposalUnitInTx(w *wtx, unitRef, title, body, note, assignee string, meta *pyjson.Object, actor string, who Who) error {
	patch, err := s.roadmapProposalUnitPatch(w, unitRef, title, body, note, assignee, meta)
	if err != nil {
		return err
	}
	oldCtx := w.ctx
	w.ctx = withRoadmapProposalInternal(oldCtx)
	defer func() { w.ctx = oldCtx }()
	unitID, err := s.updateUnitTx(w, unitRef, patch, actor, who, "Update roadmap proposal")
	if err != nil {
		return err
	}
	return refreshOpenReviewRoundInTx(w, unitID, body, actor, note, ReviewKindAcceptance)
}

// createRoadmapProposalUnitInTx creates a new review artifact unit with the
// roadmap_proposal meta and auto-approve:never tag inside the proposal's
// transaction.
func (s *Store) createRoadmapProposalUnitInTx(ctx context.Context, w *wtx, in RoadmapProposalStage, meta *pyjson.Object) (string, error) {
	origin := in.Origin
	if origin == "" {
		origin = in.SourceKind
	}
	data := pyjson.NewObject(
		"type", "artifact", "title", in.UnitTitle, "body", in.UnitBody,
		"status", "review", "review_kind", ReviewKindAcceptance, "review_note", in.UnitNote,
		"importance", "p3", "origin", origin,
		"tags", []any{AutoApproveNeverTag},
		"meta", meta,
	)
	if a := strings.TrimSpace(in.Assignee); a != "" {
		data.Set("assignee", a)
	}
	unitID, err := s.createUnitIn(ctx, w, data, in.Actor, in.Who)
	if err != nil {
		return "", err
	}
	row, _, err := sqlitedb.QueryOne(ctx, w.q, "SELECT uid FROM units WHERE id=?", unitID)
	if err != nil {
		return "", err
	}
	return row.Str("uid"), nil
}

func (s *Store) pruneRoadmapProposalsInTx(ctx context.Context, q sqlitedb.Querier, sourceKind, sourceID, scope string) error {
	_, err := q.ExecContext(ctx, `DELETE FROM roadmap_proposals WHERE source_kind=? AND source_id=? AND scope=?
		AND status<>? AND id NOT IN (
			SELECT id FROM roadmap_proposals WHERE source_kind=? AND source_id=? AND scope=? AND status<>?
			ORDER BY updated_at DESC, id DESC LIMIT ?)`,
		sourceKind, sourceID, scope, RoadmapStatusPending,
		sourceKind, sourceID, scope, RoadmapStatusPending, RoadmapProposalKeep)
	return err
}

// StageRoadmapProposal validates every scope against the live roadmap and
// stages or updates a pending proposal and its review unit transactionally.
// A new proposal from the same source and scope while the previous one is
// still pending updates that proposal (and review unit) in place, keeping the
// same sr_ id and avoiding duplicate competing cards.
func (s *Store) StageRoadmapProposal(ctx context.Context, in RoadmapProposalStage) (*RoadmapProposalStageResult, error) {
	kind := strings.ToLower(strings.TrimSpace(in.SourceKind))
	if !validRoadmapSourceKind(kind) {
		return nil, storeErr("roadmap proposal source_kind must be schedule, agent or assistant")
	}
	if in.ID != "" && !validRoadmapProposalID(in.ID) {
		return nil, storeErr("roadmap proposal id must start with sr_ and contain no /, \\ or .")
	}
	entries := in.Scopes
	if len(entries) == 0 {
		entries = []RoadmapProposalScope{{Scope: in.Scope, BaseRevision: in.BaseRevision, Doc: in.Doc}}
	}
	if len(entries) == 0 {
		return nil, storeErr("roadmap is required: {goal, lanes, points}")
	}
	preferredRaw := strings.TrimSpace(in.Scope)
	sourceID := pytext.Strip(in.SourceID)
	sourceName := pytext.Strip(in.SourceName)
	summary := pytext.Strip(in.Summary)

	var result RoadmapProposalStageResult
	err := s.write(ctx, func(w *wtx) error {
		if err := roadmapProposalsTable(ctx, w.q); err != nil {
			return err
		}
		type prepared struct {
			raw      string
			scope    RoadmapProposalScope
			warnings []string
		}
		var list []prepared
		idxByScope := map[string]int{}
		for _, entry := range entries {
			norm, warnings, err := s.roadmapProposalNormalizedScope(ctx, w.q, entry.Scope, entry.BaseRevision, entry.Doc)
			if err != nil {
				return err
			}
			if pos, ok := idxByScope[norm.Scope]; ok {
				list[pos] = prepared{raw: strings.TrimSpace(entry.Scope), scope: norm, warnings: warnings}
				continue
			}
			idxByScope[norm.Scope] = len(list)
			list = append(list, prepared{raw: strings.TrimSpace(entry.Scope), scope: norm, warnings: warnings})
		}
		if len(list) == 0 {
			return storeErr("roadmap is required: {goal, lanes, points}")
		}
		primary := -1
		for i, p := range list {
			if preferredRaw != "" && p.raw == preferredRaw {
				primary = i
				break
			}
		}
		if primary < 0 {
			for i, p := range list {
				if p.scope.Scope == "" {
					primary = i
					break
				}
			}
		}
		if primary < 0 {
			primary = 0
		}
		scopes := make([]RoadmapProposalScope, len(list))
		for i, p := range list {
			scopes[i] = p.scope
		}
		primaryScope := scopes[primary]
		warnings := list[primary].warnings
		now := roadmapProposalTimestamp()

		var existing *RoadmapProposal
		if row, ok, err := sqlitedb.QueryOne(ctx, w.q,
			"SELECT * FROM roadmap_proposals WHERE status=? AND source_kind=? AND source_id=? AND scope=?",
			RoadmapStatusPending, kind, sourceID, primaryScope.Scope); err != nil {
			return err
		} else if ok {
			existing = roadmapProposalFromRow(row)
		}

		reusedID := ""
		if existing != nil {
			unitReview := false
			if existing.ReviewUnit != "" {
				if urow, ok, err := sqlitedb.QueryOne(ctx, w.q, "SELECT status, archived FROM units WHERE uid=?", existing.ReviewUnit); err != nil {
					return err
				} else if ok {
					unitReview = urow.Int("archived") == 0 && strings.EqualFold(urow.Str("status"), "review")
				}
			}
			if unitReview {
				meta := roadmapProposalMetaFor(existing.ID, kind, sourceID, primaryScope.Scope, primaryScope.BaseRevision, scopes)
				if err := s.updateRoadmapProposalUnitInTx(w, existing.ReviewUnit, in.UnitTitle, in.UnitBody, in.UnitNote, in.Assignee, meta, in.Actor, in.Who); err != nil {
					return err
				}
				if _, err := w.q.ExecContext(ctx, `UPDATE roadmap_proposals SET source_name=?, scope=?, base_revision=?, doc=?,
					summary=?, updated_at=?, scopes_json=? WHERE id=?`,
					sourceName, primaryScope.Scope, primaryScope.BaseRevision, string(pyjson.Dumps(primaryScope.Doc)),
					summary, now, encodeRoadmapProposalScopes(scopes), existing.ID); err != nil {
					return err
				}
				result = RoadmapProposalStageResult{
					Proposal: &RoadmapProposal{
						ID: existing.ID, SourceKind: kind, SourceID: sourceID, SourceName: sourceName,
						Scope: primaryScope.Scope, BaseRevision: primaryScope.BaseRevision, Doc: primaryScope.Doc,
						Summary: summary, ReviewUnit: existing.ReviewUnit, Scopes: scopes,
						CreatedBy: existing.CreatedBy, CreatedAt: existing.CreatedAt, UpdatedAt: now,
						AppliedAt: existing.AppliedAt, AppliedRevision: existing.AppliedRevision,
						AppliedScope: existing.AppliedScope, Status: RoadmapStatusPending,
					},
					Warnings: warnings,
					Created:  false,
				}
				return s.pruneRoadmapProposalsInTx(ctx, w.q, kind, sourceID, primaryScope.Scope)
			}
			if _, err := w.q.ExecContext(ctx, "UPDATE roadmap_proposals SET status=?, updated_at=? WHERE id=?",
				RoadmapStatusSuperseded, now, existing.ID); err != nil {
				return err
			}
			if in.ID == existing.ID {
				reusedID = existing.ID
			}
		}

		id := in.ID
		if reusedID != "" {
			id = reusedID
		} else if id == "" {
			for {
				id = "sr_" + rnd.Hex("roadmap-proposal", 6)
				if _, ok, err := sqlitedb.QueryOne(ctx, w.q, "SELECT 1 FROM roadmap_proposals WHERE id=?", id); err != nil {
					return err
				} else if !ok {
					break
				}
			}
		} else if _, ok, err := sqlitedb.QueryOne(ctx, w.q, "SELECT 1 FROM roadmap_proposals WHERE id=?", id); err != nil {
			return err
		} else if ok && id != reusedID {
			return storeErr("roadmap proposal id already exists: %s", id)
		}

		meta := roadmapProposalMetaFor(id, kind, sourceID, primaryScope.Scope, primaryScope.BaseRevision, scopes)
		uid, err := s.createRoadmapProposalUnitInTx(ctx, w, in, meta)
		if err != nil {
			return err
		}
		scopesJSON := encodeRoadmapProposalScopes(scopes)
		if reusedID != "" {
			_, err = w.q.ExecContext(ctx, `UPDATE roadmap_proposals SET source_kind=?, source_id=?, source_name=?, scope=?, base_revision=?,
				doc=?, summary=?, review_unit=?, created_by=?, created_at=?, updated_at=?, applied_at='', applied_revision=0,
				applied_scope='', scopes_json=?, status=? WHERE id=?`,
				kind, sourceID, sourceName, primaryScope.Scope, primaryScope.BaseRevision, string(pyjson.Dumps(primaryScope.Doc)),
				summary, uid, in.Actor, now, now, scopesJSON, RoadmapStatusPending, id)
		} else {
			_, err = w.q.ExecContext(ctx, `INSERT INTO roadmap_proposals(id, source_kind, source_id, source_name, scope,
				base_revision, doc, summary, review_unit, created_by, created_at, updated_at, applied_at, applied_revision,
				applied_scope, scopes_json, status) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
				id, kind, sourceID, sourceName, primaryScope.Scope, primaryScope.BaseRevision,
				string(pyjson.Dumps(primaryScope.Doc)), summary, uid, in.Actor, now, now,
				"", int64(0), "", scopesJSON, RoadmapStatusPending)
		}
		if err != nil {
			return err
		}
		result = RoadmapProposalStageResult{
			Proposal: &RoadmapProposal{
				ID: id, SourceKind: kind, SourceID: sourceID, SourceName: sourceName,
				Scope: primaryScope.Scope, BaseRevision: primaryScope.BaseRevision, Doc: primaryScope.Doc,
				Summary: summary, ReviewUnit: uid, Scopes: scopes,
				CreatedBy: in.Actor, CreatedAt: now, UpdatedAt: now, Status: RoadmapStatusPending,
			},
			Warnings: warnings,
			Created:  true,
		}
		return s.pruneRoadmapProposalsInTx(ctx, w.q, kind, sourceID, primaryScope.Scope)
	})
	if err != nil {
		return nil, err
	}
	if result.Proposal != nil && result.Proposal.ReviewUnit != "" {
		if unit, uerr := s.GetUnit(ctx, result.Proposal.ReviewUnit); uerr == nil {
			result.Unit = unit
		}
	}
	return &result, nil
}

// BackfillRoadmapProposals inserts legacy pending runs into the new table
// idempotently.  Existing rows with the same id are left untouched.  When a
// newer pending proposal already owns the (source_kind, source_id, scope)
// dedup key, the legacy row is stored as superseded so its old card previews
// as retired without hiding the current proposal.
func (s *Store) BackfillRoadmapProposals(ctx context.Context, items []*RoadmapProposal) error {
	if len(items) == 0 {
		return nil
	}
	var valid []*RoadmapProposal
	seen := make(map[string]bool, len(items))
	for _, item := range items {
		if item == nil || !validRoadmapProposalID(item.ID) || !validRoadmapSourceKind(item.SourceKind) || seen[item.ID] {
			continue
		}
		seen[item.ID] = true
		valid = append(valid, item)
	}
	if len(valid) == 0 {
		return nil
	}
	type preparedItem struct {
		item    *RoadmapProposal
		primary RoadmapProposalScope
		scopes  []RoadmapProposalScope
	}
	var missing []preparedItem
	err := s.read(ctx, func(q sqlitedb.Querier) error {
		has, err := hasRoadmapProposalsTable(ctx, q)
		if err != nil {
			return err
		}
		for _, item := range valid {
			if has {
				if _, ok, err := sqlitedb.QueryOne(ctx, q, "SELECT 1 FROM roadmap_proposals WHERE id=?", item.ID); err != nil {
					return err
				} else if ok {
					continue
				}
			}
			rawScopes := item.Scopes
			if len(rawScopes) == 0 && item.Doc != nil {
				rawScopes = []RoadmapProposalScope{{Scope: item.Scope, BaseRevision: item.BaseRevision, Doc: item.Doc}}
			}
			var scopes []RoadmapProposalScope
			for _, entry := range rawScopes {
				if entry.Doc == nil {
					continue
				}
				clean, err := cleanRoadmap(entry.Doc)
				if err != nil {
					continue
				}
				sc, err := s.roadmapScopeIn(ctx, q, entry.Scope)
				if err != nil {
					continue
				}
				scopes = append(scopes, RoadmapProposalScope{Scope: sc.key, BaseRevision: entry.BaseRevision, Doc: clean})
			}
			if len(scopes) == 0 {
				continue
			}
			primary := scopes[0]
			for _, sc := range scopes {
				if sc.Scope == "" {
					primary = sc
					break
				}
			}
			missing = append(missing, preparedItem{item: item, primary: primary, scopes: scopes})
		}
		return nil
	})
	if err != nil || len(missing) == 0 {
		return err
	}
	return s.write(ctx, func(w *wtx) error {
		if err := roadmapProposalsTable(ctx, w.q); err != nil {
			return err
		}
		now := roadmapProposalTimestamp()
		for _, entry := range missing {
			item, primary, scopes := entry.item, entry.primary, entry.scopes
			if _, ok, err := sqlitedb.QueryOne(ctx, w.q, "SELECT 1 FROM roadmap_proposals WHERE id=?", item.ID); err != nil {
				return err
			} else if ok {
				continue
			}
			status := RoadmapStatusPending
			if row, ok, err := sqlitedb.QueryOne(ctx, w.q,
				"SELECT id FROM roadmap_proposals WHERE status=? AND source_kind=? AND source_id=? AND scope=?",
				RoadmapStatusPending, item.SourceKind, item.SourceID, primary.Scope); err != nil {
				return err
			} else if ok && row.Str("id") != item.ID {
				status = RoadmapStatusSuperseded
			}
			created := item.CreatedAt
			if created == "" {
				created = now
			}
			updated := item.UpdatedAt
			if updated == "" {
				updated = created
			}
			if _, err := w.q.ExecContext(ctx, `INSERT OR IGNORE INTO roadmap_proposals(id, source_kind, source_id, source_name,
				scope, base_revision, doc, summary, review_unit, created_by, created_at, updated_at, applied_at,
				applied_revision, applied_scope, scopes_json, status) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
				item.ID, item.SourceKind, item.SourceID, item.SourceName, primary.Scope, primary.BaseRevision,
				string(pyjson.Dumps(primary.Doc)), item.Summary, item.ReviewUnit, item.CreatedBy, created, updated,
				"", int64(0), "", encodeRoadmapProposalScopes(scopes), status); err != nil {
				return err
			}
		}
		return nil
	})
}
