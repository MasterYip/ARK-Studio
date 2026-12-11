// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Package gitgraph discovers the current project's Git repositories and
// reads their graph, read-only.
//
// Discovery reads the project's setup layers (internal/resources) for
// registered repositories and task spaces whose location is a local path.
// A registered path may be a main checkout, a linked worktree or another
// checkout on this machine; it is resolved to its Git top level.  Candidates
// are de-duplicated by resolved absolute path.
//
// Inspection runs only read commands: rev-parse, symbolic-ref,
// for-each-ref and log.  It never writes, checks out, runs a
// hook or changes a repository.  A bad or non-Git path answers ok=false for
// that repository and does not fail the others.
package gitgraph

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pyurl"
	"arkstudio/go/internal/nodehist"
	"arkstudio/go/internal/platform/clock"
	"arkstudio/go/internal/platform/procx"
	"arkstudio/go/internal/platform/textfile"
	"arkstudio/go/internal/resources"
	"arkstudio/go/internal/setup"
)

const (
	// DefaultLimit is the number of commits a caller gets without ?limit.
	DefaultLimit = 100
	// MinLimit / MaxLimit bound ?limit.
	MinLimit = 50
	MaxLimit = 500
	// maxRepos keeps one project's answer bounded even with many layers.
	maxRepos = 100
	gitWait  = 20 * time.Second
)

// Candidate is one repository to inspect.  Kind is "repository" or
// "task_space"; Sources lists every registration that resolved to the same
// path.
type Candidate struct {
	Name    string
	Path    string
	Root    string
	Kind    string
	Sources []string
}

// Discover returns the project's registered repositories and task spaces,
// de-duplicated by resolved absolute path.
func Discover(projectPath string) ([]Candidate, error) {
	registered, err := registered(projectPath)
	if err != nil {
		return nil, err
	}
	out := make([]Candidate, 0, len(registered))
	for _, c := range registered {
		if c.Path == "" {
			continue
		}
		if top := gitOut([]string{"rev-parse", "--show-toplevel"}, c.Path); top != "" {
			c.Path = canonical(top)
			if c.Root == "" {
				c.Root = c.Path
			}
		}
		out = append(out, c)
	}
	return dedupe(out), nil
}

// Build is the endpoint payload: every repository, with commits limited to
// limit (50-500).  A repository that cannot be read is reported in place.
func Build(projectPath string, limit int) (*pyjson.Object, error) {
	if limit < MinLimit {
		limit = MinLimit
	}
	if limit > MaxLimit {
		limit = MaxLimit
	}
	candidates, err := Discover(projectPath)
	if err != nil {
		return nil, err
	}
	if len(candidates) > maxRepos {
		candidates = candidates[:maxRepos]
	}
	repos := make([]any, 0, len(candidates))
	for _, c := range candidates {
		repos = append(repos, inspect(c, limit))
	}
	return pyjson.NewObject("generated_at", clock.UTCNow(), "limit", int64(limit), "repos", repos), nil
}

// registered reads setup/project.json and the user layers.  It returns only
// resources of kind repository or task_space with a local path location.
type layer struct {
	name  string
	owner string
	rec   *pyjson.Object
}

func registered(projectPath string) ([]Candidate, error) {
	data, err := resources.ReadLayers(projectPath)
	if err != nil {
		return nil, err
	}
	project, _ := data.Value("project").(*pyjson.Object)
	if project == nil {
		project = pyjson.NewObject()
	}
	layers := []layer{{"project", "", project}}
	if users, ok := data.Value("users").([]any); ok {
		for _, item := range users {
			rec, ok := item.(*pyjson.Object)
			if !ok {
				continue
			}
			layers = append(layers, layer{str(rec.Value("layer")), str(rec.Value("owner")), rec})
		}
	}
	var out []Candidate
	for _, l := range layers {
		meta := map[string]Candidate{}
		profile, _ := l.rec.Value("profile").(*pyjson.Object)
		if profile == nil {
			continue
		}
		for _, item := range list(profile.Value("resources")) {
			res, ok := item.(*pyjson.Object)
			if !ok {
				continue
			}
			kind := strings.TrimSpace(str(res.Value("kind")))
			if kind != "repository" && kind != "task_space" {
				continue
			}
			id := strings.TrimSpace(str(res.Value("id")))
			if id == "" {
				continue
			}
			name := strings.TrimSpace(str(res.Value("name")))
			if name == "" {
				name = id
			}
			meta[resourceKey(l, id)] = Candidate{Name: name, Kind: kind, Sources: []string{kind}}
		}
		for _, item := range list(l.rec.Value("locations")) {
			loc, ok := item.(*pyjson.Object)
			if !ok {
				continue
			}
			c, ok := meta[str(loc.Value("resource"))]
			if !ok {
				continue
			}
			path := strings.TrimSpace(str(loc.Value("path_or_ref")))
			if path == "" || !setup.IsLocalPath(path) {
				continue
			}
			c.Path = canonical(setup.ExpandPath(path))
			if c.Name == "" {
				c.Name = baseName(c.Path)
			}
			out = append(out, c)
		}
	}
	return out, nil
}

