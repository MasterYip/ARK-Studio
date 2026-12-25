// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

package publicshare

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func TestScrubTextAndScanLeaksZeroHits(t *testing.T) {
	raw := strings.Join([]string{
		"Bearer arka_super_secret_token_999999999",
		"key=sk-ant-api03-1234567890abcdefghijklmnop",
		"repo at /home/alice/work/secret-repo and /data/private/weights.pt",
		"win path C:\\Users\\alice\\secrets\\env.txt and file:///Users/alice/notes.md",
		"contact alice@example.com or ssh ops@gpu-node-01",
		"internal ip 10.12.34.56 and 192.168.1.42 on box.internal",
		"custom secret custom_token_literal_xyz123 and forbidden HostBox99",
	}, "\n")

	clean, rep := ScrubText(raw, []string{"custom_token_literal_xyz123"}, []string{"HostBox99"})
	if rep.SecretsRedacted == 0 || rep.PathsScrubbed == 0 {
		t.Fatalf("expected both secrets and paths redacted, got %+v", rep)
	}
	if hits := ScanLeaks(clean, []string{"HostBox99"}); len(hits) > 0 {
		t.Fatalf("expected 0 residual leak hits, got %v in:\n%s", hits, clean)
	}
	for _, leaked := range []string{
		"arka_super_secret", "sk-ant-api03", "/home/alice", "/data/private",
		"C:\\Users\\alice", "alice@example.com", "ops@gpu-node-01",
		"10.12.34.56", "192.168.1.42", "box.internal", "custom_token_literal", "HostBox99",
	} {
		if strings.Contains(clean, leaked) {
			t.Fatalf("scrubbed output still contains %q:\n%s", leaked, clean)
		}
	}
}

func TestTagWhitelistAndChecklistExtraction(t *testing.T) {
	tags := []string{
		"public:true", "branch:internal-team", "tag:quest", "tag:recurring",
		"area:docs", "difficulty:easy", "owner:alice", "secret:foo",
	}
	filtered := FilterPublicTags(tags)
	got := strings.Join(filtered, ",")
	for _, want := range []string{"public:true", "tag:quest", "tag:recurring", "area:docs", "difficulty:easy"} {
		if !strings.Contains(got, want) {
			t.Fatalf("expected whitelisted tag %q in %v", want, filtered)
		}
	}
	for _, banned := range []string{"branch:internal-team", "owner:alice", "secret:foo"} {
		if strings.Contains(got, banned) {
			t.Fatalf("non-whitelisted tag %q leaked into %v", banned, filtered)
		}
	}

	body := "# Quest Title\n\nFix docs without leaking /home/bob/secrets\n- [ ] Update guide at /data/repo/README.md\n- [x] Verify tests\n"
	items := ExtractChecklist(body, nil, nil)
	if len(items) != 2 {
		t.Fatalf("expected 2 checklist items, got %v", items)
	}
	if strings.Contains(items[0], "/data/repo") {
		t.Fatalf("checklist item leaked abs path: %q", items[0])
	}
	summary := SanitizedSummary(body, 120, nil, nil)
	if strings.Contains(summary, "/home/bob") || strings.Contains(summary, "# Quest Title") {
		t.Fatalf("unexpected summary: %q", summary)
	}
}

