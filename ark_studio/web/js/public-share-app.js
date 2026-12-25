// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Anonymous read-only public share page (T-0765 project share & T-0958 unit
// share). Loaded by /share/{token} under a strict CSP (script-src 'self',
// connect-src 'self'): no inline scripts, no event-handler attributes, no
// third-party requests, and no HTML-string sinks — every value from the payload
// becomes a text node or safe DOM element.
// Only modules listed in publicShareAssets may be imported here.

import {
  isUnitSharePayload,
  parseShareMarkdown,
  pickShareLang,
  shareErrorKind,
  shareTranslator,
  shareViewModel,
  shortDate,
  unitShareViewModel,
  validShareToken,
} from "./public-share-model.js";

function el(tag, cls, ...children) {
  const node = document.createElement(tag);
  if (cls) node.className = cls;
  for (const c of children) {
    if (c == null || c === false || c === "") continue;
    node.append(c instanceof Node ? c : document.createTextNode(String(c)));
  }
  return node;
}

function storedLang() {
  try { return localStorage.getItem("ark.lang") || ""; } catch { return ""; }
}

const lang = pickShareLang({ search: location.search, stored: storedLang(), languages: navigator.languages || [navigator.language] });
const tr = shareTranslator(lang);
document.documentElement.lang = lang === "zh" ? "zh-CN" : "en";

// Respect OS color scheme initially; allow anonymous viewers to flip light/dark cleanly.
function initialTheme() {
  try {
    const saved = localStorage.getItem("ark.pubShareTheme");
    if (saved === "light" || saved === "dark") return saved;
  } catch { /* storage may be unavailable */ }
  if (typeof window.matchMedia === "function" && window.matchMedia("(prefers-color-scheme: light)").matches) {
    return "light";
  }
  return "dark";
}

let currentTheme = initialTheme();
document.documentElement.setAttribute("data-theme", currentTheme);

function themeToggleButton() {
  const btn = el("button", "pub-btn pub-theme-toggle");
  btn.type = "button";
  const sync = () => {
    btn.textContent = currentTheme === "dark" ? tr("theme_light") : tr("theme_dark");
  };
  sync();
  btn.addEventListener("click", () => {
    currentTheme = currentTheme === "dark" ? "light" : "dark";
    document.documentElement.setAttribute("data-theme", currentTheme);
    try { localStorage.setItem("ark.pubShareTheme", currentTheme); } catch { /* ignore */ }
    sync();
  });
  return btn;
}

function renderError(root, kind) {
  root.replaceChildren(el("div", "pub-share-error",
    el("h1", null, tr(`err.${kind}.title`)),
    el("p", null, tr(`err.${kind}.body`))));
  document.title = `${tr(`err.${kind}.title`)} — ARK`;
}

function trOr(key, fallback) {
  const v = tr(key);
  return v === key ? fallback : v;
}

function statusPill(status) {
  const safe = String(status || "open").replace(/[^a-z_-]/g, "");
  return el("span", `pub-pill status-${safe}`, trOr(`status.${status}`, status));
}

function typePill(type) {
  const safe = String(type || "note").replace(/[^a-z_-]/g, "");
  return el("span", `pub-pill type-${safe}`, trOr(`type.${type}`, type));
}

function impPill(imp) {
  if (!imp) return null;
  const safe = String(imp).toLowerCase().replace(/[^a-z0-9_-]/g, "");
  return el("span", `pub-pill imp imp-${safe}`, trOr(`imp.${safe}`, imp.toUpperCase()));
}

function tagList(tags, limit = 8) {
  if (!tags.length) return null;
  return el("div", "pub-tags", ...tags.slice(0, limit).map((tg) => el("span", "pub-tag", tg)));
}

// ============================================================ Project share view (T-0765)

