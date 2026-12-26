// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"encoding/json"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"arkstudio/go/internal/platform/pathx"
	"arkstudio/go/internal/setup"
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

	localHost := setup.MachineFingerprint()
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
			map[string]any{"resource": "project/code", "host_id": localHost, "path_or_ref": repo},
			map[string]any{"resource": "project/tasks", "host_id": localHost, "path_or_ref": repo},
			map[string]any{"resource": "project/wt", "host_id": localHost, "path_or_ref": worktree},
			map[string]any{"resource": "project/bad", "host_id": localHost, "path_or_ref": notGit},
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
	seen := map[string]bool{}
	for _, r := range GoOnlyRoutes {
		seen[r.ID] = true
	}
	for _, want := range []string{
		"goonly:exact:" + gitGraphPath,
		"goonly:exact:" + gitGraphCommitPath,
		"goonly:exact:" + gitGraphDiffPath,
	} {
		if !seen[want] {
			t.Fatalf("%s not in GoOnlyRoutes", want)
		}
	}
}

func TestGitGraphMultiDeviceUnreachableRemotesAndCommitDetail(t *testing.T) {
	app, projectPath := localGPUApp(t)
	localHost := setup.MachineFingerprint()
	repo := filepath.Join(t.TempDir(), "alpha")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	gitTest(t, repo, "init", "-q", "-b", "main")
	if err := os.WriteFile(filepath.Join(repo, "hello.txt"), []byte("line1\nline2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitTest(t, repo, "add", "hello.txt")
	gitTest(t, repo, "commit", "-q", "-m", "initial commit")

	// Second commit with body, modification, new file with space, and rename.
	if err := os.WriteFile(filepath.Join(repo, "hello.txt"), []byte("line1\nline2-edited\nline3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "sub note.md"), []byte("extra\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitTest(t, repo, "add", "hello.txt", "sub note.md")
	gitTest(t, repo, "commit", "-q", "-m", "feat: update files", "-m", "Detailed paragraph body.\nSecond line.")
	tipHash := gitTest(t, repo, "rev-parse", "HEAD")

	// Add a branch with a file rename (with spaces) and merge --no-ff to verify
	// NUL-delimited rename + merge diff-tree parsing.
	gitTest(t, repo, "checkout", "-q", "-b", "feat/rename")
	gitTest(t, repo, "mv", "sub note.md", "renamed note.md")
	if err := os.WriteFile(filepath.Join(repo, "renamed note.md"), []byte("extra\nmore\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitTest(t, repo, "add", "renamed note.md")
	gitTest(t, repo, "commit", "-q", "-m", "refactor: rename note")
	renameHash := gitTest(t, repo, "rev-parse", "HEAD")
	gitTest(t, repo, "checkout", "-q", "main")
	gitTest(t, repo, "merge", "-q", "--no-ff", "feat/rename", "-m", "merge feat/rename")
	mergeHash := gitTest(t, repo, "rev-parse", "HEAD")

	// Add a local remote-tracking ref (refs/remotes/origin/main) and symbolic origin/HEAD without any network fetch.
	gitTest(t, repo, "update-ref", "refs/remotes/origin/main", mergeHash)
	gitTest(t, repo, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main")

	writeGitGraphSetup(t, projectPath,
		[]any{
			map[string]any{"id": "alpha", "kind": "repository", "name": "Alpha Repo"},
			map[string]any{"id": "remote_only", "kind": "repository", "name": "Aaa Remote Only"},
		},
		[]any{
			// Remote-only repo alphabetically before Alpha Repo MUST still sort at bottom!
			map[string]any{"resource": "project/remote_only", "host_id": "remote-box-001", "host_label": "Remote-Box", "path_or_ref": "C:\\projects\\remote-only"},
			// Same repo on two devices: local reachable + remote unreachable sharing repo_key "project/alpha".
			map[string]any{"resource": "project/alpha", "host_id": "remote-box-001", "host_label": "Remote-Box", "path_or_ref": "C:\\projects\\alpha"},
			map[string]any{"resource": "project/alpha", "host_id": localHost, "host_label": "Lab-Workstation", "path_or_ref": repo},
		})
	// Cross-layer user location referencing project-layer resource "project/alpha"
	// MUST resolve and unify under repo_key "project/alpha" (not be dropped!).
	usersDir := filepath.Join(projectPath, "setup", "users")
	if err := os.MkdirAll(usersDir, 0o755); err != nil {
		t.Fatal(err)
	}
	userRaw, _ := json.Marshal(map[string]any{
		"owner": "alice",
		"hosts": []any{map[string]any{"id": "remote-laptop-002", "label": "Alice-MacBook"}},
		"locations": []any{
			map[string]any{"resource": "project/alpha", "host_id": "remote-laptop-002", "path_or_ref": "/Users/alice/alpha"},
		},
	})
	if err := os.WriteFile(filepath.Join(usersDir, "alice-522b276a.json"), userRaw, 0o644); err != nil {
		t.Fatal(err)
	}

	r := gpuCall(t, app, "GET", gitGraphPath+"?limit=50", nil, nil)
	if r.code != 200 {
		t.Fatalf("git graph: %d %s", r.code, r.raw)
	}
	repos, _ := r.body["repos"].([]any)
	if len(repos) != 4 {
		t.Fatalf("expected 4 device-repo entries (incl. cross-layer user location), got %d: %s", len(repos), r.raw)
	}
	// Reachable local repo MUST come first; all 3 unreachable remote entries MUST be at bottom.
	r0 := repos[0].(map[string]any)
	if r0["ok"] != true || r0["is_local"] != true || r0["availability"] != "ok" || r0["repo_key"] != "project/alpha" || r0["host_label"] != "Lab-Workstation" {
		t.Fatalf("first repo should be reachable local alpha: %v", r0)
	}
	foundAlice := false
	for idx := 1; idx < len(repos); idx++ {
		ur := repos[idx].(map[string]any)
		if ur["ok"] != false || ur["reachable"] != false || ur["is_local"] != false || ur["availability"] != "device_unreachable" || ur["error_kind"] != "device_unreachable" {
			t.Fatalf("unreachable repo[%d] unexpected: %v", idx, ur)
		}
		if ur["host_label"] == "Alice-MacBook" && ur["repo_key"] == "project/alpha" {
			foundAlice = true
		}
	}
	if !foundAlice {
		t.Fatalf("cross-layer user location Alice-MacBook for project/alpha missing: %s", r.raw)
	}
	// Remote branch refs included and origin/HEAD skipped.
	remBranches, _ := r0["remote_branches"].([]any)
	if len(remBranches) != 1 || remBranches[0].(map[string]any)["name"] != "origin/main" {
		t.Fatalf("remote_branches = %v, want [origin/main]", remBranches)
	}
	commits := r0["commits"].([]any)
	tip := commits[0].(map[string]any)
	if tip["committer"] != "Test Author" {
		t.Fatalf("expected committer on list commit: %v", tip)
	}
	hasRemoteRef := false
	for _, item := range tip["refs"].([]any) {
		ref := item.(map[string]any)
		if ref["kind"] == "remote" && ref["name"] == "origin/main" {
			hasRemoteRef = true
		}
	}
	if !hasRemoteRef {
		t.Fatalf("tip commit missing remote ref: %v", tip["refs"])
	}

	// remotes=0 omits remote_branches.
	rNoRem := gpuCall(t, app, "GET", gitGraphPath+"?limit=50&remotes=0", nil, nil)
	if rNoRem.code != 200 {
		t.Fatalf("remotes=0 failed: %d", rNoRem.code)
	}
	firstNoRem := rNoRem.body["repos"].([]any)[0].(map[string]any)
	if len(firstNoRem["remote_branches"].([]any)) != 0 {
		t.Fatalf("remotes=0 still returned remote_branches: %v", firstNoRem["remote_branches"])
	}

	// Commit detail endpoint: full body, committer, and file +/- stats including space in filename.
	q := url.Values{"path": {repo}, "hash": {tipHash}}.Encode()
	det := gpuCall(t, app, "GET", gitGraphCommitPath+"?"+q, nil, nil)
	if det.code != 200 {
		t.Fatalf("commit detail: %d %s", det.code, det.raw)
	}
	if det.body["hash"] != tipHash || det.body["committer"] != "Test Author" ||
		!strings.Contains(det.body["body"].(string), "Detailed paragraph body.") {
		t.Fatalf("unexpected commit detail body/committer: %s", det.raw)
	}
	stats := det.body["stats"].(map[string]any)
	if stats["files"] != float64(2) || stats["additions"] != float64(3) || stats["deletions"] != float64(1) {
		t.Fatalf("unexpected commit stats: %v", stats)
	}
	files := det.body["files"].([]any)
	if len(files) != 2 {
		t.Fatalf("expected 2 changed files, got %v", files)
	}

	// Rename commit detail: NUL-delimited numstat/name-status parses status=R + old_path + path with spaces.
	renDet := gpuCall(t, app, "GET", gitGraphCommitPath+"?"+url.Values{"path": {repo}, "hash": {renameHash}}.Encode(), nil, nil)
	if renDet.code != 200 {
		t.Fatalf("rename commit detail: %d %s", renDet.code, renDet.raw)
	}
	renFiles := renDet.body["files"].([]any)
	if len(renFiles) != 1 {
		t.Fatalf("expected 1 renamed file, got %v", renFiles)
	}
	rf := renFiles[0].(map[string]any)
	if rf["status"] != "R" || rf["old_path"] != "sub note.md" || rf["path"] != "renamed note.md" || rf["additions"] != float64(1) {
		t.Fatalf("unexpected rename file entry: %v", rf)
	}

	// Merge commit detail: --first-parent -m reports effective merged file changes cleanly.
	mergeDet := gpuCall(t, app, "GET", gitGraphCommitPath+"?"+url.Values{"path": {repo}, "hash": {mergeHash}}.Encode(), nil, nil)
	if mergeDet.code != 200 {
		t.Fatalf("merge commit detail: %d %s", mergeDet.code, mergeDet.raw)
	}
	if parents, _ := mergeDet.body["parents"].([]any); len(parents) != 2 {
		t.Fatalf("expected 2 parents on merge commit, got %v", parents)
	}
	if mf, _ := mergeDet.body["files"].([]any); len(mf) != 1 {
		t.Fatalf("expected 1 effective file on merge commit, got %v", mf)
	}

	// Security guards: reject flag-injection hash and unregistered arbitrary path.
	badHash := gpuCall(t, app, "GET", gitGraphCommitPath+"?"+url.Values{"path": {repo}, "hash": {"--exec=id"}}.Encode(), nil, nil)
	if badHash.code != 400 {
		t.Fatalf("invalid hash should 400, got %d %s", badHash.code, badHash.raw)
	}
	unreg := gpuCall(t, app, "GET", gitGraphCommitPath+"?"+url.Values{"path": {t.TempDir()}, "hash": {tipHash}}.Encode(), nil, nil)
	if unreg.code != 404 {
		t.Fatalf("unregistered repo path should 404, got %d %s", unreg.code, unreg.raw)
	}
}

func TestGitGraphFileDiffEndpointAndSecurity(t *testing.T) {
	app, projectPath := localGPUApp(t)
	localHost := setup.MachineFingerprint()
	repo := filepath.Join(t.TempDir(), "diffrepo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	gitTest(t, repo, "init", "-q", "-b", "main")
	if err := os.WriteFile(filepath.Join(repo, "app.txt"), []byte("alpha\nbeta\ngamma\ndelta\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "sub note.md"), []byte("first\nsecond\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitTest(t, repo, "add", "app.txt", "sub note.md")
	gitTest(t, repo, "commit", "-q", "-m", "initial commit")

	// Commit 2: modify app.txt with deletion + additions.
	if err := os.WriteFile(filepath.Join(repo, "app.txt"), []byte("alpha\nbeta-new\ngamma\ndelta\nepsilon\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitTest(t, repo, "add", "app.txt")
	gitTest(t, repo, "commit", "-q", "-m", "modify app.txt")
	modHash := gitTest(t, repo, "rev-parse", "HEAD")

	// Commit 3: rename file with space + edit content.
	gitTest(t, repo, "mv", "sub note.md", "renamed note.md")
	if err := os.WriteFile(filepath.Join(repo, "renamed note.md"), []byte("first\nsecond\nthird\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitTest(t, repo, "add", "renamed note.md")
	gitTest(t, repo, "commit", "-q", "-m", "rename note")
	renameHash := gitTest(t, repo, "rev-parse", "HEAD")

	// Commit 4: binary file addition.
	binBytes := []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d, 0xff, 0xfe}
	if err := os.WriteFile(filepath.Join(repo, "logo.bin"), binBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	gitTest(t, repo, "add", "logo.bin")
	gitTest(t, repo, "commit", "-q", "-m", "add binary asset")
	binHash := gitTest(t, repo, "rev-parse", "HEAD")

	// Commit 5: large file (> 256 KiB diff) to verify truncation guard.
	var big strings.Builder
	for i := 0; i < 4500; i++ {
		big.WriteString("0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef\n")
	}
	if err := os.WriteFile(filepath.Join(repo, "large.txt"), []byte(big.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	gitTest(t, repo, "add", "large.txt")
	gitTest(t, repo, "commit", "-q", "-m", "add large file")
	largeHash := gitTest(t, repo, "rev-parse", "HEAD")

	writeGitGraphSetup(t, projectPath,
		[]any{map[string]any{"id": "diffrepo", "kind": "repository", "name": "Diff Repo"}},
		[]any{map[string]any{"resource": "project/diffrepo", "host_id": localHost, "path_or_ref": repo}},
	)

	// 1. Modified file: verify hunks, line numbers, additions/deletions.
	qMod := url.Values{"path": {repo}, "hash": {modHash}, "file": {"app.txt"}}.Encode()
	rMod := gpuCall(t, app, "GET", gitGraphDiffPath+"?"+qMod, nil, nil)
	if rMod.code != 200 {
		t.Fatalf("modified diff: %d %s", rMod.code, rMod.raw)
	}
	if rMod.body["status"] != "M" || rMod.body["binary"] != false || rMod.body["truncated"] != false ||
		rMod.body["additions"] != float64(2) || rMod.body["deletions"] != float64(1) {
		t.Fatalf("unexpected modified diff meta: %s", rMod.raw)
	}
	hunks := rMod.body["hunks"].([]any)
	if len(hunks) != 1 {
		t.Fatalf("expected 1 hunk, got %d: %s", len(hunks), rMod.raw)
	}
	lines := hunks[0].(map[string]any)["lines"].([]any)
	foundDel, foundAdd := false, false
	for _, rawLine := range lines {
		l := rawLine.(map[string]any)
		if l["type"] == "del" && l["text"] == "beta" && l["old_line"] == float64(2) && l["new_line"] == nil {
			foundDel = true
		}
		if l["type"] == "add" && l["text"] == "beta-new" && l["old_line"] == nil && l["new_line"] == float64(2) {
			foundAdd = true
		}
	}
	if !foundDel || !foundAdd {
		t.Fatalf("expected del(beta@2) and add(beta-new@2), got %v", lines)
	}

	// 2. Renamed file with spaces.
	qRen := url.Values{"path": {repo}, "hash": {renameHash}, "file": {"renamed note.md"}, "old_file": {"sub note.md"}}.Encode()
	rRen := gpuCall(t, app, "GET", gitGraphDiffPath+"?"+qRen, nil, nil)
	if rRen.code != 200 {
		t.Fatalf("rename diff: %d %s", rRen.code, rRen.raw)
	}
	if rRen.body["status"] != "R" || rRen.body["old_path"] != "sub note.md" || rRen.body["path"] != "renamed note.md" ||
		rRen.body["additions"] != float64(1) || rRen.body["deletions"] != float64(0) {
		t.Fatalf("unexpected rename diff: %s", rRen.raw)
	}

	// 3. Binary file recognition.
	qBin := url.Values{"path": {repo}, "hash": {binHash}, "file": {"logo.bin"}}.Encode()
	rBin := gpuCall(t, app, "GET", gitGraphDiffPath+"?"+qBin, nil, nil)
	if rBin.code != 200 {
		t.Fatalf("binary diff: %d %s", rBin.code, rBin.raw)
	}
	if rBin.body["binary"] != true {
		t.Fatalf("expected binary=true, got %s", rBin.raw)
	}
	if binHunks := rBin.body["hunks"].([]any); len(binHunks) != 0 {
		t.Fatalf("expected empty hunks for binary file, got %v", binHunks)
	}

	// 4. Large diff truncation guard.
	qLarge := url.Values{"path": {repo}, "hash": {largeHash}, "file": {"large.txt"}}.Encode()
	rLarge := gpuCall(t, app, "GET", gitGraphDiffPath+"?"+qLarge, nil, nil)
	if rLarge.code != 200 {
		t.Fatalf("large diff: %d %s", rLarge.code, rLarge.raw)
	}
	if rLarge.body["truncated"] != true {
		t.Fatalf("expected truncated=true for large file diff, got %s", rLarge.raw)
	}

	// 5. Security guards: bad hash, traversal, absolute path, flag injection, missing file -> 400; unregistered repo -> 404.
	badCases := []url.Values{
		{"path": {repo}, "hash": {"--exec=id"}, "file": {"app.txt"}},
		{"path": {repo}, "hash": {"not-a-hash"}, "file": {"app.txt"}},
		{"path": {repo}, "hash": {modHash}, "file": {"../secret.txt"}},
		{"path": {repo}, "hash": {modHash}, "file": {"a/../../etc/passwd"}},
		{"path": {repo}, "hash": {modHash}, "file": {"/etc/passwd"}},
		{"path": {repo}, "hash": {modHash}, "file": {"--output=/tmp/pwn"}},
		{"path": {repo}, "hash": {modHash}, "file": {"app.txt"}, "old_file": {"-p"}},
		{"path": {repo}, "hash": {modHash}, "file": {""}},
	}
	for _, tc := range badCases {
		res := gpuCall(t, app, "GET", gitGraphDiffPath+"?"+tc.Encode(), nil, nil)
		if res.code != 400 {
			t.Fatalf("expected 400 for %v, got %d %s", tc, res.code, res.raw)
		}
	}
	unreg := gpuCall(t, app, "GET", gitGraphDiffPath+"?"+url.Values{"path": {t.TempDir()}, "hash": {modHash}, "file": {"app.txt"}}.Encode(), nil, nil)
	if unreg.code != 404 {
		t.Fatalf("unregistered repo should 404, got %d %s", unreg.code, unreg.raw)
	}
}

func TestGitGraphForeignAndBlankHostNeverProbeLocalFilesystem(t *testing.T) {
	app, projectPath := localGPUApp(t)
	repo := filepath.Join(t.TempDir(), "local-trap")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	gitTest(t, repo, "init", "-q", "-b", "main")
	if err := os.WriteFile(filepath.Join(repo, "secret.txt"), []byte("local-only\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitTest(t, repo, "add", "secret.txt")
	gitTest(t, repo, "commit", "-q", "-m", "local secret commit")
	tipHash := gitTest(t, repo, "rev-parse", "HEAD")

	// Register ONLY a foreign host_id and a blank host_id pointing at an actual
	// local Git repository on disk (with zero local host locations in the project).
	// Neither entry may fall back to os.Stat or probe the local filesystem.
	writeGitGraphSetup(t, projectPath,
		[]any{
			map[string]any{"id": "foreign_repo", "kind": "repository", "name": "Foreign Repo"},
			map[string]any{"id": "blank_repo", "kind": "repository", "name": "Blank Host Repo"},
		},
		[]any{
			map[string]any{"resource": "project/foreign_repo", "host_id": "foreign-box-999", "host_label": "Foreign-Box", "path_or_ref": repo},
			map[string]any{"resource": "project/blank_repo", "host_id": "", "path_or_ref": repo},
		})

	r := gpuCall(t, app, "GET", gitGraphPath+"?limit=50", nil, nil)
	if r.code != 200 {
		t.Fatalf("git graph: %d %s", r.code, r.raw)
	}
	repos, _ := r.body["repos"].([]any)
	if len(repos) < 1 || len(repos) > 2 {
		t.Fatalf("expected 1..2 entries (blank host_id may be filtered by setup normalization), got %d: %s", len(repos), r.raw)
	}
	foundForeign := false
	for i, item := range repos {
		entry := item.(map[string]any)
		if entry["ok"] != false || entry["reachable"] != false || entry["is_local"] != false ||
			entry["availability"] != "device_unreachable" || entry["error_kind"] != "device_unreachable" {
			t.Fatalf("entry[%d] unexpectedly probed local filesystem: %v", i, entry)
		}
		if commits, _ := entry["commits"].([]any); len(commits) != 0 {
			t.Fatalf("entry[%d] leaked %d local commits: %v", i, len(commits), entry)
		}
		if entry["host_id"] == "foreign-box-999" {
			foundForeign = true
		}
	}
	if !foundForeign {
		t.Fatalf("foreign-box-999 entry missing from repos: %s", r.raw)
	}

	// Commit detail and file diff endpoints MUST also refuse foreign/blank host paths.
	det := gpuCall(t, app, "GET", gitGraphCommitPath+"?"+url.Values{"path": {repo}, "hash": {tipHash}}.Encode(), nil, nil)
	if det.code != 404 {
		t.Fatalf("foreign/blank host commit detail should 404, got %d %s", det.code, det.raw)
	}
	diffRes := gpuCall(t, app, "GET", gitGraphDiffPath+"?"+url.Values{"path": {repo}, "hash": {tipHash}, "file": {"secret.txt"}}.Encode(), nil, nil)
	if diffRes.code != 404 {
		t.Fatalf("foreign/blank host file diff should 404, got %d %s", diffRes.code, diffRes.raw)
	}
}
