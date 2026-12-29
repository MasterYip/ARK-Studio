// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Package xmind provides a strict, read-only, stdlib-only parser for modern
// XMind Zen / 2020–2026 (.xmind) ZIP+JSON archives (T-1177 / D-1003).
//
// Security invariants:
//   - Zero external dependencies and zero disk extraction.
//   - Enforces archive size, entry count, per-entry and cumulative uncompressed
//     byte limits, and compression ratio checks (zip-bomb defense).
//   - Rejects absolute paths, drive letters, path traversal (..), NUL bytes,
//     and symlink archive entries.
//   - Extracts plain-text notes only and allow-lists http/https links (never
//     javascript:, data:, or file: URIs).
//   - Never modifies the input file; Phase 1 returns XMIND_LEGACY_XML (415) for
//     XMind 8 content.xml archives (planned read-only in Phase 3 per D-0997).
package xmind

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"
	"unicode/utf8"
)

const (
	MaxArchiveBytes           int64 = 20 << 20 // 20 MiB
	MaxEntries                      = 1024
	MaxEntryBytes             int64 = 10 << 20 // 10 MiB
	MaxTotalUncompressedBytes int64 = 40 << 20 // 40 MiB
	MaxJSONBytes              int64 = 8 << 20  // 8 MiB
	MaxMetadataBytes          int64 = 64 << 10 // 64 KiB
	MaxCompressionRatio       int64 = 100
	MinCompressedForRatio     int64 = 1024

	MaxSheets         = 64
	MaxDepth          = 64
	MaxTopics         = 10000
	MaxTitleRunes     = 1000
	MaxNoteRunes      = 16384
	MaxLabelsPerTopic = 32
	MaxMarkersPerNode = 32
)

// Error is a structured, caller-safe parse or limit error.
type Error struct {
	Code    string
	Status  int
	Message string
}

func (e *Error) Error() string { return e.Message }

// IsCode reports whether err is an *Error with the given code.
func IsCode(err error, code string) bool {
	var xe *Error
	return errors.As(err, &xe) && xe.Code == code
}

// Workbook is the read-only normalized projection of a .xmind archive.
type Workbook struct {
	Format   string   `json:"format"`
	Revision string   `json:"revision,omitempty"`
	Creator  string   `json:"creator,omitempty"`
	Sheets   []Sheet  `json:"sheets"`
	Warnings []string `json:"warnings,omitempty"`
	Stats    Stats    `json:"stats"`
}

// Stats summarizes the parsed workbook.
type Stats struct {
	Sheets        int  `json:"sheets"`
	Topics        int  `json:"topics"`
	MaxDepth      int  `json:"max_depth"`
	Relationships int  `json:"relationships"`
	Truncated     bool `json:"truncated,omitempty"`
}

// Sheet is one canvas inside an XMind workbook.
type Sheet struct {
	ID             string         `json:"id"`
	Title          string         `json:"title"`
	ThemeID        string         `json:"theme_id,omitempty"`
	RootTopic      Topic          `json:"root_topic"`
	FloatingTopics []Topic        `json:"floating_topics,omitempty"`
	Relationships  []Relationship `json:"relationships,omitempty"`
}

// Topic is one normalized node inside a sheet tree.
type Topic struct {
	ID            string   `json:"id"`
	Title         string   `json:"title"`
	Notes         string   `json:"notes,omitempty"`
	Labels        []string `json:"labels,omitempty"`
	Markers       []string `json:"markers,omitempty"`
	Href          string   `json:"href,omitempty"`
	Folded        bool     `json:"folded,omitempty"`
	SummaryCount  int      `json:"summary_count,omitempty"`
	BoundaryCount int      `json:"boundary_count,omitempty"`
	HasImage      bool     `json:"has_image,omitempty"`
	Children      []Topic  `json:"children,omitempty"`
}

// Relationship summarizes a cross-topic connector within a sheet.
type Relationship struct {
	ID    string `json:"id"`
	Title string `json:"title,omitempty"`
	End1  string `json:"end1_id"`
	End2  string `json:"end2_id"`
}

