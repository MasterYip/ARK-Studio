// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

package publicshare

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"arkstudio/go/internal/platform/clock"
	"arkstudio/go/internal/rnd"
	"arkstudio/go/internal/sqlitedb"
)

var (
	// ErrShareNotFound indicates an unknown or invalid public share token.
	ErrShareNotFound = errors.New("public share link not found")
	// ErrShareRevoked indicates the share link was explicitly revoked.
	ErrShareRevoked = errors.New("public share link has been revoked")
	// ErrShareExpired indicates the share link has passed its expiration time.
	ErrShareExpired = errors.New("public share link has expired")
)

const (
	// ScopeProject shares a project roadmap, tagged public units, and optional quests.
	ScopeProject = "project"
	// ScopeUnit shares a single read-only unit snapshot (T-0958 / D-0798).
	ScopeUnit = "unit"
)

// BoolPtr returns a pointer to b for CreateOptions overrides.
func BoolPtr(b bool) *bool { return &b }

// ShareLink represents one revocable anonymous read-only project or unit share link.
type ShareLink struct {
	ID                 string `json:"id"`
	ProjectID          string `json:"project_id"`
	Scope              string `json:"scope"`
	UnitUID            string `json:"unit_uid,omitempty"`
	TokenHint          string `json:"token_hint"`
	Label              string `json:"label"`
	IncludeRoadmap     bool   `json:"include_roadmap"`
	IncludePublicUnits bool   `json:"include_public_units"`
	QuestEnabled       bool   `json:"quest_enabled"`
	IncludeAttachments bool   `json:"include_attachments"`
	IncludeComments    bool   `json:"include_comments"`
	ScrubSensitive     bool   `json:"scrub_sensitive"`
	ExpiresAt          string `json:"expires_at,omitempty"`
	RevokedAt          string `json:"revoked_at,omitempty"`
	CreatedBy          string `json:"created_by,omitempty"`
	CreatedAt          string `json:"created_at"`
	LastAccessedAt     string `json:"last_accessed_at,omitempty"`
	AccessCount        int64  `json:"access_count"`
}

// CreateOptions configures a newly created public read-only share link.
// Default-off security posture: QuestEnabled defaults to false unless explicitly opted in.
// For unit shares (D-0798 Option A), nil pointers default to:
// IncludeAttachments=true, IncludeComments=false, ScrubSensitive=true.
type CreateOptions struct {
	ProjectID          string
	Scope              string
	UnitUID            string
	Label              string
	IncludeRoadmap     bool
	IncludePublicUnits bool
	QuestEnabled       bool
	IncludeAttachments *bool
	IncludeComments    *bool
	ScrubSensitive     *bool
	ExpiresAt          string
	CreatedBy          string
}

// Store persists revocable public share links in a dedicated SQLite WAL file.
// Raw bearer tokens are NEVER stored in plaintext — only SHA-256 hashes.
type Store struct {
	db *sqlitedb.DB
}

const shareSchema = `
CREATE TABLE IF NOT EXISTS public_shares (
	id TEXT PRIMARY KEY,
	project_id TEXT NOT NULL,
	scope TEXT NOT NULL DEFAULT 'project',
	unit_uid TEXT NOT NULL DEFAULT '',
	token_hash TEXT NOT NULL UNIQUE,
	token_hint TEXT NOT NULL DEFAULT '',
	label TEXT NOT NULL DEFAULT '',
	include_roadmap INTEGER NOT NULL DEFAULT 1,
	include_public_units INTEGER NOT NULL DEFAULT 1,
	quest_enabled INTEGER NOT NULL DEFAULT 0,
	include_attachments INTEGER NOT NULL DEFAULT 1,
	include_comments INTEGER NOT NULL DEFAULT 0,
	scrub_sensitive INTEGER NOT NULL DEFAULT 1,
	expires_at TEXT NOT NULL DEFAULT '',
	revoked_at TEXT NOT NULL DEFAULT '',
	created_by TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	last_accessed_at TEXT NOT NULL DEFAULT '',
	access_count INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_public_shares_proj ON public_shares(project_id, created_at DESC);
`

