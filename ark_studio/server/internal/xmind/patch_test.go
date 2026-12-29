// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package xmind

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func unixNowUTC() time.Time           { return time.Now().UTC() }
func timeSeconds(n int) time.Duration { return time.Duration(n) * time.Second }

// createReparseOrSymlinkForTest creates a symlink to target, falling back on
// non-elevated Windows accounts (without SeCreateSymbolicLinkPrivilege) to an
// NTFS directory junction (`mklink /J`) pointing at fallbackDir so reparse-point
// rejection is always exercised for real without skipping.
func createReparseOrSymlinkForTest(t *testing.T, target, linkPath, fallbackDir string) {
	t.Helper()
	if err := os.Symlink(target, linkPath); err == nil {
		return
	} else if runtime.GOOS != "windows" {
		t.Fatalf("os.Symlink(%q, %q): %v", target, linkPath, err)
	}
	out, jerr := exec.Command("cmd", "/c", "mklink", "/J", linkPath, fallbackDir).CombinedOutput()
	if jerr != nil {
		t.Fatalf("mklink /J %q -> %q failed: %v (%s)", linkPath, fallbackDir, jerr, string(out))
	}
}

func strPtr(s string) *string { return &s }
func boolPtr(b bool) *bool    { return &b }

func TestPatchPreservesOpaqueFieldsAndUntouchedEntries(t *testing.T) {
	content := `[{
		"id": "sh-1",
		"title": "Plan",
		"customSheetExt": {"keep": true},
		"rootTopic": {
			"id": "root",
			"title": "Root",
			"opaqueTopicMeta": {"vendor": "xmind", "seq": 7},
			"children": {
				"attached": [
					{"id": "a", "title": "A"},
					{"id": "b", "title": "B", "children": {"attached": [{"id": "b1", "title": "B1"}]}}
				]
			}
		}
	}]`
	asset := []byte("untouched-binary-resource-bytes")
	orig := buildZip(t, map[string][]byte{
		"content.json":       []byte(content),
		"resources/keep.bin": asset,
	})
	dir := t.TempDir()
	path := filepath.Join(dir, "plan.xmind")
	if err := os.WriteFile(path, orig, 0o600); err != nil {
		t.Fatal(err)
	}
	wb0, err := ParseFile(path)
	if err != nil {
		t.Fatal(err)
	}
	origHash := sha256.Sum256(orig)
	if wb0.Revision != hex.EncodeToString(origHash[:]) {
		t.Fatalf("revision mismatch: %s", wb0.Revision)
	}

	// Dry run leaves file and backup untouched.
	dry, err := PatchFile(path, PatchRequest{
		ExpectedSHA256: wb0.Revision,
		DryRun:         true,
		Ops:            []PatchOp{{Op: "rename_topic", SheetID: "sh-1", TopicID: "a", Title: "A-dry"}},
	})
	if err != nil || !dry.DryRun || dry.ChangedCount != 1 {
		t.Fatalf("dry run failed: %+v %v", dry, err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".ark-xmind-backups")); !os.IsNotExist(err) {
		t.Fatalf("dry run must not create backup dir")
	}

	// Real patch applies multiple allow-listed ops and creates backup.
	idx0 := 0
	res, err := PatchFile(path, PatchRequest{
		ExpectedSHA256: wb0.Revision,
		Ops: []PatchOp{
			{Op: "add_topic", SheetID: "sh-1", ParentID: "a", ID: "a1", Title: "A1", Index: &idx0},
			{Op: "move_topic", SheetID: "sh-1", TopicID: "b1", ParentID: "a1"},
			{Op: "set_notes", SheetID: "sh-1", TopicID: "a", Notes: strPtr("Plain note")},
			{Op: "set_labels", SheetID: "sh-1", TopicID: "a", Labels: []string{"mvp", "safe"}},
			{Op: "set_markers", SheetID: "sh-1", TopicID: "a", Markers: []string{"priority-1"}},
			{Op: "set_href", SheetID: "sh-1", TopicID: "a", Href: strPtr("https://example.com")},
			{Op: "set_folded", SheetID: "sh-1", TopicID: "b", Folded: boolPtr(true)},
		},
	})
	if err != nil {
		t.Fatalf("PatchFile failed: %v", err)
	}
	if res.ChangedCount != 7 || res.BackupFile == "" || res.RevisionAfter == res.RevisionBefore {
		t.Fatalf("unexpected patch result: %+v", res)
	}
	backupRaw, err := os.ReadFile(filepath.Join(dir, ".ark-xmind-backups", res.BackupFile))
	if err != nil || !bytes.Equal(backupRaw, orig) {
		t.Fatalf("backup does not match original archive")
	}

	// Verify opaque fields and untouched resource bytes survive.
	patchedRaw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(patchedRaw), int64(len(patchedRaw)))
	if err != nil {
		t.Fatal(err)
	}
	var gotAsset, gotJSON []byte
	for _, f := range zr.File {
		rc, _ := f.Open()
		var buf bytes.Buffer
		_, _ = buf.ReadFrom(rc)
		_ = rc.Close()
		switch f.Name {
		case "resources/keep.bin":
			gotAsset = buf.Bytes()
		case "content.json":
			gotJSON = buf.Bytes()
		}
	}
	if !bytes.Equal(gotAsset, asset) {
		t.Fatalf("untouched resource entry changed")
	}
	var parsed []map[string]any
	if err := json.Unmarshal(gotJSON, &parsed); err != nil {
		t.Fatal(err)
	}
	if parsed[0]["customSheetExt"] == nil {
		t.Fatalf("customSheetExt lost on patch")
	}
	root := parsed[0]["rootTopic"].(map[string]any)
	if root["opaqueTopicMeta"] == nil {
		t.Fatalf("opaqueTopicMeta lost on patch")
	}

	// Stale revision must return 409 XMIND_CONFLICT.
	if _, err := PatchFile(path, PatchRequest{
		ExpectedSHA256: wb0.Revision,
		Ops:            []PatchOp{{Op: "rename_topic", SheetID: "sh-1", TopicID: "a", Title: "Stale"}},
	}); !IsCode(err, "XMIND_CONFLICT") {
		t.Fatalf("expected XMIND_CONFLICT, got %v", err)
	}
}

