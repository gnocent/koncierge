// The objects of the teams, one by one: what each cell says and what the address asks for. Pure: the words are given. A figure that is not
// measured is a dash, a floor says « au moins », and a consumer group is « à jour » only when every lag of its team is read.
import type { TeamObject, Teams } from '../../lib/api/flow';
import { bytes } from '../../lib/format.ts';
import { count, DASH, per, span } from '../../lib/groupSay.ts';
import { NOBODY } from './address.ts';
import type { Cell } from './table';
import type { Words } from './top';

export type ObjectSort = 'todo' | 'name' | 'team' | 'rate';
export type ObjectType = 'topic' | 'group';

export function readQuery(q: URLSearchParams, names: string[]) {
  const asked = q.getAll('team').filter(Boolean);
  // One value that is not the name of a team is a list, as the server reads it.
  const teams = asked.length === 1 && !names.includes(asked[0]) ? asked[0].split(',').filter(Boolean) : asked;
  const types = (q.get('type') ?? '').split(',').filter((x): x is ObjectType => x === 'topic' || x === 'group');
  const s = q.get('sort');
  const sort: ObjectSort = s === 'name' || s === 'team' || s === 'rate' ? s : 'todo';
  const desc = q.has('desc') ? q.get('desc') !== 'false' : sort === 'rate';
  return { teams, types, sort, desc, text: q.get('q') ?? '', offset: Math.max(0, Number(q.get('offset')) || 0) };
}

/** The rule as a person reads it: `orders.*` for a plain start, the name for a whole name, else the expression. */
export function ruleWords(rule: string): string {
  const m = /^\^((?:[\w-]|\\\.)+)(\$?)$/.exec(rule);
  return m ? m[1].replaceAll('\\.', '.') + (m[2] ? '' : '*') : rule;
}

export function objectCells(o: TeamObject, data: Teams | null, words: Words) {
  const { t, tn } = words;
  const group = o.type === 'group';
  // What only the reading of the teams says of a consumer group.
  const partial = group && data?.groups?.find((g) => g.name === o.name)?.rate_partial;
  const owner = o.team ? data?.items?.find((x) => x.name === o.team) : data?.none;
  const rate = o.rate === undefined ? DASH : partial ? t('eq.table.atLeast', { v: per(o.rate) }) : per(o.rate);
  const links: Cell = o.links === undefined ? { text: DASH, tone: 'muted' }
    : group ? { text: tn('eq.tiles.topics', o.links, { n: count(o.links) }) }
    : o.links ? { text: tn('eq.top.groups', o.links, { n: count(o.links) }) }
    : { text: t('eq.d.nobodyTold'), tone: 'muted' };
  const state: Cell = !group ? { text: '' }
    : o.late ? { text: o.stopped || o.age_s === undefined ? t('eq.draw.stopped') : span(o.age_s), tone: 'bad' }
    : o.stopped ? { text: t('eq.draw.stopped'), tone: 'muted' }
    : owner && !owner.lag_unknown ? { text: t('eq.d.upToDate'), tone: 'ok' }
    : { text: DASH, tone: 'muted' };
  return {
    team: (o.team ? { text: o.team } : { text: t('eq.d.nobodyTold'), tone: 'warn' }) as Cell,
    rule: (o.rule ? { text: ruleWords(o.rule) } : { text: o.team ? DASH : t('eq.obj.noRule'), tone: 'muted' }) as Cell,
    size: (group ? { text: '' } : { text: o.bytes === undefined ? DASH : bytes(o.bytes) }) as Cell,
    rate: { text: rate } as Cell,
    links,
    state,
  };
}

export const teamParam = (name: string) => name || NOBODY;

/** The commits of a consumer group are counted by slice of 30 s (the catalogue of the board divides by the same). */
const COMMIT_SLICE_S = 30;
/** The commits of a slice of 30 s as a rate per second; a point not measured stays not measured. */
export const commitRate = (cells: (number | null)[]) => cells.map((v) => (v === null ? null : v / COMMIT_SLICE_S));

/** The keys of the curves of a page of objects, by kind: the end of each topic, the commits of each consumer group. */
export function curveKeys(items: TeamObject[]): { topic: string[]; group: string[] } {
  const of = (type: string) => items.filter((o) => o.type === type).map((o) => o.name).sort();
  return { topic: of('topic'), group: of('group') };
}
