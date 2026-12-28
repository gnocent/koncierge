// The position of a reading as the address of the screen says it: what the form shows, what a reading asks, what the
// links carry. A move writes the address; the reader (see reader.svelte.ts) reads what it says.
import { router } from '../router.svelte';
import type { ReadRequest } from './reader.svelte';

/** The caps of a reading, in messages (the server takes any number from 1 to 1,000). */
export const CAPS = [100, 500, 1000] as const;

/** The N of « Les derniers » (the server takes 1 to 1,000). */
export const LASTS = [50, 100, 500, 1000] as const;

/** The partitions that a reading of the last messages of every partition goes over at most (the server's limit). */
export const MAX_LAST_PARTITIONS = 1000;

/** What a reading reads: the last messages, from a date, at an offset (around it, or from it on), or the new ones as they are written. */
export type Mode = 'last' | 'date' | 'offset' | 'tail';


export interface Address {
  /** A partition, or none (`all` is `everyPart`). */
  partition: number | undefined;
  /** The reading of every partition, which only the person chooses. */
  everyPart: boolean;
  /** A subset of the partitions, `5,8-15`, as `partsOf` writes it: read merged by date, so `everyPart` is set with it, and it never reads by itself. */
  parts?: string;
  placed: boolean;
  /** Where the last page of a reading of every partition stopped: opaque, the server says it and takes it back. */
  cursor: string | undefined;
  offset: number | undefined;
  from: number | undefined;
  /** `from=-PT15M`: a duration back from now, counted at « Lire » (the browser resolves it; the reading then asks the date). */
  fromSpan: string | undefined;
  until: number | undefined;
  /** The end of a window in offsets, excluded: the continuation of a reading around an offset. */
  untilOffset: number | undefined;
  /** A reading around an offset: `aroundBefore` messages before it, it, and `aroundAfter` after it. */
  around: number | undefined;
  aroundBefore: number;
  aroundAfter: number;
  key: string;
  value: string;
  group: string | undefined;
  header: string;
  field: string;
  /** A text that a value of a field of the decoded value holds, names left out (`value` looks at the text as shown). */
  decoded: string;
  /** The blocks that the five older filters do not say: the JSON of `where`, or nothing. */
  where: string;
  filtered: boolean;
  /** How many messages a reading holds at most: 100 unless the address says 500 or 1,000. */
  limit: number;
  /** The N of « Les derniers » (50, 100, 500 or 1,000), when the address says it. */
  last: number | undefined;
  /** The format that the keys are read in (`key_as`), none for auto: not a filter, it does not count in `filtered`. */
  keyAs: string;
  /** The decoding forced on the values (`value_as`), none for the registry's own: not a filter either. */
  valueAs: string;
  /** The context of the schema registry that the identifiers follow (`schema_context`), none for the default one: not a filter either. */
  schemaContext: string;
  /** The follow of the new messages is the mode (`tail=1`): the form says so, and nothing is followed until the person starts it. */
  tail: boolean;
  /** `wait=1`: a link (the flow) that places the reading and asks for none: the form is filled and « Lire » reads. */
  wait: boolean;
}

/** What an address says of the filters and the cap, as the address writes it. */
const carry = (a: Address) => ({ key: a.key || null, value: a.value || null, header: a.header || null, field: a.field || null, decoded: a.decoded || null, where: a.where || null, key_as: a.keyAs || null, value_as: a.valueAs || null, schema_context: a.schemaContext || null, limit: a.limit === CAPS[0] ? null : a.limit });

/**
 * A list of partitions and ranges, `8,9,5` or `5,8-15`, in order and drawn tight, without unrolling a range; none for a single number (that is
 * `partition`) or for anything else. A subset of one partition stays a range (`3-3`), which is what keeps it read as a subset.
 */
export function partsOf(v: string | null | undefined): string | undefined {
  if (!v || !/[,-]/.test(v)) return undefined;
  const ranges: [number, number][] = [];
  for (const item of v.split(',')) {
    const m = /^(\d{1,10})(?:-(\d{1,10}))?$/.exec(item);
    const from = Number(m?.[1]);
    const to = Number(m?.[2] ?? m?.[1]);
    if (!m || from > to || to > 0x7fffffff) return undefined;
    ranges.push([from, to]);
  }
  ranges.sort((a, b) => a[0] - b[0]);
  const tight = [ranges[0]];
  for (const [from, to] of ranges.slice(1)) {
    const last = tight[tight.length - 1];
    if (from <= last[1] + 1) last[1] = Math.max(last[1], to);
    else tight.push([from, to]);
  }
  if (tight.length === 1 && tight[0][0] === tight[0][1]) return `${tight[0][0]}-${tight[0][0]}`;
  return tight.map(([from, to]) => (from === to ? `${from}` : `${from}-${to}`)).join(',');
}

/** A duration back from now as the address writes it (`-PT15M`, `-P1DT2H`): its length in ms, or none for anything else. */
export function spanMs(v: string | null | undefined): number | undefined {
  const m = /^-P(?:(\d+)D)?(?:T(?:(\d+)H)?(?:(\d+)M)?(?:(\d+)S)?)?$/.exec(v ?? '');
  if (!m || (v ?? '').endsWith('T') || m.slice(1).every((x) => x === undefined)) return undefined;
  const [d, h, mi, sec] = m.slice(1).map((x) => Number(x ?? 0));
  const ms = (((d * 24 + h) * 60 + mi) * 60 + sec) * 1000;
  return ms > 0 ? ms : undefined;
}

