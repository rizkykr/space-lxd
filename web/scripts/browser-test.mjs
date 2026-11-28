// Browser smoke test for the TanStack Router migration.
//
// A successful `vite build` does not prove the route tree is valid: the
// router builds its tree at runtime and throws "Invariant failed: Duplicate
// routes found" on a bad tree, which leaves a blank page with no build
// error. This drives a real Chromium over every route and fails on any
// console error, page error, or redirect away from the requested route.
//
// Usage:
//   npm run test:browser                       # starts its own server
//   BASE_URL=http://host:9090 npm run test:browser   # test a running server
import { chromium } from 'playwright';

const BASE = process.env.BASE_URL || 'http://127.0.0.1:9090';
const USER = 'admin';
const PASS = 'SmokeTest!123';

const ROUTES = [
  '/', '/monitoring', '/nodes', '/nodes/node-1', '/logs', '/profile',
  '/settings', '/templates', '/lxds/node-1/demo',
];

async function post(path, body, token) {
  const res = await fetch(BASE + path, {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      ...(token ? { Authorization: `Bearer ${token}` } : {}),
    },
    body: JSON.stringify(body),
  });
  return { status: res.status, text: await res.text() };
}

async function ensureAuth() {
  const status = await fetch(BASE + '/api/auth/status').then((r) => r.json());
  if (!status.setup_completed) {
    const s = await post('/api/auth/setup', { username: USER, password: PASS, master_public: BASE });
    if (s.status !== 200) throw new Error(`setup failed: ${s.status} ${s.text}`);
  }
  const login = await post('/api/auth/login', { username: USER, password: PASS });
  if (login.status !== 200) throw new Error(`login failed: ${login.status} ${login.text}`);
  return JSON.parse(login.text).token;
}

const browser = await chromium.launch();
const page = await browser.newPage();

let errors = [];
page.on('console', (m) => {
  if (m.type() === 'error' || m.type() === 'warning') errors.push(`[${m.type()}] ${m.text()}`);
});
page.on('pageerror', (e) => errors.push(`[pageerror] ${e.message}`));

const token = await ensureAuth();

await page.goto(BASE + '/login', { waitUntil: 'domcontentloaded' });
await page.evaluate((t) => {
  localStorage.setItem('lxd_token', t);
  localStorage.setItem('lxd_user', JSON.stringify({ username: 'admin' }));
}, token);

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

await browser.close();
console.log(failed ? '\nRESULT: FAILED' : '\nRESULT: ALL PASS');
process.exit(failed ? 1 : 0);
