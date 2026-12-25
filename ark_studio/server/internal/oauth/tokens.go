// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

package oauth

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"arkstudio/go/internal/platform/clock"
	"arkstudio/go/internal/rnd"
	"arkstudio/go/internal/sqlitedb"
)

// CreateAuthCode issues a single-use S256-PKCE-bound authorization code.
func (s *Store) CreateAuthCode(ctx context.Context, req AuthCodeRequest) (string, error) {
	if strings.TrimSpace(req.ProjectID) == "" {
		return "", errors.New("project_id is required")
	}
	if strings.TrimSpace(req.UserID) == "" {
		return "", errors.New("user_id is required")
	}
	if req.CodeChallengeMethod != "S256" || !rePKCEChars.MatchString(req.CodeChallenge) {
		return "", ErrInvalidPKCE
	}
	scope, err := NormalizeScope(req.Scope)
	if err != nil {
		return "", err
	}
	c, err := s.GetClient(ctx, req.ClientID)
	if err != nil {
		return "", err
	}
	if !hasRedirectURI(c, req.RedirectURI) {
		return "", ErrInvalidRedirect
	}
	rawCode, err := randToken("arkcode_", 24)
	if err != nil {
		return "", err
	}
	now := clock.Now().UTC()
	ttl := s.CodeTTL
	if ttl <= 0 {
		ttl = DefaultAuthCodeTTL
	}
	familyID := "oaf_" + rnd.Hex("oauth-family", 8)
	err = s.db.Write(ctx, func(q sqlitedb.Querier) error {
		_, err := q.ExecContext(ctx,
			`INSERT INTO oauth_auth_codes(code_hash, family_id, client_id, user_id, project_id, scope, redirect_uri, code_challenge, code_challenge_method, resource, expires_at, used_at, created_at)
			 VALUES(?,?,?,?,?,?,?,?,?,?,?,'',?)`,
			sha256Hex(rawCode), familyID, c.ClientID, strings.TrimSpace(req.UserID), strings.TrimSpace(req.ProjectID),
			scope, req.RedirectURI, req.CodeChallenge, "S256", strings.TrimSpace(req.Resource),
			now.Add(ttl).Format(time.RFC3339), now.Format(time.RFC3339))
		return err
	}, nil)
	if err != nil {
		return "", err
	}
	return rawCode, nil
}