const selectShareColumns = `id, project_id, scope, unit_uid, token_hint, label,
	include_roadmap, include_public_units, quest_enabled,
	include_attachments, include_comments, scrub_sensitive,
	expires_at, revoked_at, created_by, created_at, last_accessed_at, access_count`

// migrateSchema adds backward-compatible T-0958 columns to pre-existing databases.
func migrateSchema(db *sqlitedb.DB) error {
	ctx := context.Background()
	return db.Write(ctx, func(q sqlitedb.Querier) error {
		rows, err := sqlitedb.Query(ctx, q, "PRAGMA table_info(public_shares)")
		if err != nil {
			return err
		}
		have := make(map[string]bool, len(rows))
		for _, r := range rows {
			have[strings.ToLower(strings.TrimSpace(r.Str("name")))] = true
		}
		migrations := [][2]string{
			{"scope", "ALTER TABLE public_shares ADD COLUMN scope TEXT NOT NULL DEFAULT 'project'"},
			{"unit_uid", "ALTER TABLE public_shares ADD COLUMN unit_uid TEXT NOT NULL DEFAULT ''"},
			{"include_attachments", "ALTER TABLE public_shares ADD COLUMN include_attachments INTEGER NOT NULL DEFAULT 1"},
			{"include_comments", "ALTER TABLE public_shares ADD COLUMN include_comments INTEGER NOT NULL DEFAULT 0"},
			{"scrub_sensitive", "ALTER TABLE public_shares ADD COLUMN scrub_sensitive INTEGER NOT NULL DEFAULT 1"},
		}
		for _, m := range migrations {
			if have[m[0]] {
				continue
			}
			if _, err := q.ExecContext(ctx, m[1]); err != nil {
				return fmt.Errorf("migrate column %s: %w", m[0], err)
			}
		}
		if _, err := q.ExecContext(ctx, `CREATE INDEX IF NOT EXISTS idx_public_shares_unit ON public_shares(project_id, unit_uid, created_at DESC)`); err != nil {
			return fmt.Errorf("migrate index idx_public_shares_unit: %w", err)
		}
		return nil
	}, nil)
}

// Open initializes the SQLite store for public share links.
func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	db, err := sqlitedb.Open(path, sqlitedb.Options{Journal: "WAL", Readers: 2, BusyTimeoutMS: 10000})
	if err != nil {
		return nil, err
	}
	if err := db.Exec(shareSchema); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("publicshare schema: %w", err)
	}
	if err := migrateSchema(db); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("publicshare migrate: %w", err)
	}
	return &Store{db: db}, nil
}

// Close closes the underlying SQLite connections.
func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

func hashToken(raw string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(raw)))
	return hex.EncodeToString(sum[:])
}

func newShareToken() (string, error) {
	var b [24]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return "arks_" + base64.RawURLEncoding.EncodeToString(b[:]), nil
}

