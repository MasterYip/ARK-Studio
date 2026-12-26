// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Read-only commit detail inspection for Git Graph (T-1010): returns full
// commit message body, committer metadata, parents and NUL-parsed file change
// list with +/- line stats for a registered local repository.
package gitgraph

import (
	"errors"
	"regexp"
	"strconv"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/platform/pathx"
)

const maxCommitDetailFiles = 500

var commitHashRe = regexp.MustCompile(`^[0-9a-fA-F]{7,40}$`)

// CommitError carries an HTTP status code for invalid or disallowed queries.
type CommitError struct {
	Status  int
	Message string
}

func (e CommitError) Error() string { return e.Message }

type numstatEntry struct {
	path      string
	oldPath   string
	additions int
	deletions int
	binary    bool
}

type statusEntry struct {
	path    string
	oldPath string
	status  string
}

// CommitDetail reads full metadata and changed file stats for one commit inside
// a registered local repository of projectPath.  Paths not registered in the
// project's setup layers are refused (403/404) so this endpoint can never probe
// arbitrary host directories.
func CommitDetail(projectPath, repoPath, hash string) (*pyjson.Object, error) {
	hash = strings.TrimSpace(hash)
	if !commitHashRe.MatchString(hash) {
		return nil, CommitError{Status: 400, Message: "invalid commit hash"}
	}
	repoPath = strings.TrimSpace(repoPath)
	if repoPath == "" {
		return nil, CommitError{Status: 400, Message: "missing repository path"}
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

	showArgs := []string{
		"show", "--no-patch",
		"--pretty=format:%H%x1f%P%x1f%an%x1f%ae%x1f%aI%x1f%cn%x1f%ce%x1f%cI%x1f%s%x1f%b",
		hash, "--",
	}
	res := runGit(showArgs, matched.Path)
	if res.code != 0 || strings.TrimSpace(res.stdout) == "" {
		return nil, CommitError{Status: 404, Message: "commit not found"}
	}
	fields := strings.SplitN(res.stdout, "\x1f", 10)
	if len(fields) < 10 || strings.TrimSpace(fields[0]) == "" {
		return nil, errors.New("unexpected git show output")
	}
	fullHash := strings.TrimSpace(fields[0])
	parents := []any{}
	for _, p := range strings.Fields(fields[1]) {
		parents = append(parents, p)
	}
	body := strings.TrimRight(fields[9], "\r\n")

	// Read structured NUL-delimited file status + +/- numstat.
	// -m --first-parent ensures merge commits still report their effective file changes cleanly.
	numRes := runGit([]string{"diff-tree", "--root", "--no-commit-id", "-r", "-m", "--first-parent", "-z", "--numstat", "-M", fullHash}, matched.Path)
	stRes := runGit([]string{"diff-tree", "--root", "--no-commit-id", "-r", "-m", "--first-parent", "-z", "--name-status", "-M", fullHash}, matched.Path)

	numEntries := parseNumstatZ(numRes.stdout)
	statusEntries := parseNameStatusZ(stRes.stdout)
	statusByPath := make(map[string]statusEntry, len(statusEntries))
	for _, se := range statusEntries {
		statusByPath[se.path] = se
	}

	files := make([]any, 0, len(numEntries))
	totalAdd, totalDel := 0, 0
	truncated := false
	for idx, ne := range numEntries {
		totalAdd += ne.additions
		totalDel += ne.deletions
		if idx >= maxCommitDetailFiles {
			truncated = true
			continue
		}
		st := "M"
		oldPath := ne.oldPath
		if se, ok := statusByPath[ne.path]; ok {
			st = se.status
			if oldPath == "" {
				oldPath = se.oldPath
			}
		}
		files = append(files, pyjson.NewObject(
			"path", ne.path,
			"old_path", oldPath,
			"status", st,
			"additions", int64(ne.additions),
			"deletions", int64(ne.deletions),
			"binary", ne.binary,
		))
	}

	return pyjson.NewObject(
		"repo_path", matched.Path,
		"hash", fullHash,
		"short", shortHash(fullHash),
		"parents", parents,
		"author", fields[2],
		"author_email", fields[3],
		"date", fields[4],
		"committer", fields[5],
		"committer_email", fields[6],
		"committer_date", fields[7],
		"subject", fields[8],
		"body", body,
		"stats", pyjson.NewObject(
			"files", int64(len(numEntries)),
			"additions", int64(totalAdd),
			"deletions", int64(totalDel),
			"truncated", truncated,
		),
		"files", files,
	), nil
}

// parseNumstatZ parses `git diff-tree -z --numstat -M` output.
// Normal entry: "<add>\t<del>\t<path>\0"
// Rename entry: "<add>\t<del>\t\0<old_path>\0<new_path>\0"
func parseNumstatZ(raw string) []numstatEntry {
	if raw == "" {
		return nil
	}
	tokens := strings.Split(raw, "\x00")
	var out []numstatEntry
	for i := 0; i < len(tokens); i++ {
		tok := strings.TrimPrefix(tokens[i], "\n")
		if tok == "" {
			continue
		}
		parts := strings.SplitN(tok, "\t", 3)
		if len(parts) < 3 {
			continue
		}
		binary := parts[0] == "-" || parts[1] == "-"
		add, _ := strconv.Atoi(parts[0])
		del, _ := strconv.Atoi(parts[1])
		path := parts[2]
		oldPath := ""
		if path == "" && i+2 < len(tokens) {
			oldPath = tokens[i+1]
			path = tokens[i+2]
			i += 2
		}
		if path == "" {
			continue
		}
		out = append(out, numstatEntry{
			path:      path,
			oldPath:   oldPath,
			additions: add,
			deletions: del,
			binary:    binary,
		})
	}
	return out
}

// parseNameStatusZ parses `git diff-tree -z --name-status -M` output.
// Normal entry: "<status>\0<path>\0"
// Rename/copy:  "R100\0<old_path>\0<new_path>\0"
func parseNameStatusZ(raw string) []statusEntry {
	if raw == "" {
		return nil
	}
	tokens := strings.Split(raw, "\x00")
	var out []statusEntry
	for i := 0; i < len(tokens); i++ {
		code := strings.TrimSpace(tokens[i])
		if code == "" {
			continue
		}
		letter := code[:1]
		if (letter == "R" || letter == "C") && i+2 < len(tokens) {
			out = append(out, statusEntry{
				status:  letter,
				oldPath: tokens[i+1],
				path:    tokens[i+2],
			})
			i += 2
		} else if i+1 < len(tokens) {
			out = append(out, statusEntry{
				status: letter,
				path:   tokens[i+1],
			})
			i++
		}
	}
	return out
}
