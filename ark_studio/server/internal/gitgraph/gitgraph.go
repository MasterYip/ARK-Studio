// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Package gitgraph discovers the current project's Git repositories across
// registered devices and reads local repositories strictly read-only.
//
// Discovery reads the project's setup layers (internal/resources) for
// registered repositories and task spaces, preserving resource identity and
// device metadata (host_id / host_label).  Remote device checkouts are never
// probed against the local filesystem; they are returned as structured
// device_unreachable entries sorted after reachable repositories so the UI can
// unify multi-device repositories and place unreachable items at the bottom.
//
// Inspection runs only read commands: rev-parse, symbolic-ref, for-each-ref,
// log, show and diff-tree.  It never writes, fetches, checks out or runs hooks.
package gitgraph

import (
	"context"
	"errors"
	"fmt"
	"os"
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

// Candidate is one repository checkout on a specific device.  Kind is
// "repository" or "task_space"; RepoKey groups checkouts of the same resource
// across multiple devices.
type Candidate struct {
	Name      string
	Path      string
	Root      string
	Kind      string
	Sources   []string
	Resource  string
	RepoKey   string
	HostID    string
	HostLabel string
	IsLocal   bool
}

// Discover returns the project's registered repositories and task spaces
// across local and remote hosts, de-duplicated per device/path.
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
		if c.IsLocal {
			if top := gitOut([]string{"rev-parse", "--show-toplevel"}, c.Path); top != "" {
				c.Path = canonical(top)
				if c.Root == "" {
					c.Root = c.Path
				}
			}
		}
		out = append(out, c)
	}
	return dedupe(out), nil
}

// Build returns the endpoint payload with remote refs included by default.
func Build(projectPath string, limit int) (*pyjson.Object, error) {
	return BuildWithOptions(projectPath, limit, true)
}