function renderRoadmap(rm) {
  const sec = el("section", "pub-section pub-roadmap", el("h2", null, tr("roadmap")));
  if (rm.goal) sec.append(el("p", "pub-goal", el("strong", null, `${tr("goal")}: `), rm.goal));
  if (!rm.lanes.length) {
    sec.append(el("p", "pub-empty", tr("no_roadmap")));
    return sec;
  }
  const lanes = el("div", "pub-lanes");
  for (const lane of rm.lanes) {
    const card = el("article", "pub-lane");
    if (lane.name) card.append(el("h3", null, lane.name));
    if (lane.question) card.append(el("p", "pub-lane-q", lane.question));
    if (lane.now || lane.next) {
      card.append(el("dl", "pub-lane-nn",
        lane.now ? el("dt", null, tr("now")) : null, lane.now ? el("dd", null, lane.now) : null,
        lane.next ? el("dt", null, tr("next")) : null, lane.next ? el("dd", null, lane.next) : null));
    }
    if (lane.points.length) {
      const list = el("ol", "pub-points");
      for (const pt of lane.points) {
        const kindKey = `kind.${pt.kind}`;
        list.append(el("li", `pub-point kind-${pt.kind.replace(/[^a-z_-]/g, "")}`,
          el("span", "pub-point-date", shortDate(pt.date) || pt.date),
          el("div", "pub-point-body",
            el("div", "pub-point-head",
              el("span", "pub-point-kind", tr(kindKey) === kindKey ? pt.kind : tr(kindKey)),
              el("strong", null, pt.label)),
            pt.note ? el("p", "pub-point-note", pt.note) : null,
            pt.units.length ? el("ul", "pub-point-units", ...pt.units.map((u) => el("li", null, el("code", null, u.uid), " ", u.title))) : null)));
      }
      card.append(list);
    }
    lanes.append(card);
  }
  sec.append(lanes);
  return sec;
}

function renderUnits(units) {
  const sec = el("section", "pub-section pub-units", el("h2", null, tr("units")));
  if (!units.length) {
    sec.append(el("p", "pub-empty", tr("no_units")));
    return sec;
  }
  sec.append(el("div", "pub-cards", ...units.map((u) => el("article", "pub-card",
    el("div", "pub-card-head", el("code", null, u.uid), statusPill(u.status), u.importance ? el("span", "pub-pill imp", u.importance.toUpperCase()) : null),
    el("h3", null, u.title),
    u.summary ? el("p", "pub-card-summary", u.summary) : null,
    tagList(u.tags)))));
  return sec;
}

function renderQuests(quests) {
  const sec = el("section", "pub-section pub-quests", el("h2", null, tr("quests")), el("p", "pub-hint", tr("quest_hint")));
  sec.append(el("div", "pub-cards", ...quests.map((q) => el("article", "pub-card pub-quest",
    el("div", "pub-card-head", el("code", null, q.uid), statusPill(q.status), q.recurring ? el("span", "pub-pill recurring", tr("recurring")) : null),
    el("h3", null, q.title),
    q.summary && !q.checklist.length ? el("p", "pub-card-summary", q.summary) : null,
    q.checklist.length ? el("ul", "pub-checklist", ...q.checklist.map((c) => el("li", null, c))) : null,
    q.claimHint ? el("p", "pub-claim", q.claimHint) : null,
    tagList(q.tags)))));
  return sec;
}

function renderProjectShare(root, vm) {
  document.title = `${vm.title || vm.projectName} — ARK`;
  const head = el("header", "pub-share-head",
    el("div", "pub-share-title-row", el("h1", null, vm.title || vm.projectName), el("span", "pub-pill ro", tr("read_only")), themeToggleButton()),
    vm.title && vm.projectName && vm.title !== vm.projectName ? el("p", "pub-project", vm.projectName) : null,
    vm.description ? el("p", "pub-desc", vm.description) : null,
    vm.updatedAt ? el("p", "pub-updated", tr("updated", { date: shortDate(vm.updatedAt) })) : null);
  const main = el("main", "pub-share-main");
  if (vm.roadmap) main.append(renderRoadmap(vm.roadmap));
  if (vm.questEnabled && vm.quests.length) main.append(renderQuests(vm.quests));
  main.append(renderUnits(vm.units));
  root.replaceChildren(head, main, el("footer", "pub-share-foot", tr("footer")));
}

