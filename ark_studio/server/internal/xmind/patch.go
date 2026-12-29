// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Controlled, structure-preserving patch writer for modern XMind ZIP+JSON
// (.xmind) archives (T-1184 / D-0998).
//
// Security & durability invariants:
//   - Requires explicit expected_sha256 matching the current file bytes (409 on stale).
//   - Refuses symlinks, non-regular files, XML archives (415), unsafe paths, and bombs.
//   - Applies only allow-listed operations against []map[string]any, preserving all
//     unknown sheet/topic keys and copying untouched ZIP entries verbatim.
//   - Re-validates the patched content.json through the Phase 1 normalizer.
//   - Creates a timestamped backup under .ark-xmind-backups/ and replaces the target
//     via same-directory temp file + Sync + atomic Rename.
//   - Supports dry_run: true without touching disk.
package xmind

import (
	"archive/zip"
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const MaxPatchOps = 256

var (
	patchWriteMu         sync.Mutex
	testHookMu           sync.RWMutex
	testBeforeCommitHook func(path string)
)

func setBeforeCommitHook(fn func(path string)) func() {
	testHookMu.Lock()
	prev := testBeforeCommitHook
	testBeforeCommitHook = fn
	testHookMu.Unlock()
	return func() {
		testHookMu.Lock()
		testBeforeCommitHook = prev
		testHookMu.Unlock()
	}
}

func runBeforeCommitHook(path string) {
	testHookMu.RLock()
	fn := testBeforeCommitHook
	testHookMu.RUnlock()
	if fn != nil {
		fn(path)
	}
}

func readBoundedRegularFile(f *os.File, statSize int64) ([]byte, error) {
	if statSize > MaxArchiveBytes {
		return nil, &Error{Code: "XMIND_LIMIT_EXCEEDED", Status: 413, Message: fmt.Sprintf("XMind archive exceeds %d MiB limit.", MaxArchiveBytes>>20)}
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	raw, err := io.ReadAll(io.LimitReader(f, MaxArchiveBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) > MaxArchiveBytes {
		return nil, &Error{Code: "XMIND_LIMIT_EXCEEDED", Status: 413, Message: fmt.Sprintf("XMind archive exceeds %d MiB limit.", MaxArchiveBytes>>20)}
	}
	return raw, nil
}

func formatBackupParts(baseName, revBefore string, now time.Time) (stem, ts, shortRev string) {
	shortRev = revBefore
	if len(shortRev) > 12 {
		shortRev = shortRev[:12]
	}
	stem = strings.TrimSuffix(baseName, filepath.Ext(baseName))
	ts = now.UTC().Format("20060102T150405Z")
	return stem, ts, shortRev
}

// PatchRequest describes a conditional, allow-listed .xmind mutation batch.
type PatchRequest struct {
	ExpectedSHA256 string    `json:"expected_sha256"`
	DryRun         bool      `json:"dry_run,omitempty"`
	Ops            []PatchOp `json:"ops"`
}

// PatchOp is one allow-listed structural or metadata mutation.
type PatchOp struct {
	Op       string   `json:"op"`
	SheetID  string   `json:"sheet_id,omitempty"`
	TopicID  string   `json:"topic_id,omitempty"`
	ParentID string   `json:"parent_id,omitempty"`
	Index    *int     `json:"index,omitempty"`
	ID       string   `json:"id,omitempty"`
	Title    string   `json:"title,omitempty"`
	Notes    *string  `json:"notes,omitempty"`
	Labels   []string `json:"labels,omitempty"`
	Markers  []string `json:"markers,omitempty"`
	Href     *string  `json:"href,omitempty"`
	Folded   *bool    `json:"folded,omitempty"`
}

// PatchDiffEntry summarizes one applied operation.
type PatchDiffEntry struct {
	Op      string `json:"op"`
	SheetID string `json:"sheet_id,omitempty"`
	TopicID string `json:"topic_id,omitempty"`
	Detail  string `json:"detail,omitempty"`
}

// PatchResult is returned by PatchFile / PatchBytes.
type PatchResult struct {
	DryRun         bool             `json:"dry_run"`
	RevisionBefore string           `json:"revision_before"`
	RevisionAfter  string           `json:"revision_after"`
	ChangedCount   int              `json:"changed_count"`
	BackupFile     string           `json:"backup_file,omitempty"`
	Diff           []PatchDiffEntry `json:"diff"`
	Workbook       *Workbook        `json:"workbook"`
}

// PatchFile applies req conditionally to path using directory-FD / handle-level
// no-follow checks, cross-process locking, pre-commit identity + SHA-256
// verification, exclusive O_EXCL|O_NOFOLLOW backup staging, and atomic rename.
func PatchFile(path string, req PatchRequest) (*PatchResult, error) {
	return patchFileOS(path, req)
}

// PatchBytes applies req to raw archive bytes and returns the patched archive bytes and result.
func PatchBytes(raw []byte, req PatchRequest) ([]byte, *PatchResult, error) {
	return patchBytesRaw(raw, req)
}

func patchBytesRaw(raw []byte, req PatchRequest) ([]byte, *PatchResult, error) {
	if int64(len(raw)) > MaxArchiveBytes {
		return nil, nil, &Error{Code: "XMIND_LIMIT_EXCEEDED", Status: 413, Message: fmt.Sprintf("XMind archive exceeds %d MiB limit.", MaxArchiveBytes>>20)}
	}
	exp := strings.ToLower(strings.TrimSpace(req.ExpectedSHA256))
	if exp == "" {
		return nil, nil, &Error{Code: "XMIND_EXPECTED_SHA_REQUIRED", Status: 400, Message: "expected_sha256 is required for conditional .xmind patching."}
	}
	if len(req.Ops) == 0 {
		return nil, nil, &Error{Code: "XMIND_INVALID_OP", Status: 400, Message: "At least one patch operation is required."}
	}
	if len(req.Ops) > MaxPatchOps {
		return nil, nil, &Error{Code: "XMIND_LIMIT_EXCEEDED", Status: 413, Message: fmt.Sprintf("Patch exceeds max %d operations.", MaxPatchOps)}
	}
	sumBefore := sha256.Sum256(raw)
	revBefore := hex.EncodeToString(sumBefore[:])
	if exp != revBefore {
		return nil, nil, &Error{Code: "XMIND_CONFLICT", Status: 409, Message: "The .xmind file changed since it was loaded; reload before saving."}
	}

	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return nil, nil, &Error{Code: "XMIND_INVALID_ARCHIVE", Status: 400, Message: "File is not a valid ZIP/.xmind archive."}
	}
	if len(zr.File) > MaxEntries {
		return nil, nil, &Error{Code: "XMIND_LIMIT_EXCEEDED", Status: 413, Message: fmt.Sprintf("XMind archive has too many entries (max %d).", MaxEntries)}
	}

	var (
		totalUncompressed uint64
		contentFile       *zip.File
		hasContentXML     bool
	)
	for _, ef := range zr.File {
		if !safeEntryName(ef.Name) || ef.Mode()&os.ModeSymlink != 0 {
			return nil, nil, &Error{Code: "XMIND_UNSAFE_ARCHIVE", Status: 400, Message: "XMind archive contains an unsafe entry."}
		}
		if ef.FileInfo().IsDir() {
			continue
		}
		if ef.UncompressedSize64 > uint64(MaxEntryBytes) ||
			(ef.CompressedSize64 >= uint64(MinCompressedForRatio) && ef.UncompressedSize64 > ef.CompressedSize64*uint64(MaxCompressionRatio)) ||
			totalUncompressed > uint64(MaxTotalUncompressedBytes)-ef.UncompressedSize64 {
			return nil, nil, &Error{Code: "XMIND_LIMIT_EXCEEDED", Status: 413, Message: "XMind archive exceeds safety limits."}
		}
		totalUncompressed += ef.UncompressedSize64
		lower := strings.ToLower(strings.TrimPrefix(strings.ReplaceAll(ef.Name, `\`, "/"), "./"))
		if lower == "content.json" {
			contentFile = ef
		} else if lower == "content.xml" {
			hasContentXML = true
		}
	}
	if contentFile == nil {
		if hasContentXML {
			return nil, nil, &Error{Code: "XMIND_LEGACY_XML", Status: 415, Message: "Legacy XMind 8 XML cannot be patched in Phase 2 (planned read-only in Phase 3 per D-0997)."}
		}
		return nil, nil, &Error{Code: "XMIND_INVALID_FORMAT", Status: 400, Message: "XMind archive does not contain content.json."}
	}

	contentBytes, err := readBoundedEntry(contentFile, MaxJSONBytes)
	if err != nil {
		return nil, nil, err
	}
	var sheets []map[string]any
	if err := json.Unmarshal(contentBytes, &sheets); err != nil || len(sheets) == 0 {
		return nil, nil, &Error{Code: "XMIND_INVALID_FORMAT", Status: 400, Message: "content.json is not a valid non-empty sheet array."}
	}

	diff, err := applyPatchOps(sheets, req.Ops)
	if err != nil {
		return nil, nil, err
	}
	newContent, err := json.Marshal(sheets)
	if err != nil {
		return nil, nil, err
	}
	if int64(len(newContent)) > MaxJSONBytes {
		return nil, nil, &Error{Code: "XMIND_LIMIT_EXCEEDED", Status: 413, Message: "Patched content.json exceeds maximum allowed size."}
	}

	// Rebuild ZIP copying every untouched entry verbatim without recompressing.
	var outBuf bytes.Buffer
	zw := zip.NewWriter(&outBuf)
	wroteContent := false
	for _, ef := range zr.File {
		lower := strings.ToLower(strings.TrimPrefix(strings.ReplaceAll(ef.Name, `\`, "/"), "./"))
		if lower == "content.json" {
			if wroteContent {
				continue
			}
			hdr := &zip.FileHeader{Name: ef.Name, Method: zip.Deflate}
			w, err := zw.CreateHeader(hdr)
			if err != nil {
				return nil, nil, err
			}
			if _, err := w.Write(newContent); err != nil {
				return nil, nil, err
			}
			wroteContent = true
			continue
		}
		if err := zw.Copy(ef); err != nil {
			return nil, nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, nil, err
	}
	patchedBytes := outBuf.Bytes()
	wb, err := ParseBytes(patchedBytes)
	if err != nil {
		return nil, nil, err
	}
	return patchedBytes, &PatchResult{
		DryRun:         req.DryRun,
		RevisionBefore: revBefore,
		RevisionAfter:  wb.Revision,
		ChangedCount:   len(diff),
		Diff:           diff,
		Workbook:       wb,
	}, nil
}

type topicLoc struct {
	node     map[string]any
	parent   map[string]any
	attached []any
	index    int
	isRoot   bool
	depth    int
}

func findSheet(sheets []map[string]any, sheetID string) map[string]any {
	if sheetID == "" {
		return sheets[0]
	}
	for _, sh := range sheets {
		if id, _ := sh["id"].(string); id == sheetID {
			return sh
		}
	}
	return nil
}

func indexTopics(sheet map[string]any) map[string]topicLoc {
	idx := map[string]topicLoc{}
	root, _ := sheet["rootTopic"].(map[string]any)
	if root == nil {
		return idx
	}
	var walk func(node, parent map[string]any, attached []any, pos, depth int, isRoot bool)
	walk = func(node, parent map[string]any, attached []any, pos, depth int, isRoot bool) {
		if id, _ := node["id"].(string); id != "" {
			idx[id] = topicLoc{node: node, parent: parent, attached: attached, index: pos, isRoot: isRoot, depth: depth}
		}
		ch, _ := node["children"].(map[string]any)
		if ch == nil {
			return
		}
		att, _ := ch["attached"].([]any)
		for i, raw := range att {
			if m, ok := raw.(map[string]any); ok {
				walk(m, node, att, i, depth+1, false)
			}
		}
		// Also index detached floating topics for metadata edits (not reparenting).
		if det, ok := ch["detached"].([]any); ok {
			for i, raw := range det {
				if m, ok := raw.(map[string]any); ok {
					walk(m, node, det, i, 1, false)
				}
			}
		}
	}
	walk(root, nil, nil, -1, 0, true)
	return idx
}

func attachedSlice(parent map[string]any) (map[string]any, []any) {
	ch, _ := parent["children"].(map[string]any)
	if ch == nil {
		ch = map[string]any{}
		parent["children"] = ch
	}
	att, _ := ch["attached"].([]any)
	if att == nil {
		att = []any{}
	}
	return ch, att
}

func isDescendant(root map[string]any, targetID string) bool {
	ch, _ := root["children"].(map[string]any)
	if ch == nil {
		return false
	}
	for _, key := range []string{"attached", "detached"} {
		list, _ := ch[key].([]any)
		for _, raw := range list {
			m, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			if id, _ := m["id"].(string); id == targetID {
				return true
			}
			if isDescendant(m, targetID) {
				return true
			}
		}
	}
	return false
}

func randomTopicID() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return "xm-" + hex.EncodeToString(b[:])
}

func validateTitle(s string) (string, error) {
	s = strings.TrimSpace(s)
	if !utf8.ValidString(s) {
		return "", &Error{Code: "XMIND_INVALID_OP", Status: 400, Message: "Topic title must be valid UTF-8."}
	}
	if utf8.RuneCountInString(s) > MaxTitleRunes {
		return "", &Error{Code: "XMIND_LIMIT_EXCEEDED", Status: 413, Message: fmt.Sprintf("Topic title exceeds %d characters.", MaxTitleRunes)}
	}
	return s, nil
}

func applyPatchOps(sheets []map[string]any, ops []PatchOp) ([]PatchDiffEntry, error) {
	diff := make([]PatchDiffEntry, 0, len(ops))
	for _, op := range ops {
		sh := findSheet(sheets, strings.TrimSpace(op.SheetID))
		if sh == nil {
			return nil, &Error{Code: "XMIND_NOT_FOUND", Status: 404, Message: "Sheet not found."}
		}
		sid, _ := sh["id"].(string)
		locs := indexTopics(sh)

		switch op.Op {
		case "add_topic":
			parentLoc, ok := locs[strings.TrimSpace(op.ParentID)]
			if !ok {
				return nil, &Error{Code: "XMIND_NOT_FOUND", Status: 404, Message: "Parent topic not found."}
			}
			if parentLoc.depth+1 > MaxDepth {
				return nil, &Error{Code: "XMIND_LIMIT_EXCEEDED", Status: 413, Message: fmt.Sprintf("Topic depth exceeds %d.", MaxDepth)}
			}
			title, err := validateTitle(op.Title)
			if err != nil {
				return nil, err
			}
			newID := strings.TrimSpace(op.ID)
			if newID == "" {
				newID = randomTopicID()
			} else if len(newID) > 128 || !utf8.ValidString(newID) || strings.ContainsAny(newID, " \t\r\n") {
				return nil, &Error{Code: "XMIND_INVALID_OP", Status: 400, Message: "Invalid topic id."}
			}
			if _, exists := locs[newID]; exists {
				return nil, &Error{Code: "XMIND_INVALID_OP", Status: 400, Message: "Topic id already exists."}
			}
			child := map[string]any{"id": newID, "title": title}
			ch, att := attachedSlice(parentLoc.node)
			pos := len(att)
			if op.Index != nil && *op.Index >= 0 && *op.Index < len(att) {
				pos = *op.Index
			}
			att = append(att, nil)
			copy(att[pos+1:], att[pos:])
			att[pos] = child
			ch["attached"] = att
			diff = append(diff, PatchDiffEntry{Op: op.Op, SheetID: sid, TopicID: newID, Detail: title})

		case "rename_topic":
			tid := strings.TrimSpace(op.TopicID)
			loc, ok := locs[tid]
			if !ok {
				return nil, &Error{Code: "XMIND_NOT_FOUND", Status: 404, Message: "Topic not found."}
			}
			title, err := validateTitle(op.Title)
			if err != nil {
				return nil, err
			}
			loc.node["title"] = title
			diff = append(diff, PatchDiffEntry{Op: op.Op, SheetID: sid, TopicID: tid, Detail: title})

		case "delete_topic":
			tid := strings.TrimSpace(op.TopicID)
			loc, ok := locs[tid]
			if !ok {
				return nil, &Error{Code: "XMIND_NOT_FOUND", Status: 404, Message: "Topic not found."}
			}
			if loc.isRoot || loc.parent == nil {
				return nil, &Error{Code: "XMIND_INVALID_OP", Status: 400, Message: "Cannot delete the root topic."}
			}
			removeFromParent(loc)
			diff = append(diff, PatchDiffEntry{Op: op.Op, SheetID: sid, TopicID: tid})

		case "move_topic":
			tid := strings.TrimSpace(op.TopicID)
			loc, ok := locs[tid]
			if !ok {
				return nil, &Error{Code: "XMIND_NOT_FOUND", Status: 404, Message: "Topic not found."}
			}
			if loc.isRoot || loc.parent == nil {
				return nil, &Error{Code: "XMIND_INVALID_OP", Status: 400, Message: "Cannot move the root topic."}
			}
			dstID := strings.TrimSpace(op.ParentID)
			dstLoc, ok := locs[dstID]
			if !ok {
				return nil, &Error{Code: "XMIND_NOT_FOUND", Status: 404, Message: "Destination parent topic not found."}
			}
			if dstID == tid || isDescendant(loc.node, dstID) {
				return nil, &Error{Code: "XMIND_CYCLE", Status: 400, Message: "Cannot move a topic into itself or its descendant."}
			}
			removeFromParent(loc)
			ch, att := attachedSlice(dstLoc.node)
			pos := len(att)
			if op.Index != nil && *op.Index >= 0 && *op.Index < len(att) {
				pos = *op.Index
			}
			att = append(att, nil)
			copy(att[pos+1:], att[pos:])
			att[pos] = loc.node
			ch["attached"] = att
			diff = append(diff, PatchDiffEntry{Op: op.Op, SheetID: sid, TopicID: tid, Detail: "->" + dstID})

		case "set_notes":
			loc, ok := locs[strings.TrimSpace(op.TopicID)]
			if !ok {
				return nil, &Error{Code: "XMIND_NOT_FOUND", Status: 404, Message: "Topic not found."}
			}
			text := ""
			if op.Notes != nil {
				text = *op.Notes
			}
			if !utf8.ValidString(text) {
				return nil, &Error{Code: "XMIND_INVALID_OP", Status: 400, Message: "Notes must be valid UTF-8."}
			}
			if utf8.RuneCountInString(text) > MaxNoteRunes {
				return nil, &Error{Code: "XMIND_LIMIT_EXCEEDED", Status: 413, Message: fmt.Sprintf("Notes exceed %d characters.", MaxNoteRunes)}
			}
			if strings.TrimSpace(text) == "" {
				delete(loc.node, "notes")
			} else {
				notesObj, _ := loc.node["notes"].(map[string]any)
				if notesObj == nil {
					notesObj = map[string]any{}
				}
				notesObj["plain"] = map[string]any{"content": text}
				delete(notesObj, "realHTML")
				loc.node["notes"] = notesObj
			}
			diff = append(diff, PatchDiffEntry{Op: op.Op, SheetID: sid, TopicID: op.TopicID})

		case "set_labels":
			loc, ok := locs[strings.TrimSpace(op.TopicID)]
			if !ok {
				return nil, &Error{Code: "XMIND_NOT_FOUND", Status: 404, Message: "Topic not found."}
			}
			if len(op.Labels) > MaxLabelsPerTopic {
				return nil, &Error{Code: "XMIND_LIMIT_EXCEEDED", Status: 413, Message: fmt.Sprintf("Too many labels (max %d).", MaxLabelsPerTopic)}
			}
			cleaned := make([]string, 0, len(op.Labels))
			for _, lbl := range op.Labels {
				if c := cleanString(lbl, 128); c != "" {
					cleaned = append(cleaned, c)
				}
			}
			if len(cleaned) == 0 {
				delete(loc.node, "labels")
			} else {
				loc.node["labels"] = cleaned
			}
			diff = append(diff, PatchDiffEntry{Op: op.Op, SheetID: sid, TopicID: op.TopicID})

		case "set_markers":
			loc, ok := locs[strings.TrimSpace(op.TopicID)]
			if !ok {
				return nil, &Error{Code: "XMIND_NOT_FOUND", Status: 404, Message: "Topic not found."}
			}
			if len(op.Markers) > MaxMarkersPerNode {
				return nil, &Error{Code: "XMIND_LIMIT_EXCEEDED", Status: 413, Message: fmt.Sprintf("Too many markers (max %d).", MaxMarkersPerNode)}
			}
			items := make([]map[string]any, 0, len(op.Markers))
			for _, mk := range op.Markers {
				if c := cleanString(mk, 96); c != "" {
					items = append(items, map[string]any{"markerId": c})
				}
			}
			if len(items) == 0 {
				delete(loc.node, "markers")
			} else {
				loc.node["markers"] = items
			}
			diff = append(diff, PatchDiffEntry{Op: op.Op, SheetID: sid, TopicID: op.TopicID})

		case "set_href":
			loc, ok := locs[strings.TrimSpace(op.TopicID)]
			if !ok {
				return nil, &Error{Code: "XMIND_NOT_FOUND", Status: 404, Message: "Topic not found."}
			}
			raw := ""
			if op.Href != nil {
				raw = strings.TrimSpace(*op.Href)
			}
			if raw == "" {
				delete(loc.node, "href")
			} else {
				safe := safeHTTPURL(raw)
				if safe == "" {
					return nil, &Error{Code: "XMIND_UNSAFE_URL", Status: 400, Message: "Only http:// and https:// topic links are allowed."}
				}
				loc.node["href"] = safe
			}
			diff = append(diff, PatchDiffEntry{Op: op.Op, SheetID: sid, TopicID: op.TopicID})

		case "set_folded":
			loc, ok := locs[strings.TrimSpace(op.TopicID)]
			if !ok {
				return nil, &Error{Code: "XMIND_NOT_FOUND", Status: 404, Message: "Topic not found."}
			}
			if op.Folded != nil && *op.Folded {
				loc.node["branch"] = "folded"
			} else {
				delete(loc.node, "branch")
			}
			diff = append(diff, PatchDiffEntry{Op: op.Op, SheetID: sid, TopicID: op.TopicID})

		default:
			return nil, &Error{Code: "XMIND_INVALID_OP", Status: 400, Message: "Unsupported patch operation: " + op.Op}
		}
	}
	return diff, nil
}

func removeFromParent(loc topicLoc) {
	ch, _ := loc.parent["children"].(map[string]any)
	if ch == nil {
		return
	}
	for _, key := range []string{"attached", "detached"} {
		list, ok := ch[key].([]any)
		if !ok {
			continue
		}
		targetID, _ := loc.node["id"].(string)
		out := make([]any, 0, len(list))
		removed := false
		for _, item := range list {
			if m, ok := item.(map[string]any); ok {
				if id, _ := m["id"].(string); id == targetID {
					removed = true
					continue
				}
			}
			out = append(out, item)
		}
		if removed {
			ch[key] = out
			return
		}
	}
}
