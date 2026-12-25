// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package store

// Go only (T-0759 / P0-1): transactional atomic task checkout locks.
//
// unit_leases holds at most one active lease per unit.  Acquiring or renewing
// a lease executes inside Store.write (SQLite serialized transaction), so
// concurrent checkout attempts on the same unit resolve deterministically:
// exactly one caller wins and every competing live session receives a typed
// *CheckoutConflictError (mapped to HTTP 409 UNIT_CHECKED_OUT by the server).
//
// Expired leases and leases whose owning ARK-managed session is no longer
// alive (via LeaseAliveFunc) are automatically reclaimed inside the checkout
// transaction.  Like unit_assignments and review_rounds, unit_leases is
// created lazily on first write so untouched projects keep the frozen schema.

import (
	"context"
	"fmt"
	"strings"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/platform/clock"
	"arkstudio/go/internal/sqlitedb"
)

const (
	// DefaultCheckoutTTL is the lease duration when a caller omits ttl_seconds.
	DefaultCheckoutTTL = 30 * time.Minute
	// MinCheckoutTTL is the shortest lease duration accepted over HTTP/store.
	MinCheckoutTTL = 10 * time.Second
	// MaxCheckoutTTL is the longest lease duration accepted over HTTP/store.
	MaxCheckoutTTL = 24 * time.Hour

	checkoutTimeLayout = "2006-01-02T15:04:05Z"
	maxCheckoutNote    = 240
	maxCheckoutID      = 120
)

const unitLeasesSchema = `CREATE TABLE IF NOT EXISTS unit_leases(
  unit_id INTEGER PRIMARY KEY REFERENCES units(id) ON DELETE CASCADE,
  session_id TEXT NOT NULL,
  managed_session INTEGER NOT NULL DEFAULT 0,
  actor TEXT NOT NULL DEFAULT '',
  run_id TEXT NOT NULL DEFAULT '',
  note TEXT NOT NULL DEFAULT '',
  acquired_at TEXT NOT NULL,
  renewed_at TEXT NOT NULL,
  expires_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS unit_leases_expires ON unit_leases(expires_at);
CREATE INDEX IF NOT EXISTS unit_leases_session ON unit_leases(session_id);`

// LeaseAliveFunc reports whether a checkout holder session is still alive.
// It is consulted only when managed is true (a server-managed ARK session).
type LeaseAliveFunc func(sessionID string, managed bool) bool

// CheckoutLease is one active (or recently expired/released) unit checkout lock.
type CheckoutLease struct {
	UnitID           int64
	UnitUID          string
	SessionID        string
	ManagedSession   bool
	Actor            string
	RunID            string
	Note             string
	AcquiredAt       string
	RenewedAt        string
	ExpiresAt        string
	RemainingSeconds int64
}

// Object encodes CheckoutLease as a pyjson.Object for HTTP and unit payloads.
func (l CheckoutLease) Object() *pyjson.Object {
	o := pyjson.NewObject(
		"unit_uid", l.UnitUID,
		"session_id", l.SessionID,
		"managed_session", l.ManagedSession,
		"actor", l.Actor,
		"acquired_at", l.AcquiredAt,
		"renewed_at", l.RenewedAt,
		"expires_at", l.ExpiresAt,
		"remaining_seconds", l.RemainingSeconds,
	)
	if l.RunID != "" {
		o.Set("run_id", l.RunID)
	}
	if l.Note != "" {
		o.Set("note", l.Note)
	}
	return o
}

// CheckoutReq specifies a checkout acquisition or renewal request.
type CheckoutReq struct {
	SessionID      string
	ManagedSession bool
	Actor          string
	RunID          string
	Note           string
	TTL            time.Duration
}

// CheckoutResult is returned by Store.CheckoutUnit on success.
type CheckoutResult struct {
	Lease         CheckoutLease
	Renewed       bool
	Reclaimed     bool
	ReclaimReason string // "expired" | "dead_session" | ""
	ReclaimedFrom *CheckoutLease
}

