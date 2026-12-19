// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: node --test tests/js/session_throughput.test.mjs
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";

import { EN } from "../../ark_studio/web/js/i18n-en.js";
import { ZH } from "../../ark_studio/web/js/i18n-zh.js";
import { createSessionStream } from "../../ark_studio/web/js/session-stream-model.js";
import {
  THROUGHPUT_STALL_MS,
  createLiveThroughputNode,
  createThroughputBadge,
  formatThroughputDuration,
  formatTpsNumber,
  formatTpsRate,
  pickThroughput,
  renderThroughputDetail,
  syncLiveThroughputNode,
  syncThroughputBadges,
  syncThroughputDetail,
  throughputDetailModel,
  throughputSignature,
  throughputTooltip,
  throughputViewModel,
} from "../../ark_studio/web/js/session-throughput.js";

function makeTranslator(dict) {
  return (key, vars) => {
    const raw = dict[key];
    assert.ok(raw !== undefined, `missing i18n key: ${key}`);
    if (!vars) return raw;
    return String(raw).replace(/\{(\w+)\}/g, (_, k) => (vars[k] !== undefined ? String(vars[k]) : `{${k}}`));
  };
}

const tEn = makeTranslator(EN);
const tZh = makeTranslator(ZH);

function makeEl(tag, attrs = {}, ...children) {
  const attributes = new Map();
  const el = {
    tagName: tag.toUpperCase(),
    className: attrs?.class || "",
    hidden: Boolean(attrs?.hidden),
    type: attrs?.type || "",
    title: attrs?.title || "",
    dataset: { ...(attrs?.dataset || {}) },
    onclick: attrs?.onclick || null,
    children: [],
    _text: "",
    get firstChild() { return this.children[0] || null; },
    get textContent() {
      if (!this.children.length) return this._text;
      return this._text + this.children.map((c) => c.textContent).join("");
    },
    set textContent(v) {
      this._text = String(v ?? "");
      this.children = [];
    },
    appendChild(child) {
      if (child == null || child === false) return child;
      if (typeof child === "string" || typeof child === "number") {
        this._text += String(child);
      } else {
        this.children.push(child);
      }
      return child;
    },
    removeChild(child) {
      const idx = this.children.indexOf(child);
      if (idx >= 0) this.children.splice(idx, 1);
      return child;
    },
    setAttribute(k, v) { attributes.set(k, String(v)); },
    getAttribute(k) { return attributes.get(k) ?? null; },
    matches(sel) {
      if (sel === "[data-tps-badge]") return Object.prototype.hasOwnProperty.call(this.dataset, "tpsBadge");
      if (sel === "[data-tps-detail]") return Object.prototype.hasOwnProperty.call(this.dataset, "tpsDetail");
      if (sel.startsWith(".")) return String(this.className || "").split(/\s+/).includes(sel.slice(1));
      return false;
    },
    querySelectorAll(sel) {
      const out = [];
      const walk = (node) => {
        for (const c of node.children || []) {
          if (c.matches?.(sel)) out.push(c);
          walk(c);
        }
      };
      walk(this);
      return out;
    },
    querySelector(sel) {
      return this.querySelectorAll(sel)[0] || null;
    },
  };
  for (const item of children.flat(Infinity)) {
    if (item == null || item === false) continue;
    el.appendChild(item);
  }
  return el;
}

const h = (tag, attrs, ...children) => makeEl(tag, attrs || {}, ...children);
const icon = (name, size) => makeEl("svg", { class: `icon ${size || ""}`.trim(), dataset: { icon: name } });

test("formatTpsNumber and formatTpsRate distinguish estimated (~) vs reported exact precision", () => {
  assert.equal(formatTpsNumber(0, "reported"), "");
  assert.equal(formatTpsNumber(-5, "estimated"), "");
  assert.equal(formatTpsNumber(68.4, "estimated"), "68");
  assert.equal(formatTpsNumber(4.26, "estimated"), "4.3");
  assert.equal(formatTpsNumber(64.24, "reported"), "64.2");
  assert.equal(formatTpsNumber(1240.6, "reported"), "1,241");

  assert.equal(formatTpsRate(68.4, "estimated", tEn), "~68 tok/s");
  assert.equal(formatTpsRate(64.24, "reported", tEn), "64.2 tok/s");
  assert.equal(formatTpsRate(68.4, "estimated", tZh), "~68 tok/s");
  assert.equal(formatTpsRate(64.24, "reported", tZh), "64.2 tok/s");
});

