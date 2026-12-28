// The partitions of the topic chosen, as lines of the view in time: the most loaded on the measure, the others counted. Pure.
import type { ReplicaAxis, ReplicaRow, ReplicaTopic } from '../../../lib/api/home';
import type { TimeLine, TimeWords } from './time';

export const PARTS = 48;

const measure = (r: ReplicaRow, axis: ReplicaAxis): number | undefined =>
  axis === 'size' ? r.size : axis === 'growth' ? r.growth : r.role === 'leader' ? r.rate : undefined;

export function topParts(topic: ReplicaTopic, axis: ReplicaAxis): { rows: ReplicaRow[]; more: number } {
  const of = (r: ReplicaRow) => Math.abs(measure(r, axis) ?? -1);
  const rows = [...topic.replicas].sort((a, b) => of(b) - of(a) || a.id - b.id);
  return { rows: rows.slice(0, PARTS), more: Math.max(0, rows.length - PARTS) };
}

export type PartWords = Pick<TimeWords, 'say' | 'size' | 't'> & { more: (n: number) => string };

/** `cells` are those read of each partition; one not read is a gap, never a zero. */
export function partLines(topic: ReplicaTopic, axis: ReplicaAxis, cells: ReadonlyMap<number, (number | null)[]>, words: PartWords): TimeLine[] {
  const { rows, more } = topParts(topic, axis);
  const lines = rows.map((r): TimeLine => {
    // A copy receives nothing by itself: what is produced is told of the leader.
    const none = axis === 'produced' && r.role !== 'leader';
    const read = cells.get(r.id) ?? [null];
    const first = axis === 'growth' ? read.find((v) => v !== null) : undefined;
    const own = none ? undefined : first === undefined || first === null ? read : read.map((v) => (v === null ? null : v - first));
    const now = none ? undefined : measure(r, axis);
    const known = own?.filter((v) => v !== null) ?? [];
    let right = '';
    if (r.role === 'out_of_isr') right = words.t('brep.time.lateOnly', { n: 1 });
    else if (axis === 'growth') right = now === undefined || !r.size ? '' : words.t('brep.time.of', { v: words.size(r.size) });
    else if (known.length) right = words.t('brep.time.atMost', { v: words.say(Math.max(...known)) });
    return {
      key: `partition/${topic.topic}/${r.id}`,
      name: `p${r.id}`,
      value: none ? '–' : now === undefined ? words.t('brep.draw.unmeasured') : words.say(now),
      tone: none || now === undefined ? 'm' : '',
      right,
      rightTone: r.role === 'out_of_isr' ? 'bad' : '',
      family: false,
      kind: 'partition',
      replicas: 1,
      leaders: r.role === 'leader' ? 1 : 0,
      cells: own,
    };
  });
  if (more) lines.push({ key: 'more', name: words.more(more), value: '', tone: 'm', right: '', rightTone: '', family: false, kind: 'others', replicas: more });
  return lines;
}

/** `topic/partition`, as the server names the partitions that receive the most; a topic name never holds a slash. */
export function splitKey(key: string): { topic: string; partition: number } | null {
  const m = /^(.+)\/(\d+)$/.exec(key);
  return m ? { topic: m[1], partition: Number(m[2]) } : null;
}

/** The partitions the broker leads that receive the most, whatever their topic, on one scale. `cells` are read by `produced:<key>`; one not read is a gap, never a zero, and `nows` are the `now` of the same reading (the figure of the line). */
export function heatLines(keys: string[], cells: ReadonlyMap<string, (number | null)[]>, nows: ReadonlyMap<string, number | null>, words: Pick<PartWords, 'say' | 't'>): TimeLine[] {
  return keys.flatMap((key): TimeLine[] => {
    const at = splitKey(key);
    if (!at) return [];
    // A partition whose curve is not read yet is a gap, not a partition that nothing is produced into.
    const own = cells.get(`produced:${key}`) ?? [null];
    const known = own.filter((v): v is number => v !== null);
    const now = nows.get(`produced:${key}`) ?? null;
    return [{
      key: `partition/${key}`,
      name: `p${at.partition}`,
      sub: at.topic,
      value: now === null ? words.t('brep.draw.unmeasured') : words.say(now),
      tone: now === null ? 'm' : '',
      right: known.length ? words.t('brep.time.atMost', { v: words.say(Math.max(...known)) }) : '',
      rightTone: '',
      family: false,
      kind: 'partition',
      replicas: 1,
      leaders: 1,
      cells: own,
    }];
  });
}

/** The room a view in time keeps for its heading and its hours (`TimeRows`), and the least height of a line. */
export const FRAME = 62;
export const LEAST = 24;

/** The lines the frame is asked to hold: every topic and family, and at most `PARTS_SHOWN` partitions until they are all opened. */
export const PARTS_SHOWN = 8;
export function askedRows(lines: TimeLine[], all: boolean): number {
  const parts = lines.filter((l) => l.kind === 'partition').length;
  return lines.length - (all ? 0 : Math.max(0, parts - PARTS_SHOWN));
}

/** As many lines as the height `h` holds at `LEAST` each, the hours staying in sight: the partitions that do not fit give place to one line that counts them (`key: 'more'`). */
export function fitParts(lines: TimeLine[], h: number, more: (n: number) => string): TimeLine[] {
  const room = Math.max(1, Math.floor((h - FRAME) / LEAST));
  if (lines.length <= room) return lines;
  const parts = (l: TimeLine) => l.kind === 'partition' || l.key === 'more';
  const keep = Math.max(1, room - lines.filter((l) => !parts(l)).length - 1);
  let seen = 0;
  let hidden = 0;
  let at = -1;
  const out: TimeLine[] = [];
  for (const l of lines) {
    if (!parts(l)) out.push(l);
    else if (l.key !== 'more' && seen < keep) (seen++, out.push(l));
    else {
      if (at < 0) at = out.length;
      hidden += l.replicas ?? 1;
    }
  }
  if (hidden) out.splice(at, 0, { key: 'more', name: more(hidden), value: '', tone: 'm', right: '', rightTone: '', family: false, kind: 'others', replicas: hidden });
  return out;
}
