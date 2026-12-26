// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Regression tests for T-0529: Review Group comment panel unified with the
// standard Unit comment panel (`comments.js`), full Markdown rendering, no
// 5-comment truncation, and review-group API routing (post + resolve/reopen).
// Run: NODE_OPTIONS=--experimental-vm-modules node --test tests/js/review_group_comments_unified.test.mjs

import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import test from "node:test";
import vm from "node:vm";

const WEB = new URL("../../ark_studio/web/", import.meta.url);
const readWeb = (rel) => readFile(new URL(rel, WEB), "utf8");

// Minimal DOM implementation sufficient to mount `commentsSection` and
// `reviewGroupCommentsSection` and inspect rendered Markdown elements & events.
function makeDom() {
  class FakeEvent {
    constructor(type, init = {}) {
      this.type = type;
      this.bubbles = Boolean(init.bubbles);
      this.detail = init.detail;
      this.defaultPrevented = false;
      this.propagationStopped = false;
    }
    preventDefault() { this.defaultPrevented = true; }
    stopPropagation() { this.propagationStopped = true; }
  }

  class FakeTextNode {
    constructor(text) { this.nodeType = 3; this.nodeValue = String(text); this.parentElement = null; }
    get textContent() { return this.nodeValue; }
    set textContent(v) { this.nodeValue = String(v); }
  }

  class FakeClassList {
    constructor(el) { this.el = el; this.set = new Set(); }
    _sync() { this.el._className = [...this.set].join(" "); }
    setFromString(str) {
      this.set = new Set(String(str || "").trim().split(/\s+/).filter(Boolean));
      this._sync();
    }
    add(...cls) { for (const c of cls) if (c) this.set.add(c); this._sync(); }
    remove(...cls) { for (const c of cls) this.set.delete(c); this._sync(); }
    contains(c) { return this.set.has(c); }
    toggle(c, force) {
      const next = force === undefined ? !this.set.has(c) : Boolean(force);
      if (next) this.set.add(c); else this.set.delete(c);
      this._sync();
      return next;
    }
  }

  class FakeElement {
    constructor(tag) {
      this.nodeType = 1;
      this.tagName = String(tag).toUpperCase();
      this.children = [];
      this.childNodes = [];
      this.attributes = new Map();
      this.dataset = {};
      this.style = {};
      this.listeners = new Map();
      this.classList = new FakeClassList(this);
      this._className = "";
      this.parentElement = null;
      this.value = "";
      this.disabled = false;
      this.hidden = false;
      this.focused = false;
      this.isConnected = true;
    }
    get className() { return this._className; }
    set className(v) { this.classList.setFromString(v); }
    get firstChild() { return this.childNodes[0] || null; }
    setAttribute(k, v) {
      const val = String(v);
      this.attributes.set(k, val);
      if (k === "class") this.className = val;
      if (k.startsWith("data-")) {
        const key = k.slice(5).replace(/-([a-z])/g, (_, ch) => ch.toUpperCase());
        this.dataset[key] = val;
      }
    }
    getAttribute(k) { return this.attributes.has(k) ? this.attributes.get(k) : null; }
    hasAttribute(k) { return this.attributes.has(k); }
    removeAttribute(k) { this.attributes.delete(k); }
    appendChild(node) {
      if (!node) return node;
      node.parentElement = this;
      this.childNodes.push(node);
      if (node.nodeType === 1) this.children.push(node);
      return node;
    }
    append(...nodes) {
      for (const n of nodes) {
        if (n == null || n === false) continue;
        this.appendChild(typeof n === "string" ? new FakeTextNode(n) : n);
      }
    }
    remove() {
      if (!this.parentElement) return;
      this.parentElement.childNodes = this.parentElement.childNodes.filter((n) => n !== this);
      this.parentElement.children = this.parentElement.children.filter((n) => n !== this);
      this.parentElement = null;
      this.isConnected = false;
    }
    addEventListener(type, fn) {
      if (!this.listeners.has(type)) this.listeners.set(type, []);
      this.listeners.get(type).push(fn);
    }
    removeEventListener(type, fn) {
      const list = this.listeners.get(type) || [];
      this.listeners.set(type, list.filter((f) => f !== fn));
    }
    dispatchEvent(ev) {
      ev.target = ev.target || this;
      ev.currentTarget = this;
      const prop = this[`on${ev.type}`];
      if (typeof prop === "function") prop(ev);
      for (const fn of [...(this.listeners.get(ev.type) || [])]) fn(ev);
      return !ev.defaultPrevented;
    }
    click() { return this.dispatchEvent(new FakeEvent("click", { bubbles: true })); }
    focus() { this.focused = true; }
    getBoundingClientRect() { return { top: 0, left: 0, width: 400, height: 120, bottom: 120 }; }
    get textContent() { return this.childNodes.map((n) => n.textContent).join(""); }
    set textContent(v) {
      this.childNodes = [];
      this.children = [];
      if (v !== "" && v != null) this.appendChild(new FakeTextNode(v));
    }
    matches(sel) {
      const parts = sel.split(",").map((s) => s.trim()).filter(Boolean);
      const matchSingle = (el, single) => {
        let rest = single;
        const attrRe = /\[([^\]=]+)(?:="([^"]*)")?\]/g;
        let m;
        while ((m = attrRe.exec(single))) {
          const attrVal = el.getAttribute(m[1]);
          if (m[2] !== undefined) {
            if (attrVal !== m[2]) return false;
          } else if (attrVal === null) {
            return false;
          }
        }
        rest = rest.replace(attrRe, "");
        const classes = [...rest.matchAll(/\.([a-zA-Z0-9_-]+)/g)].map((x) => x[1]);
        const tag = rest.replace(/\.[a-zA-Z0-9_-]+/g, "").trim();
        if (tag && el.tagName !== tag.toUpperCase()) return false;
        return classes.every((c) => el.classList.contains(c));
      };
      return parts.some((part) => {
        const chain = part.split(/\s+/).filter(Boolean);
        if (!matchSingle(this, chain.at(-1))) return false;
        let cur = this.parentElement;
        for (let i = chain.length - 2; i >= 0; i -= 1) {
          while (cur && !matchSingle(cur, chain[i])) cur = cur.parentElement;
          if (!cur) return false;
          cur = cur.parentElement;
        }
        return true;
      });
    }
    querySelectorAll(sel) {
      const out = [];
      const walk = (el) => {
        for (const child of el.children) {
          if (child.matches(sel)) out.push(child);
          walk(child);
        }
      };
      walk(this);
      return out;
    }
    querySelector(sel) { return this.querySelectorAll(sel)[0] || null; }
  }

  const document = {
    createElement: (tag) => new FakeElement(tag),
    createTextNode: (text) => new FakeTextNode(text),
    dispatchEvent: () => true,
  };
  const windowEvents = [];
  const window = {
    document,
    dispatchEvent: (ev) => { windowEvents.push(ev); return true; },
    addEventListener: () => {},
    removeEventListener: () => {},
    getComputedStyle: () => ({ minHeight: "44px" }),
  };

  function h(tag, attrs, ...children) {
    const el = document.createElement(tag);
    if (attrs) {
      for (const [k, v] of Object.entries(attrs)) {
        if (v == null || v === false) continue;
        if (k === "class") el.className = v;
        else if (k === "dataset") {
          for (const [dk, dv] of Object.entries(v)) {
            if (dv == null) continue;
            const attrName = `data-${dk.replace(/[A-Z]/g, (ch) => `-${ch.toLowerCase()}`)}`;
            el.setAttribute(attrName, String(dv));
          }
        } else if (k === "style" && typeof v === "object") Object.assign(el.style, v);
        else if (k.startsWith("on") && typeof v === "function") el[k] = v;
        else if (k === "hidden") el.hidden = Boolean(v);
        else if (k === "disabled") el.disabled = Boolean(v);
        else el.setAttribute(k, v === true ? "" : String(v));
      }
    }
    const appendChild = (c) => {
      if (c == null || c === false) return;
      if (Array.isArray(c)) { c.forEach(appendChild); return; }
      el.appendChild(typeof c === "string" || typeof c === "number" ? document.createTextNode(String(c)) : c);
    };
    children.forEach(appendChild);
    return el;
  }

  const clear = (el) => { el.childNodes = []; el.children = []; };
  return { document, window, h, clear, FakeEvent, windowEvents };
}

