// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Go-only: GET /api/projects carries per-project storage sizes so Settings ›
// My projects / Admin › Project storage can display each project's database
// and attachments footprint without extra round-trips.
// tests/python/contract/go_only.py AUGMENTED "/api/projects" strips these
// members before contract replay comparison.
//
//   db_bytes          sum of ark.sqlite3 + optional WAL/SHM files in the project folder
//   attachments_bytes recursive sum of regular files under the project's assets/ folder
//   size_bytes        db_bytes + attachments_bytes
//
// Cached per project folder for storageTTL (30s) so listing stays fast even
// across dozens of projects.

import (
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/platform/clock"
)

const (
	storageTTL      = 30 * time.Second
	storageWorkers  = 4
	storageMaxCache = 1024
)

type storageEntry struct {
	read             time.Time
	dbBytes          int64
	attachmentsBytes int64
}

// projectStorage caches per-project disk footprint scans; the zero value is ready.
type projectStorage struct {
	mu      sync.Mutex
	entries map[string]*storageEntry
}

func (s *projectStorage) get(folder string) *storageEntry {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.entries[folder]
}

func (s *projectStorage) put(folder string, e *storageEntry) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.entries == nil || len(s.entries) >= storageMaxCache {
		s.entries = map[string]*storageEntry{}
	}
	s.entries[folder] = e
}

func measureProjectStorage(folder string) (dbBytes, attachmentsBytes int64) {
	for _, name := range []string{"ark.sqlite3", "ark.sqlite3-wal", "ark.sqlite3-shm"} {
		if fi, err := os.Stat(filepath.Join(folder, name)); err == nil && !fi.IsDir() {
			dbBytes += fi.Size()
		}
	}
	assetsDir := filepath.Join(folder, "assets")
	if fi, err := os.Stat(assetsDir); err == nil && fi.IsDir() {
		_ = filepath.WalkDir(assetsDir, func(_ string, d fs.DirEntry, err error) error {
			if err != nil || d == nil || d.IsDir() {
				return nil
			}
			if d.Type()&os.ModeSymlink != 0 {
				return nil
			}
			if info, statErr := d.Info(); statErr == nil && info.Mode().IsRegular() {
				attachmentsBytes += info.Size()
			}
			return nil
		})
	}
	return dbBytes, attachmentsBytes
}

func (a *App) storageFor(folder string, now time.Time) *storageEntry {
	if cached := a.storage.get(folder); cached != nil && now.Sub(cached.read) < storageTTL {
		return cached
	}
	dbBytes, attachBytes := measureProjectStorage(folder)
	entry := &storageEntry{
		read:             now,
		dbBytes:          dbBytes,
		attachmentsBytes: attachBytes,
	}
	a.storage.put(folder, entry)
	return entry
}

// withProjectStorage sets db_bytes, attachments_bytes and size_bytes on every
// listed project that has a folder path on disk.
func (c *reqCtx) withProjectStorage(projects []any) {
	if len(projects) == 0 {
		return
	}
	now := clock.Now()
	entries := make([]*storageEntry, len(projects))
	jobs := make(chan int)
	var wg sync.WaitGroup
	for w := 0; w < min(storageWorkers, len(projects)); w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				item, ok := projects[i].(*pyjson.Object)
				if !ok {
					continue
				}
				if folder := pyjson.Str(item.Value("path")); folder != "" {
					entries[i] = c.app.storageFor(folder, now)
				}
			}
		}()
	}
	for i := range projects {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	for i, raw := range projects {
		item, ok := raw.(*pyjson.Object)
		if !ok || entries[i] == nil {
			continue
		}
		e := entries[i]
		item.Set("db_bytes", e.dbBytes).
			Set("attachments_bytes", e.attachmentsBytes).
			Set("size_bytes", e.dbBytes+e.attachmentsBytes)
	}
}
