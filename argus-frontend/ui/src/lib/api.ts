import type {
  AlertRow,
  DailyResponse,
  EventRow,
  HostSnapshot,
  Incident,
  IncidentsResponse,
  LatencySeries,
  LogMatchRow,
  PageResult,
  ProbeRow,
  Settings,
  StatusResponse,
  TargetRow,
  Timeline,
} from './types';

export class ApiError extends Error {
  status: number;
  constructor(status: number, message: string) {
    super(message);
    this.name = 'ApiError';
    this.status = status;
  }
}

export function isNotFound(error: unknown): boolean {
  return error instanceof ApiError && error.status === 404;
}

export function errorMessage(error: unknown): string {
  if (error instanceof ApiError) return error.message;
  if (error instanceof Error) {
    if (error.name === 'AbortError') return 'aborted';
    if (error.message === 'Failed to fetch' || error.name === 'TypeError') return "Can't reach Argus";
    return error.message;
  }
  return 'Unknown error';
}

let contactSink: (() => void) | null = null;
let atSink: ((at: string) => void) | null = null;

export function setApiSinks(
  onContact: (() => void) | null,
  onAt: ((at: string) => void) | null,
): void {
  contactSink = onContact;
  atSink = onAt;
}

function buildUrl(path: string, query?: Record<string, string | number | boolean | null | undefined>): string {
  if (!query) return path;
  const params = new URLSearchParams();
  for (const [key, value] of Object.entries(query)) {
    if (value == null || value === '') continue;
    params.set(key, String(value));
  }
  const qs = params.toString();
  return qs ? `${path}?${qs}` : path;
}

async function errorFromResponse(res: Response): Promise<ApiError> {
  let message = res.statusText || `Request failed (${res.status})`;
  try {
    const text = await res.text();
    if (text) {
      try {
        const parsed = JSON.parse(text) as { error?: string; message?: string };
        if (parsed.error) message = parsed.error;
        else if (parsed.message) message = parsed.message;
        else message = text.slice(0, 200);
      } catch {
        message = text.slice(0, 200);
      }
    }
  } catch {
    // keep the status text
  }
  return new ApiError(res.status, message);
}

async function readJson<T>(res: Response): Promise<T> {
  try {
    return (await res.json()) as T;
  } catch (error) {
    if (error instanceof Error && error.name === 'AbortError') throw error;
    throw new ApiError(res.status, 'Collector returned an invalid response');
  }
}

async function requestJson<T>(
  path: string,
  query?: Record<string, string | number | boolean | null | undefined>,
  signal?: AbortSignal,
): Promise<T> {
  const res = await fetch(buildUrl(path, query), {
    signal,
    headers: { Accept: 'application/json' },
  });
  if (!res.ok) throw await errorFromResponse(res);
  contactSink?.();
  const data = await readJson<T>(res);
  const at = (data as { at?: unknown } | null)?.at;
  if (typeof at === 'string') atSink?.(at);
  return data;
}

async function requestPage<T>(
  path: string,
  query: Record<string, string | number | boolean | null | undefined>,
  signal?: AbortSignal,
): Promise<PageResult<T>> {
  const res = await fetch(buildUrl(path, query), {
    signal,
    headers: { Accept: 'application/json' },
  });
  if (!res.ok) throw await errorFromResponse(res);
  contactSink?.();
  const items = await readJson<T[]>(res);
  const header = res.headers.get('X-Total-Count');
  const parsed = header != null ? Number.parseInt(header, 10) : NaN;
  const total = Number.isFinite(parsed) ? parsed : items.length;
  return { items: Array.isArray(items) ? items : [], total };
}

/** Fetches every page of a list endpoint (skip/limit + X-Total-Count). */
async function fetchAll<T>(
  path: string,
  query: Record<string, string | number | boolean | null | undefined>,
  signal?: AbortSignal,
  pageSize = 1000,
): Promise<T[]> {
  const out: T[] = [];
  let skip = 0;
  for (;;) {
    const page = await requestPage<T>(path, { ...query, limit: pageSize, skip }, signal);
    out.push(...page.items);
    skip += page.items.length;
    if (page.items.length === 0 || skip >= page.total) break;
    // Safety valve against a backend that ignores skip.
    if (out.length > 100_000) break;
  }
  return out;
}

export interface IncidentsQuery {
  since?: string;
  until?: string;
  target_id?: string;
  kind?: 'probe' | 'container';
}

export interface TimelineQuery {
  since?: string;
  slot?: string;
  target_id?: string;
}

export interface LatencyQuery {
  since?: string;
  bucket?: string;
  target_id?: string;
  group?: 'target' | 'all';
}

export interface DailyQuery {
  days?: number;
  tz?: string;
  target_id?: string;
}

function browserTimeZone(): string {
  try {
    return Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC';
  } catch {
    return 'UTC';
  }
}

