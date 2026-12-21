import { api, errorMessage, setApiSinks } from './api';
import { clock, elapsedLong, toMs } from './format';
import {
  buildAttention,
  type AttentionRow,
  type HostResolved,
} from './logic/attention';
import { nav } from './router.svelte';
import type { HostSnapshot, Settings, StatusResponse, TargetStatus } from './types';

export type ThemeMode = 'dark' | 'light' | 'system';
export type PopupsMode = 'problems' | 'off';
export type MotionMode = 'system' | 'reduced';
export type ConnectionPhase = 'connecting' | 'live' | 'polling' | 'reconnecting' | 'offline';
export type LiveEventType =
  | 'probes'
  | 'docker'
  | 'alert'
  | 'log_match'
  | 'target'
  | 'host'
  | 'poll'
  | 'sync'
  | 'refresh';

export interface LiveEvent {
  type: LiveEventType;
  data?: unknown;
}

export interface Notice {
  id: number;
  key: string;
  tone: 'red' | 'green' | 'amber';
  title: string;
  sub: string;
  href?: string;
  actionLabel?: string;
  onAction?: () => void;
  expiresAt: number | null;
  paused: boolean;
  remainingMs: number | null;
  createdAt: number;
}

export interface ConnectionState {
  phase: ConnectionPhase;
  mode: 'stream' | 'polling';
  lastDataAt: number | null;
  lastContactAt: number | null;
  lastMessageAt: number | null;
  reconnects: number;
  attempt: number;
  nextRetryAt: number | null;
  offlineSince: number | null;
  lastPollAt: number;
  silentProbeAt: number | null;
}

const THEME_KEY = 'argus:theme';
const POPUPS_KEY = 'argus:popups';
const MOTION_KEY = 'argus:motion';

function readStorage(key: string): string | null {
  try {
    return localStorage.getItem(key);
  } catch {
    return null;
  }
}

function writeStorage(key: string, value: string | null): void {
  try {
    if (value == null) localStorage.removeItem(key);
    else localStorage.setItem(key, value);
  } catch {
    // private mode: the choice just won't survive a reload
  }
}

const SLOW_AFTER_MS = 35_000;
const OFFLINE_AFTER_MS = 120_000;
const POLL_INTERVAL_MS = 10_000;
const SILENT_STREAM_RETRY_MS = 300_000;
const RETRY_DELAYS = [1000, 2000, 5000, 10_000, 30_000];

class ArgusStore {
  now = $state(Date.now());
  offset = 0;

  theme = $state<ThemeMode>('dark');
  resolvedTheme = $state<'dark' | 'light'>('dark');
  popups = $state<PopupsMode>('problems');
  motion = $state<MotionMode>('system');

  status = $state<{ data: StatusResponse | null; error: string | null; loading: boolean; loaded: boolean }>({
    data: null,
    error: null,
    loading: false,
    loaded: false,
  });
  host = $state<HostSnapshot | null>(null);
  hostError = $state<string | null>(null);
  hostLoading = $state(false);
  settings = $state<Settings | null>(null);
  settingsError = $state<string | null>(null);
  settingsLoading = $state(false);
  settingsLoaded = $state(false);
  hostResolved = $state<HostResolved[]>([]);

  connection = $state<ConnectionState>({
    phase: 'connecting',
    mode: 'stream',
    lastDataAt: null,
    lastContactAt: null,
    lastMessageAt: null,
    reconnects: 0,
    attempt: 0,
    nextRetryAt: null,
    offlineSince: null,
    lastPollAt: 0,
    silentProbeAt: null,
  });

  notices = $state<Notice[]>([]);
  navRedCount = $state(0);

  #started = false;
  #listeners = new Set<(ev: LiveEvent) => void>();
  #statusSeq = 0;
  #statusRefreshTimer: ReturnType<typeof setTimeout> | null = null;
  #es: EventSource | null = null;
  #reconnectTimer: ReturnType<typeof setTimeout> | null = null;
  #tickTimer: ReturnType<typeof setInterval> | null = null;
  #everLive = false;
  #silentProbe = false;
  #prevActive = new Map<string, { row: AttentionRow; firstSeen: number }>();
  #prevTargetIds = new Set<string>();
  #problemsStarted = false;
  #hostReady = false;
  #hiddenSummary = { down: 0, back: 0, warnings: 0 };
  #noticeSeq = 0;
  #visibilityHandler: (() => void) | null = null;
  #media: MediaQueryList | null = null;
  #mediaHandler: (() => void) | null = null;
  #redIconUrl: string | null = null;
  #faviconPending = false;
  #restoredPending = false;

