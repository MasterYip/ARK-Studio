// Ideas › Import from another ARK project.  The Import pane works as it does
// for InfoHub: the source graph on the left (read only), drag nodes onto
// this project's graph to import them (a copy), drop on a node to put them
// under it; the second filter tab holds ARK's own filters for the source.
// Server: /api/import-ark/{graph,unit,preview,apply} (routes_importark.go).

import { h, clear, richText, typeBadge, statusPill, fmtDateTime } from "./dom.js";
import { api } from "./api.js";
import { t, getLang } from "./i18n.js";
import { icon } from "./icons.js";
import { GraphView } from "./graph.js";
import { toast, renderFilterRail } from "./components.js";
import { emptyFilters, normalizeFilters, toggleTypeFilter, toggleStatusFilter, toggleImportanceFilter, RECENT_DAYS, baseTypes } from "./state.js";
import {
  importSources, pickImportSource, isArkSource, importGraphParams, importRequest, markImported,
} from "./import-ark-model.js";
import { placeFloating } from "./floating-position.js";
import { applyRailGroup } from "./filter-group-model.js";

const SOURCE_KEY = "ark.importSource";

function savedSource(projectId) {
  try { return localStorage.getItem(`${SOURCE_KEY}.${projectId}`) || ""; } catch { return ""; }
}

// The source list and the chosen source, kept on S.
export function syncImportSource(S) {
  const sources = importSources(S.projects, S.project?.id);
  S.importSources = sources;
  S.importSource = pickImportSource(S.importSource || savedSource(S.project?.id), sources);
  S.importSourceName = sources.find((s) => s.id === S.importSource)?.name || "";
  return sources;
}

export function setImportSource(ctx, id) {
  const S = ctx.S;
  if (S.importSource === id) return;
  S.importSource = id;
  try { localStorage.setItem(`${SOURCE_KEY}.${S.project?.id}`, id); } catch { /* ignore */ }
  S.importFilters = emptyFilters();
  S.importData = null;
  S.filterTab = "infohub";
  closeSourceCard();
  ctx.refresh();
}

export function importSourceSelect(ctx) {
  const S = ctx.S;
  const options = () => (S.importSources || []).map((s) => h("option", { value: s.id, selected: s.id === S.importSource ? true : undefined }, s.name));
  const select = h("select", {
    class: "select import-source", "aria-label": t("import_ark.source"),
    onchange: (event) => setImportSource(ctx, event.target.value),
  }, ...options());
  select.value = S.importSource || "";
  // The project list can arrive after the pane was drawn: offer what it has now.
  const sync = () => {
    const before = (S.importSources || []).map((s) => s.id).join();
    syncImportSource(S);
    if ((S.importSources || []).map((s) => s.id).join() === before) return;
    select.replaceChildren(...options());
    select.value = S.importSource || "";
  };
  select.addEventListener("pointerdown", sync);
  select.addEventListener("focus", sync);
  return select;
}

// ------------------------------------------------------------------ pane
// The head both Import panes (and this project's pane beside them) share:
// row 1 the title or source picker and the node count, row 2 a short note
// and, on the source side, the import controls.  Same height everywhere, so
// the graph toolbars below line up.
export function splitPaneHead({ title, count = null, extra = null, note = "", noteTitle = "", actions = null }) {
  return h("div", { class: "ideas-pane-head split-pane-head" },
    h("div", { class: "split-pane-row" },
      h("div", { class: "ideas-pane-title" }, title), extra,
      count != null ? h("span", { class: "split-pane-count" }, count) : null),
    h("div", { class: "split-pane-row" },
      h("div", { class: "ideas-pane-sub", title: noteTitle || note }, note), actions));
}

