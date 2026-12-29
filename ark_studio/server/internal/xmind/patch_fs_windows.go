// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

//go:build windows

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
	"unsafe"

	"golang.org/x/sys/windows"
)

// winPatchLockOffset is a 1 GiB sentinel byte offset (well beyond MaxArchiveBytes = 20 MiB)
// locked via LockFileEx so concurrent writers block cleanly across processes without
// causing ERROR_LOCK_VIOLATION on normal [0, MaxArchiveBytes) file reads.
const winPatchLockOffset uint32 = 0x40000000

type fileRenameInformationWin struct {
	ReplaceIfExists uint32
	RootDirectory   windows.Handle
	FileNameLength  uint32
	FileName        [1]uint16
}

func sameHandleIdentityWin(a, b windows.ByHandleFileInformation) bool {
	return a.VolumeSerialNumber == b.VolumeSerialNumber &&
		a.FileIndexHigh == b.FileIndexHigh &&
		a.FileIndexLow == b.FileIndexLow
}

func isWinTransientConflictErr(err error) bool {
	return errors.Is(err, windows.ERROR_FILE_NOT_FOUND) ||
		errors.Is(err, windows.ERROR_PATH_NOT_FOUND) ||
		errors.Is(err, windows.ERROR_SHARING_VIOLATION) ||
		errors.Is(err, windows.ERROR_LOCK_VIOLATION) ||
		errors.Is(err, windows.ERROR_DELETE_PENDING) ||
		os.IsNotExist(err)
}

func checkPathReparseOrDirWin(path string) *Error {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil
	}
	attrs, err := windows.GetFileAttributes(p)
	if err != nil || attrs == windows.INVALID_FILE_ATTRIBUTES {
		return nil
	}
	if (attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT) != 0 ||
		(attrs&windows.FILE_ATTRIBUTE_DIRECTORY) != 0 {
		return &Error{Code: "XMIND_UNSAFE_ARCHIVE", Status: 400, Message: "XMind target must be a regular file (symlinks rejected)."}
	}
	return nil
}

func openRegularNoFollowWin(path string) (*os.File, windows.ByHandleFileInformation, os.FileInfo, error) {
	var zeroBHFI windows.ByHandleFileInformation
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, zeroBHFI, nil, err
	}
	h, err := windows.CreateFile(
		p,
		windows.GENERIC_READ,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil,
		windows.OPEN_EXISTING,
		windows.FILE_ATTRIBUTE_NORMAL|windows.FILE_FLAG_OPEN_REPARSE_POINT,
		0,
	)
	if err != nil {
		// On Windows, opening a directory junction or directory without FILE_FLAG_BACKUP_SEMANTICS
		// fails with ERROR_ACCESS_DENIED; check attributes so reparse points/directories return 400 XMIND_UNSAFE_ARCHIVE.
		if xe := checkPathReparseOrDirWin(path); xe != nil {
			return nil, zeroBHFI, nil, xe
		}
		return nil, zeroBHFI, nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	var bhfi windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &bhfi); err != nil {
		_ = windows.CloseHandle(h)
		return nil, zeroBHFI, nil, &os.PathError{Op: "stat", Path: path, Err: err}
	}
	if (bhfi.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT) != 0 ||
		(bhfi.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY) != 0 {
		_ = windows.CloseHandle(h)
		return nil, zeroBHFI, nil, &Error{Code: "XMIND_UNSAFE_ARCHIVE", Status: 400, Message: "XMind target must be a regular file (symlinks rejected)."}
	}
	f := os.NewFile(uintptr(h), path)
	fi, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, zeroBHFI, nil, err
	}
	if !fi.Mode().IsRegular() {
		_ = f.Close()
		return nil, zeroBHFI, nil, &Error{Code: "XMIND_UNSAFE_ARCHIVE", Status: 400, Message: "XMind target must be a regular file (symlinks rejected)."}
	}
	return f, bhfi, fi, nil
}

func lockTargetHandleWin(h windows.Handle) error {
	ol := windows.Overlapped{Offset: winPatchLockOffset}
	return windows.LockFileEx(h, windows.LOCKFILE_EXCLUSIVE_LOCK, 0, 1, 0, &ol)
}

func unlockTargetHandleWin(h windows.Handle) error {
	ol := windows.Overlapped{Offset: winPatchLockOffset}
	return windows.UnlockFileEx(h, 0, 1, 0, &ol)
}

