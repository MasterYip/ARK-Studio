// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Optional browser regression (Playwright) against a real, already running
// ark-server with sign-in (T-0571: the project permission matrix). Unlike
// the other tests/browser/*.test.cjs files (which spawn their own
// ark-server with ARK_TEST_SERVER), this one targets a server someone else
// is already running, named by ARK_E2E_URL:
//
//   NODE_PATH=/home/user/node_modules ARK_E2E_URL=http://127.0.0.1:8080 \
//     ARK_E2E_ADMIN_USER=owner ARK_E2E_ADMIN_PASSWORD=... \
//     node --test tests/browser/permission_matrix_e2e.test.cjs
//   (ARK_E2E_SCREENSHOT_DIR=<dir> keeps screenshots; otherwise a temp dir)
//
// The server must have been started with sign-in (--auth-user) so project
// grants and project_capabilities apply; ARK_E2E_ADMIN_USER must be an
// organization owner or admin. Skipped entirely without ARK_E2E_URL, the
// admin credentials, or Playwright installed.
//
// Contract under test (ark_studio/server/internal/org/capabilities.go,
// server/capabilities.go): project_capabilities (edit_graph, edit_files,
// run_agents, use_gpu, manage_project, manage_members) is the single source
// of truth, overriding the project_permission rank in either direction;
// archive/unarchive/delete/the interactive shell stay admin-only (project
// admin, not manage_project); an org viewer's capabilities are all false.
//
// Each persona below is checked through a stable, low-flakiness surface:
//   - Settings nav tab presence: Members (manage_members), Lines & Trash
//     (edit_graph), Project info (manage_project / project admin).
//   - The Archive panel (project admin only, not manage_project).
//   - The Lines prefix field's disabled state (manage_project).
//   - The Trash "Empty bin" button (edit_graph + edit_files).
//   - The Editor's Edit button on the project's README.md (edit_files).
// Every persona is also watched for uncaught JS errors and unexpected 403s
// (a sign the client showed a control the server would have refused).
const assert = require('node:assert/strict');
const { mkdtempSync } = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const test = require('node:test');
let chromium;
try { ({ chromium } = require('playwright')); } catch { /* Optional browser dependency. */ }

const BASE = process.env.ARK_E2E_URL ? process.env.ARK_E2E_URL.replace(/\/$/, '') : '';
const ADMIN_USER = process.env.ARK_E2E_ADMIN_USER || '';
const ADMIN_PASSWORD = process.env.ARK_E2E_ADMIN_PASSWORD || '';
const CAN_RUN = Boolean(chromium && BASE && ADMIN_USER && ADMIN_PASSWORD);
const SHOTS = process.env.ARK_E2E_SCREENSHOT_DIR
  || (CAN_RUN ? mkdtempSync(path.join(os.tmpdir(), 'ark-e2e-perm-')) : '');

async function call(context, method, route, body) {
  const res = await context.request.fetch(BASE + route, {
    method, headers: { Origin: BASE, ...(body ? { 'Content-Type': 'application/json' } : {}) },
    data: body ? JSON.stringify(body) : undefined,
  });
  const data = await res.json().catch(() => ({}));
  if (!res.ok()) throw new Error(`${method} ${route}: ${res.status()} ${JSON.stringify(data)}`);
  return data;
}

async function signIn(page, user, password) {
  await page.locator('.login-form:not(.login-signup) input[name="username"]').fill(user);
  await page.locator('.login-form:not(.login-signup) input[name="password"]').fill(password);
  await page.locator('.login-form:not(.login-signup) .login-submit').click();
  await page.waitForURL((url) => !url.pathname.endsWith('/login'), { timeout: 30000 });
}

// A persona's expected, capability-driven UI surface.
const PERSONAS = [
  {
    id: 'owner', label: 'org owner', orgRole: null, grant: null, // the admin account itself
    expect: { members: true, lines: true, trash: true, archive: true, linesEditable: true, trashEmpty: true, fileEditable: true },
  },
  {
    id: 'viewer', label: 'org viewer', orgRole: 'viewer', grant: null,
    expect: { members: false, lines: false, trash: false, archive: false, linesEditable: false, trashEmpty: false, fileEditable: false },
  },
  {
    id: 'read', label: 'read member, default capabilities', orgRole: 'member', grant: { permission: 'read' },
    expect: { members: false, lines: false, trash: false, archive: false, linesEditable: false, trashEmpty: false, fileEditable: false },
  },
  {
    id: 'read_edit_graph', label: 'read member, edit_graph delegated upward', orgRole: 'member',
    grant: { permission: 'read', capabilities: { edit_graph: true } },
    expect: { members: false, lines: true, trash: true, archive: false, linesEditable: false, trashEmpty: false, fileEditable: false },
  },
  {
    id: 'write_no_files', label: 'write member, edit_files withdrawn', orgRole: 'member',
    grant: { permission: 'write', capabilities: { edit_files: false } },
    expect: { members: false, lines: true, trash: true, archive: false, linesEditable: false, trashEmpty: false, fileEditable: false },
  },
  {
    id: 'write_manage_project', label: 'write member, manage_project delegated', orgRole: 'member',
    grant: { permission: 'write', capabilities: { manage_project: true } },
    expect: { members: false, lines: true, trash: true, archive: false, linesEditable: true, trashEmpty: true, fileEditable: true },
  },
  {
    id: 'project_admin', label: 'project-level admin grant (org role stays member)', orgRole: 'member',
    grant: { permission: 'admin' },
    expect: { members: true, lines: true, trash: true, archive: true, linesEditable: true, trashEmpty: true, fileEditable: true },
  },
];