// ExchangeAuthCode validates PKCE S256 and single-use code semantics, minting
// a short-lived project-pinned access token and rotating refresh token.
// Replaying an already-used code revokes the entire token family immediately.
func (s *Store) ExchangeAuthCode(ctx context.Context, req ExchangeCodeRequest) (TokenPair, Grant, error) {
	if strings.TrimSpace(req.Code) == "" || strings.TrimSpace(req.ClientID) == "" {
		return TokenPair{}, Grant{}, ErrInvalidGrant
	}
	c, secretHash, err := s.getClientWithSecret(ctx, req.ClientID)
	if err != nil {
		return TokenPair{}, Grant{}, ErrInvalidGrant
	}
	if !checkClientSecret(c, secretHash, req.ClientSecret) {
		return TokenPair{}, Grant{}, ErrInvalidGrant
	}

	codeHash := sha256Hex(strings.TrimSpace(req.Code))
	now := clock.Now().UTC()
	nowStr := now.Format(time.RFC3339)

	accessTTL := s.AccessTTL
	if accessTTL <= 0 {
		accessTTL = DefaultAccessTTL
	}
	refreshTTL := s.RefreshTTL
	if refreshTTL <= 0 {
		refreshTTL = DefaultRefreshTTL
	}
	rawAccess, err := randToken("arkm_", 24)
	if err != nil {
		return TokenPair{}, Grant{}, err
	}
	rawRefresh, err := randToken("arkr_", 32)
	if err != nil {
		return TokenPair{}, Grant{}, err
	}

	var grant Grant
	var retErr error
	err = s.db.Write(ctx, func(q sqlitedb.Querier) error {
		var familyID, clientID, userID, projectID, scope, redir, challenge, method, expiresAt, usedAt string
		row := q.QueryRowContext(ctx,
			`SELECT family_id, client_id, user_id, project_id, scope, redirect_uri, code_challenge, code_challenge_method, expires_at, used_at
			 FROM oauth_auth_codes WHERE code_hash = ? LIMIT 1`, codeHash)
		if scanErr := row.Scan(&familyID, &clientID, &userID, &projectID, &scope, &redir, &challenge, &method, &expiresAt, &usedAt); scanErr != nil {
			if errors.Is(scanErr, sql.ErrNoRows) {
				retErr = ErrInvalidGrant
				return nil
			}
			return scanErr
		}
		if usedAt != "" {
			_, _ = q.ExecContext(ctx, `UPDATE oauth_tokens SET revoked_at = ? WHERE family_id = ? AND revoked_at = ''`, nowStr, familyID)
			retErr = ErrCodeReplayed
			return nil
		}
		if clientID != c.ClientID || redir != req.RedirectURI {
			retErr = ErrInvalidGrant
			return nil
		}
		if exp, parseErr := time.Parse(time.RFC3339, expiresAt); parseErr != nil || now.After(exp) {
			retErr = ErrInvalidGrant
			return nil
		}
		if method != "S256" || !VerifyPKCES256(req.CodeVerifier, challenge) {
			retErr = ErrInvalidPKCE
			return nil
		}
		res, execErr := q.ExecContext(ctx, `UPDATE oauth_auth_codes SET used_at = ? WHERE code_hash = ? AND used_at = ''`, nowStr, codeHash)
		if execErr != nil {
			return execErr
		}
		if n, _ := res.RowsAffected(); n == 0 {
			_, _ = q.ExecContext(ctx, `UPDATE oauth_tokens SET revoked_at = ? WHERE family_id = ? AND revoked_at = ''`, nowStr, familyID)
			retErr = ErrCodeReplayed
			return nil
		}

		grant = Grant{
			ID:               "oag_" + rnd.Hex("oauth-grant", 8),
			FamilyID:         familyID,
			ClientID:         c.ClientID,
			ClientName:       c.ClientName,
			UserID:           userID,
			ProjectID:        projectID,
			Scope:            scope,
			AccessHint:       tokenHint(rawAccess),
			AccessExpiresAt:  now.Add(accessTTL).Format(time.RFC3339),
			RefreshExpiresAt: now.Add(refreshTTL).Format(time.RFC3339),
			CreatedAt:        nowStr,
		}
		_, execErr = q.ExecContext(ctx,
			`INSERT INTO oauth_tokens(id, family_id, client_id, client_name, user_id, project_id, scope, access_token_hash, access_hint, refresh_token_hash, access_expires_at, refresh_expires_at, rotated_at, revoked_at, created_at, last_used_at)
			 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,'','',?,'')`,
			grant.ID, grant.FamilyID, grant.ClientID, grant.ClientName, grant.UserID, grant.ProjectID, grant.Scope,
			sha256Hex(rawAccess), grant.AccessHint, sha256Hex(rawRefresh),
			grant.AccessExpiresAt, grant.RefreshExpiresAt, grant.CreatedAt)
		return execErr
	}, nil)
	if err != nil {
		return TokenPair{}, Grant{}, err
	}
	if retErr != nil {
		return TokenPair{}, Grant{}, retErr
	}
	pair := TokenPair{
		AccessToken:  rawAccess,
		TokenType:    "Bearer",
		ExpiresIn:    int64(accessTTL.Seconds()),
		RefreshToken: rawRefresh,
		Scope:        grant.Scope,
		ProjectID:    grant.ProjectID,
	}
	return pair, grant, nil
}

