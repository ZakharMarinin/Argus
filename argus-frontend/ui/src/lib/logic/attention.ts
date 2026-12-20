import {
  agoLabel,
  clock,
  elapsedLong,
  plural,
  toMs,
} from '../format';
import {
  SEV,
  type AlertRow,
  type HostSnapshot,
  type Incident,
  type LogMatchRow,
  type Settings,
  type TargetStatus,
} from '../types';

export type Tone = 'red' | 'amber' | 'green';

export type RowKind =
  | 'down'
  | 'exited'
  | 'crash_loop'
  | 'recovering'
  | 'noisy_logs'
  | 'host_critical'
  | 'host_warning'
  | 'back_up'
  | 'back_to_normal';

export interface RowAction {
  label: string;
  href: string;
}

export interface AttentionRow {
  key: string;
  tone: Tone;
  kind: RowKind;
  /** Ordering class inside a tone: unavailability, instability, host, logs. */
  group: number;
  object: string;
  objectKind: 'uptime' | 'container' | 'host' | 'logs';
  name: string;
  typeLabel: string;
  chip: string;
  subtitle: string;
  text: string;
  action: RowAction;
  headline: string;
  /** Milliseconds. For a resolved row this is the moment it ended. */
  since: number;
  sinceKnown: boolean;
  until: number | null;
  durationS: number | null;
}

export interface HostResolved {
  metric: 'memory' | 'disk';
  from: 'warning' | 'critical';
  at: number;
}

export interface AttentionInput {
  targets: TargetStatus[];
  host?: HostSnapshot | null;
  logMatches?: LogMatchRow[];
  incidents?: Incident[];
  alerts?: AlertRow[];
  now: number;
  settings?: Settings | null;
  hostSince?: Partial<Record<'memory' | 'disk', number>>;
  hostResolved?: HostResolved[];
}

const CRASH_WINDOW_MS = 15 * 60 * 1000;
const RESOLVED_TTL_MS = 10 * 60 * 1000;
const DAY_MS = 24 * 60 * 60 * 1000;

function targetIsRecovering(c: NonNullable<TargetStatus['container']>, now: number): boolean {
  if (c.crash_loop || c.state !== 'running') return false;
  const clears = toMs(c.clears_at);
  return c.crashes_15m > 0 && (clears == null || clears > now);
}

function containerExited(t: TargetStatus, now: number): boolean {
  const state = (t.container?.state ?? '').toLowerCase();
  if (state === 'running' || state === 'unknown' || state === 'no_events' || state === 'no events yet') return false;
  if (state === 'exited' || state === 'dead' || state === 'created' || state === 'paused') return true;
  return t.status === 'down';
}

function hostAlertSince(alerts: AlertRow[], metric: 'memory' | 'disk', now: number): number | null {
  const re = metric === 'memory' ? /memory/i : /disk/i;
  let latest: number | null = null;
  for (const a of alerts) {
    if (a.target_id != null) continue;
    if (a.severity > SEV.warning) continue;
    const at = toMs(a.created_at);
    if (at == null || at > now || now - at > DAY_MS) continue;
    if (!re.test(a.details)) continue;
    if (latest == null || at > latest) latest = at;
  }
  return latest;
}

