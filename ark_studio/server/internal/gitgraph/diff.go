// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Read-only commit file diff inspection for Git Graph (T-1018): validates
// commit hash, registered local repository whitelist, and relative file paths,
// then runs read-only `git diff-tree` and parses unified diff hunks into
// structured JSON for the Unified / Split Diff Viewer.
package gitgraph

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/nodehist"
	"arkstudio/go/internal/platform/pathx"
	"arkstudio/go/internal/platform/procx"
)

const (
	maxDiffRawBytes = 256 * 1024
	maxDiffLines    = 4000
)

var hunkHeaderRe = regexp.MustCompile(`^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@(.*)$`)

type diffLine struct {
	kind    string
	oldLine *int64
	newLine *int64
	text    string
}

type diffHunk struct {
	header   string
	oldStart int64
	oldCount int64
	newStart int64
	newCount int64
	lines    []diffLine
}

type parsedFileDiff struct {
	path      string
	oldPath   string
	status    string
	binary    bool
	truncated bool
	additions int64
	deletions int64
	hunks     []diffHunk
}

// CommitFileDiff returns the structured unified diff for a single changed file
// in one commit inside a registered local repository of projectPath.
func CommitFileDiff(projectPath, repoPath, hash, filePath, oldPath string) (*pyjson.Object, error) {
	hash = strings.TrimSpace(hash)
	if !commitHashRe.MatchString(hash) {
		return nil, CommitError{Status: 400, Message: "invalid commit hash"}
	}
	repoPath = strings.TrimSpace(repoPath)
	if repoPath == "" {
		return nil, CommitError{Status: 400, Message: "missing repository path"}
	}
	cleanFile, err := validateDiffPath(filePath, true)
	if err != nil {
		return nil, err
	}
	cleanOld, err := validateDiffPath(oldPath, false)
	if err != nil {
		return nil, err
	}

	candidates, err := Discover(projectPath)
	if err != nil {
		return nil, err
	}
	var matched *Candidate
	canonReq := canonical(repoPath)
	for i := range candidates {
		c := &candidates[i]
		if !c.IsLocal {
			continue
		}
		if pathx.SamePath(c.Path, canonReq) || pathx.SamePath(c.Root, canonReq) {
			matched = c
			break
		}
	}
	if matched == nil {
		return nil, CommitError{Status: 404, Message: "repository not found on this host"}
	}

	revRes := runGit([]string{"rev-parse", "--verify", "--quiet", hash + "^{commit}"}, matched.Path)
	if revRes.code != 0 || strings.TrimSpace(revRes.stdout) == "" {
		return nil, CommitError{Status: 404, Message: "commit not found"}
	}
	fullHash := strings.TrimSpace(revRes.stdout)

	args := []string{
		"diff-tree", "--root", "--no-commit-id", "-r", "-m", "--first-parent",
		"-p", "-M", "-U3", "--no-color", "--no-ext-diff", fullHash, "--",
	}
	if cleanOld != "" && cleanOld != cleanFile {
		args = append(args, cleanOld, cleanFile)
	} else {
		args = append(args, cleanFile)
	}

	rawDiff, rawTruncated, exitCode, errMsg := runGitDiffBounded(args, matched.Path, maxDiffRawBytes)
	if exitCode != 0 && !rawTruncated {
		if errMsg == "" {
			errMsg = "failed to compute file diff"
		}
		return nil, errors.New(errMsg)
	}

	parsed := parseUnifiedDiff(rawDiff, cleanFile, cleanOld, rawTruncated)
	hunksOut := make([]any, 0, len(parsed.hunks))
	for _, h := range parsed.hunks {
		linesOut := make([]any, 0, len(h.lines))
		for _, l := range h.lines {
			var oldVal, newVal any
			if l.oldLine != nil {
				oldVal = *l.oldLine
			}
			if l.newLine != nil {
				newVal = *l.newLine
			}
			linesOut = append(linesOut, pyjson.NewObject(
				"type", l.kind,
				"old_line", oldVal,
				"new_line", newVal,
				"text", l.text,
			))
		}
		hunksOut = append(hunksOut, pyjson.NewObject(
			"header", h.header,
			"old_start", h.oldStart,
			"old_count", h.oldCount,
			"new_start", h.newStart,
			"new_count", h.newCount,
			"lines", linesOut,
		))
	}

	return pyjson.NewObject(
		"repo_path", matched.Path,
		"hash", fullHash,
		"short", shortHash(fullHash),
		"path", parsed.path,
		"old_path", parsed.oldPath,
		"status", parsed.status,
		"binary", parsed.binary,
		"truncated", parsed.truncated,
		"additions", parsed.additions,
		"deletions", parsed.deletions,
		"hunks", hunksOut,
	), nil
}

