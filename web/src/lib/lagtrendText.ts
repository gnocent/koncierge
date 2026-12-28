// The slope of a lag, the time to empty, the retention and what coincides, in words (the figures are lagtrend.ts).
import type { CatchUp, LagContext, RetentionLeft } from './api';
import { aboutClock, duration, rate, sinceClock, written } from './format';
import { t, type Key } from './i18n';
import { coincidesFigures, drainFigures, retentionFigures, trendFigures, type TrendKind } from './lagtrend';

const sign = (n: number) => (n > 0 ? '+' : n < 0 ? '−' : '');
/** « +28 % », « −30 % », « 0 % »: the sign is the one of the net speed. */
export const netPct = (pct: number): string => `${sign(pct)}${written(Math.abs(pct), 1)} %`;

export interface TrendView {
  kind: TrendKind;
  arrow: string;
  /** The first line: « +28 % depuis 06:58 », « stable », « aucune lecture », a dash. */
  main: string;
  /** The base, under it: « lit 72 % de ce qui est produit (2 560/s) ». */
  sub: string;
  tip: string;
}

export function trendView(c: CatchUp | undefined, now: number): TrendView | undefined {
  const f = trendFigures(c, now);
  if (!f) return undefined;
  const v: TrendView = { kind: f.kind, arrow: f.arrow, main: '', sub: '', tip: '' };
  const produced = f.produced === undefined ? '' : rate(f.produced);
  const net = f.net === undefined ? '' : rate(f.net);
  // The sentence of the tip is about the topic that decides: its own speeds when the group reads several.
  const topicNet = f.topicNet !== undefined ? rate(f.topicNet) : net;
  const topicProduced = f.topicProduced !== undefined ? rate(f.topicProduced) : produced;
  const topicRead = f.topicRead !== undefined ? rate(f.topicRead) : f.read === undefined ? '' : rate(f.read);
  const reads = f.readPct === undefined ? '' : t('lagtrend.sub.reads', { pct: f.readPct, produced });
  switch (f.case) {
    case 'upToDate':
      v.main = t('lagtrend.upToDate');
      break;
    case 'unmeasured':
      [v.main, v.sub, v.tip] = ['—', t('lagtrend.unmeasured'), t('lagtrend.tip.unmeasured')];
      break;
    case 'unmeasuredStopped':
      [v.main, v.sub, v.tip] = ['—', t('lagtrend.unmeasuredStopped'), t('lagtrend.tip.unmeasured')];
      break;
    case 'rising': {
      const pct = f.pct === undefined ? t('lagtrend.main.rate', { rate: net }) : netPct(f.pct);
      v.main = f.sinceMs !== undefined ? t('lagtrend.main.since', { pct, at: sinceClock(f.since!, now) }) : pct;
      v.sub = reads;
      v.tip = t('lagtrend.tip.rising', { net: topicNet, produced: topicProduced, read: topicRead, topic: f.topic ?? '' }) + (f.since ? t('lagtrend.tip.since', { at: sinceClock(f.since, now) }) : '');
      break;
    }
    case 'stoppedRising':
      [v.main, v.sub, v.tip] = [t('lagtrend.main.noReading'), t('lagtrend.sub.stoppedRising', { produced }), t('lagtrend.tip.stopped', { net: topicNet, topic: f.topic ?? '' })];
      break;
    case 'stable':
      [v.main, v.sub, v.tip] = [t('lagtrend.stable'), reads, t('lagtrend.tip.stable')];
      break;
    case 'stoppedQuiet':
      [v.main, v.sub, v.tip] = [t('lagtrend.stable'), t('lagtrend.sub.stoppedQuiet'), t('lagtrend.tip.stoppedQuiet')];
      break;
    case 'falling':
      [v.main, v.sub, v.tip] = [netPct(f.pct ?? 0), reads, t('lagtrend.tip.falling', { net })];
      break;
    case 'fallingNothing':
      [v.main, v.sub, v.tip] = [t('lagtrend.main.rate', { rate: net }), t('lagtrend.sub.nothingProduced'), t('lagtrend.tip.fallingNothing', { net })];
      break;
  }
  return v;
}

/** The slope in one line for a bubble: « ↗ +28 % depuis 06:58 · lit 72 % de ce qui est produit (2 560/s) ». Empty when up to date or not measured. */
export function slopeLine(c: CatchUp | undefined, now: number): string {
  const v = trendView(c, now);
  if (!v || v.kind === 'up_to_date' || v.kind === 'unmeasured') return '';
  return [`${v.arrow} ${v.main}`.trim(), v.sub].filter(Boolean).join(' · ');
}

