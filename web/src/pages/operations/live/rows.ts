// The lines of the table of In progress: the units of the operation, the brokers away that nobody declared, the works and those to
// come. Pure: the words are given, no Svelte, no DOM, no clock.
import type { Operation, OperationsLive } from '../../../lib/api/operations';
import type { t, tn } from '../../../lib/i18n';
import type { UnitState } from '../../../lib/api/operations';
import { count, when } from '../../../lib/groupSay.ts';
import { luParam } from '../address.ts';
import { awaySeen, judging, unitName } from './top.ts';
import type { Picto } from '../../../lib/pictos';

export interface RowWords { t: typeof t; tn: typeof tn; heading: (o: Operation) => string; scope: (o: Operation) => string }

/** The state of a unit in its own gender: a broker and a rack are masculine in French, a machine is not. */
export const unitWord = (state: Exclude<UnitState, 'pending'>, kind: string, say: typeof t): string =>
  kind === 'machine' ? say(`operation.unitState.${state}`).toLowerCase() : say(`opb.stairs.word.${state === 'catching_up' ? 'catching' : state}`);

/** An hour measured, or forecast (`ahead`); absent: nothing is known. */
export interface Hour { text: string; ahead?: boolean }

export interface Row {
  key: string;
  /** What the line is, beside its name. */
  picto: Picto;
  /** What a click chooses: a line of the column, or an operation to come. */
  lu?: string;
  op?: number;
  what: string;
  state: string;
  bad?: boolean;
  down?: Hour;
  back?: Hour;
  synced?: Hour;
  checked?: Hour;
  burden?: string;
  /** Absent: nothing says who. */
  by?: string;
}

export function rowsOf(live: OperationsLive, now: number, words: RowWords): Row[] {
  const { t, tn } = words;
  const hour = (ms: number | undefined, ahead = false): Hour | undefined => (ms ? { text: when(ms / 1000, now / 1000), ...(ahead ? { ahead } : {}) } : undefined);
  const out: Row[] = [];
  const op = live.operation;
  // A programmed operation is one line among those to come, unless it is the one in front.
  for (const d of op?.defs ?? []) {
    const u = op!.units?.find((v) => v.unit === d.id);
    const f = live.stale ? undefined : live.forecast?.units?.find((v) => v.unit === d.id);
    const state = u?.state ?? 'pending';
    const i = live.impact?.[d.id];
    const at = (seen: number | undefined, told: number | undefined) => hour(seen) ?? hour(told, true);
    out.push({
      key: `unit:${d.id}`, picto: d.kind === 'broker' ? 'broker' : d.kind === 'machine' ? 'host' : 'rack', lu: luParam({ kind: 'unit', name: d.id }), what: unitName(d, d.id, words),
      state: state === 'pending' ? t('opb.ta.coming') : judging({ state, synced: u?.synced }, i?.missing.left) ? t('opb.back.judging') : unitWord(state, d.kind, words.t),
      ...(state === 'down' || state === 'worse' ? { bad: true } : {}),
      down: at(u?.down, f?.down),
      // Seen between two readings: one hour, no length of stop.
      back: u?.deduced ? undefined : at(u?.back, f?.back),
      synced: at(u?.synced, f?.synced),
      checked: at(u?.checks?.at ?? u?.marked_at, f?.checked),
      burden: i ? tn('opb.fig.partitions', i.missing.left, { n: count(i.missing.left) }) : undefined,
      by: op!.operation.author,
    });
  }
  for (const r of awaySeen(live)) {
    out.push({
      key: `broker:${r.broker}`, picto: 'broker', lu: luParam({ kind: 'broker', id: r.broker }), what: t('opb.broker', { id: r.broker }),
      state: judging(r) ? t('opb.back.judging') : t(`operation.seen.state.${r.state}`).toLowerCase(), bad: true,
      down: hour(r.down), back: hour(r.back), synced: hour(r.synced), checked: hour(r.checks?.at),
    });
  }
  (live.work ?? []).forEach((w, i) => {
    const made = w.ready ?? w.done;
    const of = w.ready !== undefined ? w.ready + (w.not_ready ?? 0) : w.of;
    out.push({
      key: w.job === undefined ? `outside:${i}` : `job:${w.job}`, picto: w.kind === 'placement.leaders' ? 'crown' : 'reassign', ...(w.job === undefined ? {} : { lu: luParam({ kind: 'job', id: w.job }) }),
      what: t(w.kind === 'placement.leaders' ? 'opb.work.leaders' : w.external ? 'opb.work.external' : 'opb.work.reassignment'),
      state: w.blocked ? t('opb.work.blocked') : t('opb.ta.running'),
      ...(w.blocked ? { bad: true } : {}),
      down: hour(w.from),
      checked: w.blocked || live.stale || w.kind === 'placement.leaders' ? undefined : hour(w.end_ms, true),
      burden: made !== undefined && of ? t('opb.d.of', { left: count(made), of: count(of) }) : of ? tn('opb.work.moving', of, { n: count(of) }) : undefined,
    });
  });
  for (const o of live.next ?? []) {
    if (o.id === op?.operation.id) continue;
    out.push({ key: `op:${o.id}`, picto: 'operations', op: o.id, what: words.heading(o), state: t('opb.ta.coming'), down: hour(o.start), burden: words.scope(o), by: o.author });
  }
  return out;
}
