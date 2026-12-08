// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessionctx

import (
	"arkstudio/go/internal/compat/pyjson"
	"bytes"
	"os"
	"strings"
	"testing"
)

func TestWatcherCopy(t *testing.T) {
	want, err := os.ReadFile("../../../python/arkstudio/session_watch.py")
	if err != nil {
		t.Skip("arkstudio/session_watch.py not beside the Go module")
	}
	if !bytes.Equal(want, WatcherScript) {
		t.Fatal("go/internal/sessionctx/session_watch.py differs from arkstudio/session_watch.py; copy it again")
	}
}

func TestDefaultLimitPreservesLargeSessionRecord(t *testing.T) {
	t.Setenv("ARK_SESSION_LINE_KB", "")
	t.Setenv("ARK_SESSION_MAX_MB", "")
	lim := CurrentLimits()
	if lim.Session != 200<<20 || lim.Line != lim.Chunk {
		t.Fatalf("unexpected default limits: %+v", lim)
	}
	st := NewStore(t.TempDir(), nil)
	const id = "ark-ses-largeupload"
	content := "{\"type\":\"image\",\"data\":\"" + strings.Repeat("A", 1300<<10) + "\"}\n"
	if _, err := st.Upload(id, pyjson.NewObject("content", content), "agent", "owner", false); err != nil {
		t.Fatal(err)
	}
	path, err := st.RawPath(id)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil || string(raw) != content {
		t.Fatalf("large record failed readback: %v", err)
	}
}
