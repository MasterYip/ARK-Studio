// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package modelaccounts

// Extensible QuotaProber registry and 5 high-value provider probes (T-0632):
//   1. Antigravity OAuth (agy -p /usage --output-format json)
//   2. Claude Code OAuth (GET https://api.anthropic.com/api/oauth/usage)
//   3. Codex ChatGPT OAuth (GET https://chatgpt.com/backend-api/wham/usage, fallback rollout-*.jsonl)
//   4. Official credit APIs: OpenRouter (/api/v1/key + /api/v1/credits) & DeepSeek (/user/balance)
//   5. Custom relay safe GET probe chain: /api/usage/token -> /v1/dashboard/billing/* -> /v1/credits
//      (API-key accounts, and subscription folders that sign in with a stored key, T-0732)
//
// Security & anti-abuse guarantees:
//   - Zero inference / billing endpoints ever called (no /chat/completions, /messages, /responses).
//   - Only probes hardcoded official endpoints OR the account's saved base_url origin.
//   - Refuses cross-host redirects and strips auth headers defensively.
//   - Response body capped at 256 KB; timeout 9s; proxy via EffectiveProxy.
//   - Never logs or returns access_token, refresh_token, api_key, or Authorization headers.
//   - Personal accounts NEVER consult server environment variables (AUD-04).

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/providers"
)

const (
	quotaHTTPTimeout = 9 * time.Second
	quotaMaxBody     = 256 << 10 // 256 KB

	claudeOAuthUsageURL = "https://api.anthropic.com/api/oauth/usage"
	codexWhamUsageURL   = "https://chatgpt.com/backend-api/wham/usage"
	openRouterKeyURL    = "https://openrouter.ai/api/v1/key"
	openRouterCredsURL  = "https://openrouter.ai/api/v1/credits"
	deepseekBalanceURL  = "https://api.deepseek.com/user/balance"
)

// QuotaProbeInput carries sanitized inputs for a single account quota probe.
type QuotaProbeInput struct {
	Data   Data
	Acct   Account
	Key    string
	Root   string
	Proxy  string
	Direct bool
	Getenv func(string) string
	Prev   Quota
	HasPrv bool
}

// QuotaProber probes one provider/relay class for remaining quota.
type QuotaProber interface {
	Name() string
	Capabilities(a Account) (QuotaCaps, bool)
	TTL() time.Duration
	Probe(in QuotaProbeInput) Quota
}

var (
	quotaProbersMu sync.RWMutex
	quotaProbers   = []QuotaProber{
		agyQuotaProber{},
		claudeOAuthQuotaProber{},
		codexWhamQuotaProber{},
		openCodeQuotaProber{},
		openRouterQuotaProber{},
		deepseekQuotaProber{},
		customRelayQuotaProber{},
	}
)

// RegisterQuotaProber appends a custom prober to the registry (highest-priority
// built-in probers match first; extensions match after).
func RegisterQuotaProber(p QuotaProber) {
	if p == nil {
		return
	}
	quotaProbersMu.Lock()
	quotaProbers = append(quotaProbers, p)
	quotaProbersMu.Unlock()
}

func matchQuotaProber(a Account) (QuotaProber, QuotaCaps, bool) {
	quotaProbersMu.RLock()
	probers := append([]QuotaProber(nil), quotaProbers...)
	quotaProbersMu.RUnlock()
	for _, p := range probers {
		if caps, ok := p.Capabilities(a); ok {
			return p, caps, true
		}
	}
	return nil, QuotaCaps{}, false
}

// QuotaHTTPGet performs a safe, bounded GET request for quota probing (tests replace it).
// Enforces 9s timeout, 256 KB response limit, account proxy, and blocks cross-host redirects.
var QuotaHTTPGet = defaultQuotaHTTPGet

var (
	defaultQuotaHTTPGetPtr  = reflect.ValueOf(defaultQuotaHTTPGet).Pointer()
	quotaHTTPGetWithHeaders = defaultQuotaHTTPGetHook
)

func defaultQuotaHTTPGetHook(raw string, headers [][2]string, proxy string, direct bool) (int, http.Header, []byte, error) {
	if QuotaHTTPGet != nil && reflect.ValueOf(QuotaHTTPGet).Pointer() != defaultQuotaHTTPGetPtr {
		status, body, err := QuotaHTTPGet(raw, headers, proxy, direct)
		return status, nil, body, err
	}
	return defaultQuotaHTTPGetWithHeaders(raw, headers, proxy, direct)
}