func TestPatchSafetyRejections(t *testing.T) {
	raw := buildZip(t, map[string][]byte{
		"content.json": []byte(`[{"id":"s","title":"S","rootTopic":{"id":"r","title":"R","children":{"attached":[{"id":"a","title":"A","children":{"attached":[{"id":"a1","title":"A1"}]}}]}}}]`),
	})
	wb, err := ParseBytes(raw)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		req  PatchRequest
		code string
	}{
		{"missing-sha", PatchRequest{Ops: []PatchOp{{Op: "rename_topic", TopicID: "a", Title: "x"}}}, "XMIND_EXPECTED_SHA_REQUIRED"},
		{"cycle-move", PatchRequest{ExpectedSHA256: wb.Revision, Ops: []PatchOp{{Op: "move_topic", TopicID: "a", ParentID: "a1"}}}, "XMIND_CYCLE"},
		{"delete-root", PatchRequest{ExpectedSHA256: wb.Revision, Ops: []PatchOp{{Op: "delete_topic", TopicID: "r"}}}, "XMIND_INVALID_OP"},
		{"js-href", PatchRequest{ExpectedSHA256: wb.Revision, Ops: []PatchOp{{Op: "set_href", TopicID: "a", Href: strPtr("javascript:alert(1)")}}}, "XMIND_UNSAFE_URL"},
		{"bad-op", PatchRequest{ExpectedSHA256: wb.Revision, Ops: []PatchOp{{Op: "exec_shell", TopicID: "a"}}}, "XMIND_INVALID_OP"},
	}
	for _, tc := range cases {
		if _, _, err := PatchBytes(raw, tc.req); !IsCode(err, tc.code) {
			t.Fatalf("%s: expected %s, got %v", tc.name, tc.code, err)
		}
	}

	legacy := buildZip(t, map[string][]byte{"content.xml": []byte("<xmap-content/>")})
	if _, _, err := PatchBytes(legacy, PatchRequest{ExpectedSHA256: "abc", Ops: []PatchOp{{Op: "rename_topic", TopicID: "r", Title: "x"}}}); !IsCode(err, "XMIND_CONFLICT") {
		t.Fatalf("expected conflict check before XML check, got %v", err)
	}
	legSum := sha256.Sum256(legacy)
	if _, _, err := PatchBytes(legacy, PatchRequest{ExpectedSHA256: hex.EncodeToString(legSum[:]), Ops: []PatchOp{{Op: "rename_topic", TopicID: "r", Title: "x"}}}); !IsCode(err, "XMIND_LEGACY_XML") {
		t.Fatalf("expected XMIND_LEGACY_XML on legacy archive patch, got %v", err)
	}

	// Symlink / reparse-point target refused.
	dir := t.TempDir()
	outside := t.TempDir()
	target := filepath.Join(dir, "real.xmind")
	link := filepath.Join(dir, "link.xmind")
	_ = os.WriteFile(target, raw, 0o600)
	createReparseOrSymlinkForTest(t, target, link, outside)
	if _, err := PatchFile(link, PatchRequest{ExpectedSHA256: wb.Revision, Ops: []PatchOp{{Op: "rename_topic", TopicID: "a", Title: "x"}}}); !IsCode(err, "XMIND_UNSAFE_ARCHIVE") {
		t.Fatalf("expected symlink/reparse target refused, got %v", err)
	}
}