// ReleaseResult is returned by Store.ReleaseUnit on success.
type ReleaseResult struct {
	UnitUID  string
	Released bool
	Forced   bool
	Previous *CheckoutLease
}

// CheckoutConflictError indicates another live session holds an active lease.
type CheckoutConflictError struct {
	UnitUID string
	Holder  CheckoutLease
}

func (e *CheckoutConflictError) Error() string {
	return fmt.Sprintf("unit %s is already checked out by session %s until %s",
		e.UnitUID, e.Holder.SessionID, e.Holder.ExpiresAt)
}

func hasUnitLeasesTable(ctx context.Context, q sqlitedb.Querier) (bool, error) {
	_, ok, err := sqlitedb.QueryOne(ctx, q, "SELECT 1 FROM sqlite_master WHERE type='table' AND name='unit_leases'")
	return ok, err
}

func ensureUnitLeasesTable(ctx context.Context, q sqlitedb.Querier) error {
	_, err := q.ExecContext(ctx, unitLeasesSchema)
	return err
}

func parseCheckoutTime(raw string) (time.Time, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}, false
	}
	if ts, err := time.Parse(time.RFC3339Nano, raw); err == nil {
		return ts.UTC(), true
	}
	if ts, err := time.Parse(checkoutTimeLayout, raw); err == nil {
		return ts.UTC(), true
	}
	return time.Time{}, false
}

func leaseFromRow(r sqlitedb.Row, unitUID string, now time.Time) CheckoutLease {
	expStr := r.Str("expires_at")
	var rem int64
	if exp, ok := parseCheckoutTime(expStr); ok {
		sec := int64(exp.Sub(now).Seconds())
		if sec > 0 {
			rem = sec
		}
	}
	return CheckoutLease{
		UnitID:           r.Int("unit_id"),
		UnitUID:          unitUID,
		SessionID:        r.Str("session_id"),
		ManagedSession:   r.Int("managed_session") != 0,
		Actor:            r.Str("actor"),
		RunID:            r.Str("run_id"),
		Note:             r.Str("note"),
		AcquiredAt:       r.Str("acquired_at"),
		RenewedAt:        r.Str("renewed_at"),
		ExpiresAt:        expStr,
		RemainingSeconds: rem,
	}
}

func leaseExpired(l CheckoutLease, now time.Time) bool {
	exp, ok := parseCheckoutTime(l.ExpiresAt)
	if !ok {
		return true
	}
	return !exp.After(now)
}

func leaseReclaimReason(l CheckoutLease, now time.Time, alive LeaseAliveFunc) string {
	if leaseExpired(l, now) {
		return "expired"
	}
	if l.ManagedSession && alive != nil && l.SessionID != "" && !alive(l.SessionID, true) {
		return "dead_session"
	}
	return ""
}

// LeaseReclaimReason reports why an existing checkout lease can be reclaimed
// ("expired" or "dead_session"), or "" when it is still live and active.
func LeaseReclaimReason(l CheckoutLease, now time.Time, alive LeaseAliveFunc) string {
	return leaseReclaimReason(l, now, alive)
}

func shouldAutoReleaseStatus(status string) bool {
	return status == "done" || status == "review" || status == "blocked"
}

func autoClearCheckoutForStatus(ctx context.Context, w *wtx, unitID int64, unitUID, status, actor string) error {
	if !shouldAutoReleaseStatus(status) {
		return nil
	}
	return clearCheckoutInTx(ctx, w, unitID, unitUID, actor, "status_"+status)
}

func logUpdateAndAutoRelease(ctx context.Context, w *wtx, actor string, unitID int64, unitUID, status string, detail *pyjson.Object) error {
	if err := w.log(actor, "unit.update", unitID, detail); err != nil {
		return err
	}
	return autoClearCheckoutForStatus(ctx, w, unitID, unitUID, status, actor)
}

