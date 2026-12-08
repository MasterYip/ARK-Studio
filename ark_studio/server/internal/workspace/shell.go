// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package workspace

// Interactive terminals (the Editor's Terminal panel, VS Code style): a
// login shell on a pseudo-terminal (pty_unix.go: /dev/ptmx on Linux and
// macOS; pty_windows.go: ConPTY), whose bytes go both ways over a
// WebSocket (internal/server/routes_shells.go).
//
//   - Output is kept in a ring of ShellScrollback bytes. Every byte has an
//     offset; a client that reconnects (page reload, network change) asks
//     for the bytes after the last offset it saw and gets exactly those,
//     or the whole ring when it saw nothing or fell behind.
//   - A shell outlives its connections for ShellDetachedTTL, and is hung up
//     after ShellIdleTTL without input. Each person may run
//     ShellMaxPerUser shells, the server ShellMaxTotal.
//   - Input is written to the terminal and never kept or logged.
//   - A terminal of a member's own Linux account signs in with su first
//     (linuxacct/signin.go): the OS asks for the password in the terminal;
//     it is "pending" until the account's shell announces itself, and is
//     hung up after ShellSignInTTL without that.

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/linuxacct"
	"arkstudio/go/internal/project"
	"arkstudio/go/internal/rnd"
)

// Interactive terminal limits.
const (
	ShellScrollback  = 1 << 20 // output bytes kept for a reattach
	ShellMaxPerUser  = 8
	ShellMaxTotal    = 64
	ShellDetachedTTL = 2 * time.Minute // no connection (closed window, lost network): hung up after this
	ShellIdleTTL     = 12 * time.Hour  // no input: hung up after this
	ShellExitedTTL   = 2 * time.Minute // an exited shell stays listed this long without a connection
	ShellMaxTitle    = 80
	ShellKillGrace   = 3 * time.Second
	ShellSignInTTL   = 2 * time.Minute // a sign-in that does not complete is hung up after this
)

// Sign-in states of a terminal that signs in to its Linux account.
const (
	SignInPending = "pending"
	SignInOK      = "ok"
	SignInFailed  = "failed"
)

// ptyConn is a process on a pseudo-terminal.
type ptyConn interface {
	Read([]byte) (int, error)
	Write([]byte) (int, error)
	Resize(cols, rows int) error
	Pid() int
	Wait() int                // exit code, after the process ended
	Kill(grace time.Duration) // the process and everything it started
	Close() error             // the terminal itself
}

// ShellSpec describes a new interactive terminal.
type ShellSpec struct {
	ProjectID, ProjectPath string
	Cwd                    any    // folder inside the project ("" = the project folder)
	Creator                string // the person who owns it ("" in local mode)
	Shell                  string // "" = default; Windows: pwsh, powershell, cmd; POSIX: a shell from /etc/shells
	Account, AccountHome   string // Linux isolation: run as this account (sudo), "" = the server's account
	Cols, Rows             any
	Title                  string
	// SignIn: reach Account through su and its password instead of sudo
	// (a member's own account, linuxacct/signin.go).
	SignIn *linuxacct.SignInTools
	// Command: run this program instead of a shell (a model account's
	// login, D-0064), in Dir (an absolute folder instead of one in the
	// project), with Env added to the terminal environment and Unset
	// removed from it.  The terminal ends when the program does.
	Command    []string
	Dir        string
	Env, Unset []string
}

// Shell is one interactive terminal.
type Shell struct {
	ID, ProjectID, Creator, Cwd, ShellPath, Account string
	Created                                         time.Time

	conn ptyConn

	mu         sync.Mutex
	title      string
	cols, rows int64
	ring       []byte // circular, len ShellScrollback once full
	total      int64  // bytes ever written; the ring holds [total-len(ring), total)
	subs       map[chan struct{}]struct{}
	attached   int
	detachedAt time.Time
	lastInput  time.Time
	exitCode   *int
	exitedAt   time.Time
	signIn     string // "", SignInPending, SignInOK, SignInFailed
	marker     []byte // what the account's shell prints once signed in
	carry      []byte // output held back: it may be the start of marker
	onSignIn   func()
	reason     string // why ARK ended it ("" = the shell exited by itself)
	done       chan struct{}
	killing    bool
}