func TestPatchConcurrentExternalModificationAndSymlinkSwapBeforeCommit(t *testing.T) {
	orig := buildZip(t, map[string][]byte{
		"content.json": []byte(`[{"id":"s1","title":"S","rootTopic":{"id":"r","title":"R","children":{"attached":[{"id":"a","title":"A"}]}}}]`),
	})
	extEdited := buildZip(t, map[string][]byte{
		"content.json": []byte(`[{"id":"s1","title":"S","rootTopic":{"id":"r","title":"R","children":{"attached":[{"id":"a","title":"ExternalWinner"}]}}}]`),
	})
	wbOrig, err := ParseBytes(orig)
	if err != nil {
		t.Fatal(err)
	}

	// Case 1: External in-place WriteFile after initial expected_sha256 check must return 409 XMIND_CONFLICT
	// without overwriting external bytes or leaking backups.
	t.Run("in-place-external-write", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "race-inplace.xmind")
		if err := os.WriteFile(path, orig, 0o600); err != nil {
			t.Fatal(err)
		}
		restore := setBeforeCommitHook(func(targetPath string) {
			if werr := os.WriteFile(targetPath, extEdited, 0o600); werr != nil {
				t.Errorf("in-place external write failed: %v", werr)
			}
		})
		defer restore()

		_, err := PatchFile(path, PatchRequest{
			ExpectedSHA256: wbOrig.Revision,
			Ops:            []PatchOp{{Op: "rename_topic", SheetID: "s1", TopicID: "a", Title: "StaleOverwrite"}},
		})
		if !IsCode(err, "XMIND_CONFLICT") {
			t.Fatalf("expected XMIND_CONFLICT on mid-flight in-place write, got %v", err)
		}
		disk, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(disk, extEdited) {
			t.Fatalf("external in-place modification was overwritten or corrupted")
		}
		if entries, err := os.ReadDir(filepath.Join(dir, ".ark-xmind-backups")); err == nil && len(entries) > 0 {
			t.Fatalf("expected 0 committed backups on aborted conflict, got %d", len(entries))
		}
	})

	// Case 2: External atomic Rename replacement after initial expected_sha256 check must return 409 XMIND_CONFLICT.
	t.Run("atomic-rename-external-write", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "race-rename.xmind")
		if err := os.WriteFile(path, orig, 0o600); err != nil {
			t.Fatal(err)
		}
		restore := setBeforeCommitHook(func(targetPath string) {
			extTmp := filepath.Join(dir, "ext-new.xmind")
			if werr := os.WriteFile(extTmp, extEdited, 0o600); werr != nil {
				t.Errorf("write extTmp: %v", werr)
				return
			}
			if rerr := atomicReplaceForTest(extTmp, targetPath); rerr != nil {
				t.Errorf("atomicReplaceForTest: %v", rerr)
			}
		})
		defer restore()

		_, err := PatchFile(path, PatchRequest{
			ExpectedSHA256: wbOrig.Revision,
			Ops:            []PatchOp{{Op: "rename_topic", SheetID: "s1", TopicID: "a", Title: "StaleOverwrite"}},
		})
		if !IsCode(err, "XMIND_CONFLICT") {
			t.Fatalf("expected XMIND_CONFLICT on mid-flight external rename, got %v", err)
		}
		disk, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(disk, extEdited) {
			t.Fatalf("external atomic-renamed file was overwritten")
		}
		if entries, err := os.ReadDir(filepath.Join(dir, ".ark-xmind-backups")); err == nil && len(entries) > 0 {
			t.Fatalf("expected 0 committed backups on external rename conflict, got %d", len(entries))
		}
	})

	// Case 3: Target swapped to symlink/reparse point mid-flight must return 400 XMIND_UNSAFE_ARCHIVE and leave victim untouched.
	t.Run("mid-flight-target-symlink-swap", func(t *testing.T) {
		dir := t.TempDir()
		outside := t.TempDir()
		path := filepath.Join(dir, "race-link.xmind")
		victim := filepath.Join(dir, "victim.xmind")
		if err := os.WriteFile(path, orig, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(victim, extEdited, 0o600); err != nil {
			t.Fatal(err)
		}
		restore := setBeforeCommitHook(func(targetPath string) {
			if runtime.GOOS == "windows" {
				// Unlink via POSIX delete/rename to scratch before planting junction/symlink while handle is open.
				moved := filepath.Join(dir, "moved-away.xmind")
				_ = atomicReplaceForTest(victim, moved)
				_ = os.WriteFile(victim, extEdited, 0o600)
				// Unlink targetPath directory entry via POSIX rename to a scratch name, then plant reparse point at targetPath.
				_ = atomicReplaceForTest(targetPath, filepath.Join(dir, "unlinked-orig.tmp"))
			} else {
				_ = os.Remove(targetPath)
			}
			createReparseOrSymlinkForTest(t, victim, targetPath, outside)
		})
		defer restore()

		_, err := PatchFile(path, PatchRequest{
			ExpectedSHA256: wbOrig.Revision,
			Ops:            []PatchOp{{Op: "rename_topic", SheetID: "s1", TopicID: "a", Title: "Attack"}},
		})
		if !IsCode(err, "XMIND_UNSAFE_ARCHIVE") {
			t.Fatalf("expected XMIND_UNSAFE_ARCHIVE on mid-flight symlink/reparse swap, got %v", err)
		}
		victimBytes, err := os.ReadFile(victim)
		if err != nil || !bytes.Equal(victimBytes, extEdited) {
			t.Fatalf("victim file altered through mid-flight symlink swap")
		}
	})
}

