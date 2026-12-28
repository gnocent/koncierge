// The charts of the answers of the assistant: what the server gives (internal/assistant/chart.go)
// and the figures that the card draws from it. The values are the server's; nothing here reads a
// cluster. The units are formatted as the rest of the application does (lib/format.ts).
import { bytes, duration, num, rate, shortDate, shortTime } from './format';
import { flowDescribe, flowTopics, type Tr as FlowTr } from './chart-flow';
import { de, t, tk, tn } from './i18n';
import { clusters } from './clusters.svelte';
import { brokerDisk, level, type Level } from './limits';
import { prefs } from './prefs.svelte';
import type { DashboardBlock } from './api';

export interface ChartPoint {
  t: number;
  v: number;
}

export interface ChartItem {
  label: string;
  value: number;
  /** The value misses members of the object it folds: it is a floor. */
  partial?: { measured: number; of: number };
  link?: string;
  /** The objects a bar groups (the ids of the brokers of a rack). */
  members?: string[];
  /** The group of the objects that belong to none (the brokers with no rack): its label is empty, the card words it. */
  unnamed?: boolean;
  /** The whole name when `label` is shortened (a dashboard block drops the prefix its title carries): kept for the tip. */
  full?: string;
  /** The short series of the object (a bar of a dashboard block), epoch milliseconds: the card draws it under the bar. */
  points?: ChartPoint[];
  /** The mean size of a message, bytes: for the bytes beside a rate of messages in the bubble of its short series; absent when not known. */
  mean?: number;
  /** Its part of the sum of the bars, 0 to 1; present only when every bar is shown and the sum means something. */
  share?: number;
}

/** One curve of a compared curve (see Chart.series). */
export interface ChartSeries {
  /** The mean size of a message, bytes: for the bytes beside a rate of messages in the bubble; absent when not known. */
  mean?: number;
  /** What tells the series from the others (object, topic, cluster, measure); empty when only the shift differs. */
  label?: string;
  /** The whole name when `label` is shortened (see ChartItem.full). */
  full?: string;
  cluster: string;
  object: string;
  topic?: string;
  measure: string;
  /** How far back the series was read, in milliseconds; 0 or absent for the reference. Its points are already brought onto the window. */
  shift_ms?: number;
  /** single: one point; zero: every value is zero; missing: nothing stored over the window. */
  state?: 'single' | 'zero' | 'missing';
  link?: string;
  /** How far above (negative: below) this series the first one is at its last point, in percent, worked out by the server. */
  gap_pct?: number;
  /** The object has left the topology: its curve stops at its last point, and the card hatches the end. */
  gone?: boolean;
  points?: ChartPoint[];
}

/** The usual range behind a curve (dashboard option `usual`): aligned on the points of the first series. */
export interface ChartBand {
  lo: (number | null)[];
  hi: (number | null)[];
  out: (-1 | 0 | 1)[];
  /** The hour furthest from the band: `t` in epoch milliseconds; null when none. */
  worst: { t: number; value: number; bound: number } | null;
  /** No hour has a band yet: nothing is drawn, the legend says so. */
  missing?: boolean;
}

/** The usual range behind a curve (dashboard option `usual`): aligned on the points of the first series. */
export interface ChartBand {
  lo: (number | null)[];
  hi: (number | null)[];
  out: (-1 | 0 | 1)[];
  /** The hour furthest from the band: `t` in epoch milliseconds; null when none. */
  worst: { t: number; value: number; bound: number } | null;
  /** No hour has a band yet: nothing is drawn, the legend says so. */
  missing?: boolean;
}