// ShellManager is the server's registry of interactive terminals.
type ShellManager struct {
	mu      sync.Mutex
	shells  map[string]*Shell
	stop    chan struct{}
	sweeper sync.Once
	closed  bool

	// OnEvent is told when a terminal opens, signs in or ends (audit);
	// input is never part of it.
	OnEvent func(ShellEvent)

	DetachedTTL, IdleTTL, ExitedTTL, SignInTTL time.Duration
	SweepEvery                                 time.Duration
}

// ShellEvent is an audit record: Action is "open", "signin" (the OS
// accepted the password) or "close" (Reason "signin_failed" when the
// sign-in did not get through).
type ShellEvent struct {
	Action   string
	Shell    *Shell
	Reason   string
	ExitCode int
}

// NewShellManager returns an empty registry with the default timeouts.
func NewShellManager() *ShellManager {
	return &ShellManager{shells: map[string]*Shell{}, stop: make(chan struct{}),
		DetachedTTL: ShellDetachedTTL, IdleTTL: ShellIdleTTL, ExitedTTL: ShellExitedTTL, SignInTTL: ShellSignInTTL,
		SweepEvery: 15 * time.Second}
}

func sameUser(a, b string) bool { return strings.EqualFold(a, b) }

// shellArgvFor picks the shell: on Windows PowerShell 7 (pwsh), else
// Windows PowerShell, or cmd on request; elsewhere the account's login shell.
func shellArgvFor(choice, account string) ([]string, error) {
	choice = strings.ToLower(strings.TrimSpace(choice))
	if runtime.GOOS == "windows" {
		sys := os.Getenv("SystemRoot")
		if sys == "" {
			sys = `C:\Windows`
		}
		ps := filepath.Join(sys, "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
		switch choice {
		case "cmd":
			if p, err := exec.LookPath("cmd.exe"); err == nil {
				return []string{p}, nil
			}
			return []string{filepath.Join(sys, "System32", "cmd.exe")}, nil
		case "powershell":
			return []string{ps, "-NoLogo"}, nil
		case "", "pwsh":
			if p, err := exec.LookPath("pwsh.exe"); err == nil {
				return []string{p, "-NoLogo"}, nil
			}
			if choice == "pwsh" {
				return nil, werr(400, "PowerShell 7 (pwsh) is not installed on this computer")
			}
			return []string{ps, "-NoLogo"}, nil
		}
		return nil, werr(400, "unknown shell %q (use pwsh, powershell or cmd)", choice)
	}
	shell := ""
	if choice != "" {
		for _, s := range etcShells() {
			if s == choice || filepath.Base(s) == choice {
				shell = s
				break
			}
		}
		if shell == "" {
			return nil, werr(400, "unknown shell %q (it is not listed in /etc/shells)", choice)
		}
	} else if account != "" {
		shell = passwdShell(account)
	} else if s := os.Getenv("SHELL"); s != "" && filepath.IsAbs(s) && isFile(s) {
		shell = s
	}
	if shell == "" || strings.HasSuffix(shell, "/nologin") || strings.HasSuffix(shell, "/false") {
		shell = ""
		for _, name := range []string{"bash", "zsh", "sh"} {
			if p, err := exec.LookPath(name); err == nil {
				shell = p
				break
			}
		}
		if shell == "" {
			shell = "/bin/sh"
		}
	}
	return []string{shell, "-l"}, nil
}

// etcShells lists /etc/shells.
func etcShells() []string {
	data, err := os.ReadFile("/etc/shells")
	if err != nil {
		return nil
	}
	var out []string
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "/") {
			out = append(out, line)
		}
	}
	return out
}

// passwdShell is the login shell of account in /etc/passwd ("" if unknown).
func passwdShell(account string) string {
	data, err := os.ReadFile("/etc/passwd")
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(data), "\n") {
		f := strings.Split(line, ":")
		if len(f) >= 7 && f[0] == account && filepath.IsAbs(f[6]) {
			return f[6]
		}
	}
	return ""
}

// shellEnv is the terminal environment: the server's minus ARK secrets,
// a colour terminal and UTF-8.
func shellEnv() []string {
	env := terminalEnv(true)
	var out []string
	hasLang := false
	for _, kv := range env {
		k, v, _ := strings.Cut(kv, "=")
		switch strings.ToUpper(k) {
		case "PYTHONUNBUFFERED", "PYTHONIOENCODING":
			continue // the one-command terminal's pipe settings
		case "LANG", "LC_ALL", "LC_CTYPE":
			if v != "" {
				hasLang = true
			}
		}
		out = append(out, kv)
	}
	if runtime.GOOS != "windows" && !hasLang {
		out = append(out, "LANG=C.UTF-8")
	}
	return out
}

