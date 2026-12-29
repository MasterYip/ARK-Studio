// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package remoteworker

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

const maxSymlinkHops = 40

func isWindowsPathString(s string) bool {
	if len(s) >= 2 && ((s[0] >= 'a' && s[0] <= 'z') || (s[0] >= 'A' && s[0] <= 'Z')) && s[1] == ':' {
		return true
	}
	return strings.HasPrefix(s, `\\`)
}

func trimTrailingSlashes(s string) string {
	for len(s) > 1 && (s[len(s)-1] == '/' || s[len(s)-1] == '\\') {
		if len(s) == 3 && s[1] == ':' {
			break
		}
		s = s[:len(s)-1]
	}
	return s
}

// canonicalDirKey returns the comparison key for deduplicating work roots.
// Windows paths (drive-letter or UNC) compare case-insensitively with normalized
// backslashes even when evaluated on Unix hosts.
func canonicalDirKey(raw string) string {
	s := trimTrailingSlashes(strings.TrimSpace(raw))
	if s == "" {
		return ""
	}
	if runtime.GOOS == "windows" || isWindowsPathString(s) {
		s = strings.ReplaceAll(s, "/", `\`)
		s = strings.ToLower(s)
	}
	return s
}

func canonicalizeWorkRoots(rawRoots []string) []string {
	var roots []string
	seen := map[string]bool{}
	for _, r := range rawRoots {
		r = trimTrailingSlashes(strings.TrimSpace(r))
		if r == "" || strings.ContainsRune(r, 0) {
			continue
		}
		candidate := r
		if runtime.GOOS == "windows" || !isWindowsPathString(r) {
			if abs, err := filepath.Abs(r); err == nil {
				candidate = abs
			}
			if resolved, err := filepath.EvalSymlinks(candidate); err == nil {
				candidate = resolved
			}
			candidate = trimTrailingSlashes(candidate)
		}
		key := canonicalDirKey(candidate)
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		roots = append(roots, candidate)
	}
	return roots
}

func splitPathComponents(p string) (rootPrefix string, parts []string) {
	vol := filepath.VolumeName(p)
	rest := p[len(vol):]
	sep := string(filepath.Separator)
	if vol != "" {
		rootPrefix = vol + sep
	} else {
		rootPrefix = sep
	}
	rawParts := strings.FieldsFunc(rest, func(r rune) bool {
		return r == '/' || r == '\\'
	})
	return rootPrefix, rawParts
}

// resolveSymlinksAllowMissing resolves symlinks strictly component-by-component
// using os.Lstat (unlike filepath.EvalSymlinks + ancestor fallback, this catches
// dangling symlinks such as root/dangling -> /etc/nonexistent and symlink loops).
func resolveSymlinksAllowMissing(rawAbs string) (string, error) {
	if strings.ContainsRune(rawAbs, 0) {
		return "", errors.New("path contains NUL byte")
	}
	if !filepath.IsAbs(rawAbs) {
		abs, err := filepath.Abs(rawAbs)
		if err != nil {
			return "", err
		}
		rawAbs = abs
	}
	cur, parts := splitPathComponents(rawAbs)
	hops := 0
	for len(parts) > 0 {
		comp := parts[0]
		parts = parts[1:]
		if comp == "" || comp == "." {
			continue
		}
		if comp == ".." {
			parent := filepath.Dir(cur)
			cur = parent
			continue
		}
		next := filepath.Join(cur, comp)
		info, err := os.Lstat(next)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				// Genuine non-existent path (os.Lstat succeeds on dangling symlinks).
				if len(parts) == 0 {
					return filepath.Clean(next), nil
				}
				rem := make([]string, 0, len(parts)+1)
				rem = append(rem, next)
				rem = append(rem, parts...)
				return filepath.Clean(filepath.Join(rem...)), nil
			}
			return "", err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			hops++
			if hops > maxSymlinkHops {
				return "", errors.New("too many levels of symbolic links")
			}
			target, err := os.Readlink(next)
			if err != nil {
				return "", err
			}
			if strings.ContainsRune(target, 0) {
				return "", errors.New("symlink target contains NUL byte")
			}
			var linkParts []string
			if filepath.IsAbs(target) {
				cur, linkParts = splitPathComponents(target)
			} else {
				_, linkParts = splitPathComponents(target)
			}
			nextParts := make([]string, 0, len(linkParts)+len(parts))
			nextParts = append(nextParts, linkParts...)
			nextParts = append(nextParts, parts...)
			parts = nextParts
			continue
		}
		cur = next
	}
	return filepath.Clean(cur), nil
}

func dedupStrings(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		clean := sanitizeID(s, "")
		if clean == "" || seen[clean] {
			continue
		}
		seen[clean] = true
		out = append(out, clean)
	}
	return out
}

func (c *Client) isUnrestrictedFS() bool {
	c.cfgMu.RLock()
	defer c.cfgMu.RUnlock()
	return c.cfg.AllowUnrestrictedFS
}

func (c *Client) allowExec() bool {
	c.cfgMu.RLock()
	defer c.cfgMu.RUnlock()
	return c.cfg.AllowExec
}

func (c *Client) readOnly() bool {
	c.cfgMu.RLock()
	defer c.cfgMu.RUnlock()
	return c.cfg.ReadOnly
}

func (c *Client) getMirror() *MirrorEngine {
	c.mirrorMu.RLock()
	defer c.mirrorMu.RUnlock()
	return c.mirror
}

func (c *Client) setMirror(m *MirrorEngine) {
	c.mirrorMu.Lock()
	c.mirror = m
	c.mirrorMu.Unlock()
}

func (c *Client) currentMode() string {
	c.cfgMu.RLock()
	defer c.cfgMu.RUnlock()
	return c.cfg.Mode
}

func (c *Client) currentDir() string {
	c.cfgMu.RLock()
	defer c.cfgMu.RUnlock()
	return c.cfg.Dir
}

func (c *Client) currentWorkRoots() []string {
	c.cfgMu.RLock()
	defer c.cfgMu.RUnlock()
	return append([]string(nil), c.cfg.WorkRoots...)
}

func (c *Client) buildWorkerUpdatePayload(ctx context.Context) WorkerUpdatePayload {
	c.cfgMu.RLock()
	mode := c.cfg.Mode
	dir := c.cfg.Dir
	roots := append([]string(nil), c.cfg.WorkRoots...)
	unrestricted := c.cfg.AllowUnrestrictedFS
	allowExec := c.cfg.AllowExec
	readOnly := c.cfg.ReadOnly
	legacyIDs := append([]string(nil), c.cfg.LegacyIDs...)
	c.cfgMu.RUnlock()

	rootName := ""
	mirrorEnabled := c.getMirror() != nil && mode != ModeDevice && mode != ModeCompute
	if mirrorEnabled && dir != "" {
		rootName = filepath.Base(dir)
	}
	var caps *ComputeCapabilities
	if c.supervisor != nil {
		cp := c.supervisor.Capabilities(ctx)
		cp.WorkRoots = roots
		caps = &cp
	} else {
		caps = &ComputeCapabilities{WorkRoots: roots}
	}
	return WorkerUpdatePayload{
		WorkRoots:           roots,
		RootName:            rootName,
		MirrorEnabled:       mirrorEnabled,
		Mode:                mode,
		AllowUnrestrictedFS: unrestricted,
		AllowExec:           allowExec,
		ReadOnly:            readOnly,
		LegacyIDs:           legacyIDs,
		Capabilities:        caps,
	}
}

// ApplyConfigUpdate applies a live configuration update to this Client and, if
// connected, pushes worker.update (plus an authoritative sync.manifest when the
// mirror root changes) over the active WebSocket without disconnecting.
func (c *Client) ApplyConfigUpdate(ctx context.Context, upd ControlConfigUpdate) error {
	c.cfgMu.Lock()
	nextRoots := c.cfg.WorkRoots
	if upd.WorkRoots != nil {
		nextRoots = canonicalizeWorkRoots(upd.WorkRoots)
	}
	nextUnrestricted := c.cfg.AllowUnrestrictedFS
	if upd.AllowUnrestrictedFS != nil {
		nextUnrestricted = *upd.AllowUnrestrictedFS
	}
	nextExec := c.cfg.AllowExec
	if upd.AllowExec != nil {
		nextExec = *upd.AllowExec
	}
	nextRO := c.cfg.ReadOnly
	if upd.ReadOnly != nil {
		nextRO = *upd.ReadOnly
	}
	nextLegacy := c.cfg.LegacyIDs
	if upd.LegacyIDs != nil {
		nextLegacy = dedupStrings(upd.LegacyIDs)
	}
	nextDir := c.cfg.Dir
	mirrorSpecified := upd.MirrorDir != nil
	if mirrorSpecified {
		rawMirror := strings.TrimSpace(*upd.MirrorDir)
		if rawMirror == "" {
			nextDir = ""
		} else {
			abs, err := filepath.Abs(rawMirror)
			if err != nil {
				c.cfgMu.Unlock()
				return err
			}
			info, err := os.Stat(abs)
			if err != nil {
				c.cfgMu.Unlock()
				return err
			}
			if !info.IsDir() {
				c.cfgMu.Unlock()
				return errors.New("mirror_dir is not a directory")
			}
			nextDir = abs
		}
	}
	prevDir := c.cfg.Dir
	prevMode := c.cfg.Mode
	nextMode := prevMode
	if nextDir != "" {
		if nextMode == ModeDevice {
			nextMode = ModeHybrid
		}
	} else if nextMode == ModeHybrid || nextMode == ModeWorkspace {
		nextMode = ModeDevice
	}

	var newMirror *MirrorEngine
	var manifestList []FileMeta
	mirrorChanged := false
	if nextDir == "" {
		if c.getMirror() != nil || prevDir != "" {
			mirrorChanged = true
		}
	} else if c.getMirror() == nil || canonicalDirKey(prevDir) != canonicalDirKey(nextDir) {
		m := NewMirrorEngine(nextDir)
		filesMap, _, err := m.Scan()
		if err != nil {
			c.cfgMu.Unlock()
			return err
		}
		m.Seed(filesMap)
		manifestList = make([]FileMeta, 0, len(filesMap))
		for _, fm := range filesMap {
			manifestList = append(manifestList, fm)
		}
		newMirror = m
		mirrorChanged = true
	}

	c.cfg.WorkRoots = nextRoots
	c.cfg.AllowUnrestrictedFS = nextUnrestricted
	c.cfg.AllowExec = nextExec
	c.cfg.ReadOnly = nextRO
	c.cfg.LegacyIDs = nextLegacy
	c.cfg.Dir = nextDir
	c.cfg.Mode = nextMode
	if c.supervisor != nil {
		c.supervisor.SetConfig(nextRoots, nextUnrestricted, nextExec)
	}
	if mirrorChanged {
		c.setMirror(newMirror)
	}
	enq := c.liveEnqueue
	c.cfgMu.Unlock()

	if enq != nil {
		payload := c.buildWorkerUpdatePayload(ctx)
		enq(MsgWorkerUpdate, "upd-"+randomID(""), payload)
		if mirrorChanged && newMirror != nil {
			enq(MsgSyncManifest, "reinit-"+randomID(""), ManifestPayload{
				Authoritative: true,
				Files:         manifestList,
			})
		}
	}
	return nil
}

// runControlLoop reads newline-delimited JSON control frames from r (--control-stdin).
// EOF cleanly stops reading without terminating the worker.
func (c *Client) runControlLoop(ctx context.Context, r io.Reader) {
	if r == nil {
		return
	}
	br := bufio.NewReaderSize(r, 64<<10)
	for {
		line, err := br.ReadBytes('\n')
		if len(line) > 0 {
			trimmed := strings.TrimSpace(string(line))
			if trimmed != "" {
				var upd ControlConfigUpdate
				if jerr := json.Unmarshal([]byte(trimmed), &upd); jerr != nil {
					c.cfg.Logf("control-stdin invalid JSON: %v", jerr)
				} else if upd.Type == "config.update" {
					if aerr := c.ApplyConfigUpdate(ctx, upd); aerr != nil {
						c.cfg.Logf("control-stdin config.update failed: %v", aerr)
					}
				} else {
					c.cfg.Logf("control-stdin unknown type %q", upd.Type)
				}
			}
		}
		if err != nil {
			// EOF or broken pipe must NOT kill the worker process.
			return
		}
		if ctx.Err() != nil {
			return
		}
	}
}
