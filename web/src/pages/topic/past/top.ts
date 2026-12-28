// The answer and the figures at the head of the History tab of a topic: the first case that applies. Pure: the words are given, no
// Svelte, no DOM, no clock. A figure that is not known is a dash with its reason, never 0.
import type { Indicateur, Verdict } from '../../../components/frame/Indicators.svelte';
import { bytes } from '../../../lib/format.ts';
import { andBytes } from '../../../lib/volume.ts';
import { count, DASH, date, endedAt, hour, per, span, when } from '../../../lib/groupSay.ts';
import type { t, tn } from '../../../lib/i18n';
import type { Change, PastFacts } from './facts.ts';

export interface Words { t: typeof t; tn: typeof tn }
export type TopItem = Omit<Indicateur, 'href' | 'testid'> & { testid: string };

interface Input {
  facts: PastFacts;
  /** When the cluster was last read (s), if it cannot be reached. */
  stale?: number;
  /** The hour it is (s), for a reading of another day. */
  now?: number;
  /** A reading failed: the date (s) of the last whole one, which is shown. */
  old?: number;
  /** Partitions without a leader now. */
  offline?: number;
  words: Words;
  /** A past date is looked at. */
  past?: boolean;
}

const DAY_S = 86400;

/** The value of a setting in a change: a duration, a size, « sans limite », else as written. */
export function valueSay(key: string, v: string, { t }: Words): string {
  if (v === '') return DASH;
  const n = Number(v);
  if (/^retention\.(ms|bytes)$/.test(key) && n === -1) return t('tpast.noLimit');
  if (/\.ms$/.test(key) && Number.isFinite(n)) return span(n / 1000);
  if (/\.bytes$/.test(key) && Number.isFinite(n)) return bytes(n);
  return v;
}

export const settingName = (key: string, { t }: Words): string => (key === 'retention.ms' ? t('tpast.change.retention') : key === 'retention.bytes' ? t('tpast.change.maxSize') : key);

/** A change in a few words. */
export function changeSay(c: Change, words: Words): string {
  const { t, tn } = words;
  switch (c.kind) {
    case 'config':
      return t('tpast.change.setting', { key: settingName(c.setting, words), from: valueSay(c.setting, c.from, words), to: valueSay(c.setting, c.to, words) });
    case 'partitions':
      return tn('tpast.change.partitions', c.to, { from: count(c.from) });
    case 'replicas':
      return tn('tpast.change.replicas', c.count);
    case 'born':
      return tn('tpast.change.born', c.partitions);
    case 'leaders':
      if (!c.moved.length) return tn('tpast.change.shrunk', c.shrunk.length);
      if (c.broker !== null) return t('tpast.change.brokerLeft', { id: c.broker });
      return tn(c.moved.every((m) => m.to < 0) ? 'tpast.change.offline' : 'tpast.change.leaders', c.moved.length);
  }
}

