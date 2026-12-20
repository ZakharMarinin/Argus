<script lang="ts">
  import { onDestroy, onMount } from 'svelte';
  import type { ChartInstance } from '../lib/echarts';

  let {
    option,
    height = 220,
    ariaLabel = 'Chart',
  }: {
    option: Record<string, unknown>;
    height?: number;
    ariaLabel?: string;
  } = $props();

  let el: HTMLDivElement;
  let chart: ChartInstance | null = null;
  let ready = $state(false);
  let failed = $state(false);
  let applied = false;
  let observer: ResizeObserver | null = null;
  let alive = true;

  function apply(opt: Record<string, unknown>): void {
    if (!chart) return;
    const next = {
      ...opt,
      animation: !applied,
      ...(applied ? {} : { animationDuration: 300 }),
    };
    chart.setOption(next, { notMerge: true });
    applied = true;
  }

  onMount(() => {
    void (async () => {
      try {
        const { createChart } = await import('../lib/echarts');
        if (!alive) return;
        chart = createChart(el);
        ready = true;
        observer = new ResizeObserver(() => {
          chart?.resize();
        });
        observer.observe(el);
      } catch {
        if (alive) failed = true;
      }
    })();
  });

  $effect(() => {
    if (!ready) return;
    // Track option changes and update in place; no re-animation after the first draw.
    apply(option);
  });

  onDestroy(() => {
    alive = false;
    observer?.disconnect();
    chart?.dispose();
    chart = null;
  });
</script>

<div class="echart" style={`height:${height}px`} bind:this={el} role="img" aria-label={ariaLabel}>
  {#if failed}
    <div class="chart-failed">Couldn't draw the chart</div>
  {/if}
</div>