// validateDiffPath rejects empty (when required), NUL/newline characters,
// flag-injection prefixes (`-`), absolute paths, drive prefixes, and `..`
// traversal segments.
func validateDiffPath(raw string, required bool) (string, error) {
	if raw == "" || strings.TrimSpace(raw) == "" {
		if required {
			return "", CommitError{Status: 400, Message: "missing file path"}
		}
		return "", nil
	}
	if strings.ContainsAny(raw, "\x00\r\n") {
		return "", CommitError{Status: 400, Message: "invalid file path"}
	}
	if strings.HasPrefix(raw, "-") {
		return "", CommitError{Status: 400, Message: "invalid file path"}
	}
	if strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, "\\") || filepath.IsAbs(raw) {
		return "", CommitError{Status: 400, Message: "absolute file path not allowed"}
	}
	if len(raw) >= 2 && raw[1] == ':' && ((raw[0] >= 'a' && raw[0] <= 'z') || (raw[0] >= 'A' && raw[0] <= 'Z')) {
		return "", CommitError{Status: 400, Message: "absolute file path not allowed"}
	}
	norm := strings.ReplaceAll(raw, "\\", "/")
	for _, seg := range strings.Split(norm, "/") {
		if seg == ".." {
			return "", CommitError{Status: 400, Message: "path traversal not allowed"}
		}
	}
	cleaned := filepath.ToSlash(filepath.Clean(norm))
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.HasPrefix(cleaned, "/") {
		return "", CommitError{Status: 400, Message: "invalid file path"}
	}
	return norm, nil
}

// runGitDiffBounded runs a read-only git diff command capped at maxBytes.
// When git exceeds maxBytes, partial buffered stdout is returned with truncated=true.
func runGitDiffBounded(args []string, cwd string, maxBytes int) (stdout string, truncated bool, exitCode int, errMsg string) {
	if cwd == "" {
		return "", false, 127, "no working directory"
	}
	gitBin, err := exec.LookPath("git")
	if err != nil {
		return "", false, 127, "git not found"
	}
	res, err := nodehist.RunGit(context.Background(), procx.Spec{
		Timeout:   gitWait,
		MaxOutput: maxBytes + 4096,
		Dir:       cwd,
		Name:      gitBin,
		Args:      args,
	})
	rawBytes := res.Stdout
	if errors.Is(err, procx.ErrOutputLimit) {
		truncated = true
	} else if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return "", false, 124, "git timed out"
		}
		return "", false, 127, err.Error()
	}
	if len(rawBytes) > maxBytes {
		rawBytes = rawBytes[:maxBytes]
		truncated = true
	}
	text := decode(rawBytes)
	if truncated {
		if idx := strings.LastIndex(text, "\n"); idx >= 0 {
			text = text[:idx]
		}
	}
	return text, truncated, res.ExitCode, strings.TrimSpace(decode(res.Stderr))
}

func splitDiffSections(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	lines := strings.Split(raw, "\n")
	var sections []string
	var cur []string
	for _, line := range lines {
		if strings.HasPrefix(line, "diff --git ") {
			if len(cur) > 0 {
				sections = append(sections, strings.Join(cur, "\n"))
			}
			cur = []string{line}
			continue
		}
		if len(cur) > 0 {
			cur = append(cur, line)
		}
	}
	if len(cur) > 0 {
		sections = append(sections, strings.Join(cur, "\n"))
	}
	return sections
}

func selectDiffSection(raw, targetPath string) string {
	sections := splitDiffSections(raw)
	if len(sections) == 0 {
		return ""
	}
	if len(sections) == 1 {
		return sections[0]
	}
	for _, sec := range sections {
		firstLine, _, _ := strings.Cut(sec, "\n")
		if strings.HasSuffix(firstLine, " b/"+targetPath) || strings.HasSuffix(firstLine, ` "b/`+targetPath+`"`) {
			return sec
		}
	}
	return sections[0]
}