func TestStoreLifecycleHashOnlyAndInstantRevoke(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), ".public-shares.sqlite3")
	st, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer st.Close()

	ctx := context.Background()
	link, rawTok, err := st.Create(ctx, CreateOptions{
		ProjectID:          "prj_demo",
		Label:              "External Roadmap",
		IncludeRoadmap:     true,
		IncludePublicUnits: true,
		// Default-off Quest mode
		QuestEnabled: false,
		CreatedBy:    "admin",
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if link.QuestEnabled {
		t.Fatalf("expected default-off QuestEnabled=false")
	}
	if !strings.HasPrefix(rawTok, "arks_") {
		t.Fatalf("unexpected token prefix: %q", rawTok)
	}

	// Verify raw token is NEVER stored in plaintext in SQLite.
	rawDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	defer rawDB.Close()
	var storedHash, storedHint string
	if err := rawDB.QueryRow(`SELECT token_hash, token_hint FROM public_shares WHERE id = ?`, link.ID).Scan(&storedHash, &storedHint); err != nil {
		t.Fatalf("query raw db: %v", err)
	}
	if storedHash == rawTok || strings.Contains(storedHash, rawTok) || strings.Contains(storedHint, rawTok) {
		t.Fatalf("raw token leaked in SQLite storage")
	}

	got, err := st.Lookup(ctx, rawTok, true)
	if err != nil {
		t.Fatalf("Lookup active: %v", err)
	}
	if got.ID != link.ID || got.AccessCount != 1 {
		t.Fatalf("unexpected lookup result: %+v", got)
	}

	list, err := st.ListByProject(ctx, "prj_demo")
	if err != nil || len(list) != 1 {
		t.Fatalf("ListByProject: %v, len=%d", err, len(list))
	}

	// Wrong project cannot revoke.
	if err := st.Revoke(ctx, "prj_other", link.ID); !errors.Is(err, ErrShareNotFound) {
		t.Fatalf("expected ErrShareNotFound on cross-project revoke, got %v", err)
	}
	// Immediate revocation.
	if err := st.Revoke(ctx, "prj_demo", link.ID); err != nil {
		t.Fatalf("Revoke: %v", err)
	}
	if _, err := st.Lookup(ctx, rawTok, false); !errors.Is(err, ErrShareRevoked) {
		t.Fatalf("expected ErrShareRevoked immediately after revoke, got %v", err)
	}

	// Expired share link.
	past := time.Now().UTC().Add(-2 * time.Minute).Format(time.RFC3339)
	_, expTok, err := st.Create(ctx, CreateOptions{
		ProjectID:      "prj_demo",
		IncludeRoadmap: true,
		ExpiresAt:      past,
	})
	if err != nil {
		t.Fatalf("Create expired: %v", err)
	}
	if _, err := st.Lookup(ctx, expTok, false); !errors.Is(err, ErrShareExpired) {
		t.Fatalf("expected ErrShareExpired, got %v", err)
	}
}

func TestUnitShareSchemaMigrationDefaultsAndRevoke(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), ".legacy-public-shares.sqlite3")
	// Seed a pre-T-0958 database missing the 5 new columns.
	rawDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	_, err = rawDB.Exec(`
		CREATE TABLE public_shares (
			id TEXT PRIMARY KEY,
			project_id TEXT NOT NULL,
			token_hash TEXT NOT NULL UNIQUE,
			token_hint TEXT NOT NULL DEFAULT '',
			label TEXT NOT NULL DEFAULT '',
			include_roadmap INTEGER NOT NULL DEFAULT 1,
			include_public_units INTEGER NOT NULL DEFAULT 1,
			quest_enabled INTEGER NOT NULL DEFAULT 0,
			expires_at TEXT NOT NULL DEFAULT '',
			revoked_at TEXT NOT NULL DEFAULT '',
			created_by TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL,
			last_accessed_at TEXT NOT NULL DEFAULT '',
			access_count INTEGER NOT NULL DEFAULT 0
		);
		INSERT INTO public_shares(id, project_id, token_hash, token_hint, label, created_at)
		VALUES('psh_legacy01', 'prj_demo', 'deadbeef', 'arks_leg…0001', 'Legacy roadmap', '2026-12-01T00:00:00Z');
	`)
	if err != nil {
		t.Fatalf("seed legacy table: %v", err)
	}
	_ = rawDB.Close()

	// Open twice to confirm migrations are idempotent.
	st, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open (1st migration): %v", err)
	}
	_ = st.Close()
	st, err = Open(dbPath)
	if err != nil {
		t.Fatalf("Open (2nd idempotent): %v", err)
	}
	defer st.Close()

	ctx := context.Background()
	list, err := st.ListByProject(ctx, "prj_demo")
	if err != nil || len(list) != 1 {
		t.Fatalf("ListByProject after migration: err=%v len=%d", err, len(list))
	}
	leg := list[0]
	if leg.Scope != ScopeProject || leg.UnitUID != "" || !leg.IncludeAttachments || leg.IncludeComments || !leg.ScrubSensitive {
		t.Fatalf("unexpected migrated legacy defaults: %+v", leg)
	}

	// Unit share must require unit_uid.
	if _, _, err := st.Create(ctx, CreateOptions{ProjectID: "prj_demo", Scope: ScopeUnit}); err == nil {
		t.Fatalf("expected error when Scope=unit without UnitUID")
	}

	// Unit share D-0798 Option A defaults.
	uLink, uTok, err := st.Create(ctx, CreateOptions{
		ProjectID: "prj_demo",
		Scope:     ScopeUnit,
		UnitUID:   "T-0958",
		CreatedBy: "owner",
	})
	if err != nil {
		t.Fatalf("Create unit share: %v", err)
	}
	if uLink.Scope != ScopeUnit || uLink.UnitUID != "T-0958" || !uLink.IncludeAttachments || uLink.IncludeComments || !uLink.ScrubSensitive {
		t.Fatalf("unexpected unit share defaults (D-0798 Option A): %+v", uLink)
	}
	if uLink.IncludeRoadmap || uLink.IncludePublicUnits || uLink.QuestEnabled {
		t.Fatalf("unit share should not enable project flags: %+v", uLink)
	}

	// Explicit overrides.
	uLink2, _, err := st.Create(ctx, CreateOptions{
		ProjectID:          "prj_demo",
		Scope:              ScopeUnit,
		UnitUID:            "T-0958",
		Label:              "Custom unit share",
		IncludeAttachments: BoolPtr(false),
		IncludeComments:    BoolPtr(true),
		ScrubSensitive:     BoolPtr(false),
	})
	if err != nil {
		t.Fatalf("Create unit share with overrides: %v", err)
	}
	if uLink2.IncludeAttachments || !uLink2.IncludeComments || uLink2.ScrubSensitive {
		t.Fatalf("overrides did not persist: %+v", uLink2)
	}

	// ListByProject returns project + unit shares; ListByUnit returns only unit shares for that UID.
	projList, err := st.ListByProject(ctx, "prj_demo")
	if err != nil || len(projList) != 3 {
		t.Fatalf("ListByProject expected 3 (1 project + 2 unit), got err=%v len=%d", err, len(projList))
	}
	unitList, err := st.ListByUnit(ctx, "prj_demo", "T-0958")
	if err != nil || len(unitList) != 2 {
		t.Fatalf("ListByUnit(T-0958) expected 2, got err=%v len=%d", err, len(unitList))
	}
	otherList, err := st.ListByUnit(ctx, "prj_demo", "T-9999")
	if err != nil || len(otherList) != 0 {
		t.Fatalf("ListByUnit(T-9999) expected 0, got err=%v len=%d", err, len(otherList))
	}

	// Cross-unit revoke and project-share revoke via RevokeForUnit must fail.
	if err := st.RevokeForUnit(ctx, "prj_demo", "T-9999", uLink.ID); !errors.Is(err, ErrShareNotFound) {
		t.Fatalf("cross-unit RevokeForUnit expected ErrShareNotFound, got %v", err)
	}
	if err := st.RevokeForUnit(ctx, "prj_demo", "T-0958", "psh_legacy01"); !errors.Is(err, ErrShareNotFound) {
		t.Fatalf("project share via RevokeForUnit expected ErrShareNotFound, got %v", err)
	}
	if err := st.RevokeForUnit(ctx, "prj_demo", "T-0958", uLink.ID); err != nil {
		t.Fatalf("RevokeForUnit: %v", err)
	}
	if _, err := st.Lookup(ctx, uTok, false); !errors.Is(err, ErrShareRevoked) {
		t.Fatalf("expected ErrShareRevoked after RevokeForUnit, got %v", err)
	}
}

