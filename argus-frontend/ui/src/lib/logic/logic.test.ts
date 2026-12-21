import { describe, expect, test } from 'bun:test';
import { clock, durationExact, elapsedLong, uptimePercent } from '../format';
import type {
  AlertRow,
  ContainerFacts,
  HostSnapshot,
  Incident,
  LogMatchRow,
  ProbeFacts,
  TargetStatus,
} from '../types';
import {
  attentionHeadline,
  buildAttention,
  lastProblemEndedAt,
  statusFigures,
  type AttentionInput,
} from './attention';
import {
  alertSource,
  containerSummaryItem,
  containersSummary,
  deliveryStatus,
  groupAlerts,
  logMatchBuckets,
  sortContainers,
  sortUptimeTargets,
  targetColorIndex,
  timelineHours,
} from './summaries';
import { gapRanges, lineData, slowestBuckets, totalChecks } from './charts';

const MIN = 60_000;
const NOW = new Date(2026, 11, 21, 22, 1, 0).getTime();
const iso = (ms: number) => new Date(ms).toISOString();

const baseProbe: ProbeFacts = {
  last_checked_at: iso(NOW - 30_000),
  last_latency_ms: null,
  last_success_at: iso(NOW - 41.5 * MIN),
  last_success_latency_ms: 91,
  first_checked_at_24h: iso(NOW - 24 * 60 * MIN),
  checks_24h: 1320,
  successes_24h: 1279,
  p95_24h_ms: 88,
  last_error: 'context deadline exceeded',
  last_error_at: iso(NOW - 30_000),
};

const baseContainer: ContainerFacts = {
  state: 'running',
  image: 'nginx:1.27-alpine',
  started_at: iso(NOW - 3 * MIN),
  crashes_15m: 0,
  clears_at: null,
  crash_loop: false,
  restarts_24h: 3,
  planned_24h: 1,
  last_event: 'start',
  last_event_at: iso(NOW - 3 * MIN),
  log_matches_24h: 0,
};

function probe(over: Partial<TargetStatus> = {}, facts: Partial<ProbeFacts> = {}): TargetStatus {
  return {
    id: 'p1',
    kind: 'probe',
    name: 'minio',
    source: 'https://s3.local/minio/health',
    status: 'down',
    status_since: iso(NOW - 41 * MIN),
    created_at: iso(NOW - 30 * 24 * 60 * MIN),
    probe: { ...baseProbe, ...facts },
    outages_24h: { count: 1, total_s: 0, longest_s: 0, open: 1, unclosed: 0, planned: 0 },
    ...over,
  };
}

function container(over: Partial<TargetStatus> = {}, facts: Partial<ContainerFacts> = {}): TargetStatus {
  return {
    id: 'c1',
    kind: 'container',
    name: 'web-frontend',
    source: 'web-frontend',
    status: 'up',
    status_since: iso(NOW - 3 * MIN),
    created_at: iso(NOW - 20 * 24 * 60 * MIN),
    container: { ...baseContainer, ...facts },
    outages_24h: { count: 0, total_s: 0, longest_s: 0, open: 0, unclosed: 0, planned: 0 },
    ...over,
  };
}

function incident(over: Partial<Incident> = {}): Incident {
  return {
    target_id: 'p1',
    name: 'minio',
    kind: 'probe',
    started_at: iso(NOW - 5 * MIN),
    ended_at: iso(NOW - 4 * MIN),
    last_known_at: iso(NOW - 4 * MIN),
    state: 'closed',
    planned: false,
    reason: 'probe failed',
    duration_s: 60,
    ...over,
  };
}

function alert(over: Partial<AlertRow> = {}): AlertRow {
  return {
    id: 1,
    target_id: null,
    severity: 2,
    details: 'Memory usage is 92% (warning above 90%)',
    status: 'sent',
    created_at: iso(NOW - 10 * MIN),
    ...over,
  };
}