func openAndLockTargetWin(cleanPath string, lock bool) (*os.File, windows.ByHandleFileInformation, os.FileInfo, error) {
	var zeroBHFI windows.ByHandleFileInformation
	for attempt := 0; attempt < 16; attempt++ {
		f, bhfi, fi, err := openRegularNoFollowWin(cleanPath)
		if err != nil {
			return nil, zeroBHFI, nil, err
		}
		if !lock {
			return f, bhfi, fi, nil
		}
		if err := lockTargetHandleWin(windows.Handle(f.Fd())); err != nil {
			_ = f.Close()
			return nil, zeroBHFI, nil, &os.PathError{Op: "lock", Path: cleanPath, Err: err}
		}
		// Confirm cleanPath still resolves (without following reparse points) to
		// the exact file index we just locked, in case another process holding the
		// previous lock atomically replaced cleanPath right before unlocking.
		chkFile, chkBHFI, _, err := openRegularNoFollowWin(cleanPath)
		if err != nil {
			_ = unlockTargetHandleWin(windows.Handle(f.Fd()))
			_ = f.Close()
			if IsCode(err, "XMIND_UNSAFE_ARCHIVE") {
				return nil, zeroBHFI, nil, err
			}
			if isWinTransientConflictErr(err) || errors.Is(err, windows.ERROR_ACCESS_DENIED) {
				return nil, zeroBHFI, nil, &Error{Code: "XMIND_CONFLICT", Status: 409, Message: "The .xmind file changed since it was loaded; reload before saving."}
			}
			return nil, zeroBHFI, nil, err
		}
		same := sameHandleIdentityWin(bhfi, chkBHFI)
		_ = chkFile.Close()
		if same {
			return f, bhfi, fi, nil
		}
		_ = unlockTargetHandleWin(windows.Handle(f.Fd()))
		_ = f.Close()
	}
	return nil, zeroBHFI, nil, &Error{Code: "XMIND_CONFLICT", Status: 409, Message: "The .xmind file changed since it was loaded; reload before saving."}
}

