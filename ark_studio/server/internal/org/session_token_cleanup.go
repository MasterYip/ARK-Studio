// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package org

import (
	"context"
	"sort"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/sqlitedb"
)

// SessionTokenCleanupOptions configures duplicate active session-token cleanup (T-1056).
// Only rows whose label starts with SessionTokenLabel and that are unrevoked and unexpired
// are examined; personal PATs and starter-prompt tokens are never touched.
type SessionTokenCleanupOptions struct {
	Apply   bool
	KeepIDs map[string]bool
	Actor   string
}

// SessionTokenCleanupReport summarizes a dry-run or applied cleanup pass.
type SessionTokenCleanupReport struct {
	Apply              bool     `json:"apply"`
	TotalSessionTokens int      `json:"total_session_tokens"`
	ActiveBefore       int      `json:"active_before"`
	UniqueGroups       int      `json:"unique_groups"`
	Kept               int      `json:"kept"`
	WouldRevoke        int      `json:"would_revoke"`
	Revoked            int      `json:"revoked"`
	KeptIDs            []string `json:"kept_ids"`
	RevokedIDs         []string `json:"revoked_ids"`
}

type sessionTokenKey struct {
	userID string
	label  string
	scope  string
}

func cleanupSessionTokensWithQuerier(ctx context.Context, q sqlitedb.Querier, m *Manager, opts SessionTokenCleanupOptions) (*SessionTokenCleanupReport, []sqlitedb.Row, error) {
	allRows, err := sqlitedb.Query(ctx, q, "SELECT id, user_id, label, prefix, scope, created_at, expires_at, last_used_at, revoked_at FROM agent_tokens WHERE label LIKE ?", SessionTokenLabel+"%")
	if err != nil {
		return nil, nil, err
	}
	sealedRows, err := sqlitedb.Query(ctx, q, "SELECT token_id FROM session_token_secrets")
	if err != nil {
		return nil, nil, err
	}
	pinned := map[string]bool{}
	for id, keep := range opts.KeepIDs {
		if keep && id != "" {
			pinned[id] = true
		}
	}
	for _, r := range sealedRows {
		if id := r.Str("token_id"); id != "" {
			pinned[id] = true
		}
	}

	report := &SessionTokenCleanupReport{
		Apply:              opts.Apply,
		TotalSessionTokens: len(allRows),
	}
	groups := map[sessionTokenKey][]sqlitedb.Row{}
	for _, r := range allRows {
		if !strings.HasPrefix(r.Str("label"), SessionTokenLabel) {
			continue
		}
		if r.Str("revoked_at") != "" {
			continue
		}
		if m.tokenExpired(r) {
			continue
		}
		report.ActiveBefore++
		k := sessionTokenKey{userID: r.Str("user_id"), label: r.Str("label"), scope: r.Str("scope")}
		groups[k] = append(groups[k], r)
	}
	report.UniqueGroups = len(groups)

	keys := make([]sessionTokenKey, 0, len(groups))
	for k := range groups {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].userID != keys[j].userID {
			return keys[i].userID < keys[j].userID
		}
		if keys[i].label != keys[j].label {
			return keys[i].label < keys[j].label
		}
		return keys[i].scope < keys[j].scope
	})

	var toRevoke []sqlitedb.Row
	for _, k := range keys {
		list := groups[k]
		sort.Slice(list, func(i, j int) bool {
			li, lj := list[i].Str("last_used_at"), list[j].Str("last_used_at")
			if li != lj {
				return li > lj
			}
			ci, cj := list[i].Str("created_at"), list[j].Str("created_at")
			if ci != cj {
				return ci > cj
			}
			return list[i].Str("id") > list[j].Str("id")
		})
		hasPinned := false
		for _, r := range list {
			if pinned[r.Str("id")] {
				hasPinned = true
				break
			}
		}
		for idx, r := range list {
			id := r.Str("id")
			if pinned[id] || (!hasPinned && idx == 0) {
				report.Kept++
				report.KeptIDs = append(report.KeptIDs, id)
				continue
			}
			toRevoke = append(toRevoke, r)
			report.RevokedIDs = append(report.RevokedIDs, id)
		}
	}
	report.WouldRevoke = len(toRevoke)
	return report, toRevoke, nil
}

// CleanupDuplicateSessionTokens identifies (and when opts.Apply is true, revokes)
// redundant active session tokens while keeping every pinned/sealed token and the
// single most-recently-used/newest token per (user_id, label, scope) group.
func (m *Manager) CleanupDuplicateSessionTokens(ctx context.Context, opts SessionTokenCleanupOptions) (*SessionTokenCleanupReport, error) {
	if !opts.Apply {
		var report *SessionTokenCleanupReport
		err := m.DB.Read(ctx, func(q sqlitedb.Querier) error {
			var err error
			report, _, err = cleanupSessionTokensWithQuerier(ctx, q, m, opts)
			return err
		})
		return report, err
	}
	var report *SessionTokenCleanupReport
	at := isoAt(TokenClock())
	revokedByUser := map[string]int64{}
	err := m.DB.Write(ctx, func(q sqlitedb.Querier) error {
		var (
			toRevoke []sqlitedb.Row
			err      error
		)
		report, toRevoke, err = cleanupSessionTokensWithQuerier(ctx, q, m, opts)
		if err != nil {
			return err
		}
		for _, r := range toRevoke {
			id := r.Str("id")
			res, err := q.ExecContext(ctx, "UPDATE agent_tokens SET revoked_at=? WHERE id=? AND revoked_at IS NULL", at, id)
			if err != nil {
				return err
			}
			if n, _ := res.RowsAffected(); n > 0 {
				report.Revoked++
				revokedByUser[r.Str("user_id")]++
			}
		}
		return nil
	}, nil)
	if err != nil {
		return nil, err
	}
	if report.Revoked > 0 {
		for uid, count := range revokedByUser {
			_ = m.Log(ctx, uid, "session.agent_token.cleanup_duplicates", "",
				pyjson.NewObject("revoked", count, "kept", int64(report.Kept), "actor", opts.Actor))
		}
	}
	return report, nil
}
