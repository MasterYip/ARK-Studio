// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// ARK Studio desktop: the Settings page (bundled; tray "Settings…", the
// local ARK page's "Connect to a server…" and the status page open it).
import { t, applyI18n } from "./i18n.js";
import { unreachableMessage } from "./connect-model.js";
import { bypassText, platformNote, proxyConfig, proxyPatch, restartNeeded } from "./proxy-model.js";
import { progressBusy, progressThrottle, progressView, updateProgress } from "./update-progress-model.js";

const invoke = (cmd, args = {}) => window.__TAURI_INTERNALS__.invoke(cmd, args);
const $ = (id) => document.getElementById(id);

let state = null;
// The download of "Update and restart" (update_progress command and the
// shell's "ark:desktop-update-progress" events).
let progress = null;
let installFailed = false;

function showStatus(prefix, text, { busy = false, error = false, log = "", openAnyway = false, showLog = false } = {}) {
  const box = $(`${prefix}-status`);
  box.classList.remove("hidden");
  box.classList.toggle("is-busy", busy);
  box.classList.toggle("is-error", error);
  $(`${prefix}-status-text`).textContent = text;
  const logEl = $(`${prefix}-status-log`);
  if (logEl) {
    logEl.textContent = log;
    logEl.classList.toggle("hidden", !log);
  }
  $("open-anyway").classList.toggle("hidden", !(prefix === "remote" && openAnyway));
  if (prefix === "local") $("show-log").classList.toggle("hidden", !showLog);
}

function hideStatus(prefix) {
  $(`${prefix}-status`).classList.add("hidden");
}

function splitError(err) {
  const text = String(err?.message || err || "");
  const at = text.indexOf("\n\n");
  return at < 0 ? { message: text, log: "" } : { message: text.slice(0, at), log: text.slice(at + 2) };
}

function renderLocalState() {
  $("local-state").textContent = state.local ? t("local.running", { port: state.local.port }) : t("local.stopped");
  $("local-state").classList.toggle("on", !!state.local);
}

function renderServers() {
  const list = $("recent");
  const data = $("remote-history");
  list.replaceChildren();
  data.replaceChildren();
  for (const server of state.servers || []) {
    const opt = document.createElement("option");
    opt.value = server.url;
    data.append(opt);
    const li = document.createElement("li");
    const label = document.createElement("span");
    label.className = "server-label";
    const name = document.createElement("b");
    name.textContent = server.label;
    const url = document.createElement("small");
    url.textContent = server.linked
      ? `${server.url} · ${t("servers.linked", { user: server.user || "?" })}`
      : server.url;
    label.append(name, url);
    label.title = server.url;
    // Desktop link: the app lists and creates projects there (a revocable
    // device token; no password). Link on the server's own page.
    const link = document.createElement("button");
    link.type = "button";
    link.className = "btn small";
    link.textContent = server.linked ? t("servers.unlink") : t("servers.link");
    link.title = server.linked ? t("servers.unlink_hint") : t("servers.link_hint");
    link.addEventListener("click", async () => {
      try {
        if (server.linked) {
          await invoke("unlink_server", { url: server.url });
          state = await invoke("get_state");
          renderServers();
        } else {
          await invoke("open_server", { url: server.url, link: true, force: false });
        }
      } catch (err) {
        showStatus("remote", splitError(err).message, { error: true });
      }
    });
    const open = document.createElement("button");
    open.type = "button";
    open.className = "btn small";
    open.textContent = t("servers.open");
    open.addEventListener("click", () => { $("remote-url").value = server.url; connectRemote(); });
    const remove = document.createElement("button");
    remove.type = "button";
    remove.className = "remove";
    remove.textContent = "×";
    remove.title = t("remote.forget");
    remove.setAttribute("aria-label", `${t("remote.forget")}: ${server.url}`);
    remove.addEventListener("click", async () => {
      await invoke("forget_remote", { url: server.url });
      state.servers = state.servers.filter((s) => s.url !== server.url);
      renderServers();
    });
    li.append(label, link, open, remove);
    list.append(li);
  }
  if (!list.children.length) {
    const li = document.createElement("li");
    const span = document.createElement("span");
    span.className = "path";
    span.textContent = t("servers.none");
    li.append(span);
    list.append(li);
  }
}