/** The slope short, for the facts of a node of the flow: « ↗ +28 % », « → stable », « ↘ −30 % ». Empty when there is none to say. */
export function slopeShort(c: CatchUp | undefined): string {
  const f = trendFigures(c, 0);
  if (!f || f.kind === 'up_to_date' || f.kind === 'unmeasured') return '';
  if (f.case === 'stoppedRising') return `${f.arrow} ${t('lagtrend.main.noReading')}`;
  const word = f.kind === 'stable' ? t('lagtrend.stable') : f.pct !== undefined ? netPct(f.pct) : t('lagtrend.main.rate', { rate: f.net === undefined ? '' : rate(f.net) });
  return `${f.arrow} ${word}`;
}

export interface DrainView {
  /** « ≈ 52 min », « ≈ 40 s » */
  word: string;
  /** « vers 11:02 », or « < 1 min » under a minute; empty when no reading date is known. */
  clock: string;
}

export function drainView(c: CatchUp | undefined, at: number | undefined): DrainView | undefined {
  const f = drainFigures(c, at);
  if (!f) return undefined;
  return { word: t('lagtrend.drain.about', { d: duration(f.etaMs) }), clock: f.lessThanMinute ? t('lagtrend.drain.less') : f.endsAt === undefined ? '' : aboutClock(at ?? 0, f.etaMs) };
}

export interface RetentionView {
  main: string;
  sub: string;
  /** Said apart: the retention in bytes can delete before. */
  note: string;
  tone: '' | 'bad' | 'warn';
}

export function retentionView(r: RetentionLeft | undefined): RetentionView {
  const f = retentionFigures(r);
  switch (f.kind) {
    case 'none':
      return { main: '—', sub: '', note: '', tone: '' };
    case 'lost':
      return { main: t('lagtrend.ret.lost'), sub: t('lagtrend.ret.lostSub'), note: '', tone: 'bad' };
    case 'reason':
      // An age that is not known yet on one topic leaves the bound unknown, however near the others are: said with the topic.
      if (f.reason === 'age_unknown' && f.topic) return { main: t('lagtrend.ret.unknownBound'), sub: t('lagtrend.ret.ageOf', { topic: f.topic }), note: '', tone: '' };
      return { main: '—', sub: f.reason ? t(`lagtrend.ret.${f.reason}` as Key) : '', note: '', tone: '' };
  }
  const open = f.kind === 'open';
  return {
    main: t(open ? 'lagtrend.ret.open' : 'lagtrend.ret.in', { d: duration(f.ms ?? 0) }),
    sub: open ? t('lagtrend.ret.openSub') : t('lagtrend.ret.sub', { topic: f.topic ?? '', ret: f.retentionMs ? duration(f.retentionMs) : '—' }),
    note: f.basis === 'size' ? t('lagtrend.ret.bySize') : f.bytesToo ? t('lagtrend.ret.bytesToo') : '',
    tone: f.urgent ? 'warn' : '',
  };
}

export interface CoincidesView {
  /** In bold: « coïncide avec », « rien d’inhabituel », « habitude inconnue ». */
  tag: string;
  text: string;
}

/** A coincidence, never a cause; a habit that is missing is said with its reason, never guessed. `topic` is that of the base. */
export function coincidesView(c: LagContext | undefined, topic?: string): CoincidesView | undefined {
  const f = coincidesFigures(c);
  if (!f) return undefined;
  const ratio = f.burst === undefined ? '' : written(f.burst, 1);
  const pct = f.slowPct ?? 0;
  const co = t('lagtrend.co.tag');
  switch (f.kind) {
    case 'both':
      return { tag: co, text: t('lagtrend.co.both', { ratio, pct }) };
    case 'burst':
      return { tag: co, text: t('lagtrend.co.burst', { ratio, topic: topic ?? '' }).replace(' ()', '') };
    case 'slow':
      return { tag: co, text: t('lagtrend.co.slow', { pct }) };
    case 'silentBurst':
      return { tag: co, text: t('lagtrend.co.silentBurst', { topic: topic ?? '' }).replace(' ()', '') + (f.slowPct === undefined ? '' : t('lagtrend.co.andSlow', { pct })) };
    case 'short_history':
      return { tag: t('lagtrend.co.missingTag'), text: t('lagtrend.co.short', { n: f.ageDays ?? 0 }) };
    case 'few_days':
      return { tag: t('lagtrend.co.missingTag'), text: t('lagtrend.co.few') };
    case 'no_series':
      return { tag: t('lagtrend.co.missingTag'), text: t('lagtrend.co.noSeries') };
    case 'no_now':
      return { tag: t('lagtrend.co.missingTag'), text: t('lagtrend.co.noNow') };
  }
  return { tag: t('lagtrend.co.nothingTag'), text: t('lagtrend.co.nothing') };
}
