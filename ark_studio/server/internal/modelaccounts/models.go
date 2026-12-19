// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package modelaccounts

// The models of an account.  An API-key account asks its relay (or the
// official API) which models the key may use:
//
//	gemini     GET {base}/v1beta/models  (x-goog-api-key), then the
//	           OpenAI form GET {base}/v1/models (Bearer) when the relay
//	           has no Gemini list
//	anthropic  GET {base}/v1/models  (x-api-key or Bearer, anthropic-version)
//	openai     GET {base}/models     (Bearer; base is the /v1 root)
//
// through the account's proxy.  A subscription folder whose CLI signs in
// with a stored key (keyfolder.go, T-0732) asks its relay the same way with
// the folder's key; a Codex one first asks for the Codex list
// (models_keyfolder.go).  The answer is kept in memory per account (and its
// base URL, key variable, key kind and, for a key folder, its sign-in
// files): read again when the providers are refreshed, the account's row
// asks for it, or it is older than ModelsTTL (the old list is still shown
// while the new one is read).  A refusal
// keeps the relay's own message (secrets removed), which the account's
// row shows.  Account.Models are extra ids an admin names; the launch
// dialog shows both, the extra ones marked.

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/providers"
)

// ModelList is what an account's relay listed.
type ModelList struct {
	Models []ListedModel
	Error  string
	At     string
	key    string
	// fetched: when it was read (ModelsTTL); refresh reads it again.
	fetched time.Time
	refresh func()
}

// ListedModel is one model of a relay's list.
type ListedModel struct {
	ID, Label string
}

var modelCache = struct {
	sync.Mutex
	m map[string]ModelList
}{m: map[string]ModelList{}}

// modelsKey is what the list depends on.
func modelsKey(a Account) string {
	parts := []string{a.Harness, a.BaseURL, a.KeyEnv, a.KeyKind, a.APIKeyHint}
	if kf, ok := keyFolderOf(a); ok {
		parts = append(parts, "folder", kf.fp)
	}
	return strings.Join(parts, "\x00")
}

// ListsModels reports an account whose models ARK can ask for: an API-key
// account, or a subscription folder that signs in with a stored key.
func ListsModels(a Account) bool {
	spec, _ := SpecOf(a.Harness)
	return spec.ModelAPI != "" && (!a.Subscription() || IsKeyFolder(a))
}

// ModelsTTL is how long a list is used before it is read again.
var ModelsTTL = 30 * time.Minute

func modelsFresh(ml ModelList) bool {
	return !ml.fetched.IsZero() && Now().Sub(ml.fetched) < ModelsTTL
}

// CachedModels is the last list read for the account (false when none, or
// when its settings changed since).  An expired list is still returned
// while a new one is read in the background.
func CachedModels(a Account) (ModelList, bool) {
	mk := modelsKey(a)
	modelCache.Lock()
	ml, ok := modelCache.m[a.ID]
	modelCache.Unlock()
	if !ok || ml.key != mk {
		return ModelList{}, false
	}
	if !modelsFresh(ml) && ml.refresh != nil {
		startModelsRefresh(a.ID+"\x00"+mk, ml.refresh)
	}
	return ml, true
}

// ForgetModels drops an account's list.
func ForgetModels(id string) {
	modelCache.Lock()
	delete(modelCache.m, id)
	modelCache.Unlock()
}

// HTTPGet fetches a model list (tests replace it): status, body, error.
// proxy "" with direct false uses the server's own proxy variables.
var HTTPGet = defaultHTTPGet

var (
	defaultHTTPGetPtr  = reflect.ValueOf(defaultHTTPGet).Pointer()
	httpGetWithHeaders = defaultHTTPGetHook
)

func defaultHTTPGetHook(raw string, headers [][2]string, proxy string, direct bool) (int, http.Header, []byte, error) {
	if HTTPGet != nil && reflect.ValueOf(HTTPGet).Pointer() != defaultHTTPGetPtr {
		status, body, err := HTTPGet(raw, headers, proxy, direct)
		return status, nil, body, err
	}
	return defaultHTTPGetWithHeaders(raw, headers, proxy, direct)
}

func defaultHTTPGet(raw string, headers [][2]string, proxy string, direct bool) (int, []byte, error) {
	status, _, body, err := defaultHTTPGetWithHeaders(raw, headers, proxy, direct)
	return status, body, err
}

func defaultHTTPGetWithHeaders(raw string, headers [][2]string, proxy string, direct bool) (int, http.Header, []byte, error) {
	if u, err := url.Parse(strings.TrimSpace(raw)); err == nil {
		if ip := net.ParseIP(u.Hostname()); ip != nil && isBlockedMetadataIP(ip) {
			return 0, nil, nil, errBlockedProbeTarget
		}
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
		if u, err := url.Parse(proxy); err == nil {
			transport.Proxy = http.ProxyURL(u)
		}
	}
	client := &http.Client{Timeout: 12 * time.Second, Transport: transport}
	req, err := http.NewRequest("GET", raw, nil)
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
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	return resp.StatusCode, resp.Header.Clone(), body, err
}

