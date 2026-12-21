import { init, use } from 'echarts/core';
import { LineChart } from 'echarts/charts';
import { GridComponent, TooltipComponent, MarkAreaComponent } from 'echarts/components';
import { CanvasRenderer } from 'echarts/renderers';

// Only the pieces the dashboard draws: p95 lines over time. Imported lazily by EChart.svelte.
use([LineChart, GridComponent, TooltipComponent, MarkAreaComponent, CanvasRenderer]);

export type ChartInstance = ReturnType<typeof init>;

export function createChart(el: HTMLElement): ChartInstance {
  return init(el, { renderer: 'canvas' });
}
