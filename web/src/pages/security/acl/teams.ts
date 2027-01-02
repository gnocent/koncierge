// Where the ACLs by team are drawn: the accounts of each team at the left, the topics of each team at the right, a ribbon a right between two.
// Pure: it places and names what the server says, it judges nothing (the advice only picks among its figures).
import type { SecurityTeams, TeamFrom, TeamHint, TeamLink, TeamTo } from '../../../lib/api/security';
import type { Tint } from '../../../lib/groupDraw';

type Teams = Pick<SecurityTeams, 'from' | 'to' | 'links'> & Partial<Pick<SecurityTeams, 'named' | 'teamed' | 'hint'>>;

/** A reading that is late (`pending`) still has the figures of the one before it: they are drawn, under a grey verdict, like the other axes. */
export const teamsUsable = (t: Pick<SecurityTeams, 'state' | 'from'> | null | undefined): boolean => t?.state === 'ok' || (t?.state === 'pending' && t.from !== undefined);

/** A box is at least that high, whatever the number of teams: the card scrolls instead. */
export const BOX_MIN = 44;
const BOX_MAX = 72;
const GAP = 8;
const TOP = 38;
/** The widest ribbon: what is drawn is the square root of the topics, or 5 000 topics would hide the others. */
export const RIBBON_MAX = 28;
const RIBBON_MIN = 3;

/** The thickness of a ribbon of `topics` topics. */
export const ribbonWidth = (topics: number): number => Math.min(RIBBON_MAX, RIBBON_MIN + 2.5 * Math.sqrt(Math.max(0, topics)));

/** What `open=team:<x>` says of a box: `-` without a team, `*` for any account. */
export const teamKey = (s: { kind: string; name: string }): string => (s.kind === 'none' ? '-' : s.kind === 'everyone' ? '*' : s.name);
export const teamAddress = (s: { kind: string; name: string }): string => `team:${teamKey(s)}`;

/** The height under which the boxes are no longer 44 high: the card scrolls instead. */
export const teamsMinHeight = (t: Teams): number => Math.max(420, Math.max((t.from ?? []).filter((f) => t.teamed !== 0 || f.kind !== 'team').length, t.to?.length ?? 0) * (BOX_MIN + GAP) + TOP + 16);

/** The team chosen: the one asked when it is drawn, else the first with accounts that a ribbon touches. Empty when there is none: nothing fades. */
export function chosenTeam(t: Teams, open: string | null): string {
  const [from, to, links] = [t.from ?? [], t.to ?? [], t.links ?? []];
  if (open?.startsWith('team:') && [...from, ...to].some((s) => teamAddress(s) === open)) return open.slice(5);
  const touched = (name: string) => links.some((l) => [from[l.from], to[l.to]].some((s) => s?.kind === 'team' && s.name === name));
  return from.find((f) => f.kind === 'team' && f.accounts > 0 && touched(f.name))?.name ?? '';
}

/** The boxes that stay in full, side by side: the team chosen, and at the other end of its ribbons only. A team that comes in at the left may
 *  have topics of its own at the right that the chosen one does not touch. */
export function nearTeams(t: Teams, chosen: string): { from: Set<string>; to: Set<string> } {
  const near = { from: new Set([chosen]), to: new Set([chosen]) };
  for (const l of t.links ?? []) {
    const [a, b] = [t.from?.[l.from], t.to?.[l.to]];
    if (!a || !b) continue;
    if (teamKey(b) === chosen) near.from.add(teamKey(a));
    if (teamKey(a) === chosen) near.to.add(teamKey(b));
  }
  return near;
}

export const teamColour = (link: Pick<TeamLink, 'right'>, from: TeamFrom, to: TeamTo): Tint =>
  from.kind !== 'team' ? 'warn' : to.kind === 'team' && to.name === from.name ? 'plain' : link.right === 'write' ? 'produced' : 'read';

export interface PlacedBox<S> {
  side: S;
  key: string;
  i: number;
  y: number;
  h: number;
  /** No ribbon touches it: it is drawn pale. */
  linked: boolean;
}

export interface PlacedLink {
  link: TeamLink;
  tint: Tint;
  /** A team's own accounts on its own topics. */
  home: boolean;
  w: number;
  a: [number, number];
  b: [number, number];
}

/** The edges of the two columns of boxes. */
export function teamColumns(width: number) {
  const box = width > 1300 ? 320 : width < 1051 ? 200 : 260;
  return { l0: 14, l1: 14 + box, r0: width - 14 - box, r1: width - 14 };
}

