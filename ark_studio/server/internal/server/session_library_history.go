// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/project"
	"arkstudio/go/internal/sessionctx"
)

// libraryHistory opens only server-selected files of the already authorized
// session. External uploads contain provider JSONL, mirrors contain the
// initial prompt and separate, redacted stdout and stderr streams.
func (c *reqCtx) libraryHistory(p *project.Project, id string, record *pyjson.Object, user string, admin bool) (io.Reader, func(), error) {
	if record.Value("source") == "external" {
		return c.contextStore(p).OpenHistory(id, user, admin)
	}
	if !pyjson.Truthy(record.Value("copy")) {
		s, err := c.app.Sessions.Get(id)
		if err != nil {
			return nil, nil, err
		}
		if _, err = sessionctx.MirrorInternal(p.Path, s.Folder, []string{c.app.AgentToken()}); err != nil {
			return nil, nil, err
		}
	}
	meta, err := sessionctx.ReadMirrorMeta(p.Path, id)
	if err != nil {
		return nil, nil, err
	}
	prefix := strOrEmpty(meta.Value("prompt"))
	files := []string{}
	for _, name := range []string{"stdout.jsonl", "stderr.jsonl"} {
		files = append(files, filepath.Join(sessionctx.SessionsDir, sessionctx.InternalDir, id, name))
	}
	root, err := os.OpenRoot(p.Path)
	if err != nil {
		return nil, nil, err
	}
	defer root.Close()
	var readers []io.Reader
	if prefix != "" {
		readers = append(readers, strings.NewReader(prefix+"\n\n"))
	}
	var opened []*os.File
	closeAll := func() {
		for _, f := range opened {
			_ = f.Close()
		}
	}
	for _, rel := range files {
		info, err := root.Lstat(rel)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			closeAll()
			return nil, nil, err
		}
		if !info.Mode().IsRegular() {
			closeAll()
			return nil, nil, apiErr(409, "session history file is unavailable", "")
		}
		f, err := root.Open(rel)
		if err != nil {
			closeAll()
			return nil, nil, err
		}
		opened = append(opened, f)
		current, err := f.Stat()
		if err != nil || !os.SameFile(info, current) {
			closeAll()
			return nil, nil, apiErr(409, "session history changed; retry the handoff", "")
		}
		readers = append(readers, strings.NewReader("\n## "+filepath.Base(rel)+"\n"))
		readers = append(readers, io.NewSectionReader(f, 0, info.Size()))
	}
	return io.MultiReader(readers...), closeAll, nil
}