function host(over: Partial<HostSnapshot> = {}): HostSnapshot {
  return {
    hostname: 'vps-01',
    sampled_at: iso(NOW - 5_000),
    cpu: { percent: 34, level: 'ok' },
    memory: { percent: 92, level: 'warning' },
    disk: { percent: 71, level: 'ok' },
    ...over,
  };
}

describe('format helpers', () => {
  test('uptime floors to 0.1 and is null without checks', () => {
    expect(uptimePercent(0, 0)).toBeNull();
    expect(uptimePercent(1320, 1279)).toBe('96.8%');
    expect(uptimePercent(10000, 9999)).toBe('99.9%');
    expect(uptimePercent(1, 1)).toBe('100%');
  });

  test('durations are exact where needed and long where chips need it', () => {
    expect(durationExact(114)).toBe('1m 54s');
    expect(durationExact(12)).toBe('12s');
    expect(durationExact(null)).toBe('—');
    expect(elapsedLong(41 * 60)).toBe('41 min');
    expect(elapsedLong(2 * 3600 + 3 * 60)).toBe('2 h 3 min');
  });
});

describe('attention rows', () => {
  test('down probe: red row, since from open incident, linked container text', () => {
    const rows = buildAttention({
      targets: [
        probe(),
        container({ id: 'c2', name: 'minio', status: 'up' }),
      ],
      incidents: [
        incident({
          state: 'open',
          started_at: iso(NOW - 41 * MIN),
          ended_at: null,
          duration_s: null,
        }),
      ],
      now: NOW,
    });
    const down = rows.find((r) => r.kind === 'down');
    expect(down).toBeDefined();
    expect(down!.tone).toBe('red');
    expect(down!.chip).toContain('Down');
    expect(down!.since).toBe(NOW - 41 * MIN);
    expect(down!.text).toContain('context deadline exceeded');
    expect(down!.text).toContain('The container is running, so the app is stuck, not Docker.');
    expect(down!.action.href).toBe('/uptime/minio');
  });

  test('target with no checks produces no row', () => {
    const rows = buildAttention({
      targets: [probe({ status: 'up', status_since: null }, { checks_24h: 0, successes_24h: 0, p95_24h_ms: null, last_error: null })],
      now: NOW,
    });
    expect(rows).toHaveLength(0);
  });

  test('one object one row: recovering wins over noisy logs and appends the count', () => {
    const rows = buildAttention({
      targets: [
        container({}, { crashes_15m: 1, clears_at: iso(NOW + 12 * MIN), log_matches_24h: 4, last_event: 'start', last_event_at: iso(NOW - 3 * MIN) }),
      ],
      incidents: [
        incident({
          target_id: 'c1',
          name: 'web-frontend',
          kind: 'container',
          state: 'closed',
          started_at: iso(NOW - 5 * MIN),
          ended_at: iso(NOW - 3 * MIN),
          last_known_at: iso(NOW - 3 * MIN),
          reason: 'Exited with code 137',
          duration_s: 114,
        }),
      ],
      now: NOW,
    });
    expect(rows.filter((r) => r.key === 'container:c1')).toHaveLength(1);
    const row = rows.find((r) => r.key === 'container:c1')!;
    expect(row.kind).toBe('recovering');
    expect(row.tone).toBe('amber');
    expect(row.chip).toContain('clears');
    expect(row.text).toContain('Exited with code 137');
    expect(row.text).toContain('4 log matches in 24 h');
    expect(row.headline).toBe('web-frontend is recovering');
  });

  test('crash loop is red and beats exited', () => {
    const rows = buildAttention({
      targets: [
        container({ status: 'down' }, { state: 'exited', crash_loop: true, crashes_15m: 5 }),
      ],
      now: NOW,
    });
    expect(rows).toHaveLength(1);
    expect(rows[0]!.kind).toBe('crash_loop');
    expect(rows[0]!.tone).toBe('red');
    expect(rows[0]!.text).toContain('5 times');
  });

  test('noisy logs: 3-4 amber, 5+ red, below 3 none', () => {
    const mk = (n: number) => {
      const matches: LogMatchRow[] = Array.from({ length: n }, (_, i) => ({
        id: i,
        target_id: 'c1',
        severity: 2,
        message: 'panic: boom',
        created_at: iso(NOW - (n - i) * MIN),
      }));
      return buildAttention({
        targets: [container({}, { log_matches_24h: n })],
        logMatches: matches,
        now: NOW,
      });
    };
    expect(mk(2)).toHaveLength(0);
    expect(mk(3)[0]!.tone).toBe('amber');
    expect(mk(3)[0]!.kind).toBe('noisy_logs');
    expect(mk(5)[0]!.tone).toBe('red');
  });

  test('planned stops and unclosed container outages do not become rows', () => {
    const planned = buildAttention({
      targets: [container({ status: 'up' })],
      incidents: [
        incident({
          target_id: 'c1',
          name: 'web-frontend',
          kind: 'container',
          state: 'closed',
          planned: true,
          started_at: iso(NOW - 30 * MIN),
          ended_at: iso(NOW - 28 * MIN),
        }),
      ],
      now: NOW,
    });
    expect(planned).toHaveLength(0);

    const unclosed = buildAttention({
      targets: [container({ status: 'up' }, { state: 'running', crashes_15m: 0 })],
      incidents: [
        incident({
          target_id: 'c1',
          name: 'web-frontend',
          kind: 'container',
          state: 'unclosed',
          started_at: iso(NOW - 20 * MIN),
          ended_at: null,
          duration_s: null,
        }),
      ],
      now: NOW,
    });
    expect(unclosed).toHaveLength(0);
  });

  test('host rows: memory warning amber, disk critical red, CPU never alerts', () => {
    const rows = buildAttention({
      targets: [],
      host: host({
        cpu: { percent: 99, level: 'ok' },
        memory: { percent: 92, level: 'warning' },
        disk: { percent: 96, level: 'critical' },
      }),
      now: NOW,
      settings: { failure_threshold: 2, host_warning_pct: 90, host_critical_pct: 95, host_consecutive: 3 },
    });
    expect(rows.find((r) => r.key === 'host:memory')!.tone).toBe('amber');
    expect(rows.find((r) => r.key === 'host:memory')!.chip).toBe('Memory 92%');
    expect(rows.find((r) => r.key === 'host:memory')!.text).toContain('90% warning');
    expect(rows.find((r) => r.key === 'host:disk')!.tone).toBe('red');
    expect(rows.find((r) => r.key === 'host:cpu')).toBeUndefined();
  });

  test('host level ok at 91% stays Normal — no row is invented from the percentage', () => {
    const rows = buildAttention({
      targets: [],
      host: host({ memory: { percent: 91, level: 'ok' }, disk: { percent: 20, level: 'ok' } }),
      now: NOW,
    });
    expect(rows).toHaveLength(0);
  });

  test('back up row appears for a fresh closed overflow, disappears after 10 min, and is suppressed by active row', () => {
    const closed = incident({
      started_at: iso(NOW - 9 * MIN),
      ended_at: iso(NOW - 4 * MIN),
      duration_s: 300,
    });
    const rows = buildAttention({
      targets: [probe({ status: 'up', status_since: iso(NOW - 4 * MIN) })],
      incidents: [closed],
      now: NOW,
    });
    const backUp = rows.find((r) => r.kind === 'back_up')!;
    expect(backUp).toBeDefined();
    expect(backUp.tone).toBe('green');
    expect(backUp.until).toBe(NOW - 4 * MIN + 10 * MIN);
    expect(backUp.text).toContain('Answering again after 5 min down');

    const later = buildAttention({
      targets: [probe({ status: 'up' })],
      incidents: [closed],
      now: NOW + 7 * MIN,
    });
    expect(later.find((r) => r.kind === 'back_up')).toBeUndefined();

    const stillDown = buildAttention({
      targets: [probe({ status: 'down' })],
      incidents: [closed],
      now: NOW,
    });
    expect(stillDown.find((r) => r.kind === 'back_up')).toBeUndefined();
    expect(stillDown.find((r) => r.kind === 'down')).toBeDefined();
  });

  test('down → amber → green ordering and earlier first', () => {
    const rows = buildAttention({
      targets: [
        probe({ id: 'p1', name: 'minio', status: 'down', status_since: iso(NOW - 41 * MIN) }),
        container({ id: 'c1', name: 'web-frontend' }, { crashes_15m: 1, clears_at: iso(NOW + 10 * MIN) }),
        container({ id: 'c2', name: 'gitea' }, { log_matches_24h: 4 }),
        container({ id: 'c3', name: 'argus' }, { crashes_15m: 1, clears_at: iso(NOW + 10 * MIN) }),
      ],
      now: NOW,
    });
    expect(rows.map((r) => r.tone)).toEqual(['red', 'amber', 'amber', 'amber']);
    expect(rows[0]!.name).toBe('minio');
    const amber = rows.slice(1);
    expect(amber.findIndex((r) => r.kind === 'recovering')).toBeLessThan(amber.findIndex((r) => r.kind === 'noisy_logs'));
    const recovered = amber.filter((r) => r.kind === 'recovering');
    expect(recovered[0]!.since).toBeLessThanOrEqual(recovered[1]!.since);
  });

  test('headlines: first launch, all quiet, one row, many rows, offline', () => {
    const idle = attentionHeadline({ rows: [], targets: [], now: NOW });
    expect(idle.title).toBe('Nothing to watch yet');
    expect(idle.mood).toBe('sleeping');

    const quiet = attentionHeadline({
      rows: [],
      targets: [probe({ status: 'up' })],
      now: NOW,
      lastProblemEndedAt: NOW - 4 * MIN,
    });
    expect(quiet.title).toBe('All quiet');
    expect(quiet.sub).toContain('the last problem ended 4 min ago');
    expect(quiet.mood).toBe('happy');

    const singleRows = buildAttention({
      targets: [probe()],
      incidents: [],
      now: NOW,
    });
    const single = attentionHeadline({ rows: singleRows, targets: [probe()], now: NOW });
    expect(single.title).toBe('minio is down');
    expect(single.mood).toBe('angry');

    const manyTargets = [
      probe({ id: 'p1', name: 'minio', status: 'down' }),
      probe({ id: 'p2', name: 'web-frontend', status: 'up' }),
      probe({ id: 'p3', name: 'paperless', status: 'up' }),
    ];
    const manyRows = buildAttention({
      targets: manyTargets,
      host: host(),
      now: NOW,
      settings: { failure_threshold: 2 },
      alerts: [alert()],
    });
    const many = attentionHeadline({ rows: manyRows, targets: manyTargets, now: NOW });
    expect(many.title).toBe('2 things need a look');
    expect(many.sub).toContain('1 down, 1 warning');
    expect(many.sub).toContain('minio has been down for 41 min');
    expect(many.mood).toBe('angry');

    const offline = attentionHeadline({
      rows: manyRows,
      targets: manyTargets,
      now: NOW,
      offline: true,
      lastDataAt: NOW - 12 * MIN,
    });
    expect(offline.title).toBe("Can't reach Argus");
    expect(offline.sub).toContain(`Last data from ${clock(NOW - 12 * MIN)}`);
  });

  test('mood: amber rows scare, critical alert angers, watching for 1-2 log matches, sleeping beats alerts with no targets', () => {
    const targets = [probe({ status: 'up' })];
    const amberRows = buildAttention({
      targets: [container({}, { log_matches_24h: 3 })],
      now: NOW,
    });
    expect(attentionHeadline({ rows: amberRows, targets, now: NOW }).mood).toBe('scared');
    expect(
      attentionHeadline({ rows: [], targets, now: NOW, criticalAlert24h: true }).mood,
    ).toBe('angry');
    expect(
      attentionHeadline({ rows: [], targets, now: NOW, logMatchCount24h: 2 }).mood,
    ).toBe('watching');
    expect(
      attentionHeadline({
        rows: [],
        targets: [],
        now: NOW,
        criticalAlert24h: true,
      }).mood,
    ).toBe('sleeping');
  });

  test('lastProblemEndedAt comes from the newest resolved row', () => {
    const rows = buildAttention({
      targets: [probe({ status: 'up' })],
      incidents: [incident({ started_at: iso(NOW - 9 * MIN), ended_at: iso(NOW - 4 * MIN) })],
      now: NOW,
    });
    expect(lastProblemEndedAt(rows)).toBe(NOW - 4 * MIN);
  });
});

