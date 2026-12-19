// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package modelaccounts

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"arkstudio/go/internal/compat/pyjson"
)

const keyFolderSecret = "sk-relay-TOPSECRETKEY0123456789abcdef"

const relayBase = "https://relay.example.test/v1"

// keyFolderEnv sets up a quota/models test environment with a Codex folder
// that signs in with a stored key behind relayBase.
func keyFolderEnv(t *testing.T) (Account, string, func(time.Time)) {
	t.Helper()
	tmp, setNow := setupQuotaTestEnv(t)
	oldHTTP, oldVersion, oldTTL := HTTPGet, clientVersionProbe.Load(), ModelsTTL
	t.Cleanup(func() {
		HTTPGet, ModelsTTL = oldHTTP, oldTTL
		clientVersionProbe.Store(oldVersion)
		modelCache.Lock()
		modelCache.m = map[string]ModelList{}
		modelCache.Unlock()
	})
	dir := filepath.Join(tmp, "relay")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	writeKeyFolder(t, dir, relayBase)
	a := Account{ID: "ma_relay0001", Label: "RP_Relay", Harness: HarnessCodex, Method: MethodSubscription, ConfigDir: dir}
	return a, dir, setNow
}

func writeKeyFolder(t *testing.T, dir, base string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "auth.json"), []byte(`{"OPENAI_API_KEY":"`+keyFolderSecret+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := "model_provider = \"OpenAI\"\n\n[model_providers.OpenAI]\nname = \"OpenAI\"\nbase_url = \"" + base +
		"\"\nwire_api = \"responses\"\nrequires_openai_auth = true\n"
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
}

func chatGPTFolder(t *testing.T, dir string) {
	t.Helper()
	claims := base64.RawURLEncoding.EncodeToString([]byte(`{"email":"a@b.c","https://api.openai.com/auth":{"chatgpt_plan_type":"plus"}}`))
	auth := `{"OPENAI_API_KEY":null,"tokens":{"id_token":"x.` + claims + `.y","access_token":"at-SECRET-chatgpt-token"}}`
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "auth.json"), []byte(auth), 0o600); err != nil {
		t.Fatal(err)
	}
}

type recordedGet struct {
	mu    sync.Mutex
	urls  []string
	auths []string
}

func (r *recordedGet) add(u string, headers [][2]string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.urls = append(r.urls, u)
	for _, h := range headers {
		if strings.EqualFold(h[0], "Authorization") {
			r.auths = append(r.auths, h[1])
		}
	}
}

func (r *recordedGet) list() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.urls...)
}

func assertNoSecret(t *testing.T, what string, values ...any) {
	t.Helper()
	for _, v := range values {
		var text string
		switch x := v.(type) {
		case string:
			text = x
		default:
			text = string(pyjson.Dumps(x))
		}
		if strings.Contains(text, keyFolderSecret) || strings.Contains(text, "TOPSECRET") {
			t.Fatalf("%s leaks the folder key: %s", what, text)
		}
	}
}

func modelIDs(ml ModelList) []string {
	var out []string
	for _, m := range ml.Models {
		out = append(out, m.ID)
	}
	return out
}

func TestKeyFolderDetection(t *testing.T) {
	a, _, _ := keyFolderEnv(t)
	if !IsKeyFolder(a) || KeyFolderBaseURL(a) != relayBase {
		t.Fatalf("key folder not detected: %v %q", IsKeyFolder(a), KeyFolderBaseURL(a))
	}
	if !ListsModels(a) {
		t.Fatal("key folder should list models")
	}
	// The relay probe, not the ChatGPT usage probe.
	p, caps, ok := matchQuotaProber(a)
	if !ok || p.Name() != "custom_relay" || !caps.CanRefresh {
		t.Fatalf("prober = %v %v", p, ok)
	}
	// An API-key account is unchanged; a non-folder subscription is not a key folder.
	if IsKeyFolder(Account{ID: "ma_k", Harness: HarnessCodex, Method: MethodAPIKey}) {
		t.Fatal("api-key account is not a key folder")
	}
}

