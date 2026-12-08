// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// One session per launch request (2026-11-30).  A slow POST
// /api/agent-sessions (a full-access start first takes a black-box
// snapshot) let a second click of 启动会话 start a second session with the
// same title.  The launcher now sends a client_request_id that stays the
// same for every click of one dialog; the same person, project and id
// within launchOnceWindow get the session the first request started.  A
// request that arrives while the first is still starting waits for it.

import (
	"regexp"
	"sync"
	"time"
)

const launchOnceWindow = 10 * time.Minute

var reClientRequestID = regexp.MustCompile(`\A[A-Za-z0-9._:-]{8,80}\z`)

type launchOnce struct {
	mu      sync.Mutex
	entries map[string]*launchEntry
}

type launchEntry struct {
	done chan struct{}
	id   string // the started session; "" while starting or after a failure
	at   time.Time
}

// claim returns the entry for key and whether this caller starts the
// session.  A caller that does not start waits on entry.done, then reads
// entry.id (empty: the first attempt failed, so it claims again).
func (l *launchOnce) claim(key string, now time.Time) (*launchEntry, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.entries == nil {
		l.entries = map[string]*launchEntry{}
	}
	for k, e := range l.entries {
		if e.id != "" && now.Sub(e.at) > launchOnceWindow {
			delete(l.entries, k)
		}
	}
	if e := l.entries[key]; e != nil {
		return e, false
	}
	e := &launchEntry{done: make(chan struct{}), at: now}
	l.entries[key] = e
	return e, true
}

// finish records the started session (id "" = the start failed, the key is
// free again) and releases the waiting requests.
func (l *launchOnce) finish(key string, e *launchEntry, id string, now time.Time) {
	l.mu.Lock()
	if id == "" {
		if l.entries[key] == e {
			delete(l.entries, key)
		}
	} else {
		e.id, e.at = id, now
	}
	l.mu.Unlock()
	close(e.done)
}
