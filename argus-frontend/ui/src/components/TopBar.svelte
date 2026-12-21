<script lang="ts">
  import Icon from './Icon.svelte';
  import ConnectionChip from './ConnectionChip.svelte';
  import { href, nav, route } from '../lib/router.svelte';
  import { store } from '../lib/store.svelte';

  let { onNewTarget }: { onNewTarget: () => void } = $props();

  const current = $derived(route());
  let menuOpen = $state(false);

  const items: { key: string; label: string; href: string; mobileOnly?: boolean }[] = [
    { key: 'overview', label: 'Overview', href: '/' },
    { key: 'containers', label: 'Containers', href: '/containers' },
    { key: 'uptime', label: 'Uptime', href: '/uptime' },
    { key: 'alerts', label: 'Alerts', href: '/alerts' },
    { key: 'history', label: 'History', href: '/history' },
    { key: 'settings', label: 'Settings', href: '/settings', mobileOnly: true },
  ];

  function isActive(key: string): boolean {
    if (key === 'containers') return current.name === 'containers' || current.name === 'container';
    if (key === 'uptime') return current.name === 'uptime';
    return current.name === key;
  }

  $effect(() => {
    // Close the mobile menu whenever the route changes.
    void nav.path;
    menuOpen = false;
  });

  function onWindowClick(e: MouseEvent): void {
    if (!menuOpen) return;
    const target = e.target instanceof Element ? e.target : null;
    if (target?.closest('.topbar')) return;
    menuOpen = false;
  }
</script>

<svelte:window
  onkeydown={(e) => { if (e.key === 'Escape' && menuOpen) menuOpen = false; }}
  onclick={onWindowClick}
/>

<header class="topbar">
  <div class="shell topbar__inner">
    <div class="topbar__left">
      <a class="brand" href="/" data-link aria-label="Argus overview">
        <img class="brand__logo pixel" src="/img/argus-logo-128.png" alt="" width="28" height="28" />
        <span class="brand__name">Argus</span>
      </a>
      {#if store.host?.hostname}
        <span class="host-chip mono" title={store.host.hostname}>{store.host.hostname}</span>
      {/if}

      <nav class="nav" class:is-open={menuOpen} aria-label="Main navigation">
        {#each items as item (item.key)}
          <a
            class="nav__item"
            class:nav__item--mobile={item.mobileOnly}
            class:is-active={isActive(item.key)}
            href={item.href}
            data-link
            aria-current={isActive(item.key) ? 'page' : undefined}
          >
            <span>{item.label}</span>
            {#if item.key === 'overview' && store.navRedCount > 0}
              <span class="nav__dot" aria-label={`${store.navRedCount} problems`}></span>
            {/if}
          </a>
        {/each}
      </nav>
    </div>

    <div class="topbar__right">
      <ConnectionChip />
      <button type="button" class="btn btn--primary topbar__new" aria-label="New target" onclick={onNewTarget}>
        <Icon name="plus" size={14} />
        <span class="topbar__new-label">New target</span>
      </button>
      <a
        class="icon-btn topbar__gear"
        class:is-active={current.name === 'settings'}
        href="/settings"
        data-link
        aria-label="Settings"
        title="Settings"
      >
        <Icon name="gear" size={17} />
      </a>
      <button
        type="button"
        class="icon-btn topbar__menu"
        aria-label="Menu"
        aria-expanded={menuOpen}
        onclick={() => (menuOpen = !menuOpen)}
      >
        <Icon name={menuOpen ? 'x' : 'chevron-down'} size={17} />
      </button>
    </div>
  </div>
</header>
