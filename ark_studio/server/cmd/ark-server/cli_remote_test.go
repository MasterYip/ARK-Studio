// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"strings"
	"testing"
)

func TestSSHFSCommandUsesForegroundAndUnmountCandidates(t *testing.T) {
	cmd := buildSSHFSCommand("/usr/bin/sshfs", "alice@example", "/remote/path", "/tmp/mnt")
	got := strings.Join(cmd.Args, " ")
	want := "/usr/bin/sshfs -f alice@example:/remote/path /tmp/mnt"
	if got != want {
		t.Fatalf("buildSSHFSCommand = %q, want %q", got, want)
	}
	linuxCmds := sshfsUnmountCommands("linux", "/tmp/mnt")
	if len(linuxCmds) < 2 || linuxCmds[0][0] != "fusermount3" || linuxCmds[1][0] != "fusermount" {
		t.Fatalf("unexpected linux unmount candidates: %v", linuxCmds)
	}
	macCmds := sshfsUnmountCommands("darwin", "/tmp/mnt")
	if len(macCmds) != 1 || strings.Join(macCmds[0], " ") != "umount /tmp/mnt" {
		t.Fatalf("unexpected darwin unmount candidates: %v", macCmds)
	}
}
