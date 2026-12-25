// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

// Package oauth implements OAuth 2.1 persistence and cryptographic validation
// for ARK Studio's in-process Streamable HTTP remote MCP endpoint (T-0764):
//   - RFC 7591 Dynamic Client Registration (DCR)
//   - Mandatory RFC 7636 S256 PKCE (rejects plain / missing challenge)
//   - Single-use authorization codes with replay-triggered family revocation
//   - Project-pinned, scope-bound short-lived access tokens (15m)
//   - Rotating refresh tokens (30d) with reuse-triggered family revocation
package oauth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"arkstudio/go/internal/platform/clock"
	"arkstudio/go/internal/rnd"
	"arkstudio/go/internal/sqlitedb"
)

const (
	// ScopeMCPRead grants read-only access to MCP tools/resources in the pinned project.
	ScopeMCPRead = "mcp:read"
	// ScopeMCPWrite grants read+write access to MCP tools in the pinned project.
	ScopeMCPWrite = "mcp:write"

	// DefaultAuthCodeTTL is the lifetime of a single-use authorization code.
	DefaultAuthCodeTTL = 2 * time.Minute
	// DefaultAccessTTL is the lifetime of a short-lived OAuth access token.
	DefaultAccessTTL = 15 * time.Minute
	// DefaultRefreshTTL is the lifetime of a rotating refresh token.
	DefaultRefreshTTL = 30 * 24 * time.Hour
)

var (
	ErrClientNotFound  = errors.New("oauth client not found")
	ErrInvalidRedirect = errors.New("invalid redirect_uri")
	ErrInvalidScope    = errors.New("invalid oauth scope")
	ErrInvalidPKCE     = errors.New("S256 PKCE code_challenge/code_verifier is required")
	ErrInvalidGrant    = errors.New("invalid or expired authorization grant")
	ErrCodeReplayed    = errors.New("authorization code replay detected; token family revoked")
	ErrRefreshReused   = errors.New("refresh token reuse detected; token family revoked")
	ErrTokenRevoked    = errors.New("oauth token has been revoked")
	ErrTokenExpired    = errors.New("oauth token has expired")
	ErrGrantNotFound   = errors.New("oauth grant not found")

	reCustomScheme = regexp.MustCompile(`^[a-z][a-z0-9+.-]{1,23}$`)
	rePKCEChars    = regexp.MustCompile(`^[A-Za-z0-9._~-]{43,128}$`)
)

// Client is a registered OAuth 2.1 client (public PKCE or confidential).
type Client struct {
	ClientID                string   `json:"client_id"`
	ClientName              string   `json:"client_name"`
	RedirectURIs            []string `json:"redirect_uris"`
	GrantTypes              []string `json:"grant_types"`
	TokenEndpointAuthMethod string   `json:"token_endpoint_auth_method"`
	CreatedBy               string   `json:"created_by,omitempty"`
	CreatedAt               string   `json:"created_at"`
}

// RegisterClientRequest describes RFC 7591 dynamic client registration inputs.
type RegisterClientRequest struct {
	ClientName              string   `json:"client_name"`
	RedirectURIs            []string `json:"redirect_uris"`
	GrantTypes              []string `json:"grant_types"`
	TokenEndpointAuthMethod string   `json:"token_endpoint_auth_method"`
	CreatedBy               string   `json:"-"`
}

// AuthCodeRequest describes authorization code issuance parameters.
type AuthCodeRequest struct {
	ClientID            string
	UserID              string
	ProjectID           string
	Scope               string
	RedirectURI         string
	CodeChallenge       string
	CodeChallengeMethod string
	Resource            string
}

// ExchangeCodeRequest exchanges a single-use authorization code for tokens.
type ExchangeCodeRequest struct {
	ClientID     string
	ClientSecret string
	Code         string
	RedirectURI  string
	CodeVerifier string
}

// RefreshRequest rotates a refresh token for a fresh token pair.
type RefreshRequest struct {
	ClientID     string
	ClientSecret string
	RefreshToken string
	Scope        string
}

