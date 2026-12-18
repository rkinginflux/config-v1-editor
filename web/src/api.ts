import type {
  AppTargets,
  ConfigResponse,
  ConnectionRequest,
  ConnectionStatus,
  LicenseResponse,
  NodeType,
  PendingResponse,
  PreflightResult,
  ReindexJob,
  ReindexStatus,
} from './types';

const API_ROOT = '/api';

async function request<T>(path: string, method = 'GET', body?: unknown): Promise<T> {
  const options: RequestInit = { method, headers: {} };
  if (body !== undefined) {
    (options.headers as Record<string, string>)['Content-Type'] = 'application/json';
    options.body = JSON.stringify(body);
  }

  const response = await fetch(API_ROOT + path, options);
  if (!response.ok) {
    const text = await response.text();
    throw new Error(text.trim() || `${response.status} ${response.statusText}`);
  }
  return (await response.json()) as T;
}

export const api = {
  getConfig: (type: NodeType) => request<ConfigResponse>(`/config/${type}`),
  getPending: () => request<PendingResponse>('/pending'),
  getLicense: () => request<LicenseResponse>('/license'),
  getReindexStatus: () => request<ReindexStatus>('/reindex/status'),
  getReindexJob: () => request<ReindexJob | null>('/reindex/job'),
  runReindex: (payload: { confirmation: string; cleanIndexes: boolean }) =>
    request<{ status: string; job: ReindexJob }>('/reindex/run', 'POST', payload),
  getConnectionStatus: () => request<ConnectionStatus>('/connection/status'),
  loadContexts: (payload: ConnectionRequest) =>
    request<{ contexts: string[]; selected: string }>('/connection/contexts', 'POST', payload),
  testConnection: (payload: ConnectionRequest) =>
    request<{ ok: boolean; result: { checks?: Record<string, boolean> } }>(
      '/connection/test',
      'POST',
      payload,
    ),
  saveConnection: (payload: ConnectionRequest) =>
    request<{ status: string; targets?: AppTargets }>('/connection/config', 'POST', payload),
  preflight: (
    type: NodeType,
    changes: { section: string; key: string; value: string }[],
  ) => request<PreflightResult>(`/config/${type}/preflight`, 'POST', { changes }),
  stageChange: (
    type: NodeType,
    change: { section: string; key: string; value: string },
  ) => request<{ status: string }>(`/config/${type}/update`, 'PUT', change),
  discardChange: (type: NodeType, section: string, key: string) =>
    request<{ status: string }>(`/config/${type}/discard`, 'POST', { section, key }),
  discardAll: () => request<{ status: string }>('/pending/discard', 'POST'),
  apply: (type: NodeType) =>
    request<{ status: string; changes: number; configMap: string; note?: string }>(
      `/config/${type}/apply`,
      'POST',
    ),
  restart: (type: NodeType) =>
    request<{ status: string; note: string }>(`/restart/${type}`, 'POST'),
};