// The bytes per second shown beside the messages per second (v25, « Volume »). By topic they are an estimate, the rate
// times the mean size of a message, and say so: « ≈ » and a tooltip that names the source. Where there is none they
// are « — » with the reason, never an invented figure. Zero is exact: « 0 B/s », without « ≈ »; a rate that was not
// measured yet (the first minute after the start of the server) has no bytes, and says so: it is not a zero.

import type { Family, FlowNode, TopicRow, UsualFigure } from './api';
import { deviation, pctSign } from './usual';
import { rateWords } from './flow';
import { bytes, bytesFit, num } from './format';
import { t } from './i18n';
import type { Weight } from './weight';

export const bytesPerSecond = (n: number): string => `${bytes(n)}/s`;

/** The mean size of the messages behind two rates of one object; undefined when one of them is not known, or misses some topics. */
export const meanOf = (r: { rate?: number; bytes_rate?: number; bytes_partial?: boolean }): number | undefined =>
  r.rate && r.bytes_rate !== undefined && !r.bytes_partial ? r.bytes_rate / r.rate : undefined;

/** Bytes per second that are an estimate, or a floor: « ≈ 2,4 MiB/s », « ≥ 2,4 MiB/s », « 0 B/s ». */
export const estimated = (n: number, floor = false): string => (n === 0 && !floor ? bytesPerSecond(0) : about(floor ? '≥' : '≈', bytesPerSecond(n)));

/** A rate of messages of `mean` bytes each, in bytes: an estimate, « ≈ 2,4 MiB/s ». Nothing for no message, nor without a mean size. */
export const inBytes = (rate: number | null | undefined, mean: number | undefined, floor = false): string | undefined => (rate && mean ? estimated(rate * mean, floor) : undefined);

/** A rate already in words, and its bytes after it where they are known: « 3 560 msg/s, ≈ 2,4 MiB/s », « ≥ » for a rate that is a floor. Each
 *  figure holds together: where the room is short, the second goes under the first. */
export const andBytes = (words: string, rate: number | null | undefined, mean: number | undefined, floor = false): string =>
  thenBytes(words, rate && mean ? rate * mean : undefined, floor);

/** The same with bytes per second already worked out (a node of the flow has its own). */
export const thenBytes = (words: string, n: number | undefined, floor = false): string =>
  n ? `${words.replaceAll(' ', '\u00a0')}, ${estimated(n, floor).replaceAll(' ', '\u00a0')}` : words;

/** The words of a rate, then its bytes: « ≥ » when a part of them is missing, or when the rate is itself a floor. */
export const weighed = (words: string, w: Weight | undefined, floor = false): string => (w?.known ? thenBytes(words, w.sum, w.short || floor) : words);

/** What is read of what is produced, in bytes: « ≈ 920 o/s lus sur ≈ 35 Kio/s produits »; nothing when one of the two is not known. */
export function pacedBytes(read: Weight, made: Weight): string | undefined {
  const known = (w: Weight) => w.known && (w.sum > 0 || !w.short);
  return known(read) && known(made) ? t('vol.paced', { read: estimated(read.sum, read.short), produced: estimated(made.sum, made.short) }) : undefined;
}

/** The bytes per second of a column, in one unit (the largest figure's): bytesPerSecond figure by figure would mix B/s and KiB/s. */
export type RateFit = (n: number) => string;
export const rateFit = (rows: { bytes_rate?: number }[]): RateFit => bytesFit(rows.map((r) => r.bytes_rate), '/s');
/** « ≈ » before a figure, except before « < 0,01 »: nothing is approximated by « less than ». */
const about = (mark: string, s: string): string => (s.startsWith('<') ? s : `${mark} ${s}`);