func clearCheckoutOnArchive(ctx context.Context, w *wtx, row sqlitedb.Row, actor string, links []sqlitedb.Row) error {
	if err := clearCheckoutInTx(ctx, w, row.Int("id"), row.Str("uid"), actor, "archived"); err != nil {
		return err
	}
	return w.log(actor, "unit.archive", row.Int("id"), pyjson.NewObject("uid", row.Get("uid"),
		"title", row.Get("title"), "links_deleted", int64(len(links)), "links", trashLinks(links)))
}

// clearCheckoutInTx atomically removes any checkout lease on unitID inside an
// active Store.write transaction (used when a unit finishes, enters review/blocked,
// or is archived so forgotten locks never linger).
func clearCheckoutInTx(ctx context.Context, w *wtx, unitID int64, unitUID, actor, reason string) error {
	has, err := hasUnitLeasesTable(ctx, w.q)
	if err != nil || !has {
		return err
	}
	prevRow, exists, err := sqlitedb.QueryOne(ctx, w.q, "SELECT * FROM unit_leases WHERE unit_id=?", unitID)
	if err != nil || !exists {
		return err
	}
	if _, err := w.q.ExecContext(ctx, "DELETE FROM unit_leases WHERE unit_id=?", unitID); err != nil {
		return err
	}
	prev := leaseFromRow(prevRow, unitUID, clock.Now().UTC())
	w.units = append(w.units, unitID)
	return w.log(actor, "unit.release", unitID, pyjson.NewObject(
		"uid", unitUID,
		"auto", true,
		"auto_reason", reason,
		"previous_session", prev.SessionID,
	))
}

func normalizeCheckoutTTL(ttl time.Duration) (time.Duration, error) {
	if ttl == 0 {
		return DefaultCheckoutTTL, nil
	}
	if ttl < MinCheckoutTTL {
		return 0, storeErr("ttl_seconds must be at least %d", int(MinCheckoutTTL/time.Second))
	}
	if ttl > MaxCheckoutTTL {
		return 0, storeErr("ttl_seconds must be at most %d", int(MaxCheckoutTTL/time.Second))
	}
	return ttl, nil
}