// withEnv removes unset and then adds the KEY=value entries of add.
func withEnv(env, add, unset []string) []string {
	if len(add) == 0 && len(unset) == 0 {
		return env
	}
	key := func(k string) string {
		if runtime.GOOS == "windows" {
			return strings.ToUpper(k)
		}
		return k
	}
	drop := map[string]bool{}
	for _, k := range unset {
		drop[key(k)] = true
	}
	for _, kv := range add {
		k, _, _ := strings.Cut(kv, "=")
		drop[key(k)] = true
	}
	out := make([]string, 0, len(env)+len(add))
	for _, kv := range env {
		k, _, _ := strings.Cut(kv, "=")
		if !drop[key(k)] {
			out = append(out, kv)
		}
	}
	return append(out, add...)
}

func cleanTitle(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, strings.TrimSpace(s))
	if r := []rune(s); len(r) > ShellMaxTitle {
		s = string(r[:ShellMaxTitle])
	}
	return s
}

// Create starts a terminal.
func (m *ShellManager) Create(spec ShellSpec) (*Shell, error) {
	var target, rel string
	if spec.Dir != "" {
		if !filepath.IsAbs(spec.Dir) || !isDir(spec.Dir) {
			return nil, werr(400, "the terminal folder is missing")
		}
		target = spec.Dir
	} else {
		root := project.Resolve(spec.ProjectPath)
		cwd := spec.Cwd
		if cwd == nil {
			cwd = ""
		}
		var err error
		if target, rel, err = resolve(root, cwd, true); err != nil {
			return nil, err
		}
		if !isDir(target) {
			return nil, werr(400, "cwd must be a folder inside the project")
		}
	}
	cols, rows, err := terminalSize(spec.Cols, spec.Rows, false)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return nil, werr(503, "the server is shutting down")
	}
	mine, all := 0, 0
	for _, s := range m.shells {
		if s.Running() {
			all++
			if sameUser(s.Creator, spec.Creator) {
				mine++
			}
		}
	}
	m.mu.Unlock()
	if mine >= ShellMaxPerUser {
		return nil, werr(409, "you already have %d open terminals; close one first", ShellMaxPerUser)
	}
	if all >= ShellMaxTotal {
		return nil, werr(409, "this server already runs %d terminals; close one first", ShellMaxTotal)
	}
	var argv []string
	if len(spec.Command) > 0 {
		if spec.Account != "" || spec.SignIn != nil {
			return nil, werr(400, "a command terminal runs as the server's account")
		}
		argv = append([]string(nil), spec.Command...)
	} else if argv, err = shellArgvFor(spec.Shell, spec.Account); err != nil {
		return nil, err
	}
	shellPath := argv[0]
	env := withEnv(shellEnv(), spec.Env, spec.Unset)
	var marker []byte
	switch {
	case spec.SignIn != nil:
		if spec.Account == "" {
			return nil, werr(400, "a sign-in needs a Linux account")
		}
		nonce := rnd.UUID4Hex()
		if argv, err = linuxacct.SignInArgv(*spec.SignIn, spec.Account, shellPath, target, nonce); err != nil {
			return nil, err
		}
		env = linuxacct.SignInEnv(env)
		marker = []byte(linuxacct.SignInMarker(nonce))
	case spec.Account != "":
		if argv, err = linuxacct.Wrap(argv, spec.Account, spec.AccountHome); err != nil {
			return nil, err
		}
	}
	conn, err := openShellPTY(argv, target, env, int(cols), int(rows))
	if err != nil {
		return nil, werr(500, "could not start the terminal: %s", osMessage(err))
	}
	now := time.Now()
	title := cleanTitle(spec.Title)
	if title == "" {
		title = strings.TrimSuffix(filepath.Base(shellPath), ".exe")
	}
	s := &Shell{ID: "sh_" + rnd.UUID4Hex()[:16], ProjectID: spec.ProjectID, Creator: spec.Creator, Cwd: rel,
		ShellPath: shellPath, Account: spec.Account, Created: now, conn: conn, title: title, cols: cols, rows: rows,
		subs: map[chan struct{}]struct{}{}, detachedAt: now, lastInput: now, done: make(chan struct{})}
	if marker != nil {
		s.signIn, s.marker = SignInPending, marker
		s.onSignIn = func() {
			if m.OnEvent != nil {
				m.OnEvent(ShellEvent{Action: "signin", Shell: s})
			}
		}
	}
	m.mu.Lock()
	m.shells[s.ID] = s
	m.mu.Unlock()
	m.sweeper.Do(func() { go m.sweep() })
	pumped := make(chan struct{})
	go s.pump(pumped)
	go m.reap(s, pumped)
	if m.OnEvent != nil {
		m.OnEvent(ShellEvent{Action: "open", Shell: s})
	}
	return s, nil
}