describe('status figures', () => {
  test('responding excludes targets without checks and reports waiting', () => {
    const targets = [
      probe({ id: 'p1', name: 'minio', status: 'down' }),
      probe({ id: 'p2', name: 'web', status: 'up' }),
      probe({ id: 'p3', name: 'paperless', status: 'up' }),
      probe({ id: 'p4', name: 'gitea', status: 'up' }),
      probe({ id: 'p5', name: 'new', status: 'unknown' }, { checks_24h: 0, successes_24h: 0, last_error: null }),
    ];
    const f = statusFigures(targets, [], NOW);
    expect(f.responding.up).toBe(3);
    expect(f.responding.total).toBe(4);
    expect(f.responding.waiting).toBe(1);
    expect(f.responding.caption).toContain('minio not answering');
    expect(f.responding.alarm).toBe(true);
  });

  test('containers and alerts ignore info; alarm only when something stopped', () => {
    const targets = [
      container({ id: 'c1', name: 'a' }, { state: 'running' }),
      container({ id: 'c2', name: 'b' }, { state: 'running', crashes_15m: 1, clears_at: iso(NOW + 5 * MIN) }),
    ];
    const alerts: AlertRow[] = [
      alert({ id: 1, severity: 0 }),
      alert({ id: 2, severity: 1 }),
      alert({ id: 3, severity: 2 }),
      alert({ id: 4, severity: 3, details: 'Service is back up' }),
      alert({ id: 5, severity: 2, created_at: iso(NOW - 25 * 60 * MIN) }),
    ];
    const f = statusFigures(targets, alerts, NOW);
    expect(f.containers.running).toBe(2);
    expect(f.containers.recovering).toBe(1);
    expect(f.containers.caption).toContain('1 recovering');
    expect(f.containers.alarm).toBe(false);
    expect(f.alerts.count).toBe(3);
    expect(f.alerts.caption).toBe('1 crit · 1 error · 1 warn');
  });
});