/** Loads real `review-comments.js`, `comments.js`, `comments-model.js`, and `markdown.js`. */
async function loadReviewCommentsHarness() {
  const dom = makeDom();
  const context = vm.createContext({
    document: dom.document,
    window: dom.window,
    CustomEvent: dom.FakeEvent,
    Event: dom.FakeEvent,
    URL,
    Promise,
    Set,
    Map,
    Array,
    Object,
    String,
    Number,
    Boolean,
    Math,
    Date,
    RegExp,
    Error,
    setTimeout,
    clearTimeout,
  });

  const records = {
    richTextCalls: [],
    pasteCalls: [],
    draftCalls: [],
    modalCalls: [],
    toasts: [],
  };

  const modules = new Map();
  const realFiles = new Set([
    new URL("js/review-comments.js", WEB).href,
    new URL("js/comments.js", WEB).href,
    new URL("js/comments-model.js", WEB).href,
    new URL("js/markdown.js", WEB).href,
    new URL("js/rich-model.js", WEB).href,
    new URL("js/rich-html.js", WEB).href,
    new URL("vendor/marked/marked.esm.js", WEB).href,
  ]);

  let markdownTokensFn = null;

  // Render marked tokens produced by real `markdown.js` into our FakeElement tree.
  function renderTokens(tokens) {
    const out = [];
    for (const tok of tokens || []) {
      if (tok.type === "heading") out.push(dom.h(`h${tok.depth}`, null, ...renderInline(tok.tokens)));
      else if (tok.type === "paragraph") out.push(dom.h("p", null, ...renderInline(tok.tokens)));
      else if (tok.type === "code") out.push(dom.h("div", { class: "code-block" }, dom.h("pre", { class: "code-block-pre" }, dom.h("code", { class: tok.lang ? `language-${tok.lang}` : "" }, tok.text || ""))));
      else if (tok.type === "list") {
        const tag = tok.ordered ? "ol" : "ul";
        out.push(dom.h(tag, null, ...(tok.items || []).map((it) => dom.h("li", null, ...renderTokens(it.tokens || [])))));
      } else if (tok.type === "text") out.push(...renderInline(tok.tokens || [{ type: "text", text: tok.text }]));
      else if (tok.raw && tok.type !== "space") out.push(tok.raw);
    }
    return out;
  }
  function renderInline(tokens) {
    const out = [];
    for (const tok of tokens || []) {
      if (tok.type === "strong") out.push(dom.h("strong", null, ...renderInline(tok.tokens)));
      else if (tok.type === "em") out.push(dom.h("em", null, ...renderInline(tok.tokens)));
      else if (tok.type === "codespan") out.push(dom.h("code", null, tok.text || ""));
      else if (tok.type === "link") out.push(dom.h("a", { href: tok.href || "" }, ...renderInline(tok.tokens)));
      else if (tok.type === "image") out.push(dom.h("img", { src: tok.href || "", alt: tok.text || "" }));
      else if (tok.type === "text") out.push(tok.tokens ? renderInline(tok.tokens) : (tok.text || ""));
      else if (tok.raw) out.push(tok.raw);
    }
    return out.flat();
  }

  function makeSynthetic(url, exportsObj) {
    const mod = new vm.SyntheticModule(Object.keys(exportsObj), function init() {
      for (const [k, v] of Object.entries(exportsObj)) this.setExport(k, v);
    }, { context, identifier: url.href });
    return mod;
  }

  async function load(url) {
    if (modules.has(url.href)) return modules.get(url.href);
    let mod;
    if (realFiles.has(url.href)) {
      mod = new vm.SourceTextModule(await readFile(url, "utf8"), { context, identifier: url.href });
      modules.set(url.href, mod);
      await mod.link((specifier, parent) => load(new URL(specifier, parent.identifier)));
      return mod;
    }
    const name = url.pathname.split("/").pop();
    if (name === "dom.js") {
      mod = makeSynthetic(url, {
        h: dom.h,
        clear: dom.clear,
        fmtDateTime: (v) => String(v || ""),
        relativeTime: (v) => String(v || ""),
        autoGrowTextarea: () => {},
        richText: (text, opts = {}) => {
          records.richTextCalls.push({ text, opts });
          const tokens = markdownTokensFn(String(text || ""));
          return dom.h("div", { class: "rich", dataset: opts.project ? { project: opts.project } : undefined }, ...renderTokens(tokens));
        },
      });
    } else if (name === "ime-guard.js") {
      mod = makeSynthetic(url, { isImeComposing: () => false, trackImeComposition: () => ({}) });
    } else if (name === "i18n.js") {
      mod = makeSynthetic(url, { t: (k, vars = {}) => (Object.keys(vars).length ? `${k}:${JSON.stringify(vars)}` : k) });
    } else if (name === "drafts.js") {
      mod = makeSynthetic(url, {
        keepDraft: (el, key) => { records.draftCalls.push({ el, key }); },
        dropDraft: () => {},
      });
    } else if (name === "image-paste.js") {
      mod = makeSynthetic(url, {
        attachImagePaste: (el, opts) => { records.pasteCalls.push({ el, opts }); return () => {}; },
      });
    } else if (name === "icons.js") {
      mod = makeSynthetic(url, { icon: (n) => dom.h("i", { class: `icon icon-${n}` }) });
    } else if (name === "api.js") {
      mod = makeSynthetic(url, {
        api: {},
        apiFor: (ctx) => ctx?.api || {},
      });
    } else if (name === "components.js") {
      mod = makeSynthetic(url, {
        agentNameEl: (_ctx, n) => dom.h("span", null, n),
        toast: (msg, kind) => { records.toasts.push({ msg, kind }); },
        openModal: (opts) => { records.modalCalls.push(opts); return { close: () => opts.onClose?.() }; },
      });
    } else if (name === "users.js") {
      mod = makeSynthetic(url, {
        displayName: (n) => n,
        userAvatar: (n) => dom.h("span", { class: "avatar" }, n[0] || ""),
        userName: (n) => n,
      });
    } else {
      throw new Error(`Unexpected module import in test: ${url.href}`);
    }
    modules.set(url.href, mod);
    return mod;
  }

  const mdMod = await load(new URL("js/markdown.js", WEB));
  await mdMod.evaluate();
  markdownTokensFn = mdMod.namespace.markdownTokens;

  const rcMod = await load(new URL("js/review-comments.js", WEB));
  await rcMod.evaluate();
  const cmtMod = await load(new URL("js/comments.js", WEB));
  await cmtMod.evaluate();
  return { ...rcMod.namespace, commentsSection: cmtMod.namespace.commentsSection, dom, records };
}

