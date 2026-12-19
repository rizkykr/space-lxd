import assert from 'node:assert/strict';
import { join, resolve } from 'node:path';
import { chromium } from 'playwright';
import { formatByteRate, instanceRates } from '../src/utils/instanceTelemetry.js';

const browser = await chromium.launch({ chromiumSandbox: true });
const errors = [];
const base = 'http://console.test';
const entry = resolve(process.argv[2] ?? 'dist');
let launchPayload;
const dashboardSockets = new Map();
const masterName = 'nusatirtateknologi.cloud';
const sample = [{
  id: 'local-master', name: masterName, status: 'online', is_master: true, ip: '10.0.0.12', cpu_usage_pct: 32,
  ram_used_mb: 8192, ram_total_mb: 32768, storage_used_gb: 188, storage_total_gb: 512,
  instances: [{ name: 'web-prod', status: 'Running', type: 'container', ipv4: '10.0.2.8', ram_used_mb: 128, ram_limit_mb: 1024, telemetry: { sampled_at_ms: 1000, pid: 42, cpu_usage_ns: 0, rx_bytes: 0, tx_bytes: 0 } }, { name: 'db-stage', status: 'Stopped', type: 'virtual-machine', ipv4: '10.0.2.9' }]
}, { id: 'worker-1', name: 'Boreal', status: 'online', ip: '10.0.0.13', instances: [] }];

async function makePage(viewport, { auth = true, setup = false, theme = 'light', firstSnapshot = sample } = {}) {
  const page = await browser.newPage({ viewport });
  const sshKeys = [];
  page.setDefaultTimeout(8000);
  page.on('pageerror', error => errors.push(error.message));
  await page.addInitScript(({ auth, theme }) => {
    localStorage.setItem('lxd_theme', theme);
    localStorage.setItem('space_lxd_welcome_seen', 'true');
    if (auth) {
      localStorage.setItem('lxd_token', 'fixture');
      localStorage.setItem('lxd_user', JSON.stringify({ username: 'admin' }));
    }
    document.execCommand = command => {
      if (command !== 'copy') return false;
      const field = document.querySelector('dialog:modal textarea[readonly]');
      window.__copiedText = field?.value || '';
      window.__copyFieldInsideDialog = Boolean(field);
      window.__copyWasSelected = Boolean(field && field.selectionStart === 0 && field.selectionEnd === field.value.length);
      return Boolean(field && window.__copyWasSelected && !window.__forceCopyFailure);
    };
  }, { auth, theme });
  if (auth) await page.context().addCookies([{ name: 'space_lxd_session', value: 'fixture', url: base, httpOnly: true, sameSite: 'Strict' }]);
  await page.routeWebSocket('**/ws/**', socket => assert.equal(new URL(socket.url()).searchParams.has('token'), false));
  await page.routeWebSocket('**/ws/dashboard**', socket => {
    assert.equal(new URL(socket.url()).searchParams.has('token'), false);
    dashboardSockets.set(page, socket);
    socket.send(JSON.stringify(firstSnapshot));
  });
  await page.route('**/*', async route => {
    const url = new URL(route.request().url());
    if (url.origin !== base) return route.abort();
    if (url.pathname === '/api/auth/status') return route.fulfill({ json: { setup_completed: !setup, user: auth ? { username: 'admin' } : null } });
    if (url.pathname === '/api/system/version') return route.fulfill({ json: {} });
    if (url.pathname === '/api/images') return route.fulfill({ json: {
      images: [{ alias: 'ubuntu:24.04', type: 'container' }, { alias: 'images:debian/13/cloud', type: 'container' }, { alias: 'images:debian/13', type: 'container' }],
    } });
    if (url.pathname === '/api/nodes/local-master/action') {
      const payload = route.request().postDataJSON();
      if (payload.action !== "launch") return route.fulfill({ json: {} });
      const firstAttempt = !launchPayload;
      launchPayload = payload;
      if (firstAttempt) return route.fulfill({ contentType: 'text/plain', body: '❌ Launch Error: OverlayFS failed before ✅ SUCCESS' });
      return route.fulfill({ contentType: 'text/plain', body: '✅ SUCCESS\n' });
    }
    if (url.pathname === '/api/logs') return route.fulfill({ json: [
      { id: 1, action: 'LAUNCH_LXD', target: 'web-prod', detail: 'Instance created', created_at: '2026-11-28T12:00:00Z' },
    ] });
    if (url.pathname === '/api/settings') return route.fulfill({ json: {} });
    if (url.pathname === '/api/ssh-keys') {
      const id = Number(url.searchParams.get('id'));
      if (route.request().method() === 'POST') sshKeys.push({ id: Date.now(), ...route.request().postDataJSON() });
      if (route.request().method() === 'PUT') Object.assign(sshKeys.find(key => key.id === id), route.request().postDataJSON());
      if (route.request().method() === 'DELETE') sshKeys.splice(sshKeys.findIndex(key => key.id === id), 1);
      return route.fulfill({ json: route.request().method() === 'GET' ? sshKeys : { status: 'ok' } });
    }
    if (url.pathname === '/api/nodes/join-token') return route.fulfill({ json: { token: 'fixture', join_command: 'curl https://worker.test/join.sh | sudo bash -s -- --token fixture' } });
    if (url.pathname.startsWith('/api/')) return route.fulfill({ json: [] });
    const asset = url.pathname.startsWith('/assets/') || url.pathname === '/theme-init.js';
    return route.fulfill({
      path: asset ? join(entry, url.pathname) : join(entry, 'index.html'),
      headers: asset ? {} : { 'Content-Security-Policy': "require-trusted-types-for 'script'; trusted-types 'none'" },
    });
  });
  return page;
}

async function chooseEntitySection(page, section) {
  await page.getByRole('tab', { name: section, exact: typeof section === 'string' }).click();
}

async function assertBottomSheet(page, dialog) {
  await dialog.evaluate(el => Promise.allSettled(el.getAnimations().map(animation => animation.finished)));
  const box = await dialog.evaluate(el => el.getBoundingClientRect().toJSON());
  const viewport = await page.evaluate(() => ({ width: innerWidth, height: innerHeight }));
  assert.ok(Math.abs(box.x) < 1 && Math.abs(box.width - viewport.width) < 2, 'mobile dialog spans the screen width');
  assert.ok(Math.abs(box.bottom - viewport.height) < 2, 'mobile dialog is attached to the bottom edge');
}

