import {
  agoLabel,
  clock,
  dayKey,
  dayMonth,
  dayStartFromKey,
  elapsedLong,
  fmtNum,
  plural,
  toMs,
  uptimePercent,
  weekdayShort,
} from '../format';
import {
  SEV,
  severityName,
  type AlertRow,
  type Incident,
  type LogMatchRow,
  type Settings,
  type Slot,
  type TargetStatus,
} from '../types';

export const DAY_MS = 24 * 60 * 60 * 1000;
export const HOUR_MS = 60 * 60 * 1000;

export interface UptimeItem {
  target: TargetStatus;
  percent: string | null;
  p95: string | null;
  caption: string;
  tone: 'ok' | 'warn' | 'down' | 'idle';
  hadFailures: number;
  checks: number;
}

function closedIncidentFor(incidents: Incident[] | undefined, t: TargetStatus): Incident | null {
  if (!incidents) return null;
  let latest: Incident | null = null;
  for (const inc of incidents) {
    if (inc.target_id !== t.id || inc.kind !== 'probe' || inc.planned) continue;
    if (inc.state !== 'closed' || !inc.ended_at) continue;
    const end = toMs(inc.ended_at);
    if (end == null) continue;
    if (!latest || end > (toMs(latest.ended_at) ?? 0)) latest = inc;
  }
  return latest;
}

export function uptimeItem(
  t: TargetStatus,
  now: number,
  incidents?: Incident[],
): UptimeItem {
  const p = t.probe;
  const checks = p?.checks_24h ?? 0;
  const successes = p?.successes_24h ?? 0;
  const failed = Math.max(0, checks - successes);
  const percent = uptimePercent(checks, successes);
  const p95 = t.status === 'down' ? '—' : p?.p95_24h_ms != null ? `${Math.round(p.p95_24h_ms)} ms` : '—';
  let caption: string;
  let tone: UptimeItem['tone'];
  if (t.status === 'down') {
    const since = toMs(t.status_since) ?? now;
    caption = `down ${elapsedLong((now - since) / 1000)}`;
    tone = 'down';
  } else if (checks === 0) {
    caption = 'waiting for first check';
    tone = 'idle';
  } else {
    const closed = closedIncidentFor(incidents, t);
    const ended = toMs(closed?.ended_at);
    if (ended != null && now - ended <= HOUR_MS) {
      caption = `back up ${clock(ended)}`;
      tone = 'ok';
    } else if (failed > 0) {
      caption = plural(failed, 'failed check');
      tone = 'warn';
    } else {
      caption = 'all passed';
      tone = 'ok';
    }
  }
  return {
    target: t,
    percent,
    p95,
    caption,
    tone,
    hadFailures: failed,
    checks,
  };
}

export function sortUptimeTargets(
  targets: TargetStatus[],
  now: number,
  incidents?: Incident[],
): UptimeItem[] {
  const items = targets.filter((t) => t.kind === 'probe').map((t) => uptimeItem(t, now, incidents));
  const rank = (item: UptimeItem): number => {
    if (item.tone === 'down') return 0;
    if (item.tone === 'warn') return 1;
    if (item.checks === 0) return 2;
    if (item.tone === 'ok' && item.caption.startsWith('back up')) return 3;
    return 4;
  };
  items.sort((a, b) => rank(a) - rank(b) || a.target.name.localeCompare(b.target.name));
  return items;
}

export interface ContainerSummaryItem {
  target: TargetStatus;
  name: string;
  image: string | null;
  reason: string;
  reasonTone: 'red' | 'amber' | 'neutral';
  quiet: boolean;
  featureRank: number;
  /** State pill for the Containers table (S03). */
  stateLabel: string;
  stateTone: 'idle' | 'amber' | 'red';
  /** Summary-list pill for Overview (S01/S02). */
  pillLabel: string;
  pillTone: 'idle' | 'amber' | 'red';
  checkDown: boolean;
}

