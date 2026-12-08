/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

import "./flex-gap.js";
import { resolveAppearance } from "../../web/js/appearance-overrides.js";
import { applyProjectPalette, setDisplayPrefs } from "../../web/js/appearance.js";
import { gpuResourcesPanel } from "../../web/js/gpu-panel.js";
import "../document-renderer/compat.js";
import {resourcesGraphPanel} from "../../web/js/resources-view.js";
import {h} from "../../web/js/dom.js";
import {icon} from "../../web/js/icons.js";
import {ensureLang, setLang, t} from "../../web/js/i18n.js";

const root = document.getElementById("resources-content");
const emit = (type, fields = {}) => window.ArkForce.postMessage(JSON.stringify({type, ...fields}));
const VALID_DEVICE_KINDS = new Set(["ark", "gpu-server", "host", "compute", "phone", "git-host", "group"]);
const VALID_STATES = new Set(["online", "offline", "stale", "unknown"]);
const LIBRARY_KINDS = ["repository", "task_space", "storage", "database", "environment", "compute", "worktree"];
let panel, pending, first, gpu, gpuDetails, inventoryBtn, version = 0, lastSeq = null;
const tasks = [];
const host = {
    active:true,
    painted:() => emit("resourcesPainted"),
    read() {
        if (first) {
            const payload = first;
            first = null;
            return Promise.resolve(payload);
        }
        return new Promise((resolve,reject) => {
            pending = {resolve,reject};
            emit("resourcesRefresh");
        });
    }
};
function action(cls, glyph, label, event) {
    return h("button", {class:cls, type:"button", onclick:() => emit(event)}, icon(glyph,"sm"), t(label));
}
function graphFromInventory(inventory) {
    const hosts = Array.isArray(inventory?.hosts) ? inventory.hosts.filter(Boolean) : [];
    const devices = [];
    const resources = [];
    const connections = [];
    const seenDevices = new Set();
    const seenLinks = new Set();
    let arkId = "";

    const addLink = (source, target, kind, label, state) => {
        if (!source || !target || source === target) return;
        const id = `${source}|${target}|${kind}`;
        if (seenLinks.has(id)) return;
        seenLinks.add(id);
        connections.push({id, source, target, kind, label, state});
    };

    for (let i = 0; i < hosts.length; i++) {
        const item = hosts[i];
        const kind = VALID_DEVICE_KINDS.has(item.kind) ? item.kind : "host";
        const id = String(item.id || `${kind}:${i}`);
        if (seenDevices.has(id)) continue;
        seenDevices.add(id);
        if (kind === "ark" && !arkId) arkId = id;
        const state = VALID_STATES.has(item.state) ? item.state : "unknown";
        const source = kind === "ark" ? "heartbeat" : kind === "gpu-server" ? "probe" : kind === "host" ? "setup" : "none";
        const code = item.code || (kind === "ark" ? "heartbeat" : kind === "compute" ? "unmonitored"
            : state === "online" ? (kind === "gpu-server" ? "probe_ok" : "recent_signal")
            : state === "stale" ? (kind === "gpu-server" ? "probe_old" : "old_signal")
            : state === "offline" && kind === "gpu-server" ? "probe_failed" : "no_signal");
        const lastSeen = item.last_seen || item.probed_at || null;
        const gpuInfo = item.gpu && Number.isFinite(Number(item.gpu.total)) && Number(item.gpu.total) > 0 ? {
            gpus_total:Number(item.gpu.total) || 0,
            gpus_free:Number(item.gpu.free) || 0,
            gpus_ours:Number(item.gpu.ours) || 0,
            gpus_busy_others:Number(item.gpu.busy_others) || 0,
            mem_total_mb:0,
            mem_ours_mb:0,
            mem_others_mb:0,
        } : null;
        devices.push({
            id,
            label:String(item.label || item.id || t(`resources.kind.${kind}`)),
            kind,
            scope:item.scope === "personal" ? "personal" : "shared",
            mine:item.mine === true,
            owner:null,
            status:{
                state,
                code,
                reason:"",
                params:kind === "compute" ? {kind:"compute"} : {signal:"setup"},
                last_seen:lastSeen,
                source,
            },
            metrics:null,
            occupancy:gpuInfo,
            probe:item.probed_at ? {probed_at:item.probed_at, ok:state !== "offline", error:null} : null,
            actions:[],
            sources:["support"],
        });

        const runningJobs = Number(item.jobs?.running || 0);
        const queuedJobs = Number(item.jobs?.queued || 0);
        if (gpuInfo) {
            const jobSummary = runningJobs || queuedJobs
                ? t("support.gpu_jobs", {r:runningJobs, q:queuedJobs})
                : null;
            resources.push({
                id:`${id}/gpu/summary`,
                device:id,
                kind:"gpu",
                label:`${t("resources.gpus_n", {n:gpuInfo.gpus_total})} · ${t("support.gpu_free", {free:gpuInfo.gpus_free, total:gpuInfo.gpus_total})}`,
                path:null,
                redacted:false,
                owner:null,
                setup_key:null,
                last_known:state === "offline" || state === "stale",
                metrics:{
                    ours:gpuInfo.gpus_ours > 0 || runningJobs > 0,
                    job:jobSummary,
                },
            });
        } else if (kind === "gpu-server" && (runningJobs || queuedJobs)) {
            resources.push({
                id:`${id}/compute/jobs`,
                device:id,
                kind:"compute",
                label:t("support.gpu_jobs", {r:runningJobs, q:queuedJobs}),
                path:null,
                redacted:false,
                owner:null,
                setup_key:null,
                last_known:state === "offline" || state === "stale",
                metrics:{ours:runningJobs > 0},
            });
        }
        const pathsSet = Number(item.paths_set || 0);
        const pathsMissing = Number(item.paths_missing || 0);
        if (kind === "host" && (pathsSet > 0 || pathsMissing > 0)) {
            const label = pathsMissing > 0
                ? t(pathsMissing === 1 ? "support.paths_missing_one" : "support.paths_missing_n", {n:pathsMissing})
                : t("resources.type.task_space");
            resources.push({
                id:`${id}/task_space/paths`,
                device:id,
                kind:"task_space",
                label:pathsSet > 0 && pathsMissing === 0 ? `${label} (${pathsSet})` : label,
                path:null,
                redacted:false,
                owner:null,
                setup_key:null,
                last_known:state === "offline" || state === "stale",
                metrics:{},
            });
        }
    }

    const sessionCounts = inventory?.agents?.session_counts;
    const sessions = Array.isArray(inventory?.agents?.sessions) ? inventory.agents.sessions : [];
    const arkHost = hosts.find(item => item.kind === "ark");
    const runningSessions = Number(sessionCounts?.running ?? arkHost?.sessions_running ?? 0);
    const totalSessions = Number(sessionCounts?.total ?? sessions.length ?? 0);
    const activeSessions = Number(sessionCounts?.active ?? runningSessions);
    const library = inventory?.library && typeof inventory.library === "object" ? inventory.library : null;
    const libraryItems = library ? LIBRARY_KINDS.filter(k => Number(library[k] || 0) > 0) : [];

    let hubId = arkId;
    if (!hubId && (runningSessions > 0 || totalSessions > 0 || libraryItems.length > 0)) {
        hubId = "unplaced";
        if (!seenDevices.has(hubId)) {
            seenDevices.add(hubId);
            devices.push({
                id:hubId,
                label:t("resources.tab"),
                kind:"group",
                scope:"shared",
                mine:false,
                owner:null,
                status:{state:"unknown", code:"unplaced", reason:"", params:{}, last_seen:null, source:"none"},
                metrics:null,
                occupancy:null,
                probe:null,
                actions:[],
                sources:["support"],
            });
        }
    }

    if (hubId && (sessionCounts || Number(arkHost?.sessions_running || 0) > 0 || sessions.length > 0)) {
        resources.push({
            id:`${hubId}/sessions/summary`,
            device:hubId,
            kind:"sessions",
            label:t("support.agents.title"),
            path:null,
            redacted:false,
            owner:null,
            setup_key:null,
            last_known:false,
            metrics:{running:runningSessions, mine:activeSessions, total:totalSessions},
        });
    }

    if (hubId && libraryItems.length > 0) {
        const bytes = Number.isFinite(Number(library.bytes)) && library.bytes != null ? Number(library.bytes) : null;
        for (const kind of libraryItems) {
            const count = Number(library[kind] || 0);
            resources.push({
                id:`${hubId}/library/${kind}`,
                device:hubId,
                kind,
                label:`${t(`resources.type.${kind}`)} ×${count}`,
                path:null,
                redacted:false,
                owner:null,
                setup_key:null,
                last_known:false,
                size:kind === "storage" && bytes != null && bytes > 0 ? {bytes, kind:"dir"} : null,
                metrics:{},
            });
        }
    }

    if (arkId) {
        for (const device of devices) {
            if (device.id === arkId) continue;
            const st = device.status?.state;
            if (device.kind === "gpu-server" || device.kind === "compute") {
                addLink(arkId, device.id, "ssh", "SSH", st === "online" ? "ok" : st === "offline" ? "failed" : "unknown");
            } else if (device.kind === "host") {
                addLink(device.id, arkId, "agent-api", "ARK API", st === "online" ? "ok" : "unknown");
            }
        }
    }

    const unknowns = ["sshfs_tunnels", "browser_host", "host_metrics"];
    if (inventory?.gpu?.enabled === false) unknowns.push("gpu_disabled");
    const lastProbed = hosts.map(item => item.probed_at).filter(Boolean).sort().pop() || null;
    return {
        generated_at:inventory?.generated_at || new Date().toISOString(),
        viewer:"",
        project:{id:String(inventory?.project || ""), name:""},
        devices,
        resources,
        connections,
        probe:{enabled:false, last_probed_at:lastProbed},
        online_window_seconds:900,
        unknowns,
    };
}
async function render(data) {
    const current = ++version;
    const lang = data.lang?.startsWith("zh") ? "zh" : "en";
    await ensureLang(lang);
    if (current !== version) return;
    setLang(lang);
    document.documentElement.lang = lang;
    const theme = data.dark ? "dark" : "light";
    const themeChanged = document.documentElement.dataset.theme !== theme;
    document.documentElement.dataset.theme = theme;
    if (data.displayPrefs) setDisplayPrefs(data.displayPrefs, {announce:false});
    applyProjectPalette(resolveAppearance(data.settings, data.personalAppearance).palette);
    if (themeChanged || data.settings || data.personalAppearance)
        window.dispatchEvent(new CustomEvent("ark:theme-applied"));
    if (data.windowHeightDp > 0)
        root.style.setProperty("--ark-window-height", data.windowHeightDp + "px");
    const fresh = data.seq == null || data.seq !== lastSeq;
    if (data.resourceError) {
        if (!fresh) return;
        if (data.seq != null) lastSeq = data.seq;
        if (pending) { pending.reject(new Error(data.resourceError)); pending = null; }
        else host.error?.(data.resourceError);
        return;
    }
    if (data.gpuDashboard) {
        tasks.splice(0, tasks.length, ...(data.tasks || []));
        if (gpu) {
            if (!fresh) return;
            if (data.seq != null) lastSeq = data.seq;
            if (data.gpuRefreshError) {
                if (pending) { pending.reject(new Error(data.gpuRefreshError)); pending = null; }
                return;
            }
            if (data.occupiedOnly != null) gpu.occupiedOnly = !!data.occupiedOnly;
            first = null;
            if (pending) { pending.resolve(data.gpuDashboard); pending = null; }
            else gpu.update(data.gpuDashboard);
            gpuDetails.hidden = !hasGpuDetails(data.gpuDashboard);
            return;
        }
        if (data.seq != null) lastSeq = data.seq;
        first = data.gpuDashboard;
        gpu = {
            occupiedOnly:!!data.occupiedOnly,
            painted:() => emit("gpuPainted"),
            connections:{gpuConnection:() => null},
            read() {
                if (first) { const d = first; first = null; return Promise.resolve(d); }
                return new Promise((resolve,reject) => { pending = {resolve,reject}; emit("gpuRefresh"); });
            },
            setOccupied:on => emit("gpuOccupied",{on}),
            connection:(kind, server) => emit("gpuConnection",{kind,server}),
        };
        const state = {session:{authenticated:false}};
        panel = gpuResourcesPanel({S:state, gpuHost:gpu,
            navigateWorkspace:() => emit("setup")}, state, tasks);
        gpuDetails = action("ghost-btn sm","list","tasks.gpu.queue","gpuDetails");
        gpuDetails.dataset.gpuDetails = "";
        gpuDetails.hidden = !hasGpuDetails(data.gpuDashboard);
        root.replaceChildren(page(data, "GPU", "tasks.sub.gpu", panel));
        panel.append(gpuDetails);
        return;
    }
    const graphData = data.resourceGraph || (data.resourceInventory ? graphFromInventory(data.resourceInventory) : null);
    if (!graphData) return;
    if (panel) {
        if (!fresh) return;
        if (data.seq != null) lastSeq = data.seq;
        first = null;
        if (inventoryBtn) inventoryBtn.hidden = !data.resourceInventory;
        if (pending) { pending.resolve(graphData); pending = null; }
        else host.update?.(graphData);
        return;
    }
    if (data.seq != null) lastSeq = data.seq;
    first = graphData;
    panel = resourcesGraphPanel({resourceHost:host, navigateWorkspace:(workspace,view) => {
        if (workspace === "execute" && view === "gpu") emit("gpu");
        if (workspace === "settings") emit("setup");
    }});
    inventoryBtn = action("ghost-btn sm", "list", "support.home.title", "resourceInventory");
    inventoryBtn.dataset.resourceInventory = "";
    inventoryBtn.hidden = !data.resourceInventory;
    root.replaceChildren(page(data, t("resources.tab"), "tasks.sub.resources", panel));
    panel.append(inventoryBtn);
}
function hasGpuDetails(dashboard) {
    return !!(dashboard.jobs?.length || dashboard.probe?.servers?.length);
}
function page(data, title, subtitle, panel) {
    const actions = h("div", {class:"head-actions"}, action("ghost-btn","check","assistant.title","checks"));
    if (!data.readOnly) actions.append(action("ghost-btn","play","tasks.launch","launch"),
        action("primary-btn","plus","tasks.add","newTask"));
    return h("div", {class:"page"}, h("div", {class:"page-head"},
        h("div",null, h("div",{class:"eyebrow"},t("nav.execute")),
            h("h1",{class:"page-title"},title),
            h("p",{class:"page-sub"},t(subtitle))), actions), panel);
}
window.arkForce = {
    render, setActive(active) { host.active = active; },
    snapshot() {
        if (gpu) return {gpu:true, servers:panel.querySelectorAll(".task-gpu-server").length,
            chips:panel.querySelectorAll(".task-gpu-chip").length,
            errors:panel.querySelectorAll(".task-gpu-probe-error").length,
            occupied:panel.querySelector("[data-gpu-occupied]")?.getAttribute("aria-pressed") === "true"};
        const state = panel?.__resources;
        return {cards:state?.model?.cards?.length || 0, links:state?.model?.links?.length || 0,
            zoom:state?.zoom, selected:state?.selected?.device,
            details:!!state?.detailsOpen, error:state?.error || "",
            inventory:Boolean(inventoryBtn && !inventoryBtn.hidden)};
    }
};
emit("ready");
