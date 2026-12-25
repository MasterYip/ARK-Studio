// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

package heartbeat

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestBurstFiveEventsCoalesceIntoOneWake(t *testing.T) {
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	var delivered []string
	q := NewQueue(Deps{
		Now: func() time.Time { return now },
		Deliver: func(_ context.Context, _ WakeEntry, merged string) error {
			delivered = append(delivered, merged)
			return nil
		},
	})

	for i := 1; i <= 5; i++ {
		_, coalesced := q.Enqueue(WakeRequest{
			ProjectID:      "prj_1",
			SessionID:      "s_code_1",
			UnitUID:        "T-0763",
			Source:         "comment",
			Summary:        fmt.Sprintf("Review comment #%d on T-0763", i),
			Prompt:         "Handle review updates.",
			CoalesceWindow: 10 * time.Second,
		})
		if i == 1 && coalesced {
			t.Fatal("first event must not report coalesced=true")
		}
		if i > 1 && !coalesced {
			t.Fatalf("event #%d should have coalesced into pending entry", i)
		}
		now = now.Add(1 * time.Second)
	}

	if pend := q.Pending("prj_1"); len(pend) != 1 || pend[0].CoalescedCount != 5 {
		t.Fatalf("want 1 pending entry with CoalescedCount=5, got %+v", pend)
	}

	// Before coalesce window expires: 0 deliveries.
	if st := q.Drain(context.Background()); st.Delivered != 0 || len(delivered) != 0 {
		t.Fatalf("should not deliver before coalesce window elapses: %+v", st)
	}

	// Advance past coalesce window: 5 events flush as exactly 1 wake payload.
	now = now.Add(20 * time.Second)
	st := q.Drain(context.Background())
	if st.Delivered != 1 || len(delivered) != 1 {
		t.Fatalf("want 1 merged delivery, got stats=%+v len=%d", st, len(delivered))
	}
	for i := 1; i <= 5; i++ {
		want := fmt.Sprintf("Review comment #%d", i)
		if !strings.Contains(delivered[0], want) {
			t.Errorf("merged wake missing %q:\n%s", want, delivered[0])
		}
	}
}

func TestBoundedTransientRetriesMaxTwo(t *testing.T) {
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	attempts := 0
	q := NewQueue(Deps{
		Now:          func() time.Time { return now },
		RetryBackoff: 10 * time.Second,
		Deliver: func(_ context.Context, _ WakeEntry, _ string) error {
			attempts++
			return errors.New("transient transport reset")
		},
	})
	q.Enqueue(WakeRequest{
		ProjectID: "prj_1", SessionID: "s_1", UnitUID: "T-1",
		Prompt: "ping", CoalesceWindow: -1,
	})

	// Attempt 1 (initial) -> retry #1 scheduled.
	st1 := q.Drain(context.Background())
	if attempts != 1 || st1.Retried != 1 || st1.Dead != 0 {
		t.Fatalf("attempt 1: attempts=%d stats=%+v", attempts, st1)
	}
	// Attempt 2 (retry 1) -> retry #2 scheduled.
	now = now.Add(15 * time.Second)
	st2 := q.Drain(context.Background())
	if attempts != 2 || st2.Retried != 1 || st2.Dead != 0 {
		t.Fatalf("attempt 2: attempts=%d stats=%+v", attempts, st2)
	}
	// Attempt 3 (retry 2, final) -> transitions to dead (max 2 retries = 3 total attempts).
	now = now.Add(30 * time.Second)
	st3 := q.Drain(context.Background())
	if attempts != 3 || st3.Dead != 1 || len(q.Pending("prj_1")) != 0 {
		t.Fatalf("attempt 3 should transition to dead: attempts=%d stats=%+v pending=%d", attempts, st3, len(q.Pending("prj_1")))
	}
	// Further drains never retry again.
	now = now.Add(time.Hour)
	q.Drain(context.Background())
	if attempts != 3 {
		t.Fatalf("dead entry must never retry again: attempts=%d", attempts)
	}
}

func TestCheckoutLockDeferBudgetDropAndPersistence(t *testing.T) {
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	persist := filepath.Join(t.TempDir(), "hb.json")
	var mu sync.Mutex
	locked := true
	budgetOK := true
	delivered := 0

	makeQ := func() *Queue {
		return NewQueue(Deps{
			Now:         func() time.Time { return now },
			PersistPath: persist,
			CheckCheckout: func(_ context.Context, _ WakeEntry) GateResult {
				mu.Lock()
				defer mu.Unlock()
				if locked {
					return GateResult{Allowed: false, Defer: true, DeferFor: 20 * time.Second, Reason: "unit_checked_out"}
				}
				return GateResult{Allowed: true}
			},
			CheckBudget: func(_ context.Context, _ WakeEntry) GateResult {
				mu.Lock()
				defer mu.Unlock()
				if !budgetOK {
					return GateResult{Allowed: false, Drop: true, Reason: "budget_hard_limit"}
				}
				return GateResult{Allowed: true}
			},
			Deliver: func(_ context.Context, _ WakeEntry, _ string) error {
				delivered++
				return nil
			},
		})
	}

	q := makeQ()
	q.Enqueue(WakeRequest{ProjectID: "prj_1", SessionID: "s_1", UnitUID: "T-2", Prompt: "work", CoalesceWindow: -1})

	// Checkout conflict defers without burning retry attempts.
	st := q.Drain(context.Background())
	if st.Deferred != 1 || delivered != 0 {
		t.Fatalf("expected defer on checkout conflict: %+v", st)
	}
	// Reload from disk -> entry survives restart.
	q2 := makeQ()
	if len(q2.Pending("prj_1")) != 1 {
		t.Fatalf("expected persisted deferred entry after reload, got %d", len(q2.Pending("prj_1")))
	}
	// Release lock & advance time -> delivers cleanly.
	mu.Lock()
	locked = false
	mu.Unlock()
	now = now.Add(25 * time.Second)
	st2 := q2.Drain(context.Background())
	if st2.Delivered != 1 || delivered != 1 {
		t.Fatalf("expected delivery after lock release: %+v delivered=%d", st2, delivered)
	}

	// Hard budget limit drops wake without calling Deliver.
	mu.Lock()
	budgetOK = false
	mu.Unlock()
	q2.Enqueue(WakeRequest{ProjectID: "prj_1", SessionID: "s_1", UnitUID: "T-3", Prompt: "expensive", CoalesceWindow: -1})
	st3 := q2.Drain(context.Background())
	if st3.Dropped != 1 || delivered != 1 {
		t.Fatalf("expected drop on budget hard limit: %+v delivered=%d", st3, delivered)
	}
}
