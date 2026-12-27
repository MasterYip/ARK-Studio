// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package org

import (
	"context"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"arkstudio/go/internal/compat/pyjson"
)

func testOrgWithSecret(t *testing.T) (*Manager, string) {
	t.Helper()
	t.Setenv("ARK_ORG_SECRET_KEY", "00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff")
	secretKeys.Range(func(k, _ any) bool { secretKeys.Delete(k); return true })
	t.Cleanup(func() { secretKeys.Range(func(k, _ any) bool { secretKeys.Delete(k); return true }) })
	dbPath := filepath.Join(t.TempDir(), "org.sqlite3")
	m, err := Open(dbPath, 2)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Close() })
	ctx := context.Background()
	hash := "pbkdf2_sha256$1000$c2FsdHNhbHRzYWx0$" + "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	if err := m.Bootstrap(ctx, "owner", hash, false, nil); err != nil {
		t.Fatal(err)
	}
	return m, dbPath
}

func TestEnsureSessionTokenReusesAcrossRestartsAndScopes(t *testing.T) {
	m, dbPath := testOrgWithSecret(t)
	ctx := context.Background()

	s1, id1, reused1, err := m.EnsureSessionToken(ctx, "owner", "s_long", "write", 0)
	if err != nil || reused1 || s1 == "" || id1 == "" {
		t.Fatalf("first issue: reused=%v err=%v", reused1, err)
	}
	// Calling again returns the identical secret and id without inserting a new row.
	s2, id2, reused2, err := m.EnsureSessionToken(ctx, "owner", "s_long", "write", 0)
	if err != nil || !reused2 || s2 != s1 || id2 != id1 {
		t.Fatalf("second issue mismatch: reused=%v sameSecret=%v id=%s/%s err=%v", reused2, s2 == s1, id2, id1, err)
	}
	// Scope isolation: read gets its own single token.
	sr, idr, reusedR, err := m.EnsureSessionToken(ctx, "owner", "s_long", "read", 0)
	if err != nil || reusedR || idr == id1 || sr == s1 {
		t.Fatalf("read scope mismatch: reused=%v id=%s/%s err=%v", reusedR, idr, id1, err)
	}
	// Simulate server restart by opening a fresh Manager on the same DB.
	m2, err := Open(dbPath, 2)
	if err != nil {
		t.Fatal(err)
	}
	defer m2.Close()
	s3, id3, reused3, err := m2.EnsureSessionToken(ctx, "owner", "s_long", "write", 0)
	if err != nil || !reused3 || s3 != s1 || id3 != id1 {
		t.Fatalf("reopen reuse failed: reused=%v sameSecret=%v id=%s/%s err=%v", reused3, s3 == s1, id3, id1, err)
	}
	// Manual revocation triggers a single fresh replacement.
	if err := m2.RevokeTokenID(ctx, id1); err != nil {
		t.Fatal(err)
	}
	s4, id4, reused4, err := m2.EnsureSessionToken(ctx, "owner", "s_long", "write", 0)
	if err != nil || reused4 || id4 == id1 || s4 == s1 {
		t.Fatalf("post-revoke reissue failed: reused=%v id=%s/%s err=%v", reused4, id4, id1, err)
	}
	// DeleteSessionTokenSecrets clears cached rows for the session.
	if err := m2.DeleteSessionTokenSecrets(ctx, "s_long"); err != nil {
		t.Fatal(err)
	}
	row, ok, err := m2.row(ctx, "SELECT COUNT(*) AS n FROM session_token_secrets WHERE session_id='s_long'")
	if err != nil || !ok || row.Int("n") != 0 {
		t.Fatalf("expected 0 cached secrets after delete, got ok=%v row=%v err=%v", ok, row, err)
	}
}

func TestEnsureSessionTokenConcurrentSingleMint(t *testing.T) {
	m, _ := testOrgWithSecret(t)
	ctx := context.Background()
	const n = 8
	ids := make([]string, n)
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, ids[i], _, errs[i] = m.EnsureSessionToken(ctx, "owner", "s_race", "write", 0)
		}(i)
	}
	wg.Wait()
	for i := 0; i < n; i++ {
		if errs[i] != nil {
			t.Fatalf("goroutine %d err=%v", i, errs[i])
		}
		if ids[i] != ids[0] {
			t.Fatalf("goroutine %d got %s, want %s", i, ids[i], ids[0])
		}
	}
	row, ok, err := m.row(ctx, "SELECT COUNT(*) AS n FROM agent_tokens WHERE label=?", SessionTokenLabel+"s_race")
	if err != nil || !ok || row.Int("n") != 1 {
		t.Fatalf("expected exactly 1 row for concurrent session mint, got row=%v err=%v", row, err)
	}
}

func TestCleanupDuplicateSessionTokensDryRunAndApply(t *testing.T) {
	m, _ := testOrgWithSecret(t)
	ctx := context.Background()
	// Personal PAT and starter prompt must never be touched.
	pat, err := m.CreateAgentToken(ctx, "owner", pyjson.NewObject("label", "laptop PAT", "scope", "write"))
	if err != nil {
		t.Fatal(err)
	}
	starter, err := m.CreateAgentToken(ctx, "owner", pyjson.NewObject("label", "Home starter prompt (prj_a) – 2026-12-20", "scope", "write"))
	if err != nil {
		t.Fatal(err)
	}
	// Three duplicate session tokens for s_dup: mark #1 most recently used so it must be kept.
	_, idOld, err := m.CreateSessionToken(ctx, "owner", "s_dup", "write", 0)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(5 * time.Millisecond)
	_, idMid, err := m.CreateSessionToken(ctx, "owner", "s_dup", "write", 0)
	if err != nil {
		t.Fatal(err)
	}
	_, idPin, err := m.CreateSessionToken(ctx, "owner", "s_dup", "write", 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.exec(ctx, "UPDATE agent_tokens SET last_used_at=? WHERE id=?", "2026-12-27T04:00:00+00:00", idOld); err != nil {
		t.Fatal(err)
	}
	if err := m.exec(ctx, "UPDATE agent_tokens SET last_used_at=? WHERE id=?", "2026-12-20T04:00:00+00:00", idMid); err != nil {
		t.Fatal(err)
	}

	// Dry-run leaves everything untouched and keeps idPin (explicitly pinned), flagging the other 2.
	dry, err := m.CleanupDuplicateSessionTokens(ctx, SessionTokenCleanupOptions{
		Apply:   false,
		KeepIDs: map[string]bool{idPin: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	if dry.ActiveBefore != 3 || dry.WouldRevoke != 2 || dry.Revoked != 0 {
		t.Fatalf("unexpected dry-run report: %+v", dry)
	}
	// Without KeepIDs, only idOld (most recently used) is kept and 2 are revoked.
	applied, err := m.CleanupDuplicateSessionTokens(ctx, SessionTokenCleanupOptions{Apply: true, Actor: "test"})
	if err != nil {
		t.Fatal(err)
	}
	if applied.Kept != 1 || applied.Revoked != 2 || applied.KeptIDs[0] != idOld {
		t.Fatalf("unexpected applied report: %+v (want keep %s)", applied, idOld)
	}
	// Personal PAT and starter token remain active.
	_, _ = pat, starter
	row, ok, err := m.row(ctx, "SELECT COUNT(*) AS n FROM agent_tokens WHERE label NOT LIKE ? AND revoked_at IS NULL", SessionTokenLabel+"%")
	if err != nil || !ok || row.Int("n") != 2 {
		t.Fatalf("expected 2 non-session tokens untouched, got row=%v err=%v", row, err)
	}
}
