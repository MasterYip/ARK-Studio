// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: node --test tests/js/pm_wave3_ui.test.mjs
// Wave 3 PM UI helpers (T-0764 remote MCP OAuth grants, T-0765 public share
// links + anonymous viewer model, T-0766 workflow template import/export).
import test from "node:test";
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";

import {
  SHARE_EXPIRY_DAYS,
  TEMPLATE_FORMAT,
  dedupeGrantFamilies,
  mcpClientConfig,
  oauthGrantState,
  oauthScopeLevel,
  parseTemplateText,
  scrubSummary,
  shareCreateBody,
  shareExpiryISO,
  shareLinkState,
  shareUrlFor,
  sortShareLinks,
  summarizeImportReport,
  templateContentCounts,
  templateFilename,
} from "../../ark_studio/web/js/pm-wave3-model.js";
import {
  PUBLIC_SHARE_STRINGS,
  pickShareLang,
  shareErrorKind,
  shareTranslator,
  shareViewModel,
  shortDate,
  validShareToken,
} from "../../ark_studio/web/js/public-share-model.js";
import { EN } from "../../ark_studio/web/js/i18n-en.js";
import { ZH } from "../../ark_studio/web/js/i18n-zh.js";

const NOW = Date.parse("2026-12-18T12:00:00Z");
const TOKEN = "arks_AbCdEf0123456789_-xyz";

test("shareLinkState resolves active, expired and revoked", () => {
  assert.equal(shareLinkState({}, NOW), "active");
  assert.equal(shareLinkState({ expires_at: "2027-01-01T00:00:00Z" }, NOW), "active");
  assert.equal(shareLinkState({ expires_at: "2026-12-01T00:00:00Z" }, NOW), "expired");
  assert.equal(shareLinkState({ expires_at: "2026-12-01T00:00:00Z", revoked_at: "2026-12-02T00:00:00Z" }, NOW), "revoked");
});

test("shareUrlFor validates the token and normalizes the base", () => {
  assert.equal(shareUrlFor("https://ark.example/share/", TOKEN), `https://ark.example/share/${TOKEN}`);
  assert.equal(shareUrlFor("https://ark.example/", TOKEN), `https://ark.example/share/${TOKEN}`);
  assert.equal(shareUrlFor("https://ark.example", TOKEN), `https://ark.example/share/${TOKEN}`);
  assert.equal(shareUrlFor("https://ark.example/share/", "../../etc/passwd"), "");
  assert.equal(shareUrlFor("", TOKEN), "");
});

test("shareCreateBody keeps Quest strictly opt-in and converts expiry presets", () => {
  const def = shareCreateBody({ label: "  Lab roadmap  " }, NOW);
  assert.deepEqual(def, { label: "Lab roadmap", include_roadmap: true, include_public_units: true, quest_enabled: false, expires_at: "" });
  assert.equal(shareCreateBody({ quest_enabled: "yes" }, NOW).quest_enabled, false);
  assert.equal(shareCreateBody({ quest_enabled: true }, NOW).quest_enabled, true);
  assert.equal(shareCreateBody({ expiry_days: 7 }, NOW).expires_at, "2026-12-25T12:00:00Z");
  assert.equal(shareExpiryISO(0, NOW), "");
  assert.equal(shareExpiryISO(-3, NOW), "");
  assert.ok(SHARE_EXPIRY_DAYS.includes(0));
});

test("sortShareLinks puts active links first, newest first", () => {
  const out = sortShareLinks([
    { id: "a", created_at: "2026-12-01", revoked_at: "2026-12-02" },
    { id: "b", created_at: "2026-12-03" },
    { id: "c", created_at: "2026-12-05" },
    { id: "d", created_at: "2026-12-06", expires_at: "2026-12-10T00:00:00Z" },
  ], NOW);
  assert.deepEqual(out.map((l) => l.id), ["c", "b", "d", "a"]);
});

test("parseTemplateText rejects empty, malformed and foreign JSON", () => {
  assert.deepEqual(parseTemplateText(""), { ok: false, error: "empty" });
  assert.deepEqual(parseTemplateText("{nope"), { ok: false, error: "json" });
  assert.deepEqual(parseTemplateText('{"format":"something-else"}'), { ok: false, error: "format" });
  assert.deepEqual(parseTemplateText("[]"), { ok: false, error: "format" });
  const ok = parseTemplateText(JSON.stringify({ format: TEMPLATE_FORMAT, name: "x" }));
  assert.equal(ok.ok, true);
  assert.equal(ok.template.name, "x");
});