// RotateRefreshToken exchanges an active refresh token for a brand-new access
// and refresh token pair. Re-presenting an already-rotated refresh token
// revokes the entire token family immediately (OAuth 2.1 reuse detection).
func (s *Store) RotateRefreshToken(ctx context.Context, req RefreshRequest) (TokenPair, Grant, error) {
	if strings.TrimSpace(req.RefreshToken) == "" || strings.TrimSpace(req.ClientID) == "" {
		return TokenPair{}, Grant{}, ErrInvalidGrant
	}
	c, secretHash, err := s.getClientWithSecret(ctx, req.ClientID)
	if err != nil {
		return TokenPair{}, Grant{}, ErrInvalidGrant
	}
	if !checkClientSecret(c, secretHash, req.ClientSecret) {
		return TokenPair{}, Grant{}, ErrInvalidGrant
	}
	refHash := sha256Hex(strings.TrimSpace(req.RefreshToken))
	now := clock.Now().UTC()
	nowStr := now.Format(time.RFC3339)

	accessTTL := s.AccessTTL
	if accessTTL <= 0 {
		accessTTL = DefaultAccessTTL
	}
	refreshTTL := s.RefreshTTL
	if refreshTTL <= 0 {
		refreshTTL = DefaultRefreshTTL
	}
	rawAccess, err := randToken("arkm_", 24)
	if err != nil {
		return TokenPair{}, Grant{}, err
	}
	rawRefresh, err := randToken("arkr_", 32)
	if err != nil {
		return TokenPair{}, Grant{}, err
	}

	var nextGrant Grant
	var retErr error
	err = s.db.Write(ctx, func(q sqlitedb.Querier) error {
		var oldID, familyID, clientID, clientName, userID, projectID, scope, refreshExp, rotatedAt, revokedAt string
		row := q.QueryRowContext(ctx,
			`SELECT id, family_id, client_id, client_name, user_id, project_id, scope, refresh_expires_at, rotated_at, revoked_at
			 FROM oauth_tokens WHERE refresh_token_hash = ? LIMIT 1`, refHash)
		if scanErr := row.Scan(&oldID, &familyID, &clientID, &clientName, &userID, &projectID, &scope, &refreshExp, &rotatedAt, &revokedAt); scanErr != nil {
			if errors.Is(scanErr, sql.ErrNoRows) {
				retErr = ErrInvalidGrant
				return nil
			}
			return scanErr
		}
		if clientID != c.ClientID {
			retErr = ErrInvalidGrant
			return nil
		}
		if revokedAt != "" {
			retErr = ErrTokenRevoked
			return nil
		}
		if rotatedAt != "" {
			_, _ = q.ExecContext(ctx, `UPDATE oauth_tokens SET revoked_at = ? WHERE family_id = ? AND revoked_at = ''`, nowStr, familyID)
			retErr = ErrRefreshReused
			return nil
		}
		if exp, parseErr := time.Parse(time.RFC3339, refreshExp); parseErr != nil || now.After(exp) {
			retErr = ErrTokenExpired
			return nil
		}

		nextScope := scope
		if strings.TrimSpace(req.Scope) != "" {
			norm, normErr := NormalizeScope(req.Scope)
			if normErr != nil {
				retErr = normErr
				return nil
			}
			if strings.Contains(norm, ScopeMCPWrite) && !strings.Contains(scope, ScopeMCPWrite) {
				retErr = ErrInvalidScope
				return nil
			}
			nextScope = norm
		}

		res, execErr := q.ExecContext(ctx, `UPDATE oauth_tokens SET rotated_at = ? WHERE id = ? AND rotated_at = '' AND revoked_at = ''`, nowStr, oldID)
		if execErr != nil {
			return execErr
		}
		if n, _ := res.RowsAffected(); n == 0 {
			_, _ = q.ExecContext(ctx, `UPDATE oauth_tokens SET revoked_at = ? WHERE family_id = ? AND revoked_at = ''`, nowStr, familyID)
			retErr = ErrRefreshReused
			return nil
		}

		nextGrant = Grant{
			ID:               "oag_" + rnd.Hex("oauth-grant", 8),
			FamilyID:         familyID,
			ClientID:         clientID,
			ClientName:       clientName,
			UserID:           userID,
			ProjectID:        projectID,
			Scope:            nextScope,
			AccessHint:       tokenHint(rawAccess),
			AccessExpiresAt:  now.Add(accessTTL).Format(time.RFC3339),
			RefreshExpiresAt: now.Add(refreshTTL).Format(time.RFC3339),
			CreatedAt:        nowStr,
		}
		_, execErr = q.ExecContext(ctx,
			`INSERT INTO oauth_tokens(id, family_id, client_id, client_name, user_id, project_id, scope, access_token_hash, access_hint, refresh_token_hash, access_expires_at, refresh_expires_at, rotated_at, revoked_at, created_at, last_used_at)
			 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,'','',?,'')`,
			nextGrant.ID, nextGrant.FamilyID, nextGrant.ClientID, nextGrant.ClientName, nextGrant.UserID, nextGrant.ProjectID, nextGrant.Scope,
			sha256Hex(rawAccess), nextGrant.AccessHint, sha256Hex(rawRefresh),
			nextGrant.AccessExpiresAt, nextGrant.RefreshExpiresAt, nextGrant.CreatedAt)
		return execErr
	}, nil)
	if err != nil {
		return TokenPair{}, Grant{}, err
	}
	if retErr != nil {
		return TokenPair{}, Grant{}, retErr
	}
	pair := TokenPair{
		AccessToken:  rawAccess,
		TokenType:    "Bearer",
		ExpiresIn:    int64(accessTTL.Seconds()),
		RefreshToken: rawRefresh,
		Scope:        nextGrant.Scope,
		ProjectID:    nextGrant.ProjectID,
	}
	return pair, nextGrant, nil
}

