// The lines of the alerts going on: their order, the blocks under the cause they follow, and the packets when the room is
// short. Pure: no Svelte, no DOM, no clock.
import type { AlertCause, FollowedAlert } from '../../../lib/api/alerts';

export interface Line {
  key: string;
  /** One, or those of a packet, the first of them speaking for it. */
  alerts: FollowedAlert[];
}

export interface Layout<C extends AlertCause = AlertCause> {
  blocks: { cause: C; lines: Line[] }[];
  /** Those that follow no cause shown. */
  rest: Line[];
  /** The alerts left out for lack of room. */
  more: number;
}

const SEVERITY: Record<string, number> = { severe: 0, warn: 1, info: 2 };

/** The one that says nothing is stored comes first; « en attente » then « se referme » last. */
const rank = (a: FollowedAlert) => (a.kind === 'storage_failed' ? 0 : a.gone ? 3 : a.episode ? 1 : 2);

export function order(list: FollowedAlert[]): FollowedAlert[] {
  const key = (a: FollowedAlert) => [rank(a), a.silenced ? 1 : 0, a.episode?.taken ? 1 : 0, SEVERITY[a.severity] ?? 3, a.since];
  return [...list].sort((x, y) => {
    const a = key(x), b = key(y);
    const i = a.findIndex((v, j) => v !== b[j]);
    return i >= 0 ? a[i] - b[i] : x.id < y.id ? -1 : 1;
  });
}

/** What the alerts of one packet share. */
const alike = (a: FollowedAlert) => JSON.stringify([rank(a), a.follows?.episode, a.follows?.how, a.kind, a.severity, a.episode?.taken?.by, !!a.silenced]);

const linesOf = (list: FollowedAlert[], packed: boolean): Line[] => {
  const by = new Map<string, FollowedAlert[]>();
  for (const a of list) {
    const key = packed ? alike(a) : a.id;
    by.set(key, [...(by.get(key) ?? []), a]);
  }
  return [...by.values()].map((alerts) => ({ key: alerts[0].id, alerts }));
};

/** `lines`: how many the drawing holds; `blocks`: how many causes have their box, the most followed first. */
export function layout<C extends AlertCause>(items: FollowedAlert[], causes: C[], { lines, blocks }: { lines: number; blocks: number }): Layout<C> {
  const followed = (c: C) => items.filter((a) => a.follows?.episode === c.episode);
  const shown = causes.filter((c) => followed(c).length).slice(0, Math.max(0, blocks));
  const boxed = new Set(shown.map((c) => c.episode));
  // The cause of a box is the box, not a line.
  const others = order(items.filter((a) => !(a.episode && boxed.has(a.episode.id))));
  const groups = [...shown.map((c) => others.filter((a) => a.follows?.episode === c.episode)), others.filter((a) => !boxed.has(a.follows?.episode ?? -1))];

  let drawn = groups.map((g) => linesOf(g, false));
  const count = () => drawn.reduce((n, g) => n + g.length, 0);
  if (count() > lines) drawn = groups.map((g) => linesOf(g, true));
  let more = 0;
  if (count() > lines) {
    // One line is left for what says how many are left out.
    let room = Math.max(0, lines - 1);
    drawn = drawn.map((g) => {
      const kept = g.slice(0, room);
      room -= kept.length;
      more += g.slice(kept.length).reduce((n, l) => n + l.alerts.length, 0);
      return kept;
    });
  }
  return { blocks: shown.map((cause, i) => ({ cause, lines: drawn[i] })), rest: drawn[shown.length], more };
}

/**
 * The alert shown in the column on the right: that of the address, else the one clicked without an episode, else the one to
 * start with. `byAddress` only for the first: a choice made by default is never noted as seen.
 */
export function chosen(items: FollowedAlert[], wanted: number | undefined, picked: string, first: string | undefined): { alert?: FollowedAlert; byAddress: boolean } {
  if (wanted) return { alert: items.find((a) => a.episode?.id === wanted), byAddress: true };
  return { alert: items.find((a) => a.id === picked) ?? items.find((a) => a.id === first) ?? order(items)[0], byAddress: false };
}

export const ROW = 30;
const PAD = 6;
const GAP = 10;
/** The least height of the block of a cause: its box and who takes care of it. */
const BOX = 96;

export interface Zone { y: number; h: number }

/**
 * Where the blocks of the causes and the lines without one stand in `room`, from 0: `blocks` and `rest` count their lines. A
 * line is as tall for all, `ROW` at least; `need` says the least height all of it takes.
 */
export function stack(blocks: number[], rest: number, room: number): { rh: number; blocks: Zone[]; rest?: Zone; need: number } {
  const counts = rest ? [...blocks, rest] : blocks;
  // Without a cause there is no zone to pad.
  const pad = blocks.length ? 2 * PAD : 0;
  const least = (i: number) => (i < blocks.length ? BOX : 0);
  const height = (n: number, i: number, rh: number) => Math.max(n * rh + pad, least(i));
  const gaps = GAP * Math.max(0, counts.length - 1);
  const total = (rh: number) => counts.reduce((sum, n, i) => sum + height(n, i, rh), gaps);
  // The tallest line that fits, 48 at most.
  let rh = 48;
  while (rh > ROW && total(rh) > room) rh -= 0.5;
  let y = 0;
  const zones = counts.map((n, i) => {
    const z = { y, h: height(n, i, rh) };
    y += z.h + GAP;
    return z;
  });
  return { rh, blocks: zones.slice(0, blocks.length), rest: rest ? zones[blocks.length] : undefined, need: total(ROW) };
}
