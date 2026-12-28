// The screen « Versions »: what the answer of `versions` says, set for the drawing. Nothing is judged here that the server judges
// (the climb, the lines reachable): this file counts the brokers on the version and gathers them by rack and machine.
import type { Climb, ClimbBroker, VersionSpan, VersionStop, Versions } from '../../lib/api/operations.ts';
import { compareLabels, labelOf, spanAt, standingAt, tally } from '../../lib/versionsPure.ts';

export interface Seat {
  id: number;
  /** The version it runs; empty when stopped or never read. */
  label: string;
  state: 'version' | 'down' | 'unread';
}
export interface Rack {
  name: string;
  machines: { name: string; brokers: Seat[] }[];
}

export interface Facts {
  /** `climb`: brokers on the way from a version to another; `same`: one version; `unread`: none read; `empty`: no broker. */
  kind: 'same' | 'climb' | 'unread' | 'empty';
  level: 'ok' | 'warn';
  total: number;
  onVersion: number;
  version: string;
  /** Since when every broker read runs it; `atLeast`: no moment before it was read. */
  since: number | undefined;
  atLeast: boolean;
  down: number[];
  unread: number[];
  racks: Rack[];
  finalized: Versions['finalized'];
}

export function versionsFacts(v: Versions, now: number): Facts {
  const brokers = [...(v.brokers ?? [])].sort((a, b) => a.broker - b.broker);
  const count = tally(v, now);
  const seats = brokers.map((b) => {
    const st = standingAt(b, now);
    return { b, seat: { id: b.broker, state: st.kind, label: st.kind === 'version' ? st.label : '' } satisfies Seat };
  });
  // A broker without its fix and one with it run the same line: the line is then what they share.
  const version = count.versions.length > 1 ? count.line : (count.versions[0]?.label ?? '');
  const onVersion = seats.filter((s) => s.seat.state === 'version').length;
  const down = seats.filter((s) => s.seat.state === 'down').map((s) => s.seat.id);
  const unread = seats.filter((s) => s.seat.state === 'unread').map((s) => s.seat.id);

  let since: number | undefined;
  let atLeast = false;
  for (const { b, seat } of seats) {
    if (seat.state !== 'version') continue;
    const spans = b.spans ?? [];
    const current = spanAt(b, now)!;
    let i = spans.indexOf(current);
    while (i > 0 && spans[i - 1]!.line === current.line) i--;
    const from = spans[i]!.from;
    if (since === undefined || from > since) [since, atLeast] = [from, i === 0];
  }

  const racks: Rack[] = [...new Set(brokers.map((b) => b.rack ?? ''))].sort().map((name) => {
    const here = seats.filter((s) => (s.b.rack ?? '') === name);
    const machines = [...new Set(here.map((s) => s.b.host))].sort().map((host) => ({ name: host, brokers: here.filter((s) => s.b.host === host).map((s) => s.seat) }));
    return { name, machines };
  });

  const kind = v.climb || count.mixed ? 'climb' : !brokers.length ? 'empty' : !count.versions.length ? 'unread' : 'same';
  // A partial history is said by « at least », not as something to watch.
  const level = down.length || unread.length || v.stale ? 'warn' : 'ok';
  return { kind, level, total: brokers.length, onVersion, version, since, atLeast, down, unread, racks, finalized: v.finalized };
}

export type Mark = 'yes' | 'no' | 'unknown';
export interface Checks {
  versions: Mark;
  finalized: Mark;
  copies: Mark;
  quorum: Mark;
  /** Every point read and good: only then may the screen say that a climb can start. */
  ready: boolean;
}

/** The points to look at before climbing. `under`: partitions under-replicated, absent when not read; `quorum`: read (or none, under ZooKeeper). */
export function checks(f: Facts, seen: { under?: number; quorum: boolean }): Checks {
  const versions: Mark = f.onVersion === f.total ? 'yes' : f.down.length ? 'no' : 'unknown';
  const finalized: Mark = !f.finalized ? 'unknown' : f.version.startsWith(f.finalized.line) ? 'yes' : 'no';
  const copies: Mark = seen.under === undefined ? 'unknown' : seen.under ? 'no' : 'yes';
  const quorum: Mark = seen.quorum ? 'yes' : 'unknown';
  return { versions, finalized, copies, quorum, ready: [versions, finalized, copies, quorum].every((m) => m === 'yes') };
}