function renderRoots() {
  const list = $("roots");
  list.replaceChildren();
  for (const root of state.settings.localOpenRoots || []) {
    const li = document.createElement("li");
    const span = document.createElement("span");
    span.className = "path";
    span.textContent = root;
    const remove = document.createElement("button");
    remove.type = "button";
    remove.className = "remove";
    remove.textContent = "×";
    remove.setAttribute("aria-label", `${t("settings.remove")}: ${root}`);
    remove.addEventListener("click", () => saveRoots(state.settings.localOpenRoots.filter((r) => r !== root)));
    li.append(span, remove);
    list.append(li);
  }
  if (!list.children.length) {
    const li = document.createElement("li");
    const span = document.createElement("span");
    span.className = "path";
    span.textContent = t("settings.no_folders");
    li.append(span);
    list.append(li);
  }
}

async function saveRoots(roots) {
  state.settings = await invoke("save_settings", { patch: { localOpenRoots: roots } });
  renderRoots();
}

async function applyLocal(event) {
  event?.preventDefault();
  const root = $("local-root").value.trim();
  const port = Number($("local-port").value) || 0;
  if (port && (port < 1024 || port > 65535)) {
    showStatus("local", t("local.port_invalid"), { error: true });
    return;
  }
  $("start-local").disabled = true;
  showStatus("local", t("local.starting"), { busy: true });
  try {
    const res = await invoke("connect_local", { root, port });
    // The main window now shows the local Home; this window hides.
    state.local = { port: res.port };
    renderLocalState();
    showStatus("local", res.fallback ? t("local.fallback", { port: res.port, requested: res.requestedPort }) : t("local.applied", { port: res.port }));
  } catch (err) {
    const { message, log } = splitError(err);
    showStatus("local", message, { error: true, log, showLog: true });
  } finally {
    $("start-local").disabled = !state.serverFound;
  }
}

async function connectRemote(event, { force = false } = {}) {
  event?.preventDefault();
  const raw = $("remote-url").value.trim();
  if (!raw) {
    showStatus("remote", t("remote.empty"), { error: true });
    return;
  }
  $("connect-remote").disabled = true;
  showStatus("remote", t("remote.checking"), { busy: true });
  try {
    const res = await invoke("connect_remote", { url: raw, force });
    if (res.opened) {
      hideStatus("remote");
      state = await invoke("get_state");
      renderServers();
    } else {
      showStatus("remote", unreachableMessage(res, raw, t), { error: true, openAnyway: true });
    }
  } catch (err) {
    showStatus("remote", splitError(err).message || t("remote.invalid"), { error: true });
  } finally {
    $("connect-remote").disabled = false;
  }
}

// About: the version, and with the updater built in the update controls.
// Installer builds update themselves; the portable build downloads.
function renderAbout(message = "", { busy = false, error = false } = {}) {
  const u = state.update || {};
  const on = !!u.enabled;
  const available = on ? u.available : null;
  const view = progressView(progress);
  const running = progressBusy(progress);
  if (running) {
    message = t(view.label[0], view.label[1]);
    busy = true;
    error = false;
  } else if (!message && view?.phase === "failed") {
    message = t(view.label[0], view.label[1]);
    error = true;
  }
  const retry = installFailed || view?.phase === "failed";
  $("about-version").textContent = t("about.version", { version: state.version });
  $("check-update").classList.toggle("hidden", !on);
  $("auto-check-row").classList.toggle("hidden", !on);
  $("auto-check").checked = !!u.autoCheck;
  $("install-update").classList.toggle("hidden", !((available && u.selfInstall) || (running && on)));
  $("install-update").textContent = t(retry && !running ? "about.retry" : "about.install");
  $("download-update").classList.toggle("hidden", !(available && !u.selfInstall));
  for (const id of ["check-update", "install-update", "download-update"]) $(id).disabled = busy;
  let text = message;
  if (!text && available) text = t(u.selfInstall ? "about.available" : "about.available_portable", { version: available });
  const p = $("update-text");
  p.textContent = text;
  p.classList.toggle("hidden", !text);
  p.classList.toggle("is-error", error);
  renderProgress(view);
}

