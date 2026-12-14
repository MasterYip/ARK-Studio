// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package remoteworker

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

var defaultIgnoredDirs = map[string]bool{
	".git":           true,
	"node_modules":   true,
	"target":         true,
	"__pycache__":    true,
	".venv":          true,
	"venv":           true,
	".next":          true,
	".nuxt":          true,
	".cache":         true,
	".pytest_cache":  true,
	".mypy_cache":    true,
	".tox":           true,
	"dist":           true,
	"build":          true,
	".ark-mirror":    true,
	".demo":          true,
	".demo-template": true,
}

var defaultIgnoredFiles = map[string]bool{
	".DS_Store": true,
	"Thumbs.db": true,
}

// SafeRelPath validates rel as a clean POSIX relative path inside root and
// returns both the normalized POSIX relative path and the resolved OS path.
// It rejects absolute paths, "..", NUL bytes, and symlinks escaping root.
func SafeRelPath(root, rel string) (string, string, error) {
	if strings.ContainsRune(rel, 0) {
		return "", "", errors.New("invalid path: NUL byte")
	}
	norm := strings.ReplaceAll(strings.TrimSpace(rel), "\\", "/")
	if norm == "" || norm == "." {
		return "", "", errors.New("invalid path: empty")
	}
	if strings.HasPrefix(norm, "/") || (len(norm) >= 2 && norm[1] == ':') {
		return "", "", fmt.Errorf("invalid path: must be relative: %q", rel)
	}
	cleaned := path.Clean(norm)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.Contains(cleaned, "/../") {
		return "", "", fmt.Errorf("invalid path: escapes root: %q", rel)
	}
	for _, seg := range strings.Split(cleaned, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return "", "", fmt.Errorf("invalid path segment in %q", rel)
		}
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return "", "", err
	}
	realRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		realRoot = absRoot
	}
	target := filepath.Join(absRoot, filepath.FromSlash(cleaned))
	relCheck, err := filepath.Rel(absRoot, target)
	if err != nil || relCheck == ".." || strings.HasPrefix(relCheck, ".."+string(filepath.Separator)) {
		return "", "", fmt.Errorf("invalid path: outside root: %q", rel)
	}
	// Check nearest existing ancestor for symlink escape.
	cur := target
	for {
		info, lerr := os.Lstat(cur)
		if lerr == nil {
			resolved, rerr := filepath.EvalSymlinks(cur)
			if rerr == nil {
				rRel, rErr := filepath.Rel(realRoot, resolved)
				if rErr != nil || rRel == ".." || strings.HasPrefix(rRel, ".."+string(filepath.Separator)) {
					return "", "", fmt.Errorf("invalid path: symlink escapes root: %q", rel)
				}
			}
			// Also forbid replacing an existing symlink directly.
			if cur == target && info.Mode()&os.ModeSymlink != 0 {
				return "", "", fmt.Errorf("invalid path: target is symlink: %q", rel)
			}
			break
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	return cleaned, target, nil
}

// SafeSubdir resolves an optional relative working directory inside root.
// An empty or "." cwdRel returns root itself.
func SafeSubdir(root, cwdRel string) (string, error) {
	trimmed := strings.TrimSpace(cwdRel)
	if trimmed == "" || trimmed == "." {
		return filepath.Abs(root)
	}
	_, target, err := SafeRelPath(root, trimmed)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(target)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("cwd is not a directory: %q", cwdRel)
	}
	return target, nil
}

type cachedHash struct {
	size    int64
	mtimeMS int64
	sha256  string
}

// MirrorEngine maintains incremental snapshot state for one workspace root with
// hash-based echo suppression so bidirectional sync never ping-pongs.
type MirrorEngine struct {
	Root            string
	MaxFileBytes    int64
	MinScanInterval time.Duration // optional cooldown between WalkDir scans

	scanMu       sync.Mutex
	mu           sync.Mutex
	hashCache    map[string]cachedHash
	known        map[string]FileMeta // last known steady state (local or applied remote)
	lastScanAt   time.Time
	lastScan     map[string]FileMeta
	skippedLarge int
	ignoreRules  []string
}

// NewMirrorEngine creates a MirrorEngine rooted at dir.
func NewMirrorEngine(root string) *MirrorEngine {
	return &MirrorEngine{
		Root:         root,
		MaxFileBytes: MaxFileBytes,
		hashCache:    map[string]cachedHash{},
		known:        map[string]FileMeta{},
	}
}

func (m *MirrorEngine) loadIgnorePatterns() []string {
	var rules []string
	for _, name := range []string{".gitignore", ".arkignore"} {
		b, err := os.ReadFile(filepath.Join(m.Root, name))
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(b), "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "!") {
				continue
			}
			rules = append(rules, line)
		}
	}
	return rules
}