// pump copies terminal output into the ring and wakes the connections.
func (s *Shell) pump(done chan struct{}) {
	defer close(done)
	buf := make([]byte, 32*1024)
	for {
		n, err := s.conn.Read(buf)
		if n > 0 {
			s.mu.Lock()
			data, signedIn := buf[:n], false
			if s.signIn == SignInPending {
				data, signedIn = s.scanSignInLocked(data)
			}
			s.appendLocked(data)
			for ch := range s.subs {
				select {
				case ch <- struct{}{}:
				default:
				}
			}
			s.mu.Unlock()
			if signedIn && s.onSignIn != nil {
				s.onSignIn()
			}
		}
		if err != nil {
			return
		}
	}
}

// scanSignInLocked looks for the sign-in marker in the output and takes
// it out. Bytes that may be the start of the marker are held back until
// the next read.
func (s *Shell) scanSignInLocked(b []byte) ([]byte, bool) {
	buf := append(append([]byte(nil), s.carry...), b...)
	s.carry = nil
	if i := bytes.Index(buf, s.marker); i >= 0 {
		s.signIn = SignInOK
		return append(buf[:i:i], buf[i+len(s.marker):]...), true
	}
	k := markerPrefixLen(buf, s.marker)
	s.carry = append([]byte(nil), buf[len(buf)-k:]...)
	return buf[:len(buf)-k], false
}

// markerPrefixLen is the length of the longest end of buf that begins marker.
func markerPrefixLen(buf, marker []byte) int {
	for k := min(len(buf), len(marker)-1); k > 0; k-- {
		if bytes.Equal(buf[len(buf)-k:], marker[:k]) {
			return k
		}
	}
	return 0
}

// SignIn is the sign-in state ("" when the terminal does not sign in).
func (s *Shell) SignIn() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.signIn
}

func (s *Shell) appendLocked(b []byte) {
	if len(b) >= ShellScrollback {
		b = b[len(b)-ShellScrollback:]
		s.ring = append(s.ring[:0], b...)
		s.total += int64(len(b))
		return
	}
	if len(s.ring) < ShellScrollback {
		room := ShellScrollback - len(s.ring)
		if len(b) <= room {
			s.ring = append(s.ring, b...)
			s.total += int64(len(b))
			return
		}
		s.ring = append(s.ring, b[:room]...)
		s.total += int64(room)
		b = b[room:]
	}
	// Full ring: overwrite at the write position.
	for len(b) > 0 {
		pos := int(s.total % ShellScrollback)
		n := copy(s.ring[pos:], b)
		s.total += int64(n)
		b = b[n:]
	}
}

// ReadFrom returns up to limit output bytes from offset on and the offset
// after them. reset is true when bytes before the returned ones were lost
// (offset fell out of the ring, or 0 for a first attach of a long session):
// the client starts over from what is returned.
func (s *Shell) ReadFrom(offset int64, limit int) (data []byte, next int64, reset bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	start := s.total - int64(len(s.ring))
	if offset < start || offset > s.total {
		offset, reset = start, true
	}
	n := int(min(int64(limit), s.total-offset))
	if n <= 0 {
		return nil, offset, reset
	}
	out := make([]byte, n)
	if len(s.ring) < ShellScrollback {
		copy(out, s.ring[offset-start:])
	} else {
		pos := int(offset % ShellScrollback)
		k := copy(out, s.ring[pos:])
		copy(out[k:], s.ring[:n-k])
	}
	if reset && start > 0 {
		// The ring starts mid-stream: begin the replay at a line start,
		// not inside an escape sequence or a character.
		if i := indexNewline(out); i >= 0 && i < len(out)-1 {
			out = out[i+1:]
			offset += int64(i + 1)
		}
	}
	return out, offset + int64(len(out)), reset
}

func indexNewline(b []byte) int {
	for i, c := range b {
		if c == '\n' {
			return i
		}
	}
	return -1
}

// Offset is the offset after the last output byte.
func (s *Shell) Offset() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.total
}

