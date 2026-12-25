// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: node --test tests/js/public_share_unit.test.mjs
// Single-unit read-only public share UI model, safe Markdown AST parser,
// anonymous viewer wiring, sw.js precache, and EN/ZH i18n parity (T-0958 / D-0798).
import test from "node:test";
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";

import {
  UNIT_SHARE_DEFAULTS,
  unitShareCreateBody,
} from "../../ark_studio/web/js/pm-wave3-model.js";
import {
  PUBLIC_SHARE_STRINGS,
  classifyShareMedia,
  isUnitSharePayload,
  parseShareInline,
  parseShareMarkdown,
  safeShareUrl,
  shareErrorKind,
  unitShareViewModel,
} from "../../ark_studio/web/js/public-share-model.js";
import { EN } from "../../ark_studio/web/js/i18n-en.js";
import { ZH } from "../../ark_studio/web/js/i18n-zh.js";

const NOW = Date.parse("2026-12-24T08:00:00Z");
const TOKEN = "arks_UnitShareDemoToken012345";

test("D-0798 Option A defaults for unitShareCreateBody", () => {
  assert.deepEqual(UNIT_SHARE_DEFAULTS, {
    include_attachments: true,
    include_comments: false,
    scrub_sensitive: true,
    expiry_days: 30,
  });
  const def = unitShareCreateBody({ label: "  My report  " }, NOW);
  assert.deepEqual(def, {
    label: "My report",
    include_attachments: true,
    include_comments: false,
    scrub_sensitive: true,
    expires_at: "",
  });
  const custom = unitShareCreateBody({
    label: "Custom",
    include_attachments: false,
    include_comments: true,
    scrub_sensitive: false,
    expiry_days: 7,
  }, NOW);
  assert.deepEqual(custom, {
    label: "Custom",
    include_attachments: false,
    include_comments: true,
    scrub_sensitive: false,
    expires_at: "2026-12-31T08:00:00Z",
  });
  // Non-boolean truthy value must NOT enable include_comments accidentally.
  assert.equal(unitShareCreateBody({ include_comments: "yes" }, NOW).include_comments, false);
});

test("safeShareUrl blocks unsafe schemes and internal authenticated media URLs", () => {
  const mediaUrl = `/api/public/share/${TOKEN}/media/42`;
  assert.equal(safeShareUrl(mediaUrl, "image"), mediaUrl);
  assert.equal(safeShareUrl(`${mediaUrl}?download=1`, "link"), `${mediaUrl}?download=1`);
  assert.equal(safeShareUrl("https://example.org/paper.pdf", "link"), "https://example.org/paper.pdf");
  assert.equal(safeShareUrl("http://example.org", "image"), "");
  assert.equal(safeShareUrl("javascript:alert(1)", "link"), "");
  assert.equal(safeShareUrl("data:text/html,<script>alert(1)</script>", "image"), "");
  assert.equal(safeShareUrl("file:///etc/passwd", "link"), "");
  assert.equal(safeShareUrl("/api/media/42/raw", "image"), "");
  assert.equal(safeShareUrl("#attachment-unavailable", "link"), "");
  assert.equal(safeShareUrl("#section-1", "link"), "#section-1");
});

test("classifyShareMedia detects image, video, audio, pdf, and generic files", () => {
  assert.equal(classifyShareMedia({ is_image: true, filename: "fig.bin" }), "image");
  assert.equal(classifyShareMedia({ mime: "image/webp", filename: "a" }), "image");
  assert.equal(classifyShareMedia({ mime: "video/mp4", filename: "clip.mp4" }), "video");
  assert.equal(classifyShareMedia({ filename: "voice.m4a" }), "audio");
  assert.equal(classifyShareMedia({ mime: "application/pdf", filename: "doc.pdf" }), "pdf");
  assert.equal(classifyShareMedia({ mime: "text/csv", filename: "metrics.csv" }), "file");
});

test("unitShareViewModel coerces payload, gates attachments/comments, and maps UNIT_NOT_FOUND", () => {
  assert.equal(isUnitSharePayload({ scope: "project", units: [] }), false);
  assert.equal(isUnitSharePayload({ scope: "unit", unit: { uid: "T-0958" } }), true);
  assert.equal(shareErrorKind(404, "UNIT_NOT_FOUND"), "not_found");

  const payload = {
    scope: "unit",
    share_label: "Single unit",
    read_only: true,
    project_name: "ARK Studio",
    expires_at: "2027-01-01T00:00:00Z",
    include_attachments: true,
    include_comments: false,
    scrub_sensitive: true,
    unit: {
      uid: "F-0123",
      type: "artifact",
      title: "Eval Report",
      status: "done",
      importance: "p1",
      tags: ["area:eval", "v2"],
      body: "# Summary\nAll good.",
      created_at: "2026-12-20T00:00:00Z",
      updated_at: "2026-12-24T00:00:00Z",
      media: [
        { id: 7, url: `/api/public/share/${TOKEN}/media/7`, filename: "plot.png", mime: "image/png", is_image: true, caption: "Loss" },
        { id: 8, url: "/api/media/8/raw", filename: "leaked.png", mime: "image/png", is_image: true },
      ],
      comments: [{ author: "alice", created_at: "2026-12-21T00:00:00Z", body: "Hidden when disabled" }],
    },
  };
  const vm = unitShareViewModel(payload);
  assert.equal(vm.scope, "unit");
  assert.equal(vm.unit.uid, "F-0123");
  assert.equal(vm.unit.media.length, 1);
  assert.equal(vm.unit.media[0].category, "image");
  assert.equal(vm.unit.media[0].downloadUrl, `/api/public/share/${TOKEN}/media/7?download=1`);
  assert.deepEqual(vm.unit.comments, []);

  const withComments = unitShareViewModel({ ...payload, include_attachments: false, include_comments: true });
  assert.deepEqual(withComments.unit.media, []);
  assert.equal(withComments.unit.comments.length, 1);
  assert.equal(withComments.unit.comments[0].author, "alice");
});