/** A chart of an answer: a curve (line), a compared curve (line with series) or a ranking in horizontal bars. */
export interface Chart {
  id: string;
  /** The block the « Épingler » button writes to the dashboard of its cluster (id and sizes are filled in on write). */
  pin?: DashboardBlock;
  type: 'line' | 'bars' | 'flow';
  /** What is drawn: group_lag, topic_rate, activity_topics, brokers_disk... Empty on a compared curve whose series differ on it. */
  measure: string;
  object?: string;
  cluster: string;
  /** messages, messages/s, bytes, seconds, partitions, replicas or percent. */
  unit: string;
  /** single: one point; zero: every value is zero. */
  state?: 'single' | 'zero';
  from?: number;
  to?: number;
  /** The instant of the reading, epoch milliseconds. */
  at: number;
  link?: string;
  points?: ChartPoint[];
  /** Two to four series of one unit on one axis: a compared curve; `points` is then empty. */
  series?: ChartSeries[];
  items?: ChartItem[];
  /** The usual range drawn behind the first series (a dashboard block with the option `usual`). */
  band?: ChartBand;
  /** The objects of the ranking when it keeps only the first ones. */
  total?: number;
  /** A flow: how many topics are outside the bands. */
  others?: number;
  /** The values of the bars are estimates, not measures: written with a ≈. */
  estimated?: boolean;
}

const locale = () => (prefs.lang === 'fr' ? 'fr-FR' : 'en-GB');
const fixed = (n: number, digits: number) => n.toLocaleString(locale(), { maximumFractionDigits: digits });

/** A value, whole: 241 900 messages, 4,4 k messages/s, 1,2 GiB, 12 min, 87,3 %. */
export function value(v: number, unit: string): string {
  switch (unit) {
    case 'bytes':
      return bytes(v);
    case 'bytes/s':
      return `${bytes(v)}/s`;
    case 'seconds':
      return duration(v * 1000);
    case 'percent':
      return `${fixed(v, 1)} %`;
    case 'messages/s':
      return rate(v);
    case 'ms':
      return `${num(Math.round(v))} ms`;
    case 'rate':
      return `${fixed(v, 1)}/s`;
    default:
      return num(Math.round(v));
  }
}

/** A value as short as an axis wants: 200 k, 1 GiB. */
export function short(v: number, unit: string): string {
  switch (unit) {
    case 'bytes':
      return bytes(v);
    case 'bytes/s':
      return `${bytes(v)}/s`;
    case 'seconds':
      return duration(v * 1000);
    case 'percent':
      return `${fixed(v, 0)} %`;
    case 'ms':
      return `${num(Math.round(v))} ms`;
    case 'rate':
      return `${fixed(v, 1)}/s`;
    default:
      return rate(v);
  }
}

/** The word after a value, for the units that do not carry theirs: messages, partitions. */
export const unitWord = (unit: string): string => tk(`chart.unit.${unit}`, {}, '');

/** The top of a scale that starts at 0: 1, 2, 2,5 or 5 times a power of ten over the biggest value. */
export function niceTop(max: number, unit: string): number {
  if (unit === 'percent') return 100;
  if (!(max > 0)) return 10;
  const p = 10 ** Math.floor(Math.log10(max));
  return ([1, 2, 2.5, 5, 10].map((m) => m * p).find((c) => c >= max) ?? 10 * p);
}

const MIN = 60_000;
const HOUR = 60 * MIN;
const steps = [5 * MIN, 10 * MIN, 15 * MIN, 30 * MIN, HOUR, 2 * HOUR, 3 * HOUR, 6 * HOUR, 12 * HOUR, 24 * HOUR, 48 * HOUR, 96 * HOUR, 168 * HOUR];

/** The ticks of a time axis, on round times of the local day, four at most. */
export function timeTicks(from: number, to: number, most = 4): { at: number; step: number }[] {
  const span = to - from;
  if (!(span > 0)) return [];
  const step = steps.find((s) => span / s <= most) ?? steps[steps.length - 1];
  const day = new Date(from);
  // Midnight of the zone chosen (the clock of the browser, or UTC): the ticks are round on the clock written.
  if (prefs.zone === 'utc') day.setUTCHours(0, 0, 0, 0);
  else day.setHours(0, 0, 0, 0);
  let at = day.getTime();
  while (at < from) at += step;
  const out: { at: number; step: number }[] = [];
  for (; at <= to && out.length < 12; at += step) out.push({ at, step });
  return out;
}

/** A window as a person says it: 30 min, 6 h, 2 d. */
export function windowLabel(span: number): string {
  // To the minute: the window of a question "over the last hour" is that, give or take the instant it was asked.
  const ms = Math.round(span / MIN) * MIN;
  if (ms % HOUR === 0 && ms <= 48 * HOUR) return `${ms / HOUR} h`;
  return duration(ms);
}