// ============================================================ Single-unit share view (T-0958)

function openImagePreview(src, title, downloadUrl) {
  const backdrop = el("div", "pub-lightbox");
  backdrop.setAttribute("role", "dialog");
  backdrop.setAttribute("aria-modal", "true");
  const img = el("img", "pub-lightbox-img");
  img.src = src;
  img.alt = title || "";
  const closeBtn = el("button", "pub-btn", tr("close"));
  closeBtn.type = "button";
  const dlLink = downloadUrl ? el("a", "pub-btn", tr("download")) : null;
  if (dlLink) {
    dlLink.href = downloadUrl;
    dlLink.setAttribute("download", "");
    dlLink.rel = "noopener noreferrer";
  }
  const bar = el("div", "pub-lightbox-bar",
    el("span", "pub-lightbox-title", title || ""),
    el("div", "pub-lightbox-actions", dlLink, closeBtn));
  const frame = el("div", "pub-lightbox-frame", bar, img);
  backdrop.append(frame);
  const cleanup = () => {
    document.removeEventListener("keydown", onKey);
    backdrop.remove();
  };
  const onKey = (ev) => { if (ev.key === "Escape") cleanup(); };
  closeBtn.addEventListener("click", cleanup);
  backdrop.addEventListener("click", (ev) => { if (ev.target === backdrop) cleanup(); });
  document.addEventListener("keydown", onKey);
  document.body.append(backdrop);
}

function renderInlineNodes(nodes, onImageClick) {
  const frag = document.createDocumentFragment();
  for (const n of nodes || []) {
    if (n.type === "text") {
      frag.append(document.createTextNode(n.text));
    } else if (n.type === "br") {
      frag.append(document.createElement("br"));
    } else if (n.type === "code") {
      frag.append(el("code", "pub-inline-code", n.text));
    } else if (n.type === "strong") {
      frag.append(el("strong", null, renderInlineNodes(n.children, onImageClick)));
    } else if (n.type === "em") {
      frag.append(el("em", null, renderInlineNodes(n.children, onImageClick)));
    } else if (n.type === "del") {
      frag.append(el("del", null, renderInlineNodes(n.children, onImageClick)));
    } else if (n.type === "link") {
      const a = el("a", "pub-link", renderInlineNodes(n.children, onImageClick));
      a.href = n.href;
      if (!n.href.startsWith("#")) {
        a.target = "_blank";
        a.rel = "noopener noreferrer";
      }
      frag.append(a);
    } else if (n.type === "image") {
      const img = el("img", "pub-md-img");
      img.src = n.src;
      img.alt = n.alt || "";
      img.loading = "lazy";
      img.addEventListener("click", () => onImageClick?.(n.src, n.alt || "", `${n.src.split("?")[0]}?download=1`));
      frag.append(img);
    } else if (n.type === "unavailable") {
      frag.append(el("span", "pub-unavail", n.label ? `${n.label} (${tr("attachment_unavailable")})` : tr("attachment_unavailable")));
    }
  }
  return frag;
}

