// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Settings → Personal → Agent access: per-account agent tokens.
// A personal token lets the user's own coding agent call /api/agent/v1/* as
// that user.  The server stores only a hash; the value is shown once here.
// Also: the legacy shared server token (Settings → Admin) and the helper the
// Home "Copy prompt" action uses for the project's starter token.
import { h, clear, fmtDateTime, relativeTime, copyText } from "../dom.js";
import { t } from "../i18n.js";
import { icon } from "../icons.js";
import { api } from "../api.js";
import { openModal, toast } from "../components.js";
import { clearStarterTokens } from "../starter-token-store.js";
import { groupAgentTokens, staleCandidateTokens, SESSION_PREFIX } from "./agent-tokens-model.js";

try { clearStarterTokens(globalThis.localStorage); } catch { /* storage disabled */ }

// Stored token label (data, not UI): kept English so it can be recognised.
/* i18n-ignore-start */
export const HOME_PROMPT_LABEL = "Home starter prompt";
const LABEL_SEPARATOR = " – ";
/* i18n-ignore-end */
const EXPIRY_CHOICES = [0, 30, 90];
const STALE_DAY_CHOICES = [30, 90, 180];
const GROUP_OPEN_KEY = "ark.tokenGroups.v1";

function loadGroupOpen() {
  const defaults = { personal: true, starter: false, session: false };
  try {
    const saved = JSON.parse(globalThis.localStorage?.getItem(GROUP_OPEN_KEY) || "null");
    if (saved && typeof saved === "object") return { ...defaults, ...saved };
  } catch { /* storage unavailable */ }
  return defaults;
}

function saveGroupOpen(open) {
  try { globalThis.localStorage?.setItem(GROUP_OPEN_KEY, JSON.stringify(open)); } catch { /* ignore */ }
}

function tokenDate(value) {
  return value ? fmtDateTime(value) : "";
}

function expiryText(item) {
  if (item.expired) return t("tokens.expired");
  return item.expires_at ? tokenDate(item.expires_at) : t("tokens.never_expires");
}

function revealBox(secret, onDone) {
  const input = h("input", { class: "input", type: "text", value: secret, readonly: true,
    "data-agent-token": "1", onfocus: (e) => e.target.select() });
  return h("div", { class: "agent-token-reveal notice" },
    icon("alert", "sm"),
    h("div", { class: "stack" },
      h("b", null, t("tokens.once")),
      h("div", { class: "token-row" }, input,
        h("button", {
          class: "primary-btn", type: "button",
          onclick: async () => {
            const ok = await copyText(secret);
            toast(ok ? t("tokens.copied") : t("start.copy_failed"), ok ? "ok" : "err");
          },
        }, icon("copy", "sm"), t("tokens.copy")),
        h("button", { class: "ghost-btn", type: "button", onclick: onDone }, t("tokens.done")))));
}

function confirmRevoke(item, onRevoked) {
  openModal({
    title: t("tokens.revoke_title"),
    body: h("p", null, t("tokens.revoke_body", { label: item.label, prefix: item.prefix })),
    actions: [
      { label: t("action.cancel"), ghost: true },
      {
        label: t("tokens.revoke"), primary: true,
        onClick: async () => {
          try {
            const data = await api.revokeAgentToken(item.id);
            toast(t("tokens.revoked"), "ok");
            onRevoked(data);
          } catch (err) { toast(err.message, "err"); return false; }
        },
      },
    ],
  });
}

