// What the History tab of a consumer group tells: the rebalances, who was there, who moves the most, the stops, and who slowed when the lag began.
// Pure: no Svelte, no DOM. No sentence is written here: the verdict is a code, whose sentence is `ghistory.slowed.<who>` in the catalogue.
// Times are in seconds, durations in ms where their name says so. A figure that is not measured is null, never 0.
import type { StoredEvent } from './api/alerts.ts';
import { countedTurns } from './countedTurns.ts';
import { stoppedTime } from './groupStops.ts';
import type { GroupMember, LagByRow, LagGridBy } from './api/groups.ts';

/** A rebalance, or a change of members seen between two captures. */
export interface Move {
  /** When it was over, or seen. */
  at: number;
  /** When it began: `at` less its duration; `lo` for a change seen between two captures. */
  from: number;
  /** Read in the stream: dated, with a duration. */
  exact: boolean;
  /** Absent: not known. */
  durationMs?: number;
  /** The duration is a lower bound (the stream saw the group rebalance from a capture on); only `false` says it was measured. */
  durationBound?: boolean;
  /** A change seen between two captures happened between `lo` and `at`. */
  lo?: number;
  /** `lo` to `at` is more than one minute: say "around". */
  vague: boolean;
  /** The bands (by `key`) of who came and who went. */
  joined: string[];
  left: string[];
}

/** The presence of a member through time, by `instance_id`, else `client_id`. A departed member has no known machine. */
export interface MemberBand {
  key: string;
  hosts: string[];
  /** How many of them are there now. */
  members: number;
  spans: [number, number][];
  departures: number;
  arrivals: number;
}

export interface Mover {
  key: string;
  departures: number;
  arrivals: number;
  /** Seconds between two departures, when at least three are regular within 5 %. */
  every?: number;
}

export interface GroupStory {
  /** The page of events is full: every count is a least, and nothing is known before `since`. */
  atLeast: boolean;
  since: number;
  /** The oldest first. */
  moves: Move[];
  /** How many of them count as rebalances (the server's rule): a move is drawn whether it counts or not. */
  turns: number;
  departures: number;
  arrivals: number;
  bands: MemberBand[];
  mover: Mover | null;
  /** Where the whole group stops: the rebalances, those that follow each other within a second in one piece. */
  stops: [number, number][];
  stoppedMs: number;
  /** The total is a floor: a duration is a lower bound or missing for at least one of the rebalances. */
  stoppedAtLeast: boolean;
}

export interface StoryInput {
  /** The members there now. */
  members: GroupMember[];
  /** One page of the events of the group, in any order. */
  events: StoredEvent[];
  /** The size of the page asked for. */
  limit: number;
  since: number;
  now: number;
}

const HEX_ID = /-([0-9a-f]{32}|[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12})$/;
const VAGUE_S = 60;
const CADENCE = 0.05;

const byName = (a: string, b: string) => a.localeCompare(b, undefined, { numeric: true });
const ids = (v: unknown): string[] => (Array.isArray(v) ? (v as string[]) : []);
const mean = (l: number[]) => l.reduce((a, v) => a + v, 0) / l.length;

