// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Unit tests for T-1186: pure data model & static wiring for the Session
// Fallback Chain floating visual modal editor.
// Run: node --test tests/js/fallback_chain_editor.test.mjs
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import test from "node:test";

import {
  FALLBACK_ACCESS_MODES,
  FALLBACK_CHAIN_MAX_ITEMS,
  FALLBACK_CHAIN_MAX_RUNES,
  FALLBACK_DEFAULT_PLATFORMS,
  FALLBACK_EFFORTS,
  emptyFallbackEntry,
  extractAccountChoices,
  extractPlatformChoices,
  formatFallbackChainJson,
  moveFallbackEntry,
  parseEditableFallbackChain,
  removeFallbackEntry,
  runeCount,
  serializeFallbackChain,
  summarizeFallbackEntry,
  validateFallbackChainEntries,
} from "../../ark_studio/web/js/fallback-chain-editor-model.js";

test("T-1186: constants match backend invariants", () => {
  assert.equal(FALLBACK_CHAIN_MAX_ITEMS, 16);
  assert.equal(FALLBACK_CHAIN_MAX_RUNES, 4096);
  assert.deepEqual(FALLBACK_ACCESS_MODES, ["", "read_only", "plan", "ask", "accept_edits", "full_access"]);
  assert.deepEqual(FALLBACK_EFFORTS, ["", "low", "medium", "high", "xhigh"]);
  assert.ok(!FALLBACK_DEFAULT_PLATFORMS.includes("shell"));
});

test("T-1186: parseEditableFallbackChain parses valid, empty, invalid JSON, non-array, and bad items", () => {
  assert.deepEqual(parseEditableFallbackChain(""), {
    entries: [], error: null, errorKey: "", errorParams: {}, errorIndex: -1,
  });
  assert.deepEqual(parseEditableFallbackChain(null), {
    entries: [], error: null, errorKey: "", errorParams: {}, errorIndex: -1,
  });

  const valid = parseEditableFallbackChain(JSON.stringify([
    { platform: "Codex", model: " gpt-6.3-astra ", effort: "high", access_mode: "PLAN" },
    { platform: "my-custom-harness", effort: "turbo", model_account: "acct_1" },
  ]));
  assert.equal(valid.error, null);
  assert.deepEqual(valid.entries, [
    { platform: "codex", model: "gpt-6.3-astra", effort: "high", model_account: "", access_mode: "plan" },
    { platform: "my-custom-harness", model: "", effort: "turbo", model_account: "acct_1", access_mode: "" },
  ]);

  const badJson = parseEditableFallbackChain("[{broken");
  assert.equal(badJson.error, "invalid_json");
  assert.equal(badJson.errorKey, "plugins.fallback_chain.err.invalid_json");

  const notArray = parseEditableFallbackChain('{"platform":"codex"}');
  assert.equal(notArray.error, "not_array");
  assert.equal(notArray.errorKey, "plugins.fallback_chain.err.not_array");

  const badEntry = parseEditableFallbackChain('[{"platform":"codex"},"oops",null]');
  assert.equal(badEntry.error, "invalid_entry");
  assert.equal(badEntry.errorIndex, 1);
  assert.deepEqual(badEntry.errorParams, { index: 2 });
  assert.equal(badEntry.entries.length, 1);
  assert.equal(badEntry.entries[0].platform, "codex");
});

test("T-1186: serializeFallbackChain omits empty optional fields and round-trips compactly", () => {
  assert.equal(serializeFallbackChain([]), "[]");
  const entries = [
    { platform: "Codex", model: "gpt-6.3-astra", effort: "high", model_account: "", access_mode: "" },
    { platform: "claude", model: "", effort: "", model_account: "ma_work", access_mode: "PLAN" },
  ];
  const compact = serializeFallbackChain(entries);
  assert.equal(
    compact,
    '[{"platform":"codex","model":"gpt-6.3-astra","effort":"high"},{"platform":"claude","model_account":"ma_work","access_mode":"plan"}]',
  );
  const parsed = parseEditableFallbackChain(compact);
  assert.equal(parsed.error, null);
  assert.equal(serializeFallbackChain(parsed.entries), compact);
  assert.ok(formatFallbackChainJson(entries).includes("\n  {"));
  assert.equal(formatFallbackChainJson([]), "[]");
});

