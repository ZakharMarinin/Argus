<script lang="ts">
  import type { Snippet } from 'svelte';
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
</script>

<svelte:window onkeydown={(e) => { if (e.key === 'Escape') onClose(); }} />

<div class="modal-backdrop" role="presentation" onclick={(e) => { if (e.target === e.currentTarget) onClose(); }}>
  <div class="modal" role="dialog" aria-modal="true" aria-label={title} style={`max-width:${width}px`}>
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