func resourceKey(l layer, id string) string {
	if l.name == "project" {
		return "project/" + id
	}
	return "u:" + l.owner + "/" + id
}

// dedupe keeps one entry per resolved path.  Repository registrations keep
// their name over task spaces; sources are merged so the UI can say where a
// path came from.
func dedupe(items []Candidate) []Candidate {
	rank := func(kind string) int {
		switch kind {
		case "repository":
			return 0
		case "task_space":
			return 1
		default:
			return 2
		}
	}
	sort.SliceStable(items, func(i, j int) bool {
		ri, rj := rank(items[i].Kind), rank(items[j].Kind)
		if ri != rj {
			return ri < rj
		}
		if items[i].Name != items[j].Name {
			return items[i].Name < items[j].Name
		}
		return items[i].Path < items[j].Path
	})
	out := make([]Candidate, 0, len(items))
	at := map[string]int{}
	for _, c := range items {
		path := canonical(c.Path)
		if path == "" {
			continue
		}
		c.Path = path
		if c.Root != "" {
			c.Root = canonical(c.Root)
		} else {
			c.Root = path
		}
		key := path
		if runtime.GOOS == "windows" {
			key = strings.ToLower(key) // Windows paths are case-insensitive
		}
		if i, ok := at[key]; ok {
			out[i].Sources = addSources(out[i].Sources, c.Sources...)
			continue
		}
		at[key] = len(out)
		out = append(out, c)
	}
	return out
}

func addSources(current []string, extra ...string) []string {
	has := map[string]bool{}
	for _, s := range current {
		has[s] = true
	}
	for _, s := range extra {
		if s != "" && !has[s] {
			has[s] = true
			current = append(current, s)
		}
	}
	return current
}

// inspect reads one repository.  It never fails the whole response.
func inspect(c Candidate, limit int) *pyjson.Object {
	fail := func(message string) *pyjson.Object {
		return pyjson.NewObject(
			"name", c.Name, "path", c.Path, "root", c.Root, "kind", c.Kind,
			"sources", stringsList(c.Sources),
			"ok", false, "error", message,
			"branch", "", "detached", false, "head", "",
			"branches", []any{}, "commits", []any{},
		)
	}
	top := gitOut([]string{"rev-parse", "--show-toplevel"}, c.Path)
	if top == "" {
		return fail("not a Git repository")
	}
	root := canonical(top)
	branch := gitOut([]string{"symbolic-ref", "--short", "-q", "HEAD"}, c.Path)
	detached := branch == ""
	head := gitOut([]string{"rev-parse", "HEAD"}, c.Path)

	branches := []any{}
	branchTips := map[string][]any{}
	for _, line := range gitLines([]string{"for-each-ref", "refs/heads", "--format=%(refname:short)%09%(objectname)"}, c.Path) {
		parts := strings.SplitN(line, "\t", 2)
		if len(parts) != 2 || parts[0] == "" {
			continue
		}
		name, tip := parts[0], parts[1]
		isCurrent := name == branch
		branches = append(branches, pyjson.NewObject("name", name, "tip", tip, "short", shortHash(tip), "current", isCurrent))
		branchTips[tip] = append(branchTips[tip], pyjson.NewObject("name", name, "kind", "branch"))
	}

	tags := []any{}
	tagTips := map[string][]any{}
	for _, line := range gitLines([]string{"for-each-ref", "refs/tags", "--format=%(refname:short)%09%(objectname)%09%(*objectname)"}, c.Path) {
		parts := strings.Split(line, "\t")
		if len(parts) < 2 || parts[0] == "" {
			continue
		}
		tip := parts[1]
		if len(parts) > 2 && parts[2] != "" {
			tip = parts[2] // annotated tag: the commit it points to
		}
		tags = append(tags, pyjson.NewObject("name", parts[0], "tip", tip, "short", shortHash(tip)))
		tagTips[tip] = append(tagTips[tip], pyjson.NewObject("name", parts[0], "kind", "tag"))
	}

	commits := []any{}
	logArgs := []string{
		"log", "--branches", "--tags", "HEAD", "-n", fmt.Sprintf("%d", limit),
		"--pretty=format:%H%x1f%P%x1f%an%x1f%ae%x1f%aI%x1f%s%x1e",
	}
	for _, record := range strings.Split(gitOutRaw(logArgs, c.Path), "\x1e") {
		record = strings.Trim(record, "\r\n")
		if record == "" {
			continue
		}
		fields := strings.SplitN(record, "\x1f", 6)
		if len(fields) < 6 || fields[0] == "" {
			continue
		}
		hash := fields[0]
		parents := []any{}
		for _, parent := range strings.Fields(fields[1]) {
			parents = append(parents, parent)
		}
		refs := []any{}
		refs = append(refs, branchTips[hash]...)
		refs = append(refs, tagTips[hash]...)
		commits = append(commits, pyjson.NewObject(
			"hash", hash, "short", shortHash(hash), "parents", parents,
			"author", fields[2], "author_email", fields[3], "date", fields[4],
			"subject", fields[5], "refs", refs,
		))
	}

	return pyjson.NewObject(
		"name", c.Name, "path", c.Path, "root", root, "kind", c.Kind,
		"sources", stringsList(c.Sources),
		"ok", true, "error", "",
		"branch", branch, "detached", detached, "head", head,
		"branches", branches, "tags", tags, "commits", commits,
	)
}

