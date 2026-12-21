<script lang="ts">
  import { onDestroy, onMount, type Snippet } from 'svelte';
  import Icon from './Icon.svelte';

  let {
    title,
    onClose,
    children,
    width = 460,
  }: {
    title: string;
    onClose: () => void;
    children: Snippet;
    width?: number;
  } = $props();

  let dialogEl: HTMLDivElement | undefined = $state();
  let previousFocus: HTMLElement | null = null;

  function focusables(): HTMLElement[] {
    if (!dialogEl) return [];
    return [...dialogEl.querySelectorAll<HTMLElement>(
      'a[href], button:not([disabled]), input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])',
    )].filter((el) => el.offsetParent !== null);
  }

  function onKeydown(e: KeyboardEvent): void {
    if (e.key === 'Escape') {
      onClose();
      return;
    }
    if (e.key !== 'Tab' || !dialogEl) return;
    const list = focusables();
    if (list.length === 0) {
      e.preventDefault();
      return;
    }
    const first = list[0]!;
    const last = list[list.length - 1]!;
    const active = document.activeElement;
    if (e.shiftKey && (active === first || !dialogEl.contains(active))) {
      e.preventDefault();
      last.focus();
    } else if (!e.shiftKey && (active === last || !dialogEl.contains(active))) {
      e.preventDefault();
      first.focus();
    }
  }

  onMount(() => {
    previousFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    queueMicrotask(() => {
      if (!dialogEl || dialogEl.contains(document.activeElement)) return;
      focusables()[0]?.focus();
    });
  });

  onDestroy(() => {
    if (previousFocus?.isConnected) previousFocus.focus();
  });
</script>

<svelte:window onkeydown={onKeydown} />

<div class="modal-backdrop" role="presentation" onclick={(e) => { if (e.target === e.currentTarget) onClose(); }}>
  <div class="modal" bind:this={dialogEl} role="dialog" aria-modal="true" aria-label={title} style={`max-width:${width}px`}>
    <div class="modal__head">
      <h2 class="modal__title">{title}</h2>
      <button type="button" class="icon-btn" aria-label="Close" onclick={onClose}>
        <Icon name="x" size={16} />
      </button>
    </div>
    <div class="modal__body">
      {@render children()}
    </div>
  </div>
</div>