test("review group comments render full Markdown (headings, bold, code blocks, lists, links, images)", async () => {
  const { reviewGroupCommentsSection, records } = await loadReviewCommentsHarness();
  const mdBody = [
    "### Evaluation Findings",
    "",
    "Check **critical metric** and [report](https://example.com/report).",
    "",
    "- Baseline converged",
    "- Ablation improved +4.2%",
    "",
    "```python",
    "assert score > 0.95",
    "```",
    "",
    "![curve](/api/media/project/9/raw)",
  ].join("\n");

  const group = {
    id: "RG-7",
    title: "Ablation Bundle",
    comments: [
      { id: 11, round: 1, author: "alice", kind: "comment", body: mdBody, created_at: "2026-12-09T01:00:00Z", resolved: false, resolved_at: null },
    ],
  };
  const ctx = {
    projectId: "proj-alpha",
    S: { project: { id: "proj-alpha" } },
    api: {
      reviewGroupComment: async () => ({ review: group }),
      resolveReviewGroupComment: async () => ({ review: group }),
    },
  };

  const section = reviewGroupCommentsSection(ctx, group);
  assert.ok(section.classList.contains("comments-section"), "uses standard commentsSection container");
  assert.equal(section.getAttribute("data-unit-ref"), "RG-7");

  const bodyEl = section.querySelector(".comment-body");
  assert.ok(bodyEl, "renders .comment-body via comments.js commentBody");
  assert.ok(bodyEl.querySelector("h3"), "renders Markdown heading <h3>");
  assert.equal(bodyEl.querySelector("strong")?.textContent, "critical metric", "renders Markdown **bold**");
  assert.equal(bodyEl.querySelector("a")?.getAttribute("href"), "https://example.com/report", "renders Markdown link");
  assert.equal(bodyEl.querySelectorAll("ul li").length, 2, "renders Markdown list items");
  assert.match(bodyEl.querySelector("pre code")?.textContent || "", /assert score > 0\.95/, "renders fenced code block");
  assert.equal(bodyEl.querySelector("img")?.getAttribute("src"), "/api/media/project/9/raw", "renders inline Markdown image");
  assert.ok(!bodyEl.textContent.includes("**critical metric**"), "does not leave raw **bold** syntax");
  assert.equal(records.richTextCalls[0]?.opts?.project, "proj-alpha", "passes project scope into richText");
});