// ParseFile validates and parses a regular .xmind file without modifying it.
func ParseFile(path string) (*Workbook, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, &Error{Code: "XMIND_UNSAFE_ARCHIVE", Status: 400, Message: "XMind source must be a regular file."}
	}
	if fi.Size() > MaxArchiveBytes {
		return nil, &Error{Code: "XMIND_LIMIT_EXCEEDED", Status: 413, Message: fmt.Sprintf("XMind archive exceeds %d MiB limit.", MaxArchiveBytes>>20)}
	}
	wb, err := parseReaderAt(f, fi.Size())
	if err != nil {
		return nil, err
	}
	if _, err := f.Seek(0, io.SeekStart); err == nil {
		h := sha256.New()
		if _, err := io.Copy(h, io.LimitReader(f, MaxArchiveBytes+1)); err == nil {
			wb.Revision = hex.EncodeToString(h.Sum(nil))
		}
	}
	return wb, nil
}

// ParseBytes validates and parses an in-memory .xmind archive.
func ParseBytes(data []byte) (*Workbook, error) {
	if int64(len(data)) > MaxArchiveBytes {
		return nil, &Error{Code: "XMIND_LIMIT_EXCEEDED", Status: 413, Message: fmt.Sprintf("XMind archive exceeds %d MiB limit.", MaxArchiveBytes>>20)}
	}
	wb, err := parseReaderAt(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(data)
	wb.Revision = hex.EncodeToString(sum[:])
	return wb, nil
}

func safeEntryName(name string) bool {
	if name == "" || strings.ContainsRune(name, '\x00') {
		return false
	}
	if strings.HasPrefix(name, "/") || strings.HasPrefix(name, `\`) {
		return false
	}
	if len(name) >= 2 && ((name[0] >= 'A' && name[0] <= 'Z') || (name[0] >= 'a' && name[0] <= 'z')) && name[1] == ':' {
		return false
	}
	norm := strings.ReplaceAll(name, `\`, "/")
	for _, seg := range strings.Split(norm, "/") {
		if seg == ".." {
			return false
		}
	}
	return true
}

func parseReaderAt(ra io.ReaderAt, size int64) (*Workbook, error) {
	zr, err := zip.NewReader(ra, size)
	if err != nil {
		return nil, &Error{Code: "XMIND_INVALID_ARCHIVE", Status: 400, Message: "File is not a valid ZIP/.xmind archive."}
	}
	if len(zr.File) > MaxEntries {
		return nil, &Error{Code: "XMIND_LIMIT_EXCEEDED", Status: 413, Message: fmt.Sprintf("XMind archive has too many entries (max %d).", MaxEntries)}
	}

	var (
		totalUncompressed uint64
		contentFile       *zip.File
		metaFile          *zip.File
		hasContentXML     bool
	)
	for _, ef := range zr.File {
		if !safeEntryName(ef.Name) {
			return nil, &Error{Code: "XMIND_UNSAFE_ARCHIVE", Status: 400, Message: "XMind archive contains an unsafe entry path."}
		}
		if ef.Mode()&os.ModeSymlink != 0 {
			return nil, &Error{Code: "XMIND_UNSAFE_ARCHIVE", Status: 400, Message: "XMind archive contains a symlink entry."}
		}
		if ef.FileInfo().IsDir() {
			continue
		}
		if ef.UncompressedSize64 > uint64(MaxEntryBytes) {
			return nil, &Error{Code: "XMIND_LIMIT_EXCEEDED", Status: 413, Message: "XMind archive entry exceeds uncompressed size limit."}
		}
		if ef.CompressedSize64 >= uint64(MinCompressedForRatio) && ef.UncompressedSize64 > ef.CompressedSize64*uint64(MaxCompressionRatio) {
			return nil, &Error{Code: "XMIND_LIMIT_EXCEEDED", Status: 413, Message: "XMind archive entry exceeds compression ratio limit."}
		}
		if totalUncompressed > uint64(MaxTotalUncompressedBytes)-ef.UncompressedSize64 {
			return nil, &Error{Code: "XMIND_LIMIT_EXCEEDED", Status: 413, Message: "XMind archive exceeds total uncompressed size limit."}
		}
		totalUncompressed += ef.UncompressedSize64

		lower := strings.ToLower(strings.TrimPrefix(strings.ReplaceAll(ef.Name, `\`, "/"), "./"))
		switch lower {
		case "content.json":
			contentFile = ef
		case "metadata.json":
			metaFile = ef
		case "content.xml":
			hasContentXML = true
		}
	}

	if contentFile == nil {
		if hasContentXML {
			return nil, &Error{
				Code:    "XMIND_LEGACY_XML",
				Status:  415,
				Message: "Legacy XMind 8 XML format is not supported in Phase 1 (planned read-only in Phase 3 per D-0997).",
			}
		}
		return nil, &Error{Code: "XMIND_INVALID_FORMAT", Status: 400, Message: "XMind archive does not contain content.json."}
	}

	rawJSON, err := readBoundedEntry(contentFile, MaxJSONBytes)
	if err != nil {
		return nil, err
	}
	if !utf8.Valid(rawJSON) {
		return nil, &Error{Code: "XMIND_INVALID_FORMAT", Status: 400, Message: "content.json is not valid UTF-8."}
	}

	var rawSheets []rawSheet
	if err := json.Unmarshal(rawJSON, &rawSheets); err != nil {
		return nil, &Error{Code: "XMIND_INVALID_FORMAT", Status: 400, Message: "content.json is not a valid XMind sheet array."}
	}
	if len(rawSheets) == 0 {
		return nil, &Error{Code: "XMIND_INVALID_FORMAT", Status: 400, Message: "XMind workbook contains no sheets."}
	}
	if len(rawSheets) > MaxSheets {
		return nil, &Error{Code: "XMIND_LIMIT_EXCEEDED", Status: 413, Message: fmt.Sprintf("XMind workbook exceeds %d sheets limit.", MaxSheets)}
	}

	nb := &normalizer{warnings: map[string]bool{}}
	wb := &Workbook{
		Format: "xmind-json",
		Sheets: make([]Sheet, 0, len(rawSheets)),
	}
	if metaFile != nil {
		if metaRaw, mErr := readBoundedEntry(metaFile, MaxMetadataBytes); mErr == nil {
			wb.Creator = parseCreator(metaRaw)
		}
	}

	for i, rs := range rawSheets {
		sheetID := cleanString(rs.ID, 128)
		if sheetID == "" {
			sheetID = fmt.Sprintf("sheet-%d", i+1)
		}
		title := nb.cleanTrunc("title", rs.Title, MaxTitleRunes)
		if title == "" {
			title = fmt.Sprintf("Sheet %d", i+1)
		}
		root, err := nb.normalizeTopic(rs.RootTopic, 0, fmt.Sprintf("%s-root", sheetID))
		if err != nil {
			return nil, err
		}
		sh := Sheet{
			ID:        sheetID,
			Title:     title,
			ThemeID:   cleanString(rs.ThemeID, 128),
			RootTopic: root,
		}
		if rs.RootTopic.Children != nil && len(rs.RootTopic.Children.Detached) > 0 {
			nb.warnings["floating_topics_summarized"] = true
			for j, ft := range rs.RootTopic.Children.Detached {
				if j >= 256 {
					nb.truncated = true
					break
				}
				normFT, err := nb.normalizeTopic(ft, 1, fmt.Sprintf("%s-float-%d", sheetID, j+1))
				if err != nil {
					return nil, err
				}
				sh.FloatingTopics = append(sh.FloatingTopics, normFT)
			}
		}
		for _, rr := range rs.Relationships {
			end1 := cleanString(rr.End1ID, 128)
			end2 := cleanString(rr.End2ID, 128)
			if end1 == "" || end2 == "" {
				continue
			}
			sh.Relationships = append(sh.Relationships, Relationship{
				ID:    cleanString(rr.ID, 128),
				Title: nb.cleanTrunc("title", rr.Title, MaxTitleRunes),
				End1:  end1,
				End2:  end2,
			})
			nb.relationships++
		}
		if len(sh.Relationships) > 0 {
			nb.warnings["relationships_summarized"] = true
		}
		wb.Sheets = append(wb.Sheets, sh)
	}
	wb.Warnings = nb.warningList()
	wb.Stats = Stats{
		Sheets:        len(wb.Sheets),
		Topics:        nb.topics,
		MaxDepth:      nb.maxDepth,
		Relationships: nb.relationships,
		Truncated:     nb.truncated,
	}
	return wb, nil
}

func readBoundedEntry(ef *zip.File, limit int64) ([]byte, error) {
	rc, err := ef.Open()
	if err != nil {
		return nil, &Error{Code: "XMIND_INVALID_ARCHIVE", Status: 400, Message: "Could not read entry from XMind archive."}
	}
	defer rc.Close()
	data, err := io.ReadAll(io.LimitReader(rc, limit+1))
	if err != nil {
		return nil, &Error{Code: "XMIND_INVALID_ARCHIVE", Status: 400, Message: "Failed while decompressing XMind archive entry."}
	}
	if int64(len(data)) > limit {
		return nil, &Error{Code: "XMIND_LIMIT_EXCEEDED", Status: 413, Message: "XMind entry exceeds maximum allowed decompressed size."}
	}
	if ef.CompressedSize64 >= uint64(MinCompressedForRatio) && uint64(len(data)) > ef.CompressedSize64*uint64(MaxCompressionRatio) {
		return nil, &Error{Code: "XMIND_LIMIT_EXCEEDED", Status: 413, Message: "XMind entry exceeds compression ratio limit."}
	}
	return data, nil
}

type rawSheet struct {
	ID            string            `json:"id"`
	Title         string            `json:"title"`
	ThemeID       string            `json:"theme"`
	RootTopic     rawTopic          `json:"rootTopic"`
	Relationships []rawRelationship `json:"relationships"`
}

func (rs *rawSheet) UnmarshalJSON(data []byte) error {
	type alias struct {
		ID            string            `json:"id"`
		Title         string            `json:"title"`
		Theme         json.RawMessage   `json:"theme"`
		RootTopic     rawTopic          `json:"rootTopic"`
		Relationships []rawRelationship `json:"relationships"`
	}
	var a alias
	if err := json.Unmarshal(data, &a); err != nil {
		return err
	}
	rs.ID = a.ID
	rs.Title = a.Title
	rs.RootTopic = a.RootTopic
	rs.Relationships = a.Relationships
	if len(a.Theme) > 0 {
		var s string
		if json.Unmarshal(a.Theme, &s) == nil {
			rs.ThemeID = s
		} else {
			var obj struct {
				ID string `json:"id"`
			}
			if json.Unmarshal(a.Theme, &obj) == nil {
				rs.ThemeID = obj.ID
			}
		}
	}
	return nil
}

type rawTopic struct {
	ID         string            `json:"id"`
	Title      string            `json:"title"`
	Href       string            `json:"href"`
	Branch     string            `json:"branch"`
	Labels     []string          `json:"labels"`
	Markers    []rawMarker       `json:"markers"`
	Notes      *rawNotes         `json:"notes"`
	Image      json.RawMessage   `json:"image"`
	Summaries  []json.RawMessage `json:"summaries"`
	Boundaries []json.RawMessage `json:"boundaries"`
	Children   *rawChildren      `json:"children"`
}

type rawChildren struct {
	Attached []rawTopic `json:"attached"`
	Detached []rawTopic `json:"detached"`
}

type rawMarker struct {
	MarkerID string `json:"markerId"`
}

type rawNotes struct {
	Plain *struct {
		Content string `json:"content"`
	} `json:"plain"`
}

type rawRelationship struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	End1ID string `json:"end1Id"`
	End2ID string `json:"end2Id"`
}

type normalizer struct {
	topics        int
	maxDepth      int
	relationships int
	truncated     bool
	warnings      map[string]bool
}

func (n *normalizer) cleanTrunc(kind, s string, maxRunes int) string {
	s = strings.TrimSpace(s)
	if !utf8.ValidString(s) {
		s = strings.ToValidUTF8(s, "")
	}
	if utf8.RuneCountInString(s) > maxRunes {
		r := []rune(s)
		s = string(r[:maxRunes])
		n.truncated = true
		n.warnings[kind+"_truncated"] = true
	}
	return s
}

func (n *normalizer) normalizeTopic(rt rawTopic, depth int, fallbackID string) (Topic, error) {
	if depth > MaxDepth {
		return Topic{}, &Error{Code: "XMIND_LIMIT_EXCEEDED", Status: 413, Message: fmt.Sprintf("XMind topic tree exceeds max depth %d.", MaxDepth)}
	}
	n.topics++
	if n.topics > MaxTopics {
		return Topic{}, &Error{Code: "XMIND_LIMIT_EXCEEDED", Status: 413, Message: fmt.Sprintf("XMind workbook exceeds max topic count %d.", MaxTopics)}
	}
	if depth > n.maxDepth {
		n.maxDepth = depth
	}
	id := cleanString(rt.ID, 128)
	if id == "" {
		id = fallbackID
	}
	t := Topic{
		ID:            id,
		Title:         n.cleanTrunc("title", rt.Title, MaxTitleRunes),
		Href:          safeHTTPURL(rt.Href),
		Folded:        strings.EqualFold(strings.TrimSpace(rt.Branch), "folded"),
		SummaryCount:  len(rt.Summaries),
		BoundaryCount: len(rt.Boundaries),
		HasImage:      len(rt.Image) > 0 && string(rt.Image) != "null",
	}
	if t.SummaryCount > 0 {
		n.warnings["summaries_summarized"] = true
	}
	if t.BoundaryCount > 0 {
		n.warnings["boundaries_summarized"] = true
	}
	if t.HasImage {
		n.warnings["images_omitted_phase1"] = true
	}
	if rt.Notes != nil && rt.Notes.Plain != nil {
		t.Notes = n.cleanTrunc("notes", rt.Notes.Plain.Content, MaxNoteRunes)
	}
	for i, lbl := range rt.Labels {
		if i >= MaxLabelsPerTopic {
			n.truncated = true
			n.warnings["labels_truncated"] = true
			break
		}
		if c := cleanString(lbl, 128); c != "" {
			t.Labels = append(t.Labels, c)
		}
	}
	for i, mk := range rt.Markers {
		if i >= MaxMarkersPerNode {
			n.truncated = true
			break
		}
		if c := cleanString(mk.MarkerID, 96); c != "" {
			t.Markers = append(t.Markers, c)
		}
	}
	if rt.Children != nil && len(rt.Children.Attached) > 0 {
		t.Children = make([]Topic, 0, len(rt.Children.Attached))
		for i, ch := range rt.Children.Attached {
			normChild, err := n.normalizeTopic(ch, depth+1, fmt.Sprintf("%s-%d", id, i+1))
			if err != nil {
				return Topic{}, err
			}
			t.Children = append(t.Children, normChild)
		}
	}
	return t, nil
}

func (n *normalizer) warningList() []string {
	if len(n.warnings) == 0 {
		return nil
	}
	order := []string{
		"floating_topics_summarized",
		"relationships_summarized",
		"summaries_summarized",
		"boundaries_summarized",
		"images_omitted_phase1",
		"title_truncated",
		"notes_truncated",
		"labels_truncated",
	}
	out := make([]string, 0, len(n.warnings))
	for _, k := range order {
		if n.warnings[k] {
			out = append(out, k)
		}
	}
	return out
}

func cleanString(s string, maxRunes int) string {
	s = strings.TrimSpace(s)
	if !utf8.ValidString(s) {
		s = strings.ToValidUTF8(s, "")
	}
	if utf8.RuneCountInString(s) > maxRunes {
		r := []rune(s)
		return string(r[:maxRunes])
	}
	return s
}

func safeHTTPURL(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" || len(s) > 2048 {
		return ""
	}
	u, err := url.Parse(s)
	if err != nil {
		return ""
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return ""
	}
	if u.Host == "" {
		return ""
	}
	return u.String()
}

func parseCreator(metaRaw []byte) string {
	var meta struct {
		Creator struct {
			Name    string `json:"name"`
			Version string `json:"version"`
		} `json:"creator"`
	}
	if err := json.Unmarshal(metaRaw, &meta); err != nil {
		return ""
	}
	name := cleanString(meta.Creator.Name, 80)
	ver := cleanString(meta.Creator.Version, 40)
	if name == "" {
		return ""
	}
	if ver == "" {
		return name
	}
	return name + " " + ver
}
