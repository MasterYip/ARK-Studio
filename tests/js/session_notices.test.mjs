// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: node --experimental-vm-modules --test tests/js/session_notices.test.mjs
// Finished sessions: the list dots (session-model.js shownStatus), the
// bubbles of Execute and Runs and what to notify (session-notices-model.js).
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import test from "node:test";
import vm from "node:vm";

import {
  agentQuestionEntries, clearsOnView, freshNotices, noticeAction, noticeBubble, noticeItems, noticeKeys, noticePrefs,
  noticeText, unseenById,
} from "../../ark_studio/web/js/session-notices-model.js";

async function loadSessionModel() {
  const source = await readFile(new URL("../../ark_studio/web/js/session-model.js", import.meta.url), "utf8");
  const module = new vm.SourceTextModule(source, { identifier: "session-model.js" });
  await module.link(() => { throw new Error("session-model must stay dependency-free"); });
  await module.evaluate();
  return module.namespace;
}
const model = await loadSessionModel();
const read = (p) => readFile(new URL(`../../${p}`, import.meta.url), "utf8");

const zh = {
  "session.notice.done": "{name} 已完成一轮，等待你回复",
  "session.notice.error": "{name} 出错停止：{reason}",
  "session.notice.error_title": "{name} 出错停止",
  "session.notice.error_unknown": "未知错误",
  "session.notice.waiting": "{name} 等你回复：{question}",
  "session.notice.waiting_title": "{name} 等你回复",
};
const t = (key, vars = {}) => (zh[key] || key).replace(/\{(\w+)\}/g, (_, k) => vars[k] ?? "");

test("dots: running (accent, pulsing), done (green), errored (red), ended (grey)", () => {
  const stream = (status, extra = {}) => ({ id: "s", status, capabilities: { stream_input: true }, ...extra });
  const done = { at: "2026-11-26T10:00:00+00:00", outcome: "done", reason: "" };
  const failed = { at: "2026-11-26T10:00:00+00:00", outcome: "error", reason: "API Error: 529" };
  assert.equal(model.shownStatus(stream("running", { turn_end: done })), "running", "a new turn runs");
  assert.equal(model.shownStatus(stream("starting")), "starting");
  assert.equal(model.shownStatus(stream("idle", { turn_end: done })), "done");
  assert.equal(model.shownStatus(stream("idle")), "done", "waiting after a turn from before turn_end");
  assert.equal(model.shownStatus(stream("idle", { turn_end: failed })), "errored");
  assert.equal(model.shownStatus(stream("idle", { turn_end: done, busy: { subagents: 1, background: 0 } })), "running",
    "sub-agents still run: not finished");
  // One-shot turns (Codex) end with the process.
  assert.equal(model.shownStatus({ id: "c", status: "stopped", exit_code: 0, turn_end: done }), "done");
  assert.equal(model.shownStatus({ id: "c", status: "stopped", exit_code: 0 }), "standby", "clean exit without turn_end is standby");
  assert.equal(model.shownStatus({ id: "c", status: "stopped", exit_code: null }), "stopped", "stopped by the person");
  assert.equal(model.shownStatus({ id: "c", status: "stopped", user_ended: true, exit_code: 0, turn_end: done }), "stopped", "manually stopped overrides done");
  assert.equal(model.shownStatus({ id: "c", status: "stopped", closed: true, turn_end: done }), "stopped", "closed");
  assert.equal(model.shownStatus({ id: "c", status: "errored", turn_end: failed }), "errored");
  assert.equal(model.shownStatus({ id: "c", status: "stopped", turn_end: { ...failed, reason: "ARK restarted" } }), "errored");
  assert.equal(model.finishOutcome({ turn_end: { outcome: "odd" } }), "");
  // The header label follows the dot.
  assert.equal(model.sessionHeaderModel(stream("idle", { turn_end: done })).state, "done");
  assert.equal(model.headerStateKey("done"), "tasks.status.done");
  assert.equal(model.headerStateKey("standby"), "tasks.status.standby");
});

