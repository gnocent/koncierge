// « Is it a habit? »: the failures of a connector, day by day of the week over 13 weeks, and the sentence that says it. Pure: the
// calendar is given (`recurrenceView` of `lib/connectHistory.ts`), no Svelte, no DOM, no clock.
import type { ConnectRecurrence } from '../../lib/api/ecosystem';
import type { RecurrenceCalendarDay } from '../../lib/connectHistory';
import type { t, tn } from '../../lib/i18n';

export interface Words { t: typeof t; tn: typeof tn }

/** `unseen`: the day is not followed (before the journal, or a period without reading), which is not « no failure ». */
export interface HabitDay { key: string; at: number; n: number; state: 'fail' | 'none' | 'unseen' }

export interface Habit {
  /** 13 weeks of 7 days, Monday first; null for a day outside the period (not yet come). */
  weeks: { head: string; days: (HabitDay | null)[] }[];
  words: string[];
}

const DAY = 86_400_000;
/** The window of the journal ends where the day does, or now for a day not yet over. */
export const dayEnd = (at: number, now: number) => Math.min(at + DAY - 1, now);
const utc = (key: string) => Date.parse(`${key}T00:00:00Z`);
/** 0 Monday to 6 Sunday. */
const weekday = (key: string) => (new Date(utc(key)).getUTCDay() + 6) % 7;
const short = (ms: number) => `${String(new Date(ms).getUTCDate()).padStart(2, '0')}/${String(new Date(ms).getUTCMonth() + 1).padStart(2, '0')}`;
const clock = (hour: number) => `${String(hour).padStart(2, '0')}:00`;

export function habit({ recurrence: r, weeks: calendar, words }: { recurrence: ConnectRecurrence; weeks: RecurrenceCalendarDay[][]; words: Words }): Habit {
  const { t, tn } = words;
  const weeks = calendar.filter((w) => w.length).slice(-13).map((w) => {
    const monday = utc(w[0].key) - weekday(w[0].key) * DAY;
    const days: (HabitDay | null)[] = Array(7).fill(null);
    for (const d of w) days[weekday(d.key)] = { key: d.key, at: d.at, n: d.n, state: d.n > 0 ? 'fail' : d.off || d.gap ? 'unseen' : 'none' };
    return { head: short(monday), days };
  });
  return { weeks, words: said() };

  function said(): string[] {
    const dates = r.dates ?? [];
    const total = dates.reduce((n, d) => n + d.n, 0);
    const since = r.journal_from_date;
    const kept = since ? [t('csheet.habit.since', { date: short(utc(since)) }), tn('csheet.habit.known', r.kept_days, { total: 91 })] : [t('csheet.habit.noJournal')];
    if (!total) return [t('csheet.habit.none'), ...kept];
    const strong = r.strongest;
    const cell = strong && r.cells.find((c) => c.day === strong.day && c.hour === strong.hour);
    if (!strong || !cell) {
      // One failure says when it was; more without a habit say their number.
      const last = [...r.cells].flatMap((c) => c.at.map((at) => ({ at, c }))).sort((a, b) => b.at - a.at)[0];
      const one = total === 1 && last ? t('csheet.habit.one', { day: t(`connect.rec.day.${last.c.day}` as 'connect.rec.day.1'), date: short(utc(dates.at(-1)!.date)), time: clock(last.c.hour) }) : tn('csheet.habit.total', total);
      return [t(total === 1 ? 'csheet.habit.early' : 'csheet.habit.no'), one, ...kept];
    }
    const day = t(`connect.rec.day.${strong.day}` as 'connect.rec.day.1');
    const all = calendar.flat();
    const today = all.at(-1)?.key;
    const out = [t('csheet.habit.at', { day, time: clock(strong.hour) }), `${tn('csheet.habit.weeks', cell.weeks, { total: r.weeks })}, ${tn('csheet.habit.failures', cell.n, { all: total })}`];
    if (today) {
      const ahead = (strong.day - 1 - weekday(today) + 7) % 7 || 7;
      out.push(t('csheet.habit.next', { day, date: short(utc(today) + ahead * DAY), time: clock(strong.hour) }));
    }
    // « 3 weeks of 13 » on a journal of fifteen days is not three weeks out of thirteen that were followed.
    if (since && r.kept_days < 91) out.push(tn('csheet.habit.known', r.kept_days, { total: 91 }));
    return out;
  }
}
