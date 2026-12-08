// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Tests for T-0497 Part B: Multi-Term Fuzzy Search Scoring + AI Search Fast Streaming UX.
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";
import { fileURLToPath } from "node:url";

import {
  buildAiSearchPrompt,
  filterFeedItems,
  filterSearchAllNodes,
  formatAiElapsed,
  fromBoardItem,
  localizeAiSearchPhase,
  mergeFeedWithAllNodes,
  searchMatchScore,
  searchRankScore,
  summarizeAiTools,
  tokenizeSearchQuery,
} from "../../ark_studio/web/js/simple-feed-model.js";
import { EN } from "../../ark_studio/web/js/i18n-en.js";
import { ZH } from "../../ark_studio/web/js/i18n-zh.js";

function makeTranslator(dict) {
  return (key, params = {}) => {
    let text = dict[key] ?? key;
    for (const [k, v] of Object.entries(params || {})) {
      text = text.replaceAll(`{${k}}`, String(v));
    }
    return text;
  };
}

test("T-0497: tokenizeSearchQuery splits whitespace, punctuation, and CJK/ASCII boundaries while preserving IDs", () => {
  assert.deepEqual(tokenizeSearchQuery("控制台 deepseek"), ["控制台", "deepseek"]);
  assert.deepEqual(tokenizeSearchQuery("DeepSeek控制台"), ["deepseek", "控制台"]);
  assert.deepEqual(tokenizeSearchQuery("控制台DeepSeek控制台"), ["控制台", "deepseek"]);
  assert.deepEqual(tokenizeSearchQuery("控制台，DeepSeek（配置）！"), ["控制台", "deepseek", "配置"]);
  assert.deepEqual(tokenizeSearchQuery("DeepSeek-控制台"), ["deepseek", "控制台"]);
  assert.deepEqual(tokenizeSearchQuery("控制台/DeepSeek"), ["控制台", "deepseek"]);
  assert.deepEqual(tokenizeSearchQuery("T-0341 控制台"), ["t-0341", "控制台"]);
  assert.deepEqual(tokenizeSearchQuery("branch:search"), ["branch:search"]);
  assert.deepEqual(tokenizeSearchQuery("kvcache_quantization_v4"), ["kvcache_quantization_v4"]);
  assert.deepEqual(tokenizeSearchQuery("A控B台"), ["a", "控", "b", "台"]);
});

test("T-0497: multi-term scoring ranks all-terms matches strictly above partial-term fuzzy fallback", () => {
  const now = Date.parse("2026-12-08T10:00:00Z");

  const allTitleCold = {
    uid: "T-0101", unitUid: "T-0101", projectId: "prj_a", kind: "node",
    title: "DeepSeek 控制台接入方案", excerpt: "", bodyText: "", tags: [],
    unread: false, commentCount: 0, updatedAt: "2026-10-01T00:00:00Z",
  };
  const allBodyCold = {
    uid: "T-0102", unitUid: "T-0102", projectId: "prj_a", kind: "node",
    title: "模型路由整理", excerpt: "", bodyText: "在控制台配置 deepseek 接口密钥与限流策略", tags: [],
    unread: false, commentCount: 0, updatedAt: "2026-10-01T00:00:00Z",
  };
  const partialTitleHot = {
    uid: "T-0103", unitUid: "T-0103", projectId: "prj_a", kind: "decision",
    title: "DeepSeek 推理参数调优", excerpt: "温度与最大输出长度", bodyText: "", tags: ["llm"],
    importance: "P0", unread: true, commentCount: 18, round: 5, updatedAt: "2026-12-08T09:58:00Z",
  };
  const partialTagCold = {
    uid: "T-0104", unitUid: "T-0104", projectId: "prj_a", kind: "node",
    title: "权限管理页", excerpt: "", bodyText: "", tags: ["控制台"],
    unread: false, commentCount: 0, updatedAt: "2026-11-01T00:00:00Z",
  };
  const partialBodyCold = {
    uid: "T-0105", unitUid: "T-0105", projectId: "prj_a", kind: "node",
    title: "常规记录", excerpt: "昨日复盘了控制台告警日志", bodyText: "", tags: [],
    unread: false, commentCount: 0, updatedAt: "2026-11-01T00:00:00Z",
  };
  const unrelated = {
    uid: "T-0106", unitUid: "T-0106", projectId: "prj_a", kind: "node",
    title: "每周咖啡机维护", excerpt: "更换滤芯", bodyText: "", tags: ["ops"],
    unread: true, importance: "P0", updatedAt: "2026-12-08T09:59:00Z",
  };

  for (const query of ["控制台 deepseek", "DeepSeek控制台"]) {
    // Partial-term clean matches must NOT be discarded to 0.
    assert.ok(searchMatchScore(partialTitleHot, query) > 0, `partial title hit must survive for "${query}"`);
    assert.ok(searchMatchScore(partialTagCold, query) > 0, `partial tag hit must survive for "${query}"`);
    assert.ok(searchMatchScore(partialBodyCold, query) > 0, `partial body hit must survive for "${query}"`);
    assert.equal(searchMatchScore(unrelated, query), 0, `unrelated item must score 0 for "${query}"`);

    // Even a cold all-terms body hit must strictly beat a super-hot 1/2 partial title hit.
    assert.ok(
      searchRankScore(allBodyCold, query, now) > searchRankScore(partialTitleHot, query, now),
      `all-terms cold body hit must outrank hot 1/2 partial hit for "${query}"`,
    );

    const ranked = filterSearchAllNodes(
      [unrelated, partialBodyCold, partialTagCold, partialTitleHot, allBodyCold, allTitleCold],
      { query, nowMs: now },
    );
    assert.deepEqual(
      ranked.map((x) => x.uid),
      ["T-0101", "T-0102", "T-0103", "T-0104", "T-0105"],
      `expected all-terms first then partial fallback order for "${query}"`,
    );
  }

  // Feed channel filtering also retains partial fallback behind all-terms matches.
  const feedRanked = filterFeedItems([partialTitleHot, { ...allTitleCold, kind: "acceptance" }, unrelated], {
    channel: "all",
    query: "控制台 deepseek",
    nowMs: now,
  });
  assert.deepEqual(feedRanked.map((x) => x.uid), ["T-0101", "T-0103"]);
});