func TestPatchParallelContentionAndBackupNoFollow(t *testing.T) {
	orig := buildZip(t, map[string][]byte{
		"content.json": []byte(`[{"id":"s1","title":"S","rootTopic":{"id":"r","title":"R","children":{"attached":[{"id":"a","title":"A"}]}}}]`),
	})
	wb0, err := ParseBytes(orig)
	if err != nil {
		t.Fatal(err)
	}

	// Case 1: 8 concurrent PatchFile callers with the same ExpectedSHA256 -> exactly 1 wins, 7 get XMIND_CONFLICT.
	t.Run("parallel-goroutines-same-revision", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "contend.xmind")
		if err := os.WriteFile(path, orig, 0o600); err != nil {
			t.Fatal(err)
		}
		const workers = 8
		type outcome struct {
			res *PatchResult
			err error
		}
		start := make(chan struct{})
		results := make(chan outcome, workers)
		for i := 0; i < workers; i++ {
			title := "Worker-" + string(rune('A'+i))
			go func(ttl string) {
				<-start
				r, e := PatchFile(path, PatchRequest{
					ExpectedSHA256: wb0.Revision,
					Ops:            []PatchOp{{Op: "rename_topic", SheetID: "s1", TopicID: "a", Title: ttl}},
				})
				results <- outcome{res: r, err: e}
			}(title)
		}
		close(start)

		var wins, conflicts int
		var winRev string
		for i := 0; i < workers; i++ {
			out := <-results
			switch {
			case out.err == nil:
				wins++
				winRev = out.res.RevisionAfter
			case IsCode(out.err, "XMIND_CONFLICT"):
				conflicts++
			default:
				t.Fatalf("unexpected concurrent PatchFile error: %v", out.err)
			}
		}
		if wins != 1 || conflicts != workers-1 {
			t.Fatalf("expected 1 win and %d conflicts, got wins=%d conflicts=%d", workers-1, wins, conflicts)
		}
		finalWB, err := ParseFile(path)
		if err != nil || finalWB.Revision != winRev {
			t.Fatalf("final file revision mismatch: wb=%+v err=%v want=%s", finalWB, err, winRev)
		}
		baks, err := os.ReadDir(filepath.Join(dir, ".ark-xmind-backups"))
		if err != nil || len(baks) != 1 {
			t.Fatalf("expected exact 1 backup after 8-goroutine race, got %d (%v)", len(baks), err)
		}
	})

	// Case 2: Backup directory symlink/junction and pre-planted backupPath symlink/reparse point are rejected without truncating target.
	t.Run("backup-dir-and-file-symlink-rejected", func(t *testing.T) {
		dir := t.TempDir()
		outside := t.TempDir()
		path := filepath.Join(dir, "plan.xmind")
		if err := os.WriteFile(path, orig, 0o600); err != nil {
			t.Fatal(err)
		}
		backupDir := filepath.Join(dir, ".ark-xmind-backups")
		createReparseOrSymlinkForTest(t, outside, backupDir, outside)
		_, err := PatchFile(path, PatchRequest{
			ExpectedSHA256: wb0.Revision,
			Ops:            []PatchOp{{Op: "rename_topic", SheetID: "s1", TopicID: "a", Title: "Blocked"}},
		})
		if !IsCode(err, "XMIND_UNSAFE_ARCHIVE") {
			t.Fatalf("expected XMIND_UNSAFE_ARCHIVE for symlinked/junction backup dir, got %v", err)
		}
		_ = os.Remove(backupDir)

		// Now create a real backup dir, but pre-plant symlinks/reparse points for every predicted timestamp around now.
		if err := os.MkdirAll(backupDir, 0o700); err != nil {
			t.Fatal(err)
		}
		victim := filepath.Join(outside, "precious.txt")
		const sentinel = "DO-NOT-TRUNCATE-OR-OVERWRITE"
		if err := os.WriteFile(victim, []byte(sentinel), 0o600); err != nil {
			t.Fatal(err)
		}
		now := unixNowUTC()
		shortRev := wb0.Revision[:12]
		for delta := -2; delta <= 3; delta++ {
			ts := now.Add(timeSeconds(delta)).Format("20060102T150405Z")
			cand := filepath.Join(backupDir, "plan."+ts+"."+shortRev+".xmind")
			createReparseOrSymlinkForTest(t, victim, cand, outside)
		}
		_, err = PatchFile(path, PatchRequest{
			ExpectedSHA256: wb0.Revision,
			Ops:            []PatchOp{{Op: "rename_topic", SheetID: "s1", TopicID: "a", Title: "BlockedByBackupSymlink"}},
		})
		if !IsCode(err, "XMIND_UNSAFE_ARCHIVE") {
			t.Fatalf("expected XMIND_UNSAFE_ARCHIVE for pre-planted backup symlink/reparse point, got %v", err)
		}
		gotVictim, err := os.ReadFile(victim)
		if err != nil || string(gotVictim) != sentinel {
			t.Fatalf("pre-planted backup symlink truncated or altered victim: %q %v", string(gotVictim), err)
		}
		gotOrig, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(gotOrig, orig) {
			t.Fatalf("target .xmind must remain untouched when backup symlink is rejected")
		}
	})
}