// RefreshModels asks the account's relay for its models and keeps the
// answer.  getenv reads the key variable.
func RefreshModels(d Data, a Account, getenv func(string) string) ModelList {
	if !ListsModels(a) {
		return ModelList{}
	}
	ra, kf, _ := relayAccount(a)
	key, err := relayKey(a, kf, getenv)
	now := Now()
	ml := ModelList{At: now.Format(time.RFC3339), key: modelsKey(a), fetched: now,
		refresh: func() { RefreshModels(d, a, getenv) }}
	if err != nil {
		ml.Error = err.Error()
	} else if key == "" {
		if a.Subscription() {
			ml.Error = "The folder's stored key could not be read."
		} else if a.KeyEnv != "" {
			ml.Error = "The key variable " + a.KeyEnv + " is not set on the server."
		} else {
			ml.Error = "No API key is stored for this account."
		}
	} else {
		ml.Models, ml.Error = discover(ra, key, EffectiveProxy(d, a), a.Proxy == ProxyDirect)
	}
	modelCache.Lock()
	modelCache.m[a.ID] = ml
	modelCache.Unlock()
	return ml
}

var pendingModels = struct {
	sync.Mutex
	m map[string]bool
}{m: map[string]bool{}}

// EnsureModels reads an account's list in the background, once at a time,
// when none is kept for its settings or the kept one has expired.
func EnsureModels(d Data, a Account, getenv func(string) string) {
	if !ListsModels(a) {
		return
	}
	mk := modelsKey(a)
	modelCache.Lock()
	ml, ok := modelCache.m[a.ID]
	modelCache.Unlock()
	if ok && ml.key == mk && modelsFresh(ml) {
		return
	}
	startModelsRefresh(a.ID+"\x00"+mk, func() { RefreshModels(d, a, getenv) })
}

// startModelsRefresh runs refresh in the background unless one for key is
// running; the mark is cleared when it ends, so an expired list is read
// again later.
func startModelsRefresh(key string, refresh func()) {
	pendingModels.Lock()
	if pendingModels.m[key] {
		pendingModels.Unlock()
		return
	}
	pendingModels.m[key] = true
	pendingModels.Unlock()
	go func() {
		defer func() {
			pendingModels.Lock()
			delete(pendingModels.m, key)
			pendingModels.Unlock()
		}()
		refresh()
	}()
}

// RefreshAllModels reads the lists of every account that has one, at most
// four at a time.
func RefreshAllModels(d Data, getenv func(string) string) {
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)
	for _, a := range d.Accounts {
		if !ListsModels(a) {
			continue
		}
		wg.Add(1)
		go func(a Account) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			RefreshModels(d, a, getenv)
		}(a)
	}
	wg.Wait()
}

func discover(a Account, key, proxy string, direct bool) ([]ListedModel, string) {
	spec, _ := SpecOf(a.Harness)
	base := strings.TrimRight(a.BaseURL, "/")
	if base == "" {
		base = spec.DefaultBase
	}
	quotaKey := QuotaKey(a.Harness, a.ID)
	getStatus := func(u string, headers [][2]string) (int, []byte, string) {
		status, respHdr, body, err := httpGetWithHeaders(u, append(headers, [2]string{"Accept", "application/json"}), proxy, direct)
		if err != nil {
			return 0, nil, redact(shortText(err.Error()), key)
		}
		if respHdr != nil {
			RecordHeaderQuota(quotaKey, respHdr, status)
		}
		if status < 200 || status >= 300 {
			msg := relayMessage(body)
			if msg == "" {
				msg = "HTTP " + strconv.Itoa(status)
			} else {
				msg = "HTTP " + strconv.Itoa(status) + ": " + msg
			}
			return status, body, redact(msg, key)
		}
		return status, body, ""
	}
	parseBody := func(body []byte, parse func([]byte) []ListedModel) ([]ListedModel, string) {
		models := parse(body)
		if len(models) == 0 {
			return nil, "The relay listed no models."
		}
		return models, ""
	}
	get := func(u string, headers [][2]string, parse func([]byte) []ListedModel) ([]ListedModel, string) {
		_, body, errText := getStatus(u, headers)
		if errText != "" {
			return nil, errText
		}
		return parseBody(body, parse)
	}
	switch spec.ModelAPI {
	case modelAPIGemini:
		u := withVersion(base, "v1beta") + "/models?pageSize=1000"
		models, errText := get(u, [][2]string{{"x-goog-api-key", key}}, parseGeminiModels)
		if errText == "" {
			return models, ""
		}
		if a.BaseURL != "" {
			if more, e2 := get(withVersion(base, "v1")+"/models", [][2]string{{"Authorization", "Bearer " + key}}, parseDataModels); e2 == "" {
				return more, ""
			}
		}
		return nil, errText
	case modelAPIAnthropic:
		headers := [][2]string{{"anthropic-version", "2023-06-01"}}
		if a.KeyKind == KeyKindAuthToken {
			headers = append(headers, [2]string{"Authorization", "Bearer " + key})
		} else {
			headers = append(headers, [2]string{"x-api-key", key})
		}
		return get(withVersion(base, "v1")+"/models?limit=1000", headers, parseDataModels)
	case modelAPIOpenAI:
		if a.Subscription() && a.Harness == HarnessCodex {
			return discoverCodexRelay(base, key, get)
		}
		headers := [][2]string{{"Authorization", "Bearer " + key}}
		status, body, errText := getStatus(base+"/models", headers)
		// A relay named without its version root (e.g. https://api.deepseek.com):
		// try the /v1/models form when /models does not exist.
		if status == http.StatusNotFound && withVersion(base, "v1") != base {
			if s2, b2, e2 := getStatus(base+"/v1/models", headers); e2 == "" || s2 != http.StatusNotFound {
				status, body, errText = s2, b2, e2
			}
		}
		if errText != "" {
			return nil, errText
		}
		return parseBody(body, parseDataModels)
	case modelAPIAgy:
		return AgyModels(key, proxy, direct)
	}
	return nil, ""
}

