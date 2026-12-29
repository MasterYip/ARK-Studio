// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

//go:build !windows

package xmind

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/unix"
)

func wrapPathErr(op, path string, err error) error {
	if err == nil {
		return nil
	}
	return &os.PathError{Op: op, Path: path, Err: err}
}

func isSymlinkOrNonRegularAt(dirFD int, name string, openErr error) bool {
	if errors.Is(openErr, unix.ELOOP) || errors.Is(openErr, unix.EMLINK) {
		return true
	}
	var st unix.Stat_t
	if unix.Fstatat(dirFD, name, &st, unix.AT_SYMLINK_NOFOLLOW) == nil {
		return (st.Mode & unix.S_IFMT) != unix.S_IFREG
	}
	return false
}

func openRegularNoFollowAt(dirFD int, fullPath, baseName string) (*os.File, os.FileInfo, error) {
	fd, err := unix.Openat(dirFD, baseName, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		if isSymlinkOrNonRegularAt(dirFD, baseName, err) {
			return nil, nil, &Error{Code: "XMIND_UNSAFE_ARCHIVE", Status: 400, Message: "XMind target must be a regular file (symlinks rejected)."}
		}
		return nil, nil, wrapPathErr("open", fullPath, err)
	}
	f := os.NewFile(uintptr(fd), fullPath)
	fi, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, nil, err
	}
	if !fi.Mode().IsRegular() {
		_ = f.Close()
		return nil, nil, &Error{Code: "XMIND_UNSAFE_ARCHIVE", Status: 400, Message: "XMind target must be a regular file (symlinks rejected)."}
	}
	return f, fi, nil
}

func openAndLockTargetAt(parentFD int, fullPath, baseName string, lock bool) (*os.File, os.FileInfo, error) {
	for attempt := 0; attempt < 16; attempt++ {
		f, fi, err := openRegularNoFollowAt(parentFD, fullPath, baseName)
		if err != nil {
			return nil, nil, err
		}
		if !lock {
			return f, fi, nil
		}
		if err := unix.Flock(int(f.Fd()), unix.LOCK_EX); err != nil {
			_ = f.Close()
			return nil, nil, wrapPathErr("flock", fullPath, err)
		}
		// Confirm baseName in parentFD still points to the locked inode (a peer
		// process holding the previous lock could have atomically renamed a new
		// inode over baseName before releasing its lock).
		chkFile, chkInfo, err := openRegularNoFollowAt(parentFD, fullPath, baseName)
		if err != nil {
			_ = unix.Flock(int(f.Fd()), unix.LOCK_UN)
			_ = f.Close()
			return nil, nil, err
		}
		same := os.SameFile(fi, chkInfo)
		_ = chkFile.Close()
		if same {
			return f, fi, nil
		}
		_ = unix.Flock(int(f.Fd()), unix.LOCK_UN)
		_ = f.Close()
	}
	return nil, nil, &Error{Code: "XMIND_CONFLICT", Status: 409, Message: "The .xmind file changed since it was loaded; reload before saving."}
}

func verifyTargetUnchangedAt(parentFD int, fullPath, baseName string, origInfo os.FileInfo, expectedRev string) error {
	curFile, curInfo, err := openRegularNoFollowAt(parentFD, fullPath, baseName)
	if err != nil {
		if errors.Is(err, unix.ENOENT) {
			return &Error{Code: "XMIND_CONFLICT", Status: 409, Message: "The .xmind file changed since it was loaded; reload before saving."}
		}
		return err
	}
	defer curFile.Close()

	if !os.SameFile(origInfo, curInfo) {
		return &Error{Code: "XMIND_CONFLICT", Status: 409, Message: "The .xmind file changed since it was loaded; reload before saving."}
	}
	curBytes, err := readBoundedRegularFile(curFile, curInfo.Size())
	if err != nil {
		if IsCode(err, "XMIND_LIMIT_EXCEEDED") {
			return &Error{Code: "XMIND_CONFLICT", Status: 409, Message: "The .xmind file changed since it was loaded; reload before saving."}
		}
		return err
	}
	sum := sha256.Sum256(curBytes)
	if hex.EncodeToString(sum[:]) != expectedRev {
		return &Error{Code: "XMIND_CONFLICT", Status: 409, Message: "The .xmind file changed since it was loaded; reload before saving."}
	}
	return nil
}

