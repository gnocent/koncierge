// The lines of History: operations declared, jobs of Koncierge, restarts only seen and what was done outside, under one shape, then the
// filters of origin and of text. Pure: the words are given, no Svelte, no DOM, no clock.
import type { MoveJob } from '../../../lib/api/actions';
import type { Operation, OperationDetail, OperationList, SeenGroup } from '../../../lib/api/operations';
import type { t, tn } from '../../../lib/i18n';
import type { Origin } from '../address.ts';

/** `opName`: the heading of an operation; `opShort`: what its bar is called; `jobName`: the title of a job. */
export interface Words {
  t: typeof t;
  tn: typeof tn;
  opName: (o: Operation) => string;
  opShort: (o: Operation) => string;
  jobName: (j: MoveJob) => string;
}

export interface State {
  words: string;
  level?: 'bad' | 'warn';
}

export interface Row {
  id: string;
  origin: Origin;
  /** ms; `to` absent: still going on. */
  from: number;
  to?: number;
  what: string;
  short: string;
  /** Absent: nobody is known to have done it, or nothing says who. */
  by?: string;
  state: State;
  /** Units, or partitions of a job. */
  done?: number;
  total?: number;
  failed: number;
  cancelled: boolean;
  brokers: number[];
  note?: string;
  op?: Operation;
  job?: MoveJob;
  seen?: SeenGroup;
}

const sum = (m: Partial<Record<string, number>> | undefined) => Object.values(m ?? {}).reduce<number>((n, v) => n + (v ?? 0), 0);

function opRow(o: Operation, words: Words): Row {
  const { t, tn } = words;
  const cancelled = o.ended_by === 'cancelled';
  const worse = o.units?.worse ?? 0;
  const missed = (o.units?.pending ?? 0) + (o.units?.down ?? 0) + (o.units?.catching_up ?? 0);
  // An operation that left no report, or units not followed, is not said to have gone well.
  const state: State = cancelled ? { words: t('opb.h.state.cancelled') }
    : o.state === 'active' ? { words: t('opb.h.state.active') }
    : worse ? { words: tn('opb.h.state.worse', worse), level: 'warn' }
    : missed ? { words: tn('opb.h.state.missed', missed), level: 'warn' }
    : !o.reported ? { words: t('opb.h.state.noReport') }
    : { words: t('opb.h.state.ended') };
  const total = sum(o.units);
  return {
    id: `op:${o.id}`, origin: 'declared', from: o.started || o.start, to: o.ended, what: words.opName(o), short: words.opShort(o), by: o.author, state,
    done: total ? total - missed : undefined, total: total || undefined, failed: 0, cancelled, brokers: o.scope.brokers ?? [], note: o.note, op: o,
  };
}

function jobRow(j: MoveJob, words: Words): Row {
  const { t, tn } = words;
  const failed = j.counts.failed ?? 0;
  const elected = j.elections?.done ?? 0;
  const total = sum(j.counts) + elected;
  const name = words.jobName(j);
  const state: State = failed ? { words: tn('opb.h.state.failed', failed), level: 'bad' } : { words: t(`move.state.${j.state}` as Parameters<Words['t']>[0]) };
  return {
    id: `job:${j.id}`, origin: 'job', from: j.created, to: j.ended, what: name, short: name, by: j.actor, state,
    done: total ? (j.counts.done ?? 0) + elected : undefined, total: total || undefined, failed, cancelled: j.state === 'cancelled', brokers: j.brokers ?? [], job: j,
  };
}

// What the check of a restart could not say, the worst first.
const DOUBTS = ['down', 'catching_up', 'worse', 'no_before', 'unsettled', 'journal'] as const;

