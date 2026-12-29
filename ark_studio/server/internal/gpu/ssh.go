// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Package gpu ports arkstudio/gpu_probe.py and vendor/gpu_server_probe
// (config, ssh, probe, dispatch, queue).
//
// ssh.go is vendor/gpu_server_probe/ssh.py: the OpenSSH client runner.
package gpu

import (
	"arkstudio/go/internal/platform/procx"
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pyos"
	"arkstudio/go/internal/compat/pytext"
	"arkstudio/go/internal/compat/pyurl"
)

// ProbeCommand is ssh.PROBE_COMMAND, the read-only nvidia-smi query wrapped
// with a hard-kill timeout so a wedged NVML/driver call never stalls SSH.
var ProbeCommand = []string{
	"timeout", "-k", "1", "-s", "KILL", "4",
	"nvidia-smi",
	"--query-gpu=index,name,memory.total,memory.used,utilization.gpu," +
		"utilization.memory,temperature.gpu,power.draw",
	"--format=csv,noheader,nounits",
}

const maxCaptureBytes = 64 * 1024

// maxAdapterStdoutBytes caps an external_script adapter's stdout. Adapters reply
// with one JSON document, so output past the cap is an error: cutting it like
// display text would leave JSON that can never be parsed.
const maxAdapterStdoutBytes = 4 << 20

// environScanCommand scans /proc/$pid/environ for ARK_GPU_JOB_ID under a hard
// 2s timeout so a process stuck in uninterruptible sleep cannot wedge probing.
const environScanCommand = `timeout -k 1 -s KILL 2 bash -c 'for pid in $(printf "%s\n" "$1" | cut -d, -f1 | tr -d " " | sort -u); do if [ -r "/proc/$pid/environ" ]; then jid=$(tr "\0" "\n" < "/proc/$pid/environ" 2>/dev/null | sed -n "s/^ARK_GPU_JOB_ID=//p" | head -1); [ -n "$jid" ] && echo "$pid $jid"; fi; done' _ "$apps" 2>/dev/null || true`

// AllocationCommand is ssh.ALLOCATION_COMMAND, extended with host CPU/RAM
// metrics in the same single SSH round-trip so GPU+CPU mixed constraints and
// 0-GPU placement need zero extra SSH hops, protected by per-user flock -n and
// hard-kill timeouts on every remote probe binary.
var AllocationCommand = probeFlockPrefix + `echo __ARK_LOAD__; cut -d' ' -f1-3 /proc/loadavg 2>/dev/null || true
echo __ARK_NPROC__; nproc 2>/dev/null || true
echo __ARK_MEM__; free -m 2>/dev/null | awk 'NR==2 {print $2, $3, $4, $7}' || true
echo __ARK_BUS__
timeout -k 1 -s KILL 4 nvidia-smi --query-gpu=index,pci.bus_id --format=csv,noheader,nounits || exit $?
echo __ARK_PROC__
apps=$(timeout -k 1 -s KILL 4 nvidia-smi --query-compute-apps=pid,gpu_bus_id,used_gpu_memory --format=csv,noheader,nounits 2>/dev/null) || apps=''
printf '%s\n' "$apps"
echo __ARK_ENV__
` + environScanCommand + `
echo __ARK_GPU__
` + strings.Join(ProbeCommand, " ")

