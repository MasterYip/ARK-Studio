// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Optional browser regression (Playwright) against a real ark-server:
//   ARK_TEST_SERVER=ark_studio/server/ark-server.exe node tests/browser/topic_multi_lines.test.cjs
//   (ARK_TEST_BROWSER=<path to Chrome/Edge>; ARK_TEST_SHOTS=<dir> keeps the screenshots)
// Several lines at once in the Topics view: Ctrl+click on a second line
// opens the combined view (the union of both lines with their sub-lines and
// the links between them), the rows light up, "已选 2 条研究线" shows with a
// clear button and the head lists the lines as removable chips.  The
// timeline graph gives each picked line its own lane; the URL keeps the
// selection across a reload and Back; Shift+click adds a range; a plain
// click goes back to one line.  On a touch screen a long press starts
// picking.
const assert = require('node:assert/strict');
const { spawn } = require('node:child_process');
const { mkdtempSync, mkdirSync, rmSync } = require('node:fs');
const net = require('node:net');
const os = require('node:os');
const path = require('node:path');
const test = require('node:test');
let chromium;
try { ({ chromium } = require('playwright')); } catch { /* Optional browser dependency. */ }

const SERVER = process.env.ARK_TEST_SERVER ? path.resolve(process.env.ARK_TEST_SERVER) : '';

function freePort() {
  return new Promise((resolve, reject) => {
    const probe = net.createServer();
    probe.once('error', reject);
    probe.listen(0, '127.0.0.1', () => { const { port } = probe.address(); probe.close(() => resolve(port)); });
  });
}

async function api(base, method, route, body) {
  const res = await fetch(base + route, {
    method, headers: body ? { 'Content-Type': 'application/json', Origin: base } : { Origin: base },
    body: body ? JSON.stringify(body) : undefined,
  });
  const data = await res.json();
  if (!res.ok) throw new Error(`${method} ${route}: ${res.status} ${JSON.stringify(data)}`);
  return data;
}

const until = async (fn, ms = 20000) => {
  const end = Date.now() + ms;
  for (;;) {
    const value = await fn();
    if (value) return value;
    if (Date.now() > end) throw new Error('timed out');
    await new Promise((r) => setTimeout(r, 100));
  }
};