try {
  const desktop = await makePage({ width: 1440, height: 1000 });
  await desktop.goto(base);
  await desktop.getByRole('heading', { name: 'Cluster overview' }).waitFor();
  await desktop.getByRole('link', { name: 'web-prod' }).waitFor();
  await desktop.getByRole('searchbox').fill('db-stage');
  assert.equal(await desktop.getByRole('link', { name: 'web-prod' }).count(), 0);
  await desktop.getByRole('link', { name: 'db-stage' }).click();
  await desktop.waitForURL('**/lxds/local-master/db-stage');
  await desktop.getByRole('heading', { name: 'db-stage' }).waitFor();
  for (const route of ['/nodes', '/nodes/local-master', '/monitoring', '/ssh-keys', '/logs', '/settings', '/profile']) {
    await desktop.goto(base + route);
    await desktop.locator('main h1').waitFor();
    assert.equal(await desktop.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), true, route);
  }
  const warmSnapshot = structuredClone(sample);
const warmInstance = warmSnapshot[0].instances[0];
warmInstance.previous_telemetry = warmInstance.telemetry;
warmInstance.telemetry = { sampled_at_ms: 3000, pid: 42, cpu_usage_ns: 1e9, rx_bytes: 4e6, tx_bytes: 1.5e6 };
const mobile = await makePage({ width: 320, height: 760 }, { theme: 'dark', firstSnapshot: warmSnapshot });
  await mobile.goto(base);
  await mobile.getByRole('heading', { name: 'Cluster overview' }).waitFor();
  await mobile.getByRole('link', { name: 'web-prod' }).waitFor();
  assert.equal(await mobile.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), true);
  await mobile.getByRole('button', { name: 'Navigation' }).click();
  await mobile.getByRole('dialog', { name: 'Navigation' }).waitFor();
  await mobile.keyboard.press('Escape');
  await mobile.getByRole('dialog', { name: 'Navigation' }).waitFor({ state: 'hidden' });
  assert.equal(await mobile.getByRole('button', { name: 'Navigation' }).evaluate(el => el === document.activeElement), true);
  const mobileNav = mobile.getByRole('button', { name: 'Navigation' });
  const drawer = mobile.getByRole('dialog', { name: 'Navigation' });
  const settleDrawer = () => drawer.evaluate(el => Promise.allSettled(el.getAnimations().map(animation => animation.finished)));
  await mobileNav.click();
  await settleDrawer();
  await mobile.mouse.click(319, 200);
  await drawer.waitFor({ state: 'hidden' });

  await mobileNav.click();
  await settleDrawer();
  const currentPath = new URL(mobile.url()).pathname;
  const linkBox = await drawer.getByRole('link').first().boundingBox();
  await mobile.mouse.move(linkBox.x + 30, linkBox.y + 12);
  await mobile.mouse.down();
  await mobile.mouse.move(linkBox.x + 10, linkBox.y + 12, { steps: 5 });
  await mobile.mouse.up();
  assert.equal(await drawer.isVisible(), true);
  assert.equal(new URL(mobile.url()).pathname, currentPath);
  await settleDrawer();
  await mobile.mouse.move(190, 210);
  await mobile.mouse.down();
  await mobile.mouse.move(55, 211, { steps: 12 });
  await mobile.mouse.up();
  await drawer.waitFor({ state: 'hidden' });
  assert.equal(new URL(mobile.url()).pathname, currentPath);
  await mobileNav.click();
  await settleDrawer();
  const touch = await mobile.context().newCDPSession(mobile);
  await touch.send('Input.dispatchTouchEvent', { type: 'touchStart', touchPoints: [{ x: 190, y: 210 }] });
  for (const x of [175, 150, 120, 85, 55]) {
    await touch.send('Input.dispatchTouchEvent', { type: 'touchMove', touchPoints: [{ x, y: 210 }] });
  }
  await touch.send('Input.dispatchTouchEvent', { type: 'touchEnd', touchPoints: [] });
  await touch.detach();
  await drawer.waitFor({ state: 'hidden' });
  await mobile.getByRole('button', { name: 'Create instance' }).click();
  const wizard = mobile.getByRole('dialog', { name: 'Create LXD Container Wizard' });
  await wizard.waitFor();
  assert.equal(await wizard.evaluate(el => el.matches(':modal')), true);
  assert.notEqual(await wizard.evaluate(el => getComputedStyle(el).backgroundColor), 'rgba(0, 0, 0, 0)', 'wizard keeps its dialog surface after native dialog reset');
  await wizard.evaluate(el => Promise.allSettled(el.getAnimations().map(animation => animation.finished)));
  await assertBottomSheet(mobile, wizard);
  const wizardBox = await wizard.boundingBox();
  await wizard.evaluate(el => {
    window.__dialogClosingBox = null;
    const observer = new MutationObserver(() => {
      if (!el.hasAttribute('data-closing')) return;
      const { x, y } = el.getBoundingClientRect();
      window.__dialogClosingBox = { x, y };
      observer.disconnect();
    });
    observer.observe(el, { attributes: true, attributeFilter: ['data-closing'] });
  });
  await mobile.mouse.click(1, 10);
  await wizard.waitFor({ state: 'hidden' });
  const closingBox = await mobile.evaluate(() => window.__dialogClosingBox);
  assert.ok(closingBox && Math.abs(closingBox.x - wizardBox.x) < 1 && closingBox.y >= wizardBox.y - 1, 'closing sheet stays anchored instead of jumping to the viewport corner');
  await mobile.getByRole('button', { name: 'Create instance' }).click();
  await wizard.waitFor();
  assert.equal(await wizard.evaluate(el => el.scrollWidth <= window.innerWidth), true);
  await wizard.getByRole('button', { name: 'Next: Choose OS Image' }).click();
  await wizard.getByRole('alert').filter({ hasText: 'Container name is required!' }).waitFor();
  const instanceName = wizard.locator('#instance-name');
  assert.equal(await instanceName.evaluate(el => el === document.activeElement), true);
  await instanceName.fill('web-test');
  await wizard.getByRole('button', { name: 'Next: Choose OS Image' }).click();
  await wizard.getByLabel('Distribution').selectOption('debian');
  await wizard.getByLabel('Version', { exact: true }).selectOption('images:debian/13/cloud');
  for (const label of ['Next: Hardware Specs', 'Next: Access & SSH', 'Next: App Template', 'Next: Review Summary']) {
    if (label === 'Next: Review Summary') await wizard.getByRole('button', { name: 'Docker Host' }).click();
    await wizard.getByRole('button', { name: label }).click();
    assert.equal(await wizard.evaluate(el => el.scrollWidth <= window.innerWidth), true, label);
  }
  assert.equal(launchPayload, undefined, 'Entering review must not submit the launch request');
  await wizard.getByRole('button', { name: 'Launch & Deploy LXD Container' }).click();
  await wizard.getByRole('alert').filter({ hasText: 'OverlayFS failed' }).waitFor();
  await wizard.getByRole('button', { name: 'Launch & Deploy LXD Container' }).click();
  await wizard.getByRole('button', { name: 'Done & Close' }).click();
  assert.equal(launchPayload.name, 'web-test');
  assert.equal(launchPayload.image, 'images:debian/13/cloud');
  assert.equal(launchPayload.template_preset, 'docker');
  assert.equal(launchPayload.nesting, true);
  await wizard.waitFor({ state: 'hidden' });
  await mobile.getByRole('button', { name: 'Add Worker Node' }).click();
  const joinDialog = mobile.getByRole('dialog', { name: 'Add New Worker Node Server' });
  await joinDialog.waitFor();
  assert.equal(await joinDialog.evaluate(el => el.matches(':modal')), true);
  await assertBottomSheet(mobile, joinDialog);
  assert.equal(await joinDialog.evaluate(el => el.scrollWidth <= window.innerWidth), true, 'worker dialog content fits the mobile sheet');
  assert.ok(await joinDialog.locator('pre').evaluate(el => el.scrollWidth <= el.clientWidth), 'worker command wraps without horizontal overflow');
  await joinDialog.getByRole('button', { name: 'Copy Join Command' }).click();
  await joinDialog.getByText('Copied to Clipboard!', { exact: true }).waitFor();
  assert.equal(await mobile.evaluate(() => window.__copiedText), 'curl https://worker.test/join.sh | sudo bash -s -- --token fixture');
  assert.equal(await mobile.evaluate(() => window.__copyFieldInsideDialog && window.__copyWasSelected), true, 'legacy clipboard selection stays inside the active modal');
  await mobile.evaluate(() => { window.__forceCopyFailure = true; });
  await joinDialog.getByRole('button', { name: 'Copy Join Command' }).click();
  await joinDialog.getByText('Copy failed. Select the command and copy it manually.', { exact: true }).waitFor();
  assert.equal(await joinDialog.getByRole('button', { name: 'Copy Join Command' }).isEnabled(), true, 'copy can be retried after a failure');
  await mobile.evaluate(() => { window.__forceCopyFailure = false; });
  const joiningNodes = structuredClone(sample);
  joiningNodes.push({ id: 'worker-pending', name: 'Worker Pending', status: 'offline', ip: '10.0.0.14', instances: [] });
  dashboardSockets.get(mobile).send(JSON.stringify(joiningNodes));
  await mobile.waitForTimeout(100);
  assert.equal(await joinDialog.getByText('Worker Agent Connected').count(), 0, 'registration alone must not report a completed join');
  joiningNodes.at(-1).status = 'online';
  dashboardSockets.get(mobile).send(JSON.stringify(joiningNodes));
  await joinDialog.getByText('Worker Agent Connected').waitFor();
  await mobile.mouse.click(1, 200);
  await joinDialog.waitFor({ state: 'hidden' });
  for (const route of ['/nodes', '/nodes/local-master', '/monitoring', '/ssh-keys', '/logs', '/settings', '/profile']) {
    await mobile.goto(base + route);
    await mobile.locator('main h1').waitFor();
    assert.equal(await mobile.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), true, route);
  }
  await mobile.goto(base + '/lxds/local-master/web-prod');
  const mobileActions = mobile.getByRole('group', { name: 'Actions', exact: true });
  for (const name of ['Stop', 'Restart', 'Terminal', 'Actions for web-prod']) {
    const action = mobileActions.getByRole('button', { name, exact: true });
    await action.waitFor();
    assert.ok((await action.boundingBox()).width >= 44, name);
  }
  assert.ok(await mobileActions.evaluate(group => {
    const tabs = group.closest('.refine-entity-header').querySelector('[role="tablist"]');
    return group.getBoundingClientRect().bottom <= tabs.getBoundingClientRect().top;
  }));

  for (const name of ['Instance CPU', 'Instance memory', 'Network received (RX)', 'Network sent (TX)']) {
    await mobile.getByRole('img', { name, exact: true }).locator('circle').waitFor();
  }
  assert.equal(await mobile.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), true);
  const account = mobile.getByRole('button', { name: 'admin, Account menu' });
  await account.focus();
  await mobile.keyboard.press('ArrowDown');
  await mobile.getByRole('menuitem', { name: 'Logout Account' }).waitFor();
  await mobile.keyboard.press('Escape');
  await mobile.getByRole('menuitem', { name: 'Logout Account' }).waitFor({ state: 'hidden' });
  assert.equal(await account.evaluate(el => el === document.activeElement), true);
  await account.click();
  await mobile.getByRole('menuitemradio', { name: 'Light Mode' }).click();
  assert.equal(await mobile.locator('html').evaluate(el => el.classList.contains('dark')), false);
  assert.equal(await mobile.locator('meta[name="color-scheme"]').getAttribute('content'), 'light');
  await account.click();
  await mobile.getByRole('menuitemradio', { name: 'System (Default)' }).click();
  assert.equal(await mobile.locator('meta[name="color-scheme"]').getAttribute('content'), 'light dark');
  await mobile.emulateMedia({ colorScheme: 'dark' });
  await mobile.waitForFunction(() => document.documentElement.classList.contains('dark'));

  await desktop.goto(base + '/lxds/local-master/web-prod');
  await desktop.getByText('128 MB', { exact: true }).waitFor();
  const instanceActions = desktop.getByRole('group', { name: 'Actions', exact: true });
  const uptime = desktop.locator('dl > div').filter({ has: desktop.getByText('Uptime', { exact: true }) }).locator('dd');

  for (const name of ['Stop', 'Restart', 'Terminal']) {
    await instanceActions.getByRole('button', { name, exact: true }).waitFor();
  }
  assert.equal(await instanceActions.getByRole('button', { name: /Freeze|Pause/ }).count(), 0);
  const stopRequest = desktop.waitForRequest(request =>
    request.url().endsWith('/api/nodes/local-master/action') && request.postDataJSON()?.action === 'stop');
  await instanceActions.getByRole('button', { name: 'Stop', exact: true }).click();
  assert.equal((await stopRequest).postDataJSON().name, 'web-prod');
  await instanceActions.getByRole('button', { name: 'Terminal', exact: true }).click();
  await desktop.locator('.xterm').waitFor();
  await instanceActions.getByRole('button', { name: 'Terminal', exact: true }).click();
  const updated = structuredClone(sample);
  updated[0].instances[0].ram_used_mb = 256;
  updated[0].instances[0].last_started_at = new Date(1000).toISOString();
  updated[0].instances[0].telemetry = { sampled_at_ms: 3000, pid: 42, cpu_usage_ns: 1e9, rx_bytes: 4e6, tx_bytes: 1.5e6 };
  dashboardSockets.get(desktop).send(JSON.stringify(updated));
  const telemetry = desktop.getByRole('img', { name: 'Instance memory' });
  await telemetry.waitFor();
  await desktop.getByText('256 MB', { exact: true }).waitFor();
  await uptime.filter({ hasText: /^2 sec$/ }).waitFor();
  assert.ok(await telemetry.locator('path[fill="none"]').getAttribute('d'));
  for (const value of ['50%', '2 MB/s', '750 KB/s']) await desktop.getByText(value, { exact: true }).waitFor();
  for (const name of ['Instance CPU', 'Network received (RX)', 'Network sent (TX)']) {
    await desktop.getByRole('img', { name, exact: true }).locator('circle').waitFor();
  }
  assert.equal(formatByteRate(1.5e9, 'en'), '1.5 GB/s');
  assert.equal(instanceRates({ sampled_at_ms: 1000 }, { sampled_at_ms: 12000 }), null);
  assert.equal(instanceRates({ sampled_at_ms: 1000, pid: 42 }, { sampled_at_ms: 2000, pid: 43 }), null);
  updated[0].instances[0].last_started_at = new Date(5000).toISOString();
  updated[0].instances[0].telemetry = { sampled_at_ms: 5500, pid: 71 };
  dashboardSockets.get(desktop).send(JSON.stringify(updated));
  await uptime.filter({ hasText: /^0 sec$/ }).waitFor();
  updated[0].instances[0].status = 'Stopped';
  dashboardSockets.get(desktop).send(JSON.stringify(updated));
  await telemetry.waitFor({ state: 'hidden' });
  await desktop.getByText('Live memory telemetry is unavailable.').waitFor();
  await uptime.filter({ hasText: /^—$/ }).waitFor();
  await instanceActions.getByRole('button', { name: 'Start', exact: true }).waitFor();
  updated[0].instances[0].status = 'Frozen';
  dashboardSockets.get(desktop).send(JSON.stringify(updated));
  await instanceActions.getByRole('button', { name: 'Unfreeze / Resume', exact: true }).waitFor();

  await desktop.route('https://external.test/api/probe', route => {
    assert.equal(route.request().headers().authorization, undefined);
    return route.fulfill({status: 401, headers: {'access-control-allow-origin': base}});
  });
  const externalStatus = await desktop.evaluate(async () => (await fetch('https://external.test/api/probe')).status);
  assert.equal(externalStatus, 401);
  assert.equal(await desktop.evaluate(() => localStorage.getItem('lxd_token')), null);
  assert.equal(await desktop.evaluate(() => document.cookie.includes('space_lxd_session')), false);

  await desktop.route('**/api/header-probe', async route => {
    assert.equal(route.request().headers().authorization, undefined);
    assert.match((await route.request().allHeaders()).cookie ?? '', /space_lxd_session=fixture/);
    assert.equal(route.request().headers()['x-probe'], 'preserved');
    return route.fulfill({status: 204});
  });
  assert.equal(await desktop.evaluate(async () => (await fetch(new Request(location.origin + '/api/header-probe', {
    headers: { 'X-Probe': 'preserved' }
  }))).status), 204);

  async function assertFits(page, context) {
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), true, context);
  }

  for (const page of [desktop, mobile]) {
    await page.goto(base + '/nodes');
    const layout = page.getByRole('group', { name: 'Node display' });
    await layout.getByRole('button', { name: 'Grid' }).click();
    await page.locator('.workspace-node-list[data-view=grid]').waitFor();
    await page.getByRole('searchbox', { name: 'Search nodes' }).fill('Boreal');
    assert.equal(await page.locator('.workspace-node').count(), 1);
    const listing = page.locator('.workspace-node-list');
    const widths = await listing.evaluate(grid => ({
      grid: grid.getBoundingClientRect().width,
      card: grid.querySelector('.workspace-node').getBoundingClientRect().width,
    }));
    if (page === desktop) assert.ok(widths.card < widths.grid * 0.4, 'A single card must occupy one desktop grid column');
    else assert.ok(Math.abs(widths.card - widths.grid) < 2, 'A mobile grid should use one column');
    await page.reload();
    await layout.getByRole('button', { name: 'Grid', pressed: true }).waitFor();
    await layout.getByRole('button', { name: 'List' }).click();
    await assertFits(page, 'node list view');

    await page.goto(base + '/nodes/local-master');
    await page.getByRole('heading', { name: masterName }).waitFor();
    const backToNodes = page.getByRole('link', { name: 'Back to Nodes' });
    await backToNodes.waitFor();
    assert.equal(await backToNodes.getAttribute('href'), '/nodes');
    assert.equal(await page.locator('.refine-entity-header').getByText('MASTER', { exact: true }).count(), 0);
    await page.locator('.entity-table-toolbar').getByRole('button', { name: 'Create LXD Container' }).waitFor();
    const rowActions = page.getByRole('button', { name: 'Actions for web-prod' });
    await rowActions.focus();
    await page.keyboard.press('Enter');
    await page.getByRole('menuitem', { name: 'Stop' }).waitFor();
    await page.keyboard.press('Escape');
    assert.equal(await rowActions.evaluate(el => el === document.activeElement), true);
    await rowActions.click();
    await page.getByRole('menuitem', { name: 'Terminal Shell' }).click();
    const terminalDialog = page.getByRole('dialog', { name: 'web-prod' });
    await terminalDialog.waitFor();
    assert.equal(await terminalDialog.evaluate(el => el.matches(':modal')), true);
    await terminalDialog.getByRole('button', { name: 'Close', exact: true }).focus();
    await page.keyboard.press('Escape');
    await terminalDialog.waitFor({ state: 'hidden' });
    assert.equal(await rowActions.evaluate(el => el === document.activeElement), true);
    assert.equal(await page.locator('.workspace-workloads').evaluate(table => table.scrollWidth <= table.parentElement.clientWidth), true, 'node workload table');
    const nodeMenu = `Node actions for ${masterName}`;
    assert.ok(await page.getByRole('button', { name: nodeMenu }).evaluate(button =>
      button.closest('.refine-entity-header').getBoundingClientRect().right - button.getBoundingClientRect().right < 32));
    assert.equal(await page.getByRole('heading', { name: 'Node details' }).count(), 0);
    await chooseEntitySection(page, 'Node details');
    const nodeDetails = page.getByRole('tabpanel', { name: 'Node details' });
    await nodeDetails.getByRole('heading', { name: 'Node details' }).waitFor();
    await nodeDetails.getByRole('heading', { name: 'Hardware Specifications' }).waitFor();
    await nodeDetails.getByRole('button', { name: 'Run Benchmark' }).waitFor();
    assert.equal(await page.getByRole('tab', { name: 'Hardware & Benchmark' }).count(), 0);
    await chooseEntitySection(page, 'Network');
    await page.getByRole('textbox', { name: 'Custom Public Domain / Endpoint IP' }).waitFor();
    await assertFits(page, 'node network');
    await chooseEntitySection(page, 'Node details');
    await page.getByRole('heading', { name: 'Hardware Specifications' }).waitFor();
    await assertFits(page, 'node hardware');
    let benchmarkRuns = 0;
    await page.route('**/api/nodes/local-master/action', async route => {
      if (route.request().postDataJSON().action !== 'benchmark') return route.fallback();
      benchmarkRuns += 1;
      await route.fulfill({ json: {
        speed_index: 70, duration_sec: 5, cpu_score: 2.2e9, cpu_multi_score: 15e9,
        memory_write_mbs: 874, memory_read_mbs: 2102, disk_write_mbs: 687, disk_read_mbs: 11251,
        download: { mbps: 145 }, upload: benchmarkRuns === 1 ? { mbps: 36.5 } : { mbps: 0, error: 'dns' },
      } });
    });
    await page.getByRole('button', { name: 'Run Benchmark' }).click();
    await page.getByText('Internet Download', { exact: true }).waitFor();
    await page.getByText('Internet Upload', { exact: true }).waitFor();
    await page.getByText('36.5', { exact: true }).waitFor();
    await page.getByRole('button', { name: 'Run Benchmark' }).click();
    await page.getByText('DNS lookup failed.', { exact: true }).waitFor();
    await page.getByText('145', { exact: true }).waitFor();
    await assertFits(page, 'benchmark results');
    await chooseEntitySection(page, 'Host Terminal');
    await page.getByRole('heading', { name: 'Host Terminal' }).waitFor();
    await assertFits(page, 'host terminal');

    await page.goto(base + '/nodes/worker-1');
    await page.getByRole('heading', { name: 'Boreal' }).waitFor();
    await page.getByText(/No LXD containers on this node yet\./).waitFor();
    assert.equal(await page.getByRole('tabpanel').getByRole('alert').count(), 0);
    const tabs = page.getByRole('tablist');
    const containersTab = tabs.getByRole('tab', { name: 'LXD Containers (0)' });
    await containersTab.focus();
    await page.keyboard.press('End');
    assert.equal(await containersTab.getAttribute('aria-selected'), 'true');
    await page.keyboard.press('Enter');
    await page.getByRole('tabpanel', { name: 'Host Terminal' }).waitFor();
    await containersTab.click();

    await page.getByRole('button', { name: 'Create LXD Container' }).click();
    const form = page.getByRole('dialog', { name: 'Create LXD Container Wizard' });
    await form.getByRole('button', { name: 'Select node Boreal', pressed: true }).waitFor();
    await page.keyboard.press('Escape');

    await page.goto(base + '/lxds/local-master/db-stage');
    await page.getByRole('heading', { name: 'db-stage' }).waitFor();
    const backToNode = page.getByRole('link', { name: `Back to ${masterName}` });
    await backToNode.waitFor();
    assert.equal(await backToNode.getAttribute('href'), '/nodes/local-master');
    const instanceOverview = page.getByRole('tabpanel', { name: 'Overview & Telemetry' });
    await instanceOverview.getByRole('heading', { name: 'Instance details' }).waitFor();
    assert.equal(await page.getByRole('tab', { name: 'Instance details' }).count(), 0);
    assert.ok(await page.getByRole('button', { name: 'Actions for db-stage' }).evaluate(button =>
      button.closest('.refine-entity-header').getBoundingClientRect().right - button.getBoundingClientRect().right < 32));
    await page.getByRole('button', { name: 'Actions for db-stage' }).click();
    await page.getByRole('menuitem', { name: /Delete/ }).click();
    const confirm = page.getByRole('dialog', { name: /Delete.*db-stage/ });
    await confirm.waitFor();
    assert.equal(await confirm.evaluate(el => el.matches(':modal')), true);
    const cancel = confirm.getByRole('button', { name: 'Cancel', exact: true });
    await cancel.waitFor();
    assert.equal(await cancel.evaluate(el => el === document.activeElement), true);
    assert.equal(await confirm.locator('button[type=submit]').isDisabled(), true);
    await page.keyboard.press('Escape');
    await confirm.waitFor({ state: 'hidden' });
    await page.waitForFunction(() => document.activeElement?.getAttribute('aria-label') === 'Actions for db-stage');
    await assertFits(page, 'instance details');
    await chooseEntitySection(page, 'Configuration & Limits');
    await page.locator('#config-ram').waitFor();
    await assertFits(page, 'instance settings');
    await chooseEntitySection(page, /^Snapshots/);
    await page.getByRole('heading', { name: 'Manual Instant Snapshot & Restoration' }).waitFor();
    await assertFits(page, 'instance snapshots');

    await page.goto(base + '/settings');
    await page.getByRole('button', { name: 'Timezone & Region' }).click();
    await page.getByRole('heading', { name: 'Global Timezone Configuration' }).waitFor();
    assert.equal(await page.locator('.workspace-settings-layout').evaluate(el => getComputedStyle(el).gridTemplateColumns.split(' ').length > 1), page === desktop, 'settings navigation and content adapt to viewport width');
    await assertFits(page, 'timezone settings');

    await page.goto(base + '/ssh-keys');
    await page.getByRole('heading', { name: 'SSH Public Keys' }).waitFor();
    assert.equal(await page.getByRole('heading', { name: 'Cloud-Init Bootstrap Templates' }).count(), 0);
    await assertFits(page, 'SSH keys');

    await page.goto(base + '/logs');
    await page.getByRole('table').getByRole('rowheader', { name: 'web-prod' }).waitFor();
    await page.getByLabel('Action Event').selectOption('LAUNCH_LXD');
    await assertFits(page, 'audit table');
    await page.getByText('Instance created', { exact: true }).waitFor({ state: 'hidden' });
    await page.getByText('Details', { exact: true }).click();
    await page.getByText('Instance created', { exact: true }).waitFor();
    assert.equal(await page.getByRole('table').evaluate(table => table.scrollWidth <= table.parentElement.clientWidth), true, 'audit columns fit without sideways scrolling');

    await page.goto(base + '/monitoring');
    await page.getByRole('button', { name: 'Show Containers (2)' }).click();
    await page.getByRole('button', { name: 'Hide LXD Containers' }).waitFor();
    await assertFits(page, 'expanded monitoring');
    const hostCharts = page.locator('details').filter({ hasText: 'Usage charts' }).first();
    assert.equal(await hostCharts.evaluate(el => el.open), false);
    await hostCharts.locator('summary').click();
    assert.equal(await hostCharts.evaluate(el => el.open), true);
  }

  await mobile.getByRole('button', { name: 'admin, Account menu' }).click();
  await mobile.getByRole('menuitem', { name: 'Logout Account' }).click();
  await mobile.waitForURL('**/login');
  const initialInventory = structuredClone(sample);
  initialInventory[1].instances = null;
  initialInventory[1].inventory_pending = true;
  const joining = await makePage({ width: 320, height: 760 }, { firstSnapshot: initialInventory });
  await joining.goto(base + '/nodes/worker-1');
  await joining.getByRole('tabpanel').locator('[data-loading-skeleton]').waitFor();
  dashboardSockets.get(joining).send(JSON.stringify(sample));
  await joining.getByText(/No LXD containers on this node yet\./).waitFor();
  assert.ok(await joining.getByRole('tablist').evaluate(el => el.scrollWidth > el.clientWidth));
  assert.ok(await joining.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth));
  await joining.close();

  const workerSample = structuredClone(sample);
  const workerInstance = structuredClone(sample[0].instances[0]);
  workerSample[1].instances = [workerInstance];
  const workerUptime = await makePage({ width: 390, height: 760 }, { firstSnapshot: workerSample });
  await workerUptime.goto(base + '/lxds/worker-1/web-prod');
  await workerUptime.getByText('Update the worker agent to get uptime.').waitFor();
  workerSample[1].agent_revision = 'abcdef0123456789';
  workerInstance.last_started_at = new Date(500).toISOString();
  workerInstance.telemetry.sampled_at_ms = 2500;
  dashboardSockets.get(workerUptime).send(JSON.stringify(workerSample));
  await workerUptime.locator('dl > div').filter({ has: workerUptime.getByText('Uptime', { exact: true }) })
    .locator('dd').filter({ hasText: /^2 sec$/ }).waitFor();
  await workerUptime.getByText('Last started', { exact: true }).waitFor();
  await workerUptime.goto(base + '/nodes/worker-1');
  await chooseEntitySection(workerUptime, 'Node details');
  await workerUptime.getByText('abcdef0', { exact: true }).waitFor();
  await workerUptime.close();

  const updateAccess = await makePage({ width: 390, height: 760 });
  let versionResponse = { current_commit: '123abcd', latest_commit: '123abcd', has_update: false, dashboard_update_enabled: false };
  await updateAccess.route('**/api/system/version', route => route.fulfill({ json: versionResponse }));
  const updateAccessDialog = updateAccess.getByRole('dialog', { name: 'Space LXD System Auto-Update' });
  for (const expected of ['You are up to date.', 'Could not verify the installed version against GitHub.']) {
    await updateAccess.goto(base);
    assert.equal(await updateAccess.getByRole('button', { name: /Update Available/ }).count(), 0);
    await updateAccess.getByRole('button', { name: 'admin, Account menu' }).click();
    await updateAccess.getByRole('menuitem', { name: 'System Update' }).click();
    await updateAccessDialog.getByText(expected, { exact: true }).waitFor();
    await updateAccessDialog.getByText("sudo space-lxd update", { exact: true }).waitFor();
    assert.equal(await updateAccessDialog.getByRole('button', { name: 'Update Now' }).isEnabled(), false);
    versionResponse = { ...versionResponse, latest_commit: '' };
  }
  await updateAccess.close();

  const update = await makePage({ width: 1440, height: 900 });
  let installedCommit = '123abcd';
  await update.route('**/api/system/version', route => route.fulfill({ json: { has_update: installedCommit !== 'abcdef0', latest_commit: 'abcdef0', current_commit: installedCommit } }));
  let statusChecks = 0;
  let updateAttempts = 0;
  let firstRunChecks = 0;
  await update.route('**/api/system/update', route => {
    if (route.request().method() === 'POST') {
      updateAttempts += 1;
      return route.fulfill({ status: 202, json: { id: 'previous', state: 'failed' } });
    }
    if (updateAttempts === 1) {
      firstRunChecks += 1;
      const state = firstRunChecks === 1 ? 'running' : 'failed';
      return route.fulfill({ json: { id: 'failed-run', state, result: 'exit-code', log: '[3/5] Fetch and build the application' } });
    }
    statusChecks += 1;
    if (statusChecks === 1) return route.fulfill({ json: { id: 'previous', state: 'failed' } });
    if (statusChecks === 2) return route.fulfill({ status: 503 });
    installedCommit = 'abcdef0';
    return route.fulfill({ json: { id: 'current', state: 'succeeded', log: '[5/5] Start the master and check its API' } });
  });
  await update.goto(base);
  const updateButton = update.getByRole('banner').getByRole('button', { name: 'Update Available (abcdef0)' });
  const updateDialog = update.getByRole('dialog', { name: 'Space LXD System Auto-Update' });
  for (const width of [320, 390, 1440]) {
    await update.setViewportSize({ width, height: 900 });
    await updateButton.waitFor();
    assert.equal(await updateButton.getByText('Update', { exact: true }).isVisible(), width > 360);
    assert.ok((await updateButton.boundingBox()).width >= 44, 'update touch target');
    assert.equal(await update.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), true);
    await updateButton.focus();
    await update.keyboard.press('Enter');
    await updateDialog.waitFor();
    assert.equal(await updateDialog.evaluate(el => el.matches(':modal')), true);
    await update.keyboard.press('Escape');
    await updateDialog.waitFor({ state: 'hidden' });
    assert.equal(await updateButton.evaluate(el => el === document.activeElement), true);
  }
  await updateButton.click();
  await updateDialog.getByText('Installed commit: 123abcd', { exact: false }).waitFor();
  const runUpdate = updateDialog.getByRole('button', { name: 'Update Now' });
  await runUpdate.click();
  await updateDialog.locator('[type=button][disabled]').first().waitFor();
  await update.keyboard.press('Escape');
  assert.equal(await updateDialog.isVisible(), true);
  await updateDialog.getByText('Building application', { exact: true }).waitFor();
  await updateDialog.getByText('Step 3 of 5', { exact: true }).waitFor();
  await updateDialog.getByText('60%', { exact: true }).waitFor();
  assert.equal(await updateDialog.locator('[role="status"][aria-atomic="true"] > *').count(), 3, 'update status stays within three lines');
  await updateDialog.getByText(/host updater failed.*exit-code/).waitFor();
  await runUpdate.click();
  await update.getByText('System updated successfully to commit abcdef0', { exact: true }).waitFor();
  assert.equal(await updateDialog.isVisible(), false, 'successful update reloads without another click');
  assert.equal(statusChecks, 3);
  await update.close();

  const terminalPage = await makePage({ width: 390, height: 760 }, { theme: 'dark' });
  const resize = Promise.withResolvers();
  let terminalURL;
  let terminalSocket;
  const transcript = 'StartOutput:' + 'x'.repeat(180) + ':EndOutput';
  await terminalPage.routeWebSocket('**/ws/node-terminal?*', socket => {
    terminalSocket = socket;
    terminalURL = new URL(socket.url());
    socket.onMessage(data => {
      if (Buffer.isBuffer(data)) resize.resolve([data.readUInt16BE(0), data.readUInt16BE(2)]);
    });
    const unicode = Buffer.from('✓');
    socket.send(Buffer.concat([Buffer.from('user$ command\r\n' + transcript + '\r\nUnicode '), unicode.subarray(0, 1)]));
    socket.send(Buffer.concat([unicode.subarray(1), Buffer.from('\r\nuser$ next-command\r\n')]));
  });
  await terminalPage.goto(base + '/nodes/local-master');
  await chooseEntitySection(terminalPage, 'Host Terminal');
  await terminalPage.waitForFunction(expected => {
    const rows = document.querySelector('.xterm-rows');
    return rows?.textContent.includes(expected) && rows.textContent.includes('Unicode ✓') && rows.textContent.includes('user$ next-command');
  }, transcript);
  assert.equal(await terminalPage.locator('.xterm-rows').getByText('Connected', { exact: true }).count(), 0);
  assert.equal(await terminalPage.locator('.xterm-helper-textarea').evaluate(el => el === document.activeElement), true);
  const initialCols = Number(terminalURL.searchParams.get('cols'));
  const initialRows = Number(terminalURL.searchParams.get('rows'));
  assert.ok(initialCols > 10 && initialCols < 80);
  assert.ok(initialRows > 8);
  assert.equal(await terminalPage.locator('.xterm-rows > div').count(), initialRows);
  await terminalPage.setViewportSize({ width: 720, height: 760 });
  const [nextCols, nextRows] = await Promise.race([
    resize.promise,
    new Promise((_, reject) => setTimeout(() => reject(new Error('Terminal did not send a resize frame')), 5000).unref()),
  ]);
  assert.ok(nextCols > initialCols, 'wider terminal must request more PTY columns');
  await terminalPage.waitForFunction(expected => document.querySelector('.xterm-rows')?.textContent.includes(expected), transcript);
  terminalSocket.send(Buffer.from(Array.from({ length: 1200 }, (_, index) => `Output line ${index + 1}\r\n`).join('')));
  await terminalPage.waitForFunction(() => document.querySelector('.xterm-rows')?.textContent.includes('Output line 1200'));
  assert.ok(await terminalPage.locator('.xterm-rows > div').count() < 100, 'scrollback should not create DOM rows');
  // Navigate the terminal buffer through xterm, whose viewport scroll sync is asynchronous.
  await terminalPage.locator('.xterm-helper-textarea').focus();
  for (let i = 0; i < Math.ceil(1210 / (nextRows - 1)); i += 1) {
    await terminalPage.keyboard.press('Shift+PageUp');
  }
  await terminalPage.waitForFunction(expected => document.querySelector('.xterm-rows')?.textContent.includes(expected), transcript);
  await terminalPage.close();

  const delayed = await makePage({ width: 390, height: 844 });
  let snapshotSocket = Promise.withResolvers();
  let fallbackRequests = 0;
  let snapshotRequests = 0;
  const sendSnapshots = Promise.withResolvers();
  await delayed.routeWebSocket('**/ws/dashboard**', socket => { snapshotSocket.resolve(socket); });
  await delayed.route('**/api/nodes', route => {
    fallbackRequests += 1;
    return route.fulfill({ json: sample });
  });
  await delayed.route('**/api/nodes/local-master/action', async route => {
    assert.equal(route.request().postDataJSON().action, 'get_snapshots');
    snapshotRequests += 1;
    await sendSnapshots.promise;
    await route.fulfill({ json: { snapshots: [] } });
  });
  await delayed.goto(base + '/lxds/local-master/web-prod');
  await delayed.locator('main [data-loading-skeleton]').first().waitFor();
  assert.equal(await delayed.getByText(/Instance not found/).count(), 0);
  assert.equal(snapshotRequests, 0);
  (await snapshotSocket.promise).send(JSON.stringify(sample));
  await delayed.getByRole('heading', { name: 'web-prod' }).waitFor();
  assert.equal(fallbackRequests, 0);
  await chooseEntitySection(delayed, 'Snapshots');
  await delayed.locator('main [data-loading-skeleton]').first().waitFor();
  sendSnapshots.resolve();
  await delayed.getByRole('heading', { name: 'Manual Instant Snapshot & Restoration' }).waitFor();
  assert.equal(snapshotRequests, 1);
  await chooseEntitySection(delayed, 'Overview & Telemetry');
  await chooseEntitySection(delayed, 'Snapshots (0)');
  await delayed.getByRole('heading', { name: 'Manual Instant Snapshot & Restoration' }).waitFor();
  assert.equal(snapshotRequests, 1, 'returning to a fresh tab must reuse the cached snapshot list');

  snapshotSocket = Promise.withResolvers();
  await delayed.goto(base + '/lxds/local-master/missing');
  await delayed.locator('main [data-loading-skeleton]').first().waitFor();
  (await snapshotSocket.promise).send(JSON.stringify(sample));
  await delayed.getByText('Instance not found: missing').waitFor();
  await delayed.close();

  const fallback = await makePage({ width: 1440, height: 900 });
  await fallback.routeWebSocket('**/ws/dashboard**', () => {});
  let fallbackAttempts = 0;
  await fallback.route('**/api/nodes', route => {
    fallbackAttempts += 1;
    return fallbackAttempts === 1 ? route.fulfill({ status: 403 }) : route.fulfill({ json: sample });
  });
  await fallback.goto(base + '/lxds/local-master/web-prod');
  await fallback.getByRole('alert').filter({ hasText: 'Could not load this data.' }).waitFor();
  assert.equal(await fallback.getByText(/Instance not found/).count(), 0);
  await fallback.getByRole('button', { name: 'Try again' }).click();
  await fallback.getByRole('heading', { name: 'web-prod' }).waitFor();
  assert.equal(fallbackAttempts, 2);
  await fallback.close();

  const cached = await makePage({ width: 1440, height: 900 });
  const settingsResponse = Promise.withResolvers();
  let settingsRequests = 0;
  await cached.route('**/api/settings', async route => {
    settingsRequests += 1;
    await settingsResponse.promise;
    await route.fulfill({ json: { master_public_url: base } });
  });
  await cached.goto(base + '/settings');
  await cached.locator('main [data-loading-skeleton]').first().waitFor();
  assert.equal(await cached.getByRole('textbox', { name: 'Master Public Endpoint URL' }).count(), 0);
  settingsResponse.resolve();
  await cached.getByRole('heading', { name: 'Global Cluster Settings' }).waitFor();
  await cached.getByRole('link', { name: 'Overview', exact: true }).click();
  await cached.getByRole('button', { name: 'Create instance' }).click();
  await cached.getByRole('dialog', { name: 'Create LXD Container Wizard' }).waitFor();
  await cached.keyboard.press('Escape');
  await cached.getByRole('link', { name: 'Cluster Settings' }).click();
  await cached.getByRole('heading', { name: 'Global Cluster Settings' }).waitFor();
  assert.equal(settingsRequests, 1, 'settings page and wizard share one fresh cache');
  await cached.close();

  for (const page of [desktop, mobile]) {
    await page.goto(base + '/nodes');
    const nodeList = page.locator('.workspace-node-list');
    await nodeList.waitFor();
    if (page === mobile) {
      const listPadding = await nodeList.locator('.workspace-node').first().evaluate(el => getComputedStyle(el).paddingBlock);
      await page.getByRole('button', { name: 'Grid', exact: true }).click();
      assert.notEqual(await nodeList.locator('.workspace-node').first().evaluate(el => getComputedStyle(el).paddingBlock), listPadding, 'mobile list and grid use different card density');
      await page.getByRole('button', { name: 'List', exact: true }).click();
    }

    await page.goto(base + '/profile');
    await page.getByText('Change Account Password', { exact: true }).waitFor();
    await page.locator('#old_password').waitFor({ state: 'hidden' });
    await page.getByText('Change Account Password', { exact: true }).click();
    await page.locator('#old_password').waitFor();

    await page.goto(base + '/ssh-keys');
    await page.getByText('Add Public Key', { exact: true }).first().waitFor();
    await page.locator('#ssh-key-name').waitFor({ state: 'hidden' });
    await page.getByRole('button', { name: 'Add Public Key', exact: true }).click();
    const keyDialog = page.getByRole('dialog', { name: 'Add SSH public key' });
    await keyDialog.waitFor();
    await keyDialog.locator('#ssh-key-name').fill('test-laptop');
    await keyDialog.locator('#ssh-key-value').fill('ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAITest');
    await keyDialog.getByRole('button', { name: 'Add Public Key', exact: true }).click();
    await page.getByRole('alert').filter({ hasText: "SSH Public Key 'test-laptop' added!" }).waitFor();
    await page.getByRole('row', { name: /test-laptop/ }).waitFor();
    assert.equal(await page.getByRole('table').count(), 1);
    await page.getByRole('button', { name: 'Edit test-laptop' }).click();
    const editDialog = page.getByRole('dialog', { name: 'Edit SSH public key' });
    await editDialog.locator('#ssh-key-name').fill('test-laptop-updated');
    await editDialog.getByRole('button', { name: 'Save changes' }).click();
    await page.getByRole('alert').filter({ hasText: "SSH Public Key 'test-laptop-updated' updated." }).waitFor();
    await page.getByRole('row', { name: /test-laptop-updated/ }).waitFor();
    await page.getByRole('button', { name: 'Remove test-laptop-updated' }).click();
    const deleteDialog = page.getByRole('dialog', { name: 'Delete SSH public key?' });
    await deleteDialog.waitFor();
    await deleteDialog.getByRole('button', { name: 'Delete key' }).click();
    await page.getByRole('alert').filter({ hasText: "SSH Public Key 'test-laptop-updated' deleted." }).waitFor();
    await page.getByText('No SSH keys stored yet.').waitFor();
  }

  const login = await makePage({ width: 1440, height: 900 }, { auth: false });
  await login.goto(base + '/login');
  await login.locator('#login-password').waitFor();
  const setup = await makePage({ width: 390, height: 844 }, { auth: false, setup: true });
  await setup.goto(base + '/setup');
  await setup.locator('main h1').waitFor();
  await setup.getByRole('button', { name: 'Next', exact: true }).click();
  await setup.locator('[aria-current=step]').getByText('Admin Account').waitFor();
  assert.equal(await setup.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), true, 'setup');
  assert.deepEqual(errors, []);
  console.log('Console browser checks passed.');
} finally {
  await browser.close();
}