function hostCandidates(input: AttentionInput): AttentionRow[] {
  const host = input.host;
  if (!host) return [];
  const now = input.now;
  const rows: AttentionRow[] = [];
  const hostname = host.hostname || 'host';
  const interval = input.settings?.host_interval_s;
  const sampleNote = interval ? `sampled every ${interval} s` : 'latest sample only';
  const warn = input.settings?.host_warning_pct;
  const crit = input.settings?.host_critical_pct;
  const consecutive = input.settings?.host_consecutive;

  const metric = (name: 'memory' | 'disk', m: HostSnapshot['memory']): void => {
    if (!m) return;
    const level = m.level;
    if (level !== 'warning' && level !== 'critical') return;
    const pct = Math.round(m.percent);
    const label = name === 'memory' ? 'Memory' : 'Disk';
    const tone: Tone = level === 'critical' ? 'red' : 'amber';
    const since = input.hostSince?.[name] ?? hostAlertSince(input.alerts ?? [], name, now);
    const sinceKnown = since != null;
    const sinceMs = since ?? now;
    const samples = consecutive != null ? ` for ${plural(consecutive, 'sample')} in a row` : '';
    let text: string;
    if (level === 'critical') {
      text =
        crit != null
          ? `At or above the ${crit}% critical threshold${samples}. Argus keeps only the latest sample.`
          : `At or above the critical threshold${samples}. Argus keeps only the latest sample.`;
    } else {
      const becomes = crit != null ? ` Becomes critical at ${crit}%.` : '';
      text =
        warn != null
          ? `Above the ${warn}% warning threshold${samples}.${becomes} Argus keeps only the latest sample.`
          : `Above the warning threshold${samples}.${becomes} Argus keeps only the latest sample.`;
    }
    rows.push({
      key: `host:${name}`,
      tone,
      kind: level === 'critical' ? 'host_critical' : 'host_warning',
      group: 2,
      object: `host:${name}`,
      objectKind: 'host',
      name: hostname,
      typeLabel: 'host',
      chip: `${label} ${pct}%`,
      subtitle: sinceKnown ? `since ${clock(sinceMs)} · ${sampleNote}` : `latest sample only · ${sampleNote}`,
      text,
      action: {
        label: 'Host alerts',
        href: `/alerts?source=host&severity=${level === 'critical' ? 'critical' : 'warning'}&range=24h`,
      },
      headline: `${label} is at ${pct}%`,
      since: sinceMs,
      sinceKnown,
      until: null,
      durationS: null,
    });
  };

  metric('memory', host.memory);
  metric('disk', host.disk);

  for (const resolved of input.hostResolved ?? []) {
    if (now - resolved.at > RESOLVED_TTL_MS || resolved.at > now) continue;
    const stillBad = rows.some((r) => r.key === `host:${resolved.metric}`);
    if (stillBad) continue;
    const label = resolved.metric === 'memory' ? 'Memory' : 'Disk';
    const leavesAt = resolved.at + RESOLVED_TTL_MS;
    rows.push({
      key: `host:${resolved.metric}`,
      tone: 'green',
      kind: 'back_to_normal',
      group: 2,
      object: `host:${resolved.metric}`,
      objectKind: 'host',
      name: hostname,
      typeLabel: 'host',
      chip: `Back to normal · ${agoLabel(resolved.at, now)}`,
      subtitle: `${clock(resolved.at)} · level is normal`,
      text: `Back below the ${resolved.from} threshold. This row leaves the list at ${clock(leavesAt)}, ten minutes after recovery.`,
      action: { label: 'Host alerts', href: '/alerts?source=host&range=24h' },
      headline: `${label} is back to normal`,
      since: resolved.at,
      sinceKnown: true,
      until: leavesAt,
      durationS: null,
    });
  }

  return rows;
}

