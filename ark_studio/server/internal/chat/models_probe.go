// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"arkstudio/go/internal/assistcfg"
	"arkstudio/go/internal/compat/pytext"
)

const (
	modelsProbeTimeout  = 12 * time.Second
	modelsProbeMaxBytes = 4 << 20 // 4 MiB
	modelsProbeMaxCount = 500
	modelsProbeMaxURL   = 400
)

var (
	errBlockedProbeTarget = errors.New("probe target address is blocked")
	errBlockedRedirect    = errors.New("cross-host or cross-scheme redirect blocked")
	awsIPv6IMDS           = net.ParseIP("fd00:ec2::254")
	reVersionPathSuffix   = regexp.MustCompile(`(?i)/v\d+[a-z0-9._-]*$`)
	reBearerSecret        = regexp.MustCompile(`(?i)(bearer\s+)([^\s"';,]+)`)
)

// ProbeInputError represents a client-side validation or SSRF policy rejection (HTTP 400/409).
type ProbeInputError struct {
	Status  int
	Code    string
	Message string
}

func (e *ProbeInputError) Error() string { return e.Message }

// ProbeModelsInput configures one /models discovery probe.
type ProbeModelsInput struct {
	BaseURL  string
	APIKey   string
	Protocol string // "auto" | "openai" | "anthropic"
}

// ProbeModelsResult is the sanitized JSON-ready outcome of ProbeModels.
type ProbeModelsResult struct {
	OK             bool
	Protocol       string
	Endpoint       string
	Models         []string
	LatencyMS      int64
	Error          string
	SupportsManual bool
}

// IsLoopbackHost reports whether host refers to localhost / 127.0.0.0/8 / ::1.
func IsLoopbackHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	if h == "localhost" || strings.HasSuffix(h, ".localhost") {
		return true
	}
	if ip := net.ParseIP(h); ip != nil {
		return ip.IsLoopback()
	}
	return false
}

// ValidateProbeBaseURL validates an http(s) base URL for /models probing.
func ValidateProbeBaseURL(raw string) (*url.URL, string, error) {
	trimmed := strings.TrimRight(pytext.Strip(raw), "/")
	if trimmed == "" {
		return nil, "", &ProbeInputError{400, "INVALID_CONFIG", "base_url is required"}
	}
	if pytext.Len(trimmed) > modelsProbeMaxURL {
		return nil, "", &ProbeInputError{400, "INVALID_CONFIG", "base_url is too long"}
	}
	for _, r := range trimmed {
		if pytext.IsSpace(r) || r < 0x20 || r == 0x7f {
			return nil, "", &ProbeInputError{400, "INVALID_CONFIG", "base_url must not contain whitespace or control characters"}
		}
	}
	u, err := url.Parse(trimmed)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.Hostname() == "" || u.User != nil {
		return nil, "", &ProbeInputError{400, "INVALID_CONFIG", "base_url must be a valid http(s) URL without credentials"}
	}
	if ip := net.ParseIP(u.Hostname()); ip != nil && isBlockedMetadataIP(ip) {
		return nil, "", &ProbeInputError{400, "BLOCKED_TARGET", "target address is blocked by SSRF policy"}
	}
	return u, trimmed, nil
}

