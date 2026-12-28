// v16, piste C : la dernière écriture d'un topic ou d'une partition, en mots (liste des topics, table des partitions).
import { duration, fullDate } from './format';
import { t } from './i18n';

/** Ce que l'API dit de la dernière écriture, pour un topic comme pour une partition. */
export interface WriteMark {
  last_write?: number;
  last_write_open?: boolean;
  never_written?: boolean;
  newest?: { at?: number; clock?: string; pending?: boolean; denied?: boolean; future?: boolean };
}

/** The last write, relative to `now` (the date of the reading, not the clock of the browser): « il y a 2 h 14 », « plus de 3 h » (no rise seen in the data), « jamais », « inconnue ». */
export function lastWriteWords(r: WriteMark, now: number): string {
  if (r.never_written) return t('topic.lastWrite.never');
  if (!r.last_write) return t('topic.lastWrite.unknown');
  const d = duration(now - r.last_write);
  return r.last_write_open ? t('topic.lastWrite.over', { d }) : t('group.ago', { d });
}

/** « dernier horodatage : 3/03/2026 (horloge du producteur) », only where the API gives `newest` (the last write is open or unknown): a date of the messages, never a write date. Empty otherwise. */
export function newestWords(r: WriteMark): string {
  const n = r.newest;
  if (!n || r.never_written) return '';
  if (n.denied) return t('topic.newest.denied');
  if (n.at === undefined || n.at < 0) return n.pending ? t('topic.newest.pending') : '';
  const clock = n.clock === 'LogAppendTime' ? t('topic.newest.clock.broker') : n.clock === 'CreateTime' ? t('topic.newest.clock.producer') : '';
  return t('topic.newest', { d: fullDate(n.at) }) + (clock ? ` (${clock})` : '');
}

/** There is more to say than an age: the last write is open, unknown or never was, or the messages carry a date of their own. */
export const lastWriteOdd = (r: WriteMark): boolean => !!r.never_written || !r.last_write || !!r.last_write_open || newestWords(r) !== '';

/** The last write in words and, where the API gives it, the latest timestamp after it. */
export function lastWriteFull(r: WriteMark, now: number): string {
  const n = newestWords(r);
  return n ? `${lastWriteWords(r, now)} · ${n}` : lastWriteWords(r, now);
}

/**
 * The cell of a partition: the latest timestamp only where its last write is open or unknown (an active partition says when it was written,
 * not a date of its messages) or where Kafka refused the reading, never the one in the future (the box of the future says it), with the clock of the topic (`clock`).
 */
export function partitionWriteFull(p: WriteMark, now: number, clock?: string): string {
  const open = p.last_write_open || !p.last_write;
  const n = p.newest;
  return lastWriteFull({ ...p, newest: n && (n.denied || (open && !n.future)) ? { ...n, clock: n.clock ?? clock } : undefined }, now);
}
