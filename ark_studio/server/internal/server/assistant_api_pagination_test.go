// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"unicode/utf8"

	"arkstudio/go/internal/auth"
	"arkstudio/go/internal/chat"
	"arkstudio/go/internal/compat/pyjson"
)

func testAssistantBridgeForUser(t *testing.T, app *App, projectID, user string) chat.APIBridge {
	t.Helper()
	ctx := context.Background()
	pObj, err := (&reqCtx{app: app, ctx: ctx}).projectByID(projectID)
	if err != nil {
		t.Fatalf("open project %s: %v", projectID, err)
	}
	rc := &reqCtx{
		app:     app,
		ctx:     ctx,
		user:    user,
		session: &auth.Session{Username: user},
		r:       httptest.NewRequest("POST", "/api/chat/stream", nil),
	}
	return rc.assistantAPIBridge(ctx, pObj)
}

func seedLargeReviewScenario(t *testing.T, app *App, hdr map[string]string, groupCount int) (targetUID, targetRG string, allRGs []string) {
	t.Helper()
	baseBody := "# Findings\nInitial baseline summary.\n"
	diffAddition := strings.Repeat("Added verification log line with metrics and detailed context 0123456789.\n", 180) // ~13 KB diff per unit
	for i := 0; i < groupCount; i++ {
		var memUIDs []string
		for j := 0; j < 2; j++ {
			title := fmt.Sprintf("Group %02d Member %d", i, j)
			if i == 0 && j == 1 {
				title = "FM-5 Target Deliverable"
			}
			r := mustOK(t, gpuCall(t, app, "POST", "/api/units", map[string]any{
				"type":  "artifact",
				"title": title,
				"body":  fmt.Sprintf("%s\nMarker G%02d-M%d\n", baseBody, i, j),
			}, hdr), "seed unit")
			u := r.body["unit"].(map[string]any)["uid"].(string)
			memUIDs = append(memUIDs, u)
			if i == 0 && j == 1 {
				targetUID = u
			}
		}
		rgTitle := fmt.Sprintf("Review Pack %02d", i)
		if i == 0 {
			rgTitle = "FM-5 Acceptance Pack (Oldest)"
		}
		rg := mustOK(t, gpuCall(t, app, "POST", "/api/reviews", map[string]any{
			"title":       rgTitle,
			"summary":     fmt.Sprintf("Summary for pack %02d", i),
			"review_note": fmt.Sprintf("Check [Findings](%s#findings) for pack %02d.", memUIDs[0], i),
			"members":     memUIDs,
		}, hdr), "seed review group")
		rgID := rg.body["review"].(map[string]any)["id"].(string)
		allRGs = append(allRGs, rgID)
		if i == 0 {
			targetRG = rgID
		}
		// Edit member bodies after group creation so reviewDiff populates substantial diff.hunks
		// (reproducing real-world >120 KB GET /api/reviews payloads).
		for j, u := range memUIDs {
			mustOK(t, gpuCall(t, app, "PATCH", "/api/units/"+u, map[string]any{
				"body": fmt.Sprintf("%s\nMarker G%02d-M%d\n%s", baseBody, i, j, diffAddition),
			}, hdr), "expand member diff")
		}
		// Add a comment on the oldest group so comments_open is exercised.
		if i == 0 {
			mustOK(t, gpuCall(t, app, "POST", "/api/reviews/"+rgID+"/comments", map[string]any{
				"body": "Please double-check FM-5 metrics.",
			}, hdr), "seed review comment")
		}
	}
	return targetUID, targetRG, allRGs
}