func TestChatGPTFolderUnchanged(t *testing.T) {
	tmp, _ := setupQuotaTestEnv(t)
	dir := filepath.Join(tmp, "chatgpt")
	chatGPTFolder(t, dir)
	a := Account{ID: "ma_chat0001", Harness: HarnessCodex, Method: MethodSubscription, ConfigDir: dir}
	if IsKeyFolder(a) || ListsModels(a) {
		t.Fatal("a ChatGPT folder keeps the CLI's own model list")
	}
	if p, _, ok := matchQuotaProber(a); !ok || p.Name() != "codex_wham" {
		t.Fatalf("ChatGPT folder prober = %v", p)
	}
	if ml := RefreshModels(Data{}, a, os.Getenv); len(ml.Models) != 0 || ml.Error != "" {
		t.Fatalf("ChatGPT folder read models: %+v", ml)
	}
}

func TestKeyFolderModelsWithClientVersion(t *testing.T) {
	a, _, _ := keyFolderEnv(t)
	SetClientVersion(func(h string) string {
		if h == HarnessCodex {
			return "0.172.0"
		}
		return ""
	})
	rec := &recordedGet{}
	HTTPGet = func(raw string, headers [][2]string, proxy string, direct bool) (int, []byte, error) {
		rec.add(raw, headers)
		switch raw {
		case relayBase + "/models?client_version=0.172.0":
			return 200, []byte(`{"models":[{"slug":"gpt-6.3-astra","display_name":"GPT-6.3 Astra","visibility":"list"},` +
				`{"slug":"codex-auto-review","visibility":"hide"},{"slug":"gpt-6.1-sol","visibility":"list"}]}`), nil
		case relayBase + "/models":
			return 200, []byte(`{"data":[{"id":"claude-x"}]}`), nil
		}
		return 404, nil, nil
	}
	ml := RefreshModels(Data{}, a, func(string) string { return "" })
	if ml.Error != "" || strings.Join(modelIDs(ml), ",") != "gpt-6.3-astra,gpt-6.1-sol" {
		t.Fatalf("models = %v err %q", modelIDs(ml), ml.Error)
	}
	if urls := rec.list(); len(urls) != 1 {
		t.Fatalf("requests = %v", urls)
	}
	if len(rec.auths) != 1 || rec.auths[0] != "Bearer "+keyFolderSecret {
		t.Fatal("the folder key was not sent to the relay")
	}
	got, ok := CachedModels(a)
	if !ok || len(got.Models) != 2 {
		t.Fatalf("cached = %+v %v", got, ok)
	}
	pub := ModelsPublic(a, got)
	if pub.Value("replace") != true || pub.Value("key_folder") != true {
		t.Fatalf("public = %s", pyjson.Dumps(pub))
	}
	assertNoSecret(t, "models public", pub, ml.Error)
}

func TestKeyFolderModelsWithoutClientVersionSupport(t *testing.T) {
	a, _, _ := keyFolderEnv(t)
	SetClientVersion(func(string) string { return "0.172.0" })
	rec := &recordedGet{}
	HTTPGet = func(raw string, headers [][2]string, proxy string, direct bool) (int, []byte, error) {
		rec.add(raw, headers)
		if strings.Contains(raw, "client_version") {
			return 404, []byte(`{"error":{"message":"not found"}}`), nil
		}
		return 200, []byte(`{"data":[{"id":"gpt-6.3-astra"},{"id":"gpt-5.5"}]}`), nil
	}
	ml := RefreshModels(Data{}, a, nil)
	if ml.Error != "" || strings.Join(modelIDs(ml), ",") != "gpt-5.5,gpt-6.3-astra" {
		t.Fatalf("models = %v err %q", modelIDs(ml), ml.Error)
	}
	if urls := rec.list(); len(urls) != 2 || urls[1] != relayBase+"/models" {
		t.Fatalf("requests = %v", urls)
	}

	// Unknown CLI version: only the plain list is asked for.
	SetClientVersion(nil)
	rec2 := &recordedGet{}
	HTTPGet = func(raw string, headers [][2]string, proxy string, direct bool) (int, []byte, error) {
		rec2.add(raw, headers)
		return 200, []byte(`{"data":[{"id":"gpt-6.3-astra"}]}`), nil
	}
	ForgetModels(a.ID)
	if ml := RefreshModels(Data{}, a, nil); len(ml.Models) != 1 {
		t.Fatalf("models = %+v", ml)
	}
	if urls := rec2.list(); len(urls) != 1 || urls[0] != relayBase+"/models" {
		t.Fatalf("requests = %v", urls)
	}
}