func tokenHint(raw string) string {
	if len(raw) <= 10 {
		return "arks_••••"
	}
	return raw[:9] + "…" + raw[len(raw)-4:]
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func boolOpt(p *bool, def bool) bool {
	if p == nil {
		return def
	}
	return *p
}

func scanShare(scan func(dest ...any) error) (ShareLink, error) {
	var l ShareLink
	var incR, incU, quest, incAtt, incCom, scrub int
	err := scan(&l.ID, &l.ProjectID, &l.Scope, &l.UnitUID, &l.TokenHint, &l.Label,
		&incR, &incU, &quest, &incAtt, &incCom, &scrub,
		&l.ExpiresAt, &l.RevokedAt, &l.CreatedBy, &l.CreatedAt, &l.LastAccessedAt, &l.AccessCount)
	if err != nil {
		return l, err
	}
	if strings.TrimSpace(l.Scope) == "" {
		l.Scope = ScopeProject
	}
	l.IncludeRoadmap = incR != 0
	l.IncludePublicUnits = incU != 0
	l.QuestEnabled = quest != 0
	l.IncludeAttachments = incAtt != 0
	l.IncludeComments = incCom != 0
	l.ScrubSensitive = scrub != 0
	return l, nil
}

// Create generates a new revocable public share link and returns (metadata, rawTokenOnce).
func (s *Store) Create(ctx context.Context, opts CreateOptions) (ShareLink, string, error) {
	pid := strings.TrimSpace(opts.ProjectID)
	if pid == "" {
		return ShareLink{}, "", errors.New("project_id is required")
	}
	scope := strings.ToLower(strings.TrimSpace(opts.Scope))
	if scope == "" {
		scope = ScopeProject
	}
	if scope != ScopeProject && scope != ScopeUnit {
		return ShareLink{}, "", errors.New("scope must be 'project' or 'unit'")
	}
	unitUID := strings.TrimSpace(opts.UnitUID)
	if scope == ScopeUnit && unitUID == "" {
		return ShareLink{}, "", errors.New("unit_uid is required for unit share")
	}
	if scope == ScopeProject {
		unitUID = ""
	}
	exp := strings.TrimSpace(opts.ExpiresAt)
	if exp != "" {
		if _, err := time.Parse(time.RFC3339, exp); err != nil {
			return ShareLink{}, "", errors.New("expires_at must be RFC3339 timestamp")
		}
	}
	rawTok, err := newShareToken()
	if err != nil {
		return ShareLink{}, "", err
	}
	now := clock.Now().UTC().Format(time.RFC3339)
	// D-0798 Option A defaults: include_attachments=true, include_comments=false, scrub_sensitive=true.
	incAtt := boolOpt(opts.IncludeAttachments, true)
	incCom := boolOpt(opts.IncludeComments, false)
	scrub := boolOpt(opts.ScrubSensitive, true)
	incRoadmap := opts.IncludeRoadmap
	incPublicUnits := opts.IncludePublicUnits
	questEnabled := opts.QuestEnabled
	if scope == ScopeUnit {
		incRoadmap = false
		incPublicUnits = false
		questEnabled = false
	}
	link := ShareLink{
		ID:                 "psh_" + rnd.Hex("public-share", 6),
		ProjectID:          pid,
		Scope:              scope,
		UnitUID:            unitUID,
		TokenHint:          tokenHint(rawTok),
		Label:              strings.TrimSpace(opts.Label),
		IncludeRoadmap:     incRoadmap,
		IncludePublicUnits: incPublicUnits,
		QuestEnabled:       questEnabled,
		IncludeAttachments: incAtt,
		IncludeComments:    incCom,
		ScrubSensitive:     scrub,
		ExpiresAt:          exp,
		CreatedBy:          strings.TrimSpace(opts.CreatedBy),
		CreatedAt:          now,
	}
	if link.Label == "" {
		if scope == ScopeUnit {
			link.Label = unitUID
		} else {
			link.Label = "Public roadmap share"
		}
	}
	err = s.db.Write(ctx, func(q sqlitedb.Querier) error {
		_, err := q.ExecContext(ctx,
			`INSERT INTO public_shares(
				id, project_id, scope, unit_uid, token_hash, token_hint, label,
				include_roadmap, include_public_units, quest_enabled,
				include_attachments, include_comments, scrub_sensitive,
				expires_at, revoked_at, created_by, created_at, last_accessed_at, access_count
			) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,0)`,
			link.ID, link.ProjectID, link.Scope, link.UnitUID, hashToken(rawTok), link.TokenHint, link.Label,
			boolInt(link.IncludeRoadmap), boolInt(link.IncludePublicUnits), boolInt(link.QuestEnabled),
			boolInt(link.IncludeAttachments), boolInt(link.IncludeComments), boolInt(link.ScrubSensitive),
			link.ExpiresAt, "", link.CreatedBy, link.CreatedAt, "")
		return err
	}, nil)
	if err != nil {
		return ShareLink{}, "", err
	}
	return link, rawTok, nil
}

// ListByProject returns all share links (both project and unit shares) for projectID (newest first).
func (s *Store) ListByProject(ctx context.Context, projectID string) ([]ShareLink, error) {
	out := []ShareLink{}
	err := s.db.Read(ctx, func(q sqlitedb.Querier) error {
		rows, err := q.QueryContext(ctx,
			`SELECT `+selectShareColumns+`
			 FROM public_shares WHERE project_id = ? ORDER BY created_at DESC`, strings.TrimSpace(projectID))
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			l, err := scanShare(rows.Scan)
			if err != nil {
				return err
			}
			out = append(out, l)
		}
		return rows.Err()
	})
	return out, err
}

