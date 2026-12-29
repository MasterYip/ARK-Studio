// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package remoteworker

// General SSH-equivalent device RPC handlers (T-0929): synchronous command
// execution (exec.run) and sandboxed on-demand filesystem operations
// (fs.stat / fs.list / fs.read / fs.write) over the outbound WSS tunnel.

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	defaultSyncExecTimeout = 60
	maxSyncExecTimeout     = 300
	defaultSyncExecBytes   = 512 << 10 // 512 KiB per stream
	maxSyncExecBytes       = 2 << 20   // 2 MiB per stream
	defaultFSReadBytes     = 256 << 10 // 256 KiB
	maxFSReadBytes         = 4 << 20   // 4 MiB
	maxFSWriteBytes        = 8 << 20   // 8 MiB
	defaultFSListLimit     = 200
	maxFSListLimit         = 2000
)

type limitedBuffer struct {
	buf       bytes.Buffer
	max       int
	truncated bool
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	if l.max <= 0 {
		l.max = defaultSyncExecBytes
	}
	remain := l.max - l.buf.Len()
	if remain > 0 {
		if len(p) <= remain {
			l.buf.Write(p)
		} else {
			l.buf.Write(p[:remain])
			l.truncated = true
		}
	} else if len(p) > 0 {
		l.truncated = true
	}
	return len(p), nil
}

func (c *Client) allowedRoots() []string {
	if c.supervisor != nil {
		if roots := c.supervisor.Roots(); len(roots) > 0 {
			return roots
		}
		if c.supervisor.AllowUnrestrictedFS() {
			return nil
		}
	}
	if cfgRoots := c.currentWorkRoots(); len(cfgRoots) > 0 {
		out := canonicalizeWorkRoots(cfgRoots)
		if len(out) > 0 {
			return out
		}
	}
	if c.isUnrestrictedFS() {
		return nil
	}
	if dir := strings.TrimSpace(c.currentDir()); dir != "" {
		return []string{dir}
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return []string{home}
	}
	if cwd, err := os.Getwd(); err == nil && cwd != "" {
		return []string{cwd}
	}
	return nil
}

func (c *Client) defaultRoot() string {
	roots := c.allowedRoots()
	if len(roots) > 0 {
		return roots[0]
	}
	if c.isUnrestrictedFS() {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			return home
		}
	}
	return "."
}

// resolveDevicePath validates and resolves rawPath against this device's allowed roots
// (or any OS-user-accessible path when AllowUnrestrictedFS is explicitly enabled).
// Rejects NUL bytes and dangling symlinks pointing outside allowed roots.
func (c *Client) resolveDevicePath(rawPath string, allowMissing bool) (string, error) {
	if strings.ContainsRune(rawPath, 0) {
		return "", errors.New("path contains NUL byte")
	}
	unrestricted := c.isUnrestrictedFS()
	roots := c.allowedRoots()
	if !unrestricted && len(roots) == 0 {
		return "", errors.New("no allowed root directory configured on device")
	}
	p := strings.TrimSpace(rawPath)
	if p == "" || p == "." {
		if len(roots) > 0 {
			return roots[0], nil
		}
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			return home, nil
		}
		if cwd, err := os.Getwd(); err == nil && cwd != "" {
			return cwd, nil
		}
		return "", errors.New("no default directory available")
	}
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, "~\\") {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			if p == "~" {
				p = home
			} else {
				p = filepath.Join(home, p[2:])
			}
		}
	}
	if !filepath.IsAbs(p) {
		if len(roots) > 0 {
			p = filepath.Join(roots[0], p)
		} else if home, err := os.UserHomeDir(); err == nil && home != "" {
			p = filepath.Join(home, p)
		} else {
			abs, err := filepath.Abs(p)
			if err != nil {
				return "", err
			}
			p = abs
		}
	}
	evalTarget, err := resolveSymlinksAllowMissing(p)
	if err != nil {
		return "", err
	}
	if !allowMissing {
		if _, statErr := os.Stat(evalTarget); statErr != nil {
			return "", statErr
		}
	}
	if unrestricted {
		return evalTarget, nil
	}
	for _, root := range roots {
		evalRoot := root
		if r, err := resolveSymlinksAllowMissing(root); err == nil {
			evalRoot = r
		}
		if pathWithinRoot(evalTarget, evalRoot) {
			return evalTarget, nil
		}
	}
	return "", fmt.Errorf("path %q is outside device allowed roots", rawPath)
}