func TestKeyFolderModelErrorsHideKey(t *testing.T) {
	a, _, _ := keyFolderEnv(t)
	HTTPGet = func(raw string, headers [][2]string, proxy string, direct bool) (int, []byte, error) {
		return 401, []byte(`{"error":{"message":"invalid key ` + keyFolderSecret + `"}}`), nil
	}
	ml := RefreshModels(Data{}, a, nil)
	if ml.Error == "" {
		t.Fatal("expected an error")
	}
	assertNoSecret(t, "model error", ml.Error, ModelsPublic(a, ml))
}

func TestKeyFolderModelsCacheFollowsFolder(t *testing.T) {
	a, dir, _ := keyFolderEnv(t)
	HTTPGet = func(raw string, headers [][2]string, proxy string, direct bool) (int, []byte, error) {
		return 200, []byte(`{"data":[{"id":"gpt-6.3-astra"}]}`), nil
	}
	RefreshModels(Data{}, a, nil)
	if _, ok := CachedModels(a); !ok {
		t.Fatal("list not kept")
	}
	// The folder points at another relay: the kept list no longer applies.
	writeKeyFolder(t, dir, "https://other-relay.example.test/v1/")
	later := time.Now().Add(2 * time.Second)
	_ = os.Chtimes(filepath.Join(dir, "config.toml"), later, later)
	if _, ok := CachedModels(a); ok {
		t.Fatal("list kept after the folder changed")
	}
	if KeyFolderBaseURL(a) != "https://other-relay.example.test/v1" {
		t.Fatalf("base = %q", KeyFolderBaseURL(a))
	}
	// The folder signs in with ChatGPT again: no relay list any more.
	chatGPTFolder(t, dir)
	_ = os.Chtimes(filepath.Join(dir, "auth.json"), later.Add(time.Second), later.Add(time.Second))
	if IsKeyFolder(a) || ListsModels(a) {
		t.Fatal("folder still a key folder after ChatGPT sign-in")
	}
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func modelsPending(a Account) bool {
	pendingModels.Lock()
	defer pendingModels.Unlock()
	return pendingModels.m[a.ID+"\x00"+modelsKey(a)]
}

func TestModelsExpireStaleWhileRevalidate(t *testing.T) {
	a, _, setNow := keyFolderEnv(t)
	start := time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC)
	setNow(start)
	var mu sync.Mutex
	calls := 0
	release := make(chan struct{})
	HTTPGet = func(raw string, headers [][2]string, proxy string, direct bool) (int, []byte, error) {
		mu.Lock()
		calls++
		n := calls
		mu.Unlock()
		if n == 1 {
			return 200, []byte(`{"data":[{"id":"old-model"}]}`), nil
		}
		<-release
		return 200, []byte(`{"data":[{"id":"gpt-6.3-astra"}]}`), nil
	}
	EnsureModels(Data{}, a, nil)
	waitFor(t, "first read", func() bool { _, ok := CachedModels(a); return ok && !modelsPending(a) })

	// Fresh: nothing is read again.
	EnsureModels(Data{}, a, nil)
	if modelsPending(a) {
		t.Fatal("fresh list read again")
	}

	// Expired: the old list is returned while a new one is read.
	setNow(start.Add(ModelsTTL + time.Minute))
	ml, ok := CachedModels(a)
	if !ok || strings.Join(modelIDs(ml), ",") != "old-model" {
		t.Fatalf("stale list = %v %v", modelIDs(ml), ok)
	}
	waitFor(t, "background read to start", func() bool { return modelsPending(a) })
	EnsureModels(Data{}, a, nil) // only one read at a time
	close(release)
	waitFor(t, "pending to clear", func() bool { return !modelsPending(a) })
	ml, _ = CachedModels(a)
	if strings.Join(modelIDs(ml), ",") != "gpt-6.3-astra" {
		t.Fatalf("refreshed list = %v", modelIDs(ml))
	}
	mu.Lock()
	defer mu.Unlock()
	if calls != 2 {
		t.Fatalf("calls = %d", calls)
	}
}