// ListByUnit returns all unit-scoped share links for (projectID, unitUID) (newest first).
func (s *Store) ListByUnit(ctx context.Context, projectID, unitUID string) ([]ShareLink, error) {
	out := []ShareLink{}
	err := s.db.Read(ctx, func(q sqlitedb.Querier) error {
		rows, err := q.QueryContext(ctx,
			`SELECT `+selectShareColumns+`
			 FROM public_shares WHERE project_id = ? AND scope = ? AND unit_uid = ? ORDER BY created_at DESC`,
			strings.TrimSpace(projectID), ScopeUnit, strings.TrimSpace(unitUID))
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			l, err := scanShare(rows.Scan)
			if err != nil {
				return err
			}
			out = append(out, l)
		}
		return rows.Err()
	})
	return out, err
}

// Revoke immediately revokes share id within projectID (covers both project and unit shares).
func (s *Store) Revoke(ctx context.Context, projectID, id string) error {
	now := clock.Now().UTC().Format(time.RFC3339)
	var affected int64
	err := s.db.Write(ctx, func(q sqlitedb.Querier) error {
		res, err := q.ExecContext(ctx,
			`UPDATE public_shares SET revoked_at = ? WHERE id = ? AND project_id = ? AND revoked_at = ''`,
			now, strings.TrimSpace(id), strings.TrimSpace(projectID))
		if err != nil {
			return err
		}
		affected, _ = res.RowsAffected()
		return nil
	}, nil)
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrShareNotFound
	}
	return nil
}

// RevokeForUnit immediately revokes unit-scoped share id, verifying it belongs to (projectID, unitUID).
func (s *Store) RevokeForUnit(ctx context.Context, projectID, unitUID, id string) error {
	now := clock.Now().UTC().Format(time.RFC3339)
	var affected int64
	err := s.db.Write(ctx, func(q sqlitedb.Querier) error {
		res, err := q.ExecContext(ctx,
			`UPDATE public_shares SET revoked_at = ?
			 WHERE id = ? AND project_id = ? AND scope = ? AND unit_uid = ? AND revoked_at = ''`,
			now, strings.TrimSpace(id), strings.TrimSpace(projectID), ScopeUnit, strings.TrimSpace(unitUID))
		if err != nil {
			return err
		}
		affected, _ = res.RowsAffected()
		return nil
	}, nil)
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrShareNotFound
	}
	return nil
}

// Lookup validates rawToken and returns the active ShareLink (or ErrShareNotFound / ErrShareRevoked / ErrShareExpired).
func (s *Store) Lookup(ctx context.Context, rawToken string, recordHit bool) (ShareLink, error) {
	if strings.TrimSpace(rawToken) == "" {
		return ShareLink{}, ErrShareNotFound
	}
	h := hashToken(rawToken)
	var link ShareLink
	var found bool
	err := s.db.Read(ctx, func(q sqlitedb.Querier) error {
		row := q.QueryRowContext(ctx,
			`SELECT `+selectShareColumns+`
			 FROM public_shares WHERE token_hash = ? LIMIT 1`, h)
		l, err := scanShare(row.Scan)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		link, found = l, true
		return nil
	})
	if err != nil {
		return ShareLink{}, err
	}
	if !found {
		return ShareLink{}, ErrShareNotFound
	}
	if link.RevokedAt != "" {
		return ShareLink{}, ErrShareRevoked
	}
	now := clock.Now().UTC()
	if link.ExpiresAt != "" {
		if exp, err := time.Parse(time.RFC3339, link.ExpiresAt); err == nil && now.After(exp) {
			return ShareLink{}, ErrShareExpired
		}
	}
	if recordHit {
		nowStr := now.Format(time.RFC3339)
		_ = s.db.Write(ctx, func(q sqlitedb.Querier) error {
			_, err := q.ExecContext(ctx,
				`UPDATE public_shares SET last_accessed_at = ?, access_count = access_count + 1 WHERE id = ?`,
				nowStr, link.ID)
			return err
		}, nil)
		link.LastAccessedAt = nowStr
		link.AccessCount++
	}
	return link, nil
}
