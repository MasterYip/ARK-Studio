// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Session-owned handoff snapshots preserve ARK's recorded events at the fork
// boundary, including tool calls and results omitted by the transcript preview.
package sessions

import (
	"bufio"
	"bytes"
	"encoding/json"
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

const (
	handoffPageSize        = 24 * 1024
	maxHandoffBytes        = 4 * 1024 * 1024  // hard cap on handoff snapshot size (4 MiB)
	maxHandoffInherited    = 2 * 1024 * 1024  // max inherited handoff-fork.txt portion
	maxHandoffHeadBytes    = 256 * 1024       // head window kept when bounding a large stream
	maxHandoffStderrBytes  = 256 * 1024       // stderr budget when streams exceed total cap
	maxHandoffContextBytes = 512 * 1024       // context.jsonl budget when streams exceed total cap
	maxHandoffTailScan     = 12 * 1024 * 1024 // max tail bytes scanned when skipping noise in huge logs
)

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
	var inheritedBytes int64
	inherited, err := os.Open(filepath.Join(source.Folder, "handoff-fork.txt"))
	if err == nil {
		inheritedBytes, err = copyBoundedInherited(tmp, inherited, maxHandoffInherited)
		inherited.Close()
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}

	m.mu.Lock()
	if source.Folder == dest {
		armContextAnchorLocked(source, "switch")
	}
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
		// Strip large inline base64 payloads so image/media blobs do not bloat
		// handoff snapshots and drown out ARK rules on cross-harness switch.
		text = StripHandoffBase64(text)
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
	remainingBudget := max(int64(maxHandoffBytes)-inheritedBytes, int64(1024*1024))
	budgets := allocateHandoffStreamBudgets(streams, remainingBudget)
	media := map[string]string{}
	streamNames := []string{"stdout", "stderr", "attachments and full-length events"}
	for i, stream := range streams {
		if stream == nil {
			continue
		}
		fmt.Fprintf(w, "\n## Recorded %s (timestamps are shared across streams)\n", streamNames[i])
		collect := func(line string) {
			if i == 0 && source.Folder != dest {
				collectHandoffMedia(media, line, source.ID)
			}
		}
		keep := func(line string) bool {
			if i == 2 && point != nil && !point.includesSupplement(line) {
				return false
			}
			if i == 0 && handoffNoiseLine(line) {
				return false
			}
			return true
		}
		if err := writeBoundedHandoffStream(w, stream, streamNames[i], budgets[i], keep, collect, clean); err != nil {
			return "", err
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

// handoffNoiseLine reports high-frequency UI progress snapshots (such as
// Antigravity ark_agy_bg_task polling records) that bloat handoff files without
// adding conversation context. User input lines are never dropped.
func handoffNoiseLine(line string) bool {
	if !strings.Contains(line, "ark_agy_bg_task") {
		return false
	}
	var rec struct {
		Kind string `json:"kind"`
		Line string `json:"line"`
	}
	if json.Unmarshal([]byte(line), &rec) != nil || rec.Kind == "input" || rec.Line == "" {
		return false
	}
	var inner struct {
		Event string `json:"event"`
	}
	return json.Unmarshal([]byte(rec.Line), &inner) == nil && strings.EqualFold(inner.Event, "ark_agy_bg_task")
}

func truncateUTF8Bytes(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	if maxBytes <= 0 {
		return ""
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}

func truncateHandoffLine(line string, maxBytes int) string {
	const suffix = " …[truncated]\n"
	if len(line) <= maxBytes {
		return line
	}
	if maxBytes <= len(suffix) {
		return truncateUTF8Bytes(line, maxBytes)
	}
	return truncateUTF8Bytes(line, maxBytes-len(suffix)) + suffix
}

func copyBoundedInherited(dst io.Writer, src *os.File, capBytes int64) (int64, error) {
	fi, err := src.Stat()
	if err != nil {
		return 0, err
	}
	size := fi.Size()
	if size <= capBytes {
		return io.Copy(dst, src)
	}
	headBudget := min(int64(128*1024), capBytes/4)
	r := bufio.NewReader(io.NewSectionReader(src, 0, size))
	var written int64
	for written < headBudget {
		line, err := r.ReadString('\n')
		if len(line) > 0 {
			if written+int64(len(line)) > headBudget && written > 0 {
				break
			}
			n, werr := io.WriteString(dst, truncateHandoffLine(line, int(headBudget)))
			written += int64(n)
			if werr != nil {
				return written, werr
			}
		}
		if err == io.EOF {
			return written, nil
		}
		if err != nil {
			return written, err
		}
	}
	tailBudget := max(capBytes-written-128, int64(64*1024))
	tailStart := max(written, size-tailBudget)
	tailReader := bufio.NewReader(io.NewSectionReader(src, tailStart, size-tailStart))
	if tailStart > written {
		if discard, err := tailReader.ReadString('\n'); err != nil && err != io.EOF {
			return written, err
		} else {
			tailStart += int64(len(discard))
		}
	}
	omitted := max(tailStart-written, int64(0))
	n, err := fmt.Fprintf(dst, "\n[... %d bytes of earlier inherited handoff omitted to bound handoff size ...]\n", omitted)
	written += int64(n)
	if err != nil {
		return written, err
	}
	copied, err := io.Copy(dst, tailReader)
	return written + copied, err
}

func allocateHandoffStreamBudgets(streams []*io.SectionReader, totalBudget int64) [3]int64 {
	var sizes [3]int64
	var total int64
	for i, s := range streams {
		if i < 3 && s != nil {
			sizes[i] = s.Size()
			total += sizes[i]
		}
	}
	if total <= totalBudget {
		return [3]int64{totalBudget, totalBudget, totalBudget}
	}
	b1 := min(sizes[1], int64(maxHandoffStderrBytes))
	b2 := min(sizes[2], int64(maxHandoffContextBytes))
	b0 := max(totalBudget-b1-b2, int64(maxHandoffHeadBytes*2))
	return [3]int64{b0, b1, b2}
}

func writeBoundedHandoffStream(
	w *bufio.Writer,
	stream *io.SectionReader,
	streamName string,
	budget int64,
	keep func(string) bool,
	collect func(string),
	clean func(string) string,
) error {
	size := stream.Size()
	if size <= budget {
		r := bufio.NewReader(stream)
		for {
			line, err := r.ReadString('\n')
			if len(line) > 0 && keep(line) {
				collect(line)
				if _, e := w.WriteString(clean(line)); e != nil {
					return e
				}
			}
			if err == io.EOF {
				return nil
			}
			if err != nil {
				return err
			}
		}
	}

	headBudget := min(int64(maxHandoffHeadBytes), budget/4)
	r := bufio.NewReader(io.NewSectionReader(stream, 0, size))
	var headOffset, headWritten int64
	for headWritten < headBudget {
		line, err := r.ReadString('\n')
		if len(line) > 0 {
			if !keep(line) {
				headOffset += int64(len(line))
			} else {
				cleaned := clean(line)
				if headWritten+int64(len(cleaned)) > headBudget {
					if headWritten == 0 {
						collect(line)
						cleaned = truncateHandoffLine(cleaned, int(headBudget))
						if _, e := w.WriteString(cleaned); e != nil {
							return e
						}
						headWritten += int64(len(cleaned))
						headOffset += int64(len(line))
					}
					break
				}
				collect(line)
				if _, e := w.WriteString(cleaned); e != nil {
					return e
				}
				headWritten += int64(len(cleaned))
				headOffset += int64(len(line))
			}
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}

	tailBudget := max(budget-headWritten, int64(64*1024))
	scanStart := max(headOffset, size-int64(maxHandoffTailScan))
	tailReader := bufio.NewReader(io.NewSectionReader(stream, scanStart, size-scanStart))
	if scanStart > headOffset {
		discard, err := tailReader.ReadString('\n')
		if err != nil && err != io.EOF {
			return err
		}
		scanStart += int64(len(discard))
	}
	var tailLines []string
	var tailBytes int64
	for {
		line, err := tailReader.ReadString('\n')
		if len(line) > 0 && keep(line) {
			collect(line)
			if int64(len(line)) > tailBudget {
				line = truncateHandoffLine(line, int(tailBudget))
			}
			tailLines = append(tailLines, line)
			tailBytes += int64(len(line))
			for tailBytes > tailBudget && len(tailLines) > 1 {
				tailBytes -= int64(len(tailLines[0]))
				tailLines = tailLines[1:]
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
	}
	omitted := max(size-headOffset-tailBytes, int64(0))
	if omitted > 0 {
		if _, err := fmt.Fprintf(w, "\n[... %d bytes of earlier %s omitted to bound handoff size ...]\n", omitted, streamName); err != nil {
			return err
		}
	}
	for _, line := range tailLines {
		if _, err := w.WriteString(truncateHandoffLine(clean(line), int(tailBudget))); err != nil {
			return err
		}
	}
	return nil
}
