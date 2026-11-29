// The Inbox: things pushed to ARK from outside (InfoHub, chat, scripts) wait
// here, outside any project, until the person files them.  The Assistant
// proposes a project, parent node, line and agent for each; the person
// accepts, edits or rejects (server: routes_inbox.go, inbox_triage.go).
// Opened from the top-bar button, the project menu and ?inbox=<id> links.
import { h, clear, relativeTime, fmtDate } from "./dom.js";
import { t } from "./i18n.js";
import { icon } from "./icons.js";
import { api } from "./api.js";
import { openModal, toast } from "./components.js";
import {
  INBOX_GROUPS, FILE_TYPES, sourceName, isOpen, filterItems, acceptable, draftFor, acceptBody,
  confidenceLevel, badgeText, linkedItem,
} from "./inbox-model.js";

// ------------------------------------------------------------ top-bar button

let unseen = 0;
let polling = null;
let linkChecked = false;

function paintBadges() {
  const text = badgeText(unseen);
  for (const el of document.querySelectorAll(".inbox-top-btn .inbox-badge")) {
    el.textContent = text;
    el.hidden = !text;
  }
  for (const el of document.querySelectorAll(".inbox-top-btn")) {
    el.title = text ? t("inbox.button_unseen", { n: unseen }) : t("inbox.title");
  }
}

export async function refreshInboxCount() {
  try {
    const data = await api.inboxCount();
    unseen = Number(data.unseen) || 0;
  } catch { /* signed out, phone or offline: keep the last count */ }
  paintBadges();
}

function startPolling() {
  if (polling) return;
  polling = setInterval(() => { if (!document.hidden) refreshInboxCount(); }, 60000);
  document.addEventListener("visibilitychange", () => { if (!document.hidden) refreshInboxCount(); });
  refreshInboxCount();
}

/** The top-bar Inbox button (a `top-ctl`), with the unseen count. */
export function inboxButton(ctx) {
  startPolling();
  if (!linkChecked) {
    linkChecked = true;
    const id = linkedItem(location.search);
    if (id) setTimeout(() => openInbox(ctx, { focus: id }), 0);
  }
  const text = badgeText(unseen);
  return h("button", {
    class: "icon-btn top-ctl inbox-top-btn", type: "button", "aria-label": t("inbox.title"),
    title: text ? t("inbox.button_unseen", { n: unseen }) : t("inbox.title"),
    onclick: () => openInbox(ctx),
  }, icon("inbox"), h("span", { class: "inbox-badge", hidden: !text }, text));
}

// ------------------------------------------------------------ the view

function option(value, label, selected) {
  return h("option", { value, selected: selected ? true : undefined }, label);
}

