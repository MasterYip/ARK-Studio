// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"arkstudio/go/internal/compat/pyjson"
)

func writeTokenBucketSession(t *testing.T, root, id string, meta map[string]any, rows []map[string]any) {
	t.Helper()
	dir := filepath.Join(root, id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	meta["id"] = id
	mb, err := json.Marshal(meta)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "meta.json"), mb, 0o644); err != nil {
		t.Fatal(err)
	}
	var out []byte
	for _, r := range rows {
		b, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, b...)
		out = append(out, '\n')
	}
	if err := os.WriteFile(filepath.Join(dir, "stdout.jsonl"), out, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestTokenBucketsAgySubagentExactComponentsAndProviderSwitch(t *testing.T) {
	root := t.TempDir()
	base := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)

	// Session switched mid-run from antigravity to claude (platform="claude" now),
	// yet its stdout.jsonl still contains ark_agy_subagent lines AND main agy result lines.
	writeTokenBucketSession(t, root, "s_agyswitch1", map[string]any{
		"title":            "Switched Session",
		"platform":         "claude",
		"status":           "stopped",
		"created_at":       base.Format(time.RFC3339),
		"last_activity_at": base.Add(6 * time.Minute).Format(time.RFC3339),
	}, []map[string]any{
		// Bucket 0 (+10s): Main Antigravity turn result (separate parent conversation).
		{"t": base.Add(10 * time.Second).Format(time.RFC3339), "line": `{"event":"result","result":{"conversation_id":"parent-conv-1","usage":{"input_tokens":500,"output_tokens":100,"cache_read_tokens":2000,"total_tokens":2600}}}`},
		// Bucket 1 (+1m10s): Subagent live snapshot #1 with exact input/output/cache_read/total.
		{"t": base.Add(70 * time.Second).Format(time.RFC3339), "line": `{"event":"ark_agy_subagent","call_id":"agy-parent-1","conversation_id":"child-conv-1","status":"running","input_tokens":1000,"output_tokens":250,"cache_read_tokens":40000,"total_tokens":41250,"live":true}`},
		// Bucket 1 (+1m20s): Duplicate unchanged snapshot -> must NOT double-count or fall through to byte estimate.
		{"t": base.Add(80 * time.Second).Format(time.RFC3339), "line": `{"event":"ark_agy_subagent","call_id":"agy-parent-1","conversation_id":"child-conv-1","status":"running","input_tokens":1000,"output_tokens":250,"cache_read_tokens":40000,"total_tokens":41250,"live":true}`},
		// Bucket 2 (+2m10s): Subagent snapshot #2 grows cumulatively -> delta only (in=400, out=150, cache=20000, total=20550).
		{"t": base.Add(130 * time.Second).Format(time.RFC3339), "line": `{"event":"ark_agy_subagent","call_id":"agy-parent-1","conversation_id":"child-conv-1","status":"completed","input_tokens":1400,"output_tokens":400,"cache_read_tokens":60000,"total_tokens":61800}`},
		// Bucket 3 (+3m10s): Legacy total_tokens-only ark_agy_subagent for a second child -> 3:1 fallback.
		{"t": base.Add(190 * time.Second).Format(time.RFC3339), "line": `{"event":"ark_agy_subagent","conversation_id":"child-conv-2","status":"completed","total_tokens":400}`},
		// Bucket 4 (+4m10s): Second main Antigravity turn result (cumulative 3600 -> delta 1000, no double-count with child).
		{"t": base.Add(250 * time.Second).Format(time.RFC3339), "line": `{"event":"result","result":{"conversation_id":"parent-conv-1","usage":{"input_tokens":700,"output_tokens":300,"cache_read_tokens":2600,"total_tokens":3600}}}`},
	})

	mgr, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	buckets := mgr.SessionTokenBuckets("s_agyswitch1", base, time.Minute, 6)
	if len(buckets) != 6 {
		t.Fatalf("got %d buckets, want 6", len(buckets))
	}
	if buckets[0].Total != 2600 || buckets[0].Input != 500 || buckets[0].Output != 100 || buckets[0].CacheRead != 2000 {
		t.Fatalf("bucket[0] main agy result = %+v", buckets[0])
	}
	if buckets[1].Total != 41250 || buckets[1].Input != 1000 || buckets[1].Output != 250 || buckets[1].CacheRead != 40000 || buckets[1].Events != 1 {
		t.Fatalf("bucket[1] subagent snapshot #1 (deduped) = %+v", buckets[1])
	}
	if buckets[2].Total != 20550 || buckets[2].Input != 400 || buckets[2].Output != 150 || buckets[2].CacheRead != 20000 {
		t.Fatalf("bucket[2] subagent delta #2 = %+v", buckets[2])
	}
	if buckets[3].Total != 400 || buckets[3].Input != 300 || buckets[3].Output != 100 || buckets[3].CacheRead != 0 {
		t.Fatalf("bucket[3] legacy total-only fallback = %+v", buckets[3])
	}
	if buckets[4].Total != 1000 || buckets[4].Input != 200 || buckets[4].Output != 200 || buckets[4].CacheRead != 600 {
		t.Fatalf("bucket[4] main agy turn #2 delta = %+v", buckets[4])
	}
}

