// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import test from "node:test";
import { isImeComposing, trackImeComposition } from "../../ark_studio/web/js/ime-guard.js";
import { composerKeyAction } from "../../ark_studio/web/js/session-sidebar-model.js";

test("isImeComposing blocks isComposing, keyCode/which 229, active composition, and macOS WKWebView compositionend grace window", () => {
  let clock = 1000;
  const now = () => clock;
  const listeners = {};
  const fakeInput = { addEventListener: (type, fn) => { listeners[type] = fn; } };
  const state = trackImeComposition(fakeInput, { now });

  // Normal Enter sends cleanly.
  assert.equal(isImeComposing({ key: "Enter", isComposing: false, keyCode: 13 }, state, { now }), false);

  // Standard IME flags.
  assert.equal(isImeComposing({ key: "Enter", isComposing: true, keyCode: 13 }, state, { now }), true);
  assert.equal(isImeComposing({ key: "Enter", isComposing: false, keyCode: 229 }, state, { now }), true);
  assert.equal(isImeComposing({ key: "Enter", isComposing: false, which: 229 }, state, { now }), true);

  // macOS Safari / WKWebView: compositionstart -> compositionend -> immediate keydown(Enter, isComposing=false, keyCode=13).
  listeners.compositionstart();
  assert.equal(isImeComposing({ key: "Enter", isComposing: false, keyCode: 13 }, state, { now }), true);
  clock = 1050;
  listeners.compositionend();
  clock = 1065; // 15ms after compositionend: still blocked so Pinyin commit never submits.
  assert.equal(isImeComposing({ key: "Enter", isComposing: false, keyCode: 13 }, state, { now }), true);
  clock = 1150; // 100ms after compositionend: next real Enter submits normally.
  assert.equal(isImeComposing({ key: "Enter", isComposing: false, keyCode: 13 }, state, { now }), false);
});

test("session-sidebar-model composerKeyAction aligns with IME composition guard", () => {
  let clock = 2000;
  const now = () => clock;
  const imeState = { composing: false, endedAt: 1980 };
  assert.equal(composerKeyAction({ key: "Enter", isComposing: false, keyCode: 13 }, { imeState, now }), null);
  assert.equal(composerKeyAction({ key: "Enter", isComposing: false, which: 229 }, { now }), null);
  clock = 2200;
  assert.equal(composerKeyAction({ key: "Enter", isComposing: false, keyCode: 13 }, { imeState, now }), "send");
  assert.equal(composerKeyAction({ key: "Enter", shiftKey: true, isComposing: false, keyCode: 13 }, { imeState, now }), "newline");
});

test("assistant-composer, agent-conversation, simple-home, components, comments, needs-ui, and sw.js wire ime-guard consistently", async () => {
  const [assistantSrc, convSrc, homeSrc, compSrc, commentsSrc, needsSrc, swSrc] = await Promise.all([
    readFile(new URL("../../ark_studio/web/js/assistant-composer.js", import.meta.url), "utf8"),
    readFile(new URL("../../ark_studio/web/js/agent-conversation.js", import.meta.url), "utf8"),
    readFile(new URL("../../ark_studio/web/js/views/simple-home.js", import.meta.url), "utf8"),
    readFile(new URL("../../ark_studio/web/js/components.js", import.meta.url), "utf8"),
    readFile(new URL("../../ark_studio/web/js/comments.js", import.meta.url), "utf8"),
    readFile(new URL("../../ark_studio/web/js/needs-ui.js", import.meta.url), "utf8"),
    readFile(new URL("../../ark_studio/web/sw.js", import.meta.url), "utf8"),
  ]);
  assert.match(assistantSrc, /const imeState = trackImeComposition\(input\);/);
  assert.match(assistantSrc, /if \(event\.key === "Enter" && !event\.shiftKey && !isImeComposing\(event, imeState\)\)/);
  assert.match(convSrc, /const imeState = trackImeComposition\(input\);/);
  assert.match(convSrc, /if \(event\.key === "Enter" && !event\.shiftKey && !isImeComposing\(event, imeState\)\)/);
  assert.match(homeSrc, /if \(e\.key === "Enter" && !isImeComposing\(e\)\)/);
  assert.match(homeSrc, /if \(e\.key === "Enter" && !e\.shiftKey && !isImeComposing\(e, imeState\)\)/);
  assert.match(compSrc, /enterConfirm && e\.key === "Enter" && !e\.shiftKey && !isImeComposing\(e, modalIme\)/);
  assert.match(commentsSrc, /!isImeComposing\(event, inputIme\)/);
  assert.match(commentsSrc, /!isImeComposing\(event, areaIme\)/);
  assert.match(needsSrc, /!isImeComposing\(event\)/);
  assert.match(swSrc, /"\.\/js\/ime-guard\.js"/);
});