// The bar under the status line: size, percent and speed while downloading,
// a moving bar while the size is unknown, full while installing.
function renderProgress(view = progressView(progress)) {
  const box = $("update-progress");
  const show = !!view && view.phase !== "failed";
  box.classList.toggle("hidden", !show);
  if (!show) return;
  const bar = $("update-progress-bar");
  const known = view.percent !== null;
  bar.classList.toggle("is-indeterminate", !known);
  if (known) bar.setAttribute("aria-valuenow", String(view.percent));
  else bar.removeAttribute("aria-valuenow");
  bar.setAttribute("aria-label", t(view.label[0], view.label[1]));
  $("update-progress-fill").style.width = known ? `${view.percent}%` : "";
  $("update-progress-size").textContent = view.size;
  $("update-progress-speed").textContent = view.speed;
}

function watchProgress() {
  const throttle = progressThrottle();
  const take = (raw) => {
    if (!throttle.due(raw)) return;
    const next = updateProgress(raw);
    const phaseChanged = next.phase !== (progress?.phase || "idle");
    progress = next;
    if (phaseChanged) renderAbout(); else renderProgress();
  };
  window.addEventListener("ark:desktop-update-progress", (event) => take(event.detail));
  // Opened mid-download: the state so far.
  invoke("update_progress").then(take, () => {});
}

async function checkUpdate() {
  renderAbout(t("about.checking"), { busy: true });
  try {
    state.update = await invoke("check_update", { install: false });
    renderAbout(state.update.available ? "" : t("about.up_to_date"));
  } catch (err) {
    renderAbout(t("about.check_failed", { error: splitError(err).message }), { error: true });
  }
}

async function installUpdate() {
  installFailed = false;
  renderAbout(t("about.installing"), { busy: true });
  try {
    // On success ARK Studio restarts into the new version.
    state.update = await invoke("check_update", { install: true });
    renderAbout(state.update.available ? "" : t("about.up_to_date"));
  } catch (err) {
    installFailed = true;
    renderAbout(t("about.install_failed", { error: splitError(err).message }), { error: true });
  }
}

// Settings › Proxy: system / no proxy / custom. Rust requests follow a
// change at once; the window (Windows) and the local server at the next start.
function proxyMode() {
  return document.querySelector('input[name="proxy-mode"]:checked')?.value || "system";
}

function renderProxyForm() {
  $("proxy-custom").classList.toggle("hidden", proxyMode() !== "custom");
}

function renderProxyStatus(message = "", { error = false } = {}) {
  const waiting = restartNeeded(state.settings.proxy, state.proxy?.applied);
  const text = [message, waiting && !error ? t("proxy.restart_needed") : ""].filter(Boolean).join(" ");
  const box = $("proxy-status");
  box.classList.toggle("hidden", !text);
  box.classList.toggle("is-error", error);
  $("proxy-status-text").textContent = text;
  $("proxy-restart").classList.toggle("hidden", !(waiting && !error));
}

function renderProxy() {
  const cfg = proxyConfig(state.settings.proxy);
  for (const input of document.querySelectorAll('input[name="proxy-mode"]')) input.checked = input.value === cfg.mode;
  $("proxy-url").value = cfg.url;
  $("proxy-bypass").value = bypassText(cfg.bypass);
  const note = platformNote(state.platform);
  $("proxy-platform").textContent = note ? t(note) : "";
  $("proxy-platform").classList.toggle("hidden", !note);
  renderProxyForm();
  renderProxyStatus();
}

async function saveProxy(event) {
  event?.preventDefault();
  const res = proxyPatch({ mode: proxyMode(), url: $("proxy-url").value, bypass: $("proxy-bypass").value });
  if (res.error) {
    renderProxyStatus(t(res.error, { entry: res.entry || "", max: res.max || "" }), { error: true });
    $(res.field === "bypass" ? "proxy-bypass" : "proxy-url").focus();
    return;
  }
  $("proxy-save").disabled = true;
  try {
    state.settings = await invoke("save_settings", { patch: res.patch });
    renderProxy();
    renderProxyStatus(t("proxy.saved"));
  } catch (err) {
    renderProxyStatus(t("proxy.save_failed", { error: splitError(err).message }), { error: true });
  } finally {
    $("proxy-save").disabled = false;
  }
}