// Attach registers a connection: wake is signalled when output arrives.
// detach must be called when the connection ends.
func (s *Shell) Attach() (wake chan struct{}, detach func()) {
	ch := make(chan struct{}, 1)
	s.mu.Lock()
	s.subs[ch] = struct{}{}
	s.attached++
	s.mu.Unlock()
	var once sync.Once
	return ch, func() {
		once.Do(func() {
			s.mu.Lock()
			delete(s.subs, ch)
			s.attached--
			if s.attached == 0 {
				s.detachedAt = time.Now()
			}
			s.mu.Unlock()
		})
	}
}

// Done is closed when the shell has ended and its output is complete.
func (s *Shell) Done() <-chan struct{} { return s.done }

// Running reports a live shell.
func (s *Shell) Running() bool {
	select {
	case <-s.done:
		return false
	default:
		return true
	}
}

// ExitCode is the exit status once the shell has ended.
func (s *Shell) ExitCode() (int, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.exitCode == nil {
		return 0, false
	}
	return *s.exitCode, true
}

// Write sends keyboard input (never logged or kept).
func (s *Shell) Write(b []byte) error {
	if !s.Running() {
		return werr(409, "the terminal has ended")
	}
	s.mu.Lock()
	s.lastInput = time.Now()
	s.mu.Unlock()
	_, err := s.conn.Write(b)
	return err
}

// Resize sets the window size (the shell gets SIGWINCH).
func (s *Shell) Resize(cols, rows any) error {
	c, r, err := terminalSize(cols, rows, true)
	if err != nil {
		return err
	}
	if !s.Running() {
		return nil
	}
	s.mu.Lock()
	same := c == s.cols && r == s.rows
	s.cols, s.rows = c, r
	s.mu.Unlock()
	if same {
		return nil
	}
	return s.conn.Resize(int(c), int(r))
}

// Rename sets the tab title.
func (s *Shell) Rename(title string) error {
	title = cleanTitle(title)
	if title == "" {
		return werr(400, "title is required")
	}
	s.mu.Lock()
	s.title = title
	s.mu.Unlock()
	return nil
}

// Public is the JSON of a terminal (no output).
func (s *Shell) Public() *pyjson.Object {
	s.mu.Lock()
	defer s.mu.Unlock()
	var exit any
	if s.exitCode != nil {
		exit = int64(*s.exitCode)
	}
	status := "running"
	if exit != nil {
		status = "exited"
	}
	shell := strings.TrimSuffix(filepath.Base(s.ShellPath), ".exe")
	return pyjson.NewObject("id", s.ID, "title", s.title, "cwd", s.Cwd, "shell", shell, "account", s.Account,
		"project_id", s.ProjectID, "creator", s.Creator, "status", status, "exit_code", exit, "reason", s.reason,
		"cols", s.cols, "rows", s.rows, "attached", int64(s.attached), "offset", s.total, "signin", s.signIn,
		"created_at", s.Created.UTC().Format(time.RFC3339))
}