func parseUnifiedDiff(raw, filePath, oldPath string, rawTruncated bool) parsedFileDiff {
	out := parsedFileDiff{
		path:      filePath,
		oldPath:   oldPath,
		status:    "M",
		truncated: rawTruncated,
	}
	section := selectDiffSection(raw, filePath)
	if section == "" {
		return out
	}

	lines := strings.Split(section, "\n")
	// Drop a single trailing empty element produced by final newline.
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}

	var curHunk *diffHunk
	var oldLine, newLine int64
	totalLines := 0

	flushHunk := func() {
		if curHunk != nil {
			out.hunks = append(out.hunks, *curHunk)
			curHunk = nil
		}
	}

	for _, line := range lines {
		if curHunk == nil {
			switch {
			case strings.HasPrefix(line, "new file mode "):
				out.status = "A"
			case strings.HasPrefix(line, "deleted file mode "):
				out.status = "D"
			case strings.HasPrefix(line, "rename from "):
				out.status = "R"
				out.oldPath = unquoteGitPath(strings.TrimPrefix(line, "rename from "))
			case strings.HasPrefix(line, "rename to "):
				out.status = "R"
				out.path = unquoteGitPath(strings.TrimPrefix(line, "rename to "))
			case strings.HasPrefix(line, "copy from "):
				out.status = "C"
				out.oldPath = unquoteGitPath(strings.TrimPrefix(line, "copy from "))
			case strings.HasPrefix(line, "copy to "):
				out.status = "C"
				out.path = unquoteGitPath(strings.TrimPrefix(line, "copy to "))
			case strings.HasPrefix(line, "Binary files ") && strings.HasSuffix(line, " differ"),
				line == "GIT binary patch":
				out.binary = true
				out.hunks = nil
				return out
			case strings.HasPrefix(line, "@@ "):
				if h, ok := parseHunkHeader(line); ok {
					curHunk = &h
					oldLine = h.oldStart
					newLine = h.newStart
				}
			}
			continue
		}

		if strings.HasPrefix(line, "@@ ") {
			if h, ok := parseHunkHeader(line); ok {
				flushHunk()
				curHunk = &h
				oldLine = h.oldStart
				newLine = h.newStart
				continue
			}
		}

		if totalLines >= maxDiffLines {
			out.truncated = true
			break
		}

		if strings.HasPrefix(line, "+") {
			n := newLine
			newLine++
			out.additions++
			curHunk.lines = append(curHunk.lines, diffLine{kind: "add", newLine: &n, text: line[1:]})
			totalLines++
		} else if strings.HasPrefix(line, "-") {
			o := oldLine
			oldLine++
			out.deletions++
			curHunk.lines = append(curHunk.lines, diffLine{kind: "del", oldLine: &o, text: line[1:]})
			totalLines++
		} else if strings.HasPrefix(line, " ") {
			o, n := oldLine, newLine
			oldLine++
			newLine++
			curHunk.lines = append(curHunk.lines, diffLine{kind: "context", oldLine: &o, newLine: &n, text: line[1:]})
			totalLines++
		} else if strings.HasPrefix(line, `\`) {
			curHunk.lines = append(curHunk.lines, diffLine{kind: "no_newline", text: strings.TrimSpace(strings.TrimPrefix(line, `\`))})
			totalLines++
		} else if line == "" {
			o, n := oldLine, newLine
			oldLine++
			newLine++
			curHunk.lines = append(curHunk.lines, diffLine{kind: "context", oldLine: &o, newLine: &n, text: ""})
			totalLines++
		}
	}
	flushHunk()
	return out
}

func parseHunkHeader(line string) (diffHunk, bool) {
	m := hunkHeaderRe.FindStringSubmatch(line)
	if m == nil {
		return diffHunk{}, false
	}
	oldStart, _ := strconv.ParseInt(m[1], 10, 64)
	oldCount := int64(1)
	if m[2] != "" {
		oldCount, _ = strconv.ParseInt(m[2], 10, 64)
	}
	newStart, _ := strconv.ParseInt(m[3], 10, 64)
	newCount := int64(1)
	if m[4] != "" {
		newCount, _ = strconv.ParseInt(m[4], 10, 64)
	}
	return diffHunk{
		header:   line,
		oldStart: oldStart,
		oldCount: oldCount,
		newStart: newStart,
		newCount: newCount,
	}, true
}

func unquoteGitPath(p string) string {
	p = strings.TrimSpace(p)
	if len(p) >= 2 && p[0] == '"' && p[len(p)-1] == '"' {
		if unq, err := strconv.Unquote(p); err == nil {
			return unq
		}
	}
	return p
}