test("review group comments show all comments without 5-comment truncation, and wire image paste + @mentions", async () => {
  const { reviewGroupCommentsSection, records } = await loadReviewCommentsHarness();
  const comments = Array.from({ length: 8 }, (_, idx) => ({
    id: idx + 1,
    round: 1,
    author: idx % 2 === 0 ? "alice" : "agent:claude",
    kind: idx % 2 === 0 ? "comment" : "agent_reply",
    body: `Comment number **${idx + 1}**`,
    created_at: `2026-12-09T0${idx}:00:00Z`,
    resolved: idx < 2,
    resolved_at: idx < 2 ? `2026-12-09T0${idx}:30:00Z` : null,
  }));
  const group = { id: "RG-12", title: "Long Thread", comments };
  const ctx = {
    projectId: "proj-beta",
    S: { project: { id: "proj-beta" } },
    api: {
      reviewGroupComment: async () => ({ review: group }),
      resolveReviewGroupComment: async () => ({ review: group }),
    },
  };

  const section = reviewGroupCommentsSection(ctx, group);
  const items = section.querySelectorAll("article.comment");
  assert.equal(items.length, 8, "renders all 8 comments with no .slice(-5) truncation");
  assert.equal(items[0].getAttribute("data-comment-id"), "1", "oldest comment #1 is preserved");
  assert.equal(items[7].getAttribute("data-comment-id"), "8", "newest comment #8 is preserved");
  assert.equal(section.querySelectorAll("[data-folded-group]").length, 0, "does not hide threads in review-group panel");

  const textarea = section.querySelector("textarea.comments-input");
  assert.ok(textarea, "renders standard .comments-input composer");
  assert.ok(textarea.hasAttribute("data-mentions"), "composer enables @mentions");
  assert.equal(textarea.getAttribute("data-project"), "proj-beta", "composer scopes @mentions to project");
  assert.deepEqual({ ...records.pasteCalls.at(-1)?.opts }, { project: "proj-beta" }, "image paste attaches to project media, not a unit");
  assert.equal(section.querySelectorAll('[data-comment-action="reply"]').length, 0, "omits unsupported reply_to button on review groups");
});