func TestReviewListSlimFiltersAndBackwardCompat(t *testing.T) {
	t.Parallel()
	app, projectID := authDesktopApp(t)
	ownerHdr := hdrWithProject(sessionCookie(app, "owner"), projectID)

	// 8 groups * 2 units * ~9.5 KB diffs/excerpts -> full GET /api/reviews easily exceeds 120 KB.
	targetUID, targetRG, _ := seedLargeReviewScenario(t, app, ownerHdr, 8)

	// 1. Default GET /api/reviews (no new params): full legacy payload, backward compatible.
	full := mustOK(t, gpuCall(t, app, "GET", "/api/reviews", nil, ownerHdr), "full reviews")
	if len(full.raw) < 100*1024 {
		t.Fatalf("expected full GET /api/reviews > 100 KB to reproduce screenshot scenario, got %d bytes", len(full.raw))
	}
	if _, hasSlim := full.body["slim"]; hasSlim {
		t.Fatalf("legacy GET /api/reviews must not add slim field when unrequested")
	}
	fullGroups := full.body["reviews"].([]any)
	if len(fullGroups) != 8 {
		t.Fatalf("expected 8 review groups, got %d", len(fullGroups))
	}
	// Legacy payload includes diff, media, claim_checks, anchors, comments.
	firstFull := fullGroups[0].(map[string]any)
	if firstFull["claim_checks"] == nil || firstFull["anchors"] == nil || firstFull["comments"] == nil {
		t.Fatalf("legacy GET /api/reviews missing full fields: %v", firstFull)
	}
	firstFullMem := firstFull["members"].([]any)[0].(map[string]any)
	if firstFullMem["diff"] == nil || firstFullMem["media"] == nil {
		t.Fatalf("legacy GET /api/reviews member missing diff/media: %v", firstFullMem)
	}

	// 2. slim=1 and compact=1 alias: compact summary, no diff/media/claim_checks/comments body.
	for _, qp := range []string{"slim=1", "compact=1"} {
		slim := mustOK(t, gpuCall(t, app, "GET", "/api/reviews?"+qp, nil, ownerHdr), qp)
		if len(slim.raw) >= 16*1024 {
			t.Fatalf("expected GET /api/reviews?%s << 16 KB, got %d bytes", qp, len(slim.raw))
		}
		if slim.body["slim"] != true {
			t.Fatalf("%s expected slim=true, got %v", qp, slim.body["slim"])
		}
		groups := slim.body["reviews"].([]any)
		if len(groups) != 8 {
			t.Fatalf("%s expected 8 groups, got %d", qp, len(groups))
		}
		last := groups[len(groups)-1].(map[string]any)
		if last["id"] != targetRG {
			t.Fatalf("%s expected oldest group %s at end, got %v", qp, targetRG, last["id"])
		}
		if last["comments_open"] != float64(1) {
			t.Fatalf("%s expected comments_open=1 on %s, got %v", qp, targetRG, last["comments_open"])
		}
		if _, has := last["claim_checks"]; has {
			t.Fatalf("%s must omit claim_checks", qp)
		}
		if _, has := last["comments"]; has {
			t.Fatalf("%s must omit comments array", qp)
		}
		mems := last["members"].([]any)
		if len(mems) != 2 {
			t.Fatalf("%s expected 2 members, got %d", qp, len(mems))
		}
		if _, hasDiff := mems[0].(map[string]any)["diff"]; hasDiff {
			t.Fatalf("%s member must omit diff", qp)
		}
		if _, hasMedia := mems[0].(map[string]any)["media"]; hasMedia {
			t.Fatalf("%s member must omit media", qp)
		}
	}

	// 3. unit=<uid> filter (case-insensitive) & q= filter & limit/offset pagination.
	byUnit := mustOK(t, gpuCall(t, app, "GET", "/api/reviews?slim=1&unit="+strings.ToLower(targetUID), nil, ownerHdr), "unit filter")
	unitGroups := byUnit.body["reviews"].([]any)
	if len(unitGroups) != 1 || unitGroups[0].(map[string]any)["id"] != targetRG {
		t.Fatalf("unit=%s expected [%s], got %s", targetUID, targetRG, byUnit.raw)
	}

	byQ := mustOK(t, gpuCall(t, app, "GET", "/api/reviews?slim=1&q=FM-5", nil, ownerHdr), "q filter")
	qGroups := byQ.body["reviews"].([]any)
	if len(qGroups) != 1 || qGroups[0].(map[string]any)["id"] != targetRG {
		t.Fatalf("q=FM-5 expected [%s], got %s", targetRG, byQ.raw)
	}

	paged := mustOK(t, gpuCall(t, app, "GET", "/api/reviews?slim=1&limit=3&offset=2", nil, ownerHdr), "limit/offset")
	if paged.body["total"] != float64(8) || paged.body["offset"] != float64(2) || paged.body["has_more"] != true {
		t.Fatalf("paged metadata unexpected: %s", paged.raw)
	}
	if len(paged.body["reviews"].([]any)) != 3 {
		t.Fatalf("paged expected 3 reviews, got %d", len(paged.body["reviews"].([]any)))
	}
}