test("T-1186: validateFallbackChainEntries enforces shell ban, max items, max runes, and field caps", () => {
  const okRes = validateFallbackChainEntries([
    { platform: "custom-agent", model: "m1", effort: "ultra", model_account: "acc-1", access_mode: "read_only" },
  ]);
  assert.equal(okRes.ok, true);
  assert.equal(okRes.errorKey, "");
  assert.equal(okRes.entries[0].platform, "custom-agent");
  assert.equal(okRes.entries[0].effort, "ultra");

  // Reject empty platform.
  const emptyP = validateFallbackChainEntries([emptyFallbackEntry("")]);
  assert.equal(emptyP.ok, false);
  assert.equal(emptyP.errorKey, "plugins.fallback_chain.err.empty_platform");
  assert.equal(emptyP.errorIndex, 0);

  // Reject shell case-insensitively.
  for (const s of ["shell", "SHELL", " Shell "]) {
    const res = validateFallbackChainEntries([{ platform: "codex" }, { platform: s }]);
    assert.equal(res.ok, false);
    assert.equal(res.errorKey, "plugins.fallback_chain.err.shell_forbidden");
    assert.equal(res.errorIndex, 1);
  }

  // Reject > 16 entries.
  const tooMany = Array.from({ length: 17 }, (_, i) => ({ platform: "codex", model: `m-${i}` }));
  const resMany = validateFallbackChainEntries(tooMany);
  assert.equal(resMany.ok, false);
  assert.equal(resMany.errorKey, "plugins.fallback_chain.err.too_many");
  assert.deepEqual(resMany.errorParams, { max: 16, count: 17 });

  // Exactly 16 valid entries passes.
  const exact16 = validateFallbackChainEntries(tooMany.slice(0, 16));
  assert.equal(exact16.ok, true);

  // Field rune limits.
  const longModel = validateFallbackChainEntries([{ platform: "codex", model: "a".repeat(81) }]);
  assert.equal(longModel.ok, false);
  assert.equal(longModel.errorKey, "plugins.fallback_chain.err.field_too_long");
  assert.deepEqual(longModel.errorParams, { index: 1, field: "model", max: 80 });

  const longEffort = validateFallbackChainEntries([{ platform: "codex", effort: "e".repeat(41) }]);
  assert.equal(longEffort.ok, false);
  assert.equal(longEffort.errorParams.field, "effort");

  const longAcct = validateFallbackChainEntries([{ platform: "codex", model_account: "k".repeat(41) }]);
  assert.equal(longAcct.ok, false);
  assert.equal(longAcct.errorParams.field, "model_account");

  const longAccess = validateFallbackChainEntries([{ platform: "codex", access_mode: "p".repeat(21) }]);
  assert.equal(longAccess.ok, false);
  assert.equal(longAccess.errorParams.field, "access_mode");

  // Multi-byte Unicode rune counting matches Go utf8.RuneCountInString.
  const eightyEmoji = "😀".repeat(80);
  assert.equal(runeCount(eightyEmoji), 80);
  assert.equal(validateFallbackChainEntries([{ platform: "codex", model: eightyEmoji }]).ok, true);

  // Reject serialized compact JSON > 4096 runes.
  // Use a long valid platform string so per-field limits stay valid while total JSON exceeds 4096 runes.
  const bigPlatform = "p".repeat(260);
  const bigChain = Array.from({ length: 16 }, () => ({ platform: bigPlatform }));
  const resRunes = validateFallbackChainEntries(bigChain);
  assert.equal(resRunes.ok, false);
  assert.equal(resRunes.errorKey, "plugins.fallback_chain.err.too_long");
  assert.ok(resRunes.runes > 4096);

  // Reject control characters.
  const ctrl = validateFallbackChainEntries([{ platform: "codex", model: "bad\nmodel" }]);
  assert.equal(ctrl.ok, false);
  assert.equal(ctrl.errorKey, "plugins.fallback_chain.err.control_chars");
});

