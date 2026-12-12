// Reads a plan of positions typed in a file (the CSV that the tools of Kafka write and read: `topic,partition,offset`, one line for each
// partition, with or without a header line) and filters it before anything is asked of the server. A line that cannot be used is never
// corrected in silence: it is kept apart with its number and the reason, and the screen says it. What the server still checks stays its job
// (the position that lies outside the log, the move back).

/** The most lines that one request of positions takes (the server's limit, `maxTypedPositions`). */
export const MAX_IMPORT_LINES = 10_000;

export interface PlanLine {
  /** The number of the line in the file, from 1. */
  line: number;
  topic: string;
  partition: number;
  offset: number;
}

/** Why a line is set aside: no three fields, a partition or an offset that is not a whole number, a negative offset, a topic or a partition the group does not have, a partition already given, beyond the limit. */
export type Ignored = 'unreadable' | 'negative' | 'unknown_topic' | 'unknown_partition' | 'duplicate' | 'too_many';

export interface IgnoredLine {
  line: number;
  /** The line as the file has it, cut when it is long. */
  text: string;
  why: Ignored;
  /** For `unknown_partition`, how many partitions the topic has. */
  partitions?: number;
  /** For `duplicate`, the line that gave the partition first. */
  first?: number;
}

export interface PlanRead {
  /** The lines kept, in the order of the file. */
  kept: PlanLine[];
  ignored: IgnoredLine[];
  /** The first line was a header (`topic,partition,offset`), and was not counted. */
  header: boolean;
  /** The lines of the file, blank ones apart. */
  lines: number;
}

const WHOLE = /^-?\d+$/;

/** The topics a file names, in order of appearance: what to read the partitions of before the file is filtered. */
export function topicsOf(text: string): string[] {
  const seen = new Set<string>();
  for (const raw of text.split(/\r?\n/)) {
    const f = raw.split(',');
    if (f.length === 3 && f[0].trim()) seen.add(f[0].trim());
  }
  return [...seen];
}

/**
 * Reads the text of a file. `known` is, for each topic of the group, the partitions it has: a topic that is not in it, or a partition it does
 * not have, is set aside. A first line `topic,partition,offset` is a header. A file of more than MAX_IMPORT_LINES lines keeps the first ones.
 */
export function readPlanCsv(text: string, known: Map<string, Set<number>>): PlanRead {
  const out: PlanRead = { kept: [], ignored: [], header: false, lines: 0 };
  const first = new Map<string, number>();
  const rows = text.replace(/^﻿/, '').split(/\r?\n/);
  for (let i = 0; i < rows.length; i++) {
    const raw = rows[i];
    if (!raw.trim()) continue;
    out.lines++;
    const f = raw.split(',').map((x) => x.trim());
    if (out.lines === 1 && f.length === 3 && f[0].toLowerCase() === 'topic' && !WHOLE.test(f[1])) {
      out.header = true;
      out.lines--;
      continue;
    }
    const set = (why: Ignored, more: Partial<IgnoredLine> = {}) => out.ignored.push({ line: i + 1, text: raw.length > 80 ? raw.slice(0, 80) + '…' : raw, why, ...more });
    if (f.length !== 3 || !f[0] || !WHOLE.test(f[1]) || !WHOLE.test(f[2]) || !Number.isSafeInteger(Number(f[2])) || Number(f[1]) < 0) {
      set('unreadable');
      continue;
    }
    const [topic, partition, offset] = [f[0], Number(f[1]), Number(f[2])];
    if (offset < 0) {
      set('negative');
      continue;
    }
    const ids = known.get(topic);
    if (!ids) {
      set('unknown_topic');
      continue;
    }
    if (!ids.has(partition)) {
      set('unknown_partition', { partitions: ids.size });
      continue;
    }
    const key = `${topic}/${partition}`;
    if (first.has(key)) {
      set('duplicate', { first: first.get(key) });
      continue;
    }
    if (out.kept.length >= MAX_IMPORT_LINES) {
      set('too_many');
      continue;
    }
    first.set(key, i + 1);
    out.kept.push({ line: i + 1, topic, partition, offset });
  }
  return out;
}

/** How many partitions of the topics of the file have no line in it: they stay where they are. */
export function withoutLine(read: PlanRead, known: Map<string, Set<number>>, topics: string[]): { topic: string; partitions: number[] }[] {
  const given = new Set(read.kept.map((l) => `${l.topic}/${l.partition}`));
  return topics
    .map((topic) => ({ topic, partitions: [...(known.get(topic) ?? [])].filter((p) => !given.has(`${topic}/${p}`)).sort((a, b) => a - b) }))
    .filter((x) => x.partitions.length);
}
