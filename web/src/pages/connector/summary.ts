// The Summary of one connector: what it reads, its tasks and what fails in them, where it writes. A sink reads partitions and writes
// outside; a source is read outside, at the positions Connect keeps, and writes topics. Pure: the words are given, no Svelte, no DOM, no
// clock. A figure that is not known is a dash, never 0.
import type { Connector, ConnectorTask } from '../../lib/api/ecosystem';
import { outsideOf, taskWord } from '../../lib/connectSay.ts';
import { DASH, kilo, per, when } from '../../lib/groupSay.ts';
import type { t, tn } from '../../lib/i18n';

export interface Words { t: typeof t; tn: typeof tn }

export interface PartitionRow { key: string; name: string; topic: string; partition: number; lag: number; /** Of the largest lag, 0 to 1. */ share: number; say: string; late: boolean }

export interface TaskCard {
  id: number;
  state: string;
  worker?: string;
  tone: 'ok' | 'bad' | 'off';
  head: string;
  /** What the trace says in its words, then what that means. */
  quote?: string;
  text?: string;
  setting?: string;
}

/** One position of a source, as its plugin shapes it. */
export interface PositionRow { partition: string; offset: string }

export interface Summary {
  /** The topics side: a title and a line under it. */
  topics: { title: string; sub: string };
  /** The partitions of a sink, the most behind first when all do not fit; `more`: how many are not shown. */
  partitions: PartitionRow[];
  more: number;
  outside: { name: string; place?: string; extra?: string };
  /** A source: its last positions. */
  positions: PositionRow[];
  morePositions: number;
  /** What is said of the positions that are not known, or not as of now; `testid` as the screens before. */
  notes: { testid: string; text: string }[];
  tasks: TaskCard[];
  moreTasks: number;
  /** A sink whose consumer group has no member. */
  emptyGroup: boolean;
}

const MOST_TASKS = 4;
const short = (v: unknown) => (typeof v === 'string' ? v : JSON.stringify(v));
export const shapeOf = (o: Record<string, unknown>) => Object.entries(o).map(([k, v]) => `${k} ${short(v)}`).join(' · ');