export function openInbox(ctx, { focus = "" } = {}) {
  const state = { group: "open", source: "", project: "", query: "", data: null, editing: "", busy: false };
  const list = h("div", { class: "inbox-list", "aria-live": "polite" });
  const notice = h("div");
  const toolbar = h("div", { class: "inbox-toolbar" });
  const prefsRow = h("div", { class: "inbox-prefs" });
  const body = h("div", { class: "inbox-view" }, notice, toolbar, list, prefsRow);

  const projectName = (id) => state.data?.projects?.find((p) => p.id === id)?.name || id || "";
  const agentLabel = (value) => {
    if (!value) return t("inbox.agent.none");
    if (value === "mine") return t("inbox.agent.mine");
    return value.replace(/^label:/, "").replace(/^token:/, "");
  };

  async function load() {
    try {
      state.data = await api.inbox({ status: state.group });
    } catch (err) {
      clear(list);
      list.appendChild(h("div", { class: "notice" }, icon("alert"), h("div", null, err.message)));
      return;
    }
    render();
    if (state.group === "open" && state.data.unseen) {
      api.inboxSeen().then(() => { unseen = 0; paintBadges(); }).catch(() => {});
    }
  }

  function renderToolbar() {
    clear(toolbar);
    const tabs = h("div", { class: "segmented inbox-tabs", role: "tablist" }, ...INBOX_GROUPS.map((group) => h("button", {
      class: `seg-btn ${state.group === group ? "on" : ""}`.trim(), type: "button", role: "tab",
      "aria-selected": state.group === group ? "true" : "false",
      onclick: () => { state.group = group; state.editing = ""; load(); },
    }, t(`inbox.group.${group}`), group === "open" && state.data?.open ? h("span", { class: "pill sm" }, String(state.data.open)) : null)));
    const sources = state.data?.sources || [];
    const source = h("select", { class: "select sm", "aria-label": t("inbox.filter.source"),
      onchange: (e) => { state.source = e.target.value; render(); } },
    option("", t("inbox.filter.all_sources"), !state.source),
    ...sources.map((s) => option(s, sourceName(s), state.source === s)));
    const project = h("select", { class: "select sm", "aria-label": t("inbox.filter.project"),
      onchange: (e) => { state.project = e.target.value; render(); } },
    option("", t("inbox.filter.all_projects"), !state.project),
    ...(state.data?.projects || []).map((p) => option(p.id, p.name, state.project === p.id)));
    const search = h("input", { class: "input sm", type: "search", placeholder: t("inbox.filter.search"), value: state.query,
      oninput: (e) => { state.query = e.target.value; renderList(); } });
    const ready = acceptable(shown());
    const actions = h("div", { class: "inbox-actions" });
    if (state.group === "open") {
      actions.append(
        h("button", { class: "btn ghost sm", type: "button", disabled: state.busy, onclick: triage }, icon("sparkles", "sm"), t("inbox.triage")),
        h("button", { class: "btn primary sm", type: "button", disabled: !ready.length || state.busy,
          onclick: () => acceptMany(ready) }, icon("check", "sm"), t("inbox.accept_all", { n: ready.length })));
    }
    actions.append(h("button", { class: "btn ghost sm", type: "button", onclick: addByHand }, icon("plus", "sm"), t("inbox.add")));
    toolbar.append(tabs, h("div", { class: "inbox-filters" }, source, project, search), actions);
  }

  function renderNotice() {
    clear(notice);
    if (state.data && !state.data.model) {
      notice.appendChild(h("div", { class: "settings-note inbox-note" }, icon("info", "sm"), h("div", null, t("inbox.no_model"))));
    }
    if (state.data && !(state.data.projects || []).length) {
      notice.appendChild(h("div", { class: "settings-note inbox-note" }, icon("alert", "sm"), h("div", null, t("inbox.no_projects"))));
    }
  }

  function renderPrefs() {
    clear(prefsRow);
    const prefs = state.data?.prefs || {};
    const auto = h("input", { type: "checkbox", checked: prefs.auto_apply ? true : undefined,
      onchange: () => savePrefs({ auto_apply: auto.checked }) });
    const threshold = h("select", { class: "select sm", disabled: prefs.auto_apply ? undefined : true,
      onchange: (e) => savePrefs({ threshold: Number(e.target.value) }) },
    ...[0.8, 0.85, 0.9, 0.95].map((v) => option(String(v), `${Math.round(v * 100)}%`, Math.abs((prefs.threshold || 0.85) - v) < 0.001)));
    prefsRow.append(
      h("label", { class: "filter-check" }, auto, h("span", null, t("inbox.auto_apply"))),
      h("label", { class: "inbox-threshold" }, h("span", { class: "muted" }, t("inbox.auto_threshold")), threshold),
      h("span", { class: "muted inbox-prefs-hint" }, t("inbox.auto_hint")));
  }

  async function savePrefs(patch) {
    try {
      const data = await api.inboxPrefs({ ...(state.data?.prefs || {}), ...patch });
      state.data.prefs = data.prefs;
      renderPrefs();
      toast(t("inbox.prefs_saved"), "ok");
    } catch (err) { toast(err.message, "err"); }
  }

  const shown = () => filterItems(state.data?.items || [], state);

  function render() {
    renderNotice();
    renderToolbar();
    renderList();
    renderPrefs();
  }

  function renderList() {
    clear(list);
    const items = shown();
    if (!items.length) {
      list.appendChild(h("div", { class: "empty sm inbox-empty" }, icon("inbox"),
        h("div", null, t(state.group === "open" ? "inbox.empty_open" : "inbox.empty_other"))));
      return;
    }
    for (const item of items) list.appendChild(card(item));
    if (focus) {
      const el = list.querySelector(`[data-inbox-id="${focus}"]`);
      if (el) { el.classList.add("focus"); el.scrollIntoView({ block: "center" }); }
      focus = "";
    }
  }

  function meta(item) {
    const bits = [h("span", { class: "pill sm inbox-source" }, sourceName(item.source))];
    if (item.via) bits.push(h("span", { class: "muted" }, t("inbox.via", { label: item.via })));
    const who = [item.channel, item.sender].filter(Boolean).join(" · ");
    if (who) bits.push(h("span", { class: "muted" }, who));
    bits.push(h("span", { class: "muted", title: item.received_at }, relativeTime(item.received_at)));
    if (item.due_at) bits.push(h("span", { class: "pill sm" }, icon("calendar", "sm"), fmtDate(item.due_at)));
    if (item.source_url) {
      bits.push(h("a", { href: item.source_url, target: "_blank", rel: "noopener noreferrer", class: "inbox-link" },
        icon("external", "sm"), t("inbox.source_link")));
    }
    return h("div", { class: "inbox-meta" }, ...bits);
  }

  function proposalBox(item) {
    const p = item.proposal;
    if (item.status === "filed") {
      return h("div", { class: "inbox-proposal filed" }, icon("check", "sm"),
        h("span", null, t("inbox.filed_as", { uid: item.filed_uid || "", project: item.filed_project_name || item.filed_project || "" })));
    }
    if (item.status === "rejected") {
      return h("div", { class: "inbox-proposal rejected" }, icon("ban", "sm"), h("span", null, t("inbox.rejected")));
    }
    if (!p) {
      return h("div", { class: "inbox-proposal empty" }, icon("clock", "sm"),
        h("span", null, item.project ? t("inbox.for_project", { project: projectName(item.project) }) : t("inbox.waiting")));
    }
    const level = confidenceLevel(p.confidence);
    const parts = [h("b", null, p.project_name || projectName(p.project))];
    if (p.parent) parts.push(h("span", null, " › ", h("code", null, p.parent), p.parent_title ? ` ${p.parent_title}` : ""));
    if (p.line) parts.push(h("span", { class: "pill sm" }, p.line_name || p.line));
    parts.push(h("span", { class: "pill sm" }, t(`type.${p.type}`) || p.type));
    if (p.agent) parts.push(h("span", { class: "pill sm" }, icon("cpu", "sm"), agentLabel(p.agent)));
    return h("div", { class: "inbox-proposal" },
      h("div", { class: "inbox-proposal-main" }, icon("sparkles", "sm"), ...parts),
      h("div", { class: "inbox-proposal-why muted" },
        h("span", { class: `pill sm conf-${level}` }, t(`inbox.conf.${level}`)),
        p.by === "heuristic" ? h("span", null, t("inbox.by_heuristic")) : null,
        p.reason ? h("span", null, p.reason) : null));
  }

  function editForm(item) {
    const d = draftFor(item);
    const projects = state.data?.projects || [];
    const project = h("select", { class: "select" }, option("", t("inbox.edit.choose_project"), !d.project),
      ...projects.map((p) => option(p.id, p.name, p.id === d.project)));
    const parent = h("input", { class: "input", value: d.parent, placeholder: t("inbox.edit.parent_placeholder"), maxlength: 40 });
    const line = h("input", { class: "input", value: d.line, placeholder: t("inbox.edit.line_placeholder"), maxlength: 120 });
    const type = h("select", { class: "select" }, ...FILE_TYPES.map((x) => option(x, t(`type.${x}`) || x, x === d.type)));
    const title = h("input", { class: "input", value: d.title, maxlength: 200 });
    const agents = state.data?.agents || [];
    const agent = h("select", { class: "select" }, option("", t("inbox.agent.none"), !d.agent),
      ...agents.map((a) => option(a.value, a.value === "mine" ? t("inbox.agent.mine") : a.label, a.value === d.agent)));
    const field = (label, el) => h("div", { class: "field" }, h("label", null, label), el);
    return h("div", { class: "inbox-edit" },
      h("div", { class: "inbox-edit-grid" },
        field(t("inbox.edit.project"), project), field(t("inbox.edit.type"), type),
        field(t("inbox.edit.parent"), parent), field(t("inbox.edit.line"), line),
        field(t("inbox.edit.title"), title), field(t("inbox.edit.agent"), agent)),
      h("div", { class: "inbox-edit-actions" },
        h("button", { class: "btn ghost sm", type: "button", onclick: () => { state.editing = ""; renderList(); } }, t("action.cancel")),
        h("button", { class: "btn primary sm", type: "button", onclick: () => accept(item, acceptBody(item, {
          project: project.value, parent: parent.value, line: line.value, type: type.value, title: title.value, agent: agent.value,
        })) }, icon("check", "sm"), t("inbox.edit.accept"))));
  }

  function card(item) {
    const open = isOpen(item);
    const actions = h("div", { class: "inbox-card-actions" });
    if (open) {
      actions.append(
        h("button", { class: "btn primary sm", type: "button", disabled: !(item.proposal?.project || item.project),
          title: item.proposal?.project || item.project ? "" : t("inbox.edit.choose_project"),
          onclick: () => accept(item, {}) }, icon("check", "sm"), t("inbox.accept")),
        h("button", { class: "btn ghost sm", type: "button", onclick: () => { state.editing = item.id; renderList(); } },
          icon("edit", "sm"), t("inbox.edit")),
        h("button", { class: "btn ghost sm", type: "button", onclick: () => op(item, "triage") }, icon("refresh", "sm"), t("inbox.again")),
        h("button", { class: "ghost-btn danger sm", type: "button", onclick: () => op(item, "reject") }, icon("ban", "sm"), t("inbox.reject")));
    } else if (item.status === "rejected") {
      actions.append(
        h("button", { class: "btn ghost sm", type: "button", onclick: () => op(item, "reopen") }, icon("refresh", "sm"), t("inbox.reopen")),
        h("button", { class: "ghost-btn danger sm", type: "button", onclick: () => op(item, "delete") }, icon("trash", "sm"), t("inbox.delete")));
    } else {
      actions.append(h("button", { class: "ghost-btn danger sm", type: "button", onclick: () => op(item, "delete") }, icon("trash", "sm"), t("inbox.remove")));
    }
    const excerpt = String(item.body || "").trim();
    return h("article", { class: `inbox-card ${item.seen ? "" : "unseen"} status-${item.status}`.trim(), "data-inbox-id": item.id },
      h("div", { class: "inbox-card-head" }, h("h4", null, item.title), meta(item)),
      excerpt ? h("p", { class: "inbox-body" }, excerpt.length > 420 ? `${excerpt.slice(0, 420)}…` : excerpt) : null,
      proposalBox(item),
      state.editing === item.id ? editForm(item) : actions);
  }

  async function accept(item, body) {
    try {
      const data = await api.inboxItem(item.id, "accept", body);
      toast(t("inbox.accepted", { uid: data.unit?.uid || "", project: projectName(data.unit?.project) }), "ok");
      state.editing = "";
      await load();
    } catch (err) { toast(err.message, "err"); }
  }

  async function acceptMany(items) {
    state.busy = true;
    renderToolbar();
    try {
      const data = await api.inboxAcceptMany(items.map((x) => x.id));
      const failed = (data.results || []).filter((r) => !r.ok);
      toast(t("inbox.accepted_many", { n: data.filed || 0 }) + (failed.length ? ` ${t("inbox.failed_many", { n: failed.length })}` : ""),
        failed.length ? "err" : "ok");
    } catch (err) { toast(err.message, "err"); }
    state.busy = false;
    await load();
  }

  async function op(item, name) {
    try {
      await api.inboxItem(item.id, name, {});
      if (name === "reject") toast(t("inbox.rejected_toast"), "ok");
      await load();
    } catch (err) { toast(err.message, "err"); }
  }

  async function triage() {
    state.busy = true;
    renderToolbar();
    try {
      await api.inboxTriage();
      toast(t("inbox.triage_started"), "ok");
      setTimeout(load, 4000);
      setTimeout(load, 15000);
    } catch (err) { toast(err.message, "err"); }
    state.busy = false;
    renderToolbar();
  }

  function addByHand() {
    const title = h("input", { class: "input", maxlength: 200, placeholder: t("inbox.add_title") });
    const text = h("textarea", { class: "input", rows: 4, placeholder: t("inbox.add_body") });
    const link = h("input", { class: "input", type: "url", placeholder: "https://" }); // i18n-ignore: URL scheme
    openModal({
      title: t("inbox.add"),
      body: h("div", { class: "stack" }, title, text, link),
      actions: [
        { label: t("action.cancel"), ghost: true },
        {
          label: t("inbox.add_go"), primary: true,
          onClick: async () => {
            try {
              await api.inboxAdd({ title: title.value, body: text.value, source_url: link.value.trim() || undefined });
            } catch (err) { toast(err.message, "err"); return false; }
            toast(t("inbox.added"), "ok");
            setTimeout(() => openInbox(ctx), 0);
          },
        },
      ],
    });
  }

  openModal({ title: t("inbox.title"), body, wide: true, onClose: () => refreshInboxCount() });
  list.appendChild(h("div", { class: "loading" }, h("span", { class: "spinner" }), t("action.loading")));
  load();
}
