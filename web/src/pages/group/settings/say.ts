// What a rule of the Settings tab of a consumer group is called and says, in the boxes and the cells: its name, the measure of the moment and
// the condition under which it rings.
import { count, date, hour, part, per, span, when } from '../../../lib/groupSay';
import { t, tk, tn, tnk } from '../../../lib/i18n';
import { num } from '../../../lib/format';
import type { GroupModel } from '../../../lib/groupModel';
import { dateTime } from '../../../lib/format';
import type { Created, Rule } from './watch';

export const ruleName = (r: Rule): string => r.name ?? tk(`gsettings.rule.${r.kind}`, {}, r.kind);
export const longName = (r: Rule): string => r.name ?? tk(`alerts.kind.${r.kind}`, {}, ruleName(r));

/** « sonne si … » of a rule that watches, « muette si … » of one cut here. */
export function condition(r: Rule): string {
  if (r.name || (r.measure?.type === 'none' && (r.measure.why === 'share' || (r.measure.why === 'manual' && r.state === 'idle')))) return '';
  const n = r.measure?.type === 'rebalances' ? r.measure.threshold : 5;
  const key = `gsettings.${r.state === 'off' ? 'muted' : 'rings'}.${r.kind}`;
  return r.kind === 'group_rebalancing' ? tnk(key, n, {}, '') : tk(key, { n }, '');
}

const times = (v: number) => num(Math.round(v * 10) / 10);

/** The measure of the moment, in words. */
export function measureSay(r: Rule, model: GroupModel): string {
  const m = r.measure;
  if (m?.type === 'none' && m.why === 'share') return t('gsettings.m.noShare');
  if (m?.type === 'none' && m.why === 'manual') return t('gsettings.m.noManual');
  if (r.state === 'covered') return t('gsettings.m.covered', { name: tk(`alerts.kind.${r.by}`, {}, r.by ?? '') });
  if (r.state === 'idle' && m?.type !== 'none') return m?.type === 'members' && !m.count ? t('gsettings.m.noMember') : t('gsettings.m.nothing');
  if (r.name && (r as Created).unjudged) return t('gsettings.notJudgedHere');
  // A relative rule past its threshold has no figure to say: its sign says it.
  if (!m) return r.name && r.state !== 'unmeasured' ? '' : t('gsettings.unmeasured');
  switch (m.type) {
    case 'lag':
      return t('gsettings.m.unread', { v: count(m.lag) });
    case 'members':
      if (!m.count) return t('gsettings.m.noMember');
      return tn(r.state === 'off' ? 'gsettings.m.members' : 'gsettings.m.reading', m.count, { count: m.count });
    case 'margin': {
      if (m.reason) return t(m.reason === 'compacted' ? 'gsettings.m.compacted' : 'gsettings.m.noRetention');
      if (m.allRead) return t('gsettings.m.allRead');
      if (m.lost) return t('gsettings.why.lost', { p: part(m.lost, m.lag) });
      if (m.ms === null) return t('gsettings.unmeasured');
      const d = span(m.ms / 1000);
      if (m.open) return t('gsettings.m.marginOpen', { d });
      return m.retentionMs ? t('gsettings.m.margin', { d, r: span(m.retentionMs / 1000).replace(/ 0 h$/, '') }) : t('gsettings.m.marginOnly', { d });
    }
    case 'commits':
      return tn('gsettings.m.commits', m.perMinute, { v: per(m.perMinute) });
    case 'positions':
      return m.committed === m.total ? tn('gsettings.m.positions', m.total, { count: count(m.total) }) : t('gsettings.m.positionsOf', { n: count(m.committed), total: count(m.total) });
    case 'rebalances':
      if (m.hour) return m.count ? tn('gsettings.m.rebalancesHour', m.count, { count: count(m.count) }) : t('gsettings.m.noRebalanceHour');
      if (m.since !== null) return tn('gsettings.m.rebalancesLeast', m.count, { count: count(m.count) });
      if (!m.count) return t('gsettings.m.noRebalance');
      return model.cut ? t('gsettings.m.rebalancesFrom', { n: count(m.count), time: when(model.since, model.now) }) : tn('gsettings.m.rebalances', m.count, { count: count(m.count) });
    case 'coordinator':
      return t('gsettings.m.coordinator', { id: m.id });
    case 'shares':
      return t('gsettings.m.share', { x: times(m.worst) });
    case 'epoch':
      return t('gsettings.m.epoch', { n: m.at.filter(Boolean).length, total: m.at.length, epoch: m.epoch });
    case 'none':
      return t(m.why === 'classic' ? 'gsettings.m.noClassic' : 'gsettings.m.noConsumer');
    case 'threshold': {
      if (m.value === null) return t('gsettings.unmeasured');
      return m.metric === 'group.lag_seconds' ? t('gsettings.why.delay', { v: span(m.value), t: span(m.threshold) }) : t('gsettings.why.unreadThreshold', { v: count(m.value), t: count(m.threshold) });
    }
  }
}

/** « depuis » of a day: the hour of today, else the date. */
export const sinceDay = (s: number, now: number): string => (dateTime(s * 1000).slice(0, 5) === dateTime(now * 1000).slice(0, 5) ? hour(s) : date(s));
