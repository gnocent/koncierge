// What the filter field of a large consumer group proposes while one types, the most late first. Pure: no Svelte, no DOM, no clock.
// No sentence is written here. A figure that is not known is null, never 0.
import { memberName } from './groupFilter.ts';
import type { GroupModel } from './groupModel.ts';

export interface Suggestion {
  kind: 'family' | 'host' | 'member' | 'topic';
  /** What `q=` receives. */
  value: string;
  topics: number;
  partitions: number;
  members: number;
  /** The machine of a member. */
  host: string | null;
  late: number | null;
  /** Seconds; with `open`, at least that. */
  behind: number | null;
  open: boolean;
  produced: number | null;
}

const LINES = 6;
const FAMILIES = 2;
const HOLDERS = 2;
/** Without a text: where to zoom. */
const LATE_FAMILIES = 3;
const LATE_HOSTS = 2;

const byName = new Intl.Collator(undefined, { numeric: true }).compare;
/** The late first, the oldest at the head, then the most produced, then the name. */
const order = (a: Suggestion, b: Suggestion): number =>
  Number(!!b.late) - Number(!!a.late) || (a.late ? (b.behind ?? -1) - (a.behind ?? -1) : 0) || (b.produced ?? -1) - (a.produced ?? -1) || byName(a.value, b.value);

const plus = (a: number | null, b: number | null) => (a === null ? b : b === null ? a : a + b);

function families(model: GroupModel): Suggestion[] {
  const out = new Map<string, Suggestion>();
  const names = new Set(model.topics.map((t) => t.name));
  for (const t of model.topics) {
    // The exact name of a topic keeps this topic: a family of the same name cannot be kept.
    if (!t.family || names.has(t.family)) continue;
    let f = out.get(t.family);
    if (!f) out.set(t.family, (f = { kind: 'family', value: t.family, topics: 0, partitions: 0, members: 0, host: null, late: model.past ? null : 0, behind: null, open: false, produced: null }));
    f.topics++;
    f.partitions += t.partitions;
    f.produced = plus(f.produced, t.produced);
    if (model.past) continue;
    f.late! += t.late;
    if (t.behind !== null) f.behind = Math.max(f.behind ?? 0, t.behind);
    f.open ||= t.open;
  }
  return [...out.values()];
}

const topics = (model: GroupModel, low: string): Suggestion[] =>
  model.topics
    .filter((t) => t.name.toLowerCase().includes(low))
    .map((t) => ({ kind: 'topic', value: t.name, topics: 1, partitions: t.partitions, members: 0, host: null, late: model.past ? null : t.late, behind: model.past ? null : t.behind, open: !model.past && t.open, produced: t.produced }));

/** A machine without a partition would keep nothing. */
const hosts = (model: GroupModel): Suggestion[] =>
  model.machines
    .filter((m) => m.host && m.partitions)
    .map((m) => ({ kind: 'host', value: m.host, topics: 0, partitions: m.partitions, members: m.members.length, host: null, late: m.late, behind: m.behind, open: m.open, produced: m.produced }));

const members = (model: GroupModel, low: string): Suggestion[] =>
  model.members
    .filter((m) => m.partitions && [memberName(m.client, m.id), m.instance].some((v) => v?.toLowerCase().includes(low)))
    .map((m) => ({ kind: 'member', value: memberName(m.client, m.id), topics: 0, partitions: m.partitions, members: 1, host: m.host, late: m.late, behind: m.behind, open: m.open, produced: m.produced }));

/** The members that hold the families and the topics shown: one pass over the partitions. */
function counted(model: GroupModel, shown: Suggestion[]): Suggestion[] {
  const family = new Map(model.topics.map((t) => [t.name, t.family]));
  const held = new Map(shown.filter((s) => s.kind === 'family' || s.kind === 'topic').map((s) => [`${s.kind}:${s.value}`, new Set<string>()]));
  for (const r of model.rows) {
    if (r.member === null) continue;
    held.get(`topic:${r.topic}`)?.add(r.member);
    held.get(`family:${family.get(r.topic)}`)?.add(r.member);
  }
  return shown.map((s) => {
    const own = held.get(`${s.kind}:${s.value}`);
    return own ? { ...s, members: own.size } : s;
  });
}

/** `more`: the topics found and not shown. */
export function suggest(model: GroupModel, text: string): { found: Suggestion[]; more: number } {
  const low = text.trim().toLowerCase();
  if (!low) {
    const late = (list: Suggestion[], most: number) => list.filter((s) => s.late).sort(order).slice(0, most);
    return { found: counted(model, [...late(families(model), LATE_FAMILIES), ...late(hosts(model), LATE_HOSTS)]), more: 0 };
  }
  const first = families(model).filter((f) => f.value.toLowerCase().includes(low)).sort(order).slice(0, FAMILIES);
  const holders = [...hosts(model).filter((h) => h.value.toLowerCase().includes(low)), ...members(model, low)].sort(order).slice(0, HOLDERS);
  const all = topics(model, low).sort(order);
  const shown = all.slice(0, LINES - first.length - holders.length);
  return { found: counted(model, [...first, ...holders, ...shown]), more: all.length - shown.length };
}