func TestTokenBucketsClaudeCacheTokensAndStreamingDedup(t *testing.T) {
	root := t.TempDir()
	base := time.Date(2026, 12, 6, 11, 0, 0, 0, time.UTC)

	writeTokenBucketSession(t, root, "s_claudecache1", map[string]any{
		"title":            "Claude Cache & Subagent Dedup",
		"platform":         "claude",
		"status":           "stopped",
		"created_at":       base.Format(time.RFC3339),
		"last_activity_at": base.Add(6 * time.Minute).Format(time.RFC3339),
	}, []map[string]any{
		// Bucket 0: Subagent starts and emits 3 streaming chunks sharing message.id="msg_sub_1"
		// with growing output_tokens (5 -> 45 -> 120) and identical cache_read/cache_creation.
		// Must count ONCE as max(3 + 500 + 40000 + 120 = 40623), NOT 3x!
		{"t": base.Add(5 * time.Second).Format(time.RFC3339), "line": `{"type":"system","subtype":"task_started","task_id":"tk_c1","tool_use_id":"toolu_sub1"}`},
		{"t": base.Add(10 * time.Second).Format(time.RFC3339), "line": `{"type":"assistant","parent_tool_use_id":"toolu_sub1","message":{"id":"msg_sub_1","content":[{"type":"thinking","thinking":"..."}],"usage":{"input_tokens":3,"cache_creation_input_tokens":500,"cache_read_input_tokens":40000,"output_tokens":5}}}`},
		{"t": base.Add(12 * time.Second).Format(time.RFC3339), "line": `{"type":"assistant","parent_tool_use_id":"toolu_sub1","message":{"id":"msg_sub_1","content":[{"type":"text","text":"Checking..."}],"usage":{"input_tokens":3,"cache_creation_input_tokens":500,"cache_read_input_tokens":40000,"output_tokens":45}}}`},
		{"t": base.Add(15 * time.Second).Format(time.RFC3339), "line": `{"type":"assistant","parent_tool_use_id":"toolu_sub1","message":{"id":"msg_sub_1","content":[{"type":"tool_use","id":"toolu_k1","name":"Read","input":{}}],"usage":{"input_tokens":3,"cache_creation_input_tokens":500,"cache_read_input_tokens":40000,"output_tokens":120}}}`},
		// Exact duplicate chunk -> zero added.
		{"t": base.Add(16 * time.Second).Format(time.RFC3339), "line": `{"type":"assistant","parent_tool_use_id":"toolu_sub1","message":{"id":"msg_sub_1","content":[{"type":"tool_use","id":"toolu_k1","name":"Read","input":{}}],"usage":{"input_tokens":3,"cache_creation_input_tokens":500,"cache_read_input_tokens":40000,"output_tokens":120}}}`},
		// Bucket 1: Second distinct message.id="msg_sub_2" adds 5 + 200 + 42000 + 80 = 42285 (cumulative 82908).
		{"t": base.Add(70 * time.Second).Format(time.RFC3339), "line": `{"type":"assistant","parent_tool_use_id":"toolu_sub1","message":{"id":"msg_sub_2","content":[{"type":"text","text":"Done."}],"usage":{"input_tokens":5,"cache_creation_input_tokens":200,"cache_read_input_tokens":42000,"output_tokens":80}}}`},
		// Subsequent task_notification & tool_use_result with total_tokens=82908 -> zero double-count!
		{"t": base.Add(75 * time.Second).Format(time.RFC3339), "line": `{"type":"system","subtype":"task_notification","task_id":"tk_c1","tool_use_id":"toolu_sub1","status":"completed","usage":{"total_tokens":82908,"tool_uses":1,"duration_ms":65000}}`},
		{"t": base.Add(76 * time.Second).Format(time.RFC3339), "line": `{"type":"user","tool_use_result":{"totalTokens":82908},"message":{"content":[{"type":"tool_result","tool_use_id":"toolu_sub1","content":"done"}]}}`},
		// Bucket 2: Subagent #2 only reports usage via task_notification (no child assistant chunks).
		{"t": base.Add(130 * time.Second).Format(time.RFC3339), "line": `{"type":"system","subtype":"task_notification","task_id":"tk_c2","tool_use_id":"toolu_sub2","status":"completed","usage":{"total_tokens":15000,"tool_uses":3,"duration_ms":12000}}`},
		// Bucket 3: Main Claude turn result with cache_read + cache_creation and no total_tokens.
		// Total must be 12 + 450 + 180000 + 5000 = 185462.
		{"t": base.Add(190 * time.Second).Format(time.RFC3339), "line": `{"type":"result","subtype":"success","result":"All done.","usage":{"input_tokens":12,"cache_creation_input_tokens":5000,"cache_read_input_tokens":180000,"output_tokens":450}}`},
		// Bucket 4: Codex turn.completed where cached_input_tokens is a subset of input_tokens -> must NOT double-count!
		{"t": base.Add(250 * time.Second).Format(time.RFC3339), "line": `{"type":"turn.completed","usage":{"input_tokens":1000,"cached_input_tokens":800,"output_tokens":50}}`},
	})

	mgr, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	buckets := mgr.SessionTokenBuckets("s_claudecache1", base, time.Minute, 6)
	if buckets[0].Total != 40623 || buckets[0].Input != 3 || buckets[0].Output != 120 || buckets[0].CacheRead != 40000 {
		t.Fatalf("bucket[0] deduped subagent msg_sub_1 = %+v, want total=40623 in=3 out=120 cache=40000", buckets[0])
	}
	if buckets[1].Total != 42285 || buckets[1].Input != 5 || buckets[1].Output != 80 || buckets[1].CacheRead != 42000 {
		t.Fatalf("bucket[1] subagent msg_sub_2 (no double-count with task_notification/tool_use_result) = %+v", buckets[1])
	}
	if buckets[2].Total != 15000 {
		t.Fatalf("bucket[2] task_notification-only subagent = %+v, want total=15000", buckets[2])
	}
	if buckets[3].Total != 185462 || buckets[3].Input != 12 || buckets[3].Output != 450 || buckets[3].CacheRead != 180000 {
		t.Fatalf("bucket[3] main Claude result with cache tokens = %+v, want total=185462", buckets[3])
	}
	if buckets[4].Total != 1050 || buckets[4].Input != 1000 || buckets[4].Output != 50 || buckets[4].CacheRead != 800 {
		t.Fatalf("bucket[4] Codex turn.completed must not double-count cached_input_tokens: %+v", buckets[4])
	}
}