// BuildWithOptions builds the endpoint payload with optional remote branch refs
// (read-only from existing local refs/remotes/*; never triggers git fetch).
func BuildWithOptions(projectPath string, limit int, includeRemotes bool) (*pyjson.Object, error) {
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
	type inspected struct {
		cand Candidate
		obj  *pyjson.Object
		ok   bool
	}
	rows := make([]inspected, 0, len(candidates))
	for _, c := range candidates {
		obj := inspect(c, limit, includeRemotes)
		ok, _ := obj.Value("ok").(bool)
		rows = append(rows, inspected{cand: c, obj: obj, ok: ok})
	}
	// Reachable repositories first, unreachable/device-unreachable strictly at bottom.
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].ok != rows[j].ok {
			return rows[i].ok
		}
		ri, rj := kindRank(rows[i].cand.Kind), kindRank(rows[j].cand.Kind)
		if ri != rj {
			return ri < rj
		}
		if rows[i].cand.Name != rows[j].cand.Name {
			return rows[i].cand.Name < rows[j].cand.Name
		}
		if rows[i].cand.IsLocal != rows[j].cand.IsLocal {
			return rows[i].cand.IsLocal
		}
		if rows[i].cand.HostLabel != rows[j].cand.HostLabel {
			return rows[i].cand.HostLabel < rows[j].cand.HostLabel
		}
		return rows[i].cand.Path < rows[j].cand.Path
	})
	repos := make([]any, 0, len(rows))
	for _, row := range rows {
		repos = append(repos, row.obj)
	}
	return pyjson.NewObject(
		"generated_at", clock.UTCNow(),
		"limit", int64(limit),
		"include_remotes", includeRemotes,
		"local_host_id", setup.MachineFingerprint(),
		"repos", repos,
	), nil
}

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

	localHostID := setup.MachineFingerprint()
	legacyHostID := setup.LegacyMachineFingerprint()
	localHostname, _ := os.Hostname()
	isKnownLocalHost := func(hid string) bool {
		return hid != "" && (hid == localHostID || (legacyHostID != "" && hid == legacyHostID))
	}

	// Collect host labels across all layers.
	hostLabels := map[string]string{}
	for _, l := range layers {
		for _, item := range list(l.rec.Value("hosts")) {
			hobj, ok := item.(*pyjson.Object)
			if !ok {
				continue
			}
			hid := setup.CleanHostID(hobj.Value("id"))
			lbl := strings.TrimSpace(str(hobj.Value("label")))
			if hid != "" && lbl != "" {
				hostLabels[hid] = lbl
			}
		}
		for _, item := range list(l.rec.Value("locations")) {
			loc, ok := item.(*pyjson.Object)
			if !ok {
				continue
			}
			hid := setup.CleanHostID(loc.Value("host_id"))
			if lbl := strings.TrimSpace(str(loc.Value("host_label"))); hid != "" && lbl != "" && hostLabels[hid] == "" {
				hostLabels[hid] = lbl
			}
		}
	}

	// Collect resource metadata across ALL layers first so user-layer locations
	// referencing project-layer resources (e.g. "project/code") resolve cleanly
	// and unify under the same repo_key across devices.
	meta := map[string]Candidate{}
	for _, l := range layers {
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
			rkey := resourceKey(l, id)
			meta[rkey] = Candidate{Name: name, Kind: kind, Sources: []string{kind}, Resource: rkey, RepoKey: rkey}
		}
	}

	var out []Candidate
	for _, l := range layers {
		for _, item := range list(l.rec.Value("locations")) {
			loc, ok := item.(*pyjson.Object)
			if !ok {
				continue
			}
			ref := strings.TrimSpace(str(loc.Value("resource")))
			c, ok := meta[ref]
			if !ok && ref != "" && !strings.Contains(ref, "/") {
				c, ok = meta[resourceKey(l, ref)]
			}
			if !ok {
				continue
			}
			rawPath := strings.TrimSpace(str(loc.Value("path_or_ref")))
			if rawPath == "" || !setup.IsLocalPath(rawPath) {
				continue
			}
			hid := setup.CleanHostID(loc.Value("host_id"))
			hlabel := strings.TrimSpace(str(loc.Value("host_label")))
			if hid != "" {
				if known := hostLabels[hid]; known != "" && (hlabel == "" || (strings.HasPrefix(hlabel, "host-") && !strings.HasPrefix(known, "host-"))) {
					hlabel = known
				}
			}
			isLocal := isKnownLocalHost(hid)
			if isLocal {
				expanded := canonical(setup.ExpandPath(rawPath))
				c.Path = expanded
				c.Root = expanded
				if hlabel == "" {
					if localHostname != "" {
						hlabel = localHostname
					} else {
						hlabel = hid
					}
				}
			} else {
				c.Path = rawPath
				c.Root = rawPath
				if hlabel == "" {
					hlabel = hid
				}
			}
			c.HostID = hid
			c.HostLabel = hlabel
			c.IsLocal = isLocal
			if c.Name == "" {
				c.Name = baseName(c.Path)
			}
			if c.RepoKey == "" {
				c.RepoKey = c.Path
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

func kindRank(kind string) int {
	switch kind {
	case "repository":
		return 0
	case "task_space":
		return 1
	default:
		return 2
	}
}

// dedupe keeps one entry per (device, resolved path).  Repository registrations
// keep their name and resource identity over task spaces; sources are merged so
// the UI can show all origins.
func dedupe(items []Candidate) []Candidate {
	sort.SliceStable(items, func(i, j int) bool {
		ri, rj := kindRank(items[i].Kind), kindRank(items[j].Kind)
		if ri != rj {
			return ri < rj
		}
		if items[i].Name != items[j].Name {
			return items[i].Name < items[j].Name
		}
		if items[i].IsLocal != items[j].IsLocal {
			return items[i].IsLocal
		}
		if items[i].HostID != items[j].HostID {
			return items[i].HostID < items[j].HostID
		}
		return items[i].Path < items[j].Path
	})
	out := make([]Candidate, 0, len(items))
	at := map[string]int{}
	for _, c := range items {
		if c.Path == "" {
			continue
		}
		if c.IsLocal {
			c.Path = canonical(c.Path)
			if c.Root != "" {
				c.Root = canonical(c.Root)
			} else {
				c.Root = c.Path
			}
		} else if c.Root == "" {
			c.Root = c.Path
		}
		pathKey := c.Path
		if c.IsLocal && runtime.GOOS == "windows" {
			pathKey = strings.ToLower(pathKey)
		}
		hostKey := "local"
		if !c.IsLocal {
			hostKey = "remote:" + c.HostID
		}
		key := hostKey + "\x00" + pathKey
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

// inspect reads one repository checkout.  Remote checkouts are never probed on
// the local filesystem; bad or unreachable entries never fail other repos.
func inspect(c Candidate, limit int, includeRemotes bool) *pyjson.Object {
	fail := func(availability, errorKind, message string) *pyjson.Object {
		return pyjson.NewObject(
			"name", c.Name, "path", c.Path, "root", c.Root, "kind", c.Kind,
			"sources", stringsList(c.Sources),
			"resource", c.Resource, "repo_key", c.RepoKey,
			"host_id", c.HostID, "host_label", c.HostLabel, "is_local", c.IsLocal,
			"ok", false, "reachable", false,
			"availability", availability, "error_kind", errorKind, "error", message,
			"branch", "", "detached", false, "head", "",
			"branches", []any{}, "remote_branches", []any{}, "tags", []any{}, "commits", []any{},
		)
	}
	if !c.IsLocal {
		return fail("device_unreachable", "device_unreachable", "device unreachable from server")
	}
	if _, err := os.Stat(c.Path); err != nil {
		return fail("path_missing", "path_missing", "path not found on host")
	}
	top := gitOut([]string{"rev-parse", "--show-toplevel"}, c.Path)
	if top == "" {
		return fail("not_git", "not_git", "not a Git repository")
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

	remoteBranches := []any{}
	remoteTips := map[string][]any{}
	if includeRemotes {
		for _, line := range gitLines([]string{"for-each-ref", "refs/remotes", "--format=%(refname:short)%09%(objectname)%09%(symref)"}, c.Path) {
			parts := strings.SplitN(line, "\t", 3)
			if len(parts) < 2 || parts[0] == "" {
				continue
			}
			// Skip symbolic remote HEAD pointers (e.g. origin/HEAD -> origin/main).
			if (len(parts) >= 3 && strings.TrimSpace(parts[2]) != "") || strings.HasSuffix(parts[0], "/HEAD") {
				continue
			}
			name, tip := parts[0], parts[1]
			remote := name
			if slash := strings.IndexByte(name, '/'); slash > 0 {
				remote = name[:slash]
			}
			remoteBranches = append(remoteBranches, pyjson.NewObject("name", name, "remote", remote, "tip", tip, "short", shortHash(tip)))
			remoteTips[tip] = append(remoteTips[tip], pyjson.NewObject("name", name, "kind", "remote", "remote", remote))
		}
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
			tip = parts[2]
		}
		tags = append(tags, pyjson.NewObject("name", parts[0], "tip", tip, "short", shortHash(tip)))
		tagTips[tip] = append(tagTips[tip], pyjson.NewObject("name", parts[0], "kind", "tag"))
	}

	commits := []any{}
	logArgs := []string{"log", "--topo-order", "--branches"}
	if includeRemotes {
		logArgs = append(logArgs, "--remotes")
	}
	logArgs = append(logArgs, "--tags", "HEAD", "-n", fmt.Sprintf("%d", limit),
		"--pretty=format:%H%x1f%P%x1f%an%x1f%ae%x1f%aI%x1f%cn%x1f%ce%x1f%cI%x1f%s%x1e")
	for _, record := range strings.Split(gitOutRaw(logArgs, c.Path), "\x1e") {
		record = strings.Trim(record, "\r\n")
		if record == "" {
			continue
		}
		fields := strings.SplitN(record, "\x1f", 9)
		if len(fields) < 9 || fields[0] == "" {
			continue
		}
		hash := fields[0]
		parents := []any{}
		for _, parent := range strings.Fields(fields[1]) {
			parents = append(parents, parent)
		}
		refs := []any{}
		refs = append(refs, branchTips[hash]...)
		refs = append(refs, remoteTips[hash]...)
		refs = append(refs, tagTips[hash]...)
		commits = append(commits, pyjson.NewObject(
			"hash", hash, "short", shortHash(hash), "parents", parents,
			"author", fields[2], "author_email", fields[3], "date", fields[4],
			"committer", fields[5], "committer_email", fields[6], "committer_date", fields[7],
			"subject", fields[8], "refs", refs,
		))
	}

	return pyjson.NewObject(
		"name", c.Name, "path", c.Path, "root", root, "kind", c.Kind,
		"sources", stringsList(c.Sources),
		"resource", c.Resource, "repo_key", c.RepoKey,
		"host_id", c.HostID, "host_label", c.HostLabel, "is_local", c.IsLocal,
		"ok", true, "reachable", true,
		"availability", "ok", "error_kind", "", "error", "",
		"branch", branch, "detached", detached, "head", head,
		"branches", branches, "remote_branches", remoteBranches, "tags", tags, "commits", commits,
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

// canonical is the resolved absolute path used to de-duplicate local candidates.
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

// runGit runs one short read-only git command through the shared bounded pool.
func runGit(args []string, cwd string) gitResult {
	if cwd == "" {
		return gitResult{127, "", "no working directory"}
	}
	path, err := exec.LookPath("git")
	if err != nil {
		return gitResult{127, "", "git not found"}
	}
	res, err := nodehist.RunGit(context.Background(), procx.Spec{
		Timeout:   gitWait,
		MaxOutput: nodehist.DefaultGitMaxOutput,
		Dir:       cwd,
		Name:      path,
		Args:      args,
	})
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return gitResult{124, "", "git timed out"}
		}
		return gitResult{127, "", err.Error()}
	}
	return gitResult{res.ExitCode, decode(res.Stdout), decode(res.Stderr)}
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