func TestAssistantScreenshotScenarioReviewListAndDefaultSlim(t *testing.T) {
	app, projectID := authDesktopApp(t)
	ownerHdr := hdrWithProject(sessionCookie(app, "owner"), projectID)
	targetUID, targetRG, _ := seedLargeReviewScenario(t, app, ownerHdr, 8)

	model, _ := scopeModel(t, []scriptedCall{
		{"list_reviews", map[string]any{}},
		{"list_reviews", map[string]any{"unit": targetUID}},
		{"ark_api_call", map[string]any{"method": "GET", "path": "/api/reviews"}},
		{"ark_api_call", map[string]any{"method": "GET", "path": "/api/reviews", "query": map[string]any{"slim": "0"}}},
	})
	scopeModelEnv(t, model.URL)
	tools := chatTools(t, app, ownerHdr)
	if len(tools) != 4 {
		t.Fatalf("expected 4 tool steps, got %d", len(tools))
	}

	// 1. list_reviews{} defaults to slim and returns all 8 groups including oldest targetRG in one call.
	r0 := toolResult(tools[0])
	if r0["ok"] != true || r0["truncated"] == true {
		t.Fatalf("list_reviews{} should fit without truncation: %v", r0)
	}
	revs0 := r0["data"].(map[string]any)["reviews"].([]any)
	if len(revs0) != 8 || revs0[len(revs0)-1].(map[string]any)["id"] != targetRG {
		t.Fatalf("list_reviews{} missing oldest target group %s: len=%d", targetRG, len(revs0))
	}

	// 2. list_reviews{unit: targetUID} directly locates targetRG.
	r1 := toolResult(tools[1])
	revs1 := r1["data"].(map[string]any)["reviews"].([]any)
	if len(revs1) != 1 || revs1[0].(map[string]any)["id"] != targetRG {
		t.Fatalf("list_reviews{unit} unexpected: %v", r1)
	}

	// 3. ark_api_call GET /api/reviews without slim defaults to slim=1 and fits in one call.
	r2 := toolResult(tools[2])
	if r2["ok"] != true || r2["truncated"] == true {
		t.Fatalf("ark_api_call GET /api/reviews should default to slim and not truncate: %v", r2)
	}
	if len(r2["data"].(map[string]any)["reviews"].([]any)) != 8 {
		t.Fatalf("ark_api_call GET /api/reviews expected 8 slim groups: %v", r2)
	}

	// 4. ark_api_call GET /api/reviews?slim=0 returns valid paginated JSON <= 64 KB with next_offset.
	r3 := toolResult(tools[3])
	if r3["ok"] != true || r3["truncated"] != true {
		t.Fatalf("ark_api_call GET /api/reviews?slim=0 expected truncated=true, got %v", r3)
	}
	if r3["data"] == nil || r3["next_offset"] == nil || r3["total_items"] != float64(8) {
		t.Fatalf("expected structured array pagination metadata, got %v", r3)
	}
	if rb := int(r3["returned_bytes"].(float64)); rb <= 0 || rb > maxAssistantAPIResponseBytes {
		t.Fatalf("returned_bytes=%d outside cap %d", rb, maxAssistantAPIResponseBytes)
	}
}