func TestAddUsageObjCacheOnlyDoesNotFabricateSplit(t *testing.T) {
	c := &sessionTokenCache{}
	at := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	u := pyjson.NewObject("cache_read_input_tokens", int64(5000))
	if !c.addUsageObj(at, u) {
		t.Fatal("expected addUsageObj to accept cache-only usage")
	}
	if len(c.samples) != 1 || c.samples[0].total != 5000 || c.samples[0].cacheRead != 5000 || c.samples[0].in != 0 || c.samples[0].out != 0 {
		t.Fatalf("unexpected sample: %+v", c.samples)
	}
}

func TestTokenBucketsNo8MBTruncationDiskIndexAndIncrementalTail(t *testing.T) {
	root := t.TempDir()
	base := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	dir := filepath.Join(root, "s_biglog0001")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	meta := map[string]any{
		"id":               "s_biglog0001",
		"title":            "Large 10MB+ Session",
		"platform":         "claude",
		"status":           "stopped",
		"created_at":       base.Format(time.RFC3339),
		"last_activity_at": base.Add(48 * time.Hour).Format(time.RFC3339),
	}
	mb, _ := json.Marshal(meta)
	if err := os.WriteFile(filepath.Join(dir, "meta.json"), mb, 0o644); err != nil {
		t.Fatal(err)
	}

	// Build a >10MB stdout.jsonl with an early usage record at +1h (more than 10MB
	// before EOF) and a recent usage record at +47h, separated by ~10.2MB of plain
	// non-usage stdout lines. Old 8MB tail scan truncated the +1h event completely.
	logPath := filepath.Join(dir, "stdout.jsonl")
	fh, err := os.Create(logPath)
	if err != nil {
		t.Fatal(err)
	}
	earlyT := base.Add(1 * time.Hour).Format(time.RFC3339)
	midT := base.Add(24 * time.Hour).Format(time.RFC3339)
	lateT := base.Add(47 * time.Hour).Format(time.RFC3339)
	_, _ = fh.WriteString(`{"t":"` + earlyT + `","kind":"output","line":"{\"type\":\"result\",\"usage\":{\"input_tokens\":10000,\"output_tokens\":2000}}"}` + "\n")
	// Write ~10.2MB of plain filler lines (no usage keywords -> fast byte-prefilter path).
	fillerPayload := make([]byte, 900)
	for i := range fillerPayload {
		fillerPayload[i] = 'a' + byte(i%26)
	}
	fillerRow := `{"t":"` + midT + `","kind":"output","line":"` + string(fillerPayload) + `"}` + "\n"
	for written := 0; written < 10_200_000; written += len(fillerRow) {
		_, _ = fh.WriteString(fillerRow)
	}
	// Also write an input line (must be ignored) and a late reported usage event.
	_, _ = fh.WriteString(`{"t":"` + lateT + `","kind":"input","line":"user prompt ignored"}` + "\n")
	_, _ = fh.WriteString(`{"t":"` + lateT + `","kind":"output","line":"{\"type\":\"result\",\"usage\":{\"input_tokens\":5000,\"output_tokens\":1000}}"}` + "\n")
	_ = fh.Close()

	// 1. Cold scan via Manager #1 must capture BOTH early (+1h) and late (+47h) usage and write token_buckets.v1.json.
	mgr1, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	b1 := mgr1.SessionTokenBuckets("s_biglog0001", base, time.Hour, 48)
	if b1[1].Total != 12000 {
		t.Fatalf("early bucket[1] (>10MB before EOF) got %+v, want total=12000", b1[1])
	}
	if b1[24].Total <= 0 {
		t.Fatalf("mid bucket[24] byte-estimate fallback should be >0, got %+v", b1[24])
	}
	if b1[47].Total != 6000 {
		t.Fatalf("late bucket[47] got %+v, want total=6000", b1[47])
	}
	idxPath := filepath.Join(dir, tokenBucketIndexFile)
	if _, err := os.Stat(idxPath); err != nil {
		t.Fatalf("expected persisted disk index %s: %v", idxPath, err)
	}

	// 2. Fresh Manager #2 (simulating process restart) loads disk index and gets exact same buckets.
	mgr2, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	multi := mgr2.SessionTokenBucketsMultiWindow([]string{"s_biglog0001"}, []TokenWindowReq{
		{BucketStart: base, Span: time.Hour, Count: 48},
		{BucketStart: base.Add(42 * time.Hour), Span: time.Hour, Count: 6},
	})
	b2 := multi["s_biglog0001"][0]
	if b2[1].Total != 12000 || b2[47].Total != 6000 || b2[24].Total != b1[24].Total {
		t.Fatalf("disk-indexed reload mismatch: got [1]=%v [24]=%v [47]=%v, want 12000/%v/6000",
			b2[1].Total, b2[24].Total, b2[47].Total, b1[24].Total)
	}
	if multi["s_biglog0001"][1][5].Total != 6000 {
		t.Fatalf("6h multi-window projection mismatch: %+v", multi["s_biglog0001"][1])
	}

	// 3. Append incremental tail usage -> only delta added without double counting.
	fh, err = os.OpenFile(logPath, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = fh.WriteString(`{"t":"` + lateT + `","kind":"output","line":"{\"type\":\"result\",\"usage\":{\"input_tokens\":300,\"output_tokens\":200}}"}` + "\n")
	_ = fh.Close()
	b3 := mgr2.SessionTokenBuckets("s_biglog0001", base, time.Hour, 48)
	if b3[1].Total != 12000 || b3[47].Total != 6500 {
		t.Fatalf("incremental tail mismatch: [1]=%v [47]=%v, want 12000/6500", b3[1].Total, b3[47].Total)
	}
}

func TestTokenBucketsFastPrefilterMatchesFullParse(t *testing.T) {
	base := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	lines := []string{
		`{"t": "2026-12-12T10:05:00Z", "kind": "stdout", "line": "{\"type\":\"item.completed\",\"item\":{\"text\":\"code mentioning usage and tokens and stats\"}}"}`,
		`{"t": "2026-12-12T10:06:00Z", "kind": "stdout", "line": "{\"type\":\"assistant\",\"parent_tool_use_id\":null,\"message\":{\"id\":\"m1\",\"usage\":{\"input_tokens\":100,\"output_tokens\":50}}}"}`,
		`{"t": "2026-12-12T10:07:00Z", "kind": "stdout", "line": "{\"type\":\"user\",\"tool_use_result\":{\"stdout\":\"tokens in bash output\"}}"}`,
		`{"t": "2026-12-12T10:08:00Z", "kind": "stdout", "line": "{\"type\":\"user\",\"tool_use_result\":{\"totalTokens\":4200,\"task_id\":\"sub1\"}}"}`,
		`{"t": "2026-12-12T10:09:00Z", "kind": "stdout", "line": "{\"type\":\"result\",\"usage\":{\"input_tokens\":5000,\"output_tokens\":1000}}"}`,
		`{"t": "2026-12-12T10:15:00Z", "kind": "stdout", "line": "{\"type\":\"result\",\"stats\":{\"input_tokens\":700,\"output_tokens\":300}}"}`,
	}
	fast := &sessionTokenCache{}
	slow := &sessionTokenCache{}
	for _, raw := range lines {
		fast.ingestRawLine([]byte(raw), "claude")
		entry, ok := parseObject(raw)
		if !ok {
			t.Fatalf("parseObject failed: %s", raw)
		}
		at, _ := parseTokenTime(entry.Value("t"))
		slow.ingestLine(at, strOr(entry.Value("line")), strOr(entry.Value("kind")), "claude")
	}
	fb := projectTokenBuckets(fast.samples, base, 10*time.Minute, 2)
	sb := projectTokenBuckets(slow.samples, base, 10*time.Minute, 2)
	if fb[0].Total != sb[0].Total || fb[1].Total != sb[1].Total {
		t.Fatalf("fast vs slow bucket mismatch: fast=%+v slow=%+v", fb, sb)
	}
	if fb[0].Total != 10200 || fb[1].Total != 1000 {
		t.Fatalf("unexpected totals: [0]=%d [1]=%d, want 10200 and 1000", fb[0].Total, fb[1].Total)
	}
}

func TestProjectTokenBucketsByModelPreservesLegacyTotals(t *testing.T) {
	base := time.Date(2026, 12, 19, 9, 0, 0, 0, time.UTC)
	c := &sessionTokenCache{
		samples: []tokenSample{
			// Bucket 0: reported model-a usage plus byte-estimate fallback for model-b in
			// the same bucket. Legacy projection picks reported usage only (500), so the
			// per-model projection must drop model-b's estimate from this bucket too.
			{at: base.Add(10 * time.Second), model: "model-a", in: 400, out: 100, total: 500, events: 1, reported: true},
			{at: base.Add(20 * time.Second), model: "model-b", in: 750, out: 250, total: 1000, events: 1, reported: false},
			// Bucket 1: estimate-only samples from two models -> both are kept and split.
			{at: base.Add(70 * time.Second), model: "model-a", in: 75, out: 25, total: 100, events: 1, reported: false},
			{at: base.Add(80 * time.Second), model: "model-b", in: 150, out: 50, total: 200, events: 1, reported: false},
		},
	}
	legacy := projectTokenBuckets(c.samples, base, time.Minute, 2)
	if legacy[0].Total != 500 || legacy[1].Total != 300 {
		t.Fatalf("legacy projection = [%d, %d], want [500, 300]", legacy[0].Total, legacy[1].Total)
	}
	byModel := projectTokenBucketsByModel(c.samples, base, time.Minute, 2)
	mbA, mbB := byModel["model-a"], byModel["model-b"]
	if mbA == nil || mbA[0].Total != 500 || mbA[1].Total != 100 {
		t.Fatalf("model-a buckets = %+v, want bucket totals [500, 100]", mbA)
	}
	if mbB == nil || mbB[0].Total != 0 || mbB[1].Total != 200 {
		t.Fatalf("model-b buckets = %+v, want bucket totals [0, 200]", mbB)
	}
	for i := range legacy {
		var modelSum int64
		for _, buckets := range byModel {
			modelSum += buckets[i].Total
		}
		if modelSum != legacy[i].Total {
			t.Fatalf("bucket[%d] per-model sum = %d, legacy total = %d", i, modelSum, legacy[i].Total)
		}
	}
}

func TestTokenSamplesKeepModelAcrossSessionSwitch(t *testing.T) {
	base := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	c := &sessionTokenCache{}
	for i, model := range map[int]string{0: "model-a", 1: "model-b"} {
		inner, err := json.Marshal(map[string]any{
			"type":  "result",
			"model": model,
			"usage": map[string]any{"input_tokens": 100 + i*10, "output_tokens": 50 + i*10},
		})
		if err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(map[string]any{
			"t":    base.Add(time.Duration(i) * time.Minute).Format(time.RFC3339),
			"kind": "output",
			"line": string(inner),
		})
		if err != nil {
			t.Fatal(err)
		}
		c.ingestRawLine(raw, "claude")
	}
	byModel := projectTokenBucketsByModel(c.samples, base, time.Hour, 1)
	if byModel["model-a"][0].Total != 150 || byModel["model-b"][0].Total != 170 {
		t.Fatalf("model attribution mismatch: %+v", byModel)
	}
}

func TestTokenModelSanitizationCardinalityAndIndexVersionUpgrade(t *testing.T) {
	// 1. Control chars (including NUL delimiter) are stripped and length is capped at 128 runes.
	dirty := "  claude\x00-opus\n\t" + string(make([]byte, 0))
	if got := sanitizeTokenModel(dirty); got != "claude-opus" {
		t.Fatalf("sanitizeTokenModel(%q) = %q, want %q", dirty, got, "claude-opus")
	}
	longName := make([]byte, 200)
	for i := range longName {
		longName[i] = 'a'
	}
	if got := sanitizeTokenModel(string(longName)); len(got) != maxTokenModelLen {
		t.Fatalf("sanitizeTokenModel long len = %d, want %d", len(got), maxTokenModelLen)
	}

	// 2. Distinct models per session are capped at maxTokenModelsPerSession, overflow -> "other".
	base := time.Date(2026, 12, 19, 11, 0, 0, 0, time.UTC)
	c := &sessionTokenCache{}
	for i := 0; i < maxTokenModelsPerSession+8; i++ {
		name := "m-" + string(rune('A'+(i/26))) + string(rune('a'+(i%26)))
		inner, _ := json.Marshal(map[string]any{
			"type":  "result",
			"model": name + "\x00\n",
			"usage": map[string]any{"input_tokens": 10, "output_tokens": 5},
		})
		raw, _ := json.Marshal(map[string]any{
			"t":    base.Add(time.Duration(i) * time.Second).Format(time.RFC3339),
			"kind": "output",
			"line": string(inner),
		})
		c.ingestRawLine(raw, "claude")
	}
	byModel := projectTokenBucketsByModel(c.samples, base, time.Hour, 1)
	if len(byModel) != maxTokenModelsPerSession+1 {
		t.Fatalf("distinct model buckets = %d, want %d (%d + other)", len(byModel), maxTokenModelsPerSession+1, maxTokenModelsPerSession)
	}
	if byModel[tokenModelOverflow][0].Total != 8*15 {
		t.Fatalf("overflow bucket %q total = %d, want %d", tokenModelOverflow, byModel[tokenModelOverflow][0].Total, 8*15)
	}

	// 3. Stale v1 disk index (without model attribution) is discarded and re-indexed at v2.
	root := t.TempDir()
	writeTokenBucketSession(t, root, "s_v1upgrade", map[string]any{
		"title":            "Legacy v1 index",
		"platform":         "claude",
		"status":           "stopped",
		"created_at":       base.Format(time.RFC3339),
		"last_activity_at": base.Add(2 * time.Minute).Format(time.RFC3339),
	}, []map[string]any{
		{"t": base.Add(10 * time.Second).Format(time.RFC3339), "kind": "output", "line": `{"type":"result","model":"claude-opus-5-5","usage":{"input_tokens":300,"output_tokens":100}}`},
	})
	dir := filepath.Join(root, "s_v1upgrade")
	fi, err := os.Stat(filepath.Join(dir, "stdout.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	legacyIdx, _ := json.Marshal(tokenBucketDiskIndex{
		Version: 1,
		Off:     fi.Size(),
		Samples: []diskTokenSample{{T: base.Add(10 * time.Second).Unix(), M: "", I: 300, O: 100, N: 400, E: 1, R: true}},
	})
	if err := os.WriteFile(filepath.Join(dir, tokenBucketIndexFile), legacyIdx, 0o600); err != nil {
		t.Fatal(err)
	}
	mgr, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	multi := mgr.SessionTokenBucketsByModelMultiWindow([]string{"s_v1upgrade"}, []TokenWindowReq{{BucketStart: base, Span: time.Hour, Count: 1}})
	got := multi["s_v1upgrade"]
	if got["claude-opus-5-5"] == nil || got["claude-opus-5-5"][0][0].Total != 400 {
		t.Fatalf("expected v1 index re-scan to attribute claude-opus-5-5=400, got %+v", got)
	}
	rawIdx, err := os.ReadFile(filepath.Join(dir, tokenBucketIndexFile))
	if err != nil {
		t.Fatal(err)
	}
	var persisted tokenBucketDiskIndex
	if err := json.Unmarshal(rawIdx, &persisted); err != nil || persisted.Version != tokenBucketIndexVersion {
		t.Fatalf("expected persisted index version %d, got %d (err=%v)", tokenBucketIndexVersion, persisted.Version, err)
	}
}
