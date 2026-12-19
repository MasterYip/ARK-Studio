// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

//go:build windows

package workspace

import (
	"errors"
	"os"
	"os/exec"
	"sort"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"arkstudio/go/internal/platform/cgroup"
	"arkstudio/go/internal/platform/procx"
)

// PTYAvailability is for the one-command terminal API, which keeps stdio
// pipes on Windows; the interactive terminal (shell.go) uses ConPTY below.
func PTYAvailability() PTYInfo {
	return PTYInfo{
		Reason: "the Go server has no PTY backend on this platform",
		Hint:   "The stdio terminal keeps working. Interactive PTY terminals need ark-server on Linux.",
	}
}

type ptyProcess interface {
	handle
	read(buf []byte) (int, error)
	command() *exec.Cmd
}

func startPTY(string, string, []string, int, int) (ptyProcess, error) {
	return nil, errors.New("no PTY backend")
}

func startScopedPTY(cgroup.Spec, string, string, []string, int, int) (ptyProcess, cgroup.Scope, error) {
	return nil, cgroup.Scope{}, errors.New("no PTY backend")
}

// conPTY is a process attached to a Windows pseudo console (ConPTY,
// Windows 10 1809 and later).
type conPTY struct {
	hpc       windows.Handle
	process   windows.Handle
	pidv      int
	in        *os.File // our end of the console's input pipe
	out       *os.File // our end of the console's output pipe
	closeOnce sync.Once
}

func coord(cols, rows int) windows.Coord {
	return windows.Coord{X: int16(max(1, min(cols, 32767))), Y: int16(max(1, min(rows, 32767)))}
}

// envBlock is a sorted, NUL-separated UTF-16 environment block.
func envBlock(env []string) *uint16 {
	sorted := append([]string(nil), env...)
	sort.Slice(sorted, func(i, j int) bool { return strings.ToUpper(sorted[i]) < strings.ToUpper(sorted[j]) })
	var b []uint16
	for _, kv := range sorted {
		if strings.ContainsRune(kv, 0) {
			continue
		}
		u, err := windows.UTF16FromString(kv)
		if err != nil {
			continue
		}
		b = append(b, u...) // includes the terminating NUL
	}
	if len(b) == 0 {
		b = append(b, 0)
	}
	b = append(b, 0)
	return &b[0]
}

func openShellPTY(argv []string, dir string, env []string, cols, rows int) (ptyConn, error) {
	if err := windows.NewLazySystemDLL("kernel32.dll").NewProc("CreatePseudoConsole").Find(); err != nil {
		return nil, errors.New("this version of Windows has no pseudo console (ConPTY needs Windows 10 1809 or later)")
	}
	var inR, inW, outR, outW windows.Handle
	if err := windows.CreatePipe(&inR, &inW, nil, 0); err != nil {
		return nil, err
	}
	if err := windows.CreatePipe(&outR, &outW, nil, 0); err != nil {
		windows.CloseHandle(inR)
		windows.CloseHandle(inW)
		return nil, err
	}
	closeAll := func(hs ...windows.Handle) {
		for _, h := range hs {
			windows.CloseHandle(h)
		}
	}
	var hpc windows.Handle
	if err := windows.CreatePseudoConsole(coord(cols, rows), inR, outW, 0, &hpc); err != nil {
		closeAll(inR, inW, outR, outW)
		return nil, err
	}
	// The console holds its own references to these ends.
	closeAll(inR, outW)
	fail := func(err error) (ptyConn, error) {
		windows.ClosePseudoConsole(hpc)
		closeAll(inW, outR)
		return nil, err
	}
	attrs, err := windows.NewProcThreadAttributeList(1)
	if err != nil {
		return fail(err)
	}
	defer attrs.Delete()
	// The attribute's value is the HPCON itself, not a pointer to it.
	if err := attrs.Update(windows.PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE, *(*unsafe.Pointer)(unsafe.Pointer(&hpc)), unsafe.Sizeof(hpc)); err != nil {
		return fail(err)
	}
	si := &windows.StartupInfoEx{}
	si.Cb = uint32(unsafe.Sizeof(*si))
	// Standard handles must not leak in from the server: the console supplies them.
	si.Flags = windows.STARTF_USESTDHANDLES
	si.ProcThreadAttributeList = attrs.List()
	cmdLine, err := windows.UTF16PtrFromString(windows.ComposeCommandLine(argv))
	if err != nil {
		return fail(err)
	}
	var cwd *uint16
	if dir != "" {
		if cwd, err = windows.UTF16PtrFromString(dir); err != nil {
			return fail(err)
		}
	}
	var app *uint16
	if exe, lerr := exec.LookPath(argv[0]); lerr == nil {
		app, _ = windows.UTF16PtrFromString(exe)
	}
	pi := &windows.ProcessInformation{}
	// A server started in a new process group (or by a parent that ignores
	// Ctrl+C) passes "ignore Ctrl+C" on to its children, and Ctrl+C in the
	// terminal would do nothing. The shell gets the default handling.
	allowCtrlC()
	flags := uint32(windows.EXTENDED_STARTUPINFO_PRESENT | windows.CREATE_UNICODE_ENVIRONMENT)
	if err := windows.CreateProcess(app, cmdLine, nil, nil, false, flags, envBlock(env), cwd, &si.StartupInfo, pi); err != nil {
		return fail(err)
	}
	windows.CloseHandle(pi.Thread)
	return &conPTY{hpc: hpc, process: pi.Process, pidv: int(pi.ProcessId),
		in: os.NewFile(uintptr(inW), "conpty-in"), out: os.NewFile(uintptr(outR), "conpty-out")}, nil
}

var setConsoleCtrlHandler = windows.NewLazySystemDLL("kernel32.dll").NewProc("SetConsoleCtrlHandler")

// allowCtrlC clears this process's inherited "ignore Ctrl+C" flag
// (SetConsoleCtrlHandler(NULL, FALSE)), so children are created without it.
// The server installs its own handlers, which this does not remove.
func allowCtrlC() {
	setConsoleCtrlHandler.Call(0, 0) //nolint:errcheck
}

func (c *conPTY) Read(b []byte) (int, error) {
	n, err := c.out.Read(b)
	if err != nil && n == 0 {
		return 0, os.ErrClosed
	}
	return n, nil
}

func (c *conPTY) Write(b []byte) (int, error) { return c.in.Write(b) }

func (c *conPTY) Resize(cols, rows int) error {
	return windows.ResizePseudoConsole(c.hpc, coord(cols, rows))
}

func (c *conPTY) Pid() int { return c.pidv }

func (c *conPTY) Wait() int {
	windows.WaitForSingleObject(c.process, windows.INFINITE) //nolint:errcheck
	var code uint32
	if err := windows.GetExitCodeProcess(c.process, &code); err != nil {
		return -1
	}
	return int(int32(code))
}

// Kill ends the shell and everything it started (taskkill /T by PID).
func (c *conPTY) Kill(time.Duration) {
	procx.KillProcessTree(c.pidv)
}

// Close releases the pseudo console. ClosePseudoConsole can wait for the
// output pipe to be drained, so it runs while Read keeps reading; the
// output end closes once the console host has gone.
func (c *conPTY) Close() error {
	c.closeOnce.Do(func() {
		c.in.Close()
		done := make(chan struct{})
		go func() {
			windows.ClosePseudoConsole(c.hpc)
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
		}
		windows.CloseHandle(c.process)
	})
	return nil
}
