// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package org

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"sync"

	"arkstudio/go/internal/sqlitedb"
	"arkstudio/go/internal/store"
)

var (
	orgTemplateOnce  sync.Once
	orgTemplateBytes []byte
	orgTemplateErr   error
)

func initOrgSchema(db *sqlitedb.DB) error {
	if err := db.Exec(store.OrgSchema); err != nil {
		return err
	}
	ctx := context.Background()
	err := db.Write(ctx, func(q sqlitedb.Querier) error {
		rows, err := sqlitedb.Query(ctx, q, "PRAGMA table_info(users)")
		if err != nil {
			return err
		}
		have := map[string]bool{}
		for _, r := range rows {
			have[r.Str("name")] = true
		}
		for _, col := range store.UserProfileColumns {
			if !have[col[0]] {
				if _, err := q.ExecContext(ctx, "ALTER TABLE users ADD COLUMN "+col[0]+" "+col[1]); err != nil {
					return err
				}
			}
		}
		_, err = q.ExecContext(ctx, "INSERT INTO meta(key,value) VALUES('schema_version',?) "+
			"ON CONFLICT(key) DO UPDATE SET value=excluded.value", strconv.Itoa(store.OrgSchemaVersion))
		return err
	}, nil)
	if err == nil {
		err = db.Exec(store.AgentTokenSchema)
	}
	if err == nil {
		err = db.Exec(lastWriterSchema) // Go only (people.go)
	}
	if err == nil {
		err = ensureLastWriterColumns(ctx, db)
	}
	if err == nil {
		err = db.Exec(reviewSeenSchema) // Go only (reviewseen.go)
	}
	if err == nil {
		err = db.Exec(sessionSeenSchema) // Go only (sessionseen.go)
	}
	if err == nil {
		err = db.Exec(inviteSchema) // Go only (invites.go)
	}
	if err == nil {
		err = ensureCapabilitiesColumns(ctx, db) // T-0495 (capabilities.go)
	}
	if err == nil {
		err = db.Exec(starterSecretSchema) // Go only (starter_tokens.go)
	}
	if err == nil {
		err = db.Exec(sessionSecretSchema) // Go only (session_tokens.go, T-1056)
	}
	if err == nil {
		err = db.Exec(inboxSchema) // Go only (inbox.go)
	}
	if err == nil {
		err = migrateInbox(ctx, db)
	}
	if err == nil {
		err = db.Exec(assistantChatSchema) // Go only (assistant_chat.go, T-0415)
	}
	if err == nil {
		err = migrateSessionIsolation(ctx, db) // T-0542 / AUD-06: keep isolation on for upgraded orgs
	}
	return err
}

func loadOrgTemplate() ([]byte, error) {
	orgTemplateOnce.Do(func() {
		dir, err := os.MkdirTemp("", "ark-org-schema-tmpl-")
		if err != nil {
			orgTemplateErr = err
			return
		}
		defer os.RemoveAll(dir)
		p := filepath.Join(dir, "org.sqlite3")
		db, err := sqlitedb.Open(p, sqlitedb.Options{Journal: "DELETE", Readers: 1, ForeignKeys: true})
		if err != nil {
			orgTemplateErr = err
			return
		}
		if err := initOrgSchema(db); err != nil {
			db.Close()
			orgTemplateErr = err
			return
		}
		if err := db.Close(); err != nil {
			orgTemplateErr = err
			return
		}
		orgTemplateBytes, orgTemplateErr = os.ReadFile(p)
	})
	return orgTemplateBytes, orgTemplateErr
}

// tryOpenOrgFromTemplate seeds a brand-new org.sqlite3 from the cached
// empty-schema template when ARK_SQLITE_TEMPLATE_CACHE=1 is active (tests).
func tryOpenOrgFromTemplate(path string, readers int) (*Manager, bool, error) {
	if os.Getenv("ARK_SQLITE_TEMPLATE_CACHE") != "1" || path == ":memory:" {
		return nil, false, nil
	}
	if _, err := os.Stat(path); err == nil || !os.IsNotExist(err) {
		return nil, false, nil
	}
	raw, err := loadOrgTemplate()
	if err != nil {
		return nil, false, err
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		return nil, false, err
	}
	db, err := sqlitedb.Open(path, sqlitedb.Options{Journal: "DELETE", Readers: readers, ForeignKeys: true})
	if err != nil {
		return nil, false, err
	}
	return &Manager{Path: path, DB: db}, true, nil
}