export function agentTokensPanel(ctx) {
  const user = ctx.S.session?.user || "local";
  const label = h("input", { class: "input", maxlength: 80, placeholder: t("tokens.label_placeholder") });
  const scope = h("select", { class: "select" },
    h("option", { value: "write" }, t("tokens.scope.write")),
    h("option", { value: "read" }, t("tokens.scope.read")));
  const expiry = h("select", { class: "select" },
    ...EXPIRY_CHOICES.map((days) => h("option", { value: String(days) }, t(`tokens.expiry.${days}`))));
  const search = h("input", {
    class: "input agent-tokens-search", type: "search", placeholder: t("tokens.search_placeholder"),
    "aria-label": t("tokens.search_placeholder"), oninput: () => render(),
  });
  const hideExp = h("input", { type: "checkbox", onchange: () => render() });
  const reveal = h("div");
  const list = h("div", { class: "agent-token-groups" });
  const count = h("span", { class: "pill" });
  const groupOpen = loadGroupOpen();
  const expandedSessions = new Set();
  let state = { tokens: [] };

  const tokenRow = (item) => h("div", {
    class: `agent-token-row ${item.expired ? "expired" : ""}`.trim(),
    "data-token-id": item.id,
  },
    h("div", { class: "agent-token-row-main" },
      h("b", { title: item.label }, item.label),
      h("code", null, `${item.prefix}…`),
      h("span", { class: `pill ${item.scope === "write" ? "ok" : ""}`.trim() }, t(`tokens.scope.${item.scope}`))),
    h("div", { class: "agent-token-row-meta" },
      h("span", null, t("tokens.created_at", { date: tokenDate(item.created_at) })),
      h("span", null, t("tokens.last_used", {
        date: item.last_used_at ? relativeTime(item.last_used_at) : t("tokens.never_used"),
      })),
      h("span", { class: item.expired ? "bad" : "" },
        item.expired ? t("tokens.expired") : t("tokens.expires", { date: expiryText(item) }))),
    h("button", {
      class: "btn sm ghost danger", type: "button",
      onclick: () => confirmRevoke(item, (data) => { state = data; render(); paintCleanup(); }),
    }, icon("ban", "sm"), t("tokens.revoke")));

  const collapsibleGroup = (key, title, summaryText, contentNodes) => {
    const isOpen = Boolean(search.value.trim()) || Boolean(groupOpen[key]);
    const body = h("div", { class: "agent-token-group-body", hidden: !isOpen }, ...contentNodes);
    const chevron = icon(isOpen ? "chevron" : "chevronRight", "sm");
    const head = h("button", {
      class: "agent-token-group-head", type: "button", "aria-expanded": isOpen ? "true" : "false",
      dataset: { tokenGroupToggle: key },
      onclick: () => {
        groupOpen[key] = !groupOpen[key];
        saveGroupOpen(groupOpen);
        render();
      },
    }, chevron, h("span", null, title), h("span", { class: "agent-token-group-summary" }, summaryText));
    return h("div", { class: "agent-token-group", dataset: { tokenGroup: key } }, head, body);
  };

  const render = () => {
    clear(list);
    const active = state.tokens.filter((item) => !item.expired).length;
    count.textContent = t("tokens.count", { count: active });
    if (!state.tokens.length) {
      list.appendChild(h("div", { class: "empty sm" }, t("tokens.empty")));
      return;
    }
    const grouped = groupAgentTokens(state.tokens, { query: search.value, hideExpired: hideExp.checked });
    const emptyMsg = () => h("div", { class: "muted", style: { fontSize: "var(--fs-xs)", padding: "4px 6px" } }, t("tokens.group.empty"));

    list.appendChild(collapsibleGroup(
      "personal",
      t("tokens.group.personal"),
      t("tokens.group.summary", { count: grouped.personal.length }),
      grouped.personal.length ? grouped.personal.map(tokenRow) : [emptyMsg()],
    ));
    if (grouped.starter.length || state.tokens.some((x) => String(x.label || "").startsWith(HOME_PROMPT_LABEL))) {
      list.appendChild(collapsibleGroup(
        "starter",
        t("tokens.group.starter"),
        t("tokens.group.summary", { count: grouped.starter.length }),
        grouped.starter.length ? grouped.starter.map(tokenRow) : [emptyMsg()],
      ));
    }
    if (grouped.sessionGroups.length || state.tokens.some((x) => String(x.label || "").startsWith(SESSION_PREFIX))) {
      const sessionNodes = grouped.sessionGroups.length ? grouped.sessionGroups.map((sg) => {
        if (sg.tokens.length === 1) return tokenRow(sg.tokens[0]);
        const subOpen = expandedSessions.has(sg.sessionId);
        const subBody = h("div", { class: "agent-token-session-body", hidden: !subOpen }, sg.tokens.map(tokenRow));
        const subHead = h("button", {
          class: "agent-token-session-head", type: "button", "aria-expanded": subOpen ? "true" : "false",
          onclick: () => {
            if (expandedSessions.has(sg.sessionId)) expandedSessions.delete(sg.sessionId);
            else expandedSessions.add(sg.sessionId);
            render();
          },
        },
          icon(subOpen ? "chevron" : "chevronRight", "sm"),
          h("b", null, sg.sessionId),
          h("span", { class: "pill" }, `×${sg.tokens.length}`),
          h("span", { class: "muted" }, t("tokens.last_used", { date: sg.latestAt ? relativeTime(sg.latestAt) : t("tokens.never_used") })));
        return h("div", { class: "agent-token-session-group" }, subHead, subBody);
      }) : [emptyMsg()];
      list.appendChild(collapsibleGroup(
        "session",
        t("tokens.group.session"),
        t("tokens.group.session_summary", { tokens: grouped.session.length, sessions: grouped.sessionGroups.length }),
        sessionNodes,
      ));
    }
  };

  const openStaleCleanup = () => {
    const daysSel = h("select", { class: "select" },
      ...STALE_DAY_CHOICES.map((d) => h("option", { value: String(d), selected: d === 90 }, t("tokens.cleanup_days_opt", { days: d }))));
    const incExp = h("input", { type: "checkbox", checked: true });
    const sessOnly = h("input", { type: "checkbox", checked: true });
    const incPersonal = h("input", { type: "checkbox", checked: false, disabled: true });
    const previewList = h("div", { class: "agent-token-cleanup-list" });
    const selected = new Set();
    let candidates = [];
    const syncButtons = () => {
      incPersonal.disabled = sessOnly.checked;
      if (sessOnly.checked) incPersonal.checked = false;
    };
    const repaint = () => {
      syncButtons();
      candidates = staleCandidateTokens(state.tokens, {
        days: Number(daysSel.value),
        includeExpired: incExp.checked,
        sessionOnly: sessOnly.checked,
        includePersonal: incPersonal.checked,
      });
      selected.clear();
      for (const c of candidates) selected.add(c.id);
      clear(previewList);
      if (!candidates.length) {
        previewList.appendChild(h("div", { class: "empty sm" }, t("tokens.cleanup_empty")));
        return;
      }
      for (const item of candidates) {
        const cb = h("input", {
          type: "checkbox", checked: true,
          onchange: () => { if (cb.checked) selected.add(item.id); else selected.delete(item.id); },
        });
        previewList.appendChild(h("label", { class: "agent-token-cleanup-item" },
          cb,
          h("span", null, item.label),
          h("code", null, `${item.prefix}…`),
          h("span", { class: "muted" }, item.expired ? t("tokens.expired") : (item.last_used_at ? relativeTime(item.last_used_at) : t("tokens.never_used")))));
      }
    };
    daysSel.addEventListener("change", repaint);
    incExp.addEventListener("change", repaint);
    sessOnly.addEventListener("change", repaint);
    incPersonal.addEventListener("change", repaint);
    repaint();
    openModal({
      title: t("tokens.cleanup_title"),
      wide: true,
      body: h("div", { class: "stack" },
        h("div", { class: "agent-token-cleanup-controls" },
          h("label", { class: "agent-token-cleanup-opt" }, h("span", null, t("tokens.cleanup_days")), daysSel),
          h("label", { class: "agent-token-cleanup-opt" }, incExp, t("tokens.cleanup_include_expired")),
          h("label", { class: "agent-token-cleanup-opt" }, sessOnly, t("tokens.cleanup_session_only")),
          h("label", { class: "agent-token-cleanup-opt" }, incPersonal, t("tokens.cleanup_include_personal"))),
        previewList),
      actions: [
        { label: t("action.cancel"), ghost: true },
        {
          label: t("tokens.revoke"), ghost: true, danger: true,
          onClick: async () => {
            const ids = [...selected];
            if (!ids.length) return;
            let ok = 0;
            let failed = 0;
            for (const id of ids) {
              try { state = await api.revokeAgentToken(id); ok += 1; }
              catch { failed += 1; }
            }
            toast(failed ? t("tokens.cleanup_partial", { ok, failed }) : t("tokens.cleanup_done", { ok }), failed ? "warn" : "ok");
            render();
            paintCleanup();
          },
        },
      ],
    });
  };
  const cleanupStaleBtn = h("button", {
    class: "btn sm ghost danger", type: "button", dataset: { cleanupStaleTokens: "1" },
    onclick: openStaleCleanup,
  }, icon("trash", "sm"), t("tokens.cleanup_stale"));
  // Home starter-prompt tokens that Copy prompt no longer hands out (every
  // project's current one is kept): one action revokes them all.
  const cleanup = h("div", { class: "assistant-api-actions", "data-starter-cleanup": "" });
  const paintCleanup = async () => {
    let old = 0;
    try { old = (await api.starterToken({ mode: "peek" })).old_tokens || 0; } catch { /* hide */ }
    clear(cleanup);
    if (!old) return;
    cleanup.appendChild(h("button", {
      class: "btn sm ghost danger", type: "button",
      onclick: () => openModal({
        title: t("tokens.starter_cleanup_title"),
        body: h("p", null, t("tokens.starter_cleanup_body", { count: old })),
        actions: [
          { label: t("action.cancel"), ghost: true },
          {
            label: t("tokens.starter_cleanup_go", { count: old }), danger: true,
            onClick: async () => {
              try { state = await api.starterToken({ mode: "cleanup" }); }
              catch (err) { toast(err.message, "err"); return false; }
              toast(t("tokens.revoked"), "ok");
              render();
              paintCleanup();
            },
          },
        ],
      }),
    }, icon("ban", "sm"), t("tokens.starter_cleanup", { count: old })));
  };
  const load = async () => {
    try { state = await api.agentTokens(); render(); paintCleanup(); }
    catch (err) { clear(list); list.appendChild(h("div", { class: "notice" }, icon("alert"), h("div", null, err.message))); }
  };
  const create = h("button", {
    class: "primary-btn", type: "button",
    onclick: async () => {
      create.disabled = true;
      try {
        const data = await api.createAgentToken({
          label: label.value.trim(), scope: scope.value, expires_days: Number(expiry.value),
        });
        state = data;
        label.value = "";
        render();
        clear(reveal);
        reveal.appendChild(revealBox(data.token, () => clear(reveal)));
      } catch (err) { toast(err.message, "err"); }
      finally { create.disabled = false; }
    },
  }, icon("plus", "sm"), t("tokens.create"));

  const panel = h("section", { class: "panel settings-panel agent-tokens-panel" },
    h("div", { class: "panel-head" }, h("h3", null, t("tokens.title")), count),
    h("p", { class: "settings-lead" }, t("tokens.lead", { user })),
    h("div", { class: "settings-grid-3" },
      h("div", { class: "field" }, h("label", null, t("tokens.label")), label),
      h("div", { class: "field" }, h("label", null, t("tokens.scope")), scope),
      h("div", { class: "field" }, h("label", null, t("tokens.expiry")), expiry)),
    h("div", { class: "assistant-api-actions" }, create),
    reveal,
    h("div", { class: "agent-tokens-toolbar" },
      search,
      h("label", { class: "agent-tokens-hide-exp" }, hideExp, t("tokens.hide_expired")),
      cleanupStaleBtn),
    list,
    cleanup,
    h("div", { class: "settings-footnote" }, icon("info", "sm"), h("span", null, t("tokens.whoami_hint"))));
  load();
  return panel;
}

