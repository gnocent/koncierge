// The sentences of the sequel of the topology of the consumers (v32, lot B3b), figures 6, 8c, 8d and 8i of the mockup. Nothing is
// said that the server did not give: a window, a static member or a note that is absent leaves no sentence.
import type { GroupBroker, GroupEager, Reprocess, ReprocessReason, StaticGone } from './api';
import { duration, num, timeOfDay } from './format';
import { t } from './i18n';

/** Fig. 8d, the column of the list: « 96 000 » (about: the offsets jumped), or a dash. */
export function reprocessCell(r: Reprocess | undefined): string {
  return r ? num(r.messages) : '—';
}

/** Why the column has no figure: the tip of the dash. Empty when the stream is not what is missing. */
export function reprocessWhy(reason: ReprocessReason | undefined): string {
  return reason ? t(`group.reprocess.why.${reason}`) : '';
}

/** Fig. 8d, the page of a group: « valide toutes les 4 min : un arrêt brutal lui fait relire environ 96 000 messages ». Absent when not known. */
export function reprocessPhrase(r: Reprocess | undefined): string {
  return r ? t('group.reprocess.phrase', { every: duration(r.every_ms), n: num(r.messages) }) : '';
}

/** Fig. 8i: « ses partitions sont menées par 9 brokers ; le broker 7 en mène 3, qui portent 16 100 messages de retard sur 18 900 ». The first is the one that leads most. */
export function brokersPhrase(brokers: GroupBroker[] | undefined): string {
  if (!brokers?.length) return '';
  const top = brokers[0];
  const total = brokers.reduce((s, b) => s + (b.lag ?? 0), 0);
  const head = t(brokers.length === 1 ? 'group.brokers.one' : 'group.brokers.many', { n: brokers.length });
  if (brokers.length === 1 || top.lag === undefined || total <= 0) return head;
  return `${head} ; ${t('group.brokers.top', { broker: top.id, n: top.partitions, lag: num(top.lag), total: num(total) })}`;
}

/** Fig. 8c: the member with a static instance that is gone, up to the date its place expires; nothing before the validation was last seen. */
export function staticGonePhrase(g: StaticGone, now: number): string {
  return t('group.static.phrase', { instance: g.instance, since: duration(now - g.last_commit), n: g.partitions.length, at: timeOfDay(g.not_before) });
}

/** Why no static member is judged (the session delay is not known since Koncierge started). */
export function staticReasonPhrase(reason: string | undefined): string {
  return reason === 'session_unknown' ? t('group.static.unknown') : '';
}

/** Fig. 6: the assignor that stops every member at each rebalance. The sentence on the setting is left to the groups that have one (Connect says `default`). */
export function eagerPhrase(group: string, e: GroupEager | undefined): string {
  if (!e) return '';
  const head = t(e.at_least ? 'group.eager.atLeast' : 'group.eager.head', { group, assignor: e.assignor, members: e.members, n: e.count });
  return e.assignor === 'default' ? head : `${head} ${t('group.eager.fix', { assignor: e.assignor })}`;
}
