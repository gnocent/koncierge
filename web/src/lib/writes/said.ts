// What the axis Write says, in words: the time a write takes, the verdict and the figures of the head of the page, the line under the name of
// a broker, the advice. Pure: the words are given (`t`, `tn`) and a figure that is not known is left unsaid, never 0.
import type { Indicateur, Verdict } from '../../components/frame/Indicators.svelte';
import type { WriteAdvice, WriteBroker, WriteState, WriteStep, Writes } from '../api/writes';
import { bytes, pct, written } from '../format';
import { hour, span } from '../groupSay';

export interface WriteWords {
  t: (key: string, vars?: Record<string, string | number>) => string;
  tn: (key: string, n: number, vars?: Record<string, string | number>) => string;
}

export type WriteItem = Omit<Indicateur, 'href' | 'testid'> & { testid: string };
export interface WriteTop {
  verdict: Verdict;
  items: WriteItem[];
  /** What the map draws under the head of the other axes; nothing here. */
  about?: undefined;
}

const NB = '\u00a0';
const known = (v: number | null | undefined): v is number => typeof v === 'number' && Number.isFinite(v) && v >= 0;

/** A duration: Kafka rounds each step to the millisecond, so nothing is said under 1 ms (« < 1 ms »), « 1,3 ms », « 40 ms »; null when not known. */
export function duration(ms: number | null | undefined): string | null {
  if (!known(ms)) return null;
  if (ms < 1) return `< 1${NB}ms`;
  if (ms < 10) return `${written(ms, Math.abs(ms - Math.round(ms)) > 0.05 ? 1 : 0)}${NB}ms`;
  return `${written(Math.round(ms), 0)}${NB}ms`;
}

/** A rate of batches a second: one decimal under 10, none above. */
export const lotsRate = (n: number): string => written(n, Math.round(n * 10) / 10 < 10 ? 1 : 0);
/** A rate a second, written without the zeros of a rate that is not known. */
export const perSecond = (n: number | null | undefined, { t }: WriteWords): string | null => (known(n) ? t('wr.row.perSecond', { n: lotsRate(n) }) : null);

export const stepSaid = (step: WriteStep | undefined, { t }: WriteWords): string | null => (step ? t(`wr.step.${step}`) : null);

/** The tag of the axis: the mean time of a write in the cluster; null when it is not measured. */
export const axisTag = (w: Writes | null | undefined): string | null =>
  w && w.state !== 'unknown' && w.state !== 'silent' && w.state !== 'empty' ? duration(w.mean_ms) : null;

const item = (id: string, valeur: string | null, libelle: string, more: Partial<WriteItem> = {}): WriteItem[] =>
  valeur === null ? [] : [{ id, testid: `summary-${id}`, valeur, libelle, ...more }];


/** « As usual »: at most 1.3 times the habit, or within 1 ms of it. The one rule of the head, of the lines and of the path. */
export const asUsual = (mean: number | null | undefined, usual: number | null | undefined): boolean => known(mean) && known(usual) && (mean <= usual * 1.3 || Math.abs(mean - usual) < 1);

/** What a duration says face to its habit, one phrase for the head and for the line of a broker: « comme d'habitude » (at most 1.3 times it, or within 1 ms of it), « d'habitude 1,3 ms »; without a habit, « sous 20 ms » when all is well, « habitude pas encore connue » when it is long. */
export function habitSaid(mean: number | null | undefined, usual: number | null | undefined, state: WriteState, limit: number | null | undefined, { t }: WriteWords): string {
  if (!known(usual)) return state === 'ok' ? t('wr.habit.under', { limit: duration(known(limit) ? limit : 20) ?? '' }) : t('wr.habit.unknown');
  if (asUsual(mean, usual)) return t('wr.habit.same');
  return t('wr.habit.was', { usual: duration(usual) ?? '' });
}

/** The mean of what a list of brokers says, weighted by their batches (a plain mean when none says its batches). */
const weighted = (bs: readonly WriteBroker[], of: (b: WriteBroker) => number | undefined): number | undefined => {
  const have = bs.filter((b) => known(of(b)));
  if (!have.length) return undefined;
  const lots = have.reduce((a, b) => a + (known(b.lots) ? b.lots : 0), 0);
  return lots > 0 ? have.reduce((a, b) => a + of(b)! * (known(b.lots) ? b.lots : 0), 0) / lots : have.reduce((a, b) => a + of(b)!, 0) / have.length;
};

