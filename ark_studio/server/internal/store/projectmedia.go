// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package store

// Go only (D-0062): images of the project that belong to no unit, such as an
// image pasted into a message to an agent that names no node.  A row of
// project_media, created on first use like agent_messages (projects that
// never use it keep the frozen schema).  The file lives next to the unit
// attachments (assets/media/); members who may read the project may read it
// (GET /api/media/project/{id}/raw, /api/agent/v1/media/project/{id}/raw).
//
// Attachments lists the images a text refers to (internal/platform/mediarefs) that
// exist in this project, for the agent update feed and message objects.

import (
	"context"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/platform/clock"
	"arkstudio/go/internal/platform/mediarefs"
	"arkstudio/go/internal/sqlitedb"
)

const projectMediaSchema = `CREATE TABLE IF NOT EXISTS project_media(
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  url TEXT NOT NULL,
  kind TEXT NOT NULL DEFAULT 'image',
  caption TEXT NOT NULL DEFAULT '',
  size INTEGER NOT NULL DEFAULT 0,
  created_by TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL
)`

func hasProjectMediaTable(ctx context.Context, q sqlitedb.Querier) (bool, error) {
	_, ok, err := sqlitedb.QueryOne(ctx, q, "SELECT 1 FROM sqlite_master WHERE type='table' AND name='project_media'")
	return ok, err
}

// AddProjectMedia records a file stored under the project folder (url is
// relative to it) as project media.
func (s *Store) AddProjectMedia(ctx context.Context, url, kind, caption string, size int64, actor string) (*pyjson.Object, error) {
	u, err := cleanTextField(url, "url", maxURL, true)
	if err != nil {
		return nil, err
	}
	if kind == "" {
		kind = "image"
	}
	k, err := cleanTextField(kind, "kind", 40, false)
	if err != nil {
		return nil, err
	}
	c, err := cleanTextField(caption, "caption", 300, false)
	if err != nil {
		return nil, err
	}
	var out *pyjson.Object
	err = s.write(ctx, func(w *wtx) error {
		w.noTouch = true
		w.units = []int64{}
		if _, err := w.q.ExecContext(ctx, projectMediaSchema); err != nil {
			return err
		}
		res, err := w.q.ExecContext(ctx, "INSERT INTO project_media(url,kind,caption,size,created_by,created_at) VALUES(?,?,?,?,?,?)",
			u, k, c, size, actor, clock.UTCNow())
		if err != nil {
			return err
		}
		id, _ := res.LastInsertId()
		ref := mediarefs.Ref{Project: true, ID: id}
		out = pyjson.NewObject("id", id, "scope", "project", "url", u, "kind", k, "caption", c, "size", size,
			"raw_url", ref.WebURL(), "agent_url", ref.AgentURL())
		return nil
	})
	return out, err
}

// ProjectMediaRow reads one project media row.
func (s *Store) ProjectMediaRow(ctx context.Context, id int64) (sqlitedb.Row, bool, error) {
	var row sqlitedb.Row
	var ok bool
	err := s.read(ctx, func(q sqlitedb.Querier) error {
		has, err := hasProjectMediaTable(ctx, q)
		if err != nil || !has {
			return err
		}
		row, ok, err = sqlitedb.QueryOne(ctx, q, "SELECT * FROM project_media WHERE id=?", id)
		return err
	})
	return row, ok, err
}

// Attachments lists the media the texts refer to that exist in this project:
// [{id, name?, url, scope?}] with the agent download URL ("scope":
// "project" marks project media; their ids are counted apart).
func (s *Store) Attachments(ctx context.Context, texts ...string) ([]any, error) {
	var out []any
	err := s.read(ctx, func(q sqlitedb.Querier) error {
		var err error
		out, err = attachmentsIn(ctx, q, texts...)
		return err
	})
	return out, err
}

func attachmentsIn(ctx context.Context, q sqlitedb.Querier, texts ...string) ([]any, error) {
	var refs []mediarefs.Ref
	type key struct {
		project bool
		id      int64
	}
	seen := map[key]bool{}
	for _, text := range texts {
		for _, r := range mediarefs.Find(text) {
			if k := (key{r.Project, r.ID}); !seen[k] && len(refs) < mediarefs.MaxRefs {
				seen[k] = true
				refs = append(refs, r)
			}
		}
	}
	if len(refs) == 0 {
		return nil, nil
	}
	hasProject, checked := false, false
	out := []any{}
	for _, r := range refs {
		var row sqlitedb.Row
		var ok bool
		var err error
		if r.Project {
			if !checked {
				if hasProject, err = hasProjectMediaTable(ctx, q); err != nil {
					return nil, err
				}
				checked = true
			}
			if !hasProject {
				continue
			}
			row, ok, err = sqlitedb.QueryOne(ctx, q, "SELECT kind, caption FROM project_media WHERE id=?", r.ID)
		} else {
			row, ok, err = sqlitedb.QueryOne(ctx, q, "SELECT kind, caption FROM unit_media WHERE id=?", r.ID)
		}
		if err != nil {
			return nil, err
		}
		if !ok {
			continue // not in this project (or removed): nothing to download
		}
		a := pyjson.NewObject("id", r.ID)
		name := r.Name
		if name == "" {
			name = row.Str("caption")
		}
		if name != "" {
			a.Set("name", name)
		}
		if r.Project {
			a.Set("scope", "project")
		}
		a.Set("kind", row.Str("kind")).Set("url", r.AgentURL())
		out = append(out, a)
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}