// ---------------------------------------------------------- Home prompts
// The server labels a project's starter token "Home starter prompt (<id>) –
// <date>" (ark_studio/server/internal/org/starter_tokens.go).  Tokens labelled
// "Home starter prompt – <date>" have no project.
export function homePromptLabel(date = new Date(), projectId = "") {
  const day = `${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, "0")}-${String(date.getDate()).padStart(2, "0")}`;
  return `${HOME_PROMPT_LABEL}${projectId ? ` (${projectId})` : ""}${LABEL_SEPARATOR}${day}`;
}

function manualCopy(text) {
  const area = h("textarea", { class: "input agent-token-manual", readonly: true, rows: 10 });
  area.value = text;
  openModal({
    title: t("start.token_manual_title"),
    wide: true,
    body: h("div", { class: "stack" }, h("p", { class: "muted" }, t("start.token_manual_hint")), area),
    actions: [{ label: t("tokens.done"), primary: true }],
  });
  setTimeout(() => area.select(), 0);
}

// Copies the text a request resolves to.  ClipboardItem takes the pending
// text inside the click, so the copy still counts as the user's gesture after
// the round trip; without it (or when it is refused) the text is copied once
// it arrives.  Request errors are rethrown.  Resolves to { ok, text }.
async function copyFromRequest(makeText) {
  const pending = makeText();
  let text = null;
  if (globalThis.ClipboardItem && navigator.clipboard?.write) {
    const blob = pending.then((value) => { text = value; return new Blob([value], { type: "text/plain" }); });
    try {
      await navigator.clipboard.write([new ClipboardItem({ "text/plain": blob })]);
      return { ok: true, text };
    } catch { /* refused or failed: the request result decides below */ }
  }
  text = await pending;
  return { ok: await copyText(text), text };
}

