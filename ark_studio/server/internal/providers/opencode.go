// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package providers

// OpenCode sign-in and auth detection (T-0587).
//
// OpenCode stores credentials in two places under <XDG_DATA_HOME>/opencode
// (default ~/.local/share/opencode):
//   - auth.json (legacy / API keys): {provider: {type: oauth|api|...}}
//   - opencode.db (OpenCode v2.5+ SQLite credential table): metadata columns
//     (integration_id, label, connector_id, method_id, active) only.
//
// Only non-secret descriptive metadata leaves this file: opencode.db is opened
// read-only (mode=ro, query_only=1) and its `value` column is never selected.

import (
	"context"
	"database/sql"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
	_ "modernc.org/sqlite" // registers the "sqlite" driver for read-only opencode.db queries
)

const (
	opencodeDBTimeout = 2 * time.Second
	opencodeMaxCreds  = 256
)

var opencodeEmailRe = regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}`)

type opencodeDBCred struct {
	integrationID string
	label         string
	connectorID   string
	methodID      string
	active        int
}

// OpenCodeDataHome is the XDG data folder OpenCode keeps auth.json and
// opencode.db under.
func OpenCodeDataHome(home string) string {
	if h := pytext.Strip(os.Getenv("XDG_DATA_HOME")); h != "" {
		return h
	}
	return filepath.Join(home, ".local", "share")
}

// OpenCodeLogin reads <dataHome>/opencode/auth.json and
// <dataHome>/opencode/opencode.db (metadata columns only; never credential
// values).  Provider lists the deduplicated signed-in providers; Method is
// "opencode" when any entry is an OAuth/account sign-in, or "api_key" when all
// entries are stored API keys.  Email is populated from the active OAuth
// credential label when available.
func OpenCodeLogin(dataHome string) LoginInfo {
	info := LoginInfo{State: LoginSignedOut}
	var (
		names         []string
		seen          = map[string]bool{}
		oauth         bool
		email         string
		anyPresent    bool
		anyUnreadable bool
	)
	addName := func(raw string) {
		name := cleanField(raw, 40)
		if name != "" && !seen[name] {
			seen[name] = true
			names = append(names, name)
		}
	}

	// 1. Legacy/API-key store: <dataHome>/opencode/auth.json
	jsonState, data := readJSONStructure(filepath.Join(dataHome, "opencode", "auth.json"))
	switch jsonState {
	case "unreadable":
		anyUnreadable = true
	case "present":
		d, ok := asObject(data)
		if !ok {
			anyUnreadable = true
		} else {
			for _, k := range d.Keys() {
				entry, _ := asObject(d.Value(k))
				if entry == nil {
					continue
				}
				anyPresent = true
				addName(k)
				if strStrip(entry.Value("type")) != "api" {
					oauth = true
				}
			}
		}
	}

	// 2. OpenCode v2.5+ SQLite store: <dataHome>/opencode/opencode.db
	dbState, creds := readOpenCodeDB(filepath.Join(dataHome, "opencode", "opencode.db"))
	switch dbState {
	case "unreadable":
		anyUnreadable = true
	case "present":
		for _, cred := range creds {
			prov, credOAuth, credEmail := classifyOpenCodeDBCred(cred)
			if prov == "" && !credOAuth && credEmail == "" {
				continue
			}
			anyPresent = true
			addName(prov)
			if credOAuth {
				oauth = true
			}
			if email == "" && credEmail != "" {
				email = credEmail
			}
		}
	}

	if !anyPresent || (len(names) == 0 && !oauth && email == "") {
		if anyUnreadable {
			info.State = LoginUnreadable
		}
		return info
	}
	sort.Strings(names)
	info.State = LoginSignedIn
	info.Method = "api_key"
	if oauth {
		info.Method = "opencode"
	}
	info.Email = email
	info.Provider = strings.Join(names, ", ")
	return info
}

// opencodeAuth probes OpenCode credentials for the provider catalog.
func opencodeAuth(home string, sources []any) *pyjson.Object {
	if len(sources) > 0 {
		return authRecord("authenticated", true, "environment", sources, "Provider API key found in the environment.")
	}
	dataHome := OpenCodeDataHome(home)
	defaultDataHome := filepath.Join(home, ".local", "share")
	appdata := pytext.Strip(os.Getenv("APPDATA"))

	dbCandidates := uniquePaths(
		filepath.Join(dataHome, "opencode", "opencode.db"),
		filepath.Join(defaultDataHome, "opencode", "opencode.db"),
		optionalPath(appdata, "opencode", "opencode.db"),
	)
	jsonCandidates := uniquePaths(
		filepath.Join(dataHome, "opencode", "auth.json"),
		filepath.Join(defaultDataHome, "opencode", "auth.json"),
		filepath.Join(home, ".config", "opencode", "auth.json"),
		optionalPath(appdata, "opencode", "auth.json"),
	)

	seenSrc := map[string]bool{}
	addSrc := func(path string) {
		lbl := fileLabel(path, home)
		if !seenSrc[lbl] {
			seenSrc[lbl] = true
			sources = appendSources(sources, lbl)
		}
	}

	authenticated := false
	unreadable := false

	for _, path := range dbCandidates {
		dbState, creds := readOpenCodeDB(path)
		switch dbState {
		case "present":
			if hasUsableOpenCodeDBCred(creds) {
				addSrc(path)
				authenticated = true
			}
		case "unreadable":
			addSrc(path)
			unreadable = true
		}
	}

	for _, path := range jsonCandidates {
		state, data := readJSONStructure(path)
		switch state {
		case "present":
			addSrc(path)
			if d, ok := asObject(data); ok && d.Len() > 0 {
				authenticated = true
			}
		case "unreadable":
			addSrc(path)
			unreadable = true
		}
	}

	if authenticated {
		return authRecord("authenticated", true, "credentials_file", sources, "OpenCode auth file found.")
	}
	if unreadable {
		return authRecord("unknown", nil, nil, sources, "OpenCode's auth file exists but could not be read.")
	}
	return authRecord("unauthenticated", false, nil, sources, authDetail["opencode"])
}

func optionalPath(base string, parts ...string) string {
	if base == "" {
		return ""
	}
	all := append([]string{base}, parts...)
	return filepath.Join(all...)
}

func uniquePaths(paths ...string) []string {
	var out []string
	seen := map[string]bool{}
	for _, p := range paths {
		if p == "" {
			continue
		}
		clean := filepath.Clean(p)
		if !seen[clean] {
			seen[clean] = true
			out = append(out, clean)
		}
	}
	return out
}

func sqliteURIPath(path string) string {
	s := filepath.ToSlash(path)
	s = strings.ReplaceAll(s, "%", "%25")
	s = strings.ReplaceAll(s, "?", "%3F")
	s = strings.ReplaceAll(s, "#", "%23")
	return s
}

// readOpenCodeDB opens an OpenCode SQLite database strictly read-only and
// reads only non-secret metadata columns from the `credential` table.
// Never selects the `value` column.
func readOpenCodeDB(path string) (string, []opencodeDBCred) {
	fi, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return "missing", nil
		}
		return "unreadable", nil
	}
	if !fi.Mode().IsRegular() {
		return "unreadable", nil
	}
	if fi.Size() == 0 {
		return "empty", nil
	}

	v := url.Values{}
	v.Add("mode", "ro")
	v.Add("_pragma", "busy_timeout(2000)")
	v.Add("_pragma", "query_only(1)")
	dsn := "file:" + sqliteURIPath(path) + "?" + v.Encode()

	conn, err := sql.Open("sqlite", dsn)
	if err != nil {
		return "unreadable", nil
	}
	defer conn.Close()
	conn.SetMaxOpenConns(1)

	ctx, cancel := context.WithTimeout(context.Background(), opencodeDBTimeout)
	defer cancel()

	var hasTable int
	err = conn.QueryRowContext(ctx,
		"SELECT 1 FROM sqlite_master WHERE type='table' AND name='credential' LIMIT 1").Scan(&hasTable)
	if err == sql.ErrNoRows {
		return "empty", nil
	}
	if err != nil {
		return "unreadable", nil
	}

	colRows, err := conn.QueryContext(ctx, "PRAGMA table_info(credential)")
	if err != nil {
		return "unreadable", nil
	}
	cols := map[string]bool{}
	for colRows.Next() {
		var (
			cid      int
			name     string
			colType  sql.NullString
			notNull  int
			dfltVal  sql.NullString
			pk       int
		)
		if scanErr := colRows.Scan(&cid, &name, &colType, &notNull, &dfltVal, &pk); scanErr != nil {
			colRows.Close()
			return "unreadable", nil
		}
		cols[strings.ToLower(strings.TrimSpace(name))] = true
	}
	colErr := colRows.Err()
	colRows.Close()
	if colErr != nil {
		return "unreadable", nil
	}
	if !cols["integration_id"] && !cols["label"] && !cols["connector_id"] {
		return "empty", nil
	}

	// Only allowlisted metadata columns are ever selected; `value` is never touched.
	intExpr := "''"
	if cols["integration_id"] {
		intExpr = "COALESCE(CAST(integration_id AS TEXT), '')"
	}
	lblExpr := "''"
	if cols["label"] {
		lblExpr = "COALESCE(CAST(label AS TEXT), '')"
	}
	connExpr := "''"
	if cols["connector_id"] {
		connExpr = "COALESCE(CAST(connector_id AS TEXT), '')"
	}
	methExpr := "''"
	if cols["method_id"] {
		methExpr = "COALESCE(CAST(method_id AS TEXT), '')"
	}
	tieBreak := "rowid DESC"
	if cols["time_updated"] {
		tieBreak = "time_updated DESC"
	}
	actExpr, orderBy := "0", tieBreak
	if cols["active"] {
		actExpr = "CASE WHEN active IN (1, '1', 'true', 'TRUE') THEN 1 ELSE 0 END"
		orderBy = actExpr + " DESC, " + tieBreak
	}

	query := "SELECT " + intExpr + ", " + lblExpr + ", " + connExpr + ", " + methExpr + ", " + actExpr +
		" FROM credential ORDER BY " + orderBy + " LIMIT " + "256"
	rows, err := conn.QueryContext(ctx, query)
	if err != nil {
		return "unreadable", nil
	}
	defer rows.Close()

	var creds []opencodeDBCred
	for rows.Next() {
		var c opencodeDBCred
		if err := rows.Scan(&c.integrationID, &c.label, &c.connectorID, &c.methodID, &c.active); err != nil {
			return "unreadable", nil
		}
		creds = append(creds, c)
		if len(creds) >= opencodeMaxCreds {
			break
		}
	}
	if err := rows.Err(); err != nil {
		return "unreadable", nil
	}
	if len(creds) == 0 {
		return "empty", nil
	}
	return "present", creds
}

func hasUsableOpenCodeDBCred(creds []opencodeDBCred) bool {
	for _, cred := range creds {
		prov, credOAuth, credEmail := classifyOpenCodeDBCred(cred)
		if prov != "" || credOAuth || credEmail != "" {
			return true
		}
	}
	return false
}

func classifyOpenCodeDBCred(c opencodeDBCred) (provider string, isOAuth bool, email string) {
	provider = cleanField(c.integrationID, 40)
	if provider == "" {
		provider = cleanField(c.connectorID, 40)
	}
	email = extractOpenCodeEmail(c.label)

	labelClean := cleanField(c.label, 120)
	labelNorm := strings.ToLower(strings.NewReplacer(" ", "", "_", "", "-", "").Replace(labelClean))
	methodNorm := strings.ToLower(strings.TrimSpace(c.methodID))
	provLower := strings.ToLower(provider)

	switch {
	case methodNorm == "api" || methodNorm == "api_key" || methodNorm == "apikey":
		isOAuth = false
	case strings.Contains(methodNorm, "oauth"):
		isOAuth = true
	case email != "":
		isOAuth = true
	case labelNorm != "" && labelNorm != "apikey" && labelNorm != "key" && !strings.HasSuffix(labelNorm, "apikey"):
		isOAuth = true
	case labelNorm == "" && (strings.Contains(provLower, "oauth") || strings.HasSuffix(provLower, "-plan")):
		isOAuth = true
	}
	return provider, isOAuth, email
}

func extractOpenCodeEmail(raw string) string {
	cleaned := pytext.Strip(controlChars.ReplaceAllString(raw, ""))
	if cleaned == "" {
		return ""
	}
	m := opencodeEmailRe.FindString(cleaned)
	if m == "" {
		return ""
	}
	return cleanField(m, 120)
}
