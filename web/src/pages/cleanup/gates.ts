// The three gates an object goes through, what holds it, and how thick its ribbon is. Pure: no words are written here, only their keys.
// A gate that is not known holds the object, and nothing but a candidate of the server can be ticked.
import type { PollStatus } from '../../lib/poll.svelte';
import type { CleanupCandidate, CleanupFamily, CleanupGate, CleanupReport } from '../../lib/api/cleanup';
import type { Picked } from '../../lib/menage.ts';
import { objectKey } from './address.ts';

export const GATES = ['read', 'written', 'used'] as const;
export type GateName = (typeof GATES)[number];

/** The gates that mean something for a kind: a group is not written, an ACL only has what depends on it. */
const MEANT: Record<CleanupCandidate['kind'], readonly GateName[]> = { topic: GATES, group: ['read', 'used'], acl: ['used'] };

export interface Gate {
  name: GateName;
  /** `none`: the gate has no meaning for this kind. */
  state: CleanupGate['state'] | 'none';
  gate?: CleanupGate;
}

export function gatesOf(c: Pick<CleanupCandidate, 'kind' | 'gates'>): Gate[] {
  return GATES.map((name) => {
    if (!MEANT[c.kind].includes(name)) return { name, state: 'none' };
    const gate = c.gates?.[name];
    // A gate that should be there and is not is not known.
    return { name, state: gate?.state ?? 'unknown', gate };
  });
}

export interface Item {
  key: string;
  object: CleanupCandidate;
  gates: Gate[];
  /** The first gate that stops it; absent when all let it through. */
  stop?: Gate;
  /** A candidate of the server that every gate lets through: the only one that can be ticked. */
  ready: boolean;
}

/** The candidates then the held objects, as the server orders each. */
export function items(r: Pick<CleanupReport, 'candidates' | 'held'>): Item[] {
  const of = (object: CleanupCandidate, candidate: boolean): Item => {
    const gates = gatesOf(object);
    const stop = gates.find((g) => g.state === 'held' || g.state === 'unknown');
    return { key: objectKey(object), object, gates, stop, ready: candidate && !stop };
  };
  return [...r.candidates.map((c) => of(c, true)), ...(r.held ?? []).map((c) => of(c, false))];
}

const CODES = {
  held: ['members', 'active', 'reader', 'new', 'written', 'compacted', 'connector', 'replay', 'critical', 'deleted'],
  unknown: ['readers', 'reader', 'group', 'offsets', 'policy', 'write_date', 'first_seen', 'observation', 'connect', 'connector', 'replay', 'critical'],
};
/** The causes whose sentence names something. */
const NAMED = ['reader', 'connector', 'replay', 'deleted', 'connect'];

export interface Why {
  key: string;
  vars: Record<string, string>;
}

/** What stops a gate, as a key of the catalogue. A code this screen does not know is still said, by its own words. */
export function why(gate: CleanupGate | undefined): Why {
  const state = gate?.state === 'held' ? 'held' : 'unknown';
  const code = gate?.code ?? '';
  if (!code) return { key: `cls.why.${state}`, vars: {} };
  if (!CODES[state].includes(code)) return { key: `cls.why.${state}.other`, vars: { code: code.replaceAll('_', ' ') } };
  const named = NAMED.includes(code) && !!gate?.name;
  return { key: `cls.why.${state}.${code}${named ? '.named' : ''}`, vars: named ? { name: gate!.name! } : {} };
}

/** More lines than this and a line is a family. */
export const CROWD = 40;

/** The thickness of the ribbon of an object, by the disk it takes; thin when that is not known. */
export const thickness = (bytes: number | undefined, most: number, height: number): number =>
  bytes && most > 0 ? 3 + Math.max(0, Math.min(32, height - 16)) * Math.sqrt(bytes / most) : 3;

/** The ribbon of a family: the part of its objects that reaches each gate, and the part that goes through all of them. */
export function familyRibbon(f: Pick<CleanupFamily, 'count' | 'held' | 'ready'>): { reaching: number[]; through: number } {
  let left = f.count;
  const reaching = f.held.map((h) => {
    const here = f.count ? left / f.count : 0;
    left -= h;
    return here;
  });
  return { reaching, through: f.count ? f.ready / f.count : 0 };
}

/** Why a ticked object lost its tick at a new reading: held again, not known any more, or no longer in the report. */
export interface Dropped {
  key: string;
  name: string;
  why: 'useful' | 'unknown' | 'gone';
  gate?: CleanupGate;
}

export function dropped(picked: Iterable<string>, listed: readonly Item[], kept: readonly { name: string }[]): Dropped[] {
  const out: Dropped[] = [];
  for (const key of picked) {
    const i = listed.find((x) => x.key === key);
    if (i?.ready) continue;
    if (i) out.push({ key, name: i.object.name, why: i.stop?.state === 'unknown' ? 'unknown' : 'useful', gate: i.stop?.gate });
    else {
      const name = key.slice(key.indexOf(':') + 1);
      // A topic listed among the ones that still serve is useful again; anything else is only no longer proposed.
      out.push({ key, name, why: key.startsWith('topic:') && kept.some((k) => k.name === name) ? 'useful' : 'gone' });
    }
  }
  return out;
}