/** Two versions agree on the numbers both give, as the server compares them: "4.0" and "4.0.1" do. */
export function sameVersion(a: string, b: string): boolean {
  const n = Math.min(a.split('.').length, b.split('.').length);
  const cut = (v: string) => v.split('.').slice(0, n).join('.');
  return compareLabels(cut(a), cut(b)) === 0;
}

/** How a version stands in a climb: `done` on the target, `mid` between the two, `old` behind, `odd` outside the plan. */
export type Paint = 'done' | 'mid' | 'old' | 'odd';
export function paintOf(version: string, to: string, from?: string): Paint {
  if (sameVersion(version, to)) return 'done';
  const line = (v: string) => v.split('.').slice(0, 2).join('.');
  if (compareLabels(version, to) > 0 || (from && compareLabels(line(version), line(from)) < 0)) return 'odd';
  return from && !sameVersion(version, from) && compareLabels(version, from) > 0 ? 'mid' : 'old';
}

export interface Lane {
  id: number;
  host: string;
  rack: string;
  spans: VersionSpan[];
  stops: VersionStop[];
  state: 'done' | 'left' | 'off' | 'unread';
  /** Rank in the proposed order, from 1; absent once done, and when no order is given. */
  order?: number;
  /** When its stop is expected; only with an estimated end. */
  plan?: number;
  next: boolean;
}

/** Stopped now: whatever version it last ran, it is not said done. */
export const halted = (l: Pick<Lane, 'stops'>) => l.stops.some((s) => s.to === 0);

/** How the line of a broker is painted: stopped now, it is grey, never done. */
export const lanePaint = (l: Pick<Lane, 'stops'>, version: string, f: { to: string; from: string | undefined }): Paint => (halted(l) ? 'old' : paintOf(version, f.to, f.from));

export interface ClimbFacts {
  state: 'going' | 'to_finalize';
  from: string | undefined;
  to: string;
  total: number;
  done: number;
  left: number;
  off: ClimbBroker[];
  unread: number;
  /** The brokers stopped now. */
  down: number[];
  /** Those of the next ones that are already stopped. */
  nextDown: number[];
  declared: Climb['declared'];
  next: Climb['next'];
  /** The next one, as said: « broker 8 », or the name of its machine or rack. */
  nextName: { kind: 'broker' | 'unit'; name: string } | undefined;
  /** What stops the next one: the broker whose copies are the latest behind. */
  late: { broker: number; late: number } | undefined;
  wait: boolean;
  /** Nobody can tell whether the next one can stop (then `wait` too). */
  unsure: boolean;
  /** `began` is the first reading of Koncierge: the climb started then at the latest. */
  atLeast: boolean;
  /** One broker alone stayed behind a climb nobody declared. */
  forgotten: number | undefined;
  began: number | undefined;
  /** When the last broker reached the target. */
  arrived: number | undefined;
  /** The end and the rhythm, only when a usual duration exists. */
  end: number | undefined;
  every: number | undefined;
  /** The bounds of the drawing in time. */
  a: number;
  b: number;
  machines: { name: string; rack: string; lanes: Lane[] }[];
}