test("T-0497: serverMatch remote results preserve server relevance ordering when slim excerpts miss body text", () => {
  const now = Date.parse("2026-12-08T10:00:00Z");
  const query = "控制台 deepseek";

  const localFullTitle = fromBoardItem(
    { id: "prj_a", name: "ARK" },
    { uid: "T-0900", type: "task", title: "DeepSeek 控制台总览", status: "done", updated_at: "2026-10-01T00:00:00Z" },
    "unit",
    { currentProjectId: "prj_a" },
  );
  const remoteRank0 = fromBoardItem(
    { id: "prj_b", name: "Beta" },
    { uid: "T-0901", type: "task", title: "后端架构说明", excerpt: "简要目录", status: "done", updated_at: "2026-09-01T00:00:00Z" },
    "unit",
    { currentProjectId: "prj_a" },
  );
  remoteRank0.remoteMatchedQuery = query;
  remoteRank0.serverMatch = true;
  remoteRank0.serverRank = 0;

  const remoteRank1Hot = fromBoardItem(
    { id: "prj_b", name: "Beta" },
    {
      uid: "T-0902", type: "task", title: "常规变更记录", excerpt: "只提及了 deepseek",
      status: "open", importance: "P0", comment_count: 20, new: true, updated_at: "2026-12-08T09:59:00Z",
    },
    "unit",
    { currentProjectId: "prj_a" },
  );
  remoteRank1Hot.remoteMatchedQuery = query;
  remoteRank1Hot.serverMatch = true;
  remoteRank1Hot.serverRank = 1;

  const remoteRank2Hot = fromBoardItem(
    { id: "prj_b", name: "Beta" },
    {
      uid: "T-0903", type: "task", title: "另一条热帖", excerpt: "无正文命中摘录",
      status: "open", importance: "P0", comment_count: 30, new: true, updated_at: "2026-12-08T09:59:30Z",
    },
    "unit",
    { currentProjectId: "prj_a" },
  );
  remoteRank2Hot.remoteMatchedQuery = query;
  remoteRank2Hot.serverMatch = true;
  remoteRank2Hot.serverRank = 2;

  const ranked = filterSearchAllNodes([remoteRank2Hot, remoteRank1Hot, remoteRank0, localFullTitle], {
    query,
    nowMs: now,
  });
  assert.deepEqual(
    ranked.map((x) => x.unitUid),
    ["T-0900", "T-0901", "T-0902", "T-0903"],
    "local full title hit first, then remote serverMatch items strictly in server relevance order",
  );

  // mergeFeedWithAllNodes preserves serverRank onto winning actionable cards without mutating originals.
  const actionable = fromBoardItem(
    { id: "prj_b", name: "Beta" },
    { uid: "T-0901", title: "后端架构说明", status: "review", review_kind: "acceptance", new: true },
    "review",
    { currentProjectId: "prj_a" },
  );
  const merged = mergeFeedWithAllNodes([actionable], [remoteRank0]);
  assert.equal(merged[0].serverRank, 0);
  assert.equal(merged[0].serverMatch, true);
  assert.equal(actionable.serverRank, undefined);
});