export const api = {
  status(signal?: AbortSignal): Promise<StatusResponse> {
    return requestJson<StatusResponse>('/v1/api/status', undefined, signal);
  },

  incidents(q: IncidentsQuery = {}, signal?: AbortSignal): Promise<IncidentsResponse> {
    return requestJson<IncidentsResponse>('/v1/api/incidents', { ...q }, signal);
  },

  timeline(q: TimelineQuery = {}, signal?: AbortSignal): Promise<Timeline> {
    return requestJson<Timeline>('/v1/api/timeline', { since: '24h', slot: '30m', ...q }, signal);
  },

  latency(q: LatencyQuery = {}, signal?: AbortSignal): Promise<LatencySeries> {
    return requestJson<LatencySeries>('/v1/api/latency', { since: '24h', bucket: '15m', ...q }, signal);
  },

  uptimeDaily(q: DailyQuery = {}, signal?: AbortSignal): Promise<DailyResponse> {
    return requestJson<DailyResponse>(
      '/v1/api/uptime/daily',
      { days: 7, tz: browserTimeZone(), ...q },
      signal,
    );
  },

  async probes(targetId: string, limit = 60, signal?: AbortSignal): Promise<ProbeRow[]> {
    const rows = await requestJson<ProbeRow[]>(
      '/v1/api/probes',
      { target_id: targetId, limit },
      signal,
    );
    const sorted = [...rows].sort((a, b) => {
      const bt = Date.parse(b.created_at) - Date.parse(a.created_at);
      return bt || b.id - a.id;
    });
    // Old collector ignores limit for target_id queries; take the newest N.
    return sorted.slice(0, limit);
  },

  /**
   * The collector returns every stored event of a target (oldest first) on this
   * route; the page slices 50 at a time. Sort newest first here so every caller
   * sees the Docker order regardless of the backend's SQL ordering.
   */
  async events(targetId: string, signal?: AbortSignal): Promise<EventRow[]> {
    const res = await fetch(buildUrl('/v1/api/events', { target_id: targetId }), {
      signal,
      headers: { Accept: 'application/json' },
    });
    if (!res.ok) throw await errorFromResponse(res);
    contactSink?.();
    const items = (await res.json()) as EventRow[];
    return [...items].sort((a, b) => {
      const bt = Date.parse(b.created_at) - Date.parse(a.created_at);
      return bt || b.id - a.id;
    });
  },

  async alerts(signal?: AbortSignal): Promise<AlertRow[]> {
    const rows = await fetchAll<AlertRow>('/v1/api/alerts', { order: 'desc' }, signal);
    return rows.sort((a, b) => {
      const bt = Date.parse(b.created_at) - Date.parse(a.created_at);
      return bt || b.id - a.id;
    });
  },

  async logMatches(
    q: { since?: string; target_id?: string } = {},
    signal?: AbortSignal,
  ): Promise<LogMatchRow[]> {
    const rows = await fetchAll<LogMatchRow>('/v1/api/log-matches', { order: 'desc', ...q }, signal);
    return rows.sort((a, b) => {
      const bt = Date.parse(b.created_at) - Date.parse(a.created_at);
      return bt || b.id - a.id;
    });
  },

  host(signal?: AbortSignal): Promise<HostSnapshot> {
    return requestJson<HostSnapshot>('/v1/api/host', undefined, signal);
  },

  settings(signal?: AbortSignal): Promise<Settings> {
    return requestJson<Settings>('/v1/api/settings', undefined, signal);
  },

  targets(signal?: AbortSignal): Promise<TargetRow[]> {
    return requestJson<TargetRow[]>('/v1/api/targets', { limit: 5000 }, signal);
  },

  /** Cheap read used to decide whether the REST fallback is available. */
  ping(signal?: AbortSignal): Promise<void> {
    return requestJson<unknown>('/v1/api/settings', undefined, signal).then(() => undefined);
  },

  async createTarget(name: string, source: string, signal?: AbortSignal): Promise<void> {
    const res = await fetch('/v1/api/targets', {
      method: 'POST',
      signal,
      headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
      body: JSON.stringify({ name, source, target_type: 'probe' }),
    });
    if (res.status === 201 || res.status === 200) {
      contactSink?.();
      return;
    }
    if (res.status === 409) throw new ApiError(409, 'This URL is already monitored');
    if (res.status === 400) {
      let reason = 'The collector rejected this target';
      try {
        const body = (await res.json()) as { error?: string };
        if (body.error) reason = body.error;
      } catch {
        // default text
      }
      throw new ApiError(400, reason);
    }
    throw await errorFromResponse(res);
  },

  async deleteTarget(id: string, signal?: AbortSignal): Promise<void> {
    const res = await fetch(`/v1/api/targets/${encodeURIComponent(id)}`, {
      method: 'DELETE',
      signal,
      headers: { Accept: 'application/json' },
    });
    if (res.status === 204 || res.status === 200 || res.status === 404) {
      contactSink?.();
      return;
    }
    throw await errorFromResponse(res);
  },
};

export type { Incident };
