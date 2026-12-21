<script lang="ts">
  import Icon from '../components/Icon.svelte';
  import { api } from '../lib/api';
  import {
    clock,
    dayMonth,
    dayMonthLong,
    durationExact,
    elapsedLong,
    plural,
    toMs,
    uptimePercent,
  } from '../lib/format';
  import { containerSummaryItem } from '../lib/logic/summaries';
  import { route } from '../lib/router.svelte';
  import { resource } from '../lib/resource.svelte';
  import { store } from '../lib/store.svelte';
  import { SEV } from '../lib/types';
  import type {
    EventRow,
    Incident,
    IncidentsResponse,
    LogMatchRow,
    Slot,
    Timeline,
  } from '../lib/types';

  const incidentsRes = resource<IncidentsResponse>();
  const timelineRes = resource<Timeline>();
  const logsRes = resource<LogMatchRow[]>();
  const eventsRes = resource<EventRow[]>();

  let loadedCount = $state(50);
  let newEventsPill = $state(false);
  let eventFilter = $state<'all' | 'failures' | 'lifecycle'>('all');
  let reloadTimers: Record<string, ReturnType<typeof setTimeout>> = {};

  const name = $derived.by(() => {
    const r = route();
    return r.name === 'container' ? r.nameParam : '';
  });
  const targets = $derived(store.status.data?.targets ?? []);
  const target = $derived(targets.find((t) => t.kind === 'container' && t.name === name) ?? null);
  const targetId = $derived(target?.id ?? '');
  const now = $derived(store.now);
  const c = $derived(target?.container ?? null);
  const probe = $derived(targets.find((t) => t.kind === 'probe' && t.name === name) ?? null);
  const incidents = $derived<Incident[]>(
    [...(incidentsRes.data?.items ?? [])].sort(
      (a, b) => (toMs(b.started_at) ?? 0) - (toMs(a.started_at) ?? 0),
    ),
  );
  const stats = $derived(incidentsRes.data?.stats ?? null);
  const allEvents = $derived(eventsRes.data ?? []);
  const events = $derived(allEvents.slice(0, loadedCount));
  const logs = $derived(logsRes.data ?? []);
  const slots = $derived<Slot[]>(timelineRes.data?.targets?.[targetId] ?? []);

  const summary = $derived(
    target
      ? containerSummaryItem(
          target,
          new Map(targets.filter((t) => t.kind === 'probe').map((t) => [t.name, t])),
          now,
          incidents,
        )
      : null,
  );

  const dockerState = $derived((c?.state ?? '').toLowerCase());
  const crashes = $derived(c?.crashes_15m ?? 0);
  const clearsMs = $derived(toMs(c?.clears_at));
  const crashLoop = $derived(Boolean(c?.crash_loop));
  const recovering = $derived(
    !crashLoop && dockerState === 'running' && crashes > 0 && (clearsMs == null || clearsMs > now),
  );
  const exited = $derived(
    !recovering &&
      !crashLoop &&
      dockerState !== 'running' &&
      (dockerState === 'exited' || dockerState === 'dead' || dockerState === 'created' || dockerState === 'paused' || target?.status === 'down'),
  );

  const latestClosed = $derived(
    incidents.find((i) => i.state === 'closed' && !i.planned && i.ended_at != null) ?? null,
  );
  const latestOpen = $derived(
    incidents.find((i) => i.state === 'unclosed' || (i.state === 'open' && !i.planned)) ?? null,
  );
  const recentClosed = $derived.by(() => {
    if (!latestClosed) return null;
    const end = toMs(latestClosed.ended_at);
    return end != null && now - end <= 15 * 60 * 1000 ? latestClosed : null;
  });

  const clearedAt = $derived.by(() => {
    if (clearsMs != null) return clock(clearsMs, false);
    const end = toMs(recentClosed?.ended_at);
    return end != null ? clock(end + 15 * 60 * 1000) : null;
  });

  const crashTime = $derived(toMs(recentClosed?.started_at) ?? toMs(c?.last_event_at));
  const exitTime = $derived(
    toMs(latestOpen?.started_at) ??
      (c?.last_event === 'die' || c?.last_event === 'oom' || c?.last_event === 'kill' ? toMs(c.last_event_at) : null),
  );

  const whatTitle = $derived.by(() => {
    if (crashLoop) return `Crashed ${plural(crashes, 'time')} in 15 min`;
    if (recovering) {
      return crashTime != null
        ? `Crashed at ${clock(crashTime)} and came back on its own`
        : 'Crashed and came back on its own';
    }
    if (exited) {
      return exitTime != null
        ? `Exited at ${clock(exitTime)} and nothing started it`
        : 'Exited and nothing started it';
    }
    if (recentClosed) {
      const start = toMs(recentClosed.started_at);
      return start != null
        ? `Crashed at ${clock(start)} and came back on its own`
        : 'Crashed and came back on its own';
    }
    return 'No crashes in 24 hours';
  });

  const whatSub = $derived.by(() => {
    if (crashLoop) {
      return `${crashes} exits within the crash window put it in a loop. Every new exit extends the loop until it stays up.`;
    }
    if (recovering) {
      const inc = recentClosed;
      const reason = inc?.reason?.trim();
      const end = toMs(inc?.ended_at);
      const dur = inc?.duration_s;
      let text = '';
      if (reason && end != null) {
        text = `${reason} with no stop request before it, and the restart policy started it again ${
          dur != null ? durationExact(dur) : ''
        } later.`.replace(/\s+later/, ' later');
      } else {
        text = `Docker reported the exit and the restart policy started it again.`;
      }
      if (clearedAt) text += ` Back to normal at ${clearedAt} if it doesn't crash again.`;
      return text.trim();
    }
    if (exited) {
      const reason = latestOpen?.reason?.trim();
      return `${reason ? `${reason}. ` : 'Docker reported the container exited. '}No start, restart or destroy event was recorded after it.`;
    }
    if (recentClosed) {
      const start = toMs(recentClosed.started_at);
      const end = toMs(recentClosed.ended_at);
      const reason = recentClosed.reason?.trim() || 'Exited';
      if (start != null && end != null) {
        return `${reason} at ${clock(start)} and was back at ${clock(end)}.`;
      }
    }
    return 'The container is running and no crash was recorded in its events.';
  });

  const outagesCount = $derived(
    stats ? Math.max(0, (stats.count ?? 0) - (stats.planned ?? 0)) : incidents.filter((i) => !i.planned).length,
  );
  const plannedCount = $derived(
    stats?.planned ?? incidents.filter((i) => i.planned).length,
  );
  const downtimeS = $derived(stats?.total_s ?? 0);

  const timelineSlotS = $derived(timelineRes.data?.slot_s ?? 1800);
  const slotWords: Record<Slot, string> = {
    ok: 'quiet',
    failed: 'warning',
    outage: 'outage',
    planned: 'planned restart',
    no_data: 'collector off',
    none: 'no events',
  };
  function slotTitle(i: number, slot: Slot): string {
    if (slots.length === 0) return slotWords[slot];
    const slotMs = timelineSlotS * 1000;
    const end = now - (slots.length - 1 - i) * slotMs;
    const start = end - slotMs;
    return `${clock(start)}–${clock(end)} · ${slotWords[slot]}`;
  }

  const upFor = $derived.by(() => {
    if (!c) return null;
    if (c.started_at == null) return c.last_event == null ? null : '14 d+';
    const ms = toMs(c.started_at);
    if (ms == null) return null;
    const s = Math.max(0, (now - ms) / 1000);
    if (s >= 14 * 86400) return '14 d+';
    return elapsedLong(s);
  });

  const probeUptime = $derived(
    probe?.probe ? uptimePercent(probe.probe.checks_24h, probe.probe.successes_24h) : null,
  );

  const filteredEvents = $derived.by(() => {
    if (eventFilter === 'all') return events;
    if (eventFilter === 'failures') return events.filter((e) => e.event === 'die' || e.event === 'oom');
    return events.filter((e) => e.event !== 'die' && e.event !== 'oom');
  });
  const hasOlder = $derived(allEvents.length > loadedCount);
  const logCount = $derived(Math.max(c?.log_matches_24h ?? 0, logs.length));

  function loadIncidents(id: string): void {
    void incidentsRes.load((signal) => api.incidents({ since: '24h', target_id: id }, signal));
  }
  function loadTimeline(id: string): void {
    void timelineRes.load((signal) => api.timeline({ since: '24h', slot: '30m', target_id: id }, signal));
  }
  function loadLogs(id: string): void {
    const since = new Date(store.clockNow() - 24 * 3600 * 1000).toISOString();
    void logsRes.load((signal) => api.logMatches({ since, target_id: id }, signal));
  }
  function loadEventsFirst(id: string): void {
    void eventsRes.load((signal) => api.events(id, signal));
  }
  function loadOlder(): void {
    loadedCount = Math.min(allEvents.length, loadedCount + 50);
  }
  function refreshEvents(): void {
    if (!targetId) return;
    newEventsPill = false;
    loadedCount = 50;
    loadEventsFirst(targetId);
  }
  function debounced(nameKey: string, fn: () => void): void {
    if (reloadTimers[nameKey]) clearTimeout(reloadTimers[nameKey]);
    reloadTimers[nameKey] = setTimeout(() => {
      delete reloadTimers[nameKey];
      fn();
    }, 300);
  }

  $effect(() => {
    const id = targetId;
    if (!id) return;
    loadedCount = 50;
    newEventsPill = false;
    incidentsRes.reset();
    timelineRes.reset();
    logsRes.reset();
    eventsRes.reset();
    loadIncidents(id);
    loadTimeline(id);
    loadLogs(id);
    loadEventsFirst(id);
    return () => {
      for (const t of Object.values(reloadTimers)) clearTimeout(t);
      incidentsRes.abort();
      timelineRes.abort();
      logsRes.abort();
      eventsRes.abort();
    };
  });

  $effect(() => {
    return store.onLive((evt) => {
      const id = targetId;
      if (!id) return;
      if (document.hidden && evt.type !== 'refresh') return;
      if (evt.type === 'refresh' || evt.type === 'sync' || evt.type === 'poll') {
        loadIncidents(id);
        loadTimeline(id);
        loadLogs(id);
        if (loadedCount > 50) newEventsPill = true;
        else loadEventsFirst(id);
        return;
      }
      const payload = (evt.data ?? {}) as { target_id?: string; id?: string };
      const relevant = !payload.target_id || payload.target_id === id;
      if (evt.type === 'docker' && relevant) {
        if (loadedCount > 50) {
          newEventsPill = true;
        } else {
          debounced('events', () => loadEventsFirst(id));
        }
        debounced('incidents', () => loadIncidents(id));
        debounced('timeline', () => loadTimeline(id));
      }
      if (evt.type === 'log_match' && relevant) debounced('logs', () => loadLogs(id));
      if (evt.type === 'target' && (payload.id === id || !payload.id)) {
        debounced('incidents', () => loadIncidents(id));
        debounced('events', () => loadEventsFirst(id));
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

  function sevTone(level: number): string {
    if (level <= SEV.error) return 'down';
    if (level === SEV.warning) return 'warn';
    return 'idle';
  }
  function parseExitCode(details: string): string | null {
    const m = /exitCode=(\d+)/.exec(details);
    return m ? m[1]! : null;
  }
  function eventTime(at: string): string {
    const ms = toMs(at);
    if (ms == null) return '—';
    const sameDay = new Date(ms).toDateString() === new Date(now).toDateString();
    return sameDay ? clock(ms, true) : `${dayMonth(ms)} ${clock(ms, true)}`;
  }
  function describeEvent(e: EventRow): string {
    const code = parseExitCode(e.details);
    const ca = e.counts_as;
    switch (e.event) {
      case 'die':
        if (ca === 'planned') return `Exited with code ${code ?? '0'} · planned, not a crash`;
        if (ca === 'crash') return `Exited with code ${code ?? '?'} · counts as a crash`;
        if (code === '0') return 'Exited with code 0';
        return code ? `Exited with code ${code}` : e.details || 'Container exited';
      case 'oom':
        return ca === 'crash' || !ca
          ? 'Killed after running out of memory · counts as a crash'
          : 'Killed after running out of memory';
      case 'kill':
        return ca === 'planned' ? 'Stop requested · planned restart' : 'Stop requested';
      case 'start':
        if (ca === 'recovery') return 'Started again by the restart policy';
        return e.details ? `Started · ${e.details}` : 'Container started';
      case 'restart':
        return e.details ? `Restarted · ${e.details}` : 'Restarted';
      case 'destroy':
        return 'Container removed';
      default:
        return e.details || e.event;
    }
  }
  function outageTitle(inc: Incident): string {
    if (inc.planned) return 'Planned restart';
    if (inc.reason === 'probe failed') return 'Check failed';
    return inc.reason || 'Container stopped';
  }
  function outageRange(inc: Incident): string {
    if (inc.state === 'unclosed') return `${clock(inc.started_at)} → —`;
    if (inc.state === 'open') return `${clock(inc.started_at)} → now`;
    return `${clock(inc.started_at)} → ${clock(inc.ended_at)}`;
  }
  function outageSub(inc: Incident): string {
    if (inc.planned) return 'kill then die within 30 s · not in totals';
    if (inc.state === 'unclosed') return 'no return recorded · duration unknown';
    if (inc.started_at_known === false) return 'outage started before the loaded events';
    return '';
  }
</script>

{#if showSkeleton}
  <div class="page-head">
    <div class="sk sk--line" style="width:160px;height:14px"></div>
    <div class="sk sk--line" style="width:320px;height:30px;margin-top:12px"></div>
  </div>
  <div class="card sk-card"><div class="sk sk--line" style="width:55%;height:24px"></div><div class="sk sk--line" style="width:100%;margin-top:18px"></div><div class="sk-bars">{#each Array(48) as _, i (i)}<div class="sk sk--bar"></div>{/each}</div></div>
{:else if store.status.error && !store.status.data}
  <div class="page-head">
    <nav class="crumbs" aria-label="Breadcrumb"><a href="/containers" data-link><Icon name="arrow-left" size={13} /> Containers</a><span>/</span><span>{name}</span></nav>
  </div>
  <section class="card empty-card">
    <Icon name="alert-circle" size={20} />
    <div>
      <h2>Couldn't load {name}</h2>
      <p class="muted">{store.status.error}</p>
    </div>
    <button type="button" class="btn btn--ghost" onclick={() => store.loadStatus()}>Retry</button>
  </section>
{:else if store.status.loaded && !target}
  <div class="page-head">
    <nav class="crumbs" aria-label="Breadcrumb"><a href="/containers" data-link><Icon name="arrow-left" size={13} /> Containers</a><span>/</span><span>{name}</span></nav>
  </div>
  <section class="card empty-card">
    <Icon name="box" size={20} />
    <div>
      <h2>{name} isn't watched any more</h2>
      <p class="muted">It may have been removed or lost the argus.monitor=true label.</p>
    </div>
    <a class="btn btn--ghost" href="/containers" data-link>Back to Containers</a>
  </section>
{:else if target}
  <div class="page-head container-head">
    <nav class="crumbs" aria-label="Breadcrumb">
      <a href="/containers" data-link><Icon name="arrow-left" size={13} /> Containers</a>
      <span>/</span>
      <span>{name}</span>
    </nav>
    <div class="container-head__row">
      <div>
        <div class="container-title">
          <h1>{name}</h1>
          {#if summary}
            <span class="pill pill--{summary.stateTone}">{summary.stateLabel}</span>
          {/if}
        </div>
        <p class="page-head__sub mono">
          {#if c?.image}{c.image}{/if}{#if c?.image && upFor}{' · '}{/if}{#if upFor}up {upFor}{/if}{#if target.created_at}{c?.image || upFor ? ' · ' : ''}watched since {dayMonthLong(toMs(target.created_at) ?? now)}{/if}
        </p>
      </div>
      <div class="container-head__actions">
        {#if probe}
          <a class="btn btn--ghost btn--sm" href={`/uptime/${encodeURIComponent(probe.name)}`} data-link>
            <Icon name="activity" size={14} /> Uptime check{#if probeUptime}{' · '}{probeUptime}{/if}
          </a>
        {/if}
        <a class="btn btn--ghost btn--sm" href={`/alerts?source=container&target=${encodeURIComponent(name)}&range=24h`} data-link>
          <Icon name="bell" size={14} /> Alerts for this container
        </a>
      </div>
    </div>
  </div>

  <div class="stack">
    <section class="card what-card">
      <div class="what-card__top">
        <div class="what-card__lead">
          <div class="eyebrow">WHAT HAPPENED</div>
          <h2 class="what-title">{whatTitle}</h2>
          <p class="what-sub">{whatSub}</p>
        </div>
        <div class="what-figures">
          <div class="figure">
            <span class="figure__label">Outages · 24h</span>
            <strong class="figure__value" class:is-red={outagesCount > 0}>{outagesCount}</strong>
            <span class="figure__caption">{plannedCount > 0 ? `+${plannedCount} planned, not counted` : 'non-planned outages'}</span>
          </div>
          <div class="figure">
            <span class="figure__label">Downtime</span>
            <strong class="figure__value">{durationExact(downtimeS)}</strong>
            <span class="figure__caption">measured exit → start</span>
          </div>
          <div class="figure">
            <span class="figure__label">Crashes · 15 min</span>
            <strong class="figure__value" class:is-red={crashes > 0}>{crashes}</strong>
            <span class="figure__caption">
              {#if store.settings?.crash_loop_restarts != null && store.settings?.crash_loop_window_s != null}
                {store.settings.crash_loop_restarts} exits in {Math.round(store.settings.crash_loop_window_s / 60)} min = crash loop
              {:else}
                crashes in the last 15 min
              {/if}
            </span>
          </div>
        </div>
      </div>

      <div class="timeline-block">
        <div class="timeline-block__head">
          <div class="timeline-block__title">
            <span class="section-title">Last 24 hours</span>
          </div>
          <div class="timeline-legend">
            <span><i class="legend-dot slot--none"></i> No events</span>
            <span><i class="legend-dot slot--planned"></i> Planned restart</span>
            <span><i class="legend-dot slot--outage"></i> Outage</span>
            <span><i class="legend-dot slot--no_data"></i> Collector off</span>
          </div>
        </div>
        {#if timelineRes.error && !timelineRes.data}
          <div class="inline-error">Couldn't load the timeline · <button type="button" class="link link--button" onclick={() => targetId && loadTimeline(targetId)}>Retry</button></div>
        {:else}
          <div class="timeline-strip timeline-strip--container">
            {#if slots.length === 0}
              {#each Array(48) as _, i (i)}<span class="slot slot--none" title="no events"></span>{/each}
            {:else}
              {#each slots as slot, i (i)}
                <span class="slot slot--{slot}" title={slotTitle(i, slot)}></span>
              {/each}
            {/if}
          </div>
        {/if}
        <div class="timeline-axis">
          <span>{clock(now - 24 * 3600 * 1000)}</span><span>{clock(now - 16 * 3600 * 1000)}</span><span>{clock(now - 8 * 3600 * 1000)}</span><span>now</span>
        </div>
        <div class="info-note">
          <Icon name="info" size={14} />
          Grey, not green, on purpose: Docker only reports changes, so a quiet stretch means nothing was recorded, not that the container was proven up. The uptime check proves that.
        </div>
      </div>
    </section>

    <div class="grid-2 grid-2--container">
      <div class="stack stack--tight">
        <section class="card outages-card">
          <div class="card__head">
            <div>
              <h2 class="card__title">Outages</h2>
              <p class="card__sub">rebuilt from Docker events, newest first</p>
            </div>
          </div>
          {#if incidentsRes.error && !incidentsRes.data}
            <div class="inline-error">Couldn't load outages · <button type="button" class="link link--button" onclick={() => targetId && loadIncidents(targetId)}>Retry</button></div>
          {:else if incidents.length === 0}
            <div class="empty-note">No outages in the last 24 hours.</div>
          {:else}
            <div class="outage-list">
              {#each incidents.slice(0, 6) as inc, i (inc.started_at + i)}
                <div class="outage-row" class:is-planned={inc.planned}>
                  <span class="outage-row__range mono">{outageRange(inc)}</span>
                  <div class="outage-row__main">
                    <span class="outage-row__title">{outageTitle(inc)}</span>
                    {#if outageSub(inc)}<span class="outage-row__sub">{outageSub(inc)}</span>{/if}
                  </div>
                  <span class="outage-row__dur mono" class:is-planned={inc.planned} class:is-red={!inc.planned && inc.state !== 'unclosed' && inc.state !== 'open'}>
                    {#if inc.state === 'unclosed'}
                      —
                    {:else if inc.duration_s != null}
                      {durationExact(inc.duration_s)}
                    {:else if inc.state === 'open'}
                      {elapsedLong(Math.max(0, (now - (toMs(inc.started_at) ?? now)) / 1000))}
                    {:else}
                      —
                    {/if}
                  </span>
                </div>
              {/each}
            </div>
            {#if incidents.length > 6}
              <div class="card__foot"><a class="link" href={`/history?tab=outages&range=24h&target=${encodeURIComponent(name)}`} data-link>{incidents.length - 6} more · Outages <Icon name="arrow-right" size={12} /></a></div>
            {/if}
            <div class="card__foot card__foot--note">A crash with no start after it shows its start time and “—”. Argus never guesses how long it lasted.</div>
          {/if}
        </section>

        <section class="card events-card">
          <div class="card__head card__head--wrap">
            <div>
              <h2 class="card__title">Docker events</h2>
              <p class="card__sub">as Docker reported them, newest first</p>
            </div>
            <div class="segmented segmented--sm" role="group" aria-label="Filter Docker events">
              <button type="button" class:is-active={eventFilter === 'all'} onclick={() => (eventFilter = 'all')}>All</button>
              <button type="button" class:is-active={eventFilter === 'failures'} onclick={() => (eventFilter = 'failures')}>Failures</button>
              <button type="button" class:is-active={eventFilter === 'lifecycle'} onclick={() => (eventFilter = 'lifecycle')}>Lifecycle</button>
            </div>
          </div>
          {#if newEventsPill}
            <button type="button" class="new-pill" onclick={refreshEvents}>
              <Icon name="refresh" size={12} /> New events · refresh
            </button>
          {/if}
          {#if eventsRes.error && !eventsRes.data}
            <div class="inline-error">Couldn't load Docker events · <button type="button" class="link link--button" onclick={() => targetId && loadEventsFirst(targetId)}>Retry</button></div>
          {:else if filteredEvents.length === 0}
            <div class="empty-note">No matching Docker events in the stored history.</div>
          {:else}
            <div class="event-list">
              {#each filteredEvents as e (e.id)}
                <div class="event-row" title={e.details || undefined}>
                  <span class="event-row__time mono">{eventTime(e.created_at)}</span>
                  <span class="event-pill event--{e.event}">{e.event}</span>
                  <span class="event-row__text">{describeEvent(e)}</span>
                </div>
              {/each}
            </div>
            {#if hasOlder}
              <div class="card__foot">
                <button type="button" class="link link--button" onclick={loadOlder}>
                  <Icon name="chevron-down" size={13} /> Load older events
                </button>
              </div>
            {/if}
          {/if}
        </section>
      </div>

      <div class="stack stack--tight">
        <section class="card details-card">
          <div class="card__head">
            <h2 class="card__title">Details</h2>
          </div>
          <dl class="kv-list">
            <div><dt>Status</dt><dd>{summary?.stateLabel ?? dockerState ?? '—'}</dd></div>
            <div>
              <dt>Crashes · 15 min</dt>
              <dd class:tone-amber={recovering} class:tone-red={crashLoop}>
                {crashes}
                {#if recovering && clearedAt}{' · '}clears {clearedAt}{/if}
                {#if crashLoop}{' · '}crash loop{/if}
              </dd>
            </div>
            <div><dt>Log matches · 24h</dt><dd class:tone-amber={logCount >= 3}>{logCount}</dd></div>
            <div>
              <dt>Last event</dt>
              <dd class="mono">{c?.last_event ?? '—'}{#if c?.last_event_at}{' · '}{eventTime(c.last_event_at)}{/if}</dd>
            </div>
            <div><dt>Watched since</dt><dd>{target.created_at ? dayMonthLong(toMs(target.created_at) ?? now) : '—'}</dd></div>
          </dl>
          <div class="label-contract">
            <span class="section-title">Watched because of the label</span>
            <code class="inline-code">argus.monitor=true</code>
            <p class="muted small">Remove the label to stop watching. Argus can't edit containers.</p>
          </div>
        </section>

        <section class="card ctn-logs-card">
          <div class="card__head">
            <div>
              <h2 class="card__title">Log matches</h2>
              <p class="card__sub">in the last 24 hours</p>
            </div>
            <span class="muted small mono">{logCount} in 24h</span>
          </div>
          {#if logsRes.error && !logsRes.data}
            <div class="inline-error">Couldn't load log matches · <button type="button" class="link link--button" onclick={() => targetId && loadLogs(targetId)}>Retry</button></div>
          {:else if logs.length === 0}
            <div class="log-empty">
              <Icon name="check-circle" size={15} />
              <div>
                <strong>No log line matched in 24 hours</strong>
                <p class="muted small">Only rules that matched are shown here.</p>
              </div>
            </div>
          {:else}
            <div class="log-match-list">
              {#each logs.slice(0, 5) as m (m.id)}
                <div class="log-match-row" title={m.message}>
                  <span class="status-dot tone-dot-{sevTone(m.severity)}"></span>
                  <span class="log-match-row__msg mono">{m.message}</span>
                  <span class="log-match-row__time mono">{clock(m.created_at)}</span>
                </div>
              {/each}
            </div>
            <div class="card__foot card__foot--flush">
              <a class="link" href={`/history?tab=logs&range=24h&target=${encodeURIComponent(name)}`} data-link>All matches <Icon name="arrow-right" size={12} /> History</a>
            </div>
          {/if}
        </section>
      </div>
    </div>
  </div>
{/if}