function activeRowOf(input: AttentionInput): AttentionRow[] {
  const now = input.now;
  const rows: AttentionRow[] = [];
  const logMatches = input.logMatches ?? [];
  const incidents = input.incidents ?? [];
  const targets = input.targets;

  const probeByName = new Map<string, TargetStatus>();
  for (const t of targets) {
    if (t.kind === 'probe') probeByName.set(t.name, t);
  }
  const containerByName = new Map<string, TargetStatus>();
  for (const t of targets) {
    if (t.kind === 'container') containerByName.set(t.name, t);
  }

  const recentMatches = new Map<string, LogMatchRow[]>();
  for (const m of logMatches) {
    const at = toMs(m.created_at);
    if (at == null || at > now || now - at > DAY_MS) continue;
    const list = recentMatches.get(m.target_id) ?? [];
    list.push(m);
    recentMatches.set(m.target_id, list);
  }
  for (const list of recentMatches.values()) {
    list.sort((a, b) => (toMs(a.created_at) ?? 0) - (toMs(b.created_at) ?? 0));
  }

  const incidentsByTarget = new Map<string, Incident[]>();
  for (const inc of incidents) {
    const list = incidentsByTarget.get(inc.target_id) ?? [];
    list.push(inc);
    incidentsByTarget.set(inc.target_id, list);
  }
  for (const list of incidentsByTarget.values()) {
    list.sort((a, b) => (toMs(a.started_at) ?? 0) - (toMs(b.started_at) ?? 0));
  }

  for (const t of targets) {
    if (t.kind === 'probe') {
      if (t.status !== 'down') continue;
      const p = t.probe;
      const list = incidentsByTarget.get(t.id) ?? [];
      const open = [...list].reverse().find((i) => i.state === 'open');
      const since = toMs(open?.started_at) ?? toMs(t.status_since) ?? toMs(p?.first_checked_at_24h) ?? now;
      const sinceKnown = Boolean(open?.started_at || t.status_since || p?.first_checked_at_24h);
      const error = p?.last_error?.trim();
      const checkedUpTo = p?.last_checked_at ? clock(p.last_checked_at) : null;
      let text = `Every check since ${clock(since)} failed`;
      if (error) text += `: ${error}`;
      else if (checkedUpTo) text += ` (last check at ${checkedUpTo})`;
      text += '.';
      const sameContainer = containerByName.get(t.name);
      if (sameContainer && sameContainer.container?.state === 'running') {
        text += ' The container is running, so the app is stuck, not Docker.';
      }
      const recentFailures = list.filter((i) => (toMs(i.started_at) ?? 0) >= now - CRASH_WINDOW_MS).length;
      if (recentFailures >= 3) {
        text += ` Flapping: ${recentFailures} outages in 15 min.`;
      }
      rows.push({
        key: `uptime:${t.id}`,
        tone: 'red',
        kind: 'down',
        group: 0,
        object: `uptime:${t.id}`,
        objectKind: 'uptime',
        name: t.name,
        typeLabel: 'uptime',
        chip: `Down · ${elapsedLong((now - since) / 1000)}`,
        subtitle: `since ${clock(since)} · first failed check`,
        text,
        action: { label: 'Open check', href: `/uptime/${encodeURIComponent(t.name)}` },
        headline: `${t.name} is down`,
        since,
        sinceKnown,
        until: null,
        durationS: null,
      });
      continue;
    }

    // Container
    const c = t.container;
    if (!c) continue;
    const list = incidentsByTarget.get(t.id) ?? [];
    const matches = recentMatches.get(t.id) ?? [];
    const noisyCount = Math.max(c.log_matches_24h ?? 0, matches.length);
    const noisy = noisyCount >= 3;
    const recovering = targetIsRecovering(c, now);
    const exited = containerExited(t, now);
    const crashLoop = Boolean(c.crash_loop);

    const chosen = crashLoop
      ? 'crash_loop'
      : exited
        ? 'exited'
        : recovering
          ? 'recovering'
          : noisy
            ? 'noisy_logs'
            : null;
    if (!chosen) continue;

    const appendNoisy = (text: string): string => {
      if (chosen !== 'noisy_logs' && noisy) {
        return `${text} …and ${plural(noisyCount, 'log match', 'log matches')} in 24 h.`;
      }
      return text;
    };

    if (chosen === 'crash_loop') {
      const since = toMs(c.last_event_at) ?? now;
      rows.push({
        key: `container:${t.id}`,
        tone: 'red',
        kind: 'crash_loop',
        group: 1,
        object: `container:${t.id}`,
        objectKind: 'container',
        name: t.name,
        typeLabel: 'container',
        chip: `Crash loop · ${plural(c.crashes_15m, 'crash', 'crashes')}`,
        subtitle: `since ${clock(since)} · ${c.crashes_15m} in 15 min`,
        text: `Crashed ${c.crashes_15m} times in the last 15 minutes and keeps restarting. ${plural(
          c.crashes_15m,
          'exit',
        )} in the window is a crash loop.`,
        action: { label: 'See exits', href: `/containers/${encodeURIComponent(t.name)}` },
        headline: `${t.name} is crash-looping`,
        since,
        sinceKnown: Boolean(c.last_event_at),
        until: null,
        durationS: null,
      });
      continue;
    }

    if (chosen === 'exited') {
      const open = [...list].reverse().find((i) => i.state !== 'closed' || i.ended_at == null);
      const since = toMs(open?.started_at) ?? toMs(c.last_event_at) ?? toMs(t.status_since) ?? now;
      const reason = open?.reason?.trim();
      const text = appendNoisy(
        `${reason ? `${reason} and nothing` : 'The container exited and nothing'} started it.`,
      );
      rows.push({
        key: `container:${t.id}`,
        tone: 'red',
        kind: 'exited',
        group: 0,
        object: `container:${t.id}`,
        objectKind: 'container',
        name: t.name,
        typeLabel: 'container',
        chip: `Exited · ${elapsedLong((now - since) / 1000)}`,
        subtitle: `since ${clock(since)} · last event ${c.last_event ?? '—'}`,
        text,
        action: { label: 'Open container', href: `/containers/${encodeURIComponent(t.name)}` },
        headline: `${t.name} is down`,
        since,
        sinceKnown: Boolean(open?.started_at || c.last_event_at || t.status_since),
        until: null,
        durationS: null,
      });
      continue;
    }

    if (chosen === 'recovering') {
      const clears = toMs(c.clears_at) ?? now + CRASH_WINDOW_MS;
      const latestClosed = [...list]
        .reverse()
        .find((i) => i.state === 'closed' && !i.planned && i.ended_at != null);
      const ended = toMs(latestClosed?.ended_at);
      const recentIncident =
        latestClosed && ended != null && now - ended <= CRASH_WINDOW_MS ? latestClosed : null;
      const since = toMs(recentIncident?.started_at) ?? toMs(c.last_event_at) ?? clears - CRASH_WINDOW_MS;
      let text: string;
      if (recentIncident && ended != null) {
        const reason = recentIncident.reason?.trim() || 'Exited';
        text = `${reason} at ${clock(since)} and was back at ${clock(ended)}. Clears at ${clock(
          clears,
        )} if it doesn't crash again.`;
      } else {
        text = `Crashed ${plural(
          c.crashes_15m,
          'time',
          'times',
        )} in the last 15 minutes and came back. Clears at ${clock(clears)} if it doesn't crash again.`;
      }
      rows.push({
        key: `container:${t.id}`,
        tone: 'amber',
        kind: 'recovering',
        group: 1,
        object: `container:${t.id}`,
        objectKind: 'container',
        name: t.name,
        typeLabel: 'container',
        chip: `Recovering · clears ${clock(clears)}`,
        subtitle: `since ${clock(since)} · ${plural(c.crashes_15m, 'crash', 'crashes')} in 15 min`,
        text: appendNoisy(text),
        action: { label: 'See what happened', href: `/containers/${encodeURIComponent(t.name)}` },
        headline: `${t.name} is recovering`,
        since,
        sinceKnown: true,
        until: null,
        durationS: null,
      });
      continue;
    }

    // noisy_logs
    const first = matches[0];
    const last = matches[matches.length - 1];
    const lastAt = toMs(last?.created_at);
    const firstAt = toMs(first?.created_at);
    const since = firstAt ?? now;
    const tone: Tone = noisyCount >= 5 ? 'red' : 'amber';
    rows.push({
      key: `container:${t.id}`,
      tone,
      kind: 'noisy_logs',
      group: 3,
      object: `container:${t.id}`,
      objectKind: 'logs',
      name: t.name,
      typeLabel: 'logs',
      chip: `${noisyCount} log matches · 24h`,
      subtitle: firstAt != null ? `since ${clock(firstAt)} · first match` : 'in the last 24 h',
      text: `Log lines matched ${noisyCount} times in 24 hours${
        lastAt != null ? `, last at ${clock(lastAt)}` : ''
      }. 3 or more matches in 24 hours put a container here.`,
      action: {
        label: 'Open matches',
        href: `/history?tab=logs&range=24h&target=${encodeURIComponent(t.name)}`,
      },
      headline: `${t.name} has noisy logs`,
      since,
      sinceKnown: firstAt != null,
      until: null,
      durationS: null,
    });
  }

  return rows;
}

