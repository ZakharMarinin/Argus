<script lang="ts">
  import Icon from './Icon.svelte';
  import { store } from '../lib/store.svelte';
</script>

{#if store.notices.length > 0}
  <div class="notices" aria-live="polite" aria-relevant="additions">
    {#each store.notices as notice (notice.id)}
      <div
        class="notice notice--{notice.tone}"
        role="status"
        onmouseenter={() => store.pauseNotice(notice.id)}
        onmouseleave={() => store.resumeNotice(notice.id)}
        onfocusin={() => store.pauseNotice(notice.id)}
        onfocusout={() => store.resumeNotice(notice.id)}
      >
        <span class="notice__icon">
          {#if notice.tone === 'green'}
            <Icon name="check-circle" size={16} />
          {:else if notice.tone === 'red'}
            <Icon name="alert-circle" size={16} />
          {:else}
            <Icon name="bell" size={16} />
          {/if}
        </span>
        <div class="notice__body">
          <div class="notice__title">{notice.title}</div>
          <div class="notice__sub">{notice.sub}</div>
          {#if notice.actionLabel}
            <div class="notice__action">
              {#if notice.href}
                <a class="link" href={notice.href} data-link onclick={() => store.dismissNotice(notice.id)}>
                  {notice.actionLabel}
                  <Icon name="arrow-right" size={12} />
                </a>
              {:else if notice.onAction}
                <button type="button" class="link link--button" onclick={() => store.runNoticeAction(notice.id)}>
                  {notice.actionLabel}
                  <Icon name="arrow-right" size={12} />
                </button>
              {/if}
            </div>
          {/if}
        </div>
        <button type="button" class="icon-btn notice__close" aria-label="Dismiss notice" onclick={() => store.dismissNotice(notice.id)}>
          <Icon name="x" size={13} />
        </button>
      </div>
    {/each}
  </div>
{/if}
