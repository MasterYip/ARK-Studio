// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package main

// `ark-server session-tokens cleanup` (Go only, T-1056): dry-run by default;
// revokes duplicate active `ARK session <id>` tokens while keeping the single
// most-recently-used/newest token per (user_id, label, scope), every token
// pinned via --keep-id, and every active session_token_secrets row.  When
// --sessions-root is given alongside --apply, matching revoked IDs are pruned
// atomically from each session's meta.json agent_token_ids array.
// Never prints or reads raw token secrets.

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"arkstudio/go/internal/org"
)

const sessionTokensUsage = `usage: ark-server session-tokens cleanup --org-db PATH [--sessions-root DIR] [--keep-id ID]... [--actor NAME] [--apply] [--json]`

type stringSliceFlag []string

func (s *stringSliceFlag) String() string     { return strings.Join(*s, ",") }
func (s *stringSliceFlag) Set(v string) error { *s = append(*s, strings.TrimSpace(v)); return nil }

func sessionTokensCommand(argv []string, stdout, stderr io.Writer) int {
	if len(argv) == 0 || argv[0] != "cleanup" {
		fmt.Fprintln(stderr, sessionTokensUsage)
		return 2
	}
	fs := flag.NewFlagSet("session-tokens cleanup", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dbPath := fs.String("org-db", "", "path to runtime/org.sqlite3")
	sessionsRoot := fs.String("sessions-root", "", "optional path to runtime/agent-sessions to prune meta.json agent_token_ids")
	actor := fs.String("actor", "cli", "actor name recorded in audit log")
	apply := fs.Bool("apply", false, "revoke duplicate tokens (default is dry-run)")
	asJSON := fs.Bool("json", false, "emit JSON report")
	var keepFlags stringSliceFlag
	fs.Var(&keepFlags, "keep-id", "token id to preserve regardless of age (repeatable)")
	if err := fs.Parse(argv[1:]); err != nil {
		return 2
	}
	if *dbPath == "" {
		fmt.Fprintln(stderr, sessionTokensUsage)
		return 2
	}
	keepIDs := map[string]bool{}
	for _, id := range keepFlags {
		if id != "" {
			keepIDs[id] = true
		}
	}
	mgr, err := org.Open(*dbPath, 1)
	if err != nil {
		fmt.Fprintln(stderr, "ark-server session-tokens cleanup:", err)
		return 1
	}
	defer mgr.Close()

	report, err := mgr.CleanupDuplicateSessionTokens(context.Background(), org.SessionTokenCleanupOptions{
		Apply:   *apply,
		KeepIDs: keepIDs,
		Actor:   *actor,
	})
	if err != nil {
		fmt.Fprintln(stderr, "ark-server session-tokens cleanup:", err)
		return 1
	}

	prunedMetaFiles := 0
	prunedIDs := 0
	if *apply && *sessionsRoot != "" && len(report.RevokedIDs) > 0 {
		revoked := make(map[string]bool, len(report.RevokedIDs))
		for _, id := range report.RevokedIDs {
			revoked[id] = true
		}
		prunedMetaFiles, prunedIDs, err = pruneSessionMetaTokenIDs(*sessionsRoot, revoked)
		if err != nil {
			fmt.Fprintln(stderr, "ark-server session-tokens cleanup: prune meta.json:", err)
			return 1
		}
	}

	if *asJSON {
		out := map[string]any{
			"ok":                   true,
			"apply":                report.Apply,
			"total_session_tokens": report.TotalSessionTokens,
			"active_before":        report.ActiveBefore,
			"unique_groups":        report.UniqueGroups,
			"kept":                 report.Kept,
			"would_revoke":         report.WouldRevoke,
			"revoked":              report.Revoked,
			"pruned_meta_files":    prunedMetaFiles,
			"pruned_meta_ids":      prunedIDs,
		}
		_ = json.NewEncoder(stdout).Encode(out)
		return 0
	}
	mode := "DRY-RUN"
	if report.Apply {
		mode = "APPLIED"
	}
	fmt.Fprintf(stdout, "[%s] total_session_tokens=%d active_before=%d unique_groups=%d kept=%d would_revoke=%d revoked=%d pruned_meta_files=%d pruned_meta_ids=%d\n",
		mode, report.TotalSessionTokens, report.ActiveBefore, report.UniqueGroups, report.Kept, report.WouldRevoke, report.Revoked, prunedMetaFiles, prunedIDs)
	return 0
}

func pruneSessionMetaTokenIDs(sessionsRoot string, revoked map[string]bool) (int, int, error) {
	entries, err := os.ReadDir(sessionsRoot)
	if err != nil {
		return 0, 0, err
	}
	files := 0
	removed := 0
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		metaPath := filepath.Join(sessionsRoot, e.Name(), "meta.json")
		raw, err := os.ReadFile(metaPath)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return files, removed, err
		}
		var doc map[string]any
		if err := json.Unmarshal(raw, &doc); err != nil {
			continue
		}
		arr, ok := doc["agent_token_ids"].([]any)
		if !ok || len(arr) == 0 {
			continue
		}
		kept := make([]any, 0, len(arr))
		seen := map[string]bool{}
		changed := false
		for _, v := range arr {
			id, _ := v.(string)
			if id == "" || revoked[id] || seen[id] {
				changed = true
				if id != "" && revoked[id] {
					removed++
				}
				continue
			}
			seen[id] = true
			kept = append(kept, id)
		}
		if !changed {
			continue
		}
		doc["agent_token_ids"] = kept
		enc, err := json.MarshalIndent(doc, "", "  ")
		if err != nil {
			return files, removed, err
		}
		enc = append(enc, '\n')
		tmp := metaPath + ".tmp-t1056"
		if err := os.WriteFile(tmp, enc, 0o600); err != nil {
			return files, removed, err
		}
		if err := os.Rename(tmp, metaPath); err != nil {
			_ = os.Remove(tmp)
			return files, removed, err
		}
		files++
	}
	return files, removed, nil
}
