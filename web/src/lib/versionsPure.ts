// The reading of the versions that needs no words: what a broker runs at a date, the count, the mix and where it starts. Pure.
import type { BrokerVersions, VersionSpan, Versions } from './api';

/** The label of a span: the fix when the agent gave it, else the line; empty when not known. */
export const labelOf = (s: Pick<VersionSpan, 'line' | 'patch'>): string => s.patch || s.line || '';

/** "3.10" after "3.9": numbers compared part by part. */
export function compareLabels(a: string, b: string): number {
  const pa = a.split('.').map(Number);
  const pb = b.split('.').map(Number);
  for (let i = 0; i < Math.max(pa.length, pb.length); i++) {
    const d = (pa[i] ?? 0) - (pb[i] ?? 0);
    if (d) return d;
  }
  return 0;
}

export type Standing = { kind: 'version'; label: string } | { kind: 'down' } | { kind: 'unread' };

/** The span of a broker holding at a date (`ms`), the last one read before it. */
export function spanAt(b: BrokerVersions, ms: number): VersionSpan | undefined {
  return (b.spans ?? []).find((s) => s.from <= ms && (s.to === 0 || ms < s.to));
}
export const isDown = (b: BrokerVersions, ms: number): boolean => (b.stops ?? []).some((s) => s.from <= ms && (s.to === 0 || ms < s.to));

/** What a broker is at a date: away, running a version, or never read (never a version guessed). */
export function standingAt(b: BrokerVersions, ms: number): Standing {
  if (isDown(b, ms)) return { kind: 'down' };
  const label = spanAt(b, ms) ? labelOf(spanAt(b, ms)!) : '';
  return label ? { kind: 'version', label } : { kind: 'unread' };
}

/** The version a broker last ran, even when it is away now (a stop does not erase it). */
export function lastLabel(b: BrokerVersions): string {
  const s = b.spans ?? [];
  return s.length ? labelOf(s[s.length - 1]!) : '';
}

export interface Tally {
  /** The versions read, newest first, with how many brokers run each. */
  versions: { label: string; n: number }[];
  down: number;
  unread: number;
  /** The rule of the alert: two lines, or two fixes, known at once ("3.9" and "3.9.2" are one line). */
  mixed: boolean;
  /** The start of the mix, as the server worked it out (the rule of the alert: stops included); with `atLeast`, no moment without it was read before. */
  since: number;
  atLeast: boolean;
  /** Without a mix, several labels of one line (« 3.9.2 » and « 3.9 »): the common line and how many brokers have no fix read. */
  line: string;
  unknownFix: number;
}

/** Two lines, or two known fixes, among the brokers that run (away or never read ones do not count) at a date. */
export function mixedAt(v: Versions, ms: number): boolean {
  const lines = new Set<string>();
  const patches = new Set<string>();
  for (const b of v.brokers ?? []) {
    const s = isDown(b, ms) ? undefined : spanAt(b, ms);
    if (!s?.line) continue;
    lines.add(s.line);
    if (s.patch) patches.add(s.patch);
  }
  return lines.size > 1 || patches.size > 1;
}

export function tally(v: Versions, now: number): Tally {
  const by = new Map<string, number>();
  let down = 0;
  let unread = 0;
  for (const b of v.brokers ?? []) {
    const st = standingAt(b, now);
    if (st.kind === 'down') down++;
    else if (st.kind === 'unread') unread++;
    else by.set(st.label, (by.get(st.label) ?? 0) + 1);
  }
  const versions = [...by].map(([label, n]) => ({ label, n })).sort((a, b) => compareLabels(b.label, a.label));
  const mixed = mixedAt(v, now);
  // The start is the server's, never worked out here: the alert and the screen cannot differ.
  const since = mixed ? v.mixed_since || now : now;
  const atLeast = mixed && !!v.mixed_at_least;
  const newest = versions[0]?.label ?? '';
  const unknownFix = !mixed && versions.length > 1 ? versions.filter((x) => x.label !== newest).reduce((n, x) => n + x.n, 0) : 0;
  const line = newest.split('.').slice(0, 2).join('.');
  return { versions, down, unread, mixed, since, atLeast, line, unknownFix };
}