export function containerSummaryItem(
  t: TargetStatus,
  probesByName: Map<string, TargetStatus>,
  now: number,
  incidents?: Incident[],
): ContainerSummaryItem {
  const c = t.container;
  const state = (c?.state ?? '').toLowerCase();
  const probe = probesByName.get(t.name);
  const checkDown = probe?.status === 'down';
  const noisyCount = c?.log_matches_24h ?? 0;
  const crashes = c?.crashes_15m ?? 0;
  const clears = toMs(c?.clears_at);
  const recovering =
    !c?.crash_loop && state === 'running' && crashes > 0 && (clears == null || clears > now);
  const exited = !recovering && !c?.crash_loop && state !== 'running' && (state === 'exited' || state === 'dead' || state === 'created' || state === 'paused' || t.status === 'down');
  const crashLoop = Boolean(c?.crash_loop);
  const noisy = noisyCount >= 3;

  const latestClosed = (() => {
    if (!incidents) return null;
    let best: Incident | null = null;
    for (const inc of incidents) {
      if (inc.target_id !== t.id || inc.kind !== 'container') continue;
      if (inc.state !== 'closed' || !inc.ended_at) continue;
      const end = toMs(inc.ended_at);
      if (end == null) continue;
      if (!best || end > (toMs(best.ended_at) ?? 0)) best = inc;
    }
    return best;
  })();

  const lastEventAt = toMs(c?.last_event_at);
  const crashAt =
    recovering && latestClosed && toMs(latestClosed.ended_at) != null && now - (toMs(latestClosed.ended_at) ?? 0) <= 15 * 60 * 1000
      ? toMs(latestClosed.started_at) ?? lastEventAt
      : lastEventAt;

  const noEvents = (state === '' || state === 'unknown') && (c?.last_event == null || c?.last_event === '');
  let reason = '';
  let reasonTone: ContainerSummaryItem['reasonTone'] = 'neutral';
  let featureRank = 5;
  let stateLabel = noEvents ? 'no events yet' : state === 'unknown' || state === '' ? 'unknown' : 'running';
  let stateTone: ContainerSummaryItem['stateTone'] = 'idle';
  let pillLabel = state === 'unknown' || state === '' ? 'unknown' : 'running';
  let pillTone: ContainerSummaryItem['pillTone'] = 'idle';

  if (exited) {
    featureRank = 0;
    reason = c?.last_event_at ? `exited at ${clock(c.last_event_at)}` : 'exited';
    reasonTone = 'red';
    stateLabel = 'Exited';
    stateTone = 'red';
    pillLabel = 'exited';
    pillTone = 'red';
  } else if (crashLoop) {
    featureRank = 1;
    reason = c?.last_event_at ? `crash loop since ${clock(c.last_event_at)}` : 'crash loop';
    reasonTone = 'red';
    stateLabel = 'Crash loop';
    stateTone = 'red';
    pillLabel = 'crash loop';
    pillTone = 'red';
  } else if (recovering) {
    featureRank = 2;
    reason = crashAt != null ? `crashed at ${clock(crashAt)}` : 'recently crashed';
    reasonTone = 'amber';
    stateLabel = clears != null ? `Recovering · ${clock(clears)}` : 'Recovering';
    stateTone = 'amber';
    pillLabel = 'recovering';
    pillTone = 'amber';
  } else if (noisy) {
    featureRank = 3;
    reason = `${plural(noisyCount, 'log match', 'log matches')} in 24 h`;
    reasonTone = 'amber';
    stateLabel = state === 'running' ? 'running' : stateLabel;
    pillLabel = 'noisy logs';
    pillTone = 'amber';
  } else if (checkDown) {
    featureRank = 4;
    reason = 'its check is down';
    reasonTone = 'red';
  } else if (noEvents) {
    reason = '';
  }

  // A noisy container is still running in Docker; the table pill reflects
  // Docker state unless crashed/recovering/exited above.
  if (noisy && !exited && !crashLoop && !recovering) {
    stateLabel = state === 'running' ? 'running' : state || 'running';
    stateTone = 'idle';
  }
  if (checkDown && !exited && !crashLoop && !recovering && !noisy) {
    pillLabel = state === 'running' ? 'running' : state || 'running';
    pillTone = 'idle';
  }

  return {
    target: t,
    name: t.name,
    image: c?.image ?? null,
    reason,
    reasonTone,
    quiet: reason === '',
    featureRank,
    stateLabel,
    stateTone,
    pillLabel,
    pillTone,
    checkDown,
  };
}

export function sortContainers(
  targets: TargetStatus[],
  now: number,
  incidents?: Incident[],
): ContainerSummaryItem[] {
  const probesByName = new Map<string, TargetStatus>();
  for (const t of targets) if (t.kind === 'probe') probesByName.set(t.name, t);
  const items = targets
    .filter((t) => t.kind === 'container')
    .map((t) => containerSummaryItem(t, probesByName, now, incidents));
  items.sort(
    (a, b) =>
      a.featureRank - b.featureRank ||
      (a.quiet === b.quiet ? 0 : a.quiet ? 1 : -1) ||
      a.name.localeCompare(b.name),
  );
  return items;
}