func quotaProbeHTTPGet(key, raw string, headers [][2]string, proxy string, direct bool) (int, []byte, error) {
	status, respHdr, body, err := quotaHTTPGetWithHeaders(raw, headers, proxy, direct)
	if err == nil && key != "" && respHdr != nil {
		RecordHeaderQuota(key, respHdr, status)
	}
	return status, body, err
}

var (
	errCrossHostRedirect  = errors.New("cross-host redirect blocked")
	errBlockedProbeTarget = errors.New("probe target address blocked")
	awsIPv6IMDS           = net.ParseIP("fd00:ec2::254")
)

// isBlockedMetadataIP blocks link-local and cloud metadata endpoints
// (169.254.0.0/16, ::ffff:169.254.0.0/112, fe80::/10, fd00:ec2::254, 100.100.100.200).
func isBlockedMetadataIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip4 := ip.To4(); ip4 != nil {
		if ip4[0] == 169 && ip4[1] == 254 {
			return true
		}
		if ip4[0] == 100 && ip4[1] == 100 && ip4[2] == 100 && ip4[3] == 200 {
			return true
		}
		return false
	}
	if ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() {
		return true
	}
	return awsIPv6IMDS != nil && ip.Equal(awsIPv6IMDS)
}

func safeProbeDialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	dialer := &net.Dialer{Timeout: 5 * time.Second, KeepAlive: -1}
	if ip := net.ParseIP(host); ip != nil {
		if isBlockedMetadataIP(ip) {
			return nil, errBlockedProbeTarget
		}
		return dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
	}
	addrs, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, err
	}
	if len(addrs) == 0 {
		return nil, errBlockedProbeTarget
	}
	for _, a := range addrs {
		if isBlockedMetadataIP(a.IP) {
			return nil, errBlockedProbeTarget
		}
	}
	var lastErr error
	for _, a := range addrs {
		conn, derr := dialer.DialContext(ctx, network, net.JoinHostPort(a.IP.String(), port))
		if derr == nil {
			return conn, nil
		}
		lastErr = derr
	}
	return nil, lastErr
}

func defaultQuotaHTTPGet(raw string, headers [][2]string, proxy string, direct bool) (int, []byte, error) {
	status, _, body, err := defaultQuotaHTTPGetWithHeaders(raw, headers, proxy, direct)
	return status, body, err
}

func defaultQuotaHTTPGetWithHeaders(raw string, headers [][2]string, proxy string, direct bool) (int, http.Header, []byte, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return 0, nil, nil, errors.New("invalid probe URL")
	}
	if ip := net.ParseIP(u.Hostname()); ip != nil && isBlockedMetadataIP(ip) {
		return 0, nil, nil, errBlockedProbeTarget
	}
	transport := &http.Transport{
		Proxy:             http.ProxyFromEnvironment,
		DialContext:       safeProbeDialContext,
		DisableKeepAlives: true,
	}
	defer transport.CloseIdleConnections()
	if direct {
		transport.Proxy = nil
	} else if proxy != "" {
		if pu, err := url.Parse(proxy); err == nil {
			transport.Proxy = http.ProxyURL(pu)
		}
	}
	origScheme := strings.ToLower(u.Scheme)
	origHost := strings.ToLower(u.Host)
	client := &http.Client{
		Timeout:   quotaHTTPTimeout,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return errors.New("too many redirects")
			}
			if strings.ToLower(req.URL.Scheme) != origScheme || strings.ToLower(req.URL.Host) != origHost {
				req.Header.Del("Authorization")
				req.Header.Del("x-api-key")
				req.Header.Del("x-goog-api-key")
				return errCrossHostRedirect
			}
			return nil
		},
	}
	req, err := http.NewRequest(http.MethodGet, u.String(), nil)
	if err != nil {
		return 0, nil, nil, err
	}
	for _, h := range headers {
		req.Header.Set(h[0], h[1])
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, quotaMaxBody))
	return resp.StatusCode, resp.Header.Clone(), body, err
}

