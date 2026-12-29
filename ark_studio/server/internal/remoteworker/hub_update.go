// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package remoteworker

// Live worker hot-update (worker.update / worker.updated) and backward-compatible
// legacy derived-ID redirects (legacy_ids -> primary worker ID) on Hub.

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

func (h *Hub) resolveWorkerIDLocked(rawID string) string {
	id := rawID
	for i := 0; i < 8; i++ {
		next, ok := h.legacyRedirect[id]
		if !ok || next == "" || next == id {
			break
		}
		id = next
	}
	return id
}

// registerLegacyIDsLocked safely redirects offline ghost worker IDs owned by
// the same user to primaryID. Any legacy ID owned by a different user or
// currently online is refused (never hijacked).
func (h *Hub) registerLegacyIDsLocked(primaryID, owner string, legacyIDs []string) []string {
	if h.legacyRedirect == nil {
		h.legacyRedirect = map[string]string{}
	}
	clean := dedupStrings(legacyIDs)
	var accepted []string
	for _, lid := range clean {
		if lid == "" || lid == primaryID {
			continue
		}
		if existing, ok := h.workers[lid]; ok {
			existing.mu.Lock()
			eOwner := existing.owner
			eOnline := existing.online
			existing.mu.Unlock()
			if eOwner != owner || eOnline {
				continue
			}
			delete(h.workers, lid)
		}
		if curTarget, mapped := h.legacyRedirect[lid]; mapped && curTarget != primaryID {
			if targetW, ok := h.workers[curTarget]; ok {
				targetW.mu.Lock()
				tOwner := targetW.owner
				tOnline := targetW.online
				targetW.mu.Unlock()
				if tOwner != owner || tOnline {
					continue
				}
			}
		}
		h.legacyRedirect[lid] = primaryID
		accepted = append(accepted, lid)
	}
	return accepted
}

func (h *Hub) removeLegacyRedirectsLocked(primaryID string) {
	for lid, target := range h.legacyRedirect {
		if target == primaryID {
			delete(h.legacyRedirect, lid)
		}
	}
}

func (h *Hub) canAttachLegacyIDLocked(id, owner string) bool {
	if targetID, mapped := h.legacyRedirect[id]; mapped && targetID != id {
		if targetW, ok := h.workers[targetID]; ok {
			targetW.mu.Lock()
			tOwner := targetW.owner
			targetW.mu.Unlock()
			if tOwner != owner {
				return false
			}
		}
	}
	return true
}

func (h *Hub) runMirrorWatchLoop(ctx context.Context, w *workerState, stopCh <-chan struct{}) {
	interval := h.syncInterval
	timer := time.NewTimer(interval)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-stopCh:
			return
		case <-timer.C:
			w.mu.Lock()
			ready, ro, m := w.reconciled, w.readOnly, w.mirror
			w.mu.Unlock()
			pushed := false
			if ready && !ro && m != nil {
				if changed, deleted, err := m.Diff(); err == nil {
					for _, meta := range changed {
						if put, err := m.ReadForPut(meta.Path); err == nil && w.enqueue(MsgSyncPut, "", put) == nil {
							pushed = true
						}
					}
					for _, rel := range deleted {
						if w.enqueue(MsgSyncDelete, "", SyncDeletePayload{Path: rel}) == nil {
							pushed = true
						}
					}
					if pushed {
						w.mu.Lock()
						w.lastSyncAt = time.Now()
						w.mu.Unlock()
					}
				}
			}
			interval = nextWatchInterval(h.syncInterval, interval, pushed)
			timer.Reset(interval)
		}
	}
}

func (h *Hub) handleWorkerUpdate(w *workerState, in Envelope) {
	var upd WorkerUpdatePayload
	if err := json.Unmarshal(in.Payload, &upd); err != nil {
		_ = w.enqueue(MsgWorkerUpdated, in.ID, WorkerUpdatedPayload{OK: false, Error: "invalid worker.update payload"})
		return
	}
	w.mu.Lock()
	workerID := w.id
	owner := w.owner
	curMode := w.mode
	curMirrorDir := w.mirrorDir
	curRootName := w.rootName
	w.mu.Unlock()

	nextMode := curMode
	if upd.Mode != "" {
		m, err := normalizeMode(upd.Mode)
		if err != nil {
			_ = w.enqueue(MsgWorkerUpdated, in.ID, WorkerUpdatedPayload{OK: false, WorkerID: workerID, Error: err.Error()})
			return
		}
		nextMode = m
	}

	nextMirrorDir := ""
	if upd.MirrorEnabled && nextMode != ModeCompute && nextMode != ModeDevice {
		nextMirrorDir = filepath.Join(h.mirrorRoot, owner, workerID)
		if err := os.MkdirAll(nextMirrorDir, 0o755); err != nil {
			_ = w.enqueue(MsgWorkerUpdated, in.ID, WorkerUpdatedPayload{OK: false, WorkerID: workerID, Error: err.Error()})
			return
		}
	}

	cleanRoots := canonicalizeWorkRoots(upd.WorkRoots)

	var acceptedLegacy []string
	if len(upd.LegacyIDs) > 0 {
		h.mu.Lock()
		acceptedLegacy = h.registerLegacyIDsLocked(workerID, owner, upd.LegacyIDs)
		h.mu.Unlock()
	}

	w.mu.Lock()
	w.mode = nextMode
	w.allowUnrestrictedFS = upd.AllowUnrestrictedFS
	w.allowExec = upd.AllowExec
	w.readOnly = upd.ReadOnly
	if upd.Capabilities != nil {
		cp := cloneCapabilities(upd.Capabilities)
		cp.WorkRoots = append([]string(nil), cleanRoots...)
		w.capabilities = cp
	} else {
		if w.capabilities == nil {
			w.capabilities = &ComputeCapabilities{}
		}
		w.capabilities.WorkRoots = append([]string(nil), cleanRoots...)
	}
	if len(acceptedLegacy) > 0 {
		merged := append(append([]string(nil), w.legacyIDs...), acceptedLegacy...)
		w.legacyIDs = dedupStrings(merged)
	}
	rootChanged := curRootName != upd.RootName
	w.rootName = upd.RootName
	if nextMirrorDir == "" {
		w.mirrorDir = ""
		w.mirror = nil
		w.reconciled = false
	} else if curMirrorDir != nextMirrorDir || w.mirror == nil || w.mirror.Root != nextMirrorDir {
		w.mirrorDir = nextMirrorDir
		w.mirror = NewMirrorEngine(nextMirrorDir)
		if h.syncInterval >= 500*time.Millisecond {
			w.mirror.MinScanInterval = h.syncInterval
		}
		w.reconciled = false
	} else if rootChanged {
		// Wait for the client's authoritative manifest before pushing server edits
		// to the newly promoted primary mirror directory.
		w.reconciled = false
	}
	ack := WorkerUpdatedPayload{
		OK:                  true,
		WorkerID:            w.id,
		MirrorDir:           w.mirrorDir,
		Mode:                w.mode,
		WorkRoots:           append([]string(nil), cleanRoots...),
		AllowUnrestrictedFS: w.allowUnrestrictedFS,
		AllowExec:           w.allowExec,
		ReadOnly:            w.readOnly,
	}
	w.mu.Unlock()

	h.saveRegistry()
	_ = w.enqueue(MsgWorkerUpdated, in.ID, ack)
}