function resolvedRows(input: AttentionInput, active: AttentionRow[]): AttentionRow[] {
  const now = input.now;
  const incidents = input.incidents ?? [];
  const activeKeys = new Set(active.map((r) => r.key));

  // Only the latest incident of each object may turn into a "Back up" row.
  const latestByTarget = new Map<string, Incident>();
  const byTarget = new Map<string, Incident[]>();
  for (const inc of incidents) {
    const list = byTarget.get(inc.target_id) ?? [];
    list.push(inc);
    byTarget.set(inc.target_id, list);
  }
  for (const [targetId, list] of byTarget) {
    list.sort((a, b) => (toMs(a.started_at) ?? 0) - (toMs(b.started_at) ?? 0));
    const latest = list[list.length - 1];
    if (latest) latestByTarget.set(targetId, latest);
  }

  const rows: AttentionRow[] = [];
  for (const [targetId, inc] of latestByTarget) {
    if (inc.state !== 'closed' || inc.planned || !inc.ended_at) continue;
    const ended = toMs(inc.ended_at);
    if (ended == null || ended > now || now - ended > RESOLVED_TTL_MS) continue;
    const key = `${inc.kind === 'probe' ? 'uptime' : 'container'}:${targetId}`;
    if (activeKeys.has(key)) continue;
    const started = toMs(inc.started_at) ?? ended;
    const durationS = inc.duration_s ?? Math.max(0, Math.round((ended - started) / 1000));
    const leavesAt = ended + RESOLVED_TTL_MS;
    const label = inc.kind === 'probe' ? 'uptime' : 'container';
    rows.push({
      key,
      tone: 'green',
      kind: 'back_up',
      group: 0,
      object: key,
      objectKind: label,
      name: inc.name,
      typeLabel: label,
      chip: `Back up · ${agoLabel(ended, now)}`,
      subtitle: `${clock(started)} → ${clock(ended)} · ${elapsedLong(durationS)}`,
      text: `Answering again after ${elapsedLong(
        durationS,
      )} down. This row leaves the list at ${clock(leavesAt)}, ten minutes after recovery.`,
      action: { label: 'See the outage', href: `/history?tab=outages&range=24h&target=${encodeURIComponent(inc.name)}` },
      headline: `${inc.name} is back up`,
      since: ended,
      sinceKnown: true,
      until: leavesAt,
      durationS,
    });
  }
  return rows;
}

