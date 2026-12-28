// The series of the bands of the History of a broker, on the columns of the period, with what was not collected and what was noted.
// Pure: no Svelte, no DOM, no clock.
import { span } from '../../../lib/groupSay.ts';
import type { FriezeHole, FriezeMark } from '../../../components/group/draw/frieze.types';
import type { ChronicleAnswer, ChronicleItem } from '../../../lib/api/chronicle.ts';
import type { Grid } from '../../../lib/api/flow.ts';
import type { Neighbours } from '../../../lib/api/health.ts';
import type { Cells } from '../../../lib/fil.ts';
import { isGap } from '../../../lib/marks.ts';
import type { Words } from './pills.ts';
import type { Ends } from './top.ts';

export interface Reads {
  neighbours: Neighbours | null;
  replicas: Grid | null;
  leaders: Grid | null;
  isr: Grid | null;
  used: Grid | null;
  copy: Grid | null;
}

export interface Series { written: Cells; read: Cells; replicas: Cells; leaders: Cells; isr: Cells; used: Cells; copy: Cells }

/** `cols`: the columns the period was read in. */
export function series(r: Reads, id: number, cols: number): Series {
  const empty = (): Cells => Array.from({ length: cols }, () => null);
  const row = (g: Grid | null, key: string): Cells => g?.rows.find((x) => x.key === key)?.cells ?? empty();
  const n = r.neighbours;
  return {
    written: n?.written.map((c) => c.own) ?? empty(),
    read: n?.read?.map((c) => c.own) ?? empty(),
    replicas: row(r.replicas, String(id)),
    leaders: row(r.leaders, String(id)),
    isr: row(r.isr, String(id)),
    used: row(r.used, String(id)),
    copy: row(r.copy, `${id}|bytes_replicated`),
  };
}

export function ends(cells: Cells): Ends {
  const known = cells.filter((v): v is number => v !== null);
  return { was: known[0] ?? null, now: known.at(-1) ?? null, most: known.length ? Math.max(...known) : null };
}

const BANDS: Record<string, (keyof Series)[]> = { kafka: ['written', 'read'], leaders: ['replicas', 'leaders', 'isr'], copy: ['copy'], disk: ['used'] };

/** What stands before the first measure of a band is not known: hatched, never an empty band that reads as zero. */
function unmeasured(s: Series, from: number, end: number): FriezeHole[] {
  const cols = s.written.length;
  const starts = new Map<number, string[]>();
  for (const [band, keys] of Object.entries(BANDS)) {
    const firsts = keys.map((k) => s[k].findIndex((v) => v !== null)).filter((i) => i >= 0);
    const first = firsts.length ? Math.min(...firsts) : cols;
    if (first > 0) starts.set(first, [...(starts.get(first) ?? []), band]);
  }
  return [...starts].map(([first, bands]) => ({ from, to: from + (first * (end - from)) / cols, bands }));
}

/** The holes of the collection cover every measure; a lost broker leaves what only it can say empty from its stop on. Each reason is
 *  written once, on its widest hole. */
export function holesOf(chronicle: ChronicleAnswer | null, s: Series | null, lostSince: number | null, from: number, end: number, { t }: Words): FriezeHole[] {
  const worded = (holes: FriezeHole[], words: string) => {
    const widest = holes.reduce<FriezeHole | undefined>((a, h) => (!a || h.to - h.from > a.to - a.from ? h : a), undefined);
    return holes.map((h) => (h === widest ? { ...h, words } : h));
  };
  const before = s ? unmeasured(s, from, end) : [];
  // A gap inside what was never measured says nothing more.
  const known = before.length ? Math.min(...before.map((h) => h.to)) : from;
  const gaps = (chronicle?.items ?? []).filter(isGap).map((i) => ({ from: i.ts_lo || i.ts, to: i.ts, bands: Object.keys(BANDS) })).filter((g) => g.to > known);
  // Several gaps are said once, counted: their labels would stand on each other.
  const lasted = gaps.reduce((sum, g) => sum + g.to - Math.max(g.from, from), 0);
  const said = gaps.length > 1 ? t('bpast.holes', { n: gaps.length, d: span(lasted / 1000) }) : t('bpast.hole');
  // Short gaps beside a long stretch never measured: their sentence would stand on the readings, so it goes with that of the stretch.
  const short = gaps.every((g) => g.to - Math.max(g.from, from) < (end - from) / 4);
  const joined = gaps.length > 0 && short && known - from > (end - from) / 2;
  const out = joined ? [...worded(before, `${t('bpast.before')} ; ${said}`), ...gaps] : [...worded(before, t('bpast.before')), ...worded(gaps, said)];
  return lostSince === null ? out : [...out, { from: lostSince, to: end, words: t('bpast.nothing'), bands: ['kafka', 'copy', 'disk'] }];
}

/** What the gestures (with their author) and the operations and jobs (declared or under way) of the broker add to its line, when shown. */
export interface Acts {
  gestures: boolean;
  operations: boolean;
  /** The title of a gesture, an operation or a job. */
  title: (i: ChronicleItem) => string;
  /** An hour of the day. */
  hour: (ms: number) => string;
}

/** The words of a gesture or an operation: what, by whom, when. */
export function actWords(i: ChronicleItem, { title, hour }: Pick<Acts, 'title' | 'hour'>, { t }: Words): string {
  const by = i.actor || i.author;
  const what = by ? `${title(i)} ${t('bpast.mark.by', { who: by })}` : title(i);
  if (i.source === 'gesture') return `${what}, ${hour(i.ts)}`;
  const from = i.ts_lo || i.ts;
  if (i.ongoing) return `${what}, ${t('bpast.mark.since', { time: hour(from) })}`;
  return from < i.ts ? `${what}, ${t('bpast.mark.fromTo', { from: hour(from), to: hour(i.ts) })}` : `${what}, ${hour(i.ts)}`;
}

/** The notes of the broker, when they are shown, the alerts that named it (`alertName` says which), and its own gestures and operations. */
export function marksOfChronicle(chronicle: ChronicleAnswer | null, notes: boolean, alertName: (i: ChronicleItem) => string, words: Words, acts?: Acts): FriezeMark[] {
  const { t } = words;
  // What belongs to a neighbour stands on its own line.
  const own = (i: ChronicleItem) => !i.relation || i.relation === 'self';
  const act = (i: ChronicleItem) => !!acts && own(i) && ((acts.gestures && i.source === 'gesture') || (acts.operations && (i.source === 'operation' || i.source === 'job')));
  return (chronicle?.items ?? [])
    .filter((i) => i.source === 'episode' || (notes && i.source === 'annotation') || act(i))
    .map((i): FriezeMark => ({
      at: i.ts_lo || i.ts,
      to: i.ts_lo && i.ts_lo < i.ts ? i.ts : undefined,
      ...(i.source === 'episode' ? { words: alertName(i), tone: 'warn' } : act(i) ? { words: actWords(i, acts!, words), kind: i.source === 'gesture' ? 'gesture' : 'operation', fold: (n: number) => t(i.source === 'gesture' ? 'bpast.mark.gestures' : 'bpast.mark.operations', { n }) } : { words: t(i.type === 'change' ? 'bpast.mark.declared' : 'bpast.mark.note') }),
    }));
}