test("formatThroughputDuration handles ms, sub-10s, >=10s, and minutes", () => {
  assert.equal(formatThroughputDuration(0, tEn), "");
  assert.equal(formatThroughputDuration(420, tEn), "420 ms");
  assert.equal(formatThroughputDuration(1240, tEn), "1.24 s");
  assert.equal(formatThroughputDuration(14320, tEn), "14.3 s");
  assert.equal(formatThroughputDuration(125000, tEn), "2m 5s");
});

test("pickThroughput selects freshest non-null snapshot by updated_ms", () => {
  const older = { phase: "generating", live_tps: 40, updated_ms: 1000 };
  const newer = { phase: "generating", live_tps: 68, updated_ms: 2000 };
  assert.equal(pickThroughput(null, null), null);
  assert.equal(pickThroughput({ throughput: older }, null), older);
  assert.equal(pickThroughput(null, { throughput: newer }), newer);
  assert.equal(pickThroughput({ throughput: older }, { throughput: newer }), newer);
  assert.equal(pickThroughput({ throughput: newer }, { throughput: older }), newer);
});

test("throughputViewModel handles warm-up, live estimated/reported, stalled, tool frozen, and settled transitions", () => {
  // Idle with no rates -> hidden
  assert.equal(throughputViewModel({ phase: "idle" }, tEn), null);

  // Warm-up with no prior turn -> hidden
  assert.equal(throughputViewModel({ phase: "generating", live_tps: 0 }, tEn), null);

  // Warm-up with prior turn -> falls back to settled without live-row noise
  const warmup = throughputViewModel({ phase: "generating", live_tps: 0, last_turn_tps: 55.3, last_turn_source: "reported" }, tEn);
  assert.equal(warmup.mode, "settled");
  assert.equal(warmup.showInLiveRow, false);
  assert.equal(warmup.text, "55.3 tok/s");

  // Live Tier 1 estimated
  const liveEst = throughputViewModel({ phase: "generating", live_tps: 68.4, live_source: "estimated", stalled_ms: 0 }, tEn);
  assert.equal(liveEst.mode, "live-estimated");
  assert.equal(liveEst.showInLiveRow, true);
  assert.equal(liveEst.text, "~68 tok/s");

  // Live Tier 2 reported
  const liveRep = throughputViewModel({ phase: "generating", live_tps: 64.2, live_source: "reported", stalled_ms: 0 }, tEn);
  assert.equal(liveRep.mode, "live-reported");
  assert.equal(liveRep.showInLiveRow, true);
  assert.equal(liveRep.text, "64.2 tok/s");

  // Stalled > 5s
  const stalled = throughputViewModel({ phase: "generating", live_tps: 50, live_source: "estimated", stalled_ms: THROUGHPUT_STALL_MS + 2500 }, tEn);
  assert.equal(stalled.mode, "stalled");
  assert.equal(stalled.stalled, true);
  assert.equal(stalled.showInLiveRow, true);

  // Tool executing -> frozen
  const frozen = throughputViewModel({ phase: "tool_executing", live_tps: 68, live_source: "estimated", last_turn_tps: 50 }, tEn);
  assert.equal(frozen.mode, "frozen");
  assert.equal(frozen.showInLiveRow, false);
  assert.equal(frozen.text, "~68 tok/s");

  // Settled exact
  const settled = throughputViewModel({ phase: "settled", last_turn_tps: 64.2, last_turn_source: "reported", session_avg_tps: 59.1 }, tEn);
  assert.equal(settled.mode, "settled");
  assert.equal(settled.showInLiveRow, false);
  assert.equal(settled.text, "64.2 tok/s");
});

