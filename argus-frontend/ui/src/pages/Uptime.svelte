<script lang="ts">
  import EChart from '../components/EChart.svelte';
  import Icon from '../components/Icon.svelte';
  import Modal from '../components/Modal.svelte';
  import { api, errorMessage } from '../lib/api';
  import {
    clock,
    dayMonth,
    durationExact,
    elapsedLong,
    fmtMs,
    fmtNum,
    toMs,
    uptimePercent,
  } from '../lib/format';
  import { latencyLineOption } from '../lib/logic/charts';
  import {
    probesNote,
    sortUptimeTargets,
    targetColorIndex,
  } from '../lib/logic/summaries';
  import { navigate, route } from '../lib/router.svelte';
  import { resource } from '../lib/resource.svelte';
  import { store } from '../lib/store.svelte';
  import { palette } from '../lib/theme';
  import type {
    DailyResponse,
    Incident,
    IncidentsResponse,
    LatencySeries,
    ProbeRow,
  } from '../lib/types';

  let { onNewTarget }: { onNewTarget: () => void } = $props();

  const probesRes = resource<ProbeRow[]>();
  const latencyRes = resource<LatencySeries>();
  const dailyRes = resource<DailyResponse>();
  const incidentsRes = resource<IncidentsResponse>();

  let confirmOpen = $state(false);
  let deleting = $state(false);
  let reloadTimers: Record<string, ReturnType<typeof setTimeout>> = {};
  let detailEl: HTMLElement | undefined = $state();
  let scrollToDetail = $state(false);

  const now = $derived(store.now);
  const targets = $derived(store.status.data?.targets ?? []);
  const probes = $derived(targets.filter((t) => t.kind === 'probe'));
  const incidents = $derived(incidentsRes.data?.items ?? []);

  const routeTarget = $derived.by(() => {
    const r = route();
    return r.name === 'uptime' ? r.target : null;
  });

  const items = $derived(sortUptimeTargets(targets, now, incidents));
  const selected = $derived.by(() => {
    if (routeTarget) {
      return probes.find((t) => t.name === routeTarget) ?? null;
    }
    return items[0]?.target ?? null;
  });
  const selectedId = $derived(selected?.id ?? '');
  const missingTarget = $derived(Boolean(store.status.loaded && routeTarget && !selected));

  const p = $derived(selected?.probe ?? null);
  const checks = $derived(p?.checks_24h ?? 0);
  const successes = $derived(p?.successes_24h ?? 0);
  const failed = $derived(Math.max(0, checks - successes));
  const sinceMs = $derived(toMs(selected?.status_since) ?? now);
  const openIncident = $derived(
    incidents.find((i) => i.state === 'open' && i.target_id === selectedId) ?? null,
  );
  const since = $derived(toMs(openIncident?.started_at) ?? sinceMs);

  const chip = $derived.by(() => {
    if (!selected) return { label: '—', tone: 'idle' as const };
    if (selected.status === 'down') {
      return { label: `Down · ${elapsedLong((now - since) / 1000)}`, tone: 'red' as const };
    }
    if (checks === 0) return { label: 'Waiting for first check', tone: 'idle' as const };
    return { label: 'Up', tone: failed > 0 ? ('amber' as const) : ('ok' as const) };
  });

  const percent24 = $derived(uptimePercent(checks, successes));
  const probeRows = $derived(probesRes.data ?? []);
  const chronologicalProbes = $derived([...probeRows].reverse());
  const trailingFailure = $derived.by(() => {
    // probeRows is newest first. Find the first check of the current failing tail.
    let idx = -1;
    for (let i = 0; i < probeRows.length && !probeRows[i]!.success; i++) idx = i;
    if (idx < 0) return null;
    return probeRows[idx] ?? null;
  });

  const daily = $derived.by(() => {
    const days = [...(dailyRes.data?.days ?? [])].sort((a, b) => a.date.localeCompare(b.date));
    const sum = (list: typeof days) => {
      let c = 0;
      let s = 0;
      for (const day of list) {
        const cell = day.targets?.[selectedId];
        c += cell?.checks ?? 0;
        s += cell?.successes ?? 0;
      }
      return { checks: c, successes: s };
    };
    return {
      week: sum(days.slice(-7)),
      all: sum(days),
    };
  });
  const percent7 = $derived(uptimePercent(daily.week.checks, daily.week.successes));
  const percent14 = $derived(uptimePercent(daily.all.checks, daily.all.successes));

  const latencyPoints = $derived.by(() => {
    const d = latencyRes.data;
    if (!d) return [];
    if (d.series[selectedId]) return d.series[selectedId]!;
    const keys = Object.keys(d.series);
    return keys.length === 1 ? d.series[keys[0]!]! : [];
  });
  const pal = $derived(palette(store.resolvedTheme));
  const colorIndex = $derived(targetColorIndex(probes));
  const lineColor = $derived.by(() => {
    const idx = colorIndex.get(selectedId) ?? 0;
    return pal.chart[idx % pal.chart.length]!;
  });
  const latencyTo = $derived(toMs(latencyRes.data?.at) ?? now);
  const latencyOption = $derived(
    latencyLineOption({
      series: [{ id: selectedId || 'target', name: selected?.name ?? 'Target', color: lineColor, points: latencyPoints }],
      palette: pal,
      from: latencyTo - 24 * 3600 * 1000,
      to: latencyTo,
      bucketS: latencyRes.data?.bucket_s ?? 900,
    }),
  );

  const sortedIncidents = $derived(
    [...incidents]
      .filter((i) => i.target_id === selectedId)
      .sort((a, b) => (toMs(b.started_at) ?? 0) - (toMs(a.started_at) ?? 0)),
  );

  function outageRange(inc: Incident): string {
    const start = toMs(inc.started_at);
    const sameStartDay = start != null && new Date(start).toDateString() === new Date(now).toDateString();
    const startText = start == null ? '—' : sameStartDay ? clock(start) : `${dayMonth(start)} ${clock(start)}`;
    if (inc.state === 'open') return `${startText} → now`;
    if (inc.state === 'unclosed') return `${startText} → —`;
    const end = toMs(inc.ended_at);
    const sameEndDay = end != null && new Date(end).toDateString() === new Date(now).toDateString();
    const endText = end == null ? '—' : sameEndDay ? clock(end) : `${dayMonth(end)} ${clock(end)}`;
    return `${startText} → ${endText}`;
  }
  function outageTitle(inc: Incident): string {
    if (inc.planned) return 'Planned restart';
    if (inc.state === 'open') return `${p?.last_error?.trim() || 'Check failed'} · still down`;
    if (inc.reason === 'probe failed') return 'Failed checks';
    return inc.reason || 'Check failed';
  }
  function outageDuration(inc: Incident): string {
    if (inc.state === 'unclosed') return '—';
    if (inc.duration_s != null) return inc.state === 'open' ? elapsedLong(inc.duration_s) : durationExact(inc.duration_s);
    if (inc.state === 'open') return elapsedLong((now - (toMs(inc.started_at) ?? now)) / 1000);
    const s = toMs(inc.started_at);
    const e = toMs(inc.ended_at);
    return s != null && e != null ? durationExact((e - s) / 1000) : '—';
  }

  function resetAndLoad(id: string): void {
    probesRes.reset();
    latencyRes.reset();
    dailyRes.reset();
    incidentsRes.reset();
    loadProbes(id);
    loadLatency(id);
    loadDaily(id);
    loadIncidents(id);
  }
  function loadProbes(id: string): void {
    void probesRes.load((signal) => api.probes(id, 60, signal));
  }
  function loadLatency(id: string): void {
    void latencyRes.load((signal) => api.latency({ since: '24h', bucket: '15m', target_id: id }, signal));
  }
  function loadDaily(id: string): void {
    void dailyRes.load((signal) => api.uptimeDaily({ days: 14, target_id: id }, signal));
  }
  function loadIncidents(id: string): void {
    void incidentsRes.load((signal) => api.incidents({ since: '14d', target_id: id }, signal));
  }
  function debounced(key: string, fn: () => void): void {
    if (reloadTimers[key]) clearTimeout(reloadTimers[key]);
    reloadTimers[key] = setTimeout(() => {
      delete reloadTimers[key];
      fn();
    }, 300);
  }

  $effect(() => {
    const id = selectedId;
    if (!id) return;
    resetAndLoad(id);
    return () => {
      for (const t of Object.values(reloadTimers)) clearTimeout(t);
      probesRes.abort();
      latencyRes.abort();
      dailyRes.abort();
      incidentsRes.abort();
    };
  });

  $effect(() => {
    void selectedId;
    if (!scrollToDetail) return;
    scrollToDetail = false;
    requestAnimationFrame(() => detailEl?.scrollIntoView({ block: 'start' }));
  });

  $effect(() => {
    return store.onLive((evt) => {
      const id = selectedId;
      if (!id) return;
      if (document.hidden && evt.type !== 'refresh') return;
      if (evt.type === 'poll' || evt.type === 'sync' || evt.type === 'refresh') {
        loadProbes(id);
        loadLatency(id);
        loadDaily(id);
        loadIncidents(id);
        return;
      }
      if (evt.type === 'probes' || evt.type === 'target') {
        debounced('probes', () => loadProbes(id));
        debounced('latency', () => loadLatency(id));
        debounced('daily', () => loadDaily(id));
        debounced('incidents', () => loadIncidents(id));
      }
    });
  });

  let showSkeleton = $state(false);
  $effect(() => {
    const loading = !store.status.loaded && !store.status.error;
    if (!loading) {
      showSkeleton = false;
      return;
    }
    const t = setTimeout(() => (showSkeleton = true), 150);
    return () => {
      clearTimeout(t);
      showSkeleton = false;
    };
  });

  async function performDelete(id: string, targetName: string): Promise<void> {
    deleting = true;
    try {
      await api.deleteTarget(id);
      confirmOpen = false;
      store.addNotice({
        key: `delete-success-${id}`,
        tone: 'green',
        title: 'Target deleted',
        sub: `${targetName} and its check history were removed.`,
        ttlMs: 4000,
      });
      store.emit({ type: 'target', data: { id, op: 'deleted' } });
      await store.refreshNow();
      navigate('/uptime');
    } catch (error) {
      confirmOpen = false;
      const reason = errorMessage(error);
      store.addNotice({
        key: `delete-error-${id}`,
        tone: 'red',
        title: `Couldn't delete ${targetName}`,
        sub: `${reason}. Nothing was changed.`,
        actionLabel: 'Retry',
        onAction: () => {
          void performDelete(id, targetName);
        },
        ttlMs: null,
      });
    } finally {
      deleting = false;
    }
  }

  const listEmpty = $derived(store.status.loaded && probes.length === 0);