function seenRow(g: SeenGroup, words: Words): Row {
  const { t, tn } = words;
  const brokers = [...new Set(g.restarts.map((r) => r.broker))];
  const who = brokers.length > 1 ? tn('opb.unit.broker', brokers.length) : t('opb.broker', { id: brokers[0] });
  const doubt = DOUBTS.find((s) => g.restarts.some((r) => r.state === s));
  const undeclared = t('opb.h.state.seen');
  // Back with a whole ISR, not judged yet: nothing is catching up.
  const check = doubt === 'catching_up' && g.restarts.every((r) => r.state !== 'catching_up' || r.synced) ? 'judging' : doubt;
  return {
    id: `seen:${g.from}`, origin: 'seen', from: g.from, to: g.to || undefined, what: t('opb.h.what.seen', { name: who }), short: who,
    state: { words: check ? `${undeclared}, ${t(`opb.h.check.${check}`)}` : undeclared, level: 'warn' }, failed: 0, cancelled: false, brokers, seen: g,
  };
}

/** A cancelled operation never ran: who called it off and when, as far as served, and when it was to start. */
export function calledOff(o: Pick<Operation, 'start' | 'ended' | 'closer'>): { key: 'state' | 'cancelledBy' | 'cancelledAt' | 'planned'; text?: string; at?: number }[] {
  return [
    { key: 'state' },
    ...(o.closer ? [{ key: 'cancelledBy' as const, text: o.closer }] : []),
    ...(o.ended ? [{ key: 'cancelledAt' as const, at: o.ended }] : []),
    { key: 'planned', at: o.start },
  ];
}

/** The detail held may be that of the operation chosen before: it is read only when it names this one. */
export function detailState(detail: Pick<OperationDetail, 'operation'> | null | undefined, id: number, failed: boolean): 'read' | 'reading' | 'failed' {
  return detail?.operation.id === id ? 'read' : failed ? 'failed' : 'reading';
}

/** The newest first. An operation still to come is not an intervention that happened. */
export function rowsOf(list: OperationList, words: Words): Row[] {
  const { t, tn } = words;
  const outside = (list.outside ?? []).map((o): Row => {
    const what = o.partitions === undefined ? tn('opb.h.what.changes', o.count) : tn('opb.h.what.outside', o.partitions);
    return { id: `outside:${o.from}`, origin: 'outside', from: o.from, to: o.to, what, short: what, state: { words: t('opb.h.state.observed') }, failed: 0, cancelled: false, brokers: [] };
  });
  return [
    ...(list.operations ?? []).filter((o) => o.state !== 'programmed').map((o) => opRow(o, words)),
    ...(list.jobs ?? []).map((j) => jobRow(j, words)),
    ...(list.seen ?? []).map((g) => seenRow(g, words)),
    ...outside,
  ].sort((a, b) => b.from - a.from);
}

/** A line as the export of the table writes it: the four origins under one shape, an operation with all it holds. */
export function exportRows(rows: Row[]): Record<string, unknown>[] {
  return rows.map((r) => ({
    ...(r.op ?? {}), id: r.id, origin: r.origin, what: r.what, start: r.from, end: r.to, state: r.state.words, done: r.done, total: r.total,
    failed: r.failed, author: r.by, brokers: r.brokers, note: r.note,
  }));
}

/** `origins` empty: all of them. `q` looks in what, who, the note and the brokers, whatever the case and the accents. */
export function filterRows(rows: Row[], origins: readonly Origin[], q: string): Row[] {
  const plain = (s: string) => s.normalize('NFD').replace(/\p{M}/gu, '').toLowerCase();
  const sought = plain(q.trim());
  return rows.filter(
    (r) => (!origins.length || origins.includes(r.origin)) && (!sought || plain([r.what, r.short, r.by, r.note, ...r.brokers.map((b) => `broker ${b}`)].filter(Boolean).join('\n')).includes(sought)),
  );
}

/** The colour of a row wherever it is drawn: a restart only seen keeps the level of its state. */
export const rowTone = (r: Row): 'bad' | 'warn' | 'grey' => (r.failed ? 'bad' : r.origin === 'seen' ? (r.state.level ?? 'grey') : 'grey');