// Settings › Window: hardware acceleration, Automatic / On / Off (Linux / WebKitGTK only).
// Settings › Downloads (download_tasks.rs: choose_download_dir).
function renderDownloads(list = null) {
  const folder = list?.folder ?? state.downloadDir ?? "";
  const custom = list ? !!list.customFolder : !!state.settings.downloadDir;
  $("download-dir").textContent = folder;
  $("download-dir").title = folder;
  $("download-dir-reset").classList.toggle("hidden", !custom);
  $("download-ask").checked = list ? !!list.ask : !!state.settings.downloadAsk;
}

function webkitNote(w) {
  if (w.envForced) return t("settings.webkit_env_forced");
  const special = { watchdog: "settings.webkit_now_watchdog", vm: "settings.webkit_now_vm", softgl: "settings.webkit_now_softgl" };
  const now = special[w.reason] || `settings.webkit_now_${w.accel || "hardware"}`;
  const parts = [t(now)];
  if (w.restartNeeded) parts.push(t("settings.webkit_restart"));
  if (w.slowEnv?.length) parts.push(t("settings.webkit_slow_env", { names: w.slowEnv.join(", ") }));
  return parts.join(" ");
}

// The clipboard API, else a selected textarea (older WebKitGTK).
async function copyText(text) {
  try {
    await navigator.clipboard.writeText(text);
    return;
  } catch { /* fall back below */ }
  const area = document.createElement("textarea");
  area.value = text;
  area.style.position = "fixed";
  area.style.opacity = "0";
  document.body.append(area);
  area.select();
  const ok = document.execCommand("copy");
  area.remove();
  if (!ok) throw new Error("copy failed");
}

function renderWebkit() {
  const w = state.webkit || {};
  $("webkit-accel-row").classList.toggle("hidden", !w.supported);
  if (!w.supported) return;
  const mode = state.settings.webkitAccel || "auto";
  for (const input of document.querySelectorAll('input[name="webkit-accel"]')) {
    input.checked = input.value === (w.envForced ? w.mode : mode);
    input.disabled = !!w.envForced;
  }
  const note = webkitNote(w);
  $("webkit-note").textContent = note;
  $("webkit-note").classList.toggle("hidden", !note);
  $("webkit-restart").classList.toggle("hidden", !w.restartNeeded);
}

const VIEW_SECTIONS = {
  connect: "sec-servers",
  servers: "sec-servers",
  local: "sec-local",
  trusted: "sec-trusted",
  window: "sec-window",
  downloads: "sec-downloads",
  proxy: "sec-proxy",
  data: "sec-data",
  about: "sec-about",
};