// Copy prompt (Home card, prompt preview).  The server keeps one starter
// token per account and project and hands its value out again (mode "copy",
// ark_studio/server/internal/org/starter_tokens.go), so a copy reuses it and
// a new token is minted only when there is none, it expired or was revoked,
// or the person chooses "New token" (which revokes the previous one).  The
// dialog opens on every Copy; it says which token goes into the prompt.  One
// flow at a time: further Copy clicks while it is open are ignored.  Resolves to { reused, copied }.
let tokenFlow = null;

// Single shared onboarding starter token scope: reused across Step 1 (ARK
// config), Step 3 (Setup project), and Step 4 (Start research team) so users
// never mint duplicate tokens or click through repeated token dialogs during
// the guided onboarding walkthrough.  Kept only in memory (never localStorage);
// after a reload the server hands back the same sealed token for this scope.
export const ONBOARDING_TOKEN_SCOPE = "ark-onboarding";
const onboardingTokenCache = new Map();

export function clearOnboardingTokenCache(user = null) {
  if (user == null) onboardingTokenCache.clear();
  else onboardingTokenCache.delete(String(user || "local"));
}

/**
 * Copy a prompt during Phase 1 onboarding using one shared starter token for
 * the entire walkthrough (Step 1 -> Step 3 -> Step 4).
 * Resolves to { copied, reused, tokenCached }.
 */
