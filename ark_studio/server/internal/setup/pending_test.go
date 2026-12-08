// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package setup

import (
	"errors"
	"os"
	"strings"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

func TestPendingConfirmAndConfirmLayersRejectUnreadableJSON(t *testing.T) {
	cases := []struct {
		name string
		raw  []byte
	}{
		{name: "malformed-json", raw: []byte("{not valid json")},
		{name: "utf8-bom", raw: append([]byte("\ufeff"), []byte(`{"state":"draft"}`)...)},
		{name: "invalid-utf8", raw: []byte{0xff, 0xfe, '{', '}'}},
	}

	for _, tc := range cases {
		t.Run("project/"+tc.name, func(t *testing.T) {
			e := testEnv(t)
			admin := NewViewer(Viewer{User: "ana", Admin: true, CanWrite: true, HostID: "pc-1", HostSource: "header"})
			if err := os.WriteFile(e.projectFile(), tc.raw, 0o644); err != nil {
				t.Fatal(err)
			}

			proj, err := e.loadProject()
			if err != nil {
				t.Fatalf("loadProject: %v", err)
			}
			if proj.Value("state") != "stale" {
				t.Fatalf("expected stale state for unreadable project.json, got %v", proj.Value("state"))
			}
			if pyjson.Truthy(proj.Value("valid")) {
				t.Fatalf("expected valid=false for unreadable project.json")
			}
			if !strings.HasSuffix(orStr(proj.Value("stale_reason")), " is unreadable") {
				t.Fatalf("expected unreadable stale_reason, got %v", proj.Value("stale_reason"))
			}

			pending, err := e.PendingConfirm(admin)
			if err != nil {
				t.Fatalf("PendingConfirm: %v", err)
			}
			if len(pending) != 0 {
				t.Fatalf("expected no pending layers for unreadable project.json, got %+v", pending)
			}

			_, err = e.ConfirmLayers(admin, []LayerDigest{{Layer: "project", Digest: orStr(proj.Value("digest"))}}, "human:ana", "")
			var se *Error
			if !errors.As(err, &se) || se.Status != 409 || se.Code != "SETUP_INVALID" {
				t.Fatalf("expected 409 SETUP_INVALID confirming unreadable project.json, got %v", err)
			}
			if !strings.Contains(se.Message, "is unreadable") {
				t.Fatalf("expected unreadable error message, got %q", se.Message)
			}

			_, err = e.Propose(admin, "project", "human:ana")
			if !errors.As(err, &se) || se.Status != 409 || se.Code != "SETUP_INVALID" {
				t.Fatalf("expected 409 SETUP_INVALID proposing unreadable project.json, got %v", err)
			}
		})

		t.Run("user/"+tc.name, func(t *testing.T) {
			e := testEnv(t)
			user := NewViewer(Viewer{User: "ana", Admin: false, CanWrite: true, HostID: "pc-1", HostSource: "header"})
			uf := e.userFile("ana")
			if err := os.MkdirAll(pathParent(uf), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(uf, tc.raw, 0o644); err != nil {
				t.Fatal(err)
			}

			mine, err := e.loadUser("ana", nil)
			if err != nil {
				t.Fatalf("loadUser: %v", err)
			}
			if mine.Value("state") != "stale" {
				t.Fatalf("expected stale state for unreadable user json, got %v", mine.Value("state"))
			}
			if pyjson.Truthy(mine.Value("valid")) {
				t.Fatalf("expected valid=false for unreadable user json")
			}

			pending, err := e.PendingConfirm(user)
			if err != nil {
				t.Fatalf("PendingConfirm: %v", err)
			}
			if len(pending) != 0 {
				t.Fatalf("expected no pending layers for unreadable user json, got %+v", pending)
			}

			_, err = e.ConfirmLayers(user, []LayerDigest{{Layer: "user", Digest: orStr(mine.Value("digest"))}}, "human:ana", "")
			var se *Error
			if !errors.As(err, &se) || se.Status != 409 || se.Code != "SETUP_INVALID" {
				t.Fatalf("expected 409 SETUP_INVALID confirming unreadable user json, got %v", err)
			}
			if !strings.Contains(se.Message, "is unreadable") {
				t.Fatalf("expected unreadable error message, got %q", se.Message)
			}
		})
	}
}