test('topics view: ctrl+click two lines shows their combined graph', { skip: !chromium || !SERVER, timeout: 300000 }, async () => {
  const dir = mkdtempSync(path.join(os.tmpdir(), 'ark-multi-lines-'));
  const shots = process.env.ARK_TEST_SHOTS || dir;
  mkdirSync(shots, { recursive: true });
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
    await until(() => api(base, 'GET', '/api/health').then(() => true, () => false), 30000)
      .catch(() => { throw new Error(`server did not start\n${log}`); });
    await api(base, 'POST', '/api/projects', { name: 'Several lines' });
    const mk = async (data) => (await api(base, 'POST', '/api/units', data)).unit.uid;
    const day = (d) => `2026-11-${String(d).padStart(2, '0')}`;
    const hoi = await mk({ type: 'task', title: 'HOI goal', tags: ['branch:hoi'], start_at: day(1) });
    const pilot = await mk({ type: 'task', title: 'Pilot study', tags: ['branch:hoi/pilot'], start_at: day(3),
      links: [{ target: hoi, relation: 'part_of' }] });
    const robot = await mk({ type: 'task', title: 'Robot goal', tags: ['branch:robot'], start_at: day(2) });
    const arm = await mk({ type: 'task', title: 'Arm control', tags: ['branch:robot'], start_at: day(4),
      links: [{ target: robot, relation: 'part_of' }] });
    // Where the two lines merge: a decision on both, derived from each side.
    const merge = await mk({ type: 'decision', title: 'Shared grasp model', tags: ['branch:robot', 'branch:hoi/pilot'], start_at: day(6),
      links: [{ target: pilot, relation: 'derived_from' }, { target: arm, relation: 'derived_from' }] });
    const other = await mk({ type: 'idea', title: 'Unrelated idea', tags: ['branch:other'], start_at: day(5),
      links: [{ target: arm, relation: 'related_to' }] });

    browser = await chromium.launch({ headless: true,
      ...(process.env.ARK_TEST_BROWSER ? { executablePath: process.env.ARK_TEST_BROWSER } : {}) });
    const context = await browser.newContext({ viewport: { width: 1440, height: 900 } });
    await context.addInitScript(() => {
      localStorage.setItem('ark.prefsV2', '1');
      localStorage.setItem('ark.lang', 'zh');
      localStorage.setItem('ark.welcome.v1:local', '1');
      localStorage.setItem('ark.unifiedOnboarding.v1:local', JSON.stringify({ completedAt: Date.now(), tourPending: false }));
      localStorage.setItem('ark.uiMode.v1:local', 'full');
    });
    const page = await context.newPage();
    const errors = [];
    page.on('pageerror', (error) => errors.push(error.message));
    await page.goto(`${base}/?lang=zh#/research/topic/${encodeURIComponent('branch:hoi')}`);
    await page.locator('.guidance-invite .btn.ghost').click({ timeout: 4000 }).catch(() => {});
    const topicsTab = page.locator('[data-view-icon="topics"]');
    await topicsTab.waitFor({ timeout: 30000 });
    if ((await topicsTab.getAttribute('aria-pressed')) !== 'true') await topicsTab.click();
    const explorer = page.locator('.wb-view[data-view="topics"] [data-topic-explorer]');
    await explorer.locator(`[data-outline-row="${pilot}"]`).waitFor({ timeout: 30000 });
    const selected = () => explorer.locator('[data-line-row][aria-selected="true"]').evaluateAll((rows) => rows.map((row) => row.dataset.lineRow));
    const outline = () => explorer.locator('[data-outline-row]').evaluateAll((rows) => rows.map((row) => row.dataset.outlineRow));
    const hash = () => page.evaluate(() => decodeURIComponent(location.hash));
    const counts = () => page.locator('.topic-toolbar .count').innerText();
    const graphNodes = () => page.evaluate(() => {
      const g = window.__ARK__.graphs.find((item) => item.host?.isConnected && item.nodes);
      return g ? g.nodes.map((node) => node.uid).sort() : [];
    });
    const union = [hoi, pilot, robot, arm, merge].sort();

    // Ctrl+click a second line: the combined view of both. No header is
    // added above the list and its scroll position stays.
    const linesBody = explorer.locator('[data-sec="lines"] .ed-sec-body');
    await linesBody.evaluate((el) => { el.style.maxHeight = '60px'; el.scrollTop = 20; });
    const scrollBefore = await linesBody.evaluate((el) => el.scrollTop);
    await explorer.locator('[data-line-row="robot"]').click({ modifiers: ['Control'] });
    await until(async () => (await hash()).endsWith('branch:hoi branch:robot'), 10000);
    await until(async () => (await outline()).includes(arm), 10000);
    assert.deepEqual(await selected(), ['hoi', 'robot'], 'both rows are highlighted');
    assert.equal(await explorer.locator('[data-line-picked]').count(), 0, 'no selection header on desktop');
    assert.equal(await linesBody.evaluate((el) => el.scrollTop), scrollBefore, 'the list did not scroll');
    await linesBody.evaluate((el) => { el.style.maxHeight = ''; });
    assert.deepEqual(await page.locator('[data-line-chip]').evaluateAll((chips) => chips.map((chip) => chip.dataset.lineChip)),
      ['branch:hoi', 'branch:robot'], 'the head lists the lines as chips');
    await until(async () => (await graphNodes()).length === 5, 10000);
    assert.deepEqual(await graphNodes(), union, 'the union, the sub-line included, the other line left out');
    assert.ok(!(await outline()).includes(other));
    // part_of pilot→hoi, arm→robot and the merge's two derived_from links.
    assert.match(await counts(), /5 个节点 · 4 条连接/);
    await page.screenshot({ path: path.join(shots, 'multi-lines-force.png') });

    // Timeline graph: one lane per picked line (the sub-line under its line).
    await page.locator('.graph-sel').selectOption('timeline');
    await until(() => page.evaluate(() => {
      const g = window.__ARK__.graphs.find((item) => item.host?.isConnected && item.nodes);
      return g?.layout === 'timeline' && g._timeline?.lanes?.length;
    }), 10000);
    const lanes = await page.evaluate(() => window.__ARK__.graphs.find((item) => item.host?.isConnected && item.nodes)
      ._timeline.lanes.map((lane) => `${lane.key}:${lane.count}`));
    assert.deepEqual(lanes, ['line:hoi:1', 'line:hoi/pilot:1', 'line:robot:3'], 'the shared node sits in a picked line');
    await page.waitForTimeout(600);
    await page.screenshot({ path: path.join(shots, 'multi-lines-timeline.png') });

    // "只看本研究线": the lines without their sub-lines.
    await page.locator('.topic-line-exact input').check();
    await until(async () => !(await outline()).includes(pilot), 10000);
    assert.ok((await outline()).includes(merge), 'the merge is still on robot');
    await page.locator('.topic-line-exact input').uncheck();
    await until(async () => (await outline()).includes(pilot), 10000);

    // Reload: the selection and the layout come back from the URL and the shared layout memory.
    await page.reload();
    await explorer.locator(`[data-outline-row="${arm}"]`).waitFor({ timeout: 30000 });
    assert.deepEqual(await selected(), ['hoi', 'robot']);
    assert.equal(await page.locator('.graph-sel').inputValue(), 'timeline');

    // Shift+click adds the rows in between (hoi/pilot, other) up to "other".
    await explorer.locator('[data-line-row="other"]').click({ modifiers: ['Shift'] });
    await until(async () => (await selected()).length === 4, 10000);
    assert.deepEqual(await selected(), ['hoi', 'hoi/pilot', 'other', 'robot']);
    await until(async () => (await outline()).includes(other), 10000);
    assert.equal(await explorer.locator('[data-line-picked]').count(), 0);

    // Back: the two-line view again.
    await page.goBack();
    await until(async () => (await hash()).endsWith('branch:hoi branch:robot'), 10000);
    await until(async () => (await selected()).length === 2, 10000);

    // The head's × takes a line out; one left is that line's own view.
    await page.locator('[data-line-chip-remove="branch:hoi"]').click();
    await until(async () => (await hash()).endsWith('/branch:robot'), 10000);
    assert.equal(await explorer.locator('[data-line-picked]').count(), 0);
    assert.deepEqual(await selected(), ['robot']);

    // Ctrl+click again, then Ctrl+click it off: back to one line.
    await explorer.locator('[data-line-row="hoi"]').click({ modifiers: ['Control'] });
    await until(async () => (await selected()).length === 2, 10000);
    await explorer.locator('[data-line-row="hoi"]').click({ modifiers: ['Control'] });
    await until(async () => (await selected()).length === 1, 10000);

    // Ctrl+click two, then a plain click: one line, as before.
    await explorer.locator('[data-line-row="other"]').click({ modifiers: ['Control'] });
    await until(async () => (await selected()).length === 2, 10000);
    await explorer.locator('[data-line-row="hoi"]').click();
    await until(async () => (await hash()).endsWith('/branch:hoi'), 10000);
    assert.deepEqual(await selected(), ['hoi']);
    assert.equal(await explorer.locator('[data-line-row].picked').count(), 0, 'no picked edge left after a plain click');

    // Touch: a long press starts picking (the click after it is skipped),
    // then a tap adds a line; the bar's × ends it.
    await explorer.locator('[data-line-row="robot"]').evaluate(async (row) => {
      const at = row.getBoundingClientRect();
      const init = { bubbles: true, pointerType: 'touch', clientX: at.x + 20, clientY: at.y + 5 };
      row.dispatchEvent(new PointerEvent('pointerdown', init));
      await new Promise((r) => setTimeout(r, 650));
      row.dispatchEvent(new PointerEvent('pointerup', init));
      row.click();
    });
    await until(async () => (await selected()).length === 2, 10000);
    assert.deepEqual(await selected(), ['hoi', 'robot']);
    await explorer.locator('[data-line-row="other"]').click();
    await until(async () => (await selected()).length === 3, 10000);
    await until(async () => (await hash()).endsWith('branch:hoi branch:robot branch:other'), 10000);
    await explorer.locator('[data-line-picked-clear]').click();
    await until(async () => (await selected()).length === 1, 10000);
    await explorer.locator('[data-line-row="robot"]').click();
    await until(async () => (await hash()).endsWith('/branch:robot'), 10000);
    assert.equal(await explorer.locator('[data-line-picked]').count(), 0, 'a tap after clearing opens one line');
    assert.deepEqual(errors, []);
    await context.close();
  } finally {
    await browser?.close();
    server.kill();
    await new Promise((r) => setTimeout(r, 300));
    if (!process.env.ARK_TEST_SHOTS) rmSync(dir, { recursive: true, force: true });
  }
});
