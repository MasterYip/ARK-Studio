// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Optional browser regression (Playwright) against a real ark-server:
//   ARK_TEST_SERVER=ark_studio/server/ark-server.exe node --test tests/browser/notice_scroll_target.test.cjs
//   (ARK_TEST_BROWSER=<path to Chrome/Edge>; ARK_TEST_SHOTS=<dir> keeps the screenshots)
// Notices that jump into a node land on their target: "Open" on a reply
// notice (Home > Needs you) puts the reply's top just under the top of the
// node details, docked, narrow and on a phone, although images (served
// slowly, without a size) and a Mermaid diagram above it grow the page
// afterwards; a wheel turn of the person stops the re-anchoring.  Open on
// the reply's card (project board, personal board) and a "Review this"
// anchor to a heading below the same content land the same way.
const assert = require('node:assert/strict');
const { spawn } = require('node:child_process');
const { mkdtempSync, rmSync } = require('node:fs');
const net = require('node:net');
const os = require('node:os');
const path = require('node:path');
const test = require('node:test');
const zlib = require('node:zlib');
let chromium;
try { ({ chromium } = require('playwright')); } catch { /* Optional browser dependency. */ }

const SERVER = process.env.ARK_TEST_SERVER ? path.resolve(process.env.ARK_TEST_SERVER) : '';
const IMAGE_DELAY_MS = 1200;
const NEAR_TOP_PX = 40;

function freePort() {
  return new Promise((resolve, reject) => {
    const probe = net.createServer();
    probe.once('error', reject);
    probe.listen(0, '127.0.0.1', () => { const { port } = probe.address(); probe.close(() => resolve(port)); });
  });
}

// The reply notice row on Home: the message center lists it under the
// 回复 kind (long lines fold behind "Show more"), the classic Needs you in
// its foldable Replies block.
async function showReplyRow(page, row) {
  try { await row.waitFor({ timeout: 15000 }); return; } catch { /* folded or filtered */ }
  if (await page.locator('.hc-chip[data-kind="reply"]').count()) {
    await page.locator('.hc-chip[data-kind="reply"]').click();
    for (const more of await page.locator('.hc-panel .show-more[aria-expanded="false"]').all()) await more.click();
  } else {
    await page.locator('.needs-replies-head').first().click();
  }
  await row.waitFor({ timeout: 5000 });
}

async function api(base, method, route, body, headers = {}) {
  const res = await fetch(base + route, {
    method, headers: { Origin: base, ...(body ? { 'Content-Type': 'application/json' } : {}), ...headers },
    body: body ? JSON.stringify(body) : undefined,
  });
  const data = await res.json();
  if (!res.ok) throw new Error(`${method} ${route}: ${res.status} ${JSON.stringify(data)}`);
  return data;
}

// A plain grey PNG of w x h.
function png(w, h) {
  const table = [];
  for (let n = 0; n < 256; n++) { let c = n; for (let k = 0; k < 8; k++) c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1; table[n] = c >>> 0; }
  const crc = (buf) => { let c = 0xffffffff; for (const x of buf) c = table[(c ^ x) & 255] ^ (c >>> 8); return (c ^ 0xffffffff) >>> 0; };
  const chunk = (type, data) => {
    const len = Buffer.alloc(4); len.writeUInt32BE(data.length);
    const td = Buffer.concat([Buffer.from(type), data]);
    const sum = Buffer.alloc(4); sum.writeUInt32BE(crc(td));
    return Buffer.concat([len, td, sum]);
  };
  const ihdr = Buffer.alloc(13); ihdr.writeUInt32BE(w, 0); ihdr.writeUInt32BE(h, 4); ihdr[8] = 8; ihdr[9] = 2;
  const line = Buffer.concat([Buffer.from([0]), Buffer.alloc(w * 3, 150)]);
  return Buffer.concat([Buffer.from([137, 80, 78, 71, 13, 10, 26, 10]), chunk('IHDR', ihdr),
    chunk('IDAT', zlib.deflateSync(Buffer.concat(Array.from({ length: h }, () => line)))), chunk('IEND', Buffer.alloc(0))]);
}

// Body with three late images and a Mermaid diagram above everything else.
function longBody(base, tail = '') {
  const img = (n) => `![figure ${n}](${base}/slow-img/${n}.png)`;
  return ['# Overview', 'Intro paragraph. '.repeat(30), img(1), '## Diagram',
    '```mermaid\ngraph TD\nA[Start]-->B[Load]\nB-->C{OK?}\nC-->|yes|D[Done]\nC-->|no|E[Retry]\nE-->B\nD-->F[Report]\nF-->G[Archive]\n```',
    '## Results', ...Array.from({ length: 12 }, (_, i) => `Paragraph ${i}: ${'measured value and notes. '.repeat(12)}`),
    img(2), '## More', img(3), tail].join('\n\n');
}

