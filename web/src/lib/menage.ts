// What the cleanup screen draws, prepared from the report of the server: pure, the date of the reading comes from the report
// itself (never from the clock), the texts come from the catalogue.
import type { CleanupCandidate, CleanupReason, CleanupReport } from './api/cleanup';

const DAY = 86_400_000;

/** The reasons of a topic, in the order of the legend; a group has its own. */
export const TOPIC_REASONS: CleanupReason[] = ['never_written', 'empty', 'idle', 'no_reader'];
export const REASONS: CleanupReason[] = [...TOPIC_REASONS, 'no_members'];

export type MenageState =
  /** Objects are proposed. */
  | 'ok'
  /** Every topic was written and read recently and every group has members. */
  | 'nothing'
  /** Koncierge watches the cluster for less than the delay: nothing is proposed. */
  | 'tooShort';

export interface Cell {
  name: string;
  bytes: number;
  partitions: number;
  /** A topic that no longer serves: false for a topic kept (grey). */
  candidate: boolean;
  reason?: CleanupReason;
  /** The last write, epoch ms; absent when none was seen. */
  since?: number;
  /** When no write was seen: the days that Koncierge watches the cluster. */
  atLeastDays?: number;
}

/** A topic out of the map: no bytes (`noBytes`, the size is 0) or a size that was not read (`unread`). */
export interface Aside extends Omit<Cell, 'bytes'> {
  bytes?: number;
}

export interface GroupPill {
  name: string;
  reason: CleanupReason;
  partitions: number;
  since?: number;
  atLeastDays?: number;
  /** When Kafka erases the offsets of this group by itself (epoch ms): `since` plus the retention of the offsets; absent when one of the two is unknown. */
  offsetsErasedAt?: number;
}

export interface Menage {
  state: MenageState;
  /** The map: topics with a size above 0, candidates first only by their size (the largest first, then by name). */
  cells: Cell[];
  /** « Sans octets » : the size is 0. */
  noBytes: Aside[];
  /** « Taille non lue : hors de la carte et du total » : the size is absent. */
  unread: Aside[];
  groups: GroupPill[];
  /** The groups were not judged: the reading of the groups is incomplete. */
  groupsUnjudged: boolean;
  /** The reasons that the reading leaves unjudged (the one that needs the groups). */
  unjudgedReasons: CleanupReason[];
  /** Bytes of the candidates whose size is known. */
  recoverableBytes: number;
  /** Share of the bytes of the cluster, 0 to 1; absent when the cluster holds no known size. */
  recoverableShare?: number;
  /** Candidate topics whose size was not read: not in the bytes. */
  recoverableUnreadTopics: number;
  /** Bytes of the cluster, replicas included; 0 when no size is known. */
  clusterBytes: number;
  topics: number;
  topicsTotal: number;
  /** Partitions of the candidate topics only: the ones of the groups are not partitions given back. */
  partitions: number;
  partitionsTotal: number;
  groupsCount: number;
  groupsTotal: number;
  /** Candidates by reason, for the legend; the reasons without any are 0. */
  byReason: Record<CleanupReason, number>;
  /** Topics that are not candidates. */
  keeps: number;
  /** The day when the delay can be judged (epoch ms), when the state is `tooShort`. */
  judgeableFrom?: number;
  observedDays?: number;
  idleDays: number;
  collectedAt: number;
}

const ms = (iso?: string): number | undefined => {
  if (!iso) return undefined;
  const t = Date.parse(iso);
  return Number.isNaN(t) ? undefined : t;
};

/** When Kafka erases the offsets of a group that has no member since `since`: `since` plus the retention of the offsets. */
export function offsetsErasedAt(since: string | undefined, retentionMinutes: number | undefined): number | undefined {
  const s = ms(since);
  if (s === undefined || !retentionMinutes || retentionMinutes <= 0) return undefined;
  return s + retentionMinutes * 60_000;
}

/** The observation is shorter than the delay: only when the days observed are known. */
export const historyTooShort = (observedDays: number | undefined, idleDays: number): boolean => observedDays !== undefined && observedDays < idleDays;

