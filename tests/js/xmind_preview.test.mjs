// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: node --experimental-vm-modules --test tests/js/xmind_preview.test.mjs
import test from "node:test";
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import vm from "node:vm";

const WEB = new URL("../../ark_studio/web/js/", import.meta.url);

function synth(context, exportsObj) {
  const names = Object.keys(exportsObj);
  return new vm.SyntheticModule(names, function init() {
    for (const k of names) this.setExport(k, exportsObj[k]);
  }, { context });
}

async function loadXmindMod() {
  const context = vm.createContext({ console, URL, JSON, encodeURIComponent, Object, Array, String, Number, Boolean, Math, Map, Set, Uint8Array });
  const layoutMod = new vm.SourceTextModule(await readFile(new URL("mind-layout.js", WEB), "utf8"), { context });
  await layoutMod.link((spec) => {
    if (spec === "./node-card.js") {
      return synth(context, {
        CARD_KINDS: { mind: { baseH: 34 } },
        cardMetrics: (n) => ({ w: Math.max(140, String(n.title || "").length * 8 + 24), h: 36 }),
        applyCardMetrics: (n, m) => { n.w = m.w; n.h = m.h; },
      });
    }
    throw new Error(`unexpected mind-layout import ${spec}`);
  });
  await layoutMod.evaluate();

  const editorMod = new vm.SourceTextModule(await readFile(new URL("xmind-editor-model.js", WEB), "utf8"), { context });
  await editorMod.link(() => { throw new Error("unexpected xmind-editor-model import"); });
  await editorMod.evaluate();

  const stubs = {
    "./dom.js": { h: (tag, attrs, ...children) => ({ tag, attrs, children }) },
    "./i18n.js": { t: (k) => k },
    "./icons.js": { icon: (name) => ({ icon: name }) },
    "./download-link.js": { saveDownload() {}, saveDownloadAs() {} },
    "./pdf-preview.js": { isSameOriginRawMediaUrl: (src) => /^\/api\/media\/\d+\/raw(?:[?#]|$)/i.test(String(src || "")) },
  };
  const detailMod = new vm.SourceTextModule(await readFile(new URL("xmind-detail-ui.js", WEB), "utf8"), { context });
  await detailMod.link((spec) => {
    if (spec === "./xmind-editor-model.js") return editorMod;
    if (stubs[spec]) return synth(context, stubs[spec]);
    throw new Error(`unexpected xmind-detail-ui import ${spec}`);
  });
  await detailMod.evaluate();

  const mod = new vm.SourceTextModule(await readFile(new URL("xmind-preview.js", WEB), "utf8"), { context });
  await mod.link((spec) => {
    if (spec === "./mind-layout.js") return layoutMod;
    if (spec === "./xmind-editor-model.js") return editorMod;
    if (spec === "./xmind-detail-ui.js") return detailMod;
    if (stubs[spec]) return synth(context, stubs[spec]);
    throw new Error(`unexpected xmind-preview import ${spec}`);
  });
  await mod.evaluate();
  return { xmind: mod.namespace, mindLayout: layoutMod.namespace.mindLayout };
}

test("isXmindItem and mediaIdFromRawUrl detect .xmind attachments safely", async () => {
  const { xmind } = await loadXmindMod();
  assert.equal(xmind.isXmindItem({ filename: "plan.xmind" }, "/api/media/7/raw"), true);
  assert.equal(xmind.isXmindItem({}, "/assets/demo.XMIND?v=1"), true);
  assert.equal(xmind.isXmindItem({ filename: "doc.pdf" }, "/api/media/8/raw"), false);
  assert.equal(xmind.mediaIdFromRawUrl("/api/media/42/raw"), "42");
  assert.equal(xmind.mediaIdFromRawUrl("https://evil.example/api/media/42/raw"), "");
});

test("flattenSheetForMindLayout feeds mindLayout cleanly and strips unsafe hrefs", async () => {
  const { xmind, mindLayout } = await loadXmindMod();
  const sheet = {
    id: "sh-1",
    title: "Plan",
    root_topic: {
      id: "r1",
      title: "Root <img src=x onerror=alert(1)>",
      href: "javascript:alert(1)",
      notes: "Plain note line 1\nline 2",
      labels: ["mvp"],
      children: [
        { id: "c1", title: "Phase 1", href: "https://example.com/p1" },
        { id: "c2", title: "Phase 2", folded: true, children: [{ id: "c2a", title: "Hidden leaf" }] },
      ],
    },
    floating_topics: [{ id: "f1", title: "Floating topic" }],
  };
  const flat = xmind.flattenSheetForMindLayout(sheet);
  assert.equal(flat.nodes.length, 5);
  assert.equal(flat.edges.length, 3);
  assert.equal(flat.metaById.get("r1").href, "");
  assert.equal(flat.metaById.get("c1").href, "https://example.com/p1");
  assert.equal(flat.metaById.get("r1").title, "Root <img src=x onerror=alert(1)>");

  mindLayout(flat.nodes, flat.edges, { align: "left", collapsed: new Set(["c2"]), showImages: false });
  const root = flat.nodes.find((n) => n.id === "r1");
  const c1 = flat.nodes.find((n) => n.id === "c1");
  const c2 = flat.nodes.find((n) => n.id === "c2");
  assert.ok(c1.x > root.x, "child node should be laid out to the right of root");
  assert.ok(c1.y < c2.y, "siblings must preserve original .xmind order (seq tag)");

  const rows = xmind.outlineRows(sheet);
  assert.deepEqual(JSON.parse(JSON.stringify(rows.map((r) => r.depth))), [0, 1, 1, 2, 0]);
});
