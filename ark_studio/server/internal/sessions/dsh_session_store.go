// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

// DSH on-disk session storage lookup for sub-agent transcripts (T-0826):
// `$DSH_HOME/sessions/<project-key>/<child-id>/session.v4.jsonl.zstd` and the
// parent log's `subagent/catalog` name -> child id mapping.

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf16"

	"github.com/klauspost/compress/zstd"
)

func dshHomeDir() string {
	if v := strings.TrimSpace(os.Getenv("DSH_HOME")); v != "" {
		return v
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, ".dsh")
}

func dshNativeSessionID(s *Session) string {
	if s == nil || s.Meta == nil {
		return ""
	}
	return strings.TrimSpace(strOr(s.Meta.Value("native_session_id")))
}

// dshEncodeSegment mirrors DSH's encodeSegment for safe path segments.
func dshEncodeSegment(raw string) string {
	if raw == "" {
		return ""
	}
	if raw == "." {
		return "~002E"
	}
	if raw == ".." {
		return "~002E~002E"
	}
	var out strings.Builder
	for _, unit := range utf16.Encode([]rune(raw)) {
		ch := rune(unit)
		if ch != '~' && ((ch >= 'A' && ch <= 'Z') || (ch >= 'a' && ch <= 'z') ||
			(ch >= '0' && ch <= '9') || ch == '.' || ch == '_' || ch == '-') {
			out.WriteRune(ch)
		} else {
			const hex = "0123456789ABCDEF"
			out.WriteByte('~')
			out.WriteByte(hex[(unit>>12)&0xF])
			out.WriteByte(hex[(unit>>8)&0xF])
			out.WriteByte(hex[(unit>>4)&0xF])
			out.WriteByte(hex[unit&0xF])
		}
	}
	return out.String()
}

// dshProjectKey mirrors DSH's projectKey(cwd) directory naming.
func dshProjectKey(cwd string) string {
	if cwd == "" {
		return "--root--"
	}
	var out strings.Builder
	sepRun := false
	for _, unit := range utf16.Encode([]rune(cwd)) {
		ch := rune(unit)
		if ch == '/' || ch == '\\' || ch == ':' {
			if !sepRun {
				out.WriteByte('-')
			}
			sepRun = true
			continue
		}
		sepRun = false
		if ch != '~' && ((ch >= 'A' && ch <= 'Z') || (ch >= 'a' && ch <= 'z') ||
			(ch >= '0' && ch <= '9') || ch == '.' || ch == '_' || ch == '-') {
			out.WriteRune(ch)
		} else {
			const hex = "0123456789ABCDEF"
			out.WriteByte('~')
			out.WriteByte(hex[(unit>>12)&0xF])
			out.WriteByte(hex[(unit>>8)&0xF])
			out.WriteByte(hex[(unit>>4)&0xF])
			out.WriteByte(hex[unit&0xF])
		}
	}
	slug := strings.TrimLeft(out.String(), "-")
	if slug == "" {
		slug = "root"
	}
	units := utf16.Encode([]rune(slug))
	if len(units) > 251 {
		slug = string(utf16.Decode(units[:251]))
	}
	return "--" + slug + "--"
}

// dshCompleteZstdPrefix returns the bytes of complete Zstandard frames,
// dropping a torn final frame that a live DSH log may end with.
func dshCompleteZstdPrefix(buf []byte) []byte {
	const magic = 0xFD2FB528
	off, good := 0, 0
	for off+4 <= len(buf) {
		if binary.LittleEndian.Uint32(buf[off:]) != magic {
			break
		}
		off += 4
		if off >= len(buf) {
			break
		}
		desc := buf[off]
		off++
		if desc&0x18 != 0 {
			break
		}
		contentSizeFlag := desc >> 6
		single := desc&0x20 != 0
		checksum := desc&0x04 != 0
		dictionaryBytes := 0
		switch desc & 0x03 {
		case 1:
			dictionaryBytes = 1
		case 2:
			dictionaryBytes = 2
		case 3:
			dictionaryBytes = 4
		}
		contentSizeBytes := 0
		if contentSizeFlag == 0 {
			if single {
				contentSizeBytes = 1
			}
		} else {
			contentSizeBytes = 1 << contentSizeFlag
		}
		remaining := dictionaryBytes + contentSizeBytes
		if !single {
			remaining++
		}
		if off+remaining > len(buf) {
			break
		}
		off += remaining
		ok := true
		for {
			if off+3 > len(buf) {
				ok = false
				break
			}
			blockHeader := uint32(buf[off]) | uint32(buf[off+1])<<8 | uint32(buf[off+2])<<16
			off += 3
			lastBlock := blockHeader&1 != 0
			blockType := (blockHeader >> 1) & 0x03
			blockSize := int(blockHeader >> 3)
			if blockType == 3 {
				ok = false
				break
			}
			payload := blockSize
			if blockType == 1 {
				payload = 1
			}
			if off+payload > len(buf) {
				ok = false
				break
			}
			off += payload
			if lastBlock {
				break
			}
		}
		if !ok {
			break
		}
		if checksum {
			if off+4 > len(buf) {
				break
			}
			off += 4
		}
		good = off
	}
	return buf[:good]
}

func dshDecodeSessionLog(path string) ([]byte, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if !strings.HasSuffix(strings.ToLower(path), ".zstd") {
		return raw, nil
	}
	raw = dshCompleteZstdPrefix(raw)
	if len(raw) == 0 {
		return nil, errors.New("no complete zstandard frame")
	}
	dec, err := zstd.NewReader(nil, zstd.WithDecoderConcurrency(1))
	if err != nil {
		return nil, err
	}
	defer dec.Close()
	out, err := dec.DecodeAll(raw, nil)
	if err != nil {
		return nil, err
	}
	return out, nil
}

