/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

import "../document-renderer/compat.js";
import { GraphView, graphLayoutOf } from "../../web/js/graph.js";
import { h, clear } from "../../web/js/dom.js";
import { api, setRendererMediaResolver } from "../../web/js/api.js";
import { ensureLang, setLang, t } from "../../web/js/i18n.js";
import { icon } from "../../web/js/icons.js";
import { toast } from "../../web/js/components.js";
import { mapPage } from "../../web/js/views/map-page.js";
import { setActiveGraphDisplay } from "../../web/js/mind-settings.js";
import { resolveAppearance } from "../../web/js/appearance-overrides.js";
import { applyProjectPalette, setDisplayPrefs } from "../../web/js/appearance.js";
import { setMarkerGroups } from "../../web/js/markers.js";
import { applyPresence, resetPresence, setPresenceEnabled } from "../../web/js/presence.js";
import { syncRevealNotice } from "../../web/js/locate-map.js";
import { graphDisplayRows } from "../../web/js/graph-display-panel.js";
import {
    normalizeGraphDisplay, resolveGraphDisplay, setGraphDisplayValue, clearGraphDisplayTab,
} from "../../web/js/graph-display.js";
import { S } from "../../web/js/state.js";

function localMediaUrl(url) {
    if (typeof url !== "string") return null;
    const ref = /^media:(\d{1,18})(?:@[^\s#]*)?$/i.exec(url);
    const path = /^\/?api\/media\/(project\/)?(\d{1,18})\/raw(?:[?#].*)?$/.exec(url);
    if (!ref && !path) return null;
    const scope = path?.[1] ? "project" : "unit", id = ref ? ref[1] : path[2];
    return location.origin + "/assets/force/inline/" + scope + "/" + id;
}
setRendererMediaResolver(localMediaUrl);

function localNode(node) {
    const normalized = {...node};
    for (const key of ["image","image_url","thumb_url","poster_url","raw_url"]) {
        const url = localMediaUrl(node[key]);
        if (url) normalized[key] = url;
    }
    if (Array.isArray(node.media)) normalized.media = node.media.map(item => {
        const media = {...item};
        for (const key of ["url","raw_url","thumb_url","poster_url"]) {
            const local = localMediaUrl(item[key]);
            if (local) media[key] = local;
        }
        // A file/remote metadata URL can still have a first-party downloaded image attachment.
        const local = localMediaUrl(item.raw_url);
        if (item.is_image && local) media.url = local;
        return media;
    });
    return normalized;
}
import "./flex-gap.js";
import { editingOptions, receiveOperation } from "./graph-edits.js";
import { mapFilters } from "./filters.js";

const root = document.getElementById("map-content");
let view, key, generation = 0, saveTimer, located, panelEl, displayController, lastBackEnabled = false;
let projectDisplay = {}, personalDisplayDraft = {}, currentReadOnly = false;
const activityByDays = new Map();
const activityWaiters = new Map();
function activity(days, reply) {
    activityByDays.set(days,reply);
    activityWaiters.get(days)?.(reply);
    activityWaiters.delete(days);
}
function loadActivity(days) {
    if (activityByDays.has(days)) return Promise.resolve(activityByDays.get(days));
    return new Promise(resolve => { activityWaiters.set(days,resolve); emit("activity",{days}); });
}
function clearActivity() {
    for (const resolve of activityWaiters.values()) resolve(null);
    activityWaiters.clear();
    activityByDays.clear();
}

const emit = (type, fields = {}) => window.ArkForce.postMessage(JSON.stringify({type, ...fields}));
const uid = node => node?.uid || "";

function hasBackOverlay() {
    if (document.querySelector("#overlay-root .modal-backdrop")) return true;
    if (document.querySelector("[data-multi-inspector]")) return true;
    if (filters.visible()) return true;
    if (displayController?.isOpen()) return true;
    if (document.querySelector(".context-menu")) return true;
    if (document.querySelector(".graph-activity-menu:not(.hidden), .graph-edge-filter:not(.hidden), .graph-help:not(.hidden)")) return true;
    if (view?._view3d) return true;
    return false;
}

function syncBackEnabled() {
    const enabled = hasBackOverlay();
    if (enabled === lastBackEnabled) return;
    lastBackEnabled = enabled;
    emit("backState", {enabled});
}

const overlayObserver = typeof MutationObserver === "function" ? new MutationObserver(syncBackEnabled) : null;
if (overlayObserver) {
    const overlayRoot = document.getElementById("overlay-root");
    if (overlayRoot) overlayObserver.observe(overlayRoot, {childList:true});
    overlayObserver.observe(document.body, {childList:true});
}

function updateMapHeader(geometry) {
    const page = root.querySelector(".page");
    if (!page) return;
    const countEl = page.querySelector(".toolbar > .count");
    if (countEl) countEl.textContent = `${geometry.total ?? geometry.nodes.length} ${t("overview.stats.total")}`;
    const toolbar = page.querySelector(".toolbar");
    if (toolbar) {
        let pill = toolbar.querySelector(".apk-context-pill");
        if (S.filters.context) {
            if (!pill) {
                pill = h("span", {class:"pill apk-context-pill", title:t("map.context")}, t("map.context_on"));
                const hint = toolbar.querySelector(".muted");
                if (hint) toolbar.insertBefore(pill, hint);
                else toolbar.appendChild(pill);
            }
        } else if (pill) {
            pill.remove();
        }
    }
    if (panelEl) syncRevealNotice(filters.ctx, panelEl);
}

const filters = mapFilters(filtered => {
    updateMapHeader(filtered);
    if (!view) return;
    view.setData(filtered.nodes, filtered.edges, {
        selected: view.selectedId ?? null,
        layout: view.layout,
        preserveCamera: true,
    });
    view._draw();
    syncBackEnabled();
}, (type, fields) => {
    emit(type, fields);
    if (type === "filtersOpen") syncBackEnabled();
});

function attachDisplayPanel(graph) {
    if (!graph.tools) return null;
    const tabs = ["general", "force", "mind"];
    let activeTab = "general";
    let saveTimerId = 0;
    const menu = h("div", {class:"apk-display-menu hidden", role:"dialog", "aria-label":t("settings.graphs.tabs_label")});
    const btn = h("button", {
        class:"graph-display-btn", type:"button", "aria-expanded":"false",
        title:t("settings.graphs.tabs_label"), "aria-label":t("settings.graphs.tabs_label"),
        onclick:() => toggle(),
    }, icon("layers", "sm"));
    const anchor = graph.activityBtn || graph.tools.querySelector(".graph-edge-filter-btn");
    if (anchor?.nextSibling) graph.tools.insertBefore(btn, anchor.nextSibling);
    else graph.tools.appendChild(btn);
    graph.host.appendChild(menu);

    const applyLive = () => {
        const resolved = resolveGraphDisplay(projectDisplay, personalDisplayDraft);
        const mind = setActiveGraphDisplay(resolved.values);
        setPresenceEnabled(mind.agentPresence, {load:false});
        if (graph.layout === "mind") graph._applyLayout?.(false);
        else graph._draw?.();
        return resolved;
    };

    const scheduleSave = () => {
        if (currentReadOnly) return;
        clearTimeout(saveTimerId);
        saveTimerId = setTimeout(() => {
            const payload = Object.keys(personalDisplayDraft).length ? personalDisplayDraft : null;
            api.updateMe({prefs:{appearance:{graph_display:payload}}}).catch(err => toast(err.message, "err"));
        }, 350);
    };

    function paint() {
        if (menu.classList.contains("hidden")) return;
        clear(menu);
        const resolved = resolveGraphDisplay(projectDisplay, personalDisplayDraft);
        const tabBar = h("div", {class:"segmented apk-display-tabs", role:"tablist"},
            tabs.map(id => h("button", {
                class:`seg-btn ${activeTab === id ? "on" : ""}`.trim(),
                type:"button", role:"tab", "aria-selected":String(activeTab === id),
                "data-display-tab":id,
                onclick:() => { activeTab = id; paint(); },
            }, t(`settings.graphs.tab.${id}`))));
        const rows = graphDisplayRows({
            tab: activeTab,
            value: k => resolved.values[activeTab]?.[k],
            source: k => resolved.source[activeTab]?.[k] || "default",
            onChange: (k, v) => {
                personalDisplayDraft = setGraphDisplayValue(personalDisplayDraft, activeTab, k, v);
                applyLive();
                rows.sync();
                scheduleSave();
            },
            onReset: k => {
                personalDisplayDraft = setGraphDisplayValue(personalDisplayDraft, activeTab, k, undefined);
                applyLive();
                rows.sync();
                scheduleSave();
            },
        });
        rows.sync();
        const resetTabBtn = personalDisplayDraft[activeTab] ? h("button", {
            class:"ghost-btn sm", type:"button",
            onclick:() => {
                personalDisplayDraft = clearGraphDisplayTab(personalDisplayDraft, activeTab);
                applyLive();
                paint();
                scheduleSave();
            },
        }, t("settings.override.reset")) : null;
        menu.append(
            h("div", {class:"graph-edge-filter-head"},
                h("b", null, t("settings.graphs.tabs_label")),
                h("div", {class:"row tight"},
                    resetTabBtn,
                    h("button", {class:"icon-btn", type:"button", title:t("action.close"), onclick:() => toggle(false)}, icon("x", "sm")))),
            tabBar,
            h("div", {class:"apk-display-rows"}, ...rows.elements));
    }

    function toggle(force = null) {
        const show = force === null ? menu.classList.contains("hidden") : Boolean(force);
        if (show) {
            graph._toggleEdgeFilter?.(false);
            graph._activity?.toggleMenu?.(false);
            graph._toggleHelp?.(false);
        }
        menu.classList.toggle("hidden", !show);
        btn.classList.toggle("on", show);
        btn.setAttribute("aria-expanded", String(show));
        if (show && graph.tools) menu.style.top = `${graph.tools.offsetTop + graph.tools.offsetHeight + 6}px`;
        paint();
        syncBackEnabled();
    }

    const onOutside = event => {
        if (menu.classList.contains("hidden")) return;
        if (menu.contains(event.target) || btn.contains(event.target)) return;
        toggle(false);
    };
    document.addEventListener("pointerdown", onOutside, true);

    return {
        isOpen:() => !menu.classList.contains("hidden"),
        close:() => { if (!menu.classList.contains("hidden")) { toggle(false); return true; } return false; },
        refresh:() => { if (!menu.classList.contains("hidden")) paint(); },
        destroy() {
            clearTimeout(saveTimerId);
            document.removeEventListener("pointerdown", onOutside, true);
            menu.remove();
            btn.remove();
        },
    };
}

function snapshot() {
    if (!view) return null;
    const orbit = view._view3d;
    const state = {layout:view.layout, zoom:view.zoom, pan:{...view.pan}};
    if (orbit?.ready) state.three = {
        theta:orbit.view.theta, phi:orbit.view.phi, radius:orbit.view.radius,
        target:orbit.view.target.toArray(), count:orbit.sim?.n || 0, fov:orbit.camera.fov
    };
    return state;
}
function saveCamera() {
    clearTimeout(saveTimer);
    // Wheel and toolbar actions may ease the camera after the last event.
    saveTimer = setTimeout(() => { if (view) emit("camera", {camera:snapshot()}); }, 420);
}
for (const type of ["pointerup","wheel","change","click","keyup"]) {
    root.addEventListener(type, saveCamera, {passive:true});
}

function restoreCamera(camera) {
    if (!camera || !Number.isFinite(camera.zoom) || !Number.isFinite(camera.pan?.x) || !Number.isFinite(camera.pan?.y)) return;
    view.zoom = Math.min(3.2, Math.max(.18, camera.zoom));
    view.pan = {x:camera.pan.x, y:camera.pan.y};
    view._draw();
}

function scene(data) {
    const nodes = (data.nodes || []).map(localNode);
    // Topic and local graphs can name endpoints by unit UID or numeric ID. The browser graph
    // compares JS Map keys strictly; resolve to the original unit ID without reordering the data.
    const ids = new Map();
    for (const node of nodes) {
        if (node.id == null) node.id = node.uid;
        ids.set(String(node.uid), node.id);
        ids.set(String(node.id), node.id);
    }
    const edges = [];
    for (const edge of data.edges || []) {
        const source = ids.get(String(edge.source)), target = ids.get(String(edge.target));
        if (source != null && target != null) edges.push({...edge, source, target});
    }
    // The project map passes the snapshot through mapFilters (GraphFilterIndex). It supplies
    // displayed degree (dot radius & label priority) and powers the full filter rail.
    // Topic graphs pass their members directly, preserving the topic’s ordering and metadata.
    const layout = data.compact ? {nodes, edges, total:nodes.length, context_count:0} : filters.setup(data, nodes, edges);
    return {...layout, selected:ids.get(String(data.selected || "")) ?? null};
}

function createGraph(data, geometry, physics, arrows) {
    let host = h("div",{class:"graph-host"});
    const panel = h("div",{class:"graph-panel", dataset:data.compact ? {} : {mapGraph:"1"}},host);
    panelEl = panel;
    const mapContext = {readOnly:!!data.readOnly,S:{view:"graph", units:geometry.nodes, total:geometry.total ?? geometry.nodes.length, filters:{context:!!S.filters.context}},
        openAssistant:() => emit("checks"), openCreate:() => emit("newClaim"),
        setView:value => { if (value === "list" || value === "gantt") emit(value); }};
    root.replaceChildren(data.compact ? panel : mapPage(mapContext, panel));
    const live = () => view;
    const graph = new GraphView(host, {
        ...editingOptions(data, geometry, live, emit, {
            clearFilters:() => filters.ctx.clearFilters(),
            clearMapReveal:() => filters.clearReveal(),
        }),
        layout:graphLayoutOf(data.layout), persistLayout:false, readOnly:!!data.readOnly, activity:true, mapGraph:!data.compact,
        onDimensionChange:three => { emit("dimension",{three}); syncBackEnabled(); },
        onLayoutChange:layout => { emit("layout",{layout}); saveCamera(); },
        loadActivityData:loadActivity,
        showSteps:!!data.compact, edgeLabels:!!data.compact,
        cameraKey:data.key, edgeFilterKey:"ark.edgeFilter.v1:" + (data.key || "android-map"),
        physics, arrows, relations:(data.vocab?.relations || []).map(item => typeof item === "string" ? item : item.id),
        onSelect:(node, dbl) => emit(dbl ? "open" : "select",{uid:uid(node),kind:node?.type}),
        onOpenTopic:node => emit("topic",{uid:uid(node)}),
        onOpenEditor:data.readOnly ? undefined : node => emit("edit",{uid:uid(node)}),
        onHistory:node => emit("history",{uid:uid(node)}),
        onExportBundle:(uids,depth) => emit("export",{uids,depth}),
        onError:error => emit("error",{message:String(error?.message || error)}),
        isInspectorOpen:() => false
    });
    if (!data.compact) {
        displayController = attachDisplayPanel(graph);
        updateMapHeader(geometry);
    } else {
        displayController = null;
    }
    return graph;
}

async function render(data) {
    const ticket = ++generation;
    const lang = data.lang?.startsWith("zh") ? "zh" : "en";
    await ensureLang(lang);
    if (ticket !== generation) return;
    setLang(lang);
    currentReadOnly = !!data.readOnly;
    projectDisplay = normalizeGraphDisplay(data.settings?.graph_display);
    personalDisplayDraft = normalizeGraphDisplay(data.personalAppearance?.graph_display);
    const effective = resolveAppearance(data.settings, data.personalAppearance);
    const physics = data.physics || data.graphPhysics || effective.graph;
    const arrows = data.arrows || effective.arrows;
    const display = data.display?.values || data.display || effective.graph_display.values;
    document.documentElement.dataset.theme = data.dark ? "dark" : "light";
    if (data.displayPrefs) setDisplayPrefs(data.displayPrefs, {announce:false});
    applyProjectPalette(effective.palette);
    const mind = setActiveGraphDisplay(display);
    setPresenceEnabled(mind.agentPresence, {load:false});
    setMarkerGroups(data.settings?.markers);
    const geometry = scene(data);
    const id = JSON.stringify([data.key || "", !!data.compact, !!data.readOnly, lang]);
    const fresh = !view || key !== id;
    if (fresh) {
        if (displayController) { displayController.destroy(); displayController = null; }
        if (view) view.destroy();
        resetPresence(); clearActivity(); key = id; located = null;
        view = createGraph(data, geometry, physics, arrows);
    } else {
        view.setPhysics(physics);
        view.setArrows(arrows);
        displayController?.refresh();
        if (!data.compact) updateMapHeader(geometry);
    }
    if (data.activity) activity(7,data.activity);
    if (data.presence) applyPresence(data.presence);
    // Delayed settings / data replies cannot reset a layout the person just chose locally.
    const layout = fresh ? graphLayoutOf(data.layout) : view.layout;
    view.setData(geometry.nodes, geometry.edges, {selected:geometry.selected, layout, preserveCamera:!fresh});
    if (fresh && data.camera && (!data.camera.layout || data.camera.layout === layout)) restoreCamera(data.camera);
    if (data.locate && data.locate !== located && view.locate(data.locate)) {
        located = data.locate;
        saveCamera();
    }
    view._draw();
    emit("dimension", {three: Boolean(view && view._view3d)});
    syncBackEnabled();
    requestAnimationFrame(() => {
        if (ticket === generation) emit("painted");
    });
}

window.arkForce = {
    render:data => render(data).catch(error => emit("error",{message:String(error?.stack || error)})),
    locate:ref => { const found = view?.locate(ref); saveCamera(); return !!found; },
    fit:() => { view?.fit({animate:true}); saveCamera(); },
    exitThreeD:() => {
        if (view?._view3d) {
            if (typeof view.set3D === "function") view.set3D(false);
            else if (typeof view.setThreeD === "function") view.setThreeD(false);
            if (view._view3d) { view._view3d.destroy?.(); view._view3d = null; }
            emit("dimension", {three:false});
            syncBackEnabled();
            return true;
        }
        emit("dimension", {three:false});
        syncBackEnabled();
        return false;
    },
    setLayout:layout => {
        if (!view || !["force","mind","node","timeline"].includes(layout) || view.layout === layout) return;
        view.setLayout(layout);
        emit("layout",{layout});
        saveCamera();
    },
    openFilters:() => { filters.open(); syncBackEnabled(); return filters.visible(); },
    closeFilters:() => { const closed = filters.close(); syncBackEnabled(); return closed; },
    toggleFilters:() => { const open = filters.toggle(); syncBackEnabled(); return open; },
    filterCount:() => filters.count(),
    presence:data => { if (data) applyPresence(data); },
    back:() => {
        const modals = document.querySelectorAll("#overlay-root .modal-backdrop");
        if (modals.length) {
            const top = modals[modals.length - 1];
            const closeBtn = top.querySelector(".modal-close, .icon-btn, button.ghost");
            if (closeBtn) closeBtn.click();
            else top.remove();
            syncBackEnabled();
            return true;
        }
        const multiClose = document.querySelector("[data-multi-inspector] .drawer-close");
        if (multiClose) {
            multiClose.click();
            syncBackEnabled();
            return true;
        }
        if (filters.close()) {
            syncBackEnabled();
            return true;
        }
        if (displayController?.close()) {
            syncBackEnabled();
            return true;
        }
        const contextMenu = document.querySelector(".context-menu");
        if (contextMenu) {
            contextMenu.remove();
            syncBackEnabled();
            return true;
        }
        let closedPopover = false;
        if (view?._activity && document.querySelector(".graph-activity-menu:not(.hidden)")) {
            view._activity.toggleMenu(false);
            closedPopover = true;
        }
        if (document.querySelector(".graph-edge-filter:not(.hidden)")) {
            view?._toggleEdgeFilter?.(false);
            closedPopover = true;
        }
        if (document.querySelector(".graph-help:not(.hidden)")) {
            view?._toggleHelp?.(false);
            closedPopover = true;
        }
        if (closedPopover) {
            syncBackEnabled();
            return true;
        }
        const orbit = view?._view3d;
        if (!orbit) {
            syncBackEnabled();
            return false;
        }
        if (!orbit.settingsEl.classList.contains("hidden")) orbit._closeSettings();
        else view.set3D(false);
        syncBackEnabled();
        return true;
    },
    snapshot, activity, receive:receiveOperation,
    dispose:() => {
        ++generation;
        clearTimeout(saveTimer);
        clearActivity();
        filters.destroy();
        displayController?.destroy();
        displayController = null;
        view?.destroy();
        view = null;
        panelEl = null;
        root.replaceChildren();
        syncBackEnabled();
    },
};
emit("ready");
