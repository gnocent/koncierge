// The changes of a topic as lines, the latest first: what was done to the topic, and what each of its partitions went through. Pure.
import type { PartitionState, PartitionStates } from '../../../lib/api/topics.ts';
import type { PastFacts } from './facts.ts';
import { changeSay, type Words } from './top.ts';

export interface StateChange {
  /** ms */
  at: number;
  state: 'ok' | 'warn' | 'bad' | 'moving';
  lines: string[];
}

const RANK = { ok: 0, moving: 1, warn: 2, bad: 3 };
const list = (ids: number[] | undefined) => (ids ?? []).join(', ');

// What changed from one state of a partition to the next, in the colour of what it means: a partition offline is bad, an ISR that shrinks or
// a new leader is to watch, a replica on its way moves, a return is good.
export function stateChanges(states: PartitionState[], { t }: Pick<Words, 't'>): StateChange[] {
  const out: StateChange[] = [];
  for (let i = 1; i < states.length; i++) {
    const [a, b] = [states[i - 1], states[i]];
    const lines: string[] = [];
    let state = 'ok' as StateChange['state'];
    const worse = (s: StateChange['state']) => {
      if (RANK[s] > RANK[state]) state = s;
    };
    if (b.leader !== a.leader) {
      if (b.leader < 0) {
        lines.push(t('chrono.ev.offline'));
        worse('bad');
      } else if (a.leader < 0) {
        lines.push(t('chrono.ev.online', { to: b.leader }));
      } else {
        lines.push(t('chrono.ev.leader', { from: a.leader, to: b.leader }));
        worse('warn');
      }
    }
    const left = a.isr.filter((r) => !b.isr.includes(r));
    const back = b.isr.filter((r) => !a.isr.includes(r));
    if (left.length) {
      lines.push(t('chrono.ev.shrink', { b: list(left) }));
      worse('warn');
    }
    if (back.length) lines.push(t('chrono.ev.expand', { b: list(back) }));
    const moving = !!b.adding?.length;
    const was = !!a.adding?.length;
    if (moving && !was) {
      lines.push(t('chrono.ev.moveStart', { add: list(b.adding), remove: list(b.removing) || '—' }));
      worse('moving');
    } else if (!moving && was) {
      lines.push(t('chrono.ev.moveEnd', { replicas: list(b.replicas) }));
    } else if (list(a.replicas) !== list(b.replicas)) {
      lines.push(t('chrono.ev.replicas', { from: list(a.replicas), to: list(b.replicas) }));
      worse('moving');
    }
    if (lines.length) out.push({ at: b.from, state, lines });
  }
  return out;
}

export interface ChangeRow {
  key: string;
  at: number;
  /** Null: the whole topic. */
  partition: number | null;
  state: StateChange['state'];
  what: string;
}

/** `from` in seconds; `partition` null: all of them, and the topic itself. */
export function changeRows({ facts, history, partition, words }: { facts: Pick<PastFacts, 'changes' | 'from'>; history: PartitionStates[]; partition: number | null; words: Words }): ChangeRow[] {
  const own: ChangeRow[] = partition !== null ? [] : facts.changes.flatMap((c) =>
    c.kind === 'leaders' || c.kind === 'replicas' ? [] : [{ key: c.key, at: c.at * 1000, partition: null, state: 'ok' as const, what: changeSay(c, words) }],
  );
  const parts = history.filter((p) => partition === null || p.partition === partition).flatMap((p) =>
    stateChanges(p.states, words).filter((c) => c.at >= facts.from * 1000).map((c) => ({ key: `${p.partition}:${c.at}`, at: c.at, partition: p.partition, state: c.state, what: c.lines.join(' · ') })),
  );
  return [...own, ...parts].sort((a, b) => b.at - a.at || (a.partition ?? -1) - (b.partition ?? -1));
}
