// What only the Activity tab of a rack draws: its part of the cluster beside that of the other racks, and what it copies to and from
// them. Pure: the words are given, no Svelte, no DOM, no clock.
import type { FriezeBand, FriezeCell, FriezeLane } from '../../components/group/draw/frieze.types.ts';
import type { Rates, Through } from '../../lib/api/through.ts';
import { bytes, pct } from '../../lib/format.ts';
import { DASH } from '../../lib/groupSay.ts';
import { rackTint, type Tint } from '../../lib/groupDraw.ts';
import type { t, tn } from '../../lib/i18n';

export interface RackWords { t: typeof t; tn: typeof tn }
/** The racks from the floor up, this one first; `expected` and `usual` are parts of 1. */
export interface ShareLine { racks: { name: string; cells: Rates; tint: Tint }[]; expected?: number; usual?: Rates }

/** From four racks on, this one and the two largest others keep their name. */
const FOLD_FROM = 4;

const latest = (l: Rates = [], at: number | null = null) => (at !== null ? (l[at] ?? null) : ([...l.slice(-3)].reverse().find((v) => v !== null) ?? null));
const part = (v: number | null) => (v === null ? DASH : v > 0 && v < 0.005 ? '< 1 %' : pct(v * 100));
const added = (lists: Rates[]): Rates =>
  (lists[0] ?? []).map((_, i) => {
    const v = lists.map((l) => l[i]).filter((x): x is number => x !== null);
    return v.length ? v.reduce((a, b) => a + b, 0) : null;
  });

/** This rack, the largest of the others that keep their name, and those folded into one. */
function ordered(a: Through, name: string) {
  const rows = a.racks?.rows ?? [];
  const names = rows.map((r) => r.name);
  const own = rows.find((r) => r.name === name);
  const others = rows.filter((r) => r !== own);
  if (rows.length < FOLD_FROM) return { names, own, named: others, rest: [] as typeof others };
  const bySize = [...others].sort((p, q) => (latest(q.share) ?? 0) - (latest(p.share) ?? 0));
  return { names, own, named: others.filter((r) => bySize.indexOf(r) < 2), rest: bySize.slice(2) };
}

/** Its part of what is written, over time; a rack alone or a broker without one has a line that says so instead. */
export function shareBand(a: Through, name: string, at: number | null, units: number, { t, tn }: RackWords, withIsr = false): { band: FriezeBand; share?: ShareLine; quiet?: string } {
  const head = { id: 'share', icon: 'rack' as const, name: t('through.share'), sub: t('through.share.sub') };
  const racks = a.racks;
  const { names, own, named, rest } = ordered(a, name);
  if (racks?.state !== 'ok' || !own) {
    const quiet = racks?.state === 'alone' || racks?.state === 'undeclared' ? t(`through.share.${racks.state}`) : t('through.unknown');
    return { band: { ...head, sub: undefined, min: 34, most: 34, rows: [] }, quiet };
  }
  const list = [own, ...named].map((r) => ({ name: r.name, cells: r.share, tint: rackTint(r.name, names) }));
  if (rest.length) list.push({ name: tn('through.share.more', rest.length), cells: added(rest.map((r) => r.share)), tint: 'rackn' });
  const mine = latest(own.share, at);
  const far = mine !== null && racks.expected !== undefined && mine >= 2 * racks.expected;
  const rows: FriezeBand['rows'] = list.map((r, i) => ({ name: r.name, values: [part(latest(r.cells, at))], level: !i && far ? 'warn' : undefined }));
  if (own.usual) rows.push({ name: t('through.share.usual'), values: [part(latest(own.usual, at))] });
  return {
    band: { ...head, min: units > 5 ? 110 : withIsr ? 140 : 180, most: withIsr ? 170 : 210, pickable: true, rows },
    share: { racks: list, expected: racks.expected, usual: own.usual },
  };
}

/** The two ways of the copies: their curves on one scale, and what each other rack takes of them now. */
export function crossingBand(a: Through, name: string, at: number | null, { t }: RackWords): { band: FriezeBand; curves: Record<string, { cells: Rates; most: number }> } | undefined {
  const x = a.crossing;
  if (a.racks?.state !== 'ok' || !x) return undefined;
  const { names, named, rest } = ordered(a, name);
  const by = x.by;
  const sent = x.sent ?? [], received = x.received ?? [];
  const said = (v: number | null | undefined, column: boolean, short?: boolean): FriezeCell =>
    !column ? { words: DASH, muted: true } : v === null || v === undefined ? { words: t('through.unknown'), muted: true } : { words: short ? t('through.atLeast', { v: bytes(v) }) : bytes(v) };
  const sum = (list: (number | undefined)[]) => (list.length && list.every((v) => v !== undefined) ? list.reduce<number>((s, v) => s + v!, 0) : null);
  const cells = (way: 'sent' | 'received', total: Rates): FriezeCell[] => {
    // With each rack is only known now: under the pointer, and at a past date, the total.
    // What is received is what is copied here: short as that sum is.
    const short = way === 'sent' ? x.sent_partial : a.flow.copied_partial;
    if (!by) return [said(latest(total, at), true, short)];
    const of = (rack: string) => by.find((p) => p.rack === rack)?.[way];
    const out = named.map((r) => said(of(r.name), at === null, short));
    if (rest.length) out.push(said(sum(rest.map((r) => of(r.name))), at === null, short));
    return out;
  };
  const cols = by
    ? [...named.map((r) => ({ words: r.name, paint: rackTint(r.name, names) })), ...(rest.length ? [{ words: t('through.crossing.others'), paint: 'rackn' as const }] : [])]
    : [{ words: t('through.crossing.total') }];
  const most = Math.max(1, ...[...sent, ...received].map((v) => v ?? 0));
  const lane = (way: 'sent' | 'received', total: Rates): FriezeLane => ({ id: `crossing:${way}`, name: t(`through.crossing.${way}`), values: [], cells: cells(way, total), min: 21, most: 26 });
  return {
    band: { id: 'crossing', icon: 'net-out', name: t('through.crossing'), section: { note: t('through.crossing.note'), cols }, lanes: [lane('sent', sent), lane('received', received)], rows: [] },
    curves: { 'crossing:sent': { cells: sent, most }, 'crossing:received': { cells: received, most } },
  };
}
