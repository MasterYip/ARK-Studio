// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// recordMedia logs only attachments the user actually sent. An ordinary
// stdout line (whatever a model prints) cannot request a server-side copy.
func collectHandoffMedia(paths map[string]string, line, session string) {
	if !strings.Contains(line, `"media"`) {
		return
	}
	var event struct{ Kind, Line string }
	if json.Unmarshal([]byte(line), &event) != nil || event.Kind != "media" {
		return
	}
	var attached []string
	if json.Unmarshal([]byte(event.Line), &attached) != nil {
		return
	}
	for _, rel := range attached {
		if filepath.IsLocal(rel) {
			paths[rel] = filepath.Join("ARK-fork-media", session, filepath.Clean(rel))
		}
	}
}

// Each generation only copies files on the server's manifest, or named by a
// recorded attachment. Both roots reject symlinks escaping the workspace.
func copyHandoffMedia(source *Session, dest string, paths map[string]string, history io.Writer) error {
	const manifest = "handoff-media.json"
	b, err := os.ReadFile(filepath.Join(source.Folder, manifest))
	if err == nil {
		var inherited []string
		if err = json.Unmarshal(b, &inherited); err != nil {
			return err
		}
		for _, rel := range inherited {
			paths[rel] = rel
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if len(paths) == 0 {
		return nil
	}
	in, err := os.OpenRoot(source.Workspace())
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenRoot(filepath.Join(dest, "workspace"))
	if err != nil {
		return err
	}
	defer out.Close()
	var names, copied []string
	for name := range paths {
		names = append(names, name)
	}
	sort.Strings(names)
	fmt.Fprintln(history, "\n## Attached files (relative to the new session workspace)")
	for _, name := range names {
		target := paths[name]
		ok, err := copyHandoffFile(in, out, name, target)
		if err != nil {
			return err
		}
		if !ok {
			fmt.Fprintf(history, "%q is no longer available in the source workspace.\n", name)
			continue
		}
		fmt.Fprintf(history, "%q -> %q\n", name, target)
		copied = append(copied, target)
	}
	b, err = json.Marshal(copied)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dest, manifest), b, 0600)
}

func copyHandoffFile(in, out *os.Root, name, target string) (bool, error) {
	// Stat before Open so a removed file replaced by a directory or device
	// isn't treated as the originally attached regular file.
	info, err := in.Stat(name)
	if errors.Is(err, os.ErrNotExist) || err == nil && !info.Mode().IsRegular() {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	src, err := in.Open(name)
	if err != nil {
		return false, err
	}
	defer src.Close()
	if err = out.MkdirAll(filepath.Dir(target), 0750); err != nil {
		return false, err
	}
	dst, err := out.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0640)
	if err != nil {
		return false, err
	}
	_, err = io.CopyN(dst, src, info.Size())
	return err == nil, errors.Join(err, dst.Close())
}
