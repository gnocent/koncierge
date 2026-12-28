// The three steps of a restart: take the leaders away, restart Kafka, give them back. Pure: the words are given, no Svelte, no DOM, no
// clock. A step is done only on what is read; when the leaders held or the answer are not known, it is not done and nothing is offered.
import type { BrokerRuns } from '../../../lib/api/home';
import type { Demotion, LeadershipAway, RestartReady } from '../../../lib/api/operations';
import type { t, tn } from '../../../lib/i18n';
import type { Scope } from './address';
import { undecidedQuorum } from './checks.ts';

export interface Words {
  t: typeof t;
  tn: typeof tn;
  num: (n: number) => string;
}
export type Act =
  | { kind: 'remove'; text: string; off?: string }
  | { kind: 'resume' | 'back' | 'backReady'; job: number; text: string; off?: string };
export interface Card {
  n: 1 | 2 | 3;
  title: string;
  sub: string;
  state: 'done' | 'on' | 'todo';
  warn?: boolean;
  acts: Act[];
}
export interface Removal {
  d: Demotion;
  /** What its brokers still hold; absent when it is not known. */
  held?: number;
  /** Its gestures when it is not the one of the cards. */
  acts: Act[];
}
export interface Steps {
  cards: [Card, Card, Card];
  /** The removals that concern what stops, the latest first. */
  removals: Removal[];
}

export interface Input {
  id: number;
  by: Scope;
  ready?: RestartReady;
  runs?: BrokerRuns;
  /** Absent: not read. */
  away?: LeadershipAway;
  lost: boolean;
  machine?: string;
  /** Why no gesture may be done here; absent when they may. */
  shut?: string;
  words: Words;
}

const ACTIVE = ['running', 'paused', 'cancelling', 'finishing'];

function backActs(d: Demotion, shut: string | undefined, { t, tn }: Words): Act[] {
  if (d.state === 'paused') return [{ kind: 'resume', job: d.job, text: t('leadership.resume'), off: shut }];
  if (ACTIVE.includes(d.state)) return [];
  const waiting = d.not_ready ?? 0;
  const ready = d.ready ?? 0;
  const why = shut ?? (waiting > 0 ? tn((ready > 0 ? 'leadership.backWhy' : 'leadership.nothingReady'), waiting) : undefined);
  const acts: Act[] = [{ kind: 'back', job: d.job, text: t('brst.step.backAct'), off: why }];
  if (ready > 0) acts.push({ kind: 'backReady', job: d.job, text: t('leadership.backReady', { n: ready }), off: shut });
  return acts;
}