export function buildAttention(input: AttentionInput): AttentionRow[] {
  const active = activeRowOf(input);
  const host = hostCandidates(input);
  const activeAll = [...active, ...host];
  const resolved = resolvedRows(input, activeAll);
  const now = input.now;
  // Drop expired green rows too.
  const validResolved = resolved.filter((r) => r.until == null || r.until > now);
  const rows = [...activeAll, ...validResolved];
  const colorOrder: Record<Tone, number> = { red: 0, amber: 1, green: 2 };
  rows.sort(
    (a, b) =>
      colorOrder[a.tone] - colorOrder[b.tone] ||
      a.group - b.group ||
      a.since - b.since ||
      a.name.localeCompare(b.name),
  );
  return rows;
}

export interface HeadlineInput {
  rows: AttentionRow[];
  targets: TargetStatus[];
  now: number;
  offline?: boolean;
  lastDataAt?: number | null;
  lastProblemEndedAt?: number | null;
  criticalAlert24h?: boolean;
  logMatchCount24h?: number;
}

export interface Headline {
  title: string;
  sub: string;
  mood: 'happy' | 'watching' | 'scared' | 'angry' | 'sleeping';
}

export function attentionHeadline(input: HeadlineInput): Headline {
  const { rows, targets, now } = input;
  const active = rows.filter((r) => r.tone !== 'green');
  const resolved = rows.filter((r) => r.tone === 'green');
  const red = active.filter((r) => r.tone === 'red');
  const amber = active.filter((r) => r.tone === 'amber');

  let mood: Headline['mood'];
  if (targets.length === 0) {
    mood = 'sleeping';
  } else if (red.length > 0 || input.criticalAlert24h) {
    mood = 'angry';
  } else if (amber.length > 0) {
    mood = 'scared';
  } else if ((input.logMatchCount24h ?? 0) >= 1 && (input.logMatchCount24h ?? 0) <= 2) {
    mood = 'watching';
  } else if (resolved.length > 0) {
    mood = 'watching';
  } else {
    mood = 'happy';
  }
  if (targets.length === 0) mood = 'sleeping';

  if (input.offline) {
    const from = input.lastDataAt != null ? clock(input.lastDataAt) : '—';
    return {
      title: "Can't reach Argus",
      sub: `Last data from ${from}. Checks may still be running.`,
      mood,
    };
  }

  if (targets.length === 0) {
    return {
      title: 'Nothing to watch yet',
      sub: 'Add an uptime check or start a container with the argus.monitor=true label.',
      mood: 'sleeping',
    };
  }

  if (active.length === 0) {
    const lastEnd = input.lastProblemEndedAt ?? null;
    const sub =
      lastEnd != null && now - lastEnd <= DAY_MS
        ? `Nothing needs a look · the last problem ended ${agoLabel(lastEnd, now)}`
        : 'Quiet for 24 h+';
    return { title: 'All quiet', sub, mood };
  }

  if (active.length === 1) {
    const row = active[0]!;
    return { title: row.headline, sub: row.text, mood };
  }

  const parts: string[] = [];
  if (red.length > 0) parts.push(`${red.length} down`);
  if (amber.length > 0) parts.push(plural(amber.length, 'warning'));
  const heaviest = active[0]!;
  let heaviestText: string;
  if (heaviest.kind === 'down' || heaviest.kind === 'exited' || heaviest.kind === 'crash_loop') {
    heaviestText = `${heaviest.name} has been down for ${elapsedLong((now - heaviest.since) / 1000)}`;
  } else if (heaviest.kind === 'recovering') {
    heaviestText = `${heaviest.name} is recovering`;
  } else {
    heaviestText = heaviest.headline;
  }
  return {
    title: `${active.length} things need a look`,
    sub: `${parts.join(', ')} · ${heaviestText}`,
    mood,
  };
}

