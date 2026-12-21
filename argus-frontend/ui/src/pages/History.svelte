<script lang="ts">
  import EChart from '../components/EChart.svelte';
  import HostTiles from '../components/HostTiles.svelte';
  import Icon from '../components/Icon.svelte';
  import { api } from '../lib/api';
  import {
    clock,
    clockWithDate,
    dayMonth,
    dayStartFromKey,
    durationExact,
    elapsedLong,
    fmtMs,
    fmtNum,
    toMs,
    uptimePercent,
    weekdayShort,
  } from '../lib/format';
  import { latencyLineOption, slowestBuckets, totalChecks } from '../lib/logic/charts';
  import {
    dayCellPercent,
    logMatchBuckets,
    targetColorIndex,
    targetsById,
  } from '../lib/logic/summaries';
  import { queryParam, setQuery } from '../lib/router.svelte';
  import { resource } from '../lib/resource.svelte';
  import { store } from '../lib/store.svelte';
  import { palette } from '../lib/theme';
  import { SEV, severityName } from '../lib/types';
  import type {
    DailyResponse,
    Incident,
    IncidentsResponse,
    LatencySeries,
    LogMatchRow,
  } from '../lib/types';

  const latencyRes = resource<LatencySeries>();
  const dailyRes = resource<DailyResponse>();
  const incidentsRes = resource<IncidentsResponse>();
  const logsRes = resource<LogMatchRow[]>();

  let hiddenIds = $state<string[]>([]);
  let logsLimit = $state(100);
  let timers: Record<string, ReturnType<typeof setTimeout>> = {};
  let pickerEl: HTMLDetailsElement | undefined = $state();
  let daysScrollEl: HTMLDivElement | undefined = $state();
  let daysScrollKey = '';
  const tabEls: Record<string, HTMLAnchorElement | undefined> = {};

  const now = $derived(store.now);
  const targets = $derived(store.status.data?.targets ?? []);
  const probes = $derived(targets.filter((t) => t.kind === 'probe'));
  const byId = $derived(targetsById(targets));
  const probesById = $derived(new Map(probes.map((t) => [t.id, t])));
  const settings = $derived(store.settings);

  const tab = $derived.by(() => {
    const raw = queryParam('tab', 'checks');
    return ['checks', 'host', 'logs', 'outages'].includes(raw) ? raw : 'checks';
  });
  const range = $derived.by(() => {
    const raw = queryParam('range', '24h');
    return raw === '7d' || raw === '14d' ? raw : '24h';
  });
  const rangeMs = $derived(range === '24h' ? 86400_000 : range === '14d' ? 14 * 86400_000 : 7 * 86400_000);
  const days = $derived(range === '24h' ? 1 : range === '14d' ? 14 : 7);
  const bucket = $derived(range === '24h' ? '15m' : range === '14d' ? '1h' : '30m');
  const bucketLabel = $derived(range === '24h' ? '15-minute' : range === '14d' ? '1-hour' : '30-minute');
  const pointsExpected = $derived(Math.round(rangeMs / (bucket === '15m' ? 900_000 : bucket === '30m' ? 1_800_000 : 3_600_000)));

  const targetsParam = $derived(queryParam('targets'));
  const selectedIds = $derived.by(() => {
    const raw = targetsParam.trim();
    if (!raw) return null;
    if (raw === 'none') return [];
    const known = new Set(probes.map((t) => t.id));
    const ids = raw.split(',').filter((id) => known.has(id));
    return ids.length > 0 ? ids : null;
  });
  const targetFilter = $derived(queryParam('target'));
  const fromParam = $derived(queryParam('from'));
  const toParam = $derived(queryParam('to'));

  const colorIndex = $derived(targetColorIndex(probes));
  const pal = $derived(palette(store.resolvedTheme));
  const orderedProbes = $derived(
    [...probes].sort((a, b) => (colorIndex.get(a.id) ?? 0) - (colorIndex.get(b.id) ?? 0) || a.name.localeCompare(b.name)),
  );
  function targetColor(id: string): string {
    const idx = colorIndex.get(id) ?? 0;
    return pal.chart[idx % pal.chart.length]!;
  }

  const selectedSet = $derived(new Set(selectedIds ?? probes.map((t) => t.id)));
  const selectedProbes = $derived(orderedProbes.filter((t) => selectedSet.has(t.id)));
  const chartProbes = $derived(selectedProbes.filter((t) => !hiddenIds.includes(t.id)));
  const allProbeIds = $derived(new Set(probes.map((t) => t.id)));

  function loadLatency(): void {
    void latencyRes.load((signal) => api.latency({ since: range, bucket, group: 'target' }, signal));
  }
  function loadDaily(): void {
    void dailyRes.load((signal) => api.uptimeDaily({ days, target_id: undefined }, signal));
  }
  function loadIncidentsRange(): void {
    if (tab === 'outages' && fromParam && toParam) {
      void incidentsRes.load((signal) => api.incidents({ since: fromParam, until: toParam }, signal));
    } else {
      void incidentsRes.load((signal) => api.incidents({ since: range }, signal));
    }
  }
  function loadLogs(): void {
    const since = new Date(store.clockNow() - rangeMs).toISOString();
    void logsRes.load((signal) => api.logMatches({ since }, signal));
  }

  $effect(() => {
    const t = tab;
    const r = range;
    const d = days;
    const b = bucket;
    const f = fromParam;
    const to = toParam;
    if (t === 'checks') {
      loadLatency();
      loadDaily();
      loadIncidentsRange();
    } else if (t === 'logs') {
      loadLogs();
    } else if (t === 'outages') {
      loadIncidentsRange();
    }
    return () => {
      for (const timer of Object.values(timers)) clearTimeout(timer);
      latencyRes.abort();
      dailyRes.abort();
      incidentsRes.abort();
      logsRes.abort();
    };
  });

  function debounced(key: string, fn: () => void): void {
    if (timers[key]) clearTimeout(timers[key]);
    timers[key] = setTimeout(() => {
      delete timers[key];
      fn();
    }, 300);
  }

  $effect(() => {
    return store.onLive((evt) => {
      if (document.hidden && evt.type !== 'refresh') return;
      if (evt.type === 'poll' || evt.type === 'sync' || evt.type === 'refresh') {
        if (tab === 'checks') {
          loadLatency();
          loadDaily();
          loadIncidentsRange();
        } else if (tab === 'logs') loadLogs();
        else if (tab === 'outages') loadIncidentsRange();
        return;
      }
      if (tab === 'checks') {
        if (evt.type === 'probes') {
          debounced('latency', loadLatency);
          debounced('daily', loadDaily);
          debounced('incidents', loadIncidentsRange);
        }
        if (evt.type === 'alert' || evt.type === 'docker') debounced('incidents', loadIncidentsRange);
        if (evt.type === 'target') {
          debounced('latency', loadLatency);
          debounced('daily', loadDaily);
          debounced('incidents', loadIncidentsRange);
        }
      } else if (tab === 'logs') {
        if (evt.type === 'log_match') debounced('logs', loadLogs);
      } else if (tab === 'outages') {
        if (evt.type === 'probes' || evt.type === 'docker' || evt.type === 'target' || evt.type === 'alert') {
          debounced('incidents', loadIncidentsRange);
        }
      }
    });
  });

  $effect(() => {
    void tab;
    void range;
    void targetFilter;
    logsLimit = 100;
  });

  // ------------------------------------------------------------- queries --

  function setTab(next: string): void {
    setQuery(
      { tab: next === 'checks' ? null : next, target: null, from: null, to: null, page: null },
      '/history',
    );
  }
  function setRange(next: '24h' | '7d' | '14d'): void {
    setQuery({ range: next === '24h' ? null : next, from: null, to: null }, '/history');
  }
  function toggleTarget(id: string): void {
    const current = new Set(selectedIds ?? probes.map((t) => t.id));
    if (current.has(id)) current.delete(id);
    else current.add(id);
    const next = [...current];
    if (next.length === 0) {
      setQuery({ targets: 'none' }, '/history');
    } else if (next.length === probes.length) {
      setQuery({ targets: null }, '/history');
    } else {
      setQuery({ targets: next.join(',') }, '/history');
    }
  }
  function onTabKey(e: KeyboardEvent, idx: number): void {
    if (e.key !== 'ArrowRight' && e.key !== 'ArrowLeft' && e.key !== 'Home' && e.key !== 'End') return;
    e.preventDefault();
    const nextIdx =
      e.key === 'ArrowRight'
        ? (idx + 1) % tabs.length
        : e.key === 'ArrowLeft'
          ? (idx - 1 + tabs.length) % tabs.length
          : e.key === 'Home'
            ? 0
            : tabs.length - 1;
    const nextTab = tabs[nextIdx]!;
    tabEls[nextTab.key]?.focus();
    setTab(nextTab.key);
  }
  function clearTargets(): void {
    setQuery({ targets: null }, '/history');
  }
  function toggleHidden(id: string): void {
    hiddenIds = hiddenIds.includes(id) ? hiddenIds.filter((x) => x !== id) : [...hiddenIds, id];
  }
  function clearNameTarget(): void {
    setQuery({ target: null }, '/history');
  }
  function clearInterval(): void {
    setQuery({ from: null, to: null }, '/history');
  }
  function positionPicker(): void {
    requestAnimationFrame(() => {
      const details = pickerEl;
      const menu = details?.querySelector<HTMLElement>('.picker__menu');
      if (!details || !menu) return;
      menu.style.left = '0px';
      const menuRect = menu.getBoundingClientRect();
      const detailsLeft = details.getBoundingClientRect().left;
      const overflowRight = menuRect.right - (window.innerWidth - 12);
      if (overflowRight > 0) {
        const minLeft = 12 - detailsLeft;
        menu.style.left = `${Math.max(minLeft, -overflowRight)}px`;
      }
    });
  }

  // ------------------------------------------------------------- derived --

  const latencyData = $derived(latencyRes.data);
  const chartSeries = $derived.by(() => {
    const data = latencyData;
    if (!data) return [];
    return chartProbes.map((t) => ({
      id: t.id,
      name: t.name,
      color: targetColor(t.id),
      points: data.series[t.id] ?? [],
    }));
  });
  const chartTo = $derived(toMs(latencyData?.at) ?? now);
  const chartOption = $derived(
    latencyLineOption({
      series: chartSeries,
      palette: pal,
      from: chartTo - rangeMs,
      to: chartTo,
      bucketS: latencyData?.bucket_s ?? (bucket === '15m' ? 900 : bucket === '30m' ? 1800 : 3600),
    }),
  );

  const checksTotal = $derived(latencyData ? totalChecks(latencyData, selectedSet) : null);
  const slowest = $derived(latencyData ? slowestBuckets(latencyData, probes, selectedSet) : null);

  const probeIncidents = $derived.by(() => {
    const items = incidentsRes.data?.items ?? [];
    return items.filter(
      (i) => i.kind === 'probe' && selectedSet.has(i.target_id) && !i.planned,
    );
  });
  const closedIncidents = $derived(probeIncidents.filter((i) => i.state === 'closed'));
  const openIncidents = $derived(probeIncidents.filter((i) => i.state === 'open'));
  const unclosedIncidents = $derived(probeIncidents.filter((i) => i.state === 'unclosed'));
  const downtime = $derived.by(() => {
    let closedS = 0;
    let openS = 0;
    for (const inc of closedIncidents) {
      const s = toMs(inc.started_at);
      const e = toMs(inc.ended_at);
      const dur = inc.duration_s ?? (s != null && e != null ? Math.max(0, (e - s) / 1000) : 0);
      closedS += dur;
    }
    for (const inc of openIncidents) {
      const s = toMs(inc.started_at);
      const dur = inc.duration_s ?? (s != null ? Math.max(0, (now - s) / 1000) : 0);
      openS += dur;
    }
    return { closedS, openS, totalS: closedS + openS };
  });
  const longest = $derived.by(() => {
    let max = 0;
    for (const inc of probeIncidents) {
      const s = toMs(inc.started_at);
      const e = toMs(inc.ended_at);
      const dur = inc.duration_s ?? (inc.state === 'open' && s != null ? Math.max(0, (now - s) / 1000) : s != null && e != null ? Math.max(0, (e - s) / 1000) : 0);
      if (dur > max) max = dur;
    }
    return max;
  });
  const openNames = $derived([...new Set(openIncidents.map((i) => i.name))].join(', '));

  const dailyDays = $derived(
    [...(dailyRes.data?.days ?? [])].sort((a, b) => a.date.localeCompare(b.date)),
  );
  const todayDay = $derived(dailyDays.find((d) => !d.closed) ?? null);
  const anyNoData = $derived(
    orderedProbes.some((t) =>
      dailyDays.some((d) => {
        const cell = d.targets?.[t.id];
        return !cell || cell.checks === 0 || cell.worst === 'no_data' || cell.worst === 'none';
      }),
    ),
  );

  $effect(() => {
    const list = dailyDays;
    if (tab !== 'checks') {
      daysScrollKey = '';
      return;
    }
    if (list.length === 0 || !daysScrollEl) return;
    const key = `${range}:${list[0]!.date}:${list[list.length - 1]!.date}`;
    if (daysScrollKey === key) return;
    daysScrollKey = key;
    requestAnimationFrame(() => {
      if (daysScrollEl) daysScrollEl.scrollLeft = daysScrollEl.scrollWidth;
    });
  });

  function worstTone(worst: string | undefined, checks: number): string {
    if (!worst || worst === 'no_data' || worst === 'none' || checks === 0) return 'none';
    if (worst === 'outage') return 'outage';
    if (worst === 'failed') return 'failed';
    return 'ok';
  }

  // Logs tab
  const logRows = $derived(logsRes.data ?? []);
  const filteredLogs = $derived.by(() => {
    if (!targetFilter) return logRows;
    return logRows.filter((m) => {
      const t = byId.get(m.target_id);
      return t?.name === targetFilter;
    });
  });
  const visibleLogs = $derived(filteredLogs.slice(0, logsLimit));
  const logBuckets = $derived(logMatchBuckets(filteredLogs, rangeMs, now));
  const logMax = $derived(Math.max(1, ...logBuckets.map((b) => b.count)));
  function bucketBarClass(worst: number | null): string {
    if (worst == null) return 'is-empty';
    if (worst <= SEV.error) return 'sev-critical';
    if (worst === SEV.warning) return 'sev-warning';
    return 'sev-quiet';
  }
  function logBarHeight(count: number): string {
    if (count === 0) return '0px';
    return `${Math.max(6, Math.round((count / logMax) * 72))}px`;
  }
  function sevTone(level: number): string {
    if (level <= SEV.error) return 'down';
    if (level === SEV.warning) return 'warn';
    return 'idle';
  }
  function logTargetName(m: LogMatchRow): string {
    return byId.get(m.target_id)?.name ?? m.target_id;
  }

  // Outages tab
  const outageItems = $derived.by(() => {
    let items = [...(incidentsRes.data?.items ?? [])];
    if (targetFilter) items = items.filter((i) => i.name === targetFilter);
    return items.sort((a, b) => (toMs(b.started_at) ?? 0) - (toMs(a.started_at) ?? 0));
  });
  const outageStats = $derived.by(() => {
    const stats = incidentsRes.data?.stats;
    const items = targetFilter ? outageItems : (incidentsRes.data?.items ?? []);
    const nonPlanned = items.filter((i) => !i.planned);
    const open = nonPlanned.filter((i) => i.state === 'open');
    let closedS = 0;
    let openS = 0;
    let longestS = 0;
    let unclosed = 0;
    for (const inc of nonPlanned) {
      if (inc.state === 'unclosed') {
        unclosed++;
        continue;
      }
      const s = toMs(inc.started_at);
      const e = toMs(inc.ended_at);
      const dur =
        inc.duration_s ??
        (inc.state === 'open' && s != null ? Math.max(0, (now - s) / 1000) : s != null && e != null ? Math.max(0, (e - s) / 1000) : 0);
      if (inc.state === 'open') openS += dur;
      else closedS += dur;
      if (dur > longestS) longestS = dur;
    }
    return {
      count: stats && !targetFilter ? Math.max(0, (stats.count ?? 0) - (stats.planned ?? 0)) : nonPlanned.length,
      open: open.length,
      openNames: [...new Set(open.map((i) => i.name))].join(', '),
      totalS: stats && !targetFilter ? (stats.total_s ?? 0) : closedS + openS,
      closedS,
      openS,
      longestS: stats && !targetFilter ? (stats.longest_s ?? 0) : longestS,
      unclosed: stats && !targetFilter ? (stats.unclosed ?? 0) : unclosed,
      planned: stats && !targetFilter ? (stats.planned ?? 0) : items.filter((i) => i.planned).length,
    };
  });
  function outageRange(inc: Incident): string {
    const start = toMs(inc.started_at);
    const startText = start == null ? '—' : `${dayMonth(start)} ${clock(start)}`;
    if (inc.state === 'open') return `${startText} → now`;
    if (inc.state === 'unclosed') return `${startText} → —`;
    const end = toMs(inc.ended_at);
    return `${startText} → ${end == null ? '—' : `${dayMonth(end)} ${clock(end)}`}`;
  }
  function outageDuration(inc: Incident): string {
    if (inc.state === 'unclosed') return '—';
    if (inc.duration_s != null) return inc.state === 'open' ? elapsedLong(inc.duration_s) : durationExact(inc.duration_s);
    const s = toMs(inc.started_at);
    const e = toMs(inc.ended_at);
    if (inc.state === 'open' && s != null) return elapsedLong((now - s) / 1000);
    return s != null && e != null ? durationExact((e - s) / 1000) : '—';
  }
  function outageReason(inc: Incident): string {
    if (inc.planned) return 'planned restart';
    if (inc.reason === 'probe failed') return 'failed checks';
    return inc.reason || 'outage';
  }

  let showSkeleton = $state(false);
  const primaryLoading = $derived(
    (!store.status.loaded && !store.status.error) ||
      (tab === 'checks' && !latencyRes.data && !latencyRes.error) ||
      (tab === 'logs' && !logsRes.data && !logsRes.error) ||
      (tab === 'outages' && !incidentsRes.data && !incidentsRes.error),
  );
  $effect(() => {
    if (!primaryLoading) {
      showSkeleton = false;
      return;
    }
    const t = setTimeout(() => (showSkeleton = true), 150);
    return () => {
      clearTimeout(t);
      showSkeleton = false;
    };
  });

  const tabs = [
    { key: 'checks', label: 'Checks', badge: '' },
    { key: 'host', label: 'Host', badge: 'not recorded' },
    { key: 'logs', label: 'Log matches', badge: '' },
    { key: 'outages', label: 'Outages', badge: '' },
  ];
  const ranges: ('24h' | '7d' | '14d')[] = ['24h', '7d', '14d'];
  const fromToLabel = $derived(
    fromParam && toParam ? `${clock(fromParam)}–${clock(toParam)}` : '',
  );