/** The figures of a rack or of a machine: those of its own brokers (the mean time weighted by their batches), and how many of them wait for the broker in cause. */
export interface WriteScope {
  state: WriteState;
  mean_ms?: number;
  usual_ms?: number;
  lots?: number;
  messages_per_lot?: number;
  bytes_per_lot?: number;
  p99_ms?: number;
  busy?: number;
  waiting: number;
  total: number;
  causeHere: boolean;
}
type Cause = NonNullable<Writes['cause']>;
/** The cause that a page speaks of. The cluster: its cause. A rack or a machine (`ids`): the cause of the cluster when it concerns its brokers (one of them waits, or is the one waited for);
 * else its own, made of its slow brokers grouped by (step, broker waited for, or the broker itself outside the copies): the largest group, the longest on a tie. */
export function causeOf(w: Writes, ids?: readonly number[]): Cause | undefined {
  const c = w.cause;
  if (!ids) return c;
  if (c && ((c.broker !== undefined && ids.includes(c.broker)) || (c.waiting ?? []).some((id) => ids.includes(id)))) return c;
  const groups = new Map<string, { step?: WriteStep; broker?: number; ids: number[]; ms: number }>();
  for (const b of (w.brokers ?? []).filter((x) => ids.includes(x.id) && x.state === 'slow')) {
    const broker = b.waits_for ?? (b.step === 'copies' ? undefined : b.id);
    const key = `${b.step ?? ''}|${broker ?? ''}`;
    const g = groups.get(key) ?? { step: b.step, broker, ids: [], ms: 0 };
    g.ids.push(b.id);
    g.ms = Math.max(g.ms, known(b.mean_ms) ? b.mean_ms : 0);
    groups.set(key, g);
  }
  const best = [...groups.values()].sort((x, y) => y.ids.length - x.ids.length || y.ms - x.ms)[0];
  return best && { ...(best.broker !== undefined ? { broker: best.broker } : {}), ...(best.step ? { step: best.step } : {}), waiting: best.ids };
}

export function writeScope(w: Writes, ids?: readonly number[]): WriteScope {
  const all = w.brokers ?? [];
  const bs = ids ? all.filter((b) => ids.includes(b.id)) : all;
  const max = (v: (number | undefined)[]) => v.reduce<number | undefined>((m, x) => (known(x) && (m === undefined || x > m) ? x : m), undefined);
  const lots = bs.reduce<number | undefined>((a, b) => (known(b.lots) ? (a ?? 0) + b.lots : a), undefined);
  const cause = causeOf(w, ids);
  const waitingIds = cause?.waiting ?? [];
  const waiting = bs.filter((b) => waitingIds.includes(b.id)).length;
  const causeHere = cause?.broker !== undefined && bs.some((b) => b.id === cause.broker);
  let state: WriteState = w.state;
  if (ids) {
    const states = new Set(bs.map((b) => b.state));
    if (!bs.length) state = 'empty';
    else if (states.has('slow') || (w.state === 'slow' && (waiting > 0 || causeHere))) state = 'slow';
    else if (states.has('high')) state = 'high';
    else if (states.has('ok')) state = 'ok';
    else if (states.size === 1) state = [...states][0];
    else state = w.state === 'slow' ? 'ok' : w.state;
  }
  if (!ids) {
    return { state, mean_ms: w.mean_ms, usual_ms: w.usual_ms, lots: w.lots, messages_per_lot: w.messages_per_lot, bytes_per_lot: w.bytes_per_lot, p99_ms: max(bs.map((b) => b.p99_ms)), busy: w.busiest && known(w.busiest.busy) ? w.busiest.busy : undefined, waiting: waitingIds.length, total: bs.length, causeHere };
  }
  return {
    state,
    mean_ms: weighted(bs, (b) => b.mean_ms),
    usual_ms: weighted(bs, (b) => b.usual_ms),
    lots,
    messages_per_lot: weighted(bs, (b) => b.messages_per_lot),
    bytes_per_lot: weighted(bs, (b) => b.bytes_per_lot),
    p99_ms: max(bs.map((b) => b.p99_ms)),
    busy: max(bs.flatMap((b) => [b.handlers_busy, b.network_busy])),
    waiting,
    total: bs.length,
    causeHere,
  };
}