/** What can be ticked: a candidate, and for a rule only where the security of the cluster is open to the person. */
export const tickable = (i: Item, security: boolean): boolean => i.ready && (i.object.kind !== 'acl' || security);

/** What the column says with nothing ticked: how to tick where a box exists, else why there is none. */
export function tickHint(listed: readonly Item[], security: boolean, asked: { has(key: string): boolean; get?(key: string): { unread?: boolean } | undefined }, tooShort: boolean) {
  const open = listed.filter((i) => tickable(i, security));
  if (open.some((i) => !asked.has(i.key))) return 'menage.sel.empty' as const;
  if (tooShort) return 'menage.sel.none.early' as const;
  if (open.length) return open.some((i) => asked.get?.(i.key)?.unread) ? ('menage.sel.none.unopened' as const) : ('menage.sel.none.asked' as const);
  if (listed.some((i) => i.ready)) return 'cls.pick.acl.shut' as const;
  if (listed.some((i) => i.stop?.state === 'unknown')) return 'menage.sel.none.unread' as const;
  return listed.length ? ('menage.sel.none.held' as const) : ('menage.sel.none' as const);
}

/** The ticked rules, found by their seven fields: their place in the reading changes. */
export function pickedAcls(listed: readonly Item[], selected: ReadonlySet<string>): Picked[] {
  return listed.flatMap((i) => {
    const c = i.object;
    if (c.kind !== 'acl' || !c.acl || !i.ready || !selected.has(i.key)) return [];
    const at = c.since ? Date.parse(c.since) : undefined;
    return [{ key: i.key, kind: 'acl' as const, name: c.name, acl: c.acl, reason: c.reason, since: at }];
  });
}

/** « Nothing to delete » is only true when nothing is proposed, nothing is held and every consumer group was read. */
export const allServes = (r: Pick<CleanupReport, 'candidates' | 'held_total' | 'context'>): boolean =>
  !r.candidates.length && !r.held_total && !r.context.groups_incomplete && !r.context.too_short;

/** What the outcome of the drawing says: a size only when there is one, never « 0 » for a size that was not read. */
export function given(going: number, freed: number, unsized: number): 'size' | 'none' | 'unread' | 'count' {
  if (!going) return 'none';
  if (freed > 0) return 'size';
  return unsized ? 'unread' : 'count';
}

export const familyOf = (listed: readonly Item[], f: Pick<CleanupFamily, 'kind' | 'name'>): Item[] =>
  listed.filter((i) => i.object.kind === f.kind && (i.object.family ?? '') === f.name);

/** What « Prepare n deletions » ticks: only what can be ticked and has no request yet (`asked`), or a second one would be made. It sends nothing. */
export const familyKeys = (listed: readonly Item[], f: Pick<CleanupFamily, 'kind' | 'name'>, security: boolean, asked: { has(key: string): boolean } = new Set<string>()): string[] =>
  familyOf(listed, f).filter((i) => tickable(i, security) && !asked.has(i.key)).map((i) => i.key);

export interface FamilyLine extends CleanupFamily {
  key: string;
  /** More than one: the small families folded into one line. */
  folded: number;
}

/** The lines of a crowd: by kind, what gives the most back first, the smallest topics folded so that the drawing holds. */
export function familyLines(families: readonly CleanupFamily[], most: number): FamilyLine[] {
  return (['topic', 'group', 'acl'] as const).flatMap((kind) => {
    const all = families.filter((f) => f.kind === kind).sort((a, b) => b.ready_bytes - a.ready_bytes || b.ready - a.ready || b.count - a.count || a.name.localeCompare(b.name));
    const max = kind === 'topic' ? most : 3;
    const line = (f: CleanupFamily): FamilyLine => ({ ...f, key: `${kind}:${f.name}`, folded: 1 });
    if (all.length <= max) return all.map(line);
    const rest = all.slice(max - 1).reduce<FamilyLine>(
      (a, f) => ({ ...a, count: a.count + f.count, ready: a.ready + f.ready, held: a.held.map((h, i) => h + f.held[i]), bytes: a.bytes + f.bytes, ready_bytes: a.ready_bytes + f.ready_bytes, partitions: a.partitions + f.partitions, folded: a.folded + 1 }),
      { kind, name: '', key: `${kind}:…`, count: 0, ready: 0, held: [0, 0, 0], bytes: 0, ready_bytes: 0, partitions: 0, folded: 0 },
    );
    return [...all.slice(0, max - 1).map(line), rest];
  });
}

/** The last sign of life of an object, Unix ms: its last activity, else the date of what holds it, else « silent for at least n days ». */
export function lastSign(c: CleanupCandidate, readAt: number): { at?: number; atLeast?: boolean } {
  const at = c.since ? Date.parse(c.since) : (c.gates?.written?.at ?? c.gates?.read?.at);
  if (at !== undefined && !Number.isNaN(at)) return { at };
  return c.since_at_least_days === undefined ? {} : { at: readAt - c.since_at_least_days * 86_400_000, atLeast: true };
}

/** The report on screen is not the one of now: any reading that did not succeed, a restarted server that has not read yet included. */
export const outOfDate = (status: PollStatus): boolean => status !== 'ok' && status !== 'idle';