export const stamp = (at: number) => t('chart.stamp', { when: `${shortDate(at)} ${shortTime(at)}` });

/** The title of a card: "Retard de billing", "Messages produits par topic". */
export function title(c: Chart): string {
  const object = c.object ?? '';
  if (c.series?.length) return compareTitle(c);
  return tk(`chart.title.${c.measure}`, { of: de(object), object }, c.measure);
}

/** The labels of the series of a compared curve, each once. */
const labels = (c: Chart) => [...new Set((c.series ?? []).map((s) => s.label).filter((l): l is string => !!l))];

/** The title of a compared curve: what is compared, then what tells the series apart: "Débit de clickstream", "Retard : a, b". */
function compareTitle(c: Chart): string {
  const head = c.measure && c.object ? tk(`chart.title.${c.measure}`, { of: de(c.object), object: c.object }, c.measure) : c.measure ? seriesName(c) : c.object ? `${t('chart.compare')} ${de(c.object)}` : t('chart.compare');
  const tail = labels(c).join(', ');
  return tail ? `${head} : ${tail}` : head;
}

/** The texts of a flow, through the translator of the application. */
const flowTr: FlowTr = { t: (k, v) => t(k as never, v), tn: (k, n, v) => tn(k as never, n, v) };

/** What a curve counts, for the line under its title. */
export function subtitle(c: Chart): string {
  const parts = c.cluster ? [c.cluster] : [];
  if (c.type === 'line' && c.measure) parts.push(tk(`chart.what.${c.measure}`, {}, c.measure));
  if (c.from && c.to) parts.push(windowLabel(c.to - c.from));
  if (c.series?.length) {
    const clusters = new Set(c.series.map((s) => s.cluster));
    if (!c.cluster && clusters.size > 1) parts.push(t('chart.clusters', { n: clusters.size }));
    else if (!labels(c).length) parts.push(t('chart.same'));
  }
  else if (c.type === 'bars') {
    // What the bars count, for the regroupings whose title does not say it; the rankings of the lists say it in their title.
    const what = tk(`chart.what.${c.measure}`, {}, '');
    if (what) parts.push(what);
    parts.push(t('chart.at', { time: shortTime(c.at) }));
  }
  if (c.type === 'flow') parts.push(flowTopics(c, flowTr));
  else if (c.total && c.items) parts.push(t('chart.of', { n: num(c.items.length), total: num(c.total) }));
  return parts.join(' · ');
}

/** The name of the curve, in the legend: what the measure is called ("Retard", "Débit"). */
export const seriesName = (c: Chart) => tk(`chart.series.${c.measure}`, {}, c.measure);

/** How far back a series was read, as a person says it: "hier à la même heure", "il y a 1 h". */
export const shiftText = (ms: number) => tk(`chart.shift.${ms}`, { d: duration(ms) }, t('chart.shift.other', { d: duration(ms) }));

/** The name of a series in the legend: what tells it apart, then its shift; "aujourd’hui" for a series with neither. */
export function legendName(s: ChartSeries): string {
  const shift = s.shift_ms ? shiftText(s.shift_ms) : '';
  if (s.label) return shift ? `${s.label}, ${shift}` : s.label;
  return shift || t('chart.now');
}

/** The gap of a series with the first one, as the legend says it: "▲ +40 %", never the colour alone; empty when the server gave none. */
export function gapText(s: ChartSeries): { arrow: string; text: string } | null {
  const g = s.gap_pct;
  if (g === undefined || g === null) return null;
  const text = `${g > 0 ? '+' : g < 0 ? '−' : ''}${fixed(Math.abs(g), 0)} %`;
  return { arrow: g > 0 ? '▲' : g < 0 ? '▼' : '', text };
}

/** Why a series has nothing, in words: the history may not reach as far as its shift. */
export const missingWhy = (s: ChartSeries) => t(s.shift_ms ? 'chart.missing.shifted' : 'chart.missing.none');