test('project permission matrix: capability-gated Settings UI per persona',
  { skip: !CAN_RUN, timeout: 300000 }, async (t) => {
    let browser;
    const adminCtx_ = { current: null };
    try {
      browser = await chromium.launch({ headless: true,
        ...(process.env.ARK_TEST_BROWSER ? { executablePath: process.env.ARK_TEST_BROWSER } : {}) });
      const newContext = async (tabProject, username) => {
        const context = await browser.newContext({ viewport: { width: 1280, height: 860 } });
        await context.addInitScript(([pid, user]) => {
          localStorage.setItem('ark.prefsV2', '1');
          // Lines/Trash/Data/Schedules only show in Full mode; Simple mode
          // (the default for a brand new user) hides them regardless of
          // capability, which is a UI-density choice, not a permission gate.
          localStorage.setItem(`ark.uiMode.v1:${encodeURIComponent(user || 'local')}`, 'full');
          if (pid) sessionStorage.setItem('ark.tabProject', pid);
        }, [tabProject, username]);
        return context;
      };

      // The admin signs in once and makes one project for every persona.
      const adminCtx = await newContext(null, ADMIN_USER);
      adminCtx_.current = adminCtx;
      const adminPage = await adminCtx.newPage();
      await adminPage.goto(`${BASE}/login`);
      await signIn(adminPage, ADMIN_USER, ADMIN_PASSWORD);
      await adminPage.close();

      const project = (await call(adminCtx, 'POST', '/api/projects', { name: 'Permission matrix e2e' })).summary;

      for (const persona of PERSONAS) {
        await t.test(`${persona.id}: ${persona.label}`, async () => {
          let username = ADMIN_USER;
          let password = ADMIN_PASSWORD;
          if (persona.orgRole) {
            username = `e2e_${persona.id}`;
            password = `pw-${persona.id}-12345`;
            try {
              await call(adminCtx, 'POST', '/api/org/users', { username, password, role: persona.orgRole });
            } catch (err) {
              if (!/USER_EXISTS/.test(String(err.message))) throw err;
            }
          }
          if (persona.grant) {
            await call(adminCtx, 'POST', `/api/org/projects/${project.id}/grants`, { username, ...persona.grant });
          }

          const ctx = await newContext(project.id, username);
          const page = await ctx.newPage();
          const jsErrors = [];
          const forbidden = [];
          page.on('pageerror', (error) => jsErrors.push(error.message));
          page.on('response', (res) => {
            // Settings prefetches a few org-admin-only panels (storage quota,
            // the health check, server-wide assistant settings) regardless
            // of project role; those are gated on org admin, not on this
            // project's capabilities, so a 403 there is expected and
            // unrelated to T-0571. Flag 403s only on the capability-gated
            // project surface this test actually exercises.
            if (res.status() === 403
              && /\/api\/(project\/|org\/projects\/|trash|workspace)/.test(res.url())) forbidden.push(res.url());
          });

          await page.goto(`${BASE}/login`);
          if (await page.locator('.login-form:not(.login-signup)').count()) {
            await signIn(page, username, password);
          }
          await page.goto(`${BASE}/?settings=common#/settings`);
          await page.locator('[data-settings-search]').waitFor({ timeout: 30000 });

          const tabVisible = (id) => page.locator(`[data-settings-tab="${id}"]`).count().then((n) => n > 0);
          assert.equal(await tabVisible('members'), persona.expect.members, `${persona.id}: Members tab`);
          assert.equal(await tabVisible('lines'), persona.expect.lines, `${persona.id}: Lines tab`);
          assert.equal(await tabVisible('trash'), persona.expect.trash, `${persona.id}: Trash tab`);

          // Archive panel: project admin only (not manage_project).
          if (await tabVisible('projectInfo')) {
            await page.locator('[data-settings-tab="projectInfo"]').click();
          }
          assert.equal(await page.locator('.archive-project-panel').count() > 0, persona.expect.archive,
            `${persona.id}: Archive panel`);
          await page.screenshot({ path: path.join(SHOTS, `permission-matrix-${persona.id}-settings.png`), fullPage: false });

          // Lines prefix: manage_project (only reachable when edit_graph shows the tab at all).
          if (persona.expect.lines) {
            await page.locator('[data-settings-tab="lines"]').click();
            const prefixInput = page.locator('[data-lines-panel] input[aria-label]').first();
            await prefixInput.waitFor({ timeout: 15000 });
            assert.equal(await prefixInput.isDisabled(), !persona.expect.linesEditable,
              `${persona.id}: Lines prefix editable`);
          }

          // Trash "Empty bin": edit_graph + edit_files.
          if (persona.expect.trash) {
            await page.locator('[data-settings-tab="trash"]').click();
            await page.locator('[data-trash-panel]').waitFor({ timeout: 15000 });
            assert.equal(await page.locator('[data-trash-empty]').count() > 0, persona.expect.trashEmpty,
              `${persona.id}: Trash empty button`);
          }

          // README.md in the Editor: edit_files (a brand new project always has one).
          await page.goto(`${BASE}/#/editor/${encodeURIComponent('ws:README.md')}`);
          await page.locator('.ed-view, .ed-empty').first().waitFor({ timeout: 20000 });
          await page.waitForTimeout(500);
          assert.equal(await page.locator('[data-edit-toggle]').count() > 0, persona.expect.fileEditable,
            `${persona.id}: README.md Edit button`);

          await page.screenshot({ path: path.join(SHOTS, `permission-matrix-${persona.id}.png`), fullPage: true });
          assert.deepEqual(jsErrors, [], `${persona.id}: no uncaught JS errors`);
          assert.deepEqual(forbidden, [], `${persona.id}: no unexpected 403s`);
          await ctx.close();
        });
      }
    } finally {
      if (adminCtx_.current) await adminCtx_.current.close();
      if (browser) await browser.close();
    }
  });
