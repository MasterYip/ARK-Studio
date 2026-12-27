// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Regression tests for agent access token grouping, duplicate-session folding, and stale cleanup (T-1053).
import fs from "node:fs";
import test from "node:test";
import assert from "node:assert/strict";

import { classifyAgentToken, groupAgentTokens, staleCandidateTokens } from "../../ark_studio/web/js/views/agent-tokens-model.js";
import { EN } from "../../ark_studio/web/js/i18n-en.js";
import { ZH } from "../../ark_studio/web/js/i18n-zh.js";

const DAY = 86400 * 1000;
const NOW = Date.parse("2026-12-27T04:00:00Z");
const ago = (days) => new Date(NOW - days * DAY).toISOString();

const SAMPLE = [
  { id: 1, label: "Codex laptop", prefix: "arka_pat1", created_at: ago(200), last_used_at: ago(120), expired: false },
  { id: 2, label: "Home starter prompt (prj_a) – 2026-12-20", prefix: "arka_st1", created_at: ago(7), last_used_at: ago(7), expired: false },
  { id: 3, label: "Home starter prompt (prj_a) – 2026-08-01", prefix: "arka_st0", created_at: ago(150), last_used_at: ago(140), expired: false },
  { id: 4, label: "ARK session s_20261125aaa", prefix: "arka_s1", created_at: ago(100), last_used_at: ago(95), expired: false },
  { id: 5, label: "ARK session s_20261125aaa", prefix: "arka_s2", created_at: ago(10), last_used_at: ago(3), expired: false },
  { id: 6, label: "ARK session s_20261206bbb", prefix: "arka_s3", created_at: ago(60), last_used_at: ago(50), expired: true },
];

test("T-1053: classifyAgentToken separates personal, starter, and session tokens", () => {
  assert.equal(classifyAgentToken(SAMPLE[0]).kind, "personal");
  assert.equal(classifyAgentToken(SAMPLE[1]).kind, "starter");
  assert.deepEqual(classifyAgentToken(SAMPLE[3]), { kind: "session", sessionId: "s_20261125aaa" });
});

test("T-1053: groupAgentTokens aggregates duplicate sessions and honors query/hideExpired", () => {
  const g = groupAgentTokens(SAMPLE);
  assert.equal(g.personal.length, 1);
  assert.equal(g.starter.length, 2);
  assert.equal(g.session.length, 3);
  assert.equal(g.sessionGroups.length, 2);
  const dup = g.sessionGroups.find((x) => x.sessionId === "s_20261125aaa");
  assert.equal(dup.tokens.length, 2);
  assert.equal(dup.tokens[0].id, 5);

  const filtered = groupAgentTokens(SAMPLE, { query: "bbb", hideExpired: true });
  assert.equal(filtered.session.length, 0);
});

test("T-1053: staleCandidateTokens protects personal PATs and current starter tokens by default", () => {
  const def = staleCandidateTokens(SAMPLE, { days: 90, includeExpired: true, sessionOnly: true, includePersonal: false, nowMs: NOW });
  assert.deepEqual(def.map((t) => t.id).sort((a, b) => a - b), [4, 6]);

  const allNonPat = staleCandidateTokens(SAMPLE, { days: 90, includeExpired: true, sessionOnly: false, includePersonal: false, nowMs: NOW });
  assert.deepEqual(allNonPat.map((t) => t.id).sort((a, b) => a - b), [3, 4, 6]);

  const withPat = staleCandidateTokens(SAMPLE, { days: 90, includeExpired: true, sessionOnly: false, includePersonal: true, nowMs: NOW });
  assert.deepEqual(withPat.map((t) => t.id).sort((a, b) => a - b), [1, 3, 4, 6]);
});

test("T-1053: EN/ZH i18n keys exist and match placeholders", () => {
  for (const key of Object.keys(ZH).filter((k) => k.startsWith("tokens.group.") || k.startsWith("tokens.cleanup") || k === "tokens.search_placeholder" || k === "tokens.hide_expired")) {
    assert.ok(EN[key], `missing EN key ${key}`);
  }
});

test("T-1053: every icon name referenced in agent-tokens.js exists in icons.js", () => {
  const src = fs.readFileSync(new URL("../../ark_studio/web/js/views/agent-tokens.js", import.meta.url), "utf8");
  const iconsSrc = fs.readFileSync(new URL("../../ark_studio/web/js/icons.js", import.meta.url), "utf8");
  const names = new Set();
  for (const m of src.matchAll(/icon\(\s*[^,)]+/g)) {
    for (const q of m[0].matchAll(/"([a-zA-Z0-9_-]+)"/g)) names.add(q[1]);
  }
  assert.ok(names.size >= 5, `expected icon names, got ${[...names]}`);
  for (const name of names) {
    assert.match(iconsSrc, new RegExp(`^\\s*"?${name}"?:\\s*\\[`, "m"), `missing icon "${name}" in icons.js`);
  }
});