/** The links of a compared curve: the one the series share, else one per screen, named by its first series. */
export function seriesLinks(c: Chart): { href: string; label: string }[] {
  if (c.link) return [{ href: c.link, label: openLabel(c) }];
  const seen = new Set<string>();
  const out: { href: string; label: string }[] = [];
  for (const s of c.series ?? []) {
    if (!s.link || seen.has(s.link)) continue;
    seen.add(s.link);
    out.push({ href: s.link, label: t('chart.open.series', { name: s.label || s.object }) });
  }
  return out;
}

/** The link of a card, said by the screen it opens: of the group, of the topic, of the broker. */
export const openLabel = (c: Chart) => tk(`chart.open.${c.measure.split('_')[0]}`, {}, t('chart.open'));

/** The label of a bar: a broker is a number, said as one. */
export const barLabel = (c: Chart, label: string) => (c.measure.startsWith('brokers_') ? t('chart.broker', { id: label }) : label);

/** The name of a bar: a rack and how many brokers it holds, "(sans rack)" for the brokers that have none, else the label. */
export function itemName(c: Chart, it: ChartItem): string {
  const name = it.unnamed ? t('chart.norack') : barLabel(c, it.label);
  return it.members?.length ? `${name} · ${tn('chart.members', it.members.length)}` : name;
}

/** What the tip of a bar says that its name does not: the brokers it groups. */
export const itemTip = (c: Chart, it: ChartItem): string => {
  const name = itemName(c, it.full ? { ...it, label: it.full } : it);
  return it.members?.length ? `${name} (${t('chart.members.tip', { ids: it.members.join(', ') })})` : name;
};

/** The value of a bar: "≈ " before an estimate. */
export const itemValue = (c: Chart, v: number): string => `${c.estimated ? '≈ ' : ''}${value(v, c.unit)}`;

/** The thresholds the application knows of a measure, in the unit of the chart; none for most. */
export function levelOf(c: Chart, v: number): Level {
  return c.measure === 'brokers_disk' ? level(v / 100, brokerDisk(clusters.diskTarget())) : 'ok';
}

/** What a card says of itself, for a reader who does not see it: the figures of the title. */
export function describe(c: Chart): string {
  if (c.series?.length) return describeSeries(c);
  if (c.type === 'flow') return flowDescribe(c, flowTr, (v) => value(v, c.unit) + unitText(c.unit));
  if (c.type === 'bars') return (c.items ?? []).map((i) => `${itemName(c, i)} ${itemValue(c, i.value)}${unitText(c.unit)}`).join(', ');
  const pts = c.points ?? [];
  if (!pts.length) return '';
  const vs = pts.map((p) => p.v);
  const last = pts[pts.length - 1];
  if (pts.length === 1) return t('chart.desc.single', { value: value(last.v, c.unit) + unitText(c.unit) });
  return t('chart.desc.line', { min: value(Math.min(...vs), c.unit), max: value(Math.max(...vs), c.unit) + unitText(c.unit), last: value(last.v, c.unit) + unitText(c.unit) });
}

/** A sentence per series: its name, then its figures or why it has none, and its gap. */
function describeSeries(c: Chart): string {
  const ref = c.series?.[0] ? legendName(c.series[0]) : '';
  return (c.series ?? [])
    .map((s) => {
      const pts = s.points ?? [];
      let body: string;
      if (!pts.length) body = `${t('chart.missing')}, ${missingWhy(s)}`;
      else {
        const vs = pts.map((p) => p.v);
        const last = value(pts[pts.length - 1].v, c.unit) + unitText(c.unit);
        body = pts.length === 1 ? t('chart.desc.single', { value: last }) : t('chart.desc.line', { min: value(Math.min(...vs), c.unit), max: value(Math.max(...vs), c.unit) + unitText(c.unit), last });
      }
      const gap = gapText(s);
      return `${legendName(s)} : ${body}${gap ? ` (${t('chart.gap.sr', { ref, gap: gap.text })})` : ''}`;
    })
    .join('. ');
}

/** A unit word after a value, spaced. */
export function unitText(unit: string): string {
  const w = unitWord(unit);
  return w ? ` ${w}` : '';
}
