/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

const assert = require("node:assert/strict");
const test = require("node:test");
const path = require("node:path");
const fs = require("node:fs");
const {gunzipSync} = require("node:zlib");
let chromium;
try { ({chromium} = require("playwright")); } catch {}
const web = path.resolve(__dirname,"../../web");
const assets = path.resolve(__dirname,"../app/src/main/assets/force");
const output = process.env.ARK_3D_EVIDENCE;
const fixture = {
    key:"three-test", lang:"en", layout:"force",
    nodes:Array.from({length:12},(_,i)=>({id:i+1, uid:"T-"+(i+1), title:"Sample "+(i+1),
        type:["task","idea","claim"][i%3],status:["open","active","done"][i%3],x:i*5,y:i*8})),
    edges:Array.from({length:11},(_,i)=>({id:i+1,source:i+2,target:Math.floor(i/3)+1,relation:"part_of"}))
};
async function until(page, check) {
    for(let n=0;n<100;n++) {
        if(await page.evaluate(check)) return;
        await new Promise(resolve=>setTimeout(resolve,150));
    }
    throw Error("Rendering did not reach its expected state: "+check+" "+JSON.stringify(await page.evaluate(()=>({url:location.href,shaders:window.graphShaders?.length,three:window.arkForce?.snapshot?.()?.three,notice:document.querySelector("#toast-root")?.innerText,body:document.body.innerText.slice(-220)}))));
}
test("the packaged phone map and topic use Web Three.js shaders, perspective and interactions, with working WebGL fallback", {skip:!chromium, timeout:80000}, async()=>{
    const browser = await chromium.launch({args:["--no-sandbox","--use-gl=angle","--use-angle=swiftshader","--enable-unsafe-swiftshader"], ...(process.env.ARK_TEST_BROWSER?{executablePath:process.env.ARK_TEST_BROWSER}:{})});
    try {
        const ctx = await browser.newContext({viewport:{width:412,height:745},deviceScaleFactor:1,isMobile:true,hasTouch:true});
        const errors=[], foreign=[];
        await ctx.route("**/*", async route=>{
            const url = new URL(route.request().url());
            if(url.host!=="ark.test"){foreign.push(url.host); return route.abort();}
            const p=url.pathname.slice(1);
            if(p==="ref.html") return route.fulfill({contentType:"text/html",body:'<!doctype html><meta name="viewport" content="width=device-width, initial-scale=1"><html data-theme="light"><link rel="stylesheet" href="/web/css/app.css"><link rel="stylesheet" href="/web/css/mobile.css"><body data-tab="map"><div id="g" class="graph-host"></div><div id="toast-root"></div></body>'});
            const file=p.startsWith("web/")?path.join(web,p.slice(4)):path.join(assets,p);
            let body=fs.existsSync(file)?fs.readFileSync(file):fs.existsSync(file+".gz")?gunzipSync(fs.readFileSync(file+".gz")):null;
            // Android 11 WebView 83 ignores the CSS inset shorthand (introduced in 87).
            if (p === "force.css" && body) body=Buffer.from(body.toString("utf8").replace(/(?<=[{;])inset:[^;}]+;?/g,""));
            return route.fulfill({status:body?200:404,contentType:file.endsWith(".html")?"text/html":file.endsWith(".css")?"text/css":"text/javascript",body:body||""});
        });
        await ctx.addInitScript(()=>{
            window.graphShaders=[];
            for (const k of ["WebGLRenderingContext","WebGL2RenderingContext"]) {
                const proto=window[k]?.prototype;
                if(!proto) continue;
                const fn=proto.shaderSource;
                proto.shaderSource=function(shader,text){if((text.includes("uFogFar") || text.includes("uFogColor")) && text.includes("varying"))window.graphShaders.push(text); return fn.call(this,shader,text);};
            }
        });
        const app=await ctx.newPage(), ref=await ctx.newPage();
        for(const p of [app,ref]) { p.on("pageerror",e=>{ errors.push(e.message); console.error(e.message); }); }
        await app.goto("http://ark.test/index.html");
        await app.evaluate(d=>window.arkForce.render(d),fixture);
        const size=await app.locator(".graph-host").boundingBox();
        await ref.goto("http://ark.test/ref.html");
        await ref.evaluate(async ({d,size})=>{
            const {GraphView}=await import("/web/js/graph.js");
            const {GraphFilterIndex}=await import("/web/js/graph-filter.js");
            const host=document.querySelector("#g");host.style.cssText="width:"+size.width+"px;height:"+size.height+"px;min-height:0";
            const g=new GraphView(host,{mapGraph:true,layout:"force",cameraKey:"ref",persistLayout:false});
            const f=new GraphFilterIndex(d).filter({},"",{all:true});
            g.setData(f.nodes,f.edges,{layout:"force"}); window.graphRef=g;
        },{d:fixture,size});
        // Exhaust the packaged renderer's time budget early, as on WebView 83.
        // The reference keeps its real clock and reaches the normal desktop tick cap.
        await app.evaluate(() => {
            const now=performance.now.bind(performance);
            let schedulerCost=0;
            performance.now=()=>now()+(schedulerCost+=1);
        });
        for(const p of [app,ref]) {
            await p.locator(".graph-3d-btn").click();
            await until(p,()=>document.querySelector(".graph-is-3d") && window.graphShaders.length>=4);
        }
        const viewport=await app.locator(".graph3d-canvas").boundingBox();
        assert.ok(Math.abs(viewport.width-size.width)<4 && Math.abs(viewport.height-size.height)<4,
            "the 3D viewport must fill the 2D host on pre-inset engines");
        const expected=await ref.evaluate(()=>({count:graphRef._view3d.sim.n,fov:graphRef._view3d.camera.fov,radius:graphRef._view3d.view.radius,theta:graphRef._view3d.view.theta,phi:graphRef._view3d.view.phi}));
        await app.evaluate(radius=>{ window.referenceRadius=radius; }, expected.radius);
        await until(app,()=>Math.abs(arkForce.snapshot().three.radius/window.referenceRadius-1)<.01);
        const actual=await app.evaluate(()=>window.arkForce.snapshot().three);
        for(const key of ["count","fov","theta","phi"]) assert.equal(actual[key],expected[key]);
        const shaders=async page=>page.evaluate(()=>[...new Set(graphShaders)].sort());
        assert.deepEqual(await shaders(app),await shaders(ref));
        if(output) {
            fs.mkdirSync(output,{recursive:true});
            for(const [p,id] of [[app,"apk-component"],[ref,"web-source"]])
                await p.locator(".graph3d-layer").screenshot({path:path.join(output,id+".png")});
        }
        // Recreate a slow cold start without changing the host's frame clock.
        // Sending a wheel input before the next paint must cancel the pending fit.
        const cancellation=await ref.evaluate(async () => {
            const g=window.graphRef;
            const now=performance.now.bind(performance);
            await g.set3D(false);
            try { localStorage.clear(); } catch {}
            g._pos3d=new Map();
            let cost=0;
            performance.now=()=>now()+(cost+=65);
            try {
                await g.set3D(true);
                const v=g._view3d;
                const pending=v._pendingWarmFit;
                v.canvas.dispatchEvent(new WheelEvent("wheel",{deltaY:-40,cancelable:true}));
                return {pending,after:v._pendingWarmFit};
            } finally { performance.now=now; }
        });
        assert.deepEqual(cancellation,{pending:true,after:false});
        const bounds=await app.locator(".graph3d-canvas").boundingBox();
        await app.mouse.move(bounds.x+bounds.width*.5,bounds.y+bounds.height*.72);
        await app.mouse.down({button:"right"});await app.mouse.move(bounds.x+bounds.width*.7,bounds.y+bounds.height*.62,{steps:6});await app.mouse.up({button:"right"});
        assert.notEqual(await app.evaluate(()=>arkForce.snapshot().three.theta),actual.theta);
        await app.locator(".graph-3d-btn").click();
        assert.equal(await app.locator(".graph3d-layer").count(),0);
        assert.equal(await app.evaluate(()=>!!arkForce.snapshot().three),false);
        await app.evaluate(d=>arkForce.render({...d,compact:true,key:"topic"}),fixture);
        await app.locator(".graph-3d-btn").click();
        await until(app,()=>arkForce.snapshot()?.three?.count===12);
        await app.locator(".graph-3d-btn").click();
        await app.evaluate(()=>{
            const original=HTMLCanvasElement.prototype.getContext;
            HTMLCanvasElement.prototype.getContext=function(kind,...args){return /webgl/.test(kind)?null:original.call(this,kind,...args);};
        });
        await app.locator(".graph-3d-btn").click();
        await until(app,()=>document.querySelector("#toast-root")?.innerText.includes("WebGL"));
        assert.equal(await app.locator(".graph3d-layer").count(),0);
        assert.equal(await app.locator("canvas").first().isVisible(),true);
        assert.deepEqual(errors,[]);assert.deepEqual(foreign,[]);
    } finally { await browser.close(); }
});