function renderMarkdownBlocks(blocks, onImageClick) {
  const frag = document.createDocumentFragment();
  for (const b of blocks || []) {
    if (b.type === "heading") {
      const lvl = Math.min(6, Math.max(1, Number(b.level) || 2));
      frag.append(el(`h${lvl}`, null, renderInlineNodes(b.children, onImageClick)));
    } else if (b.type === "paragraph") {
      frag.append(el("p", null, renderInlineNodes(b.children, onImageClick)));
    } else if (b.type === "hr") {
      frag.append(el("hr"));
    } else if (b.type === "code") {
      const wrap = el("div", "pub-code-wrap",
        b.lang ? el("div", "pub-code-lang", b.lang) : null,
        el("pre", "pub-code", el("code", null, b.text)));
      frag.append(wrap);
    } else if (b.type === "blockquote") {
      frag.append(el("blockquote", "pub-quote", renderMarkdownBlocks(b.blocks, onImageClick)));
    } else if (b.type === "list") {
      const listEl = el(b.ordered ? "ol" : "ul", "pub-list");
      for (const item of b.items || []) {
        const li = el("li", item.checked != null ? "pub-task-item" : null);
        if (item.checked != null) {
          const cb = document.createElement("input");
          cb.type = "checkbox";
          cb.disabled = true;
          cb.checked = item.checked === true;
          li.append(cb, " ");
        }
        li.append(renderInlineNodes(item.children, onImageClick));
        listEl.append(li);
      }
      frag.append(listEl);
    } else if (b.type === "table") {
      const thead = el("thead", null, el("tr", null, ...(b.headers || []).map((cell, idx) => {
        const th = el("th", null, renderInlineNodes(cell, onImageClick));
        if (b.aligns?.[idx]) th.style.textAlign = b.aligns[idx];
        return th;
      })));
      const tbody = el("tbody", null, ...(b.rows || []).map((row) => el("tr", null, ...row.map((cell, idx) => {
        const td = el("td", null, renderInlineNodes(cell, onImageClick));
        if (b.aligns?.[idx]) td.style.textAlign = b.aligns[idx];
        return td;
      }))));
      frag.append(el("div", "pub-table-wrap", el("table", "pub-table", thead, tbody)));
    }
  }
  return frag;
}

function renderUnitAttachments(media) {
  const sec = el("section", "pub-section pub-attachments", el("h2", null, `${tr("attachments")} (${media.length})`));
  const grid = el("div", "pub-media-grid");
  for (const m of media) {
    const dl = el("a", "pub-btn", tr("download"));
    dl.href = m.downloadUrl;
    dl.setAttribute("download", m.filename || "");
    dl.rel = "noopener noreferrer";

    const card = el("figure", `pub-media-card cat-${m.category}`);
    if (m.category === "image") {
      const img = el("img", "pub-media-img");
      img.src = m.url;
      img.alt = m.caption || m.filename;
      img.loading = "lazy";
      img.addEventListener("click", () => openImagePreview(m.url, m.caption || m.filename, m.downloadUrl));
      const previewBtn = el("button", "pub-btn", tr("preview"));
      previewBtn.type = "button";
      previewBtn.addEventListener("click", () => openImagePreview(m.url, m.caption || m.filename, m.downloadUrl));
      card.append(img, el("figcaption", "pub-media-meta",
        el("div", "pub-media-info", el("strong", null, m.filename), m.caption ? el("span", "pub-media-cap", m.caption) : null),
        el("div", "pub-media-actions", previewBtn, dl)));
    } else if (m.category === "video") {
      const vid = el("video", "pub-media-video");
      vid.src = m.url;
      vid.controls = true;
      vid.preload = "metadata";
      card.append(vid, el("figcaption", "pub-media-meta",
        el("div", "pub-media-info", el("strong", null, m.filename), m.caption ? el("span", "pub-media-cap", m.caption) : null),
        el("div", "pub-media-actions", dl)));
    } else if (m.category === "audio") {
      const aud = el("audio", "pub-media-audio");
      aud.src = m.url;
      aud.controls = true;
      aud.preload = "metadata";
      card.append(aud, el("figcaption", "pub-media-meta",
        el("div", "pub-media-info", el("strong", null, m.filename), m.caption ? el("span", "pub-media-cap", m.caption) : null),
        el("div", "pub-media-actions", dl)));
    } else {
      const openLink = el("a", "pub-btn", tr("open_file"));
      openLink.href = m.url;
      openLink.target = "_blank";
      openLink.rel = "noopener noreferrer";
      card.append(el("div", "pub-media-file",
        el("div", "pub-media-info",
          el("strong", null, m.filename),
          m.mime ? el("code", null, m.mime) : null,
          m.caption ? el("span", "pub-media-cap", m.caption) : null),
        el("div", "pub-media-actions", openLink, dl)));
    }
    grid.append(card);
  }
  sec.append(grid);
  return sec;
}

