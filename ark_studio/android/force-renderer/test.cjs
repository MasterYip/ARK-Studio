// Run with node --test. ARK_TEST_BROWSER can select an installed Chromium.
const assert = require("node:assert/strict");
const test = require("node:test");
const path = require("node:path");
const fs = require("node:fs");
const {gunzipSync} = require("node:zlib");
let chromium;
try { ({chromium} = require("playwright")); } catch {}
const web = path.resolve(__dirname, "../../web");
const assets = path.resolve(__dirname, "../app/src/main/assets/force");
test("offline Force renders the Web positions, glyphs and label pixels and routes host actions", {skip:!chromium, timeout:60000}, async () => {
    const browser = await chromium.launch({args:["--no-sandbox"], ...(process.env.ARK_TEST_BROWSER ? {executablePath:process.env.ARK_TEST_BROWSER} : {})});
    try {
        const context = await browser.newContext({viewport:{width:360,height:680},deviceScaleFactor:1,isMobile:true,hasTouch:true});
        const errors=[], mediaRequests=[];
        const thumb=Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVQIHWP4z8DwHwAFgAI/ScLbtAAAAABJRU5ErkJggg==","base64");
        await context.route("http://ark.test/**", async route => {
            const name = new URL(route.request().url()).pathname.slice(1);
            if (/^(?:assets\/force\/inline\/(?:unit|project)\/\d+|api\/media\/(?:project\/)?\d+\/raw)$/.test(name)) {
                mediaRequests.push(name);
                return route.fulfill({contentType:"image/png", body:thumb});
            }
            if (name === "reference.html") return route.fulfill({contentType:"text/html",body:'<!doctype html><html data-theme="light"><meta name="viewport" content="width=device-width, initial-scale=1"><link rel="stylesheet" href="/web/css/app.css"><link rel="stylesheet" href="/web/css/mobile.css"><body data-tab="map"><div id="g" class="graph-host"></div></body></html>'});
            const file = name.startsWith("web/") ? path.resolve(web, name.slice(4)) : path.resolve(assets,name);
            if (!file.startsWith(web+path.sep) && !file.startsWith(assets+path.sep)) return route.abort();
            let content;
            if (fs.existsSync(file)) content = fs.readFileSync(file);
            else if(fs.existsSync(file+".gz")) content = gunzipSync(fs.readFileSync(file+".gz"));
            else return route.fulfill({status:404,body:"missing local file"});
            await route.fulfill({contentType:file.endsWith(".html") ? "text/html" : file.endsWith(".css") ? "text/css" : "application/javascript",body:content});
        });
        await context.addInitScript(() => {
            let seed=9173;
            Math.random=()=>((seed=(Math.imul(seed,1664525)+1013904223)>>>0)/4294967296);
            // Compare the same simulation tick regardless of renderer/CI scheduling.
            window.requestAnimationFrame=callback=>{(window.framesToRun ||= []).push(callback); return window.framesToRun.length};
            let time = 0;
            performance.now = () => time;
            window.nextFrame=()=>{
                time += 1000/60;
                const work=window.framesToRun || []; window.framesToRun=[];
                for(const f of work) f(time);
            };
        });
        const page=await context.newPage(), ref=await context.newPage();
        for(const p of [page,ref]) p.on("pageerror",err=>errors.push(err.message));
        await page.addInitScript(() => {
            // Chromium 83 on field devices lacks these newer DOM, JS and Canvas APIs.
            delete Element.prototype.replaceChildren;
            delete CanvasRenderingContext2D.prototype.roundRect;
            delete String.prototype.replaceAll;
            delete String.prototype.at;
            delete Array.prototype.at;
            delete Object.hasOwn;
            delete window.structuredClone;
        });
        await page.goto("http://ark.test/index.html");
        await page.evaluate(() => {
            const channel=new MessageChannel(); window.events=[];
            channel.port1.onmessage=e=>{
                const event=JSON.parse(e.data);
                window.events.push(event);
                if(event.type==="graphOperation"){
                    const result = window.graphTestApi?.(event.operation,event.args) || {};
                    channel.port1.postMessage(JSON.stringify({id:event.id,result}));
                }
            };
            window.postMessage("ark-force-connect",location.origin,[channel.port2]);
        });
        await page.waitForFunction(()=>window.events.some(e=>e.type==="ready"),{},{polling:30});
        const kinds=["topic","task","task","artifact","idea","note"];
        const nodes=kinds.map((type,i)=>({id:i+1,uid:"U-"+i,type,status:["open","active","done","review","blocked","open"][i],
            title:["Research","Read observations","Review work","Field evidence","Second sampling","Other note"][i],degree:[3,2,1,1,1,0][i],
            x:i*31-85,y:Math.sin(i*1.7)*97}));
        const edges=[[2,1],[3,1],[4,2],[5,1]].map(([source,target],i)=>({id:i+1,source,target,relation:i===3?"supports":"part_of"}));
        nodes[1].media=[
            {id:19,is_image:true,url:"field.png",raw_url:"/api/media/19/raw"},
            {id:20,is_image:true,url:"plot.png",raw_url:"/api/media/project/20/raw"},
        ];
        const data={nodes,edges,lang:"en",key:"acceptance",dark:false};
        await page.evaluate(d=>window.arkForce.render(d),data);
        const size=await page.locator(".graph-host").boundingBox();
        assert.ok(size.height>300);
        await ref.goto("http://ark.test/reference.html");
        await ref.evaluate(async ({data,size})=>{
            const {GraphView}=await import("/web/js/graph.js");
            const host=document.getElementById("g");
            host.style.width=size.width+"px"; host.style.height=size.height+"px"; host.style.minHeight="0";
            const view=new GraphView(host,{mapGraph:true,layout:"force",cameraKey:data.key,persistLayout:false,activity:true});
            const { GraphFilterIndex } = await import("/web/js/graph-filter.js");
            const shown = new GraphFilterIndex(data).filter({}, "", {all:true});
            view.setData(shown.nodes,shown.edges,{layout:"force"});
            window.reference = view;
        },{data,size});
        const frame=p=>p.evaluate(()=>{
            for(let i=0;i<45;i++) window.nextFrame();
            return document.querySelector(".graph-host canvas").toDataURL();
        });
        assert.equal(await frame(page),await frame(ref),"canvas content diverged at identical tick and viewport");
        const painted = await page.locator(".graph-host canvas").first().evaluate(canvas => {
            const rgba=canvas.getContext("2d").getImageData(0,0,canvas.width,canvas.height).data;
            let color=0;
            for (let i=0;i<rgba.length;i+=4) if (rgba[i+3] && Math.max(rgba[i],rgba[i+1],rgba[i+2])-Math.min(rgba[i],rgba[i+1],rgba[i+2])>65) color++;
            return color;
        });
        assert.ok(painted>200, "the matching canvases contain colored nodes");
        assert.deepEqual(errors,[]);
        // Exercise the native Mind → Force route, not merely the initial Force rendering.
        // A retained card-layout zoom used to shrink the settled cloud below the label threshold.
        const selector = page.locator("select.graph-sel").first();
        await selector.selectOption("mind", {force:true});
        // A late native data refresh must leave the locally chosen Mind layout in place.
        await page.evaluate(d => window.arkForce.render({...d,layout:"force"}), data);
        assert.equal(await page.evaluate(()=>window.arkForce.snapshot().layout),"mind");
        await selector.selectOption("force", {force:true});
        await ref.evaluate(() => { window.reference.setLayout("mind"); window.reference.setLayout("force"); });
        async function settledCamera(page, offline) {
            return page.evaluate(offline => {
                for (let i=0; i<650; i++) window.nextFrame();
                const camera = offline ? window.arkForce.snapshot() : window.reference;
                return {zoom:camera.zoom, pan:camera.pan};
            }, offline);
        }
        const packedCamera = await settledCamera(page,true), webCamera = await settledCamera(ref,false);
        assert.ok(Math.abs(packedCamera.zoom - webCamera.zoom) < 0.00001, JSON.stringify({packedCamera,webCamera}));
        assert.ok(packedCamera.zoom > 0.55, "the test graph must retain visible labels");
        assert.ok(mediaRequests.includes("assets/force/inline/unit/19"),mediaRequests.join(","));
        assert.ok(mediaRequests.includes("assets/force/inline/project/20"),mediaRequests.join(","));
        for(const [label,type] of [["Graph checks","checks"],["New claim","newClaim"],["List","list"],["Timeline","gantt"]]){
            await page.getByRole("button",{name:label,exact:true}).dispatchEvent("click");
            await page.waitForFunction(type=>window.events.some(e=>e.type===type),type,{polling:30});
        }
        await page.locator(".graph-edge-filter-btn").dispatchEvent("click");
        assert.equal(await page.locator(".graph-edge-filter:not(.graph-activity-menu) input[type=checkbox]").count(), 3);
        await page.locator(".graph-activity-btn").dispatchEvent("click");
        await page.evaluate(() => {
            const box = document.querySelector("[data-activity-on]");
            box.checked = true;
            box.dispatchEvent(new Event("change"));
        });
        await page.waitForFunction(() => window.events.some(e=>e.type === "activity" && e.days === 7), {}, {polling:30});
        await page.evaluate(() => window.arkForce.activity(7, {count:{1:4}, last:{1:"2026-11-28T11:00:00Z"}}));
        assert.equal(await page.evaluate(()=>window.arkForce.locate("U-1")),true);
        await page.evaluate(nodes=>window.graphTestUnits=nodes,nodes);
        // Edit with the real canvas shortcuts and verify the exact writes across its private port.
        await page.evaluate(() => {
            let sequence=100;
            window.graphTestApi=(operation,args)=>{
                if(operation==="unitsBatch") return {units:window.graphTestUnits.filter(node=>args[0].includes(node.id))};
                if(operation==="batchUpdate") {
                    const updated=window.graphTestUnits.map(node=>({...node,tags:args[0].tags_add || []}));
                    return {updated,skipped:[]};
                }
                if(operation==="assignees") return {users:[]};
                if(operation==="createUnit") {const id=++sequence;return {unit:{...args[0],id,uid:"N-"+id}};}
                if(operation==="createLink") return {...args[0],id:++sequence};
                return {};
            };
            window.arkForce.setLayout("mind");
            document.querySelectorAll(".graph-mode-btn")[1].click();
            window.arkForce.locate("U-1");
        });
        for (const [key,uid] of [["Tab","N-101"],["Enter","N-103"]]) {
            await page.locator(".graph-host").dispatchEvent("keydown",{key,bubbles:true,cancelable:true});
            await page.waitForFunction(uid=>window.arkForce.locate(uid),uid,{polling:30});
            await page.waitForSelector("textarea.graph-mind-editor",{state:"attached"});
            await page.locator("textarea.graph-mind-editor").dispatchEvent("keydown",{key:"Enter",bubbles:true});
        }
        const createdLinks=await page.evaluate(()=>window.events.filter(e=>e.operation==="createLink").map(e=>e.args[0]));
        assert.deepEqual(createdLinks.map(link=>[link.source,link.target,link.relation]),[[101,2,"part_of"],[103,2,"part_of"]]);
        await page.evaluate(() => {
            const host=document.querySelector(".graph-host"),canvas=host.querySelector("canvas");
            window.arkForce.locate("U-2");
            for(let i=0;i<40;i++) window.nextFrame();
            host.dispatchEvent(new KeyboardEvent("keydown",{key:"a",ctrlKey:true,bubbles:true}));
            // Hit-test a visible card like a phone long press, independent of font/layout measurements.
            const bounds=canvas.getBoundingClientRect();
            for(let y=12;y<bounds.height;y+=14) for(let x=12;x<bounds.width;x+=32) {
                canvas.dispatchEvent(new MouseEvent("contextmenu",{clientX:bounds.left+x,clientY:bounds.top+y,button:2,bubbles:true}));
                if(document.body.innerText.includes("Bulk edit")) return;
            }
        });
        assert.ok(await page.getByText("Bulk edit…",{exact:true}).count(),await page.locator("body").innerText());
        await page.getByText("Bulk edit…",{exact:true}).dispatchEvent("click");
        const inspector=page.locator("[data-multi-inspector]");
        await inspector.waitFor({state:"attached",timeout:2500});
        assert.equal(await inspector.locator("[data-multi-nodes] button").count(),nodes.length);
        const tag=inspector.locator("[data-multi-tag-input]");
        await tag.evaluate(input=>{input.value="field-tested";input.dispatchEvent(new KeyboardEvent("keydown",{key:"Enter",bubbles:true}));});
        await page.waitForFunction(()=>window.events.some(e=>e.operation==="batchUpdate"),{},{polling:30});
        const batch=await page.evaluate(()=>window.events.find(e=>e.operation==="batchUpdate").args[0]);
        assert.equal(batch.units.length,nodes.length);
        assert.deepEqual(batch.tags_add,["field-tested"]);
        await inspector.locator("[data-multi-undo]").dispatchEvent("click");
        await page.waitForFunction(()=>window.events.some(e=>e.operation==="batchUpdate" && e.args[0].updates?.length),{},{polling:30});
        await inspector.locator(".drawer-close").dispatchEvent("click");

        // Complete Filter Rail + Display Panel + bridged API operations integration.
        await page.evaluate(({nodes, edges}) => {
            let topicSeq = 300;
            window.graphTestApi = (operation, args) => {
                if (operation === "graphBodies") return {bodies: [[6, "spectroscopy calibration needle"]]};
                if (operation === "graphActivity") return {count: {1: 5, 2: 2}, last: {1: new Date().toISOString()}};
                if (operation === "assignees") return {me: "alice", me_member: true, users: [{username: "alice", display_name: "Alice"}, {username: "bob", display_name: "Bob"}]};
                if (operation === "createUnit") {
                    const id = ++topicSeq;
                    return {unit: {...args[0], id, uid: "TOP-" + id}};
                }
                if (operation === "updateMe") return {ok: true};
                return {};
            };
            const enriched = nodes.map((n, i) => ({
                ...n,
                importance: i % 2 === 0 ? "p1" : "p2",
                assignee: i === 1 ? "alice" : null,
                assignee_effective: i === 1 ? "alice" : null,
                updated_at: "2026-11-30T10:00:00Z",
            }));
            window.arkForce.render({
                nodes: enriched, edges, lang: "en", key: "filters-suite", project: "proj-1",
                user: "alice",
                users: [{username: "alice", display_name: "Alice"}, {username: "bob", display_name: "Bob"}],
                vocab: {
                    types: ["topic","task","artifact","idea","note"].map(id => ({id})),
                    statuses: ["open","active","done","review","blocked"].map(id => ({id})),
                    importance: ["p0","p1","p2"].map(id => ({id})),
                    relations: ["part_of","supports"].map(id => ({id})),
                },
                dark: false, readOnly: false,
            });
        }, {nodes, edges});
        await page.waitForFunction(() => window.events.some(e => e.type === "filtersChanged" && e.total === 6), {}, {polling:30});

        // Open filter rail and verify backState + filtersOpen events.
        assert.equal(await page.evaluate(() => window.arkForce.openFilters()), true);
        await page.waitForSelector(".apk-map-filters", {state:"visible"});
        await page.waitForFunction(() => window.events.some(e => e.type === "filtersOpen" && e.open === true), {}, {polling:30});

        // Full-text body search triggers bridged api.graphBodies() and matches node 6 ("Other note").
        const filterSearch = page.locator(".apk-map-filters .filter-input").first();
        await filterSearch.fill("spectroscopy");
        await filterSearch.dispatchEvent("keydown", {key:"Enter", bubbles:true});
        await page.waitForFunction(() => window.events.some(e => e.operation === "graphBodies"), {}, {polling:30});
        await page.waitForFunction(() => document.querySelector(".toolbar > .count")?.textContent.trim().startsWith("1 "), {}, {polling:30});
        assert.ok(await page.evaluate(() => window.arkForce.filterCount() >= 1));

        // Clear search, toggle status/importance/minLinks/context/timeMode=activity.
        await page.locator(".apk-map-filters .rail-clear-btn").dispatchEvent("click");
        await page.waitForFunction(() => document.querySelector(".toolbar > .count")?.textContent.trim().startsWith("6 "), {}, {polling:30});

        // Toggle type chip, status chip, importance chip, minLinks slider, and context checkbox.
        await page.locator('.apk-map-filters [data-filter-group="statuses"][data-value="active"]').dispatchEvent("click");
        await page.waitForFunction(() => window.arkForce.filterCount() >= 1, {}, {polling:30});
        await page.locator('.apk-map-filters [data-filter-group="importance"][data-value="p1"]').dispatchEvent("click");
        await page.locator('.apk-map-filters [data-focus-key="min-links"]').evaluate(el => {
            el.value = "1";
            el.dispatchEvent(new Event("change", {bubbles:true}));
        });
        await page.locator('.apk-map-filters .filter-check input[type="checkbox"]').nth(1).evaluate(el => {
            el.checked = true;
            el.dispatchEvent(new Event("change", {bubbles:true}));
        });
        await page.waitForSelector(".toolbar .apk-context-pill", {state:"attached"});

        // Switch Time mode to Activity -> triggers bridged api.graphActivity().
        await page.locator(".apk-map-filters .time-mode-btn").last().dispatchEvent("click");
        await page.waitForFunction(() => window.events.some(e => e.operation === "graphActivity"), {}, {polling:30});

        // Save filters as default, reset, and save filters as topic via modal.
        await page.locator(".apk-map-filters .rail-set-default").dispatchEvent("click");
        await page.locator(".apk-map-filters .rail-default-more").dispatchEvent("click");
        await page.getByText("Save as topic…", {exact:true}).dispatchEvent("click");
        await page.waitForSelector("#overlay-root .modal-backdrop", {state:"visible"});
        await page.locator("#overlay-root .modal-backdrop input.input").fill("Active P1 Slice");
        await page.locator("#overlay-root .modal-backdrop button.primary").dispatchEvent("click");
        await page.waitForFunction(() => window.events.some(e => e.operation === "createUnit" && e.args[0]?.type === "topic" && e.args[0]?.design?.rule), {}, {polling:30});
        await page.waitForFunction(() => window.events.some(e => e.type === "topic" && String(e.uid).startsWith("TOP-")), {}, {polling:30});

        // Hardware back closes filter rail cleanly.
        assert.equal(await page.evaluate(() => window.arkForce.back()), true);
        assert.equal(await page.locator(".apk-map-filters").count(), 0);
        await page.waitForFunction(() => window.events.some(e => e.type === "filtersOpen" && e.open === false), {}, {polling:30});

        // Display / Layers panel: open, switch tab, toggle setting -> bridged updateMe, back() closes it.
        await page.locator(".graph-display-btn").dispatchEvent("click");
        await page.waitForSelector(".apk-display-menu:not(.hidden)", {state:"visible"});
        await page.locator('.apk-display-menu [data-display-tab="mind"]').dispatchEvent("click");
        await page.locator('.apk-display-menu input[type="checkbox"]').first().evaluate(el => {
            el.checked = !el.checked;
            el.dispatchEvent(new Event("change", {bubbles:true}));
        });
        await page.waitForFunction(() => window.events.some(e => e.operation === "updateMe"), {}, {polling:30});
        assert.equal(await page.evaluate(() => window.arkForce.back()), true);
        assert.equal(await page.locator(".apk-display-menu:not(.hidden)").count(), 0);

        await page.evaluate(()=>window.arkForce.render({nodes:[],edges:[],lang:"zh",key:"other",dark:true,readOnly:true}));
        assert.equal(await page.locator("html").getAttribute("data-theme"),"dark");
        assert.equal(await page.locator("html").getAttribute("lang"),"zh-CN");
        assert.ok(await page.locator(".head-actions .primary-btn").isDisabled());
        assert.equal(await page.locator(".graph-mode-btn").count(),0);
        assert.deepEqual(await page.evaluate(()=>window.events.filter(e=>e.type==="error")),[]);
    } finally { await browser.close(); }
});
