// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package providers

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
	_ "modernc.org/sqlite"
)

type testOpenCodeCredRow struct {
	id            string
	integrationID string
	label         string
	value         string
	connectorID   string
	methodID      string
	active        any
	timeCreated   int64
	timeUpdated   int64
}

func writeTestOpenCodeDB(t *testing.T, path string, wal bool, rows []testOpenCodeCredRow) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(path))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if wal {
		if _, err := db.Exec("PRAGMA journal_mode=WAL"); err != nil {
			t.Fatal(err)
		}
	}
	_, err = db.Exec(`CREATE TABLE credential (
		id TEXT PRIMARY KEY,
		integration_id TEXT,
		label TEXT NOT NULL,
		value TEXT NOT NULL,
		connector_id TEXT,
		method_id TEXT,
		active INTEGER,
		time_created INTEGER NOT NULL,
		time_updated INTEGER NOT NULL
	)`)
	if err != nil {
		t.Fatal(err)
	}
	for i, r := range rows {
		id := r.id
		if id == "" {
			id = "cred_" + string(rune('a'+i))
		}
		tc, tu := r.timeCreated, r.timeUpdated
		if tc == 0 {
			tc = int64(1797000000000 + i)
		}
		if tu == 0 {
			tu = tc
		}
		_, err := db.Exec(
			`INSERT INTO credential (id, integration_id, label, value, connector_id, method_id, active, time_created, time_updated)
			 VALUES (?, ?, ?, ?, NULLIF(?, ''), NULLIF(?, ''), ?, ?, ?)`,
			id, r.integrationID, r.label, r.value, r.connectorID, r.methodID, r.active, tc, tu,
		)
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestOpenCodeLoginDBOnlyOAuthAndNoSecretLeak(t *testing.T) {
	dataHome := t.TempDir()
	dbPath := filepath.Join(dataHome, "opencode", "opencode.db")
	writeTestOpenCodeDB(t, dbPath, true, []testOpenCodeCredRow{
		{
			id:            "cred_1",
			integrationID: "google-ai-plan",
			label:         "oauth@example.com",
			value:         `{"type":"oauth","access":"ya29.SECRET-ACCESS-TOKEN-12345","refresh":"1//SECRET-REFRESH-67890"}`,
			active:        1,
		},
	})

	got := OpenCodeLogin(dataHome)
	if got.State != LoginSignedIn || got.Method != "opencode" || got.Email != "oauth@example.com" || got.Provider != "google-ai-plan" {
		t.Fatalf("pure db oauth login: %+v", got)
	}
	if got.APIKey() {
		t.Fatalf("oauth login must not be classified as API key: %+v", got)
	}
	pub := string(pyjson.Dumps(got.Public()))
	if strings.Contains(pub, "SECRET") || strings.Contains(pub, "ya29.") {
		t.Fatalf("credential value leaked into Public(): %s", pub)
	}
}

func TestOpenCodeLoginMixedAuthJSONAndDB(t *testing.T) {
	dataHome := t.TempDir()
	dir := filepath.Join(dataHome, "opencode")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "auth.json"),
		[]byte(`{"anthropic":{"type":"api","key":"sk-ant-SECRET-111111111111111111"},"google":{"type":"api","key":"AIzaSECRET-2222222222222222"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	writeTestOpenCodeDB(t, filepath.Join(dir, "opencode.db"), true, []testOpenCodeCredRow{
		{id: "cred_a", integrationID: "anthropic", label: "API key", value: `{"type":"api","key":"sk-ant-SECRET-3333"}`, active: nil, timeUpdated: 100},
		{id: "cred_g", integrationID: "google", label: "API key", value: `{"type":"api","key":"AIzaSECRET-4444"}`, active: nil, timeUpdated: 100},
		{id: "cred_o_old", integrationID: "google-ai-plan", label: "inactive@example.com", value: `{"access":"SECRET-OLD"}`, active: 0, timeUpdated: 300},
		{id: "cred_o_act", integrationID: "google-ai-plan", label: "oauth@example.com", value: `{"access":"SECRET-NEW"}`, active: 1, timeUpdated: 200},
	})

	got := OpenCodeLogin(dataHome)
	if got.State != LoginSignedIn || got.Method != "opencode" {
		t.Fatalf("mixed login state/method: %+v", got)
	}
	if got.Email != "oauth@example.com" {
		t.Fatalf("expected active=1 email, got: %q (%+v)", got.Email, got)
	}
	if got.Provider != "anthropic, google, google-ai-plan" {
		t.Fatalf("expected deduplicated sorted providers, got: %q", got.Provider)
	}
	if pub := string(pyjson.Dumps(got.Public())); strings.Contains(pub, "SECRET") {
		t.Fatalf("secret leaked: %s", pub)
	}
}

func TestOpenCodeLoginDBAPIKeysOnlyAndSecretLabelFiltered(t *testing.T) {
	dataHome := t.TempDir()
	dbPath := filepath.Join(dataHome, "opencode", "opencode.db")
	writeTestOpenCodeDB(t, dbPath, false, []testOpenCodeCredRow{
		{id: "c1", integrationID: "anthropic", label: "API key", value: "SECRET-A"},
		{id: "c2", integrationID: "openai", label: "Work API key", value: "SECRET-B"},
		{id: "c3", integrationID: "deepseek", label: "sk-SECRET-1234567890abcdefghijklmnop", value: "SECRET-C", methodID: "api_key"},
	})

	got := OpenCodeLogin(dataHome)
	if got.State != LoginSignedIn || got.Method != "api_key" || !got.APIKey() || got.Email != "" {
		t.Fatalf("api-key-only db: %+v", got)
	}
	if got.Provider != "anthropic, deepseek, openai" {
		t.Fatalf("providers: %q", got.Provider)
	}
	if pub := string(pyjson.Dumps(got.Public())); strings.Contains(pub, "SECRET") {
		t.Fatalf("secret leaked: %s", pub)
	}
}

func TestOpenCodeLoginEdgeCasesCorruptEmptyAndFallback(t *testing.T) {
	// Empty dir -> signed out.
	if got := OpenCodeLogin(t.TempDir()); got.State != LoginSignedOut {
		t.Fatalf("empty dir: %+v", got)
	}

	// Zero-byte opencode.db -> signed out.
	zeroHome := t.TempDir()
	_ = os.MkdirAll(filepath.Join(zeroHome, "opencode"), 0o700)
	_ = os.WriteFile(filepath.Join(zeroHome, "opencode", "opencode.db"), nil, 0o600)
	if got := OpenCodeLogin(zeroHome); got.State != LoginSignedOut {
		t.Fatalf("zero-byte db: %+v", got)
	}

	// Valid SQLite DB without credential table -> signed out.
	noTblHome := t.TempDir()
	noTblPath := filepath.Join(noTblHome, "opencode", "opencode.db")
	_ = os.MkdirAll(filepath.Dir(noTblPath), 0o700)
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(noTblPath))
	if err != nil {
		t.Fatal(err)
	}
	_, _ = db.Exec("CREATE TABLE kv (k TEXT PRIMARY KEY, v TEXT)")
	_ = db.Close()
	if got := OpenCodeLogin(noTblHome); got.State != LoginSignedOut {
		t.Fatalf("no credential table: %+v", got)
	}

	// Valid SQLite DB with empty credential table -> signed out.
	emptyRowsHome := t.TempDir()
	writeTestOpenCodeDB(t, filepath.Join(emptyRowsHome, "opencode", "opencode.db"), false, nil)
	if got := OpenCodeLogin(emptyRowsHome); got.State != LoginSignedOut {
		t.Fatalf("empty credential table: %+v", got)
	}

	// Corrupt opencode.db alone -> unreadable.
	badHome := t.TempDir()
	_ = os.MkdirAll(filepath.Join(badHome, "opencode"), 0o700)
	_ = os.WriteFile(filepath.Join(badHome, "opencode", "opencode.db"), []byte("not a sqlite file at all"), 0o600)
	if got := OpenCodeLogin(badHome); got.State != LoginUnreadable {
		t.Fatalf("corrupt db alone: %+v", got)
	}

	// Corrupt opencode.db + valid auth.json -> still signed in via auth.json.
	_ = os.WriteFile(filepath.Join(badHome, "opencode", "auth.json"), []byte(`{"openai":{"type":"oauth","refresh":"SECRET"}}`), 0o600)
	if got := OpenCodeLogin(badHome); got.State != LoginSignedIn || got.Method != "opencode" || got.Provider != "openai" {
		t.Fatalf("corrupt db with valid auth.json: %+v", got)
	}
}

func TestOpenCodeCatalogAuthProbe(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("APPDATA", "")
	for _, env := range authEnv["opencode"] {
		t.Setenv(env, "")
	}

	// 1. Pure opencode.db OAuth (no auth.json) -> authenticated with opencode.db in sources.
	home := t.TempDir()
	writeTestOpenCodeDB(t, filepath.Join(home, ".local", "share", "opencode", "opencode.db"), true, []testOpenCodeCredRow{
		{id: "c1", integrationID: "google-ai-plan", label: "oauth@example.com", value: "SECRET-VAL", active: 1},
	})
	auth := opencodeAuth(home, nil)
	if pyjson.Str(auth.Value("state")) != "authenticated" || auth.Value("authenticated") != true ||
		pyjson.Str(auth.Value("method")) != "credentials_file" {
		t.Fatalf("db-only catalog auth: %s", pyjson.Dumps(auth))
	}
	sources := stringsOf(auth.Value("sources"))
	if len(sources) != 1 || sources[0] != "file:~/.local/share/opencode/opencode.db" {
		t.Fatalf("db-only sources: %v", sources)
	}

	// Verify DefaultLogin matches for the same home.
	login, ok := DefaultLogin("opencode", home)
	if !ok || login.State != LoginSignedIn || login.Method != "opencode" ||
		login.Email != "oauth@example.com" || login.Provider != "google-ai-plan" {
		t.Fatalf("default login for db-only home: ok=%v %+v", ok, login)
	}

	// 2. Both opencode.db and auth.json -> both listed in sources.
	if err := os.WriteFile(filepath.Join(home, ".local", "share", "opencode", "auth.json"),
		[]byte(`{"anthropic":{"type":"api","key":"SECRET"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	authBoth := opencodeAuth(home, nil)
	sourcesBoth := stringsOf(authBoth.Value("sources"))
	if len(sourcesBoth) != 2 || sourcesBoth[0] != "file:~/.local/share/opencode/opencode.db" || sourcesBoth[1] != "file:~/.local/share/opencode/auth.json" {
		t.Fatalf("mixed sources: %v", sourcesBoth)
	}

	// 3. Corrupt opencode.db alone -> unknown.
	badHome := t.TempDir()
	_ = os.MkdirAll(filepath.Join(badHome, ".local", "share", "opencode"), 0o700)
	_ = os.WriteFile(filepath.Join(badHome, ".local", "share", "opencode", "opencode.db"), []byte("corrupt"), 0o600)
	authBad := opencodeAuth(badHome, nil)
	if pyjson.Str(authBad.Value("state")) != "unknown" || authBad.Value("authenticated") != nil {
		t.Fatalf("corrupt db catalog auth: %s", pyjson.Dumps(authBad))
	}

	// 4. Empty opencode.db alone -> unauthenticated.
	emptyHome := t.TempDir()
	writeTestOpenCodeDB(t, filepath.Join(emptyHome, ".local", "share", "opencode", "opencode.db"), false, nil)
	authEmpty := opencodeAuth(emptyHome, nil)
	if pyjson.Str(authEmpty.Value("state")) != "unauthenticated" || authEmpty.Value("authenticated") != false {
		t.Fatalf("empty db catalog auth: %s", pyjson.Dumps(authEmpty))
	}
}