function renderUnitComments(comments) {
  const sec = el("section", "pub-section pub-comments", el("h2", null, `${tr("comments")} (${comments.length})`));
  if (!comments.length) {
    sec.append(el("p", "pub-empty", tr("no_comments")));
    return sec;
  }
  const list = el("div", "pub-comment-list");
  for (const c of comments) {
    list.append(el("article", "pub-comment",
      el("div", "pub-comment-head",
        el("strong", null, c.author || tr("anonymous")),
        c.createdAt ? el("span", "pub-comment-date", shortDate(c.createdAt) || c.createdAt) : null),
      el("div", "pub-md pub-comment-body", renderMarkdownBlocks(parseShareMarkdown(c.body), openImagePreview))));
  }
  sec.append(list);
  return sec;
}

function renderUnitShare(root, vm) {
  const u = vm.unit;
  document.title = `${u.title || u.uid} — ARK`;

  const banner = el("div", "pub-ro-banner",
    el("div", "pub-ro-banner-main",
      el("span", "pub-pill ro", tr("unit_read_only")),
      el("span", "pub-ro-note", tr("unit_banner_note")),
      vm.scrubSensitive ? el("span", "pub-pill ok", tr("scrubbed_badge")) : null),
    el("div", "pub-ro-banner-right",
      vm.expiresAt ? el("span", "pub-meta-item", tr("expires", { date: shortDate(vm.expiresAt) || vm.expiresAt })) : null,
      themeToggleButton()));

  const metaItems = [
    vm.projectName ? el("span", "pub-meta-item", tr("project_label", { name: vm.projectName })) : null,
    u.createdAt ? el("span", "pub-meta-item", tr("created", { date: shortDate(u.createdAt) || u.createdAt })) : null,
    u.updatedAt ? el("span", "pub-meta-item", tr("updated", { date: shortDate(u.updatedAt) || u.updatedAt })) : null,
  ].filter(Boolean);

  const head = el("header", "pub-section pub-unit-head",
    el("div", "pub-unit-badges",
      typePill(u.type),
      u.uid ? el("code", "pub-uid", u.uid) : null,
      statusPill(u.status),
      impPill(u.importance)),
    el("h1", "pub-unit-title", u.title),
    metaItems.length ? el("div", "pub-unit-meta", ...metaItems) : null,
    tagList(u.tags, 24));

  const bodySec = el("article", "pub-section pub-unit-body");
  if (u.body.trim()) {
    bodySec.append(el("div", "pub-md", renderMarkdownBlocks(parseShareMarkdown(u.body), openImagePreview)));
  } else {
    bodySec.append(el("p", "pub-empty", tr("empty_body")));
  }

  const main = el("main", "pub-share-main", bodySec);
  if (vm.includeAttachments && u.media.length) main.append(renderUnitAttachments(u.media));
  if (vm.includeComments) main.append(renderUnitComments(u.comments));

  root.replaceChildren(banner, head, main, el("footer", "pub-share-foot", tr("footer")));
}

async function boot() {
  const root = document.getElementById("pub-share-root");
  if (!root) return;
  const loading = root.querySelector(".pub-share-loading");
  if (loading) loading.textContent = tr("loading");
  const token = validShareToken(document.querySelector('meta[name="ark-share-token"]')?.getAttribute("content"));
  if (!token) { renderError(root, "not_found"); return; }
  let res;
  try {
    res = await fetch(`/api/public/share/${encodeURIComponent(token)}`, {
      credentials: "omit", cache: "no-store", headers: { Accept: "application/json" }, referrerPolicy: "no-referrer",
    });
  } catch {
    renderError(root, "generic");
    return;
  }
  let body = null;
  try { body = await res.json(); } catch { body = null; }
  if (!res.ok) {
    renderError(root, shareErrorKind(res.status, body?.error?.code));
    return;
  }
  if (isUnitSharePayload(body)) {
    renderUnitShare(root, unitShareViewModel(body));
  } else {
    renderProjectShare(root, shareViewModel(body || {}));
  }
}

boot();