export function steps({ id, by, ready: r, runs, away, lost, machine, shut, words }: Input): Steps {
  const { t, tn, num } = words;
  const self = by === 'broker';
  const unit = r?.brokers ?? [id];
  const mine = (away?.demotions ?? []).filter((d) => d.away.some((b) => unit.includes(b))).sort((a, b) => b.created - a.created);
  const last = mine[0];
  const judged = !!away && !away.unknown;
  const holding = mine.find((d) => d.held === undefined || d.held > 0);
  const gone = self && (lost || runs?.now?.phase === 'away');
  const catching = self && !gone && runs?.now?.phase === 'catching' ? runs.now : undefined;
  const leaders = r?.ready.counts.leaders;
  const moved = gone || !!catching || (judged && !holding && leaders === 0);

  const one: Card = { n: 1, title: t(self ? 'brst.step.remove' : 'brst.step.removeAll'), sub: t('brst.step.reading'), state: moved ? 'done' : 'todo', acts: [] };
  if (moved) one.sub = t(last || gone || catching ? 'brst.step.moved' : self ? 'brst.step.none' : 'brst.step.noneAll');
  else {
    if (leaders) one.title = tn(self ? 'brst.step.removeN' : 'brst.step.removeAllN', leaders, { n: num(leaders) });
    const verdict = r?.ready.verdict;
    const undecided = !!r && undecidedQuorum(r);
    // Taking leaders away does not touch the quorum: a « yes, but » stays one while controllers are not placed.
    const allowed = ((verdict === 'yes' && !undecided) || verdict === 'yes_but') && !!leaders;
    const other = r?.stopped?.[0]?.broker ?? r?.late?.[0]?.broker;
    if (last && ACTIVE.includes(last.state)) {
      one.state = 'on';
      one.sub = t(last.state === 'paused' ? 'brst.step.paused' : 'brst.step.moving');
      one.warn = last.state === 'paused';
      one.acts = last.state === 'paused' ? backActs(last, shut, words) : [];
    } else {
      if (holding) {
        one.warn = true;
        const brokers = [...holding.away].sort((a, b) => a - b).join(', ');
        one.sub = holding.held === undefined ? t('leadership.heldUnknown', { brokers }) : tn('leadership.held', holding.held, { brokers });
      } else if (verdict === 'wait') one.sub = other === undefined ? t('brst.step.wait') : t('brst.step.waitFor', { id: other });
      else if (verdict === 'no') one.sub = t('brst.step.no');
      else if (verdict === 'unknown' || (undecided && verdict !== 'yes_but') || (r && (leaders === undefined || !judged))) one.sub = t('brst.step.unknown');
      else if (r) one.sub = t('brst.step.others');
      if (allowed) one.state = 'on';
      if (r) one.acts = [{ kind: 'remove', text: t('brst.step.removeAct'), off: shut ?? (allowed ? undefined : one.sub) }];
    }
  }

  // Restarted since the removal: a stop that left after it was asked, and came back.
  const run = runs?.items[0];
  const restarted = !!last && !gone && !runs?.now && !!run && !!run.back_at && (run.left_at ?? 0) > last.created;
  const two: Card = {
    n: 2,
    title: self ? t('brst.step.restart') : tn('brst.step.restartN', unit.length, { n: unit.length }),
    sub: gone ? t('brst.step.awaited') : catching ? tn('brst.step.inSync', catching.in_sync, { n: num(catching.in_sync), total: num(catching.partitions) }) : machine && by !== 'rack' ? t('brst.step.hand', { machine }) : t('brst.step.handAny'),
    state: restarted ? 'done' : moved ? 'on' : 'todo',
    acts: [],
  };

  if (r?.ready.verdict === 'yes_but' && undecidedQuorum(r) && !gone && !catching && !restarted) {
    two.sub = `${two.sub} · ${t('brst.step.ifNoController')}`;
    two.warn = true;
  }

  const gestures = last && !ACTIVE.includes(last.state) ? backActs(last, shut, words) : [];
  const three: Card = {
    n: 3,
    title: t(self ? 'brst.step.back' : 'brst.step.backAll'),
    sub: t(self ? 'brst.step.backWhen' : 'brst.step.backWhenAll'),
    state: restarted ? 'on' : 'todo',
    acts: gestures.length ? gestures : [{ kind: 'back', job: 0, text: t('brst.step.backAct'), off: t('brst.step.nothing') }],
  };
  // The cards of a step already done show no gesture: a paused removal keeps « resume » on its own line.
  return { cards: [one, two, three], removals: mine.map((d, i) => ({ d, held: d.held, acts: i || (moved && d.state === 'paused') ? backActs(d, shut, words) : [] })) };
}

/** The answer of a choice of « what stops »; nothing is said ready on a doubt. */
export function answer(state: RestartReady['ready']['verdict'], last: boolean | undefined, undecided: boolean, feminine = false): 'brst.answer.yes' | 'brst.answer.yesMachine' | 'brst.answer.yes_but' | 'brst.answer.last' | 'brst.answer.wait' | 'brst.answer.no' | 'brst.answer.unknown' {
  if (state === 'no' || state === 'wait') return `brst.answer.${state}`;
  if (state === 'yes_but') return 'brst.answer.yes_but';
  if (state === 'unknown' || undecided) return 'brst.answer.unknown';
  return last ? 'brst.answer.last' : feminine ? 'brst.answer.yesMachine' : 'brst.answer.yes';
}