func TestPatchCrossProcessHelper(t *testing.T) {
	target := os.Getenv("ARK_XMIND_CROSSPROC_TARGET")
	rev := os.Getenv("ARK_XMIND_CROSSPROC_REV")
	label := os.Getenv("ARK_XMIND_CROSSPROC_LABEL")
	if target == "" || rev == "" {
		return
	}
	res, err := PatchFile(target, PatchRequest{
		ExpectedSHA256: rev,
		Ops:            []PatchOp{{Op: "rename_topic", SheetID: "s1", TopicID: "a", Title: label}},
	})
	switch {
	case err == nil:
		fmt.Printf("ARK_XMIND_RESULT=WIN:%s\n", res.RevisionAfter)
	case IsCode(err, "XMIND_CONFLICT"):
		fmt.Println("ARK_XMIND_RESULT=CONFLICT")
	default:
		t.Fatalf("unexpected cross-process PatchFile error: %v", err)
	}
}

func runCrossProcessWave(t *testing.T, path, expectedRev, wavePrefix string, procs int) string {
	t.Helper()
	outs := make(chan string, procs)
	errs := make(chan error, procs)
	start := make(chan struct{})
	for i := 0; i < procs; i++ {
		lbl := fmt.Sprintf("%s-Proc-%d", wavePrefix, i)
		go func(label string) {
			<-start
			cmd := exec.Command(os.Args[0], "-test.run=^TestPatchCrossProcessHelper$")
			cmd.Env = append(os.Environ(),
				"ARK_XMIND_CROSSPROC_TARGET="+path,
				"ARK_XMIND_CROSSPROC_REV="+expectedRev,
				"ARK_XMIND_CROSSPROC_LABEL="+label,
			)
			b, e := cmd.CombinedOutput()
			outs <- string(b)
			errs <- e
		}(lbl)
	}
	close(start)

	var wins, conflicts int
	var winRev string
	for i := 0; i < procs; i++ {
		out := <-outs
		if err := <-errs; err != nil {
			t.Fatalf("%s subprocess failed: %v\n%s", wavePrefix, err, out)
		}
		for _, ln := range strings.Split(out, "\n") {
			ln = strings.TrimSpace(ln)
			if strings.HasPrefix(ln, "ARK_XMIND_RESULT=WIN:") {
				wins++
				winRev = strings.TrimPrefix(ln, "ARK_XMIND_RESULT=WIN:")
			} else if ln == "ARK_XMIND_RESULT=CONFLICT" {
				conflicts++
			}
		}
	}
	if wins != 1 || conflicts != procs-1 {
		t.Fatalf("%s: expected 1 cross-process WIN and %d CONFLICT, got wins=%d conflicts=%d", wavePrefix, procs-1, wins, conflicts)
	}
	finalWB, err := ParseFile(path)
	if err != nil || finalWB.Revision != winRev {
		t.Fatalf("%s: final file after cross-process race mismatch: wb=%+v err=%v want=%s", wavePrefix, finalWB, err, winRev)
	}
	return winRev
}