func matchIgnore(rel, name string, isDir bool, rules []string) bool {
	if isDir && (defaultIgnoredDirs[name] || strings.HasPrefix(name, ".demo-build-")) {
		return true
	}
	if !isDir && defaultIgnoredFiles[name] {
		return true
	}
	if strings.HasPrefix(name, ".ark-tmp-") {
		return true
	}
	for _, rule := range rules {
		dirOnly := strings.HasSuffix(rule, "/")
		pat := strings.TrimSuffix(strings.TrimPrefix(rule, "/"), "/")
		if pat == "" {
			continue
		}
		if dirOnly && !isDir {
			if strings.HasPrefix(rel, pat+"/") || strings.Contains(rel, "/"+pat+"/") {
				return true
			}
			continue
		}
		if strings.Contains(pat, "/") {
			if ok, _ := path.Match(pat, rel); ok {
				return true
			}
		} else {
			if ok, _ := path.Match(pat, name); ok {
				return true
			}
		}
	}
	return false
}

// Scan inspects the workspace root and returns the full current manifest.
// It uses (size, mtime) caching to avoid re-hashing unchanged files, and
// honors MinScanInterval when configured to avoid WalkDir CPU storms.
func (m *MirrorEngine) Scan() (map[string]FileMeta, int, error) {
	return m.scan(false)
}

// ScanForce bypasses MinScanInterval and performs an immediate WalkDir scan.
func (m *MirrorEngine) ScanForce() (map[string]FileMeta, int, error) {
	return m.scan(true)
}

func cloneFileMetaMap(src map[string]FileMeta) map[string]FileMeta {
	cp := make(map[string]FileMeta, len(src))
	for k, v := range src {
		cp[k] = v
	}
	return cp
}

func nextWatchInterval(base, cur time.Duration, hadChanges bool) time.Duration {
	if base <= 0 {
		base = 2 * time.Second
	}
	if hadChanges || base < 500*time.Millisecond {
		return base
	}
	if cur < base {
		cur = base
	}
	maxIdle := base * 4
	if maxIdle > 10*time.Second {
		maxIdle = 10 * time.Second
	}
	next := cur * 2
	if next > maxIdle {
		return maxIdle
	}
	return next
}

func (m *MirrorEngine) scan(force bool) (map[string]FileMeta, int, error) {
	m.scanMu.Lock()
	defer m.scanMu.Unlock()

	if !force && m.MinScanInterval > 0 {
		m.mu.Lock()
		if !m.lastScanAt.IsZero() && m.lastScan != nil && time.Since(m.lastScanAt) < m.MinScanInterval {
			cached := cloneFileMetaMap(m.lastScan)
			skipped := m.skippedLarge
			m.mu.Unlock()
			return cached, skipped, nil
		}
		m.mu.Unlock()
	}

	if err := os.MkdirAll(m.Root, 0o755); err != nil {
		return nil, 0, err
	}
	rules := m.loadIgnorePatterns()
	maxBytes := m.MaxFileBytes
	if maxBytes <= 0 {
		maxBytes = MaxFileBytes
	}

	m.mu.Lock()
	oldCache := make(map[string]cachedHash, len(m.hashCache))
	for k, v := range m.hashCache {
		oldCache[k] = v
	}
	m.mu.Unlock()

	found := map[string]FileMeta{}
	newCache := map[string]cachedHash{}
	skipped := 0

	err := filepath.WalkDir(m.Root, func(full string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if full == m.Root {
			return nil
		}
		relOS, err := filepath.Rel(m.Root, full)
		if err != nil {
			return nil
		}
		rel := filepath.ToSlash(relOS)
		name := d.Name()
		if d.Type()&os.ModeSymlink != 0 {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			if matchIgnore(rel, name, true, rules) {
				return filepath.SkipDir
			}
			return nil
		}
		if matchIgnore(rel, name, false, rules) {
			return nil
		}
		info, err := d.Info()
		if err != nil || !info.Mode().IsRegular() {
			return nil
		}
		if info.Size() > maxBytes {
			skipped++
			return nil
		}
		mtimeMS := info.ModTime().UnixMilli()
		var sum string
		if prev, ok := oldCache[rel]; ok && prev.size == info.Size() && prev.mtimeMS == mtimeMS {
			sum = prev.sha256
		} else {
			sum, err = hashFile(full)
			if err != nil {
				return nil
			}
		}
		newCache[rel] = cachedHash{size: info.Size(), mtimeMS: mtimeMS, sha256: sum}
		found[rel] = FileMeta{
			Path:    rel,
			Size:    info.Size(),
			Mode:    uint32(info.Mode().Perm()),
			MtimeMS: mtimeMS,
			SHA256:  sum,
		}
		return nil
	})
	if err != nil {
		return nil, skipped, err
	}

	m.mu.Lock()
	m.hashCache = newCache
	m.skippedLarge = skipped
	m.ignoreRules = rules
	m.lastScanAt = time.Now()
	m.lastScan = cloneFileMetaMap(found)
	m.mu.Unlock()
	return found, skipped, nil
}

