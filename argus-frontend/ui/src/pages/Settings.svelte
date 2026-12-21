<script lang="ts">
  import { store, type MotionMode, type PopupsMode, type ThemeMode } from '../lib/store.svelte';

  const now = $derived(store.now);
  const c = $derived(store.connection);
  const s = $derived(store.settings);

  type CollectorRow = { label: string; value: string; source: string };

  const collectorRows = $derived.by<CollectorRow[]>(() => {
    const st = s;
    if (!st) return [];
    const rows: CollectorRow[] = [];
    if (st.failure_threshold != null) {
      rows.push({
        label: 'Down after',
        value: `${st.failure_threshold} ${st.failure_threshold === 1 ? 'failure' : 'failures'} in a row`,
        source: '/v1/api/settings',
      });
    }
    if (st.probe_interval_s != null) {
      rows.push({ label: 'Check interval', value: `${st.probe_interval_s} s`, source: 'config.yaml' });
    }
    if (st.host_interval_s != null) {
      rows.push({ label: 'Host sample', value: `every ${st.host_interval_s} s`, source: 'config.yaml' });
    }
    if (st.host_warning_pct != null || st.host_critical_pct != null || st.host_consecutive != null) {
      const levels =
        st.host_warning_pct != null && st.host_critical_pct != null
          ? `${st.host_warning_pct}% / ${st.host_critical_pct}%`
          : st.host_warning_pct != null
            ? `${st.host_warning_pct}%`
            : `${st.host_critical_pct}%`;
      const samples = st.host_consecutive != null ? ` · ${st.host_consecutive} samples` : '';
      rows.push({ label: 'Host warning / critical', value: `${levels}${samples}`, source: 'config.yaml' });
    }
    if (st.crash_loop_restarts != null && st.crash_loop_window_s != null) {
      const window = st.crash_loop_window_s % 60 === 0 ? `${st.crash_loop_window_s / 60} min` : `${st.crash_loop_window_s} s`;
      rows.push({
        label: 'Crash loop',
        value: `${st.crash_loop_restarts} exits in ${window}`,
        source: 'config.yaml',
      });
    }
    if (st.alert_cooldown_s != null) {
      const cooldown =
        st.alert_cooldown_s % 60 === 0 ? `${st.alert_cooldown_s / 60} min per source` : `${st.alert_cooldown_s} s per source`;
      rows.push({ label: 'Telegram cooldown', value: cooldown, source: 'config.yaml' });
    }
    if (st.retention_s != null) {
      const kept = st.retention_s % 86400 === 0 ? `${st.retention_s / 86400} days` : `${st.retention_s} s`;
      rows.push({ label: 'History kept', value: kept, source: 'config.yaml' });
    }
    return rows;
  });

  const missingApiFields = $derived(
    store.settings != null &&
      ['probe_interval_s', 'host_interval_s', 'host_warning_pct', 'alert_cooldown_s', 'retention_s'].some(
        (key) => (store.settings as unknown as Record<string, unknown>)[key] == null,
      ),
  );

  const modeValue = $derived(c.mode === 'stream' ? 'live stream' : 'polling every 10 s');
  const modePill = $derived(c.mode === 'stream' ? '/v1/api/stream' : 'REST');
  const lastMessageAge = $derived(
    (() => {
      const at = c.lastMessageAt ?? c.lastContactAt;
      if (at == null) return '—';
      const sec = Math.max(0, Math.floor((now - at) / 1000));
      return `${sec} s ago`;
    })(),
  );

  const themes: { key: ThemeMode; label: string }[] = [
    { key: 'dark', label: 'Dark' },
    { key: 'light', label: 'Light' },
    { key: 'system', label: 'System' },
  ];
  const popups: { key: PopupsMode; label: string }[] = [
    { key: 'problems', label: 'Problems' },
    { key: 'off', label: 'Off' },
  ];
  const motions: { key: MotionMode; label: string }[] = [
    { key: 'system', label: 'System' },
    { key: 'reduced', label: 'Reduced' },
  ];
</script>

<div class="page-head">
  <h1>Settings</h1>
  <p class="page-head__sub">Argus only reads: watched containers come from Docker labels, targets from Uptime</p>
</div>

