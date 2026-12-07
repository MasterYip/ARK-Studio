import { sessionNoticesPanel, systemNotificationsPanel } from "../session-notices-panel.js";
import { h, clear, fmtDate, relativeTime, copyText } from "../dom.js";
import { t, hasKey, localizeServer } from "../i18n.js";

// GPU adapter text comes from the server in English (see i18n_server.js).
const gpuText = (text) => localizeServer(text, "server.gpu.");
const gpuKind = (kind) => (kind && hasKey(`server.gpu.kind.${kind}`) ? t(`server.gpu.kind.${kind}`) : kind);
import { icon } from "../icons.js";
import { api, exportUrl, isPairedDevice } from "../api.js";
import { exportFileName, saveDownloadAs } from "../download-link.js";
import { openModal, confirmDialog } from "../components.js";
import { mergeDevices, removeStaleDevices, duplicateGroups } from "../device-merge.js";
import { gpuRegistrationNote, openSetupResources } from "../gpu-note.js";
import { formatRemaining } from "../mobile-core.js";
import { pwaSnapshot, pwaStatusRow, promptInstall } from "../mobile-ui.js";
import { GraphView, arrowGlyph, clearSavedGraphMemory } from "../graph.js";
import {
  ARROW_HEADS, ARROW_PLACEMENTS, ARROW_SIZE_RANGE, ARROW_SIZE_PRESETS,
  normalizeArrowSettings, resolveArrowStyle, relationReversed, REVERSED_BY_DEFAULT,
} from "../arrows.js";
import {
  GRAPH_DEFAULTS, GRAPH_RANGES, controlToRaw, rawToControl,
  normalizeGraphPhysics, formatPhysicsValue, CLUSTER_DEFAULTS, CLUSTER_GROUPINGS,
} from "../physics.js";
import {
  getShortcut, setShortcut, resetShortcuts, formatShortcut, shortcutConflict,
  shortcutFromEvent, shortcutIsUsable, SHORTCUT_ACTIONS, getTagShortcuts,
  setTagShortcut, removeTagShortcut, isChord, DEFAULT_SHORTCUTS,
} from "../shortcuts.js";
import { viewFirstEnabled, setViewFirst } from "../editor-model.js";
import { editorAutoReveal, setEditorAutoReveal } from "../editor-entry.js";
import {
  normalizeGraphDisplay, resolveGraphDisplay, setGraphDisplayValue, clearGraphDisplayTab,
} from "../graph-display.js";
import { GRAPH_SETTING_TABS, graphTabStrip, graphDisplayRows, graphDisplayPanel } from "../graph-display-panel.js";
import { foldSection } from "../fold-section.js";
import { settingsViewKey } from "../settings-sync-model.js";
import { renderSkillsPanel } from "../skills-panel.js";
import { renderProvidersPanel, renderWorktreesPanel } from "../providers-panel.js";
import { renderAdminPanel } from "../admin-panel.js";
import { renderMembersPanel, renderInviteSignupSetting } from "../invites.js";
import { canManageInvites } from "../invites-model.js";
import { agentTokensPanel } from "./agent-tokens.js";
import { inboxTokensPanel } from "./inbox-tokens.js";
import { terminalAccountPanel } from "./terminal-account-panel.js";
import { trashPanel } from "./trash-panel.js";
import { agentRulesPanel } from "./agent-rules-panel.js";
import { archivePanel } from "./archive-panel.js";
import { projectsListPanel } from "./projects-list-panel.js";
import {
  AGENT_ENV_DEFAULT, projectListed, projectPayload, personalListed, addable,
} from "../agent-list-model.js";
import { mobileTunnelPanel } from "./mobile-tunnel-panel.js";
import {
  mobilePairingFlowState, pendingPollIntervalMs, relinkNotice,
  tunnelBusy, tunnelPollIntervalMs, tunnelStateView,
} from "../mobile-tunnel-model.js";
import { remoteAccessPanel } from "./remote-access-panel.js";
import { remoteAccessOffered } from "../remote-access-model.js";
import { setupResourcesPanels } from "./setup-resources.js";
import {
  renderProfilePanels, saveAppearanceOverride, highlightOthersReviews, saveHighlightOthersReviews,
  defaultSessionAccess, saveDefaultSessionAccess, syncedToAccount,
} from "../profile.js";
import { refreshNeeds } from "../needs-ui.js";
import { appearanceOverrides, APPEARANCE_CHANGED } from "../appearance-overrides.js";
import { homeFilterPanel } from "../home-filter-ui.js";
import {
  SETTINGS_TABS, DEFAULT_SETTINGS_TAB, GRAPH_SECTION, resolveSettingsTab, settingsLink, settingsTabScope,
  visibleScopes, visibleSections, isTabVisibleInMode, defaultView, searchTerms, matchesSearch,
  SECTION_POLICY,
} from "../settings-tabs.js";
import { serverAssistantPanel, serverEnvironmentPanel } from "./server-settings.js";
import {
  personalAssistantFieldState, personalAssistantKeyState, projectAssistantFieldState,
} from "../assistant-inherit-model.js";
import { projectModelAccountsPanel } from "../model-accounts-panel.js";
import { markerSettingsPanel } from "./settings-markers.js";
import { linesPanel, schedulesPanel } from "./settings-lines.js";
import { appearancePanel } from "../appearance-panel.js";
import {
  applyAppearance, deriveSemanticTokens, displayPrefs, paletteMode, paletteTokens, SEMANTIC_DEFAULTS,
} from "../appearance.js";
import { agentMessagesEnabled, setAgentMessagesEnabled } from "../agent-messages.js";
import { getLang } from "../i18n.js";
import { themePref } from "../profile.js";
import { userBadge } from "../users.js";
import { cachePanel } from "../cache-panel.js";
import { pluginsPanel } from "../plugins-panel.js";
import { projectStoragePanel } from "../project-storage-panel.js";
import { aboutOverviewCard, aboutUpdateBlock, appOverviewCard, appSettingsPanel, settingsScopeLine } from "../about.js";
import { createLocalWorkerSettingsPanel } from "../remote-worker-card.js";
import { setupHealthCard } from "./setup-health.js";
import { inDesktopApp } from "../desktop-update-model.js";
import { getUiMode, setUiMode } from "../ui-mode.js";
import { saveOnboardingRecord } from "../onboarding-flow-model.js";
import { usageTelemetryBlock } from "../usage-telemetry-panel.js";

const FIELDS = [
  {
    key: "repulsion",
    label: "settings.repulsion",
    hint: "settings.repulsion_hint",
    step: 1,
    defaultControl: 59,
  },
  {
    key: "distance",
    label: "settings.distance",
    hint: "settings.distance_hint",
    step: 1,
    defaultControl: 0,
  },
  {
    key: "gravity",
    label: "settings.gravity",
    hint: "settings.gravity_hint",
    step: 0.0001,
    defaultControl: 95,
  },
  {
    key: "damping",
    label: "settings.damping",
    hint: "settings.damping_hint",
    step: 0.01,
    defaultControl: 30,
  },
];

const ARROW_RELATIONS = [
  "part_of", "derived_from", "supports", "contradicts", "depends_on", "blocks",
  "cites", "inspires", "targets", "produces", "validates", "assigned_to",
  "runs_on", "supersedes", "uses", "relates_to", "unset",
];
const ARROW_RELATION_SIZES = [0.75, 1, 1.5, 2];
const cloneArrows = (value) => JSON.parse(JSON.stringify(normalizeArrowSettings(value)));

/**
 * Visio-style line-end controls shared by the project panel and the personal
 * override.  `getDraft()` returns the arrow settings being edited (mutated in
 * place); `onChange()` runs after every edit.  Returns `{ elements, sync,
 * inputs }`; `sync()` re-reads the draft after it is replaced.
 */
function arrowControls({ getDraft, onChange, relations = ARROW_RELATIONS }) {
  const inputs = [];
  const syncs = [];
  const option = (value, label) => h("option", { value }, label);
  const headLabel = (id) => t(`settings.arrows.head.${id}`);
  const placementLabel = (id) => t(`settings.arrows.placement.${id}`);
  const changed = () => { onChange(); for (const sync of syncs) sync(); };
  const glyphSlot = (resolve) => {
    const slot = h("span", { class: "arrow-glyph-slot" });
    syncs.push(() => { clear(slot); slot.appendChild(arrowGlyph(resolve(), { width: 46, height: 16 })); });
    return slot;
  };

  // Default line end.
  const head = h("select", { class: "input sm", "data-arrow-default": "head", "aria-label": t("settings.arrows.head") },
    ARROW_HEADS.map((id) => option(id, headLabel(id))));
  const placement = h("select", { class: "input sm", "data-arrow-default": "placement", "aria-label": t("settings.arrows.placement") },
    ARROW_PLACEMENTS.map((id) => option(id, placementLabel(id))));
  head.addEventListener("change", () => { getDraft().style.head = head.value; changed(); });
  placement.addEventListener("change", () => { getDraft().style.placement = placement.value; changed(); });
  const [minSize, maxSize] = ARROW_SIZE_RANGE;
  const sizeRange = h("input", {
    type: "range", class: "physics-range", min: String(minSize), max: String(maxSize), step: "0.05",
    "data-arrow-default": "size", "aria-label": t("settings.arrows.size"),
  });
  const sizeValue = h("span", { class: "physics-raw" });
  const presetButtons = Object.entries(ARROW_SIZE_PRESETS).map(([id, value]) => h("button", {
    class: "seg-btn", type: "button", "data-arrow-size": id,
    onclick: () => { getDraft().style.size = value; changed(); },
  }, t(`settings.arrows.size_${id}`)));
  sizeRange.addEventListener("input", () => { getDraft().style.size = Number(sizeRange.value); changed(); });
  const mindTree = h("input", { type: "checkbox", "data-arrow-mind-tree": "" });
  mindTree.addEventListener("change", () => { getDraft().mind_tree = mindTree.checked; changed(); });
  inputs.push(head, placement, sizeRange, mindTree, ...presetButtons);
  syncs.push(() => {
    const { style, mind_tree: tree } = getDraft();
    head.value = style.head;
    placement.value = style.placement;
    sizeRange.value = String(style.size);
    clear(sizeValue);
    sizeValue.append(`${Math.round(style.size * 100)}%`);
    for (const button of presetButtons) {
      const on = Math.abs(ARROW_SIZE_PRESETS[button.dataset.arrowSize] - style.size) < 0.001;
      button.classList.toggle("on", on);
      button.setAttribute("aria-pressed", String(on));
    }
    mindTree.checked = Boolean(tree);
  });
  const row = (label, hint, ...controls) => h("div", { class: "physics-row arrow-row" },
    h("div", { class: "physics-head" },
      h("div", null, h("div", { class: "physics-name" }, label), h("div", { class: "physics-hint" }, hint)),
      h("div", { class: "arrow-controls" }, ...controls)));
  // The default glyph ignores per-relation overrides.
  const defaultGlyph = glyphSlot(() => resolveArrowStyle({ ...getDraft(), relations: {} }, "part_of"));

  // Per-relation overrides: "Default" keeps the project-wide value.
  const table = h("div", { class: "arrow-relations", role: "table", "aria-label": t("settings.arrows.relations") },
    h("div", { class: "arrow-relation-row head", role: "row" },
      h("span", { role: "columnheader" }, t("settings.arrows.relation")),
      h("span", { role: "columnheader" }, t("settings.arrows.head")),
      h("span", { role: "columnheader" }, t("settings.arrows.placement")),
      h("span", { role: "columnheader" }, t("settings.arrows.size")),
      h("span", { role: "columnheader", title: t("settings.arrows.reverse_hint") }, t("settings.arrows.reverse")),
      h("span", { role: "columnheader" }, t("settings.arrows.preview"))));
  for (const relation of relations) {
    const rowEl = h("div", { class: "arrow-relation-row", role: "row", "data-arrow-row": relation });
    const field = (key, values, label, inherit = t("settings.arrows.inherit")) => {
      const select = h("select", {
        class: "input sm", "data-arrow-relation": relation, "data-arrow-field": key,
        "aria-label": `${labelOr(`rel.${relation}`, relation)} · ${t(`settings.arrows.${key}`)}`,
      }, option("", inherit), values.map((value) => option(String(value), label(value))));
      select.addEventListener("change", () => {
        const draft = getDraft();
        const entry = { ...(draft.relations[relation] || {}) };
        if (select.value === "") delete entry[key];
        else entry[key] = key === "size" ? Number(select.value) : key === "reverse" ? select.value === "true" : select.value;
        if (Object.keys(entry).length) draft.relations[relation] = entry;
        else delete draft.relations[relation];
        select.classList.toggle("is-inherited", select.value === "");
        changed();
      });
      syncs.push(() => {
        const value = getDraft().relations[relation]?.[key];
        select.value = value === undefined ? "" : String(value);
        select.classList.toggle("is-inherited", select.value === "");
        rowEl.classList.toggle("custom", Boolean(getDraft().relations[relation]));
      });
      inputs.push(select);
      return select;
    };
    rowEl.append(
      h("span", { class: "arrow-relation-name", role: "cell" }, labelOr(`rel.${relation}`, relation)),
      field("head", ARROW_HEADS, headLabel),
      field("placement", ARROW_PLACEMENTS, placementLabel),
      field("size", ARROW_RELATION_SIZES, (value) => `${Math.round(value * 100)}%`),
      // Display only: draw and lay out the relation target -> source.
      field("reverse", [true, false], (value) => t(value ? "settings.arrows.reverse_on" : "settings.arrows.reverse_off"),
        t(REVERSED_BY_DEFAULT.has(relation) ? "settings.arrows.reverse_default_on" : "settings.arrows.reverse_default_off")),
      h("span", { role: "cell" }, glyphSlot(() => {
        const style = resolveArrowStyle(getDraft(), relation);
        return style && relationReversed(getDraft(), relation) ? { ...style, start: style.end, end: style.start } : style;
      })));
    table.appendChild(rowEl);
  }

  const elements = [
    row(t("settings.arrows.head"), t("settings.arrows.head_hint"), head, defaultGlyph),
    row(t("settings.arrows.placement"), t("settings.arrows.placement_hint"), placement),
    h("div", { class: "physics-row arrow-row" },
      h("div", { class: "physics-head" },
        h("div", null, h("div", { class: "physics-name" }, t("settings.arrows.size")),
          h("div", { class: "physics-hint" }, t("settings.arrows.size_hint"))),
        h("div", { class: "physics-values" }, sizeValue)),
      h("div", { class: "physics-slider arrow-size" },
        h("div", { class: "segmented", role: "group", "aria-label": t("settings.arrows.size") }, ...presetButtons),
        sizeRange)),
    h("label", { class: "shortcut-row arrow-row" },
      h("span", null, h("span", { class: "physics-name" }, t("settings.arrows.mind_tree")),
        h("span", { class: "physics-hint" }, t("settings.arrows.mind_tree_hint"))),
      mindTree),
    h("details", { class: "arrow-relations-box", "data-arrow-relations": "" },
      h("summary", null, t("settings.arrows.relations")),
      h("p", { class: "physics-hint" }, t("settings.arrows.relations_hint")),
      table),
  ];
  const sync = () => { for (const item of syncs) item(); };
  sync();
  return { elements, sync, inputs };
}

// The icon of each Settings scope (settings-tabs.js SETTINGS_SCOPES), Common and About.
const SCOPE_ICON = { home: "home", personal: "user", project: "folder", admin: "shield", device: "monitor", about: "info" };

// Whitelisted assistant UI locator anchors (kept in sync with internal/chat/ui_targets.go).
const SECTION_UI_TARGETS = {
  common: "settings.common",
  profile: "settings.personal.profile",
  account: "settings.personal.account",
  display: "settings.personal.appearance",
  uiTheme: "settings.personal.theme",
  graph: "settings.personal.graphs",
  notifications: "settings.personal.notifications",
  shortcuts: "settings.personal.shortcuts",
  plugins: "settings.personal.plugins",
  myProjects: "settings.personal.projects",
  agentAccess: "settings.personal.tokens",
  mobile: "settings.personal.mobile",
  setupResources: "settings.project.setup",
  assistant: "settings.personal.assistant",
  projectAgents: "settings.project.agents",
  members: "settings.project.members",
  lines: "settings.project.lines",
  schedules: "settings.project.schedules",
  data: "settings.project.data",
  trash: "settings.project.trash",
  admin: "settings.admin.accounts",
  projectStorage: "settings.admin.storage",
  health: "settings.admin.health",
  providers: "settings.admin.providers",
  gpu: "settings.admin.gpu",
  remoteAccess: "settings.admin.remote_access",
  tunnel: "settings.admin.tunnel",
  app: "settings.device.app",
  notifyPermission: "settings.device.browser",
  about: "settings.about",
};

// The pairing code Settings › Mobile made last, per project (kept across
// repaints of the page so a repaint does not create another one).
const autoPairings = new Map();

