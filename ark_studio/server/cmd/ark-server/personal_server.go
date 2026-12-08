// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package main

// Server mode of a personal ARK (internal/server/remote_access.go): a local
// ARK whose owner turned on accounts in Settings keeps them across restarts,
// and one that turned them off again starts in local mode although its
// organization still holds the (dormant) accounts.
//
// Only a local server qualifies: loopback bind, no public URL, no proxy
// trust, no --require-auth and no explicitly configured account. Any other
// server ignores the option and keeps the usual rule that an organization
// with passwords never starts without sign-in (persistedAuth).

import (
	"database/sql"
	"os"
	"path/filepath"

	"arkstudio/go/internal/auth"
	"arkstudio/go/internal/compat/pytext"
	"arkstudio/go/internal/org"
	"arkstudio/go/internal/server"
)

// personalServerAuth decides the account manager from the server-mode
// option. handled=false: the option does not apply; use buildAuth.
func personalServerAuth(o *options, host string) (handled bool, m *auth.Manager, err error) {
	if !server.IsLoopbackHost(host) || o.requireAuth || o.trustProxy || envBool("ARK_READ_ONLY") {
		return false, nil, nil
	}
	for _, v := range []string{o.publicURL, os.Getenv("ARK_PUBLIC_URL"), o.authUser, os.Getenv("ARK_AUTH_USER"),
		o.authPassword, o.authPasswordFile, o.authPasswordHash, os.Getenv("ARK_AUTH_PASSWORD"),
		os.Getenv("ARK_AUTH_PASSWORD_FILE"), os.Getenv("ARK_AUTH_PASSWORD_HASH")} {
		if pytext.Strip(v) != "" {
			return false, nil, nil
		}
	}
	raw, ok := readOrgOption(org.DefaultPath(o.root), server.PersonalServerOption)
	if !ok {
		return false, nil, nil
	}
	s, ok := server.ParsePersonalServer(raw)
	if !ok {
		return false, nil, nil
	}
	if !s.Enabled || s.Owner == "" {
		return true, nil, nil // dormant accounts: local mode
	}
	saved, found, err := persistedAuth(org.DefaultPath(o.root), s.Owner)
	if err != nil || !found {
		// The owner is gone or disabled: the usual startup rule decides.
		return false, nil, nil
	}
	return true, saved, nil
}

// readOrgOption reads one org_options value without opening the
// organization for writing (ok=false: no database, table or key).
func readOrgOption(database, key string) (string, bool) {
	if _, err := os.Stat(database); err != nil {
		return "", false
	}
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(database)+"?mode=ro&_pragma=busy_timeout(30000)")
	if err != nil {
		return "", false
	}
	defer db.Close()
	var value string
	if err := db.QueryRow("SELECT value FROM org_options WHERE key=?", key).Scan(&value); err != nil {
		return "", false
	}
	return value, true
}