var (
	secretBearerRe = regexp.MustCompile(`(?i)(bearer\s+)[A-Za-z0-9._~+/=-]{8,}`)
	secretKeyRe    = regexp.MustCompile(`\b(sk-[A-Za-z0-9_-]{8,}|eyJ[A-Za-z0-9_-]{12,}\.[A-Za-z0-9_-]{8,}\.?[A-Za-z0-9_-]*)`)
)

// sanitizeQuotaError redacts secrets, bearer tokens, API keys, and JWTs from any error message.
func sanitizeQuotaError(msg string, secrets ...string) string {
	for _, s := range secrets {
		msg = redact(msg, strings.TrimSpace(s))
	}
	msg = secretBearerRe.ReplaceAllString(msg, "${1}***")
	msg = secretKeyRe.ReplaceAllString(msg, "***")
	return shortText(msg)
}

func probeDirForAccount(root string, a Account) string {
	if a.Host {
		if a.Harness == HarnessAntigravity {
			return "" // agy's server default (~/.gemini)
		}
		if a.ConfigDir != "" {
			return a.ConfigDir
		}
		return HostDir(a.Harness, ServerHome())
	}
	return AccountDir(root, a)
}

func baseOriginAndHost(raw string) (origin, host string) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", ""
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return "", ""
	}
	return strings.ToLower(u.Scheme) + "://" + u.Host, strings.ToLower(u.Hostname())
}

func isOfficialNonQuotaHost(host string) bool {
	switch strings.ToLower(strings.TrimSpace(host)) {
	case "api.openai.com", "api.anthropic.com", "generativelanguage.googleapis.com",
		"openrouter.ai", "api.deepseek.com":
		return true
	}
	return strings.HasSuffix(host, ".openai.com") || strings.HasSuffix(host, ".anthropic.com") ||
		strings.HasSuffix(host, ".googleapis.com") || strings.HasSuffix(host, ".openrouter.ai")
}

func floatPtr(v float64) *float64 {
	r := math.Round(v*10000) / 10000
	return &r
}

func parseJSONFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return 0, false
		}
		return x, true
	case int64:
		return float64(x), true
	case int:
		return float64(x), true
	case json.Number:
		f, err := x.Float64()
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return 0, false
		}
		return f, true
	case string:
		s := strings.TrimSpace(x)
		if s == "" {
			return 0, false
		}
		f, err := strconv.ParseFloat(s, 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return 0, false
		}
		return f, true
	}
	return 0, false
}

// ------------------------------------------------------------ 1. Antigravity CLI

type agyQuotaProber struct{}

func (agyQuotaProber) Name() string       { return "antigravity_cli" }
func (agyQuotaProber) TTL() time.Duration { return QuotaCLITTL }
func (agyQuotaProber) Capabilities(a Account) (QuotaCaps, bool) {
	if a.Harness == HarnessAntigravity && a.Subscription() {
		return QuotaCaps{CanRefresh: true, Mode: "upstream"}, true
	}
	return QuotaCaps{}, false
}
func (agyQuotaProber) Probe(in QuotaProbeInput) Quota {
	dir := probeDirForAccount(in.Root, in.Acct)
	out, msg := AgyUsage(dir, in.Proxy, in.Direct)
	now := Now()
	q := Quota{Kind: QuotaKindWindow, At: now, Source: QuotaSourcePollCLI}
	if len(out) > 0 {
		q.Limits = providers.AntigravityUsage(out, now)
	}
	if q.Limits != nil {
		q.ProbeState = ProbeStateOK
		return q
	}
	if msg == "" {
		msg = "agy reported no quota."
	}
	q.Error = sanitizeQuotaError(msg)
	q.ProbeState = ProbeStateError
	if in.HasPrv && in.Prev.Limits != nil {
		q.Limits = in.Prev.Limits.Copy()
		q.Stale = true
	}
	return q
}

// ------------------------------------------------------------ 2. Claude Code OAuth

type claudeOAuthQuotaProber struct{}

func (claudeOAuthQuotaProber) Name() string       { return "claude_oauth" }
func (claudeOAuthQuotaProber) TTL() time.Duration { return QuotaHTTPTTL }
func (claudeOAuthQuotaProber) Capabilities(a Account) (QuotaCaps, bool) {
	// A key folder has no Claude.ai sign-in to ask (T-0732).
	if a.Harness == HarnessClaude && a.Subscription() && !IsKeyFolder(a) {
		return QuotaCaps{CanRefresh: true, Mode: "upstream"}, true
	}
	return QuotaCaps{}, false
}