// Where the target sits in its scroll box: px below the box's visible top.
function measure(page, selector) {
  return page.evaluate((sel) => {
    const els = [...document.querySelectorAll(sel)];
    const el = els.find((e) => e.closest('.drawer')) || els[els.length - 1];
    if (!el) return null;
    let box = el.parentElement;
    while (box && !(box.scrollHeight > box.clientHeight + 1 && /(auto|scroll)/.test(getComputedStyle(box).overflowY))) box = box.parentElement;
    const r = el.getBoundingClientRect();
    const b = box ? box.getBoundingClientRect() : { top: 0, bottom: innerHeight };
    const top = Math.max(b.top, 0);
    const bottom = Math.min(b.bottom, innerHeight);
    return { off: Math.round(r.top - top), visible: r.top >= top - 1 && r.top < bottom - 20, scrollTop: box ? Math.round(box.scrollTop) : -1,
      flash: el.classList.contains('comment-flash') || el.classList.contains('anchor-flash') };
  }, selector);
}

test('notices land on their target: reply Open and review anchors', { skip: !chromium || !SERVER, timeout: 300000 }, async () => {
  const dir = mkdtempSync(path.join(os.tmpdir(), 'ark-notice-scroll-'));
  const shots = process.env.ARK_TEST_SHOTS || dir;
  const port = await freePort();
  const base = `http://127.0.0.1:${port}`;
  const server = spawn(SERVER, ['serve', '--root', path.join(dir, 'projects'), '--host', '127.0.0.1', '--port', String(port),
    '--no-demo', '--sessions-root', path.join(dir, 'sessions'), '--web-root', path.resolve(__dirname, '../../ark_studio/web')],
  { stdio: ['ignore', 'pipe', 'pipe'] });
  let log = '';
  server.stdout.on('data', (chunk) => { log += chunk; });
  server.stderr.on('data', (chunk) => { log += chunk; });
  let browser;
  try {
    for (let i = 0; ; i += 1) {
      try { await api(base, 'GET', '/api/health'); break; } catch (err) {
        if (i > 100) throw new Error(`server did not start: ${err.message}\n${log}`);
        await new Promise((r) => setTimeout(r, 200));
      }
    }
    await api(base, 'POST', '/api/projects', { name: 'Notice scroll' });
    // A long node with many threads, long (folded) comments and a reply deep in a thread.
    const uid = (await api(base, 'POST', '/api/units', { type: 'note', title: 'Long node with comments', body: longBody(base) })).unit.uid;
    const comment = async (body, replyTo = null) => (await api(base, 'POST', `/api/units/${uid}/comments`,
      { body, kind: replyTo ? 'agent_reply' : 'comment', ...(replyTo ? { reply_to: replyTo } : {}) },
      replyTo ? { 'X-Agent-Name': 'bot' } : {})).comment.id;
    let target = null;
    for (let i = 0; i < 12; i++) {
      const root = await comment(`Thread ${i}: ${i % 3 === 0 ? 'long comment line.\n\n'.repeat(25) : 'short question?'}`);
      for (let j = 0; j < (i % 4) + 1; j++) {
        const id = await comment(`Reply ${i}.${j} ${j === 1 ? 'long reply text.\n\n'.repeat(20) : 'ok'}`, root);
        if (i === 7 && j === 2) target = id;
      }
    }
    // A unit in review whose note points at a heading under the same content.
    const reviewed = (await api(base, 'POST', '/api/units', { type: 'experiment', title: 'Ablation with figures',
      body: longBody(base, `## Verdict\n\n${'acc 0.5 against 0.4 on every seed.\n\n'.repeat(30)}`) })).unit.uid;
    await api(base, 'PATCH', `/api/units/${reviewed}`, { status: 'review', review_note: 'See [the verdict](#verdict)' });

    browser = await chromium.launch({ headless: true,
      ...(process.env.ARK_TEST_BROWSER ? { executablePath: process.env.ARK_TEST_BROWSER } : {}) });
    const layouts = [
      ['docked', { viewport: { width: 1400, height: 900 } }, {}],
      ['narrow', { viewport: { width: 1000, height: 800 } }, { 'ark.inspectorWidth': '320' }],
      ['phone', { viewport: { width: 390, height: 800 }, isMobile: true, hasTouch: true }, {}],
    ];
    const replySel = `[data-comment-id="${target}"]`;
    for (const [label, options, prefs] of layouts) {
      await api(base, 'POST', '/api/needs/seen', { unopened: [`c:${target}`] });
      const context = await browser.newContext(options);
      await context.addInitScript((p) => {
        localStorage.setItem('ark.prefsV2', '1');
        localStorage.setItem('ark.lang', 'zh');
        localStorage.setItem('ark.unifiedOnboarding.v1:local', JSON.stringify({ completedAt: Date.now(), tourPending: false }));
        localStorage.setItem('ark.uiMode.v1:local', 'full');
        localStorage.setItem('ark.messageBoard', JSON.stringify({ viewMode: 'lanes' }));
        for (const [k, v] of Object.entries(p)) localStorage.setItem(k, v);
      }, prefs);
      await context.route('**/slow-img/**', async (route) => {
        await new Promise((r) => setTimeout(r, IMAGE_DELAY_MS));
        await route.fulfill({ status: 200, contentType: 'image/png', body: png(800, 500) });
      });
      const page = await context.newPage();
      const errors = [];
      page.on('pageerror', (error) => errors.push(error.message));
      await page.goto(`${base}/?lang=zh#/`);
      const row = page.locator(`.needs-reply-row[data-reply-key="c:${target}"]`);
      await showReplyRow(page, row);
      await row.evaluate((el) => el.scrollIntoView());
      await row.locator('[data-reply-action="open"], button').filter({ hasText: '打开' }).first().click();
      await page.locator(`.drawer ${replySel}`).waitFor({ timeout: 10000 });
      let flashed = false;
      for (let i = 0; i < 10; i++) { flashed ||= (await measure(page, replySel))?.flash; await page.waitForTimeout(100); }
      // Past the late images (1.2 s) and the diagram: still on the reply.
      await page.waitForTimeout(IMAGE_DELAY_MS + 2000);
      const end = await measure(page, replySel);
      await page.screenshot({ path: path.join(shots, `notice-reply-${label}.png`) });
      assert.ok(flashed, `${label}: the reply flashed`);
      assert.ok(end.visible && end.off >= 0 && end.off <= NEAR_TOP_PX, `${label}: reply near the top ${JSON.stringify(end)}`);
      assert.equal(await page.locator(`.drawer ${replySel} .comment-body.folded`).count(), 0, `${label}: unfolded`);

      if (label === 'docked') {
        // Once the person scrolls, late layout shifts no longer pull the panel back.
        await api(base, 'POST', '/api/needs/seen', { unopened: [`c:${target}`] });
        await page.reload();
        await showReplyRow(page, row);
        await row.evaluate((el) => el.scrollIntoView());
        await row.locator('button').filter({ hasText: '打开' }).first().click();
        await page.locator(`.drawer ${replySel}`).waitFor({ timeout: 10000 });
        await page.waitForTimeout(150);
        const bodyBox = await page.locator('.drawer .drawer-body').first().boundingBox();
        await page.mouse.move(bodyBox.x + bodyBox.width / 2, bodyBox.y + bodyBox.height / 2);
        await page.mouse.wheel(0, -900);
        await page.waitForTimeout(300);
        const mine = await page.locator('.drawer .drawer-body').first().evaluate((el) => el.scrollTop);
        await page.waitForTimeout(IMAGE_DELAY_MS + 1500);
        const later = await page.locator('.drawer .drawer-body').first().evaluate((el) => el.scrollTop);
        assert.ok(Math.abs(later - mine) < 2, `kept the person's scroll: ${mine} -> ${later}`);

        // Open on the reply's card, on the project board and the personal board.
        // With Home as the message center (home-flags.js) the project board
        // keeps only the task columns.
        const boards = (await page.locator('.hc-panel').count()) ? ['#/myboard'] : ['#/execute/board', '#/myboard'];
        for (const hash of boards) {
          await api(base, 'POST', '/api/needs/seen', { unopened: [`c:${target}`] });
          await page.goto(`${base}/?lang=zh${hash}`);
          await page.reload();
          const card = page.locator(`.mb-card[data-key="c:${target}"]`);
          // Long lines fold behind "Show more" (show-more.js).
          await page.locator('.mb-project, .mb-col, .mb-lane').first().waitFor({ timeout: 30000 });
          if (!(await card.count())) for (const more of await page.locator('.show-more[aria-expanded="false"]').all()) await more.click();
          await card.waitFor({ timeout: 30000 });
          await card.locator('[data-mb-action="open"]').click();
          await page.locator(`.drawer ${replySel}`).waitFor({ timeout: 15000 });
          await page.waitForTimeout(IMAGE_DELAY_MS + 2000);
          const onBoard = await measure(page, replySel);
          await page.screenshot({ path: path.join(shots, `notice-board-${hash.slice(2).replace('/', '-')}.png`) });
          assert.ok(onBoard.visible && onBoard.off >= 0 && onBoard.off <= NEAR_TOP_PX, `${hash}: reply near the top ${JSON.stringify(onBoard)}`);
        }

        // "Review this" anchor to a heading below the late content.
        await page.goto(`${base}/?lang=zh#/research/review`);
        const anchor = page.locator(`.review-board .needs-row[data-unit-ref="${reviewed}"] .review-anchor[data-anchor="#verdict"]`);
        await anchor.waitFor({ timeout: 30000 });
        await anchor.click();
        const headSel = '.drawer [data-anchor="verdict"]';
        await page.locator(headSel).waitFor({ timeout: 10000 });
        await page.waitForTimeout(IMAGE_DELAY_MS + 2000);
        const head = await measure(page, headSel);
        await page.screenshot({ path: path.join(shots, 'notice-anchor-docked.png') });
        assert.ok(head.visible && head.off >= 0 && head.off <= NEAR_TOP_PX, `anchor near the top ${JSON.stringify(head)}`);
      }
      assert.deepEqual(errors, [], `${label}: page errors`);
      await context.close();
    }
  } finally {
    await browser?.close();
    server.kill();
    if (!process.env.ARK_TEST_SHOTS) {
      try { rmSync(dir, { recursive: true, force: true }); } catch { /* still in use */ }
    }
  }
});
