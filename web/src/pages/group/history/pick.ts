// What is chosen in the History tab, and what is shown when nothing is. The address holds a rebalance (`rb=`) and an object (`lu=`); the
// page keeps the rest. Pure: no Svelte, no DOM.
import type { StoredEvent } from '../../../lib/api/alerts.ts';
import { writeChoice, type Chosen } from '../../../lib/groupChoice.ts';
import type { GroupStory, Move } from '../../../lib/groupStory.ts';
import type { HistoryFacts } from './facts.ts';

export type HistoryPick =
  /** `facts.moment`: the start of the lag, its rise, or the departure of all. */
  | { kind: 'moment' }
  /** A rebalance, an arrival or a departure. */
  | { kind: 'move'; id: string }
  /** `facts.changes`: those that Kafka counts and does not date. */
  | { kind: 'changes' }
  /** A machine or a member. */
  | { kind: 'object'; choice: Chosen }
  /** An alert (`Rung.key`) or a gesture (`Done.mark.key`). */
  | { kind: 'fact'; key: string }
  /** `facts.caught`: a lag that was caught up. */
  | { kind: 'caught' }
  | { kind: 'commits' };

/** A move of the story, its event, and its name in the address. */
export interface Told { id: string; move: Move; event: StoredEvent | null }

/** The numbers of the events start again each week: over a Monday two rebalances bear the same one, the date tells them apart. */
const nameOfEvent = (e: StoredEvent) => `${e.id}-${e.ts_hi}`;

/** The moves of the story with their events: the story tells them one for one, the oldest first. */
export function movesOf(story: Pick<GroupStory, 'moves'>, events: StoredEvent[]): Told[] {
  const turns = events.filter((e) => (e.type === 'group_rebalanced' || e.type === 'group_members_changed') && !e.details.baseline).sort((p, q) => p.ts_hi - q.ts_hi || p.id - q.id);
  return story.moves.map((move, i) => ({ id: turns[i] ? nameOfEvent(turns[i]) : String(move.at), move, event: turns[i] ?? null }));
}

const last = <T>(l: T[], keep: (v: T) => boolean) => [...l].reverse().find(keep);

/** The move that an address names; the number alone, as the older addresses hold it, is that of the latest event that bears it. */
export const moveNamed = (name: string | null, moves: Told[]): Told | undefined =>
  name === null ? undefined : (moves.find((m) => m.id === name) ?? last(moves, (m) => !!m.event && String(m.event.id) === name));

/** What answers « what disturbed it? »: the moment that explains the lag; the alert, when nobody reads; the changes that are only counted; the
 * last return of who left, else the last change; the alert of a consumer group late for longer than the period; the lag caught up. Null:
 * nothing disturbed it. */
export function defaultPick(f: Pick<HistoryFacts, 'moment' | 'rung' | 'caught' | 'changes'>, moves: Told[], nobody: boolean): HistoryPick | null {
  if (f.moment) return { kind: 'moment' };
  const alert = f.rung.find((r) => r.type === 'stopped_with_lag') ?? f.rung[0];
  if (nobody && alert) return { kind: 'fact', key: alert.key };
  if (f.changes) return { kind: 'changes' };
  const move = last(moves, (m) => m.move.exact && m.move.joined.length > 0) ?? last(moves, () => true);
  if (move) return { kind: 'move', id: move.id };
  if (alert) return { kind: 'fact', key: alert.key };
  return f.caught ? { kind: 'caught' } : null;
}

const nameOf = (p: HistoryPick) => (p.kind === 'move' ? p.id : p.kind === 'fact' ? p.key : p.kind === 'object' ? writeChoice(p.choice) : '');
export const samePick = (a: HistoryPick | null, b: HistoryPick | null) => !!a && !!b && a.kind === b.kind && nameOf(a) === nameOf(b);
