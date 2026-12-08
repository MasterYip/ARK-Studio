// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package linuxacct

// Terminals that sign in to a member's own Linux account with the
// account's password (docs/operations/accounts-and-access.md "Your own
// Linux account").
//
// ARK never sees or keeps the password: the terminal runs su(1), and the
// operating system (PAM) asks for the password inside the terminal. Only
// after it accepts does su start the account's shell. su skips the
// password when root calls it, so a server that runs as root first drops
// to an unprivileged account (nobody) with setpriv(1); su is setuid root
// and still works from there. A server that does not run as root calls su
// directly: su asks every caller but root for the password, also one that
// may use sudo. A wrong password ends su, and with it the terminal.
//
// When su has started the account's shell, the first thing that runs as
// the account prints SignInMarker(nonce): an escape sequence the server
// takes out of the output. Seeing it is how the server knows the sign-in
// succeeded; a terminal that ends without it failed.

import (
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"strconv"
	"strings"

	"arkstudio/go/internal/compat/pytext"
)

// SignInEnvPath is PATH while su runs; the login shell sets its own.
const SignInEnvPath = "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"

// SignInMarker is what the account's shell prints once su let it in.
func SignInMarker(nonce string) string { return "\x1b]6973;ark-signin;" + nonce + "\x07" }

// SignInTools are the programs of the sign-in and the account su runs
// from when the server is root.
type SignInTools struct {
	Su      string // su(1)
	Setpriv string // setpriv(1); "" when the server is not root
	DropUID int    // nobody, when Setpriv is set
	DropGID int
}

// LookupSignInTools finds su (and, for a root server, setpriv and the
// nobody account). ARK_SU_BINARY and ARK_SETPRIV_BINARY override the
// lookups (tests, unusual layouts).
func LookupSignInTools(serverRoot bool) (SignInTools, error) {
	var t SignInTools
	if !isLinux() {
		return t, lerr("Signing in to your own Linux account works on a Linux server only.", 400, "TERMINAL_SIGNIN_UNSUPPORTED")
	}
	t.Su = toolPath("ARK_SU_BINARY", "su")
	if t.Su == "" {
		return t, lerr("su is not installed on this server, so terminals cannot sign in to your Linux account.", 409,
			"TERMINAL_SIGNIN_UNAVAILABLE")
	}
	if !serverRoot {
		return t, nil
	}
	t.Setpriv = toolPath("ARK_SETPRIV_BINARY", "setpriv")
	if t.Setpriv == "" {
		return t, lerr("setpriv (util-linux) is not installed on this server, so terminals cannot sign in to your Linux account.",
			409, "TERMINAL_SIGNIN_UNAVAILABLE")
	}
	u, err := user.Lookup("nobody")
	if err != nil {
		return t, lerr("This server has no 'nobody' account to ask for the password from.", 409, "TERMINAL_SIGNIN_UNAVAILABLE")
	}
	uid, err1 := strconv.Atoi(u.Uid)
	gid, err2 := strconv.Atoi(u.Gid)
	if err1 != nil || err2 != nil || uid == 0 || gid == 0 {
		return t, lerr("The 'nobody' account of this server is not usable.", 409, "TERMINAL_SIGNIN_UNAVAILABLE")
	}
	t.DropUID, t.DropGID = uid, gid
	return t, nil
}

func toolPath(env, name string) string {
	if o := pytext.Strip(os.Getenv(env)); o != "" {
		return o
	}
	for _, dir := range []string{"/usr/bin", "/bin", "/usr/sbin", "/sbin"} {
		p := dir + "/" + name
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	return ""
}

// ShellQuote quotes s for a POSIX shell (and fish): one single-quoted word.
func ShellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// SignInArgv is the command of a terminal that signs in to account and
// then runs shell as a login shell in dir (the account's home when it
// cannot enter dir). account must have passed ValidateOwn.
func SignInArgv(t SignInTools, account, shell, dir, nonce string) ([]string, error) {
	if !accountRe.MatchString(account) || systemAccounts[account] {
		return nil, lerr("Linux account must be a plain lowercase account name.", 400, "LINUX_ACCOUNT_INVALID")
	}
	if t.Su == "" {
		return nil, lerr("su is not available.", 409, "TERMINAL_SIGNIN_UNAVAILABLE")
	}
	if shell == "" || !strings.HasPrefix(shell, "/") || !strings.HasPrefix(dir, "/") {
		return nil, lerr("the shell and the folder must be absolute paths", 400, "TERMINAL_SIGNIN_INVALID")
	}
	if nonce == "" || strings.ContainsAny(nonce, "'\\\x1b\x07") {
		return nil, lerr("invalid sign-in nonce", 400, "TERMINAL_SIGNIN_INVALID")
	}
	marker := `\033]6973;ark-signin;` + nonce + `\007`
	script := fmt.Sprintf("printf '%s'; cd %s 2>/dev/null || cd; exec %s -l", marker, ShellQuote(dir), ShellQuote(shell))
	su := []string{t.Su, account, "-c", script}
	if t.Setpriv == "" {
		return su, nil
	}
	if t.DropUID <= 0 || t.DropGID <= 0 {
		return nil, lerr("no unprivileged account to sign in from", 409, "TERMINAL_SIGNIN_UNAVAILABLE")
	}
	// Never --no-new-privs: su is setuid root and must stay so.
	return append([]string{t.Setpriv, "--reuid=" + strconv.Itoa(t.DropUID), "--regid=" + strconv.Itoa(t.DropGID),
		"--clear-groups", "--"}, su...), nil
}

// SignInEnv is the environment su starts with: no server variables, only
// the terminal's. su sets HOME, SHELL, USER and LOGNAME; the login shell
// the rest.
func SignInEnv(env []string) []string {
	out := []string{"PATH=" + SignInEnvPath}
	for _, kv := range env {
		k, _, _ := strings.Cut(kv, "=")
		switch {
		case k == "TERM", k == "COLORTERM", k == "LANG", k == "LANGUAGE", strings.HasPrefix(k, "LC_"):
			out = append(out, kv)
		}
	}
	return out
}

// ValidateOwn checks an account a member links as their own: everything
// Validate checks (exists, not root, not a system account, uid at least
// ARK_LINUX_UID_MIN), and not the account the server runs as.
func ValidateOwn(account string) (*Info, error) {
	info, err := Validate(account)
	if err != nil {
		return nil, err
	}
	if uid := os.Getuid(); uid >= 0 && info.UID == int64(uid) {
		return nil, lerr(fmt.Sprintf("'%s' is the account running ARK; link your own account.", info.Account), 400,
			"LINUX_ACCOUNT_SERVER_ACCOUNT")
	}
	return info, nil
}