test("templateContentCounts and scrubSummary summarize an export", () => {
  const n = templateContentCounts({
    topics: [1, 2], schedules: [1], prompts: [], autoresearch_specs: [1, 2, 3],
    agent_rules: { rules: { a: {}, b: {} }, custom: [{}] }, branches: { prefix: "feat/" },
  });
  assert.deepEqual(n, { topics: 2, schedules: 1, prompts: 0, autoresearch: 3, rules: 3, branchPrefix: "feat/" });
  assert.deepEqual(templateContentCounts({}), { topics: 0, schedules: 0, prompts: 0, autoresearch: 0, rules: 0, branchPrefix: "" });
  assert.deepEqual(scrubSummary({ secrets_redacted: 2, paths_scrubbed: 1 }), { secrets: 2, paths: 1, total: 3, clean: false });
  assert.equal(scrubSummary({}).clean, true);
});

test("summarizeImportReport groups actions per category", () => {
  const s = summarizeImportReport({
    dry_run: true, conflict_policy: "skip", created: 2, renamed: 0, skipped: 1, conflicts: 1,
    items: [
      { category: "topic", name: "A", action: "create" },
      { category: "topic", name: "B", action: "skip" },
      { category: "schedule", name: "S", action: "create" },
      { category: "branches", name: "prefix", action: "update" },
    ],
  });
  assert.equal(s.dryRun, true);
  assert.equal(s.policy, "skip");
  assert.equal(s.total, 4);
  assert.deepEqual(s.categories.map((c) => c.category), ["branches", "schedule", "topic"]);
  assert.deepEqual(s.categories[2], { category: "topic", create: 1, rename: 0, skip: 1, update: 0 });
  assert.equal(summarizeImportReport(null).total, 0);
});

test("templateFilename produces a safe slug", () => {
  assert.equal(templateFilename("My Lab: RL / Vision!"), "my-lab-rl-vision.ark-template.json");
  assert.equal(templateFilename(""), "ark-workflow.ark-template.json");
  assert.equal(templateFilename("../../etc"), "etc.ark-template.json");
});

test("OAuth grant helpers resolve state, scope and families", () => {
  assert.equal(oauthGrantState({ refresh_expires_at: "2027-01-01T00:00:00Z" }, NOW), "active");
  assert.equal(oauthGrantState({ refresh_expires_at: "2026-01-01T00:00:00Z" }, NOW), "expired");
  assert.equal(oauthGrantState({ revoked_at: "x" }, NOW), "revoked");
  assert.equal(oauthScopeLevel("mcp:read mcp:write"), "write");
  assert.equal(oauthScopeLevel("mcp:read"), "read");
  assert.equal(oauthScopeLevel("mcp:writer"), "read");
  const fams = dedupeGrantFamilies([
    { id: "g1", family_id: "f1", created_at: "2026-12-01" },
    { id: "g2", family_id: "f1", created_at: "2026-12-05" },
    { id: "g3", family_id: "f2", created_at: "2026-12-03" },
  ]);
  assert.deepEqual(fams.map((g) => g.id), ["g2", "g3"]);
});

test("mcpClientConfig emits a secret-free http snippet only for http(s) endpoints", () => {
  const cfg = JSON.parse(mcpClientConfig("https://ark.example/api/mcp"));
  assert.deepEqual(cfg, { mcpServers: { "ark-studio": { type: "http", url: "https://ark.example/api/mcp" } } });
  assert.equal(mcpClientConfig("javascript:alert(1)"), "");
});

test("public viewer: language pick, translator fallback and EN/ZH parity", () => {
  assert.equal(pickShareLang({ search: "?lang=zh" }), "zh");
  assert.equal(pickShareLang({ stored: "en", languages: ["zh-CN"] }), "en");
  assert.equal(pickShareLang({ languages: ["zh-TW", "en"] }), "zh");
  assert.equal(pickShareLang({ languages: ["fr"] }), "en");
  const zh = shareTranslator("zh");
  assert.equal(zh("roadmap"), "路线图");
  assert.equal(zh("updated", { date: "2026-12-18" }), "更新于 2026-12-18");
  assert.equal(shareTranslator("de")("roadmap"), "Roadmap");
  assert.equal(zh("no.such.key"), "no.such.key");
  assert.deepEqual(Object.keys(PUBLIC_SHARE_STRINGS.zh).sort(), Object.keys(PUBLIC_SHARE_STRINGS.en).sort());
});

test("public viewer: error kinds and token validation", () => {
  assert.equal(shareErrorKind(403, "SHARE_REVOKED"), "revoked");
  assert.equal(shareErrorKind(403, "SHARE_EXPIRED"), "expired");
  assert.equal(shareErrorKind(404, "SHARE_NOT_FOUND"), "not_found");
  assert.equal(shareErrorKind(429, ""), "rate_limited");
  assert.equal(shareErrorKind(500, "SHARE_SANITIZE_FAILED"), "generic");
  assert.equal(validShareToken(` ${TOKEN} `), TOKEN);
  assert.equal(validShareToken("arks_short"), "");
  assert.equal(validShareToken("<script>"), "");
});