// SystemOnlyCommand collects host CPU, memory and storage without invoking
// nvidia-smi (used by ssh_exec, local_exec and gpu: false servers).
const SystemOnlyCommand = probeFlockPrefix + `echo __ARK_LOAD__; cut -d' ' -f1-3 /proc/loadavg 2>/dev/null || true
echo __ARK_NPROC__; nproc 2>/dev/null || true
echo __ARK_MEM__; free -m 2>/dev/null | awk 'NR==2 {print $2, $3, $4, $7}' || true
echo __ARK_CPU__
if [ -r /proc/stat ]; then
  c1=$(head -1 /proc/stat); sleep 0.1; c2=$(head -1 /proc/stat)
  awk -v a="$c1" -v b="$c2" 'BEGIN{na=split(a,x);nb=split(b,y);t1=t2=0;for(i=2;i<=na&&i<=9;i++)t1+=x[i];for(i=2;i<=nb&&i<=9;i++)t2+=y[i];dt=t2-t1;if(dt>0)printf "%.1f id\n",((y[5]+y[6])-(x[5]+x[6]))*100.0/dt}'
else
  timeout -k 1 -s KILL 2 top -bn2 -d 0.1 2>/dev/null | grep 'Cpu(s)' | tail -1
fi
` + StorageCommand + `
true`

// SystemCommand is ssh.SYSTEM_COMMAND plus the Go-only, read-only df
// section (StorageCommand, storage.go).
const SystemCommand = probeFlockPrefix + `echo __ARK_LOAD__; cut -d' ' -f1-3 /proc/loadavg
echo __ARK_NPROC__; nproc
echo __ARK_MEM__; free -m | awk 'NR==2 {print $2, $3, $4, $7}'
echo __ARK_CPU__
if [ -r /proc/stat ]; then
  c1=$(head -1 /proc/stat); sleep 0.1; c2=$(head -1 /proc/stat)
  awk -v a="$c1" -v b="$c2" 'BEGIN{na=split(a,x);nb=split(b,y);t1=t2=0;for(i=2;i<=na&&i<=9;i++)t1+=x[i];for(i=2;i<=nb&&i<=9;i++)t2+=y[i];dt=t2-t1;if(dt>0)printf "%.1f id\n",((y[5]+y[6])-(x[5]+x[6]))*100.0/dt}'
else
  timeout -k 1 -s KILL 2 top -bn2 -d 0.1 2>/dev/null | grep 'Cpu(s)' | tail -1
fi
echo __ARK_BUS__; timeout -k 1 -s KILL 4 nvidia-smi --query-gpu=index,pci.bus_id --format=csv,noheader,nounits 2>/dev/null || true
echo __ARK_PROC__
apps=$(timeout -k 1 -s KILL 4 nvidia-smi --query-compute-apps=pid,gpu_bus_id,used_gpu_memory --format=csv,noheader,nounits 2>/dev/null) || apps=''
apps_trim=${apps//[$' \t\r\n']/}
[ -n "$apps_trim" ] && printf '%s\n' "$apps"
echo __ARK_PMON__
[ -n "$apps_trim" ] && (timeout -k 1 -s KILL 2 nvidia-smi pmon -c 1 -s u 2>/dev/null || true)
echo __ARK_ENV__
if [ -n "$apps_trim" ]; then
  ` + environScanCommand + `
fi
` + StorageCommand + `
true`

// MissingSSHHint is ssh.MISSING_SSH_HINT.
const MissingSSHHint = "OpenSSH client not found. Install the OpenSSH Client optional feature " +
	"(Windows) or the openssh-client package (Linux/macOS), make sure `ssh` is " +
	"on PATH, or set ARK_GPU_SSH to the ssh executable path."

// CommandResult is ssh.CommandResult.
type CommandResult struct {
	ReturnCode int
	Stdout     string
	Stderr     string
	ErrorKind  string // "", missing_ssh, timeout, unreachable, auth, command_failed, ssh_error
	Message    string
	DurationMS int64
}

// OK is CommandResult.ok.
func (r CommandResult) OK() bool { return r.ReturnCode == 0 && r.ErrorKind == "" }

// truncate is ssh._truncate (the text is already valid UTF-8).
func truncate(text string) string {
	if len(text) <= maxCaptureBytes {
		return text
	}
	return pyurl.DecodeReplace([]byte(text[:maxCaptureBytes])) + "\n…[truncated]"
}