export function climbFacts(v: Versions, now: number): ClimbFacts | null {
  const c = v.climb;
  if (!c) return null;
  const brokers = [...(v.brokers ?? [])].sort((x, y) => x.broker - y.broker);
  const done = new Set((c.done ?? []).map((x) => x.broker));
  const off = new Set((c.off ?? []).map((x) => x.broker));
  const left = new Set((c.left ?? []).map((x) => x.broker));
  const unread = new Set(c.unread ?? []);
  const down = new Set(c.down ?? []);
  // Stopped on the target: its version is that one, but it is not counted done.
  const stoppedThere = (id: number) => down.has(id) && !left.has(id);
  const end = c.end && !c.earliest ? c.end : undefined;
  const every = end ? c.every_ms : undefined;
  const order = c.order ?? [];
  const nextIds = new Set(c.next?.brokers ?? []);

  const lanes: Lane[] = brokers.map((b) => {
    const unit = c.unit === 'machine' ? b.host : c.unit === 'rack' ? (b.rack ?? '') : String(b.broker);
    const rank = done.has(b.broker) || unread.has(b.broker) || stoppedThere(b.broker) ? -1 : order.indexOf(unit);
    const plan = end && every && rank >= 0 ? Math.max(now, end - (order.length - rank) * every) : undefined;
    return {
      id: b.broker,
      host: b.host,
      rack: b.rack ?? '',
      spans: b.spans ?? [],
      stops: b.stops ?? [],
      state: unread.has(b.broker) ? 'unread' : done.has(b.broker) || stoppedThere(b.broker) ? 'done' : off.has(b.broker) && !left.has(b.broker) ? 'off' : 'left',
      ...(rank >= 0 ? { order: rank + 1 } : {}),
      ...(plan !== undefined ? { plan } : {}),
      next: nextIds.has(b.broker),
    };
  });

  // The stops of the climb: those that ended after it started (all that were read without a start).
  // A broker lost long before the climb and still away is not its start.
  const stops = lanes.flatMap((l) => l.stops).filter((s) => !c.since || (s.to === 0 ? s.from >= c.since : s.to >= c.since));
  const first = stops.length ? Math.min(...stops.map((s) => s.from)) : undefined;
  const atLeast = !c.declared && !!v.mixed_at_least && c.since !== undefined;
  const began = c.declared ? c.declared.at : atLeast ? c.since : first !== undefined && c.since ? Math.min(first, c.since) : (first ?? c.since);
  const arrivals = lanes.filter((l) => l.state === 'done').map((l) => l.spans.at(-1)?.from).filter((t): t is number => t !== undefined);
  const start = began ?? now - 3600_000;
  const last = Math.max(end ?? now, now);
  const a = start - 0.06 * (last - start);
  // Without an estimate, a third of the width after now holds the proposed order.
  const b = c.state === 'to_finalize' || !order.length ? last + 0.04 * (last - a) : end ? end + 0.08 * (end - a) : now + 0.45 * (now - a);

  const hosts = [...new Set(lanes.map((l) => `${l.rack}\n${l.host}`))].sort();
  const machines = hosts.map((key) => {
    const [rack, name] = key.split('\n') as [string, string];
    return { name, rack, lanes: lanes.filter((l) => l.rack === rack && l.host === name) };
  });

  const late = [...(c.next?.others ?? [])].sort((x, y) => y.late - x.late)[0];
  const verdict = c.next?.ready.verdict;
  const behind = lanes.filter((l) => l.state === 'left');
  return {
    state: c.state,
    from: c.from,
    to: c.to,
    total: lanes.length,
    done: done.size,
    left: left.size,
    off: c.off ?? [],
    unread: unread.size,
    down: [...down],
    nextDown: [...nextIds].filter((id) => down.has(id)),
    declared: c.declared,
    next: c.next,
    nextName: c.next ? (c.unit === 'broker' ? { kind: 'broker', name: String(c.next.brokers[0]) } : { kind: 'unit', name: c.next.unit }) : undefined,
    late: late?.late ? { broker: late.broker, late: late.late } : undefined,
    wait: verdict === 'wait' || verdict === 'no' || verdict === 'unknown',
    unsure: verdict === 'unknown',
    atLeast,
    forgotten: !c.declared && behind.length === 1 && !off.size && done.size >= 2 ? behind[0]!.id : undefined,
    began,
    arrived: arrivals.length ? Math.max(...arrivals) : undefined,
    end,
    every,
    a,
    b,
    machines,
  };
}

/** What the column says to do next. A past date and a reading that is old or failed call for no act. */
export function adviceOf(c: ClimbFacts, s: { past: boolean; blind: boolean; held: boolean; finalized: boolean }) {
  if (s.past) return 'none';
  if (s.blind) return 'blind';
  // Finalized already: a broker stopped is still to restart, with nothing left to do before finalizing.
  if (s.held) return !s.finalized ? 'held' : c.down.length ? 'down' : 'none';
  if (c.state === 'to_finalize') return s.finalized ? 'none' : 'finalize';
  if (c.nextDown.length) return 'nextDown';
  if (!c.nextName) return 'none';
  return c.unsure ? 'unsure' : c.wait ? 'wait' : c.forgotten !== undefined ? 'forgotten' : 'stop';
}

