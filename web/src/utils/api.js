// API helpers for authenticated same-origin requests and dashboard WebSockets.

try {
  localStorage.removeItem('lxd_token');
  localStorage.removeItem('lxd_user');
} catch {
  // Session authentication also works with browser storage disabled.
}

export function wsUrl(pathname) {
  const protocol = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
  return `${protocol}//${window.location.host}${pathname}`;
}

const PUBLIC_AUTH = new Set(['/api/auth/login', '/api/auth/setup', '/api/auth/status', '/api/auth/logout']);

// Global fetch interceptor: redirect to /login on 401.
const originalFetch = window.fetch;
window.fetch = async function (url, options = {}) {
  const input = url instanceof Request ? url.url : url;
  let target;
  try {
    target = new URL(input, document.baseURI);
  } catch {
    return originalFetch(url, options);
  }
  if (target.origin !== window.location.origin || !target.pathname.startsWith('/api/') || PUBLIC_AUTH.has(target.pathname)) {
    return originalFetch(url, options);
  }
  const res = await originalFetch(url, options);

  if (res.status === 401) {
    if (window.location.pathname !== '/login') {
      window.location.href = '/login';
    }
  }

  return res;
};
