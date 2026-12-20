<script lang="ts">
  import Icon from './Icon.svelte';
  import type { AttentionRow } from '../lib/logic/attention';

  let {
    row,
    fresh = false,
  }: {
    row: AttentionRow;
    fresh?: boolean;
  } = $props();

  const chipIcon = $derived.by(() => {
    if (row.tone === 'green') return 'check-circle';
    if (row.kind === 'recovering') return 'refresh';
    if (row.kind === 'noisy_logs') return 'file';
    if (row.kind === 'host_warning' || row.kind === 'host_critical') return 'alert-triangle';
    return 'alert-circle';
  });

  const typeIcon = $derived.by(() => {
    if (row.objectKind === 'container') return 'box';
    if (row.objectKind === 'host') return 'server';
    if (row.objectKind === 'logs') return 'file';
    return 'activity';
  });
</script>

<div class="attn-row tone-{row.tone}" class:is-fresh={fresh}>
  <div class="attn-row__meta">
    <span class="attn-chip">
      <Icon name={chipIcon} size={12} />
      <span>{row.chip}</span>
      {#if row.kind === 'recovering'}
        <span class="spin-slow" aria-hidden="true"><Icon name="refresh" size={11} /></span>
      {/if}
    </span>
    <span class="attn-row__since">{row.subtitle}</span>
  </div>
  <div class="attn-row__name">
    <span class="attn-name">{row.name}</span>
    <span class="attn-type"><Icon name={typeIcon} size={12} /> {row.typeLabel}</span>
  </div>
  <div class="attn-row__text" title={row.text}>{row.text}</div>
  <a class="attn-row__action" href={row.action.href} data-link>
    {row.action.label}
    <Icon name="arrow-right" size={13} />
  </a>
</div>
