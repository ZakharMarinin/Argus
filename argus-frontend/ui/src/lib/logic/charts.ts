import { clock, toMs, weekdayShort } from '../format';
import type { LatencyPoint, LatencySeries, TargetStatus } from '../types';
import type { Palette } from '../theme';

export interface ChartSeriesInput {
  name: string;
  color: string;
  points: LatencyPoint[];
}

/** [timestamp, p95] pairs; null y breaks the line, it is never drawn as zero. */
export function lineData(points: LatencyPoint[]): [number, number | null][] {
  const out: [number, number | null][] = [];
  for (const p of points) {
    const ts = toMs(p.t);
    if (ts == null) continue;
    out.push([ts, p.p95_ms == null ? null : p.p95_ms]);
  }
  out.sort((a, b) => a[0] - b[0]);
  return out;
}

export interface SlowestPoint {
  ms: number;
  targetId: string;
  targetName: string;
  at: number;
}

export function slowestBuckets(
  series: LatencySeries,
  targets: TargetStatus[],
  visibleIds?: Set<string>,
): SlowestPoint | null {
  const byId = new Map(targets.map((t) => [t.id, t]));
  let best: SlowestPoint | null = null;
  for (const [id, points] of Object.entries(series.series)) {
    if (visibleIds && !visibleIds.has(id)) continue;
    const target = byId.get(id);
    for (const p of points) {
      if (p.p95_ms == null) continue;
      const ts = toMs(p.t);
      if (ts == null) continue;
      if (!best || p.p95_ms > best.ms) {
        best = { ms: p.p95_ms, targetId: id, targetName: target?.name ?? id, at: ts };
      }
    }
  }
  return best;
}

export function totalChecks(series: LatencySeries, visibleIds?: Set<string>): number {
  let total = 0;
  for (const [id, points] of Object.entries(series.series)) {
    if (visibleIds && !visibleIds.has(id)) continue;
    for (const p of points) total += p.checks ?? 0;
  }
  return total;
}

export function axisTimeLabel(ms: number, rangeMs: number): string {
  if (rangeMs <= 24 * 60 * 60 * 1000) return clock(ms);
  if (rangeMs <= 7 * 24 * 60 * 60 * 1000) return `${weekdayShort(ms)} ${new Date(ms).getDate()}`;
  return `${weekdayShort(ms)} ${new Date(ms).getDate()}`;
}

export interface ChartGap {
  from: number;
  to: number;
  kind: 'no_checks' | 'down';
}

/** Contiguous ranges where a line is broken, for a subtle markArea shade. */
export function gapRanges(points: LatencyPoint[], bucketS: number): ChartGap[] {
  const bucketMs = Math.max(1, bucketS) * 1000;
  const gaps: ChartGap[] = [];
  let current: ChartGap | null = null;
  for (const p of points) {
    const ts = toMs(p.t);
    if (ts == null) continue;
    const kind: ChartGap['kind'] | null =
      p.checks === 0 ? 'no_checks' : p.p95_ms == null ? 'down' : null;
    if (kind) {
      if (current && current.kind === kind && Math.abs(current.to - ts) <= bucketMs * 1.5) {
        current.to = ts + bucketMs;
      } else {
        if (current) gaps.push(current);
        current = { from: ts, to: ts + bucketMs, kind };
      }
    } else if (current) {
      gaps.push(current);
      current = null;
    }
  }
  if (current) gaps.push(current);
  return gaps;
}

function tooltipShell(palette: Palette, title: string, rows: { color?: string; text: string }[]): string {
  const rowHtml = rows
    .map(
      (r) =>
        `<div style="display:flex;align-items:center;gap:8px;margin-top:4px;font-size:12px;color:${palette.text}">` +
        (r.color ? `<span style="width:7px;height:7px;border-radius:50%;background:${r.color};display:inline-block"></span>` : '') +
        `<span>${r.text}</span></div>`,
    )
    .join('');
  return (
    `<div style="font-family:Inter,system-ui,sans-serif;min-width:120px">` +
    `<div style="font-size:11px;color:${palette.muted}">${title}</div>${rowHtml}</div>`
  );
}

export function latencyLineOption(opts: {
  series: ChartSeriesInput[];
  palette: Palette;
  from: number;
  to: number;
  bucketS: number;
}): Record<string, unknown> {
  const { series, palette, from, to, bucketS } = opts;
  const rangeMs = Math.max(1, to - from);
  const hasGapShade = series.length === 1;
  const gaps = hasGapShade ? gapRanges(series[0]!.points, bucketS) : [];

  const dataSeries = series.map((s, idx) => ({
    name: s.name,
    type: 'line',
    data: lineData(s.points),
    connectNulls: false,
    showSymbol: false,
    symbol: 'circle',
    symbolSize: 5,
    smooth: false,
    lineStyle: { width: 1.6, color: s.color },
    itemStyle: { color: s.color },
    emphasis: { disabled: true },
    ...(idx === 0 && gaps.length > 0
      ? {
          markArea: {
            silent: true,
            data: gaps.map((g) => [
              {
                xAxis: g.from,
                itemStyle: {
                  color: g.kind === 'down' ? `${palette.down}16` : `${palette.muted}12`,
                },
              },
              { xAxis: g.to },
            ]),
          },
        }
      : {}),
  }));

  return {
    animation: false,
    grid: { left: 44, right: 16, top: 16, bottom: 26, containLabel: false },
    tooltip: {
      trigger: 'axis',
      backgroundColor: palette.chartTooltipBg,
      borderColor: palette.chartTooltipBorder,
      borderWidth: 1,
      padding: [8, 10],
      textStyle: { color: palette.text, fontFamily: 'Inter, system-ui, sans-serif' },
      axisPointer: {
        type: 'line',
        lineStyle: { color: palette.chartAxis, width: 1, type: 'solid' },
      },
      formatter: (params: unknown) => {
        const list = (Array.isArray(params) ? params : [params]) as {
          seriesIndex?: number;
          data?: [number, number | null];
        }[];
        const first = list[0];
        const ts = first?.data?.[0];
        if (ts == null) return '';
        const lines: { color?: string; text: string }[] = [];
        for (const item of list) {
          const s = series[item.seriesIndex ?? 0];
          const val = item.data?.[1];
          if (!s) continue;
          if (val == null) {
            const point = s.points.find((p) => toMs(p.t) === ts);
            lines.push({ color: s.color, text: `${s.name}: ${point && point.checks === 0 ? 'no checks' : 'down'}` });
          } else {
            lines.push({ color: s.color, text: `${s.name}: ${Math.round(val)} ms` });
          }
        }
        return tooltipShell(palette, clock(ts, true), lines);
      },
    },
    xAxis: {
      type: 'time',
      min: from,
      max: to,
      axisLine: { lineStyle: { color: palette.chartGrid } },
      axisTick: { show: false },
      axisLabel: {
        color: palette.chartAxis,
        fontFamily: 'Inter, system-ui, sans-serif',
        fontSize: 10.5,
        hideOverlap: true,
        formatter: (value: number) => axisTimeLabel(value, rangeMs),
      },
      splitLine: { show: false },
      axisPointer: { show: false },
    },
    yAxis: {
      type: 'value',
      min: 0,
      axisLine: { show: false },
      axisTick: { show: false },
      axisLabel: {
        color: palette.chartAxis,
        fontFamily: 'Inter, system-ui, sans-serif',
        fontSize: 10.5,
        formatter: (value: number) => `${Math.round(value)} ms`,
      },
      splitLine: { lineStyle: { color: palette.chartGrid } },
    },
    series: dataSeries,
  };
}