test("the CSS gives each state its colour", async () => {
  const css = await read("ark_studio/web/css/app.css");
  assert.match(css, /\.sw-dot\.running\{background:var\(--accent\)/);
  assert.match(css, /\.sw-dot\.done\{background:var\(--green\)/);
  assert.match(css, /\.sw-dot\.errored\{background:var\(--red\)/);
  assert.match(css, /\.sw-dot\.running,\.sw-dot\.starting\{animation:swpulse/);
  assert.match(css, /\.tab-badge\.session-badge\.error\{background:var\(--sem-error-solid\)/);
  for (const lang of ["en", "zh"]) {
    const text = await read(`ark_studio/web/js/i18n-${lang}.js`);
    for (const key of ["tasks.status.done", "tasks.status.standby", "session.notice.done", "session.notice.error", "session.notice.bubble",
      "settings.notify.done", "settings.notify.error", "settings.notify.done_unread", "settings.notify.show_done_unread"]) {
      assert.ok(text.includes(`"${key}"`), `${lang} ${key}`);
    }
  }
});

test("bubbles: hidden without notices, orange for finished, red once one failed", () => {
  assert.deepEqual(noticeBubble([]), { n: 0, errors: 0, waiting: 0, done: 0, state: "none", text: "0" });
  const items = noticeItems({ items: [
    { id: "s_a", title: "WM-HOI", outcome: "done", at: "2026-11-26T10:00:00+00:00" },
    { id: "s_b", title: "SandBox", outcome: "done", at: "2026-11-26T10:01:00+00:00" },
    { id: "s_x", outcome: "odd" }, { outcome: "done" }, null,
  ] });
  assert.equal(items.length, 2, "unknown outcomes and rows without an id are dropped");
  assert.deepEqual(noticeBubble(items), { n: 2, errors: 0, waiting: 0, done: 2, state: "new", text: "2" });
  const withError = [...items, { id: "s_c", title: "Survey", outcome: "error", at: "2026-11-26T10:02:00+00:00", reason: "API Error" }];
  assert.deepEqual(noticeBubble(withError), { n: 3, errors: 1, waiting: 0, done: 2, state: "error", text: "3" });
  assert.equal(noticeBubble(Array.from({ length: 120 }, (_, i) => ({ id: `s_${i}`, outcome: "done" }))).text, "99+");
  const unseen = unseenById(withError);
  assert.equal(unseen.get("s_a"), "done");
  assert.equal(unseen.get("s_c"), "error");
  assert.equal(unseen.has("s_zz"), false);
  assert.deepEqual(noticePrefs({}), { done: true, error: true, waiting: true, done_unread: false, show_done_unread: false }, "done_unread & show_done_unread default off");
  assert.deepEqual(noticePrefs({ prefs: { done: false } }), { done: false, error: true, waiting: true, done_unread: false, show_done_unread: false });
  assert.deepEqual(noticePrefs({ prefs: { waiting: false, done_unread: true, show_done_unread: true } }), { done: true, error: true, waiting: false, done_unread: true, show_done_unread: true });
  assert.deepEqual(noticeBubble(withError, { done_unread: false }), { n: 1, errors: 1, waiting: 0, done: 0, state: "error", text: "1" });
  assert.deepEqual(noticeBubble(withError, { done_unread: true }), { n: 3, errors: 1, waiting: 0, done: 2, state: "error", text: "3" });
});

test("waiting on you: amber dot, counted in the bubble, kept when viewed, own switch and text", async () => {
  const stream = { id: "s", status: "idle", capabilities: { stream_input: true },
    turn_end: { at: "2026-11-28T10:00:00+00:00", outcome: "waiting", reason: "should I release it?" } };
  assert.equal(model.finishOutcome(stream), "waiting");
  assert.equal(model.shownStatus(stream), "waiting");
  assert.equal(model.shownStatus({ ...stream, status: "stopped", exit_code: 0 }), "waiting", "one-shot turn");
  assert.equal(model.shownStatus({ ...stream, status: "running", turn_state: "running" }), "running", "answered: a new turn runs");
  const css = await read("ark_studio/web/css/app.css");
  assert.match(css, /\.sw-dot\.waiting\{background:var\(--amber\)/);
  assert.match(css, /\.sw-unseen-dot\.waiting\{background:var\(--sem-unread\)/);
  for (const lang of ["en", "zh"]) {
    const text = await read(`ark_studio/web/js/i18n-${lang}.js`);
    for (const key of ["tasks.status.waiting", "session.notice.waiting", "session.notice.waiting_title", "session.notice.unseen_waiting",
      "settings.notify.waiting", "settings.notify.waiting_hint", "needs.agent_q.title", "needs.agent_q.decisions"]) {
      assert.ok(text.includes(`"${key}"`), `${lang} ${key}`);
    }
  }
  assert.match(await read("ark_studio/web/js/i18n-zh.js"), /"settings\.notify\.waiting": "等待回复提醒"/);
  assert.match(await read("ark_studio/web/js/i18n-zh.js"), /"tasks\.status\.waiting": "等你回复"/);

  const items = noticeItems({ items: [
    { id: "s_w", title: "WM-HOI", outcome: "waiting", at: "2", reason: "Q-0005: 4 questions",
      questions: ["2.1.10: should I release it?", "", "merge the duplicate folder?"], decisions: [{ uid: "D-0012", title: "Release?", open: true }, { title: "no uid" }] },
    { id: "s_d", title: "Done", outcome: "done", at: "1" },
  ] });
  assert.deepEqual(items[0].questions, ["2.1.10: should I release it?", "merge the duplicate folder?"]);
  assert.deepEqual(items[0].decisions, [{ uid: "D-0012", title: "Release?", open: true }]);
  assert.equal(items[1].questions, undefined, "only waiting items carry questions");
  assert.deepEqual(noticeBubble(items), { n: 2, errors: 0, waiting: 1, done: 1, state: "new", text: "2" });
  assert.equal(unseenById(items).get("s_w"), "waiting");

  assert.equal(clearsOnView(items[0]), false, "viewing does not clear a question");
  assert.equal(clearsOnView(items[1]), true);
  assert.equal(noticeAction(items[0], { viewing: "s_w" }), "", "on screen: neither notified nor marked");
  assert.equal(noticeAction(items[0], { focused: false }), "system");
  assert.equal(noticeAction(items[0], { prefs: { done: true, error: true, waiting: false } }), "", "waiting alerts off");
  assert.equal(noticeAction(items[0], { prefs: { done: false, error: true, waiting: true } }), "toast", "own switch");
  assert.deepEqual(noticeText(items[0], t), { title: "WM-HOI 等你回复", body: "2.1.10: should I release it?",
    line: "WM-HOI 等你回复：2.1.10: should I release it?" });
  assert.equal(noticeText({ id: "s_x", outcome: "waiting", reason: "ok?" }, t).line, "s_x 等你回复：ok?");
});

test("Home item model: omits sessions already covered by open Home decisions, keeps direct chat questions", () => {
  const items = noticeItems({ items: [
    { id: "s_a", title: "WM-HOI", outcome: "waiting", at: "3", reason: "r", questions: ["q1?", "q2?", "q3?", "q4?", "q5?", "q6?"] },
    { id: "s_b", title: "", outcome: "waiting", at: "2", reason: "only the reason?" },
    { id: "s_c", title: "Linked", outcome: "waiting", at: "1", questions: ["q?"],
      decisions: [{ uid: "D-0001", title: "A", open: true }, { uid: "D-0002", title: "B", open: false }] },
    { id: "s_d", title: "Answered", outcome: "waiting", at: "1", questions: ["still asks?"],
      decisions: [{ uid: "D-0003", title: "C", open: false }] },
    { id: "s_e", title: "Done", outcome: "done", at: "1" },
  ] });
  const entries = agentQuestionEntries(items);
  assert.deepEqual(entries.map((e) => e.id), ["s_a", "s_b", "s_d"], "open Home decisions suppress duplicate waiting cards");
  assert.deepEqual(entries[0].questions, ["q1?", "q2?", "q3?", "q4?", "q5?"], "up to five lines");
  assert.equal(entries[1].title, "s_b");
  assert.deepEqual(entries[1].questions, ["only the reason?"]);
  assert.deepEqual(entries[2].questions, ["still asks?"], "decisions already answered: direct questions still show");
  assert.deepEqual(entries[2].decisions, []);
});

test("only new finishes notify; the first reply of a project only records", () => {
  const a = { id: "s_a", outcome: "done", at: "1" };
  const b = { id: "s_b", outcome: "error", at: "2", reason: "API Error: 529" };
  assert.deepEqual(freshNotices(null, [a, b]), []);
  const known = noticeKeys([a]);
  assert.deepEqual(freshNotices(known, [a, b]), [b]);
  assert.deepEqual(freshNotices(known, [{ ...a, at: "3" }]), [{ ...a, at: "3" }], "a later finish of the same session is new");
});

test("what to do with a new finish: seen when on screen, toast with focus, system notification without", () => {
  const done = { id: "s_a", outcome: "done", at: "1" };
  const failed = { id: "s_b", outcome: "error", at: "1" };
  const doneOn = { done: true, error: true, waiting: true, done_unread: true, show_done_unread: true };
  assert.equal(noticeAction(done, { viewing: "s_a" }), "seen", "the person is looking at it: no notification");
  assert.equal(noticeAction(done, { viewing: "s_a", visible: false }), "", "default done_unread/show_done_unread off mutes done alerts");
  assert.equal(noticeAction(done, { prefs: doneOn, viewing: "s_a", visible: false }), "system", "in a hidden tab it notifies when opted in");
  assert.equal(noticeAction(done, { prefs: doneOn, viewing: "s_b" }), "toast");
  assert.equal(noticeAction(done, { prefs: doneOn, focused: false }), "system");
  assert.equal(noticeAction(done, { prefs: { done: false, error: true } }), "", "finished alerts off");
  assert.equal(noticeAction(failed, { prefs: { done: false, error: true }, focused: false }), "system", "errors still notify");
  assert.equal(noticeAction(failed, { prefs: { done: true, error: false } }), "", "error alerts off");
});

test("notification text", () => {
  assert.deepEqual(noticeText({ id: "s_a", title: "WM-HOI", outcome: "done" }, t),
    { title: "WM-HOI 已完成一轮，等待你回复", body: "", line: "WM-HOI 已完成一轮，等待你回复" });
  assert.deepEqual(noticeText({ id: "s_b", title: "SandBox", outcome: "error", reason: "API Error: 529 overloaded" }, t),
    { title: "SandBox 出错停止", body: "API Error: 529 overloaded", line: "SandBox 出错停止：API Error: 529 overloaded" });
  assert.equal(noticeText({ id: "s_c", title: "", outcome: "error" }, t).line, "s_c 出错停止：未知错误");
});

test("the desktop app may show them: command, permission and bridge", async () => {
  const lib = await read("ark_studio/desktop/src-tauri/src/lib.rs");
  const server = lib.slice(lib.indexOf("const SERVER_PERMISSIONS: &[&str] = &["), lib.indexOf("];", lib.indexOf("const SERVER_PERMISSIONS")));
  assert.ok(server.includes('"allow-show-notification"'));
  assert.ok(lib.includes("            show_notification,"));
  assert.ok((await read("ark_studio/desktop/src-tauri/build.rs")).includes('"show_notification"'));
  assert.match(await read("ark_studio/desktop/src-tauri/src/shell.js"), /notify: function \(title, body\)/);
  const sw = await read("ark_studio/web/sw.js");
  for (const f of ["session-notices.js", "session-notices-model.js", "session-notices-panel.js", "agent-questions-ui.js"]) {
    assert.ok(sw.includes(`./js/${f}`), f);
  }
});
