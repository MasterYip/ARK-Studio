// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package store

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/platform/clock"
)

func openCheckoutTestStore(t *testing.T) *Store {
	t.Helper()
	dir := t.TempDir()
	manifest := NewManifest(pyjson.NewObject("id", "prj_test", "name", "ARK_Develop"))
	st, err := Open(dir, manifest, 4)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func TestCheckoutConcurrentRaceExactlyOneWinner(t *testing.T) {
	ctx := context.Background()
	st := openCheckoutTestStore(t)
	unit, err := st.CreateUnit(ctx, pyjson.NewObject("type", "task", "title", "Race target", "status", "active"), "user", Who{})
	if err != nil {
		t.Fatalf("CreateUnit: %v", err)
	}
	uid := pyjson.Str(unit.Value("uid"))

	const n = 10
	start := make(chan struct{})
	var wg sync.WaitGroup
	var mu sync.Mutex
	winners := []string{}
	conflicts := 0
	otherErrs := []error{}

	for i := 0; i < n; i++ {
		wg.Add(1)
		sid := fmt.Sprintf("s_worker_%02d", i)
		go func(sessionID string) {
			defer wg.Done()
			<-start
			res, err := st.CheckoutUnit(ctx, uid, CheckoutReq{
				SessionID:      sessionID,
				ManagedSession: true,
				Actor:          "agent:" + sessionID,
				TTL:            10 * time.Minute,
			}, func(string, bool) bool { return true })
			mu.Lock()
			defer mu.Unlock()
			if err == nil && res != nil {
				winners = append(winners, sessionID)
				return
			}
			var ce *CheckoutConflictError
			if errors.As(err, &ce) {
				conflicts++
				return
			}
			otherErrs = append(otherErrs, err)
		}(sid)
	}
	close(start)
	wg.Wait()

	if len(otherErrs) != 0 {
		t.Fatalf("unexpected non-conflict errors: %v", otherErrs)
	}
	if len(winners) != 1 || conflicts != n-1 {
		t.Fatalf("want 1 winner and %d conflicts, got winners=%v conflicts=%d", n-1, winners, conflicts)
	}

	// Verify GetUnit and ListUnits both expose the winning checkout lease.
	got, err := st.GetUnit(ctx, uid)
	if err != nil {
		t.Fatalf("GetUnit: %v", err)
	}
	co, ok := got.Value("checkout").(*pyjson.Object)
	if !ok || pyjson.Str(co.Value("session_id")) != winners[0] {
		t.Fatalf("GetUnit checkout = %v, want winner %s", got.Value("checkout"), winners[0])
	}
	listed, err := st.ListUnits(ctx, Filters{Types: []any{"task"}}, false)
	if err != nil {
		t.Fatalf("ListUnits: %v", err)
	}
	units := listed.Value("items").([]*pyjson.Object)
	if len(units) != 1 {
		t.Fatalf("ListUnits count = %d, want 1", len(units))
	}
	listCo, ok := units[0].Value("checkout").(*pyjson.Object)
	if !ok || pyjson.Str(listCo.Value("session_id")) != winners[0] {
		t.Fatalf("ListUnits checkout = %v, want winner %s", units[0].Value("checkout"), winners[0])
	}
}

func TestCheckoutIdempotentExpiryDeadSessionAndRelease(t *testing.T) {
	ctx := context.Background()
	st := openCheckoutTestStore(t)
	now := time.Date(2026, 12, 18, 2, 0, 0, 0, time.UTC)
	prevWall := clock.Wall
	clock.Wall = func() time.Time { return now }
	t.Cleanup(func() { clock.Wall = prevWall })

	unit, err := st.CreateUnit(ctx, pyjson.NewObject("type", "task", "title", "Lease lifecycle", "status", "active"), "user", Who{})
	if err != nil {
		t.Fatalf("CreateUnit: %v", err)
	}
	uid := pyjson.Str(unit.Value("uid"))
	aliveSet := map[string]bool{"s_a": true, "s_b": true, "s_c": true}
	aliveFn := func(sid string, managed bool) bool {
		if !managed {
			return true
		}
		return aliveSet[sid]
	}

	// 1. Initial acquire by s_a.
	res, err := st.CheckoutUnit(ctx, uid, CheckoutReq{
		SessionID: "s_a", ManagedSession: true, Actor: "agent:a", RunID: "r1", Note: "initial", TTL: 5 * time.Minute,
	}, aliveFn)
	if err != nil {
		t.Fatalf("CheckoutUnit s_a: %v", err)
	}
	if res.Renewed || res.Reclaimed || res.Lease.SessionID != "s_a" {
		t.Fatalf("unexpected initial checkout result: %+v", res)
	}

	// 2. Idempotent re-checkout by s_a extends TTL.
	now = now.Add(2 * time.Minute)
	res2, err := st.CheckoutUnit(ctx, uid, CheckoutReq{
		SessionID: "s_a", ManagedSession: true, Actor: "agent:a", TTL: 10 * time.Minute,
	}, aliveFn)
	if err != nil {
		t.Fatalf("re-checkout s_a: %v", err)
	}
	if !res2.Renewed || res2.Reclaimed || res2.Lease.RunID != "r1" || res2.Lease.Note != "initial" {
		t.Fatalf("expected idempotent renewal keeping run/note, got %+v", res2)
	}

	// 3. Competing live s_b gets CheckoutConflictError and cannot non-force release.
	if _, err := st.CheckoutUnit(ctx, uid, CheckoutReq{SessionID: "s_b", ManagedSession: true, Actor: "agent:b"}, aliveFn); err == nil {
		t.Fatalf("expected conflict for s_b")
	} else {
		var ce *CheckoutConflictError
		if !errors.As(err, &ce) || ce.Holder.SessionID != "s_a" {
			t.Fatalf("expected CheckoutConflictError held by s_a, got %v", err)
		}
	}
	if _, err := st.ReleaseUnit(ctx, uid, "s_b", "agent:b", false, aliveFn); err == nil {
		t.Fatalf("expected non-holder release to fail with conflict")
	}

	// 4. Dead managed session s_a is reclaimed immediately BEFORE TTL expiry.
	aliveSet["s_a"] = false
	res3, err := st.CheckoutUnit(ctx, uid, CheckoutReq{
		SessionID: "s_b", ManagedSession: true, Actor: "agent:b", TTL: 5 * time.Minute,
	}, aliveFn)
	if err != nil {
		t.Fatalf("dead-session reclaim by s_b: %v", err)
	}
	if !res3.Reclaimed || res3.ReclaimReason != "dead_session" || res3.ReclaimedFrom == nil || res3.ReclaimedFrom.SessionID != "s_a" {
		t.Fatalf("expected dead_session reclaim from s_a, got %+v", res3)
	}

	// 5. Expiry reclaim after advancing wall clock past TTL.
	now = now.Add(6 * time.Minute)
	if got, err := st.GetCheckout(ctx, uid); err != nil || got != nil {
		t.Fatalf("expired lease should not be active: got=%+v err=%v", got, err)
	}
	res4, err := st.CheckoutUnit(ctx, uid, CheckoutReq{
		SessionID: "s_ext", ManagedSession: false, Actor: "agent:ext", TTL: 5 * time.Minute,
	}, aliveFn)
	if err != nil {
		t.Fatalf("expired reclaim by s_ext: %v", err)
	}
	if !res4.Reclaimed || res4.ReclaimReason != "expired" {
		t.Fatalf("expected expired reclaim, got %+v", res4)
	}

	// 6. Unmanaged session is NOT falsely reclaimed while unexpired.
	if _, err := st.CheckoutUnit(ctx, uid, CheckoutReq{
		SessionID: "s_c", ManagedSession: true, Actor: "agent:c", TTL: 5 * time.Minute,
	}, aliveFn); err == nil {
		t.Fatalf("expected conflict against active unmanaged lease")
	}

	// 7. Force-release clears lease cleanly regardless of holder.
	rel, err := st.ReleaseUnit(ctx, uid, "", "human:admin", true, aliveFn)
	if err != nil || !rel.Released || !rel.Forced || rel.Previous == nil || rel.Previous.SessionID != "s_ext" {
		t.Fatalf("unexpected force release: %+v err=%v", rel, err)
	}
	gotUnit, err := st.GetUnit(ctx, uid)
	if err != nil {
		t.Fatalf("GetUnit after release: %v", err)
	}
	if gotUnit.Value("checkout") != nil {
		t.Fatalf("expected checkout omitted after release, got %v", gotUnit.Value("checkout"))
	}
}

func BenchmarkCheckoutUnit(b *testing.B) {
	ctx := context.Background()
	dir := b.TempDir()
	manifest := NewManifest(pyjson.NewObject("id", "prj_bench", "name", "ARK_Develop"))
	st, err := Open(dir, manifest, 4)
	if err != nil {
		b.Fatalf("Open: %v", err)
	}
	b.Cleanup(func() { _ = st.Close() })
	unit, err := st.CreateUnit(ctx, pyjson.NewObject("type", "task", "title", "Bench target", "status", "active"), "user", Who{})
	if err != nil {
		b.Fatalf("CreateUnit: %v", err)
	}
	uid := pyjson.Str(unit.Value("uid"))
	req := CheckoutReq{SessionID: "s_bench_01", ManagedSession: true, Actor: "agent:bench", TTL: 10 * time.Minute}
	alive := func(string, bool) bool { return true }
	if _, err := st.CheckoutUnit(ctx, uid, req, alive); err != nil {
		b.Fatalf("warm CheckoutUnit: %v", err)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := st.CheckoutUnit(ctx, uid, req, alive); err != nil {
			b.Fatalf("CheckoutUnit: %v", err)
		}
	}
}
