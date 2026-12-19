// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package store

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"sync"

	"arkstudio/go/internal/sqlitedb"
)

var (
	projectTemplateOnce  sync.Once
	projectTemplateBytes []byte
	projectTemplateErr   error
)

func initProjectSchema(db *sqlitedb.DB, withChangeLogID bool) error {
	if err := db.Exec(ProjectSchema); err != nil {
		return fmt.Errorf("schema: %w", err)
	}
	ctx := context.Background()
	if err := db.Write(ctx, func(q sqlitedb.Querier) error { return migrate(ctx, q) }, nil); err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	if err := db.Exec(RevisionSchema); err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	if err := db.Exec(ChangeLogSchema); err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	if err := db.Write(ctx, func(q sqlitedb.Querier) error {
		if withChangeLogID {
			if id, _, err := MetaGet(ctx, q, ChangeLogID); err != nil {
				return err
			} else if id == "" {
				if _, err := newChangeLogID(ctx, q); err != nil {
					return err
				}
			}
		}
		_, err := q.ExecContext(ctx, "INSERT INTO meta(key,value) VALUES('schema_version',?) "+
			"ON CONFLICT(key) DO UPDATE SET value=excluded.value", strconv.Itoa(SchemaVersion))
		return err
	}, nil); err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	return nil
}

func loadProjectTemplate() ([]byte, error) {
	projectTemplateOnce.Do(func() {
		dir, err := os.MkdirTemp("", "ark-project-schema-tmpl-")
		if err != nil {
			projectTemplateErr = err
			return
		}
		defer os.RemoveAll(dir)
		p := filepath.Join(dir, "template.sqlite3")
		db, err := sqlitedb.Open(p, sqlitedb.Options{Journal: "WAL", Readers: 1, ForeignKeys: true})
		if err != nil {
			projectTemplateErr = err
			return
		}
		if err := initProjectSchema(db, false); err != nil {
			db.Close()
			projectTemplateErr = err
			return
		}
		// Flush WAL frames into the main database file so copying the single file
		// reproduces the exact initialized schema and WAL header.
		_ = db.Exec("PRAGMA wal_checkpoint(TRUNCATE)")
		if err := db.Close(); err != nil {
			projectTemplateErr = err
			return
		}
		projectTemplateBytes, projectTemplateErr = os.ReadFile(p)
	})
	return projectTemplateBytes, projectTemplateErr
}

// tryOpenProjectDBFromTemplate seeds a brand-new project DB from the cached
// empty-schema template when ARK_SQLITE_TEMPLATE_CACHE=1 is active (tests).
func tryOpenProjectDBFromTemplate(path string, readers int) (*sqlitedb.DB, bool, error) {
	if os.Getenv("ARK_SQLITE_TEMPLATE_CACHE") != "1" || path == ":memory:" {
		return nil, false, nil
	}
	if _, err := os.Stat(path); err == nil || !os.IsNotExist(err) {
		return nil, false, nil
	}
	raw, err := loadProjectTemplate()
	if err != nil {
		return nil, false, err
	}
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		return nil, false, err
	}
	db, err := sqlitedb.Open(path, sqlitedb.Options{Journal: "WAL", Readers: readers, ForeignKeys: true,
		MmapBytes: 256 << 20, CacheKiB: 8 << 10})
	if err != nil {
		return nil, false, err
	}
	ctx := context.Background()
	if err := db.Write(ctx, func(q sqlitedb.Querier) error {
		_, err := newChangeLogID(ctx, q)
		return err
	}, nil); err != nil {
		db.Close()
		return nil, false, fmt.Errorf("migrate: %w", err)
	}
	return db, true, nil
}
