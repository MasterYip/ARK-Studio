/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

// The browser graph owns optimistic nodes, selection, undo, rank and context menus.
// Android executes its project-scoped API operations on the private document port.
import { api } from "../../web/js/api.js";
import { mindGraphOptions } from "../../web/js/mind.js";
import { layoutFromMembers, layoutChanges } from "../../web/js/topic-model.js";
import { setAssignContext } from "../../web/js/assign-menu.js";
import { setLocateContext } from "../../web/js/locate-map.js";
import { openMultiInspector } from "../../web/js/inspector-multi.js";
import { openRelationModal, toast } from "../../web/js/components.js";
import { t } from "../../web/js/i18n.js";

let nextId = 0;
const pending = new Map();
function call(operation, args) {
    const id = ++nextId;
    return new Promise((resolve, reject) => {
        pending.set(id, {resolve, reject});
        window.ArkForce.postMessage(JSON.stringify({type:"graphOperation", id, operation, args}));
    });
}
for (const key of ["unit","units","unitsBatch","updateUnit","createUnit","createLink","updateLink","deleteLink",
    "batchUpdate","groupUnits","ungroupUnit","insertBetween","archiveUnit","restoreUnit",
    "topics","topic","addTopicMembers","designTopic","assignees","uploadMedia","uploadProjectMedia",
    "infoHubImport","graphBodies","graphActivity","presence","updateSettings","updateMe"]) {
    api[key] = (...args) => call(key, args);
}

export function receiveOperation(reply) {
    const wait = pending.get(reply.id);
    if (!wait) return;
    pending.delete(reply.id);
    if (reply.error) wait.reject(new Error(reply.error));
    else wait.resolve(reply.result);
}