// TokenPair is the OAuth 2.1 token response body.
type TokenPair struct {
	AccessToken  string `json:"access_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int64  `json:"expires_in"`
	RefreshToken string `json:"refresh_token"`
	Scope        string `json:"scope"`
	ProjectID    string `json:"project_id"`
}

// Grant represents one persisted project-pinned OAuth token grant (safe metadata only).
type Grant struct {
	ID               string `json:"id"`
	FamilyID         string `json:"family_id"`
	ClientID         string `json:"client_id"`
	ClientName       string `json:"client_name"`
	UserID           string `json:"user_id"`
	ProjectID        string `json:"project_id"`
	Scope            string `json:"scope"`
	AccessHint       string `json:"access_hint"`
	AccessExpiresAt  string `json:"access_expires_at"`
	RefreshExpiresAt string `json:"refresh_expires_at"`
	RotatedAt        string `json:"rotated_at,omitempty"`
	RevokedAt        string `json:"revoked_at,omitempty"`
	CreatedAt        string `json:"created_at"`
	LastUsedAt       string `json:"last_used_at,omitempty"`
}

// AllowsWrite reports whether this grant carries mcp:write scope.
func (g Grant) AllowsWrite() bool {
	for _, f := range strings.Fields(g.Scope) {
		if f == ScopeMCPWrite {
			return true
		}
	}
	return false
}

// Store persists OAuth 2.1 clients, single-use auth codes, and rotating tokens in SQLite WAL.
// Raw codes, secrets, access tokens, and refresh tokens are NEVER stored in plaintext.
type Store struct {
	db         *sqlitedb.DB
	AccessTTL  time.Duration
	RefreshTTL time.Duration
	CodeTTL    time.Duration
}

const oauthSchema = `
CREATE TABLE IF NOT EXISTS oauth_clients (
	client_id TEXT PRIMARY KEY,
	client_name TEXT NOT NULL,
	redirect_uris_json TEXT NOT NULL,
	grant_types_json TEXT NOT NULL,
	token_endpoint_auth_method TEXT NOT NULL DEFAULT 'none',
	client_secret_hash TEXT NOT NULL DEFAULT '',
	created_by TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS oauth_auth_codes (
	code_hash TEXT PRIMARY KEY,
	family_id TEXT NOT NULL,
	client_id TEXT NOT NULL,
	user_id TEXT NOT NULL,
	project_id TEXT NOT NULL,
	scope TEXT NOT NULL,
	redirect_uri TEXT NOT NULL,
	code_challenge TEXT NOT NULL,
	code_challenge_method TEXT NOT NULL,
	resource TEXT NOT NULL DEFAULT '',
	expires_at TEXT NOT NULL,
	used_at TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_oauth_codes_family ON oauth_auth_codes(family_id);

CREATE TABLE IF NOT EXISTS oauth_tokens (
	id TEXT PRIMARY KEY,
	family_id TEXT NOT NULL,
	client_id TEXT NOT NULL,
	client_name TEXT NOT NULL DEFAULT '',
	user_id TEXT NOT NULL,
	project_id TEXT NOT NULL,
	scope TEXT NOT NULL,
	access_token_hash TEXT NOT NULL UNIQUE,
	access_hint TEXT NOT NULL DEFAULT '',
	refresh_token_hash TEXT NOT NULL UNIQUE,
	access_expires_at TEXT NOT NULL,
	refresh_expires_at TEXT NOT NULL,
	rotated_at TEXT NOT NULL DEFAULT '',
	revoked_at TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	last_used_at TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_oauth_tokens_family ON oauth_tokens(family_id);
CREATE INDEX IF NOT EXISTS idx_oauth_tokens_user ON oauth_tokens(user_id, created_at DESC);
`

// Open opens or initializes the OAuth 2.1 SQLite WAL store.
func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	db, err := sqlitedb.Open(path, sqlitedb.Options{Journal: "WAL", Readers: 2, BusyTimeoutMS: 10000})
	if err != nil {
		return nil, err
	}
	if err := db.Exec(oauthSchema); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("oauth schema: %w", err)
	}
	return &Store{
		db:         db,
		AccessTTL:  DefaultAccessTTL,
		RefreshTTL: DefaultRefreshTTL,
		CodeTTL:    DefaultAuthCodeTTL,
	}, nil
}

// Close releases SQLite connections.
func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

func sha256Hex(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func randToken(prefix string, nbytes int) (string, error) {
	buf := make([]byte, nbytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return prefix + base64.RawURLEncoding.EncodeToString(buf), nil
}

func tokenHint(raw string) string {
	if len(raw) <= 10 {
		return "arkm_••••"
	}
	return raw[:9] + "…" + raw[len(raw)-4:]
}

// NormalizeScope validates and normalizes OAuth scopes to canonical order.
// Empty defaults to least-privilege "mcp:read".
func NormalizeScope(raw string) (string, error) {
	fields := strings.Fields(strings.TrimSpace(raw))
	if len(fields) == 0 {
		return ScopeMCPRead, nil
	}
	hasRead, hasWrite := false, false
	for _, f := range fields {
		switch f {
		case ScopeMCPRead:
			hasRead = true
		case ScopeMCPWrite:
			hasWrite = true
			hasRead = true
		default:
			return "", fmt.Errorf("%w: unsupported scope %q (allowed: mcp:read, mcp:write)", ErrInvalidScope, f)
		}
	}
	if hasWrite {
		return ScopeMCPRead + " " + ScopeMCPWrite, nil
	}
	if hasRead {
		return ScopeMCPRead, nil
	}
	return ScopeMCPRead, nil
}

// ValidateRedirectURI checks that uri is a safe OAuth 2.1 redirect URI.
func ValidateRedirectURI(raw string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.Contains(raw, "#") {
		return ErrInvalidRedirect
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" {
		return ErrInvalidRedirect
	}
	scheme := strings.ToLower(u.Scheme)
	switch scheme {
	case "https":
		if u.Host == "" {
			return ErrInvalidRedirect
		}
		return nil
	case "http":
		host := strings.ToLower(u.Hostname())
		if host == "127.0.0.1" || host == "localhost" || host == "::1" {
			return nil
		}
		return fmt.Errorf("%w: http redirect_uri is only allowed for loopback hosts", ErrInvalidRedirect)
	case "javascript", "data", "vbscript", "file", "blob":
		return ErrInvalidRedirect
	default:
		if !reCustomScheme.MatchString(scheme) {
			return ErrInvalidRedirect
		}
		return nil
	}
}

// VerifyPKCES256 verifies verifier against S256 challenge in constant time.
func VerifyPKCES256(verifier, challenge string) bool {
	if !rePKCEChars.MatchString(verifier) || !rePKCEChars.MatchString(challenge) {
		return false
	}
	sum := sha256.Sum256([]byte(verifier))
	computed := base64.RawURLEncoding.EncodeToString(sum[:])
	return subtle.ConstantTimeCompare([]byte(computed), []byte(challenge)) == 1
}

// RegisterClient persists a new OAuth 2.1 client via DCR (RFC 7591).
func (s *Store) RegisterClient(ctx context.Context, req RegisterClientRequest) (Client, string, error) {
	if len(req.RedirectURIs) == 0 || len(req.RedirectURIs) > 10 {
		return Client{}, "", fmt.Errorf("%w: between 1 and 10 redirect_uris are required", ErrInvalidRedirect)
	}
	uris := make([]string, 0, len(req.RedirectURIs))
	seen := map[string]bool{}
	for _, raw := range req.RedirectURIs {
		u := strings.TrimSpace(raw)
		if err := ValidateRedirectURI(u); err != nil {
			return Client{}, "", err
		}
		if !seen[u] {
			seen[u] = true
			uris = append(uris, u)
		}
	}
	name := strings.TrimSpace(req.ClientName)
	if name == "" {
		name = "Remote MCP Client"
	}
	if len([]rune(name)) > 120 {
		name = string([]rune(name)[:120])
	}
	authMethod := strings.TrimSpace(req.TokenEndpointAuthMethod)
	if authMethod == "" {
		authMethod = "none"
	}
	if authMethod != "none" && authMethod != "client_secret_post" {
		return Client{}, "", errors.New("token_endpoint_auth_method must be 'none' or 'client_secret_post'")
	}
	grants := []string{"authorization_code", "refresh_token"}
	if len(req.GrantTypes) > 0 {
		for _, g := range req.GrantTypes {
			if g != "authorization_code" && g != "refresh_token" {
				return Client{}, "", fmt.Errorf("unsupported grant_type %q", g)
			}
		}
		grants = req.GrantTypes
	}

	clientSecret := ""
	secretHash := ""
	if authMethod == "client_secret_post" {
		var err error
		clientSecret, err = randToken("arkcs_", 24)
		if err != nil {
			return Client{}, "", err
		}
		secretHash = sha256Hex(clientSecret)
	}

	now := clock.Now().UTC().Format(time.RFC3339)
	c := Client{
		ClientID:                "arkc_" + rnd.Hex("oauth-client", 8),
		ClientName:              name,
		RedirectURIs:            uris,
		GrantTypes:              grants,
		TokenEndpointAuthMethod: authMethod,
		CreatedBy:               strings.TrimSpace(req.CreatedBy),
		CreatedAt:               now,
	}
	urisJSON, _ := json.Marshal(c.RedirectURIs)
	grantsJSON, _ := json.Marshal(c.GrantTypes)

	err := s.db.Write(ctx, func(q sqlitedb.Querier) error {
		_, err := q.ExecContext(ctx,
			`INSERT INTO oauth_clients(client_id, client_name, redirect_uris_json, grant_types_json, token_endpoint_auth_method, client_secret_hash, created_by, created_at)
			 VALUES(?,?,?,?,?,?,?,?)`,
			c.ClientID, c.ClientName, string(urisJSON), string(grantsJSON), c.TokenEndpointAuthMethod, secretHash, c.CreatedBy, c.CreatedAt)
		return err
	}, nil)
	if err != nil {
		return Client{}, "", err
	}
	return c, clientSecret, nil
}

func (s *Store) getClientWithSecret(ctx context.Context, clientID string) (Client, string, error) {
	var c Client
	var urisRaw, grantsRaw, secretHash string
	var found bool
	err := s.db.Read(ctx, func(q sqlitedb.Querier) error {
		row := q.QueryRowContext(ctx,
			`SELECT client_id, client_name, redirect_uris_json, grant_types_json, token_endpoint_auth_method, client_secret_hash, created_by, created_at
			 FROM oauth_clients WHERE client_id = ? LIMIT 1`, strings.TrimSpace(clientID))
		err := row.Scan(&c.ClientID, &c.ClientName, &urisRaw, &grantsRaw, &c.TokenEndpointAuthMethod, &secretHash, &c.CreatedBy, &c.CreatedAt)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		found = true
		return nil
	})
	if err != nil {
		return Client{}, "", err
	}
	if !found {
		return Client{}, "", ErrClientNotFound
	}
	_ = json.Unmarshal([]byte(urisRaw), &c.RedirectURIs)
	_ = json.Unmarshal([]byte(grantsRaw), &c.GrantTypes)
	return c, secretHash, nil
}

// GetClient looks up a registered OAuth client by client_id.
func (s *Store) GetClient(ctx context.Context, clientID string) (Client, error) {
	c, _, err := s.getClientWithSecret(ctx, clientID)
	return c, err
}

func hasRedirectURI(c Client, uri string) bool {
	for _, u := range c.RedirectURIs {
		if u == uri {
			return true
		}
	}
	return false
}

func checkClientSecret(c Client, secretHash, provided string) bool {
	if c.TokenEndpointAuthMethod != "client_secret_post" {
		return true
	}
	if provided == "" || secretHash == "" {
		return false
	}
	h := sha256Hex(provided)
	return subtle.ConstantTimeCompare([]byte(h), []byte(secretHash)) == 1
}
