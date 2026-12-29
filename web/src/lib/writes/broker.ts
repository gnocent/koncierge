// What the axis Write says of ONE broker, in words: the verdict and the figures at the head of its Health tab. Pure, like said.ts: the words are
// given, a figure that is not known is left unsaid, never 0. The cluster as a whole is said by said.ts (`writeTop`).
import type { Indicateur, Verdict } from '../../components/frame/Indicators.svelte';
import type { WriteBroker, WriteStep, Writes } from '../api/writes';
import { span, when } from '../groupSay';
import { asUsual, duration, habitSaid, lotsRate, type WriteWords } from './said';

export type BrokerWriteItem = Omit<Indicateur, 'href' | 'testid'> & { testid: string };
export interface BrokerWriteTop {
  verdict: Verdict;
  items: BrokerWriteItem[];
  /** The broker that the figure « brokers who wait » is about; the screen gives it its address. */
  target: number | null;
}

const known = (v: number | null | undefined): v is number => typeof v === 'number' && Number.isFinite(v) && v >= 0;

/** The broker that the brokers wait for, and how many wait for it (it is not counted among them): this broker's own cause, or the one it waits for. */
export function waiters(w: Writes, b: WriteBroker): { target: number; n: number } | null {
  const target = b.waits_for ?? (w.cause?.broker === b.id ? b.id : undefined);
  if (target === undefined || w.cause?.broker !== target) return null;
  const n = (w.cause.waiting ?? []).filter((id) => id !== target).length;
  return n > 0 ? { target, n } : null;
}

/** What a step that loses its time says of the broker. */
function stepText(step: WriteStep | undefined, b: WriteBroker, { t }: WriteWords): string {
  switch (step) {
    case 'queue':
      return t('wr.path.top.text.queue');
    case 'leader': {
      const leader = duration(b.steps?.leader);
      return leader ? t('wr.path.top.text.leader', { leader }) : t('wr.path.top.text.leaderOnly');
    }
    case 'copies':
      return t(b.waits_for === undefined ? 'wr.path.top.text.copiesAll' : 'wr.path.top.text.copies');
    case 'response':
      return t('wr.path.top.text.response');
    default:
      return '';
  }
}

export function brokerVerdict(w: Writes, b: WriteBroker, words: WriteWords): Verdict {
  const { t, tn } = words;
  const ms = duration(b.mean_ms);
  // The cause may be fast itself (its copies are what the others wait for): whatever it measures, it makes them wait.
  if (b.state === 'ok' || b.state === 'high' || b.state === 'quiet') {
    const wait = w.cause?.broker === b.id ? waiters(w, b) : null;
    if (wait) return { niveau: 'warn', nom: tn('wr.path.top.makes', wait.n, { id: b.id, n: wait.n }), texte: w.cause?.step === 'copies' || w.cause?.step === undefined ? t('wr.path.top.text.copies') : stepText(w.cause.step, b, words) };
  }
  switch (b.state) {
    case 'silent':
      return { niveau: 'mute', nom: t('wr.path.top.silent', { id: b.id }), texte: t('wr.verdict.silent.text') };
    case 'empty':
      return { niveau: 'note', nom: t('wr.verdict.empty'), texte: t('wr.verdict.empty.text') };
    case 'unknown':
      return { niveau: 'mute', nom: t('wr.verdict.unknown'), texte: t('wr.verdict.unknown.text') };
    case 'quiet':
      return { niveau: 'note', nom: t('wr.verdict.quiet'), texte: t('wr.verdict.quiet.text') };
    case 'high':
      return { niveau: 'note', nom: t('wr.verdict.high'), texte: ms ? t('wr.verdict.high.text', { ms, habit: habitSaid(b.mean_ms, b.usual_ms, 'high', w.limit_ms, words) }) : '' };
    case 'slow': {
      const texte = stepText(b.step, b, words);
      if (b.waits_for !== undefined) return { niveau: 'warn', nom: t('wr.path.top.waits', { id: b.id, who: b.waits_for }), texte };
      const wait = waiters(w, b);
      if (wait) return { niveau: 'warn', nom: tn('wr.path.top.makes', wait.n, { id: b.id, n: wait.n }), texte };
      const nom = b.step === 'queue' && b.advice?.code === 'relieve' ? t('wr.path.top.full', { id: b.id }) : b.step === 'leader' ? t('wr.path.top.leader', { id: b.id }) : t(`wr.path.top.${b.step ?? 'copies'}`);
      return { niveau: 'warn', nom, texte };
    }
    default: {
      // The server says the quota at the limit that is set; a broker that makes producers wait a little is not one.
      if (b.advice?.code === 'quota') return { niveau: 'warn', nom: t('wr.path.top.quota'), texte: known(b.throttle_ms) ? t('wr.path.top.text.quota', { throttle: duration(b.throttle_ms)! }) : '' };
      // Under the limit, and yet it waits for a broker: its copies come late, without enough to be slow.
      if (b.waits_for !== undefined) return { niveau: 'note', nom: t('wr.path.top.waits', { id: b.id, who: b.waits_for }), texte: t('wr.path.top.text.copiesUnder', { limit: duration(known(w.limit_ms) && w.limit_ms > 0 ? w.limit_ms : 20)! }) };
      return { niveau: 'ok', nom: t('wr.verdict.ok'), texte: ms ? t('wr.verdict.ok.text', { ms }) : '' };
    }
  }
}