test("posting and resolving/reopening comments routes to review group API endpoints cleanly", async () => {
  const { openReviewGroupCommentsModal, records } = await loadReviewCommentsHarness();
  const apiCalls = [];
  let serverComments = [
    { id: 101, round: 1, author: "alice", kind: "comment", body: "Initial **note**", created_at: "2026-12-09T01:00:00Z", resolved: false, resolved_at: null },
    { id: 102, round: 1, author: "agent:codex", kind: "agent_reply", body: "Updated plots", created_at: "2026-12-09T01:05:00Z", resolved: false, resolved_at: null },
  ];
  const group = { id: "RG-42", title: "Release Candidate", comments: serverComments.slice() };
  let refreshCount = 0;
  const ctx = {
    projectId: "proj-gamma",
    S: { project: { id: "proj-gamma" } },
    api: {
      addComment: () => { throw new Error("must not call unit addComment"); },
      resolveComment: () => { throw new Error("must not call unit resolveComment"); },
      reviewGroup: async (id) => {
        apiCalls.push(["reviewGroup", id]);
        return { review: { ...group, comments: serverComments.slice() } };
      },
      reviewGroupComment: async (id, body) => {
        apiCalls.push(["reviewGroupComment", id, body]);
        serverComments = [
          ...serverComments,
          { id: 103, round: 1, author: "alice", kind: "comment", body: body.body, created_at: "2026-12-09T02:00:00Z", resolved: false, resolved_at: null },
        ];
        return { review: { ...group, comments: serverComments.slice() } };
      },
      resolveReviewGroupComment: async (id, cid, resolved) => {
        apiCalls.push(["resolveReviewGroupComment", id, cid, resolved]);
        serverComments = serverComments.map((c) => (c.id === cid ? { ...c, resolved, resolved_at: resolved ? "2026-12-09T02:10:00Z" : null } : c));
        return { review: { ...group, comments: serverComments.slice() } };
      },
    },
  };

  const { section } = openReviewGroupCommentsModal(ctx, group, { onRefresh: () => { refreshCount += 1; } });
  await new Promise((r) => setTimeout(r, 0));
  assert.equal(records.modalCalls.length, 1);
  assert.equal(records.modalCalls[0].wide, true, "opens wide modal for full comment panel");
  assert.deepEqual(apiCalls[0], ["reviewGroup", "RG-42"], "refreshes latest review group comments on open");

  // Agent comment does not get a resolve button; user comment does.
  const userArticle = section.querySelector('article[data-comment-id="101"]');
  const agentArticle = section.querySelector('article[data-comment-id="102"]');
  assert.ok(userArticle.querySelector('[data-comment-action="resolve"]'), "user comment exposes resolve button");
  assert.equal(agentArticle.querySelector(".comment-resolve"), null, "agent reply has no resolve button");

  // Post a new Markdown comment.
  const input = section.querySelector("textarea.comments-input");
  input.value = "Please verify `seed=42` with **full logs**.";
  section.querySelector('[data-comment-action="add"]').click();
  await new Promise((r) => setTimeout(r, 0));

  assert.deepEqual(JSON.parse(JSON.stringify(apiCalls[1])), ["reviewGroupComment", "RG-42", { body: "Please verify `seed=42` with **full logs**." }]);
  assert.equal(section.querySelectorAll("article.comment").length, 3);
  const posted = section.querySelector('article[data-comment-id="103"]');
  assert.equal(posted.querySelector("code")?.textContent, "seed=42");
  assert.equal(posted.querySelector("strong")?.textContent, "full logs");
  assert.equal(group.comments.length, 3);
  assert.equal(group.comments_open, 2);
  assert.equal(refreshCount, 1);

  // Resolve comment 101, then reopen it.
  section.querySelector('article[data-comment-id="101"] [data-comment-action="resolve"]').click();
  await new Promise((r) => setTimeout(r, 0));
  assert.deepEqual(apiCalls[2], ["resolveReviewGroupComment", "RG-42", 101, true]);
  assert.ok(section.querySelector('article[data-comment-id="101"]').classList.contains("resolved"));
  assert.equal(group.comments_open, 1);

  section.querySelector('article[data-comment-id="101"] [data-comment-action="reopen"]').click();
  await new Promise((r) => setTimeout(r, 0));
  assert.deepEqual(apiCalls[3], ["resolveReviewGroupComment", "RG-42", 101, false]);
  assert.ok(!section.querySelector('article[data-comment-id="101"]').classList.contains("resolved"));
  assert.equal(group.comments_open, 2);
  assert.equal(refreshCount, 3);
});