/** Few brokers over the limit (not all of them): they are named with their time, in place of the mean of the cluster, which may be 4 ms. */
function overSaid(w: Writes, state: 'slow' | 'high', ids: readonly number[] | undefined, { t, tn }: WriteWords): string | null {
  const all = (w.brokers ?? []).filter((b) => !ids || ids.includes(b.id));
  const over = all.filter((b) => b.state === state && known(b.mean_ms));
  if (!over.length || over.length === all.length) return null;
  const worst = over.reduce((a, b) => (b.mean_ms! > a.mean_ms! ? b : a));
  const ms = duration(worst.mean_ms) ?? '';
  return over.length === 1 ? t('wr.verdict.slow.who.one', { id: worst.id, ms }) : tn('wr.verdict.high.many', over.length, { n: over.length, ms });
}

/** The slow broker of a verdict that is not about the copies: nobody waits for it, so the verdict says what it does itself. */
function slowVerdict(w: Writes, cause: Cause | undefined, ids: readonly number[] | undefined, ms: string | null, words: WriteWords): { nom: string; texte: string } | null {
  const { t, tn } = words;
  const who = cause?.broker;
  const step = cause?.step;
  if (who === undefined || !step || step === 'copies') return null;
  const own = (w.brokers ?? []).find((b) => b.id === who);
  const same = new Set([who, ...(w.brokers ?? []).filter((b) => (!ids || ids.includes(b.id)) && b.state === 'slow' && b.step === step && b.waits_for === undefined).map((b) => b.id)]);
  const nom = step === 'queue' ? (own?.advice?.code === 'relieve' ? t('wr.verdict.slow.relieve', { id: who }) : t('wr.verdict.slow.queue')) : step === 'leader' ? t('wr.verdict.slow.leaderOf', { id: who }) : t('wr.verdict.slow.response');
  const time = duration(own?.mean_ms) ?? ms ?? '';
  return { nom, texte: tn('wr.verdict.slow.who', same.size, { n: same.size, id: who, ms: time }) };
}

/** The verdict and the figures of the head of the page on the axis Write: five at most, those that are known. On the page of a rack or of a machine, `ids` are its brokers: the head speaks of them only (the broker in cause stays named, even elsewhere). */
export function writeTop(w: Writes, words: WriteWords, ids?: readonly number[]): WriteTop {
  const { t, tn } = words;
  const sc = writeScope(w, ids);
  const ms = duration(sc.mean_ms);
  const usual = duration(sc.usual_ms);
  const slow = sc.state === 'slow';
  const busy = known(sc.busy) ? pct(sc.busy * 100) : null;
  const lots = known(sc.lots) && sc.lots > 0 ? lotsRate(sc.lots) : null;
  const perLot = known(sc.messages_per_lot) && sc.messages_per_lot > 0 && known(sc.bytes_per_lot) ? t('wr.top.lotsLabel', { messages: tn('wr.top.lotsMessages', sc.messages_per_lot, { n: written(sc.messages_per_lot, 1, 1) }), size: bytes(sc.bytes_per_lot) }) : '';
  const threads = item('busy', busy, t('wr.top.busyLabel'));
  const batches = item('lots', lots && `${lots} ${t('wr.top.lots')}`, perLot);
  const mean = item('write', ms, usual ? t('wr.top.writeUsual', { usual }) : t('wr.top.write'), slow ? { niveau: 'warn' } : {});
  const p99Item = item('p99', duration(sc.p99_ms), t('wr.top.p99'));
  const habit = habitSaid(sc.mean_ms, sc.usual_ms, sc.state, w.limit_ms, words);

  if (slow) {
    const cause = causeOf(w, ids);
    const who = cause?.broker;
    const named = slowVerdict(w, cause, ids, ms, words);
    const step = cause?.step;
    const waiting = ids ? sc.waiting : (cause?.waiting?.length ?? 0);
    let nom: string;
    let texte: string;
    if (named) ({ nom, texte } = named);
    else {
      nom = who !== undefined ? t('wr.verdict.waits', { id: who }) : t(`wr.verdict.slow.${step ?? 'none'}`);
      if (who === undefined || !waiting) texte = ids && who !== undefined ? t('wr.verdict.waits.place.none') : (who === undefined ? overSaid(w, 'slow', ids, words) : null) ?? t('wr.verdict.slow.text', { ms: ms ?? '' });
      else texte = ids ? tn('wr.verdict.waits.place', waiting, { n: waiting, total: sc.total }) : tn('wr.verdict.waits.text', waiting, { n: waiting, total: (w.brokers ?? []).length || waiting });
    }
    // The date of a cause of the cluster; of one of a rack or of a machine alone, the oldest of its slow brokers.
    const from = cause === w.cause ? w.since : (w.brokers ?? []).reduce<number | undefined>((m, b) => (ids?.includes(b.id) && b.state === 'slow' && known(b.since) && (m === undefined || b.since < m) ? b.since : m), undefined);
    const since = known(from) ? item('since', t('wr.top.since', { time: hour(from / 1000) }), known(w.at) && w.at > from ? t('wr.top.sinceFor', { span: span((w.at - from) / 1000) }) : '') : [];
    return { verdict: { niveau: 'warn', nom, texte }, items: [...mean, ...since, ...threads, ...batches] };
  }
  switch (sc.state) {
    case 'ok':
      return {
        verdict: { niveau: 'ok', nom: t('wr.verdict.ok'), texte: ms ? t('wr.verdict.ok.text', { ms }) : '' },
        items: [...item('usual', habit, usual && habit === t('wr.habit.same') ? t('wr.top.usualAt', { ms: usual }) : ''), ...p99Item, ...threads, ...batches],
      };
    case 'high':
      return {
        verdict: { niveau: 'note', nom: t('wr.verdict.high'), texte: overSaid(w, 'high', ids, words) ?? (ms ? t('wr.verdict.high.text', { ms, habit }) : '') },
        items: [...mean, ...p99Item, ...threads, ...batches],
      };
    case 'quiet':
      return { verdict: { niveau: 'note', nom: t('wr.verdict.quiet'), texte: t('wr.verdict.quiet.text') }, items: batches };
    case 'silent':
      return { verdict: { niveau: 'mute', nom: t('wr.verdict.silent'), texte: t('wr.verdict.silent.text') }, items: [] };
    case 'empty':
      return { verdict: { niveau: 'note', nom: t('wr.verdict.empty'), texte: t('wr.verdict.empty.text') }, items: [] };
    default:
      return { verdict: { niveau: 'mute', nom: t('wr.verdict.unknown'), texte: t('wr.verdict.unknown.text') }, items: [] };
  }
}