// isBlockedMetadataIP blocks cloud metadata & link-local addresses while allowing loopback.
func isBlockedMetadataIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip.IsLoopback() {
		return false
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

func safeModelsDialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	dialer := &net.Dialer{Timeout: 6 * time.Second, KeepAlive: -1}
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

// RedactSecret removes apiKey and bearer tokens from diagnostic error strings.
func RedactSecret(msg, secret string) string {
	out := msg
	if len(secret) >= 4 {
		out = strings.ReplaceAll(out, secret, "[REDACTED]")
	}
	out = reBearerSecret.ReplaceAllString(out, "${1}[REDACTED]")
	if len(out) > 400 {
		out = out[:400] + "…"
	}
	return out
}

func looksAnthropicURL(u *url.URL) bool {
	host := strings.ToLower(u.Hostname())
	path := strings.ToLower(strings.TrimRight(u.Path, "/"))
	return strings.Contains(host, "anthropic.com") || strings.HasSuffix(path, "/anthropic") || strings.Contains(path, "/anthropic/")
}

func hasVersionSuffix(path string) bool {
	return reVersionPathSuffix.MatchString(strings.TrimRight(path, "/"))
}

func probeHTTPClient(orig *url.URL) (*http.Client, func()) {
	proxyFn := http.ProxyFromEnvironment
	if IsLoopbackHost(orig.Hostname()) {
		proxyFn = nil
	}
	tr := &http.Transport{
		Proxy:             proxyFn,
		DialContext:       safeModelsDialContext,
		DisableKeepAlives: true,
	}
	cli := &http.Client{
		Timeout:   modelsProbeTimeout,
		Transport: tr,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return errBlockedRedirect
			}
			if !strings.EqualFold(req.URL.Host, orig.Host) || !strings.EqualFold(req.URL.Scheme, orig.Scheme) {
				req.Header.Del("Authorization")
				req.Header.Del("x-api-key")
				return errBlockedRedirect
			}
			return nil
		},
	}
	return cli, tr.CloseIdleConnections
}

type probeAttempt struct {
	status   int
	body     []byte
	endpoint string
	err      error
}

func doProbeGET(ctx context.Context, cli *http.Client, endpoint string, headers [][2]string) probeAttempt {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return probeAttempt{endpoint: endpoint, err: err}
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "ARK-Studio")
	for _, kv := range headers {
		if kv[1] != "" {
			req.Header.Set(kv[0], kv[1])
		}
	}
	resp, err := cli.Do(req)
	if err != nil {
		return probeAttempt{endpoint: endpoint, err: err}
	}
	defer resp.Body.Close()
	raw, readErr := io.ReadAll(io.LimitReader(resp.Body, modelsProbeMaxBytes+1))
	if readErr != nil {
		return probeAttempt{status: resp.StatusCode, endpoint: endpoint, err: readErr}
	}
	if len(raw) > modelsProbeMaxBytes {
		return probeAttempt{status: resp.StatusCode, endpoint: endpoint, err: errors.New("models response exceeded 4 MiB limit")}
	}
	return probeAttempt{status: resp.StatusCode, body: raw, endpoint: endpoint}
}

func extractModelID(item any) string {
	switch x := item.(type) {
	case string:
		return x
	case map[string]any:
		if id, ok := x["id"].(string); ok && strings.TrimSpace(id) != "" {
			return id
		}
		if name, ok := x["name"].(string); ok && strings.TrimSpace(name) != "" {
			trimmed := strings.TrimSpace(name)
			if strings.HasPrefix(trimmed, "models/") && len(trimmed) > len("models/") {
				return strings.TrimPrefix(trimmed, "models/")
			}
			return trimmed
		}
	}
	return ""
}

// parseModelsPayload extracts model identifiers from OpenAI/Anthropic {data:[...]},
// raw [...], or Ollama/Gemini {models:[...]} JSON responses.
func parseModelsPayload(raw []byte) ([]string, bool) {
	var decoded any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return nil, false
	}
	var list []any
	switch v := decoded.(type) {
	case []any:
		list = v
	case map[string]any:
		if d, ok := v["data"].([]any); ok {
			list = d
		} else if m, ok := v["models"].([]any); ok {
			list = m
		} else {
			return nil, false
		}
	default:
		return nil, false
	}
	seen := make(map[string]bool, len(list))
	out := make([]string, 0, len(list))
	for _, item := range list {
		rawID := extractModelID(item)
		clean, err := assistcfg.ValidModelName(rawID)
		if err != nil || seen[clean] {
			continue
		}
		seen[clean] = true
		out = append(out, clean)
		if len(out) >= modelsProbeMaxCount {
			break
		}
	}
	sort.Strings(out)
	return out, true
}