export function groupStory({ members, events, limit, since: asked, now }: StoryInput): GroupStory {
  const atLeast = events.length >= limit;
  const since = atLeast && events.length ? Math.max(asked, Math.min(...events.map((e) => e.ts_hi / 1000))) : asked;
  const turns = events
    .filter((e) => (e.type === 'group_rebalanced' || e.type === 'group_members_changed') && !e.details.baseline)
    .sort((a, b) => a.ts_hi - b.ts_hi || a.id - b.id);

  // Bands. A classic member that comes back has a new identifier: what stays is its instance, else its client_id.
  const current = new Map(members.map((m) => [m.id, m]));
  const keyOf = (id: string) => {
    const m = current.get(id);
    return m ? m.instance_id || m.client_id || id.replace(HEX_ID, '') : id.replace(HEX_ID, '');
  };
  const named = turns.flatMap((e) => [...ids(e.details.joined), ...ids(e.details.left)]);
  // A member gone tells no machine: a key that has one is one band for all its machines.
  const unplaced = new Set(named.filter((id) => !current.has(id)).map(keyOf));
  const bandOf = (id: string) => {
    const key = keyOf(id);
    const host = current.get(id)?.client_host;
    return unplaced.has(key) || host === undefined ? key : `${key}\n${host}`;
  };
  const bands = new Map<string, MemberBand>();
  const band = (id: string) => {
    const k = bandOf(id);
    let b = bands.get(k);
    if (!b) bands.set(k, (b = { key: keyOf(id), hosts: [], members: 0, spans: [], departures: 0, arrivals: 0 }));
    return b;
  };
  for (const m of members) {
    const b = band(m.id);
    b.members++;
    if (!b.hosts.includes(m.client_host)) b.hosts.push(m.client_host);
  }

  const changes = new Map<MemberBand, { at: number; joined: number; left: number }[]>();
  const moves: Move[] = turns.map((e) => {
    const exact = e.type === 'group_rebalanced';
    const at = e.ts_hi / 1000;
    const durationMs = typeof e.details.duration_ms === 'number' ? e.details.duration_ms : undefined;
    const lo = !exact && e.ts_lo > 0 && e.ts_lo < e.ts_hi ? e.ts_lo / 1000 : undefined;
    const from = lo ?? at - (durationMs ?? 0) / 1000;
    const here = new Map<MemberBand, { at: number; joined: number; left: number }>();
    const count = (id: string, side: 'joined' | 'left') => {
      const b = band(id);
      let c = here.get(b);
      if (!c) {
        here.set(b, (c = { at: from, joined: 0, left: 0 }));
        const l = changes.get(b);
        if (l) l.push(c);
        else changes.set(b, [c]);
      }
      c[side]++;
      b[side === 'joined' ? 'arrivals' : 'departures']++;
      return b.key;
    };
    const joined = ids(e.details.joined).map((id) => count(id, 'joined'));
    const left = ids(e.details.left).map((id) => count(id, 'left'));
    return { at, from, exact, ...(durationMs !== undefined ? { durationMs, durationBound: e.details.duration_bound !== false } : {}), ...(lo !== undefined ? { lo } : {}), vague: lo !== undefined && at - lo > VAGUE_S, joined, left };
  });

  // Back from now: how many are there before each change. One that neither came nor left was there since the start of what is known.
  for (const b of bands.values()) {
    let count = b.members;
    let end = now;
    for (const c of [...(changes.get(b) ?? [])].reverse()) {
      const before = Math.max(0, count - c.joined + c.left);
      const t = Math.max(since, c.at);
      if (count > 0 && before === 0 && end > t) b.spans.unshift([t, end]);
      if (count === 0 && before > 0) end = t;
      count = before;
    }
    if (count > 0 && end > since) b.spans.unshift([since, end]);
    b.hosts.sort(byName);
  }

  const stops: [number, number][] = [];
  const { ms: stoppedMs, atLeast: stoppedAtLeast } = stoppedTime(moves.filter((m) => m.exact));
  for (const m of moves) {
    if (!m.exact || !m.durationMs) continue;
    const last = stops.at(-1);
    if (last && m.from - last[1] < 1) last[1] = Math.max(last[1], m.at);
    else stops.push([m.from, m.at]);
  }

  const list = [...bands.values()].sort((a, b) => byName(a.key, b.key) || byName(a.hosts[0] ?? '', b.hosts[0] ?? ''));
  const busiest = [...list].sort((a, b) => b.departures + b.arrivals - (a.departures + a.arrivals))[0];
  let mover: Mover | null = null;
  if (busiest && busiest.departures + busiest.arrivals > 0) {
    const times = (changes.get(busiest) ?? []).filter((c) => c.left > 0).map((c) => c.at);
    const steps = times.slice(1).map((t, i) => t - times[i]);
    const every = steps.length > 1 && Math.max(...steps) - Math.min(...steps) < mean(steps) * CADENCE ? mean(steps) : undefined;
    mover = { key: busiest.key, departures: busiest.departures, arrivals: busiest.arrivals, ...(every !== undefined ? { every } : {}) };
  }

  return {
    atLeast,
    since,
    moves,
    turns: events.some((e) => e.type === 'group_rebalanced') ? countedTurns(events).length : moves.length,
    departures: list.reduce((a, b) => a + b.departures, 0),
    arrivals: list.reduce((a, b) => a + b.arrivals, 0),
    bands: list,
    mover,
    stops,
    stoppedMs,
    stoppedAtLeast,
  };
}