func verifyTargetUnchangedWin(path string, origBHFI windows.ByHandleFileInformation, expectedRev string) error {
	curFile, curBHFI, curInfo, err := openRegularNoFollowWin(path)
	if err != nil {
		if IsCode(err, "XMIND_UNSAFE_ARCHIVE") {
			return err
		}
		if isWinTransientConflictErr(err) || errors.Is(err, windows.ERROR_ACCESS_DENIED) {
			return &Error{Code: "XMIND_CONFLICT", Status: 409, Message: "The .xmind file changed since it was loaded; reload before saving."}
		}
		return err
	}
	defer curFile.Close()
	if !sameHandleIdentityWin(origBHFI, curBHFI) {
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

func openParentDirWin(parentDir string) (windows.Handle, error) {
	p, err := windows.UTF16PtrFromString(parentDir)
	if err != nil {
		return windows.InvalidHandle, err
	}
	h, err := windows.CreateFile(
		p,
		windows.GENERIC_READ|windows.GENERIC_WRITE|windows.SYNCHRONIZE,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil,
		windows.OPEN_EXISTING,
		windows.FILE_FLAG_BACKUP_SEMANTICS,
		0,
	)
	if err != nil {
		return windows.InvalidHandle, &os.PathError{Op: "open", Path: parentDir, Err: err}
	}
	return h, nil
}

// ntPosixRenameInDirWin atomically replaces dstBaseName inside parentDirHandle
// with tmpPath using FILE_RENAME_REPLACE_IF_EXISTS | FILE_RENAME_POSIX_SEMANTICS.
// POSIX rename semantics on NTFS unlink the old directory entry immediately even
// while the caller (and any contending peer processes) still hold open handles
// and LockFileEx on the previous target inode.
func ntPosixRenameInDirWin(parentDirHandle windows.Handle, tmpPath, dstBaseName string) error {
	tmpPtr, err := windows.UTF16PtrFromString(tmpPath)
	if err != nil {
		return err
	}
	tmpHandle, err := windows.CreateFile(
		tmpPtr,
		windows.DELETE|windows.SYNCHRONIZE,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil,
		windows.OPEN_EXISTING,
		windows.FILE_ATTRIBUTE_NORMAL|windows.FILE_FLAG_OPEN_REPARSE_POINT,
		0,
	)
	if err != nil {
		return &os.PathError{Op: "open", Path: tmpPath, Err: err}
	}
	defer windows.CloseHandle(tmpHandle)

	newNameUTF16, err := windows.UTF16FromString(dstBaseName)
	if err != nil {
		return err
	}
	charCount := len(newNameUTF16) - 1
	fileNameLen := charCount * 2
	var dummy fileRenameInformationWin
	bufferSize := int(unsafe.Offsetof(dummy.FileName)) + fileNameLen
	buffer := make([]byte, bufferSize)
	info := (*fileRenameInformationWin)(unsafe.Pointer(&buffer[0]))
	info.ReplaceIfExists = windows.FILE_RENAME_REPLACE_IF_EXISTS | windows.FILE_RENAME_POSIX_SEMANTICS
	info.RootDirectory = parentDirHandle
	info.FileNameLength = uint32(fileNameLen)
	if charCount > 0 {
		copy(unsafe.Slice(&info.FileName[0], charCount), newNameUTF16[:charCount])
	}
	// WDK _FILE_INFORMATION_CLASS::FileRenameInformationEx = 65 (immediately
	// after FileDispositionInformationEx = 64). Unlike legacy class 10
	// (FileRenameInformation, whose first field is a 1-byte BOOLEAN), class 65
	// interprets the 32-bit Flags mask including FILE_RENAME_POSIX_SEMANTICS.
	const ntFileRenameInformationEx = 65
	var iosb windows.IO_STATUS_BLOCK
	if err := windows.NtSetInformationFile(tmpHandle, &iosb, &buffer[0], uint32(bufferSize), ntFileRenameInformationEx); err != nil {
		return &os.PathError{Op: "rename", Path: dstBaseName, Err: err}
	}
	return nil
}

func createExclusiveSyncedFileWin(dir, prefix string, data []byte, perm os.FileMode) (string, error) {
	for attempt := 0; attempt < 8; attempt++ {
		var rnd [12]byte
		if _, err := rand.Read(rnd[:]); err != nil {
			return "", err
		}
		p := filepath.Join(dir, fmt.Sprintf("%s%s.tmp", prefix, hex.EncodeToString(rnd[:])))
		f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
		if err != nil {
			if errors.Is(err, os.ErrExist) {
				continue
			}
			return "", err
		}
		if _, err := f.Write(data); err != nil {
			_ = f.Close()
			_ = os.Remove(p)
			return "", err
		}
		if err := f.Sync(); err != nil {
			_ = f.Close()
			_ = os.Remove(p)
			return "", err
		}
		if err := f.Close(); err != nil {
			_ = os.Remove(p)
			return "", err
		}
		return p, nil
	}
	return "", &Error{Code: "XMIND_UNSAFE_ARCHIVE", Status: 400, Message: "Could not allocate exclusive temporary XMind file."}
}

func openVerifiedBackupDirWin(backupDir string) (windows.Handle, error) {
	p, err := windows.UTF16PtrFromString(backupDir)
	if err != nil {
		return windows.InvalidHandle, err
	}
	if attrs, aerr := windows.GetFileAttributes(p); aerr == nil && attrs != windows.INVALID_FILE_ATTRIBUTES {
		if (attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT) != 0 || (attrs&windows.FILE_ATTRIBUTE_DIRECTORY) == 0 {
			return windows.InvalidHandle, &Error{Code: "XMIND_UNSAFE_ARCHIVE", Status: 400, Message: "Backup directory is not a regular directory."}
		}
	} else if errors.Is(aerr, windows.ERROR_FILE_NOT_FOUND) {
		if merr := windows.CreateDirectory(p, nil); merr != nil && !errors.Is(merr, windows.ERROR_ALREADY_EXISTS) {
			return windows.InvalidHandle, &os.PathError{Op: "mkdir", Path: backupDir, Err: merr}
		}
	} else if aerr != nil {
		return windows.InvalidHandle, &os.PathError{Op: "lstat", Path: backupDir, Err: aerr}
	}

	// Open without FILE_SHARE_DELETE and with FILE_FLAG_OPEN_REPARSE_POINT so the
	// backup directory is verified non-reparse and cannot be replaced or renamed
	// while the backup is staged and published.
	h, err := windows.CreateFile(
		p,
		windows.FILE_LIST_DIRECTORY,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE,
		nil,
		windows.OPEN_EXISTING,
		windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT,
		0,
	)
	if err != nil {
		return windows.InvalidHandle, &Error{Code: "XMIND_UNSAFE_ARCHIVE", Status: 400, Message: "Backup directory is not a regular directory."}
	}
	var bhfi windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &bhfi); err != nil {
		_ = windows.CloseHandle(h)
		return windows.InvalidHandle, &os.PathError{Op: "stat", Path: backupDir, Err: err}
	}
	if (bhfi.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT) != 0 ||
		(bhfi.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY) == 0 {
		_ = windows.CloseHandle(h)
		return windows.InvalidHandle, &Error{Code: "XMIND_UNSAFE_ARCHIVE", Status: 400, Message: "Backup directory is not a regular directory."}
	}
	return h, nil
}

func writeBackupWin(parentDir, baseName, revBefore string, raw []byte) (string, string, error) {
	backupDir := filepath.Join(parentDir, ".ark-xmind-backups")
	bdirHandle, err := openVerifiedBackupDirWin(backupDir)
	if err != nil {
		return "", "", err
	}
	defer windows.CloseHandle(bdirHandle)

	tmpBak, err := createExclusiveSyncedFileWin(backupDir, ".xmind-bak-", raw, 0o600)
	if err != nil {
		return "", "", err
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpBak)
		}
	}()
	tmpPtr, err := windows.UTF16PtrFromString(tmpBak)
	if err != nil {
		return "", "", err
	}

	stem, ts, shortRev := formatBackupParts(baseName, revBefore, time.Now())
	cand := fmt.Sprintf("%s.%s.%s.xmind", stem, ts, shortRev)
	for attempt := 0; attempt < 6; attempt++ {
		dst := filepath.Join(backupDir, cand)
		dstPtr, err := windows.UTF16PtrFromString(dst)
		if err != nil {
			return "", "", err
		}
		if attrs, aerr := windows.GetFileAttributes(dstPtr); aerr == nil && attrs != windows.INVALID_FILE_ATTRIBUTES {
			if (attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT) != 0 || (attrs&windows.FILE_ATTRIBUTE_DIRECTORY) != 0 {
				return "", "", &Error{Code: "XMIND_UNSAFE_ARCHIVE", Status: 400, Message: "Backup target is not a regular file (symlinks rejected)."}
			}
			var suffix [4]byte
			_, _ = rand.Read(suffix[:])
			cand = fmt.Sprintf("%s.%s.%s-%s.xmind", stem, ts, shortRev, hex.EncodeToString(suffix[:]))
			continue
		} else if aerr != nil && !errors.Is(aerr, windows.ERROR_FILE_NOT_FOUND) {
			return "", "", &os.PathError{Op: "lstat", Path: dst, Err: aerr}
		}

		// MoveFileEx with flags=0 (no MOVEFILE_REPLACE_EXISTING) is atomic non-replacing.
		if err := windows.MoveFileEx(tmpPtr, dstPtr, 0); err != nil {
			if errors.Is(err, windows.ERROR_ALREADY_EXISTS) || errors.Is(err, windows.ERROR_FILE_EXISTS) {
				continue
			}
			return "", "", &os.PathError{Op: "rename", Path: dst, Err: err}
		}
		cleanup = false
		return dst, cand, nil
	}
	return "", "", &Error{Code: "XMIND_UNSAFE_ARCHIVE", Status: 400, Message: "Could not publish exclusive XMind backup file."}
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

	parentDirHandle, err := openParentDirWin(parentDir)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(parentDirHandle)

	origFile, origBHFI, origInfo, err := openAndLockTargetWin(cleanPath, !req.DryRun)
	if err != nil {
		return nil, err
	}
	defer func() {
		if !req.DryRun {
			_ = unlockTargetHandleWin(windows.Handle(origFile.Fd()))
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

	tmpPath, err := createExclusiveSyncedFileWin(parentDir, ".xmind-patch-", outBytes, origInfo.Mode().Perm())
	if err != nil {
		return nil, err
	}
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpPath)
		}
	}()

	runBeforeCommitHook(cleanPath)

	if err := verifyTargetUnchangedWin(cleanPath, origBHFI, res.RevisionBefore); err != nil {
		return nil, err
	}
	backupPath, backupName, err := writeBackupWin(parentDir, baseName, res.RevisionBefore, raw)
	if err != nil {
		return nil, err
	}
	if err := verifyTargetUnchangedWin(cleanPath, origBHFI, res.RevisionBefore); err != nil {
		_ = os.Remove(backupPath)
		return nil, err
	}

	if err := ntPosixRenameInDirWin(parentDirHandle, tmpPath, baseName); err != nil {
		_ = os.Remove(backupPath)
		if vErr := verifyTargetUnchangedWin(cleanPath, origBHFI, res.RevisionBefore); vErr != nil {
			return nil, vErr
		}
		if isWinTransientConflictErr(err) || errors.Is(err, windows.ERROR_ACCESS_DENIED) {
			return nil, &Error{Code: "XMIND_CONFLICT", Status: 409, Message: "The .xmind file changed since it was loaded; reload before saving."}
		}
		return nil, err
	}
	cleanupTmp = false
	res.BackupFile = backupName
	return res, nil
}

func atomicReplaceForTest(srcPath, dstPath string) error {
	cleanDst := filepath.Clean(dstPath)
	parentH, err := openParentDirWin(filepath.Dir(cleanDst))
	if err != nil {
		return err
	}
	defer windows.CloseHandle(parentH)
	return ntPosixRenameInDirWin(parentH, filepath.Clean(srcPath), filepath.Base(cleanDst))
}