/** A figure of bytes per second as it is written: its text, whether it is an estimate, and what the tooltip says. */
export interface Said {
  text: string;
  tip?: string;
  /** « ≈ » or « ≥ » is in the text: drawn as an estimate. */
  est?: boolean;
  /** « — »: no value. */
  dash?: boolean;
  /** The exact figure, written alone, when the text is in the unit of a whole column (« < 0,01 MiB/s » keeps no digit): at the head of the tooltip. */
  exact?: string;
}

/** The exact figure of a column written in a common unit, as `bytes` writes it figure by figure; nothing when the figure is written alone. */
const exactOf = (fit: RateFit, n: number): string | undefined => (fit === bytesPerSecond ? undefined : bytesPerSecond(n));

const dash = (tip: string): Said => ({ text: '—', tip, dash: true });

/** A topic: from its list row, or the summary of its head. */
export function topicVolume(r: Pick<TopicRow, 'rate' | 'bytes_rate' | 'compacted' | 'mean_size'>, fit: RateFit = bytesPerSecond): Said {
  if (r.rate === undefined) return dash(t('vol.tip.noRate'));
  if (r.bytes_rate === undefined) {
    // A mean size that is known, a topic that is not compacted, and no bytes: the rate was not measured yet.
    const why = r.compacted ? 'vol.tip.compacted' : r.mean_size !== undefined ? 'vol.tip.notMeasured' : 'vol.tip.noMean';
    return dash(t(why));
  }
  if (r.bytes_rate === 0) return { text: fit(0) };
  // The mean size is what the figure was made of: the list carries it, the head gets it back from the two figures.
  const size = bytes(Math.round(r.bytes_rate / r.rate));
  return { text: about('≈', fit(r.bytes_rate)), est: true, tip: t('vol.tip.topic', { rate: rateWords(r.rate), size }), exact: exactOf(fit, r.bytes_rate) };
}

/** A family of the list. */
export function familyVolume(f: Pick<Family, 'bytes_rate' | 'bytes_partial'>, fit: RateFit = bytesPerSecond): Said {
  if (f.bytes_rate === undefined) return dash(t('vol.tip.node'));
  if (f.bytes_rate === 0 && !f.bytes_partial) return { text: fit(0) };
  return { text: about(f.bytes_partial ? '≥' : '≈', fit(f.bytes_rate)), est: true, tip: t(f.bytes_partial ? 'vol.tip.familyPartial' : 'vol.tip.family'), exact: exactOf(fit, f.bytes_rate) };
}

/** A node of the flow, for the side it is on; nothing at a date in the past, where no mean size is read, and for the
 *  nodes that have no bytes (brokers, producers). */
export function nodeVolume(n: FlowNode, side: 'topic' | 'group', live: boolean): Said | null {
  if (!live || !['topic', 'family', 'group', 'group_family', 'member', 'others'].includes(n.kind)) return null;
  if (n.bytes_rate === undefined) return dash(t('vol.tip.node'));
  if (n.bytes_rate === 0 && !n.bytes_partial) return { text: bytesPerSecond(0) };
  const tip = side === 'group' ? (n.bytes_partial ? 'vol.tip.groupPartial' : 'vol.tip.group') : n.bytes_partial ? 'vol.tip.familyPartial' : 'vol.tip.family';
  return { text: `${n.bytes_partial ? '≥' : '≈'} ${bytesPerSecond(n.bytes_rate)}`, est: true, tip: t(tip) };
}

/** The line of a bubble that tells a broker's bytes against its usual of this hour: nothing under 25 %, below the floor, or with no usual. */
export function usualLine(f: UsualFigure | undefined): string {
  const d = deviation(f);
  if (d?.state === 'pct') return t('usual.tip.broker', { pct: `${pctSign(d.pct)}${num(Math.abs(d.pct))} %`, usual: bytesPerSecond(d.value), span: t(d.weekly ? 'usual.span.weekly' : 'usual.span.days') });
  if (d?.state === 'zero') return t('usual.tip.zero.bytes', { span: t(d.weekly ? 'usual.span.weekly' : 'usual.span.days') });
  return '';
}