  init(): void {
    if (this.#started || typeof window === 'undefined') return;
    this.#started = true;
    this.#loadPrefs();
    this.#applyTheme();
    this.offset = 0;
    this.now = Date.now();
    this.connection.lastContactAt = this.now;
    setApiSinks(
      () => this.noteContact(),
      (at) => this.noteAt(at),
    );

    this.#tickTimer = setInterval(() => this.#tick(), 1000);
    this.#visibilityHandler = () => this.#onVisibility();
    document.addEventListener('visibilitychange', this.#visibilityHandler);

    void this.loadSettings();
    void this.loadHost();
    void this.loadStatus();
    this.connectStream();
  }

  destroy(): void {
    if (!this.#started) return;
    this.#started = false;
    if (this.#tickTimer) clearInterval(this.#tickTimer);
    if (this.#reconnectTimer) clearTimeout(this.#reconnectTimer);
    if (this.#statusRefreshTimer) clearTimeout(this.#statusRefreshTimer);
    if (this.#visibilityHandler) document.removeEventListener('visibilitychange', this.#visibilityHandler);
    if (this.#media && this.#mediaHandler) this.#media.removeEventListener('change', this.#mediaHandler);
    this.#closeStream();
    setApiSinks(null, null);
  }

  // ---------------------------------------------------------------- prefs --

  #loadPrefs(): void {
    const storedTheme = readStorage(THEME_KEY);
    this.theme = storedTheme === 'light' || storedTheme === 'system' ? storedTheme : 'dark';
    const resolved = document.documentElement.getAttribute('data-theme');
    this.resolvedTheme = resolved === 'light' ? 'light' : 'dark';
    this.popups = readStorage(POPUPS_KEY) === 'off' ? 'off' : 'problems';
    this.motion = readStorage(MOTION_KEY) === 'reduced' ? 'reduced' : 'system';
    document.documentElement.setAttribute('data-motion', this.motion);
    this.#media = window.matchMedia('(prefers-color-scheme: dark)');
    this.#mediaHandler = () => this.#applyTheme();
    this.#media.addEventListener('change', this.#mediaHandler);
  }

  #applyTheme(): void {
    const root = document.documentElement;
    const resolved =
      this.theme === 'system' ? (window.matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light') : this.theme;
    this.resolvedTheme = resolved;
    root.setAttribute('data-theme', resolved);
    root.setAttribute('data-theme-mode', this.theme);
  }

  setTheme(mode: ThemeMode): void {
    this.theme = mode;
    writeStorage(THEME_KEY, mode === 'dark' ? null : mode);
    this.#applyTheme();
  }

  setPopups(mode: PopupsMode): void {
    this.popups = mode;
    writeStorage(POPUPS_KEY, mode);
  }

  setMotion(mode: MotionMode): void {
    this.motion = mode;
    writeStorage(MOTION_KEY, mode === 'system' ? null : mode);
    document.documentElement.setAttribute('data-motion', mode);
  }

  // --------------------------------------------------------------- timing --

  clockNow(): number {
    return Date.now() + this.offset;
  }

  noteAt(at: string): void {
    const ms = toMs(at);
    if (ms == null) return;
    this.offset = ms - Date.now();
    this.now = ms;
    this.noteContact(ms);
  }

  noteContact(dataAt?: number): void {
    const c = this.clockNow();
    this.connection.lastContactAt = c;
    this.connection.lastDataAt = dataAt ?? c;
    this.connection.offlineSince = null;
    if (this.connection.phase === 'offline') {
      this.#restoredPending = true;
      this.connection.phase = this.#es ? 'live' : this.connection.mode === 'polling' ? 'polling' : 'reconnecting';
    }
  }

  #tick(): void {
    const now = this.clockNow();
    this.now = now;

    if (
      this.connection.phase === 'live' &&
      this.connection.lastMessageAt != null &&
      now - this.connection.lastMessageAt > SLOW_AFTER_MS
    ) {
      // The stream stopped talking even though the socket may still be open.
      this.#closeStream();
      this.#onStreamFailure();
    }

    if (
      this.connection.phase !== 'offline' &&
      this.connection.lastContactAt != null &&
      now - this.connection.lastContactAt > OFFLINE_AFTER_MS
    ) {
      this.connection.phase = 'offline';
      this.connection.offlineSince = this.connection.lastDataAt ?? this.connection.lastContactAt;
    }

    if (
      this.connection.mode === 'polling' &&
      !document.hidden &&
      now - this.connection.lastPollAt >= POLL_INTERVAL_MS
    ) {
      this.#pollNow();
    }

    if (
      this.connection.mode === 'polling' &&
      this.connection.nextRetryAt != null &&
      now >= this.connection.nextRetryAt &&
      !this.#silentProbe
    ) {
      this.connection.nextRetryAt = null;
      this.#tryStreamSilently();
    }

    if (this.notices.length > 0) {
      let changed = false;
      const kept = this.notices.filter((n) => {
        if (n.paused || n.expiresAt == null) return true;
        if (now >= n.expiresAt) {
          changed = true;
          return false;
        }
        return true;
      });
      if (changed) this.notices = kept;
    }
  }

  #onVisibility(): void {
    if (document.hidden) return;
    const now = this.clockNow();
    if (this.#hiddenSummary.down || this.#hiddenSummary.back || this.#hiddenSummary.warnings) {
      const s = this.#hiddenSummary;
      const bits: string[] = [];
      if (s.down) bits.push(`${s.down} went down`);
      if (s.back) bits.push(`${s.back} came back`);
      if (s.warnings) bits.push(`${s.warnings} new ${s.warnings === 1 ? 'warning' : 'warnings'}`);
      if (this.popups === 'problems' && nav.path !== '/') {
        this.addNotice({
          key: 'hidden-summary',
          tone: s.down > 0 ? 'red' : 'amber',
          title: 'While this tab was hidden',
          sub: bits.join(', '),
          actionLabel: 'Overview',
          href: '/',
          ttlMs: 20_000,
        });
      }
      this.#hiddenSummary = { down: 0, back: 0, warnings: 0 };
    }
    void this.loadStatus();
    void this.loadHost();
    if (this.connection.mode === 'polling') {
      this.connection.lastPollAt = now;
    } else if (!this.#es) {
      this.retryNow();
    }
    this.emit({ type: 'refresh' });
  }

  // ------------------------------------------------------------ data loads --

  async loadSettings(): Promise<void> {
    this.settingsLoading = true;
    this.settingsError = null;
    try {
      this.settings = await api.settings();
    } catch (error) {
      this.settingsError = errorMessage(error);
    } finally {
      this.settingsLoading = false;
      this.settingsLoaded = true;
    }
  }

  async loadStatus(): Promise<void> {
    const seq = ++this.#statusSeq;
    this.status.loading = true;
    try {
      const data = await api.status();
      if (seq !== this.#statusSeq) return;
      this.status.data = data;
      this.status.error = null;
      this.status.loaded = true;
      this.noteAt(data.at);
      this.evaluateProblems();
    } catch (error) {
      if (seq !== this.#statusSeq) return;
      this.status.error = errorMessage(error);
    } finally {
      if (seq === this.#statusSeq) this.status.loading = false;
    }
  }

  async loadHost(): Promise<void> {
    this.hostLoading = true;
    try {
      const snapshot = await api.host();
      this.hostError = null;
      this.applyHostSnapshot(snapshot);
    } catch (error) {
      this.hostError = errorMessage(error);
    } finally {
      this.hostLoading = false;
      this.#hostReady = true;
    }
    this.evaluateProblems();
  }

  applyHostSnapshot(snapshot: HostSnapshot): void {
    const now = this.clockNow();
    if (this.host) {
      const next: HostResolved[] = [...this.hostResolved];
      for (const metric of ['memory', 'disk'] as const) {
        const prev = this.host[metric]?.level;
        const level = snapshot[metric]?.level;
        if ((prev === 'warning' || prev === 'critical') && level === 'ok') {
          const filtered = next.filter((r) => r.metric !== metric);
          filtered.push({ metric, from: prev, at: now });
          next.splice(0, next.length, ...filtered);
        } else if (level === 'warning' || level === 'critical') {
          const filtered = next.filter((r) => r.metric !== metric);
          if (filtered.length !== next.length) next.splice(0, next.length, ...filtered);
        }
      }
      this.hostResolved = next;
    }
    this.host = snapshot;
  }

  scheduleStatusRefresh(): void {
    if (this.#statusRefreshTimer) clearTimeout(this.#statusRefreshTimer);
    this.#statusRefreshTimer = setTimeout(() => {
      this.#statusRefreshTimer = null;
      void this.loadStatus();
    }, 300);
  }

  async refreshNow(): Promise<void> {
    await Promise.all([this.loadStatus(), this.loadHost()]);
  }

  // --------------------------------------------------------------- stream --

  onLive(handler: (ev: LiveEvent) => void): () => void {
    this.#listeners.add(handler);
    return () => {
      this.#listeners.delete(handler);
    };
  }

  emit(ev: LiveEvent): void {
    for (const fn of [...this.#listeners]) fn(ev);
  }

  #closeStream(): void {
    if (this.#es) {
      const es = this.#es;
      this.#es = null;
      es.onopen = null;
      es.onerror = null;
      es.close();
    }
  }

  connectStream(): void {
    if (typeof EventSource === 'undefined') {
      this.#enterPolling();
      return;
    }
    this.#closeStream();
    if (this.#reconnectTimer) {
      clearTimeout(this.#reconnectTimer);
      this.#reconnectTimer = null;
    }
    let es: EventSource;
    try {
      es = new EventSource('/v1/api/stream');
    } catch {
      this.#onStreamFailure();
      return;
    }
    this.#es = es;
    es.onopen = () => {
      if (this.#es !== es) return;
      const wasSilent = this.#silentProbe;
      this.#silentProbe = false;
      this.connection.attempt = 0;
      this.connection.mode = 'stream';
      this.connection.phase = 'live';
      this.connection.nextRetryAt = null;
      this.connection.offlineSince = null;
      this.connection.lastMessageAt = this.clockNow();
      this.noteContact();
      const reconnect = this.#everLive || wasSilent;
      this.#everLive = true;
      if (reconnect) {
        void this.loadStatus();
        void this.loadHost();
        this.emit({ type: 'sync' });
      }
    };
    const types = ['probes', 'docker', 'alert', 'log_match', 'target', 'host'] as const;
    for (const type of types) {
      es.addEventListener(type, (event) => this.#onStreamEvent(type, event as MessageEvent));
    }
    es.onerror = () => {
      if (this.#es !== es) return;
      this.#closeStream();
      this.#onStreamFailure();
    };
  }

  #onStreamEvent(type: LiveEventType, event: MessageEvent): void {
    const now = this.clockNow();
    this.connection.lastMessageAt = now;
    this.noteContact();
    let payload: unknown = undefined;
    if (typeof event.data === 'string' && event.data.length > 0) {
      try {
        payload = JSON.parse(event.data);
      } catch {
        payload = undefined;
      }
    }
    if (type === 'host' && payload && typeof payload === 'object') {
      this.applyHostSnapshot(payload as HostSnapshot);
      this.evaluateProblems();
    }
    this.emit({ type, data: payload });
    if (type !== 'host') this.scheduleStatusRefresh();
  }

  #onStreamFailure(): void {
    if (this.#silentProbe) {
      this.#silentProbe = false;
      this.connection.nextRetryAt = this.clockNow() + SILENT_STREAM_RETRY_MS;
      return;
    }
    const now = this.clockNow();
    this.connection.attempt += 1;
    this.connection.reconnects += 1;
    const attempt = this.connection.attempt;
    if (attempt >= 3) {
      void this.#probeRestFallback(attempt);
      return;
    }
    this.#scheduleReconnect(attempt, now);
  }

  async #probeRestFallback(attempt: number): Promise<void> {
    try {
      await api.ping();
      this.#enterPolling();
    } catch {
      const now = this.clockNow();
      this.#scheduleReconnect(attempt, now);
    }
  }

  #scheduleReconnect(attempt: number, now: number): void {
    if (this.#reconnectTimer) clearTimeout(this.#reconnectTimer);
    const delay = RETRY_DELAYS[Math.min(Math.max(attempt - 1, 0), RETRY_DELAYS.length - 1)]!;
    this.connection.nextRetryAt = now + delay;
    if (this.connection.phase !== 'offline') this.connection.phase = 'reconnecting';
    this.#reconnectTimer = setTimeout(() => {
      this.#reconnectTimer = null;
      this.connection.nextRetryAt = null;
      this.connectStream();
    }, delay);
  }

  #enterPolling(): void {
    const now = this.clockNow();
    this.connection.mode = 'polling';
    this.connection.phase = 'polling';
    this.connection.nextRetryAt = now + SILENT_STREAM_RETRY_MS;
    this.connection.attempt = 0;
    this.connection.lastPollAt = now;
    this.#closeStream();
    if (this.#reconnectTimer) {
      clearTimeout(this.#reconnectTimer);
      this.#reconnectTimer = null;
    }
    this.#pollNow();
    this.emit({ type: 'refresh' });
  }

  #tryStreamSilently(): void {
    if (typeof EventSource === 'undefined') {
      this.connection.nextRetryAt = this.clockNow() + SILENT_STREAM_RETRY_MS;
      return;
    }
    this.#silentProbe = true;
    this.#closeStream();
    let es: EventSource;
    try {
      es = new EventSource('/v1/api/stream');
    } catch {
      this.#silentProbe = false;
      this.connection.nextRetryAt = this.clockNow() + SILENT_STREAM_RETRY_MS;
      return;
    }
    this.#es = es;
    es.onopen = () => {
      if (this.#es !== es) return;
      this.#silentProbe = false;
      this.connection.attempt = 0;
      this.connection.mode = 'stream';
      this.connection.phase = 'live';
      this.connection.nextRetryAt = null;
      this.connection.lastMessageAt = this.clockNow();
      this.noteContact();
      void this.loadStatus();
      void this.loadHost();
      this.emit({ type: 'sync' });
    };
    const types = ['probes', 'docker', 'alert', 'log_match', 'target', 'host'] as const;
    for (const type of types) {
      es.addEventListener(type, (event) => this.#onStreamEvent(type, event as MessageEvent));
    }
    es.onerror = () => {
      if (this.#es !== es) return;
      this.#closeStream();
      this.#onStreamFailure();
    };
  }

  #pollNow(): void {
    const now = this.clockNow();
    this.connection.lastPollAt = now;
    if (this.connection.phase === 'polling') void this.loadStatus();
    void this.loadHost();
    this.emit({ type: 'poll' });
  }

  retryNow(): void {
    if (this.#reconnectTimer) {
      clearTimeout(this.#reconnectTimer);
      this.#reconnectTimer = null;
    }
    this.connection.attempt = 0;
    this.connection.nextRetryAt = null;
    if (this.connection.phase === 'offline' || this.connection.phase === 'reconnecting') {
      this.connection.phase = 'connecting';
    }
    void this.loadStatus();
    void this.loadHost();
    if (this.connection.mode === 'polling') {
      this.connection.phase = 'polling';
      this.#pollNow();
    }
    this.connectStream();
    this.emit({ type: 'refresh' });
  }

  // -------------------------------------------------------------- problems --

  evaluateProblems(): void {
    const targets: TargetStatus[] = this.status.data?.targets ?? [];
    const now = this.clockNow();
    const rows = buildAttention({
      targets,
      host: this.host,
      now,
      settings: this.settings,
      hostResolved: this.hostResolved,
    });
    const active = rows.filter((r) => r.tone !== 'green');
    const red = active.filter((r) => r.tone === 'red');
    this.navRedCount = red.length;
    this.#updateFavicon(red.length);

    const title =
      red.length === 0
        ? 'Argus'
        : red.length === 1
          ? `(1) ${red[0]!.headline} · Argus`
          : `(${red.length}) ${red.length} things need a look · Argus`;
    if (typeof document !== 'undefined') document.title = title;

    const activeMap = new Map<string, { row: AttentionRow; firstSeen: number }>();
    for (const row of active) {
      const prev = this.#prevActive.get(row.key);
      activeMap.set(row.key, { row, firstSeen: prev ? prev.firstSeen : now });
    }
    const currentIds = new Set(targets.map((t) => t.id));

    if (!this.status.loaded || !this.#hostReady) {
      // Initial load is not a change: wait until both first sources have settled.
      this.#prevActive = activeMap;
      this.#prevTargetIds = currentIds;
      return;
    }

    if (!this.#problemsStarted) {
      this.#problemsStarted = true;
      this.#prevActive = activeMap;
      this.#prevTargetIds = currentIds;
      return;
    }

    const onOverview = nav.path === '/';
    const popupsOn = this.popups === 'problems';
    const isHidden = typeof document !== 'undefined' && document.hidden;
    // Wait for the status refresh that follows reconnection so the diff sees the real changes.
    const restored = this.#restoredPending && !this.status.loading;
    if (restored) this.#restoredPending = false;
    const restoreCounts = { down: 0, back: 0, warnings: 0 };

    for (const [key, entry] of activeMap) {
      const prev = this.#prevActive.get(key);
      const row = entry.row;
      if (row.tone === 'red' && (!prev || prev.row.tone !== 'red')) {
        if (isHidden) {
          this.#hiddenSummary.down += 1;
        } else if (restored) {
          restoreCounts.down += 1;
        } else if (popupsOn && !onOverview) {
          this.addNotice({
            key: `problem:${key}`,
            tone: 'red',
            title: row.headline,
            sub: row.subtitle,
            actionLabel: row.action.label,
            href: row.action.href,
            ttlMs: 20_000,
          });
        }
      } else if (row.tone === 'amber' && !prev) {
        if (isHidden) this.#hiddenSummary.warnings += 1;
        else if (restored) restoreCounts.warnings += 1;
      }
    }

    for (const [key, prev] of this.#prevActive) {
      if (prev.row.tone !== 'red') continue;
      if (activeMap.has(key)) continue;
      // A deleted target leaves silently: there was no recovery to announce.
      const targetId = key.includes(':') ? key.slice(key.indexOf(':') + 1) : '';
      const isHost = key.startsWith('host:');
      if (!isHost && this.#prevTargetIds.has(targetId) && !currentIds.has(targetId)) continue;
      // Only announce recovery while the object still exists.
      if (!isHost && !currentIds.has(targetId)) continue;
      const wasDownS = Math.max(0, Math.round((now - prev.firstSeen) / 1000));
      if (isHidden) {
        this.#hiddenSummary.back += 1;
      } else if (restored) {
        restoreCounts.back += 1;
      } else if (popupsOn && !onOverview) {
        const metric = key.endsWith('memory') ? 'Memory' : 'Disk';
        const titleText = isHost ? `${metric} is back to normal` : `${prev.row.name} is back up`;
        this.addNotice({
          key: `problem:${key}`,
          tone: 'green',
          title: titleText,
          sub: `Was unavailable ${elapsedLong(wasDownS)}`,
          actionLabel: 'See the outage',
          href: '/history?tab=outages&range=24h',
          ttlMs: 8000,
        });
      }
    }

    if (
      restored &&
      popupsOn &&
      !onOverview &&
      !isHidden &&
      (restoreCounts.down || restoreCounts.back || restoreCounts.warnings)
    ) {
      const bits: string[] = [];
      if (restoreCounts.down) bits.push(`${restoreCounts.down} went down`);
      if (restoreCounts.back) bits.push(`${restoreCounts.back} came back`);
      if (restoreCounts.warnings) {
        bits.push(`${restoreCounts.warnings} new ${restoreCounts.warnings === 1 ? 'warning' : 'warnings'}`);
      }
      this.addNotice({
        key: 'connection-restored',
        tone: restoreCounts.down > 0 ? 'red' : 'amber',
        title: 'Connection restored',
        sub: bits.join(', '),
        actionLabel: 'Overview',
        href: '/',
        ttlMs: 20_000,
      });
    }

    this.#prevActive = activeMap;
    this.#prevTargetIds = currentIds;
  }

  // --------------------------------------------------------------- notices --

  addNotice(input: {
    key: string;
    tone: Notice['tone'];
    title: string;
    sub: string;
    href?: string;
    actionLabel?: string;
    onAction?: () => void;
    ttlMs?: number | null;
  }): void {
    const now = this.clockNow();
    const expiresAt = input.ttlMs == null ? null : now + input.ttlMs;
    const existing = this.notices.find((n) => n.key === input.key);
    if (existing) {
      this.notices = this.notices.map((n) =>
        n.id === existing.id
          ? {
              ...n,
              tone: input.tone,
              title: input.title,
              sub: input.sub,
              href: input.href,
              actionLabel: input.actionLabel,
              onAction: input.onAction,
              expiresAt,
              paused: false,
              remainingMs: null,
            }
          : n,
      );
      return;
    }
    const notice: Notice = {
      id: ++this.#noticeSeq,
      key: input.key,
      tone: input.tone,
      title: input.title,
      sub: input.sub,
      href: input.href,
      actionLabel: input.actionLabel,
      onAction: input.onAction,
      expiresAt,
      paused: false,
      remainingMs: null,
      createdAt: now,
    };
    this.notices = [notice, ...this.notices].slice(0, 3);
  }

  dismissNotice(id: number): void {
    this.notices = this.notices.filter((n) => n.id !== id);
  }

  pauseNotice(id: number): void {
    const now = this.clockNow();
    this.notices = this.notices.map((n) =>
      n.id === id && !n.paused
        ? { ...n, paused: true, remainingMs: n.expiresAt != null ? Math.max(0, n.expiresAt - now) : null }
        : n,
    );
  }

  resumeNotice(id: number): void {
    const now = this.clockNow();
    this.notices = this.notices.map((n) =>
      n.id === id && n.paused
        ? { ...n, paused: false, expiresAt: n.remainingMs != null ? now + n.remainingMs : n.expiresAt }
        : n,
    );
  }

  runNoticeAction(id: number): void {
    const notice = this.notices.find((n) => n.id === id);
    if (!notice?.onAction) return;
    const action = notice.onAction;
    this.dismissNotice(id);
    action();
  }

  #applyFavicon(red: boolean): void {
    if (typeof document === 'undefined') return;
    const link = document.querySelector<HTMLLinkElement>('link[rel="icon"]');
    if (!link) return;
    if (red && this.#redIconUrl) {
      link.href = this.#redIconUrl;

      return;
    }
    if (!red) link.href = '/img/argus-logo-128.png';
  }

  #updateFavicon(red: number): void {
    if (red === 0) {
      this.#applyFavicon(false);

      return;
    }
    if (this.#redIconUrl) {
      this.#applyFavicon(true);

      return;
    }
    if (this.#faviconPending || typeof Image === 'undefined') return;
    this.#faviconPending = true;
    const img = new Image();
    img.onload = () => {
      this.#faviconPending = false;
      const canvas = document.createElement('canvas');
      canvas.width = 64;
      canvas.height = 64;
      const ctx = canvas.getContext('2d');
      if (!ctx) return;
      ctx.drawImage(img, 0, 0, 64, 64);
      const styles = getComputedStyle(document.documentElement);
      ctx.beginPath();
      ctx.arc(50, 14, 12, 0, Math.PI * 2);
      ctx.fillStyle = styles.getPropertyValue('--down').trim() || '#F2695E';
      ctx.fill();
      ctx.lineWidth = 4;
      ctx.strokeStyle = styles.getPropertyValue('--surface').trim() || '#16171A';
      ctx.stroke();
      this.#redIconUrl = canvas.toDataURL('image/png');
      if (this.navRedCount > 0) this.#applyFavicon(true);
    };
    img.onerror = () => {
      this.#faviconPending = false;
    };
    img.src = '/img/argus-logo-128.png';
  }

  connectionLabel(): { text: string; tone: 'idle' | 'ok' | 'amber' | 'red' } {
    const c = this.connection;
    switch (c.phase) {
      case 'connecting':
        return { text: 'Connecting…', tone: 'idle' };
      case 'live':
        return { text: 'Live', tone: 'ok' };
      case 'polling': {
        const s = c.lastDataAt != null ? Math.max(0, Math.floor((this.now - c.lastDataAt) / 1000)) : 0;
        return { text: `Updated ${s} s ago`, tone: 'ok' };
      }
      case 'reconnecting': {
        const showing = c.lastDataAt != null ? ` · showing ${clock(c.lastDataAt, true)}` : '';
        return { text: `Reconnecting${showing}`, tone: 'amber' };
      }
      case 'offline': {
        const since = c.offlineSince ?? c.lastDataAt;
        return { text: since != null ? `Offline since ${clock(since)}` : 'Offline', tone: 'red' };
      }
    }
  }
}

export const store = new ArgusStore();
