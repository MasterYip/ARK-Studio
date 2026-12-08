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