/** A new position: the window of dates goes unless the move keeps it (the pages of a window do). */
export function go(p: number, o: number | undefined, extra: Record<string, string | number | null> = {}) {
  router.set({ partition: p, offset: o ?? null, from: null, until: null, until_offset: null, around: null, before: null, after: null, cursor: null, last: null, tail: null, wait: null, ...extra }, false);
}

/**
 * The page before or after, in the same window. After a reading around an offset, the pages go on to its end: the window is `after` past the offset.
 * `a` is the reading that was made (see `addressOfRequest`), not the form: the filters and the cap it was made with are written again.
 */
export const goOn = (a: Address, p: number, o: number | undefined) => go(p, o, { until: a.until ?? null, until_offset: a.around !== undefined ? a.around + a.aroundAfter + 1 : (a.untilOffset ?? null), ...carry(a) });

/**
 * The reading that was made, written to the address again with a change, and nothing read: the form then says that reading, changed, and
 * « Lire » reads it. What a button of the result offers to change (a filter block less, a window of dates) goes through it.
 */
export function restate(a: Address, change: Record<string, string | number | null>) {
  router.set(
    {
      partition: a.parts ?? (a.everyPart ? 'all' : (a.partition ?? null)),
      cursor: null,
      offset: a.offset ?? null,
      until_offset: a.untilOffset ?? null,
      from: a.fromSpan ?? a.from ?? null,
      until: a.until ?? null,
      around: a.around ?? null,
      before: a.around !== undefined && a.aroundBefore !== 10 ? a.aroundBefore : null,
      after: a.around !== undefined && a.aroundAfter !== 40 ? a.aroundAfter : null,
      last: a.last ?? null,
      tail: null,
      wait: null,
      ...carry(a),
      ...change,
    },
    false,
  );
}

/** The next page of a reading of every partition, from the cursor that its last page gave: the reading that was made, whole. */
export function goOnAll(a: Address, cursor: string) {
  router.set({ partition: a.parts ?? 'all', cursor, offset: null, until_offset: null, around: null, before: null, after: null, tail: null, wait: null, from: a.from ?? null, until: a.until ?? null, last: a.last ?? null, ...carry(a) }, false);
}

/** « Continuer » of a reading made: its own dates and filters, never those of the sentence. */
export function goOnRead(r: ReadRequest, group: string | undefined, next: { cursor: string } | { offset: number }) {
  const a = addressOfRequest(r, group);
  if ('cursor' in next) goOnAll(a, next.cursor);
  else goOn(a, r.partition as number, next.offset);
}

/** An address with no condition: what reading around a message asks, or its neighbours would be left out. */
export const NO_FILTER = { key: null, value: null, header: null, field: null, decoded: null, where: null };

export const readAround = (p: number, offset: number) => go(p, undefined, { ...NO_FILTER, around: offset });

/** The address that says a reading that was made: what the result shows follows it, whatever the form says since. */
export function addressOfRequest(r: ReadRequest, group: string | undefined): Address {
  return {
    partition: r.partition === 'all' ? undefined : r.partition,
    everyPart: r.partition === 'all',
    parts: r.parts,
    placed: true,
    cursor: r.cursor,
    offset: r.offset,
    from: r.from,
    fromSpan: r.span,
    until: r.until,
    untilOffset: r.untilOffset,
    around: r.around,
    aroundBefore: r.before ?? 10,
    aroundAfter: r.after ?? 40,
    key: r.key,
    value: r.value,
    group,
    header: r.header,
    field: r.field,
    decoded: r.decoded,
    where: r.where ?? '',
    keyAs: r.keyAs ?? '',
    valueAs: r.valueAs ?? '',
    schemaContext: r.schemaContext ?? '',
    filtered: !!(r.key || r.value || r.header || r.field || r.decoded || r.where),
    limit: r.limit,
    last: r.last,
    tail: false,
    wait: false,
  };
}

/**
 * Whether an address that was opened (a link, the Back button, a move of the screen) reads by itself. A reading is
 * the person's act: only an address that says exactly where to read, a partition and an offset (or a message to read
 * around), with no filter, does it. One that says a partition alone, every partition (« Toutes »), a window of dates
 * or a filter fills the form and waits for « Lire ». The gestures that read (« Lire », « Suivant », « Continuer », the strip) read by
 * themselves, whatever the address says.
 */
export function readsOnOpen(a: Address): boolean {
  if (a.tail || a.wait || a.everyPart || a.partition === undefined) return false;
  // The last N, a cursor, dates or a filter are each another reading than a partition and an offset: the address fills the form and waits.
  if (a.last !== undefined || a.cursor !== undefined || a.from !== undefined || a.fromSpan !== undefined || a.until !== undefined || a.filtered) return false;
  return a.offset !== undefined || a.around !== undefined;
}

/** The mode that an address says, or none when it says no position at all. */
export function modeOfAddress(a: Address): Mode | undefined {
  if (a.tail) return 'tail';
  if (a.around !== undefined || a.offset !== undefined || a.untilOffset !== undefined) return 'offset';
  if (a.from !== undefined || a.fromSpan !== undefined || a.until !== undefined) return 'date';
  return a.last !== undefined ? 'last' : undefined;
}
