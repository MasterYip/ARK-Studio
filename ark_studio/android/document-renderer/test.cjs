/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

const assert = require("node:assert/strict");
const test = require("node:test");
const fs = require("node:fs");
const path = require("node:path");
const {gunzipSync} = require("node:zlib");

let chromium;
try { ({chromium} = require("playwright")); } catch {}

const assets = path.resolve(__dirname, "../app/src/main/assets/document");
const fixture = [
    "| Name | Status | Owner | Region | Runtime | Version | Plan | Budget | Score | Notes |",
    "| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |",
    "| alpha-service | active | ARK | east-1 | online | rev.1762 | plan.json | 100 | $x^2$ | healthy |",
    "| beta-service | queued | Agent | west-2 | idle | rev.1763 | plan.json | 200 | $y^2$ | waiting |",
].join("\n");

function contentType(file) {
    if (file.endsWith(".html")) return "text/html";
    if (file.endsWith(".css")) return "text/css";
    if (file.endsWith(".js")) return "application/javascript";
    if (file.endsWith(".woff2")) return "font/woff2";
    return "application/octet-stream";
}

test("document renderer keeps wide tables horizontally scrollable on a phone viewport", {
    skip: !chromium,
    timeout: 60000,
}, async () => {
    const browser = await chromium.launch({
        args: ["--no-sandbox"],
        ...(process.env.ARK_TEST_BROWSER ? {executablePath: process.env.ARK_TEST_BROWSER} : {}),
    });
    try {
        const context = await browser.newContext({viewport: {width: 360, height: 740}, deviceScaleFactor: 1, isMobile: true, hasTouch: true});
        await context.route("http://ark.test/**", async route => {
            const name = new URL(route.request().url()).pathname.slice(1) || "index.html";
            const file = path.resolve(assets, name);
            if (!file.startsWith(assets + path.sep) || !fs.existsSync(file)) {
                return route.fulfill({status: 404, body: "missing local document asset"});
            }
            const body = file.endsWith(".gz") ? gunzipSync(fs.readFileSync(file)) : fs.readFileSync(file);
            return route.fulfill({contentType: contentType(file.replace(/\.gz$/, "")), body});
        });
        const page = await context.newPage();
        await page.goto("http://ark.test/index.html");
        await page.evaluate(source => {
            const channel = new MessageChannel();
            window.__arkReady = false;
            channel.port1.onmessage = event => {
                const payload = JSON.parse(event.data);
                if (payload.type === "ready") {
                    window.__arkReady = true;
                    channel.port1.postMessage(JSON.stringify({type: "render", source, dark: false, embedded: true}));
                }
            };
            window.postMessage("ark-doc-connect", location.origin, [channel.port2]);
        }, fixture);
        await page.waitForFunction(() => window.__arkReady && document.querySelector("table"));
        const metrics = await page.evaluate(() => {
            const wrap = document.querySelector(".md-table-wrap");
            const table = wrap && wrap.querySelector("table");
            const headers = [...document.querySelectorAll("thead th")].map(th => {
                const box = th.getBoundingClientRect();
                return {width: box.width, height: box.height};
            });
            const main = document.querySelector("main");
            return {
                hasWrap: !!wrap,
                canScroll: !!wrap && wrap.scrollWidth > wrap.clientWidth,
                headers,
                pageOverflow: main.scrollWidth > main.clientWidth,
                tableWidth: table ? table.getBoundingClientRect().width : 0,
            };
        });
        assert.equal(metrics.hasWrap, true);
        assert.equal(metrics.canScroll, true);
        assert.ok(metrics.headers.every(h => h.width >= 48 && h.height <= 44), JSON.stringify(metrics.headers));
        assert.equal(metrics.pageOverflow, false);
        assert.ok(metrics.tableWidth > 360, `table should retain intrinsic width, got ${metrics.tableWidth}`);
    } finally {
        await browser.close();
    }
});