func TestPublicShareUnitBodyMediaRewriteAndTagFilter(t *testing.T) {
	body := "See ![ok](/api/media/10/raw) and ![other](/api/media/20/raw?w=100) and [f](media:10) and [x](media:99)\n| Col | Path |\n| --- | --- |\n| A | /data/secret/model.pt |"
	allowed := map[int64]bool{10: true}

	rewritten := RewriteUnitBodyMediaURLs(body, "arks_demoToken1234", allowed, true)
	if !strings.Contains(rewritten, "![ok](/api/public/share/arks_demoToken1234/media/10)") {
		t.Fatalf("own media link not rewritten: %s", rewritten)
	}
	if !strings.Contains(rewritten, "[f](/api/public/share/arks_demoToken1234/media/10)") {
		t.Fatalf("own media:id link not rewritten: %s", rewritten)
	}
	if strings.Contains(rewritten, "/api/media/20/raw") || strings.Contains(rewritten, "media:99") {
		t.Fatalf("cross-unit media link leaked: %s", rewritten)
	}

	noAtt := RewriteUnitBodyMediaURLs(body, "arks_demoToken1234", allowed, false)
	if strings.Contains(noAtt, "/api/public/share/") || strings.Contains(noAtt, "/api/media/") {
		t.Fatalf("attachments-disabled body still references media: %s", noAtt)
	}

	clean, _ := ScrubText(rewritten, nil, nil)
	if strings.Contains(clean, "/data/secret/model.pt") || !strings.Contains(clean, "| [path] |") {
		t.Fatalf("markdown table path not scrubbed cleanly: %s", clean)
	}
	if hits := ScanLeaks(clean, nil); len(hits) > 0 {
		t.Fatalf("expected 0 ScanLeaks hits on rewritten+scrubbed body, got %v", hits)
	}

	tags := FilterUnitShareTags([]string{
		"area:vision", "benchmark", "owner:alice", "secret:xyz", "branch:internal",
		"marker:star", "bookmark:inbox", "type:task", "path:/home/alice/repo",
	}, true, nil, nil)
	joined := strings.Join(tags, ",")
	if !strings.Contains(joined, "area:vision") || !strings.Contains(joined, "benchmark") {
		t.Fatalf("expected safe tags retained: %v", tags)
	}
	for _, banned := range []string{"owner:alice", "secret:xyz", "branch:internal", "marker:star", "bookmark:inbox", "type:task", "/home/alice"} {
		if strings.Contains(joined, banned) {
			t.Fatalf("internal/sensitive tag %q leaked into %v", banned, tags)
		}
	}
}
