// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Optional browser regression (Playwright) against a real ark-server:
//   ARK_TEST_SERVER=ark_studio/server/ark-server.exe node --test tests/browser/import_ark_project.test.cjs
//   (ARK_TEST_BROWSER=<path to Chrome/Edge> to pick a browser, ARK_TEST_SHOTS=<dir> for the screenshots)
// Ideas › Import from another ARK project: the Import button opens the
// source pane, the source picker offers InfoHub and the other project, the
// filter tab holds ARK's filters for that project (a type chip narrows the
// source graph); a click on a source node shows its details and imports
// nothing, the card's "Import this node" copies it into this project with
// the provenance line; the source is unchanged.  English and Chinese.
const assert = require('node:assert/strict');
const { spawn } = require('node:child_process');
const { mkdtempSync, rmSync } = require('node:fs');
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

// Poll in Node: the app's CSP refuses page.waitForFunction's eval.
async function until(fn, what, ms = 20000) {
  const end = Date.now() + ms;
  for (;;) {
    if (await fn()) return;
    if (Date.now() > end) throw new Error(`timed out waiting for ${what}`);
    await new Promise((r) => setTimeout(r, 150));
  }
}

// The count in a pane head: "5 nodes" / "5 个节点".
const countOf = (text) => Number((/\d+/.exec(text || '') || [-1])[0]);

// Screen position of a node of the graph inside `selector` (the app's own
// GraphView instances, as locate_in_map.test does).
const nodeAt = (page, selector, uid) => page.evaluate(async ({ selector, uid }) => {
  const url = performance.getEntriesByType('resource').map((e) => e.name).find((n) => /\/js\/graph\.js(\?|$)/.test(n)) || '/js/graph.js';
  const { liveGraphs } = await import(url);
  const host = document.querySelector(selector);
  const graph = liveGraphs().find((g) => g.host?.isConnected && host?.contains(g.host));
  const node = graph?.nodes.find((n) => n.uid === uid);
  if (!node || !Number.isFinite(node.x)) return null;
  const s = graph._screen(node), rect = graph.canvas.getBoundingClientRect();
  return s.x > 10 && s.y > 70 && s.x < graph.width - 10 && s.y < graph.height - 10 ? { x: rect.left + s.x, y: rect.top + s.y } : null;
}, { selector, uid });

async function api(base, method, route, body, project) {
  const headers = { Origin: base };
  if (body) headers['Content-Type'] = 'application/json';
  if (project) headers['X-ARK-Project'] = project;
  const res = await fetch(base + route, { method, headers, body: body ? JSON.stringify(body) : undefined });
  const data = await res.json();
  if (!res.ok) throw new Error(`${method} ${route}: ${res.status} ${JSON.stringify(data)}`);
  return data;
}