describe('summaries', () => {
  test('uptime sort order and captions', () => {
    const items = sortUptimeTargets(
      [
        probe({ id: 'p1', name: 'minio' }),
        probe({ id: 'p2', name: 'web-frontend', status: 'up' }, { checks_24h: 100, successes_24h: 99 }),
        probe({ id: 'p3', name: 'paperless', status: 'up' }, { checks_24h: 100, successes_24h: 100 }),
        probe({ id: 'p4', name: 'gitea', status: 'up' }, { checks_24h: 100, successes_24h: 100 }),
        probe({ id: 'p5', name: 'aaa', status: 'unknown' }, { checks_24h: 0, successes_24h: 0, last_error: null }),
      ],
      NOW,
      [incident({ target_id: 'p4', name: 'gitea', started_at: iso(NOW - 9 * MIN), ended_at: iso(NOW - 4 * MIN), duration_s: 300 })],
    );
    expect(items.map((i) => i.target.name)).toEqual([
      'minio',
      'web-frontend',
      'aaa',
      'gitea',
      'paperless',
    ]);
    expect(items[0]!.percent).toBe('96.8%');
    expect(items[0]!.p95).toBe('—');
    expect(items[0]!.caption).toContain('down 41 min');
    expect(items[1]!.tone).toBe('warn');
    expect(items[1]!.caption).toBe('1 failed check');
    expect(items[2]!.percent).toBeNull();
    expect(items[2]!.caption).toBe('waiting for first check');
    expect(items[3]!.caption).toBe('back up ' + clock(NOW - 4 * MIN));
  });

  test('unknown container state is not reported as running', () => {
    const hidden = container({ id: 'c1', name: 'hidden', status: 'unknown' }, { state: 'unknown', last_event: null, last_event_at: null });
    const item = containerSummaryItem(hidden, new Map(), NOW);
    expect(item.stateLabel).toBe('no events yet');
    expect(item.pillLabel).toBe('unknown');
    expect(item.reason).toBe('');
  });

  test('containers sort: exited, crash loop, recovering, noisy, check-down, quiet; 4 rows + stack', () => {
    const probes = [probe({ id: 'p1', name: 'minio', status: 'down' })];
    const containers = [
      container({ id: 'c1', name: 'quiet-1', status: 'up' }),
      container({ id: 'c2', name: 'noisy', status: 'up' }, { log_matches_24h: 4 }),
      container({ id: 'c3', name: 'recovering' }, { crashes_15m: 1, clears_at: iso(NOW + 10 * MIN) }),
      container({ id: 'c4', name: 'exited', status: 'down' }, { state: 'exited' }),
      container({ id: 'c5', name: 'looping', status: 'down' }, { state: 'exited', crash_loop: true, crashes_15m: 5 }),
      container({ id: 'c6', name: 'minio', status: 'up' }),
      container({ id: 'c7', name: 'quiet-2', status: 'up' }),
    ];
    const items = sortContainers([...probes, ...containers], NOW, []);
    expect(items.map((i) => i.name)).toEqual([
      'exited',
      'looping',
      'recovering',
      'noisy',
      'minio',
      'quiet-1',
      'quiet-2',
    ]);
    expect(items.find((i) => i.name === 'exited')!.pillLabel).toBe('exited');
    expect(items.find((i) => i.name === 'looping')!.stateLabel).toBe('Crash loop');
    expect(items.find((i) => i.name === 'recovering')!.stateLabel).toContain('Recovering ·');
    expect(items.find((i) => i.name === 'noisy')!.pillLabel).toBe('noisy logs');
    expect(items.find((i) => i.name === 'minio')!.reason).toBe('its check is down');
    const { rows, stack } = containersSummary(items);
    expect(rows).toHaveLength(4);
    expect(stack).toEqual({ names: ['minio', 'quiet-1', 'quiet-2'], count: 3, quietCount: 2 });
  });

  test('timeline legend counts hours and planned restarts stay quiet', () => {
    const slots = ['ok', 'ok', 'failed', 'outage', 'planned', 'no_data', 'none'] as const;
    const h = timelineHours([...slots], 3600);
    expect(h.quiet).toBe(3);
    expect(h.warning).toBe(1);
    expect(h.down).toBe(1);
    expect(h.noData).toBe(1);
  });

  test('log match buckets keep empty hours as zero and pick the worst severity', () => {
    const matches: LogMatchRow[] = [
      { id: 1, target_id: 'c1', severity: 2, message: 'a', created_at: iso(NOW - 30 * MIN) },
      { id: 2, target_id: 'c1', severity: 0, message: 'b', created_at: iso(NOW - 20 * MIN) },
      { id: 3, target_id: 'c1', severity: 3, message: 'c', created_at: iso(NOW - 12 * 60 * MIN) },
    ];
    const buckets = logMatchBuckets(matches, 24 * 60 * MIN, NOW);
    expect(buckets).toHaveLength(24);
    expect(buckets.reduce((s, b) => s + b.count, 0)).toBe(3);
    const lastHour = buckets[buckets.length - 1]!;
    expect(lastHour.count).toBe(2);
    expect(lastHour.worst).toBe(0);
    expect(buckets[0]!.count).toBe(0);
  });

  test('alerts: source derivation, groups, delivery statuses', () => {
    const targets = [
      probe({ id: 'p1', name: 'minio' }),
      container({ id: 'c1', name: 'gitea' }),
    ];
    const map = new Map(targets.map((t) => [t.id, t]));
    expect(alertSource(alert({ target_id: null, details: 'Memory usage is 92%' }), map)).toBe('host');
    expect(alertSource(alert({ target_id: 'p1', details: 'Health check returned HTTP 502' }), map)).toBe('uptime');
    expect(alertSource(alert({ target_id: 'c1', details: 'Container exited unexpectedly' }), map)).toBe('container');
    expect(alertSource(alert({ target_id: 'c1', details: 'Log line matched rule "panic|FATAL"' }), map)).toBe('logs');

    expect(deliveryStatus('sent', iso(NOW), NOW)).toEqual({ label: 'Sent', tone: 'muted' });
    expect(deliveryStatus('cooldown', iso(NOW), NOW)).toEqual({ label: 'Muted · cooldown', tone: 'muted' });
    expect(deliveryStatus('not_sent', iso(NOW), NOW)).toEqual({ label: 'Queued', tone: 'amber' });
    expect(deliveryStatus('not_sent', iso(NOW - 3 * MIN), NOW).tone).toBe('red');

    const groups = groupAlerts(
      [
        alert({ id: 3, created_at: iso(NOW - 5 * MIN) }),
        alert({ id: 2, created_at: iso(NOW - 2 * 60 * MIN) }),
        alert({ id: 1, created_at: iso(NOW - 24 * 60 * MIN) }),
      ],
      NOW,
    );
    expect(groups.map((g) => g.label)).toEqual(['Last hour', 'Earlier today', 'Yesterday']);
  });

  test('target colors stick to creation order, not list order', () => {
    const a = probe({ id: 'b', name: 'later', created_at: iso(NOW - 10 * MIN) });
    const b = probe({ id: 'a', name: 'earlier', created_at: iso(NOW - 20 * MIN) });
    const idx1 = targetColorIndex([a, b]);
    const idx2 = targetColorIndex([b, a]);
    expect(idx1.get('b')).toBe(1);
    expect(idx1.get('a')).toBe(0);
    expect(idx2.get('a')).toBe(0);
    expect(idx2.get('b')).toBe(1);
  });
});