test("parseShareMarkdown parses headings, tables, code fences, task lists, quotes, and neutralizes XSS/unsafe URLs", () => {
  const md = [
    "# Title **Bold**",
    "",
    "> Quote line",
    "",
    "| Metric | Value |",
    "| :--- | ---: |",
    "| Acc | `98.2%` |",
    "",
    "```python",
    "print('<script>alert(1)</script>')",
    "```",
    "",
    "- [x] Done item",
    "- [ ] Pending item",
    "",
    `![plot](/api/public/share/${TOKEN}/media/7) [bad](javascript:alert(1)) [gone](#attachment-unavailable)`,
  ].join("\n");

  const ast = parseShareMarkdown(md);
  assert.equal(ast[0].type, "heading");
  assert.equal(ast[0].level, 1);
  assert.equal(ast[1].type, "blockquote");
  assert.equal(ast[2].type, "table");
  assert.deepEqual(ast[2].aligns, ["left", "right"]);
  assert.equal(ast[2].rows.length, 1);
  assert.equal(ast[3].type, "code");
  assert.equal(ast[3].lang, "python");
  assert.ok(ast[3].text.includes("<script>alert(1)</script>"));
  assert.equal(ast[4].type, "list");
  assert.equal(ast[4].items[0].checked, true);
  assert.equal(ast[4].items[1].checked, false);

  const inline = ast[5].children;
  assert.ok(inline.some((n) => n.type === "image" && n.src === `/api/public/share/${TOKEN}/media/7`));
  assert.ok(!inline.some((n) => n.type === "link" && String(n.href).startsWith("javascript:")));
  assert.ok(inline.some((n) => n.type === "unavailable" && n.label === "gone"));

  // Raw HTML stays literal text nodes (never parsed as HTML).
  const rawHtml = parseShareInline('<img src=x onerror=alert(1)>');
  assert.deepEqual(rawHtml, [{ type: "text", text: "<img src=x onerror=alert(1)>" }]);
});

test("T-0958 i18n parity, sw.js SHELL_ASSETS, publicShareAssets, and inspector/menu wiring", async () => {
  // 1. Standalone viewer bilingual parity.
  assert.deepEqual(Object.keys(PUBLIC_SHARE_STRINGS.zh).sort(), Object.keys(PUBLIC_SHARE_STRINGS.en).sort());

  // 2. Full app EN/ZH i18n parity and all unit-share-ui.js keys present.
  assert.deepEqual(Object.keys(ZH).sort(), Object.keys(EN).sort());
  const uiSrc = await readFile(new URL("../../ark_studio/web/js/unit-share-ui.js", import.meta.url), "utf8");
  const keys = new Set([...uiSrc.matchAll(/\bt\("([a-z0-9_.]+)"/g)].map((m) => m[1]));
  for (const k of keys) {
    assert.ok(k in EN, `EN missing ${k}`);
    assert.ok(k in ZH, `ZH missing ${k}`);
  }

  // 3. sw.js SHELL_ASSETS precaches unit-share-ui.js and viewer assets.
  const sw = await readFile(new URL("../../ark_studio/web/sw.js", import.meta.url), "utf8");
  for (const asset of ["./js/unit-share-ui.js", "./js/public-share-app.js", "./js/public-share-model.js", "./css/pm-wave3.css"]) {
    assert.ok(sw.includes(`"${asset}"`), `sw.js SHELL_ASSETS missing ${asset}`);
  }

  // 4. Share link lives in right-click & overflow menus (unit-menu + graph canvas), not Inspector topbar (T-0974).
  const inspector = await readFile(new URL("../../ark_studio/web/js/inspector.js", import.meta.url), "utf8");
  const unitMenu = await readFile(new URL("../../ark_studio/web/js/unit-menu.js", import.meta.url), "utf8");
  const graph = await readFile(new URL("../../ark_studio/web/js/graph.js", import.meta.url), "utf8");
  const mind = await readFile(new URL("../../ark_studio/web/js/mind.js", import.meta.url), "utf8");
  const app = await readFile(new URL("../../ark_studio/web/js/app.js", import.meta.url), "utf8");
  assert.ok(!inspector.includes("inspectorUnitShareBtn"), "inspector.js must not mount Share Link in the topbar");
  assert.ok(unitMenu.includes("unitShareMenuItem"), "unit-menu.js must mount unitShareMenuItem");
  assert.ok(graph.includes("this.opts.shareMenuItem?.(node)"), "graph.js right-click menu must invoke opts.shareMenuItem");
  assert.ok(mind.includes("ctx.shareUnitMenuItem?.(node)"), "mind.js must wire shareMenuItem to ctx.shareUnitMenuItem");
  assert.ok(app.includes("shareUnitMenuItem: (unit) => unitShareMenuItem(ctx, unit)"), "app.js must expose shareUnitMenuItem on ctx");
});