/** The line under the name of a broker, and whether it warns. */
export function brokerLine(b: WriteBroker, w: Writes, words: WriteWords): { text: string; warn: boolean } {
  const { t, tn } = words;
  const state: WriteState = b.state;
  // The broker in cause comes first: one named for its late copies may write fast itself, or be written nothing.
  const waited = w.cause?.broker === b.id && state !== 'silent' && state !== 'empty' ? (w.cause.waiting ?? []).filter((id) => id !== b.id).length : 0;
  if (waited) return { text: tn('wr.line.waited', waited, { n: waited }), warn: true };
  if (state === 'slow') {
    if (b.waits_for !== undefined) return { text: t('wr.line.waits', { id: b.waits_for }), warn: true };
    const step = stepSaid(b.step, words);
    return { text: step ? t('wr.line.slowStep', { step }) : t('wr.state.slow'), warn: true };
  }
  // A broker that is fine may still wait for a slow one: it says so, without alarm.
  if (state === 'ok' && b.waits_for !== undefined) return { text: t('wr.line.waits', { id: b.waits_for }), warn: false };
  if (state === 'ok' || state === 'high') {
    const habit = habitSaid(b.mean_ms, b.usual_ms, state, w.limit_ms, words);
    const ms = duration(b.mean_ms);
    return { text: state === 'ok' ? habit : ms ? t('wr.line.high', { ms, habit }) : t('wr.state.high'), warn: false };
  }
  return { text: t(`wr.line.${state}`), warn: false };
}

/** The advice of a broker in a sentence. `brokers` gives the figures the sentence quotes (the time at the leader, the quota). `short` leaves out what to
 * do meanwhile: for a broker that waits, and for an alert, whose column has the detail under it. */