func probeErrorMessage(att probeAttempt, secret string) string {
	if att.err != nil {
		return RedactSecret(att.err.Error(), secret)
	}
	snippet := strings.TrimSpace(string(att.body))
	if len(snippet) > 220 {
		snippet = snippet[:220] + "…"
	}
	if snippet != "" {
		return RedactSecret(fmt.Sprintf("HTTP %d: %s", att.status, snippet), secret)
	}
	return "HTTP " + strconv.Itoa(att.status)
}

func isPolicyBlockErr(err error) bool {
	return errors.Is(err, errBlockedProbeTarget) || errors.Is(err, errBlockedRedirect)
}

func runOpenAIProbe(ctx context.Context, cli *http.Client, u *url.URL, trimmedBase, apiKey string) (probeAttempt, []string, bool, error) {
	var hdrs [][2]string
	if apiKey != "" {
		hdrs = append(hdrs, [2]string{"Authorization", "Bearer " + apiKey})
	}
	att := doProbeGET(ctx, cli, trimmedBase+"/models", hdrs)
	if isPolicyBlockErr(att.err) {
		return att, nil, false, att.err
	}
	if att.err == nil && att.status == http.StatusNotFound && !hasVersionSuffix(u.Path) {
		retry := doProbeGET(ctx, cli, trimmedBase+"/v1/models", hdrs)
		if isPolicyBlockErr(retry.err) {
			return retry, nil, false, retry.err
		}
		if retry.err == nil && retry.status >= 200 && retry.status < 300 {
			att = retry
		} else if retry.err == nil && retry.status != http.StatusNotFound {
			att = retry
		}
	}
	if att.err == nil && att.status >= 200 && att.status < 300 {
		if models, ok := parseModelsPayload(att.body); ok {
			return att, models, true, nil
		}
		att.err = errors.New("upstream returned unrecognized models JSON format")
	}
	return att, nil, false, nil
}

func runAnthropicProbe(ctx context.Context, cli *http.Client, u *url.URL, trimmedBase, apiKey string) (probeAttempt, []string, bool, error) {
	v1Base := trimmedBase
	if !hasVersionSuffix(u.Path) {
		v1Base = trimmedBase + "/v1"
	}
	endpoint := v1Base + "/models?limit=1000"
	hdrs := [][2]string{{"anthropic-version", "2023-06-01"}}
	if apiKey != "" {
		hdrs = append(hdrs, [2]string{"x-api-key", apiKey})
	}
	att := doProbeGET(ctx, cli, endpoint, hdrs)
	if isPolicyBlockErr(att.err) {
		return att, nil, false, att.err
	}
	if att.err == nil && att.status == http.StatusUnauthorized && apiKey != "" {
		bearerHdrs := [][2]string{{"anthropic-version", "2023-06-01"}, {"Authorization", "Bearer " + apiKey}}
		retry := doProbeGET(ctx, cli, endpoint, bearerHdrs)
		if isPolicyBlockErr(retry.err) {
			return retry, nil, false, retry.err
		}
		if retry.err == nil && retry.status >= 200 && retry.status < 300 {
			att = retry
		}
	}
	if att.err == nil && att.status >= 200 && att.status < 300 {
		if models, ok := parseModelsPayload(att.body); ok {
			return att, models, true, nil
		}
		att.err = errors.New("upstream returned unrecognized models JSON format")
	}
	return att, nil, false, nil
}

