export interface Palette {
  bg: string;
  surface: string;
  surface2: string;
  line: string;
  lineSoft: string;
  text: string;
  text2: string;
  muted: string;
  ok: string;
  warn: string;
  down: string;
  nodata: string;
  accent: string;
  okBar: string;
  warnBar: string;
  downBar: string;
  nodataBar: string;
  plannedBar: string;
  chart: string[];
  chartGrid: string;
  chartAxis: string;
  chartTooltipBg: string;
  chartTooltipBorder: string;
}

export const PALETTES: Record<'dark' | 'light', Palette> = {
  dark: {
    bg: '#0E0F11',
    surface: '#16171A',
    surface2: '#1E2023',
    line: '#25272B',
    lineSoft: '#1E2023',
    text: '#ECEBE7',
    text2: '#A3A19B',
    muted: '#908E88',
    ok: '#4CC38A',
    warn: '#E8A93E',
    down: '#F2695E',
    nodata: '#8B8A84',
    accent: '#F5A23C',
    okBar: '#264A3A',
    warnBar: '#B98328',
    downBar: '#D4544A',
    nodataBar: '#3A3C42',
    plannedBar: '#55575C',
    chart: ['#5B9CF6', '#F5A23C', '#A87BF2', '#C8C5BD'],
    chartGrid: '#222428',
    chartAxis: '#A3A19B',
    chartTooltipBg: '#1E2023',
    chartTooltipBorder: '#2A2C31',
  },
  light: {
    bg: '#F4F2EE',
    surface: '#FFFFFF',
    surface2: '#F0EEEA',
    line: '#E6E4DF',
    lineSoft: '#EFEDE8',
    text: '#1C1B19',
    text2: '#4E4C47',
    muted: '#6B6A65',
    ok: '#1C7550',
    warn: '#8A5A00',
    down: '#B93026',
    nodata: '#6B6A65',
    accent: '#9A5600',
    okBar: '#B5DEC7',
    warnBar: '#F1C56E',
    downBar: '#E8746B',
    nodataBar: '#E3E1DB',
    plannedBar: '#D6D3CC',
    chart: ['#2F6FED', '#D97706', '#7C4DD8', '#8A867C'],
    chartGrid: '#E9E7E2',
    chartAxis: '#6B6A65',
    chartTooltipBg: '#FFFFFF',
    chartTooltipBorder: '#D9D6CF',
  },
};

export function palette(resolved: 'dark' | 'light'): Palette {
  return PALETTES[resolved] ?? PALETTES.dark;
}