/** The mean of the hour before and of the hour after a moment, msg/s. */
export interface Hours {
  read: [number | null, number | null];
  produced: [number | null, number | null];
}

export interface Around {
  at: number;
  group: Hours;
  /** In the order of their names. */
  machines: (Hours & { host: string })[];
  members: (Hours & { id: string; name: string; host: string })[];
  slowed: { who: 'group' | 'machine' | 'member' | 'nobody' | 'unknown'; host?: string; member?: string };
  /** The grid folds rows past its bound: they are in no figure here. */
  partial: boolean;
}

/** Under this share of what it read before, one has slowed. */
const SLOWED = 0.85;
/** Machines whose shares are within this of each other slowed together. */
const TOGETHER = 0.15;

/** The sum column by column; null where nothing was measured. */
const columns = (rows: LagByRow[], of: (r: LagByRow) => (number | null)[]): (number | null)[] => {
  const n = Math.max(0, ...rows.map((r) => of(r).length));
  return Array.from({ length: n }, (_, i) => {
    const l = rows.map((r) => of(r)[i]).filter((v): v is number => v !== null && v !== undefined);
    return l.length ? l.reduce((a, v) => a + v, 0) : null;
  });
};

/** `grid`: the lag grid of the group by member. `at`: when the lag began, or rose again, in seconds. The column of the moment is in neither hour. */
export function around(grid: Pick<LagGridBy, 'from' | 'step' | 'rows' | 'rest'>, at: number): Around {
  const i = Math.floor((at - grid.from) / grid.step);
  const n = Math.max(1, Math.round(3600 / grid.step));
  const hour = (l: (number | null)[], from: number, to: number) => {
    const known = l.slice(Math.max(0, from), Math.max(0, to)).filter((v): v is number => v !== null);
    return known.length ? mean(known) : null;
  };
  const both = (l: (number | null)[]): [number | null, number | null] => [hour(l, i - n, i), hour(l, i + 1, i + 1 + n)];
  const hours = (rows: LagByRow[]): Hours => ({ read: both(columns(rows, (r) => r.read)), produced: both(columns(rows, (r) => r.produced)) });

  // The partitions that no member holds have no key.
  const held = grid.rows.filter((r) => r.key);
  const hosts = [...new Set(held.map((r) => r.host ?? ''))].sort(byName);
  const machines = hosts.map((host) => ({ host, ...hours(held.filter((r) => (r.host ?? '') === host)) }));
  const members = held.map((r) => ({ id: r.key, name: r.client_id || r.key.replace(HEX_ID, ''), host: r.host ?? '', ...hours([r]) })).sort((a, b) => byName(a.name, b.name) || byName(a.id, b.id));

  return { at, group: hours(held), machines, members, slowed: slowed(), partial: !!grid.rest };

  function slowed(): Around['slowed'] {
    /** What is read after over what was read before; null when one of the two is not known. */
    const share = ({ read: [before, after] }: Hours) => (before && after !== null ? after / before : null);
    const known = machines.flatMap((m) => {
      const s = share(m);
      return s === null ? [] : [{ host: m.host, s }];
    });
    if (!known.length) return { who: 'unknown' };
    const all = known.map((k) => k.s);
    if (known.length > 1 && Math.max(...all) < SLOWED && Math.max(...all) - Math.min(...all) < TOGETHER) return { who: 'group' };
    const worst = known.sort((a, b) => a.s - b.s)[0];
    if (worst.s >= SLOWED) return { who: 'nobody' };
    const there = members.filter((m) => m.host === worst.host);
    const broke = there.filter((m) => (share(m) ?? 1) < SLOWED);
    if (there.length > 1 && broke.length === 1) return { who: 'member', host: worst.host, member: broke[0].name };
    return { who: 'machine', host: worst.host };
  }
}