test("simple-map narrow mobile toolbar keeps the 3D toggle button reachable and exits 3D back to 2D", {skip:!chromium, timeout:40000}, async()=>{
    const browser = await chromium.launch({args:["--no-sandbox","--use-gl=angle","--use-angle=swiftshader","--enable-unsafe-swiftshader"], ...(process.env.ARK_TEST_BROWSER?{executablePath:process.env.ARK_TEST_BROWSER}:{})});
    try {
        const ctx = await browser.newContext({viewport:{width:360,height:740},deviceScaleFactor:1,isMobile:true,hasTouch:true});
        await ctx.route("**/*", async route=>{
            const url = new URL(route.request().url());
            if(url.host!=="ark.test") return route.abort();
            const p=url.pathname.slice(1);
            const file=path.join(assets,p);
            let body=fs.existsSync(file)?fs.readFileSync(file):fs.existsSync(file+".gz")?gunzipSync(fs.readFileSync(file+".gz")):null;
            if (p === "index.html" && body) body=Buffer.from(body.toString("utf8").replace("<html ","<html class=\"ark-simple-map\" "));
            return route.fulfill({status:body?200:404,contentType:file.endsWith(".html")?"text/html":file.endsWith(".css")?"text/css":"text/javascript",body:body||""});
        });
        const page = await ctx.newPage();
        await page.goto("http://ark.test/index.html");
        await page.evaluate(d=>window.arkForce.render(d), {...fixture, key:"simple-map-3d"});
        await page.locator(".graph-3d-btn").click();
        await until(page, ()=>document.querySelector(".graph-is-3d") && window.arkForce?.snapshot?.()?.three);
        const layout = await page.evaluate(()=>{
            const tools = document.querySelector(".graph-tools");
            const btn = document.querySelector(".graph-3d-btn");
            const tr = tools.getBoundingClientRect(), br = btn.getBoundingClientRect();
            return {
                justify: getComputedStyle(tools).justifyContent,
                toolsLeft: tr.left, toolsRight: tr.right,
                btnLeft: br.left, btnRight: br.right,
                scrollWidth: tools.scrollWidth, clientWidth: tools.clientWidth,
            };
        });
        assert.ok(["flex-start", "flow-start"].includes(layout.justify),
            `Expected start justification, got: ${layout.justify}`);
        assert.ok(layout.btnLeft >= layout.toolsLeft && layout.btnRight <= layout.toolsRight,
            `3D toggle must remain inside the visible toolbar on narrow phones: ${JSON.stringify(layout)}`);
        await page.locator(".graph-3d-btn").click();
        assert.equal(await page.locator(".graph3d-layer").count(), 0);
        assert.equal(await page.evaluate(()=>!!window.arkForce.snapshot().three), false);

        // Regression [B-P1-1]: switching data.key while in 3D (fresh=true) emits dimension{three:false},
        // and window.arkForce.exitThreeD() exits 3D cleanly and emits dimension{three:false}.
        await page.evaluate(()=>{
            window.__arkEvents = [];
            const ch = new MessageChannel();
            ch.port1.onmessage = ev => { try { window.__arkEvents.push(JSON.parse(ev.data)); } catch {} };
            window.postMessage("ark-force-connect", "*", [ch.port2]);
        });
        await page.locator(".graph-3d-btn").click();
        await until(page, ()=>document.querySelector(".graph-is-3d") && window.arkForce?.snapshot?.()?.three);
        await page.evaluate(()=>{ window.__arkEvents.length = 0; });
        await page.evaluate(d=>window.arkForce.render(d), {...fixture, key:"simple-map-3d-switched"});
        await until(page, ()=>window.__arkEvents.some(e=>e.type==="dimension" && e.three===false));
        assert.equal(await page.evaluate(()=>!!window.arkForce.snapshot().three), false);

        await page.locator(".graph-3d-btn").click();
        await until(page, ()=>document.querySelector(".graph-is-3d") && window.arkForce?.snapshot?.()?.three);
        await page.evaluate(()=>{ window.__arkEvents.length = 0; });
        const exited = await page.evaluate(()=>window.arkForce.exitThreeD());
        assert.equal(exited, true);
        await until(page, ()=>window.__arkEvents.some(e=>e.type==="dimension" && e.three===false));
        assert.equal(await page.locator(".graph3d-layer").count(), 0);
        assert.equal(await page.evaluate(()=>!!window.arkForce.snapshot().three), false);
    } finally { await browser.close(); }
});
