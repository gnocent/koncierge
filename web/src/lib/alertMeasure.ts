// A figure of an alert in words, with its unit: the only place that writes one. An alert with no figure says the name of its
// kind, never 0. Pure: the words are given.
import type { AlertMeasure, FollowedAlert } from './api/alerts';
import { num, rate, shortDate } from './format.ts';
import { per, span } from './groupSay.ts';
import type { t, tn } from './i18n';
import { metricValue } from './metrics.ts';

interface Words { t: typeof t; tn: typeof tn }
type Key = Parameters<typeof t>[0];
type Plural = Parameters<typeof tn>[0];

/** What is counted in partitions depends on what is wrong with them. */
const PARTITIONS: Record<string, string> = { partitions_offline: 'offline', under_min_isr: 'min_isr', replicas_out_of_isr: 'isr', leaders_not_preferred: 'leaders', exposed_broker: 'exposed', exposed_machine: 'exposed', exposed_rack: 'exposed' };

/** What a rule reads, in words: the delay and the unread as for the alerts of the product, another metric by its title. */
export function metricSaid(metric: string, value: number | undefined, unit: string, { t, tn }: Words): string {
  const key = `rules.metric.${metric}`;
  const title = t(key as Key);
  const name = title === key || title === `?${key}` ? metric : title;
  if (value === undefined) return `${name} : ${t('al.card.cond.none')}`;
  if (metric === 'group.lag_seconds') return t('al.m.age', { v: span(value) });
  if (metric === 'group.lag_messages') return tn('al.m.unread', value);
  const v = unit === 'messages/s' ? t('flow.rate', { n: rate(value) }) : unit === 'count' || unit === 'partitions' ? num(value) : metricValue(unit, value);
  return t('al.m.metric', { metric: name, v });
}

/** A rule on the delay or the unread of a consumer group reads what the alerts of the product read. */
function plainMetric(m: AlertMeasure): AlertMeasure {
  if (m.what !== 'metric') return m;
  const metric = m.metric ?? m.name;
  return metric === 'group.lag_seconds' ? { ...m, what: 'age' } : metric === 'group.lag_messages' ? { ...m, what: 'unread' } : m;
}

const percent = (ratio: number) => `${num(Math.round(ratio * 100))} %`;

/** One figure in words, `now` in ms. */
function figure(m: AlertMeasure, kind: string, now: number, { t, tn }: Words): string {
  const v = m.value;
  const counted = (key: string) => tn(`al.m.${key}` as Plural, v);
  switch (m.what) {
    case 'age': return t('al.m.age', { v: span(v) });
    case 'duration': return t('al.m.duration', { v: span(v) });
    case 'used': return t('al.m.used', { v: percent(v) });
    case 'idle': return t('al.m.idle', { v: percent(v) });
    case 'full_in': return t('al.m.full_in', { v: span(v) });
    case 'silent_for': return t('al.m.silent_for', { v: span(v) });
    case 'ahead': return t('al.m.ahead', { v: span(v) });
    case 'margin': return t('al.m.margin', { v: span(v) });
    case 'until': return v > now ? t('al.m.until', { v: shortDate(v) }) : t('al.m.expired');
    case 'factor': return t('al.m.factor', { v: per(v) });
    case 'metric': {
      const said = metricSaid(m.metric ?? m.name, v, m.unit, { t, tn });
      return m.silent ? `${said} · ${m.at ? t('al.m.silent', { at: shortDate(m.at) }) : t('al.m.silent.nodate')}` : said;
    }
    case 'partitions': return counted(PARTITIONS[kind] ?? 'partitions');
    case 'erased': return counted(m.unit === 'topics' ? 'erased_topics' : 'erased_partitions');
    case 'unread':
    case 'restarts':
    case 'members':
    case 'topics': return counted(m.what);
  }
  // A figure this page does not know keeps its unit.
  return t(`alerts.kind.${kind}` as Key) + ` (${num(v)} ${m.unit})`;
}

/**
 * What is measured of an alert, the worst of its objects first (`measures[0]`). `objects` counts them by their kind
 * (« 3 topics »); `measured` is false when there is no figure and the text is the name of the kind.
 */
export function measureSaid(a: Pick<FollowedAlert, 'kind' | 'total' | 'measures'>, objects: string, now: number, words: Words): { text: string; measured: boolean } {
  const { t } = words;
  const first = a.measures?.[0];
  if (!first) return { text: t(`alerts.kind.${a.kind}` as Key), measured: false };
  const m = plainMetric(first);
  const lag = m.what === 'age' || m.what === 'unread';
  if (a.total <= 1) return { text: figure(m, a.kind, now, words), measured: true };
  if (lag) {
    const v = m.what === 'age' ? span(m.value) : figure(m, a.kind, now, words);
    return { text: t('al.m.lag.many', { n: num(a.total), v }), measured: true };
  }
  return { text: t('al.m.worst', { objects, v: figure(m, a.kind, now, words) }), measured: true };
}
