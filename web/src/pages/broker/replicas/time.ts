// The view in time of the tab Replicas: the words of a line beside what it draws over the period. Pure.
import type { ReplicaAxis, ReplicaTimeRow, ReplicaTopic } from '../../../lib/api/home';

export interface TimeLine {
  /** `topic/<name>`, `family/<name>`, `others`. */
  key: string;
  name: string;
  /** What stands after the name, muted: the topic of a partition drawn among all the topics. */
  sub?: string;
  value: string;
  tone: string;
  right: string;
  rightTone: string;
  family: boolean;
  kind: ReplicaTimeRow['kind'] | 'partition';
  replicas: number;
  leaders?: number;
  /** The cells of the period; absent where nothing is produced. */
  cells?: (number | null)[];
  before?: (number | null)[];
  /** When the first copy out of the ISR left it (Unix ms). */
  outFrom?: number;
}

export interface TimeWords {
  /** A measure with its unit, signed for a growth. */
  say: (v: number) => string;
  size: (v: number) => string;
  time: (ms: number) => string;
  t: (key: 'brep.time.atMost' | 'brep.time.of' | 'brep.time.nothing' | 'brep.draw.unmeasured' | 'brep.time.lateOut' | 'brep.time.lateOnly', vars?: Record<string, string | number>) => string;
  others: (n: number) => string;
}

/** The replicas that a line stands for, as the screen holds them: what `others` adds up is what no other line names. */
function heldBy(row: ReplicaTimeRow, rows: ReplicaTimeRow[], topics: ReplicaTopic[]) {
  const named = new Set(rows.map((r) => r.key));
  const of = (x: ReplicaTopic) => (row.kind === 'family' ? x.family : x.topic);
  const byFamily = rows.some((r) => r.kind === 'family');
  return topics.filter((x) => (row.kind === 'others' ? !named.has(byFamily ? x.family : x.topic) : of(x) === row.key)).flatMap((x) => x.replicas);
}

export function timeLines(rows: ReplicaTimeRow[], topics: ReplicaTopic[], axis: ReplicaAxis, words: TimeWords): TimeLine[] {
  return rows.map((row) => {
    const held = heldBy(row, rows, topics);
    const late = held.filter((r) => r.role === 'out_of_isr').length;
    const sizes = held.flatMap((r) => (r.size === undefined ? [] : [r.size]));
    const none = axis === 'produced' && !row.values;
    let right = '';
    if (late) right = row.out_from === undefined ? words.t('brep.time.lateOnly', { n: late }) : words.t('brep.time.lateOut', { n: late, time: words.time(row.out_from) });
    else if (axis === 'growth') right = row.now === undefined || !sizes.some((v) => v > 0) ? '' : words.t('brep.time.of', { v: words.size(sizes.reduce((a, b) => a + b, 0)) });
    else if (!none && row.max !== undefined) right = axis === 'produced' && row.max < 0.05 ? words.t('brep.time.nothing') : words.t('brep.time.atMost', { v: words.say(row.max) });
    return {
      key: row.kind === 'others' ? 'others' : `${row.kind}/${row.key}`,
      name: row.kind === 'others' ? words.others(row.topics) : row.key,
      value: none ? '–' : row.now === undefined ? words.t('brep.draw.unmeasured') : words.say(row.now),
      tone: none || row.now === undefined ? 'm' : '',
      right,
      rightTone: late ? 'bad' : '',
      family: row.kind !== 'topic',
      kind: row.kind,
      replicas: row.replicas,
      leaders: row.leaders,
      cells: row.values,
      before: row.before,
      outFrom: row.out_from,
    };
  });
}