func TestKeyFolderQuotaRelayNotReported(t *testing.T) {
	a, _, _ := keyFolderEnv(t)
	root := Root()
	key := QuotaKey(a.Harness, a.ID)
	// Windows the ChatGPT probe read before the folder signed in with a key.
	quotaCache.Lock()
	loadPersistedQuotasLocked()
	quotaCache.m[key] = Quota{Kind: QuotaKindWindow, Source: QuotaSourcePollAPI, ProbeState: ProbeStateAuthError,
		Limits: pyjson.NewObject("windows", []any{}), At: Now(), NextAfter: Now().Add(time.Hour)}
	quotaCache.Unlock()

	rec := &recordedGet{}
	QuotaHTTPGet = func(raw string, headers [][2]string, proxy string, direct bool) (int, []byte, error) {
		rec.add(raw, headers)
		return 404, []byte(`{"error":"not found"}`), nil
	}
	q, ok := RefreshAccountQuota(Data{}, a, root, func(string) string { return "" })
	if !ok || q.ProbeState != ProbeStateUnsupported || q.Kind != QuotaKindUnsupported || q.Limits != nil || q.Error != "" {
		t.Fatalf("quota = %+v", q)
	}
	urls := rec.list()
	if len(urls) == 0 {
		t.Fatal("relay not probed")
	}
	for _, u := range urls {
		if strings.Contains(u, "chatgpt.com") || strings.Contains(u, "anthropic.com") || !strings.HasPrefix(u, "https://relay.example.test/") {
			t.Fatalf("probed %s", u)
		}
	}
	for _, h := range rec.auths {
		if h != "Bearer "+keyFolderSecret {
			t.Fatal("relay probe did not use the folder key")
		}
	}
	cached, _ := CachedQuota(key)
	pub := QuotaPublicFor(a, cached, true, nil, time.Time{})
	if pub.Value("kind") != QuotaKindUnsupported || pub.Value("probe_state") != ProbeStateUnsupported || pub.Value("limits") != nil {
		t.Fatalf("public = %s", pyjson.Dumps(pub))
	}
	assertNoSecret(t, "quota", pub, q.Error)
}

func TestKeyFolderQuotaKeeps429Cooldown(t *testing.T) {
	a, _, _ := keyFolderEnv(t)
	QuotaHTTPGet = func(raw string, headers [][2]string, proxy string, direct bool) (int, []byte, error) {
		if strings.Contains(raw, "chatgpt.com") {
			t.Errorf("ChatGPT endpoint probed: %s", raw)
		}
		return 429, nil, nil
	}
	q, _ := RefreshAccountQuota(Data{}, a, Root(), nil)
	if q.ProbeState != ProbeStateRateLimited || q.NextAfter.IsZero() || !q.NextAfter.After(Now()) {
		t.Fatalf("quota = %+v", q)
	}
}

func TestKeyFolderEnsureQuotaDropsForeignWindows(t *testing.T) {
	a, _, _ := keyFolderEnv(t)
	key := QuotaKey(a.Harness, a.ID)
	quotaCache.Lock()
	loadPersistedQuotasLocked()
	quotaCache.m[key] = Quota{Kind: QuotaKindWindow, Source: QuotaSourceRollout, ProbeState: ProbeStateOK,
		Limits: pyjson.NewObject("windows", []any{}), At: Now(), NextAfter: Now().Add(time.Hour)}
	quotaCache.Unlock()
	QuotaHTTPGet = func(raw string, headers [][2]string, proxy string, direct bool) (int, []byte, error) {
		return 404, nil, nil
	}
	EnsureAccountQuota(Data{}, a, Root(), nil)
	waitFor(t, "relay probe", func() bool {
		q, ok := CachedQuota(key)
		return ok && q.ProbeState == ProbeStateUnsupported
	})
}
