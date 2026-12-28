// The level of an object (broker, machine, rack...) as the server judged it on its own facts: read, never recomputed.
import type { ObjectLevel } from './api/home';
import type { Niveau } from './frame.svelte';
import { BAD_MS } from './groupFacts.ts';

/** The level served for the object; without one, `mute` (unknown), never `ok`. */
export function levelOf(obj: { level?: ObjectLevel } | null | undefined): { niveau: Niveau; cause?: string } {
  const l = obj?.level;
  if (!l) return { niveau: 'mute' };
  return l.cause ? { niveau: l.state, cause: l.cause } : { niveau: l.state };
}

/** A tile is never graver than its object: when the object is served `ok` or `warn`, the tile's level is capped to it. Otherwise (`bad`, `mute`, not served) it is left as it is. */
export function capLevel(tile: Niveau | undefined, object: Niveau | undefined): Niveau | undefined {
  if (!tile || tile === 'mute' || (object !== 'ok' && object !== 'warn')) return tile;
  return RANK[tile] > RANK[object] ? object : tile;
}

/** The level of a cluster as the server served it (the worst of its points of attention; `reading` is mute, unreachable is bad); without one, `mute`. */
export const clusterLevel = (c: { level?: ObjectLevel } | null | undefined) => levelOf(c);

const RANK: Record<Niveau, number> = { mute: 0, ok: 1, warn: 2, bad: 3 };
/** The worst of the levels served for the rows; an empty list is `ok`, rows that carry no level at all are `mute`. */
export const worstLevel = (rows: { level?: ObjectLevel }[]): Niveau => rows.reduce<Niveau>((w, r) => (RANK[levelOf(r).niveau] > RANK[w] ? levelOf(r).niveau : w), rows.length ? 'mute' : 'ok');

/** What colours a group: its served level (never recomputed); without one, dashed (`unk`). The verdict word only says why, except `unknown`:
 * a group nothing can be said of is never coloured in good order. */
export const groupTone = (g: { level?: ObjectLevel; verdict?: { name: string } } | null | undefined): 'bad' | 'warn' | 'ok' | 'unk' => {
  const n = levelOf(g).niveau;
  return n === 'mute' || (n === 'ok' && g?.verdict?.name === 'unknown') ? 'unk' : n;
};

/** `groupTone` as a level, for the list: what is undetermined reads as not measured (`mute`). */
export const groupLevel = (g: Parameters<typeof groupTone>[0]): Niveau => {
  const n = groupTone(g);
  return n === 'unk' ? 'mute' : n;
};

/** The colour of a lag in the answer or a figure of a tab: that of the pill of the consumer group, so that the two never disagree; where it says nothing
 * of a lag, by the age, in seconds (amber, then red from 5 min). */
export const lagTone = (g: { level?: ObjectLevel } | null | undefined, behind: number | null): 'warn' | 'bad' => {
  const n = levelOf(g).niveau;
  return n === 'warn' || n === 'bad' ? n : behind !== null && behind >= BAD_MS / 1000 ? 'bad' : 'warn';
};

/** The colour of the groups in trouble: the worst level served for the named ones; none served, `mute` (no measure), never a guessed `warn`. */
export const troubleLevel = (f: { trouble: { level?: ObjectLevel }[] }): Niveau => worstLevel(f.trouble);
