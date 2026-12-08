// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package store

import (
	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/platform/clock"
)

// Archived projects (Go only, 2026-11-30): project.json "archived" holds
// {"at", "by"} while a project admin has archived the project.  An archived
// project keeps all its data and stays readable; the server refuses its
// writes with HTTP 409 PROJECT_ARCHIVED (server/routes_projectarchive.go)
// until it is unarchived.

// ArchivedCode is the error code of a write to an archived project.
const ArchivedCode = "PROJECT_ARCHIVED"

// ArchivedError: the project is archived and read-only (HTTP 409
// PROJECT_ARCHIVED).
type ArchivedError struct{}

func (e *ArchivedError) Error() string {
	return "this project is archived and read-only; a project admin can unarchive it in Settings"
}

// ManifestArchived reports whether a manifest marks its project archived.
func ManifestArchived(m *pyjson.Object) bool {
	return m != nil && pyjson.Truthy(m.Value("archived"))
}

// Archived reports whether the project is archived.
func (s *Store) Archived() bool {
	return s != nil && s.Manifest != nil && pyjson.Truthy(s.Manifest.Get("archived"))
}

func (s *Store) refuseArchived() error {
	if s.Archived() {
		return &ArchivedError{}
	}
	return nil
}

// SetArchived marks the project archived by actor (archived false clears
// the mark) and rewrites project.json.  "updated" stays: archiving changes
// no content.
func (s *Store) SetArchived(archived bool, actor string) error {
	encoded, err := s.Manifest.Mutate(func(o *pyjson.Object) error {
		if archived {
			o.Set("archived", pyjson.NewObject("at", clock.UTCNow(), "by", actor))
		} else {
			o.Delete("archived")
		}
		return nil
	})
	if err != nil {
		return err
	}
	return WriteManifest(s.Path, encoded)
}