// SSHBinary is ssh.ssh_binary(environ): the ARK_GPU_SSH override, else ssh on PATH.
func SSHBinary() string {
	override := pytext.Strip(os.Getenv("ARK_GPU_SSH"))
	if override != "" {
		if found := pyos.Which(override, "", false); found != "" {
			return found
		}
		candidate := pathStr(pyos.ExpandUser(override))
		if pyos.IsFile(candidate) {
			return candidate
		}
		return ""
	}
	return pyos.Which("ssh", "", false)
}

// pathStr is str(Path(p)): separators normalized, empty and "." parts dropped.
func pathStr(p string) string {
	sep := string(os.PathSeparator)
	if sep == `\` {
		p = strings.ReplaceAll(p, "/", `\`)
	}
	lead := ""
	if sep == `\` && len(p) >= 2 && p[1] == ':' {
		lead, p = p[:2], p[2:]
	}
	if strings.HasPrefix(p, sep) {
		lead += sep
	}
	var parts []string
	for _, part := range strings.Split(p, sep) {
		if part != "" && part != "." {
			parts = append(parts, part)
		}
	}
	out := lead + strings.Join(parts, sep)
	if out == "" {
		return "."
	}
	return out
}

// DependencyStatus is ssh.dependency_status.
func DependencyStatus() *pyjson.Object {
	binary := SSHBinary()
	hint := ""
	if binary == "" {
		hint = MissingSSHHint
	}
	return pyjson.NewObject("available", binary != "", "binary", binary, "hint", hint)
}

func sshTarget(server *pyjson.Object) (port int64, target string) {
	port = 22
	if v, ok := server.Value("port").(int64); ok && v != 0 {
		port = v
	}
	host := pyjson.Str(orEmpty(server.Value("host")))
	user := pyjson.Str(orEmpty(server.Value("user")))
	target = host
	if user != "" {
		target = user + "@" + host
	}
	return port, target
}

func orEmpty(v any) any {
	if !pyjson.Truthy(v) {
		return ""
	}
	return v
}

const (
	maxConnectTimeoutSeconds = 5
	sshWaitDelay             = 100 * time.Millisecond
)

func baseArgv(server *pyjson.Object, binary string, timeout int) []string {
	port, target := sshTarget(server)
	connectTimeout := min(max(1, timeout), maxConnectTimeoutSeconds)
	argv := []string{binary,
		"-o", "BatchMode=yes",
		"-o", "ConnectTimeout=" + strconv.Itoa(connectTimeout),
		"-o", "StrictHostKeyChecking=accept-new",
		"-o", "ServerAliveInterval=5",
		"-o", "ServerAliveCountMax=2"}
	argv = append(argv, muxOptions()...)
	return append(argv, "-p", strconv.FormatInt(port, 10), "--", target)
}

// maxSSHMuxDirLen caps the ControlPath directory length so that
// "<dir>/<40-byte %C>.<16-byte OpenSSH temp suffix>" stays within the
// 104-byte (macOS) / 108-byte (Linux) sockaddr_un.sun_path limit (44+1+40+17=102).
const maxSSHMuxDirLen = 44

// muxDir holds the SSH control sockets (muxOptions); "" turns sharing off.
var muxDir = sshMuxDir()

// sshMuxDir is a private folder for the control sockets, or "" on Windows
// (its OpenSSH has no ControlMaster) and when ARK_GPU_SSH_MUX=0.
func sshMuxDir() string {
	if runtime.GOOS == "windows" || os.Getenv("ARK_GPU_SSH_MUX") == "0" {
		return ""
	}
	return pickSSHMuxDir(os.TempDir(), os.Getenv("XDG_RUNTIME_DIR"), os.Getuid())
}

// pickSSHMuxDir chooses the first writable private (0700) directory short
// enough for OpenSSH ControlPath "<dir>/%C" to bind a Unix domain socket even
// when TMPDIR points to a deep path.
func pickSSHMuxDir(tempDir, xdgRuntimeDir string, uid int) string {
	uidStr := strconv.Itoa(uid)
	candidates := make([]string, 0, 3)
	if tempDir != "" {
		candidates = append(candidates, filepath.Join(tempDir, "ark-gpu-ssh-"+uidStr))
	}
	if xdgRuntimeDir != "" {
		candidates = append(candidates, filepath.Join(xdgRuntimeDir, "ark-gpu"))
	}
	candidates = append(candidates, filepath.Join("/tmp", "ark-gpu-"+uidStr))
	for _, dir := range candidates {
		if dir == "" || len(dir) > maxSSHMuxDirLen {
			continue
		}
		if err := os.MkdirAll(dir, 0o700); err != nil {
			continue
		}
		if fi, err := os.Stat(dir); err != nil || !fi.IsDir() || fi.Mode().Perm()&0o077 != 0 {
			continue // not ours or shared with others: no sockets there
		}
		return dir
	}
	return ""
}

// muxOptions share one SSH connection per server between the probe, the
// system query and the next refreshes (ControlMaster): a refresh then skips
// the SSH handshake, which was most of its time.  The connection closes
// after a minute without use.  %C is a hash of host, port and user, which
// keeps the socket path short.
func muxOptions() []string {
	if muxDir == "" {
		return nil
	}
	return []string{"-o", "ControlMaster=auto",
		"-o", "ControlPath=" + filepath.Join(muxDir, "%C"),
		"-o", "ControlPersist=60"}
}

// BuildSSHArgv is ssh.build_ssh_argv.
func BuildSSHArgv(server *pyjson.Object, binary string, timeout int) []string {
	return append(baseArgv(server, binary, timeout), ProbeCommand...)
}

// BuildCommandArgv is ssh.build_command_argv (non-login bash -c with a safe
// PATH fallback so slow remote .bashrc/conda init scripts never stall probes).
func BuildCommandArgv(server *pyjson.Object, binary string, timeout int, command string) []string {
	wrapped := `PATH="/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin:$PATH"; ` + localProbeCommand(command)
	return append(baseArgv(server, binary, timeout), "bash", "-c", ShlexQuote(wrapped))
}

// ProbeCommandText is ssh.probe_command_text().
func ProbeCommandText() string { return strings.Join(ProbeCommand, " ") }

var unreachableMarkers = []string{
	"could not resolve", "name or service not known", "nodename nor servname",
	"connection refused", "connection timed out", "no route to host",
	"network is unreachable", "connection closed", "connection reset",
	"host key verification failed", "remote host identification has changed",
}

// classify is ssh._classify.
func classify(stderr string, code int) (string, string) {
	lowered := pytext.Lower(stderr)
	message := pytext.Prefix(pytext.Strip(stderr), 300)
	or := func(def string) string {
		if message != "" {
			return message
		}
		return def
	}
	if strings.Contains(lowered, "permission denied") || strings.Contains(lowered, "no supported authentication") {
		return "auth", or("SSH authentication failed; check your SSH agent or ~/.ssh/config")
	}
	for _, marker := range unreachableMarkers {
		if strings.Contains(lowered, marker) {
			return "unreachable", or("SSH connection failed")
		}
	}
	if code == 255 {
		return "ssh_error", or("SSH exited with status 255")
	}
	return "command_failed", or("remote command exited with status " + strconv.Itoa(code))
}

// textOut is subprocess text-mode output: UTF-8 with errors="replace" and
// universal newlines.
func textOut(b []byte) string {
	s := pyurl.DecodeReplace(b)
	if !strings.Contains(s, "\r") {
		return s
	}
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
}

func timeoutOf(server *pyjson.Object, timeout int) int {
	if timeout != 0 {
		return timeout
	}
	if v, ok := server.Value("timeout_seconds").(int64); ok && v != 0 {
		return int(v)
	}
	return 8
}

// run is the shared body of ssh.run_remote / run_remote_command.
func run(server *pyjson.Object, argvOf func(binary string, limit int) []string, timeout int, binary string) CommandResult {
	return runContext(context.Background(), server, argvOf, timeout, binary)
}

func runContext(parent context.Context, server *pyjson.Object, argvOf func(binary string, limit int) []string, timeout int, binary string) CommandResult {
	if parent == nil {
		parent = context.Background()
	}
	limit := timeoutOf(server, timeout)
	if binary == "" {
		binary = SSHBinary()
	}
	started := time.Now()
	if binary == "" {
		return CommandResult{ReturnCode: -1, ErrorKind: "missing_ssh", Message: MissingSSHHint}
	}
	if err := parent.Err(); err != nil {
		return CommandResult{ReturnCode: -1, ErrorKind: "canceled", Message: "remote command canceled", DurationMS: 0}
	}
	argv := argvOf(binary, limit)
	elapsed := func() int64 { return time.Since(started).Milliseconds() }
	ctx, cancel := context.WithTimeout(parent, time.Duration(limit+5)*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	procx.SetArgvCmdline(cmd, argv)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	cmd.WaitDelay = sshWaitDelay
	err := cmd.Run()
	if parent.Err() != nil {
		return CommandResult{ReturnCode: -1, ErrorKind: "canceled", Message: "remote command canceled", DurationMS: elapsed()}
	}
	if ctx.Err() == context.DeadlineExceeded {
		name := pyjson.Str(server.Value("name"))
		if !pyjson.Truthy(server.Value("name")) {
			name = "server"
		}
		return CommandResult{ReturnCode: -1, ErrorKind: "timeout",
			Message:    "SSH to " + name + " timed out after " + strconv.Itoa(limit+5) + "s",
			DurationMS: elapsed()}
	}
	code := 0
	// A shared SSH connection (muxOptions) is a background ssh that may keep
	// the output pipes open after this command finished: WaitDelay closed
	// them, and the command's own exit status still holds.
	if errors.Is(err, exec.ErrWaitDelay) && cmd.ProcessState != nil {
		err = nil
		if c := cmd.ProcessState.ExitCode(); c != 0 {
			code = c
		}
	}
	if err != nil {
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) {
			if isNotFound(err) {
				return CommandResult{ReturnCode: -1, ErrorKind: "missing_ssh", Message: MissingSSHHint}
			}
			return CommandResult{ReturnCode: -1, ErrorKind: "ssh_error",
				Message: "could not start ssh: " + procx.OSErrorText(err), DurationMS: elapsed()}
		}
		code = exitErr.ExitCode()
	}
	duration := elapsed()
	out, errText := truncate(textOut(stdout.Bytes())), truncate(textOut(stderr.Bytes()))
	if IsProbeBusy(out) {
		return CommandResult{ReturnCode: code, Stdout: out, Stderr: errText, ErrorKind: "probe_busy", Message: probeBusyMessage,
			DurationMS: duration}
	}
	if code == 0 {
		return CommandResult{Stdout: out, Stderr: errText, DurationMS: duration}
	}
	kind, message := classify(errText, code)
	return CommandResult{ReturnCode: code, Stdout: out, Stderr: errText, ErrorKind: kind, Message: message,
		DurationMS: duration}
}

func isNotFound(err error) bool {
	var errno syscall.Errno
	if errors.As(err, &errno) {
		return errno == syscall.ENOENT || errno == 3 // ERROR_FILE_NOT_FOUND (2 == ENOENT), ERROR_PATH_NOT_FOUND
	}
	return errors.Is(err, os.ErrNotExist) || errors.Is(err, exec.ErrNotFound)
}

// Runner runs one remote command for a server (probe, system or queue).
type Runner func(server *pyjson.Object, timeout int) CommandResult

// ContextRunner runs one remote command with cancellation support.
type ContextRunner func(ctx context.Context, server *pyjson.Object, timeout int) CommandResult

// RunRemote is ssh.run_remote (the read-only GPU probe).
func RunRemote(server *pyjson.Object, timeout int) CommandResult {
	return run(server, func(binary string, limit int) []string { return BuildSSHArgv(server, binary, limit) },
		timeout, "")
}

// RunRemoteCommand is ssh.run_remote_command.
func RunRemoteCommand(server *pyjson.Object, command string, timeout int) CommandResult {
	return RunRemoteCommandContext(context.Background(), server, command, timeout)
}

// RunRemoteCommandContext is RunRemoteCommand with context cancellation.
func RunRemoteCommandContext(ctx context.Context, server *pyjson.Object, command string, timeout int) CommandResult {
	return runContext(ctx, server, func(binary string, limit int) []string {
		return BuildCommandArgv(server, binary, limit, command)
	}, timeout, "")
}

// RunRemoteSystem is ssh.run_remote_system.
func RunRemoteSystem(server *pyjson.Object, timeout int) CommandResult {
	return RunRemoteSystemContext(context.Background(), server, timeout)
}

// RunRemoteSystemContext is RunRemoteSystem with context cancellation.
func RunRemoteSystemContext(ctx context.Context, server *pyjson.Object, timeout int) CommandResult {
	return RunRemoteCommandContext(ctx, server, SystemCommand, timeout)
}

// RunRemoteAllocation is ssh.run_remote_allocation.
func RunRemoteAllocation(server *pyjson.Object, timeout int) CommandResult {
	return RunRemoteCommand(server, AllocationCommand, timeout)
}

// RunLocalCommand executes a bash script locally with a timeout (used only by
// admin-configured local_exec and local slurm servers).
func RunLocalCommand(command string, timeout int) CommandResult {
	return RunLocalCommandContext(context.Background(), command, timeout)
}

// RunLocalCommandContext executes a bash script locally with context cancellation.
func RunLocalCommandContext(parent context.Context, command string, timeout int) CommandResult {
	wrapped := `PATH="/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin:$PATH"; ` + localProbeCommand(command)
	return RunExecCommandContext(parent, "bash", []string{"-c", wrapped}, nil, timeout)
}

// RunExecCommandContext executes an explicit executable directly (no shell)
// with optional stdin and timeout.
func RunExecCommandContext(parent context.Context, name string, args []string, stdin []byte, timeout int) CommandResult {
	return RunExecCommandEnvContext(parent, name, args, stdin, nil, timeout)
}

func mergeProcessEnv(base, extra []string) []string {
	if len(extra) == 0 {
		return base
	}
	override := make(map[string]string, len(extra))
	order := make([]string, 0, len(extra))
	for _, kv := range extra {
		k, _, ok := strings.Cut(kv, "=")
		if !ok || k == "" {
			continue
		}
		if _, seen := override[k]; !seen {
			order = append(order, k)
		}
		override[k] = kv
	}
	out := make([]string, 0, len(base)+len(order))
	replaced := make(map[string]bool, len(override))
	for _, kv := range base {
		k, _, ok := strings.Cut(kv, "=")
		if ok {
			if repl, exists := override[k]; exists {
				if !replaced[k] {
					out = append(out, repl)
					replaced[k] = true
				}
				continue
			}
		}
		out = append(out, kv)
	}
	for _, k := range order {
		if !replaced[k] {
			out = append(out, override[k])
		}
	}
	return out
}

// RunExecCommandEnvContext executes an explicit executable directly (no shell)
// with optional stdin, extra environment overrides and timeout.
func RunExecCommandEnvContext(parent context.Context, name string, args []string, stdin []byte, extraEnv []string, timeout int) CommandResult {
	var stdout bytes.Buffer
	res := runExecInto(parent, &stdout, name, args, stdin, extraEnv, timeout)
	res.Stdout = truncate(res.Stdout)
	return res
}

// RunAdapterCommandContext is RunExecCommandEnvContext for commands whose stdout
// is one JSON document: it is returned whole, or as ErrorKind output_too_large.
func RunAdapterCommandContext(parent context.Context, name string, args []string, stdin []byte, extraEnv []string, timeout int) CommandResult {
	stdout := cappedBuffer{limit: maxAdapterStdoutBytes}
	res := runExecInto(parent, &stdout, name, args, stdin, extraEnv, timeout)
	if stdout.overflow && (res.ErrorKind == "" || res.ErrorKind == "command_failed") {
		res.Stdout = ""
		res.ReturnCode, res.ErrorKind = -1, "output_too_large"
		res.Message = "command output exceeded " + strconv.Itoa(maxAdapterStdoutBytes>>20) + " MiB"
	}
	return res
}

type captureBuffer interface {
	io.Writer
	Bytes() []byte
}

// cappedBuffer keeps the first limit bytes and discards the rest, so the child
// process never blocks or gets SIGPIPE.
type cappedBuffer struct {
	buf      bytes.Buffer
	limit    int
	overflow bool
}

func (c *cappedBuffer) Write(p []byte) (int, error) {
	if room := c.limit - c.buf.Len(); len(p) > room {
		c.overflow = true
		c.buf.Write(p[:room])
	} else {
		c.buf.Write(p)
	}
	return len(p), nil
}

func (c *cappedBuffer) Bytes() []byte { return c.buf.Bytes() }

func runExecInto(parent context.Context, stdout captureBuffer, name string, args []string, stdin []byte, extraEnv []string, timeout int) CommandResult {
	if parent == nil {
		parent = context.Background()
	}
	if timeout <= 0 {
		timeout = 15
	}
	started := time.Now()
	if err := parent.Err(); err != nil {
		return CommandResult{ReturnCode: -1, ErrorKind: "canceled", Message: "command canceled"}
	}
	ctx, cancel := context.WithTimeout(parent, time.Duration(timeout)*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	procx.HideWindow(cmd)
	if len(extraEnv) > 0 {
		cmd.Env = mergeProcessEnv(os.Environ(), extraEnv)
	}
	if len(stdin) > 0 {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	var stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = stdout, &stderr
	cmd.WaitDelay = sshWaitDelay
	err := cmd.Run()
	elapsed := time.Since(started).Milliseconds()
	if parent.Err() != nil {
		return CommandResult{ReturnCode: -1, ErrorKind: "canceled", Message: "command canceled", DurationMS: elapsed}
	}
	if ctx.Err() == context.DeadlineExceeded {
		return CommandResult{ReturnCode: -1, ErrorKind: "timeout",
			Message: "command timed out after " + strconv.Itoa(timeout) + "s", DurationMS: elapsed}
	}
	code := 0
	if errors.Is(err, exec.ErrWaitDelay) && cmd.ProcessState != nil {
		err = nil
		if c := cmd.ProcessState.ExitCode(); c != 0 {
			code = c
		}
	}
	if err != nil {
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) {
			return CommandResult{ReturnCode: -1, ErrorKind: "command_failed",
				Message: "could not start " + name + ": " + procx.OSErrorText(err), DurationMS: elapsed}
		}
		code = exitErr.ExitCode()
	}
	out, errText := textOut(stdout.Bytes()), truncate(textOut(stderr.Bytes()))
	if IsProbeBusy(out) {
		return CommandResult{ReturnCode: code, Stdout: out, Stderr: errText, ErrorKind: "probe_busy", Message: probeBusyMessage, DurationMS: elapsed}
	}
	if code == 0 {
		return CommandResult{Stdout: out, Stderr: errText, DurationMS: elapsed}
	}
	msg := pytext.Prefix(pytext.Strip(errText), 300)
	if msg == "" {
		msg = name + " exited with status " + strconv.Itoa(code)
	}
	return CommandResult{ReturnCode: code, Stdout: out, Stderr: errText, ErrorKind: "command_failed", Message: msg, DurationMS: elapsed}
}
