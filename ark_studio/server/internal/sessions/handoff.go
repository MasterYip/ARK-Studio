// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Session-owned handoff snapshots preserve ARK's recorded events at the fork
// boundary, including tool calls and results omitted by the transcript preview.
package sessions

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/rnd"
	"arkstudio/go/internal/secretredact"
)

const handoffPageSize = 24 * 1024

// Most stream events contain no credentials. Run the more costly, complete
// redactor only on lines containing one of its possible prefixes.
var credentialHint = regexp.MustCompile(`(?i)bearer |private key|arka_|sk-|gh[pousr]_|github_pat_|AKIA|ASIA|xox[abposr]-|AIza|eyJ|password|passwd|api[_-]?key|secret|(?:access|refresh|auth)[_-]?token`)

var handoffID = regexp.MustCompile("^(fork|switch-[a-f0-9]{16})$")

// Only server-created snapshots in the session authenticated by the task
// read token are served. The caller cannot select another session or file.
func HandoffPage(s *Session, id string, offset int64) (*pyjson.Object, error) {
	if !handoffID.MatchString(id) || offset < 0 {
		return nil, serr("invalid handoff location", 400, "")
	}
	f, err := os.Open(filepath.Join(s.Folder, "handoff-"+id+".txt"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, serr("session handoff not found", 404, "")
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	size, err := f.Stat()
	if err != nil {
		return nil, err
	}
	data := make([]byte, handoffPageSize)
	n, err := f.ReadAt(data, offset)
	if err != nil && err != io.EOF {
		return nil, err
	}
	data = data[:n]
	if offset+int64(n) < size.Size() {
		// next_offset must start at a rune boundary.
		if len(data) > 0 {
			start := len(data) - 1
			for start > 0 && !utf8.RuneStart(data[start]) {
				start--
			}
			if !utf8.FullRune(data[start:]) {
				data = data[:start]
			}
		}
	}
	next := offset + int64(len(data))
	return pyjson.NewObject("text", string(data), "next_offset", next, "bytes", size.Size(), "done", next >= size.Size()), nil
}

// Call with logMu held, alongside the display record it supplements.
func appendHandoffRecord(s *Session, record *pyjson.Object) {
	// Bind supplemental records to exact raw offsets even when multiple
	// messages share a timestamp.
	if record.Has("context") {
		record.Set("input_end", s.lastInputEnd)
	} else if stream := strOr(record.Value("stream")); stream == "stdout" || stream == "stderr" {
		var size int64
		if stat, e := os.Stat(filepath.Join(s.Folder, stream+".jsonl")); e == nil {
			size = stat.Size()
		}
		record.Set("before_event", size)
	}
	f, err := os.OpenFile(filepath.Join(s.Folder, "context.jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
	if err == nil {
		_, _ = f.Write(append(pyjson.Dumps(record), '\n'))
		_ = f.Close()
	}
}

// Capture the append-only stream lengths under the same lock, then release
// it before reading large histories. The parent can continue running.
func snapshotStreams(s *Session, point *forkPoint) ([]*io.SectionReader, func(), error) {
	s.logMu.Lock()
	defer s.logMu.Unlock()
	var files []*os.File
	closeAll := func() {
		for _, f := range files {
			_ = f.Close()
		}
	}
	var streams []*io.SectionReader
	for i, name := range []string{"stdout", "stderr", "context"} {
		f, err := os.Open(filepath.Join(s.Folder, name+".jsonl"))
		if errors.Is(err, os.ErrNotExist) {
			streams = append(streams, nil)
			continue
		}
		if err != nil {
			closeAll()
			return nil, nil, err
		}
		files = append(files, f)
		info, err := f.Stat()
		if err != nil {
			closeAll()
			return nil, nil, err
		}
		n := info.Size()
		if point != nil && i < 2 {
			if n < point.end[i] {
				closeAll()
				return nil, nil, serr("the source log changed; refresh the conversation", 409, "")
			}
			n = point.end[i]
		}
		streams = append(streams, io.NewSectionReader(f, 0, n))
	}
	return streams, closeAll, nil
}

// handoffContext is also used when changing provider within one session.
// A fork inherits its parent's frozen fork history, even across native forks.
func (m *Manager) handoffContext(source *Session, dest string) (string, error) {
	return m.handoffAt(source, dest, nil)
}

func (m *Manager) handoffAt(source *Session, dest string, point *forkPoint) (string, error) {
	id := "fork"
	if source.Folder == dest {
		id = "switch-" + rnd.Hex("sessions", 8)
	}
	tmp, err := os.CreateTemp(dest, ".handoff-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	inherited, err := os.Open(filepath.Join(source.Folder, "handoff-fork.txt"))
	if err == nil {
		_, err = io.Copy(tmp, inherited)
		inherited.Close()
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}

	m.mu.Lock()
	prompt := strOr(source.Meta.Value("prompt"))
	platform := strOr(source.Meta.Value("platform"))
	extra := []string{strOr(source.Meta.Value("read_token")), source.agentSecret}
	m.mu.Unlock()
	streams, closeStreams, err := snapshotStreams(source, point)
	if err != nil {
		return "", err
	}
	defer closeStreams()
	w := bufio.NewWriter(tmp)
	clean := func(text string) string {
		// Output streams already mask ARK tokens at capture. Also remove
		// credentials supplied in user text and model tool results.
		for _, token := range extra {
			if token != "" {
				text = strings.ReplaceAll(text, token, "[REDACTED:server_token]")
			}
		}
		if credentialHint.MatchString(text) {
			text, _ = secretredact.Text(text, nil)
		}
		return text
	}
	fmt.Fprintf(w, "\n## Session %s (%s)\nInitial request:\n%s\n", source.ID, platform, clean(prompt))
	media := map[string]string{}
	for i, stream := range streams {
		if stream == nil {
			continue
		}
		fmt.Fprintf(w, "\n## Recorded %s (timestamps are shared across streams)\n", []string{"stdout", "stderr", "attachments and full-length events"}[i])
		r := bufio.NewReader(stream)
		for {
			line, err := r.ReadString('\n')
			if len(line) > 0 && (i != 2 || point == nil || point.includesSupplement(line)) {
				if i == 0 && source.Folder != dest {
					collectHandoffMedia(media, line, source.ID)
				}
				if _, e := w.WriteString(clean(line)); e != nil {
					return "", e
				}
			}
			if err == io.EOF {
				break
			}
			if err != nil {
				return "", err
			}
		}
	}
	if point != nil {
		if point.fragment != "" {
			fmt.Fprintln(w, clean(point.fragment))
		}
		for _, img := range point.images {
			rel := strOr(img)
			if filepath.IsLocal(rel) {
				media[rel] = filepath.Join("ARK-fork-media", source.ID, filepath.Clean(rel))
			}
		}
	}
	if source.Folder != dest {
		if err = copyHandoffMedia(source, dest, media, w); err != nil {
			return "", err
		}
	}
	if err = w.Flush(); err != nil {
		return "", err
	}
	return finishHandoff(tmp, dest, id)
}

// The store and mirrors already redact their logs. io.Copy streams the same
// authorized download into the canonical snapshot, regardless of its size.
func storedHandoff(dest string, stored io.Reader) (string, error) {
	tmp, err := os.CreateTemp(dest, ".handoff-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	if _, err = io.Copy(tmp, stored); err != nil {
		return "", err
	}
	return finishHandoff(tmp, dest, "fork")
}

func finishHandoff(tmp *os.File, dest, id string) (string, error) {
	size, err := tmp.Seek(0, io.SeekCurrent)
	if err != nil {
		return "", err
	}
	const inline = 16 * 1024
	var preview string
	if size <= inline {
		buf := make([]byte, size)
		if _, err = tmp.ReadAt(buf, 0); err != nil {
			return "", err
		}
		preview = string(bytes.ToValidUTF8(buf, []byte("�")))
	} else {
		preview, err = handoffIndex(io.NewSectionReader(tmp, 0, size), size)
		if err != nil {
			return "", err
		}
	}
	// A provider running with restricted network access can read the
	// snapshot from its own workspace. The canonical copy remains private
	// and independent of files the agent can edit.
	var workspaceFile string
	if size > inline {
		root, err := os.OpenRoot(dest)
		if err != nil {
			return "", err
		}
		defer root.Close()
		name := "ARK-history-" + rnd.Hex("sessions", 8) + ".txt"
		path := filepath.Join("workspace", name)
		copyFile, err := root.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0640)
		if err != nil {
			return "", err
		}
		_, err = io.Copy(copyFile, io.NewSectionReader(tmp, 0, size))
		closeErr := copyFile.Close()
		if err != nil || closeErr != nil {
			_ = root.Remove(path)
			return "", errors.Join(err, closeErr)
		}
		workspaceFile = filepath.Join(dest, path)
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	if err := os.Rename(tmp.Name(), filepath.Join(dest, "handoff-"+id+".txt")); err != nil {
		return "", err
	}
	instruction := "Use the following recorded conversation as history.\n"
	if size > inline {
		instruction += fmt.Sprintf("There are %d bytes. Use the indexed excerpts, then search or read relevant sections of %q for prior decisions, tools and constraints. Alternatively send X-ARK-Read-Token from ARK_READ_TOKEN to GET $ARK_TASK_API_BASE/session?handoff=%s&offset=<byte offset>; next_offset advances one page.\n", size, workspaceFile, id)
	}
	return "## Session handoff\n" + instruction + preview, nil
}