/** `now`: seconds. `rows`: how many lines of partitions or positions the drawing can hold. */
export function summary({ connector: c, now, rows, words }: { connector: Connector; now: number; rows: number; words: Words }): Summary {
  const { t, tn } = words;
  const sink = c.type === 'sink';
  const parts = c.sink?.partitions ?? [];
  const emptyGroup = sink && c.sink?.members === 0;
  const topicNames = c.all_topics.length ? c.all_topics : c.topics;
  const rated = (c.flows ?? []).filter((f) => f.read && f.rate !== undefined);
  const rate = rated.length ? rated.reduce((n, f) => n + f.rate!, 0) : null;
  const produced = rate === null ? DASH : per(rate);

  const notes: Summary['notes'] = [];
  const o = c.offsets;
  if (sink) {
    if (!c.sink?.read) notes.push({ testid: 'connector-offsets-unread', text: t('connector.off.unread') });
    else if (!parts.length) notes.push({ testid: 'connector-offsets-none', text: t('connector.off.none') });
  } else if (o?.unsupported) notes.push({ testid: 'connector-offsets-unsupported', text: t('connector.off.unsupported') });
  else if (!o || (!o.at && !o.error)) notes.push({ testid: 'connector-offsets-unread', text: t('connector.off.sourceUnread') });
  else {
    const at = o.at ? when(o.at / 1000, now) : '';
    if (o.error) {
      const why = t(`connect.refused.${o.error}`) + (o.error_status ? t('connect.refused.status', { status: o.error_status }) : '');
      notes.push({ testid: 'connector-offsets-at', text: o.at ? t('connect.offsets.errorLast', { at, tried: o.error_at ? when(o.error_at / 1000, now) : DASH, why }) : t('connect.offsets.errorNever', { why }) });
    } else notes.push({ testid: 'connector-offsets-at', text: t('connector.off.sourceAt', { date: at }) });
    if (o.at && !o.items.length) notes.push({ testid: 'connector-offsets-none', text: t('connector.off.sourceNone') });
  }

  // All in their order when they fit; else the most behind, one line left to say how many are not shown.
  const most = Math.max(1, ...parts.map((p) => p.lag));
  const ordered = [...parts].sort((a, b) => a.topic.localeCompare(b.topic) || a.partition - b.partition);
  const behind = new Set([...ordered].sort((a, b) => b.lag - a.lag).slice(0, Math.max(1, rows - 1)));
  const shown = parts.length <= rows ? ordered : ordered.filter((p) => behind.has(p));
  const items = o?.items ?? [];
  const kept = items.length <= rows ? items : items.slice(0, Math.max(1, rows - 1));

  const format = c.config['format.class']?.split('.').at(-1)?.replace(/Format$/, '');
  const region = c.config['s3.region'];
  const name = outsideOf(c.outside, words) ?? t('csay.system.other');
  const extra = region && format ? t('csheet.sum.regionIn', { region, format }) : region || (format ? t('csheet.sum.in', { format }) : undefined);

  const rank = (x: ConnectorTask) => (x.state === 'FAILED' ? 0 : 1);
  const sorted = [...c.tasks].sort((a, b) => rank(a) - rank(b) || a.id - b.id);
  const visible = sorted.length > MOST_TASKS ? sorted.slice(0, MOST_TASKS - 1) : sorted;
  const tasks: TaskCard[] = visible.map((x) => {
    const base = { id: x.id, state: x.state, worker: x.worker };
    const word = taskWord(x.state, words);
    if (x.state === 'FAILED') {
      const cause = [...(c.causes ?? [])].filter((k) => k.task === x.id).sort((a, b) => a.rank - b.rank)[0];
      const head = x.failed_since === undefined ? word : t(x.failed_since_at_least ? 'csheet.sum.failedAtLeast' : 'csheet.sum.failedSince', { time: when(x.failed_since / 1000, now) });
      return { ...base, tone: 'bad', head, quote: x.cause_text, text: cause ? t(`connect.cause.${cause.code}.why`) : t('csheet.sum.noCause'), setting: cause?.setting };
    }
    if (x.state !== 'RUNNING') return { ...base, tone: 'off', head: word };
    const held = ordered.filter((p) => p.task === x.id).map((p) => `p${p.partition}`);
    const text = emptyGroup ? t('csheet.sum.readsNothing') : sink && held.length ? tn('csheet.sum.reads', held.length, { list: held.slice(0, 8).join(', ') + (held.length > 8 ? '…' : '') }) : undefined;
    return { ...base, tone: 'ok', head: word, text };
  });

  return {
    topics: {
      title: topicNames.length > 1 ? tn('csheet.sum.topics', c.topics_total) : (topicNames[0] ?? DASH),
      sub: sink
        ? [parts.length ? tn('csheet.sum.partitions', parts.length) : null, t('csheet.sum.produced', { v: produced })].filter(Boolean).join(', ')
        : t('csheet.sum.written', { v: produced }),
    },
    partitions: shown.map((p) => ({
      key: `${p.topic} ${p.partition}`, name: `p${p.partition}`, topic: p.topic, partition: p.partition, lag: p.lag, share: p.lag / most, late: p.lag > 0,
      say: p.lag > 0 ? t('csheet.sum.unread', { v: kilo(p.lag) }) : t('csheet.sum.upToDate'),
    })),
    more: parts.length - shown.length,
    outside: { name, place: c.outside?.place, extra: sink ? extra : undefined },
    positions: sink ? [] : kept.map((it) => ({ partition: shapeOf(it.partition), offset: shapeOf(it.offset) })),
    morePositions: sink ? 0 : items.length - kept.length,
    notes,
    tasks,
    moreTasks: sorted.length - visible.length,
    emptyGroup,
  };
}