test("public viewer: payload → view model groups points, sorts units, gates Quest", () => {
  const payload = {
    share_label: "Public roadmap", read_only: true, quest_enabled: false,
    project: { name: "Demo", description: "d", updated_at: "2026-12-18T10:00:00Z" },
    roadmap: {
      goal: "Ship", lanes: [{ id: "l1", name: "Main" }, { id: "l2", name: "Empty" }],
      points: [
        { id: "p2", lane: "l1", date: "2026-12-20", kind: "ok", label: "v1" },
        { id: "p1", lane: "l1", date: "2026-12-01", kind: "start", label: "Start", units: [{ uid: "T-1", title: "t" }] },
        { id: "p3", lane: "ghost", date: "2026-12-05", kind: "turn", label: "Orphan" },
      ],
    },
    units: [
      { uid: "T-2", title: "done one", status: "done" },
      { uid: "T-1", title: "active one", status: "active", tags: ["public:true"] },
    ],
    quests: [{ uid: "Q-1", title: "should be hidden" }],
  };
  const vm = shareViewModel(payload);
  assert.equal(vm.title, "Public roadmap");
  assert.equal(vm.projectName, "Demo");
  assert.deepEqual(vm.roadmap.lanes.map((l) => l.name), ["Main", ""]);
  assert.deepEqual(vm.roadmap.lanes[0].points.map((p) => p.id), ["p1", "p2"]);
  assert.equal(vm.roadmap.lanes[0].points[0].units[0].uid, "T-1");
  assert.deepEqual(vm.units.map((u) => u.uid), ["T-1", "T-2"]);
  assert.equal(vm.questEnabled, false);
  assert.deepEqual(vm.quests, []);

  const q = shareViewModel({ ...payload, quest_enabled: true, quests: [{ uid: "Q-1", title: "Help", recurring: true, checklist: ["a"] }] });
  assert.equal(q.quests.length, 1);
  assert.equal(q.quests[0].recurring, true);

  const junk = shareViewModel({ project: null, roadmap: "nope", units: "x", quests: 5 });
  assert.deepEqual(junk, { title: "", projectName: "", description: "", updatedAt: "", roadmap: null, units: [], questEnabled: false, quests: [] });
  assert.equal(shortDate("2026-12-18T10:00:00Z"), "2026-12-18");
  assert.equal(shortDate("garbage"), "");
});

test("viewer never uses innerHTML or inline handlers (strict CSP)", async () => {
  for (const f of ["public-share-app.js", "public-share-model.js"]) {
    const src = await readFile(new URL(`../../ark_studio/web/js/${f}`, import.meta.url), "utf8");
    assert.doesNotMatch(src, /innerHTML|outerHTML|insertAdjacentHTML|document\.write|eval\(|new Function/);
    assert.doesNotMatch(src, /setAttribute\(\s*["']on/);
    const imports = [...src.matchAll(/from\s+["']([^"']+)["']/g)].map((m) => m[1]);
    for (const imp of imports) assert.ok(["./public-share-model.js"].includes(imp), `unexpected import ${imp} in ${f}`);
  }
});

test("public share assets are allow-listed for anonymous viewers", async () => {
  const go = await readFile(new URL("../../ark_studio/server/internal/server/routes_public_share.go", import.meta.url), "utf8");
  for (const asset of ["/css/pm-wave3.css", "/js/public-share-app.js", "/js/public-share-model.js"]) {
    assert.ok(go.includes(`"${asset}"`), `${asset} missing from publicShareAssets`);
  }
});

test("Wave 3 panel i18n keys exist in EN and ZH", async () => {
  const src = await readFile(new URL("../../ark_studio/web/js/views/pm-wave3-panels.js", import.meta.url), "utf8");
  const keys = new Set([...src.matchAll(/\bt\("([a-z0-9_.]+)"/g)].map((m) => m[1]));
  for (const k of ["pshare.tab", "pshare.tab_hint"]) keys.add(k);
  for (const d of [0, 7, 30, 90]) keys.add(`pshare.expiry.${d}`);
  for (const s of ["active", "revoked", "expired"]) { keys.add(`pshare.state.${s}`); keys.add(`mcpoauth.state.${s}`); }
  for (const e of ["empty", "json", "format"]) keys.add(`tpl.error.${e}`);
  for (const p of ["rename", "skip"]) keys.add(`tpl.policy.${p}`);
  for (const l of ["read", "write"]) keys.add(`mcpoauth.scope.${l}`);
  for (const k of keys) {
    assert.ok(k in EN, `EN missing ${k}`);
    assert.ok(k in ZH, `ZH missing ${k}`);
  }
});