/** The rank of a label among those read (0 = the newest), for the colour of a block. */
export const rankOf = (t0: Tally, label: string): number => Math.max(0, t0.versions.findIndex((x) => x.label === label));

const MIXED_ALERT_MS = 24 * 3600_000;
/** The sentence of « since »: « depuis au moins » at the first reading of Koncierge, and the alert said once 24 hours are over. */
export function sinceKey(t0: Tally, now: number, upgrade = false): string {
  // During a declared version_upgrade the server holds the alert back: the mix is expected, and nothing is said of the 24 hours.
  if (upgrade) return `versions.since.declared${t0.atLeast ? '.atleast' : ''}`;
  return `versions.since${now - t0.since >= MIXED_ALERT_MS ? '.late' : ''}${t0.atLeast ? '.atleast' : ''}`;
}

/** The key of the sentence that says where the quorum stands in the verdict of a restart (`ready.quorum`): « out of subject » when it is not at stake. */
export const quorumSubKey = (quorum: 'kept' | 'lost' | 'unknown' | 'not_applicable' | undefined): string =>
  quorum === 'lost' ? 'ready.sub.no_quorum' : quorum === 'kept' ? 'ready.sub.yes' : 'ready.sub.yes.noquorum';
/** The colour class of a version by its rank (0 = the newest): four distinct ones, the older ones share the last. */
export const rankClass = (rank: number): string => `r${Math.min(Math.max(rank, 0), 3)}`;

export interface Seg {
  from: number;
  to: number;
  st: Standing;
  /** A stop whose departure is not read: « at the earliest from » (never since). */
  early?: boolean;
}
const stoppedAt = (b: BrokerVersions, ms: number) => (b.stops ?? []).filter((x) => x.from <= ms && (x.to === 0 || ms < x.to));
const sameStanding = (a: Standing, b: Standing): boolean => a.kind === b.kind && (a.kind !== 'version' || a.label === (b as { label: string }).label);

/** The dates where something changes for these brokers, in a period. */
function cutsOf(bs: BrokerVersions[], from: number, to: number): number[] {
  const cuts = new Set<number>([from, to]);
  for (const b of bs) for (const s of [...(b.spans ?? []), ...(b.stops ?? [])]) [s.from, s.to].forEach((x) => x > from && x < to && cuts.add(x));
  return [...cuts].sort((a, b) => a - b);
}

/** The stretches of a machine (its brokers together) over a period: away when all are, else the first version read; « early » only when every broker is away from a departure not read. */
export function segmentsOf(bs: BrokerVersions[], from: number, to: number): Seg[] {
  const at = cutsOf(bs, from, to);
  const out: Seg[] = [];
  for (let i = 0; i + 1 < at.length; i++) {
    const mid = (at[i]! + at[i + 1]!) / 2;
    let st: Standing = { kind: 'unread' };
    if (bs.length && bs.every((b) => isDown(b, mid))) st = { kind: 'down' };
    else {
      for (const b of bs) {
        const l = isDown(b, mid) ? '' : spanAt(b, mid) ? labelOf(spanAt(b, mid)!) : '';
        if (l) { st = { kind: 'version', label: l }; break; }
      }
    }
    const early = st.kind === 'down' && bs.every((b) => stoppedAt(b, mid).every((x) => x.early));
    const last = out[out.length - 1];
    if (last && sameStanding(last.st, st) && !!last.early === early) last.to = at[i + 1]!;
    else out.push({ from: at[i]!, to: at[i + 1]!, st, early });
  }
  return out;
}

/** The brokers of a machine are not in the same state at some moment of the period (one away, one lost, one not read, two versions): the machine is unfolded by broker. */
export function statesDiffer(bs: BrokerVersions[], from: number, to: number): boolean {
  if (bs.length < 2) return false;
  const at = cutsOf(bs, from, to);
  for (let i = 0; i + 1 < at.length; i++) {
    const mid = (at[i]! + at[i + 1]!) / 2;
    const first = standingAt(bs[0]!, mid);
    if (bs.some((b) => !sameStanding(standingAt(b, mid), first))) return true;
  }
  return false;
}
