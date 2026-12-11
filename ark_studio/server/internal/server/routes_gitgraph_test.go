// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"arkstudio/go/internal/platform/pathx"
)

func gitTest(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=Test Author", "GIT_AUTHOR_EMAIL=author@example.test",
		"GIT_COMMITTER_NAME=Test Author", "GIT_COMMITTER_EMAIL=author@example.test",
		"GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_SYSTEM="+os.DevNull,
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

func initGitRepo(t *testing.T, dir string) {
	t.Helper()
	gitTest(t, dir, "init", "-q", "-b", "main")
	for i := 1; i <= 60; i++ {
		gitTest(t, dir, "commit", "-q", "--allow-empty", "-m", "commit "+string(rune('A'+i%26))+" "+twoDigits(i))
	}
}

func twoDigits(n int) string {
	if n < 10 {
		return "0" + string(rune('0'+n))
	}
	return string(rune('0'+n/10)) + string(rune('0'+n%10))
}

func writeGitGraphSetup(t *testing.T, projectPath string, resources, locations []any) {
	t.Helper()
	dir := filepath.Join(projectPath, "setup")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(map[string]any{
		"state":     "draft",
		"profile":   map[string]any{"resources": resources},
		"locations": locations,
	})
	if err := os.WriteFile(filepath.Join(dir, "project.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
}

func gitGraphRepo(t *testing.T, body map[string]any, path string) map[string]any {
	t.Helper()
	repos, _ := body["repos"].([]any)
	for _, item := range repos {
		repo, _ := item.(map[string]any)
		if got, _ := repo["path"].(string); pathx.SamePath(got, path) {
			return repo
		}
	}
	t.Fatalf("no repository %s in %v", path, body["repos"])
	return nil
}

func gitGraphStrings(v any) []string {
	out := []string{}
	list, _ := v.([]any)
	for _, item := range list {
		if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func TestGitGraphEndpointDiscoveryLimitAndTolerance(t *testing.T) {
	app, projectPath := localGPUApp(t)
	repo := filepath.Join(t.TempDir(), "code")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	initGitRepo(t, repo)
	gitTest(t, repo, "tag", "v1.0")
	worktree := filepath.Join(t.TempDir(), "task-wt")
	gitTest(t, repo, "worktree", "add", "-q", "-b", "feature/graph", worktree, "HEAD")
	// A directory that is not inside any Git worktree: the temp root may sit
	// under this repository, so stop Git from climbing into it.
	notGit := t.TempDir()
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(notGit))

	writeGitGraphSetup(t, projectPath,
		[]any{
			map[string]any{"id": "code", "kind": "repository", "name": "ARK Code",
				"details": map[string]any{"role": "primary"}},
			map[string]any{"id": "tasks", "kind": "task_space", "name": "Task space",
				"details": map[string]any{"kind": "ark", "access": "read-write"}},
			map[string]any{"id": "wt", "kind": "repository", "name": "Task worktree",
				"details": map[string]any{"role": "code"}},
			map[string]any{"id": "bad", "kind": "repository", "name": "Bad repo",
				"details": map[string]any{"role": "code"}},
		},
		[]any{
			map[string]any{"resource": "project/code", "host_id": "test-host", "path_or_ref": repo},
			map[string]any{"resource": "project/tasks", "host_id": "test-host", "path_or_ref": repo},
			map[string]any{"resource": "project/wt", "host_id": "test-host", "path_or_ref": worktree},
			map[string]any{"resource": "project/bad", "host_id": "test-host", "path_or_ref": notGit},
		})

	r := gpuCall(t, app, "GET", gitGraphPath+"?limit=50", nil, nil)
	if r.code != 200 {
		t.Fatalf("git graph: %d %s", r.code, r.raw)
	}
	if r.body["limit"] != float64(50) {
		t.Fatalf("limit: %s", r.raw)
	}
	main := gitGraphRepo(t, r.body, repo)
	if main["ok"] != true || main["branch"] != "main" || main["name"] != "ARK Code" {
		t.Fatalf("main repository: %v", main)
	}
	// The task-space registration of the same path is de-duplicated and
	// recorded as a second source.
	if sources := gitGraphStrings(main["sources"]); len(sources) != 2 || sources[0] != "repository" || sources[1] != "task_space" {
		t.Fatalf("sources: %v", sources)
	}
	branches := main["branches"].([]any)
	if len(branches) != 2 {
		t.Fatalf("branches: %v", branches)
	}
	tags := main["tags"].([]any)
	if len(tags) != 1 || tags[0].(map[string]any)["name"] != "v1.0" {
		t.Fatalf("tags: %v", tags)
	}
	commits, _ := main["commits"].([]any)
	if len(commits) != 50 {
		t.Fatalf("commits: %d", len(commits))
	}
	first := commits[0].(map[string]any)
	if first["hash"] == "" || len(first["hash"].(string)) < 12 || first["short"] == "" ||
		first["subject"] == "" || first["author"] != "Test Author" || first["date"] == "" {
		t.Fatalf("first commit: %v", first)
	}
	if parents := first["parents"].([]any); len(parents) != 1 {
		t.Fatalf("parents: %v", parents)
	}
	refs := first["refs"].([]any)
	kinds := map[string]bool{}
	for _, item := range refs {
		ref := item.(map[string]any)
		kinds[ref["kind"].(string)] = true
	}
	if !kinds["branch"] || !kinds["tag"] {
		t.Fatalf("tip refs: %v", refs)
	}

	// A registered worktree/checkout is its own repository, with its own
	// branch.
	wt := gitGraphRepo(t, r.body, worktree)
	if wt["ok"] != true || wt["branch"] != "feature/graph" {
		t.Fatalf("worktree: %v", wt)
	}

	// A registered path that is not a repository is a per-repo failure; the
	// rest of the answer is intact.
	bad := gitGraphRepo(t, r.body, notGit)
	if bad["ok"] != false || !strings.Contains(bad["error"].(string), "Git") || bad["name"] != "Bad repo" {
		t.Fatalf("non-git repository: %v", bad)
	}

	// No repository appears twice for the same resolved path.
	seen := map[string]bool{}
	for _, item := range r.body["repos"].([]any) {
		path := item.(map[string]any)["path"].(string)
		if seen[path] {
			t.Fatalf("duplicate path %s", path)
		}
		seen[path] = true
	}

	// The limit is bounded on both ends.
	if low := gpuCall(t, app, "GET", gitGraphPath+"?limit=1", nil, nil); low.body["limit"] != float64(50) {
		t.Fatalf("low limit: %s", low.raw)
	}
	if high := gpuCall(t, app, "GET", gitGraphPath+"?limit=9999", nil, nil); high.body["limit"] != float64(500) {
		t.Fatalf("high limit: %s", high.raw)
	}
}

func TestGitGraphGoOnlyRoutesListed(t *testing.T) {
	found := false
	for _, r := range GoOnlyRoutes {
		if r.ID == "goonly:exact:"+gitGraphPath {
			found = true
		}
	}
	if !found {
		t.Fatalf("%s not in GoOnlyRoutes", gitGraphPath)
	}
}
