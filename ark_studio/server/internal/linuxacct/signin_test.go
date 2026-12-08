// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package linuxacct

import (
	"errors"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestSignInArgvServerNotRoot(t *testing.T) {
	tools := SignInTools{Su: "/usr/bin/su"}
	argv, err := SignInArgv(tools, "bob", "/bin/bash", "/srv/projects/demo", "abc123")
	if err != nil {
		t.Fatal(err)
	}
	if len(argv) != 4 || argv[0] != "/usr/bin/su" || argv[1] != "bob" || argv[2] != "-c" {
		t.Fatalf("argv %q", argv)
	}
	want := `printf '\033]6973;ark-signin;abc123\007'; cd '/srv/projects/demo' 2>/dev/null || cd; exec '/bin/bash' -l`
	if argv[3] != want {
		t.Fatalf("script\n got %q\nwant %q", argv[3], want)
	}
	if SignInMarker("abc123") != "\x1b]6973;ark-signin;abc123\x07" {
		t.Fatalf("marker %q", SignInMarker("abc123"))
	}
}

// A root server first drops to nobody, so su asks for the password; it
// never sets no_new_privs, which would disable setuid su.
func TestSignInArgvServerRootDropsPrivileges(t *testing.T) {
	tools := SignInTools{Su: "/bin/su", Setpriv: "/usr/bin/setpriv", DropUID: 65534, DropGID: 65534}
	argv, err := SignInArgv(tools, "bob", "/bin/zsh", "/home/bob", "n1")
	if err != nil {
		t.Fatal(err)
	}
	head := []string{"/usr/bin/setpriv", "--reuid=65534", "--regid=65534", "--clear-groups", "--", "/bin/su", "bob", "-c"}
	if !slices.Equal(argv[:len(head)], head) {
		t.Fatalf("argv %q", argv)
	}
	if slices.ContainsFunc(argv, func(a string) bool { return strings.Contains(a, "no-new-privs") }) {
		t.Fatalf("no_new_privs would break su: %q", argv)
	}
	// No unprivileged account to drop to: refused, not run as root.
	tools.DropUID = 0
	if _, err := SignInArgv(tools, "bob", "/bin/zsh", "/home/bob", "n1"); err == nil {
		t.Fatal("setpriv to uid 0 accepted")
	}
}

func TestSignInArgvQuotingAndRefusals(t *testing.T) {
	tools := SignInTools{Su: "/bin/su"}
	argv, err := SignInArgv(tools, "bob", "/bin/sh", "/srv/it's $(here)", "n")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(argv[3], `cd '/srv/it'\''s $(here)'`) {
		t.Fatalf("folder not quoted: %q", argv[3])
	}
	for name, c := range map[string]struct {
		account, shell, dir, nonce string
		tools                      SignInTools
	}{
		"root":           {"root", "/bin/sh", "/", "n", tools},
		"system":         {"daemon", "/bin/sh", "/", "n", tools},
		"option":         {"-c", "/bin/sh", "/", "n", tools},
		"uppercase":      {"Bob", "/bin/sh", "/", "n", tools},
		"injection":      {"bob;id", "/bin/sh", "/", "n", tools},
		"relative shell": {"bob", "sh", "/", "n", tools},
		"relative dir":   {"bob", "/bin/sh", "here", "n", tools},
		"nonce quote":    {"bob", "/bin/sh", "/", "a'b", tools},
		"no nonce":       {"bob", "/bin/sh", "/", "", tools},
		"no su":          {"bob", "/bin/sh", "/", "n", SignInTools{}},
	} {
		if argv, err := SignInArgv(c.tools, c.account, c.shell, c.dir, c.nonce); err == nil {
			t.Errorf("%s: accepted %q", name, argv)
		}
	}
}

func TestShellQuote(t *testing.T) {
	for in, want := range map[string]string{"": "''", "a b": "'a b'", "it's": `'it'\''s'`} {
		if got := ShellQuote(in); got != want {
			t.Errorf("ShellQuote(%q) = %q, want %q", in, got, want)
		}
	}
}

// su starts from a clean environment: no server variables, no secrets.
func TestSignInEnv(t *testing.T) {
	got := SignInEnv([]string{"TERM=xterm-256color", "COLORTERM=truecolor", "LANG=C.UTF-8", "LC_ALL=C",
		"HOME=/root", "XDG_RUNTIME_DIR=/run/user/1040", "ARK_TOKEN=x", "SSH_AUTH_SOCK=/tmp/a", "PATH=/opt/ark/bin"})
	want := []string{"PATH=" + SignInEnvPath, "TERM=xterm-256color", "COLORTERM=truecolor", "LANG=C.UTF-8", "LC_ALL=C"}
	if !slices.Equal(got, want) {
		t.Fatalf("env %q", got)
	}
}

func TestValidateOwnRefusals(t *testing.T) {
	for _, account := range []string{"root", "nobody", "daemon", "", "Root", "a b"} {
		if _, err := ValidateOwn(account); err == nil {
			t.Errorf("%q accepted", account)
		}
	}
	if runtime.GOOS != "linux" {
		_, err := ValidateOwn("bob")
		var le *Error
		if !errors.As(err, &le) || le.Code != "LINUX_ACCOUNT_UNAVAILABLE" {
			t.Fatalf("off Linux: %v", err)
		}
		if _, err := LookupSignInTools(false); err == nil {
			t.Fatal("sign-in tools off Linux")
		}
	}
}
