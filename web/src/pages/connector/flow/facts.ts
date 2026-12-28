// What the Flow tab of one connector draws, from its sheet: the order, the sums, what is folded, and what a light reading must not erase.
// Pure: no Svelte, no DOM, no clock.
import type { Connector, ConnectorFlow, ConnectorReader } from '../../../lib/api/ecosystem';
import { ageTone } from '../../../lib/connectSay.ts';

export interface TopicFacts {
  flow: ConnectorFlow;
  /** Its own consumer group on the topic; absent for a source, and when the readers are not had. */
  own?: ConnectorReader;
  others: ConnectorReader[];
}

export const isLate = (r: ConnectorReader | undefined) => r?.health === 'warn' || r?.health === 'bad';

const delayOf = (r: ConnectorReader | undefined) => (isLate(r) ? (r!.delay ?? 0) : -1);
const rank = (r: ConnectorReader) => (r.health === 'bad' ? 2 : r.health === 'warn' ? 1 : 0);
const worstFirst = (a: ConnectorReader, b: ConnectorReader) => rank(b) - rank(a) || (b.delay ?? 0) - (a.delay ?? 0) || a.group.localeCompare(b.group);

/** The topics, those it is late on first (the latest first), then the busiest. */
export function topicsOf(c: Connector): TopicFacts[] {
  return (c.flows ?? [])
    .map((flow) => ({ flow, own: flow.readers?.find((r) => r.own), others: (flow.readers ?? []).filter((r) => !r.own).sort(worstFirst) }))
    .sort((a, b) => delayOf(b.own) - delayOf(a.own) || (b.flow.rate ?? -1) - (a.flow.rate ?? -1) || a.flow.topic.localeCompare(b.flow.topic));
}

/** null when no value is known: never 0. */
export function sumKnown(values: (number | undefined)[]): number | null {
  const known = values.filter((v): v is number => v !== undefined);
  return known.length ? known.reduce((n, v) => n + v, 0) : null;
}

/** Nothing goes through: something waits and nothing is read of it. Never said of a reader judged well. */
export const blocked = (r: { read: number | null; unread: number | null; health?: string }) => r.read === 0 && !!r.unread && r.health !== 'ok';

/** Some consumer groups of the topic are not in its list. */
export const unsent = (f: ConnectorFlow) => !!f.readers_partial || (f.readers_total ?? 0) > (f.readers?.length ?? 0);

/** Every other reader of every topic is in the lists, with a state: only then may they be said up to date. */
export const allJudged = (c: Connector) =>
  !c.readers_cut && (c.flows ?? []).every((f) => !unsent(f) && (f.readers !== undefined || f.readers_total === 0) && (f.readers ?? []).every((r) => r.own || !!r.health));

/** The sum of what is known, `partial` when a figure is missing: it is then « at least », and a 0 says nothing. */
export function amount(values: (number | null | undefined)[]): { v: number | null; partial: boolean } {
  const v = sumKnown(values.map((x) => x ?? undefined));
  return { v, partial: v !== null && values.some((x) => x === null || x === undefined) };
}

/** The first `max`, and how many stay folded, of which late. `total` counts those the server did not send. */
export function fold<T>(items: T[], max: number, late: (item: T) => boolean, total = items.length) {
  const shown = items.slice(0, max);
  return { shown, hidden: Math.max(total, items.length) - shown.length, late: items.slice(max).filter(late).length };
}

/** The other consumer groups of all its topics, each once with its worst reading, the worst first. */
export function otherReaders(c: Connector): ConnectorReader[] {
  const seen = new Map<string, ConnectorReader>();
  for (const r of topicsOf(c).flatMap((t) => t.others).sort(worstFirst)) if (!seen.has(r.group)) seen.set(r.group, r);
  return [...seen.values()];
}

/** `next` is a light reading of the same connector (the one that follows a gesture): what only a full one brings is kept. */
export function keepReaders(prev: Connector | undefined, next: Connector): Connector {
  if (!prev || prev.connect !== next.connect || prev.name !== next.name) return next;
  const before = new Map((prev.flows ?? []).map((f) => [f.topic, f]));
  const keys = ['no_reader', 'readers', 'readers_total', 'kept', 'partitions', 'mean_size', 'retention_ms', 'compacted'] as const;
  const kept = <T extends object>(from: T | undefined, to: T, names: readonly (keyof T)[]): T => {
    const out = { ...to };
    for (const k of names) if (out[k] === undefined && from?.[k] !== undefined) out[k] = from[k];
    return out;
  };
  return {
    ...kept(prev, next, ['first_loss', 'others', 'producers', 'readers_cut']),
    ...(next.flows ? { flows: next.flows.map((f) => kept(before.get(f.topic), f, keys)) } : {}),
  };
}

export interface Lane {
  /** `read`: nothing waits that counts; `waiting`: late, or nothing is read of what waits; `unknown`: where it stands is not had. */
  state: 'read' | 'waiting' | 'unknown';
  /** The share of what the topic keeps that waits, from its age; null without a limit of age or without the age. */
  part: number | null;
}

/** Where a reader stands in its topic; `retention` in ms, -1 without a limit of age. */
export function laneOf(r: { unread: number | null; oldest: number | null; read: number | null; health?: string }, retention: number | undefined): Lane {
  if (r.unread === null && r.oldest === null) return { state: 'unknown', part: null };
  const late = r.health === 'warn' || r.health === 'bad' || ['warn', 'bad'].includes(ageTone(r.oldest) ?? '');
  if (r.unread === 0 || !(late || blocked(r))) return { state: 'read', part: null };
  return { state: 'waiting', part: retention && retention > 0 && r.oldest !== null ? Math.min(1, r.oldest / retention) : null };
}
