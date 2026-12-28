// The shape of the drawing of the teams: a band per team while they and their objects are few, else tiles; which objects each band
// names, which it counts, and where their lines are. Nothing goes past the drawing and no object is lost. Pure.
import type { TeamGroupFact, TeamTopicFact } from '../../lib/api/flow';
import { NOBODY } from './address.ts';

/** What the search leaves to draw. It chooses the lines only: who reads what is asked of all of the cluster. */
export function searched(all: Objects, q: string): Objects {
  const s = q.trim().toLowerCase();
  if (!s) return all;
  const has = (n: string | undefined) => !!n && n.toLowerCase().includes(s);
  const topics = all.topics.filter((x) => has(x.name) || has(x.team)), groups = all.groups.filter((x) => has(x.name) || has(x.team));
  return { teams: all.teams.filter((n) => has(n) || topics.some((x) => x.team === n) || groups.some((x) => x.team === n)), topics, groups };
}

export const MAX_TEAMS = 9;
export const MAX_OBJECTS = 60;
export const TOP = 38;
/** The legend, under the bands. */
export const FOOT = 46;
export const MIN_LINE = 24;
const MAX_LINE = 46;
const GAP = 8;
const PAD = 5;
/** A band with one line or none is still tall enough for the name of its team. */
const HEAD = 1.55;

export interface Objects {
  /** The names of the configured teams. */
  teams: string[];
  topics: TeamTopicFact[];
  groups: TeamGroupFact[];
}

export interface Column<T> {
  shown: T[];
  /** Counted on one line, « and N others ». */
  rest: T[];
  /** The middle of each line: those shown, then the one of the rest. */
  ys: number[];
}

export interface Band {
  /** Empty for what no team owns. */
  team: string;
  y: number;
  h: number;
  topics: Column<TeamTopicFact>;
  groups: Column<TeamGroupFact>;
}

export type Shape = { form: 'tiles' } | { form: 'bands'; height: number; unit: number; bands: Band[] };

const fold = <T>(l: T[], max: number) => (l.length > max ? { shown: l.slice(0, max - 1), rest: l.slice(max - 1) } : { shown: l, rest: [] as T[] });
const lines = (c: { shown: unknown[]; rest: unknown[] }) => c.shown.length + (c.rest.length ? 1 : 0);

/** The three teams most tied to one: those that read it weigh by their delay. */
function neighbours(o: Objects, open: string, owner: Map<string, string>): string[] {
  const near = new Map<string, number>();
  const tie = (team: string, w: number) => near.set(team, (near.get(team) ?? 0) + w);
  for (const g of o.groups) {
    const own = g.team ?? '';
    for (const r of g.reads) {
      const of = owner.get(r.topic);
      if (of === undefined || of === own) continue;
      if (of === open) tie(own, g.late ? 10 : 1);
      if (own === open) tie(of, 1);
    }
  }
  near.delete('');
  return [...near].sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0])).slice(0, 3).map(([n]) => n);
}

/** `open`: the team of `team=` (`-`: nobody's). `height`: the room of the card; the drawing grows past it only when folding is not enough. */
export function shape(o: Objects, height: number, open?: string): Shape {
  const asked = open === NOBODY ? '' : open !== undefined && o.teams.includes(open) ? open : undefined;
  if (asked === undefined && (o.teams.length > MAX_TEAMS || o.topics.length + o.groups.length > MAX_OBJECTS)) return { form: 'tiles' };

  const owner = new Map(o.topics.map((t) => [t.name, t.team ?? '']));
  const names = asked !== undefined ? [asked, ...neighbours(o, asked, owner)] : [...o.teams, ...(o.topics.some((t) => !t.team) || o.groups.some((g) => !g.team) ? [''] : [])];

  // What ties an object to the team opened.
  const tied = new Set<string>();
  if (asked !== undefined)
    for (const g of o.groups)
      for (const r of g.reads)
        if ((g.team ?? '') === asked || owner.get(r.topic) === asked) tied.add(`t:${r.topic}`).add(`g:${g.name}`);
  const link = (key: string) => (tied.has(key) ? 1 : 0);

  const parts = names.map((team) => {
    const topics = o.topics.filter((t) => (t.team ?? '') === team).sort((a, b) => link(`t:${b.name}`) - link(`t:${a.name}`) || (b.rate ?? -1) - (a.rate ?? -1) || a.name.localeCompare(b.name));
    const groups = o.groups.filter((g) => (g.team ?? '') === team).sort((a, b) => Number(!!b.late) - Number(!!a.late) || (b.late ? (b.age_s ?? 0) - (a.age_s ?? 0) : 0) || link(`g:${b.name}`) - link(`g:${a.name}`) || (b.rate ?? -1) - (a.rate ?? -1) || a.name.localeCompare(b.name));
    const max = asked === undefined ? Infinity : team === asked ? 7 : 3;
    return { team, all: { topics, groups }, topics: fold(topics, max), groups: fold(groups, max) };
  });

  const rows = (p: (typeof parts)[number]) => Math.max(HEAD, lines(p.topics), lines(p.groups));
  const total = () => parts.reduce((a, p) => a + rows(p), 0);
  const around = Math.max(0, GAP * (parts.length - 1)) + 2 * PAD * parts.length;
  const room = height - FOOT - TOP - around;
  // The longest band is folded first, down to one name and the count of the others.
  while (room / total() < MIN_LINE) {
    const long = parts.reduce((a, p) => (rows(p) > rows(a) ? p : a));
    const max = Math.ceil(rows(long)) - 1;
    if (max < 2) break;
    long.topics = fold(long.all.topics, max);
    long.groups = fold(long.all.groups, max);
  }

  const sum = total();
  const unit = Math.max(MIN_LINE, Math.min(MAX_LINE, sum ? room / sum : MAX_LINE));
  const slack = parts.length ? Math.max(0, room - unit * sum) / parts.length : 0;
  let y = TOP;
  const bands = parts.map((p): Band => {
    const h = rows(p) * unit + 2 * PAD + slack;
    const column = <T>(c: { shown: T[]; rest: T[] }): Column<T> => {
      const n = lines(c);
      return { ...c, ys: Array.from({ length: n }, (_, i) => y + h / 2 + (i + 0.5 - n / 2) * unit) };
    };
    const band = { team: p.team, y, h, topics: column(p.topics), groups: column(p.groups) };
    y += h + GAP;
    return band;
  });
  return { form: 'bands', height: Math.max(height, y - GAP + FOOT), unit, bands };
}