describe('chart helpers', () => {
  test('null points stay null (gap, never zero)', () => {
    const data = lineData([
      { t: iso(NOW - 1800_000), p95_ms: 74, checks: 15 },
      { t: iso(NOW - 900_000), p95_ms: null, checks: 0 },
      { t: iso(NOW), p95_ms: 81, checks: 15 },
    ]);
    expect(data).toEqual([
      [NOW - 1800_000, 74],
      [NOW - 900_000, null],
      [NOW, 81],
    ]);
  });

  test('gapRanges distinguishes no checks from down', () => {
    const points = [
      { t: iso(NOW - 2700_000), p95_ms: 50, checks: 15 },
      { t: iso(NOW - 1800_000), p95_ms: null, checks: 0 },
      { t: iso(NOW - 900_000), p95_ms: null, checks: 4 },
      { t: iso(NOW), p95_ms: 60, checks: 15 },
    ];
    const gaps = gapRanges(points, 900);
    expect(gaps.map((g) => g.kind)).toEqual(['no_checks', 'down']);
  });

  test('slowest bucket and total checks respect the visible target set', () => {
    const targets = [probe({ id: 'p1', name: 'minio' }), probe({ id: 'p2', name: 'web' })];
    const series = {
      at: iso(NOW),
      bucket_s: 900,
      series: {
        p1: [{ t: iso(NOW), p95_ms: 120, checks: 15 }],
        p2: [{ t: iso(NOW), p95_ms: 238, checks: 15 }],
      },
    };
    expect(slowestBuckets(series, targets)!.targetName).toBe('web');
    expect(slowestBuckets(series, targets, new Set(['p1']))!.targetName).toBe('minio');
    expect(totalChecks(series)).toBe(30);
    expect(totalChecks(series, new Set(['p2']))).toBe(15);
  });
});
