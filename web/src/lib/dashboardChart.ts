// The data of a dashboard block (GET …/dashboard/blocks/{id}/data) as a Chart, for the forms line and bars.
// Pure: the translation is injected (`Tr`), as in dashboardDescribe.ts; the name read is dashboard.more.
import type { DashboardBlockData, DashboardUsual } from './api/dashboard';
import type { Chart, ChartBand, ChartItem, ChartSeries } from './chart';
import type { Tr } from './dashboardDescribe';
import { commonPrefix, shortName } from './dashboardNames.ts';
import { objectLabel } from './dashboardPage.ts';

/** The chart, and the text of the objects set aside ("+ 3 autres"), empty when none. */
export type BlockChart = Chart & { moreText: string; usual?: DashboardUsual };

/** The units drawn bare (no word after the figure): the others are plain counts. */
export const VALUE_UNITS = ['bytes', 'bytes/s', 'seconds', 'percent', 'messages/s', 'ms', 'rate'];

/** The unit of a Chart for the unit string of the server's catalogue ("bytes per second (estimated)" → bytes/s). */
export function chartUnit(unit: string): string {
  if (unit.startsWith('bytes per second')) return 'bytes/s';
  if (unit.startsWith('bytes')) return 'bytes';
  if (unit.startsWith('messages per second')) return 'messages/s';
  if (unit === 'seconds') return 'seconds';
  if (unit.startsWith('percent')) return 'percent';
  if (unit.startsWith('milliseconds')) return 'ms';
  if (/ per second/.test(unit)) return 'rate';
  return unit;
}

/** `pair`: the names are pairs "group|topic" (see `isPairs`). `title` (the title of the block, optional): the prefix it shares with every name is dropped from the labels, the whole name kept in `full`. */
export function blockChart(data: DashboardBlockData, tr?: Tr, title?: string, pair = false): BlockChart {
  const bars = data.form === 'bars';
  const prefix = title ? commonPrefix(data.objects.map((o) => objectLabel(o.name, pair)), title) : '';
  const short = (name: string) => {
    const shown = objectLabel(name, pair);
    const label = shortName(shown, prefix);
    return label === shown ? { label } : { label, full: shown };
  };
  // The bars word their own "+ N autres" (they know how many rows fit), the server's count is in `total`.
  const moreText = !bars && data.more > 0 ? (tr ? tr.t('dashboard.more', { n: data.more }) : `+ ${data.more}`) : '';
  const base = { id: 'block', measure: '', cluster: '', unit: chartUnit(data.unit), at: data.at, moreText };
  if (bars) {
    // A gone object has no value: it is not a bar.
    const items: ChartItem[] = data.objects.filter((o) => !o.gone && o.value !== undefined).map((o) => {
      const item: ChartItem = { ...short(o.name), value: o.value as number };
      if (o.value_partial) item.partial = o.value_partial;
      if (o.mean_size !== undefined) item.mean = o.mean_size;
      // Seconds on the wire, milliseconds in a Chart (as for the curves below).
      if (o.points && o.points.length > 0) item.points = o.points.map((p) => ({ t: p.t * 1000, v: p.v }));
      return item;
    });
    // A part of the total only when every bar is there, the sum is positive, no value is negative and the unit is not a percentage.
    const sum = items.reduce((a, i) => a + i.value, 0);
    if (data.more === 0 && sum > 0 && base.unit !== 'percent' && items.every((i) => i.value >= 0 && !i.partial)) for (const i of items) i.share = i.value / sum;
    return { ...base, type: 'bars', items, total: items.length + data.more };
  }
  const series: ChartSeries[] = data.objects.map((o) => {
    // The points of a block are in Unix seconds (the /curve shape); a Chart reads epoch milliseconds.
    const points = (o.points ?? []).map((p) => ({ t: p.t * 1000, v: p.v }));
    const s: ChartSeries = { ...short(o.name), cluster: '', object: o.name, measure: '', points };
    if (points.length === 0) s.state = 'missing';
    else if (points.length === 1) s.state = 'single';
    if (o.gone) s.gone = true;
    if (o.mean_size !== undefined) s.mean = o.mean_size;
    return s;
  });
  // The dotted extension of a gone series runs to the instant of the reading.
  const to = data.at > 0 ? data.at : undefined;
  const band: ChartBand | undefined = data.usual
    ? { ...data.usual, worst: data.usual.worst ? { ...data.usual.worst, t: data.usual.worst.t * 1000 } : null }
    : data.usual_missing
      ? { lo: [], hi: [], out: [], worst: null, missing: true }
      : undefined;
  return { ...base, type: 'line', series, ...(to ? { to } : {}), ...(data.usual ? { usual: data.usual } : {}), ...(band ? { band } : {}) };
}