</script>

{#if showSkeleton}
  <div class="page-head">
    <div class="sk sk--line" style="width:160px;height:30px"></div>
    <div class="sk sk--line" style="width:360px;height:14px;margin-top:10px"></div>
  </div>
  <div class="uptime-layout">
    <div class="card sk-card" style="height:320px"><div class="sk sk--line" style="width:60%"></div><div class="sk sk--line" style="width:100%;margin-top:20px"></div><div class="sk sk--line" style="width:100%"></div></div>
    <div class="card sk-card" style="height:540px"><div class="sk sk--line" style="width:30%;height:26px"></div><div class="sk sk--line" style="width:100%;margin-top:22px"></div><div class="sk sk--line" style="width:100%"></div></div>
  </div>
{:else if store.status.error && !store.status.data}
  <div class="page-head"><h1>Uptime</h1></div>
  <section class="card empty-card">
    <Icon name="alert-circle" size={20} />
    <div><h2>Couldn't load uptime targets</h2><p class="muted">{store.status.error}</p></div>
    <button type="button" class="btn btn--ghost" onclick={() => store.loadStatus()}>Retry</button>
  </section>
{:else}
  <div class="page-head">
    <h1>Uptime</h1>
    <p class="page-head__sub">
      HTTP checks on {probes.length} {probes.length === 1 ? 'target' : 'targets'}{#if store.settings?.retention_s}{' · '}history kept {Math.round(store.settings.retention_s / 86400)} days{/if}
    </p>
  </div>

  {#if listEmpty}
    <section class="card empty-card">
      <Icon name="activity" size={20} />
      <div>
        <h2>No uptime checks yet</h2>
        <p class="muted">Add an absolute http(s) URL and Argus will probe it every minute.</p>
      </div>
      <button type="button" class="btn btn--primary" onclick={onNewTarget}><Icon name="plus" size={14} /> New target</button>
    </section>
  {:else}
    <div class="uptime-layout">
      <aside class="card uptime-list">
        <div class="card__head">
          <h2 class="card__title">{items.length} {items.length === 1 ? 'target' : 'targets'}</h2>
          <span class="muted small">uptime · 24h</span>
        </div>
        <div class="uptime-list__rows">
          {#each items as item (item.target.id)}
            <a
              class="uptime-list__item"
              class:is-active={item.target.id === selectedId}
              href={`/uptime/${encodeURIComponent(item.target.name)}`}
              data-link
              aria-current={item.target.id === selectedId ? 'page' : undefined}
              onclick={() => {
                if (item.target.id !== selectedId && typeof window !== 'undefined' && window.matchMedia('(max-width: 1100px)').matches) {
                  scrollToDetail = true;
                }
              }}
            >
              <span class="status-dot tone-dot-{item.tone}"></span>
              <span class="uptime-list__text">
                <span class="uptime-list__name">{item.target.name}</span>
                <span class="uptime-list__url mono">{item.target.source}</span>
              </span>
              <span class="uptime-list__right">
                <span class="uptime-list__pct mono">{item.percent ?? '—'}</span>
                <span class="uptime-list__caption tone-{item.tone}">{item.caption}</span>
              </span>
            </a>
          {/each}
        </div>
        <p class="card__foot card__foot--note">
          {probesNote(store.settings)}. A new target shows — until its first check.
        </p>
      </aside>

      {#if missingTarget}
        <section class="card empty-card">
          <Icon name="activity" size={20} />
          <div>
            <h2>{routeTarget} isn't watched any more</h2>
            <p class="muted">Pick another target from the list or add a new one.</p>
          </div>
          <a class="btn btn--ghost" href="/uptime" data-link>Back to Uptime</a>
        </section>
      {:else if selected}
        <section class="card uptime-detail" bind:this={detailEl}>
          <div class="uptime-detail__head">
            <div class="uptime-detail__lead">
              <div class="uptime-title">
                <h2>{selected.name}</h2>
                <span class="pill pill--{chip.tone}"><span class="pill-dot"></span>{chip.label}</span>
              </div>
              <a class="uptime-url mono" href={selected.source} target="_blank" rel="noreferrer">{selected.source}</a>
            </div>
            <div class="uptime-detail__actions">
              <a class="btn btn--ghost btn--sm" href={selected.source} target="_blank" rel="noreferrer">
                <Icon name="external" size={14} /> Open URL
              </a>
              <button type="button" class="btn btn--danger-ghost btn--sm" onclick={() => (confirmOpen = true)}>
                <Icon name="trash" size={14} /> Delete
              </button>
            </div>
          </div>

          {#if p?.last_error}
            <div class="error-banner">
              <span class="error-banner__icon"><Icon name="alert-circle" size={16} /></span>
              <div>
                <strong>
                  {#if selected.status === 'down'}
                    Every check since {clock(since)} failed: {p.last_error}
                  {:else}
                    The last check failed: {p.last_error}
                  {/if}
                </strong>
                <p>
                  {#if p.last_error_at}Error text from the collector's last failure at {clock(p.last_error_at)}.{/if}
                  Checks themselves store only pass/fail and latency.
                </p>
              </div>
            </div>
          {/if}

          {#if dailyRes.error && !dailyRes.data}
            <div class="inline-error">Couldn't load 7 / 14 day uptime · <button type="button" class="link link--button" onclick={() => selectedId && loadDaily(selectedId)}>Retry</button></div>
          {/if}

          <div class="stat-grid stat-grid--4">
            <div class="stat">
              <span class="stat__label">Uptime · 24h</span>
              <strong class="stat__value">{percent24 ?? '—'}</strong>
              <span class="stat__sub">{checks > 0 ? `${fmtNum(successes)} of ${fmtNum(checks)} checks` : 'no checks yet'}</span>
            </div>
            <div class="stat">
              <span class="stat__label">7 days</span>
              <strong class="stat__value">{percent7 ?? '—'}</strong>
              <span class="stat__sub">
                {#if dailyRes.error && !dailyRes.data}
                  unavailable
                {:else if !dailyRes.data}
                  loading…
                {:else if daily.week.checks > 0}
                  of {fmtNum(daily.week.checks)} checks
                {:else}
                  no checks yet
                {/if}
              </span>
            </div>
            <div class="stat">
              <span class="stat__label">14 days</span>
              <strong class="stat__value">{percent14 ?? '—'}</strong>
              <span class="stat__sub">
                {#if dailyRes.error && !dailyRes.data}
                  unavailable
                {:else if !dailyRes.data}
                  loading…
                {:else if daily.all.checks > 0}
                  of {fmtNum(daily.all.checks)} checks · everything kept
                {:else}
                  no checks yet
                {/if}
              </span>
            </div>
            <div class="stat">
              <span class="stat__label">Last success</span>
              <strong class="stat__value">{p?.last_success_at ? clock(p.last_success_at) : '—'}</strong>
              <span class="stat__sub">
                {#if p?.last_success_at}
                  {fmtMs(p.last_success_latency_ms)} · p95 24h {fmtMs(p.p95_24h_ms)}
                {:else}
                  no successful check yet
                {/if}
              </span>
            </div>
          </div>

          <div class="checks-block">
            <div class="section-head">
              <div>
                <span class="section-title">Last 60 checks</span>
                <span class="muted small">one per minute · newest right</span>
              </div>
            </div>
            {#if probesRes.error && !probesRes.data}
              <div class="inline-error">Couldn't load checks · <button type="button" class="link link--button" onclick={() => selectedId && loadProbes(selectedId)}>Retry</button></div>
            {:else if probesRes.loading && !probesRes.data}
              <div class="empty-note">Loading checks…</div>
            {:else if chronologicalProbes.length === 0}
              <div class="empty-note">No checks recorded yet. The first result will appear within a minute.</div>
            {:else}
              <div class="checks-strip" role="img" aria-label="Last 60 check results">
                {#each chronologicalProbes as row (row.id)}
                  <span class="check-tick" class:is-failed={!row.success} title={`${clock(row.created_at)} · ${row.success ? `pass${row.latency ? ` · ${Math.round(row.latency / 1000)} ms` : ''}` : 'fail'}`}></span>
                {/each}
              </div>
              <div class="checks-axis">
                <span>{clock(chronologicalProbes[0]!.created_at)}</span>
                {#if trailingFailure}
                  <span class="tone-red">{clock(trailingFailure.created_at)} · first failure</span>
                {:else}
                  <span></span>
                {/if}
                <span>{clock(chronologicalProbes[chronologicalProbes.length - 1]!.created_at)}</span>
              </div>
            {/if}
          </div>

          <div class="uptime-chart-block">
            <div class="section-head">
              <div>
                <span class="section-title">Response time · 24h</span>
                <span class="muted small">15-minute buckets · failed checks have no latency, so down time is empty</span>
              </div>
            </div>
            {#if latencyRes.error && !latencyRes.data}
              <div class="inline-error">Couldn't load response time · <button type="button" class="link link--button" onclick={() => selectedId && loadLatency(selectedId)}>Retry</button></div>
            {:else if latencyRes.loading && !latencyRes.data}
              <div class="empty-note">Loading response time…</div>
            {:else if latencyPoints.length === 0}
              <div class="empty-note">No checks in the last 24 hours.</div>
            {:else}
              <EChart option={latencyOption} height={210} ariaLabel={`Response time for ${selected.name}`} />
              <div class="chart-legend-inline">
                <span><i class="legend-dot slot--no_data"></i> no checks</span>
                <span><i class="legend-dot" style={`background:${pal.down}22`}></i> down</span>
              </div>
            {/if}
          </div>

          <div class="uptime-outages">
            <div class="section-head">
              <div>
                <span class="section-title">Outages · 14 days</span>
                <span class="muted small">from the first failed check to the first passed one</span>
              </div>
            </div>
            {#if incidentsRes.error && !incidentsRes.data}
              <div class="inline-error">Couldn't load outages · <button type="button" class="link link--button" onclick={() => selectedId && loadIncidents(selectedId)}>Retry</button></div>
            {:else if incidentsRes.loading && !incidentsRes.data}
              <div class="empty-note">Loading outages…</div>
            {:else if sortedIncidents.length === 0}
              <div class="empty-note">No outages in the last 14 days.</div>
            {:else}
              <div class="outage-list">
                {#each sortedIncidents as inc, i (inc.started_at + i)}
                  <div class="outage-row" class:is-planned={inc.planned}>
                    <div class="uptime-outage__range">
                      <span class="mono">{outageRange(inc)}</span>
                      <span class="outage-row__title">{outageTitle(inc)}</span>
                    </div>
                    {#if inc.planned}<span class="outage-row__sub">not in totals</span>{/if}
                    <span class="outage-row__dur mono" class:is-red={!inc.planned && inc.state !== 'unclosed'}>{outageDuration(inc)}</span>
                  </div>
                {/each}
              </div>
            {/if}
          </div>
        </section>
      {/if}
    </div>
  {/if}
{/if}

{#if confirmOpen && selected}
  <Modal title="Delete target" onClose={() => { if (!deleting) confirmOpen = false; }} width={440}>
    <p class="modal__text">
      Delete <strong>{selected.name}</strong> and its whole check history? This can't be undone.
    </p>
    <div class="modal__actions">
      <button type="button" class="btn btn--ghost" disabled={deleting} onclick={() => (confirmOpen = false)}>Cancel</button>
      <button type="button" class="btn btn--danger" disabled={deleting} onclick={() => performDelete(selected.id, selected.name)}>
        {deleting ? 'Deleting…' : 'Delete target'}
      </button>
    </div>
  </Modal>
{/if}
