// The right column of the History tab of a broker: the rows of the change chosen, by its type, and what to do. Pure: the words are
// given, no Svelte, no DOM, no clock. Instants in milliseconds.
import type { BrokerChange } from '../../../lib/api/health';
import { bytes, sinceClock } from '../../../lib/format.ts';
import { count, date, endedAt, hour, span, when as since_ } from '../../../lib/groupSay.ts';
import type { Picto } from '../../../lib/pictos';
import { percent, type Words } from './pills.ts';

export type Row = [label: string, value: string, level?: 'warn' | 'bad'];

export const TITLE_OF: Record<BrokerChange['kind'], { picto: Picto; key: `bpast.side.title.${BrokerChange['kind']}` }> = {
  stop: { picto: 'replay', key: 'bpast.side.title.stop' },
  joined: { picto: 'replay', key: 'bpast.side.title.joined' },
  config: { picto: 'configuration', key: 'bpast.side.title.config' },
  moved: { picto: 'copies', key: 'bpast.side.title.moved' },
  isr: { picto: 'caution', key: 'bpast.side.title.isr' },
  dirs: { picto: 'disk', key: 'bpast.side.title.dirs' },
  disk: { picto: 'disk', key: 'bpast.side.title.disk' },
};

/** An author that may not be read is said hidden; no author known is not said. `long`: the period spans days; `now`: its end, whose day is
 *  not said. */
export function rowsOf(c: BrokerChange, { words: { t }, long, now }: { words: Words; long: boolean; now: number }): Row[] {
  const when = (ms: number) => (long ? `${date(ms / 1000)} ${hour(ms / 1000)}` : endedAt(ms / 1000, now / 1000));
  // « Arrêté » is « à 05:02 »; « Depuis » and « Jusqu’à » take the hour alone.
  const bare = (ms: number) => (long ? when(ms) : sinceClock(ms, now));
  const at = (label: Parameters<typeof t>[0], ms: number | undefined, none = t('bpast.top.notMeasured')): Row => [t(label), ms === undefined ? none : (label === 'bpast.side.from' || label === 'bpast.side.to' ? bare : when)(ms)];
  // Begun before the window: its date is the start of the window, its duration a least.
  const since = (): Row => (c.before ? [t('bpast.side.from'), t('bpast.side.earlier', { when: long ? `${date(c.from / 1000)} ${hour(c.from / 1000)}` : since_(c.from / 1000, now / 1000) })] : at('bpast.side.from', c.from));
  const lasted = (ms: number): string => (c.before ? t('bpast.side.moreThan', { d: span(ms / 1000) }) : span(ms / 1000));
  const n = (label: Parameters<typeof t>[0], v: number | undefined): Row[] => (v ? [[t(label), count(v)]] : []);
  // The limit that a reassignment of Koncierge set: its number is told to all, whoever started it.
  const by: Row[] = c.kind === 'config' && c.job ? [[t('bpast.side.by'), t('bpast.side.byJob', { id: c.job })]] : c.by ? [[t('bpast.side.by'), c.by]] : c.by_hidden ? [[t('bpast.side.by'), t('bpast.side.hidden')]] : [];
  switch (c.kind) {
    case 'stop':
      return [
        at('bpast.side.stopped', c.from),
        at('bpast.side.back', c.to, t('bpast.side.notBack')),
        ...(c.how === 'clean' || c.how === 'abrupt' ? [[t('bpast.side.how'), t(c.how === 'clean' ? 'bpast.side.how.controlled' : 'bpast.side.how.abrupt')] as Row] : []),
        at('bpast.side.led', c.led_at),
        at('bpast.side.synced', c.synced_at),
        ...by,
      ];
    case 'joined':
      return [at('bpast.side.arrived', c.from), ...by];
    case 'config':
      return [at('bpast.side.changed', c.from), ...(c.lines ?? []).map((l): Row => [l.key, `${l.old ?? t('bpast.change.notSet')} → ${l.new ?? t('bpast.change.unset')}`]), ...by];
    case 'moved':
      return [
        at('bpast.side.from', c.from),
        at('bpast.side.to', c.to, t('bpast.side.going')),
        ...n('bpast.side.received', c.received),
        ...n('bpast.side.given', c.given),
        ...n('bpast.side.topics', c.topics),
        ...n('bpast.side.batches', c.batches),
        ...(c.bytes ? [[t('bpast.side.size'), bytes(c.bytes)] as Row] : []),
        ...by,
      ];
    case 'isr':
      return [
        since(),
        at('bpast.side.to', c.to, t('bpast.side.going')),
        ...(c.to === undefined ? [] : [[t('bpast.side.lasted'), lasted(c.to - c.from)] as Row]),
        ...(c.partitions_max === undefined ? [] : [[t('bpast.side.most'), count(c.partitions_max), 'warn'] as Row]),
        [t('bpast.side.cause'), t(c.cause ? 'bpast.side.causeStop' : 'bpast.side.causeUnknown')],
      ];
    case 'dirs':
      return [at('bpast.side.changed', c.from), ...(c.dir ? [[t('bpast.side.dir'), c.dir] as Row] : []), ...(c.offline ? [[t('bpast.side.state'), t('bpast.change.dirOffline'), 'bad'] as Row] : []), ...by];
    case 'disk':
      return [at('bpast.side.passed', c.from), ...(c.limit === undefined ? [] : [[t('bpast.side.limit'), percent(c.limit), 'warn'] as Row]), ...(c.dir ? [[t('bpast.side.dir'), c.dir] as Row] : [])];
  }
}

/** The lines of the export: what the screen hides or bounds is said there too. */
export const exportRows = (changes: readonly BrokerChange[]) =>
  changes.map((c) => ({ kind: c.kind, from: c.from, before: c.before, to: c.to, by: c.by, by_hidden: c.by_hidden, received: c.received, given: c.given, partitions_max: c.partitions_max, dir: c.dir, limit: c.limit }));

export interface AdviceInput {
  words: Words;
  lost: boolean;
  unread: boolean;
  /** Part of the period is not known. */
  partial: boolean;
  /** Replicas out of the ISR now; null: not measured. */
  isr: number | null;
  leaders: number | null;
  replicas: number | null;
  /** The last change of the period. */
  last: BrokerChange | undefined;
}

/** What the history alone says; '' when there is nothing of its own. What to do about the broker is the server's, said on every tab. */
export function adviceOf(i: AdviceInput): string {
  const { t, tn } = i.words;
  if (i.unread) return t('bpast.todo.unread');
  if (i.lost || i.isr) return '';
  if (i.isr === null || i.replicas === null) return t('bpast.todo.noIsr');
  if (i.last?.kind === 'stop' && i.last.to !== undefined) {
    const key = i.last.led_at !== undefined && i.leaders ? 'bpast.todo.over' : 'bpast.todo.backIn';
    return tn(key, i.replicas, { n: count(i.replicas) });
  }
  return i.partial ? t('bpast.todo.partial') : '';
}
