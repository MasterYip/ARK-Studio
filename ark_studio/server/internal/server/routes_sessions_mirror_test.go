// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestSessionMirrorQueueNonBlocking(t *testing.T) {
	t.Parallel()
	var q sessionMirrorQueue
	started := make(chan struct{})
	release := make(chan struct{})
	done := make(chan struct{})

	t0 := time.Now()
	q.schedule("/proj/a", "/sess/nonblock", func(proj, dir string) {
		close(started)
		<-release
		close(done)
	})
	if elapsed := time.Since(t0); elapsed > 200*time.Millisecond {
		t.Fatalf("schedule blocked caller for %v", elapsed)
	}

	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("mirrorFn did not start")
	}

	select {
	case <-done:
		t.Fatal("mirrorFn should still be blocked on release")
	default:
	}

	close(release)
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("mirrorFn did not finish after release")
	}
	q.cancelAndWait("/sess/nonblock")
}

func TestSessionMirrorQueueCoalescesBurst(t *testing.T) {
	t.Parallel()
	var q sessionMirrorQueue
	var calls atomic.Int32
	firstStarted := make(chan struct{})
	releaseFirst := make(chan struct{})
	secondDone := make(chan struct{})

	var mu sync.Mutex
	var seenProjects []string

	mirrorFn := func(proj, dir string) {
		n := calls.Add(1)
		mu.Lock()
		seenProjects = append(seenProjects, proj)
		mu.Unlock()
		if n == 1 {
			close(firstStarted)
			<-releaseFirst
			return
		}
		if n == 2 {
			close(secondDone)
		}
	}

	q.schedule("/proj/0", "/sess/burst", mirrorFn)
	select {
	case <-firstStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("first mirror run did not start")
	}

	// Burst concurrent schedules for the same folder while run #1 is in flight.
	var wg sync.WaitGroup
	for i := 1; i <= 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			q.schedule("/proj/mid", "/sess/burst", mirrorFn)
		}()
	}
	wg.Wait()
	// Final update before releasing run #1 should win as the pending projectPath.
	q.schedule("/proj/final", "/sess/burst", mirrorFn)

	// A different folder must not be blocked by /sess/burst.
	otherDone := make(chan struct{})
	q.schedule("/proj/other", "/sess/other", func(proj, dir string) {
		close(otherDone)
	})
	select {
	case <-otherDone:
	case <-time.After(2 * time.Second):
		t.Fatal("independent folder was blocked by /sess/burst")
	}

	close(releaseFirst)
	select {
	case <-secondDone:
	case <-time.After(2 * time.Second):
		t.Fatal("coalesced follow-up mirror run did not execute")
	}
	// Wait for the worker goroutine to clean up inFlight.
	q.cancelAndWait("/sess/burst")
	q.cancelAndWait("/sess/other")

	if got := calls.Load(); got != 2 {
		t.Fatalf("mirrorFn calls = %d, want 2 (1 initial + 1 coalesced follow-up)", got)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(seenProjects) != 2 || seenProjects[0] != "/proj/0" || seenProjects[1] != "/proj/final" {
		t.Fatalf("seenProjects = %v, want [/proj/0 /proj/final]", seenProjects)
	}
}

func TestSessionMirrorQueueCancelAndWait(t *testing.T) {
	t.Parallel()
	var q sessionMirrorQueue
	// Calling cancelAndWait on an unknown folder (and zero-value queue) must return immediately.
	q.cancelAndWait("/sess/missing")

	var calls atomic.Int32
	var firstFinished atomic.Bool
	started := make(chan struct{})
	release := make(chan struct{})

	mirrorFn := func(proj, dir string) {
		n := calls.Add(1)
		if n == 1 {
			close(started)
			<-release
			firstFinished.Store(true)
		}
	}

	q.schedule("/proj/1", "/sess/cancel", mirrorFn)
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("in-flight mirror did not start")
	}

	// Queue several pending updates that cancelAndWait must drop.
	for i := 0; i < 5; i++ {
		q.schedule("/proj/pending", "/sess/cancel", mirrorFn)
	}

	waitDone := make(chan struct{})
	go func() {
		q.cancelAndWait("/sess/cancel")
		close(waitDone)
	}()

	// Wait until cancelAndWait has cleared pending while in-flight is still blocked.
	deadline := time.Now().Add(2 * time.Second)
	for {
		q.mu.Lock()
		_, hasPending := q.pending["/sess/cancel"]
		q.mu.Unlock()
		if !hasPending {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("cancelAndWait did not drop pending work")
		}
		time.Sleep(5 * time.Millisecond)
	}

	select {
	case <-waitDone:
		t.Fatal("cancelAndWait returned before in-flight mirror finished")
	default:
	}

	close(release)
	select {
	case <-waitDone:
	case <-time.After(2 * time.Second):
		t.Fatal("cancelAndWait did not return after in-flight mirror finished")
	}

	if !firstFinished.Load() {
		t.Fatal("cancelAndWait returned before in-flight mirror completed")
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("mirrorFn calls = %d, want 1 (queued pending work should be dropped)", got)
	}
}