export function containersSummary(items: ContainerSummaryItem[]): {
  rows: ContainerSummaryItem[];
  stack: { names: string[]; count: number; quietCount: number } | null;
} {
  const rows = items.slice(0, 4);
  const rest = items.slice(4);
  if (rest.length === 0) return { rows, stack: null };
  return {
    rows,
    stack: {
      names: rest.map((r) => r.name),
      count: rest.length,
      quietCount: rest.filter((r) => r.quiet).length,
    },
  };
}

export function probesNote(settings: Settings | null | undefined): string {
  const bits: string[] = [];
  if (settings?.probe_interval_s) bits.push(`HTTP checks every ${settings.probe_interval_s} s`);
  else bits.push('HTTP checks');
  if (settings?.failure_threshold) bits.push(`down after ${settings.failure_threshold} failures in a row`);
  return bits.join(' · ');
}

export function containersNote(containers: TargetStatus[], settings: Settings | null | undefined): string {
  const tail = settings?.retention_s ? '' : '';
  return `${containers.length} with argus.monitor=true · problems first${tail}`;
}

export function targetsById(targets: TargetStatus[]): Map<string, TargetStatus> {
  return new Map(targets.map((t) => [t.id, t]));
}

export function recentAlerts(alerts: AlertRow[], now: number): AlertRow[] {
  return alerts
    .filter((a) => {
      const at = toMs(a.created_at);
      return at != null && at <= now && now - at <= DAY_MS && a.severity <= SEV.warning;
    })
    .sort((a, b) => (toMs(b.created_at) ?? 0) - (toMs(a.created_at) ?? 0));
}

export function alertSource(
  a: AlertRow,
  targets: Map<string, TargetStatus>,
): 'uptime' | 'container' | 'host' | 'logs' {
  if (a.target_id == null) return 'host';
  if (/log line matched/i.test(a.details)) return 'logs';
  const t = targets.get(a.target_id);
  if (!t) return 'uptime';
  return t.kind === 'container' ? 'container' : 'uptime';
}

export function alertSourceName(
  a: AlertRow,
  targets: Map<string, TargetStatus>,
  hostName: string,
  source = alertSource(a, targets),
): string {
  if (source === 'host') return hostName || 'host';
  const t = a.target_id ? targets.get(a.target_id) : null;
  return t?.name ?? (a.target_id ? a.target_id : hostName || 'host');
}

export function deliveryStatus(
  status: string,
  createdAt: string,
  now: number,
): { label: string; tone: 'muted' | 'amber' | 'red' } {
  if (status === 'sent') return { label: 'Sent', tone: 'muted' };
  if (status === 'cooldown') return { label: 'Muted · cooldown', tone: 'muted' };
  if (status === 'not_sent') {
    const at = toMs(createdAt);
    if (at != null && now - at > 2 * 60 * 1000) {
      return { label: 'Queued · Telegram unavailable', tone: 'red' };
    }
    return { label: 'Queued', tone: 'amber' };
  }
  return { label: status || '—', tone: 'muted' };
}

export function alertSummary(alerts: AlertRow[], now: number): {
  critical: number;
  error: number;
  warning: number;
  info: number;
} {
  const out = { critical: 0, error: 0, warning: 0, info: 0 };
  for (const a of alerts) {
    const at = toMs(a.created_at);
    if (at == null || at > now || now - at > DAY_MS) continue;
    switch (a.severity) {
      case SEV.critical:
        out.critical++;
        break;
      case SEV.error:
        out.error++;
        break;
      case SEV.warning:
        out.warning++;
        break;
      case SEV.info:
        out.info++;
        break;
      default:
        break;
    }
  }
  return out;
}

export interface AlertGroup {
  key: string;
  label: string;
  items: AlertRow[];
}