func scanGrant(scan func(dest ...any) error) (Grant, error) {
	var g Grant
	err := scan(&g.ID, &g.FamilyID, &g.ClientID, &g.ClientName, &g.UserID, &g.ProjectID,
		&g.Scope, &g.AccessHint, &g.AccessExpiresAt, &g.RefreshExpiresAt,
		&g.RotatedAt, &g.RevokedAt, &g.CreatedAt, &g.LastUsedAt)
	return g, err
}

// VerifyAccessToken validates a bearer access token and returns its project-pinned Grant.
func (s *Store) VerifyAccessToken(ctx context.Context, rawToken string, touch bool) (Grant, error) {
	rawToken = strings.TrimSpace(rawToken)
	if !strings.HasPrefix(rawToken, "arkm_") {
		return Grant{}, ErrInvalidGrant
	}
	h := sha256Hex(rawToken)
	var g Grant
	var found bool
	err := s.db.Read(ctx, func(q sqlitedb.Querier) error {
		row := q.QueryRowContext(ctx,
			`SELECT id, family_id, client_id, client_name, user_id, project_id, scope, access_hint,
			        access_expires_at, refresh_expires_at, rotated_at, revoked_at, created_at, last_used_at
			 FROM oauth_tokens WHERE access_token_hash = ? LIMIT 1`, h)
		rowGrant, scanErr := scanGrant(row.Scan)
		if errors.Is(scanErr, sql.ErrNoRows) {
			return nil
		}
		if scanErr != nil {
			return scanErr
		}
		g, found = rowGrant, true
		return nil
	})
	if err != nil {
		return Grant{}, err
	}
	if !found {
		return Grant{}, ErrInvalidGrant
	}
	if g.RevokedAt != "" || g.RotatedAt != "" {
		return Grant{}, ErrTokenRevoked
	}
	now := clock.Now().UTC()
	if exp, parseErr := time.Parse(time.RFC3339, g.AccessExpiresAt); parseErr != nil || now.After(exp) {
		return Grant{}, ErrTokenExpired
	}
	if touch {
		nowStr := now.Format(time.RFC3339)
		_ = s.db.Write(ctx, func(q sqlitedb.Querier) error {
			_, err := q.ExecContext(ctx, `UPDATE oauth_tokens SET last_used_at = ? WHERE id = ?`, nowStr, g.ID)
			return err
		}, nil)
		g.LastUsedAt = nowStr
	}
	return g, nil
}

