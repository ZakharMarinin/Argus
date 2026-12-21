<script lang="ts">
  let { name, size = 16 }: { name: string; size?: number } = $props();
</script>

<svg
  class="icon"
  width={size}
  height={size}
  viewBox="0 0 20 20"
  fill="none"
  stroke="currentColor"
  stroke-width="1.6"
  stroke-linecap="round"
  stroke-linejoin="round"
  aria-hidden="true"
>
  {#if name === 'gear'}
    <g transform="scale(0.8333)">
      <path d="M12.22 2h-.44a2 2 0 0 0-2 2v.18a2 2 0 0 1-1 1.73l-.43.25a2 2 0 0 1-2 0l-.15-.08a2 2 0 0 0-2.73.73l-.22.38a2 2 0 0 0 .73 2.73l.15.1a2 2 0 0 1 1 1.72v.51a2 2 0 0 1-1 1.74l-.15.09a2 2 0 0 0-.73 2.73l.22.38a2 2 0 0 0 2.73.73l.15-.08a2 2 0 0 1 2 0l.43.25a2 2 0 0 1 1 1.73V20a2 2 0 0 0 2 2h.44a2 2 0 0 0 2-2v-.18a2 2 0 0 1 1-1.73l.43-.25a2 2 0 0 1 2 0l.15.08a2 2 0 0 0 2.73-.73l.22-.39a2 2 0 0 0-.73-2.73l-.15-.08a2 2 0 0 1-1-1.74v-.5a2 2 0 0 1 1-1.74l.15-.09a2 2 0 0 0 .73-2.73l-.22-.38a2 2 0 0 0-2.73-.73l-.15.08a2 2 0 0 1-2 0l-.43-.25a2 2 0 0 1-1-1.73V4a2 2 0 0 0-2-2z" />
      <circle cx="12" cy="12" r="3" />
    </g>
  {:else if name === 'plus'}
    <path d="M10 4v12M4 10h12" />
  {:else if name === 'minus'}
    <path d="M4 10h12" />
  {:else if name === 'chevron-down'}
    <path d="M5 7.5l5 5 5-5" />
  {:else if name === 'chevron-up'}
    <path d="M5 12.5l5-5 5 5" />
  {:else if name === 'arrow-right'}
    <path d="M4 10h12M11 5l5 5-5 5" />
  {:else if name === 'arrow-left'}
    <path d="M16 10H4M9 5l-5 5 5 5" />
  {:else if name === 'search'}
    <circle cx="8.5" cy="8.5" r="5" />
    <path d="M12.4 12.4L17 17" />
  {:else if name === 'box'}
    <path d="M10 2.8l6.2 3.4v7.6L10 17.2l-6.2-3.4V6.2L10 2.8z" />
    <path d="M3.8 6.2L10 9.6l6.2-3.4M10 9.6v7.6" />
  {:else if name === 'alert-circle'}
    <circle cx="10" cy="10" r="7" />
    <path d="M10 6.2v4.4M10 13.5h.01" />
  {:else if name === 'alert-triangle'}
    <path d="M10 3.2l7 12.2H3L10 3.2z" />
    <path d="M10 8v3.4M10 13.5h.01" />
  {:else if name === 'check-circle'}
    <circle cx="10" cy="10" r="7" />
    <path d="M6.8 10.2l2.2 2.2 4.2-4.4" />
  {:else if name === 'bell'}
    <path d="M5 13.5V9a5 5 0 0110 0v4.5l1.5 1.8H3.5L5 13.5z" />
    <path d="M8.2 17a2 2 0 003.6 0" />
  {:else if name === 'clock'}
    <circle cx="10" cy="10" r="7" />
    <path d="M10 6v4.2l2.6 1.6" />
  {:else if name === 'x'}
    <path d="M5 5l10 10M15 5L5 15" />
  {:else if name === 'external'}
    <path d="M11 4h5v5M16 4l-7 7M8 5H4.5v10.5H15V12" />
  {:else if name === 'trash'}
    <path d="M4.5 6h11M8 6V4.2h4V6M6 6l.7 10h6.6L14 6" />
  {:else if name === 'file'}
    <path d="M5.5 3h6l3 3v11h-9V3z" />
    <path d="M11.5 3v3h3M8 10h4M8 13h4" />
  {:else if name === 'server'}
    <rect x="3" y="4" width="14" height="5" rx="1.2" />
    <rect x="3" y="11" width="14" height="5" rx="1.2" />
    <path d="M6 6.5h.01M6 13.5h.01" />
  {:else if name === 'activity'}
    <path d="M2.5 10h4l1.8-4 3.2 8 1.8-4h4.2" />
  {:else if name === 'info'}
    <circle cx="10" cy="10" r="7" />
    <path d="M10 9v4.2M10 6.5h.01" />
  {:else if name === 'refresh'}
    <path d="M15.5 7.5A6 6 0 104 10.5M15.5 4v3.5H12" />
  {:else if name === 'x-circle'}
    <circle cx="10" cy="10" r="7" />
    <path d="M7.5 7.5l5 5M12.5 7.5l-5 5" />
  {:else}
    <circle cx="10" cy="10" r="6" />
  {/if}
</svg>
