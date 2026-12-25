/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

// Rebuild with npm esbuild@0.25.12 available to Node (NODE_PATH works for a separate toolchain).
const fs = require("node:fs");
const path = require("node:path");
const {gzipSync} = require("node:zlib");
const esbuild = require("esbuild");
if (esbuild.version !== "0.25.12") throw Error("Expected esbuild 0.25.12");
const here = __dirname, web = path.resolve(here,"../../web");
const assets = path.resolve(here,"../app/src/main/assets/force");
const write = (name, data) => fs.writeFileSync(path.join(assets, name + ".gz"), gzipSync(data,{level:9}));

// Top-level and 2-level i18n namespaces that may be constructed dynamically from server values
// inside the offline Force/3D graph or Resources/Queue WebViews.
const SAFE_DYNAMIC_TOP = new Set([
    "status", "type", "unit", "markers", "imp", "importance", "rel", "relation",
    "action", "common", "error", "toast", "time", "date", "graph", "graph3d",
    "map", "force", "mind", "resources", "support", "gpu", "device", "devices", "app",
]);
const SAFE_DYNAMIC_TWO = new Set([
    "settings.graphs", "tasks.gpu", "tasks.sub", "app.subtab", "home.gpu",
]);
const SPLIT_HUGE_TOP = new Set(["settings", "tasks", "session", "home"]);

function filterDict(dict, usedTop, usedTwo) {
    const out = {};
    for (const [k, v] of Object.entries(dict)) {
        const dot1 = k.indexOf(".");
        if (dot1 < 0) { out[k] = v; continue; }
        const p1 = k.slice(0, dot1);
        const dot2 = k.indexOf(".", dot1 + 1);
        const two = dot2 > 0 ? k.slice(0, dot2) : k;
        if (SAFE_DYNAMIC_TOP.has(p1) || SAFE_DYNAMIC_TWO.has(two)
            || (usedTop.has(p1) && (!SPLIT_HUGE_TOP.has(p1) || usedTwo.has(two)))) {
            out[k] = v;
        }
    }
    return out;
}