// Seed sets the baseline known state (called after initial reconciliation).
func (m *MirrorEngine) Seed(files map[string]FileMeta) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.known = make(map[string]FileMeta, len(files))
	for k, v := range files {
		m.known[k] = v
	}
}

// Diff scans the workspace and returns files added/modified and deleted since
// the last known state, then updates the known baseline.
func (m *MirrorEngine) Diff() (changed []FileMeta, deleted []string, err error) {
	return m.diff(false)
}

// DiffForce bypasses MinScanInterval and computes an immediate diff.
func (m *MirrorEngine) DiffForce() (changed []FileMeta, deleted []string, err error) {
	return m.diff(true)
}

func (m *MirrorEngine) diff(force bool) (changed []FileMeta, deleted []string, err error) {
	cur, _, err := m.scan(force)
	if err != nil {
		return nil, nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for rel, meta := range cur {
		prev, ok := m.known[rel]
		if !ok || prev.SHA256 != meta.SHA256 {
			changed = append(changed, meta)
		}
	}
	for rel := range m.known {
		if _, ok := cur[rel]; !ok {
			deleted = append(deleted, rel)
		}
	}
	m.known = cur
	return changed, deleted, nil
}

// ReadForPut reads a local file and prepares a SyncPutPayload.
func (m *MirrorEngine) ReadForPut(rel string) (*SyncPutPayload, error) {
	cleanRel, full, err := SafeRelPath(m.Root, rel)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(full)
	if err != nil {
		return nil, err
	}
	maxBytes := m.MaxFileBytes
	if maxBytes <= 0 {
		maxBytes = MaxFileBytes
	}
	if info.Size() > maxBytes {
		return nil, fmt.Errorf("file %s exceeds max mirror size (%d bytes)", cleanRel, maxBytes)
	}
	data, err := os.ReadFile(full)
	if err != nil {
		return nil, err
	}
	sumBytes := sha256.Sum256(data)
	sum := hex.EncodeToString(sumBytes[:])
	return &SyncPutPayload{
		Path:       cleanRel,
		Mode:       uint32(info.Mode().Perm()),
		MtimeMS:    info.ModTime().UnixMilli(),
		SHA256:     sum,
		ContentB64: base64.StdEncoding.EncodeToString(data),
	}, nil
}

// ApplyPut atomically writes a remote file into Root and updates known state
// so the next local Diff() will not echo it back.
func (m *MirrorEngine) ApplyPut(p SyncPutPayload) error {
	cleanRel, full, err := SafeRelPath(m.Root, p.Path)
	if err != nil {
		return err
	}
	data, err := base64.StdEncoding.DecodeString(p.ContentB64)
	if err != nil {
		return fmt.Errorf("decode %s: %w", cleanRel, err)
	}
	sumBytes := sha256.Sum256(data)
	sum := hex.EncodeToString(sumBytes[:])
	if p.SHA256 != "" && sum != p.SHA256 {
		return fmt.Errorf("checksum mismatch for %s", cleanRel)
	}
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return err
	}
	perm := fs.FileMode(0o644)
	if p.Mode&0o111 != 0 {
		perm = 0o755
	}
	tmp, err := os.CreateTemp(filepath.Dir(full), ".ark-tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, full); err != nil {
		os.Remove(tmpName)
		return err
	}
	info, err := os.Stat(full)
	mtimeMS := p.MtimeMS
	if err == nil {
		mtimeMS = info.ModTime().UnixMilli()
	}
	m.mu.Lock()
	m.known[cleanRel] = FileMeta{
		Path:    cleanRel,
		Size:    int64(len(data)),
		Mode:    uint32(perm),
		MtimeMS: mtimeMS,
		SHA256:  sum,
	}
	m.hashCache[cleanRel] = cachedHash{size: int64(len(data)), mtimeMS: mtimeMS, sha256: sum}
	m.lastScanAt = time.Time{}
	m.lastScan = nil
	m.mu.Unlock()
	return nil
}

// ApplyDelete removes a remote-deleted file inside Root and suppresses echo.
func (m *MirrorEngine) ApplyDelete(rel string) error {
	cleanRel, full, err := SafeRelPath(m.Root, rel)
	if err != nil {
		return err
	}
	if err := os.Remove(full); err != nil && !os.IsNotExist(err) {
		return err
	}
	m.mu.Lock()
	delete(m.known, cleanRel)
	delete(m.hashCache, cleanRel)
	m.lastScanAt = time.Time{}
	m.lastScan = nil
	m.mu.Unlock()
	return nil
}

// FileCount returns the number of currently tracked files.
func (m *MirrorEngine) FileCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.known)
}

func hashFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