export async function copyOnboardingPrompt(buildText, { user = "local", requestToken = null } = {}) {
  const key = String(user || "local");
  const cached = onboardingTokenCache.get(key) || "";
  let reused = Boolean(cached);
  const fetchToken = requestToken || (() => api.starterToken({ project: ONBOARDING_TOKEN_SCOPE, mode: "copy" }));
  let copy;
  try {
    copy = await copyFromRequest(async () => {
      if (cached) return buildText(cached);
      const reply = await fetchToken();
      const secret = String(reply?.token || "");
      if (!secret) throw new Error(t("start.copy_failed"));
      reused = Boolean(reply?.reused);
      onboardingTokenCache.set(key, secret);
      return buildText(secret);
    });
  } catch (err) {
    toast(err?.message || String(err), "err");
    return { copied: false, reused: false, tokenCached: Boolean(onboardingTokenCache.get(key)) };
  }
  if (copy.ok) {
    toast(t(reused ? "onboard.token.reused_copied" : "onboard.token.shared_copied"), "ok");
  } else {
    manualCopy(copy.text);
  }
  return { copied: true, reused, tokenCached: Boolean(onboardingTokenCache.get(key)) };
}

export function copyPromptWithToken(buildText, { projectId = "" } = {}) {
  if (tokenFlow) return tokenFlow;
  tokenFlow = new Promise((resolve) => {
    openTokenFlow(buildText, projectId, resolve).catch(() => resolve({ reused: false, copied: false }));
  }).finally(() => { tokenFlow = null; });
  return tokenFlow;
}

