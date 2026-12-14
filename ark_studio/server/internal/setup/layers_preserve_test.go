// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package setup

import (
	"reflect"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

func findLayerResource(t *testing.T, e *Env, layer, owner, id string) *obj {
	t.Helper()
	rec, err := e.loadLayer(layer, owner)
	if err != nil {
		t.Fatalf("loadLayer(%s,%s): %v", layer, owner, err)
	}
	for _, x := range listOr(profileOf(rec).Value("resources")) {
		r := mapOf(x)
		if r != nil && str(r.Value("id")) == id {
			return r
		}
	}
	return nil
}

func TestSaveLayerPreservesUnpassedDetails(t *testing.T) {
	e := testEnv(t)

	// Seed a rich repository resource and a command resource (whose details.run is required).
	mustSave(t, e, admin, "project", pyjson.NewObject("resources", []any{
		pyjson.NewObject(
			"id", "main-repo",
			"kind", "repository",
			"name", "Main Repo",
			"purpose", "Primary codebase",
			"path_or_ref", "/src/main",
			"details", pyjson.NewObject(
				"role", "primary",
				"access", "read-only",
				"default_branch", "develop",
				"worktree_root", ".wt",
				"remote", "https://example.com/org/main.git",
				"instructions", []any{"run go test"},
				"note", "keep details intact",
			),
		),
		pyjson.NewObject(
			"id", "unit-tests",
			"kind", "command",
			"name", "Unit Tests",
			"purpose", "Run Go tests",
			"details", pyjson.NewObject(
				"run", "go test ./...",
				"repository", "main-repo",
				"cwd", "ark_studio/server",
				"gate", "unit",
				"mandatory", true,
			),
		),
	}), false)

	// (a) Updating an existing resource while omitting "details" preserves existing details.
	mustSave(t, e, admin, "project", pyjson.NewObject("resources", []any{
		pyjson.NewObject(
			"id", "main-repo",
			"kind", "repository",
			"name", "Main Repo Renamed",
			"purpose", "Updated purpose",
		),
		pyjson.NewObject(
			"id", "unit-tests",
			"kind", "command",
			"name", "Go Unit Tests",
		),
	}), false)

	repo := findLayerResource(t, e, "project", "", "main-repo")
	if repo == nil {
		t.Fatalf("main-repo missing after update")
	}
	if str(repo.Value("name")) != "Main Repo Renamed" || str(repo.Value("purpose")) != "Updated purpose" {
		t.Fatalf("main-repo top-level fields not updated: %s", pyjson.Dumps(repo))
	}
	rd := mapOf(repo.Value("details"))
	if str(rd.Value("role")) != "primary" ||
		str(rd.Value("access")) != "read-only" ||
		str(rd.Value("default_branch")) != "develop" ||
		str(rd.Value("worktree_root")) != ".wt" ||
		str(rd.Value("remote")) != "https://example.com/org/main.git" ||
		str(rd.Value("note")) != "keep details intact" ||
		!reflect.DeepEqual(rd.Value("instructions"), []any{"run go test"}) {
		t.Fatalf("main-repo details were not preserved: %s", pyjson.Dumps(rd))
	}

	cmd := findLayerResource(t, e, "project", "", "unit-tests")
	if cmd == nil {
		t.Fatalf("unit-tests missing after update")
	}
	if str(cmd.Value("name")) != "Go Unit Tests" || str(cmd.Value("purpose")) != "Run Go tests" {
		t.Fatalf("unit-tests name/purpose mismatch: %s", pyjson.Dumps(cmd))
	}
	cd := mapOf(cmd.Value("details"))
	if str(cd.Value("run")) != "go test ./..." || str(cd.Value("cwd")) != "ark_studio/server" || str(cd.Value("gate")) != "unit" || cd.Value("mandatory") != true {
		t.Fatalf("unit-tests details were not preserved: %s", pyjson.Dumps(cd))
	}

	// (b) Explicitly sending updated "details" replaces existing details.
	mustSave(t, e, admin, "project", pyjson.NewObject("resources", []any{
		pyjson.NewObject(
			"id", "main-repo",
			"kind", "repository",
			"name", "Main Repo Replaced",
			"purpose", "New purpose",
			"details", pyjson.NewObject(
				"role", "code",
				"access", "read-write",
				"default_branch", "main",
			),
		),
	}), false)

	repo = findLayerResource(t, e, "project", "", "main-repo")
	rd = mapOf(repo.Value("details"))
	if str(rd.Value("role")) != "code" ||
		str(rd.Value("access")) != "read-write" ||
		str(rd.Value("default_branch")) != "main" ||
		str(rd.Value("remote")) != "" ||
		str(rd.Value("note")) != "" {
		t.Fatalf("explicit details did not replace old details: %s", pyjson.Dumps(rd))
	}

	// (c) Explicitly clearing "details" via {}, null, or "" resets details to schema defaults.
	for _, tc := range []struct {
		name string
		val  any
	}{
		{"empty_object", pyjson.NewObject()},
		{"explicit_null", nil},
		{"empty_string", ""},
	} {
		t.Run("clear_"+tc.name, func(t *testing.T) {
			mustSave(t, e, admin, "project", pyjson.NewObject("resources", []any{
				pyjson.NewObject(
					"id", "main-repo",
					"kind", "repository",
					"name", "Main Repo",
					"details", pyjson.NewObject("role", "primary", "default_branch", "release", "remote", "https://example.com/r.git"),
				),
			}), false)
			mustSave(t, e, admin, "project", pyjson.NewObject("resources", []any{
				pyjson.NewObject(
					"id", "main-repo",
					"kind", "repository",
					"name", "Main Repo",
					"details", tc.val,
				),
			}), false)
			r := findLayerResource(t, e, "project", "", "main-repo")
			d := mapOf(r.Value("details"))
			if str(d.Value("role")) != "code" || str(d.Value("default_branch")) != "" || str(d.Value("remote")) != "" {
				t.Fatalf("clear via %s did not reset details: %s", tc.name, pyjson.Dumps(d))
			}
		})
	}

	// (d) Adding a brand-new resource and removing a resource work normally.
	mustSave(t, e, admin, "user", pyjson.NewObject("resources", []any{
		pyjson.NewObject(
			"id", "gpu-box",
			"kind", "compute",
			"name", "GPU Box",
			"details", pyjson.NewObject("kind", "ssh", "gpu_server", "gpu-a", "device_id", "host-a", "use", "any"),
		),
	}), false)
	if box := findLayerResource(t, e, "user", "ana", "gpu-box"); box == nil {
		t.Fatalf("new user resource gpu-box not added")
	}
	// Partial update on user layer preserves compute details too.
	mustSave(t, e, admin, "user", pyjson.NewObject("resources", []any{
		pyjson.NewObject("id", "gpu-box", "kind", "compute", "name", "GPU Box 2"),
	}), false)
	box := findLayerResource(t, e, "user", "ana", "gpu-box")
	bd := mapOf(box.Value("details"))
	if str(box.Value("name")) != "GPU Box 2" || str(bd.Value("gpu_server")) != "gpu-a" || str(bd.Value("device_id")) != "host-a" {
		t.Fatalf("user layer partial update lost compute details: %s", pyjson.Dumps(box))
	}

	// Changing kind while omitting details must NOT copy incompatible details from the previous kind.
	mustSave(t, e, admin, "user", pyjson.NewObject("resources", []any{
		pyjson.NewObject("id", "gpu-box", "kind", "storage", "name", "Storage Box"),
	}), false)
	stBox := findLayerResource(t, e, "user", "ana", "gpu-box")
	if str(stBox.Value("kind")) != "storage" || str(mapOf(stBox.Value("details")).Value("kind")) != "other" {
		t.Fatalf("kind change should not inherit incompatible compute subkind: %s", pyjson.Dumps(stBox))
	}

	// Removing a resource deletes it cleanly.
	mustSave(t, e, admin, "user", pyjson.NewObject("resources", []any{}, "delete", []any{"gpu-box"}), false)
	if findLayerResource(t, e, "user", "ana", "gpu-box") != nil {
		t.Fatalf("gpu-box was not deleted")
	}
}
