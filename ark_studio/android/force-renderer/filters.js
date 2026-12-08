/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

// The APK hosts the browser's filter rail and index in the local map document.
// Only body search, assignment choices and activity need the native project API.
import { api } from "../../web/js/api.js";
import { h } from "../../web/js/dom.js";
import { renderFilterRail, toast } from "../../web/js/components.js";
import { GraphFilterIndex } from "../../web/js/graph-filter.js";
import { applyRailGroup } from "../../web/js/filter-group-model.js";
import { activitySettings, loadActivityData } from "../../web/js/activity-data.js";
import { activityAgeDays } from "../../web/js/graph-activity-model.js";
import { saveFiltersAsTopic } from "../../web/js/topic-actions.js";
import { ruleFromFilters } from "../../web/js/topic-model.js";
import { t } from "../../web/js/i18n.js";
import { setUserDirectory } from "../../web/js/users.js";
import {
    S, setTab, emptyFilters, persistFilters, baseTypes, filtersToParams, activeFilterCount,
    toggleTypeFilter, toggleStatusFilter, toggleImportanceFilter,
    resetFilters, clearFilterDefault, saveFiltersAsDefault, activityMinValue, minLinksValue
} from "../../web/js/state.js";

export function mapFilters(update, emit) {
    let scope, readOnly, index, reveal, rail, backdrop, bodies, bodyRequest, revision, result;
    const visible = () => !!rail;
    const announce = () => emit("filtersChanged", {
        count: activeFilterCount(S.filters),
        total: S.total,
        open: visible(),
        context: !!S.filters.context,
        contextCount: result?.context_count || 0,
    });
    const changed = (repaint = true) => {
        persistFilters();
        const next = matches();
        update(next);
        announce();
        if (repaint && rail) paint();
    };
    function matches() {
        const query = filtersToParams(S.filters, {context:S.filters.context, reveal});
        result = index.filter(query, S.session.user, {all:true});
        S.graphIndex = index;
        S.graph = result;
        S.units = result.nodes.filter(node => !node.context && !node.revealed);
        S.total = result.total;
        if (S.filters.q && !index.hasBodies && !bodyRequest) {
            const pending = api.graphBodies();
            bodyRequest = pending;
            pending.then(data => {
                if (pending !== bodyRequest) return;
                bodies = data;
                index.attachBodies(data);
                changed();
            }).catch(error => { if (pending === bodyRequest) toast(error.message, "err"); })
              .finally(() => { if (pending === bodyRequest) bodyRequest = null; });
        }
        if (S.filters.timeMode === "activity") ctx.ensureActivityData();
        return result;
    }
    function close() {
        if (!rail) return false;
        rail.remove();
        backdrop.remove();
        rail = backdrop = null;
        S.railOpen = false;
        emit("filtersOpen", {open:false});
        announce();
        return true;
    }
    const all = (key, flag, on) => { S.filters[key] = []; S.filters[flag] = !on; changed(); };
    const ctx = {
        S, toast, closeFilters:close,
        setFilter(key, value) { S.filters[key] = value; changed(); },
        toggleFilterValue(key, value) {
            if (key === "types") toggleTypeFilter(S.filters, value);
            else {
                const list = S.filters[key] || [];
                S.filters[key] = list.includes(value) ? list.filter(item => item !== value) : [...list, value];
            }
            changed();
        },
        applyFilterGroup(group, action, base, value) { applyRailGroup(S.filters, group, action, base, value); changed(); },
        toggleAllTypes:on => all("types", "typesNone", on),
        toggleAllStatuses:on => all("statuses", "statusesNone", on),
        toggleAllImportance:on => all("importanceLevels", "importanceNone", on),
        toggleStatus(value, base) { toggleStatusFilter(S.filters, value, base); changed(); },
        toggleImportance(value, base) { toggleImportanceFilter(S.filters, value, base); changed(); },
        setRecentDays(days) { Object.assign(S.filters, {recentDays:Number(days), timeMode:"recent"}); changed(); },
        setTimeMode(mode) { S.filters.timeMode = mode; changed(); },
        setActivityMin(value, {live = false} = {}) {
            Object.assign(S.filters, {activityMin:activityMinValue(value), timeMode:"activity"});
            changed(!live);
        },
        setMinLinks(value, {live = false} = {}) { S.filters.minLinks = minLinksValue(value); changed(!live); },
        setTimeRange(from, to, opts = {}) {
            const date = value => value && Number.isFinite(Date.parse(value)) ? value : "";
            Object.assign(S.filters, {timeMode:"timeline", from:date(from), to:date(to)});
            changed(opts.repaintRail !== false);
        },
        ensureActivityData:() => loadActivityData(activitySettings().days).catch(error => toast(error.message, "err")),
        activityFilterInfo(value) { const settings = activitySettings(); return {settings, ageDays:activityAgeDays(value, settings)}; },
        clearFilters() { S.filters = emptyFilters(); changed(); },
        clearMapReveal() { if (!reveal) return; reveal = undefined; changed(); },
        resetFilters() { resetFilters(); changed(); },
        saveFiltersAsDefault() { saveFiltersAsDefault(); changed(); toast(t("filters.default_saved"), "ok"); },
        clearFiltersDefault() { clearFilterDefault(); resetFilters(); changed(); toast(t("filters.default_restored"), "ok"); },
        saveFiltersAsTopic() {
            if (readOnly) { toast(t("permission.readonly"), "err"); return; }
            return saveFiltersAsTopic(ctx, ruleFromFilters(S.filters, baseTypes()));
        },
        openTopic:uid => emit("topic",{uid}),
    };
    function paint() {
        S.facets = index.facets(filtersToParams(), S.session.user, {linkTypes:baseTypes()});
        renderFilterRail(rail, ctx);
    }
    function open() {
        if (!index || rail) return;
        for (const el of document.querySelectorAll(".graph-edge-filter, .graph-activity-menu, .graph-help, .apk-display-menu")) {
            el.classList.add("hidden");
        }
        S.railOpen = true;
        backdrop = h("div", {class:"apk-filter-backdrop", onclick:close});
        rail = h("aside", {class:"rail open apk-map-filters", role:"dialog", "aria-label":t("action.filters")});
        document.body.append(backdrop, rail);
        paint();
        emit("filtersOpen", {open:true});
        announce();
    }
    function toggle() {
        if (rail) close();
        else open();
        return visible();
    }
    const activityChanged = () => { if (index && S.filters.timeMode === "activity") changed(); };
    window.addEventListener("ark:activity-data", activityChanged);
    window.addEventListener("ark:activity-settings", activityChanged);
    return {
        open, close, toggle, visible, ctx,
        count:() => activeFilterCount(S.filters),
        clearReveal:() => ctx.clearMapReveal(),
        destroy() {
            close();
            window.removeEventListener("ark:activity-data", activityChanged);
            window.removeEventListener("ark:activity-settings", activityChanged);
        },
        setup(data, nodes, edges) {
            const nextScope = data.project || data.key || "";
            if (scope !== nextScope) {
                close();
                scope = nextScope;
                S.project = {id:scope};
                setTab("map");
                bodyRequest = bodies = null;
                revision = null;
            }
            // Only reuse a full-text reply for the data revision that requested it.
            const nextRevision = nodes.map(n => n.uid + "@" + (n.updated_at || "")).join("|");
            if (revision !== nextRevision) { bodies = bodyRequest = null; revision = nextRevision; }
            readOnly = !!data.readOnly;
            S.project.settings = data.settings || {};
            S.session = {user:data.user || ""};
            setUserDirectory(data.users || [], data.user ? {username:data.user} : null);
            S.vocab = data.vocab || {};
            index = new GraphFilterIndex({nodes, edges, bodies:false});
            if (bodies) index.attachBodies(bodies);
            reveal = data.locate || undefined;
            const geometry = matches();
            announce();
            if (rail) paint();
            return geometry;
        }
    };
}