export function arkImportPane(ctx, S, getRightGraph) {
  const project = S.importSource;
  const host = h("div", { class: "graph-host ideas-graph" });
  const count = h("span", null, "—");
  const importedNote = h("span", { class: "import-ark-imported", hidden: true });
  const pane = h("section", { class: "ideas-pane infohub-pane import-ark-pane", "data-import-source": project },
    splitPaneHead({
      title: importSourceSelect(ctx), count, extra: importedNote,
      note: t("import_ark.hint"), noteTitle: t("import_ark.pane_note"),
    }),
    host);
  const graph = new GraphView(host, {
    cameraKey: `import-ark:${project}`,
    persistLayout: false,
    labelBudget: true,
    externalDrag: true,
    readOnly: true,
    foreign: true, // node ids of another project: no hover prefetch here
    // A click (or double-click) shows the node; importing is a drag, the
    // card's Import button or Import shown.
    onSelect: (node, dbl, event) => {
      if (node) openSourceCard(ctx, project, node, event ? { x: event.clientX, y: event.clientY } : null);
      else closeSourceCard();
    },
    onExternalDrop: (nodes, event) => dropImport(ctx, project, nodes, event, getRightGraph()),
  });
  ctx.trackGraph(graph);
  let version = 0;
  async function load(preserveCamera = false) {
    const mine = ++version;
    try {
      const data = await api.importArkGraph(importGraphParams(project, S.importFilters));
      if (mine !== version) return;
      if (data.project?.id && data.project.id !== project) return; // a reply for another source
      const marked = markImported(data.nodes, data.imported);
      S.importData = { ...data, nodes: marked.nodes };
      S.importFacets = data.facets || {};
      clear(count);
      count.append(t("import_ark.count", { n: data.nodes.length }));
      importedNote.hidden = !marked.count;
      importedNote.textContent = marked.count ? t("import_ark.imported_n", { n: marked.count }) : "";
      graph.setData(marked.nodes, data.edges, { selected: null, layout: "force", preserveCamera });
      repaintRail(ctx);
    } catch (err) {
      if (mine !== version) return;
      clear(host);
      host.appendChild(h("div", { class: "empty sm", style: { padding: "24px" } }, err.message));
    }
  }
  ctx.updateArkImportGraph = () => load(true);
  load(false);
  return pane;
}

async function dropImport(ctx, project, sourceNodes, event, right) {
  const nodes = (Array.isArray(sourceNodes) ? sourceNodes : [sourceNodes]).filter(Boolean);
  if (!nodes.length || !right) return;
  closeSourceCard();
  // A drag copies the dragged nodes only; the card's "Import with child
  // nodes" takes a subtree.
  let result;
  try {
    result = await api.importArkApply(importRequest({ project, uids: nodes.map((n) => n.uid), lang: getLang() }));
  } catch (err) { toast(err.message, "err"); return; }
  const rect = right.canvas.getBoundingClientRect();
  const base = right._world(event.clientX - rect.left, event.clientY - rect.top);
  const target = right._hit(event);
  const newUid = new Map((result.units || []).map((u) => [u.uid, u]));
  const created = new Map((result.created || []).map((u) => [u.uid, u]));
  for (let index = 0; index < nodes.length; index++) {
    const plan = newUid.get(nodes[index].uid);
    const unit = plan && created.get(plan.new_uid);
    if (!unit) continue;
    let link = null;
    if (target) {
      try { link = await api.createLink({ source: unit.id, target: target.id, relation: "part_of" }); } catch { /* the copy stays */ }
    }
    const angle = index * 2.399963, radius = index ? 48 + Math.floor(index / 6) * 24 : 0;
    right.addNodeAt(unit, { x: base.x + Math.cos(angle) * radius, y: base.y + Math.sin(angle) * radius },
      link ? { ...link, source: unit.id, target: target.id, relation: "part_of" } : null);
  }
  toast(result.imported ? t("import_ark.done", { n: result.imported, skipped: result.skipped || 0 }) : t("import_ark.already"), "ok");
  if ((result.imported || 0) > nodes.length) ctx.refresh();
  ctx.updateArkImportGraph?.(); // grey the source nodes that now have a copy
}