</script>

<svelte:window
  onkeydown={(e) => { if (e.key === 'Escape' && pickerEl?.open) pickerEl.open = false; }}
  onclick={(e) => {
    if (!pickerEl?.open) return;
    if (e.target instanceof Node && pickerEl.contains(e.target)) return;
    pickerEl.open = false;
  }}
/>

{#if showSkeleton}
  <div class="page-head">
    <div class="sk sk--line" style="width:140px;height:30px"></div>
    <div class="sk sk--line" style="width:420px;height:14px;margin-top:10px"></div>
  </div>
  <div class="sk sk--line" style="width:360px;height:20px;margin-bottom:16px"></div>
  <div class="card sk-card"><div class="sk-row">{#each Array(4) as _, i (i)}<div style="flex:1"><div class="sk sk--line" style="width:50%"></div><div class="sk sk--line" style="width:40%;height:24px;margin-top:10px"></div><div class="sk sk--line" style="width:70%"></div></div>{/each}</div></div>
  <div class="card sk-card" style="margin-top:16px;height:320px"><div class="sk sk--line" style="width:180px"></div><div class="sk sk--block" style="width:100%;height:220px;margin-top:18px"></div></div>
{:else if store.status.error && !store.status.data}
  <div class="page-head"><h1>History</h1></div>
  <section class="card empty-card">
    <Icon name="alert-circle" size={20} />
    <div><h2>Couldn't load history</h2><p class="muted">{store.status.error}</p></div>
    <button type="button" class="btn btn--ghost" onclick={() => store.loadStatus()}>Retry</button>
  </section>
{:else}
  <div class="page-head">
    <h1>History</h1>
    <p class="page-head__sub">{#if settings?.retention_s}Kept {Math.round((settings.retention_s ?? 0) / 86400)} days ·{' '}{/if}a chart line never has more than ~340 points; longer ranges use wider buckets</p>
  </div>

  <div class="tabs" role="tablist" aria-label="History sections">
    {#each tabs as t (t.key)}
      <a
        class="tab"
        class:is-active={tab === t.key}
        role="tab"
        aria-selected={tab === t.key}
        tabindex={tab === t.key ? 0 : -1}
        href="/history"
        bind:this={tabEls[t.key]}
        onkeydown={(e) => onTabKey(e, tabs.findIndex((item) => item.key === t.key))}
        onclick={(e) => {
          e.preventDefault();
          setTab(t.key);
        }}
      >
        {t.label}
        {#if t.badge}<span class="tab__badge">{t.badge}</span>{/if}
      </a>
    {/each}
  </div>

  {#if tab !== 'host'}
    <div class="history-toolbar">
      <div class="filter-group">
        <span class="filter-label">Range</span>
        <div class="segmented segmented--sm" role="group" aria-label="History range">
          {#each ranges as r (r)}
            <button type="button" class:is-active={range === r} aria-pressed={range === r} onclick={() => setRange(r)}>{r}</button>
          {/each}
        </div>
      </div>
      {#if tab === 'checks'}
        <div class="filter-group">
          <span class="filter-label">Targets</span>
          <button type="button" class="seg-btn" class:is-active={selectedIds == null} onclick={clearTargets}>All targets</button>
          <details
            class="picker"
            bind:this={pickerEl}
            ontoggle={(e) => { if ((e.currentTarget as HTMLDetailsElement).open) positionPicker(); }}
          >
            <summary class="seg-btn" class:is-active={selectedIds != null}>
              Pick…{#if selectedIds} ({selectedIds.length}){/if}
            </summary>
            <div class="picker__menu">
              {#each orderedProbes as t (t.id)}
                <label class="picker__item">
                  <input type="checkbox" checked={selectedSet.has(t.id)} onchange={() => toggleTarget(t.id)} />
                  <span class="legend-dash" style={`background:${targetColor(t.id)}`}></span>
                  <span>{t.name}</span>
                </label>
              {/each}
              {#if probes.length === 0}<span class="muted small">No uptime targets</span>{/if}
            </div>
          </details>
        </div>
      {/if}
      {#if targetFilter && tab !== 'checks'}
        <button type="button" class="filter-chip" onclick={clearNameTarget} title="Clear target filter">
          Target: {targetFilter} <Icon name="x" size={12} />
        </button>
      {/if}
      {#if tab === 'outages' && fromToLabel}
        <button type="button" class="filter-chip" onclick={clearInterval} title="Clear the selected interval">
          Interval: {fromToLabel} <Icon name="x" size={12} />
        </button>
      {/if}
    </div>
  {/if}

  {#if tab === 'host'}
    <div class="stack">
      <section class="card host-empty-card">
        <div class="host-empty-card__row">
          <span class="host-empty-card__icon"><Icon name="clock" size={20} /></span>
          <div>
            <h2>Host history isn't recorded yet</h2>
            <p class="muted">
              The collector samples CPU, memory and disk {settings?.host_interval_s ? `every ${settings.host_interval_s} s` : 'regularly'} and keeps only the latest sample. Network isn't sampled at all. So there is nothing to draw here, and Argus won't draw lines it doesn't have.
            </p>
          </div>
        </div>
      </section>

      <div class="section-head section-head--page">
        <div>
          <span class="section-title">What Argus has right now</span>
          <span class="muted small">the same tiles as on Overview</span>
        </div>
      </div>
      <HostTiles host={store.host} settings={settings} />

      <section class="card approval-card">
        <div class="approval-card__head">
          <h2>What it needs from the backend</h2>
          <span class="badge-amber">needs approval</span>
        </div>
        <ol class="approval-list">
          <li>One row per minute in a new <code class="inline-code">host_samples</code> table: average and max of the four 15-s samples for CPU, memory, disk, plus network rx/tx bytes.</li>
          <li>1,440 rows a day, about 20,000 for 14 days. The same retention job deletes them.</li>
          <li><code class="inline-code">GET /v1/api/host/history?since=…&amp;bucket=…</code> returns at most ~340 points, like the checks chart.</li>
        </ol>
        <p class="muted approval-card__foot">
          Then this tab gets four charts (CPU, memory, disk, network) with the {#if settings?.host_warning_pct != null && settings?.host_critical_pct != null}{settings.host_warning_pct}% and {settings.host_critical_pct}% {/if}warning and critical lines, and the host tiles on Overview get a 24 h sparkline.
        </p>
      </section>
    </div>
  {:else if tab === 'checks'}
    <div class="stack">
      <section class="card summary-row" aria-label="Range summary">
        <div class="summary-tile">
          <span class="stat__label">Checks</span>
          <strong class="stat__value">{checksTotal != null ? fmtNum(checksTotal) : '—'}</strong>
          <span class="stat__sub">{selectedProbes.length} {selectedProbes.length === 1 ? 'target' : 'targets'}{settings?.probe_interval_s ? ` · every ${settings.probe_interval_s} s` : ''}</span>
        </div>
        <div class="summary-tile">
          <span class="stat__label">Outages</span>
          <strong class="stat__value" class:is-red={probeIncidents.length > 0}>{incidentsRes.data ? probeIncidents.length : '—'}</strong>
          <span class="stat__sub">
            {#if incidentsRes.error && !incidentsRes.data}
              couldn't load · <button type="button" class="link link--button" onclick={loadIncidentsRange}>Retry</button>
            {:else if !incidentsRes.data}
              loading…
            {:else if openIncidents.length > 0}
              {openIncidents.length} still going{#if openNames}{' · '}{openNames}{/if}
            {:else if closedIncidents.length > 0}
              {closedIncidents.length} closed
            {:else}
              none in range
            {/if}
          </span>
        </div>
        <div class="summary-tile">
          <span class="stat__label">Downtime</span>
          <strong class="stat__value">{incidentsRes.data ? elapsedLong(downtime.totalS) : '—'}</strong>
          <span class="stat__sub">
            {#if incidentsRes.error && !incidentsRes.data}
              unavailable
            {:else if downtime.closedS > 0 && downtime.openS > 0}
              {elapsedLong(downtime.closedS)} closed + {elapsedLong(downtime.openS)} ongoing
            {:else if downtime.openS > 0}
              {elapsedLong(downtime.openS)} ongoing
            {:else if unclosedIncidents.length > 0}
              {unclosedIncidents.length} unclosed not counted
            {:else if downtime.totalS > 0}
              measured downtime
            {:else}
              no measured downtime
            {/if}
          </span>
        </div>
        <div class="summary-tile">
          <span class="stat__label">Slowest half-hour</span>
          <strong class="stat__value">{slowest ? fmtMs(slowest.ms) : '—'}</strong>
          <span class="stat__sub">
            {#if slowest}
              {slowest.targetName} · {weekdayShort(slowest.at)} {clock(slowest.at)}
            {:else}
              no checks in range
            {/if}
          </span>
        </div>
      </section>

      <section class="card chart-card history-chart">
        <div class="card__head card__head--wrap">
          <div>
            <h2 class="card__title">Response time</h2>
            <p class="card__sub">p95 per target · {bucketLabel} buckets · {pointsExpected} points per line</p>
          </div>
          <div class="chart-legend-toggles">
            {#each selectedProbes as t (t.id)}
              <button
                type="button"
                class="legend-toggle"
                class:is-off={hiddenIds.includes(t.id)}
                aria-pressed={!hiddenIds.includes(t.id)}
                onclick={() => toggleHidden(t.id)}
              >
                <span class="legend-dash" style={`background:${targetColor(t.id)}`}></span>
                <span class="legend-toggle__name">{t.name}</span>
              </button>
            {/each}
          </div>
        </div>
        {#if latencyRes.error && !latencyRes.data}
          <div class="inline-error">Couldn't load response time · <button type="button" class="link link--button" onclick={loadLatency}>Retry</button></div>
        {:else if latencyRes.loading && !latencyRes.data}
          <div class="empty-note">Loading response time…</div>
        {:else if selectedProbes.length === 0}
          <div class="empty-note">No targets selected, or no checks in this range.</div>
        {:else if chartProbes.length === 0}
          <div class="empty-note">All targets are hidden by the legend. Click a target to show its line.</div>
        {:else if !latencyData}
          <div class="empty-note">Loading response time…</div>
        {:else}
          <EChart option={chartOption} height={280} ariaLabel="p95 response time per target" />
          <div class="chart-note">A gap means no checks or only failed checks — never zero latency. Click a target in the legend to hide or show its line.</div>
        {/if}
      </section>

      <section class="card uptime-days-card">
        <div class="card__head card__head--wrap">
          <div>
            <h2 class="card__title">Uptime by day</h2>
            <p class="card__sub">colour = worst moment of the day: an outage, failed checks below the threshold, or nothing</p>
          </div>
          <div class="timeline-legend">
            <span><i class="legend-dot legend-dot--ok"></i> all passed</span>
            <span><i class="legend-dot legend-dot--amber"></i> failed checks</span>
            <span><i class="legend-dot legend-dot--red"></i> outage</span>
            <span><i class="legend-dot legend-dot--muted"></i> no data</span>
          </div>
        </div>
        {#if dailyRes.error && !dailyRes.data}
          <div class="inline-error">Couldn't load uptime by day · <button type="button" class="link link--button" onclick={loadDaily}>Retry</button></div>
        {:else if orderedProbes.length === 0}
          <div class="empty-note">No uptime targets yet.</div>
        {:else if dailyDays.length === 0}
          <div class="empty-note">No daily uptime recorded for this range.</div>
        {:else}
          <div class="uptime-days-scroll" bind:this={daysScrollEl}>
            <div class="uptime-days" style={`--days:${dailyDays.length}`}>
              <div class="uptime-days__row uptime-days__row--head">
                <span></span>
                {#each dailyDays as day (day.date)}
                  {@const dayStart = dayStartFromKey(day.date)}
                  <span class="uptime-days__head" class:is-today={!day.closed} title={day.closed ? day.date : `${day.date} · today, still counting`}>
                    <span class="uptime-days__weekday">{weekdayShort(dayStart)}</span> {Number(day.date.slice(8, 10))}
                  </span>
                {/each}
              </div>
              {#each orderedProbes.filter((t) => selectedSet.has(t.id)) as t (t.id)}
                <div class="uptime-days__row">
                  <span class="uptime-days__name">
                    <span class="legend-dash" style={`background:${targetColor(t.id)}`}></span>
                    <span class="uptime-days__name-text">{t.name}</span>
                  </span>
                  {#each dailyDays as day (day.date)}
                    {@const cell = day.targets?.[t.id]}
                    {@const pct = cell ? dayCellPercent(cell.checks, cell.successes) : null}
                    {@const tone = worstTone(cell?.worst, cell?.checks ?? 0)}
                    <span
                      class="day-cell day-cell--{tone}"
                      title={`${day.date} · ${cell?.checks ?? 0} checks · ${cell?.worst ?? 'no data'}${day.closed ? '' : ' · today, unfinished'}`}
                    >
                      {pct ?? '—'}
                    </span>
                  {/each}
                </div>
              {/each}
            </div>
          </div>
          <div class="table-foot table-foot--inside">
            {#if todayDay}
              {@const ds = dayStartFromKey(todayDay.date)}
              {weekdayShort(ds)} {Number(todayDay.date.slice(8, 10))} runs until {clock(now)}.
            {/if}
            Hours without checks are left out of the percentage, not counted as up.{#if anyNoData}{' '}Days or hours with no checks show — and a grey cell.{/if}
          </div>
        {/if}
      </section>
    </div>
  {:else if tab === 'logs'}
    <div class="stack">
      <section class="card logs-history-card">
        <div class="card__head">
          <div>
            <h2 class="card__title">Log matches</h2>
            <p class="card__sub">{range === '24h' ? 'per hour' : range === '7d' ? 'per 6 hours' : 'per day'} · coloured by the heaviest severity · empty hour means zero, logs are read all the time</p>
          </div>
          <div class="chart-stat">
            <strong>{filteredLogs.length}</strong>
            <span>in {range}</span>
          </div>
        </div>
        {#if logsRes.error && !logsRes.data}
          <div class="inline-error">Couldn't load log matches · <button type="button" class="link link--button" onclick={loadLogs}>Retry</button></div>
        {:else if filteredLogs.length === 0}
          <div class="empty-note">No log lines matched a rule in this range{targetFilter ? ` for ${targetFilter}` : ''}.</div>
        {:else}
          <div class="bar-chart bar-chart--tall" role="img" aria-label="Log matches over time">
            {#each logBuckets as b, i (i)}
              <span
                class="bar-chart__bar {bucketBarClass(b.worst)}"
                style={`height:${logBarHeight(b.count)}`}
                title={`${clock(b.start)} · ${b.count} ${b.count === 1 ? 'match' : 'matches'}`}
              ></span>
            {/each}
          </div>
          <div class="bar-axis">
            <span>{clock(now - rangeMs)}</span><span>{clock(now - rangeMs / 2)}</span><span>now</span>
          </div>
        {/if}
      </section>

      <section class="card log-feed-card">
        <div class="card__head">
          <div>
            <h2 class="card__title">Matches</h2>
            <p class="card__sub">newest first · log lines are stored as the collector saw them</p>
          </div>
          <span class="muted small">{fmtNum(filteredLogs.length)} total</span>
        </div>
        {#if filteredLogs.length === 0}
          <div class="empty-note">Nothing matched.</div>
        {:else}
          <div class="log-feed">
            {#each visibleLogs as m (m.id)}
              <div class="log-feed__row">
                <span class="log-feed__time mono">{clockWithDate(m.created_at)}</span>
                <span class="log-feed__sev tone-{sevTone(m.severity)}">
                  <span class="status-dot"></span>{severityName(m.severity).toUpperCase()}
                </span>
                <span class="log-feed__target">{logTargetName(m)}</span>
                <code class="log-feed__msg">{m.message}</code>
              </div>
            {/each}
          </div>
          {#if filteredLogs.length > logsLimit}
            <div class="card__foot">
              <button type="button" class="link link--button" onclick={() => (logsLimit += 100)}>
                Show 100 more ({fmtNum(filteredLogs.length - logsLimit)} left)
              </button>
            </div>
          {/if}
        {/if}
      </section>
    </div>
  {:else}
    <div class="stack">
      <section class="card summary-row summary-row--outages" aria-label="Outage summary">
        <div class="summary-tile">
          <span class="stat__label">Outages</span>
          <strong class="stat__value" class:is-red={outageStats.count > 0}>{outageStats.count}</strong>
          <span class="stat__sub">
            {#if outageStats.open > 0}
              {outageStats.open} ongoing{#if outageStats.openNames}{' · '}{outageStats.openNames}{/if}
            {:else if outageStats.planned > 0}
              {outageStats.planned} planned excluded
            {:else}
              non-planned
            {/if}
          </span>
        </div>
        <div class="summary-tile">
          <span class="stat__label">Measured downtime</span>
          <strong class="stat__value">{durationExact(outageStats.totalS)}</strong>
          <span class="stat__sub">
            {#if outageStats.closedS > 0 && outageStats.openS > 0}
              {durationExact(outageStats.closedS)} closed + {durationExact(outageStats.openS)} ongoing
            {:else if outageStats.openS > 0}
              {durationExact(outageStats.openS)} ongoing
            {:else}
              sum of measured outages
            {/if}
          </span>
        </div>
        <div class="summary-tile">
          <span class="stat__label">Longest</span>
          <strong class="stat__value">{outageStats.longestS > 0 ? durationExact(outageStats.longestS) : '—'}</strong>
          <span class="stat__sub">longest measured outage</span>
        </div>
        <div class="summary-tile">
          <span class="stat__label">Unclosed</span>
          <strong class="stat__value" class:is-red={outageStats.unclosed > 0}>{outageStats.unclosed}</strong>
          <span class="stat__sub">{outageStats.unclosed > 0 ? 'duration unknown, not in sums' : 'every outage has a return'}</span>
        </div>
      </section>

      <section class="card outages-table-card">
        <div class="card__head">
          <div>
            <h2 class="card__title">Outages</h2>
            <p class="card__sub">
              targets and containers together, newest first
              {#if fromToLabel}{' · '}{fromToLabel}{/if}
            </p>
          </div>
        </div>
        {#if incidentsRes.error && !incidentsRes.data}
          <div class="inline-error">Couldn't load outages · <button type="button" class="link link--button" onclick={loadIncidentsRange}>Retry</button></div>
        {:else if outageItems.length === 0}
          <div class="empty-note">No outages in this range{targetFilter ? ` for ${targetFilter}` : ''}.</div>
        {:else}
          <div class="outage-table">
            <div class="outage-tr outage-tr--head">
              <span>Start</span>
              <span>End</span>
              <span>Duration</span>
              <span>Object</span>
              <span>Reason</span>
            </div>
            {#each outageItems as inc, i (inc.target_id + inc.started_at + i)}
              <div class="outage-tr" class:is-planned={inc.planned}>
                <span class="mono" data-label="Start">{dayMonth(toMs(inc.started_at) ?? now)} {clock(inc.started_at)}</span>
                <span class="mono" data-label="End">
                  {#if inc.state === 'open'}
                    → now
                  {:else if inc.state === 'unclosed'}
                    —
                  {:else}
                    {dayMonth(toMs(inc.ended_at) ?? now)} {clock(inc.ended_at)}
                  {/if}
                </span>
                <span class="mono" data-label="Duration" class:is-red={!inc.planned && inc.state !== 'unclosed'}>
                  {outageDuration(inc)}
                  {#if inc.planned}<span class="outage-badge">not in totals</span>{/if}
                  {#if inc.state === 'unclosed'}<span class="outage-badge">unclosed</span>{/if}
                </span>
                <span class="outage-object" data-label="Object">
                  {#if inc.kind === 'container'}
                    <a href={`/containers/${encodeURIComponent(inc.name)}`} data-link>{inc.name}</a>
                  {:else}
                    <a href={`/uptime/${encodeURIComponent(inc.name)}`} data-link>{inc.name}</a>
                  {/if}
                  <span class="muted small"> · {inc.kind === 'probe' ? 'uptime' : 'container'}</span>
                </span>
                <span class="outage-reason" data-label="Reason">{outageReason(inc)}</span>
              </div>
            {/each}
          </div>
          <div class="table-foot table-foot--inside">
            Planned stops and unclosed outages don't count in downtime or longest; an unclosed outage has no duration.
          </div>
        {/if}
      </section>
    </div>
  {/if}
{/if}
