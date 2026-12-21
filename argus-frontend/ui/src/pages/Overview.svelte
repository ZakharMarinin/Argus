<script lang="ts">
  import AttentionRow from '../components/AttentionRow.svelte';
  import EChart from '../components/EChart.svelte';
  import HostTiles from '../components/HostTiles.svelte';
  import Icon from '../components/Icon.svelte';
  import { api, errorMessage } from '../lib/api';
  import { clock, DAY, elapsedLong, longDate, toMs } from '../lib/format';
  import {
    attentionHeadline,
    buildAttention,
    statusFigures,
  } from '../lib/logic/attention';
  import { latencyLineOption } from '../lib/logic/charts';
  import {
    alertSourceName,
    containersNote,
    containersSummary,
    groupLogMatches,
    logMatchBuckets,
    probesNote,
    recentAlerts,
    sortContainers,
    sortUptimeTargets,
    targetsById,
    timelineHours,
  } from '../lib/logic/summaries';
  import { navigate } from '../lib/router.svelte';
  import { delayedFlag, resource } from '../lib/resource.svelte';
  import { store } from '../lib/store.svelte';
  import { palette } from '../lib/theme';
  import type {
    AlertRow,
    Incident,
    IncidentsResponse,
    LatencySeries,
    LogMatchRow,
    Slot,
    Timeline,
  } from '../lib/types';
  import { SEV } from '../lib/types';

  let { onNewTarget }: { onNewTarget: () => void } = $props();

  const incidentsRes = resource<IncidentsResponse>();
  const timelineRes = resource<Timeline>();
  const latencyRes = resource<LatencySeries>();
  const logsRes = resource<LogMatchRow[]>();
  const alertsRes = resource<AlertRow[]>();

  let reloadTimers: Record<string, ReturnType<typeof setTimeout>> = {};

  function debounced(name: string, fn: () => void): void {
    if (reloadTimers[name]) clearTimeout(reloadTimers[name]);
    reloadTimers[name] = setTimeout(() => {
      delete reloadTimers[name];
      fn();
    }, 300);
  }

  function loadIncidents(): void {
    void incidentsRes.load((signal) => api.incidents({ since: '24h' }, signal));
  }
  function loadTimeline(): void {
    void timelineRes.load((signal) => api.timeline({ since: '24h', slot: '30m' }, signal));
  }
  function loadLatency(): void {
    void latencyRes.load((signal) => api.latency({ since: '24h', bucket: '15m', group: 'all' }, signal));
  }
  function loadLogs(): void {
    const since = new Date(store.clockNow() - DAY).toISOString();
    void logsRes.load((signal) => api.logMatches({ since }, signal));
  }
  function loadAlerts(): void {
    void alertsRes.load((signal) => api.alerts(signal));
  }

  $effect(() => {
    loadIncidents();
    loadTimeline();
    loadLatency();
    loadLogs();
    loadAlerts();
    return () => {
      for (const t of Object.values(reloadTimers)) clearTimeout(t);
      incidentsRes.abort();
      timelineRes.abort();
      latencyRes.abort();
      logsRes.abort();
      alertsRes.abort();
    };
  });

  $effect(() => {
    return store.onLive((evt) => {
      if (document.hidden && evt.type !== 'refresh') return;
      if (evt.type === 'sync' || evt.type === 'refresh' || evt.type === 'poll') {
        loadIncidents();
        loadTimeline();
        loadLatency();
        loadLogs();
        loadAlerts();
        return;
      }
      if (evt.type === 'probes' || evt.type === 'docker' || evt.type === 'target') {
        debounced('incidents', loadIncidents);
        debounced('timeline', loadTimeline);
      }
      if (evt.type === 'probes') debounced('latency', loadLatency);
      if (evt.type === 'log_match') debounced('logs', loadLogs);
      if (evt.type === 'alert') {
        debounced('alerts', loadAlerts);
        debounced('timeline', loadTimeline);
      }
      if (evt.type === 'target') debounced('alerts', loadAlerts);
    });
  });

  const now = $derived(store.now);
  const targets = $derived(store.status.data?.targets ?? []);
  const settings = $derived(store.settings);
  const host = $derived(store.host);
  const incidents = $derived<Incident[]>(incidentsRes.data?.items ?? []);
  const alertRows = $derived<AlertRow[]>(alertsRes.data ?? []);
  const logMatchRows = $derived<LogMatchRow[]>(logsRes.data ?? []);
  const probes = $derived(targets.filter((t) => t.kind === 'probe'));
  const containers = $derived(targets.filter((t) => t.kind === 'container'));

  const byId = $derived(targetsById(targets));
  const rows = $derived(
    buildAttention({
      targets,
      host,
      logMatches: logMatchRows,
      incidents,
      alerts: alertRows,
      now,
      settings,
      hostResolved: store.hostResolved,
    }),
  );
  const activeRows = $derived(rows.filter((r) => r.tone !== 'green'));
  const resolvedRows = $derived(rows.filter((r) => r.tone === 'green'));

  const recent = $derived(recentAlerts(alertRows, now));
  const recentShown = $derived(recent.slice(0, 8));
  const olderToday = $derived(Math.max(0, recent.length - 8));

  const critical24h = $derived(
    alertRows.some((a) => {
      const at = toMs(a.created_at);
      return a.severity === SEV.critical && at != null && at <= now && now - at <= DAY;
    }),
  );
  const logMatches24h = $derived(
    logMatchRows.filter((m) => {
      const at = toMs(m.created_at);
      return at != null && at <= now && now - at <= DAY;
    }).length,
  );
  const lastIncidentEnd = $derived.by(() => {
    let latest: number | null = null;
    for (const inc of incidents) {
      if (inc.state !== 'closed' || inc.planned || !inc.ended_at) continue;
      const at = toMs(inc.ended_at);
      if (at == null || at > now || now - at > DAY) continue;
      if (latest == null || at > latest) latest = at;
    }
    return latest;
  });
  const lastProblemEnded = $derived.by(() => {
    const ends = [lastIncidentEnd, ...resolvedRows.map((r) => r.since)].filter((x): x is number => x != null);
    return ends.length ? Math.max(...ends) : null;
  });

  const headline = $derived(
    attentionHeadline({
      rows,
      targets,
      now,
      offline: store.connection.phase === 'offline',
      lastDataAt: store.connection.lastDataAt ?? store.connection.offlineSince,
      lastProblemEndedAt: lastProblemEnded,
      criticalAlert24h: critical24h,
      logMatchCount24h: logMatches24h,
    }),
  );
  const figures = $derived(statusFigures(targets, alertRows, now));

  let showSkeleton = $state(false);
  $effect(() => {
    const loading = !store.status.data && !store.status.error;
    if (!loading) {
      showSkeleton = false;
      return;
    }
    const t = setTimeout(() => {
      showSkeleton = true;
    }, 150);
    return () => {
      clearTimeout(t);
      showSkeleton = false;
    };
  });

  // New attention rows are tinted once for four seconds (SPEC §3.2).
  let seenKeys = new Set<string>();
  let freshKeys = $state<Record<string, boolean>>({});
  let freshInit = false;
  let freshTimers: ReturnType<typeof setTimeout>[] = [];
  $effect(() => {
    const keys = rows.map((r) => r.key);
    if (!freshInit) {
      freshInit = true;
      seenKeys = new Set(keys);
      return;
    }
    const next: Record<string, boolean> = {};
    let changed = false;
    for (const key of keys) {
      if (!seenKeys.has(key) && activeRows.some((r) => r.key === key && r.tone !== 'green')) {
        next[key] = true;
        changed = true;
        const timer = setTimeout(() => {
          const copy = { ...freshKeys };
          delete copy[key];
          freshKeys = copy;
        }, 4000);
        freshTimers.push(timer);
      } else if (freshKeys[key]) {
        next[key] = true;
      }
    }
    seenKeys = new Set(keys);
    if (changed || Object.keys(next).length !== Object.keys(freshKeys).length) freshKeys = next;
  });
  $effect(() => () => {
    for (const t of freshTimers) clearTimeout(t);
  });

  const uptimeItems = $derived(sortUptimeTargets(targets, now, incidents));
  const uptimeShown = $derived(uptimeItems.slice(0, 8));
  const moreUptime = $derived(Math.max(0, uptimeItems.length - 8));

  const containerItems = $derived(sortContainers(targets, now, incidents));
  const summaryContainers = $derived(containersSummary(containerItems));

  const timelineSlots = $derived<Slot[]>(timelineRes.data?.overall ?? []);
  const slotS = $derived(timelineRes.data?.slot_s ?? 1800);
  const hours = $derived(timelineHours(timelineSlots, slotS));

  function slotTitle(index: number, slot: Slot): string {
    const n = timelineSlots.length;
    const slotMs = slotS * 1000;
    const end = now - (n - 1 - index) * slotMs;
    const start = end - slotMs;
    const words: Record<Slot, string> = {
      ok: 'quiet',
      failed: 'warning',
      outage: 'down',
      planned: 'planned restart',
      no_data: 'no data',
      none: 'no events',
    };
    return `${clock(start)}–${clock(end)} · ${words[slot]}`;
  }

  function openSlot(index: number): void {
    const n = timelineSlots.length;
    const slotMs = slotS * 1000;
    const end = now - (n - 1 - index) * slotMs;
    const start = end - slotMs;
    navigate(
      `/history?tab=outages&range=24h&from=${encodeURIComponent(new Date(start).toISOString())}&to=${encodeURIComponent(
        new Date(end).toISOString(),
      )}`,
    );
  }

  const latencyData = $derived(latencyRes.data);
  const latencyPoints = $derived.by(() => {
    const d = latencyData;
    if (!d) return [];
    if (d.series['all']) return d.series['all']!;
    const keys = Object.keys(d.series);
    return keys.length === 1 ? d.series[keys[0]!]! : [];
  });
  const latencyPalette = $derived(palette(store.resolvedTheme));
  const latencyTo = $derived(toMs(latencyData?.at) ?? now);
  const latencyOption = $derived(
    latencyLineOption({
      series: [{ id: 'all', name: 'All targets', color: latencyPalette.accent, points: latencyPoints }],
      palette: latencyPalette,
      from: latencyTo - DAY,
      to: latencyTo,
      bucketS: latencyData?.bucket_s ?? 900,
    }),
  );
  const latestP95 = $derived.by(() => {
    for (let i = latencyPoints.length - 1; i >= 0; i--) {
      const p = latencyPoints[i]!;
      if (p.p95_ms != null) return { value: Math.round(p.p95_ms), at: p.t };
    }
    return null;
  });

  const logBuckets = $derived(logMatchBuckets(logMatchRows, DAY, now));
  const logMax = $derived(Math.max(1, ...logBuckets.map((b) => b.count)));
  const ruleGroups = $derived(groupLogMatches(logMatchRows, byId, now));
  const rulesShown = $derived(ruleGroups.slice(0, 4));

  function sevTone(level: number): string {
    if (level <= SEV.error) return 'down';
    if (level === SEV.warning) return 'warn';
    return 'idle';
  }
  function bucketBarClass(worst: number | null): string {
    if (worst == null) return 'is-empty';
    if (worst <= SEV.error) return 'sev-critical';
    if (worst === SEV.warning) return 'sev-warning';
    return 'sev-quiet';
  }
  function logBarHeight(count: number): string {
    if (count === 0) return '0px';
    return `${Math.max(6, Math.round((count / logMax) * 54))}px`;
  }
  function slotClass(slot: Slot): string {
    return `slot slot--${slot}`;
  }
  const totalWatched = $derived(probes.length + containers.length);
  const pageSub = $derived(
    [
      longDate(now),
      host?.hostname ?? null,
      `${probes.length} uptime ${probes.length === 1 ? 'check' : 'checks'}`,
      `${containers.length} ${containers.length === 1 ? 'container' : 'containers'}`,
    ]
      .filter(Boolean)
      .join(' · '),
  );

  const recentSourceName = (a: AlertRow) => alertSourceName(a, byId, host?.hostname ?? 'host');
