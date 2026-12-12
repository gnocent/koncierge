// The rebalances of a group, told by the events of its page: the cause in a few words, and the spans that the curves and the heatmap mark.
import type { StoredEvent } from './api';
import { duration, timeOfDay } from './format';
import { t, tn } from './i18n';
import type { Key } from './i18n';
import type { Band } from './period';
import { rebalanceEvents } from './rebalanceRibbon';

/** The seconds that a rebalance seen between two captures is given, when its length is not known: the margin of a capture. */
const UNSEEN_S = 15;

const count = (v: unknown): number => (Array.isArray(v) ? v.length : 0);

/** Why a rebalance happened, in a few words: who came and who went. */
export function rebalanceCause(e: StoredEvent): string {
  const d = e.details;
  if (d.baseline) return t('group.cause.first');
  const [joined, left] = [count(d.joined), count(d.left)];
  if (joined && left) return t('group.cause.both', { left, joined });
  if (left) return tn('group.cause.left', left);
  if (joined) return tn('group.cause.joined', joined);
  return t('group.cause.moved');
}

export { rebalanceEvents };

/**
 * The spans of the rebalances for the curves and the heatmap. An exact one ends at its date and began `duration_ms` before; one seen between two
 * captures spans them. `open` is a rebalance that is not over (the state of the group says it): it began at the latest change, and has no end.
 * `href` gives the link of the badge of an event.
 */
export function rebalanceBands(events: StoredEvent[], open: { since?: number; cause: string } | undefined, href: (e: StoredEvent) => string, openHref: string): Band[] {
  const bands: Band[] = rebalanceEvents(events).map((e) => {
    const to = e.ts_hi / 1000;
    const dur = typeof e.details.duration_ms === 'number' ? e.details.duration_ms / 1000 : 0;
    const from = e.type === 'group_rebalanced' ? to - (dur > 0 ? dur : UNSEEN_S) : Math.min(e.ts_lo / 1000, to - UNSEEN_S);
    const span = `${timeOfDay(from * 1000)} – ${timeOfDay(to * 1000)}`;
    return { from, to, title: t('group.band.title', { span, cause: rebalanceCause(e) }), href: href(e) };
  });
  // The start of a rebalance in progress is known only when a change of the period says it; otherwise it is drawn from the margin of a capture and said without a time.
  if (open) bands.push({ from: (open.since ?? Date.now() - UNSEEN_S * 1000) / 1000, open: true, title: open.since === undefined ? t('group.band.openUnknown', { cause: open.cause }) : t('group.band.open', { since: timeOfDay(open.since), cause: open.cause }), href: openHref });
  return bands;
}

/** The leader of a rebalance read in the stream and the time it took to compute the assignment (v31, lot B3): both absent for a change that only two captures saw, or one read before the stream gave them. */
export function rebalanceLeaderOf(e: StoredEvent): { who?: string; host?: string; assignMs?: number } {
  const d = e.details;
  const who = typeof d.leader === 'string' && d.leader !== '' ? d.leader : typeof d.leader_member === 'string' && d.leader_member !== '' ? d.leader_member : undefined;
  return {
    who,
    host: typeof d.leader_host === 'string' && d.leader_host !== '' ? d.leader_host : undefined,
    assignMs: typeof d.assign_ms === 'number' && d.assign_ms > 0 ? d.assign_ms : undefined,
  };
}

/**
 * The erased positions of a group (v32, lot B3b, figure 8b), marked on the curves: a narrow band at the instant of the erasure, whose title says
 * the time and the cause in a few words. `href` gives the link of the badge of an event.
 */
export function removedBands(events: StoredEvent[], href: (e: StoredEvent) => string): Band[] {
  return events
    .filter((e) => e.type === 'offsets_removed')
    .map((e) => {
      const at = e.ts_hi / 1000;
      const cause = typeof e.details.cause === 'string' ? e.details.cause : 'unknown';
      return { from: at, to: at, title: t('group.removed.band', { at: timeOfDay(e.ts_hi), cause: t(`events.removed.${cause}` as Key) }), href: href(e) };
    });
}

/**
 * What a `group_clients_changed` event says (v33, lot B3c, figure 8a): the clients never seen and the ones gone, the counts whole. A new one
 * coincides with a deployment only when one reading bounds its arrival (`one_reading`); otherwise it is dated "between" the two readings when
 * both are known, and not dated when the lower bound is 0. A gone one is judged long after it left: it is said "seen at", never "between"
 * nor "coincides". Never a cause.
 */
export function clientsMoment(e: StoredEvent): string {
  const d = e.details;
  const n = typeof d.new_total === 'number' ? d.new_total : count(d.new);
  const g = typeof d.gone_total === 'number' ? d.gone_total : count(d.gone);
  const between = e.ts_lo > 0 && e.ts_lo < e.ts_hi;
  const fresh = !n ? '' : d.one_reading === true ? t('group.moment.clients', { said: tn('group.clients.new', n) }) : between ? `${tn('group.clients.new', n)} (${t('group.moment.between', { from: timeOfDay(e.ts_lo), to: timeOfDay(e.ts_hi) })})` : tn('group.clients.new', n);
  const after = goneAfter(num0(d.gone_min_ms), num0(d.gone_max_ms));
  const left = g ? t('group.moment.gone', { said: [tn('group.clients.gone', g), after].filter(Boolean).join(' '), at: timeOfDay(e.ts_hi) }) : '';
  return [fresh, left].filter(Boolean).join(', ');
}

const num0 = (v: unknown): number | undefined => (typeof v === 'number' && v > 0 ? v : undefined);

/** One span in the unit just below the day it reaches: days, hours, else minutes. */
function spanUnit(ms: number): { n: number; unit: 'days' | 'hours' | 'min'; text: string } {
  const h = Math.floor(ms / 3_600_000);
  if (h >= 24) return { n: Math.floor(h / 24), unit: 'days', text: tn('unit.days', Math.floor(h / 24)) };
  if (h >= 1) return { n: h, unit: 'hours', text: tn('unit.hours', h) };
  return { n: Math.max(1, Math.round(ms / 60_000)), unit: 'min', text: duration(Math.max(ms, 60_000)) };
}

/** « après 41 jours », or « après 12 à 41 jours » when the least and the greatest span differ; undefined when the server did not say. */
export function goneAfter(min?: number, max?: number): string | undefined {
  if (!min && !max) return undefined;
  const lo = spanUnit(min || (max as number));
  const hi = spanUnit(max || (min as number));
  if (lo.unit === hi.unit && lo.n === hi.n) return t('group.clients.goneAfter', { span: hi.text });
  return t('group.clients.goneAfterRange', { from: lo.unit === hi.unit ? String(lo.n) : lo.text, to: hi.text });
}

/** The new and gone clients marked on the curves: a narrow band at the instant of the event. */
export function clientsBands(events: StoredEvent[], href: (e: StoredEvent) => string): Band[] {
  return events
    .filter((e) => e.type === 'group_clients_changed')
    .map((e) => ({ from: e.ts_hi / 1000, to: e.ts_hi / 1000, title: t('group.moment.band', { at: timeOfDay(e.ts_hi), said: clientsMoment(e) }), href: href(e) }));
}