function setupNav() {
  const scroller = $("settings-scroll");
  const nav = document.querySelector(".settings-nav");
  const links = [...document.querySelectorAll(".settings-nav-item[data-target]")];
  const sections = links.map((a) => $(a.dataset.target)).filter(Boolean);
  if (!scroller || !links.length || !sections.length) {
    return { jump: () => {} };
  }
  const linkById = new Map(links.map((a) => [a.dataset.target, a]));
  const visible = new Set();
  let activeId = "";
  let scrollLockUntil = 0;
  let scrollLockTimer = 0;

  const setActive = (id, { reveal = false } = {}) => {
    if (!id || !linkById.has(id) || activeId === id) return;
    activeId = id;
    for (const a of links) {
      const on = a.dataset.target === id;
      a.classList.toggle("active", on);
      if (on) a.setAttribute("aria-current", "location");
      else a.removeAttribute("aria-current");
    }
    if (reveal && nav && (nav.scrollWidth > nav.clientWidth + 1 || nav.scrollHeight > nav.clientHeight + 1)) {
      linkById.get(id)?.scrollIntoView({ block: "nearest", inline: "nearest" });
    }
  };

  const atBottom = () => scroller.scrollHeight > scroller.clientHeight + 4
    && scroller.scrollTop + scroller.clientHeight >= scroller.scrollHeight - 8;

  const pickActive = () => {
    if (Date.now() < scrollLockUntil) return;
    if (atBottom()) {
      setActive(sections[sections.length - 1].id, { reveal: true });
      return;
    }
    if (scroller.scrollTop <= 8) {
      setActive(sections[0].id, { reveal: true });
      return;
    }
    for (const sec of sections) {
      if (visible.has(sec.id)) {
        setActive(sec.id, { reveal: true });
        return;
      }
    }
    const scrollerTop = scroller.getBoundingClientRect().top;
    let current = sections[0].id;
    for (const sec of sections) {
      if (sec.getBoundingClientRect().top <= scrollerTop + 72) current = sec.id;
      else break;
    }
    setActive(current, { reveal: true });
  };

  const lockScrollSpy = (ms) => {
    scrollLockUntil = Date.now() + ms;
    clearTimeout(scrollLockTimer);
    scrollLockTimer = setTimeout(() => { scrollLockUntil = 0; }, ms);
  };

  const releaseLock = () => {
    scrollLockUntil = 0;
    clearTimeout(scrollLockTimer);
  };

  const jump = (id, { instant = false } = {}) => {
    const target = $(id);
    if (!target) return;
    setActive(id, { reveal: true });
    const reduced = window.matchMedia?.("(prefers-reduced-motion: reduce)")?.matches;
    const smooth = !instant && !reduced;
    lockScrollSpy(smooth ? 800 : 250);
    target.scrollIntoView({ behavior: smooth ? "smooth" : "auto", block: "start" });
  };

  for (const a of links) {
    a.addEventListener("click", (event) => {
      event.preventDefault();
      jump(a.dataset.target);
    });
  }

  if (typeof IntersectionObserver === "function") {
    const observer = new IntersectionObserver((entries) => {
      for (const entry of entries) {
        if (entry.isIntersecting) visible.add(entry.target.id);
        else visible.delete(entry.target.id);
      }
      pickActive();
    }, { root: scroller, rootMargin: "-8% 0px -65% 0px", threshold: [0, 0.05] });
    for (const sec of sections) observer.observe(sec);
  }

  let raf = 0;
  scroller.addEventListener("scroll", () => {
    if (raf) return;
    raf = requestAnimationFrame(() => {
      raf = 0;
      pickActive();
    });
  }, { passive: true });
  scroller.addEventListener("wheel", releaseLock, { passive: true });
  scroller.addEventListener("touchstart", releaseLock, { passive: true });

  setActive(sections[0].id);
  return { jump };
}