func pathWithinRoot(target, root string) bool {
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

// resolveDeviceWorkDir resolves an execution working directory for exec.start or exec.run.
func (c *Client) resolveDeviceWorkDir(rawCwd string) (string, error) {
	if c.currentMode() == ModeWorkspace {
		if dir := c.currentDir(); dir != "" {
			return SafeSubdir(dir, rawCwd)
		}
	}
	p, err := c.resolveDevicePath(rawCwd, false)
	if err != nil {
		return "", err
	}
	st, err := os.Stat(p)
	if err != nil {
		return "", err
	}
	if !st.IsDir() {
		return "", fmt.Errorf("cwd is not a directory: %s", p)
	}
	return p, nil
}

func (c *Client) handleDeviceMessage(ctx context.Context, in Envelope, enqueue func(string, string, any)) bool {
	switch in.Type {
	case MsgExecRun:
		var req ExecRunPayload
		if err := json.Unmarshal(in.Payload, &req); err != nil {
			enqueue(MsgExecRunResp, in.ID, ExecRunRespPayload{ExitCode: -1, Error: "invalid exec.run payload"})
			return true
		}
		go func(reqID string, p ExecRunPayload) {
			enqueue(MsgExecRunResp, reqID, c.runSyncExec(ctx, p))
		}(in.ID, req)
		return true
	case MsgFSStat:
		var req FSStatPayload
		if err := json.Unmarshal(in.Payload, &req); err != nil {
			enqueue(MsgFSStatResp, in.ID, FSStatRespPayload{Error: "invalid fs.stat payload"})
			return true
		}
		go func(reqID string, p FSStatPayload) {
			enqueue(MsgFSStatResp, reqID, c.handleFSStat(p))
		}(in.ID, req)
		return true
	case MsgFSList:
		var req FSListPayload
		if err := json.Unmarshal(in.Payload, &req); err != nil {
			enqueue(MsgFSListResp, in.ID, FSListRespPayload{Error: "invalid fs.list payload"})
			return true
		}
		go func(reqID string, p FSListPayload) {
			enqueue(MsgFSListResp, reqID, c.handleFSList(p))
		}(in.ID, req)
		return true
	case MsgFSRead:
		var req FSReadPayload
		if err := json.Unmarshal(in.Payload, &req); err != nil {
			enqueue(MsgFSReadResp, in.ID, FSReadRespPayload{Error: "invalid fs.read payload"})
			return true
		}
		go func(reqID string, p FSReadPayload) {
			enqueue(MsgFSReadResp, reqID, c.handleFSRead(p))
		}(in.ID, req)
		return true
	case MsgFSWrite:
		var req FSWritePayload
		if err := json.Unmarshal(in.Payload, &req); err != nil {
			enqueue(MsgFSWriteResp, in.ID, FSWriteRespPayload{Error: "invalid fs.write payload"})
			return true
		}
		go func(reqID string, p FSWritePayload) {
			enqueue(MsgFSWriteResp, reqID, c.handleFSWrite(p))
		}(in.ID, req)
		return true
	}
	return false
}

func (c *Client) runSyncExec(parent context.Context, req ExecRunPayload) ExecRunRespPayload {
	started := time.Now()
	if !c.allowExec() {
		return ExecRunRespPayload{ExitCode: -1, Error: "remote command execution is disabled (--no-exec)"}
	}
	if strings.TrimSpace(req.Cmd) == "" {
		return ExecRunRespPayload{ExitCode: -1, Error: "cmd is required"}
	}
	workDir, err := c.resolveDeviceWorkDir(req.Cwd)
	if err != nil {
		return ExecRunRespPayload{ExitCode: -1, Error: err.Error()}
	}
	timeout := req.TimeoutSec
	if timeout <= 0 {
		timeout = defaultSyncExecTimeout
	}
	if timeout > maxSyncExecTimeout {
		timeout = maxSyncExecTimeout
	}
	maxBytes := req.MaxBytes
	if maxBytes <= 0 {
		maxBytes = defaultSyncExecBytes
	}
	if maxBytes > maxSyncExecBytes {
		maxBytes = maxSyncExecBytes
	}

	execCtx, cancel := context.WithTimeout(parent, time.Duration(timeout)*time.Second)
	defer cancel()

	cmd := newDeviceShellCmd(execCtx, req.Cmd)
	cmd.Dir = workDir
	if len(req.Env) > 0 {
		env := os.Environ()
		for k, v := range req.Env {
			env = append(env, k+"="+v)
		}
		cmd.Env = env
	}
	stdout := &limitedBuffer{max: maxBytes}
	stderr := &limitedBuffer{max: maxBytes}
	cmd.Stdout = stdout
	cmd.Stderr = stderr

	err = cmd.Run()
	resp := ExecRunRespPayload{
		Stdout:     stdout.buf.String(),
		Stderr:     stderr.buf.String(),
		Cwd:        workDir,
		DurationMS: time.Since(started).Milliseconds(),
		Truncated:  stdout.truncated || stderr.truncated,
	}
	if errors.Is(execCtx.Err(), context.DeadlineExceeded) {
		resp.TimedOut = true
		resp.ExitCode = -1
		resp.Error = "command timed out"
	} else if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			resp.ExitCode = exitErr.ExitCode()
		} else {
			resp.ExitCode = -1
			resp.Error = err.Error()
		}
	}
	return resp
}

