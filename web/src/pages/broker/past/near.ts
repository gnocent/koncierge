// The neighbours of the History of a broker, one line each: those of its machine, the others together (or one by one when unfolded),
// then the consumer groups that rebalanced. Pure: the words are given, no Svelte, no DOM, no clock.
import type { BrokerChange, BrokerChanges, NeighbourChange } from '../../../lib/api/health';
import { count, span } from '../../../lib/groupSay.ts';
import type { Words } from './pills.ts';

export interface NearBar { from: number; to?: number; kind: 'move' | 'stop' | 'lead' | 'config' | 'isr' | 'disk' | 'group'; words: string }
export interface NearLane { id: string; name: string; right: string; bars: NearBar[] }

/** Where the words of a bar stand: from `x` on, or up to it (`end`); `muted` out of the bar. */
export interface Spot { x: number; end: boolean; muted: boolean }

/** The words of each bar of a line, `wide` pixels with their margin (0: none), between `a` and `z`: in their bar, else at its right, else at
 *  its left; never over another bar nor over words already there. Null: no room, the bar goes without. */
export function wordSpots(bars: { x0: number; x1: number; wide: number }[], a: number, z: number): (Spot | null)[] {
  const said: [number, number][] = [];
  return bars.map((b, i) => {
    if (!b.wide) return null;
    const tries: [number, number, Spot][] = [
      [b.x1 + 7, b.x1 + b.wide, { x: b.x1 + 7, end: false, muted: true }],
      [b.x0 - b.wide, b.x0 - 7, { x: b.x0 - 7, end: true, muted: true }],
    ];
    if (b.x1 - b.x0 > b.wide) tries.unshift([b.x0 + 9, b.x0 + b.wide, { x: b.x0 + 9, end: false, muted: false }]);
    const found = tries.find(([l, r]) => l >= a && r <= z && !bars.some((o, j) => j !== i && o.x0 < r && o.x1 > l) && !said.some(([s, e]) => s < r && e > l));
    if (!found) return null;
    said.push([found[0], found[1]]);
    return found[2];
  });
}

export interface NearInput {
  id: number;
  brokers: { id: number; machine: string }[];
  changes: BrokerChanges;
  open: boolean;
  words: Words;
}

/** Lines of brokers that fit when unfolded, those of the machine included. */
const ROOM = 10;

/** Which way the replicas went between this broker and a neighbour, from the changes of this broker. */
function way(own: BrokerChange[], other: number): 'gives' | 'gets' | 'swaps' {
  const with_ = own.filter((c) => c.kind === 'moved' && c.peers?.some((p) => p.broker === other));
  const got = with_.some((c) => (c.received ?? 0) > 0);
  const gave = with_.some((c) => (c.given ?? 0) > 0);
  return got === gave ? 'swaps' : got ? 'gives' : 'gets';
}

function bar(c: NeighbourChange, other: number, i: NearInput): NearBar {
  const { t, tn } = i.words;
  const at = { from: c.from, to: c.to };
  const n = c.count;
  if (c.kind === 'moved') {
    const key = `bpast.near.${way(i.changes.changes, other)}` as const;
    return { ...at, kind: 'move', words: n === undefined ? t('bpast.near.moved') : tn(key, n, { n: count(n) }) };
  }
  if (c.kind === 'stop') {
    if (n !== undefined) return { ...at, kind: 'lead', words: tn('bpast.near.leads', n, { n: count(n), id: i.id }) };
    return { ...at, kind: 'stop', words: c.to === undefined ? t('bpast.change.lost') : t('bpast.change.stopped', { d: span((c.to - c.from) / 1000) }) };
  }
  if (c.kind === 'config') return { ...at, kind: 'config', words: t('bpast.near.config') };
  if (c.kind === 'joined') return { ...at, kind: 'stop', words: t('bpast.change.joined') };
  if (c.kind === 'isr') return { ...at, kind: 'isr', words: t('bpast.change.isrSome') };
  return { ...at, kind: 'disk', words: t(c.kind === 'dirs' ? 'bpast.change.dirs' : 'bpast.near.disk') };
}

export function nearLanes(i: NearInput): NearLane[] {
  const { t, tn } = i.words;
  const of = new Map((i.changes.neighbours ?? []).map((n) => [n.broker, n.changes]));
  const right = (n: number) => (n ? tn('bpast.near.count', n, { n: count(n) }) : t('bpast.near.none'));
  const one = (id: number): NearLane => {
    const bars = (of.get(id) ?? []).map((c) => bar(c, id, i));
    return { id: `near-${id}`, name: t('bpast.near.broker', { id }), right: right(bars.length), bars };
  };
  /** Several brokers on one line: the leaders they took told together, their own changes drawn without words. */
  const together = (ids: number[], id: string): NearLane => {
    const all = ids.flatMap((b) => (of.get(b) ?? []).map((c) => ({ b, c })));
    const lead = all.filter(({ c }) => c.kind === 'stop' && c.count !== undefined);
    const bars: NearBar[] = all.filter((x) => !lead.includes(x)).map(({ b, c }) => ({ ...bar(c, b, i), words: '' }));
    if (lead.length) {
      const takers = new Set(lead.map((x) => x.b)).size;
      const n = lead.reduce((a, x) => a + x.c.count!, 0);
      bars.push({ kind: 'lead', from: Math.min(...lead.map((x) => x.c.from)), to: Math.max(...lead.map((x) => x.c.to ?? x.c.from)), words: tn('bpast.near.lead', takers, { brokers: count(takers), n: count(n) }) });
    }
    return { id, name: tn('bpast.near.others', ids.length, { n: count(ids.length) }), right: right(all.length), bars };
  };

  const home = i.brokers.find((b) => b.id === i.id)?.machine;
  const mates = i.brokers.filter((b) => b.id !== i.id && !!home && b.machine === home).map((b) => b.id);
  const far = i.brokers.filter((b) => b.id !== i.id && !mates.includes(b.id)).map((b) => b.id);
  const lanes = mates.map(one);
  if (far.length && !i.open) lanes.push(together(far, 'near-others'));
  if (far.length && i.open) {
    const touched = far.filter((id) => of.has(id));
    const fit = Math.max(0, ROOM - mates.length);
    const shown = touched.slice(0, touched.length <= fit + 1 ? touched.length : fit);
    const rest = far.filter((id) => !shown.includes(id));
    lanes.push(...shown.map(one));
    if (rest.length) lanes.push(together(rest, 'near-others'));
  }
  const g = i.changes.groups;
  lanes.push({
    id: 'near-groups', name: t('bpast.near.groups'), right: right(g ? 1 : 0),
    bars: g ? [{ kind: 'group', from: g.from, to: g.to, words: tn('bpast.near.rebalanced', g.count, { n: count(g.count) }) }] : [],
  });
  return lanes;
}