func TestPatchCrossProcessOptimisticLockContention(t *testing.T) {
	orig := buildZip(t, map[string][]byte{
		"content.json": []byte(`[{"id":"s1","title":"S","rootTopic":{"id":"r","title":"R","children":{"attached":[{"id":"a","title":"A"}]}}}]`),
	})
	wb0, err := ParseBytes(orig)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "crossproc.xmind")
	if err := os.WriteFile(path, orig, 0o600); err != nil {
		t.Fatal(err)
	}

	// Wave 1: 6 independent OS processes race on rev0 -> exact 1 WIN, 5 XMIND_CONFLICT, exact 1 backup.
	winRev1 := runCrossProcessWave(t, path, wb0.Revision, "Wave1", 6)
	baks1, err := os.ReadDir(filepath.Join(dir, ".ark-xmind-backups"))
	if err != nil || len(baks1) != 1 {
		t.Fatalf("Wave1: expected exact 1 backup (no loser backups), got %d (%v)", len(baks1), err)
	}

	// Wave 2: 4 independent OS processes race on winRev1 -> exact 1 WIN, 3 XMIND_CONFLICT, exact 2 backups total.
	_ = runCrossProcessWave(t, path, winRev1, "Wave2", 4)
	baks2, err := os.ReadDir(filepath.Join(dir, ".ark-xmind-backups"))
	if err != nil || len(baks2) != 2 {
		t.Fatalf("Wave2: expected exact 2 backups (no loser backups), got %d (%v)", len(baks2), err)
	}
	dirEntries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, de := range dirEntries {
		if strings.HasSuffix(de.Name(), ".tmp") {
			t.Fatalf("leaked temporary file after cross-process contention: %s", de.Name())
		}
	}
}