</script>

{#if store.status.error && !store.status.data && !showSkeleton}
  <div class="page-head">
    <h1>Overview</h1>
  </div>
  <section class="card empty-card">
    <Icon name="alert-circle" size={20} />
    <div>
      <h2>Couldn't load the overview</h2>
      <p class="muted">{store.status.error}</p>
    </div>
    <button type="button" class="btn btn--ghost" onclick={() => store.loadStatus()}>Retry</button>
  </section>
{:else if showSkeleton}
  <div class="page-head">
    <div class="sk sk--line" style="width:180px;height:30px"></div>
    <div class="sk sk--line" style="width:420px;height:14px;margin-top:10px"></div>
  </div>
  <div class="skeleton-stack">
    <div class="card sk-card">
      <div class="sk-row">
        <div class="sk sk--block" style="width:72px;height:72px"></div>
        <div style="flex:1">
          <div class="sk sk--line" style="width:140px"></div>
          <div class="sk sk--line" style="width:300px;height:24px;margin-top:10px"></div>
          <div class="sk sk--line" style="width:420px"></div>
        </div>
        <div class="sk-figures">
          <div class="sk sk--line" style="width:70px;height:26px"></div>
          <div class="sk sk--line" style="width:70px;height:26px"></div>
          <div class="sk sk--line" style="width:70px;height:26px"></div>
        </div>
      </div>
      <div class="sk sk--line" style="width:100%;margin-top:22px"></div>
      <div class="sk sk--line" style="width:100%"></div>
      <div class="sk-bars">
        {#each Array(48) as _, i (i)}
          <div class="sk sk--bar"></div>
        {/each}
      </div>
    </div>
    <div class="card sk-card">
      <div class="sk sk--line" style="width:120px"></div>
      <div class="sk-row" style="margin-top:18px">
        {#each Array(3) as _, i (i)}
          <div style="flex:1">
            <div class="sk sk--line" style="width:60px"></div>
            <div class="sk sk--line" style="width:80px;height:26px;margin-top:8px"></div>
            <div class="sk sk--line" style="width:100%;margin-top:10px"></div>
          </div>
        {/each}
      </div>
    </div>
  </div>
{:else}
  <div class="page-head">
    <h1>Overview</h1>
    <p class="page-head__sub">{pageSub}</p>
  </div>

  {#if totalWatched === 0 && store.status.loaded}
    <section class="card status-card first-run">
      <div class="status-card__top">
        <div class="mascot-plate"><img src="/img/argus-sleeping.gif" alt="Argus is sleeping — nothing is watched yet" /></div>
        <div class="status-card__lead">
          <div class="eyebrow">RIGHT NOW · {clock(now)}</div>
          <h2 class="status-headline">Nothing to watch yet</h2>
          <p class="status-sub">Argus will wake up once the collector records the first check or sees a container with the label.</p>
        </div>
      </div>
      <div class="first-run__paths">
        <div class="first-run__path">
          <div class="first-run__icon"><Icon name="activity" size={18} /></div>
          <h3>Check a URL</h3>
          <p class="muted">Add an HTTP uptime target. {probesNote(settings)}.</p>
          <button type="button" class="btn btn--primary" onclick={onNewTarget}>
            <Icon name="plus" size={14} /> New target
          </button>
        </div>
        <div class="first-run__path">
          <div class="first-run__icon"><Icon name="box" size={18} /></div>
          <h3>Watch a container</h3>
          <p class="muted">Put the label on a compose service; the collector registers it on its next sync.</p>
          <pre class="code-block">labels:
  - argus.monitor=true</pre>
        </div>
      </div>
    </section>
  {:else}
    <div class="stack">
      <section class="card status-card">
        <div class="status-card__top">
          <div class="mascot-plate"><img src={`/img/argus-${headline.mood}.gif`} alt={`Argus is ${headline.mood}`} /></div>
          <div class="status-card__lead">
            <div class="eyebrow">RIGHT NOW · {clock(now)}</div>
            <h2 class="status-headline">{headline.title}</h2>
            <p class="status-sub">{headline.sub}</p>
          </div>
          <div class="status-figures">
            <div class="figure">
              <span class="figure__label">Responding</span>
              <strong class="figure__value" class:is-red={figures.responding.alarm}>{figures.responding.up} of {figures.responding.total}</strong>
              <span class="figure__caption">{figures.responding.caption}</span>
            </div>
            <div class="figure">
              <span class="figure__label">Containers</span>
              <strong class="figure__value" class:is-red={figures.containers.alarm}>{figures.containers.running} of {figures.containers.total}</strong>
              <span class="figure__caption">{figures.containers.caption}</span>
            </div>
            <div class="figure">
              <span class="figure__label">Alerts · 24h</span>
              <strong class="figure__value">{figures.alerts.count}</strong>
              <span class="figure__caption">{figures.alerts.caption}</span>
            </div>
          </div>
        </div>

        {#if activeRows.length > 0 || resolvedRows.length > 0}
          <div class="attention">
            {#if activeRows.length > 0}
              <div class="attention__head">
                <span class="label">Needs attention</span>
                <span class="count-badge">{activeRows.length}</span>
                <span class="muted small">now, worst first</span>
              </div>
              <div class="attention__rows">
                {#each activeRows as row (row.key)}
                  <AttentionRow {row} fresh={Boolean(freshKeys[row.key])} />
                {/each}
              </div>
            {/if}
            {#if resolvedRows.length > 0}
              <div class="attention__head" class:attention__head--resolved={activeRows.length === 0}>
                <span class="label">Just resolved</span>
                <span class="count-badge">{resolvedRows.length}</span>
                <span class="muted small">stays 10 min so a recovery is never silent</span>
              </div>
              <div class="attention__rows">
                {#each resolvedRows as row (row.key)}
                  <AttentionRow {row} fresh={Boolean(freshKeys[row.key])} />
                {/each}
              </div>
            {/if}
          </div>
        {/if}

        <div class="timeline-block">
          <div class="timeline-block__head">
            <div class="timeline-block__title">
              <span class="section-title">Last 24 hours</span>
              <span class="muted small">each bar is 30 min, coloured by its worst moment</span>
            </div>
            {#if timelineRes.data}
              <div class="timeline-legend">
                <span><i class="legend-dot slot--ok"></i> {hours.quiet.toFixed(1)} h quiet</span>
                <span><i class="legend-dot slot--failed"></i> {hours.warning.toFixed(1)} h warning</span>
                <span><i class="legend-dot slot--outage"></i> {hours.down.toFixed(1)} h down</span>
                {#if hours.noData > 0}
                  <span><i class="legend-dot slot--no_data"></i> {hours.noData.toFixed(1)} h no data</span>
                {/if}
              </div>
            {/if}
          </div>
          {#if timelineRes.error && !timelineRes.data}
            <div class="inline-error">Couldn't load the last 24 hours · <button type="button" class="link link--button" onclick={loadTimeline}>Retry</button></div>
          {:else if timelineRes.loading && !timelineRes.data}
            <div class="empty-note">Loading the last 24 hours…</div>
          {:else if timelineSlots.length === 0}
            <div class="timeline-strip">
              {#each Array(48) as _, i (i)}<span class="slot slot--no_data"></span>{/each}
            </div>
          {:else}
            <div class="timeline-strip">
              {#each timelineSlots as slot, i (i)}
                <button
                  type="button"
                  class={slotClass(slot)}
                  title={slotTitle(i, slot)}
                  aria-label={slotTitle(i, slot)}
                  onclick={() => openSlot(i)}
                ></button>
              {/each}
            </div>
          {/if}
          <div class="timeline-axis">
            <span>{clock(now - DAY)}</span><span>{clock(now - 16 * 3600 * 1000)}</span><span>{clock(now - 8 * 3600 * 1000)}</span><span>now</span>
          </div>
        </div>
      </section>

      <HostTiles host={host} settings={settings} />

      <div class="grid-2 grid-2--wide-left">
        <section class="card uptime-card">
          <div class="card__head">
            <div>
              <h2 class="card__title">Uptime</h2>
              <p class="card__sub">{probesNote(settings)}</p>
            </div>
          </div>
          {#if uptimeShown.length === 0}
            <div class="empty-note">No uptime checks yet. Add a URL to start probing.</div>
          {:else}
            <div class="uptime-table">
              <div class="uptime-row uptime-row--head">
                <span>Target</span>
                <span class="center">Last 24h</span>
                <span class="right">p95</span>
                <span class="right">Uptime</span>
              </div>
              {#each uptimeShown as item (item.target.id)}
                <a class="uptime-row uptime-row--link" href={`/uptime/${encodeURIComponent(item.target.name)}`} data-link>
                  <div class="uptime-target">
                    <span class="status-dot tone-dot-{item.tone}"></span>
                    <div class="uptime-target__text">
                      <span class="uptime-target__name">{item.target.name}</span>
                      <span class="uptime-target__url mono">{item.target.source}</span>
                    </div>
                    <span class="uptime-target__reason tone-{item.tone}">{item.caption}</span>
                  </div>
                  <div class="uptime-ticks" aria-hidden="true">
                    {#each timelineRes.data?.targets?.[item.target.id] ?? Array(48) as slot, i (i)}
                      <span class="uptime-tick slot--{slot}"></span>
                    {/each}
                  </div>
                  <div class="uptime-value mono">{item.p95}</div>
                  <div class="uptime-value mono">{item.percent ?? '—'}</div>
                </a>
              {/each}
            </div>
            {#if moreUptime > 0}
              <div class="card__foot"><a class="link" href="/uptime" data-link>{moreUptime} more · Uptime <Icon name="arrow-right" size={12} /></a></div>
            {/if}
            <div class="card__foot card__foot--split">
              <a class="link" href="/uptime" data-link>Manage targets <Icon name="arrow-right" size={12} /></a>
              <span class="muted small">p95 and uptime leave out planned restarts</span>
            </div>
          {/if}
        </section>

        <section class="card containers-card">
          <div class="card__head">
            <div>
              <h2 class="card__title">Containers</h2>
              <p class="card__sub">{containersNote(containers, settings)}</p>
            </div>
          </div>
          {#if containerItems.length === 0}
            <div class="empty-note">No containers with the argus.monitor=true label yet.</div>
          {:else}
            <div class="container-summary">
              {#each summaryContainers.rows as item (item.target.id)}
                <a class="container-summary__row" href={`/containers/${encodeURIComponent(item.name)}`} data-link>
                  <span class="cs-left">
                    <Icon name="box" size={15} />
                    <span class="cs-name">{item.name}</span>
                  </span>
                  <span class="cs-right">
                    {#if item.reason}
                      <span class="cs-reason tone-{item.reasonTone}">{item.reason}</span>
                    {:else}
                      <span class="cs-reason muted">quiet</span>
                    {/if}
                    <span class="pill pill--{item.pillTone}">{item.pillLabel}</span>
                  </span>
                </a>
              {/each}
              {#if summaryContainers.stack}
                <div class="container-summary__row container-summary__row--stack">
                  <span class="cs-stack-names">{summaryContainers.stack.names.join(' · ')}</span>
                  <span class="muted small">
                    {summaryContainers.stack.count} {summaryContainers.stack.quietCount === summaryContainers.stack.count ? 'quiet' : 'more'}
                  </span>
                </div>
              {/if}
            </div>
            <div class="card__foot">
              <a class="link" href="/containers" data-link>All containers <Icon name="arrow-right" size={12} /></a>
            </div>
          {/if}
        </section>
      </div>

      <div class="grid-2 grid-2--wide-left">
        <section class="card chart-card">
          <div class="card__head">
            <div>
              <h2 class="card__title">Response time</h2>
              <p class="card__sub">p95 of all checks · gaps stay gaps</p>
            </div>
            <div class="chart-stat">
              <strong>{latestP95 ? `${latestP95.value} ms` : '—'}</strong>
              <span>p95 · latest bucket</span>
            </div>
          </div>
          {#if latencyRes.error && !latencyRes.data}
            <div class="inline-error">Couldn't load response time · <button type="button" class="link link--button" onclick={loadLatency}>Retry</button></div>
          {:else if latencyRes.loading && !latencyRes.data}
            <div class="empty-note">Loading response time…</div>
          {:else if latencyPoints.length === 0}
            <div class="empty-note">No checks in the last 24 hours. The chart stays empty rather than drawing zeros.</div>
          {:else}
            <EChart option={latencyOption} height={230} ariaLabel="p95 response time over the last 24 hours" />
            <div class="chart-note">A gap means no checks (shaded) or only failed checks — never zero latency.</div>
          {/if}
        </section>

        <section class="card logs-card">
          <div class="card__head">
            <div>
              <h2 class="card__title">Log matches</h2>
              <p class="card__sub">per hour · coloured by rule severity</p>
            </div>
            <div class="chart-stat">
              <strong>{logsRes.data ? logMatches24h : '—'}</strong>
              <span>in 24h</span>
            </div>
          </div>
          {#if logsRes.error && !logsRes.data}
            <div class="inline-error">Couldn't load log matches · <button type="button" class="link link--button" onclick={loadLogs}>Retry</button></div>
          {:else if logsRes.loading && !logsRes.data}
            <div class="empty-note">Loading log matches…</div>
          {:else}
            <div class="bar-chart" role="img" aria-label="Log matches per hour over the last 24 hours">
              {#each logBuckets as b, i (i)}
                <span
                  class="bar-chart__bar {bucketBarClass(b.worst)}"
                  style={`height:${logBarHeight(b.count)}`}
                  title={`${clock(b.start)} · ${b.count} ${b.count === 1 ? 'match' : 'matches'}`}
                ></span>
              {/each}
            </div>
            <div class="bar-axis">
              <span>{clock(now - DAY)}</span><span>{clock(now - 16 * 3600 * 1000)}</span><span>{clock(now - 8 * 3600 * 1000)}</span><span>now</span>
            </div>
            <div class="rules-block">
              <div class="rules-head">
                <span class="label">Rules</span>
                <span class="muted small">rules that matched in 24 h</span>
              </div>
              {#if rulesShown.length === 0}
                <div class="empty-note empty-note--small">No log lines matched a rule in the last 24 hours.</div>
              {:else}
                {#each rulesShown as group (group.key)}
                  <div class="rule-row">
                    <span class="status-dot tone-dot-{sevTone(group.severity)}"></span>
                    <span class="rule-row__name mono" title={group.message}>{group.message}</span>
                    <span class="rule-row__target">{group.targetName} · {group.severity === 2 ? 'warning' : group.severity <= 1 ? 'critical' : 'info'}</span>
                    <span class="rule-row__count mono">{group.count}</span>
                  </div>
                {/each}
              {/if}
              <div class="card__foot card__foot--flush">
                <a class="link" href="/history?tab=logs&range=24h" data-link>All matches <Icon name="arrow-right" size={12} /></a>
              </div>
            </div>
          {/if}
        </section>
      </div>

      <section class="card recent-card">
        <div class="card__head">
          <div>
            <h2 class="card__title">Recent activity</h2>
            <p class="card__sub">the last 8 alerts of warning and above · newest first</p>
          </div>
          {#if olderToday > 0}
            <a class="link" href="/alerts?range=24h" data-link>{olderToday} older today · Alerts <Icon name="arrow-right" size={12} /></a>
          {/if}
        </div>
        {#if alertsRes.error && !alertsRes.data}
          <div class="inline-error">Couldn't load alerts · <button type="button" class="link link--button" onclick={loadAlerts}>Retry</button></div>
        {:else if alertsRes.loading && !alertsRes.data}
          <div class="empty-note">Loading recent activity…</div>
        {:else if recentShown.length === 0}
          <div class="empty-note">No warnings in 24 h.</div>
        {:else}
          <div class="recent-grid">
            {#each recentShown as alert (alert.id)}
              <div class="recent-row">
                <span class="recent-time mono">{clock(alert.created_at)}</span>
                <span class="status-dot tone-dot-{sevTone(alert.severity)}"></span>
                <span class="recent-msg" title={alert.details}>{alert.details}</span>
                <span class="recent-source" title={recentSourceName(alert)}>{recentSourceName(alert)}</span>
              </div>
            {/each}
          </div>
        {/if}
      </section>
    </div>
  {/if}
{/if}