func TestAssistantPaginationLosslessArrayAndUnicodeText(t *testing.T) {
	app, projectID := authDesktopApp(t)
	ctx := context.Background()
	ownerHdr := hdrWithProject(sessionCookie(app, "owner"), projectID)

	// Part A: Lossless array pagination over GET /api/reviews?slim=0 (>120 KB, 8 groups).
	_, _, _ = seedLargeReviewScenario(t, app, ownerHdr, 8)
	fullHTTP := mustOK(t, gpuCall(t, app, "GET", "/api/reviews", nil, ownerHdr), "full reviews")
	origGroups := fullHTTP.body["reviews"].([]any)

	bridge := testAssistantBridgeForUser(t, app, projectID, "owner")

	var collected []any
	offset := 0
	fp := ""
	pages := 0
	for {
		res, _, err := bridge.CallAPI(ctx, chat.APICallReq{
			Method:             "GET",
			Path:               "/api/reviews",
			Query:              map[string]string{"slim": "0"},
			PageOffset:         offset,
			ContentFingerprint: fp,
		})
		if err != nil {
			t.Fatalf("array page offset=%d err: %v", offset, err)
		}
		if !pyjson.Truthy(res.Value("ok")) {
			t.Fatalf("array page offset=%d not ok: %s", offset, pyjson.Dumps(res))
		}
		raw := pyjson.Dumps(res)
		if !json.Valid(raw) {
			t.Fatalf("page %d is not valid JSON", pages)
		}
		if len(raw) > maxAssistantAPIResponseBytes {
			t.Fatalf("page %d serialized len %d exceeds cap %d", pages, len(raw), maxAssistantAPIResponseBytes)
		}
		if pyjson.Truthy(res.Value("data_changed")) {
			t.Fatalf("unexpected data_changed on static dataset")
		}
		if fp == "" {
			fp = pyjson.Str(res.Value("content_fingerprint"))
			if fp == "" {
				t.Fatalf("missing content_fingerprint on page 0")
			}
		}
		dataObj := res.Value("data").(*pyjson.Object)
		chunk := dataObj.Value("reviews").([]any)
		collected = append(collected, chunk...)
		pages++
		if !pyjson.Truthy(res.Value("has_more")) {
			break
		}
		nextOff, ok := res.Value("next_offset").(int64)
		if !ok || int(nextOff) <= offset {
			t.Fatalf("page %d invalid next_offset=%v (prev=%d)", pages, res.Value("next_offset"), offset)
		}
		offset = int(nextOff)
		if pages > 20 {
			t.Fatalf("too many pages (%d)", pages)
		}
	}
	if pages < 2 {
		t.Fatalf("expected multi-page array pagination, got %d page(s)", pages)
	}
	if len(collected) != len(origGroups) {
		t.Fatalf("collected %d groups, want %d", len(collected), len(origGroups))
	}
	stripCheckedAt := func(v any) {
		if m, ok := v.(map[string]any); ok {
			if cc, ok := m["claim_checks"].(map[string]any); ok {
				delete(cc, "checked_at")
			}
		}
	}
	for i := range origGroups {
		wantJSON, _ := json.Marshal(origGroups[i])
		gotJSON := pyjson.Dumps(collected[i])
		var wv, gv any
		_ = json.Unmarshal(wantJSON, &wv)
		_ = json.Unmarshal(gotJSON, &gv)
		stripCheckedAt(wv)
		stripCheckedAt(gv)
		wb, _ := json.Marshal(wv)
		gb, _ := json.Marshal(gv)
		if string(wb) != string(gb) {
			t.Fatalf("group[%d] mismatch after pagination reconstruction", i)
		}
	}

	// Part B: Lossless UTF-8 text_field pagination with Chinese & Emoji (>100 KB workspace file).
	var sb strings.Builder
	for i := 0; i < 1600; i++ {
		fmt.Fprintf(&sb, "第%04d行：中文内容与表情🚀🧪🎉🤖 \"quotes\" \\slash\\ end.\n", i)
	}
	origText := sb.String()
	if len(origText) < 100*1024 {
		t.Fatalf("test fixture too small: %d", len(origText))
	}
	mustOK(t, gpuCall(t, app, "POST", "/api/workspace/create", map[string]any{
		"path": "unicode_big.md", "kind": "file", "content": origText,
	}, ownerHdr), "create unicode_big.md")

	var rebuilt strings.Builder
	offset = 0
	fp = ""
	pages = 0
	for {
		res, _, err := bridge.CallAPI(ctx, chat.APICallReq{
			Method:             "GET",
			Path:               "/api/workspace/file",
			Query:              map[string]string{"path": "unicode_big.md"},
			PageOffset:         offset,
			ContentFingerprint: fp,
		})
		if err != nil {
			t.Fatalf("text page offset=%d err: %v", offset, err)
		}
		raw := pyjson.Dumps(res)
		if !json.Valid(raw) || !utf8.Valid(raw) {
			t.Fatalf("text page %d invalid JSON/UTF-8", pages)
		}
		if len(raw) > maxAssistantAPIResponseBytes {
			t.Fatalf("text page %d serialized len %d exceeds cap %d", pages, len(raw), maxAssistantAPIResponseBytes)
		}
		if fp == "" {
			fp = pyjson.Str(res.Value("content_fingerprint"))
		}
		dataObj := res.Value("data").(*pyjson.Object)
		chunk := pyjson.Str(dataObj.Value("content"))
		if !utf8.ValidString(chunk) {
			t.Fatalf("text chunk %d has broken UTF-8", pages)
		}
		rebuilt.WriteString(chunk)
		pages++
		if !pyjson.Truthy(res.Value("has_more")) {
			break
		}
		nextOff, ok := res.Value("next_offset").(int64)
		if !ok || int(nextOff) <= offset {
			t.Fatalf("text page %d invalid next_offset=%v", pages, res.Value("next_offset"))
		}
		offset = int(nextOff)
		if pages > 20 {
			t.Fatalf("too many text pages")
		}
	}
	if pages < 2 {
		t.Fatalf("expected >=2 pages for unicode_big.md, got %d", pages)
	}
	if rebuilt.String() != origText {
		t.Fatalf("rebuilt unicode text mismatch: got len=%d want len=%d", rebuilt.Len(), len(origText))
	}
}

