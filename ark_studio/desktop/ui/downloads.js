// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// ARK Studio desktop: the Downloads window (src/download_tasks.rs). The
// app pushes the list while the window is shown (window.__arkDownloads);
// rows are updated in place so buttons keep focus and hover.
import { t, applyI18n } from "./i18n.js";
import { listView } from "./downloads-model.js";

const invoke = (cmd, args = {}) => window.__TAURI_INTERNALS__.invoke(cmd, args);
const $ = (id) => document.getElementById(id);
const list = $("dl-list");

function el(tag, cls, text) {
  const node = document.createElement(tag);
  if (cls) node.className = cls;
  if (text != null) node.textContent = text;
  return node;
}

function showError(err) {
  const box = $("dl-error");
  const text = err ? String(err?.message || err) : "";
  box.textContent = text;
  box.classList.toggle("hidden", !text);
  if (text) setTimeout(() => box.classList.add("hidden"), 6000);
}

async function run(cmd, args) {
  try {
    render(await invoke(cmd, args));
    showError("");
  } catch (err) {
    showError(err);
  }
}

function rowNode(id) {
  const li = el("li", "dl-row");
  li.dataset.id = String(id);
  const main = el("div", "dl-main");
  const name = el("div", "dl-name");
  const bar = el("div", "dl-bar");
  bar.setAttribute("role", "progressbar");
  bar.setAttribute("aria-valuemin", "0");
  bar.setAttribute("aria-valuemax", "100");
  bar.append(el("span", "dl-fill"));
  const meta = el("div", "dl-meta");
  const source = el("div", "dl-source");
  main.append(name, bar, meta, source);
  const actions = el("div", "dl-actions");
  li.append(main, actions);
  return li;
}

function fill(li, row) {
  li.className = `dl-row${row.tone ? ` is-${row.tone}` : ""}`;
  const [main, actions] = li.children;
  const [name, bar, meta, source] = main.children;
  name.textContent = row.name;
  name.title = row.title || row.name;
  bar.className = `dl-bar${row.bar ? ` is-${row.bar}` : " hidden"}`;
  if (row.percent == null) bar.removeAttribute("aria-valuenow");
  else bar.setAttribute("aria-valuenow", String(row.percent));
  bar.firstChild.style.width = row.bar === "run" || row.bar === "still" ? `${row.percent ?? 0}%` : "";
  meta.textContent = row.meta;
  source.textContent = row.source;
  source.classList.toggle("hidden", !row.source);
  const key = row.actions.map((a) => a.id).join(",");
  if (actions.dataset.key !== key) {
    actions.dataset.key = key;
    actions.replaceChildren(...row.actions.map((a) => {
      const b = el("button", a.icon ? "dl-act dl-x" : "dl-act", a.icon ? "×" : a.label);
      b.type = "button";
      b.dataset.action = a.id;
      if (a.icon) {
        b.title = a.label;
        b.setAttribute("aria-label", a.label);
      }
      return b;
    }));
  }
}

function render(data) {
  if (!data) return;
  const view = listView(data, t);
  $("dl-count").textContent = view.count;
  $("dl-clear").disabled = !view.canClear;
  $("dl-folder").textContent = view.folder;
  $("dl-folder").title = view.folder;
  $("dl-reset").classList.toggle("hidden", !view.customFolder);
  $("dl-empty").classList.toggle("hidden", view.rows.length > 0);
  const existing = new Map([...list.children].map((li) => [li.dataset.id, li]));
  const wanted = view.rows.map((row) => {
    const key = String(row.id);
    const li = existing.get(key) || rowNode(key);
    existing.delete(key);
    fill(li, row);
    return li;
  });
  for (const gone of existing.values()) gone.remove();
  // Reorder only when needed: moving a node would drop its focus.
  wanted.forEach((li, i) => {
    if (list.children[i] !== li) list.insertBefore(li, list.children[i] || null);
  });
}

list.addEventListener("click", (e) => {
  const button = e.target.closest?.("button[data-action]");
  const li = button?.closest(".dl-row");
  if (!button || !li || li.dataset.id === "update") return;
  run("download_action", { id: Number(li.dataset.id), action: button.dataset.action });
});
$("dl-clear").addEventListener("click", () => run("downloads_clear"));
$("dl-change").addEventListener("click", () => run("choose_download_dir", { reset: false }));
$("dl-reset").addEventListener("click", () => run("choose_download_dir", { reset: true }));
document.addEventListener("keydown", (e) => {
  if (e.key === "Escape") invoke("close_window").catch(() => {});
});

window.__arkDownloads = render;
applyI18n();
document.title = t("dl.window_title");
run("downloads_list");