func readClaudeOAuthToken(dir string) string {
	if dir == "" {
		return ""
	}
	raw, err := os.ReadFile(filepath.Join(dir, ".credentials.json"))
	if err != nil || len(raw) == 0 || len(raw) > 512<<10 {
		return ""
	}
	var doc struct {
		ClaudeAiOauth *struct {
			AccessToken string `json:"accessToken"`
		} `json:"claudeAiOauth"`
	}
	if json.Unmarshal(raw, &doc) != nil || doc.ClaudeAiOauth == nil {
		return ""
	}
	return strings.TrimSpace(doc.ClaudeAiOauth.AccessToken)
}

func (claudeOAuthQuotaProber) Probe(in QuotaProbeInput) Quota {
	now := Now()
	dir := probeDirForAccount(in.Root, in.Acct)
	token := readClaudeOAuthToken(dir)
	return probeClaudeOAuthUsage(in, token, now)
}

func probeClaudeOAuthUsage(in QuotaProbeInput, token string, now time.Time) Quota {
	q := Quota{Kind: QuotaKindWindow, At: now, Source: QuotaSourcePollAPI}
	preserveFallback := func(state, errMsg string) Quota {
		q.ProbeState = state
		q.Error = sanitizeQuotaError(errMsg, token)
		if in.HasPrv && in.Prev.Limits != nil {
			q.Limits = in.Prev.Limits.Copy()
			q.Source = in.Prev.Source
			q.Stale = true
		}
		return q
	}
	if token == "" {
		return preserveFallback(ProbeStateAuthError, "Claude OAuth token is not available; sign in again.")
	}
	headers := [][2]string{
		{"Authorization", "Bearer " + token},
		{"anthropic-beta", "oauth-2025-04-20"},
		{"Accept", "application/json"},
	}
	status, body, err := quotaProbeHTTPGet(in.Key, claudeOAuthUsageURL, headers, in.Proxy, in.Direct)
	if err != nil {
		return preserveFallback(ProbeStateError, err.Error())
	}
	if status == 401 || status == 403 {
		return preserveFallback(ProbeStateAuthError, fmt.Sprintf("HTTP %d", status))
	}
	if status == 429 {
		return preserveFallback(ProbeStateRateLimited, "HTTP 429")
	}
	if status < 200 || status >= 300 {
		msg := relayMessage(body)
		if msg != "" {
			msg = fmt.Sprintf("HTTP %d: %s", status, msg)
		} else {
			msg = fmt.Sprintf("HTTP %d", status)
		}
		return preserveFallback(ProbeStateError, msg)
	}
	limits := providers.ParseClaudeOAuthUsage(body, now)
	if limits == nil {
		return preserveFallback(ProbeStateError, "Claude usage response contained no windows.")
	}
	q.Limits = limits
	q.ProbeState = ProbeStateOK
	return q
}

// ------------------------------------------------------------ 3. Codex ChatGPT OAuth

type codexWhamQuotaProber struct{}

func (codexWhamQuotaProber) Name() string       { return "codex_wham" }
func (codexWhamQuotaProber) TTL() time.Duration { return QuotaHTTPTTL }
func (codexWhamQuotaProber) Capabilities(a Account) (QuotaCaps, bool) {
	// A key folder has no ChatGPT sign-in to ask; its relay is probed
	// instead (customRelayQuotaProber, T-0732).
	if a.Harness == HarnessCodex && a.Subscription() && !IsKeyFolder(a) {
		return QuotaCaps{CanRefresh: true, Mode: "upstream"}, true
	}
	return QuotaCaps{}, false
}