// RevokeToken revokes the entire token family matching an access or refresh token (RFC 7009).
func (s *Store) RevokeToken(ctx context.Context, rawToken string) error {
	rawToken = strings.TrimSpace(rawToken)
	if rawToken == "" {
		return nil
	}
	h := sha256Hex(rawToken)
	nowStr := clock.Now().UTC().Format(time.RFC3339)
	return s.db.Write(ctx, func(q sqlitedb.Querier) error {
		var familyID string
		row := q.QueryRowContext(ctx,
			`SELECT family_id FROM oauth_tokens WHERE access_token_hash = ? OR refresh_token_hash = ? LIMIT 1`, h, h)
		if err := row.Scan(&familyID); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil
			}
			return err
		}
		_, err := q.ExecContext(ctx, `UPDATE oauth_tokens SET revoked_at = ? WHERE family_id = ? AND revoked_at = ''`, nowStr, familyID)
		return err
	}, nil)
}

// RevokeGrant revokes an entire OAuth grant family by grant ID or family ID.
func (s *Store) RevokeGrant(ctx context.Context, userID, idOrFamily string, allowAnyUser bool) error {
	key := strings.TrimSpace(idOrFamily)
	if key == "" {
		return ErrGrantNotFound
	}
	nowStr := clock.Now().UTC().Format(time.RFC3339)
	var affected int64
	err := s.db.Write(ctx, func(q sqlitedb.Querier) error {
		var familyID, owner string
		row := q.QueryRowContext(ctx,
			`SELECT family_id, user_id FROM oauth_tokens WHERE id = ? OR family_id = ? ORDER BY created_at DESC LIMIT 1`, key, key)
		if err := row.Scan(&familyID, &owner); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil
			}
			return err
		}
		if !allowAnyUser && owner != strings.TrimSpace(userID) {
			return nil
		}
		res, err := q.ExecContext(ctx, `UPDATE oauth_tokens SET revoked_at = ? WHERE family_id = ? AND revoked_at = ''`, nowStr, familyID)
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
		return ErrGrantNotFound
	}
	return nil
}

// ListGrants returns the latest grant row per token family for userID (or all if userID == "").
func (s *Store) ListGrants(ctx context.Context, userID string) ([]Grant, error) {
	out := []Grant{}
	seenFamily := map[string]bool{}
	err := s.db.Read(ctx, func(q sqlitedb.Querier) error {
		var (
			rows *sql.Rows
			err  error
		)
		if strings.TrimSpace(userID) != "" {
			rows, err = q.QueryContext(ctx,
				`SELECT id, family_id, client_id, client_name, user_id, project_id, scope, access_hint,
				        access_expires_at, refresh_expires_at, rotated_at, revoked_at, created_at, last_used_at
				 FROM oauth_tokens WHERE user_id = ? ORDER BY created_at DESC LIMIT 200`, strings.TrimSpace(userID))
		} else {
			rows, err = q.QueryContext(ctx,
				`SELECT id, family_id, client_id, client_name, user_id, project_id, scope, access_hint,
				        access_expires_at, refresh_expires_at, rotated_at, revoked_at, created_at, last_used_at
				 FROM oauth_tokens ORDER BY created_at DESC LIMIT 200`)
		}
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			g, err := scanGrant(rows.Scan)
			if err != nil {
				return err
			}
			if seenFamily[g.FamilyID] {
				continue
			}
			seenFamily[g.FamilyID] = true
			out = append(out, g)
		}
		return rows.Err()
	})
	return out, err
}