async function init() {
  applyI18n();
  const nav = setupNav();
  state = await invoke("get_state");
  const s = state.settings;
  $("version").textContent = `ARK Studio ${state.version}`;
  $("local-root").value = s.localRoot || state.defaultRoot;
  $("local-root").placeholder = state.defaultRoot;
  $("local-port").value = s.localPort || state.defaultPort;
  $("close-to-tray").checked = !!s.closeToTray;
  $("analytics-enabled").checked = s.analyticsEnabled !== false;
  renderWebkit();
  $("git-missing").classList.toggle("hidden", state.gitFound);
  $("server-missing").classList.toggle("hidden", state.serverFound);
  $("start-local").disabled = !state.serverFound;
  $("data-dir").textContent = state.dataDir;
  $("projects-dir").textContent = state.defaultRoot;
  const kind = state.layout?.kind;
  $("layout-kind").textContent = kind === "install" ? t("settings.layout_install") : kind === "user" ? t("settings.layout_user") : "";
  if (state.layout?.note) {
    $("layout-note").textContent = state.layout.note;
    $("layout-note").classList.remove("hidden");
  }
  renderAbout();
  watchProgress();
  renderLocalState();
  renderServers();
  renderRoots();
  renderProxy();
  renderDownloads();

  const params = new URLSearchParams(location.search);
  if (params.get("notice")) {
    $("notice").textContent = params.get("notice");
    $("notice").classList.remove("hidden");
  }

  $("panel-local").addEventListener("submit", applyLocal);
  $("panel-remote").addEventListener("submit", connectRemote);
  $("open-anyway").addEventListener("click", () => connectRemote(null, { force: true }));
  $("browse").addEventListener("click", async () => {
    const picked = await invoke("pick_folder", { current: $("local-root").value.trim() || null });
    if (picked) $("local-root").value = picked;
  });
  $("use-default").addEventListener("click", () => { $("local-root").value = state.defaultRoot; });
  $("close-to-tray").addEventListener("change", (e) => invoke("save_settings", { patch: { closeToTray: e.target.checked } }));
  for (const input of document.querySelectorAll('input[name="webkit-accel"]')) {
    input.addEventListener("change", async (e) => {
      if (!e.target.checked) return;
      state.settings = await invoke("save_settings", { patch: { webkitAccel: e.target.value } });
      state.webkit = (await invoke("get_state")).webkit;
      renderWebkit();
    });
  }
  $("webkit-diagnostics").addEventListener("click", async () => {
    const status = $("webkit-diagnostics-status");
    try {
      await copyText(await invoke("desktop_diagnostics"));
      status.textContent = t("settings.webkit_copied");
    } catch {
      status.textContent = t("settings.webkit_copy_failed");
    }
  });
  $("webkit-restart").addEventListener("click", async () => {
    $("webkit-restart").disabled = true;
    try {
      await invoke("restart_app");
    } catch {
      $("webkit-restart").disabled = false;
    }
  });
  for (const id of ["show-log", "open-log"]) {
    $(id).addEventListener("click", () => invoke("open_log").catch((err) => showStatus("local", splitError(err).message, { error: true })));
  }
  $("open-data").addEventListener("click", () => invoke("open_data_dir"));
  $("go-home").addEventListener("click", () => invoke("go_local_home"));
  $("add-root").addEventListener("click", async () => {
    const picked = await invoke("pick_folder", { current: null });
    if (picked && !(state.settings.localOpenRoots || []).includes(picked)) {
      await saveRoots([...(state.settings.localOpenRoots || []), picked]);
    }
  });
  $("open-web-settings").addEventListener("click", () => invoke("open_local_settings").catch((err) => showStatus("local", splitError(err).message, { error: true })));
  $("check-update").addEventListener("click", checkUpdate);
  $("install-update").addEventListener("click", installUpdate);
  $("download-update").addEventListener("click", () => invoke("open_releases", { version: state.update?.available || null }));
  $("open-releases").addEventListener("click", () => invoke("open_releases", { version: null }));
  $("panel-proxy").addEventListener("submit", saveProxy);
  for (const input of document.querySelectorAll('input[name="proxy-mode"]')) input.addEventListener("change", renderProxyForm);
  $("proxy-restart").addEventListener("click", async () => {
    $("proxy-restart").disabled = true;
    renderProxyStatus(t("proxy.restarting"));
    try {
      await invoke("restart_app");
    } catch (err) {
      $("proxy-restart").disabled = false;
      renderProxyStatus(splitError(err).message, { error: true });
    }
  });
  $("download-dir-change").addEventListener("click", async () => {
    try { renderDownloads(await invoke("choose_download_dir", { reset: false })); } catch { /* picker closed */ }
  });
  $("download-dir-reset").addEventListener("click", async () => {
    try { renderDownloads(await invoke("choose_download_dir", { reset: true })); } catch { /* unchanged */ }
  });
  $("download-ask").addEventListener("change", async (e) => {
    state.settings = await invoke("save_settings", { patch: { downloadAsk: e.target.checked } });
  });
  $("open-downloads").addEventListener("click", () => invoke("open_downloads").catch(() => {}));
  $("auto-check").addEventListener("change", async (e) => {
    state.settings = await invoke("save_settings", { patch: { autoUpdateCheck: e.target.checked } });
    state.update.autoCheck = !!state.settings.autoUpdateCheck;
  });
  $("analytics-enabled").addEventListener("change", async (e) => {
    state.settings = await invoke("save_settings", { patch: { analyticsEnabled: e.target.checked } });
  });

  const view = params.get("view");
  const targetSection = view ? VIEW_SECTIONS[view] : null;
  if (targetSection) {
    nav.jump(targetSection, { instant: true });
    if (view === "connect" || view === "servers") {
      $("remote-url").focus({ preventScroll: true });
    } else if (view === "local") {
      $("local-root").focus({ preventScroll: true });
    }
  }
}

init().catch((err) => showStatus("local", String(err), { error: true }));
