// API helpers for authenticated same-origin requests and dashboard WebSockets.

export function getToken() {
  return localStorage.getItem('lxd_token') || '';
}

// Build a WebSocket URL for a pathname, appending the auth token query param.
export function wsUrl(pathname) {
  const protocol = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
  const sep = pathname.includes('?') ? '&' : '?';
  return `${protocol}//${window.location.host}${pathname}${sep}token=${encodeURIComponent(getToken())}`;
}

const PUBLIC_AUTH = new Set(['/api/auth/login', '/api/auth/setup', '/api/auth/status']);

// Global fetch interceptor: attach the Bearer token and redirect to /login on 401.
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
  const token = getToken();

  const headers = new Headers(options.headers ?? (url instanceof Request ? url.headers : undefined));
  if (token) headers.set('Authorization', `Bearer ${token}`);

  const res = await originalFetch(url, { ...options, headers });

  if (res.status === 401) {
    localStorage.removeItem('lxd_token');
    localStorage.removeItem('lxd_user');
    if (window.location.pathname !== '/login') {
      window.location.href = '/login';
    }
  }

  return res;
};
