<script lang="ts">
  import Icon from '../components/Icon.svelte';
  import { api } from '../lib/api';
  import { clock, dayMonth, durationExact, elapsedLong, toMs } from '../lib/format';
  import {
    containerSummaryItem,
    sortContainers,
    type ContainerSummaryItem,
  } from '../lib/logic/summaries';
  import { queryParam, setQuery } from '../lib/router.svelte';
  import { resource } from '../lib/resource.svelte';
  import { store } from '../lib/store.svelte';
  import type { Incident, IncidentsResponse } from '../lib/types';

  const incidentsRes = resource<IncidentsResponse>();

  function loadIncidents(): void {
    void incidentsRes.load((signal) => api.incidents({ since: '24h', kind: 'container' }, signal));
  }

  $effect(() => {
    loadIncidents();
    return () => incidentsRes.abort();
  });

  let reloadTimer: ReturnType<typeof setTimeout> | null = null;
  $effect(() => {
    return store.onLive((evt) => {
      if (document.hidden && evt.type !== 'refresh') return;
      if (evt.type === 'poll' || evt.type === 'sync' || evt.type === 'refresh') {
        loadIncidents();
        return;
      }
      if (evt.type === 'probes' || evt.type === 'docker' || evt.type === 'target') {
        if (reloadTimer) clearTimeout(reloadTimer);
        reloadTimer = setTimeout(loadIncidents, 300);
      }
    });
  });

  const now = $derived(store.now);
  const targets = $derived(store.status.data?.targets ?? []);
  const containers = $derived(targets.filter((t) => t.kind === 'container'));
  const probes = $derived(targets.filter((t) => t.kind === 'probe'));
  const probesByName = $derived(new Map(probes.map((t) => [t.name, t])));
  const incidents = $derived<Incident[]>(incidentsRes.data?.items ?? []);

  const q = $derived(queryParam('q'));
  const show = $derived((queryParam('show', 'all') || 'all') as 'all' | 'problems' | 'quiet');
  const sort = $derived((queryParam('sort', 'problems') || 'problems') as 'problems' | 'name' | 'last' | 'restarts');

  const baseItems = $derived.by(() => {
    const sorted = sortContainers(targets, now, incidents);
    const map = new Map<string, ContainerSummaryItem>();
    for (const t of containers) {
      map.set(t.id, containerSummaryItem(t, probesByName, now, incidents));
    }
    // sortContainers already knows the problems-first order; reuse its ranking.
    const rank = new Map(sorted.map((item, idx) => [item.target.id, idx]));
    return containers
      .map((t) => map.get(t.id)!)
      .sort((a, b) => (rank.get(a.target.id) ?? 999) - (rank.get(b.target.id) ?? 999));
  });

  const searchFiltered = $derived.by(() => {
    const needle = q.trim().toLowerCase();
    if (!needle) return baseItems;
    return baseItems.filter(
      (item) =>
        item.name.toLowerCase().includes(needle) ||
        (item.image ?? '').toLowerCase().includes(needle),
    );
  });

  const counts = $derived.by(() => {
    const total = searchFiltered.length;
    const problems = searchFiltered.filter((i) => !i.quiet).length;
    return { all: total, problems, quiet: total - problems };
  });

  const filterAndSorted = $derived.by(() => {
    let list = searchFiltered;
    if (show === 'problems') list = list.filter((i) => !i.quiet);
    else if (show === 'quiet') list = list.filter((i) => i.quiet);
    if (sort === 'name') {
      list = [...list].sort((a, b) => a.name.localeCompare(b.name));
    } else if (sort === 'last') {
      list = [...list].sort(
        (a, b) =>
          (toMs(b.target.container?.last_event_at) ?? -Infinity) -
          (toMs(a.target.container?.last_event_at) ?? -Infinity),
      );
    } else if (sort === 'restarts') {
      list = [...list].sort(
        (a, b) =>
          (b.target.container?.restarts_24h ?? 0) - (a.target.container?.restarts_24h ?? 0) ||
          a.name.localeCompare(b.name),
      );
    } else {
      // Problems first keeps the ranking from sortContainers.
      const rank = new Map(baseItems.map((item, idx) => [item.target.id, idx]));
      list = [...list].sort((a, b) => (rank.get(a.target.id) ?? 999) - (rank.get(b.target.id) ?? 999));
    }
    return list;
  });

  // Do not reorder rows under the cursor while the user is reading them.
  let hovering = $state(false);
  let frozenOrder = $state<string[] | null>(null);
  const displayed = $derived.by(() => {
    if (!hovering || !frozenOrder) return filterAndSorted;
    const pos = new Map(frozenOrder.map((id, i) => [id, i]));
    return [...filterAndSorted].sort(
      (a, b) => (pos.get(a.target.id) ?? 9999) - (pos.get(b.target.id) ?? 9999),
    );
  });

  function upFor(item: ContainerSummaryItem): string {
    const c = item.target.container;
    if (!c) return '—';
    if (c.started_at == null) return c.last_event == null ? '—' : '14 d+';
    const ms = toMs(c.started_at);
    if (ms == null) return '—';
    const s = Math.max(0, (now - ms) / 1000);
    if (s >= 14 * 86400) return '14 d+';
    return elapsedLong(s);
  }

  function lastEventDate(item: ContainerSummaryItem): string {
    const at = item.target.container?.last_event_at;
    const ms = toMs(at);
    if (ms == null) return '';
    const sameDay = dayKey(now) === dayKey(ms);
    return sameDay ? clock(ms) : dayMonth(ms);
  }
  function dayKey(ms: number): string {
    const d = new Date(ms);
    return `${d.getFullYear()}-${d.getMonth()}-${d.getDate()}`;
  }
  function outagesSub(item: ContainerSummaryItem): string {
    const st = item.target.outages_24h;
    if (!st) return '';
    const bits: string[] = [];
    if (st.total_s > 0) bits.push(durationExact(st.total_s));
    if (st.unclosed) bits.push(`${st.unclosed} unclosed`);
    return bits.join(' · ');
  }
  function outagesCount(item: ContainerSummaryItem): number {
    const st = item.target.outages_24h;
    if (!st) return 0;
    return Math.max(0, (st.count ?? 0) - (st.planned ?? 0));
  }

  let showSkeleton = $state(false);
  $effect(() => {
    const loading = !store.status.data && !store.status.error;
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

  function clearSearch(): void {
    setQuery({ q: null }, '/containers');
  }
</script>

{#if store.status.error && !store.status.data && !showSkeleton}
  <div class="page-head"><h1>Containers</h1></div>
  <section class="card empty-card">
    <Icon name="alert-circle" size={20} />
    <div>
      <h2>Couldn't load containers</h2>
      <p class="muted">{store.status.error}</p>
    </div>
    <button type="button" class="btn btn--ghost" onclick={() => store.loadStatus()}>Retry</button>
  </section>
{:else if showSkeleton}
  <div class="page-head">
    <div class="sk sk--line" style="width:220px;height:30px"></div>
    <div class="sk sk--line" style="width:360px;height:14px;margin-top:10px"></div>
  </div>
  <div class="card sk-card">
    <div class="sk-row" style="justify-content:space-between">
      <div class="sk sk--line" style="width:280px;height:34px"></div>
      <div class="sk sk--line" style="width:110px;height:34px"></div>
    </div>
    <div class="sk sk--line" style="width:100%;margin-top:20px"></div>
    <div class="sk sk--line" style="width:100%"></div>
    <div class="sk sk--line" style="width:100%"></div>
    <div class="sk sk--line" style="width:100%"></div>
  </div>
{:else}
  <div class="page-head">
    <h1>Containers</h1>
    <p class="page-head__sub">{containers.length} watched · Docker reports changes, Argus records them</p>
  </div>

  <div class="toolbar">
    <label class="search-box">
      <Icon name="search" size={15} />
      <input
        type="search"
        placeholder="Search name or image"
        aria-label="Search containers by name or image"
        value={q}
        oninput={(e) => setQuery({ q: e.currentTarget.value.trim() || null }, '/containers')}
      />
    </label>
    <div class="toolbar__filters">
      <div class="segmented" role="group" aria-label="Filter containers">
        <button type="button" class:is-active={show === 'all'} aria-pressed={show === 'all'} onclick={() => setQuery({ show: null }, '/containers')}>
          All <span class="seg-count">{counts.all}</span>
        </button>
        <button type="button" class:is-active={show === 'problems'} aria-pressed={show === 'problems'} onclick={() => setQuery({ show: 'problems' }, '/containers')}>
          Needs a look <span class="seg-count">{counts.problems}</span>
        </button>
        <button type="button" class:is-active={show === 'quiet'} aria-pressed={show === 'quiet'} onclick={() => setQuery({ show: 'quiet' }, '/containers')}>
          Quiet <span class="seg-count">{counts.quiet}</span>
        </button>
      </div>
      <label class="sort-select">
        <span class="sr-only">Sort containers</span>
        <select
          aria-label="Sort containers"
          value={sort}
          onchange={(e) => setQuery({ sort: e.currentTarget.value === 'problems' ? null : e.currentTarget.value }, '/containers')}
        >
          <option value="problems">Problems first</option>
          <option value="name">Name</option>
          <option value="last">Last event</option>
          <option value="restarts">Restarts</option>
        </select>
        <Icon name="chevron-down" size={13} />
      </label>
    </div>
  </div>

  {#if incidentsRes.error && !incidentsRes.data}
    <div class="inline-error">
      Couldn't load 24h outages · <button type="button" class="link link--button" onclick={loadIncidents}>Retry</button>
    </div>
  {/if}

  <section
    class="card table-card"
    role="region"
    aria-label="Containers"
    onmouseenter={() => {
      hovering = true;
      frozenOrder = displayed.map((i) => i.target.id);
    }}
    onmouseleave={() => {
      hovering = false;
      frozenOrder = null;
    }}
  >
    {#if containers.length === 0}
      <div class="empty-block">
        <Icon name="box" size={20} />
        <h3>No containers watched yet</h3>
        <p class="muted">Only containers with the label <code class="inline-code">argus.monitor=true</code> are listed.</p>
      </div>
    {:else if displayed.length === 0}
      <div class="empty-block">
        <Icon name="search" size={20} />
        <h3>No container matches “{q}”</h3>
        <p class="muted">Searches name and image of the {containers.length} watched containers.</p>
        {#if q}<button type="button" class="btn btn--ghost btn--sm" onclick={clearSearch}>Clear search</button>{/if}
      </div>
    {:else}
      <div class="ctn-table">
        <div class="ctn-tr ctn-tr--head">
          <span>Name</span>
          <span>State</span>
          <span>Up for</span>
          <span>Restarts · 24h</span>
          <span>Outages · 24h</span>
          <span>Log matches</span>
          <span>Last event</span>
          <span></span>
        </div>
        {#each displayed as item (item.target.id)}
          {@const c = item.target.container}
          {@const count = outagesCount(item)}
          <a class="ctn-tr ctn-tr--link" href={`/containers/${encodeURIComponent(item.name)}`} data-link>
            <div class="ctn-name">
              <Icon name="box" size={15} />
              <div class="ctn-name__text">
                <span class="ctn-name__title">{item.name}</span>
                <span class="ctn-name__image mono">{item.image ?? '—'}</span>
                {#if item.reason}
                  <span class="ctn-name__reason tone-{item.reasonTone}">· {item.reason}</span>
                {/if}
              </div>
            </div>
            <div class="ctn-state"><span class="pill pill--{item.stateTone}">{item.stateLabel}</span></div>
            <div class="ctn-cell ctn-cell--upfor">
              <span class="ctn-cell__label">Up for</span>
              <span class="ctn-cell__value">{upFor(item)}</span>
            </div>
            <div class="ctn-cell">
              <span class="ctn-cell__label">Restarts · 24h</span>
              <span class="mono ctn-cell__value">{c?.restarts_24h ?? 0}</span>
              {#if (c?.planned_24h ?? 0) > 0}<span class="cell-sub">{c!.planned_24h} planned</span>{/if}
            </div>
            <div class="ctn-cell">
              <span class="ctn-cell__label">Outages · 24h</span>
              <span class="mono ctn-cell__value" class:is-red={count > 0}>{count}</span>
              {#if outagesSub(item)}<span class="cell-sub" class:is-red={count > 0}>{outagesSub(item)}</span>{/if}
            </div>
            <div class="ctn-cell">
              <span class="ctn-cell__label">Log matches</span>
              <span class="mono ctn-cell__value" class:is-warn={(c?.log_matches_24h ?? 0) >= 3}>{c?.log_matches_24h ?? 0}</span>
            </div>
            <div class="ctn-cell ctn-cell--last">
              <span class="ctn-cell__label">Last event</span>
              {#if c?.last_event && c.last_event_at}
                <span class="ctn-last-event ctn-cell__value">{c.last_event}</span>
                <span class="cell-sub">{lastEventDate(item)}</span>
              {:else}
                <span class="muted ctn-cell__value">—</span>
                <span class="cell-sub">none in 14 days</span>
              {/if}
            </div>
            <div class="ctn-chevron"><Icon name="chevron-down" size={14} /></div>
          </a>
        {/each}
      </div>
      <div class="table-foot">
        Only containers with the label argus.monitor=true are listed. “Up for” counts from the last start event; events older than 14 days are deleted, so longer runs show 14 d+.
      </div>
    {/if}
  </section>
{/if}