test("static wiring across api.js, needs-ui.js, simple-home.js, and sw.js", async () => {
  const [apiSrc, needsSrc, simpleHomeSrc, swSrc] = await Promise.all([
    readWeb("js/api.js"),
    readWeb("js/needs-ui.js"),
    readWeb("js/views/simple-home.js"),
    readWeb("sw.js"),
  ]);

  // api.js defines resolveReviewGroupComment on both projectApi and api.
  assert.equal(
    apiSrc.match(/resolveReviewGroupComment:\s*\(id,\s*commentId,\s*resolved = true\)/g)?.length,
    2,
    "api.js exposes resolveReviewGroupComment on both projectApi and api",
  );
  assert.match(apiSrc, /\/api\/reviews\/\$\{u\(id\)\}\/comments\/\$\{u\(commentId\)\}\/resolve/);
  assert.match(apiSrc, /\/api\/reviews\/\$\{encodeURIComponent\(id\)\}\/comments\/\$\{encodeURIComponent\(commentId\)\}\/resolve/);

  // needs-ui.js delegates reviewGroupComment to openReviewGroupCommentsModal with no .slice(-5) or textWithImages.
  assert.match(needsSrc, /import \{ openReviewGroupCommentsModal \} from "\.\/review-comments\.js";/);
  const rgCommentIdx = needsSrc.indexOf("export function reviewGroupComment(");
  const rgCommentFn = needsSrc.slice(rgCommentIdx, rgCommentIdx + 300);
  assert.match(rgCommentFn, /openReviewGroupCommentsModal\(ctx, group/);
  assert.doesNotMatch(rgCommentFn, /\.slice\(-5\)/);
  assert.doesNotMatch(needsSrc, /textWithImages/);

  // simple-home.js mounts reviewGroupCommentsSection inside openCommentsAttachmentsModal for review_group cards.
  assert.match(simpleHomeSrc, /import \{ reviewGroupCommentsSection \} from "\.\.\/review-comments\.js";/);
  assert.match(simpleHomeSrc, /reviewGroupCommentsSection\(pCtx, loadedGroup,/);
  assert.match(simpleHomeSrc, /onOpenModal \? onOpenModal\("comments"\) : reviewGroupComment\(pCtx, item\.rawItem\)/);

  // sw.js registers review-comments.js in SHELL_ASSETS.
  assert.match(swSrc, /"\.\/js\/review-comments\.js"/);
});

test("T-0997: unit comments show .comment-rg-tag when review_group_id is present and hide it inside the same RG modal", async () => {
  const { commentsSection, reviewGroupCommentsSection } = await loadReviewCommentsHarness();
  const ctx = {
    projectId: "prj_1",
    S: { project: { id: "prj_1" } },
    canEdit: () => true,
    api: {
      addComment: async () => ({ comment: null }),
      resolveComment: async () => ({ comment: null }),
      reviewGroupComment: async () => ({ review: { comments: [] } }),
      resolveReviewGroupComment: async () => ({ review: { comments: [] } }),
    },
  };

  const unit = {
    uid: "T-0997",
    comments: [
      { id: 1, author: "MasterYip", kind: "comment", body: "Discussed in RG", created_at: "2026-12-26T01:00:00Z", resolved: false, review_group_id: "RG-339" },
      { id: 2, author: "MasterYip", kind: "comment", body: "Regular unit comment", created_at: "2026-12-26T01:01:00Z", resolved: false },
    ],
  };
  const unitSec = commentsSection(unit, { ctx });
  const c1 = unitSec.querySelector('article[data-comment-id="1"]');
  const c2 = unitSec.querySelector('article[data-comment-id="2"]');
  const badge1 = c1.querySelector(".comment-rg-tag");
  assert.ok(badge1, "unit comment carrying review_group_id renders .comment-rg-tag");
  assert.match(badge1.textContent, /RG-339/);
  assert.equal(c2.querySelector(".comment-rg-tag"), null, "normal unit comment does not render .comment-rg-tag");

  // Inside the RG-339 comment panel itself, redundant RG-339 badge is suppressed.
  const group = {
    id: "RG-339",
    title: "RG 339",
    comments: [
      { id: 1, author: "MasterYip", kind: "comment", body: "Discussed in RG", created_at: "2026-12-26T01:00:00Z", resolved: false, review_group_id: "RG-339" },
    ],
  };
  const rgSec = reviewGroupCommentsSection(ctx, group);
  assert.equal(rgSec.querySelector('article[data-comment-id="1"] .comment-rg-tag'), null, "suppresses duplicate badge inside same RG panel");
});
