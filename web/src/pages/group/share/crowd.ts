// The « now » of a share group too large for reservoirs: a column a partition, else a topic, else a family, and under them a line a
// machine, else a rack, that says how many of its members may read each column. Pure: no Svelte, no DOM, no clock; no sentence and no
// colour. Heights in px; a figure that is not measured is null.
import type { GroupDetail, GroupMember } from '../../../lib/api/groups';
import { partitionKey, type Chosen } from '../../../lib/groupChoice.ts';
import { common } from '../../../lib/groupCrowd.ts';
import type { GroupModel } from '../../../lib/groupModel.ts';
import { ageState, type AgeState, type Day } from './frame.ts';

/** The narrowest column of a partition or a topic, that of a family which has to be named, and the lowest line of a machine. */
const BAR_MIN = 5;
const FAMILY_MIN = 24;
const LINE_MIN = 14;
/** The gap between the topics of a drawing by partition. */
const GAP = 14;
const HIGH = 74;

export interface CrowdColumn {
  /** `<topic>/<partition>`, a topic or a family; empty for the folded column. */
  key: string;
  topic: string | null;
  partition: number | null;
  x: number;
  w: number;
  /** px filled; 0 when what waits is not known. */
  level: number;
  lag: number | null;
  age: number | null;
  state: AgeState;
  partitions: number;
  /** Partitions that are late. */
  late: number;
  /** Partitions whose lateness is not measured. */
  unknown: number;
  /** How many families a folded column stands for; 0 for a column of its own. */
  folded: number;
  chosen: boolean;
}

/** The name over the columns of one topic, by partition only. */
export interface CrowdHead { topic: string; name: string; x: number; w: number; late: number; unknown: number; partitions: number }

export interface CrowdLine {
  /** The machine, or the rack; empty for members with no rack. */
  key: string;
  rack: string | null;
  members: number;
  y: number;
  h: number;
  /** By column, the members of the line that may read one of its partitions. */
  cells: number[];
  chosen: boolean;
}

export interface ShareCrowd {
  by: 'partition' | 'topic' | 'family';
  lineBy: 'host' | 'rack';
  top: number;
  /** The foot of the columns, and their greatest height. */
  base: number;
  th: number;
  columns: CrowdColumn[];
  heads: CrowdHead[];
  lines: CrowdLine[];
}

interface Unit { topic: string; partition: number | null; lag: number | null; age: number | null; partitions: number }
type Group = Unit[];

const names = new Intl.Collator(undefined, { numeric: true }).compare;
const late = (u: Unit) => u.lag !== 0 && (u.age ?? 0) > 0 && ageState(u.age) !== 'ok';
/** Not known to be up to date nor late: something waits, or may, and it is not dated. */
export const unmeasured = (u: { lag: number | null; age: number | null }) => (u.lag === null ? (u.age ?? 0) === 0 || ageState(u.age) === 'ok' : u.lag !== 0 && u.age === null);
const unknownOf = (l: Group) => l.reduce((a, u) => a + (unmeasured(u) ? u.partitions : 0), 0);
const age = (l: Group) => l.reduce<number | null>((a, u) => (u.age === null ? a : Math.max(a ?? 0, u.age)), null);
/** A sum with a part not known is not known. */
const lag = (l: Group) => l.reduce<number | null>((a, u) => (a === null || u.lag === null ? null : a + u.lag), 0);
const worse = (a: Group, b: Group) => (age(b) ?? -1) - (age(a) ?? -1) || (lag(b) ?? -1) - (lag(a) ?? -1) || names(a[0].topic, b[0].topic);

function groupBy<T>(list: T[], key: (v: T) => string): Map<string, T[]> {
  const out = new Map<string, T[]>();
  for (const v of list) {
    const l = out.get(key(v));
    if (l) l.push(v);
    else out.set(key(v), [v]);
  }
  return out;
}

