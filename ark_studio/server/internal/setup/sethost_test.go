// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package setup

import (
	"errors"
	"testing"
)

// "Rename this device": a person names their own devices and the ARK
// server's machine from anywhere, never a device that is not theirs.
func TestSetHostNamesOwnDevicesOnly(t *testing.T) {
	e := testEnv(t)
	ana := NewViewer(Viewer{User: "ana", CanWrite: true, HostID: "pc-1", HostSource: "header"})
	if _, err := e.SetHost(ana, "Desk", "human:ana", ""); err != nil {
		t.Fatal(err)
	}
	// From another device (laptop), rename pc-1 by id.
	laptop := NewViewer(Viewer{User: "ana", CanWrite: true, HostID: "laptop-a", HostSource: "header"})
	out, err := e.SetHost(laptop, "Office PC", "human:ana", "pc-1")
	if err != nil {
		t.Fatal(err)
	}
	host := out.Value("host").(*obj)
	if host.Value("id") != "pc-1" || host.Value("label") != "Office PC" {
		t.Fatalf("renamed host = %v", host)
	}
	// The ARK server's machine: sessions run there.
	if _, err := e.SetHost(laptop, "Lab server", "human:ana", MachineFingerprint()); err != nil {
		t.Fatalf("the server's machine may be named: %v", err)
	}
	// Someone else's device: not found among ana's devices.
	bob := NewViewer(Viewer{User: "bob", CanWrite: true, HostID: "bob-pc", HostSource: "header"})
	if _, err := e.SetHost(bob, "Bob", "human:bob", ""); err != nil {
		t.Fatal(err)
	}
	_, err = e.SetHost(laptop, "Mine now", "human:ana", "bob-pc")
	var se *Error
	if !errors.As(err, &se) || se.Status != 404 {
		t.Fatalf("another person's device: err = %v", err)
	}
	rec, _ := e.loadLayer("user", "bob")
	if got := hostLabelFor(rec, "bob-pc"); got != "Bob" {
		t.Fatalf("bob's name changed: %q", got)
	}
}
