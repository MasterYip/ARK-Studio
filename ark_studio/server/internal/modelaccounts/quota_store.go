// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package modelaccounts

// Persistent redacted quota snapshot cache (<ARK_PRIVATE_DIR>/model-accounts-quota.json,
// mode 0600).  Persisting sanitized snapshots lets server restarts immediately show
// the last known quota marked "stale" instead of blank while keeping 24h "unsupported"
// verdicts intact so unsupported relays are never spammed after restarts.
//
// No credentials, tokens, API keys or headers are ever stored here.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"arkstudio/go/internal/compat/pyjson"
)

const quotaStoreFilename = "model-accounts-quota.json"

var quotaPersistMu sync.Mutex

type persistedQuotaEntry struct {
	Kind       string       `json:"kind,omitempty"`
	Limits     string       `json:"limits_json,omitempty"`
	Credit     *CreditQuota `json:"credit,omitempty"`
	ProbeState string       `json:"probe_state,omitempty"`
	Source     string       `json:"source,omitempty"`
	Error      string       `json:"error,omitempty"`
	At         string       `json:"at,omitempty"`
	NextAfter  string       `json:"next_after,omitempty"`
	Failures   int          `json:"failures,omitempty"`
}

type persistedQuotaDoc struct {
	Version int                            `json:"version"`
	Entries map[string]persistedQuotaEntry `json:"entries"`
}

// quotaStorePath derives <ARK_PRIVATE_DIR>/model-accounts-quota.json from Root().
// Because tests override Root to <t.TempDir()>/model-accounts, persistence stays
// automatically isolated to the test temp directory.
func quotaStorePath() string {
	root := strings.TrimSpace(Root())
	if root == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(filepath.Clean(root)), quotaStoreFilename)
}

func loadPersistedQuotasLocked() {
	path := quotaStorePath()
	if path == "" || quotaCache.loadedPath == path {
		return
	}
	quotaCache.loadedPath = path
	raw, err := os.ReadFile(path)
	if err != nil || len(raw) == 0 {
		return
	}
	var doc persistedQuotaDoc
	if json.Unmarshal(raw, &doc) != nil || len(doc.Entries) == 0 {
		return
	}
	now := Now()
	for k, e := range doc.Entries {
		if _, exists := quotaCache.m[k]; exists {
			continue
		}
		q := Quota{
			Kind:       e.Kind,
			Credit:     cloneCredit(e.Credit),
			ProbeState: e.ProbeState,
			Source:     e.Source,
			Error:      sanitizeQuotaError(e.Error),
			Failures:   e.Failures,
			Stale:      true,
		}
		if e.Limits != "" {
			if obj, ok := pyjson.LoadsObject(e.Limits); ok {
				q.Limits = obj
			}
		}
		if e.At != "" {
			if t, err := time.Parse(time.RFC3339Nano, e.At); err == nil {
				q.At = t.UTC()
			}
		}
		if e.NextAfter != "" {
			if t, err := time.Parse(time.RFC3339Nano, e.NextAfter); err == nil {
				q.NextAfter = t.UTC()
			}
		}
		// Keep 24h unsupported verdict across restarts; mark known quota data stale.
		if q.ProbeState == ProbeStateUnsupported && q.NextAfter.After(now) {
			q.Stale = false
		} else if q.Limits != nil || q.Credit != nil {
			q.ProbeState = ProbeStateStale
		}
		quotaCache.m[k] = q
	}
}

func snapshotPersistedQuotasLocked() (string, []byte) {
	path := quotaStorePath()
	if path == "" {
		return "", nil
	}
	entries := make(map[string]persistedQuotaEntry, len(quotaCache.m))
	for k, q := range quotaCache.m {
		if q.Kind == "" && q.Limits == nil && q.Credit == nil && q.Error == "" && q.ProbeState == "" {
			continue
		}
		entry := persistedQuotaEntry{
			Kind:       q.Kind,
			Credit:     cloneCredit(q.Credit),
			ProbeState: q.ProbeState,
			Source:     q.Source,
			Error:      sanitizeQuotaError(q.Error),
			Failures:   q.Failures,
		}
		if q.Limits != nil {
			entry.Limits = string(pyjson.Dumps(q.Limits))
		}
		if !q.At.IsZero() {
			entry.At = q.At.UTC().Format(time.RFC3339)
		}
		if !q.NextAfter.IsZero() {
			entry.NextAfter = q.NextAfter.UTC().Format(time.RFC3339)
		}
		entries[k] = entry
	}
	doc := persistedQuotaDoc{Version: 1, Entries: entries}
	raw, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return "", nil
	}
	return path, raw
}

func writePersistedQuotas(path string, raw []byte) {
	if path == "" || len(raw) == 0 {
		return
	}
	quotaPersistMu.Lock()
	defer quotaPersistMu.Unlock()
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return
	}
	tmp, err := os.CreateTemp(dir, ".model-accounts-quota-*.tmp")
	if err != nil {
		return
	}
	tmpName := tmp.Name()
	if runtime.GOOS != "windows" {
		_ = tmp.Chmod(0o600)
	}
	_, werr := tmp.Write(raw)
	cerr := tmp.Close()
	if werr != nil || cerr != nil {
		_ = os.Remove(tmpName)
		return
	}
	if runtime.GOOS != "windows" {
		_ = os.Chmod(tmpName, 0o600)
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
	}
}

func cloneCredit(c *CreditQuota) *CreditQuota {
	if c == nil {
		return nil
	}
	cp := *c
	if c.Remaining != nil {
		v := *c.Remaining
		cp.Remaining = &v
	}
	if c.Total != nil {
		v := *c.Total
		cp.Total = &v
	}
	if c.Used != nil {
		v := *c.Used
		cp.Used = &v
	}
	return &cp
}