// withVersion is base with /<version> unless it already ends with one.
func withVersion(base, version string) string {
	low := strings.ToLower(base)
	for _, v := range []string{"/v1", "/v1beta", "/v1alpha"} {
		if strings.HasSuffix(low, v) {
			return base
		}
	}
	return base + "/" + version
}

func parseGeminiModels(body []byte) []ListedModel {
	var doc struct {
		Models []struct {
			Name        string   `json:"name"`
			DisplayName string   `json:"displayName"`
			Methods     []string `json:"supportedGenerationMethods"`
		} `json:"models"`
	}
	if json.Unmarshal(body, &doc) != nil {
		return nil
	}
	var out []ListedModel
	seen := map[string]bool{}
	for _, m := range doc.Models {
		if len(m.Methods) > 0 && !hasString(m.Methods, "generateContent") {
			continue // embedding and other models
		}
		id := providers.CleanModelID(strings.TrimPrefix(m.Name, "models/"))
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, ListedModel{ID: id, Label: cleanLabelText(m.DisplayName, id)})
	}
	return out
}

func parseDataModels(body []byte) []ListedModel {
	var doc struct {
		Data []struct {
			ID          string `json:"id"`
			DisplayName string `json:"display_name"`
		} `json:"data"`
	}
	if json.Unmarshal(body, &doc) != nil {
		return nil
	}
	var out []ListedModel
	seen := map[string]bool{}
	for _, m := range doc.Data {
		id := providers.CleanModelID(m.ID)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, ListedModel{ID: id, Label: cleanLabelText(m.DisplayName, id)})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func hasString(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func cleanLabelText(s, id string) string {
	s = strings.Join(strings.Fields(s), " ")
	if s == id {
		return ""
	}
	if r := []rune(s); len(r) > 60 {
		s = string(r[:60])
	}
	return s
}

func shortText(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > 200 {
		s = string(r[:200]) + "…"
	}
	return s
}

// relayMessage is the message of an error answer: {"error": {"message"}},
// {"error": "..."}, {"message"} or {"msg"}, else the start of the text.
func relayMessage(body []byte) string {
	var doc map[string]any
	if json.Unmarshal(body, &doc) == nil {
		if e, ok := doc["error"].(map[string]any); ok {
			if m, ok := e["message"].(string); ok && strings.TrimSpace(m) != "" {
				return shortText(m)
			}
		}
		for _, k := range []string{"error", "message", "msg", "detail"} {
			if m, ok := doc[k].(string); ok && strings.TrimSpace(m) != "" {
				return shortText(m)
			}
		}
	}
	text := strings.TrimSpace(string(body))
	if strings.HasPrefix(text, "<") {
		return "" // an HTML error page
	}
	return shortText(text)
}

// redact removes the key from a message.
func redact(msg, key string) string {
	if key != "" && len(key) >= 6 {
		msg = strings.ReplaceAll(msg, key, "***")
	}
	return msg
}

// ModelsPublic is an account's models for the settings page and the
// launch dialog: {listed: [{id, label}], extra: [ids], replace, error, at}.
// replace: the relay listed models, so the dialog offers these (and the
// extra ones) instead of the agent's own list.
func ModelsPublic(a Account, ml ModelList) *pyjson.Object {
	listed := []any{}
	for _, m := range ml.Models {
		listed = append(listed, pyjson.NewObject("id", m.ID, "label", m.Label))
	}
	return pyjson.NewObject("listed", listed, "extra", anyList(a.Models), "replace", len(ml.Models) > 0,
		"error", ml.Error, "at", ml.At, "lists", ListsModels(a), "key_folder", IsKeyFolder(a))
}
