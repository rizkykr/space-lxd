import { queryOptions } from '@tanstack/react-query';

export async function requestJSON(url, options = {}) {
  const timeout = AbortSignal.timeout(15_000);
  const signal = options.signal ? AbortSignal.any([options.signal, timeout]) : timeout;
  const response = await fetch(url, { ...options, signal });
  if (!response.ok) {
    const error = new Error((await response.text()).trim() || `HTTP ${response.status}`);
    error.status = response.status;
    throw error;
  }
  return response.json();
}

export function apiQuery(queryKey, url, options = {}) {
  return queryOptions({
    queryKey,
    queryFn: ({ signal }) => requestJSON(url, { signal }),
    staleTime: 30_000,
    retry: (failures, error) => failures < 1 && (!error.status || error.status >= 500),
    ...options,
  });
}

export function nodeActionQuery(nodeId, action, params = {}) {
  return apiQuery(['node-action', nodeId, action, params], null, {
    queryFn: ({ signal }) => requestJSON(`/api/nodes/${encodeURIComponent(nodeId)}/action`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ action, ...params }),
      signal,
    }),
  });
}

export const clusterKey = ['cluster-snapshot'];
export const settingsQuery = apiQuery(['settings'], '/api/settings');
export const sshKeysQuery = apiQuery(['ssh-keys'], '/api/ssh-keys');