export function lastProblemEndedAt(rows: AttentionRow[]): number | null {
  const resolved = rows.filter((r) => r.tone === 'green');
  if (resolved.length === 0) return null;
  return Math.max(...resolved.map((r) => r.since));
}

export interface StatusFigures {
  responding: {
    up: number;
    total: number;
    waiting: number;
    caption: string;
    alarm: boolean;
  };
  containers: {
    running: number;
    total: number;
    recovering: number;
    caption: string;
    alarm: boolean;
  };
  alerts: {
    count: number;
    critical: number;
    error: number;
    warning: number;
    caption: string;
    lastAt: number | null;
  };
}

export function statusFigures(
  targets: TargetStatus[],
  alerts: AlertRow[],
  now: number,
): StatusFigures {
  const probes = targets.filter((t) => t.kind === 'probe');
  const containers = targets.filter((t) => t.kind === 'container');

  const checked = probes.filter((t) => (t.probe?.checks_24h ?? 0) > 0);
  const waiting = probes.length - checked.length;
  const up = checked.filter((t) => t.status === 'up').length;
  const down = checked.filter((t) => t.status !== 'up');
  const downNames = down.map((t) => t.name);
  let respondingCaption: string;
  if (downNames.length > 0) {
    const names = downNames.slice(0, 2).join(', ');
    respondingCaption = `${names}${downNames.length > 2 ? ` +${downNames.length - 2}` : ''} not answering`;
  } else if (waiting > 0) {
    respondingCaption = `${waiting} waiting for first check`;
  } else if (checked.length === 0) {
    respondingCaption = 'no checks yet';
  } else {
    respondingCaption = 'all checks pass';
  }

  const running = containers.filter((t) => (t.container?.state ?? '') === 'running').length;
  const recovering = containers.filter(
    (t) => t.container?.state === 'running' && targetIsRecovering(t.container, now),
  ).length;
  let containerCaption: string;
  if (containers.length === 0) containerCaption = 'no containers watched';
  else if (running < containers.length) containerCaption = `${containers.length - running} not running`;
  else if (recovering > 0) containerCaption = `running · ${recovering} recovering`;
  else containerCaption = 'running';

  let critical = 0;
  let error = 0;
  let warning = 0;
  let lastAt: number | null = null;
  for (const a of alerts) {
    const at = toMs(a.created_at);
    if (at == null || at > now || now - at > DAY_MS) continue;
    if (a.severity > SEV.warning) continue;
    if (a.severity === SEV.critical) critical++;
    else if (a.severity === SEV.error) error++;
    else warning++;
    if (lastAt == null || at > lastAt) lastAt = at;
  }
  const totalAlerts = critical + error + warning;
  const bits: string[] = [];
  if (critical) bits.push(`${critical} crit`);
  if (error) bits.push(`${error} error`);
  if (warning) bits.push(`${warning} warn`);
  const alertsCaption = totalAlerts === 0 ? 'none in 24 h' : bits.join(' · ');

  return {
    responding: {
      up,
      total: checked.length,
      waiting,
      caption: respondingCaption,
      alarm: down.length > 0,
    },
    containers: {
      running,
      total: containers.length,
      recovering,
      caption: containerCaption,
      alarm: containers.length > 0 && running < containers.length,
    },
    alerts: {
      count: totalAlerts,
      critical,
      error,
      warning,
      caption: alertsCaption,
      lastAt,
    },
  };
}

export function knownMood(
  targets: TargetStatus[],
  alerts: AlertRow[],
  logMatchCount24h: number,
  now: number,
): Headline['mood'] {
  return attentionHeadline({
    rows: buildAttention({ targets, host: null, now }),
    targets,
    now,
    criticalAlert24h: alerts.some((a) => {
      const at = toMs(a.created_at);
      return a.severity === SEV.critical && at != null && at <= now && now - at <= DAY_MS;
    }),
    logMatchCount24h,
  }).mood;
}
