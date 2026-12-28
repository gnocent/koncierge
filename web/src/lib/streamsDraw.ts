// What the drawings of the Streams screens share. Pure: the words are given, no Svelte, no DOM.
import type { StreamSeries } from './api/ecosystem.ts';

/** « repartition 0009 », « orders-store »: what an internal topic says once the application, the operator and the zeros are gone. */
export function bare(topic: string, app: string, t: (key: 'sdraw.repartition', vars: { n: string }) => string): string {
  const s = topic.startsWith(`${app}-`) ? topic.slice(app.length + 1) : topic;
  const n = /-(\d{6,})-repartition$/.exec(s)?.[1];
  return n ? t('sdraw.repartition', { n: n.slice(-4) }) : s.replace(/-changelog$/, '');
}

const SECONDS = { '1h': 3600, '6h': 21_600, '24h': 86_400, '7d': 604_800, '15d': 1_296_000 } as const;
export type StreamPeriod = keyof typeof SECONDS;

/** The cells of the area of a period, the last ones of the series: of the day up to 24 h, of the hours beyond. Null: not measured. */
export function areaOf(day: StreamSeries | null | undefined, hours: StreamSeries | null | undefined, period: StreamPeriod): StreamSeries | null {
  const seconds = SECONDS[period];
  const s = seconds > SECONDS['24h'] ? hours : day;
  if (!s) return null;
  const cut = Math.max(0, s.lag.length - Math.ceil(seconds / s.step));
  return { from: s.from + cut * s.step * 1000, step: s.step, lag: s.lag.slice(cut), behind: s.behind.slice(cut) };
}
