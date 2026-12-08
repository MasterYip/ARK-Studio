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
async function until(page, fn, arg) {
    for (let i = 0; i < 300; i++) {
        if (await page.evaluate(fn, arg)) return;
        await new Promise(r => setTimeout(r, 30));
    }
    throw new Error("Timed out waiting for condition: " + fn);
}
const assets = path.resolve(__dirname, "../app/src/main/assets/force");
const fixture = require("../../server/internal/resources/testdata/golden.json");
const graph = JSON.parse(fixture.graphs.find(x => x.name === "gpu").graph);

async function openHarness(browser, viewport = {width:412, height:820}) {
    const page = await browser.newPage({viewport, isMobile:true, hasTouch:true});
    const errors = [], illegal = [];
    page.on("pageerror", error => errors.push(error.message));
    await page.route("**/*", async route => {
        const url = new URL(route.request().url());
        if (url.host !== "ark.test" || !/^\/(resources\.html|resources\.js|resources\.css|bridge\.js|force\.css)$/.test(url.pathname)) {
            illegal.push(url.pathname);
            return route.abort();
        }
        const file = path.join(assets, url.pathname);
        const body = fs.existsSync(file) ? fs.readFileSync(file) : gunzipSync(fs.readFileSync(file + ".gz"));
        return route.fulfill({body, contentType:file.endsWith(".html") ? "text/html" : file.endsWith(".css") ? "text/css" : "application/javascript"});
    });
    await page.goto("http://ark.test/resources.html");
    await page.evaluate(() => {
        const channel = new MessageChannel();
        window.events = [];
        channel.port1.onmessage = event => window.events.push(JSON.parse(event.data));
        window.postMessage("ark-force-connect", location.origin, [channel.port2]);
    });
    await until(page, () => window.events.some(e => e.type === "ready"));
    return {page, errors, illegal};
}

function launchOpts() {
    return {args:["--no-sandbox"], ...(process.env.ARK_TEST_BROWSER ? {executablePath:process.env.ARK_TEST_BROWSER} : {})};
}

test("paired resource canvas displays, filters and selects cards, retains data on network error and recovers", {skip:!chromium, timeout:40000}, async () => {
    const browser = await chromium.launch(launchOpts());
    try {
        const {page, errors, illegal} = await openHarness(browser);
        await page.evaluate(resourceGraph => window.arkForce.render({resourceGraph, seq:1, lang:"en", readOnly:true}), graph);
        await until(page, () => window.arkForce.snapshot().cards > 0 && window.events.some(e => e.type === "resourcesPainted"));
        assert.equal(await page.locator(".head-actions button").count(), 1);
        const snapshot = () => page.evaluate(() => window.arkForce.snapshot());
        const initial = await snapshot();
        assert.equal(initial.cards, graph.devices.length);
        assert.equal(initial.inventory, false);
        await page.locator('[data-resources-tool="zoom-in"]').click();
        assert.ok((await snapshot()).zoom > initial.zoom);
        await page.locator('[data-resource-type="gpu"]').click();
        assert.equal(await page.locator('[data-resource-type="gpu"]').getAttribute("aria-pressed"), "true");
        await page.locator('[data-resource-type="gpu"]').click();
        const image = page.locator(".resources-canvas");
        await image.scrollIntoViewIfNeeded();
        const point = await image.evaluate(canvas => {
            const state = document.querySelector("[data-resources-graph]").__resources;
            const card = Array.from(state.layout.values()).find(c => c.device.kind === "gpu-server");
            const r = canvas.getBoundingClientRect();
            return {x:r.left + card.x * state.zoom + state.pan.x, y:r.top + (card.y - card.h / 2 + 16) * state.zoom + state.pan.y, id:card.device.id};
        });
        await page.mouse.click(point.x, point.y);
        assert.equal((await snapshot()).selected, point.id);
        assert.equal((await snapshot()).details, true);
        assert.equal(await page.locator("[data-resources-check], [data-resources-merge], [data-resources-pref]").count(), 0);
        await page.locator(".resources-panel .panel-head button").click();
        await until(page, () => window.events.some(e => e.type === "resourcesRefresh"));
        // Duplicate appearance replay (same seq) must not prematurely resolve the pending refresh.
        await page.evaluate(resourceGraph => window.arkForce.render({resourceGraph, seq:1, dark:true, lang:"en", readOnly:true}), graph);
        await page.evaluate(() => window.arkForce.render({resourceError:"Offline; reconnect and retry.", seq:2, lang:"en"}));
        assert.match(await page.locator(".resources-status").innerText(), /Offline/);
        assert.equal((await snapshot()).cards, initial.cards);
        await page.locator(".resources-panel .panel-head button").click();
        await page.evaluate(resourceGraph => window.arkForce.render({resourceGraph, seq:3, lang:"en", readOnly:true}), graph);
        assert.equal((await snapshot()).error, "");
        assert.equal((await snapshot()).selected, point.id);
        assert.deepEqual(errors, []);
        assert.deepEqual(illegal, []);
    } finally { await browser.close(); }
});

