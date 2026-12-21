<script lang="ts">
  import { onMount } from 'svelte';
  import Icon from './components/Icon.svelte';
  import NewTargetModal from './components/NewTargetModal.svelte';
  import Notices from './components/Notices.svelte';
  import OfflineBanner from './components/OfflineBanner.svelte';
  import TopBar from './components/TopBar.svelte';
  import Alerts from './pages/Alerts.svelte';
  import Container from './pages/Container.svelte';
  import Containers from './pages/Containers.svelte';
  import History from './pages/History.svelte';
  import Overview from './pages/Overview.svelte';
  import Settings from './pages/Settings.svelte';
  import Uptime from './pages/Uptime.svelte';
  import { initRouter, route } from './lib/router.svelte';
  import { store } from './lib/store.svelte';

  let newTargetOpen = $state(false);
  const current = $derived.by(() => route());

  onMount(() => {
    initRouter();
    store.init();
  });
</script>

<a class="skip-link" href="#main">Skip to content</a>

<TopBar onNewTarget={() => (newTargetOpen = true)} />
<OfflineBanner />

<main id="main" class="main">
  <div class="shell main__inner">
    {#if current.name === 'overview'}
      <Overview onNewTarget={() => (newTargetOpen = true)} />
    {:else if current.name === 'containers'}
      <Containers />
    {:else if current.name === 'container'}
      <Container />
    {:else if current.name === 'uptime'}
      <Uptime onNewTarget={() => (newTargetOpen = true)} />
    {:else if current.name === 'alerts'}
      <Alerts />
    {:else if current.name === 'history'}
      <History />
    {:else if current.name === 'settings'}
      <Settings />
    {:else}
      <div class="page-head"><h1>Page not found</h1></div>
      <section class="card empty-card">
        <Icon name="search" size={20} />
        <div>
          <h2>That page doesn't exist</h2>
          <p class="muted">The address may be old or mistyped.</p>
        </div>
        <a class="btn btn--ghost" href="/" data-link>Back to Overview</a>
      </section>
    {/if}
  </div>
</main>

<Notices />

{#if newTargetOpen}
  <NewTargetModal onClose={() => (newTargetOpen = false)} />
{/if}