async function openTokenFlow(buildText, projectId, done) {
  let peek = null;
  if (projectId) {
    try { peek = await api.starterToken({ project: projectId, mode: "peek" }); }
    catch (err) { toast(err.message, "err"); done({ reused: false, copied: false }); return; }
  }
  const current = peek?.current || null;
  const label = homePromptLabel(new Date(), projectId);
  const extra = h("div", { class: "stack", "data-token-extra": "" });
  let busy = false;
  let result = { reused: false, copied: false };
  let dialog = null;

  const run = async (mode) => {
    if (busy) return;
    busy = true;
    const request = projectId
      ? () => api.starterToken({ project: projectId, mode })
      : () => api.createAgentToken({ label, scope: "write", expires_days: 90 });
    let reply = null;
    let copy;
    try {
      copy = await copyFromRequest(async () => { reply = await request(); return buildText(reply.token); });
    } catch (err) {
      busy = false;
      toast(err?.message || String(err), "err");
      return;
    }
    result = { reused: Boolean(reply?.reused), copied: true };
    dialog.close(true);
    if (copy.ok) toast(t("start.token_copied"), "ok");
    else manualCopy(copy.text);
  };

  const confirmNew = () => {
    clear(extra);
    extra.appendChild(h("div", { class: "notice", "data-token-new": "" }, icon("alert", "sm"),
      h("div", { class: "stack" },
        h("p", null, t("start.token_new_confirm", { label: current.label })),
        h("div", { class: "row tight" },
          h("button", { class: "btn danger", type: "button", onclick: () => run("new") }, t("start.token_new_go")),
          h("button", { class: "btn ghost", type: "button", onclick: () => clear(extra) }, t("action.cancel"))))));
    return false;
  };

  const old = peek?.old_tokens || 0;
  dialog = openModal({
    onClose: () => done(result),
    title: t("start.token_title"),
    body: h("div", { class: "stack" },
      current
        ? h("p", null, t("start.token_body_reuse", { label: current.label, expires: expiryText(current) }))
        : h("p", null, t(projectId ? "start.token_body" : "start.token_body_once", { label })),
      old ? h("p", { class: "muted" }, t("start.token_existing", { count: old })) : null,
      h("div", { class: "notice" }, icon("alert", "sm"), h("div", null, t("start.token_warning"))),
      extra),
    actions: [
      { label: t("action.cancel"), ghost: true },
      ...(current ? [{ label: t("start.token_new"), ghost: true, onClick: confirmNew }] : []),
      {
        label: t(current ? "start.token_copy" : "start.token_confirm"), primary: true,
        onClick: () => { run("copy"); return false; },
      },
    ],
  });
}