func (c *Client) handleFSStat(req FSStatPayload) FSStatRespPayload {
	abs, err := c.resolveDevicePath(req.Path, true)
	if err != nil {
		return FSStatRespPayload{Error: err.Error()}
	}
	st, err := os.Stat(abs)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return FSStatRespPayload{Exists: false}
		}
		return FSStatRespPayload{Error: err.Error()}
	}
	return FSStatRespPayload{
		Exists: true,
		Entry: &FSEntry{
			Name:    st.Name(),
			Path:    abs,
			IsDir:   st.IsDir(),
			Size:    st.Size(),
			Mode:    st.Mode().String(),
			ModTime: st.ModTime().UTC().Format(time.RFC3339),
		},
	}
}

func (c *Client) handleFSList(req FSListPayload) FSListRespPayload {
	abs, err := c.resolveDevicePath(req.Path, false)
	if err != nil {
		return FSListRespPayload{Error: err.Error()}
	}
	entries, err := os.ReadDir(abs)
	if err != nil {
		return FSListRespPayload{Path: abs, Error: err.Error()}
	}
	limit := req.Limit
	if limit <= 0 {
		limit = defaultFSListLimit
	}
	if limit > maxFSListLimit {
		limit = maxFSListLimit
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].IsDir() != entries[j].IsDir() {
			return entries[i].IsDir()
		}
		return entries[i].Name() < entries[j].Name()
	})
	truncated := false
	if len(entries) > limit {
		entries = entries[:limit]
		truncated = true
	}
	out := make([]FSEntry, 0, len(entries))
	for _, de := range entries {
		info, ierr := de.Info()
		fe := FSEntry{
			Name:  de.Name(),
			Path:  filepath.Join(abs, de.Name()),
			IsDir: de.IsDir(),
		}
		if ierr == nil {
			fe.Size = info.Size()
			fe.Mode = info.Mode().String()
			fe.ModTime = info.ModTime().UTC().Format(time.RFC3339)
		}
		out = append(out, fe)
	}
	return FSListRespPayload{Path: abs, Entries: out, Truncated: truncated}
}