test("support inventory fallback renders an interactive resource graph with cards, links and inventory action", {skip:!chromium, timeout:40000}, async () => {
    const browser = await chromium.launch(launchOpts());
    try {
        const {page, errors, illegal} = await openHarness(browser);
        const support = {
            project:"p1",
            generated_at:"2026-12-02T00:00:00Z",
            hosts:[
                {id:"ark", kind:"ark", label:"ark-01", scope:"shared", state:"online", code:"heartbeat", sessions_running:2},
                {id:"gpu:train-01", kind:"gpu-server", label:"train-01", scope:"shared", state:"online", code:"probe_ok",
                    probed_at:"2026-12-02T00:00:00Z", gpu:{total:4, free:2, ours:1, busy_others:1}, jobs:{running:1, queued:2}},
                {id:"host:laptop", kind:"host", label:"Alice Laptop", scope:"personal", mine:true, state:"stale",
                    last_seen:"2026-12-01T12:00:00Z", paths_set:3, paths_missing:0},
            ],
            agents:{session_counts:{running:2, active:2, total:5}},
            library:{repository:2, storage:1, task_space:1, bytes:2147483648},
            gpu:{enabled:true},
        };
        await page.evaluate(resourceInventory => window.arkForce.render({resourceInventory, seq:1, lang:"en", readOnly:true}), support);
        await until(page, () => window.arkForce.snapshot().cards === 3 && window.events.some(e => e.type === "resourcesPainted"));
        const snap = await page.evaluate(() => window.arkForce.snapshot());
        assert.equal(snap.cards, 3);
        assert.equal(snap.links, 2);
        assert.equal(snap.inventory, true);
        assert.equal(await page.locator('[data-resource-type="gpu"]').count(), 1);
        assert.equal(await page.locator("[data-resource-inventory]").isVisible(), true);
        await page.locator("[data-resource-inventory]").click();
        await until(page, () => window.events.some(e => e.type === "resourceInventory"));
        const image = page.locator(".resources-canvas");
        await image.scrollIntoViewIfNeeded();
        const point = await image.evaluate(canvas => {
            const state = document.querySelector("[data-resources-graph]").__resources;
            const card = Array.from(state.layout.values()).find(c => c.device.kind === "gpu-server");
            const r = canvas.getBoundingClientRect();
            return {x:r.left + card.x * state.zoom + state.pan.x, y:r.top + (card.y - card.h / 2 + 16) * state.zoom + state.pan.y, id:card.device.id};
        });
        await page.mouse.click(point.x, point.y);
        assert.equal((await page.evaluate(() => window.arkForce.snapshot())).selected, point.id);
        assert.equal((await page.evaluate(() => window.arkForce.snapshot())).details, true);
        // Switching to a full resourceGraph hides the inventory sheet button.
        await page.evaluate(resourceGraph => window.arkForce.render({resourceGraph, seq:2, lang:"en", readOnly:true}), graph);
        await until(page, () => window.arkForce.snapshot().inventory === false);
        assert.deepEqual(errors, []);
        assert.deepEqual(illegal, []);
    } finally { await browser.close(); }
});