export function editingOptions(data, geometry, graph, emit, extras = {}) {
    const renderUnits = saved => { for (const unit of saved || []) graph()?.patchNode(unit); };
    const ctx = {
        S:{project:{id:data.project || data.key,settings:data.settings || {}}, vocab:data.vocab || {},
            tab:data.compact ? "plan" : "map",
            get units(){ return graph()?.nodes || geometry.nodes; },
            session:{user:data.user || "", project_permission:data.readOnly ? "read" : "write"}},
        get graphs(){ return graph() ? [graph()] : []; },
        openUnit:uid => emit("open",{uid}),
        openTopic:uid => emit("topic",{uid}),
        locateInMap:uid => emit("locateInMap",{uid}),
        refresh:() => emit("refreshGraph"),
        clearFilters:extras.clearFilters,
        clearMapReveal:extras.clearMapReveal,
        openBulkEdit:nodes => nodes.length === 1 ? emit("open",{uid:nodes[0].uid})
            : openMultiInspector(ctx,nodes.map(node => node.id),{graph:graph(),forceFloating:true}),
        syncInspectorMode:mode => {
            if (ctx.S.graphMode === mode) return;
            ctx.S.graphMode = mode;
            const current = graph();
            if (current && current.mode !== mode) current.setMode(mode,{persist:false});
            if (ctx.S.multi) openMultiInspector(ctx, ctx.S.multi.refs,{graph:current,forceFloating:true});
        },
        unitsChanged:renderUnits, toast,
        openEdgeRelation:(edge,source,target) => data.readOnly
            ? emit("edge",{uid:source.uid,other:target.uid,id:edge.id,relation:edge.relation})
            : openRelationModal(ctx,edge,source,target),
        updateEdgeRelation:(edge,relation) => graph()?.updateEdge(edge.id,{relation}),
    };
    setAssignContext(ctx);
    setLocateContext(ctx);
    const base = mindGraphOptions(ctx);
    const options = {};
    for (const key of ["projectUnits", "onModeChange", "onNotice", "onRename", "onAddNode", "onAddOrphan",
        "onInsertBetween", "onGroupNodes", "onUngroup", "onAttachImage", "onPasteNodes", "onDeleteLink",
        "onRestoreNodes", "onRestoreLinks", "onMarkers", "onAddTag", "onDelete", "onContextMenu",
        "nodeMenuExtras", "linePrefix", "onConnect", "onDeleteEdge", "onEdgeClick"]) options[key] = base[key];
    options.onMediaOpen = item => {
        const url = item?.raw_url || item?.url || "";
        if (!url) return;
        emit("media", {
            id: item?.id ?? null,
            url,
            caption: item?.caption || "",
            kind: item?.is_image ? "image" : String(item?.mime || ""),
        });
    };
    const scope = data.topic || "";
    if (scope) {
        const lines = scope.includes(":") ? scope.trim().split(/\s+/) : [];
        const members = (nodes,add) => {
            if (lines.length > 1) throw new Error(t("branch.combined_readonly"));
            const ids = nodes.map(node => node.id);
            return lines.length ? api.batchUpdate({units:ids, [add ? "tags_add":"tags_remove"]:lines})
                : api.designTopic(scope,{[add ? "add":"remove"]:ids});
        };
        options.onDelete = async nodes => { await members(nodes,false); return true; };
        options.onRestoreNodes = async nodes => {
            if (lines.length) return members(nodes,true);
            const after = await api.designTopic(scope,{restore:nodes.map(node=>node.id)});
            const present = new Set((after.members || []).map(node=>node.id));
            const missing = nodes.filter(node=>!present.has(node.id));
            if (missing.length) await members(missing,true);
        };
        const topicItems = geometry.nodes;
        let saving = Promise.resolve(), timer;
        options.nodeLayoutStore = {
            load:() => layoutFromMembers(topicItems),
            save:layout => {
                if (lines.length || data.readOnly) return;
                clearTimeout(timer);
                timer = setTimeout(() => {
                    saving = saving.then(async () => {
                        const items = layoutChanges(topicItems,layout);
                        if (!items.length) return;
                        await api.designTopic(scope,{items});
                        for (const {unit, ...fields} of items) {
                            const target = topicItems.find(node => node.id === unit);
                            if (target) target.member = {...target.member,...fields};
                        }
                    }).catch(error => toast(error.message,"err"));
                },450);
            },
            reset:() => { for (const node of topicItems) if(node.member) { node.member.x = null; node.member.y = null; } },
        };
        options.nodeMenuExtras = (nodes,node) => {
            const extras = base.nodeMenuExtras(nodes,node) || [];
            if (nodes.length !== 1 || lines.length > 1) return extras;
            return [{label:t("topic.add_linked"),icon:"link",onClick:async () => {
                try {
                    const {unit} = await api.unit(node.uid);
                    const known = new Set(graph().nodes.map(n=>n.id));
                    const adjacent = [...(unit.links_out||[]).map(e=>e.target),...(unit.links_in||[]).map(e=>e.source)];
                    const missing = [...new Map(adjacent.filter(n=>n && n.uid!==scope && !known.has(n.id)).map(n=>[n.id,n])).values()];
                    if (!missing.length) {toast(t("topic.no_linked"),"ok");return;}
                    await members(missing,true);
                    emit("refreshGraph");
                } catch (error) {toast(error.message,"err");}
            }},...extras];
        };
        options.deleteMenuItems = (nodes,{edit,removeSelected}) => [
            lines.length > 1 ? null : {label:t(lines.length ? "branch.remove_from":"topic.remove_from"),
                icon:"x",onClick:edit(() => removeSelected())},
            {label:t("topic.delete_node"),icon:"trash",onClick:edit(async () => {
                if (await base.onDelete(nodes)) emit("refreshGraph");
            })},
        ].filter(Boolean);
        options.onAddOrphan = async world => {
            const created = await api.createUnit({type:"note",title:t("mind.new_node"),status:"open",importance:"p2",
                origin:"topic",...(lines.length ? {tags:[lines[0]]}:{})});
            if (!lines.length) await api.designTopic(scope,{add:[{unit:created.unit.id,x:world.x,y:world.y}]});
            return {unit:created.unit,orphan:true,world};
        };
    }
    return options;
}