func (c *Client) handleFSRead(req FSReadPayload) FSReadRespPayload {
	abs, err := c.resolveDevicePath(req.Path, false)
	if err != nil {
		return FSReadRespPayload{Error: err.Error()}
	}
	st, err := os.Stat(abs)
	if err != nil {
		return FSReadRespPayload{Path: abs, Error: err.Error()}
	}
	if st.IsDir() {
		return FSReadRespPayload{Path: abs, Error: "path is a directory"}
	}
	maxBytes := req.MaxBytes
	if maxBytes <= 0 {
		maxBytes = defaultFSReadBytes
	}
	if maxBytes > maxFSReadBytes {
		maxBytes = maxFSReadBytes
	}
	offset := req.Offset
	if offset < 0 {
		offset = 0
	}
	f, err := os.Open(abs)
	if err != nil {
		return FSReadRespPayload{Path: abs, Error: err.Error()}
	}
	defer f.Close()
	if offset > 0 {
		if _, err := f.Seek(offset, io.SeekStart); err != nil {
			return FSReadRespPayload{Path: abs, Error: err.Error()}
		}
	}
	buf := make([]byte, maxBytes)
	n, rerr := io.ReadFull(f, buf)
	if rerr != nil && !errors.Is(rerr, io.EOF) && !errors.Is(rerr, io.ErrUnexpectedEOF) {
		return FSReadRespPayload{Path: abs, Error: rerr.Error()}
	}
	data := buf[:n]
	eof := offset+int64(n) >= st.Size() || errors.Is(rerr, io.EOF) || errors.Is(rerr, io.ErrUnexpectedEOF)
	enc := strings.ToLower(strings.TrimSpace(req.Encoding))
	if enc == "base64" {
		return FSReadRespPayload{
			Path:       abs,
			Size:       st.Size(),
			Offset:     offset,
			BytesRead:  n,
			EOF:        eof,
			Encoding:   "base64",
			ContentB64: base64.StdEncoding.EncodeToString(data),
		}
	}
	return FSReadRespPayload{
		Path:      abs,
		Size:      st.Size(),
		Offset:    offset,
		BytesRead: n,
		EOF:       eof,
		Encoding:  "utf8",
		Content:   string(data),
	}
}

func (c *Client) handleFSWrite(req FSWritePayload) FSWriteRespPayload {
	if c.readOnly() {
		return FSWriteRespPayload{Error: "device is mounted read-only (--read-only)"}
	}
	if strings.TrimSpace(req.Path) == "" {
		return FSWriteRespPayload{Error: "path is required"}
	}
	abs, err := c.resolveDevicePath(req.Path, true)
	if err != nil {
		return FSWriteRespPayload{Error: err.Error()}
	}
	var data []byte
	if req.ContentB64 != "" {
		data, err = base64.StdEncoding.DecodeString(req.ContentB64)
		if err != nil {
			return FSWriteRespPayload{Path: abs, Error: "invalid base64 content: " + err.Error()}
		}
	} else {
		data = []byte(req.Content)
	}
	if len(data) > maxFSWriteBytes {
		return FSWriteRespPayload{Path: abs, Error: fmt.Sprintf("write exceeds %d MiB limit", maxFSWriteBytes/(1<<20))}
	}
	if req.MkdirAll {
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			return FSWriteRespPayload{Path: abs, Error: err.Error()}
		}
	}
	mode := os.FileMode(0o644)
	if req.Mode != 0 {
		mode = os.FileMode(req.Mode) & 0o777
	}
	if req.Append {
		f, err := os.OpenFile(abs, os.O_CREATE|os.O_WRONLY|os.O_APPEND, mode)
		if err != nil {
			return FSWriteRespPayload{Path: abs, Error: err.Error()}
		}
		n, werr := f.Write(data)
		cerr := f.Close()
		if werr != nil {
			return FSWriteRespPayload{Path: abs, Error: werr.Error()}
		}
		if cerr != nil {
			return FSWriteRespPayload{Path: abs, Error: cerr.Error()}
		}
		return FSWriteRespPayload{Path: abs, BytesWritten: n}
	}
	tmp := abs + ".ark-tmp-" + randomID("")
	if err := os.WriteFile(tmp, data, mode); err != nil {
		return FSWriteRespPayload{Path: abs, Error: err.Error()}
	}
	if err := os.Rename(tmp, abs); err != nil {
		_ = os.Remove(tmp)
		return FSWriteRespPayload{Path: abs, Error: err.Error()}
	}
	return FSWriteRespPayload{Path: abs, BytesWritten: len(data)}
}