test("offline GPU dashboard renders themes, mixed/error servers, occupied fallback and keeps cards on refresh error", {skip:!chromium, timeout:40000}, async () => {
    const browser = await chromium.launch(launchOpts());
    try {
        const {page, errors, illegal} = await openHarness(browser, {width:360, height:760});
        const emptyData = {queue_enabled:true, probe:{servers:[]}, jobs:[]};
        await page.evaluate(d => window.arkForce.render({gpuDashboard:d, seq:1, lang:"en", readOnly:true}), emptyData);
        await until(page, () => window.arkForce.snapshot().gpu === true && window.events.some(e => e.type === "gpuPainted"));
        assert.equal(await page.locator("[data-gpu-details]").isVisible(), false);

        const mixed = {
            queue_enabled:true,
            checked_at:"2026-12-02T00:00:00Z",
            probe:{servers:[
                {server:"portable-01", ok:true, gpus:[{index:0, memory_total_mb:8192, memory_used_mb:1024, utilization_pct:12}], system:{}},
                {server:"offline-02", ok:false, error:{kind:"timeout", message:"SSH timed out"}, gpus:[]},
            ]},
            jobs:[{id:"test-job", job:"calibration", server:"portable-01", status:"running", gpu_indices:[0]}],
        };
        let seq = 2;
        for (const width of [360, 412]) for (const dark of [false, true]) {
            await page.setViewportSize({width, height:760});
            await page.evaluate(([d, theme, s]) => window.arkForce.render({gpuDashboard:d, seq:s, dark:theme, lang:"en", readOnly:true}), [mixed, dark, seq++]);
            await until(page, theme => document.documentElement.dataset.theme === (theme ? "dark" : "light") && window.arkForce.snapshot().chips === 1, dark);
            const outside = await page.locator(".task-gpu-server,.task-gpu-chip,.task-gpu-job,.task-gpu-panel .ghost-btn").evaluateAll(nodes => nodes.filter(n => n.getBoundingClientRect().right > innerWidth + 1).map(n => n.className));
            assert.deepEqual(outside, []);
            assert.equal(await page.locator("[data-gpu-details]").isVisible(), true);
            assert.equal(await page.locator(".task-gpu-job .danger").count(), 0);
            const errText = await page.locator(".task-gpu-probe-error").innerText();
            assert.match(errText, /SSH timed out/);
            assert.ok(!errText.includes("[object Object]"));
        }

        // Manual refresh that fails transiently must keep existing server cards rendered.
        await page.locator(".task-gpu-panel .panel-head button").last().click();
        await until(page, () => window.events.some(e => e.type === "gpuRefresh"));
        await page.evaluate(([d, s]) => window.arkForce.render({gpuDashboard:d, gpuRefreshError:"Timeout waiting for SSH", seq:s, lang:"en", readOnly:true}), [mixed, seq++]);
        assert.equal((await page.evaluate(() => window.arkForce.snapshot())).servers, 1);
        assert.equal((await page.evaluate(() => window.arkForce.snapshot())).chips, 1);

        // occupiedOnly with all servers failing must still render the occupied-empty banner (never blank).
        const allFailed = {
            queue_enabled:false,
            probe:{servers:[{server:"offline-02", ok:false, error:{kind:"ssh", message:"Connection refused"}, gpus:[]}]},
            jobs:[],
        };
        await page.locator("[data-gpu-occupied]").click();
        await page.evaluate(([d, s]) => window.arkForce.render({gpuDashboard:d, occupiedOnly:true, seq:s, lang:"en", readOnly:true}), [allFailed, seq++]);
        await until(page, () => document.querySelectorAll(".task-gpu-occupied-empty").length === 1);
        assert.equal(await page.locator(".task-gpu-occupied-empty button").isVisible(), true);

        await page.locator("[data-gpu-details]").click();
        await until(page, () => window.events.some(e => e.type === "gpuOccupied" && e.on) && window.events.some(e => e.type === "gpuDetails"));
        assert.deepEqual(errors, []);
        assert.deepEqual(illegal, []);
    } finally { await browser.close(); }
});