test("T-1186: moveFallbackEntry, removeFallbackEntry, and summarizeFallbackEntry", () => {
  const src = [{ platform: "codex" }, { platform: "claude" }, { platform: "gemini" }];
  assert.deepEqual(moveFallbackEntry(src, 0, 2).map((x) => x.platform), ["claude", "gemini", "codex"]);
  assert.deepEqual(moveFallbackEntry(src, 2, 0).map((x) => x.platform), ["gemini", "codex", "claude"]);
  assert.deepEqual(moveFallbackEntry(src, 0, -5).map((x) => x.platform), ["codex", "claude", "gemini"]);
  assert.deepEqual(src.map((x) => x.platform), ["codex", "claude", "gemini"]);

  assert.deepEqual(removeFallbackEntry(src, 1).map((x) => x.platform), ["codex", "gemini"]);
  assert.equal(removeFallbackEntry(src, 9).length, 3);
  assert.equal(src.length, 3);

  assert.equal(summarizeFallbackEntry({ platform: "codex", model: "gpt-6.3-astra", effort: "high" }), "codex · gpt-6.3-astra · high");
  assert.equal(summarizeFallbackEntry({ platform: "claude", model_account: "work" }), "claude · work");
  assert.equal(summarizeFallbackEntry({ platform: "" }), "—");
});

test("T-1186: extractPlatformChoices and extractAccountChoices exclude shell and keep customs", () => {
  // Offline fallback when providers payload is null/empty.
  const fallback = extractPlatformChoices(null, ["custom-bot"]);
  assert.ok(!fallback.some((p) => p.id === "shell"));
  assert.ok(fallback.some((p) => p.id === "codex"));
  assert.ok(fallback.some((p) => p.id === "custom-bot" && p.custom === true));

  // Dynamic payload excludes shell, supports string & object models, keeps unknown customs.
  const dynamic = extractPlatformChoices({
    providers: [
      { id: "shell", label: "Local Shell" },
      { id: "codex", label: "Codex", capabilities: { models: ["gpt-6.3-astra", { id: "gpt-6.1-mini" }] } },
      { id: "claude", label: "Claude Code", capabilities: { models: ["claude-sonnet-5"] } },
    ],
  }, ["legacy-runner", "shell"]);
  assert.deepEqual(dynamic.map((p) => p.id), ["codex", "claude", "legacy-runner", "shell"]);
  assert.deepEqual(dynamic[0].models, ["gpt-6.3-astra", "gpt-6.1-mini"]);
  assert.equal(dynamic[2].custom, true);

  // Accounts filtered by platform case-insensitively.
  const accounts = extractAccountChoices({
    accounts: [
      { id: "ma_1", label: "Work Codex", harness: "codex" },
      { id: "ma_2", label: "Personal Claude", harness: "claude" },
      { id: "ma_1", label: "Duplicate", harness: "codex" },
      { id: "ma_3", label: "", harness: "Codex" },
    ],
  }, "codex");
  assert.deepEqual(accounts, [
    { id: "ma_1", label: "Work Codex" },
    { id: "ma_3", label: "ma_3" },
  ]);
});

test("T-1186: sw.js precaches editor modules and CSS stays free of literal font-size / blur", async () => {
  const read = (p) => readFile(new URL(`../../${p}`, import.meta.url), "utf8");
  const [swJs, css, editorJs, settingsUi] = await Promise.all([
    read("ark_studio/web/sw.js"),
    read("ark_studio/web/css/plugin-settings.css"),
    read("ark_studio/web/js/fallback-chain-editor.js"),
    read("ark_studio/web/js/plugin-settings-ui.js"),
  ]);
  assert.ok(swJs.includes('"./js/fallback-chain-editor-model.js"'));
  assert.ok(swJs.includes('"./js/fallback-chain-editor.js"'));
  assert.doesNotMatch(css, /backdrop-filter\s*:\s*blur/i);
  assert.doesNotMatch(css, /font-size\s*:\s*[\d.]+(?:px|rem)/i);
  assert.match(editorJs, /openModal/);
  assert.match(settingsUi, /prop\.type === "fallback_chain"/);
  assert.match(settingsUi, /renderFallbackChainSummaryControl/);
});