export function adviceSaid(advice: WriteAdvice, words: WriteWords, brokers: readonly WriteBroker[] = [], { short = false, named = false }: { short?: boolean; named?: boolean } = {}): string {
  const { t, tn } = words;
  const b = brokers.find((x) => x.id === advice.broker);
  // On a page of several brokers, a sentence that does not name its broker begins with it: « Broker 5 : regarder son disque, … ».
  const by = (sentence: string): string => (named && advice.broker !== undefined ? t('wr.advice.named', { id: advice.broker, advice: sentence.charAt(0).toLowerCase() + sentence.slice(1) }) : sentence);
  // In words for two and three, else in figures (« 2,4 fois »); nothing under 1.5, which the server does not send.
  const ratio = typeof advice.times === 'number' && advice.times >= 1.5 ? Math.round(advice.times * 10) / 10 : null;
  const times = ratio === null ? null : ratio === 2 || ratio === 3 ? t(`wr.times.${ratio}`) : written(ratio, 1);
  switch (advice.code) {
    case 'follower': {
      const id = advice.broker;
      if (id === undefined) return t('wr.advice.fetchers');
      // The server says when its own time as a leader names it, and what it is compared with.
      if (known(advice.leader_ms)) {
        const usual = advice.others_ms;
        const rest = known(usual) ? t('wr.advice.follower.others', { others: usual < 1 ? t('wr.advice.follower.under1') : (duration(usual) ?? '') }) : '';
        const disk = t('wr.advice.follower.disk', { id, leader: duration(advice.leader_ms) ?? '', others: rest });
        return short ? disk : disk + t('wr.advice.follower.meanwhile', { carries: times ? t('wr.advice.follower.times', { times }) : '' });
      }
      // Its time at the leader does not stand out: it is the copy that the brokers that wait have in common, and its disk answers fast.
      const n = brokers.filter((x) => x.waits_for === id).length;
      const common = n >= 1 ? tn('wr.advice.follower.common', n, { id, n }) : t('wr.advice.follower.commonSome', { id });
      return known(b?.steps?.leader) && b!.steps!.leader! < 5 ? common + t('wr.advice.follower.fast') : common;
    }
    case 'fetchers':
      return t(advice.value === 2 || advice.value === 4 ? `wr.advice.fetchers.${advice.value}` : 'wr.advice.fetchers');
    case 'relieve': {
      const id = advice.broker;
      if (id === undefined) return t('wr.advice.relieve.anon');
      // The processor of the machine: its own reading, else the one the broker shows when that is the machine's (no measure of its process).
      if (advice.machine) {
        const cpu = known(b?.machine_cpu) ? b!.machine_cpu : b?.cpu;
        return known(cpu) ? t('wr.advice.relieve.machine', { id, cpu: pct(cpu * 100) }) : t('wr.advice.relieve.full', { id });
      }
      return known(b?.cpu) ? t('wr.advice.relieve', { id, cpu: pct(b!.cpu! * 100) }) : t('wr.advice.relieve.full', { id });
    }
    case 'check_cpu': {
      const id = advice.broker;
      if (id === undefined) return t('wr.advice.check_cpu.anon');
      // The threads that wait for the processor are the ones of the step: the handlers for the queue, the network for the response.
      const threads = b?.step === 'response' ? b.network_busy : b?.handlers_busy;
      const free = known(threads) && threads < 0.7;
      // Threads busy on a machine that others share: the processor of the machine comes first, then the threads.
      if (advice.machine && advice.key) return by(t('wr.advice.check_cpu.busy', { key: advice.key }));
      // The processor of the broker is read and low: it is the one of its machine that is looked at first.
      if (advice.machine) return by(t(`wr.advice.check_cpu.machine.${free ? 'free' : 'unread'}`, { cpu: known(b?.cpu) ? pct(b!.cpu! * 100) : '–' }));
      // It names its broker, but « Ses threads » comes first: only that opening is put under the name.
      return (free ? by(t('wr.advice.check_cpu.free')) : '') + t('wr.advice.check_cpu', { id });
    }
    case 'check_gc': {
      const threads = b?.step === 'response' ? b.network_busy : b?.handlers_busy;
      return by(t(`wr.advice.check_gc.${known(threads) ? 'free' : 'unread'}`));
    }
    case 'quota': {
      const ms = duration(b?.mean_ms);
      const throttle = duration(b?.throttle_ms);
      return ms && throttle ? t('wr.advice.quota', { ms, throttle }) : t('wr.advice.quota.short');
    }
    case 'leader_disk':
      return by(t('wr.advice.leader_disk') + (b?.acks_all === false || b?.acks_all === 0 ? t('wr.advice.leader_disk.acks') : ''));
    case 'handlers':
    case 'networks':
      return by(t(`wr.advice.${advice.code}`));
    default:
      return t(`wr.advice.${advice.code}`);
  }
}

