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
(async () => {
    const entries = process.argv[2] ? [process.argv[2]] : ["renderer", "resources"];
    for (const name of entries) {
        if (!["renderer","resources"].includes(name)) throw Error("Unknown component");
        const bundle = await esbuild.build({
            entryPoints:[path.join(here,name + ".js")], bundle:true, format:"iife", target:"chrome80",
            logOverride:{"duplicate-object-key":"silent"}, legalComments:"inline", minify:true, charset:"utf8", write:false,
            plugins:[{name:"offline-graph", setup(build) {
                // Browser boot waits for the locale before loading the app. The Android render entry
                // awaits ensureLang itself, so the identical dictionaries work before top-level await.
                build.onLoad({filter:/[/\\]i18n\.js$/}, ({path: filename}) => {
                    const src = fs.readFileSync(filename,"utf8");
                    if (!src.includes("await ensureLang(LANG);")) throw Error("Check i18n bootstrap");
                    return {contents:src.replace("await ensureLang(LANG);", "void ensureLang(LANG);"), loader:"js", resolveDir:path.dirname(filename)};
                });
                // Neither the graph canvas nor the resource topology renders Mermaid diagrams;
                // stubbing Mermaid removes ~3.1 MB of unused vendor code from each bundle so
                // Android WebView parses and paints the interactive graph 3x–4x faster.
                build.onLoad({filter:/[/\\]vendor[/\\]mermaid[/\\]mermaid\.esm\.min\.js$/}, () => ({
                    contents:"export default { initialize(){}, render(){ return Promise.reject(new Error('mermaid-disabled')); } };",
                    loader:"js",
                }));
            }}],
        });
        // Redistribution notices accompany the bundled vendor code even after minification.
        const notices = ["d3-quadtree","dompurify","jsdiff","marked","mermaid","three"].map(name =>
            "/*! " + name + "\n" + fs.readFileSync(path.join(web,"vendor",name,"LICENSE"),"utf8").replaceAll("*/", "* /") + "\n*/\n"
        ).join("");
        write(name + ".js",Buffer.concat([Buffer.from(notices),bundle.outputFiles[0].contents]));
    }
    if (!entries.includes("renderer")) return;
    // Read the browser's marker catalogue and both dictionaries without starting its document/locale runtime.
    const catalog = await esbuild.build({
        stdin:{contents:'export {DEFAULT_MARKER_GROUPS} from "./markers.js"; export {EN} from "./i18n-en.js"; export {ZH} from "./i18n-zh.js";',
            resolveDir:path.join(web,"js")},
        bundle:true,format:"esm",platform:"node",write:false,logOverride:{"duplicate-object-key":"silent"},
        plugins:[{name:"data-only-markers",setup(build) {
            build.onLoad({filter:/[/\\]i18n\.js$/},() => ({contents:"export const t = key => key, hasKey = () => false;"}));
        }}],
    });
    const {DEFAULT_MARKER_GROUPS,EN,ZH} = await import("data:text/javascript;base64," + Buffer.from(catalog.outputFiles[0].contents).toString("base64"));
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