// reap waits for the process, drains its output and records the end.
func (m *ShellManager) reap(s *Shell, pumped chan struct{}) {
	code := s.conn.Wait()
	select {
	case <-pumped:
	case <-time.After(500 * time.Millisecond):
	}
	s.conn.Close() //nolint:errcheck
	select {
	case <-pumped:
	case <-time.After(3 * time.Second):
	}
	s.mu.Lock()
	s.exitCode = &code
	s.exitedAt = time.Now()
	s.carry = nil
	if s.signIn == SignInPending && s.reason == "" {
		// su ended before the account's shell started: wrong password,
		// unknown account, or su refused.
		s.signIn, s.reason = SignInFailed, "signin_failed"
	}
	reason := s.reason
	for ch := range s.subs {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
	s.mu.Unlock()
	close(s.done)
	if m.OnEvent != nil {
		if reason == "" {
			reason = "exited"
		}
		m.OnEvent(ShellEvent{Action: "close", Shell: s, Reason: reason, ExitCode: code})
	}
}

// PendingSignIns counts creator's running terminals still waiting for a password.
func (m *ShellManager) PendingSignIns(creator string) int {
	m.mu.Lock()
	items := make([]*Shell, 0, len(m.shells))
	for _, s := range m.shells {
		if sameUser(s.Creator, creator) {
			items = append(items, s)
		}
	}
	m.mu.Unlock()
	n := 0
	for _, s := range items {
		if s.Running() && s.SignIn() == SignInPending {
			n++
		}
	}
	return n
}

// Get returns a terminal of creator in project.
func (m *ShellManager) Get(id, projectID, creator string) (*Shell, error) {
	m.mu.Lock()
	s := m.shells[id]
	m.mu.Unlock()
	if s == nil || s.ProjectID != projectID || !sameUser(s.Creator, creator) {
		return nil, werr(404, "terminal not found")
	}
	return s, nil
}

// Lookup returns a terminal by id only (the WebSocket checks its ticket).
func (m *ShellManager) Lookup(id string) *Shell {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.shells[id]
}

// List is creator's terminals in project, oldest first.
func (m *ShellManager) List(projectID, creator string) *pyjson.Object {
	m.mu.Lock()
	var items []*Shell
	for _, s := range m.shells {
		if s.ProjectID == projectID && sameUser(s.Creator, creator) {
			items = append(items, s)
		}
	}
	m.mu.Unlock()
	sort.Slice(items, func(i, j int) bool { return items[i].Created.Before(items[j].Created) })
	out := make([]any, len(items))
	for i, s := range items {
		out[i] = s.Public()
	}
	return pyjson.NewObject("terminals", out, "limit", int64(ShellMaxPerUser))
}

// Kill hangs up a terminal; it is removed once it has ended.
func (m *ShellManager) Kill(s *Shell, reason string) {
	s.mu.Lock()
	if s.killing || s.exitCode != nil {
		s.mu.Unlock()
		m.remove(s)
		return
	}
	s.killing = true
	s.reason = reason
	s.mu.Unlock()
	go func() {
		s.conn.Kill(ShellKillGrace)
		<-s.done
		m.remove(s)
	}()
}

// Close removes an ended terminal, or hangs up a running one.
func (m *ShellManager) Close(s *Shell) {
	if s.Running() {
		m.Kill(s, "closed")
		return
	}
	m.remove(s)
}

func (m *ShellManager) remove(s *Shell) {
	m.mu.Lock()
	delete(m.shells, s.ID)
	m.mu.Unlock()
}

// sweep hangs up abandoned and idle terminals and forgets ended ones.
func (m *ShellManager) sweep() {
	tick := time.NewTicker(m.SweepEvery)
	defer tick.Stop()
	for {
		select {
		case <-m.stop:
			return
		case <-tick.C:
		}
		m.SweepNow()
	}
}

// SweepNow runs one sweep.
func (m *ShellManager) SweepNow() {
	now := time.Now()
	m.mu.Lock()
	items := make([]*Shell, 0, len(m.shells))
	for _, s := range m.shells {
		items = append(items, s)
	}
	m.mu.Unlock()
	for _, s := range items {
		s.mu.Lock()
		attached, detachedAt, lastInput, exitedAt, ended := s.attached, s.detachedAt, s.lastInput, s.exitedAt, s.exitCode != nil
		pending := s.signIn == SignInPending
		s.mu.Unlock()
		switch {
		case ended:
			if attached == 0 && now.Sub(exitedAt) > m.ExitedTTL {
				m.remove(s)
			}
		case pending && m.SignInTTL > 0 && now.Sub(s.Created) > m.SignInTTL:
			m.Kill(s, "signin_timeout")
		case attached == 0 && now.Sub(detachedAt) > m.DetachedTTL:
			m.Kill(s, "detached")
		case now.Sub(lastInput) > m.IdleTTL:
			m.Kill(s, "idle")
		}
	}
}

// KillAll hangs up every running terminal (the server switch was turned off).
func (m *ShellManager) KillAll(reason string) {
	m.mu.Lock()
	items := make([]*Shell, 0, len(m.shells))
	for _, s := range m.shells {
		items = append(items, s)
	}
	m.mu.Unlock()
	for _, s := range items {
		m.Kill(s, reason)
	}
}

// Shutdown hangs up every terminal (server exit).
func (m *ShellManager) Shutdown() {
	m.mu.Lock()
	if !m.closed {
		m.closed = true
		close(m.stop)
	}
	items := make([]*Shell, 0, len(m.shells))
	for _, s := range m.shells {
		items = append(items, s)
	}
	m.mu.Unlock()
	var wg sync.WaitGroup
	for _, s := range items {
		if !s.Running() {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			m.Kill(s, "server_shutdown")
			select {
			case <-s.done:
			case <-time.After(ShellKillGrace + 2*time.Second):
			}
		}()
	}
	wg.Wait()
}
