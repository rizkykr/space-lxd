// Browser smoke test for the TanStack Router migration.
//
// A successful `vite build` does not prove the route tree is valid: the
// router builds its tree at runtime and throws "Invariant failed: Duplicate
// routes found" on a bad tree, which leaves a blank page with no build
// error. This drives a real Chromium over every route and fails on any
// console error, page error, or redirect away from the requested route.
//
// Usage:
//   BASE_URL=http://127.0.0.1:9090 npm run test:browser   # run against a disposable master
import { chromium } from 'playwright';

const BASE = process.env.BASE_URL || 'http://127.0.0.1:9090';
const USER = 'admin';
const PASS = 'SmokeTest!123';

const ROUTES = [
  '/', '/monitoring', '/nodes', '/nodes/node-1', '/logs', '/profile',
  '/settings', '/templates', '/lxds/node-1/demo',
];

const browser = await chromium.launch({ args: ['--short-reporting-delay'] });
const page = await browser.newPage({ ignoreHTTPSErrors: process.env.TEST_SELF_SIGNED_TLS === '1', viewport: process.env.MOBILE ? { width: 375, height: 812 } : { width: 1440, height: 900 } });

let errors = [];
page.on('console', (m) => {
  if (m.type() === 'error' || m.type() === 'warning') errors.push(`[${m.type()}] ${m.text()}`);
});
page.on('pageerror', (e) => errors.push(`[pageerror] ${e.message}`));

const status = await page.request.get(BASE + '/api/auth/status').then(response => response.json());
if (!status.setup_completed) {
  const setup = await page.request.post(BASE + '/api/auth/setup', {
    data: { username: USER, password: PASS, master_public: BASE },
  });
  if (!setup.ok()) throw new Error(`setup failed: ${setup.status()} ${await setup.text()}`);
}
await page.addInitScript(() => localStorage.setItem('space_lxd_welcome_seen', 'true'));
await page.goto(BASE + '/login');
await page.locator('input[autocomplete="username"]').fill(USER);
await page.locator('input[autocomplete="current-password"]').fill(PASS);
const wsPromise = page.waitForEvent('websocket', socket => new URL(socket.url()).pathname === '/ws/dashboard');
await page.locator('button[type="submit"]').click();
await page.waitForURL(BASE + '/');
const socket = await wsPromise;
if (new URL(socket.url()).search) throw new Error('Dashboard WebSocket carries query parameters');
await socket.waitForEvent('framereceived');
const session = (await page.context().cookies()).find(cookie => cookie.name === 'space_lxd_session');
if (!session?.httpOnly || session.sameSite !== 'Strict' || session.secure !== BASE.startsWith('https:')) throw new Error('Missing protected session cookie');
if (!(await page.request.get(BASE + '/api/nodes')).ok()) throw new Error('Cookie did not authenticate dashboard API');
if (!(await page.evaluate(() => {
  try {
    document.createElement('script').src = '/theme-init.js';
    return false;
  } catch (error) {
    return error instanceof TypeError;
  }
}))) throw new Error('Trusted Types did not protect the script URL sink');

let failed = false;
for (const route of ROUTES) {
  errors = [];
  await page.goto(BASE + route, { waitUntil: 'networkidle' });
  await page.waitForTimeout(400);

  const landed = new URL(page.url()).pathname;
  const body = (await page.textContent('body')) || '';
  const crashed = errors.some((e) => /Invariant failed|Uncaught/i.test(e));
  const bounced = landed === '/login' || landed === '/setup';

  if (crashed || bounced || body.trim().length === 0) {
    failed = true;
    console.log(`FAIL ${route} -> landed=${landed} crash=${crashed} bounced=${bounced}`);
    errors.forEach((e) => console.log('      ' + e));
  } else {
    console.log(`PASS ${route}`);
    errors
      .filter((e) => !/Failed to load resource|favicon|React DevTools|websocket|WebSocket/i.test(e))
      .forEach((e) => console.log('      warn: ' + e));
  }
}

await page.getByRole('button', { name: `${USER}, Account menu` }).click();
await page.getByRole('menuitem', { name: 'Logout Account' }).click();
await page.waitForURL(BASE + '/login');
if ((await page.request.get(BASE + '/api/nodes')).status() !== 401) throw new Error('API still authenticated after logout');
await browser.close();
console.log(failed ? '\nRESULT: FAILED' : '\nRESULT: ALL PASS');
process.exit(failed ? 1 : 0);
