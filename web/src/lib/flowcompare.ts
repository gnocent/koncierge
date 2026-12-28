// The comparison of the flow with an older date, in words: what is new, gone, started from zero, changed of rate. The server says it
// (`compare`, from the history of both sides); this only writes it. A couple that stopped is -100 %, not gone.
import type { FlowChange, FlowCompare, FlowLink } from './api';
import { rate, written } from './format';
import { t, tn } from './i18n';

type Kinds = { topics: number; groups: number; pairs: number };

function kindsOf(list: FlowChange[]): Kinds {
  const k: Kinds = { topics: 0, groups: 0, pairs: 0 };
  for (const c of list) {
    if (c.kind === 'topic' || c.kind === 'family') k.topics++;
    else if (c.kind === 'group' || c.kind === 'group_family') k.groups++;
    else k.pairs++;
  }
  return k;
}

/** « 1 topic et 1 lecture »: the kinds that count, in this order. */
function listWords(list: FlowChange[]): string {
  const k = kindsOf(list);
  const parts = [k.topics && tn('flow.compare.topic', k.topics), k.groups && tn('flow.compare.group', k.groups), k.pairs && tn('flow.compare.pair', k.pairs)].filter(Boolean) as string[];
  return parts.join(t('flow.compare.and'));
}

/** Every change of the answer, nodes and couples. */
export const changesOf = (c: FlowCompare): FlowChange[] => [...(c.nodes ?? []), ...(c.links ?? [])];

/** How many changes there are in all, the lists being cut or not. */
export const totalChanges = (c: FlowCompare): number => (c.new ?? 0) + (c.gone ?? 0) + (c.rate ?? 0) + (c.from_zero ?? 0);

/** The count of each kind of change, from the totals (which stay those of every change when the lists are cut): « dont 120 nouveaux, 3 disparus ». */
export function totalsWords(c: FlowCompare): string {
  const parts = [
    c.new && tn('flow.compare.total.new', c.new),
    c.gone && tn('flow.compare.total.gone', c.gone),
    c.from_zero && tn('flow.compare.total.fromZero', c.from_zero),
    c.rate && tn('flow.compare.total.rate', c.rate),
  ].filter(Boolean) as string[];
  return parts.length ? t('flow.compare.totals', { parts: parts.join(', ') }) : '';
}

/** The couples that stopped: read before, not any more. */
export const stopped = (list: FlowChange[]): FlowChange[] => list.filter((c) => c.kind === 'pair' && c.change === 'rate' && c.pct === -100);

/** What changed, as one sentence; the sentence of « nothing changed » when nothing did. */
export function changeWords(c: FlowCompare): string {
  const all = changesOf(c);
  const of = (change: FlowChange['change']) => all.filter((x) => x.change === change);
  const parts: string[] = [];
  if (of('new').length) parts.push(t('flow.compare.new', { what: listWords(of('new')) }));
  if (of('from_zero').length) parts.push(t('flow.compare.fromZero', { what: listWords(of('from_zero')) }));
  if (of('gone').length) parts.push(t('flow.compare.gone', { what: listWords(of('gone')) }));
  if (of('rate').length) {
    const s = stopped(all).length;
    parts.push(t('flow.compare.rate', { n: of('rate').length }) + (s ? t('flow.compare.stopped', { what: tn('flow.compare.pairStopped', s) }) : ''));
  }
  return parts.length ? parts.join(' ; ') : t('flow.compare.nothing');
}

/** A mark on the drawing: what changed of a node or of a couple, in a few words. */
export interface Mark {
  kind: 'new' | 'zero' | 'up' | 'down' | 'many';
  text: string;
}

const signed = (pct: number): string => {
  const n = written(Math.round(Math.abs(pct)));
  return pct < 0 ? `−${n} %` : `+${n} %`;
};

/** The mark of a change; none for a thing that is gone (it has no place on the drawing: it is listed under it). */
export function markOf(c: FlowChange): Mark | null {
  switch (c.change) {
    case 'new':
      return { kind: 'new', text: t('flow.compare.mark.new') };
    case 'from_zero':
      return { kind: 'zero', text: t('flow.compare.mark.zero') };
    case 'rate':
      return c.pct === undefined ? null : { kind: c.pct < 0 ? 'down' : 'up', text: signed(c.pct) };
  }
  return null;
}

/** The marks of the nodes, by node id (`t:orders`, `g:billing`, `f:orders`, `gf:billing`): members, partitions and brokers have none. */
export function nodeMarks(c: FlowCompare): Map<string, Mark> {
  const out = new Map<string, Mark>();
  for (const x of c.nodes ?? []) {
    const m = markOf(x);
    if (m) out.set(x.id, m);
  }
  return out;
}

/** The marks of the couples of group and topic, by `topic node id>group node id`: the ribbon that joins them carries it. */
export function pairMarks(c: FlowCompare): Map<string, Mark> {
  const out = new Map<string, Mark>();
  for (const x of c.links ?? []) {
    const m = markOf(x);
    if (m && x.source && x.target) out.set(`${x.source}>${x.target}`, m);
  }
  return out;
}

/**
 * The mark of a ribbon of reading, at every level: it is the couple topic > group that changed, and the ribbon may be that of the
 * couple itself (topic to group), of a broker, of a partition or of a member of the group, which carry it. The ribbon is taken back to
 * its couples (its topics, the group of its end); one marked couple gives its mark, several give their number.
 */
export function ribbonMark(l: Pick<FlowLink, 'kind' | 'source' | 'target' | 'topics'>, pairs: Map<string, Mark>): Mark | null {
  if (l.kind !== 'read' || !pairs.size) return null;
  const direct = pairs.get(`${l.source}>${l.target}`);
  if (direct) return direct;
  const group = l.target.startsWith('m:') ? `g:${l.target.slice(2, l.target.lastIndexOf('/'))}` : l.target;
  const topics = l.source.startsWith('t:') ? [l.source] : (l.topics ?? []);
  const found = topics.map((tk) => pairs.get(`${tk}>${group}`)).filter((m): m is Mark => !!m);
  if (found.length < 2) return found[0] ?? null;
  return { kind: 'many', text: tn('flow.compare.pair', found.length) };
}

/** What is gone since the older date: it has no place on the drawing, so it is told under it. */
export const goneOf = (c: FlowCompare): FlowChange[] => changesOf(c).filter((x) => x.change === 'gone');

const bare = (id: string): string => id.replace(/^(t|f|g|gf):/, '');

/** How a thing that is gone is named: a couple is written « group → topic » (the answer names it the other way round), a node by its name. */
export function goneName(c: FlowChange): string {
  return c.kind === 'pair' && c.source && c.target ? `${bare(c.target)} → ${bare(c.source)}` : c.name;
}

/** What it was and what it did: its nature (a topic and a group of the same name are told apart by it) and its rate at the older date. */
export const goneWords = (c: FlowChange): string => t(`flow.compare.gone.${c.kind}`, { rate: rate(c.before) });