// ------------------------------------------------------------------ card
// A source node's details: a floating read-only card, like a node preview
// elsewhere, with the data of the source project.  Its [[refs]] point into
// the source project.  Nothing is imported until a button is pressed.
let sourceCard = null;
let sourceCardCleanup = null;
let sourceCardVersion = 0;

export function closeSourceCard() {
  sourceCardVersion += 1;
  sourceCardCleanup?.();
  sourceCardCleanup = null;
  sourceCard?.remove();
  sourceCard = null;
}

export async function openSourceCard(ctx, project, node, point = null) {
  closeSourceCard();
  const mine = sourceCardVersion;
  const body = h("div", { class: "drawer-body import-source-body" },
    h("p", { class: "unit-ref-message", role: "status" }, t("refs.loading")));
  const title = h("div", { class: "drawer-title-static" }, node.title || node.uid);
  const card = h("aside", {
    class: "drawer floating import-source-card", role: "complementary", "aria-label": t("import_ark.card_aria"),
    "data-source-uid": node.uid,
  },
  h("div", { class: "drawer-head" }, title, h("span", { class: "spacer" }),
    h("button", {
      class: "icon-btn", type: "button", title: t("action.close"), "aria-label": t("action.close"), onclick: () => closeSourceCard(),
    }, icon("x", "sm"))),
  body);
  sourceCard = card;
  (document.getElementById("overlay-root") || document.body).appendChild(card);
  placeFloating(card, point);
  // The card closes when it loses focus: any press outside it (the graph
  // background, a node, which also starts a drag, another pane, a toolbar),
  // Esc, or the window losing focus.  A click on a source node opens that
  // node's card again (onSelect on release).
  const onDown = (event) => {
    if (sourceCard && !sourceCard.contains(event.target)) closeSourceCard();
  };
  const onKey = (event) => { if (event.key === "Escape" && sourceCard) { event.stopPropagation(); closeSourceCard(); } };
  const onBlur = () => closeSourceCard();
  document.addEventListener("pointerdown", onDown, true);
  document.addEventListener("keydown", onKey, true);
  window.addEventListener("blur", onBlur);
  sourceCardCleanup = () => {
    document.removeEventListener("pointerdown", onDown, true);
    document.removeEventListener("keydown", onKey, true);
    window.removeEventListener("blur", onBlur);
  };
  let data;
  try { data = await api.importArkUnit(project, node.uid); } catch (err) {
    if (mine !== sourceCardVersion) return;
    body.querySelector(".unit-ref-message").textContent = err.message;
    return;
  }
  if (mine !== sourceCardVersion) return;
  const unit = data.unit || {};
  const rich = richText(unit.body || "");
  for (const link of rich.querySelectorAll?.("a.rich-unit-link[data-unit-ref]") || []) {
    if (!link.dataset.unitRef.includes("/")) link.dataset.unitRef = `${project}/${link.dataset.unitRef}`;
  }
  const importedAs = node.importedAs || "";
  const tags = (unit.tags || []).filter((tag) => !/^(type|status|importance):/.test(tag));
  title.textContent = unit.title || node.title || node.uid;
  clear(body);
  body.append(
    h("div", { class: "row tight import-source-meta" }, typeBadge(unit.type), h("code", null, unit.uid || node.uid), statusPill(unit.status),
      h("span", { class: "muted" }, t("import_ark.from", { name: data.project?.name || project })),
      importedAs ? h("span", { class: "pill" }, t("import_ark.imported_as", { uid: importedAs })) : null),
    tags.length ? h("div", { class: "import-source-tags" }, ...tags.slice(0, 24).map((tag) => h("span", { class: "pill" }, tag))) : "",
    unit.updated_at ? h("div", { class: "muted import-source-date" }, `${t("inspector.updated")}: ${fmtDateTime(unit.updated_at)}`) : "",
    unit.body ? h("div", { class: "rich" }, rich) : h("p", { class: "muted" }, t("import_ark.no_body")));
  const run = (withChildren) => async () => {
    closeSourceCard();
    await importNow(ctx, project, [node.uid], withChildren);
  };
  card.appendChild(h("div", { class: "drawer-foot" },
    h("span", { class: "muted import-source-foot-note" }, t("import_ark.card_note")),
    h("span", { class: "spacer" }),
    h("button", { class: "btn sm ghost", type: "button", "data-import-with-children": "", onclick: run(true) }, t("import_ark.import_with_children")),
    h("button", { class: "btn sm primary", type: "button", "data-import-one": "", onclick: run(false) },
      icon("download", "sm"), t("import_ark.import_this"))));
}

