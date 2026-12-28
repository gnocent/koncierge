// What the screens of the versions say of the brokers: the version of each one at a date, the count by version, the mix. Pure:
// nothing is read here (the page reads `GET …/versions` from the collection).
import { duration, sinceSaid } from './format';
import { t, tn, type Key, type PluralKey } from './i18n';
import { sinceKey, type Tally } from './versionsPure';
export * from './versionsPure';

/** « 11 en 4.0.2 · 11 en 3.9.2 · 1 arrêté · 1 non lu ». */
export function tallyParts(t0: Tally, join: string): string {
  const parts = t0.versions.map((x) => t('versions.in', { n: x.n, v: x.label }));
  if (t0.down) parts.push(tn('versions.down' as PluralKey, t0.down));
  if (t0.unread) parts.push(tn('versions.unread' as PluralKey, t0.unread));
  return parts.join(join);
}
/** The line of the strip at the top of the pages (brokers away or unread are « sans version »). */
export function stripLine(t0: Tally): string {
  const parts = t0.versions.map((x) => t('versions.in', { n: x.n, v: x.label }));
  const none = t0.down + t0.unread;
  if (none) parts.push(tn('versions.none' as PluralKey, none));
  return parts.join(' · ');
}
export const headline = (t0: Tally) => t('versions.headline', { parts: tallyParts(t0, ', ') });
/** « Depuis 01:19 (1 h 28). … » (the key says « at least » and the alert, see `sinceKey`). */
export const sinceLine = (t0: Tally, now: number, upgrade = false): string => t(sinceKey(t0, now, upgrade) as Key, { at: sinceSaid(t0.since, now, (day, time) => t('versions.since.on', { day, time })), age: duration(Math.max(0, now - t0.since)) });

/** The sentence of a note of a demotion or a return (`code`, and its `detail` when it has one: « job:count » for an overlap). */
export function noteText(code: string, detail?: string): string {
  const [job, n] = (detail ?? '').split(':');
  return t(`placement.note.${code}` as Key, { detail: detail ?? '', job: job ?? '', n: n ?? '' });
}