/** `at` is the position of each side in the list served: the ribbons name it. */
function column<S>(sides: S[], at: number[], key: (s: S) => string, linked: Set<number>, height: number): { boxes: PlacedBox<S>[]; h: number } {
  const room = height - 8 - TOP;
  const n = sides.length;
  const h = Math.max(BOX_MIN, Math.min(BOX_MAX, (room - GAP * Math.max(0, n - 1)) / Math.max(1, n)));
  const step = n > 1 ? Math.max(h + GAP, Math.min(h + 28, (room - h) / (n - 1))) : 0;
  const y0 = TOP + Math.max(0, (room - (h + step * Math.max(0, n - 1))) / 2);
  return { h, boxes: sides.map((side, k) => ({ side, key: key(side), i: at[k], y: y0 + k * step, h, linked: linked.has(at[k]) })) };
}

/** The boxes and the ribbons in a drawing of `width` by `height`. The ribbons of a box are stacked and sorted by the box at the other end. */
export function layoutTeams(t: Teams, width: number, height: number) {
  const cols = teamColumns(width);
  const from = t.from ?? [];
  const to = t.to ?? [];
  const links = (t.links ?? []).filter((l) => from[l.from] && to[l.to]);
  // No account has a team: the teams are not drawn on the left, each would be an empty box.
  const bare = t.teamed === 0;
  const left = from.map((_, i) => i).filter((i) => !bare || from[i].kind !== 'team');
  const a = column(left.map((i) => from[i]), left, teamKey, new Set(links.map((l) => l.from)), height);
  const every = to.map((_, i) => i);
  const b = column(to, every, teamKey, new Set(links.map((l) => l.to)), height);
  // A ribbon is as wide at both ends; where those of a box would not fit in it, all are thinned alike.
  const wide = links.map((l) => ribbonWidth(l.topics));
  const fit = (pick: (l: TeamLink) => number, boxes: number) => {
    const sum = new Map<number, number>();
    links.forEach((l, k) => sum.set(pick(l), (sum.get(pick(l)) ?? 0) + wide[k]));
    return (i: number) => Math.min(1, (boxes - 10) / (sum.get(i) ?? 1));
  };
  const fa = fit((l) => l.from, a.h);
  const fb = fit((l) => l.to, b.h);
  const w = links.map((l, k) => wide[k] * Math.min(fa(l.from), fb(l.to)));
  // The top of each ribbon at its end, the stack centred on the box.
  const stack = (pick: (l: TeamLink) => number, other: (l: TeamLink) => number, boxes: PlacedBox<unknown>[]) => {
    const at: number[] = [];
    for (const box of boxes) {
      const mine = links.map((l, k) => k).filter((k) => pick(links[k]) === box.i).sort((x, y) => other(links[x]) - other(links[y]) || x - y);
      let y = box.y + box.h / 2 - mine.reduce((s, k) => s + w[k], 0) / 2;
      for (const k of mine) {
        at[k] = y + w[k] / 2;
        y += w[k];
      }
    }
    return at;
  };
  const ya = stack((l) => l.from, (l) => l.to, a.boxes);
  const yb = stack((l) => l.to, (l) => l.from, b.boxes);
  const placed = links.map((link, k): PlacedLink => {
    const tint = teamColour(link, from[link.from], to[link.to]);
    return { link, tint, home: tint === 'plain', w: w[k], a: [cols.l1, ya[k]], b: [cols.r0, yb[k]] };
  });
  // What stays at home is drawn first, under the rest.
  placed.sort((x, y) => Number(y.home) - Number(x.home));
  return { cols, from: a.boxes, to: b.boxes, links: placed };
}

export type Advice = { kind: 'declare'; named: number; hint?: TeamHint } | { kind: 'no_team'; principal: string; team: string } | { kind: 'everyone'; team: string } | { kind: 'none' };

/**
 * What to do, from the figures served: the accounts named by an ACL have no team (said by the server, whatever the filter and the boxes);
 * else the first account without a team that writes at a team; else any account that writes; else nothing.
 */
export function teamAdvice(t: Teams): Advice {
  const from = t.from ?? [];
  const to = t.to ?? [];
  const links = t.links ?? [];
  if ((t.named ?? 0) > 0 && (t.teamed ?? 0) === 0) return { kind: 'declare', named: t.named!, ...(t.hint && { hint: t.hint }) };
  const writes = (kind: TeamFrom['kind']) => links.find((l) => l.right === 'write' && from[l.from]?.kind === kind && to[l.to]?.kind === 'team');
  const none = writes('none');
  if (none) return { kind: 'no_team', principal: none.who[0]?.principal ?? '', team: to[none.to].name };
  const every = writes('everyone');
  return every ? { kind: 'everyone', team: to[every.to].name } : { kind: 'none' };
}
