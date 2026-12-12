// The bands that mark on a heatmap or a curve when work took place: an operation declared, a restart seen, a job of Koncierge.
// Pure: the list comes from `GET …/operations?outside=0`. At most MAX_BANDS: the operations first, then the longest jobs, then the
// restarts seen; what is left out is counted so the screen can say it.
import type { Band } from './period';
import type { OperationList } from './api';
import { kindLabel } from './operations';
import { t, type Key } from './i18n';

export const MAX_BANDS = 12;

export interface WorkBands {
  bands: Band[];
  /** Bands left out beyond MAX_BANDS. */
  omitted: number;
  /** Only the last 50 jobs have a band. */
  jobsMore: boolean;
}

interface Hrefs {
  /** Each link is told the span of its object (`to` absent: still going), so the page it opens can look at that span. */
  op: (id: number, from: number, to: number | undefined) => string;
  job: (id: number, from: number, to: number | undefined) => string;
  seen: (from: number, to: number | undefined) => string;
}

const sec = (ms: number) => Math.floor(ms / 1000);

export function workBands(list: OperationList, from: number, to: number, href: Hrefs): WorkBands {
  const over = (a: number, b: number | undefined) => a < to && (b && b > 0 ? b : to) > from;
  const span = (a: number, b: number | undefined): Pick<Band, 'from' | 'to' | 'open'> => (b && b > 0 ? { from: sec(a), to: sec(b) } : { from: sec(a), open: true });
  const ops = (list.operations ?? [])
    .filter((o) => o.started && over(o.started, o.ended))
    .map((o) => ({ at: o.started!, band: { ...span(o.started!, o.ended), title: t('operation.gantt.bar', { kind: kindLabel(o.kind), state: t(`operation.state.${o.state}` as Key) }), href: href.op(o.id, o.started!, o.ended) } }));
  const jobs = (list.jobs ?? [])
    .filter((j) => over(j.created, j.ended))
    .map((j) => ({ len: (j.ended && j.ended > 0 ? j.ended : to) - j.created, at: j.created, band: { ...span(j.created, j.ended), title: t('operation.band.job', { id: j.id }), href: href.job(j.id, j.created, j.ended) } }))
    .sort((a, b) => b.len - a.len);
  const seen = (list.seen ?? [])
    .filter((g) => over(g.from, g.to))
    .map((g) => ({ at: g.from, band: { ...span(g.from, g.to), title: t('operation.band.seen', { brokers: [...new Set(g.restarts.map((r) => r.broker))].join(', ') }), href: href.seen(g.from, g.to) } }));
  const all = [...ops, ...jobs, ...seen];
  const kept = all.slice(0, Math.max(MAX_BANDS, ops.length));
  return { bands: kept.map((k) => k.band).sort((a, b) => a.from - b.from), omitted: all.length - kept.length, jobsMore: !!list.jobs_more };
}
