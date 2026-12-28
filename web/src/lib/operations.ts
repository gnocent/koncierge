// What the screens of the operations say of an operation, and where a bar of the frieze goes. Pure: nothing is read here.
import type { FleetOperation, Operation, OperationAdvice, OperationKind, UnitState } from './api';
import { dateTime, timeOfDay } from './format';
import { t, tn, type Key, type PluralKey } from './i18n';

export const KINDS: OperationKind[] = ['rolling_restart', 'system_patches', 'version_upgrade'];
export const kindLabel = (k: string) => t(`operation.kind.${k}` as Key);

/** The scope of an operation, in words: the machine or the rack named, else how many brokers. */
export function scopeText(op: Pick<Operation, 'scope'>): string {
  if (op.scope.machine) return op.scope.machine;
  if (op.scope.rack) return op.scope.rack;
  return tn('operation.scope.some' as PluralKey, op.scope.brokers?.length ?? 0);
}

/** « Correctifs du système · kafka-b, une machine à la fois ». */
export function headingOf(op: Operation): string {
  const every = t(`operation.every${op.parallel === 2 ? '2' : ''}.${op.unit === 'rack' ? 'rack' : op.unit}` as Key);
  return t('operation.heading', { kind: kindLabel(op.kind), scope: scopeText(op), every });
}

/** The line under the title: when, by whom, how it ended. */
export function lineOf(op: Operation): string {
  // Called off before it began: it has no span, only the day it was called off and the hours it was planned for.
  if (op.state === 'ended' && op.ended_by === 'cancelled') return t('operation.line.cancelled', { at: dateTime(op.ended || op.end), start: dateTime(op.start), end: dateTime(op.end), author: op.author });
  const vars = { start: dateTime(op.started || op.start), end: dateTime(op.ended || op.end), author: op.author };
  const base = t(`operation.line.${op.state === 'ended' ? 'ended' : op.state === 'active' ? 'active' : 'programmed'}` as Key, vars);
  if (op.state !== 'ended' || !op.ended_by) return base;
  const how = op.ended_by === 'person' ? t('operation.endedBy.person', { who: op.closer ?? '' }) : t(`operation.endedBy.${op.ended_by}` as Key);
  return `${base} · ${how}`;
}

export const unitStateLabel = (s: UnitState) => t(`operation.unitState.${s}` as Key);

/** The units that are done: followed to the end, or said done. */
export const doneUnits = (op: Operation) => (op.units?.checked ?? 0) + (op.units?.worse ?? 0) + (op.units?.marked ?? 0);
export const totalUnits = (op: Operation) => Object.values(op.units ?? {}).reduce((n, v) => n + (v ?? 0), 0);

/** The colour of an advice: a unit that can go with a reserve, or units that could not be judged, are neither go nor blocked. */
export function adviceLevel(a: OperationAdvice): 'ok' | 'warn' | 'bad' {
  if (a.kind === 'go') return a.candidates?.some((c) => c.quorum_unplaced && a.go?.includes(c.unit)) ? 'warn' : 'ok';
  if (a.kind === 'blocked') return unjudged(a) ? 'warn' : 'bad';
  return a.kind === 'done' ? 'ok' : a.kind === 'over' ? 'bad' : 'warn';
}
const unjudged = (a: OperationAdvice) => !!a.candidates?.length && a.candidates.every((c) => c.unknown);
const withReserve = (words: string, reserve: boolean | undefined) => (reserve ? `${words} ${t('operation.advice.reserve')}` : words);

/** The sentence of an advice. `first` : nothing was followed yet, the sentence is « tu peux commencer ». */
export function adviceText(a: OperationAdvice, first: boolean, units: string): string {
  switch (a.kind) {
    case 'over':
      return t('operation.advice.over', { units: (a.beyond ?? []).join(', ') });
    case 'wait_isr':
      return t('operation.advice.wait_isr', { n: a.out_of_isr ?? 0, units });
    case 'wait_leaders':
      return t('operation.advice.wait_leaders', { units });
    case 'go':
      return withReserve(t(first ? 'operation.advice.go.first' : 'operation.advice.go', { units: (a.go ?? []).join(', ') }), adviceLevel(a) === 'warn');
    case 'blocked':
      return t(unjudged(a) ? 'operation.advice.unjudged' : 'operation.advice.blocked');
    default:
      return t(`operation.advice.${a.kind}` as Key);
  }
}

/** Where a time falls on a line from `from` to `to`, from 0 to 1 (outside the line it is held to its ends). */
export const place = (ms: number, from: number, to: number) => Math.min(1, Math.max(0, (ms - from) / (to - from)));

/** The graduations of the frieze: a step that gives about six of them. */
export function ticks(from: number, to: number): number[] {
  const steps = [10, 30, 60, 120, 240, 720, 1440, 2880].map((m) => m * 60_000);
  const step = steps.find((s) => (to - from) / s <= 8) ?? 1440 * 60_000;
  const out: number[] = [];
  for (let at = Math.ceil(from / step) * step; at < to; at += step) out.push(at);
  return out;
}
export const tickLabel = (ms: number) => timeOfDay(ms);

/** The advice of an operation declared, as the home and the line at the top say it (short): the unit it names, never the long sentence. */
export function declaredAdvice(o: FleetOperation): string {
  const units = o.advice_unit ?? '';
  switch (o.advice) {
    case undefined:
    case '':
      return '';
    case 'wait_isr':
    case 'wait_leaders':
      return units ? t(`operation.strip.${o.advice}` as Key, { units }) : t(`operation.strip.${o.advice}.plain` as Key);
    case 'over':
      return t('operation.strip.over');
    case 'go':
      return withReserve(t((o.done ?? 0) === 0 ? 'operation.advice.go.first' : 'operation.advice.go', { units }), o.advice_reserve);
    default:
      return t(`operation.advice.${o.advice}` as Key);
  }
}

/** « 4 unités faites sur 6 · kafka-c1 rattrape : attends · 1 problème attendu par l'opération ». */
export const declaredLine = (o: FleetOperation): string =>
  [t('operation.units.done', { done: o.done ?? 0, total: o.of ?? 0 }), declaredAdvice(o), o.expected ? tn('operation.strip.expected' as PluralKey, o.expected) : ''].filter(Boolean).join(' · ');