function collectUsedPrefixes(metafile) {
    const usedTop = new Set(), usedTwo = new Set();
    const outKey = Object.keys(metafile.outputs)[0];
    for (const relPath of Object.keys(metafile.outputs[outKey].inputs)) {
        const bn = path.basename(relPath);
        if (bn.startsWith("i18n")) continue;
        const full = path.resolve(process.cwd(), relPath);
        if (!fs.existsSync(full)) continue;
        const src = fs.readFileSync(full, "utf8");
        for (const m of src.matchAll(/["'`]([a-zA-Z][a-zA-Z0-9_-]*)\.([a-zA-Z0-9_-]+)/g)) {
            usedTop.add(m[1]);
            usedTwo.add(`${m[1]}.${m[2]}`);
        }
        for (const m of src.matchAll(/["'`]([a-zA-Z][a-zA-Z0-9_-]*)\./g)) {
            usedTop.add(m[1]);
        }
    }
    return {usedTop, usedTwo};
}

(async () => {
    const entries = process.argv[2] ? [process.argv[2]] : ["renderer", "resources"];
    // Load the browser's marker catalogue and both dictionaries once without starting DOM runtime.
    const catalog = await esbuild.build({
        stdin:{contents:'export {DEFAULT_MARKER_GROUPS} from "./markers.js"; export {EN} from "./i18n-en.js"; export {ZH} from "./i18n-zh.js";',
            resolveDir:path.join(web,"js")},
        bundle:true,format:"esm",platform:"node",write:false,logOverride:{"duplicate-object-key":"silent"},
        plugins:[{name:"data-only-markers",setup(build) {
            build.onLoad({filter:/[/\\]i18n\.js$/},() => ({contents:"export const t = key => key, hasKey = () => false;"}));
        }}],
    });
    const {DEFAULT_MARKER_GROUPS,EN,ZH} = await import("data:text/javascript;base64," + Buffer.from(catalog.outputFiles[0].contents).toString("base64"));

    for (const name of entries) {
        if (!["renderer","resources"].includes(name)) throw Error("Unknown component");
        const basePlugins = (enCode, zhCode) => [{name:"offline-graph", setup(build) {
            // Browser boot waits for the locale before loading the app. The Android render entry
            // awaits ensureLang itself, so the identical dictionaries work before top-level await.
            build.onLoad({filter:/[/\\]i18n\.js$/}, ({path: filename}) => {
                const src = fs.readFileSync(filename,"utf8");
                if (!src.includes("await ensureLang(LANG);")) throw Error("Check i18n bootstrap");
                return {contents:src.replace("await ensureLang(LANG);", "void ensureLang(LANG);"), loader:"js", resolveDir:path.dirname(filename)};
            });
            // Prune unused desktop-only i18n namespaces (onboarding/deploy/templates/settings)
            // so the offline WebView bundles stay compact and parse fast on Android.
            if (enCode != null) build.onLoad({filter:/[/\\]i18n-en\.js$/}, () => ({contents:enCode, loader:"js"}));
            if (zhCode != null) build.onLoad({filter:/[/\\]i18n-zh\.js$/}, () => ({contents:zhCode, loader:"js"}));
            // Neither the graph canvas nor the resource topology renders Mermaid diagrams;
            // stubbing Mermaid removes ~3.1 MB of unused vendor code from each bundle so
            // Android WebView parses and paints the interactive graph 3x–4x faster.
            build.onLoad({filter:/[/\\]vendor[/\\]mermaid[/\\]mermaid\.esm\.min\.js$/}, () => ({
                contents:"export default { initialize(){}, render(){ return Promise.reject(new Error('mermaid-disabled')); } };",
                loader:"js",
            }));
        }}];
        // Pass 1: discover all non-i18n modules bundled for this entry.
        const probe = await esbuild.build({
            entryPoints:[path.join(here,name + ".js")], bundle:true, format:"iife", target:"chrome80",
            logOverride:{"duplicate-object-key":"silent"}, minify:false, write:false, metafile:true,
            plugins:basePlugins("export const EN = {};", "export const ZH = {};"),
        });
        const {usedTop, usedTwo} = collectUsedPrefixes(probe.metafile);
        const enTrimmed = filterDict(EN, usedTop, usedTwo);
        const zhTrimmed = filterDict(ZH, usedTop, usedTwo);
        // Pass 2: final minified bundle with trimmed per-entry EN/ZH dictionaries.
        const bundle = await esbuild.build({
            entryPoints:[path.join(here,name + ".js")], bundle:true, format:"iife", target:"chrome80",
            logOverride:{"duplicate-object-key":"silent"}, legalComments:"inline", minify:true, charset:"utf8", write:false,
            plugins:basePlugins(
                "export const EN = " + JSON.stringify(enTrimmed) + ";",
                "export const ZH = " + JSON.stringify(zhTrimmed) + ";",
            ),
        });
        // Redistribution notices accompany the bundled vendor code even after minification.
        const notices = ["d3-quadtree","dompurify","jsdiff","marked","mermaid","three"].map(n =>
            "/*! " + n + "\n" + fs.readFileSync(path.join(web,"vendor",n,"LICENSE"),"utf8").replaceAll("*/", "* /") + "\n*/\n"
        ).join("");
        write(name + ".js",Buffer.concat([Buffer.from(notices),bundle.outputFiles[0].contents]));
    }
    if (!entries.includes("renderer")) return;
    const labels = (key,id) => ({en:EN[key] || id,zh:ZH[key] || id});
    const markers = DEFAULT_MARKER_GROUPS.map(group => ({
        ...group, ...labels("markers.group." + group.id,group.id),
        markers:group.markers.map(m => ({...m, ...labels("markers." + m.id.replaceAll("-","_"),m.id)}))
    }));
    fs.writeFileSync(path.join(assets,"markers.json"),JSON.stringify(markers) + "\n");
    const css = [path.join(web,"css/app.css"),path.join(web,"css/mobile.css"),path.join(here,"host.css")]
        .map(filename => fs.readFileSync(filename,"utf8")).join("\n");
    write("force.css",css);
})().catch(error => { console.error(error); process.exitCode = 1; });
