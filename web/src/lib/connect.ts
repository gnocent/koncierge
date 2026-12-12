// The list of the connectors of Kafka Connect, as the screen draws it. Pure: nothing here reads Connect or the API.
import type { ConnectCluster, ConnectSort } from './api';
import { t } from './i18n';

/** The sorts the list offers, in the order of their blocks. */
export const SORTS: ConnectSort[] = ['health', 'failed_tasks', 'failures', 'lag', 'name'];

/** What a gesture in bulk takes at most: the server refuses more. */
export const BULK_MAX = 200;

/** The two types of a connector. */
export const TYPES = ['source', 'sink'] as const;

/** The colour of a state says how it stands, never which connector it is. */
export const tone = (s: string) => (s === 'RUNNING' ? 'ok' : s === 'FAILED' ? 'bad' : s === 'PAUSED' ? 'idle' : 'warn');

/** The name of a class without its package. */
export const shortClass = (c: string) => c.slice(c.lastIndexOf('.') + 1);

export const isMasked = (v: string) => v === '********';
export const isReference = (v: string) => /^\$\{.*\}$/.test(v);
export const firstLine = (trace: string) => trace.split('\n', 1)[0];

/** The tasks of a connector as the segments of a bar: one per state, the failed ones first, each with its share in percent. */
export function taskSegments(states: Record<string, number>): { state: string; n: number; pct: number }[] {
  const order = ['FAILED', 'UNASSIGNED', 'RESTARTING', 'PAUSED', 'STOPPED', 'RUNNING'];
  const list = Object.entries(states).filter(([, n]) => n > 0);
  const total = list.reduce((s, [, n]) => s + n, 0);
  const rank = (s: string) => (order.includes(s) ? order.indexOf(s) : order.length);
  return list.sort((a, b) => rank(a[0]) - rank(b[0]) || a[0].localeCompare(b[0])).map(([state, n]) => ({ state, n, pct: (100 * n) / total }));
}

/** How many bars the failures of the 7 last days draw: one per failure, up to ten. */
export const failureBars = (n: number) => Math.min(Math.max(n, 0), 10);

/** The classes of the list as the bars of the filter: width in percent of the most frequent. */
export function classBars(classes: { class: string; n: number }[] | null | undefined, others: number): { class: string; n: number; pct: number; other: boolean }[] {
  classes = classes ?? [];
  const top = Math.max(1, others, ...classes.map((c) => c.n));
  const out = classes.map((c) => ({ class: c.class, n: c.n, pct: (100 * c.n) / top, other: false }));
  if (others > 0) out.push({ class: '', n: others, pct: (100 * others) / top, other: true });
  return out;
}

/** Why a Connect cluster does not answer, as one of the classes the server gives; an unknown one is an error. */
export function reasonOf(c: Pick<ConnectCluster, 'reason'>): 'unreachable' | 'rebalancing' | 'error' | 'not_started' {
  return c.reason === 'unreachable' || c.reason === 'rebalancing' || c.reason === 'not_started' ? c.reason : 'error';
}

/** A long name cut in the middle: its start and its end carry the sense. */
export function middleCut(name: string, max = 48): string {
  if (name.length <= max) return name;
  const head = Math.ceil((max - 1) * 0.55);
  return `${name.slice(0, head)}…${name.slice(name.length - (max - 1 - head))}`;
}

/** The partition or the offset of a source as one line, `key = value` for each of its keys (they are shaped by the plugin: a file, a table, a slot). */
export function shapeText(o: Record<string, unknown> | null | undefined): string {
  return Object.entries(o ?? {})
    .map(([k, v]) => `${k} = ${typeof v === 'object' ? JSON.stringify(v) : String(v)}`)
    .join(' · ');
}

/** The numbers of tasks as a sentence says them: `0 à 3` for a run, `1, 2` otherwise. */
export function taskIds(ids: number[]): string {
  const s = [...ids].sort((a, b) => a - b);
  return s.length > 2 && s.at(-1)! - s[0] === s.length - 1 ? t('connect.view.range', { from: s[0], to: s.at(-1)! }) : s.join(', ');
}