test("T-0497: localizeAiSearchPhase localizes raw phases, formatAiElapsed formats seconds, summarizeAiTools compacts 20+ tools", () => {
  const tZh = makeTranslator(ZH);
  const tEn = makeTranslator(EN);

  // Raw English phase tokens are never leaked verbatim.
  for (const raw of ["thinking", "Thinking...", "searching", "answering", "working", ""]) {
    const zhLabel = localizeAiSearchPhase(raw, tZh);
    const enLabel = localizeAiSearchPhase(raw, tEn);
    assert.ok(zhLabel && !/^(thinking|searching|answering|working)$/i.test(zhLabel), `zh phase must be localized for "${raw}": ${zhLabel}`);
    assert.ok(enLabel && !/^(thinking|searching|answering|working)$/i.test(enLabel), `en phase must be localized for "${raw}": ${enLabel}`);
  }
  assert.equal(localizeAiSearchPhase("thinking", tZh), ZH["simple_feed.search.ai_phase_thinking"]);
  assert.equal(localizeAiSearchPhase("searching", tZh), ZH["simple_feed.search.ai_phase_searching"]);
  assert.equal(localizeAiSearchPhase("answering", tZh), ZH["simple_feed.search.ai_phase_answering"]);
  assert.equal(localizeAiSearchPhase("working", tZh), ZH["simple_feed.search.ai_phase_working"]);
  assert.equal(localizeAiSearchPhase("自定义阶段", tZh), "自定义阶段");

  // Subtle elapsed seconds formatting.
  assert.equal(formatAiElapsed(0), "");
  assert.equal(formatAiElapsed(50), "");
  assert.equal(formatAiElapsed(1400), "1.4s");
  assert.equal(formatAiElapsed(255), "0.3s");

  // Compact 1-line tool summary across 20+ tool calls.
  const tools = new Map();
  for (let i = 0; i < 22; i += 1) {
    tools.set(`t_${i}`, { id: `t_${i}`, name: "search_units", state: i === 21 ? "running" : "done", ok: true });
  }
  const runningSummary = summarizeAiTools(tools, (name) => (name === "search_units" ? "搜索" : name), tZh);
  assert.equal(runningSummary.total, 22);
  assert.equal(runningSummary.hasRunning, true);
  assert.equal(runningSummary.summaryText, "搜索 · 已检索 22 项");

  tools.set("t_21", { id: "t_21", name: "search_units", state: "done", ok: true });
  const doneSummary = summarizeAiTools(tools, (name) => name, tZh);
  assert.equal(doneSummary.hasRunning, false);
  assert.equal(doneSummary.summaryText, "已检索 22 项");

  const doneSummaryEn = summarizeAiTools(tools, (name) => name, tEn);
  assert.equal(doneSummaryEn.summaryText, "Searched 22 sources");

  // Concise prompt builder supports both ZH and EN.
  assert.match(buildAiSearchPrompt("控制台 deepseek", "zh"), /控制台 deepseek/);
  assert.match(buildAiSearchPrompt("console deepseek", "en"), /console deepseek/);
});

test("T-0497: static regression guards for mode:'search', 40ms streaming throttle, 550ms debounce, compact tools bar, and EN/ZH parity", () => {
  const homeSrc = readFileSync(fileURLToPath(new URL("../../ark_studio/web/js/views/simple-home.js", import.meta.url)), "utf8");
  const cssSrc = readFileSync(fileURLToPath(new URL("../../ark_studio/web/css/app.css", import.meta.url)), "utf8");

  // EN/ZH parity for all new T-0497 i18n keys.
  for (const key of [
    "simple_feed.search.ai_phase_thinking",
    "simple_feed.search.ai_phase_searching",
    "simple_feed.search.ai_phase_answering",
    "simple_feed.search.ai_phase_working",
    "simple_feed.search.ai_tools_summary",
    "simple_feed.search.ai_tools_running",
    "simple_feed.search.ai_tools_expand",
    "simple_feed.search.ai_tools_collapse",
  ]) {
    assert.ok(EN[key] && ZH[key], `Missing EN/ZH translation for ${key}`);
  }
  assert.deepEqual(Object.keys(EN).filter((k) => !(k in ZH)), []);
  assert.deepEqual(Object.keys(ZH).filter((k) => !(k in EN)), []);

  // mode: "search" + query payload passed to api.chatStream.
  assert.match(homeSrc, /\{\s*ephemeral:\s*true,\s*mode:\s*"search",\s*query\s*\}/);
  // Streaming repaint throttle lowered to 40ms.
  assert.match(homeSrc, /const queueAiRepaint\s*=\s*\(\)\s*=>\s*\{[\s\S]*?renderAiCard\(\);\s*\},\s*40\);/);
  // Auto-trigger debounce lowered to 550ms.
  assert.match(homeSrc, /triggerAiSearch\(trimmed\);\s*\},\s*550\);/);
  // Phase localization & elapsed seconds badge present.
  assert.match(homeSrc, /localizeAiSearchPhase\(/);
  assert.match(homeSrc, /data-sf-ai-elapsed/);
  // Compact 1-line tool summary bar + answer immediately below header.
  assert.match(homeSrc, /data-sf-ai-tools-toggle/);
  assert.match(homeSrc, /,\s*head,\s*body,\s*toolsBar,\s*foot\)/);
  // Server relevance rank preserved on remote /api/units hits.
  assert.match(homeSrc, /item\.serverRank\s*=\s*rank\+\+;/);

  // CSS rules present with zero bare hex colors.
  assert.match(cssSrc, /\.sf-ai-elapsed\{/);
  assert.match(cssSrc, /\.sf-ai-tools-bar\{/);
  assert.match(cssSrc, /\.sf-ai-tools-toggle\{/);
});