func TestAssistantPaginationFingerprintDriftAnd2MBOverflow(t *testing.T) {
	t.Parallel()

	// 1. Fingerprint drift detection when data changes between page 0 and page 1.
	makeRec := func(body string) *assistantResponseRecorder {
		rec := newAssistantResponseRecorder()
		rec.Header().Set("Content-Type", "application/json")
		_, _ = rec.Write([]byte(body))
		return rec
	}
	doc1 := fmt.Sprintf(`{"ok":true,"content":%q}`, strings.Repeat("alpha-line-0123456789\n", 4000))
	doc2 := fmt.Sprintf(`{"ok":true,"content":%q}`, strings.Repeat("BETA--line-0123456789\n", 4000))
	_, p0, _, _ := formatAssistantAPIResponseWithPagination(makeRec(doc1), nil, assistantPaginationReq{Continuable: true})
	fp0 := pyjson.Str(p0.Value("content_fingerprint"))
	nextOff := int(p0.Value("next_offset").(int64))
	_, p1, _, _ := formatAssistantAPIResponseWithPagination(makeRec(doc2), nil, assistantPaginationReq{
		Offset:              nextOff,
		ExpectedFingerprint: fp0,
		Continuable:         true,
	})
	if !pyjson.Truthy(p1.Value("data_changed")) || pyjson.Str(p1.Value("data_changed_warning")) == "" {
		t.Fatalf("expected data_changed=true with warning on fingerprint mismatch, got %s", pyjson.Dumps(p1))
	}

	// 2. > 2 MB capture overflow: total_bytes_unknown=true, total_bytes MUST NOT be set, valid JSON <= 64 KB.
	overRec := newAssistantResponseRecorder()
	overRec.Header().Set("Content-Type", "application/json")
	chunk := []byte(strings.Repeat("OVERFLOW-PAYLOAD-DATA-1234567890\n", 1024))
	for total := 0; total < maxAssistantRecorderBytes+200*1024; total += len(chunk) {
		_, _ = overRec.Write(chunk)
	}
	if !overRec.overflow {
		t.Fatalf("expected recorder overflow=true")
	}
	_, overOut, _, _ := formatAssistantAPIResponseWithPagination(overRec, nil, assistantPaginationReq{Continuable: true})
	raw := pyjson.Dumps(overOut)
	if !json.Valid(raw) {
		t.Fatalf("overflow output must be valid JSON")
	}
	if len(raw) > maxAssistantAPIResponseBytes {
		t.Fatalf("overflow output len %d exceeds cap %d", len(raw), maxAssistantAPIResponseBytes)
	}
	if !pyjson.Truthy(overOut.Value("total_bytes_unknown")) {
		t.Fatalf("expected total_bytes_unknown=true on >2MB overflow: %s", raw)
	}
	if _, hasTotal := overOut.Get("total_bytes"); hasTotal {
		t.Fatalf("total_bytes must not be reported as exact total when recorder overflowed")
	}
	if cb, _ := overOut.Value("captured_bytes").(int64); cb != maxAssistantRecorderBytes {
		t.Fatalf("captured_bytes=%d, want %d", cb, maxAssistantRecorderBytes)
	}
}