const cellOf = (c: CleanupCandidate): Cell => ({
  name: c.name,
  bytes: c.bytes ?? 0,
  partitions: c.partitions,
  candidate: true,
  reason: c.reason,
  since: ms(c.since),
  atLeastDays: c.since_at_least_days,
});

/** Prepares the screen from the report and the delay asked (`idleDays`). */
export function prepare(r: CleanupReport, idleDays: number): Menage {
  const ctx = r.context;
  const collectedAt = ms(ctx.collected_at) ?? 0;
  const tooShort = historyTooShort(ctx.observed_days, idleDays);
  // A reading too short proposes nothing: the map stays, all grey.
  const candidates = tooShort ? [] : r.candidates;
  const topics = candidates.filter((c) => c.kind === 'topic');
  // Too short: the topics that the server lists stay on the map, grey.
  const drawn = r.candidates.filter((c) => c.kind === 'topic');
  const groups = candidates.filter((c) => c.kind === 'group');

  const entries: { topic: Aside; hasBytes: boolean; unread: boolean }[] = [
    ...drawn.map((c) => ({ topic: { ...cellOf(c), bytes: c.bytes, candidate: !tooShort, reason: tooShort ? undefined : c.reason } as Aside, hasBytes: c.bytes !== undefined && c.bytes > 0, unread: c.bytes === undefined })),
    ...r.kept.map((k) => ({
      topic: { name: k.name, bytes: k.bytes, partitions: k.partitions, candidate: false } as Aside,
      hasBytes: k.bytes !== undefined && k.bytes > 0,
      unread: k.bytes === undefined,
    })),
  ];
  const bySize = (a: { bytes?: number; name: string }, b: { bytes?: number; name: string }) => (b.bytes ?? 0) - (a.bytes ?? 0) || a.name.localeCompare(b.name);
  const cells = entries.filter((e) => e.hasBytes).map((e) => e.topic as Cell).sort(bySize);
  const noBytes = entries.filter((e) => !e.hasBytes && !e.unread).map((e) => e.topic).sort(bySize);
  const unread = entries.filter((e) => e.unread).map((e) => e.topic).sort(bySize);

  const byReason = Object.fromEntries(REASONS.map((x) => [x, 0])) as Record<CleanupReason, number>;
  for (const c of candidates) byReason[c.reason]++;

  const recoverableBytes = topics.reduce((n, c) => n + (c.bytes ?? 0), 0) + groups.reduce((n, c) => n + (c.bytes ?? 0), 0);
  const unreadTopics = topics.filter((c) => c.bytes === undefined).length;

  let state: MenageState = 'ok';
  if (tooShort) state = 'tooShort';
  else if (candidates.length === 0) state = 'nothing';

  const m: Menage = {
    state,
    cells,
    noBytes,
    unread,
    groups: groups.map((g) => ({
      name: g.name,
      reason: g.reason,
      partitions: g.partitions,
      since: ms(g.since),
      atLeastDays: g.since_at_least_days,
      offsetsErasedAt: offsetsErasedAt(g.since, ctx.offsets_retention_minutes),
    })),
    groupsUnjudged: ctx.groups_incomplete,
    unjudgedReasons: ctx.groups_incomplete ? ['no_reader', 'no_members'] : [],
    recoverableBytes,
    recoverableShare: ctx.cluster_bytes > 0 ? recoverableBytes / ctx.cluster_bytes : undefined,
    recoverableUnreadTopics: unreadTopics,
    clusterBytes: ctx.cluster_bytes,
    topics: topics.length,
    topicsTotal: ctx.topics_total,
    partitions: topics.reduce((n, c) => n + c.partitions, 0),
    partitionsTotal: ctx.topics_partitions,
    groupsCount: groups.length,
    groupsTotal: ctx.groups_total,
    byReason,
    keeps: Math.max(0, ctx.topics_total - topics.length),
    observedDays: ctx.observed_days,
    idleDays,
    collectedAt,
  };
  if (tooShort && ctx.observed_days !== undefined) m.judgeableFrom = collectedAt + (idleDays - ctx.observed_days) * DAY;
  return m;
}