test('ideas: import from another ARK project', { skip: !chromium || !SERVER, timeout: 300000 }, async () => {
  const dir = mkdtempSync(path.join(os.tmpdir(), 'ark-import-'));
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
    // Source project: two ideas (one under the other), a task.
    const srcId = (await api(base, 'POST', '/api/projects', { name: 'Tokenizer notes' })).summary.id;
    const mk = async (type, title, body = '') => (await api(base, 'POST', '/api/units', { type, title, body }, srcId)).unit.uid;
    const a = await mk('idea', 'Try a unigram tokenizer', 'Compare with BPE.');
    const b = await mk('idea', 'Vocabulary of 32k', `Part of [[${a}]].`);
    await mk('task', 'Run the BPE baseline');
    await api(base, 'POST', '/api/links', { source: b, target: a, relation: 'part_of' }, srcId);
    // A local server has one open project: read the source through the
    // import route once another project is open.
    const srcBefore = JSON.stringify((await api(base, 'GET', '/api/units?limit=50', null, srcId)).items
      .map((u) => [u.uid, u.title, u.updated_at]).sort());

    browser = await chromium.launch({ headless: true,
      ...(process.env.ARK_TEST_BROWSER ? { executablePath: process.env.ARK_TEST_BROWSER } : {}) });
    for (const lang of ['en', 'zh']) {
      // Target project: created last, so it is the open one.
      const targetId = (await api(base, 'POST', '/api/projects', { name: `Lab ${lang}` })).summary.id;
      const context = await browser.newContext({ viewport: { width: 1440, height: 900 } });
      await context.addInitScript((lang) => {
        localStorage.setItem('ark.prefsV2', '1');
        localStorage.setItem('ark.lang', lang);
        localStorage.setItem('ark.welcome.v1:local', '1');
      }, lang);
      const page = await context.newPage();
      const errors = [];
      page.on('pageerror', (error) => errors.push(error.message));
      await page.goto(`${base}/?lang=${lang}#/research/idea`);
      const button = page.locator('[data-ideas-import]');
      await button.waitFor({ timeout: 30000 });
      assert.equal((await button.textContent()).trim(), lang === 'zh' ? '导入' : 'Import');
      await button.click();
      let select = page.locator('.ideas-split select.import-source').first();
      await select.waitFor({ timeout: 15000 });
      await select.focus(); // refreshes the list if the projects arrived after the pane
      const offered = await select.locator('option').allTextContents();
      assert.ok(offered.includes('Tokenizer notes'));
      assert.equal(offered[0], 'InfoHub', `${lang}: InfoHub is a source (with advanced features off)`);
      // The second round also offers the first round's project: pick the source.
      if (await select.inputValue() !== srcId) {
        await select.selectOption(srcId);
        await until(async () => (await page.locator(`.import-ark-pane[data-import-source="${srcId}"]`).count()) === 1, 'the chosen source');
        select = page.locator('.import-ark-pane select.import-source');
      }
      assert.equal(await select.inputValue(), srcId);
      const pill = page.locator('.import-ark-pane .split-pane-count');
      await until(async () => countOf(await pill.textContent()) > 0, 'the source graph');
      const countAll = countOf(await pill.textContent());
      assert.equal(countAll, 4, `${lang}: three units and the Start here note`);
      // The second filter tab is the source with ARK's filters (open the
      // Filters view of the side bar first).
      const filtersIcon = page.locator('[data-view-icon="filters"]').first();
      if (await filtersIcon.count()) await filtersIcon.click();
      const tabs = page.locator('.rail .rail-tab');
      if (await tabs.count()) {
        assert.equal((await tabs.nth(1).textContent()).trim(), 'Tokenizer notes');
        const ideaChip = page.locator('.rail .type-chip', { hasText: lang === 'zh' ? '想法' : 'Idea' }).first();
        // The Filters view may be folded away in the side bar; when shown,
        // an ARK type chip narrows the source graph.
        if (await ideaChip.count() && await ideaChip.isVisible()) {
          await page.screenshot({ path: path.join(shots, `import-filters-${lang}.png`) });
          await ideaChip.click();
          await until(async () => countOf(await pill.textContent()) >= 0 && countOf(await pill.textContent()) !== 4, 'the filtered graph');
          await ideaChip.click();
          await until(async () => countOf(await pill.textContent()) === 4, 'the whole source graph again');
        }
      }
      await page.screenshot({ path: path.join(shots, `import-pane-${lang}.png`) });
      const shownBefore = countOf(await page.locator('.import-ark-pane .split-pane-count').textContent());
      // A click on a source node shows its details; nothing is imported.
      const imported = async () => (await api(base, 'GET', '/api/units?limit=50', null, targetId)).items.filter((u) => u.origin === 'ark-import').length;
      const at = await until(async () => nodeAt(page, '.import-ark-pane', a), 'the source node on screen').then(() => nodeAt(page, '.import-ark-pane', a));
      await page.mouse.click(at.x, at.y);
      const card = page.locator('.import-source-card');
      await card.locator('[data-import-one]').waitFor({ timeout: 10000 });
      assert.match(await card.textContent(), /Try a unigram tokenizer/);
      assert.match(await card.textContent(), /Compare with BPE/);
      await page.waitForTimeout(600);
      assert.equal(await imported(), 0, `${lang}: a click imports nothing`);
      assert.equal(await page.locator('.import-ark-pane [data-import-filtered], .import-ark-pane .import-children').count(), 0, `${lang}: no bulk import controls`);
      await page.screenshot({ path: path.join(shots, `import-card-${lang}.png`) });
      // The card closes when it loses focus; a click inside keeps it.
      const reopen = async () => {
        const p = await nodeAt(page, '.import-ark-pane', a);
        await page.mouse.click(p.x, p.y);
        await card.locator('[data-import-one]').waitFor({ timeout: 10000 });
      };
      const closed = async (what) => {
        await until(async () => (await page.locator('.import-source-card').count()) === 0, `${lang}: ${what} closes the card`);
      };
      await card.locator('.drawer-body').click();
      assert.equal(await card.count(), 1, `${lang}: a click inside keeps the card`);
      await page.keyboard.press('Escape');
      await closed('Esc');
      await reopen();
      const box = await page.locator('.import-ark-pane .graph-host').boundingBox();
      await page.mouse.click(box.x + 12, box.y + box.height - 40); // the graph background
      await closed('a click on the graph background');
      await reopen();
      await page.locator('.ark-pane .split-pane-head').click();
      await closed('a click in the other pane');
      await reopen();
      await page.locator('.import-ark-pane .graph-tools').click({ position: { x: 3, y: 3 } });
      await closed('a click on the toolbar');
      await reopen();
      await page.evaluate(() => window.dispatchEvent(new Event('blur')));
      await closed('the window losing focus');
      await reopen();
      const from = await nodeAt(page, '.import-ark-pane', a);
      await page.mouse.move(from.x, from.y);
      await page.mouse.down();
      await page.mouse.move(from.x + 20, from.y + 20, { steps: 4 });
      await closed('a drag');
      await page.mouse.up();
      await page.waitForTimeout(400);
      assert.equal(await imported(), 0, `${lang}: a drag inside the source pane imports nothing`);
      await until(async () => nodeAt(page, '.import-ark-pane', a), 'the source node after the drag');
      await reopen();
      // The card's Import button copies the node.
      await card.locator('[data-import-one]').click();
      await until(async () => (await imported()) === 1, 'the import from the card');
      assert.equal(await page.locator('.import-source-card').count(), 0, `${lang}: the card closes`);
      // Each pane shows its own project: the left still the source (as
      // before, the copies greyed), the right this project, named in its title.
      await until(async () => !(await page.locator('.import-ark-imported').first().isHidden()), 'the imported marker');
      assert.equal(countOf(await page.locator('.import-ark-pane .split-pane-count').textContent()), shownBefore, `${lang}: source pane`);
      const rightTitle = (await page.locator('.ark-pane .ideas-pane-title').textContent()).trim();
      assert.equal(rightTitle, lang === 'zh' ? `本项目：Lab ${lang}` : `This project: Lab ${lang}`);
      const targetIdeas = (await api(base, 'GET', '/api/graph?types=idea&limit=700', null, targetId)).nodes.length;
      await until(async () => countOf(await page.locator('.ark-pane .split-pane-count').textContent()) === targetIdeas,
        'the target pane count');
      // The copies are here, with their provenance.
      let items = [];
      for (let i = 0; i < 50; i += 1) {
        items = (await api(base, 'GET', '/api/units?limit=50', null, targetId)).items.filter((u) => u.origin === 'ark-import');
        if (items.length) break;
        await new Promise((r) => setTimeout(r, 200));
      }
      assert.ok(items.length >= 1, `${lang}: imported units`);
      const one = await api(base, 'GET', `/api/units/${items[0].uid}`, null, targetId);
      assert.match(one.unit.body, new RegExp(`(Imported from|导入自) Tokenizer notes \\[\\[${srcId}/`));
      await page.screenshot({ path: path.join(shots, `import-done-${lang}.png`) });
      assert.deepEqual(errors, [], `${lang}: page errors`);
      await context.close();
    }
    const srcAfter = JSON.stringify((await api(base, 'GET', `/api/import-ark/graph?project=${srcId}`)).nodes
      .map((u) => [u.uid, u.title, u.updated_at]).sort());
    assert.equal(srcAfter, srcBefore, 'source unchanged');
  } finally {
    await browser?.close();
    server.kill();
    if (!process.env.ARK_TEST_SHOTS) rmSync(dir, { recursive: true, force: true });
  }
});
