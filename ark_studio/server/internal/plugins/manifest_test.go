package plugins

import (
	"reflect"
	"testing"
)

func validJSON(extra string) []byte {
	base := `{"id":"review-dock","name":"Review Dock","version":"1.0.0","icon":"message","location":"right","titles":{"en":"Review Dock","zh":"审阅面板"},"entry":"index.html"`
	if extra != "" {
		base += "," + extra
	}
	return []byte(base + "}")
}

func TestPluginManifestCommentsAndReviewPermissions(t *testing.T) {
	perms := []string{"comments:read", "comments:write", "comments:resolve", "review:read", "review:decide"}
	m, errs := ParseManifest(validJSON(`"permissions":["comments:read","comments:write","comments:resolve","review:read","review:decide","comments:read"]`))
	if len(errs) != 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
	if !reflect.DeepEqual(m.Permissions, perms) {
		t.Fatalf("permissions = %v, want %v", m.Permissions, perms)
	}
	for _, p := range perms {
		if !HasPermission(m, p) {
			t.Errorf("HasPermission(%q) = false, want true", p)
		}
		if mode := ConfirmMode(p); mode != "none" {
			t.Errorf("ConfirmMode(%q) = %q, want %q (D-0116 install-time grant)", p, mode, "none")
		}
	}
	if HasPermission(m, "node:write") {
		t.Errorf("HasPermission(undeclared node:write) = true, want false")
	}
}

func TestPluginManifestRejectsUnknownPermissions(t *testing.T) {
	_, errs := ParseManifest(validJSON(`"permissions":["comments:read","comments:delete","cookies:read"]`))
	if len(errs) != 2 {
		t.Fatalf("got %d errors (%v), want 2", len(errs), errs)
	}
	if errs[0].Key != "plugins.err.permission" || errs[0].Field != "comments:delete" {
		t.Errorf("errs[0] = %+v, want plugins.err.permission / comments:delete", errs[0])
	}
	if errs[1].Key != "plugins.err.permission" || errs[1].Field != "cookies:read" {
		t.Errorf("errs[1] = %+v, want plugins.err.permission / cookies:read", errs[1])
	}
}

func TestPluginManifestHideSections(t *testing.T) {
	// Top-level hide_sections with deduplication.
	m, errs := ParseManifest(validJSON(`"hide_sections":["body","comments","body"]`))
	if len(errs) != 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
	want := []string{"body", "comments"}
	if !reflect.DeepEqual(m.HideSections, want) {
		t.Fatalf("hide_sections = %v, want %v", m.HideSections, want)
	}
	if !HidesSection(m, "body") || !HidesSection(m, "comments") || HidesSection(m, "media") {
		t.Errorf("HidesSection mismatch for %v", m.HideSections)
	}

	// Nested inspector.hide_sections fallback.
	m2, errs2 := ParseManifest(validJSON(`"inspector":{"hide_sections":["comments","review"]}`))
	if len(errs2) != 0 {
		t.Fatalf("unexpected nested errors: %v", errs2)
	}
	if !reflect.DeepEqual(m2.HideSections, []string{"comments", "review"}) {
		t.Fatalf("nested hide_sections = %v, want [comments review]", m2.HideSections)
	}

	// Unknown section rejected.
	_, badErrs := ParseManifest(validJSON(`"hide_sections":["body","topbar"]`))
	if len(badErrs) != 1 || badErrs[0].Key != "plugins.err.hide_sections" || badErrs[0].Field != "topbar" {
		t.Fatalf("bad hide_sections errors = %+v, want plugins.err.hide_sections / topbar", badErrs)
	}

	// Non-array hide_sections rejected.
	_, typeErrs := ParseManifest(validJSON(`"hide_sections":"body"`))
	if len(typeErrs) != 1 || typeErrs[0].Key != "plugins.err.hide_sections" {
		t.Fatalf("non-array hide_sections errors = %+v", typeErrs)
	}
}

func TestPluginManifestReservedAndValidation(t *testing.T) {
	_, errs := ParseManifest(validJSON(``), "review-dock")
	if len(errs) != 1 || errs[0].Key != "plugins.err.id_taken" {
		t.Fatalf("reserved id errors = %+v, want id_taken", errs)
	}
	_, badEntry := ParseManifest([]byte(`{"id":"ok-plugin","name":"Ok","version":"1.0.0","titles":"Ok","entry":"../evil.html"}`))
	if len(badEntry) != 1 || badEntry[0].Key != "plugins.err.entry" {
		t.Fatalf("bad entry errors = %+v", badEntry)
	}
}