<div class="stack">
  <section class="card settings-card">
    <div class="card__head">
      <div>
        <h2 class="card__title">This browser</h2>
        <p class="card__sub">stored in localStorage · other devices keep their own</p>
      </div>
    </div>
    <div class="settings-rows">
      <div class="settings-row">
        <div class="settings-row__label">
          <span class="settings-row__name">Theme</span>
          <span class="settings-row__desc">Dark is the default. System follows the OS setting.</span>
        </div>
        <div class="segmented segmented--sm" role="group" aria-label="Theme">
          {#each themes as opt (opt.key)}
            <button type="button" class:is-active={store.theme === opt.key} aria-pressed={store.theme === opt.key} onclick={() => store.setTheme(opt.key)}>{opt.label}</button>
          {/each}
        </div>
      </div>
      <div class="settings-row">
        <div class="settings-row__label">
          <span class="settings-row__name">Pop-up notices</span>
          <span class="settings-row__desc">Shown when something goes down or comes back while you're on another page. Warnings never pop up.</span>
        </div>
        <div class="segmented segmented--sm" role="group" aria-label="Pop-up notices">
          {#each popups as opt (opt.key)}
            <button type="button" class:is-active={store.popups === opt.key} aria-pressed={store.popups === opt.key} onclick={() => store.setPopups(opt.key)}>{opt.label}</button>
          {/each}
        </div>
      </div>
      <div class="settings-row">
        <div class="settings-row__label">
          <span class="settings-row__name">Motion</span>
          <span class="settings-row__desc">Rows slide in and out. Reduced turns that off; System follows the OS setting.</span>
        </div>
        <div class="segmented segmented--sm" role="group" aria-label="Motion">
          {#each motions as opt (opt.key)}
            <button type="button" class:is-active={store.motion === opt.key} aria-pressed={store.motion === opt.key} onclick={() => store.setMotion(opt.key)}>{opt.label}</button>
          {/each}
        </div>
      </div>
    </div>
  </section>

  <div class="grid-2 settings-bottom">
    <section class="card collector-card">
      <div class="card__head">
        <div>
          <h2 class="card__title">Collector</h2>
          <p class="card__sub">read-only · change these in the collector's config.yaml and restart it</p>
        </div>
      </div>
      {#if !store.settingsLoaded}
        <div class="empty-note">Reading collector settings…</div>
      {:else if store.settingsError && !s}
        <div class="inline-error">Couldn't load collector settings · <button type="button" class="link link--button" onclick={() => store.loadSettings()}>Retry</button></div>
      {:else if collectorRows.length === 0}
        <div class="empty-note">This collector doesn't expose its settings yet.</div>
      {:else}
        <dl class="settings-kv">
          {#each collectorRows as row (row.label)}
            <div class="settings-kv__row">
              <dt>{row.label}</dt>
              <dd>
                <span class="settings-kv__value">{row.value}</span>
                <span class="source-pill mono">{row.source}</span>
              </dd>
            </div>
          {/each}
        </dl>
      {/if}
      {#if missingApiFields}
        <div class="warn-note">
          <span class="warn-note__icon">!</span>
          <span>Some thresholds are not exposed by this collector yet, so the texts that depend on them are hidden instead of assuming defaults from the mock.</span>
        </div>
      {/if}
    </section>

    <section class="card connection-card">
      <div class="card__head">
        <div>
          <h2 class="card__title">Connection</h2>
          <p class="card__sub">how this tab gets its data</p>
        </div>
      </div>
      <dl class="settings-kv">
        <div class="settings-kv__row">
          <dt>Mode</dt>
          <dd>
            <span class="settings-kv__value">{modeValue}</span>
            <span class="source-pill mono">{modePill}</span>
          </dd>
        </div>
        <div class="settings-kv__row">
          <dt>Last message</dt>
          <dd>
            <span class="settings-kv__value">{lastMessageAge}</span>
            <span class="source-pill mono">ping 15 s</span>
          </dd>
        </div>
        <div class="settings-kv__row">
          <dt>Reconnects</dt>
          <dd>
            <span class="settings-kv__value">{c.reconnects}</span>
            <span class="source-pill mono">this tab</span>
          </dd>
        </div>
      </dl>
    </section>
  </div>
</div>
