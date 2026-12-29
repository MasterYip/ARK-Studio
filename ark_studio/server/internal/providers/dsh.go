// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package providers

import (
	"crypto/sha256"
	"encoding/hex"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"

	"arkstudio/go/internal/assistcfg"
	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
)

var dshVersionPathRe = regexp.MustCompile(`(?i)/v\d+[a-z0-9._-]*$`)

// dshEndpoint resolves the OpenAI-compatible base URL and API key used by
// host-level DeepSeek Harness (DSH): $ARK_PRIVATE_DIR/assistant.json (and
// assistcfg env fallbacks), then DSH-specific env vars matching authEnv["dsh"].
func dshEndpoint() (baseURL, apiKey string) {
	cfg, err := assistcfg.Load()
	if err == nil && cfg != nil {
		baseURL = strings.TrimRight(pytext.Strip(pyjson.Str(cfg.Value("base_url"))), "/")
		apiKey = pytext.Strip(pyjson.Str(cfg.Value("api_key")))
	}
	if baseURL == "" {
		baseURL = strings.TrimRight(pytext.Strip(os.Getenv("DEEPSEEK_BASE_URL")), "/")
	}
	if apiKey == "" {
		for _, name := range []string{"TENCENTHUB_API_KEY", "DEEPSEEK_API_KEY", "DSH_API_KEY"} {
			if v := pytext.Strip(os.Getenv(name)); v != "" {
				apiKey = v
				break
			}
		}
	}
	if baseURL == "" && apiKey != "" {
		baseURL = assistcfg.DefaultBaseURL
	}
	return baseURL, apiKey
}

func dshCacheKey(baseURL, apiKey string) string {
	sum := sha256.Sum256([]byte(apiKey))
	return baseURL + "\x00" + hex.EncodeToString(sum[:8])
}

func dshHasVersionSuffix(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	return dshVersionPathRe.MatchString(strings.TrimRight(u.Path, "/"))
}

func isLoopbackURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	h := strings.ToLower(strings.TrimSpace(u.Hostname()))
	if h == "localhost" || strings.HasSuffix(h, ".localhost") {
		return true
	}
	if ip := net.ParseIP(h); ip != nil {
		return ip.IsLoopback()
	}
	return false
}

func redactDSHSecret(msg, secret string) string {
	if secret = pytext.Strip(secret); secret != "" {
		msg = strings.ReplaceAll(msg, secret, "[redacted]")
	}
	return msg
}

// dshConfigModels reads the configured default model and curated models list
// from ARK Assistant's configuration so the default model is always listed
// first and serves as a graceful offline fallback when /models is unreachable.
func dshConfigModels(_ string) discovery {
	const method = "config:ARK assistant"
	cfg, err := assistcfg.Load()
	if err != nil || cfg == nil {
		return result(method, nil, "", "", "", false)
	}
	var models []*pyjson.Object
	def := ""
	add := func(raw string) {
		mid := CleanModelID(raw)
		if mid == "" || hasModel(models, mid) {
			return
		}
		if def == "" {
			def = mid
		}
		models = append(models, entry(mid, "detected", "config", mid+" (ARK assistant)", nil, ""))
	}
	add(pyjson.Str(cfg.Value("model")))
	for _, m := range assistcfg.ReadModels(cfg.Value("models")) {
		add(m)
	}
	return result(method, models, def, "", "", false)
}

func dshParseModels(body string) ([]*pyjson.Object, bool) {
	data, err := pyjson.Loads(body)
	if err != nil {
		return nil, false
	}
	rows := data
	if d, ok := data.(*pyjson.Object); ok {
		if v := d.Value("data"); v != nil {
			rows = v
		} else if v := d.Value("models"); v != nil {
			rows = v
		} else {
			return nil, false
		}
	}
	list, ok := rows.([]any)
	if !ok {
		return nil, false
	}
	var models []*pyjson.Object
	for _, row := range list {
		var raw any = row
		if d, ok := row.(*pyjson.Object); ok {
			if v := d.Value("id"); pyjson.Truthy(v) {
				raw = v
			} else if v := d.Value("name"); pyjson.Truthy(v) {
				if s, ok := v.(string); ok {
					raw = strings.TrimPrefix(pytext.Strip(s), "models/")
				}
			}
		}
		if id := CleanModelID(raw); id != "" && !hasModel(models, id) {
			models = append(models, entry(id, "detected", "api", "", nil, ""))
		}
	}
	return models, true
}

