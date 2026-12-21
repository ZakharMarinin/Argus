<script lang="ts">
  import { clock, fmtPercentValue, toMs } from '../lib/format';
  import { store } from '../lib/store.svelte';
  import type { HostMetric, HostSnapshot, Settings } from '../lib/types';

  let {
    host,
    settings = null,
  }: {
    host: HostSnapshot | null;
    settings?: Settings | null;
  } = $props();

  const now = $derived(store.now);
  const warnPct = $derived(settings?.host_warning_pct);
  const critPct = $derived(settings?.host_critical_pct);
  const consecutive = $derived(settings?.host_consecutive);
  const interval = $derived(settings?.host_interval_s);

  const subNote = $derived.by(() => {
    const bits: string[] = ['latest sample only'];
    if (interval) bits[0] = `latest sample only, every ${interval} s`;
    const thresholds: string[] = [];
    if (warnPct != null && critPct != null) thresholds.push(`warns at ${warnPct}%, critical at ${critPct}%`);
    else if (warnPct != null) thresholds.push(`warns at ${warnPct}%`);
    else if (critPct != null) thresholds.push(`critical at ${critPct}%`);
    if (consecutive != null) thresholds.push(`after ${consecutive} samples in a row`);
    return thresholds.length ? `${bits.join('')} · ${thresholds.join(', ')}` : bits.join('');
  });

  const sampledMs = $derived(toMs(host?.sampled_at));
  const stale = $derived(sampledMs != null && now - sampledMs > 60_000);

  function levelWord(m: HostMetric | null): string {
    if (!m) return '—';
    if (m.level === 'critical') return 'Critical';
    if (m.level === 'warning') return 'Warning';
    return 'Normal';
  }

  function levelTone(m: HostMetric | null): 'ok' | 'amber' | 'red' | 'idle' {
    if (!m) return 'idle';
    if (m.level === 'critical') return 'red';
    if (m.level === 'warning') return 'amber';
    return 'idle';
  }

  function meterTone(m: HostMetric | null): 'ok' | 'amber' | 'red' | 'idle' {
    if (!m) return 'idle';
    if (m.level === 'critical') return 'red';
    if (m.level === 'warning') return 'amber';
    if (m.level === 'ok') return 'ok';
    return 'idle';
  }

  function tileCaption(name: 'cpu' | 'memory' | 'disk', m: HostMetric | null): string {
    if (!m) return 'not readable on this host';
    if (name === 'cpu') return 'shown for context · never alerts';
    if (name === 'disk' && m.used != null && m.total != null && m.total > 0) {
      const free = Math.max(0, 100 - (m.used / m.total) * 100);
      const parts = [`${Math.round(free)}% free`];
      if (warnPct != null && critPct != null) parts.unshift(`warns at ${warnPct}%`);
      return parts.length > 1 ? parts.join(' · ') : parts[0]!;
    }
    return warnPct != null && critPct != null
      ? `warns at ${warnPct}% · critical at ${critPct}%`
      : 'level comes from the collector';
  }

  const metrics = $derived.by(() => {
    if (!host) return [];
    return [
      { name: 'cpu' as const, label: 'CPU', metric: host.cpu },
      { name: 'memory' as const, label: 'Memory', metric: host.memory },
      { name: 'disk' as const, label: 'Disk', metric: host.disk },
    ];
  });
</script>

<section class="card host-card">
  <div class="card__head">
    <div>
      <h2 class="card__title">{host?.hostname ? `Host · ${host.hostname}` : 'Host'}</h2>
      <p class="card__sub">{subNote}</p>
    </div>
    {#if host}
      <div class="host-card__time mono" class:is-stale={stale} title={stale ? 'The sample is older than a minute' : 'Time of the latest sample'}>
        {host.sampled_at ? clock(host.sampled_at, true) : 'no sample yet'}
      </div>
    {/if}
  </div>

  {#if !host}
    {#if store.hostLoading}
      <div class="empty-note">Loading host sample…</div>
    {:else if store.hostError}
      <div class="inline-error">Couldn't load the host sample · <button type="button" class="link link--button" onclick={() => store.loadHost()}>Retry</button></div>
    {:else}
      <div class="empty-note">No host sample yet. The collector hasn't reported CPU, memory or disk.</div>
    {/if}
  {:else}
    <div class="host-tiles">
      {#each metrics as item (item.name)}
        {@const m = item.metric}
        {@const pct = m ? Math.max(0, Math.min(100, m.percent)) : 0}
        <div class="host-tile">
          <div class="host-tile__top">
            <span class="host-tile__label">{item.label}</span>
            <span class="host-tile__level tone-{levelTone(m)}">{levelWord(m)}</span>
          </div>
          <div class="host-tile__value tone-{levelTone(m)}">{m ? fmtPercentValue(m.percent) : '—'}</div>
          <div class="meter" aria-hidden="true">
            <div class="meter__fill tone-bg-{meterTone(m)}" style={`width:${pct}%`}></div>
            {#if item.name !== 'cpu' && critPct != null}
              <span class="meter__tick" style={`left:${Math.max(0, Math.min(100, critPct))}%`}></span>
            {/if}
          </div>
          <div class="host-tile__caption">{tileCaption(item.name, m)}</div>
        </div>
      {/each}
    </div>
  {/if}
</section>