export function topline({ facts, stale, now, old, offline = 0, words, past }: Input): { verdict: Verdict; items: TopItem[] } {
  const { t, tn } = words;
  const { changes, holes, born, stopped, period, rate, most, sum, sizeNow, sizeWas } = facts;
  const last = changes.at(-1);
  const long = period > 1.5 * DAY_S;
  // A day is said in hours: « in 24 h ».
  const covered = facts.tracked === undefined ? period : facts.to - facts.tracked;
  const over = Math.round(covered / 3600) === 24 ? '24 h' : span(covered);
  const stamp = (s: number) => (long ? t('tpast.top.on', { date: date(s) }) : endedAt(s, facts.to));

  const verdict = ((): Verdict => {
    if (stale !== undefined) return { niveau: 'warn', nom: t('tpast.top.unreachable'), texte: t('tpast.top.lastRead', { time: when(stale, now ?? stale) }) };
    if (old !== undefined) return { niveau: 'warn', nom: t('tpast.top.readOf', { time: hour(old) }), texte: t('tpast.top.readFailed') };
    if (offline) return { niveau: 'bad', nom: tn('tpast.top.offline', offline, { n: count(offline) }), texte: '' };
    if (stopped !== null) {
      const by = facts.stoppedAfter;
      return { niveau: 'bad', nom: t('tpast.top.stopped', { time: long ? date(stopped) : when(stopped, facts.to) }), texte: by ? t('tpast.top.afterSetting', { d: span(stopped - by.at) }) : '' };
    }
    if (born !== null) return { niveau: 'mute', nom: t('tpast.top.born', { when: stamp(born) }), texte: changes.length > 1 ? '' : t('tpast.top.nothingSince') };
    if (holes.length) {
      const missing = holes.reduce((a, h) => a + h.to - h.from, 0);
      return { niveau: 'warn', nom: t('tpast.top.hole', { d: span(missing) }), texte: changes.length ? tn('tpast.top.changes', changes.length, { d: over }) : t('tpast.top.quietElsewhere') };
    }
    if (last) {
      const words_ = changeSay(last, words);
      return { niveau: 'mute', nom: tn('tpast.top.changes', changes.length, { d: over }), texte: t(changes.length > 1 ? 'tpast.top.latest' : 'tpast.top.only', { when: stamp(last.at), what: words_ }) };
    }
    // Green only says what was read, whole.
    if (facts.pending) return { niveau: 'mute', nom: t('tpast.top.pending'), texte: '' };
    if (facts.partial) return { niveau: 'mute', nom: t('tpast.top.noneSeen'), texte: t('tpast.top.partial') };
    if (facts.tracked !== undefined) return { niveau: 'mute', nom: t('tpast.top.noneSeen'), texte: t('tpast.top.since', { date: `${date(facts.tracked)}, ${hour(facts.tracked)}` }) };
    return { niveau: 'ok', nom: t('tpast.top.calm'), texte: t('tpast.top.calmWhy', { d: over }) };
  })();

  const tile = (id: string, valeur: string | null, libelle: string, more: Partial<TopItem> = {}): TopItem => ({
    id, testid: `topic-past-${id}`, libelle,
    valeur: valeur ?? DASH,
    ...more,
    ...(valeur === null ? { indisponible: true, bulle: t('tpast.top.notMeasured'), niveau: undefined } : {}),
  });

  const speed = (v: number) => andBytes(t('tpast.rate', { v: per(v) }), v, facts.meanSize);
  const gone = sizeNow === null || sizeWas === null ? 0 : sizeNow - sizeWas;
  const sizeLabel = sizeWas === null || born !== null || Math.abs(gone) <= sizeWas * 0.02
    ? t('tpast.top.onDisk')
    : period > 0.9 * DAY_S && !long
      ? t('tpast.top.onDiskWas', { v: bytes(sizeWas) })
      : t('tpast.top.onDiskMoved', { v: `${gone > 0 ? '+' : '−'}${bytes(Math.abs(gone))}`, d: over });

  // What the placement says of the partitions, and how far back the changes are known.
  const oldest = changes[0];
  const about = [
    t('tpast.tip.partitions'),
    ...(oldest ? [t('tpast.tip.oldest', { date: `${date(oldest.at)}, ${hour(oldest.at)}` })] : []),
    ...(facts.cut ? [t('tpast.tip.cut')] : []),
  ].join(' ');
  const moved = facts.changed ? { detail: tn('tpast.top.moved', facts.changed, { n: count(facts.changed) }) } : {};
  const sizeTile = tile('size', sizeNow === null ? null : bytes(sizeNow), sizeLabel, { bulle: t('tpast.tip.size') });

  return {
    verdict,
    items: [
      tile('rate', rate === null ? null : speed(rate), t('tpast.top.written'), { bulle: t('tpast.tip.rate'), ...(stopped !== null ? { niveau: 'bad' as const } : {}) }),
      tile('sum', sum === null ? null : count(sum), born !== null ? t('tpast.top.inAll') : t('tpast.top.messages', { d: over }), { bulle: t('tpast.tip.messages') }),
      tile('most', most === null ? null : speed(most.v), most === null ? t('tpast.top.atMost') : t('tpast.top.atMostWhen', { when: stamp(most.at) }), { bulle: t('tpast.tip.most') }),
      sizeNow === null && past ? { ...sizeTile, bulle: t('tpast.tip.liveOnly'), detail: t('tpast.top.liveShort') } : sizeTile,
      tile('partitions', facts.partitions ? count(facts.partitions) : null, t(facts.partitions === 1 ? 'tpast.top.partition' : 'tpast.top.partitions'), { bulle: about, ...moved }),
    ],
  };
}