test("throughputDetailModel includes live/settled metrics, exact TTFT, tool wait split, calibration and partial notes", () => {
  const tp = {
    phase: "generating",
    live_tps: 72.1,
    live_source: "estimated",
    last_turn_tps: 64.2,
    last_turn_source: "reported",
    session_avg_tps: 61.5,
    session_source: "reported",
    ttft_ms: 820,
    ttft_exact: true,
    active_gen_ms: 14200,
    tool_wait_ms: 6300,
    calib_factor: 1.08,
    partial: true,
  };
  const detailEn = throughputDetailModel(tp, tEn);
  assert.equal(detailEn.rows.length, 5);
  assert.equal(detailEn.rows[0].value, "~72 tok/s");
  assert.equal(detailEn.rows[0].cls, "sw-tps-val-estimated");
  assert.equal(detailEn.rows[1].value, "64.2 tok/s");
  assert.equal(detailEn.rows[2].value, "61.5 tok/s");
  assert.equal(detailEn.rows[3].value, "820 ms");
  assert.equal(detailEn.rows[4].value, "14.2 s / 6.30 s");
  assert.match(detailEn.note, /1\.08/);
  assert.match(detailEn.note, /Partial turn/);

  const detailZh = throughputDetailModel({ ...tp, phase: "settled", live_tps: 0, partial: false }, tZh);
  assert.equal(detailZh.rows.length, 4);
  assert.match(detailZh.note, /仅计输出 token/);

  // Inexact TTFT is omitted
  const noTtft = throughputDetailModel({ phase: "settled", last_turn_tps: 40, ttft_ms: 500, ttft_exact: false }, tEn);
  assert.equal(noTtft.rows.some((r) => r.label === EN["session.tps.fact_ttft"]), false);
});

test("in-place DOM updaters mutate mounted badges, live row, and detail block without recreating elements", () => {
  let clicks = 0;
  const header = h("div", { class: "sw-head-status" });
  const composer = h("div", { class: "sw-composer-selectors" });
  const badge1 = createThroughputBadge(null, { h, icon, t: tEn, onClick: () => { clicks += 1; } });
  const badge2 = createThroughputBadge(null, { h, icon, t: tEn });
  header.appendChild(badge1);
  composer.appendChild(badge2);
  assert.equal(badge1.hidden, true);
  badge1.onclick();
  assert.equal(clicks, 1);

  const liveNode = h("span", { class: "sw-live-tps", hidden: true });
  const sideRoot = h("div", { class: "sw-side-body" });
  const detailBlock = renderThroughputDetail(null, { h, icon, t: tEn });
  sideRoot.appendChild(detailBlock);
  assert.equal(detailBlock.hidden, true);

  const liveTp = {
    phase: "generating",
    live_tps: 68.2,
    live_source: "estimated",
    active_gen_ms: 4200,
    calib_factor: 1.04,
    updated_ms: 100,
  };
  assert.equal(syncThroughputBadges([header, composer], liveTp, { t: tEn }), 2);
  assert.equal(header.children[0], badge1); // same DOM node, updated in place
  assert.equal(badge1.hidden, false);
  assert.equal(badge1.className, "sw-tps live-estimated");
  assert.equal(badge1.querySelector(".sw-tps-val").textContent, "~68 tok/s");
  // Redundant tick with identical signature skips DOM mutation
  assert.equal(syncThroughputBadges([header, composer], { ...liveTp, updated_ms: 200 }, { t: tEn }), 0);

  assert.equal(syncLiveThroughputNode(liveNode, liveTp, { t: tEn }), true);
  assert.equal(liveNode.hidden, false);
  assert.equal(liveNode.textContent, "· ~68 tok/s");
  assert.equal(syncLiveThroughputNode(liveNode, liveTp, { t: tEn }), false);

  const sidebarNode = createLiveThroughputNode(liveTp, { h, t: tZh });
  assert.ok(sidebarNode);
  assert.equal(sidebarNode.textContent, "· ~68 tok/s");

  assert.equal(syncThroughputDetail(sideRoot, liveTp, { h, icon, t: tEn }), true);
  assert.equal(detailBlock.hidden, false);
  assert.match(detailBlock.textContent, /~68 tok\/s/);

  // Transition to tool_executing: badge freezes, live row hides
  const frozenTp = { ...liveTp, phase: "tool_executing", tool_wait_ms: 1800, updated_ms: 300 };
  assert.equal(syncThroughputBadges([header, composer], frozenTp, { t: tEn }), 2);
  assert.equal(badge1.className, "sw-tps frozen");
  assert.equal(syncLiveThroughputNode(liveNode, frozenTp, { t: tEn }), true);
  assert.equal(liveNode.hidden, true);
  assert.equal(createLiveThroughputNode(frozenTp, { h, t: tEn }), null);

  // Transition to settled exact
  const settledTp = {
    phase: "settled",
    live_tps: 0,
    last_turn_tps: 64.2,
    last_turn_source: "reported",
    session_avg_tps: 64.2,
    session_source: "reported",
    ttft_ms: 910,
    ttft_exact: true,
    active_gen_ms: 8200,
    tool_wait_ms: 1800,
    updated_ms: 400,
  };
  assert.equal(syncThroughputBadges([header, composer], settledTp, { t: tEn }), 2);
  assert.equal(badge1.className, "sw-tps settled");
  assert.equal(badge1.querySelector(".sw-tps-val").textContent, "64.2 tok/s");
  assert.match(throughputTooltip(settledTp, throughputViewModel(settledTp, tEn), tEn), /TTFT 910 ms/);
  assert.ok(throughputSignature(settledTp) !== throughputSignature(frozenTp));
});