func createSyncedTempAt(dirFD int, dirLabel, prefix string, data []byte, perm os.FileMode) (string, error) {
	for attempt := 0; attempt < 8; attempt++ {
		var rnd [12]byte
		if _, err := rand.Read(rnd[:]); err != nil {
			return "", err
		}
		name := fmt.Sprintf("%s%s.tmp", prefix, hex.EncodeToString(rnd[:]))
		fd, err := unix.Openat(dirFD, name, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, uint32(perm))
		if err != nil {
			if errors.Is(err, unix.EEXIST) {
				continue
			}
			return "", wrapPathErr("open", filepath.Join(dirLabel, name), err)
		}
		f := os.NewFile(uintptr(fd), filepath.Join(dirLabel, name))
		writeErr := func() error {
			if _, err := f.Write(data); err != nil {
				_ = f.Close()
				return err
			}
			if err := f.Chmod(perm); err != nil {
				_ = f.Close()
				return err
			}
			if err := f.Sync(); err != nil {
				_ = f.Close()
				return err
			}
			return f.Close()
		}()
		if writeErr != nil {
			_ = unix.Unlinkat(dirFD, name, 0)
			return "", writeErr
		}
		return name, nil
	}
	return "", &Error{Code: "XMIND_UNSAFE_ARCHIVE", Status: 400, Message: "Could not allocate exclusive temporary XMind file."}
}

func writeBackupAt(parentFD int, parentDir, baseName, revBefore string, raw []byte) (int, string, error) {
	const backupSubdir = ".ark-xmind-backups"
	backupDirPath := filepath.Join(parentDir, backupSubdir)

	var bst unix.Stat_t
	if err := unix.Fstatat(parentFD, backupSubdir, &bst, unix.AT_SYMLINK_NOFOLLOW); err == nil {
		if (bst.Mode & unix.S_IFMT) != unix.S_IFDIR {
			return -1, "", &Error{Code: "XMIND_UNSAFE_ARCHIVE", Status: 400, Message: "Backup directory is not a regular directory."}
		}
	} else if errors.Is(err, unix.ENOENT) {
		if merr := unix.Mkdirat(parentFD, backupSubdir, 0o700); merr != nil && !errors.Is(merr, unix.EEXIST) {
			return -1, "", wrapPathErr("mkdir", backupDirPath, merr)
		}
	} else {
		return -1, "", wrapPathErr("lstat", backupDirPath, err)
	}

	bdirFD, err := unix.Openat(parentFD, backupSubdir, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		if errors.Is(err, unix.ELOOP) || errors.Is(err, unix.ENOTDIR) || errors.Is(err, unix.EMLINK) {
			return -1, "", &Error{Code: "XMIND_UNSAFE_ARCHIVE", Status: 400, Message: "Backup directory is not a regular directory."}
		}
		return -1, "", wrapPathErr("open", backupDirPath, err)
	}

	tmpBak, err := createSyncedTempAt(bdirFD, backupDirPath, ".xmind-bak-", raw, 0o600)
	if err != nil {
		_ = unix.Close(bdirFD)
		return -1, "", err
	}
	cleanupTmpBak := true
	defer func() {
		if cleanupTmpBak {
			_ = unix.Unlinkat(bdirFD, tmpBak, 0)
		}
	}()

	stem, ts, shortRev := formatBackupParts(baseName, revBefore, time.Now())
	cand := fmt.Sprintf("%s.%s.%s.xmind", stem, ts, shortRev)

	for attempt := 0; attempt < 6; attempt++ {
		var dstSt unix.Stat_t
		if err := unix.Fstatat(bdirFD, cand, &dstSt, unix.AT_SYMLINK_NOFOLLOW); err == nil {
			if (dstSt.Mode & unix.S_IFMT) != unix.S_IFREG {
				_ = unix.Close(bdirFD)
				return -1, "", &Error{Code: "XMIND_UNSAFE_ARCHIVE", Status: 400, Message: "Backup target is not a regular file (symlinks rejected)."}
			}
			// A regular backup from the same second already exists; avoid overwriting it.
			var suffix [4]byte
			_, _ = rand.Read(suffix[:])
			cand = fmt.Sprintf("%s.%s.%s-%s.xmind", stem, ts, shortRev, hex.EncodeToString(suffix[:]))
			continue
		} else if !errors.Is(err, unix.ENOENT) {
			_ = unix.Close(bdirFD)
			return -1, "", wrapPathErr("lstat", filepath.Join(backupDirPath, cand), err)
		}

		if err := renameNoReplaceAt(bdirFD, tmpBak, bdirFD, cand); err != nil {
			if errors.Is(err, unix.EEXIST) {
				continue
			}
			_ = unix.Close(bdirFD)
			return -1, "", wrapPathErr("rename", filepath.Join(backupDirPath, cand), err)
		}
		cleanupTmpBak = false
		_ = unix.Fsync(bdirFD)
		return bdirFD, cand, nil
	}

	_ = unix.Close(bdirFD)
	return -1, "", &Error{Code: "XMIND_UNSAFE_ARCHIVE", Status: 400, Message: "Could not publish exclusive XMind backup file."}
}

