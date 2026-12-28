// What the gestures on a group share on the page: the way a group commits and the zone of messages it may read again.
import type { OffsetChange, Position } from './api';

/** How the application commits its positions: Kafka does not say, so the choice is the user's, and "unknown" is where it starts. */
export type CommitMode = 'auto' | 'manual' | 'unknown';

/** The default of `max.poll.records`: the most messages a read call hands to the application. */
export const DEFAULT_MAX_POLL = 500;

/** A count typed as text: a whole number above 0, 0 when it is anything else. */
export function wholeCount(text: string): number {
  const x = text.trim();
  return /^\d+$/.test(x) && Number(x) > 0 && Number.isSafeInteger(Number(x)) ? Number(x) : 0;
}

/**
 * The messages from the position of the group that a restart reads again, and among which the faulty one is: with auto-commit the
 * position is committed on a timer, so the application starts again from it and reads a batch (`max.poll.records`). With a manual
 * commit the position says what was processed, and there is no zone. Not knowing is treated like auto-commit: the cautious reading.
 */
export function suspectZone(mode: CommitMode, maxPoll: number): number {
  return mode === 'manual' || maxPoll <= 0 ? 0 : maxPoll;
}

/** The jump `skip=<topic>/<partition>[,…]` asks for: of the first topic that has one, the partitions with a position, in order. */
export function readSkip(value: string, positions: Position[]): { topic: string; partitions: number[] } | null {
  const held = new Set(positions.filter((p) => p.commit !== undefined && p.commit !== null).map((p) => `${p.topic}/${p.partition}`));
  const known = value.split(',').filter((k) => held.has(k));
  if (!known.length) return null;
  const topicOf = (k: string) => k.slice(0, k.lastIndexOf('/'));
  const topic = topicOf(known[0]);
  const partitions = [...new Set(known.filter((k) => topicOf(k) === topic).map((k) => Number(k.slice(topic.length + 1))))];
  return { topic, partitions: partitions.sort((a, b) => a - b) };
}

/** The name of the file of positions that the command of the Streams tool reads for a gesture that is not on whole topics. */
export const resetFileName = (application: string) => `${application}-reset.csv`;

/**
 * The file `--from-file` of the tools of Kafka reads, for a plan: one line `topic,partition,offset` for every partition of the topics, the
 * position of the plan for those it moves and the one the group holds for the others (the Streams tool wants a line for each partition of the
 * topics it is given, and a partial gesture must leave the rest where it is). `current` lists the partitions of the group, with or without a
 * position. Null when no file does the gesture: a plan that erases a position, a partition that has neither a move nor a position (the tool
 * would stop on it), or no partition at all.
 *
 * It is the same rule as `offsets.ResetFile` of the server, which the assistant and the bench use; `internal/offsets/testdata/reset_file.json`
 * holds the cases of both (web/e2e/reset-file.spec.ts plays them on this one).
 */
export function resetFileText(inputs: string[], moves: OffsetChange[], current: Position[]): string | null {
  const topics = [...new Set(inputs)];
  const at = new Map<string, number | null>();
  for (const p of current) if (topics.includes(p.topic)) at.set(`${p.topic}/${p.partition}`, p.commit ?? null);
  for (const m of moves) {
    if (!topics.includes(m.topic)) continue;
    if (m.new < 0) return null;
    at.set(`${m.topic}/${m.partition}`, m.new);
  }
  if (!at.size || [...at.values()].some((v) => v === null)) return null;
  const lines: { topic: string; partition: number; offset: number }[] = [];
  for (const [k, offset] of at) {
    const i = k.lastIndexOf('/');
    lines.push({ topic: k.slice(0, i), partition: Number(k.slice(i + 1)), offset: offset as number });
  }
  lines.sort((a, b) => topics.indexOf(a.topic) - topics.indexOf(b.topic) || a.partition - b.partition);
  return lines.map((l) => `${l.topic},${l.partition},${l.offset}`).join('\n') + '\n';
}

/**
 * The command of the official tool of Kafka Streams that does what the gesture does, for the application to be reset the way Kafka
 * means it: it moves the positions and removes the internal topics, and the application then clears its local state (`cleanUp()`).
 * It carries `--dry-run`: it writes nothing until that flag is taken out, and Koncierge never runs it. `inputs` are the topics the
 * application reads of its own, never its internal topics (the tool finds those and deletes them). `to` is the target of the request
 * (`earliest`, `latest`, an offset, `date:<ms>`, `shift:±n`); `file`, when the gesture is not on whole topics (a partition, positions),
 * is the CSV of the positions (see resetFileText) that the tool reads in place of a target. Null when the gesture is none that the tool does.
 */
export function streamsResetCommand(application: string, inputs: string[], to: string, brokers: string, file?: string): string | null {
  let how: string;
  if (file) how = `--from-file ${file}`;
  else if (to === 'earliest') how = '--to-earliest';
  else if (to === 'latest') how = '--to-latest';
  else if (/^\d+$/.test(to)) how = `--to-offset ${to}`;
  else if (to.startsWith('date:')) how = `--to-datetime ${new Date(Number(to.slice(5))).toISOString()}`;
  else if (/^shift:[+-]?\d+$/.test(to)) how = `--shift-by ${to.slice(6).replace(/^\+/, '')}`;
  else return null; // no option of the tool does it: no command rather than another gesture
  return [`kafka-streams-application-reset --application-id ${application}`, `--bootstrap-server ${brokers}`, `--input-topics ${inputs.join(',')}`, `${how} --dry-run`].join(' \\\n  ');
}

/** The most rows a plan shows: beyond it the plan is cut, and what is not shown cannot be exported. */
export const PLAN_ROWS = 1000;

/** The name of the file of a plan exported: the group and its plan. */
export const planFileName = (group: string) => `${group}-plan.csv`;

/**
 * The plan of a gesture as the CSV that `kafka-consumer-groups --from-file` reads (and that Koncierge imports): the file of resetFileText, a
 * line for every partition of the topics of the plan, the same one that the streams tool and the assistant give. Refused, with the reason, for a
 * plan cut to its first rows (`cut`: the rows not shown would be missing from the file), a plan that erases positions (`erases`), a partition
 * that has no position and that the plan does not move (`unknown`), and an empty plan (`empty`).
 */
export function planCsv(moves: OffsetChange[], total: number | undefined, current: Position[]): { text: string } | { refused: 'cut' | 'erases' | 'unknown' | 'empty' } {
  if (total !== undefined && total > moves.length) return { refused: 'cut' };
  if (moves.some((m) => m.new < 0)) return { refused: 'erases' };
  if (!moves.length) return { refused: 'empty' };
  const text = resetFileText([...new Set(moves.map((m) => m.topic))], moves, current);
  return text === null ? { refused: 'unknown' } : { text };
}
