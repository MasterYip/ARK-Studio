// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"os"
	"path/filepath"
	"strings"
	"sync"

	"arkstudio/go/internal/secretredact"
)

const outputTailCacheMax = 256

type outputTailEntry struct {
	size    int64
	modTime int64
	usedAt  uint64
	text    string
}

var outputTailCache = struct {
	mu  sync.Mutex
	seq uint64
	m   map[string]outputTailEntry
}{}

func deleteOutputTailCache(key string) {
	outputTailCache.mu.Lock()
	delete(outputTailCache.m, key)
	outputTailCache.mu.Unlock()
}

func getOutputTailCache(key string, size, modTime int64) (string, bool) {
	outputTailCache.mu.Lock()
	defer outputTailCache.mu.Unlock()
	e, ok := outputTailCache.m[key]
	if !ok || e.size != size || e.modTime != modTime {
		return "", false
	}
	outputTailCache.seq++
	e.usedAt = outputTailCache.seq
	outputTailCache.m[key] = e
	return e.text, true
}

func putOutputTailCache(key string, size, modTime int64, text string) {
	outputTailCache.mu.Lock()
	defer outputTailCache.mu.Unlock()
	if outputTailCache.m == nil {
		outputTailCache.m = make(map[string]outputTailEntry, outputTailCacheMax)
	}
	if _, exists := outputTailCache.m[key]; !exists && len(outputTailCache.m) >= outputTailCacheMax {
		var oldestKey string
		var oldestSeq uint64
		for k, v := range outputTailCache.m {
			if oldestKey == "" || v.usedAt < oldestSeq {
				oldestKey, oldestSeq = k, v.usedAt
			}
		}
		if oldestKey != "" {
			delete(outputTailCache.m, oldestKey)
		}
	}
	outputTailCache.seq++
	outputTailCache.m[key] = outputTailEntry{
		size:    size,
		modTime: modTime,
		usedAt:  outputTailCache.seq,
		text:    text,
	}
}

// outputTail is the last lines of a task's output file (Claude Code writes
// one per background command), secrets redacted; "" when unreadable.
// Results are cached by (size, modTimeUnixNano) in a bounded LRU map so
// repeated polls skip reading and redacting unchanged files.
func outputTail(path string) string {
	if path == "" || !filepath.IsAbs(path) {
		return ""
	}
	key := filepath.Clean(path)
	st, err := os.Stat(key)
	if err != nil || !st.Mode().IsRegular() {
		deleteOutputTailCache(key)
		return ""
	}
	if text, ok := getOutputTailCache(key, st.Size(), st.ModTime().UnixNano()); ok {
		return text
	}
	f, err := os.Open(key)
	if err != nil {
		if os.IsNotExist(err) {
			deleteOutputTailCache(key)
		}
		return ""
	}
	defer f.Close()
	fst, err := f.Stat()
	if err != nil || !fst.Mode().IsRegular() {
		deleteOutputTailCache(key)
		return ""
	}
	size, modTime := fst.Size(), fst.ModTime().UnixNano()
	off := max(size-bgTailMax, 0)
	text := ""
	if size > off {
		buf := make([]byte, size-off)
		if n, err := f.ReadAt(buf, off); err != nil && n < len(buf) {
			return ""
		}
		text = strings.ToValidUTF8(string(buf), "")
		if off > 0 {
			if i := strings.IndexByte(text, '\n'); i >= 0 {
				text = text[i+1:] // drop the cut first line
			}
		}
		text, _ = secretredact.Text(text, nil)
	}
	putOutputTailCache(key, size, modTime, text)
	return text
}
