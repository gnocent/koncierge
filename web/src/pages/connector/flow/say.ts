// The words that the drawing, the column and the table of the Flow tab say alike. Pure: the words are given, no Svelte, no DOM, no clock.
import type { Connector, ConnectorLoss } from '../../../lib/api/ecosystem';
import { date, per, span } from '../../../lib/groupSay.ts';
import type { Words } from '../top.ts';
import { delaySaid, type Fold, type Row } from './table.ts';

/** `short`: « ≥ », where the words would not fit. */
export const atLeast = (said: string, partial: boolean | undefined, { t }: Words, short = false) => (partial ? (short ? `≥ ${said}` : t('cflow.atLeast', { v: said })) : said);

export const speedSaid = (v: number | null | undefined, words: Words, partial?: boolean, short = false) =>
  v === null || v === undefined ? words.t('cflow.loss.unread') : atLeast(words.t('csheet.top.rate', { v: per(v) }), partial, words, short);

/** The age of the oldest message not read, known. */
export const ageSaid = (r: Pick<Row, 'oldest' | 'oldestOpen'>, words: Words, short = false) => atLeast(span(r.oldest! / 1000), r.oldestOpen, words, short);

/** The delay of a line, in words: what has no age is never up to date. */
export function delayWord(r: Row, words: Words, retention?: number, short = false): string {
  const is = delaySaid(r, retention);
  if (is === 'late') return r.oldest === null ? words.t('cflow.loss.ageUnknown') : ageSaid(r, words, short);
  return words.t(is === 'upToDate' ? 'cflow.draw.upToDate' : is === 'ageUnknown' ? 'cflow.loss.ageUnknown' : 'cflow.loss.unread');
}

/** When a loss with a time left begins; `at`: seconds, the reading it was reckoned from. */
export function lossDate(loss: ConnectorLoss, at: number, { t }: Words): string {
  const said = date(at + loss.ms! / 1000);
  return loss.open ? t('cflow.loss.byDate', { date: said }) : said;
}

/** Under the system a sink writes to, when nothing reaches it: since the failure, else since when the oldest has waited. */
export function nothingLines(c: Connector, own: Pick<Row, 'oldest' | 'oldestOpen'>, words: Words): string[] {
  const { t } = words;
  const head = t('cflow.draw.receivesNothing');
  if (c.failed_since !== undefined) return [head, t(c.failed_since_at_least ? 'cflow.draw.sinceAtLeastDate' : 'cflow.draw.sinceDate', { date: date(c.failed_since / 1000) })];
  return own.oldest ? [head, t('cflow.draw.oldestWaits'), t('cflow.draw.oldestSince', { age: ageSaid(own, words) })] : [head];
}

/** The line of the readers folded under those drawn. */
export function foldSaid(f: Fold, words: Words): string {
  const { tn } = words;
  if (f.upToDate) return tn('cflow.draw.more', f.hidden);
  const said = tn(f.partial ? 'cflow.draw.moreAtLeast' : 'cflow.draw.moreBare', f.hidden);
  return f.late ? `${said}, ${words.t('cflow.draw.ofWhichLate', { late: atLeast(String(f.late), f.latePartial && !f.partial, words) })}` : said;
}