async function importNow(ctx, project, uids, withChildren) {
  try {
    const result = await api.importArkApply(importRequest({ project, uids, withChildren, lang: getLang() }));
    toast(result.imported ? t("import_ark.done", { n: result.imported, skipped: result.skipped || 0 }) : t("import_ark.already"), "ok");
    await ctx.refresh();
    ctx.updateArkImportGraph?.();
  } catch (err) { toast(err.message, "err"); }
}

// ------------------------------------------------------------------ rail
function repaintRail(ctx) {
  const rail = document.querySelector(".rail");
  if (!rail || ctx.S.tab !== "ideas" || ctx.S.filterTab !== "infohub" || !isArkSource(ctx.S.importSource)) return;
  renderFilterRail(rail, ctx); // keeps scroll, focus and open groups
}

// ARK's own filter rail, bound to the source's filters (S.importFilters).
export function renderArkImportRail(host, ctx) {
  const S = ctx.S;
  S.importFilters = normalizeFilters(S.importFilters || emptyFilters());
  const state = {
    filters: S.importFilters, facets: S.importFacets || {}, tab: "map", sub: null, filterTab: "ark",
    vocab: S.vocab, session: S.session, project: { id: S.importSource }, units: [], railOpen: S.railOpen,
  };
  const changed = () => { S.importFilters = state.filters; ctx.updateArkImportGraph?.(); };
  const proxy = {
    S: state,
    setFilter: (key, value) => { state.filters[key] = value; changed(); },
    setTimeMode: (mode) => { state.filters.timeMode = ["all", "timeline", "recent", "overdue"].includes(mode) ? mode : "all"; changed(); },
    setRecentDays: (days) => {
      state.filters.recentDays = RECENT_DAYS.includes(Number(days)) ? Number(days) : 7;
      state.filters.timeMode = "recent";
      changed();
    },
    setTimeRange: (from, to) => { state.filters.timeMode = "timeline"; state.filters.from = from || ""; state.filters.to = to || ""; changed(); },
    toggleFilterValue: (key, value) => {
      // Every type: the rail shows the Map scope, not this tab's.
      if (key === "types") toggleTypeFilter(state.filters, value, baseTypes("map"));
      else {
        const list = state.filters[key] || [];
        state.filters[key] = list.includes(value) ? list.filter((x) => x !== value) : [...list, value];
      }
      changed();
    },
    toggleAllTypes: (selected) => { state.filters.types = []; state.filters.typesNone = !selected; changed(); },
    toggleStatus: (status, base) => { toggleStatusFilter(state.filters, status, base); changed(); },
    toggleAllStatuses: (selected) => { state.filters.statuses = []; state.filters.statusesNone = !selected; changed(); },
    toggleImportance: (value, base) => { toggleImportanceFilter(state.filters, value, base); changed(); },
    toggleAllImportance: (selected) => { state.filters.importanceLevels = []; state.filters.importanceNone = !selected; changed(); },
    clearFilters: () => { state.filters = emptyFilters(); changed(); },
    applyFilterGroup: (group, action, base, value) => { applyRailGroup(state.filters, group, action, base, value); changed(); },
    closeFilters: () => ctx.closeFilters?.(),
  };
  renderFilterRail(host, proxy, { embedded: true });
}
