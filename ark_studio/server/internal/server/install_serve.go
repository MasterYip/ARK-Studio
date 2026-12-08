// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"compress/gzip"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

const (
	installScriptPath = "/install.sh"
	installBinaryPath = "/downloads/ark-server"
)

//go:embed install.sh
var embeddedInstallScript []byte

var (
	selfBinOnce sync.Once
	selfBinPath string
	selfBinHash string
	selfBinErr  error

	selfGzipOnce sync.Once
	selfGzipPath string
	selfGzipHash string
	selfGzipErr  error
)

func resolveSelfBinary() (string, string, error) {
	selfBinOnce.Do(func() {
		exe, err := os.Executable()
		if err != nil {
			selfBinErr = err
			return
		}
		if resolved, rerr := filepath.EvalSymlinks(exe); rerr == nil {
			exe = resolved
		}
		f, err := os.Open(exe)
		if err != nil {
			selfBinErr = err
			return
		}
		defer f.Close()
		h := sha256.New()
		if _, err := io.Copy(h, f); err != nil {
			selfBinErr = err
			return
		}
		selfBinPath = exe
		selfBinHash = hex.EncodeToString(h.Sum(nil))
	})
	return selfBinPath, selfBinHash, selfBinErr
}

// resolveSelfBinaryGzip lazily builds a cached gzipped copy of this server's
// own executable (~28 MB vs ~54 MB raw) in os.TempDir so Range/resumable
// downloads work cleanly behind strict cloud/OpenI proxies.
func resolveSelfBinaryGzip() (string, string, string, error) {
	exe, rawHash, err := resolveSelfBinary()
	if err != nil {
		return "", "", "", err
	}
	selfGzipOnce.Do(func() {
		src, err := os.Open(exe)
		if err != nil {
			selfGzipErr = err
			return
		}
		defer src.Close()
		tmp, err := os.CreateTemp("", "ark-server-bin-*.gz")
		if err != nil {
			selfGzipErr = err
			return
		}
		tmpPath := tmp.Name()
		gzHash := sha256.New()
		mw := io.MultiWriter(tmp, gzHash)
		gw, err := gzip.NewWriterLevel(mw, gzip.DefaultCompression)
		if err != nil {
			tmp.Close()
			_ = os.Remove(tmpPath)
			selfGzipErr = err
			return
		}
		if _, err := io.Copy(gw, src); err != nil {
			gw.Close()
			tmp.Close()
			_ = os.Remove(tmpPath)
			selfGzipErr = err
			return
		}
		if err := gw.Close(); err != nil {
			tmp.Close()
			_ = os.Remove(tmpPath)
			selfGzipErr = err
			return
		}
		if err := tmp.Close(); err != nil {
			_ = os.Remove(tmpPath)
			selfGzipErr = err
			return
		}
		selfGzipPath = tmpPath
		selfGzipHash = hex.EncodeToString(gzHash.Sum(nil))
	})
	return selfGzipPath, rawHash, selfGzipHash, selfGzipErr
}

// getInstallScript serves the embedded one-command installer script so remote
// workstations and mainland China GPU/OpenI containers can bootstrap directly
// from this ARK server without depending on GitHub Releases.
func (c *reqCtx) getInstallScript() error {
	c.w.Header().Set("Content-Type", "text/x-shellscript; charset=utf-8")
	c.w.Header().Set("Cache-Control", "no-store")
	c.w.Header().Set("Content-Disposition", `inline; filename="install.sh"`)
	c.w.WriteHeader(http.StatusOK)
	if c.r.Method != http.MethodHead {
		_, _ = c.w.Write(embeddedInstallScript)
	}
	return nil
}

// getInstallBinary streams this server's own ark-server executable when the
// requested os/arch matches runtime.GOOS/runtime.GOARCH (with X-ARK-SHA256).
// Supports `?encoding=gzip` (~50% smaller, supports Range requests) for slow or
// size-capped container proxies. Returns 404 for other architectures so
// install.sh falls back to GitHub Releases.
func (c *reqCtx) getInstallBinary() error {
	wantOS := strings.ToLower(strings.TrimSpace(c.query.First("os", runtime.GOOS)))
	wantArch := strings.ToLower(strings.TrimSpace(c.query.First("arch", runtime.GOARCH)))
	if wantOS != runtime.GOOS || wantArch != runtime.GOARCH {
		return apiErr(http.StatusNotFound, "no local binary for requested os/arch", "BINARY_ARCH_MISMATCH")
	}
	wantGzip := strings.ToLower(strings.TrimSpace(c.query.First("encoding", ""))) == "gzip"
	if wantGzip {
		gzPath, rawHash, gzHash, err := resolveSelfBinaryGzip()
		if err != nil {
			return apiErr(http.StatusInternalServerError, "could not prepare gzipped server executable", "BINARY_UNAVAILABLE")
		}
		f, err := os.Open(gzPath)
		if err != nil {
			return apiErr(http.StatusInternalServerError, "could not open gzipped server executable", "BINARY_UNAVAILABLE")
		}
		defer f.Close()
		info, err := f.Stat()
		if err != nil {
			return apiErr(http.StatusInternalServerError, "could not stat gzipped server executable", "BINARY_UNAVAILABLE")
		}
		c.w.Header().Set("Content-Type", "application/gzip")
		c.w.Header().Set("Cache-Control", "no-store")
		c.w.Header().Set("X-ARK-SHA256", rawHash)
		c.w.Header().Set("X-ARK-GZIP-SHA256", gzHash)
		c.w.Header().Set("X-ARK-Encoding", "gzip")
		c.w.Header().Set("X-ARK-OS", runtime.GOOS)
		c.w.Header().Set("X-ARK-Arch", runtime.GOARCH)
		c.w.Header().Set("Content-Disposition", `attachment; filename="ark-server.gz"`)
		http.ServeContent(c.w, c.r, "ark-server.gz", info.ModTime(), f)
		return nil
	}

	exe, hash, err := resolveSelfBinary()
	if err != nil {
		return apiErr(http.StatusInternalServerError, "could not read server executable", "BINARY_UNAVAILABLE")
	}
	f, err := os.Open(exe)
	if err != nil {
		return apiErr(http.StatusInternalServerError, "could not open server executable", "BINARY_UNAVAILABLE")
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return apiErr(http.StatusInternalServerError, "could not stat server executable", "BINARY_UNAVAILABLE")
	}
	c.w.Header().Set("Content-Type", "application/octet-stream")
	c.w.Header().Set("Cache-Control", "no-store")
	c.w.Header().Set("X-ARK-SHA256", hash)
	c.w.Header().Set("X-ARK-OS", runtime.GOOS)
	c.w.Header().Set("X-ARK-Arch", runtime.GOARCH)
	c.w.Header().Set("Content-Disposition", `attachment; filename="ark-server"`)
	http.ServeContent(c.w, c.r, "ark-server", info.ModTime(), f)
	return nil
}