func readCodexOAuthTokens(dir string) (accessToken, accountID string) {
	if dir == "" {
		return "", ""
	}
	raw, err := os.ReadFile(filepath.Join(dir, "auth.json"))
	if err != nil || len(raw) == 0 || len(raw) > 512<<10 {
		return "", ""
	}
	var doc struct {
		AuthMode string `json:"auth_mode"`
		Tokens   *struct {
			AccessToken string `json:"access_token"`
			IDToken     string `json:"id_token"`
			AccountID   string `json:"account_id"`
		} `json:"tokens"`
	}
	if json.Unmarshal(raw, &doc) != nil || doc.Tokens == nil {
		return "", ""
	}
	mode := strings.ToLower(strings.NewReplacer("_", "", "-", "").Replace(strings.TrimSpace(doc.AuthMode)))
	if mode == "apikey" {
		return "", ""
	}
	accessToken = strings.TrimSpace(doc.Tokens.AccessToken)
	accountID = strings.TrimSpace(doc.Tokens.AccountID)
	if accountID == "" && doc.Tokens.IDToken != "" {
		accountID = jwtChatGPTAccountID(doc.Tokens.IDToken)
	}
	return accessToken, accountID
}

func jwtChatGPTAccountID(token string) string {
	parts := strings.Split(token, ".")
	if len(parts) < 2 || len(parts[1]) > 64<<10 {
		return ""
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	if err != nil {
		return ""
	}
	var claims map[string]any
	if json.Unmarshal(raw, &claims) != nil {
		return ""
	}
	if auth, ok := claims["https://api.openai.com/auth"].(map[string]any); ok {
		if id, ok := auth["chatgpt_account_id"].(string); ok {
			return strings.TrimSpace(id)
		}
	}
	return ""
}

func (codexWhamQuotaProber) Probe(in QuotaProbeInput) Quota {
	now := Now()
	dir := probeDirForAccount(in.Root, in.Acct)
	token, acctID := readCodexOAuthTokens(dir)
	return probeCodexWhamUsage(in, token, acctID, dir, now)
}

func probeCodexWhamUsage(in QuotaProbeInput, token, acctID, rolloutDir string, now time.Time) Quota {
	q := Quota{Kind: QuotaKindWindow, At: now, Source: QuotaSourcePollAPI}

	fallback := func(state, errMsg string) Quota {
		q.ProbeState = state
		q.Error = sanitizeQuotaError(errMsg, token)
		var best *pyjson.Object
		src := ""
		if in.HasPrv && in.Prev.Limits != nil {
			best = in.Prev.Limits.Copy()
			src = in.Prev.Source
		}
		if rolloutDir != "" {
			if rl := providers.CodexHomeRateLimits(rolloutDir); rl != nil {
				rlAt, _ := rl.Value("at").(string)
				bestAt := ""
				if best != nil {
					bestAt, _ = best.Value("at").(string)
				}
				if best == nil || rlAt >= bestAt {
					best = rl
					src = QuotaSourceRollout
				}
			}
		}
		if best != nil {
			q.Limits = best
			if src != "" {
				q.Source = src
			}
			q.Stale = true
		}
		return q
	}

	if token == "" {
		if rolloutDir != "" {
			if rl := providers.CodexHomeRateLimits(rolloutDir); rl != nil {
				q.Limits = rl
				q.Source = QuotaSourceRollout
				q.ProbeState = ProbeStateOK
				return q
			}
		}
		return fallback(ProbeStateAuthError, "ChatGPT OAuth token is not available; sign in again.")
	}
	headers := [][2]string{
		{"Authorization", "Bearer " + token},
		{"Accept", "application/json"},
	}
	if acctID != "" {
		headers = append(headers, [2]string{"ChatGPT-Account-Id", acctID})
	}
	status, body, err := quotaProbeHTTPGet(in.Key, codexWhamUsageURL, headers, in.Proxy, in.Direct)
	if err != nil {
		return fallback(ProbeStateError, err.Error())
	}
	if status == 401 || status == 403 {
		return fallback(ProbeStateAuthError, fmt.Sprintf("HTTP %d", status))
	}
	if status == 429 {
		return fallback(ProbeStateRateLimited, "HTTP 429")
	}
	if status < 200 || status >= 300 {
		msg := relayMessage(body)
		if msg != "" {
			msg = fmt.Sprintf("HTTP %d: %s", status, msg)
		} else {
			msg = fmt.Sprintf("HTTP %d", status)
		}
		return fallback(ProbeStateError, msg)
	}
	limits := providers.ParseCodexWhamUsage(body, now)
	if limits == nil {
		return fallback(ProbeStateError, "Codex usage response contained no windows.")
	}
	q.Limits = limits
	q.ProbeState = ProbeStateOK
	return q
}
