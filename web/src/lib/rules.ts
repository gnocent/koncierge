// The thresholds of the operators (server: internal/rules): how a problem of the kind rule_crossed
// words its rule and its objects. The server gives the metric, the comparator, the value in the
// unit of the metric and, for each object, its last reading in that unit.
import type { ClusterRule, Issue } from './api';
import { duration, num, rate } from './format';
import { t } from './i18n';
import { metricValue } from './metrics';
import { thrNum } from './ruleSave';

const SHIPPED_THRESHOLDS = ['produce_failures', 'fetch_failures', 'file_descriptors', 'broker_restarts', 'writes_throttled', 'slow_writes'];

/** A shipped threshold (named by the code, the underscore being refused to the operators). */
export const isShippedRule = (i: Issue): boolean => i.kind === 'rule_crossed' && SHIPPED_THRESHOLDS.includes(i.subject ?? '');

/** How a problem of a rule names it: a shipped threshold by its title, the name an operator gave to the others. */
export const ruleSubject = (i: Issue): string => (isShippedRule(i) ? t(`rules.thr.${i.subject}.title` as never, { n: thrNum(i.rule?.unit ?? '', i.rule?.value ?? 0) }) : (i.subject ?? ''));

export type RuleScope = 'broker' | 'host' | 'group' | 'topic';

/** What the objects of a rule are, by the scope of its metric. */
export function ruleScope(i: Issue): RuleScope {
  const scope = i.rule?.metric.split('.')[0];
  return scope === 'broker' || scope === 'host' || scope === 'group' ? scope : 'topic';
}

/** A value in the unit of a metric: a rate is written as everywhere else, `120 msg/s`. */
export const ruleUnitValue = (unit: string, v: number): string => (unit === 'messages/s' ? t('flow.rate', { n: rate(v) }) : metricValue(unit, v));

/** A reading of an object, in the unit of the metric of the rule. */
export const ruleReading = (i: Issue, v: number): string => ruleUnitValue(i.rule?.unit ?? '', v);

/** What a sentence about a rule needs of it: what a problem (`Issue.rule`) and the rules of a cluster both give. */
export type RuleTerms = Pick<ClusterRule, 'metric' | 'op' | 'value' | 'unit' | 'for' | 'vs' | 'floor' | 'and'>;

/** The conditions added to the main one, in words: ` et group.lag_messages > 1 000`; empty for a rule without. */
export const andPhrase = (and?: RuleTerms['and']): string => (and ?? []).map((c) => ` ${t('rule.and', { metric: c.metric, op: c.op, value: ruleUnitValue(c.unit, c.value) })}`).join('');

/** A variation in percent, with its sign: `−75 %`, `+300 %`. */
export function signedPercent(n: number): string {
  const r = Math.round(n);
  return `${r < 0 ? '−' : r > 0 ? '+' : ''}${num(Math.abs(r))} %`;
}

/** The words of what a relative rule compares with: an hour earlier, yesterday, or the other brokers of the rack. */
const vsKey = (vs: RuleTerms['vs']) => (vs === '1h' ? 'rule.vs.1h' : vs === 'peers' ? 'rule.vs.peers' : 'rule.vs.1d');

/**
 * What a relative rule says, in words: `topic.produced a chuté de plus de 50 % par rapport à hier`, `broker.produce_p99_ms a augmenté de plus de 80 % par rapport aux autres brokers du rack`.
 * A threshold that is not a fall under zero or a rise over it is written as the variation it compares.
 */
export function relativeSentence(r: RuleTerms): string {
  const ref = t(vsKey(r.vs));
  const strict = r.op === '<' || r.op === '>';
  const vars = { metric: r.metric, n: num(Math.abs(r.value)), ref };
  if ((r.op === '<' || r.op === '<=') && r.value < 0) return t(strict ? 'rule.rel.fall' : 'rule.rel.fallEq', vars);
  if ((r.op === '>' || r.op === '>=') && r.value > 0) return t(strict ? 'rule.rel.rise' : 'rule.rel.riseEq', vars);
  return t('rule.rel.other', { metric: r.metric, op: r.op, n: signedPercent(r.value), ref });
}

/** The condition of a rule, relative or not, with how long it must hold: `broker.network_idle < 30 % · pendant 5 min`. */
export function ruleSentence(r: RuleTerms): string {
  const base = (r.vs ? relativeSentence(r) : `${r.metric} ${r.op} ${ruleUnitValue(r.unit, r.value)}`) + andPhrase(r.and);
  return r.for > 0 ? `${base} · ${t('rule.for', { d: duration(r.for) })}` : base;
}

/** What the rule compares, such as `broker.network_idle < 30 % · for 5 min`. */
export function ruleCondition(i: Issue): string {
  return i.rule ? ruleSentence(i.rule) : (i.subject ?? '');
}

type RuleItem = NonNullable<Issue['items']>[number];

/**
 * An object of a relative rule, in its parts: the reading, what it measures when it is a rate (`sur 5 min`: the
 * mean of the last slice of 5 minutes that is over, not the speed of this moment that the topic shows), then the
 * reference it was compared with and the variation (`120 msg/s`, `contre 480 msg/s hier à la même heure (−75 %)`);
 * null for an absolute rule, or when the server gave no reference.
 */
export function relativeReading(i: Issue, o: RuleItem): { value: string; slice: string; against: string; share: number } | null {
  const r = i.rule;
  if (!r?.vs || o.reading === undefined || o.reference === undefined) return null;
  const change = o.change ?? (o.reference > 0 ? ((o.reading - o.reference) / o.reference) * 100 : undefined);
  const against = t('rule.rel.against', {
    ref: ruleUnitValue(r.unit, o.reference),
    when: t(r.vs === '1h' ? 'rule.rel.when1h' : r.vs === 'peers' ? 'rule.rel.whenPeers' : 'rule.rel.when1d'),
    change: change === undefined ? '—' : signedPercent(change),
  });
  return { value: ruleUnitValue(r.unit, o.reading), slice: r.unit === 'messages/s' ? t('rule.rel.slice') : '', against, share: Math.min(Math.abs(change ?? 0) / 100, 1) };
}

/** An object of a rule as the card says it when it is closed: `prod.paiements : 120 msg/s (−75 %)`. */
export function ruleFact(i: Issue, o: RuleItem): string {
  const rel = relativeReading(i, o);
  if (rel) return t('fact.ruleChange', { name: o.name, v: rel.slice ? `${rel.value} ${rel.slice}` : rel.value, change: o.change === undefined ? '—' : signedPercent(o.change) });
  return t('fact.ruleReading', { name: o.name, v: o.reading === undefined ? '—' : ruleReading(i, o.reading) });
}

/** The host of an object of a rule on hosts: "<host>" or "<host>:<mount point or device>". */
export const ruleHost = (name: string): string => name.split(':')[0];