/** What « Que faire ? » says on the axis Write: the advice of the cause (the broker named, to set in bold, and the advice for its command and its button), else the calm of a cluster where Kafka slows nothing. */
export interface WriteTodo {
  text: string;
  /** The broker the text names. */
  broker?: number;
  advice?: WriteAdvice;
  calm?: boolean;
}
export function writeTodo(w: Writes, words: WriteWords, ids?: readonly number[], how: { short?: boolean } = {}): WriteTodo | null {
  const bs = w.brokers ?? [];
  const named = causeOf(w, ids);
  // On a page of a rack or of a machine: the advice of one of its brokers, or the one about the broker that they wait for.
  const waited = new Set(bs.flatMap((b) => (ids?.includes(b.id) && b.waits_for !== undefined ? [b.waits_for] : [])));
  const here = (b: WriteBroker): boolean => !ids || ids.includes(b.id) || (b.advice?.broker !== undefined && waited.has(b.advice.broker));
  const cause = bs.find((b) => b.id === named?.broker && b.advice && here(b));
  // No cause named (a copy that is slow, or a long write without a verdict): the advice of the slowest broker that has one.
  const other = [...bs].filter((b) => b.advice && here(b)).sort((x, y) => (y.mean_ms ?? 0) - (x.mean_ms ?? 0))[0];
  // The copies: the advice is the one the brokers that wait carry about the broker in cause.
  const waiters = named?.step === 'copies' && named.broker !== undefined ? bs.find((b) => (b.advice?.code === 'follower' || b.advice?.code === 'relieve') && b.advice.broker === named.broker && here(b)) : undefined;
  const from = waiters ?? cause ?? other;
  if (from?.advice) return { text: adviceSaid(from.advice, words, bs, { ...how, named: !!ids }), broker: from.advice.broker, advice: from.advice };
  const sc = writeScope(w, ids);
  if (sc.state !== 'ok' || w.state === 'slow') return null;
  const ms = duration(sc.mean_ms);
  const { t } = words;
  return { text: ms ? t('wr.calm', { ms, habit: habitSaid(sc.mean_ms, sc.usual_ms, sc.state, w.limit_ms, words) }) : t('wr.calm.noTime'), calm: true };
}

/** The words of the broker chosen, to set in bold in a sentence. */
export const brokerNames = (id: number | undefined): string[] => (id === undefined ? [] : [`broker ${id}`, `Broker ${id}`]);

// (not WRITE_STEPS of the api: this file stays free of the network code)
const STEPS: readonly WriteStep[] = ['queue', 'leader', 'copies', 'response'];
export interface WriteRow {
  label: string;
  value: string;
  tone?: 'warn';
}
const avg = (v: (number | undefined)[]): number | undefined => {
  const k = v.filter(known);
  return k.length ? k.reduce((a, b) => a + b, 0) / k.length : undefined;
};
/** The lines of the broker chosen (or of a rack or a machine, the mean of its brokers) on the axis Write. A broker that is mute, empty or not measured has none of them, never a 0. */
export function writeRows(w: Writes, ids: readonly number[], words: WriteWords): WriteRow[] {
  const { t } = words;
  const bs = (w.brokers ?? []).filter((b) => ids.includes(b.id) && b.state !== 'silent' && b.state !== 'empty' && b.state !== 'unknown');
  if (!bs.length) return [];
  const limit = known(w.limit_ms) ? w.limit_ms : 20;
  const row = (label: string, value: string | null, tone?: 'warn'): WriteRow[] => (value === null ? [] : [{ label, value, ...(tone ? { tone } : {}) }]);
  const mean = avg(bs.map((b) => b.mean_ms));
  // The longest step of the slowest broker when one is slow, else the leader.
  const lame = bs.filter((b) => b.state === 'slow').sort((x, y) => (y.mean_ms ?? 0) - (x.mean_ms ?? 0))[0];
  const longest = lame?.steps ? STEPS.filter((s) => known(lame.steps![s])).sort((x, y) => lame.steps![y]! - lame.steps![x]!)[0] : undefined;
  const step: WriteStep = longest ?? 'leader';
  const stepMs = longest ? lame!.steps![step] : avg(bs.map((b) => b.steps?.leader));
  return [
    ...row(t('wr.row.write'), duration(mean), known(mean) && mean >= limit ? 'warn' : undefined),
    ...row(t('wr.row.usual'), duration(avg(bs.map((b) => b.usual_ms)))),
    ...row(step === 'leader' ? t('wr.row.leader') : t(`wr.row.of.${step}`), duration(stepMs), longest ? 'warn' : undefined),
    ...row(t('wr.row.p99'), duration(avg(bs.map((b) => b.p99_ms)))),
    ...row(t('wr.row.lots'), perSecond(avg(bs.map((b) => b.lots)), words)),
    ...row(t('wr.row.partitions'), perSecond(avg(bs.map((b) => b.partitions_read)), words)),
  ];
}