func TestAssistantPaginationSecurityRedactionRBACAndWriteGuard(t *testing.T) {
	app, projectID := authDesktopApp(t)
	ctx := context.Background()
	ownerHdr := hdrWithProject(sessionCookie(app, "owner"), projectID)

	// 1. Secret spanning the ~64 KB pagination boundary MUST still be redacted across all pages.
	boundarySecret := "sk-proj-BOUNDARYSECRET1234567890abcdefghij"
	prefix := strings.Repeat("A", 64*1024-760) + "\nOPENAI_API_KEY="
	suffix := "\n" + strings.Repeat("B", 50*1024)
	secretDoc := prefix + boundarySecret + suffix
	mustOK(t, gpuCall(t, app, "POST", "/api/workspace/create", map[string]any{
		"path": "boundary_secret.txt", "kind": "file", "content": secretDoc,
	}, ownerHdr), "create boundary_secret.txt")

	ownerBridge := testAssistantBridgeForUser(t, app, projectID, "owner")

	offset := 0
	seenPages := 0
	for {
		res, _, err := ownerBridge.CallAPI(ctx, chat.APICallReq{
			Method:     "GET",
			Path:       "/api/workspace/file",
			Query:      map[string]string{"path": "boundary_secret.txt"},
			PageOffset: offset,
		})
		if err != nil {
			t.Fatalf("boundary secret page %d err: %v", seenPages, err)
		}
		raw := string(pyjson.Dumps(res))
		if strings.Contains(raw, boundarySecret) || strings.Contains(raw, "BOUNDARYSECRET") {
			t.Fatalf("secret leaked on page %d!", seenPages)
		}
		if rs, _ := res.Value("redacted_secrets").(int64); rs < 1 {
			t.Fatalf("expected redacted_secrets >= 1 on page %d, got %v", seenPages, res.Value("redacted_secrets"))
		}
		seenPages++
		if !pyjson.Truthy(res.Value("has_more")) {
			break
		}
		offset = int(res.Value("next_offset").(int64))
	}
	if seenPages < 2 {
		t.Fatalf("expected >=2 pages for boundary_secret.txt, got %d", seenPages)
	}

	// 2. Unauthorized user calling continuation MUST be rejected (no cached bypass).
	createTestUser(t, app, "revoked_reader", "member")
	grantUserCaps(t, app, projectID, "revoked_reader", "read", nil)
	revBridge := testAssistantBridgeForUser(t, app, projectID, "revoked_reader")

	p0, _, err := revBridge.CallAPI(ctx, chat.APICallReq{
		Method: "GET", Path: "/api/workspace/file", Query: map[string]string{"path": "boundary_secret.txt"},
	})
	if err != nil || !pyjson.Truthy(p0.Value("ok")) || !pyjson.Truthy(p0.Value("has_more")) {
		t.Fatalf("expected authorized page 0 to succeed with has_more: res=%v err=%v", p0, err)
	}
	nextOff := int(p0.Value("next_offset").(int64))

	// Revoke project access before page 1.
	if _, err := app.Org.RevokeProject(ctx, "owner", projectID, pyjson.NewObject("username", "revoked_reader")); err != nil {
		t.Fatalf("revoke grant: %v", err)
	}
	p1, _, err := revBridge.CallAPI(ctx, chat.APICallReq{
		Method: "GET", Path: "/api/workspace/file", Query: map[string]string{"path": "boundary_secret.txt"},
		PageOffset: nextOff,
	})
	if err == nil && pyjson.Truthy(p1.Value("ok")) {
		t.Fatalf("revoked user MUST NOT read continuation page: res=%v", p1)
	}

	countUnits := func() int {
		r := mustOK(t, gpuCall(t, app, "GET", "/api/units?slim=1", nil, ownerHdr), "count units")
		if arr, ok := r.body["units"].([]any); ok {
			return len(arr)
		}
		if arr, ok := r.body["items"].([]any); ok {
			return len(arr)
		}
		t.Fatalf("unexpected /api/units payload: %s", r.raw)
		return 0
	}

	// 3. Write requests MUST NOT be paginated/re-executed.
	beforeCount := countUnits()

	// 3a. Passing page_offset > 0 on POST is rejected BEFORE execution.
	wReject, didWrite, err := ownerBridge.CallAPI(ctx, chat.APICallReq{
		Method:     "POST",
		Path:       "/api/units",
		Body:       pyjson.NewObject("type", "note", "title", "Must Not Execute"),
		PageOffset: 1,
	})
	if err != nil || didWrite || pyjson.Truthy(wReject.Value("ok")) || pyjson.Str(wReject.Value("code")) != "PAGINATION_READ_ONLY" {
		t.Fatalf("expected PAGINATION_READ_ONLY rejection without write, got res=%v didWrite=%v err=%v", wReject, didWrite, err)
	}
	if got := countUnits(); got != beforeCount {
		t.Fatalf("rejected paginated write executed unexpectedly! before=%d after=%d", beforeCount, got)
	}

	// 3b. Oversized write response (>64 KB) executes once, returns valid JSON <= 64 KB with continuable=false and NO next_offset.
	hugeBody := strings.Repeat("Write response body line 0123456789.\n", 2400) // ~88 KB
	wBig, didWrite, err := ownerBridge.CallAPI(ctx, chat.APICallReq{
		Method: "POST",
		Path:   "/api/units",
		Body:   pyjson.NewObject("type", "note", "title", "Huge Write Unit", "body", hugeBody),
	})
	if err != nil || !didWrite || !pyjson.Truthy(wBig.Value("ok")) {
		t.Fatalf("oversized write failed: res=%v didWrite=%v err=%v", wBig, didWrite, err)
	}
	wRaw := pyjson.Dumps(wBig)
	if !json.Valid(wRaw) || len(wRaw) > maxAssistantAPIResponseBytes {
		t.Fatalf("oversized write response invalid or > cap: valid=%v len=%d", json.Valid(wRaw), len(wRaw))
	}
	if !pyjson.Truthy(wBig.Value("truncated")) || pyjson.Truthy(wBig.Value("continuable")) {
		t.Fatalf("oversized write expected truncated=true, continuable=false: %s", wRaw)
	}
	if _, hasNext := wBig.Get("next_offset"); hasNext {
		t.Fatalf("oversized write MUST NOT advertise next_offset: %s", wRaw)
	}
	if got := countUnits(); got != beforeCount+1 {
		t.Fatalf("expected exactly 1 unit created, before=%d after=%d", beforeCount, got)
	}
}