func dshSessionLogFile(dir string) string {
	if dir == "" {
		return ""
	}
	for _, name := range []string{"session.v4.jsonl.zstd", "session.v4.jsonl", "session.jsonl.zstd", "session.jsonl"} {
		p := filepath.Join(dir, name)
		if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() {
			return p
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	var best string
	var bestTime time.Time
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if !strings.HasPrefix(name, "session") ||
			!(strings.HasSuffix(name, ".jsonl.zstd") || strings.HasSuffix(name, ".jsonl")) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		if best == "" || info.ModTime().After(bestTime) {
			best = filepath.Join(dir, name)
			bestTime = info.ModTime()
		}
	}
	return best
}

// dshParentSessionDir finds the DSH directory of session s: the native
// session id lives under the workspace's project-key directory (scanned as a
// fallback when the recorded cwd differs from ARK's workspace path).
func dshParentSessionDir(s *Session) string {
	native := dshNativeSessionID(s)
	if native == "" || s == nil {
		return ""
	}
	root := filepath.Join(dshHomeDir(), "sessions")
	if fi, err := os.Stat(root); err != nil || !fi.IsDir() {
		return ""
	}
	encoded := dshEncodeSegment(native)
	if ws := s.Workspace(); ws != "" {
		dir := filepath.Join(root, dshProjectKey(ws), encoded)
		if fi, err := os.Stat(dir); err == nil && fi.IsDir() {
			return dir
		}
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return ""
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		dir := filepath.Join(root, e.Name(), encoded)
		if fi, err := os.Stat(dir); err == nil && fi.IsDir() {
			return dir
		}
	}
	return ""
}

type dshCatalogState struct {
	mu      sync.Mutex
	path    string
	size    int64
	modTime time.Time
	loaded  bool
	names   map[string]string
}

var dshCatalogs = rolloutCache[dshCatalogState]{}

func (c *dshCatalogState) lookup(name string) string {
	if name == "" {
		return ""
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	fi, err := os.Stat(c.path)
	if err != nil {
		return ""
	}
	if !c.loaded || fi.Size() != c.size || !fi.ModTime().Equal(c.modTime) {
		raw, err := dshDecodeSessionLog(c.path)
		if err == nil {
			c.names = dshCatalogNames(raw)
			c.loaded = true
			c.size, c.modTime = fi.Size(), fi.ModTime()
		}
	}
	return c.names[name]
}

func dshCatalogNames(raw []byte) map[string]string {
	names := map[string]string{}
	for _, line := range bytes.Split(raw, []byte{'\n'}) {
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		var rec map[string]any
		if json.Unmarshal(line, &rec) != nil {
			continue
		}
		if strVal(rec["type"]) != "subagent/catalog" {
			continue
		}
		data := mapVal(rec["data"])
		name, child := strVal(data["name"]), strVal(data["childId"])
		if name != "" && child != "" {
			names[name] = child
		}
	}
	return names
}

func dshCatalogChildID(parentLog, name string) string {
	if parentLog == "" || name == "" {
		return ""
	}
	c := dshCatalogs.get(parentLog, func() *dshCatalogState {
		return &dshCatalogState{path: parentLog}
	})
	return c.lookup(name)
}

// dshChildDescriptor reads the header and descriptor of a DSH child session
// log to match it when the parent catalog has no entry (older logs).
func dshChildDescriptor(path string) (parent, label string, ok bool) {
	raw, err := dshDecodeSessionLog(path)
	if err != nil {
		return "", "", false
	}
	seenHeader := false
	for _, line := range bytes.Split(raw, []byte{'\n'}) {
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		var rec map[string]any
		if json.Unmarshal(line, &rec) != nil {
			continue
		}
		switch strVal(rec["type"]) {
		case "session":
			seenHeader = true
			parent = strVal(rec["parentSession"])
		case "subagent/descriptor":
			label = strVal(mapVal(rec["data"])["label"])
			return parent, label, seenHeader && parent != ""
		}
	}
	return "", "", false
}

// dshChildLog resolves the child session log for a DSH sub-agent call.
func dshChildLog(s *Session, name, description string) (path, childID string) {
	parentDir := dshParentSessionDir(s)
	if parentDir == "" {
		return "", ""
	}
	projectDir := filepath.Dir(parentDir)
	parentLog := dshSessionLogFile(parentDir)
	if parentLog != "" {
		if childID = dshCatalogChildID(parentLog, name); childID != "" {
			if p := dshSessionLogFile(filepath.Join(projectDir, dshEncodeSegment(childID))); p != "" {
				return p, childID
			}
		}
	}
	if description == "" && name == "" {
		return "", ""
	}
	native := dshNativeSessionID(s)
	entries, err := os.ReadDir(projectDir)
	if err != nil {
		return "", ""
	}
	for _, e := range entries {
		if !e.IsDir() || e.Name() == filepath.Base(parentDir) {
			continue
		}
		p := dshSessionLogFile(filepath.Join(projectDir, e.Name()))
		if p == "" {
			continue
		}
		parent, label, ok := dshChildDescriptor(p)
		if !ok || parent != native {
			continue
		}
		if (description != "" && label == description) || (name != "" && label == name) {
			return p, e.Name()
		}
	}
	return "", ""
}
