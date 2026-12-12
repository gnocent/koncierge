import { t } from './i18n';
import { duration, shortDate, shortTime } from './format';

interface ReadMark {
  last_read?: number;
  last_read_open?: boolean;
  last_read_gone?: boolean;
  readers?: number;
}

/**
 * The last read of a topic, relative to `now` (the date of the reading): « il y a 6 j », « il y a plus de 3 j » (none in the data: the start of the data is the date given),
 * at a past date (`past`) a read older than the data says « avant le 20/11 10:00 » (the start of the data), not an age counted from the clock;
 * « aucun groupe » (a reader without a group is not seen), the mention « par un groupe supprimé depuis » when that group is gone.
 */
export function lastReadWords(r: ReadMark, now: number, past = false): string {
  if (!r.last_read && !r.last_read_open) return r.readers ? '—' : t('topic.lastRead.none');
  const before = r.last_read ?? now;
  const w = past && (r.last_read_open || !r.last_read)
    ? t('topic.lastRead.before', { d: `${shortDate(before)} ${shortTime(before)}` })
    : r.last_read_open || !r.last_read ? t('topic.lastRead.over', { d: duration(r.last_read ? now - r.last_read : 15 * 86_400_000) }) : t('group.ago', { d: duration(now - r.last_read) });
  return r.last_read_gone ? `${w} · ${t('topic.lastRead.gone')}` : w;
}
