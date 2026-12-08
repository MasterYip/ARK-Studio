// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: node --experimental-vm-modules --test tests/js/plugin_platform_p0.test.mjs
// ARK Plugin Platform v2 — Phase P0 (T-0286: T-0287 + T-0288, D-0115 & D-0116):
//   1. Native Body | Comments split view persistence & activation helpers
//   2. Comments & Review permission gating (install-time grant, undeclared denied)
//   3. RPC parameter validation & sanitized comment/review payloads
//   4. Manifest `hide_sections` parsing & active inspector section hiding
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";
import vm from "node:vm";

const PURE = ["workbench-model.js", "inspector-width.js", "plugin-api.js", "view-plugins.js"];
const cache = new Map();
async function load(name) {
  if (cache.has(name)) return cache.get(name);
  if (!PURE.includes(name)) throw new Error(`${name} is not a pure module`);
  const source = await readFile(new URL(`../../ark_studio/web/js/${name}`, import.meta.url), "utf8");
  const module = new vm.SourceTextModule(source, { identifier: name });
  cache.set(name, module);
  await module.link((specifier) => load(specifier.replace(/^\.\//, "")));
  return module;
}
async function namespace(name) {
  const module = await load(name);
  if (module.status !== "evaluated") await module.evaluate();
  return module.namespace;
}

const iw = await namespace("inspector-width.js");
const wm = await namespace("workbench-model.js");
const pa = await namespace("plugin-api.js");
const vp = await namespace("view-plugins.js");

function fakeStorage(initial = {}) {
  const map = new Map(Object.entries(initial));
  return {
    getItem: (k) => (map.has(k) ? map.get(k) : null),
    setItem: (k, v) => { map.set(k, String(v)); },
    removeItem: (k) => { map.delete(k); },
    map,
  };
}

const baseManifest = () => ({
  id: "comments-dock",
  name: "Comments Dock",
  version: "1.0.0",
  icon: "message",
  location: "right",
  titles: { en: "Comments Dock", zh: "评论分栏" },
  entry: "index.html",
  permissions: ["selection:read", "comments:read", "comments:write", "comments:resolve", "review:read", "review:decide"],
});

test("T-0287: split comments preference persists under ark.inspector.splitComments.v1", () => {
  assert.equal(iw.INSPECTOR_SPLIT_COMMENTS_KEY, "ark.inspector.splitComments.v1");
  const store = fakeStorage();
  assert.equal(iw.loadSplitComments(store), false);
  assert.equal(iw.saveSplitComments(true, store), true);
  assert.equal(store.getItem(iw.INSPECTOR_SPLIT_COMMENTS_KEY), "1");
  assert.equal(iw.loadSplitComments(store), true);
  assert.equal(iw.saveSplitComments(false, store), false);
  assert.equal(store.getItem(iw.INSPECTOR_SPLIT_COMMENTS_KEY), null);
  assert.equal(iw.loadSplitComments(store), false);
  // Broken / unavailable storage degrades gracefully without throwing.
  const broken = {
    getItem() { throw new Error("quota"); },
    setItem() { throw new Error("quota"); },
    removeItem() { throw new Error("quota"); },
  };
  assert.equal(iw.loadSplitComments(broken), false);
  assert.equal(iw.saveSplitComments(true, broken), true);
});

test("T-0287: isSplitCommentsActive guards mobile sheets, previews, and hidden comments", () => {
  assert.equal(iw.isSplitCommentsActive({ enabled: true }), true);
  assert.equal(iw.isSplitCommentsActive({ enabled: false }), false);
  assert.equal(iw.isSplitCommentsActive({ enabled: true, mobileSheet: true }), false);
  assert.equal(iw.isSplitCommentsActive({ enabled: true, preview: true }), false);
  assert.equal(iw.isSplitCommentsActive({ enabled: true, commentsHidden: true }), false);
  // Wide right sidebar / inspector max width accommodates side-by-side layout.
  assert.ok(iw.INSPECTOR_MAX_W >= 1000, "docked inspector can widen for split view");
  assert.ok(wm.SIZE_LIMITS.right[1] >= 1000, "workbench right sidebar can widen for split view");
});

test("T-0288 / D-0116: comments & review permissions are install-time grants (no runtime confirmation)", () => {
  const v2Perms = ["comments:read", "comments:write", "comments:resolve", "review:read", "review:decide"];
  for (const perm of v2Perms) {
    assert.ok(vp.PLUGIN_PERMISSIONS.includes(perm), `PLUGIN_PERMISSIONS includes ${perm}`);
    assert.equal(vp.confirmMode(perm), "none", `${perm} must not prompt at runtime (D-0116)`);
  }
  const parsed = vp.validateManifest(baseManifest());
  assert.equal(parsed.ok, true);
  assert.deepEqual(parsed.manifest.permissions, baseManifest().permissions);
});

test("T-0288: permission gating enforces granted vs undeclared permissions for all 5 P0 RPC methods", () => {
  const call = (method, params) => ({ type: "ark-plugin-call", channel: "ch-p0", id: 1, method, params });
  const cases = [
    ["comments:list", "comments:read", { uid: "T-0288" }],
    ["comments:add", "comments:write", { uid: "T-0288", body: "Ship it", kind: "comment", reply_to: 7 }],
    ["comments:resolve", "comments:resolve", { uid: "T-0288", commentId: 7, resolved: true }],
    ["review:get", "review:read", { uid: "T-0288" }],
    ["review:decide", "review:decide", { uid: "T-0288", action: "accept", note: "LGTM" }],
  ];
  for (const [method, required, params] of cases) {
    const denied = vp.gateRequest(call(method, params), { granted: ["selection:read"], channel: "ch-p0" });
    assert.equal(denied.ok, false, `${method} must fail without ${required}`);
    assert.equal(denied.code, "permission_denied", `${method} returns permission_denied`);
    const allowed = vp.gateRequest(call(method, params), { granted: [required], channel: "ch-p0" });
    assert.equal(allowed.ok, true, `${method} passes when ${required} is granted`);
    assert.equal(allowed.method, method);
  }
});

test("T-0288: RPC parameter validation and payload sanitization for comments & review", () => {
  // comments:add supports reply_to and replyTo, validates kind & body length.
  assert.deepEqual(
    pa.commentAddParams({ uid: "T-0001", body: "  reply text  ", replyTo: 9 }),
    { uid: "T-0001", body: "reply text", kind: "comment", reply_to: 9 },
  );
  assert.equal(pa.commentAddParams({ uid: "T-0001", body: "   " }), null);
  assert.equal(pa.commentAddParams({ uid: "T-0001", body: "ok", kind: "evil" }), null);
  assert.equal(pa.commentAddParams({ uid: "T-0001", body: "ok", reply_to: -1 }), null);
  assert.equal(pa.commentAddParams({ uid: "../bad", body: "ok" }), null);

  // comments:resolve supports commentId / comment_id / id and defaults resolved to true.
  assert.deepEqual(pa.commentResolveParams({ uid: "T-0001", commentId: 5 }), { uid: "T-0001", commentId: 5, resolved: true });
  assert.deepEqual(pa.commentResolveParams({ uid: "T-0001", comment_id: 5, resolved: false }), { uid: "T-0001", commentId: 5, resolved: false });
  assert.equal(pa.commentResolveParams({ uid: "T-0001", commentId: "5" }), null);
  assert.equal(pa.commentResolveParams({ uid: "T-0001", commentId: 5, resolved: "yes" }), null);

  // review:decide supports accept / send_back / decide with optional note.
  assert.deepEqual(pa.reviewDecideParams({ uid: "T-0001", action: "accept" }), { uid: "T-0001", action: "accept" });
  assert.deepEqual(pa.reviewDecideParams({ uid: "T-0001", action: "send_back", note: " Fix tests " }), { uid: "T-0001", action: "send_back", note: "Fix tests" });
  assert.deepEqual(pa.reviewDecideParams({ uid: "T-0001", action: "decide", note: "Option B" }), { uid: "T-0001", action: "decide", note: "Option B" });
  assert.equal(pa.reviewDecideParams({ uid: "T-0001", action: "delete" }), null);

  // Events include comments:changed and review:changed.
  assert.deepEqual(
    pa.eventsParams({ events: ["comments:changed", "review:changed"] }),
    { events: ["comments:changed", "review:changed"] },
  );

  // Sanitized comments and review payloads strip internal/sensitive keys.
  const sanitized = pa.publicComments([{
    id: 4, body: "Hi", kind: "comment", author: "alice", reply_to: null,
    resolved: false, created_at: "2026-12-05T00:00:00Z", token: "secret",
  }]);
  assert.equal(sanitized.length, 1);
  assert.equal(sanitized[0].id, 4);
  assert.equal("token" in sanitized[0], false);

  const review = pa.publicReview({
    uid: "T-0001", status: "review", review_kind: "approval", round: 2,
    review_note: "Check [Plan](#plan)", raw_url: "/api/units/T-0001",
    anchors: [{ raw: "#plan", kind: "heading", label: "Plan", slug: "plan" }],
    changes: { added: 10, removed: 2, media: 1 },
  });
  assert.equal(review.review_kind, "approval");
  assert.equal(review.round, 2);
  assert.equal("raw_url" in review, false);
  assert.deepEqual(review.changes, { added: 10, removed: 2, media: 1 });
});

test("T-0288: manifest hide_sections parsing (top-level & nested) and active inspector hiding", () => {
  const top = vp.validateManifest({ ...baseManifest(), hide_sections: ["body", "comments", "body"] });
  assert.equal(top.ok, true);
  assert.deepEqual(top.manifest.hide_sections, ["body", "comments"]);

  const nested = vp.validateManifest({ ...baseManifest(), inspector: { hide_sections: ["comments", "review"] } });
  assert.equal(nested.ok, true);
  assert.deepEqual(nested.manifest.hide_sections, ["comments", "review"]);

  const badSection = vp.validateManifest({ ...baseManifest(), hide_sections: ["body", "sidebar"] });
  assert.equal(badSection.ok, false);
  assert.deepEqual(badSection.errors, [{ key: "plugins.err.hide_sections", field: "sidebar" }]);

  const badType = vp.validateManifest({ ...baseManifest(), hide_sections: "body" });
  assert.equal(badType.ok, false);
  assert.deepEqual(badType.errors, [{ key: "plugins.err.hide_sections", field: "hide_sections" }]);

  // Built-ins never hide sections; enabled user plugins combine cleanly.
  const hidden = vp.hiddenInspectorSections([
    { id: "details", builtin: true, hide_sections: ["body"] },
    { manifest: top.manifest },
    { manifest: nested.manifest },
  ]);
  assert.deepEqual([...hidden].sort(), ["body", "comments", "review"]);
});

test("T-0287 & T-0288: inspector.js and plugin-host.js wire split layout, hide_sections, and no runtime dialogs for v2 RPCs", async () => {
  const inspectorSrc = await readFile(new URL("../../ark_studio/web/js/inspector.js", import.meta.url), "utf8");
  assert.match(inspectorSrc, /inspector-body/);
  assert.match(inspectorSrc, /is-split-comments/);
  assert.match(inspectorSrc, /inspector-split-main/);
  assert.match(inspectorSrc, /inspector-split-comments/);
  assert.match(inspectorSrc, /hiddenInspectorSectionsForActivePlugins/);

  const hostSrc = await readFile(new URL("../../ark_studio/web/js/plugin-host.js", import.meta.url), "utf8");
  for (const method of ["comments:list", "comments:add", "comments:resolve", "review:get", "review:decide"]) {
    assert.ok(hostSrc.includes(`"${method}":`), `plugin-host.js defines handler for ${method}`);
  }
  // Verify the v2 handler block does not invoke askDialog/askComment/askWrite.
  const v2Start = hostSrc.indexOf('"comments:list":');
  const v2End = hostSrc.indexOf("};", v2Start);
  assert.ok(v2Start > 0 && v2End > v2Start);
  const v2Block = hostSrc.slice(v2Start, v2End);
  assert.doesNotMatch(v2Block, /\bask(?:Dialog|Comment|Write|Link)\b/, "D-0116: no runtime confirmation popups in v2 handlers");
});
