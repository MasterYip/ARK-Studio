// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package resources

import (
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

func TestWithSetupHostLabelsNamesDevicesAsTheViewerDoes(t *testing.T) {
	graph := pyjson.NewObject("devices", []any{
		pyjson.NewObject("id", "ark", "label", "hrk-box", "kind", "ark"),
		pyjson.NewObject("id", "host:pc-1", "label", "host-pc1", "kind", "host"),
		pyjson.NewObject("id", "host:bob-pc", "label", "Bob", "kind", "host"),
		pyjson.NewObject("id", "gpu:a", "label", "gpu-a", "kind", "gpu-server"),
	})
	sources := pyjson.NewObject(
		"server", pyjson.NewObject("hostname", "hrk-box", "fingerprint", "fp-server", "legacy_fingerprint", nil),
		"layers", pyjson.NewObject("users", []any{
			pyjson.NewObject("owner", "ana", "hosts", []any{
				pyjson.NewObject("id", "fp-server", "label", "Lab server"),
				pyjson.NewObject("id", "pc-1", "label", "Desk"),
			}),
			pyjson.NewObject("owner", "bob", "hosts", []any{pyjson.NewObject("id", "pc-1", "label", "Bob's name")}),
		}))
	WithSetupHostLabels(graph, sources, "ana")
	byID := map[string]*pyjson.Object{}
	for _, d := range graph.Value("devices").([]any) {
		o := d.(*pyjson.Object)
		byID[pyjson.Str(o.Value("id"))] = o
	}
	ark := byID["ark"]
	if ark.Value("label") != "Lab server" || ark.Value("hostname") != "hrk-box" || ark.Value("setup_host_id") != "fp-server" {
		t.Fatalf("ark = %v", ark)
	}
	if pc := byID["host:pc-1"]; pc.Value("label") != "Desk" || pc.Value("setup_host_id") != "pc-1" {
		t.Fatalf("pc-1 = %v", pc)
	}
	if bob := byID["host:bob-pc"]; bob.Value("label") != "Bob" || bob.Value("setup_host_id") != "bob-pc" {
		t.Fatalf("bob-pc keeps its name = %v", bob)
	}
	if _, ok := byID["gpu:a"].Get("setup_host_id"); ok {
		t.Fatal("GPU servers are not setup hosts")
	}
	// The automatic "host-<id>" never replaces the OS name.
	auto := pyjson.NewObject("devices", []any{pyjson.NewObject("id", "ark", "label", "hrk-box", "kind", "ark")})
	autoSources := pyjson.NewObject("server", pyjson.NewObject("hostname", "hrk-box", "fingerprint", "fp-server"),
		"layers", pyjson.NewObject("users", []any{pyjson.NewObject("owner", "dan", "hosts", []any{
			pyjson.NewObject("id", "fp-server", "label", "host-fp-ser")})}))
	WithSetupHostLabels(auto, autoSources, "dan")
	if d := auto.Value("devices").([]any)[0].(*pyjson.Object); d.Value("label") != "hrk-box" {
		t.Fatalf("automatic name used: %v", d)
	}
	// Another viewer without a name for the server sees its OS name.
	other := pyjson.NewObject("devices", []any{pyjson.NewObject("id", "ark", "label", "hrk-box", "kind", "ark")})
	WithSetupHostLabels(other, sources, "carl")
	if d := other.Value("devices").([]any)[0].(*pyjson.Object); d.Value("label") != "hrk-box" || d.Value("setup_host_id") != "fp-server" {
		t.Fatalf("carl's ark = %v", d)
	}
}