export function groupAlerts(items: AlertRow[], now: number): AlertGroup[] {
  const today = dayKey(now);
  const yesterday = dayKey(now - DAY_MS);
  const groups: AlertGroup[] = [];
  const lastHourCutoff = now - HOUR_MS;
  for (const a of items) {
    const at = toMs(a.created_at) ?? 0;
    let key: string;
    let label: string;
    if (at >= lastHourCutoff) {
      key = 'last-hour';
      label = 'Last hour';
    } else if (dayKey(at) === today) {
      key = 'today';
      label = 'Earlier today';
    } else if (dayKey(at) === yesterday) {
      key = 'yesterday';
      label = 'Yesterday';
    } else {
      const day = dayStartFromKey(dayKey(at));
      key = `day-${dayKey(at)}`;
      label = `${weekdayShort(day)}, ${dayMonth(day)}`;
    }
    let group = groups[groups.length - 1];
    if (!group || group.key !== key) {
      group = { key, label, items: [] };
      groups.push(group);
    }
    group.items.push(a);
  }
  return groups;
}

export function severityWord(level: number): string {
  return severityName(level).toUpperCase();
}

export interface LogBucket {
  start: number;
  end: number;
  count: number;
  worst: number | null;
}

export function logMatchBuckets(
  matches: LogMatchRow[],
  rangeMs: number,
  now: number,
): LogBucket[] {
  const count = rangeMs <= DAY_MS ? 24 : rangeMs <= 7 * DAY_MS ? 28 : 14;
  const bucketMs = rangeMs / count;
  const start = now - rangeMs;
  const out: LogBucket[] = Array.from({ length: count }, (_, i) => ({
    start: start + i * bucketMs,
    end: start + (i + 1) * bucketMs,
    count: 0,
    worst: null,
  }));
  for (const m of matches) {
    const at = toMs(m.created_at);
    if (at == null || at < start || at > now) continue;
    let idx = Math.floor((at - start) / bucketMs);
    if (idx >= count) idx = count - 1;
    if (idx < 0) idx = 0;
    const b = out[idx]!;
    b.count++;
    if (b.worst == null || m.severity < b.worst) b.worst = m.severity;
  }
  return out;
}

export interface RuleGroup {
  key: string;
  targetId: string;
  targetName: string;
  message: string;
  severity: number;
  count: number;
  lastAt: number | null;
}

export function groupLogMatches(
  matches: LogMatchRow[],
  targets: Map<string, TargetStatus>,
  now: number,
): RuleGroup[] {
  const map = new Map<string, RuleGroup>();
  for (const m of matches) {
    const at = toMs(m.created_at);
    if (at == null || at > now || now - at > DAY_MS) continue;
    const key = `${m.target_id}\u0000${m.message}\u0000${m.severity}`;
    const existing = map.get(key);
    if (existing) {
      existing.count++;
      if (existing.lastAt == null || at > existing.lastAt) existing.lastAt = at;
    } else {
      map.set(key, {
        key,
        targetId: m.target_id,
        targetName: targets.get(m.target_id)?.name ?? m.target_id,
        message: m.message,
        severity: m.severity,
        count: 1,
        lastAt: at,
      });
    }
  }
  return [...map.values()].sort((a, b) => a.severity - b.severity || b.count - a.count || a.targetName.localeCompare(b.targetName));
}

export function timelineHours(slots: Slot[], slotS: number): {
  quiet: number;
  warning: number;
  down: number;
  noData: number;
} {
  let quiet = 0;
  let warning = 0;
  let down = 0;
  let noData = 0;
  for (const s of slots) {
    switch (s) {
      case 'outage':
        down++;
        break;
      case 'failed':
        warning++;
        break;
      case 'no_data':
        noData++;
        break;
      case 'none':
        // Container "no events" is neither quiet nor data loss; it is not part of the uptime legend.
        break;
      default:
        // ok and planned are both "nothing happened to the app".
        quiet++;
        break;
    }
  }
  const h = slotS / 3600 || 0.5;
  return { quiet: quiet * h, warning: warning * h, down: down * h, noData: noData * h };
}

export function targetColorIndex(targets: TargetStatus[]): Map<string, number> {
  const sorted = [...targets].sort(
    (a, b) => (toMs(a.created_at) ?? 0) - (toMs(b.created_at) ?? 0) || a.name.localeCompare(b.name) || a.id.localeCompare(b.id),
  );
  const map = new Map<string, number>();
  sorted.forEach((t, i) => map.set(t.id, i));
  return map;
}

export function dayCellPercent(checks: number, successes: number): string | null {
  return uptimePercent(checks, successes);
}

export function fmtChecksCount(n: number): string {
  return fmtNum(n);
}

export function alertWindowLabel(range: '24h' | '7d' | '14d'): string {
  if (range === '24h') return '24 hours';
  if (range === '7d') return '7 days';
  return '14 days';
}

export { agoLabel };
