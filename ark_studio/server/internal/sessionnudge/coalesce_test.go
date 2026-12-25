// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

package sessionnudge

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestCoalescerBurstMergeBoundedRetryAndFormat(t *testing.T) {
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	c := NewCoalescer(10 * time.Second)
	c.Now = func() time.Time { return now }
	c.RetryDelay = 15 * time.Second

	for i := 1; i <= 5; i++ {
		cnt := c.Add(BurstEvent{
			SessionID: "s_code_1",
			ProjectID: "prj_1",
			UnitUID:   "T-0763",
			Kind:      "comment",
			Summary:   fmt.Sprintf("Comment #%d", i),
			At:        now,
		})
		if cnt != i {
			t.Fatalf("Add #%d: got count %d, want %d", i, cnt, i)
		}
		now = now.Add(time.Second)
	}
	if c.PendingCount() != 1 {
		t.Fatalf("expected 1 coalesced bucket, got %d", c.PendingCount())
	}
	// Before window elapses: nothing flushes.
	if got := c.FlushReady(); len(got) != 0 {
		t.Fatalf("expected 0 flushed before window elapses, got %d", len(got))
	}
	now = now.Add(10 * time.Second)
	flushed := c.FlushReady()
	if len(flushed) != 1 || len(flushed[0].Events) != 5 {
		t.Fatalf("expected 1 flushed batch with 5 events, got %+v", flushed)
	}
	msg := FormatBatch(flushed[0])
	if !strings.Contains(msg, "5 event(s) merged") || !strings.Contains(msg, "Comment #5") {
		t.Fatalf("unexpected FormatBatch output:\n%s", msg)
	}

	// Bounded transient retries: max 2 retries, merging in-flight arrivals; 3rd failure drops.
	batch := flushed[0]
	if !c.RecordFailure(batch, errors.New("net reset 1")) {
		t.Fatal("1st failure should requeue")
	}
	c.Add(BurstEvent{SessionID: "s_code_1", ProjectID: "prj_1", UnitUID: "T-0763", Summary: "In-flight #6", At: now})
	now = now.Add(20 * time.Second)
	retry1 := c.FlushReady()
	if len(retry1) != 1 || len(retry1[0].Events) != 6 || retry1[0].Attempts != 1 {
		t.Fatalf("retry 1 should include in-flight event: %+v", retry1)
	}
	if !c.RecordFailure(retry1[0], errors.New("net reset 2")) {
		t.Fatal("2nd failure should requeue")
	}
	now = now.Add(35 * time.Second)
	retry2 := c.FlushReady()
	if len(retry2) != 1 || retry2[0].Attempts != 2 {
		t.Fatalf("expected retry 2 batch, got %+v", retry2)
	}
	if c.RecordFailure(retry2[0], errors.New("net reset 3")) {
		t.Fatal("3rd failure must drop batch after exhausting MaxTransientRetry")
	}
	if c.DroppedCount() != 1 || c.PendingCount() != 0 {
		t.Fatalf("want dropped=1 pending=0, got dropped=%d pending=%d", c.DroppedCount(), c.PendingCount())
	}
}
