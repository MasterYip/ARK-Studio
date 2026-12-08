// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"path/filepath"
	"reflect"
	"testing"
)

func TestLinkHostsListsServerAddresses(t *testing.T) {
	t.Setenv("ARK_ALLOWED_HOSTS", "Ark.Example.test")
	root := t.TempDir()
	app, err := NewApp(Config{Root: filepath.Join(root, "projects"), NoDemo: true,
		SessionsRoot: filepath.Join(root, "sessions"), PublicURL: "https://pub.example.test:8443/"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(app.Close)
	app.Bind("127.0.0.1", 8765)
	got := app.linkHosts()
	want := []string{"127.0.0.1:8765", "ark.example.test", "localhost:8765", "pub.example.test:8443"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("linkHosts = %v, want %v", got, want)
	}
}