// ProbeModels probes available model IDs from an OpenAI- or Anthropic-compatible endpoint.
// Invalid URLs and SSRF/redirect blocks return *ProbeInputError (HTTP 400); upstream HTTP
// refusals, 404s, timeouts, and non-JSON responses return ok=false with supports_manual=true.
func ProbeModels(ctx context.Context, in ProbeModelsInput) (ProbeModelsResult, error) {
	proto := strings.ToLower(strings.TrimSpace(in.Protocol))
	if proto == "" {
		proto = "auto"
	}
	if proto != "auto" && proto != "openai" && proto != "anthropic" {
		return ProbeModelsResult{}, &ProbeInputError{400, "INVALID_CONFIG", "protocol must be auto, openai, or anthropic"}
	}
	u, trimmedBase, err := ValidateProbeBaseURL(in.BaseURL)
	if err != nil {
		return ProbeModelsResult{}, err
	}
	apiKey := strings.TrimSpace(in.APIKey)
	cli, cleanup := probeHTTPClient(u)
	defer cleanup()

	started := time.Now()
	policyErr := func(perr error) error {
		if errors.Is(perr, errBlockedRedirect) {
			return &ProbeInputError{400, "BLOCKED_TARGET", errBlockedRedirect.Error()}
		}
		return &ProbeInputError{400, "BLOCKED_TARGET", "target address is blocked by SSRF policy"}
	}
	buildOK := func(usedProto, endpoint string, models []string) ProbeModelsResult {
		if models == nil {
			models = []string{}
		}
		return ProbeModelsResult{
			OK:             true,
			Protocol:       usedProto,
			Endpoint:       endpoint,
			Models:         models,
			LatencyMS:      time.Since(started).Milliseconds(),
			SupportsManual: true,
		}
	}
	buildFail := func(usedProto string, att probeAttempt) ProbeModelsResult {
		return ProbeModelsResult{
			OK:             false,
			Protocol:       usedProto,
			Endpoint:       att.endpoint,
			Models:         []string{},
			LatencyMS:      time.Since(started).Milliseconds(),
			Error:          probeErrorMessage(att, apiKey),
			SupportsManual: true,
		}
	}

	switch proto {
	case "openai":
		att, models, ok, perr := runOpenAIProbe(ctx, cli, u, trimmedBase, apiKey)
		if perr != nil {
			return ProbeModelsResult{}, policyErr(perr)
		}
		if ok {
			return buildOK("openai", att.endpoint, models), nil
		}
		return buildFail("openai", att), nil
	case "anthropic":
		att, models, ok, perr := runAnthropicProbe(ctx, cli, u, trimmedBase, apiKey)
		if perr != nil {
			return ProbeModelsResult{}, policyErr(perr)
		}
		if ok {
			return buildOK("anthropic", att.endpoint, models), nil
		}
		return buildFail("anthropic", att), nil
	default: // auto
		if looksAnthropicURL(u) {
			att, models, ok, perr := runAnthropicProbe(ctx, cli, u, trimmedBase, apiKey)
			if perr != nil {
				return ProbeModelsResult{}, policyErr(perr)
			}
			if ok {
				return buildOK("anthropic", att.endpoint, models), nil
			}
			att2, models2, ok2, perr2 := runOpenAIProbe(ctx, cli, u, trimmedBase, apiKey)
			if perr2 != nil {
				return ProbeModelsResult{}, policyErr(perr2)
			}
			if ok2 {
				return buildOK("openai", att2.endpoint, models2), nil
			}
			return buildFail("anthropic", att), nil
		}
		att, models, ok, perr := runOpenAIProbe(ctx, cli, u, trimmedBase, apiKey)
		if perr != nil {
			return ProbeModelsResult{}, policyErr(perr)
		}
		if ok {
			return buildOK("openai", att.endpoint, models), nil
		}
		if att.err == nil && (att.status == http.StatusNotFound || att.status == http.StatusUnauthorized || att.status == http.StatusBadRequest) {
			att2, models2, ok2, perr2 := runAnthropicProbe(ctx, cli, u, trimmedBase, apiKey)
			if perr2 != nil {
				return ProbeModelsResult{}, policyErr(perr2)
			}
			if ok2 {
				return buildOK("anthropic", att2.endpoint, models2), nil
			}
		}
		return buildFail("openai", att), nil
	}
}
