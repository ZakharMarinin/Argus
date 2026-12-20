<script lang="ts">
  import { store } from '../lib/store.svelte';

  const label = $derived(store.connectionLabel());
  const title = $derived(
    store.connection.phase === 'live'
      ? 'Live stream open; changes arrive as events'
      : store.connection.phase === 'polling'
        ? 'Stream unavailable; REST is polled every 10 s while this tab is visible'
        : store.connection.phase === 'reconnecting'
          ? 'No message for 35 s or the stream closed; retrying with backoff'
          : store.connection.phase === 'offline'
            ? 'No answer from the stream or REST for 2 minutes'
            : 'First load, stream not open yet',
  );
</script>

<span class="conn-chip" class:is-ok={label.tone === 'ok'} class:is-amber={label.tone === 'amber'} class:is-red={label.tone === 'red'} title={title} aria-live="polite">
  <span class="status-dot" class:hollow={store.connection.phase === 'polling'}></span>
  <span>{label.text}</span>
</span>