func patchFileOS(path string, req PatchRequest) (*PatchResult, error) {
	if !req.DryRun {
		patchWriteMu.Lock()
		defer patchWriteMu.Unlock()
	}

	cleanPath := filepath.Clean(path)
	parentDir := filepath.Dir(cleanPath)
	baseName := filepath.Base(cleanPath)
	if baseName == "" || baseName == "." || baseName == ".." || baseName == string(filepath.Separator) {
		return nil, &Error{Code: "XMIND_UNSAFE_ARCHIVE", Status: 400, Message: "XMind target must be a regular file (symlinks rejected)."}
	}

	parentFD, err := unix.Open(parentDir, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, wrapPathErr("open", parentDir, err)
	}
	defer unix.Close(parentFD)

	origFile, origInfo, err := openAndLockTargetAt(parentFD, cleanPath, baseName, !req.DryRun)
	if err != nil {
		return nil, err
	}
	defer func() {
		if !req.DryRun {
			_ = unix.Flock(int(origFile.Fd()), unix.LOCK_UN)
		}
		_ = origFile.Close()
	}()

	raw, err := readBoundedRegularFile(origFile, origInfo.Size())
	if err != nil {
		return nil, err
	}
	outBytes, res, err := patchBytesRaw(raw, req)
	if err != nil {
		return nil, err
	}
	if req.DryRun {
		return res, nil
	}

	tmpName, err := createSyncedTempAt(parentFD, parentDir, ".xmind-patch-", outBytes, origInfo.Mode().Perm())
	if err != nil {
		return nil, err
	}
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = unix.Unlinkat(parentFD, tmpName, 0)
		}
	}()

	runBeforeCommitHook(cleanPath)

	// Re-verify via O_NOFOLLOW that the live target is still the identical
	// regular file inode and SHA-256 before writing backup or committing.
	if err := verifyTargetUnchangedAt(parentFD, cleanPath, baseName, origInfo, res.RevisionBefore); err != nil {
		return nil, err
	}

	bdirFD, backupName, err := writeBackupAt(parentFD, parentDir, baseName, res.RevisionBefore, raw)
	if err != nil {
		return nil, err
	}
	defer unix.Close(bdirFD)

	// Final pre-rename verification so an external write landing during backup
	// creation still aborts cleanly with 409 without losing external bytes.
	if err := verifyTargetUnchangedAt(parentFD, cleanPath, baseName, origInfo, res.RevisionBefore); err != nil {
		_ = unix.Unlinkat(bdirFD, backupName, 0)
		return nil, err
	}

	if err := unix.Renameat(parentFD, tmpName, parentFD, baseName); err != nil {
		_ = unix.Unlinkat(bdirFD, backupName, 0)
		return nil, wrapPathErr("rename", cleanPath, err)
	}
	cleanupTmp = false
	_ = unix.Fsync(parentFD)
	res.BackupFile = backupName
	return res, nil
}

// linkNoReplaceAt publishes oldName as newName without ever overwriting an
// existing entry (regular file, directory, or symlink). Used on non-Linux Unix
// and on Linux filesystems that do not implement renameat2(RENAME_NOREPLACE).
func linkNoReplaceAt(oldDirFD int, oldName string, newDirFD int, newName string) error {
	if err := unix.Linkat(oldDirFD, oldName, newDirFD, newName, 0); err != nil {
		if errors.Is(err, unix.EEXIST) {
			return unix.EEXIST
		}
		return &Error{Code: "XMIND_UNSAFE_ARCHIVE", Status: 400, Message: "Backup filesystem does not support atomic non-replacing file creation."}
	}
	_ = unix.Unlinkat(oldDirFD, oldName, 0)
	return nil
}

func atomicReplaceForTest(srcPath, dstPath string) error {
	return os.Rename(srcPath, dstPath)
}
