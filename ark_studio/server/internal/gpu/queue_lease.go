// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package gpu

// queue_lease.go implements the cross-process and in-process single-writer
// dispatcher lease (flock + SQLite gpu_queue_leases table) and busy-safe
// SQLite write helpers for the GPU queue (T-0595).

import (
	"context"
	"errors"
	"os"
	"strconv"
	"strings"
	"time"

	"arkstudio/go/internal/platform/clock"
	"arkstudio/go/internal/rnd"
	"arkstudio/go/internal/sqlitedb"
)

const (
	dispatcherLeaseName = "dispatcher"
	defaultLeaseTTL     = 30 * time.Second
)

func newHolderID() string {
	host, _ := os.Hostname()
	host = strings.TrimSpace(host)
	if host == "" {
		host = "localhost"
	}
	return host + ":" + strconv.Itoa(os.Getpid()) + ":" + hexString(rnd.Bytes("lease", 8))
}

func isSQLiteBusyErr(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "sqlite_busy") ||
		strings.Contains(msg, "database is locked") ||
		strings.Contains(msg, "database table is locked")
}

func isSQLiteUniqueErr(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "unique constraint failed") ||
		strings.Contains(msg, "primary key constraint failed") ||
		strings.Contains(msg, "constraint failed: unique")
}

// writeImmediate runs fn inside a serialized SQLite write transaction, retrying
// brief cross-connection SQLITE_BUSY upgrades cleanly.
func (q *Queue) writeImmediate(fn func(ctx context.Context, tx sqlitedb.Querier) error) error {
	ctx := context.Background()
	backoff := 5 * time.Millisecond
	var lastErr error
	for attempt := 0; attempt < 40; attempt++ {
		err := q.db.Write(ctx, func(tx sqlitedb.Querier) error {
			return fn(ctx, tx)
		}, nil)
		if err == nil || !isSQLiteBusyErr(err) {
			return err
		}
		lastErr = err
		time.Sleep(backoff)
		if backoff < 50*time.Millisecond {
			backoff *= 2
		}
	}
	return lastErr
}

// execAffected executes one write statement and returns its RowsAffected count.
func (q *Queue) execAffected(query string, args ...any) (int64, error) {
	var n int64
	err := q.writeImmediate(func(ctx context.Context, tx sqlitedb.Querier) error {
		res, err := tx.ExecContext(ctx, query, args...)
		if err != nil {
			return err
		}
		n, err = res.RowsAffected()
		return err
	})
	return n, err
}

func (q *Queue) ensureHolderIDLocked() string {
	if q.holderID == "" {
		q.holderID = newHolderID()
	}
	return q.holderID
}

func (q *Queue) effectiveLeaseTTL() time.Duration {
	if q.leaseTTL > 0 {
		return q.leaseTTL
	}
	return defaultLeaseTTL
}

// acquireOrRenewLease acquires or renews the single-writer dispatcher lease
// using both an OS flock on <DBPath>.dispatch.lock and an atomic row lease in
// gpu_queue_leases. Returns (false, nil) when another live dispatcher holds it.
func (q *Queue) acquireOrRenewLease() (bool, error) {
	q.leaseMu.Lock()
	defer q.leaseMu.Unlock()

	holderID := q.ensureHolderIDLocked()
	var newlyOpened *os.File
	if q.DBPath != "" {
		f := q.leaseFile
		if f == nil {
			opened, err := os.OpenFile(q.DBPath+".dispatch.lock", os.O_CREATE|os.O_RDWR, 0o600)
			if err != nil {
				return false, err
			}
			f = opened
			newlyOpened = opened
		}
		locked, err := tryFlockExclusive(f)
		if err != nil {
			if newlyOpened != nil {
				_ = newlyOpened.Close()
			}
			return false, err
		}
		if !locked {
			if newlyOpened != nil {
				_ = newlyOpened.Close()
			}
			return false, nil
		}
		q.leaseFile = f
	}

	if q.db == nil {
		return true, nil
	}
	nowTime := clock.Now().UTC()
	nowStr := clock.Format(nowTime)
	expStr := clock.Format(nowTime.Add(q.effectiveLeaseTTL()))
	host, _ := os.Hostname()
	if host == "" {
		host = "localhost"
	}
	pid := int64(os.Getpid())

	var affected int64
	err := q.writeImmediate(func(ctx context.Context, tx sqlitedb.Querier) error {
		res, err := tx.ExecContext(ctx, `
			INSERT INTO gpu_queue_leases (name, holder_id, pid, host, acquired_at, expires_at)
			VALUES (?, ?, ?, ?, ?, ?)
			ON CONFLICT(name) DO UPDATE SET
				holder_id = excluded.holder_id,
				pid = excluded.pid,
				host = excluded.host,
				acquired_at = CASE
					WHEN gpu_queue_leases.holder_id = excluded.holder_id THEN gpu_queue_leases.acquired_at
					ELSE excluded.acquired_at
				END,
				expires_at = excluded.expires_at
			WHERE gpu_queue_leases.holder_id = excluded.holder_id
			   OR gpu_queue_leases.expires_at <= excluded.acquired_at`,
			dispatcherLeaseName, holderID, pid, host, nowStr, expStr)
		if err != nil {
			return err
		}
		affected, err = res.RowsAffected()
		return err
	})
	if err != nil {
		if newlyOpened != nil {
			unlockFlock(newlyOpened)
			_ = newlyOpened.Close()
			q.leaseFile = nil
		}
		return false, err
	}
	if affected == 0 {
		if q.leaseFile != nil {
			unlockFlock(q.leaseFile)
			_ = q.leaseFile.Close()
			q.leaseFile = nil
		}
		return false, nil
	}
	return true, nil
}

// releaseLease releases this Queue's dispatcher lease row and OS flock.
func (q *Queue) releaseLease() {
	q.leaseMu.Lock()
	holderID := q.holderID
	f := q.leaseFile
	q.leaseFile = nil
	q.leaseMu.Unlock()

	if holderID != "" && q.db != nil {
		err := q.writeImmediate(func(ctx context.Context, tx sqlitedb.Querier) error {
			_, err := tx.ExecContext(ctx,
				"DELETE FROM gpu_queue_leases WHERE name=? AND holder_id=?",
				dispatcherLeaseName, holderID)
			return err
		})
		if err != nil && !errors.Is(err, sqlitedb.ErrClosed) {
			// Best effort on shutdown.
			_ = err
		}
	}
	if f != nil {
		unlockFlock(f)
		_ = f.Close()
	}
}