// CheckoutUnit atomically acquires or renews the exclusive checkout lease for
// ref inside a single SQLite write transaction.
func (s *Store) CheckoutUnit(ctx context.Context, ref string, req CheckoutReq, alive LeaseAliveFunc) (*CheckoutResult, error) {
	sessionID, err := cleanText(req.SessionID, "session_id", maxCheckoutID)
	if err != nil {
		return nil, err
	}
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return nil, storeErr("session_id is required to checkout a unit")
	}
	runID, err := cleanText(req.RunID, "run_id", maxCheckoutID)
	if err != nil {
		return nil, err
	}
	runID = strings.TrimSpace(runID)
	note, err := cleanText(req.Note, "note", maxCheckoutNote)
	if err != nil {
		return nil, err
	}
	note = strings.TrimSpace(note)
	ttl, err := normalizeCheckoutTTL(req.TTL)
	if err != nil {
		return nil, err
	}
	actor := strings.TrimSpace(req.Actor)
	if actor == "" {
		actor = "agent:api"
	}

	var out CheckoutResult
	err = s.write(ctx, func(w *wtx) error {
		row, err := unitRow(ctx, w.q, ref)
		if err != nil {
			return err
		}
		if err := refuseMoved(row); err != nil {
			return err
		}
		if row.Int("archived") != 0 {
			return storeErr("unit %s is archived and cannot be checked out", row.Str("uid"))
		}
		if err := ensureUnitLeasesTable(ctx, w.q); err != nil {
			return err
		}
		unitID := row.Int("id")
		unitUID := row.Str("uid")
		now := clock.Now().UTC()
		nowStr := now.Format(checkoutTimeLayout)
		expStr := now.Add(ttl).Format(checkoutTimeLayout)
		acquiredAt := nowStr
		managedInt := int64(0)
		if req.ManagedSession {
			managedInt = 1
		}

		prevRow, exists, err := sqlitedb.QueryOne(ctx, w.q, "SELECT * FROM unit_leases WHERE unit_id=?", unitID)
		if err != nil {
			return err
		}
		if exists {
			prev := leaseFromRow(prevRow, unitUID, now)
			reason := leaseReclaimReason(prev, now, alive)
			if reason != "" {
				out.Reclaimed = true
				out.ReclaimReason = reason
				prevCopy := prev
				out.ReclaimedFrom = &prevCopy
			} else if prev.SessionID == sessionID {
				// Idempotent re-checkout by the same live session extends the TTL.
				out.Renewed = true
				acquiredAt = prev.AcquiredAt
				if runID == "" {
					runID = prev.RunID
				}
				if note == "" {
					note = prev.Note
				}
				if prev.ManagedSession && !req.ManagedSession {
					managedInt = 1
				}
			} else {
				return &CheckoutConflictError{UnitUID: unitUID, Holder: prev}
			}
		}

		_, err = w.q.ExecContext(ctx, `INSERT INTO unit_leases(
			unit_id, session_id, managed_session, actor, run_id, note, acquired_at, renewed_at, expires_at)
			VALUES(?,?,?,?,?,?,?,?,?)
			ON CONFLICT(unit_id) DO UPDATE SET
				session_id=excluded.session_id,
				managed_session=excluded.managed_session,
				actor=excluded.actor,
				run_id=excluded.run_id,
				note=excluded.note,
				acquired_at=excluded.acquired_at,
				renewed_at=excluded.renewed_at,
				expires_at=excluded.expires_at`,
			unitID, sessionID, managedInt, actor, runID, note, acquiredAt, nowStr, expStr)
		if err != nil {
			return err
		}

		out.Lease = CheckoutLease{
			UnitID:           unitID,
			UnitUID:          unitUID,
			SessionID:        sessionID,
			ManagedSession:   managedInt != 0,
			Actor:            actor,
			RunID:            runID,
			Note:             note,
			AcquiredAt:       acquiredAt,
			RenewedAt:        nowStr,
			ExpiresAt:        expStr,
			RemainingSeconds: int64(ttl / time.Second),
		}
		w.units = append(w.units, unitID)
		detail := pyjson.NewObject(
			"uid", unitUID,
			"session_id", sessionID,
			"expires_at", expStr,
			"renewed", out.Renewed,
			"reclaimed", out.Reclaimed,
		)
		if runID != "" {
			detail.Set("run_id", runID)
		}
		if out.ReclaimedFrom != nil {
			detail.Set("reclaim_reason", out.ReclaimReason)
			detail.Set("reclaimed_from", out.ReclaimedFrom.SessionID)
		}
		return w.log(actor, "unit.checkout", unitID, detail)
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// ReleaseUnit releases the checkout lease on ref.  When force is false, another
// live session's active lease cannot be released and returns *CheckoutConflictError.
func (s *Store) ReleaseUnit(ctx context.Context, ref, sessionID, actor string, force bool, alive LeaseAliveFunc) (*ReleaseResult, error) {
	sessionID = strings.TrimSpace(sessionID)
	actor = strings.TrimSpace(actor)
	if actor == "" {
		actor = "user"
	}
	var out ReleaseResult
	err := s.write(ctx, func(w *wtx) error {
		row, err := unitRow(ctx, w.q, ref)
		if err != nil {
			return err
		}
		unitID := row.Int("id")
		unitUID := row.Str("uid")
		out.UnitUID = unitUID
		out.Forced = force

		has, err := hasUnitLeasesTable(ctx, w.q)
		if err != nil || !has {
			return err
		}
		prevRow, exists, err := sqlitedb.QueryOne(ctx, w.q, "SELECT * FROM unit_leases WHERE unit_id=?", unitID)
		if err != nil || !exists {
			return err
		}
		now := clock.Now().UTC()
		prev := leaseFromRow(prevRow, unitUID, now)
		if !force {
			reason := leaseReclaimReason(prev, now, alive)
			if reason == "" && prev.SessionID != sessionID {
				return &CheckoutConflictError{UnitUID: unitUID, Holder: prev}
			}
		}
		if _, err := w.q.ExecContext(ctx, "DELETE FROM unit_leases WHERE unit_id=?", unitID); err != nil {
			return err
		}
		prevCopy := prev
		out.Previous = &prevCopy
		out.Released = true
		w.units = append(w.units, unitID)
		detail := pyjson.NewObject(
			"uid", unitUID,
			"forced", force,
			"previous_session", prev.SessionID,
		)
		if sessionID != "" {
			detail.Set("session_id", sessionID)
		}
		return w.log(actor, "unit.release", unitID, detail)
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// GetCheckout returns the active (unexpired) checkout lease on ref, or nil.
func (s *Store) GetCheckout(ctx context.Context, ref string) (*CheckoutLease, error) {
	var out *CheckoutLease
	err := s.read(ctx, func(q sqlitedb.Querier) error {
		row, err := unitRow(ctx, q, ref)
		if err != nil {
			return err
		}
		m, err := activeCheckoutsFor(ctx, q, []any{row.Int("id")}, map[int64]string{row.Int("id"): row.Str("uid")})
		if err != nil {
			return err
		}
		out = m[row.Int("id")]
		return nil
	})
	return out, err
}

// ActiveCheckoutsByUIDs returns active (unexpired) checkout leases keyed by unit UID.
func (s *Store) ActiveCheckoutsByUIDs(ctx context.Context, uids []string) (map[string]*CheckoutLease, error) {
	out := map[string]*CheckoutLease{}
	if len(uids) == 0 {
		return out, nil
	}
	err := s.read(ctx, func(q sqlitedb.Querier) error {
		has, err := hasUnitLeasesTable(ctx, q)
		if err != nil || !has {
			return err
		}
		args := make([]any, len(uids))
		for i, u := range uids {
			args[i] = u
		}
		now := clock.Now().UTC()
		nowStr := now.Format(checkoutTimeLayout)
		rows, err := groupRows(ctx, q, `
			SELECT l.*, u.uid AS unit_uid
			FROM unit_leases l
			JOIN units u ON u.id = l.unit_id
			WHERE u.uid IN ({marks}) AND l.expires_at > ?`, args, nowStr)
		if err != nil {
			return err
		}
		for _, r := range rows {
			uid := r.Str("unit_uid")
			l := leaseFromRow(r, uid, now)
			if leaseExpired(l, now) {
				continue
			}
			out[uid] = &l
		}
		return nil
	})
	return out, err
}

// activeCheckoutsFor loads all unexpired checkout leases for idList.
// Projects without a unit_leases table short-circuit with one sqlite_master lookup.
func activeCheckoutsFor(ctx context.Context, q sqlitedb.Querier, idList []any, uidByID map[int64]string) (map[int64]*CheckoutLease, error) {
	out := map[int64]*CheckoutLease{}
	if len(idList) == 0 {
		return out, nil
	}
	has, err := hasUnitLeasesTable(ctx, q)
	if err != nil || !has {
		return out, err
	}
	now := clock.Now().UTC()
	nowStr := now.Format(checkoutTimeLayout)
	rows, err := groupRows(ctx, q, "SELECT * FROM unit_leases WHERE unit_id IN ({marks}) AND expires_at > ?", idList, nowStr)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		uid := uidByID[r.Int("unit_id")]
		l := leaseFromRow(r, uid, now)
		if leaseExpired(l, now) {
			continue
		}
		out[l.UnitID] = &l
	}
	return out, nil
}

// ReleaseUnitIfHeldBy atomically releases the checkout lease on ref ONLY when
// it is currently held by sessionID.  Used for automatic cleanup on presence=done,
// peer handoff, and review-group submission without disturbing another session's lock.
func (s *Store) ReleaseUnitIfHeldBy(ctx context.Context, ref, sessionID, actor, autoReason string) (bool, error) {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return false, nil
	}
	actor = strings.TrimSpace(actor)
	if actor == "" {
		actor = "system:checkout"
	}
	released := false
	err := s.write(ctx, func(w *wtx) error {
		row, err := unitRow(ctx, w.q, ref)
		if err != nil {
			return err
		}
		has, err := hasUnitLeasesTable(ctx, w.q)
		if err != nil || !has {
			return err
		}
		unitID := row.Int("id")
		unitUID := row.Str("uid")
		prevRow, exists, err := sqlitedb.QueryOne(ctx, w.q, "SELECT * FROM unit_leases WHERE unit_id=?", unitID)
		if err != nil || !exists {
			return err
		}
		if prevRow.Str("session_id") != sessionID {
			return nil
		}
		if _, err := w.q.ExecContext(ctx, "DELETE FROM unit_leases WHERE unit_id=?", unitID); err != nil {
			return err
		}
		released = true
		w.units = append(w.units, unitID)
		return w.log(actor, "unit.release", unitID, pyjson.NewObject(
			"uid", unitUID,
			"auto", true,
			"auto_reason", autoReason,
			"session_id", sessionID,
			"previous_session", sessionID,
		))
	})
	return released, err
}

// ReleaseSessionLeases atomically releases every checkout lease currently held
// by sessionID in this project store (used when a managed session finishes its
// turn cleanly/with error, exits, closes, or is deleted, or when an agent posts
// presence state=done without a specific unit).
func (s *Store) ReleaseSessionLeases(ctx context.Context, sessionID, actor, autoReason string) ([]string, error) {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return nil, nil
	}
	actor = strings.TrimSpace(actor)
	if actor == "" {
		actor = "system:session"
	}
	var releasedUIDs []string
	err := s.write(ctx, func(w *wtx) error {
		has, err := hasUnitLeasesTable(ctx, w.q)
		if err != nil || !has {
			return err
		}
		rows, err := sqlitedb.Query(ctx, w.q, `
			SELECT l.unit_id, u.uid AS unit_uid
			FROM unit_leases l
			JOIN units u ON u.id = l.unit_id
			WHERE l.session_id = ?
			ORDER BY l.unit_id ASC`, sessionID)
		if err != nil || len(rows) == 0 {
			return err
		}
		if _, err := w.q.ExecContext(ctx, "DELETE FROM unit_leases WHERE session_id=?", sessionID); err != nil {
			return err
		}
		for _, r := range rows {
			uid := r.Str("unit_uid")
			unitID := r.Int("unit_id")
			releasedUIDs = append(releasedUIDs, uid)
			w.units = append(w.units, unitID)
			if err := w.log(actor, "unit.release", unitID, pyjson.NewObject(
				"uid", uid,
				"auto", true,
				"auto_reason", autoReason,
				"session_id", sessionID,
				"previous_session", sessionID,
			)); err != nil {
				return err
			}
		}
		return nil
	})
	return releasedUIDs, err
}

// CheckoutCacheTag returns a compact fingerprint of all currently unexpired
// checkout leases and their live session state so HTTP ETags and response caches
// invalidate immediately when a lease expires by wall clock or its managed
// session stops/dies (even without a new SQLite write).
func (s *Store) CheckoutCacheTag(ctx context.Context, alive LeaseAliveFunc) string {
	var tag string
	_ = s.read(ctx, func(q sqlitedb.Querier) error {
		has, err := hasUnitLeasesTable(ctx, q)
		if err != nil || !has {
			return err
		}
		now := clock.Now().UTC()
		nowStr := now.Format(checkoutTimeLayout)
		rows, err := sqlitedb.Query(ctx, q,
			"SELECT unit_id, session_id, managed_session, expires_at FROM unit_leases WHERE expires_at > ? ORDER BY unit_id ASC",
			nowStr)
		if err != nil || len(rows) == 0 {
			return err
		}
		var b strings.Builder
		for _, r := range rows {
			l := leaseFromRow(r, "", now)
			if leaseExpired(l, now) {
				continue
			}
			live := "1"
			if l.ManagedSession && alive != nil && l.SessionID != "" && !alive(l.SessionID, true) {
				live = "0"
			}
			if b.Len() > 0 {
				b.WriteByte(',')
			}
			fmt.Fprintf(&b, "%d:%s:%s:%s", l.UnitID, l.SessionID, live, l.ExpiresAt)
		}
		tag = b.String()
		return nil
	})
	return tag
}