export function shareCrowd({ model, group, day, h, chosen }: {
  model: GroupModel;
  group: GroupDetail;
  day: Day;
  h: number;
  chosen: Chosen | null;
}): ShareCrowd {
  const { x0, x1 } = day;
  const width = x1 - x0;
  const top = day.wait + 36, base = top + 26 + HIGH, foot = h - 42;
  const units: Unit[] = model.rows.length
    ? model.rows.map((r) => ({ topic: r.topic, partition: r.partition, lag: r.lag, age: r.behind, partitions: 1 }))
    : (group.topics ?? []).map((t) => ({ topic: t.topic, partition: null, lag: t.lag_unreadable ? null : t.lag, age: t.behind === undefined ? null : t.behind / 1000, partitions: t.partitions }));

  // ── the columns
  const topics = [...groupBy(units, (u) => u.topic).values()].sort(worse);
  const each = (width - GAP * (topics.length - 1)) / units.length;
  const by: ShareCrowd['by'] = model.rows.length && each >= BAR_MIN ? 'partition' : width / topics.length >= BAR_MIN ? 'topic' : 'family';
  const families = new Map((group.topics ?? []).map((t) => [t.topic, t.family]));
  const familyOf = (topic: string) => families.get(topic) || topic;
  const sets: { key: string; units: Group; x: number; w: number; folded: number }[] = [];
  const heads: CrowdHead[] = [];
  if (by === 'partition') {
    const stem = common(topics.map((l) => l[0].topic));
    let x = x0;
    for (const l of topics) {
      const w = each * l.length, topic = l[0].topic;
      heads.push({ topic, name: topic.slice(stem.length), x, w, late: l.filter(late).length, unknown: unknownOf(l), partitions: l.length });
      [...l].sort((a, b) => worse([a], [b]) || a.partition! - b.partition!).forEach((u, i) => sets.push({ key: partitionKey(topic, u.partition!), units: [u], x: x + each * i, w: each, folded: 0 }));
      x += w + GAP;
    }
  } else {
    let list: { key: string; units: Group; folded: number }[] = by === 'topic'
      ? topics.map((l) => ({ key: l[0].topic, units: l, folded: 0 }))
      : [...groupBy(units, (u) => familyOf(u.topic))].sort((a, b) => worse(a[1], b[1])).map(([key, l]) => ({ key, units: l, folded: 0 }));
    const room = Math.max(1, Math.floor(width / (by === 'family' ? FAMILY_MIN : BAR_MIN)));
    if (list.length > room) {
      const rest = list.slice(room - 1);
      list = [...list.slice(0, room - 1), { key: '', units: rest.flatMap((s) => s.units), folded: rest.length }];
    }
    const w = width / list.length;
    list.forEach((s, i) => sets.push({ ...s, x: x0 + w * i, w }));
  }

  const chosenTopic = chosen?.kind === 'topic' ? chosen.key : chosen?.kind === 'partition' ? units.find((u) => partitionKey(u.topic, u.partition ?? -1) === chosen.key)?.topic : undefined;
  const picked = (key: string) =>
    by === 'partition' ? (chosen?.kind === 'partition' ? chosen.key === key : chosenTopic === key.slice(0, key.lastIndexOf('/')))
      : !!chosenTopic && key === (by === 'topic' ? chosenTopic : familyOf(chosenTopic));
  // The folded column holds many: it is not the measure of the others.
  const most = Math.max(1, ...sets.filter((s) => !s.folded).map((s) => lag(s.units) ?? 0));
  const columns: CrowdColumn[] = sets.map((s) => {
    const waits = lag(s.units), oldest = age(s.units), unknown = unknownOf(s.units), one = by === 'partition' ? s.units[0] : null;
    return {
      key: s.key,
      topic: by === 'family' ? null : s.units[0].topic,
      partition: one?.partition ?? null,
      x: s.x,
      w: s.w,
      level: waits === null ? 0 : Math.max(2, Math.min(1, waits / most) * HIGH),
      lag: waits,
      age: oldest,
      // An age of the others says nothing of the partitions not dated: never green over them.
      state: waits === 0 ? 'ok' : unknown && ageState(oldest) === 'ok' ? 'unknown' : ageState(oldest),
      partitions: s.units.reduce((a, u) => a + u.partitions, 0),
      late: s.units.filter(late).length,
      unknown,
      folded: s.folded,
      chosen: !s.folded && picked(s.key),
    };
  });

  // ── the lines: who may read what, from the assignment of the members alone
  const at = new Map<string, number>();
  sets.forEach((s, i) => s.units.forEach((u) => at.set(u.partition === null ? u.topic : partitionKey(u.topic, u.partition), i)));
  const read = (m: GroupMember) => {
    const out = new Set<number>();
    for (const [topic, partitions] of Object.entries(m.assigned ?? {}))
      for (const key of model.rows.length ? partitions.map((p) => partitionKey(topic, p)) : partitions.length ? [topic] : []) {
        const i = at.get(key);
        if (i !== undefined) out.add(i);
      }
    return out;
  };
  let members = (group.group.members ?? []).map((m) => ({ m, read: read(m) }));
  // Of a filtered part, only the members that read one of the partitions shown.
  if (units.length < group.positions_total) members = members.filter((v) => v.read.size);
  const hosts = groupBy(members, (v) => v.m.client_host);
  const lineBy: ShareCrowd['lineBy'] = (foot - base - 8) / hosts.size >= LINE_MIN ? 'host' : 'rack';
  const groups = [...(lineBy === 'host' ? hosts : groupBy(members, (v) => v.m.rack ?? ''))].sort((a, b) => names(a[0], b[0]));
  const high = groups.length ? (foot - base - 8) / groups.length : 0;
  const lines: CrowdLine[] = groups.map(([key, l], j) => {
    const cells = columns.map(() => 0);
    for (const v of l) for (const i of v.read) cells[i]++;
    const host = lineBy === 'host';
    return { key, rack: host ? (l[0].m.rack ?? null) : key || null, members: l.length, y: base + 6 + high * j, h: high, cells, chosen: host && chosen?.kind === 'host' && chosen.key === key };
  });

  return { by, lineBy, top, base, th: HIGH, columns, heads, lines };
}
