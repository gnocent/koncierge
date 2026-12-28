// What a reading has to say above its list: why this partition, what the masking does, what the log no longer holds, what is not JSON.
// Pure: no Svelte, no DOM.
import type { MaskingRule, Message, MessagePage, TopicMasking } from '../../../lib/api/messages';
import type { LogPartition } from '../../../lib/api/messages';
import type { ReadRequest } from '../../../lib/messages/reader.svelte';
import { num } from '../../../lib/format.ts';
import { categoriesOf, hiding } from '../../../lib/masking.ts';
import { fromParams, NO_PARAMS, type Params } from '../../../lib/messages/where.ts';
import { waitingAt } from './readers.ts';
import type { Words } from './top.ts';

/** The offsets read, partition by partition, in the order of the partitions. */
export function offsetRanges(items: Pick<Message, 'partition' | 'offset'>[]): { partition: number; first: number; last: number }[] {
  const by = new Map<number, { partition: number; first: number; last: number }>();
  for (const { partition, offset } of items) {
    const r = by.get(partition);
    if (!r) by.set(partition, { partition, first: offset, last: offset });
    else (r.first = Math.min(r.first, offset)), (r.last = Math.max(r.last, offset));
  }
  return [...by.values()].sort((a, b) => a.partition - b.partition);
}

/** No partition of the reading was left out: each was reached, and none failed. */
const whole = (p: MessagePage) => !p.partitions_failed?.length && !p.incomplete?.length && !p.last?.unread;

/** The reading went to the end of what it was asked: only then can what it lacks be explained by the log. */
const wentThrough = (p: MessagePage) => (p.stopped === 'end' || p.stopped === 'until') && whole(p);

/** What can be said to be read to its end: the partition, every partition, or neither. */
export function readToEnd(made: Pick<ReadRequest, 'partition' | 'parts'>, page: MessagePage): 'one' | 'all' | null {
  if (page.stopped !== 'end') return null;
  if (typeof made.partition === 'number') return 'one';
  return !made.parts && whole(page) ? 'all' : null;
}

/** Where « Précédents » reads from: the cap of the reading made before its start; null when there is nothing before. */
export function backFrom(made: ReadRequest, from: number, start: number | undefined): number | null {
  const placed = made.last === undefined && made.around === undefined && made.until === undefined && made.untilOffset === undefined;
  return placed && start !== undefined && from > start ? Math.max(start, from - made.limit) : null;
}

export interface Note {
  testid: string;
  text: string;
  bulle?: string;
}

/** Whether a condition looks into what a rule hides: only then does the masking say why nothing was found. */
export function searchesHidden(rules: MaskingRule[], filters: Partial<Params>): boolean {
  const { and, or } = fromParams({ ...NO_PARAMS, ...filters });
  const aimed = (root: string) => rules.map((r) => r.field.split('.')).filter((f) => f[0] === root).map((f) => f.slice(1));
  return [...and, ...or].some((b) => {
    const name = b.name.trim();
    if (b.on === 'key' || b.on === 'value') return aimed(b.on).length > 0;
    if (b.on === 'header') return aimed('headers').some((at) => !at.length || at[0] === '*' || at.join('.') === name);
    // A rule on a field, or on what holds it; `*` is any one name.
    const want = name.split('.');
    return b.on === 'field' && aimed('value').some((at) => at.length <= want.length && at.every((s, i) => s === '*' || s === want[i]));
  });
}

export interface Input {
  group?: string;
  /** The partition of the reading made; absent: all of them. */
  partition?: number;
  /** The offset the reading was asked from; absent for a reading by date or of the last ones. */
  askedFrom?: number;
  /** A window of dates that ends was asked. */
  bounded: boolean;
  filtered: boolean;
  /** False: no condition looks into what a rule hides. */
  searches?: boolean;
  /** Every partition, or several of them: their messages are merged by date. */
  merged?: boolean;
  page: MessagePage | null;
  log: LogPartition[];
  masking: TopicMasking | null;
  user: string;
  words: Words;
}

export function notesOf({ group, partition, askedFrom, bounded, filtered, searches = true, merged, page, log, masking, user, words: { t, tn } }: Input): Note[] {
  const out: Note[] = [];
  const add = (testid: string, text: string, bulle?: string) => out.push({ testid, text, ...(bulle ? { bulle } : {}) });
  if (group && partition !== undefined && waitingAt(log, group)?.partition === partition) add('messages-why', t('messages.worst', { p: partition, group }));
  const rules = hiding(masking);
  if (rules.length) {
    if (masking!.unmasked) add('masking-clear', t('masking.clear'), masking!.exempt_by ? t(`masking.clearBy.${masking!.exempt_by}`, { user }) : undefined);
    else {
      add('masking-banner', tn('masking.banner', rules.length, { cats: categoriesOf(rules).join(', ') }));
      if (filtered && searches && page && !page.items?.length) add('masking-no-match', t('masking.noMatch'), t('masking.noMatchHelp'));
      else if (filtered) add('masking-filter-note', t('masking.filterNote'), t('masking.filterWhich'));
    }
  }
  if (!page) return out;
  // Nine messages of 900 kB fill the reading: asking for more of them brings none.
  if (page.stopped === 'bytes' && page.items?.length) add('messages-budget', t('mread.list.bytesStop'));
  const items: Message[] = page.items ?? [];
  if (items.length) {
    const first = Math.min(...items.map((m) => m.offset));
    // Under a filter, how many were kept of how many were gone through.
    if (merged && new Set(items.map((m) => m.partition)).size > 1) add('messages-order', t('mread.list.byDate'), t('messages.allOrder'));
    // The last offsets hold fewer messages than asked where compaction or transactions left holes.
    // A reading cut, or one that took only the end of some partitions, gives fewer for another reason.
    if (!filtered && page.last && !page.last.one_per_partition && wentThrough(page) && page.last.offsets > items.length)
      add('messages-last-note', `${t('messages.last.offsets', { offsets: num(page.last.offsets) })}, ${t('messages.last.messages', { n: num(items.length) })}`, t('messages.last.holes'));
    if (filtered) add('messages-found', tn('messages.found', items.length, { n: num(items.length), scanned: num(page.scanned) }));
    // Above the start of the log, a hole is compaction or a transaction, not retention.
    const starts = log.filter((p) => partition === undefined || p.partition === partition).map((p) => p.start);
    if (!filtered && askedFrom !== undefined && first > askedFrom && starts.length && starts.every((v) => v !== undefined && askedFrom < v)) add('messages-gone', t('messages.gone', { asked: num(askedFrom), first: num(first) }));
    if (page.not_json) add('messages-not-json', tn('messages.notJson', page.not_json, { n: num(page.not_json) }));
  } else if ((bounded || filtered) && partition !== undefined) {
    const start = log.find((p) => p.partition === partition)?.start;
    if (start !== undefined) add('messages-log-start', start === 0 ? t('messages.logStartsAtZero') : t('messages.logStarts', { first: num(start) }));
  }
  return out;
}