// dshIsNotFound reports a 404 answer, whether the getter set Status or only Error.
func dshIsNotFound(resp HTTPResult) bool {
	if resp.Status != nil {
		return *resp.Status == http.StatusNotFound
	}
	return strings.HasPrefix(strings.TrimSpace(resp.Error), "HTTP 404")
}

func dshHTTPError(resp HTTPResult) string {
	if resp.Error != "" {
		return resp.Error
	}
	if resp.Status != nil && (*resp.Status < 200 || *resp.Status >= 300) {
		return "HTTP " + strconv.Itoa(*resp.Status)
	}
	return ""
}

// dshAPIModels probes GET <base_url>/models (with /v1/models fallback when
// base_url has no version suffix and /models returns 404) using the resolved
// ARK Assistant / DSH credentials.
func dshAPIModels(baseURL, apiKey string, get func(string, [][2]string) HTTPResult) discovery {
	const method = "api:GET /models"
	baseURL = strings.TrimRight(pytext.Strip(baseURL), "/")
	if baseURL == "" {
		return result(method, nil, "", "", "no endpoint configured", false)
	}
	if apiKey == "" && !isLoopbackURL(baseURL) {
		return result(method, nil, "", "", "", false)
	}
	headers := [][2]string{{"Accept", "application/json"}}
	if apiKey != "" {
		headers = append(headers, [2]string{"Authorization", "Bearer " + apiKey})
	}
	resp := get(baseURL+"/models", headers)
	if dshIsNotFound(resp) && !dshHasVersionSuffix(baseURL) {
		if retry := get(baseURL+"/v1/models", headers); !dshIsNotFound(retry) {
			resp = retry
		}
	}
	if errText := dshHTTPError(resp); errText != "" {
		if errText == "probing disabled" {
			return result(method, nil, "", "", "", false)
		}
		return result(method, nil, "", "", shortError(redactDSHSecret("models endpoint "+errText, apiKey)), false)
	}
	models, ok := dshParseModels(resp.Body)
	if !ok {
		return result(method, nil, "", "", "models endpoint returned no model list", false)
	}
	if len(models) == 0 {
		return result(method, nil, "", "", "models endpoint listed no models", false)
	}
	return result(method, models, "", "", "", true)
}

func (c *Catalog) discoverDSHRemote() discovery {
	if c.Runner == nil {
		return result("api:GET /models", nil, "", "", "", false)
	}
	base, key := dshEndpoint()
	cacheKey := dshCacheKey(base, key)
	t := now()
	ttl := c.TTL.Seconds()
	// The remote list follows the catalog TTL so a long-running server picks
	// up newly added models without a manual refresh. With TTL <= 0 (direct
	// tests) keep the historical cache-until-explicit-or-key-change behavior.
	// Also expire when the catalog snapshot cache itself has elapsed: its
	// timestamp predates the probe, so relying on dshRemoteAt alone could keep
	// a remote list one extra TTL in a real Snapshot flow.
	c.stateMu.Lock()
	remote, ok := c.remote["dsh"]
	stale := c.TTL > 0 && (t-c.dshRemoteAt >= ttl ||
		(c.cached != nil && t-c.cachedAt >= ttl))
	sameTarget := ok && c.dshRemoteKey == cacheKey
	c.stateMu.Unlock()
	if c.explicit || !sameTarget || stale {
		fresh := dshAPIModels(base, key, c.Runner.HTTPGet)
		// An automatic TTL refresh that fails keeps the last good remote list
		// so a transient outage does not drop already-discovered models.
		if stale && !c.explicit && sameTarget && fresh.err != "" && len(remote.models) > 0 {
			c.stateMu.Lock()
			c.dshRemoteAt = now()
			c.stateMu.Unlock()
			return remote
		}
		remote = fresh
		c.stateMu.Lock()
		if c.remote == nil {
			c.remote = map[string]discovery{}
		}
		c.remote["dsh"] = remote
		c.dshRemoteKey = cacheKey
		c.dshRemoteAt = now()
		c.stateMu.Unlock()
	}
	return remote
}
