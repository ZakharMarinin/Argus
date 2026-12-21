<script lang="ts">
  import Icon from '../components/Icon.svelte';
  import { api } from '../lib/api';
  import { agoLabel, clock, toMs } from '../lib/format';
  import {
    alertSource,
    alertSourceName,
    alertWindowLabel,
    deliveryStatus,
    groupAlerts,
    targetsById,
  } from '../lib/logic/summaries';
  import { setQuery, queryParam } from '../lib/router.svelte';
  import { resource } from '../lib/resource.svelte';
  import { store } from '../lib/store.svelte';
  import { SEV, severityName } from '../lib/types';
  import type { AlertRow } from '../lib/types';

  const alertsRes = resource<AlertRow[]>();
  const PAGE_SIZE = 50;

  let frozenItems = $state<AlertRow[] | null>(null);
  let frozenTotal = $state<number | null>(null);
  let pendingNew = $state(0);
  let reloadTimer: ReturnType<typeof setTimeout> | null = null;

  const now = $derived(store.now);
  const targets = $derived(store.status.data?.targets ?? []);
  const byId = $derived(targetsById(targets));
  const hostName = $derived(store.host?.hostname ?? 'host');
  const allAlerts = $derived(alertsRes.data ?? []);

  const source = $derived(queryParam('source', 'all') || 'all');
  const severity = $derived(queryParam('severity', 'all') || 'all');
  const range = $derived((queryParam('range', '24h') || '24h') as '24h' | '7d' | '14d');
  const targetFilter = $derived(queryParam('target'));
  const pageParam = $derived(Math.max(1, Number.parseInt(queryParam('page', '1') || '1', 10) || 1));

  const rangeMs = $derived(range === '7d' ? 7 * 86400_000 : range === '14d' ? 14 * 86400_000 : 86400_000);

  function sourceOf(a: AlertRow): string {
    return alertSource(a, byId);
  }
  function sourceName(a: AlertRow): string {
    return alertSourceName(a, byId, hostName);
  }
  function passesBase(a: AlertRow): boolean {
    const at = toMs(a.created_at);
    if (at == null || at > now || now - at > rangeMs) return false;
    if (source !== 'all' && sourceOf(a) !== source) return false;
    if (targetFilter && sourceName(a) !== targetFilter) return false;
    return true;
  }
  function severityMatches(a: AlertRow): boolean {
    if (severity === 'all') return true;
    const lvl = severity === 'critical' ? 0 : severity === 'error' ? 1 : severity === 'warning' ? 2 : 3;
    return a.severity === lvl;
  }

  const baseFiltered = $derived(
    allAlerts
      .filter(passesBase)
      .sort((a, b) => (toMs(b.created_at) ?? 0) - (toMs(a.created_at) ?? 0) || b.id - a.id),
  );
  const passed = $derived(baseFiltered.filter(severityMatches));
  const livePage = $derived(pageParam === 1 || !frozenItems ? passed : frozenItems);
  const liveTotal = $derived(pageParam === 1 || frozenItems == null ? passed.length : (frozenTotal ?? passed.length));
  const totalPages = $derived(Math.max(1, Math.ceil(liveTotal / PAGE_SIZE)));
  const currentPage = $derived(Math.min(pageParam, totalPages));
  const pageItems = $derived(livePage.slice((currentPage - 1) * PAGE_SIZE, currentPage * PAGE_SIZE));
  const groups = $derived(groupAlerts(pageItems, now));

  const summary = $derived.by(() => {
    const out = { critical: 0, error: 0, warning: 0, info: 0 };
    for (const a of baseFiltered) {
      if (a.severity === 0) out.critical++;
      else if (a.severity === 1) out.error++;
      else if (a.severity === 2) out.warning++;
      else if (a.severity === 3) out.info++;
    }
    return out;
  });

  async function loadAlerts(snapshotForFrozen = false): Promise<void> {
    if (snapshotForFrozen && pageParam > 1 && frozenItems == null) {
      const old = passed;
      const oldIds = new Set(old.map((a) => a.id));
      frozenItems = old;
      frozenTotal = old.length;
      await alertsRes.load((signal) => api.alerts(signal));
      const next = allAlerts.filter(passesBase).filter(severityMatches);
      const fresh = next.filter((a) => !oldIds.has(a.id)).length;
      if (fresh > 0) pendingNew = fresh;
      return;
    }
    await alertsRes.load((signal) => api.alerts(signal));
  }

  $effect(() => {
    void loadAlerts();
    return () => {
      if (reloadTimer) clearTimeout(reloadTimer);
      alertsRes.abort();
    };
  });

  $effect(() => {
    return store.onLive((evt) => {
      if (document.hidden && evt.type !== 'refresh') return;
      if (evt.type === 'poll' || evt.type === 'sync' || evt.type === 'refresh') {
        void loadAlerts(pageParam > 1);
        return;
      }
      if (evt.type === 'alert' || evt.type === 'target') {
        if (reloadTimer) clearTimeout(reloadTimer);
        reloadTimer = setTimeout(() => {
          void loadAlerts(pageParam > 1);
        }, 300);
      }
    });
  });

  // Clear the frozen page when the user changes filter/page.
  $effect(() => {
    void source;
    void severity;
    void range;
    void targetFilter;
    void pageParam;
    frozenItems = null;
    frozenTotal = null;
    pendingNew = 0;
  });

  let showSkeleton = $state(false);
  $effect(() => {
    const loading =
      (!store.status.loaded && !store.status.data && !store.status.error) ||
      (!alertsRes.data && !alertsRes.error);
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

  function setFilter(key: string, value: string | null): void {
    const patch: Record<string, string | null> = { page: null };
    if (key === 'source') patch.source = value === 'all' ? null : value;
    if (key === 'severity') patch.severity = value === 'all' ? null : value;
    if (key === 'range') patch.range = value === '24h' ? null : value;
    setQuery(patch, '/alerts');
  }
  function setPage(p: number): void {
    frozenItems = null;
    frozenTotal = null;
    pendingNew = 0;
    setQuery({ page: p <= 1 ? null : p }, '/alerts');
  }
  function backToNewest(): void {
    frozenItems = null;
    frozenTotal = null;
    pendingNew = 0;
    setQuery({ page: null }, '/alerts');
  }
  function clearTarget(): void {
    setQuery({ target: null, page: null }, '/alerts');
  }

  const sourceOptions = [
    { key: 'all', label: 'All' },
    { key: 'uptime', label: 'Uptime' },
    { key: 'container', label: 'Container' },
    { key: 'host', label: 'Host' },
    { key: 'logs', label: 'Logs' },
  ];
  const severityOptions = [
    { key: 'all', label: 'All' },
    { key: 'critical', label: 'Critical' },
    { key: 'error', label: 'Error' },
    { key: 'warning', label: 'Warning' },
    { key: 'info', label: 'Info' },
  ];
  const rangeOptions = [
    { key: '24h', label: '24h' },
    { key: '7d', label: '7d' },
    { key: '14d', label: '14d' },
  ];

  function sevTone(level: number): string {
    if (level <= SEV.error) return 'down';
    if (level === SEV.warning) return 'warn';
    return 'ok';
  }
  function sourceIcon(src: string): string {
    if (src === 'container') return 'box';
    if (src === 'host') return 'server';
    if (src === 'logs') return 'file';
    return 'activity';
  }
  function rowTime(a: AlertRow): string {
    return clock(a.created_at);
  }
  function deliver(a: AlertRow) {
    return deliveryStatus(a.status, a.created_at, now);
  }
</script>

{#if store.status.error && !store.status.data}
  <div class="page-head"><h1>Alerts</h1></div>
  <section class="card empty-card">
    <Icon name="alert-circle" size={20} />
    <div><h2>Couldn't load alerts</h2><p class="muted">{store.status.error}</p></div>
    <button type="button" class="btn btn--ghost" onclick={() => { void store.loadStatus(); void loadAlerts(); }}>Retry</button>
  </section>
{:else if (!store.status.loaded && !store.status.data) || (!alertsRes.data && !alertsRes.error)}
  {#if showSkeleton}
    <div class="page-head">
      <div class="sk sk--line" style="width:140px;height:30px"></div>
      <div class="sk sk--line" style="width:460px;height:14px;margin-top:10px"></div>
    </div>
    <div class="card sk-card">
      <div class="sk-row" style="justify-content:space-between"><div class="sk sk--line" style="width:420px;height:34px"></div><div class="sk sk--line" style="width:280px;height:18px"></div></div>
      {#each Array(6) as _, i (i)}
        <div class="sk sk--line" style="width:100%;margin-top:18px"></div>
      {/each}
    </div>
  {/if}
{:else}
  <div class="page-head alerts-head">
    <div>
      <h1>Alerts</h1>
      <p class="page-head__sub">
        Everything the collector raised{#if store.settings?.retention_s}{' · '}kept {Math.round(store.settings.retention_s / 86400)} days{/if}{#if store.settings?.alert_cooldown_s}{' · '}sent to Telegram with a {Math.floor(store.settings.alert_cooldown_s / 60)} min cooldown per source{/if}
      </p>
    </div>
    <div class="alert-summary" aria-label="Alert counts in the selected range">
      {#if summary.critical > 0}
        <button type="button" class="alert-summary__item tone-red" class:is-active={severity === 'critical'} onclick={() => setFilter('severity', severity === 'critical' ? 'all' : 'critical')}>
          <i class="legend-dot legend-dot--red"></i> {summary.critical} critical
        </button>
      {/if}
      {#if summary.error > 0}
        <button type="button" class="alert-summary__item tone-red" class:is-active={severity === 'error'} onclick={() => setFilter('severity', severity === 'error' ? 'all' : 'error')}>
          <i class="legend-dot legend-dot--red"></i> {summary.error} error
        </button>
      {/if}
      {#if summary.warning > 0}
        <button type="button" class="alert-summary__item tone-amber" class:is-active={severity === 'warning'} onclick={() => setFilter('severity', severity === 'warning' ? 'all' : 'warning')}>
          <i class="legend-dot legend-dot--amber"></i> {summary.warning} warning
        </button>
      {/if}
      {#if summary.info > 0}
        <button type="button" class="alert-summary__item tone-ok" class:is-active={severity === 'info'} onclick={() => setFilter('severity', severity === 'info' ? 'all' : 'info')}>
          <i class="legend-dot legend-dot--ok"></i> {summary.info} info
        </button>
      {/if}
      {#if summary.critical + summary.error + summary.warning + summary.info === 0}
        <span class="muted small">Nothing in this range</span>
      {/if}
    </div>
  </div>

  <div class="filters-row">
    <div class="filter-group">
      <span class="filter-label">Source</span>
      <div class="segmented segmented--sm" role="group" aria-label="Filter alerts by source">
        {#each sourceOptions as opt (opt.key)}
          <button type="button" class:is-active={source === opt.key} aria-pressed={source === opt.key} onclick={() => setFilter('source', opt.key)}>{opt.label}</button>
        {/each}
      </div>
    </div>
    <div class="filter-group">
      <span class="filter-label">Severity</span>
      <div class="segmented segmented--sm" role="group" aria-label="Filter alerts by severity">
        {#each severityOptions as opt (opt.key)}
          <button type="button" class:is-active={severity === opt.key} aria-pressed={severity === opt.key} onclick={() => setFilter('severity', opt.key)}>{opt.label}</button>
        {/each}
      </div>
    </div>
    <div class="filter-group">
      <span class="filter-label">Range</span>
      <div class="segmented segmented--sm" role="group" aria-label="Filter alerts by range">
        {#each rangeOptions as opt (opt.key)}
          <button type="button" class:is-active={range === opt.key} aria-pressed={range === opt.key} onclick={() => setFilter('range', opt.key)}>{opt.label}</button>
        {/each}
      </div>
    </div>
    {#if targetFilter}
      <button type="button" class="filter-chip" onclick={clearTarget} title="Clear target filter">
        Target: {targetFilter} <Icon name="x" size={12} />
      </button>
    {/if}
  </div>

  {#if pendingNew > 0 && pageParam > 1}
    <button type="button" class="new-pill new-pill--alerts" onclick={backToNewest}>
      <Icon name="chevron-up" size={12} /> {pendingNew} new {pendingNew === 1 ? 'alert' : 'alerts'} · back to newest
    </button>
  {/if}

  <section class="card alerts-card">
    {#if alertsRes.error && !alertsRes.data}
      <div class="empty-block">
        <Icon name="alert-circle" size={20} />
        <h3>Couldn't load alerts</h3>
        <p class="muted">{alertsRes.error}</p>
        <button type="button" class="btn btn--ghost btn--sm" onclick={() => loadAlerts()}>Retry</button>
      </div>
    {:else if pageItems.length === 0}
      <div class="empty-block">
        <Icon name="bell" size={20} />
        <h3>{allAlerts.length === 0 ? 'No alerts yet' : 'No alerts match these filters'}</h3>
        <p class="muted">{allAlerts.length === 0 ? 'The collector will list new alerts here.' : 'Try a wider range or clear a filter.'}</p>
        {#if source !== 'all' || severity !== 'all' || range !== '24h' || targetFilter}
          <button type="button" class="btn btn--ghost btn--sm" onclick={() => setQuery({ source: null, severity: null, range: null, target: null, page: null }, '/alerts')}>Clear filters</button>
        {/if}
      </div>
    {:else}
      {#each groups as group (group.key)}
        <div class="alert-group">
          <div class="alert-group__head">
            <span class="label">{group.label}</span>
            {#if group.key === 'last-hour'}<span class="muted small">error and critical are shaded</span>{/if}
          </div>
          {#each group.items as a (a.id)}
            {@const src = sourceOf(a)}
            {@const delivery = deliver(a)}
            <div class="alert-row" class:is-urgent={a.severity <= SEV.error}>
              <div class="alert-row__time">
                <span class="mono">{rowTime(a)}</span>
                <span class="alert-row__ago">{agoLabel(a.created_at, now)}</span>
              </div>
              <div class="alert-row__sev tone-{sevTone(a.severity)}">
                <span class="status-dot"></span>
                <span>{severityName(a.severity).toUpperCase()}</span>
              </div>
              <div class="alert-row__msg">{a.details}</div>
              <div class="alert-row__source">
                <Icon name={sourceIcon(src)} size={13} />
                <span>{sourceName(a)}</span>
              </div>
              <div class="alert-row__delivery tone-{delivery.tone}">{delivery.label}</div>
            </div>
          {/each}
        </div>
      {/each}
    {/if}
  </section>

  {#if liveTotal > 0}
    <div class="pager">
      <button type="button" class="btn btn--ghost btn--sm" disabled={currentPage <= 1} onclick={() => setPage(currentPage - 1)}>Newer</button>
      <span class="muted small">
        {(currentPage - 1) * PAGE_SIZE + 1}–{Math.min(currentPage * PAGE_SIZE, liveTotal)} of {liveTotal} in {alertWindowLabel(range)} · {PAGE_SIZE} per page
      </span>
      <button type="button" class="btn btn--ghost btn--sm" disabled={currentPage >= totalPages} onclick={() => setPage(currentPage + 1)}>Older</button>
    </div>
  {/if}
{/if}
