<script lang="ts">
  import { clock } from '../lib/format';
  import { store } from '../lib/store.svelte';

  const offline = $derived(store.connection.phase === 'offline');
  const since = $derived(store.connection.offlineSince ?? store.connection.lastDataAt);
  const retrySeconds = $derived(
    store.connection.nextRetryAt != null
      ? Math.max(0, Math.ceil((store.connection.nextRetryAt - store.now) / 1000))
      : null,
  );
</script>

{#if offline}
  <div class="offline-banner" role="alert">
    <div class="offline-banner__inner">
      <span class="offline-banner__icon"><span class="status-dot is-red-dot"></span></span>
      <div class="offline-banner__text">
        <strong>Can't reach Argus{since != null ? ` since ${clock(since)}` : ''}.</strong>
        {#if since != null}Everything below is from {clock(since)} and isn't updating.{:else}Everything below isn't updating.{/if}
      </div>
      <div class="offline-banner__right">
        {#if retrySeconds != null}
          <span class="muted small">next try in {retrySeconds} s</span>
        {/if}
        <button type="button" class="btn btn--ghost btn--sm" onclick={() => store.retryNow()}>Retry now</button>
      </div>
    </div>
  </div>
{/if}