/** The hours, or the days, written over a drawing from `a` to `b` on `room` pixels. */
export function ticks(a: number, b: number, room: number, offset: (ms: number) => number = (ms) => -new Date(ms).getTimezoneOffset() * 60_000): { t: number; day: boolean }[] {
  const M = 60_000;
  const H = 60 * M;
  const D = 24 * H;
  const step = [5 * M, 15 * M, 30 * M, H, 2 * H, 3 * H, 6 * H, 12 * H, D, 2 * D, 4 * D].find((s) => ((b - a) / s) * 70 < room) ?? 7 * D;
  // Set on the clock of the browser, so that a tick falls on a round hour: each takes the offset of its own date.
  const first = offset(a);
  const out: { t: number; day: boolean }[] = [];
  for (let wall = Math.ceil((a + first) / step) * step; ; wall += step) {
    const t = wall - offset(wall - first);
    if (t >= b) break;
    if (t >= a && t + offset(t) === wall) out.push({ t, day: step >= D });
  }
  return out;
}

export interface CrowdMachine {
  name: string;
  rack: string;
  lanes: Lane[];
  /** How each broker stands, by the last version read of it. */
  paints: (Paint | 'unread')[];
  left: boolean;
  odd: boolean;
}

/** Ids in few signs: a run of three or more is said by its ends. */
export function idRanges(ids: number[]): string {
  const runs: number[][] = [];
  for (const id of [...ids].sort((a, b) => a - b)) {
    const run = runs.at(-1);
    if (run && id === run.at(-1)! + 1) run.push(id);
    else runs.push([id]);
  }
  return runs.map((r) => (r.length < 3 ? r.join(', ') : `${r[0]}–${r.at(-1)}`)).join(', ');
}

/** The version of the last span of a broker; empty when none was read. */
export const laneVersion = (l: Lane) => l.spans.at(-1)?.patch ?? l.spans.at(-1)?.line ?? '';

/** A crowd drawn a line a machine, by rack; and how many brokers run each version, the newest first. */
export function crowdFacts(f: ClimbFacts): { racks: { name: string; machines: CrowdMachine[] }[]; versions: { v: string; n: number; paint: Paint }[] } {
  const machines: CrowdMachine[] = f.machines.map((m) => {
    const paints = m.lanes.map((l) => (notRead(l) ? 'unread' : paintOf(laneVersion(l), f.to, f.from)));
    return { ...m, paints, left: m.lanes.some((l) => l.state === 'left'), odd: paints.includes('odd') };
  });
  const count = new Map<string, number>();
  for (const l of f.machines.flatMap((m) => m.lanes)) if (!notRead(l)) count.set(laneVersion(l), (count.get(laneVersion(l)) ?? 0) + 1);
  return {
    racks: [...new Set(machines.map((m) => m.rack))].map((name) => ({ name, machines: machines.filter((m) => m.rack === name) })),
    versions: [...count].sort(([a], [b]) => compareLabels(b, a)).map(([v, n]) => ({ v, n, paint: paintOf(v, f.to, f.from) })),
  };
}

/** Never read, or stopped: what it runs now is not known. */
const notRead = (l: Lane) => l.state === 'unread' || !laneVersion(l) || halted(l);

export interface CopyRow {
  id: number;
  /** The machine, when the copies are gathered by machine. */
  name?: string;
  copies: number;
  late: number;
  down: boolean;
}

/** The other copies of what the next one holds, broker by broker (machine by machine in a crowd) and by rack; `down`: the brokers stopped outside it. */
export function copiesOf(f: ClimbFacts, byMachine = false): { down: number[]; racks: { rack: string; copies: number; rows: CopyRow[] }[] } {
  const lanes = f.machines.flatMap((m) => m.lanes);
  const others = new Map((f.next?.others ?? []).map((o) => [o.broker, o]));
  const own = new Set(lanes.filter((l) => l.next).map((l) => l.rack));
  const down = lanes.filter((l) => !l.next && l.stops.some((s) => s.to === 0)).map((l) => l.id);
  // Its own rack is shown only when it holds some of the copies.
  const seen = lanes.filter((l) => !l.next && (!own.has(l.rack) || others.has(l.id)));
  const racks = [...new Set(seen.map((l) => l.rack))].sort().map((rack) => {
    const rows = seen
      .filter((l) => l.rack === rack)
      .map((l) => ({ id: l.id, copies: others.get(l.id)?.copies ?? 0, late: others.get(l.id)?.late ?? 0, down: down.includes(l.id) }))
      .sort((x, y) => x.id - y.id);
    if (byMachine) {
      const hosts = new Map<string, CopyRow>();
      for (const r of rows) {
        const name = lanes.find((l) => l.id === r.id)!.host;
        const h = hosts.get(name);
        if (h) [h.copies, h.late, h.down] = [h.copies + r.copies, h.late + r.late, h.down || r.down];
        else hosts.set(name, { ...r, name });
      }
      return { rack, copies: rows.reduce((s, r) => s + r.copies, 0), rows: [...hosts.values()] };
    }
    return { rack, copies: rows.reduce((s, r) => s + r.copies, 0), rows };
  });
  return { down, racks };
}

