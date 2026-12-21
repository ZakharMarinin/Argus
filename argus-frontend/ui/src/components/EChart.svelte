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
  let observer: ResizeObserver | null = null;
  let alive = true;

  function reducedMotion(): boolean {
    if (document.documentElement.getAttribute('data-motion') === 'reduced') return true;
    return window.matchMedia('(prefers-reduced-motion: reduce)').matches;
  }

  function apply(opt: Record<string, unknown>): void {
    if (!chart) return;
    const animate = !reducedMotion();
    chart.setOption(
      {
        ...opt,
        animation: animate,
        animationDuration: 350,
        animationDurationUpdate: 450,
        animationEasing: 'cubicOut',
        animationEasingUpdate: 'cubicOut',
      },
      { replaceMerge: ['series'] },
    );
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
    // Merge updates so lines transition smoothly instead of redrawing from scratch.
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
