// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

//go:build linux

package cgroup

import (
	"bufio"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// shmRootDir is overridable in unit tests.
var shmRootDir = "/dev/shm"

func ensureSHMDir(shmDir string) string {
	clean := strings.TrimSpace(shmDir)
	if clean == "" {
		return ""
	}
	clean = filepath.Clean(clean)
	if !isSafeSHMSubdir(clean) {
		return ""
	}
	if fi, err := os.Stat(shmRootDir); err != nil || !fi.IsDir() {
		return ""
	}
	if err := os.MkdirAll(clean, 0o700); err != nil {
		return ""
	}
	return clean
}

func isSafeSHMSubdir(p string) bool {
	root := filepath.Clean(shmRootDir)
	clean := filepath.Clean(p)
	if clean == root || !strings.HasPrefix(clean, root+string(os.PathSeparator)) {
		return false
	}
	base := filepath.Base(clean)
	return strings.HasPrefix(base, "ark-") && !strings.Contains(clean, "..")
}

// cleanupSHM removes the task's dedicated ARK_SHM_DIR and any top-level regular
// files in /dev/shm owned by os.Getuid() created at/after startedAt whose inode
// and path are not open in any live /proc/[0-9]*/fd/* or mapped in /proc/[0-9]*/maps.
func cleanupSHM(shmDir string, startedAt time.Time) int {
	removed := 0
	if clean := filepath.Clean(strings.TrimSpace(shmDir)); shmDir != "" && isSafeSHMSubdir(clean) {
		if _, err := os.Lstat(clean); err == nil {
			if os.RemoveAll(clean) == nil {
				removed++
			}
		}
	}
	if startedAt.IsZero() {
		return removed
	}
	root := filepath.Clean(shmRootDir)
	rootInfo, err := os.Stat(root)
	if err != nil || !rootInfo.IsDir() {
		return removed
	}
	var rootDev uint64
	if st, ok := rootInfo.Sys().(*syscall.Stat_t); ok {
		rootDev = uint64(st.Dev)
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return removed
	}
	type shmCandidate struct {
		path string
		ino  uint64
	}
	uid := uint32(os.Getuid())
	cutoff := startedAt.Truncate(time.Second)
	var candidates []shmCandidate
	for _, e := range entries {
		full := filepath.Join(root, e.Name())
		fi, lerr := os.Lstat(full)
		if lerr != nil || !fi.Mode().IsRegular() {
			continue
		}
		st, ok := fi.Sys().(*syscall.Stat_t)
		if !ok || st.Uid != uid {
			continue
		}
		if fi.ModTime().Before(cutoff) {
			continue
		}
		candidates = append(candidates, shmCandidate{path: full, ino: st.Ino})
	}
	if len(candidates) == 0 {
		return removed
	}
	// Snapshot-then-scan order eliminates TOCTOU races against concurrent
	// sibling processes creating new /dev/shm files: any file already present in
	// candidates will have completed fd_install before we inspect /proc.
	time.Sleep(5 * time.Millisecond)
	openPaths, openInodes, procOK := collectOpenSHMRefs(root, rootDev)
	if !procOK {
		return removed
	}
	for _, c := range candidates {
		if openPaths[c.path] || openInodes[c.ino] {
			continue
		}
		// Re-verify inode matches the snapshot so a recreated file is never removed.
		fi, lerr := os.Lstat(c.path)
		if lerr != nil || !fi.Mode().IsRegular() {
			continue
		}
		st, ok := fi.Sys().(*syscall.Stat_t)
		if !ok || st.Uid != uid || st.Ino != c.ino {
			continue
		}
		if os.Remove(c.path) == nil {
			removed++
		}
	}
	return removed
}

func collectOpenSHMRefs(root string, rootDev uint64) (map[string]bool, map[uint64]bool, bool) {
	procEntries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, nil, false
	}
	prefix := root + "/"
	openPaths := map[string]bool{}
	openInodes := map[uint64]bool{}
	for _, pe := range procEntries {
		if _, convErr := strconv.Atoi(pe.Name()); convErr != nil {
			continue
		}
		pidDir := filepath.Join("/proc", pe.Name())
		if fds, ferr := os.ReadDir(filepath.Join(pidDir, "fd")); ferr == nil {
			for _, fd := range fds {
				fdPath := filepath.Join(pidDir, "fd", fd.Name())
				target, rerr := os.Readlink(fdPath)
				if rerr != nil {
					continue
				}
				cleanTarget := strings.TrimSuffix(target, " (deleted)")
				if strings.HasPrefix(cleanTarget, prefix) {
					openPaths[filepath.Clean(cleanTarget)] = true
					if fi, serr := os.Stat(fdPath); serr == nil {
						if st, ok := fi.Sys().(*syscall.Stat_t); ok && (rootDev == 0 || uint64(st.Dev) == rootDev) {
							openInodes[st.Ino] = true
						}
					}
				}
			}
		}
		if mf, merr := os.Open(filepath.Join(pidDir, "maps")); merr == nil {
			sc := bufio.NewScanner(mf)
			for sc.Scan() {
				line := sc.Text()
				if !strings.Contains(line, prefix) {
					continue
				}
				fields := strings.Fields(line)
				if len(fields) < 6 {
					continue
				}
				if ino, ierr := strconv.ParseUint(fields[4], 10, 64); ierr == nil && ino > 0 {
					openInodes[ino] = true
				}
				mapped := strings.Join(fields[5:], " ")
				mapped = strings.TrimSuffix(mapped, " (deleted)")
				if strings.HasPrefix(mapped, prefix) {
					openPaths[filepath.Clean(mapped)] = true
				}
			}
			_ = mf.Close()
		}
	}
	return openPaths, openInodes, true
}