/** What finalising the metadata opens, among the features the server names: the others come with a line and wait for more. */
const OPENED = ['consumer_protocol', 'transactions_v2'];

export interface Gate {
  /** `closed`: brokers still under the target; `open`: all there, not finalised; `done`: finalised there; `unread`: finalised level not read. */
  mode: 'closed' | 'open' | 'done' | 'unread';
  final: string | undefined;
  /** The line the brokers go to, or run. */
  target: string;
  total: number;
  below: number;
  /** Of those not there: the stopped ones and those with no version read. */
  down: number;
  unread: number;
  /** A square a broker: whether it is on the target line or above, those there first. */
  marks: boolean[];
  /** The features that finalising on the target opens. */
  cards: string[];
}

const lineOf = (v: string) => v.split('.').slice(0, 2).join('.');

export function gateFacts(v: Versions, now: number): Gate {
  const target = lineOf(v.climb?.to ?? versionsFacts(v, now).version);
  const stands = (v.brokers ?? []).map((b) => standingAt(b, now));
  const marks = stands
    .map((st) => {
      return st.kind === 'version' && compareLabels(lineOf(st.label), target) >= 0;
    })
    .sort((a, b) => Number(b) - Number(a));
  const below = marks.filter((m) => !m).length;
  const final = v.finalized?.line;
  const mode = !final ? 'unread' : compareLabels(final, target) >= 0 ? 'done' : below ? 'closed' : 'open';
  const brought = (v.nexts ?? []).filter((n) => compareLabels(n.line, target) <= 0).flatMap((n) => n.brings ?? []);
  const cards = mode === 'done' ? [] : mode === 'open' ? (v.opens ?? []).map((f) => f.id) : brought.map((f) => f.id).filter((id) => OPENED.includes(id));
  const count = (kind: Seat['state']) => stands.filter((s) => s.kind === kind).length;
  return { mode, final, target, total: marks.length, below, down: count('down'), unread: count('unread'), marks, cards };
}

/** The command that finalises the metadata on the line, to be run by the operator: the screen only copies it. */
export function finalizeCommand(line: string): string {
  return `kafka-features.sh --bootstrap-server … upgrade ${compareLabels(line, '4.0') < 0 ? '--metadata' : '--release-version'} ${line}`;
}

export interface BrokerLine {
  broker: number;
  host: string;
  rack: string;
  state: Seat['state'];
  /** Empty when stopped or never read. */
  version: string;
  /** Since when it has been in this state; null when not known. */
  since: number | null;
  /** The stops that touch the period read. */
  stops: VersionStop[];
  /** Where it stands in a climb; absent without one. */
  climb?: Lane['state'];
  order?: number;
  plan?: number;
}

/** One line a broker, by number. */
export function tableRows(v: Versions, now: number): BrokerLine[] {
  const lanes = new Map((climbFacts(v, now)?.machines ?? []).flatMap((m) => m.lanes).map((l) => [l.id, l]));
  return [...(v.brokers ?? [])]
    .sort((a, b) => a.broker - b.broker)
    .map((b) => {
      const st = standingAt(b, now);
      const spans = b.spans ?? [];
      const stops = (b.stops ?? []).filter((s) => (s.to || now) > v.from && s.from < (v.to || now));
      let since: number | null = null;
      if (st.kind === 'version') {
        // The start of the run of spans under this label up to the one holding now.
        let i = spans.indexOf(spanAt(b, now)!);
        while (i > 0 && labelOf(spans[i - 1]!) === st.label && spans[i - 1]!.to === spans[i]!.from) i--;
        since = spans[i]!.from;
      } else if (st.kind === 'down') since = stops.find((s) => s.from <= now && (s.to === 0 || now < s.to))?.from ?? null;
      const lane = lanes.get(b.broker);
      return {
        broker: b.broker,
        host: b.host,
        rack: b.rack ?? '',
        state: st.kind,
        version: st.kind === 'version' ? st.label : '',
        since,
        stops,
        ...(lane ? { climb: lane.state, ...(lane.order !== undefined ? { order: lane.order } : {}), ...(lane.plan !== undefined ? { plan: lane.plan } : {}) } : {}),
      };
    });
}