// --- the selection --------------------------------------------------------------------------------

/** One object that is checked, as the column of the selection lists it. */
export interface Picked {
  /** `topic:name` or `group:name`, as the page keeps it. */
  key: string;
  kind: 'topic' | 'group';
  name: string;
  reason: CleanupReason;
  /** Topics only: a group gives no disk back here. Absent when the size was not read. */
  bytes?: number;
  /** Topics only. */
  partitions?: number;
  since?: number;
  atLeastDays?: number;
  /** Groups only: when Kafka erases the offsets by itself. */
  offsetsErasedAt?: number;
}

/** The checked objects in the order of the screen: the topics (the map by size, then the asides), then the groups. Keys that match nothing are left out. */
export function pickedItems(m: Menage, keys: ReadonlySet<string>): Picked[] {
  const out: Picked[] = [];
  for (const c of [...m.cells, ...m.noBytes, ...m.unread]) {
    const key = `topic:${c.name}`;
    if (c.candidate && c.reason && keys.has(key)) out.push({ key, kind: 'topic', name: c.name, reason: c.reason, bytes: c.bytes, partitions: c.partitions, since: c.since, atLeastDays: c.atLeastDays });
  }
  for (const g of m.groups) {
    const key = `group:${g.name}`;
    if (keys.has(key)) out.push({ key, kind: 'group', name: g.name, reason: g.reason, since: g.since, atLeastDays: g.atLeastDays, offsetsErasedAt: g.offsetsErasedAt });
  }
  return out;
}

export interface PickedTotal {
  bytes: number;
  partitions: number;
  topics: number;
  groups: number;
  /** Topics whose size was not read: not in `bytes`. */
  unread: number;
}

export function pickedTotal(items: Picked[]): PickedTotal {
  const t: PickedTotal = { bytes: 0, partitions: 0, topics: 0, groups: 0, unread: 0 };
  for (const i of items) {
    if (i.kind === 'group') {
      t.groups++;
      continue;
    }
    t.topics++;
    t.partitions += i.partitions ?? 0;
    if (i.bytes === undefined) t.unread++;
    else t.bytes += i.bytes;
  }
  return t;
}

/** What became of one object of the preparation: a request waits (`created`), the cluster would have run the deletion at once so nothing was done (`notRequired`), or it was refused. */
export type Outcome = { item: Picked } & ({ state: 'created'; id: number } | { state: 'notRequired' } | { state: 'refused'; message: string });

/** The code that the API gave to an error, without importing the transport. */
const codeOf = (e: unknown): string | undefined => (typeof e === 'object' && e !== null ? (e as { code?: string }).code : undefined);

/**
 * Sends the objects one at a time, in order, and says for each what became of it. `send` makes the request of one object and gives the
 * number of the request created; an error with the code `approval_not_required` is the cluster that would have run it at once; any other
 * error is a refusal (`say` words it) and does not stop the following objects.
 */
export async function submitEach(items: Picked[], send: (item: Picked) => Promise<number>, say: (e: unknown) => string = (e) => (e instanceof Error ? e.message : String(e)), goOn: () => boolean = () => true): Promise<Outcome[]> {
  const out: Outcome[] = [];
  for (const item of items) {
    // The screen left (another cluster, another page): what is left is not sent, nothing is asked where nothing was checked.
    if (!goOn()) break;
    try {
      out.push({ item, state: 'created', id: await send(item) });
    } catch (e) {
      out.push(codeOf(e) === 'approval_not_required' ? { item, state: 'notRequired' } : { item, state: 'refused', message: say(e) });
    }
  }
  return out;
}

/** The keys to uncheck once the objects are sent: the ones for which a request was created. */
export const doneKeys = (outcomes: Outcome[]): string[] => outcomes.filter((o) => o.state === 'created').map((o) => o.item.key);