func stringsList(items []string) []any {
	out := make([]any, 0, len(items))
	for _, item := range items {
		out = append(out, item)
	}
	return out
}

func shortHash(hash string) string {
	if len(hash) > 12 {
		return hash[:12]
	}
	return hash
}

func baseName(path string) string {
	name := filepath.Base(filepath.Clean(path))
	if name == "." || name == string(filepath.Separator) {
		return path
	}
	return name
}

// canonical is the resolved absolute path used to de-duplicate candidates.
// Symlinks are resolved when the path exists; an absent path still gets an
// absolute, cleaned form so it can be reported per repository.
func canonical(path string) string {
	if path == "" {
		return ""
	}
	p := filepath.Clean(setup.ExpandPath(path))
	if abs, err := filepath.Abs(p); err == nil {
		p = abs
	}
	if resolved, err := filepath.EvalSymlinks(p); err == nil {
		p = resolved
	}
	return p
}

func list(v any) []any {
	if l, ok := v.([]any); ok {
		return l
	}
	return nil
}

func str(v any) string { return pyjson.Str(v) }

// ---------------------------------------------------------------- git

type gitResult struct {
	code           int
	stdout, stderr string
}

// runGit runs one short read-only git command.  Every call shares the
// server-wide git process pool (nodehist.Slots), like internal/worktrees.
func runGit(args []string, cwd string) gitResult {
	if cwd == "" {
		return gitResult{127, "", "no working directory"}
	}
	path, err := exec.LookPath("git")
	if err != nil {
		return gitResult{127, "", "git not found"}
	}
	nodehist.Slots <- struct{}{}
	defer func() { <-nodehist.Slots }()
	ctx, cancel := context.WithTimeout(context.Background(), gitWait)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Dir = cwd
	procx.HideWindow(cmd)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err = cmd.Run()
	if ctx.Err() != nil {
		return gitResult{124, "", "git timed out"}
	}
	if err != nil {
		var ee *exec.ExitError
		if !errors.As(err, &ee) {
			return gitResult{127, "", err.Error()}
		}
		return gitResult{ee.ExitCode(), decode(stdout.Bytes()), decode(stderr.Bytes())}
	}
	return gitResult{0, decode(stdout.Bytes()), decode(stderr.Bytes())}
}

func decode(raw []byte) string {
	out := string(raw)
	if !utf8.Valid(raw) {
		out = pyurl.DecodeReplace(raw)
	}
	return textfile.Universal(out)
}

func gitOut(args []string, cwd string) string {
	r := runGit(args, cwd)
	if r.code != 0 {
		return ""
	}
	return strings.TrimSpace(r.stdout)
}

func gitOutRaw(args []string, cwd string) string {
	r := runGit(args, cwd)
	if r.code != 0 {
		return ""
	}
	return r.stdout
}

func gitLines(args []string, cwd string) []string {
	out := gitOutRaw(args, cwd)
	if out == "" {
		return nil
	}
	lines := strings.Split(strings.ReplaceAll(out, "\r\n", "\n"), "\n")
	trimmed := lines[:0]
	for _, line := range lines {
		if line = strings.TrimSpace(line); line != "" {
			trimmed = append(trimmed, line)
		}
	}
	return trimmed
}