test("session-stream-model emits subscribeThroughput on unchanged:true without triggering transcript redraw", async () => {
  let call = 0;
  const stream = createSessionStream({
    listSessions: async () => ({ sessions: [], groups: [] }),
    fetchTranscript: async (_id, { known } = {}) => {
      call += 1;
      if (call === 1) {
        assert.equal(known, "");
        return {
          signature: "sig-1",
          offset: 0,
          items: [{ id: "1", kind: "assistant", text: "Hello" }],
          throughput: { phase: "generating", live_tps: 51, live_source: "estimated", updated_ms: 1000 },
        };
      }
      assert.equal(known, "sig-1");
      return {
        signature: "sig-1",
        unchanged: true,
        throughput: { phase: "generating", live_tps: 69, live_source: "estimated", updated_ms: 2600 },
      };
    },
    setTimer: () => 1,
    clearTimer: () => {},
  });

  const transcriptEvents = [];
  const throughputEvents = [];
  const offT = stream.subscribeTranscript("s1", (data) => transcriptEvents.push(data));
  const offP = stream.subscribeThroughput("s1", (tp) => throughputEvents.push(tp));

  const first = await stream.transcript("s1");
  assert.equal(transcriptEvents.length, 1);
  assert.equal(throughputEvents.length, 0);
  assert.equal(first.throughput.live_tps, 51);

  const second = await stream.transcript("s1");
  assert.equal(second, first); // cached transcript reference preserved
  assert.equal(transcriptEvents.length, 1); // no transcript redraw triggered
  assert.equal(throughputEvents.length, 1);
  assert.equal(throughputEvents[0].live_tps, 69);
  assert.equal(stream.cachedTranscript("s1").throughput.live_tps, 69);

  offT();
  offP();
});

test("all session.tps.* i18n keys exist in EN and ZH with matching placeholders", async () => {
  const src = await readFile(new URL("../../ark_studio/web/js/session-throughput.js", import.meta.url), "utf8");
  const referenced = [...new Set([...src.matchAll(/["'](session\.tps\.[^"']+)["']/g)].map((m) => m[1]))];
  assert.ok(referenced.length >= 20, `expected >= 20 session.tps.* keys, found ${referenced.length}`);
  const placeholders = (str) => [...new Set([...String(str).matchAll(/\{(\w+)\}/g)].map((m) => m[1]))].sort();
  for (const key of referenced) {
    assert.ok(key in EN, `missing EN key ${key}`);
    assert.ok(key in ZH, `missing ZH key ${key}`);
    assert.deepEqual(placeholders(EN[key]), placeholders(ZH[key]), `placeholder mismatch for ${key}`);
  }
});
