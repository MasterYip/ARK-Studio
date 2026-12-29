// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Browser regression (Playwright) against a real ark-server:
//   ARK_TEST_SERVER=/path/to/ark-server node --test tests/browser/prompt_picker.test.cjs
// Verifies the / prompt candidate menu in both the Sessions sidebar (.ssb-input)
// and the main Sessions page (.sw-composer-input).
const assert = require('node:assert/strict');
const { execFileSync, spawn } = require('node:child_process');
const { mkdtempSync, rmSync, existsSync } = require('node:fs');
const net = require('node:net');
const os = require('node:os');
const path = require('node:path');
const test = require('node:test');

let chromium;
try { ({ chromium } = require('playwright')); } catch { /* Optional browser dependency. */ }

const SERVER = process.env.ARK_TEST_SERVER ? path.resolve(process.env.ARK_TEST_SERVER) : '';
const FAKE = path.join(__dirname, 'fixtures', 'fake-claude-stream.cjs');

function freePort() {
  return new Promise((resolve, reject) => {
    const probe = net.createServer();
    probe.once('error', reject);
    probe.listen(0, '127.0.0.1', () => { const { port } = probe.address(); probe.close(() => resolve(port)); });
  });
}

async function api(base, method, route, body) {
  const res = await fetch(base + route, {
    method,
    headers: body ? { 'Content-Type': 'application/json', Origin: base } : { Origin: base },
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
    await new Promise((r) => setTimeout(r, 200));
  }
};

async function startServer(dir) {
  const port = await freePort();
  const base = `http://127.0.0.1:${port}`;
  const server = spawn(SERVER, ['serve', '--root', path.join(dir, 'projects'), '--host', '127.0.0.1', '--port', String(port),
    '--no-demo', '--sessions-root', path.join(dir, 'sessions'), '--web-root', path.resolve(__dirname, '../../ark_studio/web')],
  { stdio: ['ignore', 'pipe', 'pipe'], env: { ...process.env, ARK_PRIVATE_DIR: path.join(dir, 'private'), ARK_SESSION_RELAY: '0', ARK_TASK_CUSTOM_COMMAND: `"${process.execPath}" "${FAKE}"`, ARK_TASK_CUSTOM_FOLLOWUP: '0' } });
  let log = '';
  server.stdout.on('data', (chunk) => { log += chunk; });
  server.stderr.on('data', (chunk) => { log += chunk; });
  await until(() => api(base, 'GET', '/api/health').then(() => true, () => false), 30000).catch(() => {
    throw new Error(`server did not start\n${log}`);
  });
  return { base, server };
}

async function stopServer(base, server, ids, sessionsRoot = '') {
  for (const id of ids) await api(base, 'POST', `/api/agent-sessions/${id}/stop`, {}).catch(() => {});
  await new Promise((r) => setTimeout(r, 600));
  server.kill();
  await new Promise((r) => (server.exitCode !== null ? r() : server.once('exit', r)));
  if (process.platform !== 'win32' && sessionsRoot && existsSync(sessionsRoot)) {
    try { execFileSync(SERVER, ['session-relay', 'stop-all', sessionsRoot], { stdio: 'ignore', timeout: 25000 }); } catch { /* best effort */ }
  }
}

test('prompt picker: / opens candidate menu in sidebar and main session composers', { skip: !chromium || !SERVER, timeout: 180000 }, async () => {
  const dir = mkdtempSync(path.join(os.tmpdir(), 'ark-pp-'));
  const shots = process.env.ARK_TEST_SHOTS || dir;
  const { base, server } = await startServer(dir);
  const ids = [];
  let browser;
  try {
    await api(base, 'POST', '/api/projects', { name: 'PromptPickerTest' });
    await api(base, 'POST', '/api/prompts', {
      action: 'save', scope: 'personal',
      prompt: { title: 'Daily standup 汇总', description: '总结昨日提交与待办', body: '请总结 {project} 今日进展与风险。' },
    });
    await api(base, 'POST', '/api/prompts', {
      action: 'save', scope: 'project',
      prompt: { title: 'Release QA checklist', description: '发版前自查', body: '请执行 {unit} 发版前检查。' },
    });
    const session = (await api(base, 'POST', '/api/agent-sessions', { platform: 'custom', title: 'Picker check', prompt: 'go' })).session;
    ids.push(session.id);
    await until(async () => (await api(base, 'GET', `/api/agent-sessions/${session.id}/transcript`)).items.length > 0);

    browser = await chromium.launch({ headless: true, ...(process.env.ARK_TEST_BROWSER ? { executablePath: process.env.ARK_TEST_BROWSER } : {}) });
    const context = await browser.newContext({ viewport: { width: 1440, height: 900 } });
    await context.addInitScript(() => {
      if (!/^https?:$/.test(location.protocol)) return;
      localStorage.setItem('ark.prefsV2', '1');
      localStorage.setItem('ark.lang', 'zh');
      localStorage.setItem('ark.welcome.v1:local', '1');
      localStorage.setItem('ark.unifiedOnboarding.v1:local', JSON.stringify({ completedAt: Date.now(), tourPending: false }));
      localStorage.setItem('ark.uiMode.v1:local', 'full');
    });
    const page = await context.newPage();
    const errors = [];
    page.on('pageerror', (e) => errors.push(e.message));

    // 1. Sidebar composer (.ssb-input) on an active session
    await page.goto(`${base}/?lang=zh#/map`, { waitUntil: 'domcontentloaded' });
    await page.locator('.guidance-invite .btn.ghost').click({ timeout: 4000 }).catch(() => {});
    const sessionsTab = page.locator('[data-view-icon="sessions"]');
    await sessionsTab.waitFor({ state: 'visible', timeout: 30000 });
    if ((await sessionsTab.getAttribute('aria-pressed')) !== 'true') await sessionsTab.click();
    const sidebar = page.locator('[data-session-sidebar]');
    await sidebar.waitFor({ state: 'visible', timeout: 15000 });
    await sidebar.locator('.ssb-switch').selectOption(session.id);
    const ssbInput = sidebar.locator('.ssb-input:not([data-ext-input])');
    await ssbInput.waitFor({ state: 'visible', timeout: 15000 });
    await ssbInput.click();
    await ssbInput.fill('/');
    const pop = page.locator('.prompt-pop');
    await pop.waitFor({ state: 'visible', timeout: 5000 });
    const allText = await pop.innerText();
    assert.match(allText, /Daily standup 汇总|Release QA checklist|启动|配置/);
    assert.equal(await pop.locator('.prompt-item[data-prompt-scope="personal"]').count(), 1, 'personal prompt must not leak or duplicate');
    await page.screenshot({ path: path.join(shots, 't1163-sidebar-prompt-picker.png') });

    // Filter by Chinese/English keyword & Escape closes without losing text
    await ssbInput.fill('/发版');
    await page.waitForSelector('.prompt-pop .prompt-item[data-prompt-scope="project"]', { timeout: 5000 });
    await page.keyboard.press('Escape');
    await pop.waitFor({ state: 'hidden', timeout: 3000 });
    assert.equal(await ssbInput.inputValue(), '/发版');
    assert.equal(await ssbInput.isVisible(), true);

    // Paths do not trigger popup
    await ssbInput.fill('/data/example-user');
    await page.waitForTimeout(200);
    assert.equal(await pop.isVisible(), false);

    // Filter & Enter inserts custom prompt replacing /query cleanly
    await ssbInput.fill('/daily');
    await page.waitForSelector('.prompt-pop .prompt-item[data-prompt-scope="personal"]', { timeout: 5000 });
    await page.keyboard.press('Enter');
    await pop.waitFor({ state: 'hidden', timeout: 3000 });
    const insertedSidebar = await ssbInput.inputValue();
    assert.match(insertedSidebar, /PromptPickerTest/);
    assert.match(insertedSidebar, /今日进展与风险/);
    await ssbInput.fill('');

    // 2. Main Sessions page composer (.sw-composer-input)
    await page.goto(`${base}/?lang=zh&session=${session.id}#/execute/sessions`, { waitUntil: 'domcontentloaded' });
    await page.locator(`[data-session-row="${session.id}"]`).click({ timeout: 10000 }).catch(() => {});
    const swInput = page.locator('.sw-composer-input');
    await swInput.waitFor({ state: 'visible', timeout: 15000 });
    await swInput.click();
    await swInput.fill('前缀 /team 后缀');
    // Put caret right after /team (index 8)
    await swInput.evaluate((el) => { el.setSelectionRange(8, 8); el.dispatchEvent(new Event('input', { bubbles: true })); });
    await pop.waitFor({ state: 'visible', timeout: 5000 });
    await page.waitForSelector('.prompt-pop .prompt-item[data-prompt-id="team"]', { timeout: 5000 });
    await page.screenshot({ path: path.join(shots, 't1163-main-prompt-picker.png') });
    await page.keyboard.press('Tab');
    await pop.waitFor({ state: 'hidden', timeout: 3000 });
    const insertedMain = await swInput.inputValue();
    assert.ok(insertedMain.startsWith('前缀 '), `expected prefix preserved, got: ${insertedMain.slice(0, 60)}`);
    assert.ok(insertedMain.endsWith(' 后缀'), `expected suffix preserved, got: ${insertedMain.slice(-40)}`);
    assert.ok(!insertedMain.includes('/team'), 'slash token should be replaced');
    const mainProjectName = await swInput.evaluate((el) => el.closest('[data-prompt-project]')?.dataset?.promptProjectName || '');
    assert.equal(mainProjectName, 'PromptPickerTest', 'main composer should expose project name for {project}');
    assert.equal(errors.length, 0, `unexpected pageerror: ${errors.join('; ')}`);
  } finally {
    await browser?.close();
    await stopServer(base, server, ids, path.join(dir, 'sessions'));
    rmSync(dir, { recursive: true, force: true });
  }
});