export function renderSettings(host, ctx) {
  const guidedVisit = Boolean(ctx.guidance?.active);
  clear(host);
  const project = ctx.S.project || {};
  let preview = null;
  let previewData = { nodes: [], edges: [] };
  const syncing = { active: false };
  // Set once the navigation exists; helpers called while the panels are
  // built wait for it.
  let shellReady = false;

  const page = h("div", { class: "page" });
  // ------------------------------------------------------------ save bar
  // One place to save per tab: panels that need an explicit save register a
  // source; editing one shows a sticky bar at the top of the tab content with
  // Save / Discard.  Panels that apply immediately never register.
  const saveSources = new Map();
  const tabOfSection = (section) => resolveSettingsTab(section)?.tab || "";
  const saveBarText = h("span", { class: "settings-savebar-text" });
  const saveBarSave = h("button", { class: "primary-btn", type: "button", "data-savebar-save": "",
    onclick: () => saveActiveTab() }, icon("save", "sm"), t("action.save"));
  const saveBarDiscard = h("button", { class: "ghost-btn", type: "button", "data-savebar-discard": "",
    onclick: () => discardActiveTab() }, icon("arrowLeft", "sm"), t("settings.discard"));
  const saveBar = h("div", { class: "settings-savebar", hidden: true, role: "region",
    "aria-label": t("settings.unsaved") },
    h("i", { class: "status-dot idle" }), saveBarText, saveBarDiscard, saveBarSave);
  /** `save()` resolves false on failure; `discard()` restores the saved values. */
  function registerSave(id, { section, label, save, discard, root = null }) {
    if (typeof discard !== "function") throw new Error(`save source ${id} needs a discard`);
    saveSources.set(id, { id, section, label, save, discard, dirty: false });
    if (root) trackDirty(id, root);
  }
  function trackDirty(id, root) {
    const mark = (event) => {
      if (event.target?.closest?.("[data-no-dirty]")) return;
      if (event.target?.disabled) return;
      setDirty(id);
    };
    root.addEventListener("input", mark);
    root.addEventListener("change", mark);
  }
  function setDirty(id, value = true) {
    const source = saveSources.get(id);
    if (!source || syncing.active) return;
    source.dirty = Boolean(value);
    syncSaveBar();
  }
  const dirtyIn = (tab) => [...saveSources.values()].filter((source) => source.dirty && tabOfSection(source.section) === tab);
  function syncSaveBar() {
    const list = dirtyIn(activeTab);
    saveBar.hidden = !list.length;
    saveBarText.textContent = t("settings.savebar.unsaved", { names: list.map((source) => source.label).join(" · ") });
    for (const [key, button] of tabButtons) button.classList.toggle("dirty", dirtyIn(key).length > 0);
  }
  async function saveActiveTab() {
    if (saveBarSave.disabled) return;
    saveBarSave.disabled = true;
    try {
      for (const source of dirtyIn(activeTab)) {
        if (await source.save() !== false) source.dirty = false;
      }
    } finally {
      saveBarSave.disabled = false;
      syncSaveBar();
    }
  }
  // Discard only touches the panels listed in the bar; every source restores
  // its own last saved values, so drafts on other tabs survive.
  function discardActiveTab() {
    for (const source of dirtyIn(activeTab)) {
      source.discard();
      source.dirty = false;
    }
    syncSaveBar();
  }
  const onSaveKey = (event) => {
    if (!page.isConnected) { window.removeEventListener("keydown", onSaveKey); return; }
    if ((event.ctrlKey || event.metaKey) && !event.altKey && event.key.toLowerCase() === "s" && !saveBar.hidden) {
      event.preventDefault();
      saveActiveTab();
    }
  };
  window.addEventListener("keydown", onSaveKey);

  const authSession = ctx.S.session || {};
  const demoProject = Boolean(ctx.S.project?.demo || ctx.S.project?.id === "ark-demo");
  // Local mode: everyone counts as an organization admin.
  const isOrgAdmin = Boolean(ctx.S.session?.is_admin ||
    ctx.S.session?.role === "owner" || ctx.S.session?.local);
  const hasProject = Boolean(ctx.S.project?.id);
  // Inside the desktop app the app's own settings are one click away
  // (This device › App).
  const desktopApp = inDesktopApp();
  page.classList.add("settings-page");

  const grid = h("div", { class: "settings-grid" });

  // ------------------------------------------------------------ physics panel
  // The slider rows serve the project physics and the personal override.
  function physicsRows({ getDraft, onChange, list }) {
    const elements = [];
    for (const field of FIELDS) {
      const [min, max] = GRAPH_RANGES[field.key];
      const range = h("input", {
        type: "range", min: "0", max: "100", step: "1", class: "physics-range",
        "aria-label": t(field.label),
        value: Math.round(rawToControl(field.key, getDraft()[field.key])),
      });
      const number = h("input", {
        type: "number", class: "input physics-number",
        min: String(min), max: String(max), step: String(field.step),
        "aria-label": t(field.label),
      });
      const rawValue = h("span", { class: "physics-raw" });
      const controlValue = h("span", { class: "physics-control" });

      const sync = () => {
        const raw = getDraft()[field.key];
        range.value = String(Math.round(rawToControl(field.key, raw)));
        number.value = formatPhysicsInput(field.key, raw);
        clear(rawValue);
        rawValue.append(formatPhysicsValue(field.key, raw));
        clear(controlValue);
        controlValue.append(String(Math.round(rawToControl(field.key, raw))));
      };
      const setRaw = (raw) => {
        if (syncing.active) return;
        getDraft()[field.key] = Math.max(min, Math.min(max, Number(raw)));
        onChange();
        sync();
      };
      range.addEventListener("input", () => {
        setRaw(controlToRaw(field.key, Number(range.value)));
      });
      number.addEventListener("change", () => {
        const value = Number(number.value);
        if (!Number.isFinite(value)) { sync(); return; }
        setRaw(value);
      });
      list.push({ sync, inputs: [range, number] });

      elements.push(h("div", { class: "physics-row" },
        h("div", { class: "physics-head" },
          h("div", null,
            h("div", { class: "physics-name" }, t(field.label)),
            h("div", { class: "physics-hint" }, t(field.hint))),
          h("div", { class: "physics-values" },
            h("span", { class: "physics-raw" }, rawValue),
            h("span", { class: "physics-control" }, [
              "(", h("span", null, controlValue), " / 100)",
            ]))),
        h("div", { class: "physics-slider" },
          h("span", { class: "range-end" }, "0"),
          range,
          h("span", { class: "range-end" }, "100")),
        h("div", { class: "physics-raw-range" }, `${t("settings.raw_range")}: ${formatPhysicsValue(field.key, min)} – ${formatPhysicsValue(field.key, max)} · ${t("settings.default")}: ${formatPhysicsValue(field.key, GRAPH_DEFAULTS[field.key])}`)));
    }
    elements.push(...clusterRows({ getDraft, onChange, list }));
    return elements;
  }

  // Cluster by type: a toggle, two 0–1 strengths and the grouping.
  function clusterRows({ getDraft, onChange, list }) {
    const set = (key, value) => {
      if (syncing.active) return;
      getDraft()[key] = value;
      onChange();
      sync();
    };
    const toggle = h("input", { type: "checkbox", class: "settings-check", "data-cluster-toggle": "",
      "aria-label": t("settings.cluster.enable"), onchange: () => set("cluster", toggle.checked) });
    const by = h("select", { class: "select", "data-cluster-by": "", "aria-label": t("settings.cluster.by"),
      onchange: () => set("cluster_by", by.value) },
    ...CLUSTER_GROUPINGS.map((choice) => h("option", { value: choice }, t(`settings.cluster.by_${choice}`))));
    const sliders = ["cluster_attract", "cluster_repel"].map((key) => {
      const output = h("span", { class: "physics-raw" });
      const range = h("input", { type: "range", class: "physics-range", min: "0", max: "100", step: "1",
        "data-cluster-slider": key, "aria-label": t(`settings.cluster.${key}`),
        oninput: () => set(key, Number(range.value) / 100) });
      return { key, range, output };
    });
    const sync = () => {
      const draft = getDraft();
      toggle.checked = draft.cluster === true;
      by.value = CLUSTER_GROUPINGS.includes(draft.cluster_by) ? draft.cluster_by : CLUSTER_DEFAULTS.cluster_by;
      for (const { key, range, output } of sliders) {
        const value = typeof draft[key] === "number" ? draft[key] : CLUSTER_DEFAULTS[key];
        range.value = String(Math.round(value * 100));
        output.textContent = value.toFixed(2);
      }
      section.classList.toggle("cluster-off", !toggle.checked);
    };
    const section = h("div", { class: "physics-row physics-cluster", "data-physics-cluster": "" },
      h("div", { class: "physics-head" },
        h("div", null,
          h("div", { class: "physics-name" }, t("settings.cluster.enable")),
          h("div", { class: "physics-hint" }, t("settings.cluster.hint"))),
        h("div", { class: "physics-values" }, toggle)),
      ...sliders.map(({ key, range, output }) => h("div", { class: "physics-cluster-line" },
        h("span", { class: "physics-cluster-label" }, t(`settings.cluster.${key}`)),
        h("div", { class: "physics-slider" },
          h("span", { class: "range-end" }, "0"), range, h("span", { class: "range-end" }, "1")),
        output)),
      h("div", { class: "physics-cluster-line" },
        h("span", { class: "physics-cluster-label" }, t("settings.cluster.by")), by));
    list.push({ sync, inputs: [toggle, by, ...sliders.map((item) => item.range)] });
    return [section];
  }
  // ------------------------------------------------------------ shortcuts
  const shortcutEditors = SHORTCUT_ACTIONS.map((action) => {
    const button = h("button", { class: "shortcut-capture", type: "button", dataset: { shortcut: action.id } },
      formatShortcut(getShortcut(action.id)));
    // Two-key shortcuts (Ctrl+K Ctrl+0): after the first keys the capture
    // waits briefly for the second; without one the single keys are kept.
    const chordable = isChord(DEFAULT_SHORTCUTS[action.id]);
    let captureHandler = null;
    let first = "";
    let chordTimer = 0;
    const stopCapture = () => {
      if (captureHandler) window.removeEventListener("keydown", captureHandler, true);
      captureHandler = null;
      first = "";
      clearTimeout(chordTimer);
      button.classList.remove("listening");
      button.textContent = formatShortcut(getShortcut(action.id));
    };
    const commitSpec = (spec) => {
      if (!shortcutIsUsable(spec, action.id)) {
        stopCapture();
        ctx.toast(t("settings.shortcut_reserved"), "err");
        return;
      }
      const conflict = shortcutConflict(action.id, spec);
      if (conflict) {
        stopCapture();
        const other = SHORTCUT_ACTIONS.find((item) => item.id === conflict);
        ctx.toast(t("settings.shortcut_duplicate",
          { name: other ? `${other.prefixKey ? t(other.prefixKey) : ""}${t(other.labelKey, other.labelParams)}` : conflict }), "err");
        return;
      }
      setShortcut(action.id, spec);
      stopCapture();
      ctx.toast(t("settings.shortcut_saved", { keys: formatShortcut(spec) }), "ok");
      ctx.refresh();
    };
    const startCapture = () => {
      if (captureHandler) return;
      button.classList.add("listening");
      button.textContent = t("settings.press_keys");
      captureHandler = (event) => {
        event.preventDefault();
        event.stopPropagation();
        if (event.key === "Escape") { stopCapture(); return; }
        const spec = shortcutFromEvent(event);
        if (!spec) return;
        if (!chordable) { commitSpec(spec); return; }
        if (first) { clearTimeout(chordTimer); commitSpec(`${first} ${spec}`); return; }
        first = spec;
        button.textContent = `${formatShortcut(spec)} …`;
        chordTimer = setTimeout(() => commitSpec(first), 1500);
      };
      window.addEventListener("keydown", captureHandler, true);
    };
    button.addEventListener("click", startCapture);
    const row = h("div", { class: "shortcut-row" },
      h("div", null,
        h("div", { class: "physics-name" }, `${action.prefixKey ? t(action.prefixKey) : ""}${t(action.labelKey, action.labelParams)}`),
        action.hintKey || action.fallback ? h("div", { class: "physics-hint" }, action.hintKey
          ? t(action.hintKey) : action.fallback) : null),
      h("div", { class: "row tight" }, button));
    return row;
  });

  const shortcutList = h("div", { class: "stack" }, ...shortcutEditors);

  // Panels of This device are kept by this browser; the scope heading says
  // so once, the few panels that need it repeat it on their title line.
  const browserBadge = () => h("span", { class: "pill scope-badge", title: t("settings.browser_scope_hint") },
    t("settings.browser_scope"));
  // What stays on this device (plugin code, the SSH helper's fields).
  const deviceBadge = (key) => h("span", { class: "pill scope-badge local-only", "data-on-device": "",
    title: t("settings.on_device.hint") }, icon("monitor", "sm"), t(key));
  // Personal settings this browser keeps while there is no account to save to.
  const localOnlyBadge = () => h("span", { class: "pill scope-badge local-only", "data-local-only": "",
    title: t("settings.local_only_hint") }, icon("monitor", "sm"), t("settings.local_only"));
  // The host shown for "your account on this server".
  const serverName = () => (ctx.S.session?.local ? t("app.this_computer") : (location.host || ""));
  // A section says what its page header does not: that this browser keeps
  // it, that an admin set it, that it is your own value, or how far a
  // personal value reaches.  Sections a person cannot change are not shown
  // (settings-tabs.js visibleSections), so there is no permission note.
  function markSection(section, id, tab, view) {
    const pills = [];
    if (id === "plugins") pills.push(deviceBadge("settings.on_device.installed"));
    if (SECTION_POLICY[id]) {
      pills.push(h("span", { class: "pill scope-badge policy", "data-section-policy": "", title: t("settings.policy.admin_set_hint") },
        icon("shield", "sm"), t("settings.policy.admin_set")));
    }
    if (view === "mine") {
      pills.push(h("span", { class: "pill scope-badge mine", "data-section-mine": "", title: t("settings.view.mine_hint") },
        icon("user", "sm"), t("settings.view.mine")));
    }
    if (!pills.length) return;
    const head = section.querySelector(".panel-head");
    if (head) head.append(h("span", { class: "settings-section-pills" }, ...pills));
    else section.prepend(h("div", { class: "settings-section-pills standalone" }, ...pills));
  }

  // ------------------------------------------------------------ remote project
  const storeValue = (key) => { try { return localStorage.getItem(key) || ""; } catch { return ""; } };
  const remoteHost = h("input", { class: "input", placeholder: "ssh.example.com", value: storeValue("ark.remoteSshHost") });
  const remoteUser = h("input", { class: "input", placeholder: "ubuntu", /* i18n-ignore: sample user */ value: storeValue("ark.remoteSshUser") });
  const remoteSshPort = h("input", { class: "input", placeholder: "22", value: storeValue("ark.remoteSshPort") || "22" });
  const remoteLocalPort = h("input", { class: "input", placeholder: "8890", value: storeValue("ark.remoteLocalPort") || "8890" });
  const remoteMount = h("input", { class: "input", placeholder: "/tmp/ark-project", value: storeValue("ark.remoteMount") });
  const remoteFacts = h("div", { class: "stack" },
    h("div", { class: "muted small" }, t("settings.remote.loading")));
  const remoteCommand = h("textarea", { class: "input", rows: "3", readonly: true, style: { fontFamily: "var(--font-mono)", fontSize: "var(--fs-xs)" } });
  const remoteCopy = h("button", { class: "ghost-btn" }, icon("copy", "sm"), t("settings.remote.copy_tunnel"));
  const remoteMountCopy = h("button", { class: "ghost-btn" }, icon("copy", "sm"), t("settings.remote.copy_mount"));
  const refreshRemoteCommand = () => {
    const host = remoteHost.value.trim() || "<server>";
    const user = remoteUser.value.trim();
    const sshPort = remoteSshPort.value.trim() || "22";
    const localPort = remoteLocalPort.value.trim() || "8890";
    const target = user ? `${user}@${host}` : host;
    remoteCommand.value = `ssh -N -p ${sshPort} -L ${localPort}:127.0.0.1:8890 ${target}`;
    remoteMount.value = remoteMount.value || "";
  };
  const copyValue = async (value, message) => {
    try {
      await navigator.clipboard.writeText(value);
      ctx.toast(message, "ok");
    } catch { ctx.toast(t("settings.clipboard_unavailable"), "err"); }
  };
  [remoteHost, remoteUser, remoteSshPort, remoteLocalPort, remoteMount].forEach((input) => input.addEventListener("input", refreshRemoteCommand));
  const saveRemote = () => {
    try {
      localStorage.setItem("ark.remoteSshHost", remoteHost.value.trim());
      localStorage.setItem("ark.remoteSshUser", remoteUser.value.trim());
      localStorage.setItem("ark.remoteSshPort", remoteSshPort.value.trim());
      localStorage.setItem("ark.remoteLocalPort", remoteLocalPort.value.trim());
      localStorage.setItem("ark.remoteMount", remoteMount.value.trim());
    } catch { /* ignore */ }
    refreshRemoteCommand();
    ctx.toast(t("settings.remote.saved"), "ok");
    return true;
  };
  remoteCopy.addEventListener("click", () => copyValue(remoteCommand.value, t("settings.remote.tunnel_copied")));
  remoteMountCopy.addEventListener("click", () => {
    const host = remoteHost.value.trim() || "<server>";
    const user = remoteUser.value.trim();
    const target = user ? `${user}@${host}` : host;
    copyValue(`sshfs ${target}:${ctx.S.project?.path || "/remote/project"} ${remoteMount.value.trim() || "/tmp/ark-project"}`, t("settings.remote.mount_copied"));
  });
  refreshRemoteCommand();
  const remoteFold = foldSection({ id: "remote-facts", title: t("settings.fold.remote_facts"),
    summary: t("settings.fold.loading"), body: remoteFacts });
  api.remoteInfo().then((info) => {
    const urls = [info.request_url, ...(info.urls || [])].filter(Boolean);
    remoteFold.setSummary(t("settings.fold.urls", { n: new Set(urls).size }));
    renderKvLines(remoteFacts, [
      t("settings.remote.fact_project", { name: info.project }),
      t("settings.remote.fact_path", { path: info.path }),
      t("settings.remote.fact_urls", { urls: [...new Set(urls)].join("  ") }),
      info.media_roots?.length ? t("settings.remote.fact_media_roots", { roots: info.media_roots.join("  ") }) : t("settings.remote.fact_media_project_only"),
      t("settings.remote.fact_shared"),
      t("settings.remote.fact_streamed"),
    ]);
  }).catch((err) => {
    clear(remoteFacts);
    remoteFacts.appendChild(h("div", { class: "settings-note warn" }, icon("alert", "sm"),
      h("div", null, t("settings.remote.unavailable", { error: err.message }))));
    remoteFold.setSummary(t("settings.gpu.unavailable"));
  });
  const remotePanel = h("section", { class: "panel settings-panel" },
    h("div", { class: "panel-head" },
      h("h3", null, t("settings.remote.title")),
      deviceBadge("settings.on_device.saved")),
    h("p", { class: "settings-lead" },
      t("settings.remote.lead")),
    remoteFold.el,
    h("div", { class: "assistant-api-grid" },
      h("div", { class: "field" }, h("label", null, t("settings.remote.ssh_host")), remoteHost),
      h("div", { class: "field" }, h("label", null, t("settings.remote.ssh_user")), remoteUser),
      h("div", { class: "field" }, h("label", null, t("settings.remote.ssh_port")), remoteSshPort),
      h("div", { class: "field" }, h("label", null, t("settings.remote.local_port")), remoteLocalPort)),
    h("div", { class: "field", style: { marginTop: "8px" } }, h("label", null, t("settings.remote.mirror_folder")), remoteMount),
    remoteCommand,
    h("div", { class: "assistant-api-actions" }, remoteCopy, remoteMountCopy),
    h("div", { class: "settings-footnote" }, icon("info", "sm"),
      h("span", null, t("settings.remote.mirror_hint"))));
  registerSave("remote", { section: "remote", label: t("settings.remote.title"), save: saveRemote,
    discard: () => {
      remoteHost.value = storeValue("ark.remoteSshHost");
      remoteUser.value = storeValue("ark.remoteSshUser");
      remoteSshPort.value = storeValue("ark.remoteSshPort") || "22";
      remoteLocalPort.value = storeValue("ark.remoteLocalPort") || "8890";
      remoteMount.value = storeValue("ark.remoteMount");
      refreshRemoteCommand();
    } });
  for (const input of [remoteHost, remoteUser, remoteSshPort, remoteLocalPort, remoteMount]) trackDirty("remote", input);

  // ------------------------------------------- session uploads (consent)
  // Same project setting as the toggle in Execute > Runs > Session context
  // (docs/agents/session-context.md); saved through the unified save bar.
  const sessionUploadsSaved = () => Boolean(ctx.S.project?.settings?.sessions?.accept_uploads);
  const sessionUploadsAdmin = ctx.S.session?.project_permission === "admin" || !ctx.S.session?.project_permission;
  const sessionUploadsBox = h("input", { type: "checkbox", "data-session-uploads": "",
    checked: sessionUploadsSaved(), disabled: !sessionUploadsAdmin });
  const sessionUploadsPanel = h("section", { class: "panel settings-panel", "data-session-uploads-panel": "" },
    h("div", { class: "panel-head" }, h("h3", null, t("settings.session_uploads.title"))),
    h("div", { class: "settings-list" },
      h("label", { class: "settings-toggle-row settings-session-uploads" }, sessionUploadsBox,
        h("div", { class: "settings-toggle-copy" },
          h("span", { class: "settings-toggle-title" }, t("ctx.consent")),
          h("span", { class: "settings-toggle-desc" }, t("settings.session_uploads.lead"))))),
    sessionUploadsAdmin ? null : h("div", { class: "settings-footnote" }, icon("shield", "sm"),
      h("span", null, t("settings.session_uploads.admin_only"))));
  registerSave("sessionUploads", {
    section: "sessionUploads", label: t("settings.session_uploads.title"), root: sessionUploadsPanel,
    save: async () => {
      try {
        const result = await api.updateSettings({ sessions: { accept_uploads: sessionUploadsBox.checked } });
        if (ctx.S.project) ctx.S.project.settings = result.settings || ctx.S.project.settings;
        ctx.toast(t(sessionUploadsBox.checked ? "ctx.consent_on" : "ctx.consent_off"), "ok");
        return true;
      } catch (err) {
        ctx.toast(err.message, "err");
        return false;
      }
    },
    discard: () => { sessionUploadsBox.checked = sessionUploadsSaved(); },
  });

  // ------------------------------------------------------ mobile / pair phone
  const localMobileWindow = remoteAccessOffered({ local: ctx.S.session?.local, hostname: location.hostname });
  const mobileState = {
    connection: null, pairs: [], tunnel: null, pending: [], created: null,
    timer: null, pollTimer: null, pairsRefreshTimer: null, pollInFlight: false,
    lastTunnelPollAt: 0, lastTunnelUrl: null, approvedNotice: false,
    autoAttempted: false, autoBusy: false,
  };
  const mobileMode = h("span", { class: "pill" }, t("settings.mobile.checking"));
  const mobileFacts = h("div", { class: "sw-facts" });
  const mobileConnectionNote = h("p", { class: "settings-lead" });
  const mobileTunnelBox = h("div", { class: "stack", style: { gap: "5px" } });
  const mobileTunnelStatePill = h("span", { class: "pill hidden" });
  const mobileTunnelCallout = h("div", { class: "stack", "data-mobile-tunnel-callout": "" });
  const mobileRelinkHost = h("div", { class: "stack", style: { gap: "6px" }, "data-mobile-relink": "" });
  const mobileQrHost = h("div", { class: "mobile-pair-grid" });
  const mobilePendingBadge = h("span", { class: "pill warn hidden" });
  const mobilePendingHost = h("div", { class: "stack", style: { gap: "6px" }, "data-mobile-pending": "" });
  const mobilePairsHost = h("div", { class: "stack", style: { gap: "6px" } });
  const mobileError = h("div", { class: "settings-lead" });
  const mobileAccountBox = h("div", { class: "stack", style: { gap: "5px" } });
  const mobileStepTunnelNum = h("span", { class: "mobile-step-num" }, "1");
  const mobileStepInstallNum = h("span", { class: "mobile-step-num" }, "2");
  const mobileStepQrNum = h("span", { class: "mobile-step-num" }, "3");
  const mobileStepConfirmNum = h("span", { class: "mobile-step-num" }, "4");
  // Loopback + SSH forward only: where the phone reaches the tunnel, typed
  // for each pairing (not kept; D-0055 removed the saved copy).
  const tunnelHostInput = h("input", {
    class: "input", placeholder: t("settings.mobile.tunnel_host_placeholder"),
    autocapitalize: "off", autocorrect: "off", spellcheck: "false",
  });
  const tunnelPortInput = h("input", {
    class: "input", inputmode: "numeric", placeholder: "8891",
  });
  const mobileTunnelFields = h("div", { class: "assistant-api-grid mobile-tunnel-fields", style: { marginTop: "8px" } },
    h("div", { class: "field" }, h("label", null, t("settings.mobile.tunnel_host")), tunnelHostInput),
    h("div", { class: "field" }, h("label", null, t("settings.mobile.tunnel_port")), tunnelPortInput));
  const permissionSelect = h("select", { class: "select", "aria-label": t("settings.mobile.permission") },
    h("option", { value: "full", selected: true }, t("settings.mobile.permission_full")),
    h("option", { value: "read_only" }, t("settings.mobile.permission_read_only")));
  const sessionSelect = h("select", { class: "select", "aria-label": t("settings.mobile.session") },
    h("option", { value: "permanent", selected: true }, t("settings.mobile.session_permanent")),
    h("option", { value: String(30 * 24 * 3600) }, t("settings.mobile.days", { n: 30 })),
    h("option", { value: String(7 * 24 * 3600) }, t("settings.mobile.days", { n: 7 })),
    h("option", { value: String(12 * 3600) }, t("settings.mobile.hours", { n: 12 })));
  const pairingBody = () => ({
    permission: permissionSelect.value,
    expires_in: Number(expirySelect.value),
    session_ttl: sessionSelect.value,
  });
  const expirySelect = h("select", { class: "select", "aria-label": t("settings.mobile.code_lifetime") },
    h("option", { value: "300" }, t("settings.mobile.minutes", { n: 5 })),
    h("option", { value: "600", selected: true }, t("settings.mobile.minutes", { n: 10 })),
    h("option", { value: "900" }, t("settings.mobile.minutes", { n: 15 })));
  const generateQrBtn = h("button", { class: "primary-btn", type: "button", disabled: true },
    icon("qr", "sm"), t("settings.mobile.generate_qr"));
  const refreshMobileBtn = h("button", {
    class: "ghost-btn sm", type: "button",
    onclick: () => loadMobile(),
  }, icon("refresh", "sm"), t("action.refresh"));

  const tunnelCopyBtn = h("button", { class: "btn sm ghost", type: "button", disabled: true },
    icon("copy", "sm"), t("settings.mobile.copy_ssh"));

  tunnelHostInput.addEventListener("input", () => syncGenerateState());
  tunnelPortInput.addEventListener("input", () => syncGenerateState());

  function isMobileTabActive() {
    return !pairedDevice && page.isConnected && activeTab === tabOfSection("mobile");
  }

  function stopMobilePolling() {
    if (mobileState.pollTimer) { clearTimeout(mobileState.pollTimer); mobileState.pollTimer = null; }
    if (mobileState.pairsRefreshTimer) { clearTimeout(mobileState.pairsRefreshTimer); mobileState.pairsRefreshTimer = null; }
  }

  function syncMobileStepNumbers() {
    const entries = [
      [mobileStepTunnel, mobileStepTunnelNum],
      [mobileStepInstall, mobileStepInstallNum],
      [mobileStepQr, mobileStepQrNum],
      [mobileStepConfirm, mobileStepConfirmNum],
    ];
    let n = 1;
    for (const [stepEl, numEl] of entries) {
      if (!stepEl.classList.contains("hidden")) {
        numEl.textContent = String(n);
        n += 1;
      }
    }
  }

  function syncGenerateState() {
    const connection = mobileState.connection;
    if (!connection) { generateQrBtn.disabled = true; return; }
    if (connection.mode !== "loopback") {
      // Public/LAN mode never asks for host/port; the server selects the URL.
      generateQrBtn.disabled = !connection.pairing_auto || mobileState.autoBusy;
      return;
    }
    const host = tunnelHostInput.value.trim();
    const port = Number(tunnelPortInput.value.trim() || connection.tunnel?.local_port || 0);
    generateQrBtn.disabled = !(host && port > 0 && port < 65536);
  }

  function fact(label, value) {
    return h("div", { class: "sw-fact" }, h("span", { class: "k" }, label),
      h("span", { class: "v mono" }, value));
  }

  async function enableTunnelInline(button, { retry = false } = {}) {
    if (button) button.disabled = true;
    try {
      const payload = retry ? { enabled: true, restart: true } : { enabled: true };
      mobileState.tunnel = await api.setMobileTunnel(payload);
      mobileState.lastTunnelPollAt = Date.now();
      ctx.toast(t("profile.connect_phone_tunnel_starting"), "ok");
      if (mobileState.tunnel?.state === "running" && mobileState.tunnel?.url) {
        mobileState.lastTunnelUrl = mobileState.tunnel.url;
        autoPairings.delete(ctx.S.project?.id || "");
        mobileState.created = null;
        mobileState.autoAttempted = false;
        clear(mobileQrHost);
        const [connection, pairs] = await Promise.all([api.connectionInfo(), api.pairings()]);
        mobileState.connection = connection;
        mobileState.pairs = pairs.pairs || [];
        renderMobilePairs();
      }
      renderConnection();
      renderMobilePending();
      scheduleMobilePoll();
    } catch (err) {
      ctx.toast(err.message, "err");
      if (button) button.disabled = false;
    }
  }

  function renderMobileRelink() {
    clear(mobileRelinkHost);
    const notice = relinkNotice(mobileState.tunnel);
    if (!notice) return;
    const qr = h("div", { class: "mobile-pair-qr" });
    qr.innerHTML = notice.qr; // generated by the server's own QR encoder
    mobileRelinkHost.appendChild(h("div", { class: "settings-note" }, icon("refresh", "sm"),
      h("div", null, h("b", null, t("settings.tunnel.relink_title")), " ", t("settings.tunnel.relink_lead"))));
    mobileRelinkHost.appendChild(h("div", { class: "tunnel-relink" }, qr,
      h("div", { class: "stack", style: { gap: "6px", flex: "1 1 200px" } },
        notice.code ? h("div", null, h("div", { class: "physics-name" }, t("settings.tunnel.relink_code")),
          h("div", { class: "mobile-pair-code" }, notice.code)) : null,
        h("div", { class: "physics-hint" }, t("settings.tunnel.relink_previous", { url: notice.previous })))));
  }

  async function confirmPendingClaim(id, approve, rowEl = null) {
    const buttons = rowEl ? [...rowEl.querySelectorAll("button")] : [];
    for (const btn of buttons) btn.disabled = true;
    try {
      await api.confirmClaim(id, approve);
      mobileState.pending = mobileState.pending.filter((item) => item.id !== id);
      if (approve) mobileState.approvedNotice = true;
      renderMobilePending();
      ctx.toast(t(approve ? "settings.tunnel.approved" : "settings.tunnel.rejected"), "ok");
      if (approve) {
        const refreshPairs = async () => {
          if (!isMobileTabActive()) return;
          try {
            const data = await api.pairings();
            if (!page.isConnected) return;
            mobileState.pairs = data.pairs || [];
            renderMobilePairs();
          } catch { /* ignore */ }
        };
        await refreshPairs();
        if (!isMobileTabActive()) return;
        if (mobileState.pairsRefreshTimer) clearTimeout(mobileState.pairsRefreshTimer);
        mobileState.pairsRefreshTimer = setTimeout(() => {
          mobileState.pairsRefreshTimer = null;
          if (!isMobileTabActive()) return;
          refreshPairs();
        }, 2500);
      }
    } catch (err) {
      for (const btn of buttons) btn.disabled = false;
      ctx.toast(err.message, "err");
    }
  }

  function renderMobilePending() {
    clear(mobilePendingHost);
    const flow = mobilePairingFlowState(mobileState.connection, mobileState.tunnel, mobileState.pending, {
      local: ctx.S.session?.local,
      hostname: location.hostname,
    });
    mobileStepConfirm.classList.toggle("hidden", !flow.showConfirmStep);
    const list = mobileState.pending || [];
    mobilePendingBadge.classList.toggle("hidden", !list.length);
    if (list.length) mobilePendingBadge.textContent = String(list.length);
    for (const item of list) {
      const who = [item.device, item.user_agent].filter(Boolean).join(" · ") || t("settings.tunnel.unknown_device");
      const row = h("div", { class: "tunnel-pending", "data-pending-claim": item.id },
        h("span", { class: "tunnel-pending-code" }, String(item.confirm_code).replace(/^(\d{3})(\d{3})$/, "$1 $2")),
        h("div", { class: "main" },
          h("div", { class: "t" }, t("settings.tunnel.pending_title")),
          h("div", { class: "d" }, `${who} · ${item.client_ip || ""} · ${relativeTime(item.created_at)}`)));
      row.append(
        h("button", {
          class: "btn sm primary", type: "button", "data-mobile-confirm-approve": item.id,
          onclick: () => confirmPendingClaim(item.id, true, row),
        }, icon("check", "sm"), t("settings.tunnel.approve")),
        h("button", {
          class: "btn sm danger", type: "button", "data-mobile-confirm-reject": item.id,
          onclick: () => confirmPendingClaim(item.id, false, row),
        }, t("settings.tunnel.reject")));
      mobilePendingHost.appendChild(row);
    }
    if (list.length) {
      mobilePendingHost.appendChild(h("div", { class: "physics-hint" }, t("settings.tunnel.pending_hint")));
    } else if (mobileState.approvedNotice) {
      mobilePendingHost.appendChild(h("div", { class: "settings-note", style: { marginTop: 0 } }, icon("check", "sm"),
        h("div", null, t("settings.mobile.confirm_approved_note"))));
    } else {
      mobilePendingHost.appendChild(h("div", { class: "physics-hint" }, t("settings.mobile.step_confirm_waiting")));
    }
    syncMobileStepNumbers();
  }

  function renderConnection() {
    const connection = mobileState.connection;
    clear(mobileFacts);
    clear(mobileTunnelBox);
    clear(mobileAccountBox);
    clear(mobileTunnelCallout);
    if (!connection) return;
    const tunnel = mobileState.tunnel;
    const flow = mobilePairingFlowState(connection, tunnel, mobileState.pending, {
      local: ctx.S.session?.local,
      hostname: location.hostname,
    });
    mobileStepTunnel.classList.toggle("hidden", !flow.showTunnelStep);
    if (tunnel && flow.showTunnelStep) {
      const view = tunnelStateView(tunnel);
      mobileTunnelStatePill.textContent = t(view.key);
      mobileTunnelStatePill.className = `pill ${view.tone}`.trim();
    } else {
      mobileTunnelStatePill.className = "pill hidden";
    }
    if (flow.showTunnelStep) {
      if (flow.tunnelStarting) {
        let progressText = t("settings.mobile.tunnel_callout_starting");
        if (tunnel?.state === "downloading") {
          const dl = tunnel.download || {};
          const mb = (n) => (n / 1048576).toFixed(1);
          progressText = t("settings.tunnel.downloading", { version: tunnel.cloudflared?.version || "" })
            + (dl.done ? ` ${mb(dl.done)}${dl.total ? ` / ${mb(dl.total)}` : ""} MB` : "");
        } else if (tunnel?.state === "restarting") {
          progressText = t("settings.tunnel.starting");
        }
        mobileTunnelCallout.appendChild(h("div", { class: "settings-note mobile-tunnel-callout", style: { marginTop: 0 } },
          h("span", { class: "spinner" }),
          h("div", { class: "mobile-tunnel-callout-body" },
            h("div", null, progressText))));
      } else if (flow.tunnelError) {
        const retryBtn = h("button", {
          class: "btn sm primary", type: "button", "data-mobile-enable-tunnel": "1",
          onclick: () => enableTunnelInline(retryBtn, { retry: Boolean(tunnel?.enabled) }),
        }, icon("refresh", "sm"), t("settings.mobile.tunnel_callout_retry"));
        mobileTunnelCallout.appendChild(h("div", { class: "settings-note warn mobile-tunnel-callout", style: { marginTop: 0 } },
          icon("alert", "sm"),
          h("div", { class: "mobile-tunnel-callout-body" },
            h("div", null, h("b", null, t("settings.tunnel.error")), " ", tunnel?.error || t("settings.tunnel.state_error")),
            (tunnel?.log || []).length ? h("details", null,
              h("summary", null, t("settings.tunnel.log")),
              h("pre", { class: "mobile-tunnel-command tunnel-log" }, tunnel.log.join("\n"))) : null,
            h("div", { class: "mobile-tunnel-callout-actions" }, retryBtn))));
      } else {
        const enableBtn = h("button", {
          class: "btn sm primary", type: "button", "data-mobile-enable-tunnel": "1",
          onclick: () => enableTunnelInline(enableBtn, { retry: false }),
        }, icon("link", "sm"), t("settings.mobile.tunnel_callout_enable"));
        mobileTunnelCallout.appendChild(h("div", { class: "settings-note warn mobile-tunnel-callout", style: { marginTop: 0 } },
          icon("alert", "sm"),
          h("div", { class: "mobile-tunnel-callout-body" },
            h("div", null, h("b", null, t("settings.mobile.tunnel_callout_title")), " ",
              t("settings.mobile.tunnel_callout_body")),
            h("div", { class: "mobile-tunnel-callout-actions" }, enableBtn))));
      }
      mobileTunnelCallout.appendChild(h("div", { class: "settings-footnote", style: { marginTop: "4px" } },
        icon("info", "sm"), h("span", null, t("settings.tunnel.network_note"))));
    }
    renderMobileRelink();
    const autoMode = connection.mode !== "loopback";
    mobileMode.textContent = connection.mode === "public"
      ? t(connection.public_url ? "settings.mobile.mode_public_url" : "settings.mobile.mode_public_bind")
      : t(connection.mode === "lan" ? "settings.mobile.mode_lan" : "settings.mobile.mode_loopback");
    mobileMode.className = `pill ${connection.mode === "loopback" ? "warn" : "ok"}`;
    mobileFolds.connection.setSummary(`${mobileMode.textContent} · ${connection.bind_host}:${connection.port || "?"}`);
    mobileFacts.append(
      fact(t("settings.mobile.fact_bind"), `${connection.bind_host}:${connection.port || "?"}`),
      fact(t("settings.mobile.fact_mode"), hasKey(`server.mobile.mode.${connection.mode}`) ? t(`server.mobile.mode.${connection.mode}`) : connection.mode),
      fact(t("settings.mobile.fact_port"), String(connection.detected_port || connection.port || "?")),
      fact(t("settings.mobile.fact_detected_ip"), connection.detected_ip || connection.detected_public_ip || t("settings.mobile.not_detected")),
      fact(t("settings.mobile.fact_sign_in"), connection.auth_required
        ? (connection.auth_user ? t("settings.mobile.sign_in_required_user", { user: connection.auth_user }) : t("settings.mobile.sign_in_required"))
        : t("settings.mobile.not_configured")),
      fact("HTTPS", t(connection.https ? "settings.mobile.yes" : "settings.mobile.no")));
    if (connection.public_ip) {
      mobileFacts.appendChild(fact(t("settings.mobile.fact_public_ip"), `${connection.public_ip} (${connection.public_ip_source || t("settings.mobile.detected")})`));
    }
    for (const url of connection.advertised_urls || []) {
      mobileFacts.appendChild(fact(t("settings.mobile.fact_advertised"), url));
    }
    if (connection.mode === "public") {
      mobileConnectionNote.textContent = t(connection.public_url
        ? "settings.mobile.note_public_url" : "settings.mobile.note_public_bind")
        + (connection.auth_required ? t("settings.mobile.note_public_auth") : "");
    } else if (connection.mode === "lan") {
      mobileConnectionNote.textContent =
        t("settings.mobile.note_lan")
        + (connection.auth_required ? t("settings.mobile.note_lan_auth") : "");
    } else {
      mobileConnectionNote.textContent =
        t("settings.mobile.note_loopback");
      const command = connection.tunnel?.command || "";
      tunnelCopyBtn.disabled = !command;
      tunnelCopyBtn.onclick = async () => {
        const ok = await copyText(command);
        ctx.toast(t(ok ? "settings.mobile.ssh_copied" : "settings.clipboard_unavailable"), ok ? "ok" : "err");
      };
      mobileTunnelBox.append(
        h("div", { class: "settings-lead", style: { margin: 0 } }, t("settings.mobile.run_on_computer")),
        h("pre", { class: "mobile-tunnel-command" }, command || "—"),
        h("div", { class: "mobile-actions" }, tunnelCopyBtn,
          h("span", { class: "physics-hint", style: { flex: "1 1 220px" } },
            connection.tunnel?.helper || "")),
        h("div", { class: "settings-note" }, icon("alert", "sm"),
          h("div", null, h("b", null, t("settings.mobile.security_label")),
            localizeServer(connection.tunnel?.warning) || t("settings.mobile.tunnel_warning"))));
    }
    // Public/LAN pairing derives the base URL itself; the manual tunnel fields
    // are only meaningful for the documented loopback + SSH-forward workaround.
    mobileTunnelFields.classList.toggle("hidden", autoMode);
    tunnelHostInput.disabled = autoMode;
    tunnelPortInput.disabled = autoMode;
    if (!tunnelPortInput.value && connection.tunnel?.local_port) {
      tunnelPortInput.value = String(connection.tunnel.local_port);
    }
    clear(generateQrBtn);
    generateQrBtn.append(icon("qr", "sm"),
      t(autoMode ? "settings.mobile.regenerate_qr" : "settings.mobile.generate_qr"));
    if (connection.auth_required) {
      // Sign out lives in Personal > Profile & account and the account menu.
      mobileAccountBox.append(
        h("div", { class: "settings-footnote", style: { marginTop: 0 } }, icon("shield", "sm"),
          h("span", null, h("b", null, t("settings.mobile.signed_in_label")),
            t("settings.mobile.signed_in_detail", { user: connection.auth_user || t("settings.mobile.account") }))));
    }
    const pwa = pwaSnapshot();
    mobileFacts.appendChild(fact(t("settings.mobile.fact_service_worker"),
      t(pwa.registered ? "settings.mobile.sw_registered" : pwa.secure === false ? "settings.mobile.sw_requires_https" : "settings.mobile.sw_registering")));
    clear(mobileError);
    if (flow.showTunnelStep) {
      mobileError.appendChild(h("div", { class: "physics-hint" },
        t(flow.tunnelStarting ? "settings.mobile.qr_waiting_tunnel" : "settings.mobile.qr_needs_tunnel")));
    } else if (connection.loopback_only) {
      mobileError.appendChild(h("div", { class: "settings-note" }, icon("info", "sm"),
        h("div", null, t("settings.mobile.loopback_error"))));
    } else if (!connection.pairing_auto) {
      mobileError.appendChild(h("div", { class: "settings-note" }, icon("alert", "sm"),
        h("div", null, t("settings.mobile.no_base_url"))));
    }
    syncMobileStepNumbers();
    syncGenerateState();
    maybeAutoPair();
  }

  function scheduleMobilePoll() {
    if (mobileState.pollTimer) { clearTimeout(mobileState.pollTimer); mobileState.pollTimer = null; }
    if (!isMobileTabActive()) return;
    const tunnelDelay = localMobileWindow && mobileState.tunnel?.available !== false
      ? tunnelPollIntervalMs(mobileState.tunnel) : 0;
    const pendingDelay = pendingPollIntervalMs({
      active: true,
      pendingCount: (mobileState.pending || []).length,
      hasActiveQr: Boolean(mobileState.created),
      tunnel: mobileState.tunnel,
      connection: mobileState.connection,
    });
    const delays = [tunnelDelay, pendingDelay].filter((d) => d > 0);
    if (!delays.length) return;
    const nextMs = Math.min(...delays);
    mobileState.pollTimer = setTimeout(() => {
      mobileState.pollTimer = null;
      pollMobileOnce();
    }, nextMs);
  }

  async function pollMobileOnce({ forceTunnel = false } = {}) {
    if (!isMobileTabActive()) { stopMobilePolling(); return; }
    if (mobileState.pollInFlight) return;
    mobileState.pollInFlight = true;
    const now = Date.now();
    const shouldPollTunnel = localMobileWindow && mobileState.tunnel?.available !== false
      && (forceTunnel || tunnelBusy(mobileState.tunnel)
        || ((mobileState.tunnel?.enabled || mobileState.tunnel?.state === "running")
          && now - mobileState.lastTunnelPollAt >= 4500));
    try {
      const [nextTunnel, nextPendingData] = await Promise.all([
        shouldPollTunnel ? api.mobileTunnel().catch(() => mobileState.tunnel) : Promise.resolve(mobileState.tunnel),
        api.pendingClaims().catch(() => null),
      ]);
      if (!isMobileTabActive()) { stopMobilePolling(); return; }
      if (shouldPollTunnel) {
        mobileState.lastTunnelPollAt = Date.now();
        const prevTunnel = mobileState.tunnel;
        mobileState.tunnel = nextTunnel;
        const nextUrl = nextTunnel?.state === "running" ? (nextTunnel.url || "") : "";
        const becameRunning = Boolean(nextUrl) && (
          nextUrl !== (mobileState.lastTunnelUrl || "")
          || !mobileState.connection?.pairing_auto
        );
        const stoppedRunning = prevTunnel?.state === "running" && nextTunnel?.state !== "running";
        if (becameRunning) {
          mobileState.lastTunnelUrl = nextUrl;
          autoPairings.delete(ctx.S.project?.id || "");
          mobileState.created = null;
          mobileState.autoAttempted = false;
          clear(mobileQrHost);
          const [connection, pairs] = await Promise.all([
            api.connectionInfo(),
            api.pairings(),
          ]);
          if (!isMobileTabActive()) { stopMobilePolling(); return; }
          mobileState.connection = connection;
          mobileState.pairs = pairs.pairs || [];
          renderConnection();
          renderMobilePairs();
        } else if (stoppedRunning) {
          mobileState.lastTunnelUrl = "";
          if (mobileState.connection?.pairing_source === "cf_tunnel") {
            autoPairings.delete(ctx.S.project?.id || "");
            mobileState.created = null;
            mobileState.autoAttempted = false;
            clear(mobileQrHost);
          }
          const connection = await api.connectionInfo().catch(() => mobileState.connection);
          if (!isMobileTabActive()) { stopMobilePolling(); return; }
          mobileState.connection = connection;
          renderConnection();
        } else if (
          nextTunnel?.state !== prevTunnel?.state
          || nextTunnel?.error !== prevTunnel?.error
          || nextTunnel?.download?.done !== prevTunnel?.download?.done
          || nextTunnel?.previous_url !== prevTunnel?.previous_url
          || nextTunnel?.require_confirm !== prevTunnel?.require_confirm
        ) {
          renderConnection();
        }
      }
      if (nextPendingData && Array.isArray(nextPendingData.pending)) {
        const nextPending = nextPendingData.pending;
        if (nextPending.length) mobileState.approvedNotice = false;
        const prevKey = (mobileState.pending || []).map((x) => `${x.id}:${x.confirm_code}`).join("|");
        const nextKey = nextPending.map((x) => `${x.id}:${x.confirm_code}`).join("|");
        if (prevKey !== nextKey || !mobilePendingHost.childNodes.length) {
          mobileState.pending = nextPending;
          renderMobilePending();
        }
      }
    } catch { /* retry on next poll */ } finally {
      mobileState.pollInFlight = false;
    }
    scheduleMobilePoll();
  }

  async function loadMobile() {
    clear(mobileError);
    mobileError.appendChild(h("div", { class: "settings-lead" }, t("settings.mobile.reading_state")));
    try {
      const [connection, pairs, tunnel, pendingData] = await Promise.all([
        api.connectionInfo(),
        api.pairings(),
        localMobileWindow && !pairedDevice ? api.mobileTunnel().catch(() => null) : Promise.resolve(null),
        !pairedDevice ? api.pendingClaims().catch(() => ({ pending: [] })) : Promise.resolve({ pending: [] }),
      ]);
      mobileState.connection = connection;
      mobileState.pairs = pairs.pairs || [];
      mobileState.tunnel = tunnel;
      mobileState.pending = Array.isArray(pendingData?.pending) ? pendingData.pending : [];
      mobileState.lastTunnelPollAt = Date.now();
      mobileState.lastTunnelUrl = tunnel?.state === "running" ? (tunnel.url || "") : "";
      renderConnection();
      renderMobilePairs();
      renderMobilePending();
      scheduleMobilePoll();
    } catch (err) {
      clear(mobileError);
      mobileError.appendChild(h("div", { class: "settings-note" }, icon("alert", "sm"),
        h("div", null, t("settings.mobile.qr_failed", { error: err.message }))));
    }
  }

  // Public/LAN mode: generate once when the panel opens so the user only scans
  // (or regenerates).  Loopback mode stays manual because it needs a tunnel
  // address that this server cannot discover for the phone.
  // Only while the Mobile section is on screen: a code is a credential, and
  // every tab of Settings is built at once.  A repaint of the page shows the
  // code made earlier while it is still open instead of making another.
  async function maybeAutoPair() {
    if (guidedVisit || ctx.guidance?.active) return;
    const connection = mobileState.connection;
    if (!connection || connection.mode === "loopback" || !connection.pairing_auto) return;
    if (mobileState.created || mobileState.autoAttempted || mobileState.autoBusy) return;
    if (!page.isConnected || activeTab !== tabOfSection("mobile")) return;
    mobileState.autoAttempted = true;
    const earlier = autoPairings.get(ctx.S.project?.id || "");
    const open = earlier && (mobileState.pairs || []).some((pair) => pair.id === earlier.pair?.id
      && !pair.revoked_at && !pair.claimed_at);
    if (open && Date.parse(earlier.pair.expires_at) - Date.now() > 60_000) {
      renderPairingResult(earlier);
      return;
    }
    await performPairing(pairingBody(), { auto: true });
  }

  async function performPairing(body, { auto = false } = {}) {
    if (mobileState.autoBusy) return;
    mobileState.autoBusy = true;
    generateQrBtn.disabled = true;
    clear(generateQrBtn);
    generateQrBtn.append(h("span", { class: "spinner" }), t("settings.mobile.generating"));
    try {
      const data = await api.createPairing(body);
      autoPairings.set(ctx.S.project?.id || "", data);
      renderPairingResult(data);
      const pairs = await api.pairings();
      mobileState.pairs = pairs.pairs || [];
      renderMobilePairs();
      if (!auto) ctx.toast(t("settings.mobile.qr_generated"), "ok");
    } catch (err) {
      clear(mobileQrHost);
      mobileQrHost.appendChild(h("div", { class: "settings-note" }, icon("alert", "sm"),
        h("div", null, err.message)));
      if (!auto) ctx.toast(err.message, "err");
    } finally {
      mobileState.autoBusy = false;
      clear(generateQrBtn);
      const autoMode = mobileState.connection?.mode !== "loopback";
      generateQrBtn.append(icon("qr", "sm"),
        t(autoMode ? "settings.mobile.regenerate_qr" : "settings.mobile.generate_qr"));
      syncGenerateState();
    }
  }

  function renderMobilePairs() {
    clear(mobilePairsHost);
    const pairs = mobileState.pairs || [];
    mobileFolds.pairs.setSummary(t("settings.fold.devices", {
      active: pairs.filter((pair) => !pair.revoked_at).length, n: pairs.length }));
    if (!pairs.length) {
      mobilePairsHost.appendChild(h("div", { class: "physics-hint" }, t("settings.mobile.no_pairs")));
      return;
    }
    // One phone signed in several times shows as several devices: offer to
    // merge each group of the same type, and to remove devices unseen for
    // 30 days.  Nothing is revoked without a confirmation.
    const applyPairs = (data) => {
      if (!data) return;
      mobileState.pairs = data.pairs || mobileState.pairs;
      renderMobilePairs();
    };
    for (const group of duplicateGroups(pairs)) {
      const newest = group.reduce((a, b) => (String(b.last_seen_at || b.claimed_at || "") > String(a.last_seen_at || a.claimed_at || "") ? b : a));
      mobilePairsHost.appendChild(h("div", { class: "settings-note" }, icon("info", "sm"),
        h("div", null, t("settings.mobile.device_merge.found", { n: group.length, label: newest.label || t("settings.mobile.device_merge.phone") }),
          " ", h("button", { class: "btn sm", type: "button", "data-device-merge": newest.id,
            onclick: async () => applyPairs(await mergeDevices(newest.id, { toast: ctx.toast })) },
          t("settings.mobile.device_merge.action")))));
    }
    const staleCount = pairs.filter((pair) => pair.stale).length;
    if (staleCount) {
      mobilePairsHost.appendChild(h("div", { class: "settings-note" }, icon("clock", "sm"),
        h("div", null, t("settings.mobile.stale.found", { n: staleCount }),
          " ", h("button", { class: "btn sm ghost", type: "button", "data-device-stale": "1",
            onclick: async () => applyPairs(await removeStaleDevices({ toast: ctx.toast })) },
          t("settings.mobile.stale.action", { n: staleCount })))));
    }
    if (pairs.some((pair) => pair.device_id_missing)) {
      mobilePairsHost.appendChild(h("div", { class: "physics-hint" }, t("settings.mobile.device_id_missing")));
    }
    for (const pair of pairs) {
      const revoked = Boolean(pair.revoked_at);
      const desktop = pair.source === "desktop";
      // A paired phone is signed in as this person on every project: its
      // permission is changed here (full as the user, or read-only).
      const permissionPick = !desktop && !revoked && pair.claimed_at
        ? h("select", {
          class: "select sm", "aria-label": t("settings.mobile.device_permission"),
          onchange: (event) => setMobilePairPermission(pair.id, event.target.value),
        },
        h("option", { value: "full", selected: pair.permission === "full" }, t("settings.mobile.full_access")),
        h("option", { value: "read_only", selected: pair.permission !== "full" }, t("settings.mobile.permission_read_only")))
        : null;
      const where = [pair.claimed_at && pair.project ? t("settings.mobile.device_project", { project: pair.project }) : "",
        pair.last_seen_at ? t("settings.mobile.device_seen", { date: fmtDate(pair.last_seen_at) }) : ""].filter(Boolean).join(" · ");
      mobilePairsHost.appendChild(h("div", {
        class: "project-row", style: { alignItems: "center", gap: "8px" },
      },
        h("div", { class: "main" },
          h("div", { class: "t" }, `${desktop ? t("settings.mobile.desktop_link")
            : (pair.claimed_at && pair.label ? pair.label + " · " : "")
              + t(pair.permission === "full" ? "settings.mobile.full_access" : "settings.mobile.permission_read_only")} · ${pair.state}`),
          where ? h("div", { class: "d" }, where) : null,
          h("div", { class: "d" },
            (pair.claimed_at
              ? (pair.session_permanent ? t("settings.mobile.pair_until_revoked") : t("settings.mobile.pair_session_hours", { n: Math.round((pair.session_ttl || 0) / 3600) }))
              : t("settings.mobile.pair_code_expires", { date: fmtDate(pair.expires_at) }))
            + " · " + t("settings.mobile.pair_created", { date: fmtDate(pair.created_at) })
            + (pair.claimed_at ? " · " + t("settings.mobile.pair_claimed", { date: fmtDate(pair.claimed_at) }) : ""))),
        permissionPick,
        pair.stale && !revoked ? h("span", { class: "pill warn" }, t("settings.mobile.stale.pill")) : null,
        revoked ? h("span", { class: "pill" }, t(pair.replaced_by ? "settings.mobile.replaced" : "settings.mobile.revoked"))
          : h("button", {
            class: "btn sm danger", type: "button",
            onclick: () => revokeMobilePair(pair.id),
          }, icon("trash", "sm"), t("admin.revoke"))));
    }
  }

  async function setMobilePairPermission(pairId, permission) {
    try {
      const data = await api.setPairPermission(pairId, permission);
      mobileState.pairs = data.pairs || [];
      renderMobilePairs();
      ctx.toast(t("settings.mobile.permission_changed"), "ok");
    } catch (err) {
      ctx.toast(err.message, "err");
      renderMobilePairs();
    }
  }

  async function revokeMobilePair(pairId) {
    try {
      const data = await api.revokePairing(pairId);
      mobileState.pairs = data.pairs || [];
      const projectKey = ctx.S.project?.id || "";
      if (autoPairings.get(projectKey)?.pair?.id === pairId) autoPairings.delete(projectKey);
      if (mobileState.created?.pair?.id === pairId) {
        mobileState.created = null;
        mobileState.autoAttempted = true;
        clear(mobileQrHost);
        mobileQrHost.appendChild(h("div", { class: "physics-hint" },
          t("settings.mobile.revoked_hint")));
        if (mobileState.timer) { clearInterval(mobileState.timer); mobileState.timer = null; }
      }
      renderMobilePairs();
      ctx.toast(t("settings.mobile.revoked_toast"), "ok");
    } catch (err) {
      ctx.toast(err.message, "err");
    }
  }

  function renderPairingResult(data) {
    mobileState.created = data;
    mobileState.approvedNotice = false;
    if (mobileState.timer) clearInterval(mobileState.timer);
    clear(mobileQrHost);
    scheduleMobilePoll();
    const qrHost = h("div", { class: "mobile-pair-qr-host" });
    const qr = h("div", { class: "mobile-pair-qr" });
    // The SVG is generated locally by arkstudio.qr from the validated pairing
    // URL; no third-party QR service or script is involved.
    qr.innerHTML = data.qr_svg || "";
    const expiresAt = Date.parse(data.pair.expires_at);
    const countdown = h("span", { class: "pill warn" });
    const tick = () => {
      if (!countdown.isConnected) {
        if (mobileState.timer) { clearInterval(mobileState.timer); mobileState.timer = null; }
        return;
      }
      const remaining = formatRemaining(expiresAt);
      countdown.textContent = remaining === "expired"
        ? t("settings.mobile.expired") : t("settings.mobile.expires_in", { time: remaining });
      countdown.className = `pill ${remaining === "expired" ? "bad" : "warn"}`;
    };
    qrHost.appendChild(qr);
    qrHost.appendChild(h("div", { class: "mobile-pair-meta" }, countdown,
      h("span", { class: "pill" }, t(data.pair.permission === "full" ? "settings.mobile.pill_full" : "settings.mobile.pill_read_only")),
      h("span", { class: "pill" }, t("settings.mobile.pill_base", { source: data.base_source || t("settings.mobile.auto") }))));
    qrHost.appendChild(h("div", { class: "mobile-pair-meta" },
      h("span", null, data.auto
        ? t("settings.mobile.scan_auto")
        : t("settings.mobile.scan"))));
    if (data.requires_login) {
      qrHost.appendChild(h("div", { class: "settings-footnote", style: { marginTop: "2px" } }, icon("shield", "sm"),
        h("span", null, h("b", null, t("settings.mobile.passwordless_label")),
          t("settings.mobile.passwordless_detail"))));
    }
    tick();
    mobileState.timer = setInterval(tick, 1000);

    const codeEl = h("div", { class: "mobile-pair-code" }, data.code);
    const urlEl = h("div", { class: "mobile-pair-url" }, data.pairing_url);
    const httpQr = String(data.pairing_url || "").startsWith("http://");
    const copyCode = h("button", { class: "btn sm", type: "button" }, icon("copy", "sm"), t("settings.mobile.copy_code"));
    copyCode.onclick = async () => {
      const ok = await copyText(data.code);
      ctx.toast(t(ok ? "settings.mobile.code_copied" : "settings.clipboard_unavailable"), ok ? "ok" : "err");
    };
    const copyUrl = h("button", { class: "btn sm ghost", type: "button" }, icon("copy", "sm"), t("action.copy_link"));
    copyUrl.onclick = async () => {
      const ok = await copyText(data.pairing_url);
      ctx.toast(t(ok ? "settings.mobile.link_copied" : "settings.clipboard_unavailable"), ok ? "ok" : "err");
    };
    const openBtn = h("a", {
      class: "btn sm ghost", href: data.pairing_url, target: "_blank", rel: "noopener noreferrer",
    }, icon("external", "sm"), t("editor.open_link"));
    const revoke = h("button", { class: "btn sm danger", type: "button" }, icon("trash", "sm"), t("settings.mobile.revoke_now"));
    revoke.onclick = () => revokeMobilePair(data.pair.id);
    mobileQrHost.appendChild(h("div", { class: "mobile-qr-card" },
      qrHost,
      h("div", { class: "mobile-qr-details" },
        h("div", { class: "physics-name" }, t("settings.mobile.code_title")),
        h("div", { class: "physics-hint" }, t("settings.mobile.code_hint")),
        codeEl,
        h("div", { class: "mobile-actions" }, copyCode, copyUrl, openBtn, revoke),
        h("div", { class: "physics-name", style: { marginTop: "4px" } }, t("settings.mobile.connection_url")),
        urlEl,
        httpQr ? h("div", { class: "settings-note warn" }, icon("alert", "sm"),
          h("div", null, h("b", null, t("settings.mobile.plain_http_label")),
            t("settings.mobile.plain_http_detail"))) : null,
        h("div", { class: "settings-footnote", style: { marginTop: "2px" } }, icon("shield", "sm"),
          h("span", null, h("b", null, t("settings.mobile.scope_label")),
            t(data.pair.permission === "full" ? "settings.mobile.scope_full" : "settings.mobile.scope_read_only"))))));
  }

  generateQrBtn.addEventListener("click", async () => {
    const connection = mobileState.connection;
    if (!connection || mobileState.autoBusy) return;
    const body = pairingBody();
    if (connection.mode === "loopback") {
      const host = tunnelHostInput.value.trim();
      const port = Number(tunnelPortInput.value.trim() || connection.tunnel?.local_port || 0);
      if (!host || !(port > 0 && port < 65536)) {
        ctx.toast(t("settings.mobile.tunnel_required"), "err");
        tunnelHostInput.focus();
        return;
      }
      body.tunnel_host = host;
      body.tunnel_port = port;
    }
    await performPairing(body, { auto: false });
  });

  // Server facts, the pairing history and the app downloads are status, not
  // settings: they fold.  The QR controls stay visible.
  const mobilePwaActions = h("div", { class: "assistant-api-actions" },
    h("button", {
      class: "btn sm ghost", type: "button",
      onclick: async () => {
        const ok = await promptInstall();
        ctx.toast(t(ok ? "settings.mobile.install_prompt_shown" : "settings.mobile.install_use_menu"),
          ok ? "ok" : "err");
      },
    }, icon("smartphone", "sm"), t("settings.mobile.install_web_app")),
    h("button", {
      class: "btn sm ghost", type: "button",
      onclick: () => { window.open("./manifest.webmanifest", "_blank", "noopener"); },
    }, icon("file", "sm"), t("settings.mobile.open_manifest")));
  const mobilePwaRow = pwaStatusRow();
  const mobileFolds = {
    connection: foldSection({ id: "mobile-connection", title: t("settings.fold.mobile_connection"),
      summary: t("settings.mobile.checking"),
      body: [mobileFacts, mobileConnectionNote, mobileTunnelBox] }),
    pairs: foldSection({ id: "mobile-pairs", title: t("settings.mobile.active_pairs"), body: mobilePairsHost }),
    apps: foldSection({ id: "mobile-apps", title: t("settings.mobile.apps_title"), summary: mobilePwaRow, open: true,
      body: [h("p", { class: "settings-lead" }, ...tNodes("settings.mobile.apps_lead", {
        release: h("a", { href: RELEASE_PAGE, target: "_blank", rel: "noopener noreferrer" }, t("settings.mobile.apps_release")),
      })),
        androidAppsBox((apps) => {
          if (!apps?.native?.available) return;
          mobileFolds.apps.setSummary([mobilePwaRow, h("span", null, t("settings.fold.apps"))]);
        }),
        mobilePwaActions] }),
  };
  const mobileStepTunnel = h("div", { class: "mobile-pair-step hidden", "data-mobile-step": "tunnel" },
    h("div", { class: "mobile-step-head" },
      mobileStepTunnelNum,
      h("span", { class: "mobile-step-title" }, t("settings.mobile.step_tunnel_title")),
      mobileTunnelStatePill),
    h("div", { class: "mobile-step-body" }, mobileTunnelCallout));
  const mobileStepInstall = h("div", { class: "mobile-pair-step", "data-mobile-step": "install" },
    h("div", { class: "mobile-step-head" },
      mobileStepInstallNum,
      h("span", { class: "mobile-step-title" }, t("settings.mobile.step_install_title"))),
    h("div", { class: "mobile-step-body" },
      h("p", { class: "physics-hint", style: { margin: 0 } }, t("settings.mobile.step_install_desc")),
      mobileFolds.apps.el));
  const mobileStepQr = h("div", { class: "mobile-pair-step", "data-mobile-step": "qr" },
    h("div", { class: "mobile-step-head" },
      mobileStepQrNum,
      h("span", { class: "mobile-step-title" }, t("settings.mobile.step_qr_title"))),
    h("div", { class: "mobile-step-body" },
      h("p", { class: "physics-hint", style: { margin: 0 } }, t("settings.mobile.step_qr_desc")),
      mobileRelinkHost,
      mobileTunnelFields,
      h("div", { class: "settings-grid-3" },
        h("div", { class: "field" }, h("label", null, t("settings.mobile.permission")), permissionSelect),
        h("div", { class: "field" }, h("label", null, t("settings.mobile.session")), sessionSelect),
        h("div", { class: "field" }, h("label", null, t("settings.mobile.qr_valid_for")), expirySelect)),
      h("div", { class: "assistant-api-actions" }, generateQrBtn),
      mobileError,
      mobileQrHost));
  const mobileStepConfirm = h("div", { class: "mobile-pair-step hidden", "data-mobile-step": "confirm" },
    h("div", { class: "mobile-step-head" },
      mobileStepConfirmNum,
      h("span", { class: "mobile-step-title" }, t("settings.mobile.step_confirm_title")),
      mobilePendingBadge),
    h("div", { class: "mobile-step-body" }, mobilePendingHost));
  // A local server can let phones in through a Cloudflare Tunnel; a new
  // tunnel address makes the QR code below use it.  Only polls while the
  // Admin › Cloudflare tunnel tab is open so it never duplicates Mobile polling.
  const tunnelPanel = mobileTunnelPanel(ctx, {
    isActive: () => activeTab === tabOfSection("tunnel"),
    onUrlChange: () => {
      autoPairings.delete(ctx.S.project?.id || "");
      mobileState.created = null;
      mobileState.autoAttempted = false;
      clear(mobileQrHost);
      loadMobile();
    },
  });
  // On a paired phone the section offers the app downloads only: pairing
  // codes and the device list are managed from a computer.
  const pairedDevice = isPairedDevice();
  const mobilePanel = pairedDevice ? h("section", { class: "panel settings-panel mobile-panel" },
    h("div", { class: "panel-head" }, h("h3", null, t("settings.mobile.title"))),
    h("div", { class: "settings-note" }, icon("smartphone", "sm"), h("div", null, t("settings.mobile.paired_device"))),
    h("div", { class: "settings-fold-stack" }, mobileFolds.apps.el)) : h("section", { class: "panel settings-panel mobile-panel" },
    h("div", { class: "panel-head" },
      h("h3", null, t("settings.mobile.title")),
      h("div", { class: "panel-head-actions" }, mobileMode, refreshMobileBtn)),
    h("p", { class: "settings-lead" },
      t("settings.mobile.lead")),
    mobileAccountBox,
    h("div", { class: "mobile-pair-steps" },
      mobileStepTunnel,
      mobileStepInstall,
      mobileStepQr,
      mobileStepConfirm),
    h("div", { class: "settings-fold-stack" }, mobileFolds.pairs.el, mobileFolds.connection.el),
    h("div", { class: "settings-footnote" }, icon("shield", "sm"),
      h("span", null,
        h("b", null, t("settings.mobile.security_boundary_label")),
        t("settings.mobile.security_boundary"))));
  if (!pairedDevice) loadMobile();
  // Settings › Admin › Cloudflare tunnel (Full Mode): advanced named-tunnel
  // and cloudflared settings, set in the window of the computer ARK runs on.
  const tunnelElsewhere = h("div", { class: "settings-note", "data-tunnel-elsewhere": "" }, icon("info", "sm"),
    h("div", null, t("settings.tunnel.local_only")));
  const tunnelSection = h("section", { class: "panel settings-panel", "data-tunnel-section": "" },
    h("div", { class: "panel-head" },
      h("h3", null, t("settings.tunnel.title")),
      !pairedDevice ? h("button", {
        class: "ghost-btn sm", type: "button",
        onclick: () => selectTab("mobile"),
      }, icon("qr", "sm"), t("settings.tunnel.open_mobile_qr")) : null),
    tunnelElsewhere, tunnelPanel.el);
  function refreshTunnelSection() {
    if (!isOrgAdmin || pairedDevice) return;
    tunnelPanel.refresh().finally(() => {
      tunnelElsewhere.hidden = !tunnelPanel.el.classList.contains("hidden");
    });
  }

  // ------------------------------------------------------------ editor
  // How files open in the Editor (this browser): view first, reveal in Explorer.
  const editorPrefsPanel = h("section", { class: "panel settings-panel", "data-editor-prefs": "" },
    h("div", { class: "panel-head" }, h("h3", null, t("settings.editor.title")), syncedToAccount() ? null : localOnlyBadge()),
    h("div", { class: "settings-list" },
      h("label", { class: "settings-toggle-row" },
        h("input", { type: "checkbox", checked: viewFirstEnabled(), "data-view-first": "1",
          onchange: (event) => setViewFirst(event.target.checked) }),
        h("div", { class: "settings-toggle-copy" },
          h("span", { class: "settings-toggle-title" }, t("settings.editor.view_first")),
          h("span", { class: "settings-toggle-desc" }, t("settings.editor.view_first_hint")))),
      h("label", { class: "settings-toggle-row" },
        h("input", { type: "checkbox", checked: editorAutoReveal(), "data-auto-reveal": "1",
          onchange: (event) => setEditorAutoReveal(event.target.checked) }),
        h("div", { class: "settings-toggle-copy" },
          h("span", { class: "settings-toggle-title" }, t("editor.auto_reveal"))))));

  const shortcutPanel = h("section", { class: "panel settings-panel" },
    h("div", { class: "panel-head" },
      h("h3", null, t("settings.shortcuts")),
      // Shortcuts follow the account; without one they stay in this browser.
      h("span", { class: "row tight" }, syncedToAccount() ? null : localOnlyBadge(),
        h("button", {
          class: "ghost-btn sm", type: "button", "data-shortcuts-reset": "",
          onclick: () => { resetShortcuts(); ctx.refresh(); },
        }, icon("refresh", "sm"), t("settings.reset_shortcuts")))),
    shortcutList,
    h("div", { class: "shortcut-readonly" },
      h("div", { class: "shortcut-help-row" },
        h("span", null, t("settings.mind_keys")),
        h("button", {
          class: "shortcut-help", type: "button", title: t("settings.graph_help.title"),
          onclick: () => openModal({
            title: t("settings.graph_help.title"),
            body: h("div", { class: "graph-help-help-modal" },
              [["Space", t("settings.graph_help.edit_title")], ["Enter", t("settings.graph_help.sibling_below")],
                ["Shift+Enter", t("settings.graph_help.sibling_above")], ["Tab", t("settings.graph_help.child_node")],
                ["Delete", t("settings.graph_help.delete_selected")], [t("settings.graph_help.alt_drag"), t("settings.graph_help.create_link")],
                [t("settings.graph_help.arrow_keys"), t("settings.graph_help.move_selection")], ["?", t("settings.graph_help.this_help")]].map(([key, text]) =>
                h("div", { class: "graph-help-row" }, h("kbd", null, key), h("span", null, text)))),
            actions: [{ label: t("action.close") }],
          }),
        }, "?"))),
    h("div", { class: "settings-footnote" },
      icon("info", "sm"),
      h("span", null, t("settings.shortcuts_note"))));

  // ------------------------------------------------------- common tag shortcuts
  const tagInput = h("input", { class: "input", placeholder: "topic:validation" });
  const tagCaptureBtn = h("button", { class: "shortcut-capture", type: "button" }, t("settings.tag_shortcuts.record"));
  const tagAddBtn = h("button", { class: "primary-btn", type: "button", disabled: true },
    icon("plus", "sm"), t("settings.tag_shortcuts.add"));
  const tagList = h("div", { class: "tag-shortcut-list" });
  let tagSpec = "";
  let tagCaptureHandler = null;

  function stopTagCapture() {
    if (tagCaptureHandler) window.removeEventListener("keydown", tagCaptureHandler, true);
    tagCaptureHandler = null;
    tagCaptureBtn.classList.remove("listening");
    tagCaptureBtn.textContent = tagSpec ? formatShortcut(tagSpec) : t("settings.tag_shortcuts.record");
  }

  function renderTagShortcuts() {
    clear(tagList);
    const entries = Object.entries(getTagShortcuts());
    if (!entries.length) {
      tagList.appendChild(h("div", { class: "settings-note" },
        icon("info", "sm"), h("div", null, t("settings.tag_shortcuts.empty"))));
      return;
    }
    for (const [tag, spec] of entries) {
      tagList.appendChild(
        h("div", { class: "shortcut-row" },
          h("div", null,
            h("div", { class: "physics-name" }, tag),
            h("div", { class: "physics-hint" }, t("settings.tag_shortcuts.graph_nodes"))),
          h("div", { class: "row tight" },
            h("kbd", null, formatShortcut(spec)),
            h("button", {
              class: "ghost-btn sm", type: "button", title: t("settings.tag_shortcuts.remove"),
              onclick: () => { removeTagShortcut(tag); renderTagShortcuts(); },
            }, icon("trash", "sm"))))
      );
    }
  }

  tagInput.addEventListener("input", () => {
    tagAddBtn.disabled = !tagInput.value.trim() || !tagSpec;
  });
  tagCaptureBtn.addEventListener("click", () => {
    stopTagCapture();
    tagCaptureBtn.classList.add("listening");
    tagCaptureBtn.textContent = t("settings.press_keys");
    tagCaptureHandler = (event) => {
      event.preventDefault();
      event.stopPropagation();
      if (event.key === "Escape") { stopTagCapture(); return; }
      const spec = shortcutFromEvent(event);
      if (!spec) return;
      if (!shortcutIsUsable(spec)) {
        ctx.toast(t("settings.shortcut_reserved"), "err");
        return;
      }
      tagSpec = spec;
      stopTagCapture();
      tagAddBtn.disabled = !tagInput.value.trim();
    };
    window.addEventListener("keydown", tagCaptureHandler, true);
  });
  tagAddBtn.addEventListener("click", () => {
    const tag = tagInput.value.trim();
    if (!tag || !tagSpec) return;
    const duplicate = Object.entries(getTagShortcuts()).find(([other, spec]) => other !== tag && spec === tagSpec);
    if (duplicate) {
      ctx.toast(t("settings.tag_shortcuts.duplicate", { tag: duplicate[0] }), "err");
      return;
    }
    try {
      setTagShortcut(tag, tagSpec);
      tagInput.value = "";
      tagSpec = "";
      tagAddBtn.disabled = true;
      stopTagCapture();
      renderTagShortcuts();
      ctx.toast(t("settings.tag_shortcuts.saved", { tag }), "ok");
    } catch (err) {
      ctx.toast(err.message, "err");
    }
  });
  renderTagShortcuts();
  const tagShortcutPanel = h("section", { class: "panel settings-panel" },
    h("div", { class: "panel-head" },
      h("h3", null, t("settings.tag_shortcuts.title")),
      syncedToAccount() ? null : localOnlyBadge()),
    h("p", { class: "settings-lead" },
      t("settings.tag_shortcuts.lead")),
    h("div", { class: "tag-shortcut-bar" },
      h("div", { class: "field" }, h("label", null, t("settings.tag_shortcuts.tag")), tagInput),
      h("div", { class: "field" }, h("label", null, t("settings.tag_shortcuts.shortcut")), tagCaptureBtn),
      tagAddBtn),
    tagList);

  const shortcutGuideRow = (keys, text) => h("div", { class: "shortcut-guide-row" },
    h("kbd", null, keys), h("span", null, text));
  const shortcutGuideGroup = (title, rows) => h("section", { class: "shortcut-guide-group" },
    h("h4", null, title), rows);
  const shortcutGuidePanel = h("section", { class: "panel settings-panel" },
    h("div", { class: "panel-head" },
      h("h3", null, t("settings.guide.title"))),
    foldSection({ id: "shortcut-guide", title: t("settings.fold.reference"),
      summary: t("settings.fold.groups", { n: 7 }), body: h("div", { class: "shortcut-guide-grid" },
      shortcutGuideGroup(t("settings.guide.global"), [
        shortcutGuideRow(formatShortcut(getShortcut("palette")), t("settings.guide.open_palette")),
        shortcutGuideRow(formatShortcut(getShortcut("chat")), t("settings.guide.open_chat")),
        shortcutGuideRow(formatShortcut(getShortcut("newUnit")), t("settings.guide.create_unit")),
        shortcutGuideRow("Esc", t("settings.guide.close")),
      ]),
      shortcutGuideGroup(t("settings.guide.graph_navigation"), [
        shortcutGuideRow("R / E", t("settings.guide.read_edit")),
        shortcutGuideRow("←↑↓→", t("settings.guide.move_selection")),
        shortcutGuideRow("F", t("settings.guide.fit_graph")),
        shortcutGuideRow("?", t("settings.guide.graph_help")),
        shortcutGuideRow("Space / Enter", t("settings.guide.edit_or_sibling")),
      ]),
      shortcutGuideGroup(t("settings.guide.graph_editing"), [
        shortcutGuideRow("Shift+Enter / Tab", t("settings.guide.sibling_or_child")),
        shortcutGuideRow("Delete", t("settings.guide.delete_selected")),
        shortcutGuideRow(t("settings.graph_help.alt_drag"), t("settings.guide.create_link")),
        shortcutGuideRow(t("settings.guide.double_click_node"), t("settings.guide.edit_title_edit_mode")),
        shortcutGuideRow("Ctrl+C / Ctrl+V", t("settings.guide.copy_paste")),
        shortcutGuideRow("Ctrl+X", t("settings.guide.cut_subtree")),
        shortcutGuideRow("Ctrl+Shift+C", t("settings.guide.copy_subtree")),
        shortcutGuideRow("Ctrl+Z", t("settings.guide.undo")),
        shortcutGuideRow("Ctrl+Enter", t("settings.guide.insert_parent")),
        shortcutGuideRow("Shift+Enter", t("settings.guide.new_line")),
      ]),
      shortcutGuideGroup(t("settings.guide.mind"), [
        shortcutGuideRow("+ / -", t("settings.guide.expand_one")),
        shortcutGuideRow("* / /", t("settings.guide.expand_recursive")),
        shortcutGuideRow("Ctrl+A", t("settings.guide.select_all")),
        shortcutGuideRow("Ctrl+Shift+A", t("settings.guide.select_level")),
      ]),
      shortcutGuideGroup(t("settings.guide.mouse"), [
        shortcutGuideRow(t("settings.guide.left_drag"), t("settings.guide.box_select")),
        shortcutGuideRow(t("settings.guide.right_drag"), t("settings.guide.pan")),
        shortcutGuideRow(t("settings.guide.wheel"), t("settings.guide.zoom")),
        shortcutGuideRow(t("settings.guide.ctrl_wheel"), t("settings.guide.pan_vertical")),
        shortcutGuideRow(t("settings.guide.shift_wheel"), t("settings.guide.pan_horizontal")),
        shortcutGuideRow(t("settings.guide.right_click"), t("settings.guide.context_menu")),
      ]),
      shortcutGuideGroup(t("settings.guide.needs"), [
        shortcutGuideRow(formatShortcut(getShortcut("editorFoldAll")), t("settings.guide.needs_fold_all")),
        shortcutGuideRow(formatShortcut(getShortcut("editorUnfoldAll")), t("settings.guide.needs_unfold_all")),
        shortcutGuideRow(formatShortcut(getShortcut("editorFoldLevel1")).replace(/1$/, "1–7"), t("settings.guide.needs_fold_level")),
        shortcutGuideRow(`${formatShortcut(getShortcut("editorFold"))} / ${formatShortcut(getShortcut("editorUnfold"))}`, t("settings.guide.needs_fold_current")),
        shortcutGuideRow("← / →", t("settings.guide.needs_arrows")),
      ]),
      shortcutGuideGroup(t("settings.guide.text_editing"), [
        shortcutGuideRow("Enter", t("settings.guide.commit_title")),
        shortcutGuideRow("Esc", t("settings.guide.cancel_title")),
      ])) }).el);

  // ------------------------------------------------------------ preview
  const previewHost = h("div", { class: "graph-host settings-preview-host" });
  const previewPanel = h("section", { class: "panel settings-preview" },
    h("div", { class: "panel-head" },
      h("h3", null, t("settings.preview")),
      h("div", { class: "row tight" },
        h("button", {
          class: "btn sm ghost",
          onclick: () => { if (preview) { preview.reheat(); reloadPreviewData(); } },
        }, icon("refresh", "sm"), t("settings.relayout")))),
    h("div", { class: "settings-preview-note" }, t("settings.preview_hint")),
    previewHost);
  const infoPanel = h("section", { class: "panel settings-project" },
    h("div", { class: "panel-head" },
      h("h3", null, t("settings.project")),
      h("span", { class: "pill" }, t("settings.travels"))),
    h("div", { class: "settings-kv" },
      h("span", { class: "settings-kv-k" }, t("settings.project")),
      h("span", { class: "settings-kv-v" }, h("b", null, project.name || t("common.untitled"))),
      h("span", { class: "settings-kv-k" }, t("setupres.path_or_ref")),
      h("span", { class: "settings-kv-v mono", title: project.path || "" }, project.path || "—"),
      h("span", { class: "settings-kv-k" }, t("common.updated")),
      h("span", { class: "settings-kv-v" }, relativeTime(project.updated))),
    h("div", { class: "settings-footnote" }, icon("info", "sm"), h("span", null, t("settings.travels_hint"))));

  // ------------------------------------------------------------ assistant API
  let globalAssistant = null;
  const sourceNameFor = (src) => {
    if (src === "personal") return t("settings.source_personal");
    if (src === "project") return t("settings.source_project");
    if (src === "global") return t("settings.source_global");
    if (src === "default") return t("settings.source_default");
    return t("settings.source_none");
  };
  const effortDisplay = (val) => (["low", "medium", "high", "max"].includes(val) ? t(`settings.api.effort_${val}`) : (val || ""));
  const setSourceTag = (tagEl, { own, ownSource, inheritedSource }) => {
    if (own) {
      tagEl.textContent = sourceNameFor(ownSource);
      tagEl.className = "inherit-source-tag is-own";
    } else if (inheritedSource && inheritedSource !== "none") {
      tagEl.textContent = t("settings.inherit_badge", { source: sourceNameFor(inheritedSource) });
      tagEl.className = "inherit-source-tag";
    } else {
      tagEl.textContent = sourceNameFor("none");
      tagEl.className = "inherit-source-tag";
    }
  };

  const apiBaseInput = h("input", { class: "input", placeholder: "https://tokenhub.tencentmaas.com/v1" });
  const apiModelInput = h("input", { class: "input", placeholder: "deepseek-v4.1-flash-1017" });
  const apiKeyInput = h("input", {
    class: "input", type: "password", autocomplete: "new-password",
    placeholder: t("settings.api.key_placeholder"),
  });
  const apiEffortInheritOpt = h("option", { value: "" }, t("settings.inherit_placeholder"));
  const apiEffort = h("select", { class: "select is-inherited" },
    apiEffortInheritOpt,
    // i18n-ignore: API values; labels come from settings.api.effort_*
    ["low", "medium", "high", "max"].map((value) => h("option", { value }, t(`settings.api.effort_${value}`))));
  const apiBaseTag = h("span", { class: "inherit-source-tag" });
  const apiModelTag = h("span", { class: "inherit-source-tag" });
  const apiEffortTag = h("span", { class: "inherit-source-tag" });
  const apiKeyTag = h("span", { class: "inherit-source-tag" });
  const apiStatus = h("span", { class: "settings-status" });
  const apiMessage = h("div", { class: "settings-note" });
  const apiTest = h("button", { class: "ghost-btn" }, icon("check", "sm"), t("settings.api.test"));
  const apiClear = h("button", { class: "ghost-btn danger", hidden: true }, t("settings.api.clear_key"));
  let apiConfig = null;
  let apiPersonal = null;

  function assistantLayerInputs() {
    return {
      personal: apiPersonal,
      projectAssistant: effectiveSettings?.project_settings?.assistant || project.settings?.assistant || null,
      globalAssistant,
      effectiveAssistant: apiConfig || effectiveSettings?.assistant || null,
    };
  }

  function syncPersonalAssistantInherited({ updateValues = false } = {}) {
    const layers = assistantLayerInputs();
    const baseSt = personalAssistantFieldState("base_url", layers);
    const modelSt = personalAssistantFieldState("model", layers);
    const effortSt = personalAssistantFieldState("reasoning_effort", layers);
    const keySt = personalAssistantKeyState(layers);

    if (updateValues) {
      apiBaseInput.value = baseSt.ownValue;
      apiModelInput.value = modelSt.ownValue;
      apiEffort.value = effortSt.ownValue;
      apiKeyInput.value = "";
    }

    apiBaseInput.placeholder = t("settings.inherit_from_value", {
      source: sourceNameFor(baseSt.inheritedSource),
      value: baseSt.inheritedValue,
    });
    apiModelInput.placeholder = t("settings.inherit_from_value", {
      source: sourceNameFor(modelSt.inheritedSource),
      value: modelSt.inheritedValue,
    });
    apiEffortInheritOpt.textContent = t("settings.inherit_from_value", {
      source: sourceNameFor(effortSt.inheritedSource),
      value: effortDisplay(effortSt.inheritedValue),
    });
    apiEffort.classList.toggle("is-inherited", !apiEffort.value);

    if (keySt.ownHasKey) {
      apiKeyInput.placeholder = t("settings.api.key_personal_saved", { hint: keySt.ownHint || "••••" });
    } else if (keySt.inheritedHasKey) {
      apiKeyInput.placeholder = keySt.inheritedHint
        ? t("settings.api.key_inherited", { source: sourceNameFor(keySt.inheritedSource), hint: keySt.inheritedHint })
        : t("settings.api.key_inherited_no_hint", { source: sourceNameFor(keySt.inheritedSource) });
    } else {
      apiKeyInput.placeholder = t("settings.api.paste_key");
    }
    apiClear.hidden = !keySt.ownHasKey;

    setSourceTag(apiBaseTag, { own: Boolean(apiBaseInput.value.trim()), ownSource: "personal", inheritedSource: baseSt.inheritedSource });
    setSourceTag(apiModelTag, { own: Boolean(apiModelInput.value.trim()), ownSource: "personal", inheritedSource: modelSt.inheritedSource });
    setSourceTag(apiEffortTag, { own: Boolean(apiEffort.value), ownSource: "personal", inheritedSource: effortSt.inheritedSource });
    setSourceTag(apiKeyTag, {
      own: keySt.ownHasKey || Boolean(apiKeyInput.value.trim()),
      ownSource: "personal",
      inheritedSource: keySt.inheritedHasKey ? keySt.inheritedSource : "none",
    });
  }

  for (const el of [apiBaseInput, apiModelInput, apiKeyInput]) {
    el.addEventListener("input", () => syncPersonalAssistantInherited({ updateValues: false }));
  }
  apiEffort.addEventListener("change", () => syncPersonalAssistantInherited({ updateValues: false }));

  function renderApiStatus() {
    clear(apiStatus);
    const source = apiConfig?.sources?.api_key || apiConfig?.source || "none";
    apiStatus.append(h("span", { class: `pill ${apiConfig?.configured ? "ok" : "warn"}` },
      h("i", { class: `status-dot ${apiConfig?.configured ? "" : "idle"}`.trim() }),
      t(apiConfig?.configured ? "settings.api.key_configured" : "settings.api.no_key")));
    apiStatus.append(h("span", { class: "pill" },
      `${t("settings.inherited")}: ${t("settings.source_" +
        (["personal", "project", "global"].includes(source) ? source : "none"))}`));
    clear(apiMessage);
    // The saved key hint already shows in the key field's placeholder.
    if (apiConfig?.personal_config_required) {
      apiMessage.append(icon("alert", "sm"), h("div", null,
        h("b", null, t("common.sentence_lead", { text: t("settings.personal_config_required") })),
        t("settings.personal_config_required_hint")));
    }
  }

  async function loadAssistantConfig({ preserveDirty = false } = {}) {
    try {
      const data = await api.assistantConfig();
      apiConfig = data.config;
      apiPersonal = data.personal || null;
      const keepDraft = preserveDirty && Boolean(saveSources.get("assistant")?.dirty);
      syncPersonalAssistantInherited({ updateValues: !keepDraft });
      renderApiStatus();
      if (apiConfig && !apiConfig.configured && apiKeyInput.isConnected) {
        const wanted = (() => { try { return localStorage.getItem("ark.settingsTab") || ""; } catch { return ""; } })();
        if (wanted === "assistant") setTimeout(() => { if (apiKeyInput.isConnected) apiKeyInput.focus(); }, 60);
      }
    } catch (err) {
      apiConfig = { configured: false, path: "", has_key: false };
      apiPersonal = null;
      syncPersonalAssistantInherited({ updateValues: !preserveDirty });
      renderApiStatus();
      apiStatus.append(h("span", { class: "pill warn" }, err.message));
    }
  }

  async function saveAssistantConfig() {
    apiTest.disabled = true;
    try {
      const body = {
        base_url: apiBaseInput.value.trim(),
        model: apiModelInput.value.trim(),
        reasoning_effort: apiEffort.value,
      };
      if (apiKeyInput.value.trim()) body.api_key = apiKeyInput.value.trim();
      const data = await api.saveAssistantConfig(body);
      apiConfig = data.config;
      apiPersonal = data.personal || null;
      syncPersonalAssistantInherited({ updateValues: true });
      renderApiStatus();
      if (typeof window !== "undefined") window.dispatchEvent(new CustomEvent("ark:assistant-config-saved"));
      ctx.toast(t("settings.api.saved"), "ok");
      return true;
    } catch (err) {
      ctx.toast(err.message, "err");
      return false;
    } finally {
      apiTest.disabled = false;
    }
  }

  apiTest.addEventListener("click", async () => {
    if (saveSources.get("assistant")?.dirty) {
      if (!(await saveAssistantConfig())) return;
      setDirty("assistant", false);
    }
    apiTest.disabled = true;
    try {
      const data = await api.testAssistantConfig();
      ctx.toast(`API OK · ${data.model} · ${data.latency_ms} ms`, "ok"); // i18n-ignore: status line
    } catch (err) {
      ctx.toast(t("settings.api.test_failed", { error: err.message }), "err");
    } finally {
      apiTest.disabled = false;
    }
  });
  apiClear.addEventListener("click", async () => {
    if (!window.confirm(t("settings.api.confirm_clear"))) return;
    try {
      const data = await api.saveAssistantConfig({ clear_key: true });
      apiConfig = data.config;
      apiPersonal = data.personal || null;
      syncPersonalAssistantInherited({ updateValues: true });
      renderApiStatus();
      if (typeof window !== "undefined") window.dispatchEvent(new CustomEvent("ark:assistant-config-saved"));
      ctx.toast(t("settings.api.key_cleared"), "ok");
    } catch (err) { ctx.toast(err.message, "err"); }
  });

  const labeledField = (labelText, tagEl, controlEl, full = false) => h("div", { class: `field${full ? " full" : ""}` },
    h("div", { class: "field-label-row" }, h("label", null, labelText), tagEl),
    controlEl);

  const API_PROVIDER_PRESETS = [
    { label: "OpenAI", baseUrl: "https://api.openai.com/v1", model: "gpt-4o" },
    { label: "DeepSeek", baseUrl: "https://api.deepseek.com/v1", model: "deepseek-chat" },
    { label: "OpenRouter", baseUrl: "https://openrouter.ai/api/v1", model: "openai/gpt-4o-mini" },
    { label: "Qwen / DashScope", baseUrl: "https://dashscope.aliyuncs.com/compatible-mode/v1", model: "qwen-plus" },
    { label: "Ollama", baseUrl: "http://127.0.0.1:11434/v1", model: "qwen2.5:14b", defaultKey: "ollama" },
  ];
  const applyApiPreset = (preset) => {
    apiBaseInput.value = preset.baseUrl;
    apiModelInput.value = preset.model;
    apiBaseInput.dispatchEvent(new Event("input", { bubbles: true }));
    apiModelInput.dispatchEvent(new Event("input", { bubbles: true }));
    if (preset.defaultKey && !apiKeyInput.value.trim()) {
      apiKeyInput.value = preset.defaultKey;
      apiKeyInput.dispatchEvent(new Event("input", { bubbles: true }));
    }
    apiKeyInput.focus();
  };
  const apiPresetsRow = h("div", { class: "assistant-api-presets" },
    h("span", { class: "assistant-api-presets-label" }, t("settings.api.presets_label")),
    ...API_PROVIDER_PRESETS.map((preset) => h("button", {
      class: "btn sm ghost assistant-api-preset-chip", type: "button",
      title: `${preset.baseUrl} · ${preset.model}`,
      onclick: () => applyApiPreset(preset),
    }, preset.label)));

  const assistantPanel = h("section", { class: "panel settings-panel" },
    h("div", { class: "panel-head" },
      h("h3", null, t("settings.personal_assistant")),
      h("div", { class: "panel-head-actions" }, apiStatus)),
    h("p", { class: "settings-lead" }, t("settings.api.generic_hint")),
    apiPresetsRow,
    h("div", { class: "assistant-api-grid", "data-assistant-form": "" },
      labeledField(t("settings.api.base_url"), apiBaseTag, apiBaseInput, true),
      labeledField(t("tasks.models.label"), apiModelTag, apiModelInput),
      labeledField(t("settings.api.effort"), apiEffortTag, apiEffort),
      labeledField(t("settings.api.key"), apiKeyTag, apiKeyInput, true)),
    h("div", { class: "assistant-api-actions" }, apiTest, apiClear),
    apiMessage);
  registerSave("assistant", { section: "assistant", label: t("settings.personal_assistant"),
    save: saveAssistantConfig, discard: () => { loadAssistantConfig(); },
    root: assistantPanel.querySelector("[data-assistant-form]") });
  loadAssistantConfig();

  const skillsPanel = renderSkillsPanel(ctx);

  // ------------------------------------------------------------ GPU servers
  const gpuState = { status: null, servers: [], defaultScope: "all", registration: null, probe: null, queue: null, jobs: [] };
  const gpuPill = (text, kind = "") => h("span", { class: `pill ${kind}`.trim() }, text);
  const gpuStatus = h("span", { class: "settings-status" });
  const gpuFacts = h("div", { class: "stack" },
    h("div", { class: "muted small" }, t("settings.gpu.loading")));
  const gpuHint = h("div", { class: "settings-footnote" });
  const gpuServerList = h("div", { class: "gpu-list", "data-gpu-server-list": "" });
  const gpuAddBtn = h("button", { class: "primary-btn sm", type: "button", "data-gpu-add-server": "" },
    icon("plus", "sm"), t("settings.gpu.add_server"));
  const gpuServerToolbar = h("div", { class: "gpu-server-toolbar" },
    h("p", { class: "physics-hint" }, t("settings.gpu.manage_lead")),
    gpuAddBtn);
  const gpuQueueStatus = h("span", { class: "settings-status" });
  const gpuQueueHost = h("div", { class: "stack" });
  const gpuQueueRefresh = h("button", { class: "ghost-btn sm", type: "button" },
    icon("refresh", "sm"), t("settings.gpu.refresh_queue"));
  const gpuProbeMsg = h("span", { class: "settings-status" });
  const gpuProbeLabel = h("span", null, t("settings.gpu.probe"));
  const gpuProbeBtn = h("button", { class: "primary-btn sm", type: "button", disabled: true },
    icon("cpu", "sm"), gpuProbeLabel);
  const gpuProbeResults = h("div", { class: "gpu-results" },
    h("div", { class: "settings-note" }, icon("info", "sm"),
      h("div", null, t("settings.gpu.no_probe"))));

  const gpuServerSelect = h("select", { class: "select", "aria-label": t("settings.gpu.server") });
  const gpuIndices = h("input", { class: "input", placeholder: t("settings.gpu.indices_placeholder") });
  const gpuJob = h("input", { class: "input", value: "ark-job" });
  const gpuTimeout = h("input", { class: "input", type: "number", min: "1", max: "1440", value: "60" });
  const gpuWorkDir = h("input", { class: "input", placeholder: t("settings.gpu.workdir_placeholder") });
  const gpuCommand = h("textarea", {
    class: "input", rows: "3", placeholder: "python train.py --cfg config.yaml", // i18n-ignore: command sample
    style: { fontFamily: "var(--font-mono)", fontSize: "var(--fs-xs)" },
  });
  const gpuDispatchOut = h("pre", { class: "code-box" }, t("settings.gpu.no_request"));
  const gpuDispatchNote = h("div", { class: "settings-note" }, icon("shield", "sm"),
    h("div", null,
      h("b", null, t("settings.gpu.dry_run_label")),
      t("settings.gpu.dry_run_detail")));
  const gpuDispatchLabel = h("span", null, t("settings.gpu.prepare"));
  const gpuDispatchBtn = h("button", { class: "primary-btn", type: "button", disabled: true },
    icon("file", "sm"), gpuDispatchLabel);
  const gpuCopyBtn = h("button", { class: "ghost-btn", type: "button", disabled: true },
    icon("copy", "sm"), t("settings.gpu.copy_request"));

  function renderGpuStatus() {
    const status = gpuState.status;
    clear(gpuStatus);
    if (!status) {
      gpuStatus.append(gpuPill(t("settings.gpu.unavailable"), "bad"));
      clear(gpuFacts);
      gpuFacts.appendChild(h("div", { class: "settings-note warn" }, icon("alert", "sm"),
        h("div", null, t("settings.gpu.status_unavailable"))));
      return;
    }
    const stateLabel = t(!status.available ? "settings.gpu.adapter_missing"
      : status.enabled ? "settings.gpu.enabled" : "settings.gpu.disabled_default");
    gpuStatus.append(gpuPill(stateLabel,
      !status.available ? "bad" : status.enabled ? "ok" : "warn"));

    const lines = [];
    lines.push(status.vendor
      ? t("settings.gpu.fact_adapter", { name: status.vendor.name, version: status.vendor.version, path: status.vendor.path })
      : t("settings.gpu.fact_adapter_missing"));
    // Only the server admin (or local mode) gets the config path (T-0018).
    lines.push(status.config_path
      ? t(status.config_present ? "settings.gpu.fact_config_present" : "settings.gpu.fact_config_missing", { path: status.config_path })
      : t(status.config_present ? "settings.gpu.fact_config_admin" : "settings.gpu.fact_config_admin_missing"));
    if (status.config_error) lines.push(t("settings.gpu.config_error", { error: gpuText(status.config_error) }));
    lines.push(status.ssh.available ? t("settings.gpu.fact_ssh", { binary: status.ssh.binary }) : t("settings.gpu.fact_ssh_missing", { hint: gpuText(status.ssh.hint) }));
    lines.push(t("settings.gpu.fact_servers", { n: status.server_count }));
    lines.push(t(status.asyncssh.available ? "settings.gpu.fact_asyncssh" : "settings.gpu.fact_asyncssh_missing"));
    renderKvLines(gpuFacts, lines);
    gpuFolds.adapter.setSummary(`${stateLabel} · ${t("settings.gpu.fact_servers", { n: status.server_count })}`);

    clear(gpuHint);
    if (!status.enabled) {
      gpuHint.className = "settings-note warn";
      gpuHint.append(icon("info", "sm"), h("div", null,
        h("b", null, t("settings.gpu.disabled_label")),
        ...tNodes("settings.gpu.disabled_hint", {
          flag: h("code", null, "enabled: true"),
          env: h("code", null, "ARK_GPU_PROBE=1"),
        })));
    } else {
      gpuHint.className = "settings-footnote";
      gpuHint.append(icon("shield", "sm"), h("span", null,
        h("b", null, t("settings.gpu.readonly_label")),
        t("settings.gpu.readonly_detail")));
    }
    gpuProbeBtn.disabled = !status.enabled || !status.ssh.available;
    gpuProbeBtn.title = !status.ssh.available ? gpuText(status.ssh.hint)
      : t(!status.enabled ? "settings.gpu.enable_first" : "settings.gpu.probe_title");
    gpuDispatchBtn.disabled = !status.enabled;
  }

  function gpuScopeBadge(server) {
    const eff = server.effective_scope || (Array.isArray(server.projects) && server.projects.length ? "projects" : (server.scope || gpuState.defaultScope || "all"));
    if (eff === "projects") {
      return gpuPill(t("settings.gpu.scope_projects", { n: (server.projects || []).length }), "warn");
    }
    if (eff === "project") {
      return gpuPill(t("settings.gpu.scope_project"));
    }
    return gpuPill(t("settings.gpu.scope_all"), "ok");
  }

  function openGpuServerModal(existing = null) {
    const isEdit = Boolean(existing?.name);
    const initBackend = existing?.backend || "ssh_gpu";
    const initScope = existing?.effective_scope
      || (Array.isArray(existing?.projects) && existing.projects.length ? "projects" : (existing?.scope || gpuState.defaultScope || "all"));
    const bc = existing?.backend_config || {};

    const nameIn = h("input", { class: "input", value: existing?.name || "", placeholder: t("settings.gpu.field_name_placeholder"), "data-gpu-field": "name" });
    const backendSel = h("select", { class: "select", "data-gpu-field": "backend" },
      h("option", { value: "ssh_gpu" }, t("settings.gpu.backend_ssh_gpu")),
      h("option", { value: "ssh_exec" }, t("settings.gpu.backend_ssh_exec")),
      h("option", { value: "slurm" }, t("settings.gpu.backend_slurm")),
      h("option", { value: "local_exec" }, t("settings.gpu.backend_local_exec")),
      h("option", { value: "external_script" }, t("settings.gpu.backend_external_script")));
    backendSel.value = initBackend;

    const scopeSel = h("select", { class: "select", "data-gpu-field": "scope" },
      h("option", { value: "all" }, t("settings.gpu.scope_opt_all")),
      h("option", { value: "projects" }, t("settings.gpu.scope_opt_projects")),
      h("option", { value: "project" }, t("settings.gpu.scope_opt_project")));
    scopeSel.value = initScope;

    const projectsIn = h("input", {
      class: "input",
      value: Array.isArray(existing?.projects) ? existing.projects.join(", ") : (ctx.S.project?.id || ""),
      placeholder: ctx.S.project?.id || "prj_...", // i18n-ignore: project id sample
      "data-gpu-field": "projects",
    });
    const projectsField = h("div", { class: "field full" },
      h("label", null, t("settings.gpu.field_projects")),
      projectsIn,
      ctx.S.project?.id ? h("div", { class: "physics-hint" }, t("settings.gpu.field_projects_hint", { id: ctx.S.project.id })) : null);

    const hostIn = h("input", { class: "input", value: existing?.host && existing.host !== "localhost" ? existing.host : "", placeholder: "10.0.0.10", "data-gpu-field": "host" });
    const portIn = h("input", { class: "input", type: "number", min: "1", max: "65535", value: existing?.port ? String(existing.port) : "", placeholder: String(gpuState.status?.defaults?.port || 22), "data-gpu-field": "port" });
    const userIn = h("input", { class: "input", value: existing?.user || "", placeholder: gpuState.status?.defaults?.user || "", "data-gpu-field": "user" });
    const hostField = h("div", { class: "field" }, h("label", null, t("settings.gpu.field_host")), hostIn);
    const portField = h("div", { class: "field" }, h("label", null, t("settings.gpu.field_port")), portIn);
    const userField = h("div", { class: "field" }, h("label", null, t("settings.gpu.field_user")), userIn);

    const scriptIn = h("input", { class: "input", value: bc.script || "", placeholder: t("settings.gpu.field_script_placeholder"), "data-gpu-field": "script" });
    const scriptTimeoutIn = h("input", { class: "input", type: "number", min: "1", max: "300", value: bc.timeout_seconds ? String(bc.timeout_seconds) : "30", "data-gpu-field": "script_timeout" });
    const injectEnvIn = h("input", { type: "checkbox", checked: bc.inject_ark_env !== false, "data-gpu-field": "inject_ark_env" });
    injectEnvIn.checked = bc.inject_ark_env !== false;
    const scriptField = h("div", { class: "field full" }, h("label", null, t("settings.gpu.field_script")), scriptIn);
    const scriptTimeoutField = h("div", { class: "field" }, h("label", null, t("settings.gpu.field_script_timeout")), scriptTimeoutIn);
    const injectEnvField = h("div", { class: "field full" },
      h("label", { class: "gpu-form-check" }, injectEnvIn, h("span", null, t("settings.gpu.field_inject_env"))));

    const slurmPartIn = h("input", { class: "input", value: bc.partition || "", placeholder: "gpu" }); // i18n-ignore: slurm partition sample
    const slurmAcctIn = h("input", { class: "input", value: bc.account || "" });
    const slurmQosIn = h("input", { class: "input", value: bc.qos || "" });
    const slurmLocalIn = h("input", { type: "checkbox", checked: Boolean(bc.local) });
    slurmLocalIn.checked = Boolean(bc.local);
    const slurmPartField = h("div", { class: "field" }, h("label", null, t("settings.gpu.field_slurm_partition")), slurmPartIn);
    const slurmAcctField = h("div", { class: "field" }, h("label", null, t("settings.gpu.field_slurm_account")), slurmAcctIn);
    const slurmQosField = h("div", { class: "field" }, h("label", null, t("settings.gpu.field_slurm_qos")), slurmQosIn);
    const slurmLocalField = h("div", { class: "field full" },
      h("label", { class: "gpu-form-check" }, slurmLocalIn, h("span", null, t("settings.gpu.field_slurm_local"))));

    const tagsIn = h("input", { class: "input", value: (existing?.tags || []).join(", "), placeholder: t("settings.gpu.field_tags_placeholder"), "data-gpu-field": "tags" });
    const noteIn = h("input", { class: "input", value: existing?.note || "", "data-gpu-field": "note" });
    const enabledIn = h("input", { type: "checkbox", checked: existing ? existing.enabled !== false : true, "data-gpu-field": "enabled" });
    enabledIn.checked = existing ? existing.enabled !== false : true;

    const errBox = h("div", { class: "settings-note warn", hidden: true });
    const syncVisibility = () => {
      const bk = backendSel.value;
      const isExt = bk === "external_script";
      const isLocal = bk === "local_exec";
      const isSlurm = bk === "slurm";
      const needsSSH = bk === "ssh_gpu" || bk === "ssh_exec" || (isSlurm && !slurmLocalIn.checked);
      hostField.hidden = !needsSSH;
      portField.hidden = !needsSSH;
      userField.hidden = !needsSSH;
      scriptField.hidden = !isExt;
      scriptTimeoutField.hidden = !isExt;
      injectEnvField.hidden = !isExt;
      slurmPartField.hidden = !isSlurm;
      slurmAcctField.hidden = !isSlurm;
      slurmQosField.hidden = !isSlurm;
      slurmLocalField.hidden = !isSlurm;
      projectsField.hidden = scopeSel.value !== "projects";
    };
    backendSel.addEventListener("change", syncVisibility);
    scopeSel.addEventListener("change", syncVisibility);
    slurmLocalIn.addEventListener("change", syncVisibility);
    syncVisibility();

    const saveBtn = h("button", { class: "primary-btn", type: "button", "data-gpu-save": "" },
      icon("check", "sm"), t("settings.gpu.save_server"));
    const cancelBtn = h("button", { class: "ghost-btn", type: "button" }, t("action.cancel"));
    const modal = openModal({
      title: t(isEdit ? "settings.gpu.edit_server" : "settings.gpu.add_server"),
      wide: true,
      body: h("div", { class: "stack" },
        h("div", { class: "assistant-api-grid" },
          h("div", { class: "field" }, h("label", null, t("settings.gpu.field_name")), nameIn),
          h("div", { class: "field" }, h("label", null, t("settings.gpu.field_backend")), backendSel),
          h("div", { class: "field full" }, h("label", null, t("settings.gpu.field_scope")), scopeSel),
          projectsField,
          hostField, portField, userField,
          scriptField, scriptTimeoutField, injectEnvField,
          slurmPartField, slurmAcctField, slurmQosField, slurmLocalField,
          h("div", { class: "field" }, h("label", null, t("settings.gpu.field_tags")), tagsIn),
          h("div", { class: "field" }, h("label", null, t("settings.gpu.field_note")), noteIn),
          h("div", { class: "field full" },
            h("label", { class: "gpu-form-check" }, enabledIn, h("span", null, t("settings.gpu.field_enabled"))))),
        errBox,
        h("div", { class: "assistant-api-actions" }, saveBtn, cancelBtn)),
    });
    cancelBtn.addEventListener("click", () => modal.close(false));
    saveBtn.addEventListener("click", async () => {
      errBox.hidden = true;
      const name = nameIn.value.trim();
      const bk = backendSel.value;
      const needsSSH = bk === "ssh_gpu" || bk === "ssh_exec" || (bk === "slurm" && !slurmLocalIn.checked);
      if (!name) {
        errBox.hidden = false;
        errBox.textContent = t("settings.gpu.name_required");
        return;
      }
      if (bk === "external_script" && !scriptIn.value.trim().startsWith("/")) {
        errBox.hidden = false;
        errBox.textContent = t("settings.gpu.script_required");
        return;
      }
      if (needsSSH && !hostIn.value.trim()) {
        errBox.hidden = false;
        errBox.textContent = t("settings.gpu.host_required");
        return;
      }
      const payload = {
        name,
        backend: bk,
        scope: scopeSel.value,
        tags: tagsIn.value.split(",").map((s) => s.trim()).filter(Boolean),
        note: noteIn.value.trim(),
        enabled: enabledIn.checked,
      };
      if (isEdit && existing.name !== name) payload.original_name = existing.name;
      if (scopeSel.value === "projects") {
        payload.projects = projectsIn.value.split(",").map((s) => s.trim()).filter(Boolean);
      }
      if (needsSSH) {
        payload.host = hostIn.value.trim();
        if (portIn.value.trim()) payload.port = Number(portIn.value.trim());
        payload.user = userIn.value.trim();
      }
      if (bk === "external_script") {
        const cfg = { script: scriptIn.value.trim(), inject_ark_env: injectEnvIn.checked };
        if (scriptTimeoutIn.value.trim()) cfg.timeout_seconds = Number(scriptTimeoutIn.value.trim());
        payload.backend_config = cfg;
      } else if (bk === "slurm") {
        const cfg = {};
        if (slurmPartIn.value.trim()) cfg.partition = slurmPartIn.value.trim();
        if (slurmAcctIn.value.trim()) cfg.account = slurmAcctIn.value.trim();
        if (slurmQosIn.value.trim()) cfg.qos = slurmQosIn.value.trim();
        if (slurmLocalIn.checked) cfg.local = true;
        payload.backend_config = Object.keys(cfg).length ? cfg : null;
      }
      saveBtn.disabled = true;
      try {
        await api.gpuServerUpsert(payload);
        ctx.toast(t("settings.gpu.saved_toast", { name }), "ok");
        modal.close(true);
        await loadGpu();
      } catch (err) {
        errBox.hidden = false;
        errBox.textContent = err.message;
      } finally {
        saveBtn.disabled = false;
      }
    });
  }
  gpuAddBtn.addEventListener("click", () => openGpuServerModal(null));

  function renderGpuServers() {
    clear(gpuServerList);
    clear(gpuServerSelect);
    const servers = gpuState.servers || [];
    gpuFolds.servers.setSummary(gpuState.status?.enabled || servers.length
      ? t("settings.fold.count", { n: servers.length }) : t("settings.gpu.disabled_default"));
    if (!gpuState.status?.enabled && !servers.length) {
      gpuServerList.append(h("div", { class: "settings-note" }, icon("info", "sm"),
        h("div", null, gpuState.status?.config_error
          ? t("settings.gpu.config_error", { error: gpuText(gpuState.status.config_error) })
          : t("settings.gpu.enable_to_list"))));
      return;
    }
    if (!servers.length) {
      gpuServerList.append(gpuRegistrationNote(gpuState.registration, () => openSetupResources(ctx))
        || h("div", { class: "settings-note" }, icon("info", "sm"), h("div", null, t("settings.gpu.no_servers"))));
      return;
    }
    for (const server of servers) {
      if (server.enabled !== false) {
        gpuServerSelect.append(h("option", { value: server.name }, server.name));
      }
      const bk = server.backend || "ssh_gpu";
      const targetText = bk === "external_script"
        ? (server.backend_config?.script || "external_script")
        : (server.host ? `${server.user ? server.user + "@" : ""}${server.host}:${server.port}` : bk);
      const toggleBtn = isOrgAdmin ? h("button", {
        class: "ghost-btn sm",
        type: "button",
        "data-gpu-toggle": server.name,
        onclick: async () => {
          toggleBtn.disabled = true;
          try {
            const nextEnabled = server.enabled === false;
            await api.gpuServerToggle({ name: server.name, enabled: nextEnabled });
            ctx.toast(t(nextEnabled ? "settings.gpu.toggled_on" : "settings.gpu.toggled_off", { name: server.name }), "ok");
            await loadGpu();
          } catch (err) {
            ctx.toast(err.message, "err");
          } finally {
            toggleBtn.disabled = false;
          }
        },
      }, t(server.enabled === false ? "settings.gpu.enable_btn" : "settings.gpu.disable_btn")) : null;
      const editBtn = isOrgAdmin ? h("button", {
        class: "ghost-btn sm",
        type: "button",
        "data-gpu-edit": server.name,
        onclick: () => openGpuServerModal(server),
      }, icon("edit", "sm"), t("settings.gpu.edit_btn")) : null;
      gpuServerList.append(h("div", { class: `gpu-row ${server.enabled === false ? "is-disabled" : ""}`.trim(), "data-gpu-server": server.name },
        h("div", null,
          h("div", { class: "gpu-server-head" },
            h("div", { class: "gpu-server-name" }, server.name),
            gpuPill(bk),
            gpuScopeBadge(server)),
          server.note ? h("div", { class: "physics-hint" }, server.note) : null),
        h("div", { class: "gpu-server-host" }, targetText),
        h("div", { class: "gpu-server-actions" },
          ...(server.tags || []).map((tag) => gpuPill(tag)),
          server.enabled !== false ? gpuPill(t("settings.gpu.pill_enabled"), "ok") : gpuPill(t("settings.gpu.pill_disabled"), "warn"),
          editBtn,
          toggleBtn)));
    }
  }

  function renderGpuProbe(data) {
    clear(gpuProbeResults);
    gpuFolds.probe.setSummary(t("settings.gpu.reachable_count", { ok: data.summary?.ok ?? 0, n: data.summary?.probed ?? 0 }));
    gpuFolds.probe.el.open = true;
    if (data.skipped?.length) {
      gpuProbeResults.append(h("div", { class: "settings-note" }, icon("info", "sm"),
        h("div", null, t("settings.gpu.skipped", { servers: data.skipped.join(", ") }))));
    }
    for (const result of data.servers || []) {
      const block = h("div", { class: "gpu-result" },
        h("div", { class: "gpu-result-head" },
          h("b", null, result.server),
          result.host ? h("span", { class: "gpu-server-host" }, `${result.host}:${result.port}`) : null,
          result.ok ? gpuPill(t("settings.gpu.reachable"), "ok")
            : gpuPill(gpuKind(result.error?.kind) || t("settings.gpu.failed"), "bad"),
          h("span", { class: "settings-status" }, `${result.duration_ms} ms`)));
      if (!result.ok) {
        block.append(h("div", { class: "gpu-error" },
          `${gpuKind(result.error?.kind) || t("settings.gpu.error")}: ${gpuText(result.error?.message) || t("settings.gpu.probe_failed")}`));
      } else if (!result.gpus?.length) {
        block.append(h("div", { class: "gpu-error" }, t("settings.gpu.no_rows")));
      } else {
        for (const gpu of result.gpus) {
          block.append(h("div", { class: "gpu-gpu-row" },
            h("span", { class: "gpu-idx" }, `#${gpu.index}`),
            h("span", { class: "gpu-name", title: gpu.name }, gpu.name),
            h("span", null, gpu.free_memory_mb == null
              ? t("settings.gpu.free_none") : t("settings.gpu.free_mb", { n: Math.round(gpu.free_memory_mb) })),
            h("span", null, gpu.utilization_pct == null
              ? t("settings.gpu.util_none") : t("settings.gpu.util_pct", { n: gpu.utilization_pct })),
            h("span", { class: "gpu-score" }, gpu.memory_total_mb
              ? t("settings.gpu.mem_pct", { n: Math.round(100 * (gpu.memory_used_mb || 0) / gpu.memory_total_mb) }) : t("settings.gpu.mem_none"))));
        }
      }
      if (result.warnings?.length) {
        block.append(h("div", { class: "gpu-warn" }, result.warnings.join(" · ")));
      }
      gpuProbeResults.append(block);
    }
    if (data.ranked?.length) {
      gpuProbeResults.append(h("div", { class: "gpu-ranked" },
        h("div", { class: "physics-name" }, t("settings.gpu.ranked_title")),
        ...data.ranked.map((item) => h("div", { class: "gpu-ranked-row" },
          h("span", { class: "gpu-score" }, `#${item.rank ?? "—"}`),
          h("span", null, `${item.server}[${item.gpu_index}]`),
          h("span", { class: "gpu-name" }, item.gpu_name),
          h("span", null,
            `${t("settings.gpu.free_mb", { n: Math.round(item.free_memory_mb) })} · ${t("settings.gpu.util_pct", { n: item.utilization_pct ?? "—" })}`)))));
    }
  }

  function renderGpuProbeError(message) {
    clear(gpuProbeResults);
    gpuFolds.probe.setSummary(t("settings.gpu.failed"));
    gpuFolds.probe.el.open = true;
    gpuProbeResults.append(h("div", { class: "settings-note" }, icon("alert", "sm"),
      h("div", null, message)));
  }

  function renderGpuQueue() {
    clear(gpuQueueHost);
    const jobs = gpuState.jobs || [];
    const activeJobs = jobs.filter((job) => ["queued", "starting", "running"].includes(job.status)).length; // i18n-ignore: API status values
    gpuFolds.queue.setSummary([gpuQueueStatus,
      gpuState.queue?.enabled ? h("span", null, t("settings.fold.jobs", { n: jobs.length, active: activeJobs })) : null]);
    if (!gpuState.queue?.enabled) {
      gpuQueueHost.append(h("div", { class: "settings-note" }, icon("info", "sm"),
        h("div", null, t("settings.gpu.queue_disabled"))));
      return;
    }
    if (!jobs.length) {
      gpuQueueHost.append(h("div", { class: "empty sm" }, t("settings.gpu.no_jobs")));
      return;
    }
    for (const job of jobs) {
      gpuQueueHost.append(h("div", { class: "gpu-row" },
        h("div", null,
          h("div", { class: "gpu-server-name" }, `${job.job} · ${job.id}`),
          h("div", { class: "physics-hint" },
            `${job.server || t("settings.gpu.job_queued")}${job.gpu_indices?.length ? ` · GPU ${job.gpu_indices.join(",")}` : ""}`
            + ` · ${job.owner || t("settings.gpu.job_unknown_owner")}`)),
        h("div", { class: "row tight" },
          gpuPill(job.status, job.status === "completed" ? "ok"
            : job.status === "errored" ? "bad" : job.status === "running" ? "warn" : ""),
          ["queued", "starting", "running"].includes(job.status) // i18n-ignore: API status values
            ? h("button", {
              class: "ghost-btn sm danger", type: "button",
              onclick: async () => {
                try {
                  await api.gpuCancel(job.id);
                  await loadGpuQueue();
                } catch (err) { ctx.toast(err.message, "err"); }
              },
            }, icon("ban", "sm"), t("action.cancel")) : null)));
    }
  }

  async function loadGpuQueue() {
    try {
      gpuState.queue = await api.gpuQueueStatus();
      gpuState.jobs = gpuState.queue.enabled ? (await api.gpuJobs()).jobs || [] : [];
      clear(gpuQueueStatus);
      gpuQueueStatus.append(gpuPill(t(gpuState.queue.enabled ? "settings.gpu.queue_enabled" : "settings.gpu.queue_off"),
        gpuState.queue.enabled ? "ok" : "warn"));
      renderGpuQueue();
    } catch (err) {
      clear(gpuQueueStatus);
      gpuQueueStatus.append(gpuPill(t("settings.gpu.queue_unavailable"), "bad"));
      clear(gpuQueueHost);
      gpuQueueHost.append(h("div", { class: "settings-note" }, icon("alert", "sm"),
        h("div", null, err.message)));
    }
  }
  gpuQueueRefresh.addEventListener("click", loadGpuQueue);

  async function loadGpu() {
    try {
      gpuState.status = await api.gpuStatus();
      renderGpuStatus();
      if (isOrgAdmin) {
        try {
          const adminListed = await api.gpuAdminServers();
          gpuState.servers = adminListed.servers || [];
          gpuState.defaultScope = adminListed.default_scope || "all";
          gpuState.registration = null;
        } catch {
          if (gpuState.status.enabled) {
            const listed = await api.gpuServers();
            gpuState.servers = listed.servers || [];
            gpuState.registration = listed.registration || null;
          } else {
            gpuState.servers = [];
            gpuState.registration = null;
          }
        }
      } else if (gpuState.status.enabled) {
        const listed = await api.gpuServers();
        gpuState.servers = listed.servers || [];
        gpuState.registration = listed.registration || null;
      } else {
        gpuState.servers = [];
        gpuState.registration = null;
      }
      renderGpuServers();
      await loadGpuQueue();
    } catch (err) {
      gpuState.status = null;
      renderGpuStatus();
      clear(gpuHint);
      gpuHint.className = "settings-note warn";
      gpuHint.append(icon("alert", "sm"), h("div", null, err.message));
    }
  }

  gpuProbeBtn.addEventListener("click", async () => {
    gpuProbeBtn.disabled = true;
    gpuProbeLabel.textContent = t("settings.gpu.probing");
    clear(gpuProbeMsg);
    gpuProbeMsg.append(gpuPill(t("settings.gpu.probing_pill"), "warn"));
    try {
      const data = await api.gpuProbe({});
      gpuState.probe = data;
      renderGpuProbe(data);
      clear(gpuProbeMsg);
      gpuProbeMsg.append(gpuPill(t("settings.gpu.reachable_count", { ok: data.summary.ok, n: data.summary.probed }),
        data.summary.failed ? "warn" : "ok"));
      ctx.toast(t("settings.gpu.probed", { n: data.summary.probed }), "ok");
    } catch (err) {
      renderGpuProbeError(err.message);
      clear(gpuProbeMsg);
      gpuProbeMsg.append(gpuPill(t("settings.gpu.failed"), "bad"));
      ctx.toast(t("settings.gpu.probe_error", { error: err.message }), "err");
    } finally {
      gpuProbeLabel.textContent = t("settings.gpu.probe");
      gpuProbeBtn.disabled = !gpuState.status?.enabled || !gpuState.status?.ssh?.available;
    }
  });

  gpuDispatchBtn.addEventListener("click", async () => {
    const command = gpuCommand.value.trim();
    if (!command) {
      ctx.toast(t("settings.gpu.enter_command"), "err");
      return;
    }
    gpuDispatchBtn.disabled = true;
    gpuDispatchLabel.textContent = t("settings.gpu.preparing");
    try {
      const projectLabel = String(ctx.S.project?.name || "ark")
        .replace(/[^A-Za-z0-9._-]+/g, "-").replace(/^-+|-+$/g, "").slice(0, 64) || "ark";
      const data = await api.gpuPrepareDispatch({
        server: gpuServerSelect.value || "",
        gpus: gpuIndices.value.trim(),
        job: gpuJob.value.trim() || "ark-job",
        project: projectLabel,
        timeout_minutes: Number(gpuTimeout.value) || 60,
        work_dir: gpuWorkDir.value.trim(),
        command,
      });
      gpuDispatchOut.textContent = JSON.stringify(data, null, 2);
      gpuFolds.dispatch.setSummary(t("settings.fold.prepared"));
      gpuCopyBtn.disabled = false;
      clear(gpuDispatchNote);
      gpuDispatchNote.append(icon("shield", "sm"), h("div", null,
        h("b", null, t("settings.gpu.prepared_label")),
        t("settings.gpu.prepared_detail")));
      ctx.toast(t("settings.gpu.prepared_toast"), "ok");
    } catch (err) {
      clear(gpuDispatchNote);
      gpuDispatchNote.append(icon("alert", "sm"), h("div", null, err.message));
      ctx.toast(err.message, "err");
    } finally {
      gpuDispatchLabel.textContent = t("settings.gpu.prepare");
      gpuDispatchBtn.disabled = !gpuState.status?.enabled;
    }
  });

  gpuCopyBtn.addEventListener("click", async () => {
    try {
      await navigator.clipboard.writeText(gpuDispatchOut.textContent);
      ctx.toast(t("settings.gpu.request_copied"), "ok");
    } catch { ctx.toast(t("settings.clipboard_unavailable"), "err"); }
  });

  // Status, server lists, probe output, the dry-run builder and the queue are
  // not settings: they fold to a one-line summary so the tab stays short.
  const gpuFolds = {
    adapter: foldSection({ id: "gpu-adapter", title: t("settings.fold.gpu_adapter"), body: gpuFacts }),
    servers: foldSection({ id: "gpu-servers", title: t("settings.gpu.configured_servers"),
      body: [isOrgAdmin ? gpuServerToolbar : null, gpuServerList].filter(Boolean) }),
    probe: foldSection({ id: "gpu-probe", title: t("settings.gpu.probe_results"),
      summary: t("settings.fold.not_run"),
      body: [h("p", { class: "physics-hint" }, t("settings.gpu.probe_results_hint")), gpuProbeResults] }),
    dispatch: foldSection({ id: "gpu-dispatch", title: t("settings.gpu.dispatch_title"),
      summary: t("settings.fold.dry_run"),
      body: [
        h("p", { class: "physics-hint" }, t("settings.gpu.dispatch_hint")),
        h("div", { class: "assistant-api-grid" },
          h("div", { class: "field" }, h("label", null, t("settings.gpu.field_server")), gpuServerSelect),
          h("div", { class: "field" }, h("label", null, t("settings.gpu.field_gpus")), gpuIndices),
          h("div", { class: "field" }, h("label", null, t("settings.gpu.field_job")), gpuJob),
          h("div", { class: "field" }, h("label", null, t("settings.gpu.field_timeout")), gpuTimeout),
          h("div", { class: "field full" }, h("label", null, t("settings.gpu.field_workdir")), gpuWorkDir),
          h("div", { class: "field full" }, h("label", null, t("settings.command")), gpuCommand)),
        h("div", { class: "assistant-api-actions" }, gpuDispatchBtn, gpuCopyBtn),
        gpuDispatchNote,
        gpuDispatchOut] }),
    queue: foldSection({ id: "gpu-queue", title: t("settings.gpu.queue_title"),
      summary: gpuQueueStatus,
      body: [h("p", { class: "settings-lead" }, t("settings.gpu.queue_lead")),
        h("div", { class: "assistant-api-actions" }, gpuQueueRefresh), gpuQueueHost] }),
  };
  gpuFolds.servers.el.open = true;
  const gpuPanel = h("section", { class: "panel settings-panel" },
    h("div", { class: "panel-head" },
      h("h3", null, t("settings.gpu.title")),
      h("div", { class: "panel-head-actions" }, gpuStatus, gpuProbeMsg, gpuProbeBtn)),
    h("p", { class: "settings-lead" },
      t("settings.gpu.lead")),
    gpuHint,
    h("div", { class: "settings-fold-stack" }, ...Object.values(gpuFolds).map((fold) => fold.el)));
  if (isOrgAdmin) loadGpu();

  const providersPanel = isOrgAdmin ? renderProvidersPanel() : null;
  const worktreesPanel = renderWorktreesPanel();

  // ------------------------------------------------ per-user / per-project agents
  // One compact row per agent in use; "Add agent" lists the others.  Being
  // listed is being enabled (agent-list-model.js has the mapping).
  let effectiveSettings = null;
  let installed = null; // provider id -> true/false from the server's scan
  const personalAgentsList = h("div", { class: "agent-list", "data-agent-list": "personal" });
  const projectAgentsList = h("div", { class: "agent-list", "data-agent-list": "project" });
  const personalAgentsNote = h("div", { class: "settings-note" });
  // Project rows: id -> input of credential variable names.
  let projectRows = new Map();
  // Personal rows: id -> { command, envInputs, envNames }.
  let personalRows = new Map();

  const sourcePill = (source) => {
    const known = ["personal", "project", "global", "none"];
    const key = known.includes(source) ? source : "none";
    return h("span", { class: `pill ${key === "none" ? "warn" : ""}`.trim() },
      `${t("settings.inherited")}: ${t("settings.source_" + key)}`);
  };
  function providerMeta(id) {
    return (effectiveSettings?.agents?.providers || []).find((item) => item.id === id) || {};
  }
  const agentLabel = (id) => providerMeta(id).label || id;
  api.providers().then((data) => {
    installed = Object.fromEntries((data.providers || []).map((item) => [item.id, Boolean(item.installed)]));
    if (effectiveSettings) renderAgentEditors();
  }).catch(() => { installed = null; });

  // "+ Add agent": a small menu of the agents not listed yet.
  function addAgentButton(listed, onAdd) {
    const menu = h("div", { class: "agent-add-menu", role: "menu", hidden: true });
    const button = h("button", { class: "ghost-btn sm", type: "button", "data-add-agent": "",
      "aria-haspopup": "menu", disabled: demoProject || !addable(listed).length,
      onclick: (event) => {
        event.stopPropagation();
        clear(menu);
        for (const id of addable(listed)) {
          const found = installed ? installed[id] : null;
          menu.appendChild(h("button", { class: "agent-add-item", type: "button", role: "menuitem", "data-add-agent-id": id,
            onclick: () => { menu.hidden = true; onAdd(id); } },
          h("b", null, agentLabel(id)),
          found === null ? null : h("span", { class: `pill ${found ? "ok" : ""}`.trim() },
            t(found ? "providers.meta.install_found" : "providers.meta.install_missing"))));
        }
        menu.hidden = !menu.hidden;
        if (!menu.hidden) {
          const close = (e) => { if (!menu.contains(e.target)) { menu.hidden = true; document.removeEventListener("click", close, true); } };
          setTimeout(() => document.addEventListener("click", close, true));
        }
      } }, icon("plus", "sm"), t("settings.agents.add"));
    return h("div", { class: "agent-add" }, button, menu);
  }
  const removeButton = (id, onRemove) => h("button", { class: "icon-btn sm agent-remove", type: "button",
    "data-remove-agent": id, title: t("settings.agents.remove", { name: agentLabel(id) }),
    "aria-label": t("settings.agents.remove", { name: agentLabel(id) }), disabled: demoProject, onclick: onRemove }, icon("x", "sm"));

  function renderProjectAgents(listed) {
    clear(projectAgentsList);
    const providers = effectiveSettings?.project_settings?.agents?.providers || {};
    const next = new Map();
    for (const id of listed) {
      const saved = providers[id]?.env_names;
      const input = projectRows.get(id) || h("input", {
        class: "input sm", "data-agent-env": id, "aria-label": `${agentLabel(id)} · ${t("settings.credential")}`,
        value: demoProject ? "" : (saved?.length ? saved.join(", ") : (AGENT_ENV_DEFAULT[id] || "")),
        placeholder: AGENT_ENV_DEFAULT[id] || "ENV_NAME", // i18n-ignore: env var names
        disabled: demoProject,
      });
      next.set(id, input);
      projectAgentsList.appendChild(h("div", { class: "agent-row", "data-agent-row": id },
        h("span", { class: "agent-name" }, agentLabel(id)),
        h("label", { class: "agent-field" }, h("span", null, t("settings.agents.env")), input),
        removeButton(id, () => { renderProjectAgents(listed.filter((item) => item !== id)); setDirty("projectAgents"); })));
    }
    projectRows = next;
    if (!listed.length) projectAgentsList.appendChild(h("p", { class: "agent-empty" }, t("settings.agents.empty_project")));
    projectAgentsList.appendChild(addAgentButton(listed, (id) => { renderProjectAgents([...listed, id]); setDirty("projectAgents"); }));
  }

  function renderPersonalAgents(listed) {
    clear(personalAgentsList);
    const providers = effectiveSettings?.personal?.agents?.providers || {};
    const next = new Map();
    for (const id of listed) {
      const meta = providerMeta(id);
      const personal = providers[id] || {};
      const kept = personalRows.get(id);
      const envNames = kept?.envNames || (personal.env_names?.length ? personal.env_names : [AGENT_ENV_DEFAULT[id]].filter(Boolean));
      const command = kept?.command || h("input", {
        class: "input sm", "data-agent-command": id, "aria-label": `${agentLabel(id)} · ${t("settings.command")}`,
        placeholder: t("settings.inherit_placeholder") + (meta.command ? ` · ${meta.command.join(" ")}` : ""),
        value: demoProject ? "" : (Array.isArray(personal.command) ? personal.command.join(" ") : (personal.command || "")),
        disabled: demoProject,
      });
      const envInputs = kept?.envInputs || envNames.map((name) => ({ name, input: h("input", {
        class: "input sm", type: "password", autocomplete: "new-password", "data-agent-secret": name,
        "aria-label": name, placeholder: `${name} · ${personal.env_hints?.[name] || t("settings.credential")}`,
        disabled: demoProject }) }));
      next.set(id, { command, envInputs, envNames, enabled: personal.enabled !== false });
      const savedHere = personalListed({ [id]: personal }, [id]).length > 0;
      personalAgentsList.appendChild(h("div", { class: "agent-row personal", "data-agent-row": id },
        h("span", { class: "agent-name" }, agentLabel(id), sourcePill(meta.command_source)),
        h("label", { class: "agent-field" }, h("span", null, t("settings.command")), command),
        ...envInputs.map((item) => h("label", { class: "agent-field" }, h("span", null, item.name), item.input)),
        removeButton(id, async () => {
          if (!savedHere) { personalRows.delete(id); renderPersonalAgents(listed.filter((item) => item !== id)); return; }
          const ok = await confirmDialog(t("settings.agent_override.clear_confirm", { name: agentLabel(id) }),
            { title: t("settings.agent_override.clear"), confirmLabel: t("settings.agent_override.clear") });
          if (!ok) return;
          try {
            await api.savePersonalSettings("agents", { providers: { [id]: { command: "", clear_env: envNames } } });
            personalRows.delete(id);
            ctx.toast(t("settings.personal_saved"), "ok");
            await loadEffective();
          } catch (err) { ctx.toast(err.message, "err"); }
        })));
    }
    personalRows = next;
    if (!listed.length) personalAgentsList.appendChild(h("p", { class: "agent-empty" }, t("settings.agents.empty_personal")));
    personalAgentsList.appendChild(addAgentButton(listed, (id) => { renderPersonalAgents([...listed, id]); setDirty("personalAgents"); }));
  }

  function renderAgentEditors() {
    projectRows = new Map();
    personalRows = new Map();
    renderProjectAgents(projectListed(effectiveSettings?.project_settings?.agents?.providers || {}));
    renderPersonalAgents(personalListed(effectiveSettings?.personal?.agents?.providers || {}));
    clear(personalAgentsNote);
    if (demoProject) {
      personalAgentsNote.append(icon("shield", "sm"), h("div", null,
        h("b", null, t("common.sentence_lead", { text: t("tasks.demo_disabled_title") })),
        t("tasks.demo_disabled")));
    } else if (effectiveSettings?.agents?.personal_config_required) {
      personalAgentsNote.append(icon("alert", "sm"), h("div", null,
        h("b", null, t("common.sentence_lead", { text: t("settings.personal_config_required") })),
        t("settings.personal_config_required_hint")));
    }
  }

  async function loadEffective() {
    try {
      effectiveSettings = await api.effectiveSettings();
    } catch (err) {
      effectiveSettings = null;
      ctx.toast(t("settings.effective_unavailable", { error: err.message }), "err");
    }
    renderAgentEditors();
    syncProjectAssistantInherited();
    syncPersonalAssistantInherited({ updateValues: false });
  }

  async function savePersonalAgents() {
    if (demoProject) {
      ctx.toast(t("tasks.demo_disabled"), "info");
      return;
    }
    const providers = {};
    for (const [id, row] of personalRows) {
      const env = {};
      for (const item of row.envInputs) {
        if (item.input.value.trim()) env[item.name] = item.input.value.trim();
      }
      providers[id] = { command: row.command.value.trim(), enabled: row.enabled, env };
    }
    try {
      await api.savePersonalSettings("agents", { providers });
      ctx.toast(t("settings.personal_saved"), "ok");
      await loadEffective();
      return true;
    } catch (err) { ctx.toast(err.message, "err"); return false; }
  }

  async function saveProjectAgents() {
    if (demoProject) {
      ctx.toast(t("tasks.demo_disabled"), "info");
      return;
    }
    const rows = Object.fromEntries([...projectRows].map(([id, input]) => [id, input.value]));
    try {
      await api.updateSettings({ agents: { providers: projectPayload(rows) } });
      ctx.toast(t("settings.saved"), "ok");
      ctx.refresh();
      await loadEffective();
      return true;
    } catch (err) { ctx.toast(err.message, "err"); return false; }
  }

  const personalAgentsPanel = h("section", { class: "panel settings-panel", "data-personal-agents": "" },
    h("div", { class: "panel-head" }, h("h3", null, t("settings.personal_agents"))),
    h("p", { class: "settings-lead" }, t("settings.personal_agents_hint")),
    personalAgentsNote,
    personalAgentsList);
  registerSave("personalAgents", { section: "personalAgents", label: t("settings.personal_agents"),
    save: savePersonalAgents, discard: () => renderAgentEditors(), root: personalAgentsList });

  const projectAgentsPanel = h("section", { class: "panel settings-panel", "data-project-agents": "" },
    h("div", { class: "panel-head" }, h("h3", null, t("settings.project_agents"))),
    h("p", { class: "settings-hint-line" }, icon("shield", "sm"),
      t(demoProject ? "tasks.demo_disabled" : "settings.project_agents_hint")),
    projectAgentsList);
  registerSave("projectAgents", { section: "projectAgents", label: t("settings.project_agents"),
    save: saveProjectAgents, discard: () => renderAgentEditors(), root: projectAgentsList });

  // ----------------------------------------------- project assistant settings
  const projectAssistant = project.settings?.assistant || {};
  const paBase = h("input", { class: "input", value: projectAssistant.base_url || "",
    placeholder: "https://tokenhub.tencentmaas.com/v1" });
  const paModel = h("input", { class: "input", value: projectAssistant.model || "",
    placeholder: "deepseek-v4.1-flash-1017" });
  const paEffortInheritOpt = h("option", { value: "" }, t("settings.inherit_placeholder"));
  const paEffort = h("select", { class: "select" },
    paEffortInheritOpt,
    ["low", "medium", "high", "max"].map((value) => h("option", { value }, // i18n-ignore: API values
      t(`settings.api.effort_${value}`))));
  paEffort.value = projectAssistant.reasoning_effort || "";
  const paEnv = h("input", { class: "input", value: projectAssistant.api_key_env || "",
    placeholder: t("settings.api.env_placeholder") });
  const paBaseTag = h("span", { class: "inherit-source-tag" });
  const paModelTag = h("span", { class: "inherit-source-tag" });
  const paEffortTag = h("span", { class: "inherit-source-tag" });
  const paEnvTag = h("span", { class: "inherit-source-tag" });

  function syncProjectAssistantInherited() {
    const layers = {
      projectAssistant: effectiveSettings?.project_settings?.assistant || projectAssistant,
      globalAssistant,
      effectiveAssistant: effectiveSettings?.assistant || apiConfig || null,
    };
    const baseSt = projectAssistantFieldState("base_url", layers);
    const modelSt = projectAssistantFieldState("model", layers);
    const effortSt = projectAssistantFieldState("reasoning_effort", layers);

    paBase.placeholder = t("settings.inherit_from_value", {
      source: sourceNameFor(baseSt.inheritedSource),
      value: baseSt.inheritedValue,
    });
    paModel.placeholder = t("settings.inherit_from_value", {
      source: sourceNameFor(modelSt.inheritedSource),
      value: modelSt.inheritedValue,
    });
    paEffortInheritOpt.textContent = t("settings.inherit_from_value", {
      source: sourceNameFor(effortSt.inheritedSource),
      value: effortDisplay(effortSt.inheritedValue),
    });
    paEffort.classList.toggle("is-inherited", !paEffort.value);
    const globalHasKey = Boolean(globalAssistant?.has_key || effectiveSettings?.assistant?.sources?.api_key === "global");
    paEnv.placeholder = globalHasKey ? t("settings.api.env_inherited") : t("settings.api.env_placeholder");

    setSourceTag(paBaseTag, { own: Boolean(paBase.value.trim()), ownSource: "project", inheritedSource: baseSt.inheritedSource });
    setSourceTag(paModelTag, { own: Boolean(paModel.value.trim()), ownSource: "project", inheritedSource: modelSt.inheritedSource });
    setSourceTag(paEffortTag, { own: Boolean(paEffort.value), ownSource: "project", inheritedSource: effortSt.inheritedSource });
    setSourceTag(paEnvTag, {
      own: Boolean(paEnv.value.trim()),
      ownSource: "project",
      inheritedSource: globalHasKey ? "global" : "none",
    });
  }
  for (const el of [paBase, paModel, paEnv]) el.addEventListener("input", syncProjectAssistantInherited);
  paEffort.addEventListener("change", syncProjectAssistantInherited);
  syncProjectAssistantInherited();

  async function saveProjectAssistant() {
    try {
      await api.updateSettings({ assistant: {
        base_url: paBase.value.trim(), model: paModel.value.trim(),
        reasoning_effort: paEffort.value, api_key_env: paEnv.value.trim(),
      } });
      ctx.toast(t("settings.saved"), "ok");
      await ctx.refresh();
      await loadEffective();
      await loadAssistantConfig({ preserveDirty: true });
      return true;
    } catch (err) { ctx.toast(err.message, "err"); return false; }
  }
  const projectAssistantForm = h("div", { class: "assistant-api-grid" },
      labeledField(t("settings.api.base_url"), paBaseTag, paBase, true),
      labeledField(t("tasks.models.label"), paModelTag, paModel),
      labeledField(t("settings.api.effort"), paEffortTag, paEffort),
      labeledField(t("settings.credential"), paEnvTag, paEnv, true));
  const projectAssistantPanel = h("section", { class: "panel settings-panel" },
    h("div", { class: "panel-head" }, h("h3", null, t("settings.project_assistant"))),
    projectAssistantForm,
    h("div", { class: "settings-footnote" }, icon("info", "sm"), h("span", null, t("settings.project_assistant_key_note"))));
  registerSave("projectAssistant", { section: "projectAssistant", label: t("settings.project_assistant"),
    save: saveProjectAssistant, root: projectAssistantForm,
    discard: () => {
      paBase.value = projectAssistant.base_url || "";
      paModel.value = projectAssistant.model || "";
      paEffort.value = projectAssistant.reasoning_effort || "";
      paEnv.value = projectAssistant.api_key_env || "";
      syncProjectAssistantInherited();
    } });

  // --------------------------------------------------------- personal account
  const sessionInfo = authSession;
  const roleText = (role) => labelOr(`admin.role.${role}`, role);
  const projectPermValue = sessionInfo.project_permission
    ? labelOr(`admin.permission.${sessionInfo.project_permission}`, sessionInfo.project_permission)
    : t("settings.account.permission_none");
  const projectPermLine = t("settings.account.project_permission", { permission: projectPermValue });
  const permMatch = /^([^:：]+)[：:]\s*(.+)$/.exec(projectPermLine);
  const accountPanel = h("section", { class: "panel settings-panel" },
    h("div", { class: "panel-head" },
      h("h3", null, t("settings.personal_account")),
      h("div", { class: "panel-head-actions" },
        h("span", { class: "pill ok" }, roleText(sessionInfo.role || "member")),
        !sessionInfo.local && sessionInfo.authenticated
          ? h("button", {
            class: "ghost-btn sm", type: "button",
            onclick: async () => {
              try { await api.logout(); } catch { /* cookie may already be gone */ }
              location.replace("./login");
            },
          }, icon("external", "sm"), t("settings.sign_out"))
          : null)),
    h("div", { class: "settings-kv" },
      h("span", { class: "settings-kv-k" }, t("admin.user")),
      h("span", { class: "settings-kv-v" }, sessionInfo.user ? userBadge(sessionInfo.user, { size: "sm", showUsername: true })
        : h("b", null, "—")),
      h("span", { class: "settings-kv-k" }, t("settings.scope.admin.label")),
      h("span", { class: "settings-kv-v" }, `${sessionInfo.org?.name || "ARK"} · ` +
        t(sessionInfo.is_admin ? "admin.role.admin" : "admin.role.member")),
      h("span", { class: "settings-kv-k" }, permMatch ? permMatch[1] : t("invite.access")),
      h("span", { class: "settings-kv-v" }, permMatch ? permMatch[2] : projectPermValue)),
    !sessionInfo.local && sessionInfo.authenticated
      ? h("div", { class: "settings-footnote" }, icon("info", "sm"),
        h("span", null, t("settings.account_switch_hint")))
      : null);

  // -------------------------------------------------- personal Linux account
  const linuxState = { data: null, loading: false };
  const linuxSelect = h("select", { class: "select" });
  const linuxStatus = h("span", { class: "settings-status" });
  const linuxNote = h("div", { class: "settings-footnote" });
  const linuxTest = h("button", { class: "ghost-btn sm", type: "button", disabled: true },
    icon("check", "sm"), t("settings.linux_test"));
  function renderLinuxAccount() {
    const data = linuxState.data || {};
    const capability = data.capability || {};
    const assigned = data.assigned || [];
    clear(linuxSelect);
    for (const account of assigned) {
      linuxSelect.append(h("option", {
        value: account, selected: account === data.selected,
      }, account));
    }
    linuxTest.disabled = !assigned.length;
    linuxSelect.disabled = !assigned.length;
    clear(linuxStatus);
    clear(linuxNote);
    linuxStatus.append(h("span", {
      class: `pill ${data.selected ? "ok" : "warn"}`.trim(),
    }, data.selected ? data.selected : t("settings.linux_not_selected")));
    if (capability.linux === false) {
      linuxNote.append(icon("info", "sm"), h("span", null,
        h("b", null, t("common.sentence_lead", { text: t("settings.linux_only") })),
        t("settings.linux_capability_hint")));
    } else if (!assigned.length) {
      linuxNote.append(icon("info", "sm"), h("span", null,
        t("settings.linux_no_assignment")));
    } else {
      linuxNote.append(icon("shield", "sm"), h("span", null,
        h("b", null, t("common.sentence_lead", { text: t("settings.linux_selected_hint") })),
        t("settings.linux_sudo_hint")));
    }
  }
  async function loadLinuxAccount() {
    try {
      const response = await api.personalEnvironment();
      linuxState.data = response.settings || {};
    } catch (err) {
      linuxState.data = {};
      ctx.toast(err.message, "err");
    }
    renderLinuxAccount();
  }
  async function saveLinuxAccount() {
    try {
      const response = await api.savePersonalEnvironment({
        linux_account: linuxSelect.value || "",
      });
      linuxState.data = response.settings || linuxState.data;
      renderLinuxAccount();
      ctx.toast(t("settings.linux_saved"), "ok");
      return true;
    } catch (err) { ctx.toast(err.message, "err"); return false; }
  }
  linuxTest.addEventListener("click", async () => {
    linuxTest.disabled = true;
    try {
      const result = await api.savePersonalEnvironment({
        test: true, linux_account: linuxSelect.value || "",
      });
      const tested = result.settings || result;
      ctx.toast(`${t("settings.linux_test_ok")} · ${tested.account}` +
        (tested.home ? ` · ${tested.home}` : ""), "ok");
    } catch (err) {
      ctx.toast(`${t("settings.linux_test_failed")}: ${err.message}`, "err");
    } finally {
      linuxTest.disabled = !(linuxState.data?.assigned || []).length;
    }
  });
  const linuxPanel = h("section", { class: "panel settings-panel" },
    h("div", { class: "panel-head" },
      h("h3", null, t("settings.linux_account")),
      h("div", { class: "panel-head-actions" }, linuxStatus,
        h("button", {
          class: "ghost-btn sm", type: "button",
          onclick: () => loadLinuxAccount(),
        }, icon("refresh", "sm"), t("admin.refresh")))),
    h("div", { class: "settings-list" },
      h("div", { class: "settings-row" },
        h("div", { class: "settings-row-main" },
          h("div", { class: "settings-row-title" }, t("settings.linux_account")),
          h("div", { class: "settings-row-desc" }, t("settings.linux_hint"))),
        h("div", { class: "settings-row-control" }, linuxSelect, linuxTest))),
    linuxNote);
  registerSave("environment", { section: "environment", label: t("settings.linux_account"),
    save: saveLinuxAccount, discard: () => renderLinuxAccount(), root: linuxSelect });
  loadLinuxAccount();

  const adminPanel = isOrgAdmin ? renderAdminPanel(ctx) : null;

  const deleteProjectName = h("input", {
    class: "input", placeholder: ctx.S.project?.name || "",
    autocomplete: "off",
  });
  const deleteProjectPanel = h("section", { class: "panel settings-panel" },
    h("div", { class: "panel-head" },
      h("h3", null, t("settings.delete.title")),
      h("span", { class: "pill warn" }, t("settings.delete.danger_zone"))),
    h("p", { class: "settings-lead" },
      t("settings.delete.lead")),
    h("div", { class: "field" },
      h("label", null, t("settings.delete.confirm_label")),
      deleteProjectName),
    h("div", { class: "assistant-api-actions" },
      h("button", {
        class: "btn danger", type: "button",
        onclick: async () => {
          if (deleteProjectName.value.trim() !== (ctx.S.project?.name || "")) {
            ctx.toast(t("settings.delete.mismatch"), "err");
            return;
          }
          try {
            const data = await api.deleteProject({
              name: deleteProjectName.value.trim(),
            });
            ctx.applyBootstrap(data);
            ctx.toast(t("settings.delete.deleted", { name: ctx.S.project?.name || t("settings.delete.project_fallback") }), "ok");
          } catch (err) {
            ctx.toast(err.message, "err");
          }
        },
      }, icon("trash", "sm"), t("settings.delete.button"))));

  // ------------------------------------------------------------ black box
  const blackboxList = h("div", { class: "stack", style: { gap: "6px" } },
    h("div", { class: "settings-lead" }, t("settings.snapshot.loading")));
  const blackboxNote = h("p", { class: "settings-lead" },
    t("settings.snapshot.lead"));
  const blackboxCreate = h("button", { class: "primary-btn sm", type: "button" },
    icon("archive", "sm"), t("settings.snapshot.create"));
  const formatBytes = (value) => {
    const size = Number(value) || 0;
    if (size < 1024) return `${size} B`; // i18n-ignore: unit
    if (size < 1024 * 1024) return `${(size / 1024).toFixed(1)} KB`;
    if (size < 1024 * 1024 * 1024) return `${(size / (1024 * 1024)).toFixed(1)} MB`;
    return `${(size / (1024 * 1024 * 1024)).toFixed(2)} GB`;
  };
  let blackboxBusy = false;
  const blackboxReason = (reason) => (reason
    ? labelOr(`settings.snapshot.reason.${reason}`, reason)
    : t("settings.snapshot.reason_default"));
  const blackboxFold = foldSection({ id: "blackbox-history", title: t("settings.fold.snapshot_history"),
    summary: t("settings.fold.loading"), body: blackboxList });
  const loadBlackbox = async () => {
    try {
      const data = await api.blackbox();
      clear(blackboxList);
      const snapshots = data.snapshots || [];
      blackboxFold.setSummary(snapshots.length
        ? t("settings.fold.snapshots", { n: snapshots.length, date: fmtDate(snapshots[0].created_at) })
        : t("settings.snapshot.empty"));
      if (!snapshots.length) {
        blackboxList.appendChild(h("div", { class: "empty sm" }, t("settings.snapshot.empty")));
        return;
      }
      for (const snapshot of snapshots) {
        const canRestore = ctx.S.session?.project_permission === "admin";
        blackboxList.appendChild(h("div", { class: "blackbox-row" },
          h("div", { class: "blackbox-row-main" },
            h("div", { class: "blackbox-row-title" },
              `${blackboxReason(snapshot.reason)} · ${fmtDate(snapshot.created_at)}`),
            h("div", { class: "physics-hint" },
              t("settings.snapshot.meta", { units: snapshot.unit_count || 0, links: snapshot.link_count || 0, size: formatBytes(snapshot.snapshot_size) }))),
          h("span", { class: "pill" }, snapshot.integrity || "ok"), // i18n-ignore: integrity value
          canRestore ? h("button", {
            class: "btn sm ghost", type: "button", disabled: blackboxBusy,
            onclick: async () => {
              const label = `${blackboxReason(snapshot.reason)} ${fmtDate(snapshot.created_at)}`;
              if (!window.confirm(t("settings.snapshot.confirm_restore", { label }))) return;
              blackboxBusy = true;
              try {
                await api.blackboxRestore(snapshot.id);
                ctx.toast(t("settings.snapshot.restored"), "ok");
                await ctx.refresh();
                await loadBlackbox();
              } catch (err) {
                ctx.toast(err.message, "err");
              } finally {
                blackboxBusy = false;
              }
            },
          }, icon("refresh", "sm"), t("settings.snapshot.restore")) : null));
      }
    } catch (err) {
      clear(blackboxList);
      blackboxList.appendChild(h("div", { class: "settings-note" }, icon("alert", "sm"), h("div", null, err.message)));
    }
  };
  blackboxCreate.addEventListener("click", async () => {
    if (blackboxBusy) return;
    blackboxBusy = true;
    try {
      await api.blackboxSnapshot("manual");
      ctx.toast(t("settings.snapshot.created"), "ok");
      await loadBlackbox();
    } catch (err) {
      ctx.toast(err.message, "err");
    } finally {
      blackboxBusy = false;
    }
  });
  const blackboxPanel = h("section", { class: "panel settings-panel" },
    h("div", { class: "panel-head" },
      h("h3", null, t("settings.snapshot.title")),
      h("div", { class: "panel-head-actions" }, blackboxCreate)),
    blackboxNote,
    blackboxFold.el);
  loadBlackbox();

  // ------------------------------------------------------------ palette panel
  // One editor serves the shared project palette and the person's own
  // override (Settings > Personal); only the save target differs.  A personal
  // editor can pick the project's saved themes but never writes the library.
  const palettePresets = ctx.S.palettePresets || {};
  const basePaletteFields = [
    ["accent", t("settings.palette.accent")],
    ["accent2", t("settings.palette.accent2")],
    ["background", t("settings.palette.background")],
    ["surface", t("settings.palette.surface")],
    ["text", t("settings.palette.text")],
    ["muted", t("settings.palette.muted")],
    ["line", t("settings.palette.line")],
  ];
  const semanticPaletteFields = [
    ["unread", t("settings.palette.unread")],
    ["warning", t("settings.palette.warning")],
    ["danger", t("settings.palette.danger")],
    ["success", t("settings.palette.success")],
    ["running", t("settings.palette.running")],
    ["comment", t("settings.palette.comment")],
    ["assigned", t("settings.palette.assigned")],
  ];
  const paletteFields = [...basePaletteFields, ...semanticPaletteFields];
  const semanticPreviewItems = [
    ["unread", "settings.palette.preview_unread", false],
    ["seen", "settings.palette.preview_seen", false],
    ["running", "settings.palette.preview_running", true],
    ["ok", "settings.palette.preview_ok", true],
    ["warn", "settings.palette.preview_warn", false],
    ["error", "settings.palette.preview_error", false],
    ["comment", "settings.palette.preview_comment", false],
    ["assigned", "settings.palette.preview_assigned", false],
  ];
  const semanticDefaultValue = (draftMode, mode, key) => {
    const raw = draftMode?.[key];
    if (typeof raw === "string" && /^#[0-9a-f]{6}$/i.test(raw)) return raw;
    const defaults = SEMANTIC_DEFAULTS[mode === "dark" ? "dark" : "light"];
    const presetName = typeof draftMode?.preset === "string" ? draftMode.preset.toLowerCase() : "";
    if (key === "unread" && (presetName === "sunset" || presetName === "sunset-light")) {
      return mode === "dark" ? "#fb7185" : "#be123c";
    }
    const roleMap = { success: "ok", warning: "warn", danger: "error" };
    return defaults[roleMap[key] || key] || "#000000";
  };
  const draftFromPalette = (value) => {
    const source = value || {};
    const out = { enabled: Boolean(source.enabled) };
    for (const mode of ["light", "dark"]) {
      const preset = mode === "light" ? "ark-light" : "ark";
      out[mode] = { ...(source[mode]
        || (paletteMode(source) === mode ? source : null)
        || { preset, ...palettePresets[preset] }) };
    }
    return out;
  };
  // Preview a light/dark palette on this page only; S.theme (your theme) stays.
  let themePreviewWatch = null;
  function previewThemeMode(mode) {
    document.documentElement.dataset.theme = mode;
    applyAppearance();
    if (themePreviewWatch) return;
    // In-app navigation uses pushState (no event), so check for the page
    // leaving the DOM instead.
    themePreviewWatch = setInterval(() => {
      if (page.isConnected) return;
      clearInterval(themePreviewWatch);
      themePreviewWatch = null;
      document.documentElement.dataset.theme = ctx.S.theme;
      ctx.applyAppearance ? ctx.applyAppearance() : applyAppearance();
      for (const graph of ctx.graphs || []) graph._draw?.();
    }, 400);
  }
  function buildPaletteEditor({ value, personal = false, onSave, title, pill, lead, enabledLabel, before = null }) {
    let paletteDraft = draftFromPalette(value);
    let locked = false;
    // Live preview of the draft; a locked (inherited) editor shows the effective look.
    const preview = () => (locked ? ctx.applyAppearance?.() : ctx.applyPalette(paletteDraft));
    let paletteEditMode = ctx.S.theme;
    const paletteEnabled = h("input", {
      type: "checkbox", checked: Boolean(paletteDraft.enabled),
      onchange: (event) => {
        paletteDraft.enabled = event.target.checked;
        preview();
      },
    });
    const palettePreset = h("select", { class: "input" });
    const paletteModeButtons = new Map();
    const modeTabs = h("div", { class: "segmented palette-mode-tabs", role: "group", "aria-label": t("profile.theme") });
    const paletteInputs = new Map();
    const paletteGrid = h("div", { class: "palette-grid" });
    const semanticGrid = h("div", { class: "palette-grid", "data-semantic-grid": "" });
    const semPreviewBar = h("div", {
      class: "sem-preview-bar", role: "group", "data-sem-preview-bar": "",
      "aria-label": t("settings.palette.preview_label"),
    },
      h("span", { class: "sem-preview-label" }, t("settings.palette.preview_label")),
      ...semanticPreviewItems.map(([role, key, withDot]) => h("span", {
        class: `sem-preview-chip is-${role}`, "data-sem-preview": role,
      }, withDot ? h("i", { class: "sem-preview-dot", "aria-hidden": "true" }) : null, t(key))));
    const syncSemanticPreview = () => {
      const active = paletteDraft[paletteEditMode] || {};
      const highContrast = displayPrefs().high_contrast;
      const baseToks = paletteTokens(active, highContrast);
      const semToks = deriveSemanticTokens(active, { mode: paletteEditMode, highContrast });
      for (const key of ["--bg2", "--line-soft", "--mute"]) {
        if (baseToks[key]) semPreviewBar.style.setProperty(key, baseToks[key]);
      }
      for (const [key, val] of Object.entries(semToks)) {
        if (val) semPreviewBar.style.setProperty(key, val);
      }
    };
    const appendPaletteField = (container, key, label) => {
      const input = h("input", {
        type: "color", class: "palette-color",
        value: semanticDefaultValue(paletteDraft[paletteEditMode], paletteEditMode, key),
        "data-palette-key": key, "aria-label": label,
      });
      input.addEventListener("input", () => {
        if (key === "background" && paletteMode({ background: input.value }) !== paletteEditMode) {
          input.value = paletteDraft[paletteEditMode].background;
          ctx.toast(t("settings.palette.mode_mismatch"), "err");
          return;
        }
        paletteDraft[paletteEditMode][key] = input.value;
        paletteDraft[paletteEditMode].preset = "custom";
        palettePreset.value = "custom";
        syncSemanticPreview();
        preview();
      });
      paletteInputs.set(key, input);
      container.appendChild(h("label", { class: "palette-field" }, h("span", null, label), input));
    };
    for (const [key, label] of basePaletteFields) appendPaletteField(paletteGrid, key, label);
    for (const [key, label] of semanticPaletteFields) appendPaletteField(semanticGrid, key, label);
    const semanticDetails = h("details", { class: "sem-group-details", "data-semantic-colors": "" },
      h("summary", null, t("settings.palette.semantic_group")),
      h("p", { class: "sem-group-hint" }, t("settings.palette.semantic_hint")),
      semanticGrid);
    const applyPresetDraft = (key) => {
      const preset = palettePresets[key];
      if (!preset) return;
      paletteDraft[paletteEditMode] = { preset: key, ...preset };
      paletteDraft.enabled = true;
      paletteEnabled.checked = true;
      for (const [field, input] of paletteInputs) {
        input.value = semanticDefaultValue(paletteDraft[paletteEditMode], paletteEditMode, field);
      }
      syncSemanticPreview();
      preview();
    };
    palettePreset.addEventListener("change", () => {
      if (palettePreset.value === "custom") {
        paletteDraft[paletteEditMode].preset = "custom";
      } else {
        applyPresetDraft(palettePreset.value);
      }
    });
    const syncPaletteMode = () => {
      palettePreset.replaceChildren();
      const keys = Object.keys(palettePresets).filter(key => paletteMode(palettePresets[key]) === paletteEditMode);
      for (const key of [...keys, "custom"]) palettePreset.appendChild(h("option", { value: key },
        key === "custom" ? t("settings.palette.custom") : key.replace(/-light$/, "")));
      palettePreset.value = paletteDraft[paletteEditMode].preset || "custom";
      for (const [field, input] of paletteInputs) {
        input.value = semanticDefaultValue(paletteDraft[paletteEditMode], paletteEditMode, field);
      }
      for (const [mode, button] of paletteModeButtons) {
        button.classList.toggle("active", mode === paletteEditMode);
        button.setAttribute("aria-pressed", String(mode === paletteEditMode));
      }
      syncSemanticPreview();
    };
    for (const mode of ["light", "dark"]) {
      // Picks which colour set you edit.  The page previews that set without
      // changing your own theme (restored when you leave Settings).
      const button = h("button", { type: "button", "data-palette-mode": mode, onclick: () => {
        paletteEditMode = mode;
        previewThemeMode(mode);
        syncPaletteMode();
        preview();
        for (const graph of ctx.graphs || []) graph._draw?.();
      } }, icon(mode === "dark" ? "moon" : "sun", "sm"), t(`settings.palette.edit_${mode}`));
      paletteModeButtons.set(mode, button);
      modeTabs.appendChild(button);
    }
    syncPaletteMode();
    const onThemeApplied = () => {
      if (!page.isConnected) { window.removeEventListener("ark:theme-applied", onThemeApplied); return; }
      syncSemanticPreview();
    };
    window.addEventListener("ark:theme-applied", onThemeApplied);
    let savedPalettes = { ...(ctx.S.project?.settings?.palette?.saved || {}) };
    const savedSelect = h("select", { class: "input", "aria-label": t("settings.palette.saved"), "data-palette-saved": "1" });
    const savedName = personal ? null : h("input", { class: "input", maxlength: 64, placeholder: t("settings.palette.name"),
      "aria-label": t("settings.palette.name"), "data-palette-name": "1" });
    const syncSaved = (selected = savedSelect.value) => {
      savedSelect.replaceChildren(h("option", { value: "" }, t("settings.palette.choose_saved")),
        ...Object.keys(savedPalettes).sort().map(name => h("option", { value: name }, name)));
      savedSelect.value = Object.hasOwn(savedPalettes, selected) ? selected : "";
      if (savedDelete) savedDelete.disabled = locked || !savedSelect.value;
    };
    savedSelect.addEventListener("change", () => {
      const name = savedSelect.value;
      if (savedDelete) savedDelete.disabled = !name;
      if (!Object.hasOwn(savedPalettes, name)) return;
      if (savedName) savedName.value = name;
      for (const mode of ["light", "dark"]) paletteDraft[mode] = { ...savedPalettes[name][mode] };
      paletteDraft.enabled = true;
      paletteEnabled.checked = true;
      syncPaletteMode();
      preview();
    });
    const saveNamed = personal ? null : h("button", { class: "icon-btn", type: "button", "data-palette-store": "1",
      title: t("settings.palette.store"), "aria-label": t("settings.palette.store"),
      onclick: async () => {
        const name = savedName.value.trim();
        if (!name) { savedName.focus(); return; }
        if (Object.hasOwn(savedPalettes, name) && !window.confirm(t("settings.palette.overwrite", { name }))) return;
        saveNamed.disabled = true;
        try {
          const pair = Object.fromEntries(["light", "dark"].map(mode => [mode,
            Object.fromEntries(["preset", ...paletteFields.map(([key]) => key), "accent_soft"]
              .filter(key => paletteDraft[mode][key] != null).map(key => [key, paletteDraft[mode][key]]))]));
          const data = await api.updateSettings({ palette: { ...paletteDraft, saved: { [name]: pair } } });
          savedPalettes = data.settings.palette.saved;
          ctx.applySettings(data);
          syncSaved(name);
          setDirty("palette", false);
          ctx.toast(t("settings.saved"), "ok");
        } catch (err) { ctx.toast(err.message, "err"); }
        finally { saveNamed.disabled = false; }
      } }, icon("save", "sm"));
    const savedDelete = personal ? null : h("button", { class: "icon-btn", type: "button", "data-palette-delete": "1", disabled: true,
      title: t("action.delete"), "aria-label": t("action.delete"), onclick: async () => {
        const name = savedSelect.value;
        if (!name || !window.confirm(t("settings.palette.delete_confirm", { name }))) return;
        savedDelete.disabled = true;
        try {
          const data = await api.updateSettings({ palette: { saved: { [name]: null } } });
          savedPalettes = data.settings.palette.saved;
          ctx.applySettings(data);
          preview();
          syncSaved();
          savedName.value = "";
        } catch (err) { ctx.toast(err.message, "err"); }
        finally { savedDelete.disabled = !savedSelect.value; }
      } }, icon("trash", "sm"));
    syncSaved();
    // Saved through the tab save bar; resolves false on failure.
    const save = async () => {
      try {
        await onSave(paletteDraft);
        return true;
      } catch (err) {
        ctx.toast(err.message, "err");
        return false;
      }
    };
    if (savedName) savedName.dataset.noDirty = "";
    const panel = h("section", { class: "panel settings-panel", "data-palette-editor": personal ? "personal" : "project" },
      h("div", { class: "panel-head" }, h("h3", null, title), pill),
      lead ? h("p", { class: "settings-lead" }, lead) : null,
      before,
      // The saved-theme library belongs to a project; the interface theme
      // (personal) starts from the presets.
      personal ? null : h("div", { class: "field" }, h("label", null, t("settings.palette.saved")),
        h("div", { class: "palette-library-row" }, savedSelect, savedDelete)),
      h("div", { class: "palette-toolbar" },
        h("label", { class: "settings-toggle-row palette-enabled-row", style: { padding: "0" } },
          paletteEnabled,
          h("span", { class: "settings-toggle-title" }, enabledLabel)),
        modeTabs,
        h("div", { class: "palette-toolbar-preset" },
          h("label", null, t("settings.palette.preset")), palettePreset)),
      semPreviewBar,
      paletteGrid,
      semanticDetails,
      personal ? null : h("div", { class: "palette-library-row" }, savedName, saveNamed));
    return {
      panel,
      save,
      draft: () => paletteDraft,
      /** Replace the draft (e.g. with the inherited project palette). */
      load(next) {
        paletteDraft = draftFromPalette(next);
        paletteEnabled.checked = Boolean(paletteDraft.enabled);
        syncSaved("");
        syncPaletteMode();
      },
      /** A locked editor shows inherited values read-only. */
      setLocked(next) {
        locked = Boolean(next);
        for (const control of [savedSelect, paletteEnabled, palettePreset, ...paletteInputs.values()]) {
          control.disabled = locked;
        }
        panel.classList.toggle("settings-inherited", locked);
      },
    };
  }
  const aboutLink = (label, path, glyph = "external") => h("a", {
    class: "ghost-btn", href: `https://github.com/MasterYip${path}`,
    target: "_blank", rel: "noopener noreferrer",
  }, icon(glyph, "sm"), label);
  const WEBSITE = "https://masteryip.github.io/ark-studio-site/";
  const websiteLink = (label) => h("a", {
    class: "ghost-btn", href: WEBSITE, target: "_blank", rel: "noopener noreferrer", "data-about-website": "",
  }, icon("globe", "sm"), label);
  const build = document.querySelector('meta[name="ark-build"]')?.content;
  const aboutBrand = ["light", "dark"].map(theme => h("img", {
    class: `ark-lockup ark-lockup-${theme}`, alt: "", width: 227.1584, height: 49,
    src: `./brand/ark-lockup-loading${theme === "dark" ? "-dark" : ""}.svg`,
  }));
  const aboutPanel = h("section", { class: "settings-about", "data-about": "" },
    h("div", { class: "settings-about-brand", role: "img", "aria-label": "ARK Studio" },
      ...aboutBrand),
    h("p", { class: "settings-lead" }, t("about.description")),
    h("dl", { class: "settings-about-details" },
      h("dt", null, t("about.website")),
      h("dd", null, websiteLink("masteryip.github.io/ark-studio-site")),
      h("dt", null, t("about.author")),
      h("dd", null, aboutLink("MasterYip", "", "user")),
      h("dt", null, t("about.license")),
      h("dd", null, aboutLink("AGPL-3.0", "/ARK-Studio/blob/main/LICENSE", "book")),
      build ? [h("dt", null, t("about.build")), h("dd", null, h("code", null, build))] : null),
    aboutUpdateBlock(),
    aboutAffiliations(),
    h("div", { class: "settings-about-links" },
      aboutLink(t("about.repository"), "/ARK-Studio", "git"),
      aboutLink(t("about.latest_release"), "/ARK-Studio/releases/latest", "download"),
      aboutLink(t("about.documentation"), "/ARK-Studio/blob/main/docs/README.md", "book"),
      aboutLink(t("about.issues"), "/ARK-Studio/issues", "message"),
      aboutLink(t("about.attribution"), "/ARK-Studio/blob/main/docs/agents/skills-attribution.md", "info")));

  // Stored agent session transcripts are opt-in per download (docs/guide/project-export.md).
  // In the app the click goes through download-link.js (save dialog, progress).
  let currentExportUrl = exportUrl("project", project.id);
  const exportLink = h("a", { class: "btn primary", href: currentExportUrl, download: exportFileName(project.name, "project"),
    "data-download-project": "" }, icon("download", "sm"), t("settings.export.download"));
  const exportSaveAs = h("button", {
    class: "btn ghost", type: "button", "data-download-project-save-as": "",
    onclick: () => saveDownloadAs(currentExportUrl, { filename: exportFileName(project.name, "project") }),
  }, icon("save", "sm"), t("download.save_as"));
  const exportSessions = h("input", {
    type: "checkbox", "data-export-sessions": "",
    onchange: (event) => {
      const base = exportUrl("project", project.id);
      currentExportUrl = event.target.checked ? `${base}&sessions=1` : base;
      exportLink.href = currentExportUrl;
    },
  });
  const exportPanel = h("section", { class: "panel settings-panel", "data-project-export": "" },
    h("div", { class: "panel-head" },
      h("h3", null, t("settings.export.title")),
      h("div", { class: "panel-head-actions" }, exportLink, exportSaveAs)),
    h("p", { class: "settings-lead" }, t("settings.export.contents")),
    h("div", { class: "settings-list" },
      h("label", { class: "settings-toggle-row settings-export-sessions" }, exportSessions,
        h("div", { class: "settings-toggle-copy" },
          h("span", { class: "settings-toggle-title" }, t("settings.export.sessions")),
          h("span", { class: "settings-toggle-desc" }, t("settings.export.sessions_hint"))))));

  // ------------------------------------------- your interface theme and graphs
  // Personal › Appearance (interface theme) and Personal › Graphs.  These are
  // the person's settings (N-0004 second round), saved to the account and
  // used in every project; an old project palette or graph value only fills
  // in what the person has not set (appearance-overrides.js).  Nothing here
  // writes project.json.
  const projectAppearance = () => ctx.S.project?.settings || {};
  const savedOverride = (group) => appearanceOverrides()[group] || null;
  // Each group is the person's own value once saved; until then the editor
  // shows what applies now (the open project's old value, or ARK's
  // default).  "Reset" removes the saved value again.
  function overrideBar(group) {
    const status = h("span", { class: "pill", "data-override-status": group });
    const reset = h("button", {
      class: "ghost-btn sm", type: "button", "data-override-reset": group,
      title: t("settings.override.reset_hint"),
      onclick: () => useProjectValue(group),
    }, icon("refresh", "sm"), t("settings.override.reset"));
    const sync = () => {
      const saved = Boolean(savedOverride(group));
      status.className = saved ? "pill ok" : "pill";
      status.textContent = t(saved ? "settings.override.status_personal" : "settings.override.status_project");
      reset.hidden = !saved;
    };
    return { el: null, status, reset, sync };
  }

  const paletteBar = overrideBar("palette");
  const personalPaletteEditor = buildPaletteEditor({
    value: savedOverride("palette") || projectAppearance().palette,
    personal: true,
    title: t("settings.override.palette_title"),
    pill: h("span", { class: "row tight" }, paletteBar.status, paletteBar.reset),
    lead: t("settings.override.palette_lead"),
    enabledLabel: t("settings.override.palette_enabled"),
    onSave: async (value) => {
      await saveAppearanceOverride({ palette: { enabled: value.enabled, light: value.light, dark: value.dark } });
      ctx.toast(t("settings.override.saved"), "ok");
    },
  });

  const graphBar = overrideBar("graph");
  let personalGraphDraft = { ...normalizeGraphPhysics(savedOverride("graph") || projectAppearance().graph) };
  const personalGraphRows = [];
  const savePersonalGraph = async () => {
    try {
      await saveAppearanceOverride({ graph: { ...personalGraphDraft } });
      ctx.toast(t("settings.override.saved"), "ok");
      return true;
    } catch (err) { ctx.toast(err.message, "err"); return false; }
  };
  const personalGraphPanel = h("section", { class: "panel settings-panel", "data-graph-override": "" },
    h("div", { class: "panel-head" }, h("h3", null, t("settings.override.graph_title")),
      h("span", { class: "row tight" }, graphBar.status, graphBar.reset)),
    h("p", { class: "settings-lead" }, t("settings.override.graph_lead")),
    ...physicsRows({ getDraft: () => personalGraphDraft, onChange: () => preview?.setPhysics(personalGraphDraft), list: personalGraphRows }));

  const arrowsBar = overrideBar("arrows");
  let personalArrowsDraft = cloneArrows(savedOverride("arrows") || projectAppearance().arrows);
  const personalArrows = arrowControls({ getDraft: () => personalArrowsDraft, onChange: () => preview?.setArrows(personalArrowsDraft) });
  const savePersonalArrows = async () => {
    try {
      await saveAppearanceOverride({ arrows: cloneArrows(personalArrowsDraft) });
      ctx.toast(t("settings.override.saved"), "ok");
      return true;
    } catch (err) { ctx.toast(err.message, "err"); return false; }
  };
  const personalArrowsPanel = h("section", { class: "panel settings-panel", "data-arrows-override": "" },
    h("div", { class: "panel-head" }, h("h3", null, t("settings.override.arrows_title")),
      h("span", { class: "row tight" }, arrowsBar.status, arrowsBar.reset)),
    h("p", { class: "settings-lead" }, t("settings.override.arrows_lead")),
    ...personalArrows.elements);

  const overrideEditors = {
    arrows: {
      load: (value) => {
        personalArrowsDraft = cloneArrows(value);
        personalArrows.sync();
        preview?.setArrows(personalArrowsDraft);
      },
      project: () => projectAppearance().arrows,
      bar: arrowsBar,
    },
    palette: {
      load: (value) => personalPaletteEditor.load(value),
      project: () => projectAppearance().palette,
      bar: paletteBar,
    },
    graph: {
      load: (value) => {
        personalGraphDraft = { ...normalizeGraphPhysics(value) };
        syncing.active = true;
        for (const row of personalGraphRows) row.sync();
        syncing.active = false;
        preview?.setPhysics(personalGraphDraft);
      },
      project: () => projectAppearance().graph,
      bar: graphBar,
    },
  };
  const overrideSourceId = (group) => `override-${group}`;

  // Graph display is per setting (graph-display.js): a changed control is
  // saved as this person's value, the others keep the default.  Each row and
  // each tab can go back to the default.
  const savedDisplayOverride = () => normalizeGraphDisplay(appearanceOverrides().graph_display);
  let personalDisplayDraft = savedDisplayOverride();
  const personalDisplay = () => resolveGraphDisplay(projectAppearance().graph_display, personalDisplayDraft);
  const personalDisplayRows = {};
  const personalDisplayPanels = {};
  const displaySourceId = overrideSourceId("graph_display");
  const syncPersonalDisplay = () => {
    syncing.active = true;
    for (const rows of Object.values(personalDisplayRows)) rows.sync();
    syncing.active = false;
  };
  const sameAsSaved = () => JSON.stringify(personalDisplayDraft) === JSON.stringify(savedDisplayOverride());
  const setPersonalDisplay = (tab, key, value) => {
    personalDisplayDraft = setGraphDisplayValue(personalDisplayDraft, tab, key, value);
    personalDisplayRows[tab].sync();
    setDirty(displaySourceId, !sameAsSaved());
  };
  async function resetPersonalDisplayTab(tab) {
    const saved = savedDisplayOverride();
    personalDisplayDraft = clearGraphDisplayTab(personalDisplayDraft, tab);
    if (saved[tab]) {
      try {
        await saveAppearanceOverride({ graph_display: clearGraphDisplayTab(saved, tab) });
        ctx.toast(t("settings.override.cleared"), "ok");
      } catch (err) { ctx.toast(err.message, "err"); return; }
    }
    syncPersonalDisplay();
    setDirty(displaySourceId, !sameAsSaved());
  }
  for (const tab of GRAPH_SETTING_TABS) {
    personalDisplayRows[tab] = graphDisplayRows({
      tab,
      value: (key) => personalDisplay().values[tab][key],
      source: (key) => personalDisplay().source[tab][key],
      onChange: (key, value) => setPersonalDisplay(tab, key, value),
      onReset: (key) => setPersonalDisplay(tab, key, null),
    });
    const resetTab = h("button", {
      class: "ghost-btn sm", type: "button", "data-graph-tab-reset": tab, title: t("settings.graphs.reset_tab_hint"),
      onclick: () => resetPersonalDisplayTab(tab),
    }, icon("refresh", "sm"), t("settings.override.reset"));
    const clearMemoryRow = tab === "general" ? h("div", { class: "shortcut-row settings-graph-row", "data-graph-clear-memory": "" },
      h("div", null,
        h("div", { class: "physics-name" }, t("settings.graphs.general.clear_memory")),
        h("div", { class: "physics-hint" }, t("settings.graphs.general.clear_memory_hint"))),
      h("div", { class: "row tight" },
        h("button", {
          class: "ghost-btn sm", type: "button", "data-graph-clear-memory-btn": "",
          onclick: () => {
            const cleared = clearSavedGraphMemory();
            ctx.toast(t("settings.graphs.general.clear_memory_done", { n: cleared }), "ok");
          },
        }, icon("trash", "sm"), t("settings.graphs.general.clear_memory")))) : null;
    personalDisplayPanels[tab] = graphDisplayPanel({
      tab, rows: personalDisplayRows[tab], actions: resetTab, extra: clearMemoryRow,
    });
  }
  async function savePersonalDisplay() {
    try {
      await saveAppearanceOverride({ graph_display: Object.keys(personalDisplayDraft).length ? personalDisplayDraft : null });
      personalDisplayDraft = savedDisplayOverride();
      syncPersonalDisplay();
      ctx.toast(t("settings.override.saved"), "ok");
      return true;
    } catch (err) { ctx.toast(err.message, "err"); return false; }
  }
  registerSave(displaySourceId, { section: GRAPH_SECTION, label: t("settings.graphs.display_label"),
    save: savePersonalDisplay,
    discard: () => { personalDisplayDraft = savedDisplayOverride(); syncPersonalDisplay(); } });
  syncPersonalDisplay();
  async function useProjectValue(group) {
    if (savedOverride(group)) {
      try {
        await saveAppearanceOverride({ [group]: null });
        ctx.toast(t("settings.override.cleared"), "ok");
      } catch (err) { ctx.toast(err.message, "err"); return; }
    }
    const editor = overrideEditors[group];
    editor.load(editor.project());
    editor.bar.sync();
    setDirty(overrideSourceId(group), false);
    ctx.applyAppearance?.();
  }
  // Discarding returns to the saved value, or to what applies without one.
  function discardOverride(group) {
    const editor = overrideEditors[group];
    editor.load(savedOverride(group) || editor.project());
    editor.bar.sync();
    ctx.applyAppearance?.();
  }
  for (const [group, label, save, root, section] of [
    ["palette", t("settings.override.palette_title"), personalPaletteEditor.save, personalPaletteEditor.panel, "uiTheme"],
    ["graph", t("settings.override.graph_title"), savePersonalGraph, personalGraphPanel, GRAPH_SECTION],
    ["arrows", t("settings.override.arrows_title"), savePersonalArrows, personalArrowsPanel, GRAPH_SECTION],
  ]) {
    registerSave(overrideSourceId(group), { section, label, save, root,
      discard: () => discardOverride(group) });
  }
  overrideEditors.graph.load(personalGraphDraft);
  for (const editor of Object.values(overrideEditors)) editor.bar.sync();
  const onOverridesChanged = () => {
    if (!page.isConnected) { window.removeEventListener(APPEARANCE_CHANGED, onOverridesChanged); return; }
    for (const editor of Object.values(overrideEditors)) editor.bar.sync();
    if (!saveSources.get(displaySourceId)?.dirty) personalDisplayDraft = savedDisplayOverride();
    syncPersonalDisplay();
  };
  window.addEventListener(APPEARANCE_CHANGED, onOverridesChanged);
  // Personal › Graphs: one tab per graph type, the live preview beside them.
  const personalGraphPanes = {
    general: h("div", { class: "stack" }, personalArrowsPanel, personalDisplayPanels.general),
    force: h("div", { class: "stack" }, personalGraphPanel, personalDisplayPanels.force),
    mind: h("div", { class: "stack" }, personalDisplayPanels.mind),
    local: h("div", { class: "stack" }, personalDisplayPanels.local),
  };
  const personalGraphTabs = graphTabStrip({ panes: personalGraphPanes, idPrefix: "my-graphs" });
  const graphLayout = h("div", { class: "stack settings-graphs" },
    h("section", { class: "panel settings-panel settings-graphs-head", "data-graphs": "personal" },
      h("div", { class: "panel-head" }, h("h3", null, t("settings.graphs.my_title"))),
      h("p", { class: "settings-lead" }, t("settings.graphs.my_lead")),
      personalGraphTabs.el),
    h("div", { class: "settings-graph-layout" },
      h("div", { class: "stack settings-graph-controls" }, ...Object.values(personalGraphPanes)),
      h("div", { class: "stack settings-graph-preview" }, previewPanel)));

  const isSimpleGuide = getUiMode(ctx.S.session?.user) === "simple";
  const guidancePanel = h("section", { class: "panel settings-panel", "data-guidance-settings": "" },
    h("div", { class: "panel-head" }, h("h3", null, t("tour.title")), syncedToAccount() ? null : localOnlyBadge()),
    h("p", { class: "settings-lead" }, t(isSimpleGuide ? "tour.loop.settings_hint.simple" : "tour.loop.settings_hint")),
    h("div", { class: "head-actions" },
      h("button", { class: "btn primary", type: "button", "data-restart-guidance": "",
        onclick: () => ctx.guidance?.start({ restart: true }) }, icon("refresh", "sm"), t("tour.restart")),
      h("button", { class: "btn", type: "button", "data-resume-guidance": "",
        onclick: () => ctx.guidance?.start() }, icon("play", "sm"), t("tour.resume")),
      h("button", {
        class: "btn ghost",
        type: "button",
        "data-restart-onboarding": "",
        onclick: () => {
          const user = ctx.S.session?.user || "local";
          setUiMode("simple", user);
          try {
            saveOnboardingRecord(localStorage, user, {
              completedAt: null,
              skippedArkAt: null,
              tourPending: false,
              forceShow: true,
            });
          } catch { /* ignore */ }
          ctx.S._onboardingArkStatus = undefined;
          ctx.S._onboardingSetupState = undefined;
          ctx.navigateWorkspace?.("home");
        },
      }, icon("spark", "sm"), t("onboard.wt.restart_btn"))));
  // Section ids are the tab ids used before the regrouping; settings-tabs.js
  // maps them onto the tabs below so old deep links still land on the panel.
  // The profile card keeps its own save logic; Settings drives it from the bar.
  const profilePanels = renderProfilePanels(ctx);
  const profileCard = profilePanels.find((panel) => panel.arkSave);
  if (profileCard) {
    profileCard.querySelector("[data-profile-save]")?.remove();
    registerSave("profile", { section: "profile", label: t("profile.title"),
      save: () => profileCard.arkSave(), discard: () => profileCard.arkDiscard(), root: profileCard });
    profileCard.querySelector(".profile-avatar-controls")?.addEventListener("click", (event) => {
      if (event.target.closest(".profile-swatches button, button")) setDirty("profile");
    });
  }
  // ------------------------------------------------------------ experiments
  // Every feature is always shown; what is left here is opt-in and kept in
  // this browser.  Message agent (T-0044) on Home and in the node menu.
  const experimentalPanel = h("section", { class: "panel settings-panel", "data-experimental-settings": "" },
    h("div", { class: "panel-head" }, h("h3", null, t("settings.experimental.title")), syncedToAccount() ? null : localOnlyBadge()),
    h("div", { class: "settings-list" },
      h("label", { class: "settings-toggle-row" },
        h("input", { type: "checkbox", checked: agentMessagesEnabled(), "data-agent-messages-toggle": "1",
          onchange: (event) => setAgentMessagesEnabled(event.target.checked) }),
        h("div", { class: "settings-toggle-copy" },
          h("span", { class: "settings-toggle-title" }, t("settings.advanced.messages")),
          h("span", { class: "settings-toggle-desc" }, t("settings.advanced.messages_hint")))),
      usageTelemetryBlock(ctx)));

  // ------------------------------------------------------------ common
  // The landing page: the few things people look for first, one click each.
  const jump = (id) => {
    const resolved = resolveSettingsTab(id);
    if (!resolved) return;
    selectTab(resolved.tab, resolved.section || "", resolved.view || "");
  };
  const themeName = () => t(`profile.theme_${themePref()}`);
  const uiModeName = () => t(`ui_mode.badge.${getUiMode(ctx.S.session?.user || "local")}`);
  const commonLink = (id, iconName, label, value) => h("button", {
    class: "settings-common-link", type: "button", "data-settings-jump": id, onclick: () => jump(id),
  }, icon(iconName, "sm"), h("span", { class: "settings-common-copy" }, h("b", null, label), value ? h("small", null, value) : null),
  icon("chevronRight", "sm"));
  const simpleMode = getUiMode(ctx.S.session?.user) === "simple";
  const canInvite = hasProject && canManageInvites(ctx.S.session, ctx.S.project);
  const commonPanel = h("section", { class: "panel settings-panel settings-common", "data-settings-common": "" },
    h("div", { class: "settings-common-list" },
      commonLink("display", "sun", t("settings.overview.language_theme"),
        `${getLang() === "zh" ? "中文" : "English"} · ${themeName()} · ${uiModeName()}`), // i18n-ignore: language names shown in their own language
      hasProject ? commonLink("assistant", "sparkles", t("settings.common.assistant"), t("settings.common.assistant_hint")) : null,
      hasProject ? commonLink("personalAgents", "shield", t("settings.session_defaults.title"),
        t(defaultSessionAccess() === "full_access" ? "tasks.launcher.access_full_access_title" : "tasks.launcher.access_read_only_title")) : null,
      commonLink(hasProject ? "personalAgents" : (desktopApp ? "app" : "remote"), "link",
        t("session.sidebar.worker_drawer_title"), t("session.sidebar.worker_allow_hint")),
      hasProject ? commonLink("resources", "folder", t("settings.tab.resources"), t("settings.tab.resources_hint")) : null,
      canInvite ? commonLink("members", "user", t("settings.common.invite"), t("settings.common.invite_hint")) : null,
      !simpleMode && isOrgAdmin ? commonLink("health", "activity", t("settings.tab.health"), t("settings.tab.health_hint")) : null,
      commonLink("mobile", "smartphone", t("settings.common.mobile"), t("settings.tab.mobile_hint")),
      !simpleMode ? commonLink("agentAccess", "key", t("settings.overview.agent_access"), t("settings.overview.agent_access_hint")) : null,
      !simpleMode ? commonLink("shortcuts", "command", t("settings.shortcuts"), t("settings.common.shortcuts_hint")) : null,
      !simpleMode && hasProject && visibleSections(["trash"], ctx.S.session).length ? commonLink("trash", "trash", t("trash.title"), t("trash.hint")) : null,
      simpleMode
        ? h("button", {
          class: "settings-common-link", type: "button", "data-restart-guidance": "",
          onclick: () => ctx.guidance?.start({ restart: true }),
        }, icon("play", "sm"),
        h("span", { class: "settings-common-copy" },
          h("b", null, t("tour.title")),
          h("small", null, t("tour.loop.settings_hint.simple"))),
        icon("chevronRight", "sm"))
        : commonLink("guidance", "play", t("tour.title"), t("settings.overview.guide_hint")),
      // App and About close the same list, as rows like the others.
      desktopApp ? appOverviewCard(() => jump("app")) : null,
      aboutOverviewCard(() => jump("about"))));

  // Needs you: others' review items count as new too (prefs, server side).
  function othersReviewsPanel(ctx) {
    const status = h("span", { class: "settings-status" });
    const box = h("input", { type: "checkbox", checked: highlightOthersReviews(), "data-highlight-others": "",
      onchange: async () => {
        try {
          await saveHighlightOthersReviews(box.checked);
          status.textContent = t("toast.saved");
          ctx.S.needsNew = null;
          refreshNeeds(ctx);
        } catch (err) { box.checked = !box.checked; status.textContent = err.message; }
      } });
    return h("section", { class: "panel settings-panel", "data-others-reviews": "" },
      h("div", { class: "panel-head" }, h("h3", null, t("needs.others.title")), status),
      h("div", { class: "settings-list" },
        h("label", { class: "settings-toggle-row" }, box,
          h("div", { class: "settings-toggle-copy" },
            h("span", { class: "settings-toggle-title" }, t("needs.others.label")),
            h("span", { class: "settings-toggle-desc" }, t("needs.others.hint"))))));
  }

  // New coding-agent session defaults (prefs.default_session_access, synced across devices).
  function sessionDefaultsPanel() {
    const status = h("span", { class: "settings-status" });
    const groupName = `settings-session-access-${Date.now()}`;
    const modes = ["full_access", "read_only"];
    let current = defaultSessionAccess();
    const inputs = new Map();
    const choices = h("div", { class: "launch-access", role: "radiogroup", "aria-label": t("settings.session_defaults.access_label") },
      ...modes.map((mode) => {
        const radio = h("input", {
          type: "radio", name: groupName, value: mode, checked: mode === current,
          "data-default-session-access": mode,
          onchange: async () => {
            if (!radio.checked) return;
            const prev = current;
            current = mode;
            status.textContent = "";
            try {
              await saveDefaultSessionAccess(mode);
              status.textContent = t("toast.saved");
            } catch (err) {
              current = prev;
              const prevInput = inputs.get(prev);
              if (prevInput) prevInput.checked = true;
              status.textContent = err.message;
            }
          },
        });
        inputs.set(mode, radio);
        return h("label", { class: `launch-access-option ${mode === "full_access" ? "risky" : ""}`.trim() },
          radio,
          h("span", null,
            h("b", null, t(`tasks.launcher.access_${mode}_title`)),
            h("small", null, t(`tasks.launcher.access_${mode}_line`))));
      }));
    return h("section", { class: "panel settings-panel", "data-session-defaults": "" },
      h("div", { class: "panel-head" }, h("h3", null, t("settings.session_defaults.title")), status),
      h("p", { class: "settings-lead" }, t("settings.session_defaults.lead")),
      choices);
  }

  const projectOnly = (panels) => (hasProject ? panels : []);
  function remoteAccessSection() {
    const panel = remoteAccessPanel(ctx);
    panel.refresh();
    return panel.el;
  }
  const operator = (panels) => (isOrgAdmin ? panels : []);
  const sectionPanels = {
    common: [commonPanel],
    // Personal
    profile: profilePanels,
    account: [accountPanel],
    // Own Linux account for terminals: servers with sign-in only.
    environment: [linuxPanel, ...(!sessionInfo.local && sessionInfo.authenticated ? [terminalAccountPanel()] : [])],
    display: [appearancePanel(ctx.S.session?.user || "local")],
    uiTheme: [personalPaletteEditor.panel],
    homeFilter: projectOnly([homeFilterPanel(ctx)]),
    graph: [graphLayout],
    shortcuts: [editorPrefsPanel, shortcutPanel, shortcutGuidePanel, tagShortcutPanel],
    guidance: [guidancePanel],
    experimental: [experimentalPanel],
    plugins: [pluginsPanel(ctx)],
    notifications: [sessionNoticesPanel(ctx)],
    othersReviews: [othersReviewsPanel(ctx)],
    myProjects: [projectsListPanel(ctx)],
    agentAccess: [agentTokensPanel(ctx), inboxTokensPanel()],
    mobile: [mobilePanel],
    // Project (the "Just me" view of a page holds this person's values)
    markers: projectOnly([markerSettingsPanel(ctx, { registerSave, setDirty,
      readOnly: !ctx.S.session?.local && ctx.S.session?.project_permission !== "admin" })]),
    lines: projectOnly([linesPanel(ctx)]),
    schedules: projectOnly([schedulesPanel(ctx)]),
    projectAgents: projectOnly([projectAgentsPanel]),
    projectModelAccounts: projectOnly([projectModelAccountsPanel()]),
    agentRules: projectOnly([agentRulesPanel(ctx, "project")]),
    projectAssistant: projectOnly([projectAssistantPanel]),
    skills: projectOnly([skillsPanel]),
    worktrees: projectOnly([worktreesPanel]),
    assistant: projectOnly([assistantPanel]),
    personalAgents: projectOnly([
      sessionDefaultsPanel(),
      createLocalWorkerSettingsPanel({ api, copyText, toast: ctx.toast }),
      personalAgentsPanel,
    ]),
    personalAgentRules: projectOnly([agentRulesPanel(ctx, "personal")]),
    setupResources: projectOnly(setupResourcesPanels(ctx)),
    data: projectOnly([exportPanel, infoPanel]),
    sessionUploads: projectOnly([sessionUploadsPanel]),
    blackbox: projectOnly([blackboxPanel]),
    archiveProject: !demoProject && ctx.S.session?.project_permission === "admin" ? projectOnly([archivePanel(ctx)].filter(Boolean)) : [],
    deleteProject: !demoProject && ctx.S.session?.project_permission === "admin" ? projectOnly([deleteProjectPanel]) : [],
    trash: projectOnly([trashPanel(ctx)]),
    // Invite links need accounts: project admins on a server with sign-in.
    members: projectOnly(canInvite ? [renderMembersPanel(ctx)] : []),
    // Admin: organization
    admin: operator([adminPanel]),
    // Invite sign-up: the server lets only the owner change it.
    inviteSignup: !ctx.S.session?.local && ctx.S.session?.role === "owner" ? [renderInviteSignupSetting(ctx)] : [],
    projectStorage: operator([projectStoragePanel(ctx)]),
    allProjects: operator([projectsListPanel(ctx, { admin: true })]),
    // Admin: server
    health: operator([h("section", { class: "panel settings-panel settings-health-panel" }, setupHealthCard(ctx))]),
    serverEnv: operator([serverEnvironmentPanel()]),
    globalAssistant: operator([serverAssistantPanel(ctx, {
      onChange: (data, { saved = false } = {}) => {
        globalAssistant = data?.assistant || null;
        syncProjectAssistantInherited();
        syncPersonalAssistantInherited({ updateValues: false });
        if (saved) {
          loadEffective();
          loadAssistantConfig({ preserveDirty: true });
        }
      },
    })]),
    providers: operator([providersPanel]),
    gpu: operator([gpuPanel]),
    tunnel: operator([tunnelSection]),
    // Remote access: a local ARK (or the desktop app) becomes a small server.
    remoteAccess: operator(remoteAccessOffered({ local: ctx.S.session?.local, hostname: location.hostname })
      && !pairedDevice ? [remoteAccessSection()] : []),
    // This device
    app: desktopApp ? [appSettingsPanel()] : [],
    notifyPermission: [systemNotificationsPanel()],
    cache: [cachePanel()],
    remote: [createLocalWorkerSettingsPanel({ api, copyText, toast: ctx.toast }), remotePanel],
    about: [aboutPanel],
  };
  const tabMeta = {
    common: { label: t("settings.tab.common"), icon: "home", hint: t("settings.tab.common_hint") },
    profile: { label: t("settings.tab.profile"), icon: "user", hint: t("settings.tab.profile_hint") },
    display: { label: t("settings.tab.display"), icon: "sun", hint: t("settings.tab.display_hint") },
    notifications: { label: t("settings.tab.notifications"), icon: "inbox", hint: t("settings.tab.notifications_hint") },
    projects: { label: t("settings.tab.projects"), icon: "folder", hint: t("settings.tab.projects_hint") },
    tokens: { label: t("settings.tab.tokens"), icon: "key", hint: t("settings.tab.tokens_hint") },
    mobile: { label: t("settings.tab.mobile"), icon: "smartphone", hint: t("settings.tab.mobile_hint") },
    graphs: { label: t("settings.tab.graphs"), icon: "graph", hint: t("settings.tab.graphs_hint") },
    lines: { label: t("settings.tab.lines"), icon: "route", hint: t("lines.tab_hint") },
    schedules: { label: t("schedule.title"), icon: "clock", hint: t("schedule.tab_hint") },
    agents: { label: t("settings.tab.agents"), icon: "cpu", hint: t("settings.tab.agents_hint") },
    data: { label: t("settings.tab.data"), icon: "database", hint: t("settings.tab.data_group_hint") },
    trash: { label: t("trash.title"), icon: "trash", hint: t("trash.hint") },
    members: { label: t("settings.tab.members"), icon: "user", hint: t("settings.tab.members_hint") },
    resources: { label: t("settings.tab.resources"), icon: "settings", hint: t("settings.tab.resources_hint") },
    admin: { label: t("settings.tab.admin"), icon: "shield", hint: t("settings.tab.admin_hint") },
    storage: { label: t("settings.tab.storage"), icon: "folder", hint: t("settings.tab.storage_hint") },
    health: { label: t("settings.tab.health"), icon: "activity", hint: t("settings.tab.health_hint") },
    providers: { label: t("settings.tab.providers"), icon: "terminal", hint: t("settings.tab.providers_hint") },
    gpu: { label: t("settings.gpu.title"), icon: "cpu", hint: t("settings.tab.gpu_hint") },
    tunnel: { label: t("settings.tunnel.title"), icon: "link", hint: t("settings.tab.tunnel_hint") },
    remoteAccess: { label: t("settings.remote_access.title"), icon: "globe", hint: t("settings.tab.remote_access_hint") },
    app: { label: t("app.title"), icon: "monitor", hint: t("app.hint") },
    input: { label: t("settings.tab.input"), icon: "command", hint: t("settings.tab.input_hint") },
    plugins: { label: t("plugins.title"), icon: "puzzle", hint: t("plugins.hint") },
    browser: { label: t("settings.browser_scope"), icon: "globe", hint: t("settings.tab.browser_hint") },
    about: { label: t("about.title"), icon: "info", hint: t("about.hint") },
  };
  const scopes = visibleScopes({ hasProject, orgAdmin: isOrgAdmin, simpleMode });
  const tabs = SETTINGS_TABS
    .filter((tab) => isTabVisibleInMode(tab.id, simpleMode))
    .filter((tab) => tab.scope === "home" || tab.scope === "about" || scopes.includes(tab.scope))
    .map((tab) => ({ ...tab, ...tabMeta[tab.id],
      // Only what this person may change (and what has panels here).
      sections: visibleSections(tab.sections, ctx.S.session).filter((id) => sectionPanels[id]?.length),
      mine: (tab.mine || []).filter((id) => sectionPanels[id]?.length) }))
    // Categories without panels are dropped, so a browser never lists App.
    .filter((tab) => tab.sections.length || tab.mine.length);
  const graphTab = tabs.find((tab) => tab.sections.includes(GRAPH_SECTION))?.id;
  const scopeLabel = (scope) => t(`settings.scope.${scope}.label`);
  const projectName = project.name || t("common.untitled");

  // ------------------------------------------------------------ shell
  // Left: search, Common, then each scope as a heading with its categories,
  // About at the bottom.  Right: the category page (where it applies, title,
  // one line on what it holds, the project / "Just me" switch) and its
  // sections.  Typing in the search box shows every matching section of
  // every category instead.
  const shell = h("div", { class: "settings-shell" });
  // Both panes take focus (not in the Tab order) so PageUp/PageDown and the
  // arrow keys scroll them; they have no visible scrollbars.
  const nav = h("aside", { class: "settings-nav", "aria-label": t("settings.sections_aria"), tabindex: "-1" });
  const content = h("div", { class: "settings-content", tabindex: "-1" });
  const tabButtons = new Map();
  const tabCounts = new Map();
  const panes = new Map();
  const sectionEls = new Map();
  const viewSwitches = new Map();
  const activeViews = new Map();
  const searchInput = h("input", { class: "input settings-search-input", type: "search", "data-settings-search": "",
    placeholder: t("settings.search.placeholder"), "aria-label": t("settings.search.placeholder"), autocomplete: "off" });
  const searchEmpty = h("div", { class: "empty settings-search-empty", hidden: true });
  nav.append(h("div", { class: "settings-search" }, icon("search", "sm"), searchInput));
  // Common and About stand alone and keep their icon; the categories of a
  // scope sit indented under its heading, text only.
  const navItem = (tab, { withIcon = false } = {}) => {
    const count = h("span", { class: "settings-nav-count", hidden: true });
    const button = h("button", {
      class: "settings-nav-item", type: "button", "data-settings-tab": tab.id, "data-settings-scope": tab.scope,
      title: tab.hint, onclick: () => { clearSearch(); selectTab(tab.id); },
    }, withIcon ? icon(tab.icon, "sm") : null, h("span", { class: "settings-nav-label" }, tab.label), count);
    tabButtons.set(tab.id, button);
    tabCounts.set(tab.id, count);
    return button;
  };
  // Scope headings fold their categories (open by default); the choice is
  // kept in this browser.  The group of the open category always unfolds.
  const FOLD_KEY = "ark.settingsNavFolded";
  let foldState = {};
  try { foldState = JSON.parse(localStorage.getItem(FOLD_KEY) || "{}") || {}; } catch { foldState = {}; }
  if (Array.isArray(foldState) || typeof foldState !== "object") foldState = {};
  const isFolded = (key) => foldState[key] === true;
  const navGroups = new Map();
  const shownFolded = (key) => Boolean(navGroups.get(key)?.section.classList.contains("folded"));
  const foldGroup = (key, fold, remember = true) => {
    const group = navGroups.get(key);
    if (!group) return;
    group.section.classList.toggle("folded", fold);
    group.toggle.setAttribute("aria-expanded", fold ? "false" : "true");
    group.toggle.title = t(fold ? "settings.nav.expand" : "settings.nav.collapse");
    if (!remember) return;
    foldState[key] = fold;
    try { localStorage.setItem(FOLD_KEY, JSON.stringify(foldState)); } catch { /* storage unavailable */ }
  };
  for (const tab of tabs.filter((item) => item.scope === "home")) nav.appendChild(navItem(tab, { withIcon: true }));
  for (const scope of scopes) {
    const inScope = tabs.filter((tab) => tab.scope === scope);
    if (!inScope.length) continue;
    const toggle = h("button", { class: "settings-nav-group", type: "button", "aria-expanded": "true",
      "data-settings-group": scope, onclick: () => foldGroup(scope, !shownFolded(scope)) },
    icon(SCOPE_ICON[scope], "sm"),
    h("span", { class: "settings-nav-group-label", title: t(`settings.scope.${scope}.applies`) }, scopeLabel(scope),
      scope === "project" ? h("span", { class: "settings-nav-project" }, ` · ${projectName}`) : null),
    h("span", { class: "settings-nav-chevron" }, icon("chevron", "sm")));
    const items = h("div", { class: "settings-nav-items" });
    const section = h("div", { class: "settings-nav-section", "data-settings-scope": scope }, toggle, items);
    navGroups.set(scope, { section, toggle });
    for (const tab of inScope) items.appendChild(navItem(tab));
    nav.appendChild(section);
  }
  for (const key of navGroups.keys()) foldGroup(key, isFolded(key), false);
  // The nav scrolls on its own: at its top or bottom the wheel stops there
  // instead of scrolling the page (CSS overscroll-behavior does this where
  // supported; WebKit builds without it need this).
  nav.addEventListener("wheel", (event) => {
    if (event.ctrlKey || nav.scrollHeight <= nav.clientHeight + 1) return;
    const atTop = event.deltaY < 0 && nav.scrollTop <= 0;
    const atBottom = event.deltaY > 0 && nav.scrollTop + nav.clientHeight >= nav.scrollHeight - 1;
    if (atTop || atBottom) event.preventDefault();
  }, { passive: false });
  const navFoot = h("div", { class: "settings-nav-foot" });
  if (simpleMode) {
    navFoot.appendChild(h("div", { class: "settings-simple-hint", "data-settings-simple-hint": "1" },
      h("span", { class: "muted small" }, t("settings.simple_hidden_hint")),
      h("button", {
        class: "link settings-simple-switch",
        type: "button",
        onclick: () => setUiMode("full", ctx.S.session?.user || "local"),
      }, t("settings.simple_switch_full"))));
  }
  for (const tab of tabs.filter((item) => item.scope === "about")) navFoot.appendChild(navItem(tab, { withIcon: true }));
  navFoot.appendChild(settingsScopeLine(() => jump("app")));
  nav.appendChild(navFoot);

  // What a scope applies to, in the page header.
  const crumbText = (tab) => {
    if (tab.scope === "project") return `${scopeLabel("project")} · ${projectName}`;
    if (tab.scope === "personal") return `${scopeLabel("personal")} · ${serverName()}`;
    if (tab.scope === "home" || tab.scope === "about") return t("nav.settings");
    return scopeLabel(tab.scope);
  };
  // The project / "Just me" switch of a page with both views.
  function viewSwitch(tab) {
    const button = (view, label, hint) => h("button", {
      class: "settings-view-btn", type: "button", role: "tab", "data-settings-view": view, title: hint,
      onclick: () => setView(tab.id, view),
    }, h("b", null, label), h("small", null, hint));
    const projectBtn = button("project", t("settings.view.project"), t("settings.view.project_hint"));
    const mineBtn = button("mine", t("settings.view.mine"), t("settings.view.mine_hint"));
    // Which value wins, said once for both views.
    const note = h("p", { class: "settings-view-note", "data-settings-order": "" }, icon("layers", "sm"), t("settings.view.order"));
    const el = h("div", { class: "settings-views" },
      h("div", { class: "settings-view-tabs", role: "tablist", "aria-label": t("settings.view.label") }, projectBtn, mineBtn),
      note);
    const sync = () => {
      const view = activeViews.get(tab.id);
      for (const [btn, key] of [[projectBtn, "project"], [mineBtn, "mine"]]) {
        btn.classList.toggle("active", view === key);
        btn.setAttribute("aria-selected", view === key ? "true" : "false");
      }
    };
    return { el, sync };
  }
  for (const tab of tabs) {
    const hasViews = tab.sections.length > 0 && tab.mine.length > 0;
    if (hasViews) activeViews.set(tab.id, defaultView(ctx.S.session));
    const head = h("header", { class: "settings-page-head" },
      h("div", { class: "settings-crumb" }, icon(SCOPE_ICON[tab.scope] || "settings", "sm"), crumbText(tab)),
      h("div", { class: "settings-title-row" }, h("h1", { class: "settings-title" }, tab.label)),
      h("p", { class: "settings-desc" }, tab.hint));
    if (hasViews) {
      const control = viewSwitch(tab);
      viewSwitches.set(tab.id, control);
      head.appendChild(control.el);
    }
    const sectionList = [...tab.sections.map((id) => [id, "project"]), ...tab.mine.map((id) => [id, "mine"])];
    const paneBody = h("div", { class: "stack settings-pane-body" }, sectionList.map(([id, view]) => {
      const section = h("div", {
        class: id === GRAPH_SECTION ? "settings-section" : "stack settings-section",
        "data-settings-section": id, "data-settings-view": view,
        "data-ui-target": SECTION_UI_TARGETS[id] || undefined,
      }, ...sectionPanels[id]);
      markSection(section, id, tab, view);
      sectionEls.set(id, section);
      return section;
    }));
    const pane = h("div", { class: "settings-tab-pane", "data-settings-pane": tab.id }, head, paneBody);
    panes.set(tab.id, pane);
    content.appendChild(pane);
  }
  content.appendChild(searchEmpty);

  function setView(tabId, view) {
    if (!viewSwitches.has(tabId)) return;
    activeViews.set(tabId, view === "mine" ? "mine" : "project");
    viewSwitches.get(tabId).sync();
    const pane = panes.get(tabId);
    for (const section of pane.querySelectorAll("[data-settings-view]")) {
      if (section.classList.contains("settings-section")) section.classList.toggle("view-hidden", section.dataset.settingsView !== activeViews.get(tabId));
    }
    if (tabId === graphTab && activeViews.get(tabId) === "project") requestAnimationFrame(() => preview?._resize?.());
  }

  // Panels above the target load asynchronously and grow; keep the target in
  // place until they settle or the user starts scrolling on their own.
  let stopReveal = null;
  function revealSection(id) {
    stopReveal?.();
    const section = sectionEls.get(id);
    if (!section) return;
    const go = () => {
      if (section.isConnected && !section.closest(".hidden")) section.scrollIntoView({ block: "start", behavior: "instant" });
    };
    requestAnimationFrame(go);
    if (typeof ResizeObserver !== "function") return;
    const observer = new ResizeObserver(() => requestAnimationFrame(go));
    const events = ["wheel", "touchstart", "keydown", "pointerdown"];
    const stop = () => {
      observer.disconnect();
      clearTimeout(timer);
      for (const name of events) window.removeEventListener(name, stop, true);
      if (stopReveal === stop) stopReveal = null;
    };
    const timer = setTimeout(stop, 2500);
    for (const name of events) window.addEventListener(name, stop, { capture: true, passive: true });
    observer.observe(content);
    stopReveal = stop;
  }
  let activeTab = DEFAULT_SETTINGS_TAB;
  function selectTab(id, reveal = "", view = "") {
    stopReveal?.();
    activeTab = tabs.some((tab) => tab.id === id) ? id
      : (tabs.find((tab) => tab.id === DEFAULT_SETTINGS_TAB) || tabs[0]).id;
    if (view) setView(activeTab, view);
    syncSaveBar();
    for (const [key, button] of tabButtons) {
      const active = key === activeTab;
      button.classList.toggle("active", active);
      if (active) button.setAttribute("aria-current", "page");
      else button.removeAttribute("aria-current");
      if (active) {
        // The horizontal phone nav brings the active category into view
        // without scrolling the page.
        requestAnimationFrame(() => {
          if (nav.scrollWidth > nav.clientWidth + 4) {
            nav.scrollTo({ left: button.offsetLeft - nav.clientWidth / 2 + button.clientWidth / 2, behavior: "auto" });
          }
        });
      }
    }
    for (const [key, pane] of panes) pane.classList.toggle("hidden", key !== activeTab);
    const openTab = tabs.find((tab) => tab.id === activeTab);
    if (openTab && shownFolded(openTab.scope)) foldGroup(openTab.scope, false, false);
    try {
      localStorage.setItem("ark.settingsTab", activeTab);
      localStorage.setItem("ark.settingsScope", settingsTabScope(activeTab));
    } catch { /* ignore */ }
    if (activeTab === tabOfSection("mobile")) {
      maybeAutoPair();
      if (isMobileTabActive()) pollMobileOnce({ forceTunnel: true });
    } else {
      stopMobilePolling();
    }
    if (activeTab === tabOfSection("tunnel")) refreshTunnelSection();
    else tunnelPanel.stop();
    if (activeTab === graphTab) requestAnimationFrame(() => preview?._resize?.());
    if (reveal && panes.get(activeTab)?.contains(sectionEls.get(reveal))) revealSection(reveal);
  }

  // ------------------------------------------------------------ search
  // Matches the category name and description and everything a section
  // shows (titles, descriptions, labels, options), in the current language.
  const tabOf = new Map(tabs.flatMap((tab) => [...tab.sections, ...tab.mine].map((id) => [id, tab])));
  function runSearch() {
    const terms = searchTerms(searchInput.value);
    const searching = terms.length > 0;
    content.classList.toggle("searching", searching);
    nav.classList.toggle("searching", searching);
    if (!searching) {
      for (const section of sectionEls.values()) section.classList.remove("search-hidden");
      for (const count of tabCounts.values()) count.hidden = true;
      for (const button of tabButtons.values()) button.classList.remove("search-miss");
      searchEmpty.hidden = true;
      selectTab(activeTab);
      return;
    }
    let total = 0;
    const perTab = new Map();
    for (const [id, section] of sectionEls) {
      const tab = tabOf.get(id);
      const scopeText = tab.scope === "home" || tab.scope === "about" ? "" : scopeLabel(tab.scope);
      const text = `${scopeText} ${tab.label} ${tab.hint} ${section.textContent}`;
      const hit = matchesSearch(text, terms);
      section.classList.toggle("search-hidden", !hit);
      if (hit) { perTab.set(tab.id, (perTab.get(tab.id) || 0) + 1); total += 1; }
    }
    for (const [key, pane] of panes) pane.classList.toggle("hidden", !perTab.get(key) || key === "common");
    for (const [key, count] of tabCounts) {
      const n = key === "common" ? 0 : perTab.get(key) || 0;
      count.hidden = !n;
      count.textContent = String(n);
      tabButtons.get(key)?.classList.toggle("search-miss", !n);
    }
    total -= perTab.get("common") || 0;
    searchEmpty.hidden = total > 0;
    searchEmpty.textContent = t("settings.search.none", { query: searchInput.value.trim() });
  }
  function clearSearch() {
    if (!searchInput.value) return;
    searchInput.value = "";
    runSearch();
  }
  searchInput.addEventListener("input", runSearch);
  searchInput.addEventListener("keydown", (event) => {
    if (event.key === "Escape" && searchInput.value) { event.preventDefault(); event.stopPropagation(); clearSearch(); }
  });

  // ------------------------------------------------------------ start
  // Old section ids (?settings=mobile, a remembered "gpu") open the category
  // that holds the section now, in the right view, scrolled to the section.
  let revealId = "";
  let startView = "";
  const pickTab = (id) => {
    const resolved = resolveSettingsTab(id);
    if (!resolved || !tabs.some((tab) => tab.id === resolved.tab)) return false;
    activeTab = resolved.tab;
    revealId = resolved.section;
    startView = resolved.view || "";
    return true;
  };
  const link = settingsLink(location.search, location.hash);
  try { pickTab(localStorage.getItem("ark.settingsTab")); } catch { /* ignore */ }
  // ?settings=<id> or #/settings/<id> (older ids included).
  if (link.id && !pickTab(link.id)) { activeTab = DEFAULT_SETTINGS_TAB; revealId = ""; startView = ""; }
  // A scope link without an id (?scope=admin) opens that scope's first
  // category unless the remembered one is already in it.
  if (link.scope && !link.id && settingsTabScope(activeTab) !== link.scope) {
    const first = tabs.find((tab) => tab.scope === link.scope);
    if (first) { activeTab = first.id; revealId = ""; startView = ""; }
  }
  content.prepend(saveBar);
  shell.append(nav, content);
  page.appendChild(shell);
  // Wide layouts: the page does not scroll; the nav and the content are two
  // panes that scroll on their own, filling the height left below the top
  // bar.  Narrow viewports or narrow 3-column workbench center panes (< 640px)
  // keep the horizontal nav and the page scroll.
  const WIDE = "(min-width: 901px)";
  const MIN_PANES_WIDTH = 640;
  let fitRaf = 0;
  let pageResizeObserver = null;
  function fitShell() {
    if (!shell.isConnected) {
      window.removeEventListener("resize", scheduleFitShell);
      pageResizeObserver?.disconnect();
      pageResizeObserver = null;
      return;
    }
    const pageWidth = page.clientWidth || host.clientWidth || window.innerWidth;
    const wide = Boolean(window.matchMedia?.(WIDE).matches) && pageWidth >= MIN_PANES_WIDTH;
    page.classList.toggle("settings-panes", wide);
    if (!wide) { shell.style.removeProperty("height"); return; }
    const root = document.documentElement;
    const css = getComputedStyle(root);
    const bottom = (parseFloat(css.getPropertyValue("--wb-status-h")) || 0) + (parseFloat(css.getPropertyValue("--wb-bottom-h")) || 0);
    const top = shell.getBoundingClientRect().top + root.scrollTop;
    let height = Math.max(320, Math.floor(window.innerHeight - top - bottom - 8));
    shell.style.height = `${height}px`;
    // Whatever still overflows the window (padding below the page) comes off.
    const over = root.scrollHeight - root.clientHeight;
    if (over > 0) shell.style.height = `${Math.max(320, height - over)}px`;
  }
  const scheduleFitShell = () => {
    if (fitRaf) return;
    fitRaf = requestAnimationFrame(() => { fitRaf = 0; fitShell(); });
  };
  window.addEventListener("resize", scheduleFitShell);
  if (typeof ResizeObserver === "function") {
    pageResizeObserver = new ResizeObserver(scheduleFitShell);
    pageResizeObserver.observe(page);
  }
  requestAnimationFrame(fitShell);
  for (const tabId of viewSwitches.keys()) setView(tabId, activeViews.get(tabId));
  shellReady = true;
  selectTab(activeTab, revealId, startView);
  host.appendChild(page);
  if (activeTab === tabOfSection("mobile")) {
    maybeAutoPair();
    scheduleMobilePoll();
  }
  fitShell();
  loadEffective();
  // A change from elsewhere repaints this page only when the data it was
  // built from changed and nothing is unsaved (settings-sync-model.js).
  const shownKey = settingsViewKey(ctx.S);
  ctx.settingsPage = {
    mounted: () => page.isConnected,
    shownKey,
    dirty: () => [...saveSources.values()].some((source) => source.dirty),
  };

  // ------------------------------------------------------------ preview graph
  async function reloadPreviewData() {
    try {
      previewData = await api.graph({ limit: 40, context: 0 });
      if (!previewHost.isConnected) return;
      if (preview) { preview.destroy(); preview = null; }
      clear(previewHost);
      if (!previewData.nodes.length) {
        previewHost.appendChild(h("div", { class: "empty sm" }, t("map.empty")));
        return;
      }
      preview = new GraphView(previewHost, {
        physics: personalGraphDraft,
        arrows: personalArrowsDraft,
        persistLayout: false,
        onSelect: (node, dbl, event) => { if (node?.uid) ctx.openUnit(node.uid, event ? { x: event.clientX, y: event.clientY } : null); },
      });
      ctx.trackGraph(preview);
      preview.setData(previewData.nodes, previewData.edges, { layout: "force" });
    } catch (err) {
      clear(previewHost);
      previewHost.appendChild(h("div", { class: "empty sm" }, err.message));
    }
  }
  setTimeout(reloadPreviewData, 20);
}

// Renders localized "Key: Value" / "键：值" lines as a structured .settings-kv grid.
function renderKvLines(host, lines) {
  clear(host);
  const kv = h("div", { class: "settings-kv" });
  const footnotes = [];
  let hasKv = false;
  for (const line of lines) {
    const text = String(line || "").trim();
    if (!text) continue;
    const match = /^([^:：]+)[：:]\s*(.+)$/.exec(text);
    if (match) {
      hasKv = true;
      kv.append(
        h("span", { class: "settings-kv-k" }, match[1]),
        h("span", { class: "settings-kv-v mono" }, match[2]),
      );
    } else {
      footnotes.push(h("div", { class: "settings-footnote" }, icon("info", "sm"), h("span", null, text)));
    }
  }
  if (hasKv) host.appendChild(kv);
  for (const fn of footnotes) host.appendChild(fn);
}

// Translates a dynamic key, falling back to the raw value when no key exists.
function labelOr(key, fallback) {
  const text = t(key);
  return text === key ? fallback : text;
}

// Splits a translated sentence on {name} placeholders and inserts DOM nodes.
function tNodes(key, nodes) {
  return t(key).split(/(\{\w+\})/).map((part) => {
    const match = /^\{(\w+)\}$/.exec(part);
    return match && match[1] in nodes ? nodes[match[1]] : part;
  }).filter((part) => part !== "");
}

function formatPhysicsInput(key, value) {
  if (key === "gravity") return Number(value).toFixed(5);
  if (key === "damping") return Number(value).toFixed(2);
  return String(Math.round(value));
}

// Settings -> Mobile: the Android app.  The server
// resolves the APK of the latest GitHub release (never the browser: GitHub
// rate-limits shared IPs) and sends their URLs and QR codes; without an
// absolute URL (an older server, a failed request) the release page is used.
const RELEASE_PAGE = "https://github.com/MasterYip/ARK-Studio/releases/latest";

function androidAppsBox(onLoad = null) {
  const box = h("div", { class: "android-apps" });
  // Labels are keys so they resolve on every render (language switch re-renders).
  const cards = [
    ["native", "settings.android.native_title", "settings.android.native_desc"],
  ];
  const render = (apps) => {
    clear(box);
    for (const [key, titleKey, descKey] of cards) {
      const app = apps?.[key] || {};
      const url = /^https:\/\//.test(app.url || "") ? app.url : RELEASE_PAGE;
      const direct = Boolean(app.direct) && url === app.url;
      const qr = app.qr_svg && url === app.url ? h("div", { class: "android-app-qr" }) : null;
      // The SVG is generated by the server's QR encoder from the URL above.
      if (qr) qr.innerHTML = app.qr_svg;
      box.appendChild(h("div", { class: "android-app-card" },
        h("div", { class: "android-app-head" }, icon("smartphone", "sm"), h("b", null, t(titleKey))),
        h("p", { class: "android-app-desc" }, t(descKey)),
        qr ? h("details", { class: "android-app-qr-fold" },
          h("summary", null, icon("qr", "sm"), t("settings.android.scan_qr")), qr) : null,
        h("div", { class: "android-app-foot" },
          h("span", { class: "muted" }, app.version
            ? t("settings.android.from_release_version", { version: app.version })
            : t("settings.android.from_release")),
          h("a", { class: "btn sm", href: url, target: "_blank", rel: "noopener noreferrer",
            title: direct ? t("settings.android.download_file", { file: app.file || url.split("/").pop() }) : url },
          icon(direct ? "download" : "external", "sm"),
          t(direct ? "settings.android.download_apk" : "settings.android.open_release")))));
    }
  };
  render(null);
  const all = { native: { available: true } };
  api.mobileApps().then((data) => { render(data.apps); onLoad?.(all); }).catch(() => { render(null); onLoad?.(all); });
  return box;
}

// Settings › About: the institutions behind ARK (same logos as the website).
const AFFILIATIONS = [
  { key: "rp", logo: "roboparty", url: "https://lab.roboparty.com/", ar: "1320/254", h: 22 },
  { key: "hit", logo: "hit", url: "https://www.hit.edu.cn/", ar: "2914/678", h: 26 },
  { key: "sii", logo: "sii", url: "https://www.sii.edu.cn/", ar: "285.364/80", h: 26 },
  { key: "sftr", logo: "sftr", url: "", ar: "262.1774/96.8297", h: 17 },
];

function aboutAffiliations() {
  return h("div", { class: "settings-about-affil", "data-about-affiliations": "" },
    h("h4", null, t("about.affiliations")),
    h("ul", null, AFFILIATIONS.map((a) => {
      const name = t(`about.af.${a.key}`);
      const logo = h("span", {
        class: "affil-logo", "aria-hidden": "true",
        style: { "--ar": a.ar, "--h": `${a.h}px`, WebkitMaskImage: `url(./brand/logos/${a.logo}.svg)`, maskImage: `url(./brand/logos/${a.logo}.svg)` },
      });
      const inner = [logo, h("span", { class: "affil-name" }, name)];
      return h("li", null, a.url
        ? h("a", { class: "affil-card", href: a.url, target: "_blank", rel: "noopener noreferrer", title: name }, ...inner)
        : h("div", { class: "affil-card", role: "img", "aria-label": name }, ...inner));
    })));
}