/** The head of the Health tab of a broker when the axis Write is chosen: the verdict, then the figures that are known. */
export function brokerWriteTop(w: Writes, b: WriteBroker, words: WriteWords, now: number): BrokerWriteTop {
  const { t, tn } = words;
  const verdict = brokerVerdict(w, b, words);
  const item = (id: string, valeur: string | null, libelle: string, more: Partial<BrokerWriteItem> = {}): BrokerWriteItem[] =>
    valeur === null ? [] : [{ id, testid: `broker-write-${id}`, valeur, libelle, ...more }];
  const ms = duration(b.mean_ms);
  const usual = duration(b.usual_ms);
  const slow = b.state === 'slow';
  const mean = item('mean', ms, usual ? t('wr.top.writeUsual', { usual }) : t('wr.top.write'), slow ? { niveau: 'warn' } : {});
  const p99 = item('p99', duration(b.p99_ms), t('wr.top.p99'));
  const since = slow && known(b.since) ? item('since', t('wr.top.since', { time: when(b.since / 1000, now / 1000) }), now > b.since ? t('wr.top.sinceFor', { span: span((now - b.since) / 1000) }) : '') : [];
  const wait = slow || b.waits_for !== undefined ? waiters(w, b) : null;
  // The broker that makes the others wait does not say it twice: its verdict does.
  const others = wait && wait.target !== b.id ? item('waiters', tn('wr.path.top.brokers', wait.n, { n: wait.n }), t('wr.path.top.waiters', { id: wait.target })) : [];
  const lots = known(b.lots) && b.lots > 0 ? item('lots', tn('wr.path.lotsPerSecond', b.lots, { n: lotsRate(b.lots) }), '') : [];
  let items: BrokerWriteItem[];
  switch (b.state) {
    case 'slow':
      items = [...mean, ...since, ...p99, ...others];
      break;
    case 'high':
      items = [...mean, ...p99];
      break;
    case 'quiet':
      items = lots;
      break;
    case 'silent':
    case 'empty':
    case 'unknown':
      items = [];
      break;
    default:
      if (b.advice?.code === 'quota') items = [...mean, ...p99];
      else if (b.waits_for !== undefined) items = [...mean, ...p99, ...others];
      else items = [...(asUsual(b.mean_ms, b.usual_ms) ? item('usual', usual && t('wr.top.usual'), usual ? t('wr.top.usualAt', { ms: usual }) : '') : mean), ...p99];
  }
  return { verdict, items, target: wait?.target ?? null };
}
