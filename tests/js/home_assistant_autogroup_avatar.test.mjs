// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import test from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

import {
  parseBoardFeed,
  parseProjectFallbackFeed,
  buildSimpleFeedItemSig,
  matchesChannel,
} from "../../ark_studio/web/js/simple-feed-model.js";

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const WEB_JS = path.resolve(__dirname, "../../ark_studio/web/js");

test("T-0367: app.js navigate() and navigatePluginTab() declare replace and openAssistantSidebar mounts/focuses", () => {
  const src = fs.readFileSync(path.join(WEB_JS, "app.js"), "utf8");
  assert.match(src, /function navigatePluginTab\([^)]*opts\s*=\s*null\)\s*\{\s*const replace\s*=/);
  assert.match(src, /function navigate\([^)]*opts\s*=\s*null\)\s*\{\s*const replace\s*=/);
  assert.match(src, /function openAssistantSidebar\(\)\s*\{[\s\S]*?mountSessionDock\(ctx,\s*\{\s*force:\s*true\s*\}\);[\s\S]*?focusSessionDock\(\);/);

  const wbSrc = fs.readFileSync(path.join(WEB_JS, "workbench.js"), "utf8");
  const immersiveSection = wbSrc.slice(wbSrc.indexOf("export function showView"), wbSrc.indexOf("export function revealView"));
  assert.match(immersiveSection, /onChange\?\.\(\{\s*previous:\s*layout,\s*layout,\s*reason:\s*`view:\$\{id\}`\s*\}\)/);
});

test("T-0368: parseBoardFeed preserves auto_group members, aggregates member media, and stays in acceptance channel", () => {
  const board = {
    projects: [
      {
        id: "prj_dev",
        name: "ARK_Develop",
        groups: {
          review: [
            {
              key: "u:T-0365",
              keys: ["u:T-0365", "u:F-0048"],
              kind: "auto_group",
              uid: "T-0365",
              type: "task",
              review_kind: "acceptance",
              title: "Message conveying report task",
              excerpt: "See F-0048",
              by: "agent:MasterYip",
              by_label: "MasterYip/ARK_Develop",
              since: "2026-12-06T13:45:00Z",
              count: 2,
              new: true,
              media_count: 1,
              members: [
                { uid: "T-0365", type: "task", title: "Message conveying report task", status: "review", review_kind: "acceptance", media_count: 0 },
                { uid: "F-0048", type: "artifact", title: "Routing Architecture Report", status: "review", review_kind: "acceptance", review_note: "Check diagram", media_count: 1 },
              ],
            },
          ],
          decision: [
            {
              key: "u:D-0206",
              keys: ["u:D-0206"],
              kind: "decision",
              uid: "D-0206",
              type: "decision",
              title: "Approve 12 GPU-h?",
              assignee: "MasterYip",
              by: "agent:MasterYip",
              by_label: "MasterYip/WM-HOI",
              since: "2026-12-06T13:50:00Z",
              new: true,
            },
          ],
        },
      },
    ],
  };

  const needsLookup = new Map([
    [
      "prj_dev\nF-0048",
      {
        uid: "F-0048",
        review_note: "Check diagram",
        media_count: 1,
        media: [{ id: 1448, kind: "image", is_image: true, raw_url: "/api/media/1448/raw", caption: "Architecture" }],
      },
    ],
  ]);

  const items = parseBoardFeed(board, { currentProjectId: "prj_dev", needsLookup });
  const grouped = items.find((it) => it.uid === "T-0365");
  assert.ok(grouped, "auto_group item present");
  assert.equal(grouped.isAutoGroup, true);
  assert.equal(grouped.members.length, 2);
  assert.equal(grouped.members[1].uid, "F-0048");
  assert.ok(grouped.media.length >= 1, "aggregated media from member F-0048");
  assert.equal(grouped.mediaCount, 1);
  assert.equal(matchesChannel(grouped, "all"), true);
  assert.equal(matchesChannel(grouped, "acceptance"), true);

  const decision = items.find((it) => it.uid === "D-0206");
  assert.ok(decision, "decision item present");
  assert.equal(decision.authorLabel, "MasterYip/WM-HOI");
  assert.equal(decision.authorIsAgent, true);
});

test("T-0369: agentAvatar renders letter initials with stable hue and no human photo or userAvatar repaint hook", async () => {
  // Minimal DOM + location + localStorage stub for users.js / i18n.js in Node
  const prevDoc = globalThis.document;
  const prevLoc = globalThis.location;
  const prevLS = globalThis.localStorage;
  const prevNode = globalThis.Node;
  globalThis.Node = class {};
  globalThis.location = { href: "http://127.0.0.1/", search: "", pathname: "/", origin: "http://127.0.0.1" };
  globalThis.localStorage = { getItem: () => null, setItem: () => {}, removeItem: () => {} };
  globalThis.document = {
    baseURI: "http://127.0.0.1/",
    documentElement: { lang: "en", dataset: {} },
    createElement(tag) {
      const el = {
        tagName: tag.toUpperCase(),
        className: "",
        dataset: {},
        attrs: {},
        style: { setProperty(k, v) { this[k] = v; } },
        children: [],
        setAttribute(k, v) { this.attrs[k] = v; if (k === "class") this.className = v; },
        appendChild(c) { this.children.push(c); return c; },
      };
      return el;
    },
    createTextNode(text) { return { nodeType: 3, textContent: String(text) }; },
  };
  try {
    const { agentAvatar } = await import("../../ark_studio/web/js/users.js");
    const el = agentAvatar("MasterYip/WM-HOI", { size: "xs", cls: "sf-submitter-avatar", title: false });
    assert.equal(el.children[0].textContent, "WH");
    assert.match(el.className, /is-agent-avatar/);
    assert.equal(el.dataset.userAvatar, undefined, "must not bind human userAvatar repaint hook");
    assert.match(el.style["--user-color"], /^hsl\(\d+ 55% 45%\)$/);

    const el2 = agentAvatar("MasterYip/ARK_Develop", { size: "xs" });
    assert.equal(el2.children[0].textContent, "AD");
    assert.notEqual(el.style["--user-color"], el2.style["--user-color"]);
  } finally {
    globalThis.document = prevDoc;
    globalThis.location = prevLoc;
    globalThis.localStorage = prevLS;
    globalThis.Node = prevNode;
  }
});

test("T-0370: simple-home removes statusPill from search topbar and stabilizes scroll during search", () => {
  const src = fs.readFileSync(path.join(WEB_JS, "views/simple-home.js"), "utf8");
  const topBarSlice = src.slice(src.indexOf("const topBar = h("), src.indexOf("const projectBar = h("));
  assert.doesNotMatch(topBarSlice, /\bstatusPill\b/, "statusPill must be removed from search topbar");
  assert.match(src, /feedHost\.style\.minHeight\s*=/, "search minHeight floor locks scroll position");

  const css = fs.readFileSync(path.resolve(__dirname, "../../ark_studio/web/css/app.css"), "utf8");
  assert.match(css, /\.sf-body\{[^}]*overflow-anchor:none/, "sf-body disables native scroll anchoring");
});

test("T-0378: project-switch fallback reads review_by/created_by as agent and buildSimpleFeedItemSig invalidates on submitter hydration", () => {
  const fallback = parseProjectFallbackFeed({
    project: { id: "prj_dev", name: "ARK_Develop" },
    needsYou: [
      {
        uid: "F-0032",
        type: "artifact",
        kind: "review",
        status: "review",
        review_kind: "acceptance",
        title: "MasterYip/qz-gpu-worker delivery",
        assignee: "MasterYip",
        assignee_effective: "MasterYip",
        review_by: "agent:MasterYip",
        updated_at: "2026-12-06T12:00:00Z",
        comments: 1,
        media_count: 2,
      },
      {
        uid: "RG-10",
        type: "review_group",
        kind: "review_group",
        status: "review",
        review_kind: "acceptance",
        title: "Batch review",
        created_by: "agent:MasterYip",
        updated_at: "2026-12-06T12:05:00Z",
      },
    ],
  });
  const f32Fallback = fallback.find((it) => it.uid === "F-0032");
  assert.ok(f32Fallback, "fallback item F-0032 parsed");
  assert.equal(f32Fallback.authorIsAgent, true, "review_by agent:* must not fall back to human avatar");
  assert.equal(f32Fallback.authorLabel, "agent:MasterYip");

  const rgFallback = fallback.find((it) => it.uid === "RG-10");
  assert.ok(rgFallback, "fallback review_group RG-10 parsed");
  assert.equal(rgFallback.authorIsAgent, true, "created_by agent:* must render as agent");

  // Simulate /api/me/board hydration arriving with identical unread/comments/media/updatedAt
  // but enriched by_label ("MasterYip/ARK_Develop").
  const boardItems = parseBoardFeed({
    projects: [
      {
        id: "prj_dev",
        name: "ARK_Develop",
        groups: {
          review: [
            {
              key: "u:F-0032",
              keys: ["u:F-0032"],
              kind: "review",
              uid: "F-0032",
              type: "artifact",
              review_kind: "acceptance",
              title: "MasterYip/qz-gpu-worker delivery",
              assignee: "MasterYip",
              by: "agent:MasterYip",
              by_label: "MasterYip/ARK_Develop",
              since: "2026-12-06T12:00:00Z",
              new: false,
              comments: 1,
              media_count: 2,
            },
          ],
        },
      },
    ],
  }, { currentProjectId: "prj_dev" });
  const f32Board = boardItems.find((it) => it.uid === "F-0032");
  assert.ok(f32Board, "board item F-0032 parsed");
  assert.equal(f32Board.authorLabel, "MasterYip/ARK_Develop");
  assert.equal(f32Board.authorIsAgent, true);

  const sigFallback = buildSimpleFeedItemSig(f32Fallback);
  const sigBoard = buildSimpleFeedItemSig(f32Board);
  assert.notEqual(sigFallback, sigBoard, "body signature MUST change when submitter label hydrates from fallback to board");

  // Also verify signature changes when transitioning from legacy human fallback to agent.
  const humanFallback = { ...f32Board, authorLabel: "MasterYip", authorIsAgent: false };
  assert.notEqual(buildSimpleFeedItemSig(humanFallback), sigBoard, "body signature MUST change when authorIsAgent flips false -> true");

  const homeSrc = fs.readFileSync(path.join(WEB_JS, "views/simple-home.js"), "utf8");
  assert.match(homeSrc, /buildSimpleFeedItemSig\(/, "simple-home buildBodySig must delegate to buildSimpleFeedItemSig");
  assert.match(homeSrc, /authorByKey/, "simple-home viewState caches hydrated submitter metadata across project switches");
});
