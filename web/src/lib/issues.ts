// Words of "what is wrong": the API gives a kind and figures, the interface
// says it. Also what an issue points at on the map.
import { ARROWS } from './lagtrend';
import { netPct } from './lagtrendText';
import { pauseReason, replayReason } from './actions';
import type { ClusterMap, Issue, IssueFocus } from './api';
import { departureKey } from './departure';
import { aboutClock, bytes, duration, fullDate, num, pct, sinceClock, timeOfDay } from './format';
import { t, tk, tn, type PluralKey, type Key } from './i18n';
import { eachBroker } from './reading.svelte';
import { windowHelp } from './flow';
import { writeIssueLine } from './writes/alertSaid';
import type { WriteWords } from './writes/said';
import { isShippedRule, relativeReading, ruleCondition, ruleFact, ruleHost, ruleScope, ruleSubject } from './rules';
import { factorWords } from './topologyText';
import { SATURATION_SEVERE_DAYS, fullDelayHours } from './saturation';
import { brokerPath, groupPath, machinePath, topicPath } from './objectPath';

/** Late replicas are told by broker, or by rack or machine when several brokers of one lag together. */
const lateDomain = (i: Issue): PluralKey =>
  i.focus.rack ? 'issue.replicas_out_of_isr.rack' : i.focus.machine ? 'issue.replicas_out_of_isr.machine' : 'issue.replicas_out_of_isr';

/** The verdicts a group that nobody reads can have, in the order the title says them. */
const STOPPED_VERDICTS = ['stopped', 'retention', 'unknown'] as const;

/** « : 1 arrêté, 1 rattrapé par la rétention, 1 indéterminé »: the count of the card of the groups without a reader, by verdict. */
function stoppedCounts(i: Issue): string {
  const by = i.by_verdict ?? {};
  const parts = STOPPED_VERDICTS.filter((v) => by[v]).map((v) => tn(`issue.stopped_with_lag.v.${v}` as const, by[v]));
  return parts.length ? t('issue.stopped_with_lag.counts', { list: parts.join(', ') }) : '';
}

/** A problem has a start when it is dated and is not a state of the cluster itself. */
export const dated = (it: Issue): boolean => !!it.since && it.kind !== 'broker_mute' && it.kind !== 'cert_expiring' && it.kind !== 'cluster_changed' && it.kind !== 'storage_failed';

export function issueTitle(i: Issue, at: number = Date.now()): string {
  const subject = i.subject ?? '';
  const n = i.counts.partitions ?? 0;
  switch (i.kind) {
    case 'rack_lost':
      return t('issue.rack_lost', { subject });
    case 'machine_lost':
      return t('issue.machine_lost', { subject });
    case 'broker_lost':
      return t('issue.broker_lost', { subject });
    case 'broker_mute':
      return t('issue.broker_mute', { subject });
    case 'partitions_offline':
      return tn('issue.partitions_offline', n);
    case 'under_min_isr':
      return tn('issue.under_min_isr', n);
    case 'replicas_out_of_isr':
      return tn(lateDomain(i), n, { subject });
    case 'reassignment':
      return tn('issue.reassignment', n);
    case 'exposed_broker':
      return tn('issue.exposed_broker', i.total);
    case 'exposed_machine':
      return tn('issue.exposed_machine', i.total);
    case 'exposed_rack':
      return tn('issue.exposed_rack', i.total);
    case 'stopped_with_lag':
      return `${tn('issue.stopped_with_lag', i.total)}${stoppedCounts(i)}`;
    case 'growing_lag':
      return tn('issue.growing_lag', i.total);
    case 'group_late':
      return tn('issue.group_late', i.total);
    case 'group_rebalancing':
      return tn('issue.group_rebalancing', i.total);
    case 'group_member_lagging':
      return tn('issue.group_member_lagging', i.total);
    case 'group_stuck':
      return tn('issue.group_stuck', i.total);
    case 'group_emptied':
      return tn('issue.group_emptied', i.total);
    case 'group_coordinator_lost':
      return tn('issue.group_coordinator_lost', i.total);
    case 'members_unbalanced':
      return tn('issue.members_unbalanced', i.total);
    case 'eager_rebalances':
      return tn('issue.eager_rebalances', i.total);
    case 'brokers_versions_mixed':
      return tn('issue.brokers_versions_mixed', i.total);
    case 'leadership_away':
      return i.counts?.partitions === undefined ? t('issue.leadership_away.unknown') : tn('issue.leadership_away', i.counts.partitions);
    case 'streams_single_copy':
    case 'streams_not_compacted':
    case 'streams_not_purged':
      return tn(`issue.${i.kind}`, i.total);
    case 'controllers_active':
      return tn('issue.controllers_active', i.total);
    case 'retention_risk':
      // « Caught » is said when each of them has a partition overrun; while one has none known, the retention threatens them.
      return tn(i.items?.length === i.total && i.items.every((x) => x.overrun) ? 'issue.retention_risk' : 'issue.retention_risk.near', i.total);
    case 'no_reader':
      return tn('issue.no_reader', i.total);
    case 'producer_silent':
      return tn('issue.producer_silent', i.total);
    case 'future_timestamp':
      return tn('issue.future_timestamp', n);
    case 'disk_full':
      return tn('issue.disk_full', i.total);
    case 'log_dir_offline':
      return tn('issue.log_dir_offline', i.total, { subject });
    case 'disk_imbalance':
      return t('issue.disk_imbalance');
    case 'collection_failed':
      return t('issue.collection_failed');
    case 'collection_partial':
      return tn('issue.collection_partial', i.total);
    case 'storage_failed':
      return t('issue.storage_failed');
    case 'cluster_changed':
      return t('issue.cluster_changed');
    case 'reading_incomplete':
      return t('issue.reading_incomplete');
    case 'group_no_position':
      return tn('issue.group_no_position', i.total);
    case 'leaders_not_preferred':
      return tn('issue.leaders_not_preferred', n);
    case 'registry_unreachable':
      // The subject is the HTTP code of a registry that answers and cannot be used; none when no address answers; not_started when
      // the client could not even be built (the detail says why).
      if (subject === 'not_started') return t('issue.registry_unreachable.notStarted');
      return subject ? t('issue.registry_unreachable.unusable', { code: subject }) : t('issue.registry_unreachable');
    case 'move_paused':
      return t('issue.move_paused', { reason: pauseReason(subject) });
    case 'replay_paused':
      return t('issue.replay_paused', { reason: replayReason(subject) });
    case 'connector_failed':
      return t('issue.connector_failed', { subject });
    case 'connect_unreachable':
      return t('issue.connect_unreachable', { subject });
    case 'connector_dlq':
    case 'connect_worker_unusable':
    case 'connect_tasks_unassigned':
      return t(`issue.${i.kind}`, { subject });
    case 'metadata_log_unreadable':
      return t('issue.metadata_log_unreadable');
    case 'quorum_unreadable':
      return t('issue.quorum_unreadable');
    case 'agent_silent':
      return tn('issue.agent_silent', i.total);
    case 'host_agent_silent':
      return tn('issue.host_agent_silent', i.total);
    case 'request_threads_saturated':
    case 'network_threads_saturated':
      return tn(`issue.${i.kind}`, i.total);
    case 'host_disk_full':
      return tn('issue.host_disk_full', i.total);
    case 'disk_saturation':
      return tn('issue.disk_saturation', i.total);
    case 'host_disk_saturation':
      return tn('issue.host_disk_saturation', i.total);
    case 'rule_crossed':
      return writeIssueLine(i, { t, tn } as unknown as WriteWords) ?? tn(`issue.rule_crossed.${ruleScope(i)}`, i.total, { subject: ruleSubject(i) });
    case 'cert_expiring':
      return certTitle(i, at);
    case 'controller_lost':
      return i.quorum?.unread ? t('issue.controller_lost.unread') : tn('issue.controller_lost', i.total, { id: i.items?.[0]?.name ?? '' });
    case 'broker_fenced':
      return t('issue.broker_fenced', { subject });
  }
}

/** One sentence: what the kind means and what to expect. */
export const issueHelp = (i: Issue): string =>
  i.kind === 'replicas_out_of_isr' && i.counts.brokers
    ? t('issue.replicas_out_of_isr.group.help')
    : i.kind === 'controller_lost' && i.quorum?.unread
      ? t('issue.controller_lost.unread.help')
      : isShippedRule(i)
        ? t(`rules.thr.${i.subject}.help` as Key)
        : t(`issue.${i.kind}.help` as Key);

/**
 * An error of a partial reading, in words: `commits: 3 groups: not authorized` is « Positions de groupes non lues (3) ».
 * The text of the broker stays as it is when the part that failed is not known.
 */
export function partialLabel(name: string): string {
  // The texts the readings give with no area in front: a broker that does not answer, the partitions with no leader to ask the bounds of.
  const down = /^broker (\d+) \((.+)\) is not available$/.exec(name);
  if (down) return t('issue.partial.broker_down', { id: down[1], address: down[2] });
  const leaderless = /^(\d+) partitions without a leader$/.exec(name);
  if (leaderless) return tn('issue.partial.no_leader', Number(leaderless[1]));
  const dirs = /^log dirs of broker (\d+): /.exec(name);
  if (dirs) return t('issue.partial.log_dirs_of', { id: dirs[1] });
  const m = /^([a-z]+(?: [a-z]+)*): (?:(\d+) )?/.exec(name);
  const label = m ? tk(`issue.partial.${m[1].replace(' ', '_')}`, {}, '') : '';
  // A reading that ran out of time says so, whatever the area (« metadata: context deadline exceeded »).
  const late = TIMED_OUT.test(name);
  if (!label) return late ? t('issue.partial.timeout_only') : name;
  if (late) return t('issue.partial.timeout', { what: label });
  return m![2] ? `${label} (${m![2]})` : label;
}

/** The texts of the readings that ran out of time (Go: context deadline, net: i/o timeout). */
const TIMED_OUT = /context deadline exceeded|i\/o timeout/;

/**
 * The error of a reading that failed as a whole, in words, by its cause when it is known: the time that ran out, the
 * authentication, the TLS, the refused connection, the unknown host (the texts of the Kafka client and of Go's net). The
 * server puts `metadata: ` before all of them, which says nothing of what was not read: this is not a partial reading.
 */
export function failureLabel(raw: string): string {
  if (TIMED_OUT.test(raw)) return t('issue.partial.timeout_only');
  if (/SASL|authentication failed/i.test(raw)) return t('issue.failed.auth');
  if (/x509|tls:|certificate/i.test(raw)) return t('issue.failed.tls');
  if (/connection refused/i.test(raw)) return t('issue.failed.refused');
  if (/no such host/i.test(raw)) return t('issue.failed.host');
  return t('issue.failed.other');
}

export interface Fact {
  text: string;
  /** The raw text a fact puts in words, kept in its bubble. */
  title?: string;
  tone?: 'severe' | 'warn';
}

/** Brokers told as a choice: « 2 », « 2 ou 3 », « 2, 3 ou 4 ». */
export function orList(ids: number[]): string {
  const names = ids.map(String);
  return names.length < 2 ? names.join('') : `${names.slice(0, -1).join(', ')}${t('elr.or')}${names[names.length - 1]}`;
}

/** What the eligible leader replicas say of the partitions of a problem (Kafka 4.x); nothing when the ELR was not read. */
function elrFacts(i: Issue): Fact[] {
  const elr = i.elr;
  if (!elr) return [];
  const first =
    i.kind === 'partitions_offline'
      ? tn('issue.partitions_offline', i.counts.offline ?? 0)
      : i.kind === 'under_min_isr'
        ? tn('issue.under_min_isr', i.counts.under_min_isr ?? 0)
        : tn('fact.elr.lost', (i.counts.offline ?? 0) + (i.counts.under_min_isr ?? 0));
  const out: Fact[] = [
    {
      text: elr.resumable > 0 ? `${first}, ${tn('fact.elr.resume', elr.resumable)} ${tn('fact.elr.back', elr.brokers.length, { b: orList(elr.brokers) })}` : `${first} : ${t('fact.elr.none')}`,
    },
  ];
  if (elr.emptied) out.push({ text: tn('fact.elr.emptied', elr.emptied), tone: 'severe' });
  return out;
}

/** The facts of a line are long sentences, which wrap instead of being cut. */
export const factsWrap = (i: Issue): boolean => i.kind === 'broker_mute' || i.kind === 'controller_lost' || !!i.elr;

function partitionFacts(i: Issue): Fact[] {
  const c = i.counts;
  const out: Fact[] = [];
  if (c.offline) out.push({ text: t('fact.offline', { n: num(c.offline) }), tone: 'severe' });
  if (c.under_min_isr) out.push({ text: t('fact.underMin', { n: num(c.under_min_isr) }), tone: 'severe' });
  if (c.under_replicated) out.push({ text: t('fact.underReplicated', { n: num(c.under_replicated) }), tone: 'warn' });
  return out;
}

/** The key figures of a line, the worst first. */
export function issueFacts(i: Issue): Fact[] {
  const names = () => (i.items ?? []).slice(0, 2).map((it) => it.name);
  const others = (shown: number): Fact[] => (i.total > shown ? [{ text: tn('issue.others', i.total - shown) }] : []);
  switch (i.kind) {
    case 'rack_lost':
    case 'machine_lost':
    case 'broker_fenced':
    case 'broker_lost': {
      const brokers: Fact[] = i.kind === 'broker_lost' || i.kind === 'broker_fenced' ? [] : [{ text: tn('fact.brokers', i.counts.brokers ?? 0) }];
      const dep = i.departure;
      const departure: Fact[] = dep ? [{ text: t(departureKey(dep) as Key) }] : [];
      return [...brokers, ...departure, { text: tn('fact.partitions', i.counts.partitions ?? 0) }, ...partitionFacts(i), ...elrFacts(i)];
    }
    case 'replicas_out_of_isr':
      // Several brokers of one rack or machine: how many, then the topics.
      return [...(i.counts.brokers ? [{ text: tn('fact.brokers', i.counts.brokers) }] : []), { text: tn('fact.topics', i.total) }];
    case 'partitions_offline': // what it means, in the card and not only in its help
      return [{ text: t('fact.noLeader'), tone: 'severe' }, { text: tn('fact.topics', i.total) }, ...elrFacts(i)];
    case 'under_min_isr':
      return [{ text: tn('fact.topics', i.total) }, ...elrFacts(i)];
    case 'reassignment':
      return [{ text: tn('fact.topics', i.total) }];
    case 'controller_lost': {
      // What the quorum still allows: the voters that answer out of all of them.
      const q = i.quorum;
      if (!q) return [];
      // The quorum no longer answers its reading: how many voters it had, and nothing of how many answer.
      if (q.unread) return [{ text: tn('issue.controller_lost.unread.facts', q.voters), tone: 'severe' }];
      const r = q.responding ?? 0;
      return i.severity === 'severe'
        ? [{ text: tn('issue.controller_lost.lost', r, { v: num(q.voters) }), tone: 'severe' }]
        : [{ text: t('issue.controller_lost.holds', { r: num(r), v: num(q.voters) }), tone: 'warn' }];
    }
    case 'stopped_with_lag':
    case 'growing_lag':
    case 'group_late':
    case 'group_stuck':
      return [{ text: tn('fact.lag', i.counts.lag ?? 0) }, ...(i.total === 1 ? names().map((text) => ({ text })) : [])];
    case 'retention_risk': {
      // The groups, each with its caught partitions and its next deadline when the server dates them.
      const shown = (i.items ?? []).slice(0, 2);
      return [...shown.map((it) => ({ text: [it.name, retentionLine(it)].filter(Boolean).join(' · ') })), ...others(shown.length)];
    }
    case 'disk_full':
    case 'disk_imbalance':
      return (i.items ?? []).slice(0, 2).map((it) => ({ text: t('fact.diskUsed', { name: it.name, n: num(it.value) }) }));
    case 'log_dir_offline': // the failed directories, by path: the broker is in the title
      return [...(i.items ?? []).slice(0, 2).map((it) => ({ text: it.name, tone: 'severe' as const })), ...others(Math.min(2, i.items?.length ?? 0))];
    case 'storage_failed': {
      // A full disk is said in our words, with where the history is kept and the room left there; any other error, as the
      // system says it. Since when, as a time of day: the age would say nothing of the hour the writes stopped.
      const since = i.since ? [{ text: t('fact.clusterSince', { at: timeOfDay(i.since) }) }] : [];
      if (i.cause !== 'disk_full') return [...(i.subject ? [{ text: i.subject }] : []), ...since];
      const d = i.disk;
      // A reader is told the room left, not where the history is kept.
      const room = !d ? [] : d.path ? [{ text: d.free === undefined ? t('fact.storageIn', { path: d.path }) : t('fact.storageRoom', { path: d.path, free: bytes(d.free) }) }] : d.free === undefined ? [] : [{ text: t('fact.storageFree', { free: bytes(d.free) }) }];
      return [{ text: t('fact.storageDiskFull'), tone: 'severe' as const }, ...room, ...since];
    }
    case 'collection_failed': // the error of the reading in our words, the raw text is in the bubble
      return i.subject ? [{ text: failureLabel(i.subject), title: i.subject }] : [];
    case 'collection_partial': // the first error in our words (the others are listed under it), the raw text is in the list
      return i.items?.length ? [{ text: partialLabel(i.items[0].name) }, ...(i.total > 1 ? [{ text: tn('issue.others', i.total - 1) }] : [])] : [];
    case 'move_paused':
      return [];
    case 'cluster_changed': {
      // The two ids, so that the one who reads can tell which address answers for which cluster.
      const c = i.cluster_change;
      // Since when, as a time of day: the readings stop while the problem lasts, so that the age the panel
      // counts from the date of the last reading would stay at zero.
      const since = i.since ? [{ text: t('fact.clusterSince', { at: timeOfDay(i.since) }) }] : [];
      return c ? [{ text: t('fact.clusterExpected', { id: c.expected }) }, { text: t('fact.clusterReceived', { id: c.received }), tone: 'severe' }, ...since] : since;
    }
    case 'reading_incomplete': {
      // What the reading lacks (a first reading has only the gap of partitions), then the broker that still knows it, or the doubt.
      const r = i.reading;
      if (!r) return [];
      return [
        ...(r.topics > 0 ? [{ text: tn('fact.readingTopics', r.topics) }] : []),
        ...(r.partitions > 0 ? [{ text: tn('fact.readingPartitions', r.partitions), tone: 'warn' as const }] : []),
        { text: r.broker !== undefined ? t('fact.readingBroker', { id: r.broker }) : t('fact.readingDoubt') },
      ];
    }
    case 'group_no_position': {
      // The group and its topics when it is alone (the title does not name it), the groups otherwise; the panel adds since when.
      const topics = i.total === 1 ? (i.items?.[0]?.topics ?? []) : [];
      const shown = topics.slice(0, 2);
      return i.total === 1
        ? [...names().map((text) => ({ text })), ...shown.map((text) => ({ text })), ...(topics.length > shown.length ? [{ text: tn('issue.others', topics.length - shown.length) }] : [])]
        : [...names().map((text) => ({ text })), ...others(names().length)];
    }
    case 'group_coordinator_lost': {
      // The broker that coordinated them at the last reading where they were read (the focus), said once.
      const ids = i.focus.brokers ?? [];
      const shown = ids.slice(0, 5);
      return [
        ...(shown.length ? [{ text: tn('fact.coordLost', shown.length, { brokers: shown.join(', ') }), tone: 'severe' as const }] : []),
        ...names().map((text) => ({ text })),
        ...others(names().length),
      ];
    }
    case 'members_unbalanced': {
      // Each group with its factor and its cause: the first two, the others counted.
      const shown = (i.items ?? []).slice(0, 2);
      return [...shown.map((it) => ({ text: [it.name, unbalancedLine(it)].filter(Boolean).join(' · ') })), ...others(shown.length)];
    }
    case 'leaders_not_preferred': // the brokers that should lead and do not, with how many partitions each lacks
      return [...(i.items ?? []).slice(0, 3).map((o) => ({ text: t('fact.leadersLacking', { broker: o.name, n: num(o.value ?? 0) }) })), ...others(Math.min(3, i.items?.length ?? 0))];
    case 'broker_mute': {
      // The title names the broker; the line gives the two dates, the panel adds no age to them.
      if (!i.since) return [];
      const since = timeOfDay(i.since, true);
      return [{ text: i.values_at ? t('fact.mute', { since, values: timeOfDay(i.values_at, true) }) : t('fact.muteFirst', { since }) }];
    }
    case 'metadata_log_unreadable': // the subject is the right the controller wants, when it refuses; the detail says the rest
      return i.subject ? [{ text: t('fact.metaLogRight', { right: i.subject }), tone: 'warn' }] : [];
    case 'quorum_unreadable': // the subject is the right the cluster wants, when it refuses DescribeQuorum
      return i.subject ? [{ text: t('fact.quorumRight', { right: i.subject }), tone: 'warn' }] : [];
    case 'connector_failed':
      return [
        ...(i.counts.failed_tasks ? [{ text: tn('fact.tasksFailed', i.counts.failed_tasks), tone: 'warn' as const }] : []),
        // The deepest pattern that the trace shows: a lead to check, said as one.
        ...(i.cause ? [{ text: t('fact.connectCause', { cause: tk(`connect.cause.${i.cause}`, {}, i.cause) }) }] : []),
      ];
    case 'connector_dlq':
      return i.counts.dead_letters ? [{ text: tn('fact.dlqEntries', i.counts.dead_letters), tone: 'warn' as const }] : [];
    case 'connect_worker_unusable': {
      // The detail is `<reason>[:<cause>]`: what was observed, and the cause when all the tasks give the same one.
      const [reason, cause] = (i.detail ?? '').split(':');
      return [
        ...(reason ? [{ text: tk(`fact.workerReason.${reason}`, {}, reason), tone: 'warn' as const }] : []),
        ...(i.counts.failed_tasks ? [{ text: tn('fact.tasksFailed', i.counts.failed_tasks) }] : []),
        ...(cause ? [{ text: t('fact.connectCause', { cause: tk(`connect.cause.${cause}`, {}, cause) }) }] : []),
      ];
    }
    case 'connect_tasks_unassigned':
      return [{ text: tn('fact.tasksUnassigned', i.total), tone: 'warn' as const }];
    case 'agent_silent':
      return (i.items ?? []).slice(0, 2).map((it) => ({ text: t('fact.brokerName', { name: it.name }) }));
    case 'request_threads_saturated':
    case 'network_threads_saturated':
      return (i.items ?? []).slice(0, 2).map((it) => ({ text: t('fact.threadsIdle', { name: it.name, n: num(it.value ?? 0) }), tone: it.value !== undefined && it.value < 10 ? 'severe' : 'warn' }));
    case 'host_disk_full':
      return (i.items ?? []).slice(0, 2).map((it) => ({ text: t('fact.mountUsed', { name: it.name, n: num(it.value ?? 0) }), tone: it.value !== undefined && it.value > 95 ? 'severe' : 'warn' }));
    case 'disk_saturation':
      return (i.items ?? []).slice(0, 2).map((it) => ({ text: t('fact.diskFillsIn', { name: it.name, d: fullDelayHours(it.value ?? 0) }), tone: (it.value ?? 0) < SATURATION_SEVERE_DAYS * 24 ? 'severe' : 'warn' }));
    case 'host_disk_saturation':
      return (i.items ?? []).slice(0, 2).map((it) => ({ text: t('fact.mountFillsIn', { name: it.name, d: fullDelayHours(it.value ?? 0) }), tone: (it.value ?? 0) < SATURATION_SEVERE_DAYS * 24 ? 'severe' : 'warn' }));
    case 'cert_expiring':
      return certFacts(i);
    case 'rule_crossed':
      // What the rule says, then its worst objects with their reading.
      return [
        { text: ruleCondition(i) },
        // A rate compared with a reference says the slice it was taken over.
        ...(i.items ?? []).slice(0, 2).map((it) => ({ text: ruleFact(i, it), ...(relativeReading(i, it)?.slice ? { title: windowHelp('slice') } : {}) })),
      ];
    default: {
      const shown = names();
      return [...shown.map((text) => ({ text })), ...others(shown.length)];
    }
  }
}

/** The kinds whose facts only name, again, the objects listed under them. */
const LISTED = new Set(['disk_full', 'disk_imbalance', 'log_dir_offline', 'retention_risk', 'members_unbalanced', 'leaders_not_preferred', 'collection_partial', 'agent_silent', 'request_threads_saturated', 'network_threads_saturated', 'host_disk_full', 'disk_saturation', 'host_disk_saturation', 'rule_crossed']);

/** The facts of a problem above the list of its objects: each thing is said once. */
export function factsBeyondItems(i: Issue): Fact[] {
  const facts = issueFacts(i);
  if (!i.items?.length || i.kind === 'cert_expiring') return facts;
  if (LISTED.has(i.kind)) return [];
  const names = new Set(i.items.map((o) => o.name));
  const others = i.total > 2 ? tn('issue.others', i.total - 2) : '';
  switch (i.kind) {
    case 'stopped_with_lag':
    case 'growing_lag':
    case 'group_late':
    case 'group_stuck':
      return facts.slice(0, 1);
    case 'group_coordinator_lost':
      return (i.focus.brokers ?? []).length ? facts.slice(0, 1) : [];
    case 'group_no_position':
      // The topics of a group alone are not in the list: they stay.
      return i.total === 1 ? facts.filter((f) => !names.has(f.text)) : [];
    default: {
      const kept = facts.filter((f) => !names.has(f.text));
      // Names alone, with their « and N others »: the list says both.
      return kept.length < facts.length && kept.every((f) => f.text === others) ? [] : kept;
    }
  }
}

/** What the value of an item counts, as a key of plural words. */
export function itemUnit(i: Issue): PluralKey | 'percent' | 'duration' | 'hours' | null {
  switch (i.kind) {
    case 'rack_lost':
    case 'machine_lost':
    case 'broker_lost':
    case 'broker_fenced':
    case 'partitions_offline':
    case 'under_min_isr':
    case 'replicas_out_of_isr':
    case 'reassignment':
    case 'leaders_not_preferred':
      return 'unit.partitions';
    case 'stopped_with_lag':
    case 'growing_lag':
    case 'group_late':
    case 'group_stuck':
      return 'unit.messages';
    case 'group_rebalancing':
    case 'eager_rebalances':
      return 'unit.rebalances';
    case 'group_no_position':
      return 'unit.topics';
    case 'disk_full':
    case 'disk_imbalance':
    case 'request_threads_saturated':
    case 'network_threads_saturated':
    case 'host_disk_full':
      return 'percent';
    case 'disk_saturation':
    case 'host_disk_saturation':
      return 'hours';
    case 'retention_risk':
      return 'duration';
    default:
      return null;
  }
}

/** The value of an object of a problem, in the unit of its kind; empty when it has no value or its kind has no unit. */
export function itemValue(i: Issue, value: number | undefined): string {
  const unit = itemUnit(i);
  if (value === undefined || unit === null) return '';
  if (unit === 'duration') return duration(value);
  if (unit === 'hours') return fullDelayHours(value);
  return unit === 'percent' ? pct(value) : tn(unit, value);
}

/**
 * The line of an object of the lag (growing_lag, stopped_with_lag, retention_risk): the slope with its net speed, since when it rises, and the
 * time it needs to empty, as the catch-up of the group says them. Empty when the group has none.
 */
export function lagLine(o: NonNullable<Issue['items']>[number], at: number): string {
  if (!o.trend) return '';
  // Stopped: nothing reads it, « no reading » (not « +100 % », which says nothing a person can use).
  const head = o.stopped ? t('lagtrend.main.noReading') : o.trend === 'stable' ? t('lagtrend.stable') : o.net_pct === undefined ? '' : netPct(o.net_pct);
  const since = o.trend === 'rising' && o.since ? ` ${t('issue.since', { at: sinceClock(o.since, at) })}` : '';
  const parts = [`${ARROWS[o.trend]} ${head}${since}`.trim()];
  if (o.drain_ms) {
    // The hour counts from the date of the reading of the offsets (drain_at less the time), never from the screen; under a minute, none.
    const hour = o.drain_at && o.drain_ms >= 60_000 ? `, ${aboutClock(o.drain_at - o.drain_ms, o.drain_ms)}` : '';
    parts.push(t('issue.lag.drain', { d: duration(o.drain_ms) }) + hour);
  }
  return parts.join(' · ');
}

/** The line of a stuck group: since when, how many of its partitions do not move, its lag. `at` is the date of the reading (Unix ms). */
export function stuckLine(o: NonNullable<Issue['items']>[number], at: number): string {
  const parts: string[] = [];
  if (o.since) parts.push(t('issue.since', { at: sinceClock(o.since, at) }));
  if (o.stalled && o.of) parts.push(tn(o.stalled_topics ? 'issue.group_stuck.frozenTopics' : 'issue.group_stuck.frozen', o.stalled, { of: num(o.of) }));
  parts.push(t('issue.group_stuck.waiting', { n: num(o.value ?? 0) }));
  return parts.join(' · ');
}

/** The line of a group caught by the retention: the partitions already caught, the nearest date at which another will be. Empty when the server says neither. */
export function retentionLine(o: NonNullable<Issue['items']>[number]): string {
  const parts: string[] = [];
  if (o.overrun) parts.push(tn('issue.retention_risk.overrun', o.overrun));
  if (o.next) parts.push(t('issue.retention_risk.next', { at: timeOfDay(o.next.at) }));
  return parts.join(' · ');
}

/** The line of a topic that holds a message dated in the future: how many partitions, and the date from which the purge goes on (`value`, absent when the topic does not delete by age). */
export function futureLine(o: NonNullable<Issue['items']>[number]): string {
  const l = (o.partitions ?? []).join(', ');
  const p = tn('issue.future_timestamp.parts', o.partitions?.length ?? o.of ?? 0, { l });
  const m = o.latest ? fullDate(o.latest) : '—';
  return o.value ? t('issue.future_timestamp.line', { p, m, d: fullDate(o.value) }) : t('issue.future_timestamp.line.open', { p, m });
}

/** The line of a group whose members share the partitions badly: the factor of the busiest and the cause (the split, the assignment, or a member that does nothing). */
export function unbalancedLine(o: NonNullable<Issue['items']>[number]): string {
  const parts: string[] = [];
  if (o.reading !== undefined) parts.push(t('issue.members_unbalanced.x', { x: factorWords(o.reading) }));
  if (o.cause) parts.push(tk(`issue.members_unbalanced.cause.${o.cause}`, {}, ''));
  return parts.join(' · ');
}

/** The line of a group that rebalances too often: « 9 redémarrages en 1 h, rééquilibrage le plus long 48 s ». */
export function rebalanceLine(o: NonNullable<Issue['items']>[number]): string {
  const parts = [tn('group.rebalances.restarts', o.value ?? 0)];
  if (o.longest_ms) parts.push(t('group.rebalances.longest', { d: duration(o.longest_ms) }));
  return parts.join(', ');
}

/** Where an object of an issue leads: its broker, the flow of its group, its topic. */
export function itemPath(i: Issue, base: string, name: string): { path: string; query?: Record<string, string> } {
  switch (i.kind) {
    case 'disk_full':
    case 'disk_imbalance':
    case 'disk_saturation':
    case 'leaders_not_preferred':
    case 'broker_mute':
    case 'agent_silent':
    case 'controllers_active':
    case 'request_threads_saturated':
    case 'network_threads_saturated':
      return { path: brokerPath(base, name) };
    case 'log_dir_offline':
      // The object is a path: it leads to the broker that holds the directory, the subject.
      return { path: brokerPath(base, i.subject ?? '') };
    case 'host_agent_silent':
      return { path: machinePath(base, name) };
    case 'host_disk_full':
    case 'host_disk_saturation':
      // The object is "<host> <mount point>": it leads to the host.
      return { path: machinePath(base, name.split(' ')[0]) };
    case 'rule_crossed':
      switch (ruleScope(i)) {
        case 'broker':
          return { path: brokerPath(base, name) };
        case 'host':
          return { path: machinePath(base, ruleHost(name)) };
        case 'group':
          return { path: groupPath(base, name) };
        default:
          // The curve of the topic carries the rule: its limit, its reference and where it was crossed.
          return { path: topicPath(base, name), query: { tab: 'activity', view: 'curves' } };
      }
    case 'retention_risk':
      // The corridor of retention of the group.
      return { path: groupPath(base, name), query: { view: 'topics', sub: 'retention' } };
    case 'stopped_with_lag':
    case 'group_late':
    case 'group_rebalancing':
    case 'group_member_lagging':
    case 'group_stuck':
    case 'group_emptied':
    case 'group_no_position':
    case 'group_coordinator_lost':
    case 'members_unbalanced':
      return { path: groupPath(base, name) };
    case 'eager_rebalances':
      // The rebalances of the group, where the note on its assignor (group-eager) is.
      return { path: groupPath(base, name), query: { view: 'activity' } };
    case 'growing_lag':
      return { path: `${base}/flow`, query: { group: name } };
    case 'producer_silent':
      // The curves of the topic show when its production stopped.
      return { path: topicPath(base, name), query: { tab: 'activity', view: 'curves' } };
    default:
      return { path: topicPath(base, name) };
  }
}

/** The one group of an issue, which then leads straight to its flow. */
export const onlyGroup = (i: Issue): string | undefined => (i.focus.groups?.length === 1 && i.total === 1 ? i.focus.groups[0] : undefined);

/** What a click lights on the map. */
export interface MapFocus {
  brokers: Set<number>;
  rack?: string;
  machine?: string;
}

/** Places an issue on the map: the zoom goes to the machine, or the rack, that contains all its brokers. */
export function mapFocus(f: IssueFocus, map: ClusterMap): MapFocus {
  const named = new Set<number>(f.brokers ?? []);
  const machines = new Set<string>();
  const racks = new Set<string>();
  eachBroker(map, (b, machine, rack) => {
    if (named.has(b.id)) {
      machines.add(machine);
      racks.add(rack);
    }
  });
  return {
    brokers: named,
    machine: f.machine ?? (machines.size === 1 ? [...machines][0] : undefined),
    rack: f.rack ?? (racks.size === 1 ? [...racks][0] : undefined),
  };
}

/** The Connect cluster and the connector of a problem of Kafka Connect: its subject is `<Connect cluster>/<connector>`, or the Connect cluster alone. */
export function connectTarget(i: Issue): Record<string, string | undefined> {
  const subject = i.subject ?? '';
  const cut = subject.indexOf('/');
  if ((i.kind === 'connector_failed' || i.kind === 'connector_dlq') && cut > 0) return { connect: subject.slice(0, cut), connector: subject.slice(cut + 1) };
  // The workers and the tasks without a worker open the panel of the Connect cluster (`?health=<connect>`); the subject of an unusable worker is `<Connect cluster>/<worker>`.
  if (i.kind === 'connect_worker_unusable' || i.kind === 'connect_tasks_unassigned') {
    const connect = cut > 0 ? subject.slice(0, cut) : subject;
    return { connect: connect || undefined, health: connect || undefined };
  }
  return { connect: subject || undefined };
}

type CertItem = NonNullable<Issue['items']>[number];

const DAY = 86_400_000;

/** A length of time in days, or in hours and minutes under a day: « 6 jours », « 5 h 20 ». */
export function certSpan(ms: number): string {
  const days = Math.floor(ms / DAY);
  return days >= 1 ? tn('unit.days', days) : duration(Math.max(ms, 0));
}

/** How many certificates an object stands for: its group, or itself. */
const certCount = (o: CertItem): number => o.group?.count ?? 1;

/** « Certificats : 1 expiré, 3 expirent sous 30 jours, le plus proche dans 6 jours »; the date of the reading `at` counts the days. */
function certTitle(i: Issue, at: number): string {
  const items = i.items ?? [];
  const sum = (list: CertItem[]) => list.reduce((n, o) => n + certCount(o), 0);
  const expired = items.filter((o) => o.expired);
  const coming = items.filter((o) => !o.expired);
  const parts: string[] = [];
  if (expired.length) {
    parts.push(tn('issue.cert_expiring.expired', sum(expired)));
    // Told alone, an expired certificate gives its age in the title; with others, the lines do.
    if (!coming.length) {
      const d = certSpan(at - (expired[0].not_after ?? at));
      parts.push(t(sum(expired) > 1 ? 'issue.cert_expiring.sinceOldest' : 'issue.cert_expiring.since', { d }));
    }
  }
  if (coming.length) {
    parts.push(tn('issue.cert_expiring.soon', sum(coming), { within: certSpan(i.within_ms ?? 0) }));
    parts.push(t('issue.cert_expiring.nearest', { d: certSpan((coming[0].not_after ?? at) - at) }));
  }
  return t('issue.cert_expiring', { parts: parts.join(', ') });
}

/** « grave : certificat client de Koncierge · alerte : 2 ». */
function certFacts(i: Issue): Fact[] {
  const items = i.items ?? [];
  const severe = items.filter((o) => o.severe);
  const warn = items.filter((o) => !o.severe);
  const out: Fact[] = [];
  if (severe.length) {
    const only = severe.length === 1 && certCount(severe[0]) === 1;
    out.push({
      text: only ? t('fact.cert.severe', { what: certSourceName(severe[0]) }) : t('fact.cert.severeMany', { n: severe.reduce((n, o) => n + certCount(o), 0) }),
      tone: 'severe',
    });
  }
  if (warn.length) out.push({ text: t('fact.cert.warn', { n: warn.reduce((n, o) => n + certCount(o), 0) }), tone: 'warn' });
  return out;
}

const certSourceName = (o: CertItem): string => t(`cert.source.${o.source ?? 'broker'}` as Key);

/** The last part of a path: the file of an authority, without its directory. */
const baseName = (path: string): string => path.slice(path.lastIndexOf('/') + 1) || path;

/** What a certificate of the problem is, in words: « Broker kafka-dc1-03:9093 », « 36 brokers, même échéance le 12/12/2026 ». */
export function certLabel(o: CertItem): string {
  const source = o.source ?? 'broker';
  if (o.group && o.group.count > 1) {
    return tn('issue.cert_expiring.group', o.group.count, { what: t(`cert.plural.${source}` as Key), date: fullDate(o.not_after ?? 0) });
  }
  const name = certSourceName(o);
  if (source === 'client') return o.subject ? `${name} (${o.subject})` : name;
  return `${name} ${source === 'authority' ? baseName(o.name) : o.name}`;
}

/** The whole name of an object, for its tooltip: the targets of a group, the path of a file, the subject. */
export function certFull(o: CertItem): string {
  const source = o.source ?? 'broker';
  const lines = o.group && o.group.count > 1 ? [...o.group.targets, ...(o.group.count > o.group.targets.length ? ['…'] : [])] : [o.name];
  if (o.subject && source !== 'client') lines.push(o.subject);
  return `${certSourceName(o)} · ${lines.join(', ')}`;
}

/** The certificate that ends first is not the leaf of its chain (the leaf outlasts it): says which one. */
export function certRole(o: CertItem): string {
  if ((o.role !== 'intermediate' && o.role !== 'root') || o.source === 'authority' || !o.subject) return '';
  return t(`issue.cert_expiring.role.${o.role}` as Key, { subject: o.subject });
}

/** « expire le 21/11/2026, dans 6 jours » or « expiré le 13/11/2026, depuis 2 jours ». `at` is the date of the reading. */
export function certLine(o: CertItem, at: number): string {
  const end = o.not_after ?? at;
  return o.expired ? t('issue.cert_expiring.lineExpired', { date: fullDate(end), d: certSpan(at - end) }) : t('issue.cert_expiring.line', { date: fullDate(end), d: certSpan(end - at) });
}

/** The days left of a certificate over the warning period, from 0 (ended) to 1: the length of its bar. */
export function certLeft(o: CertItem, within: number, at: number): number {
  if (o.expired || !within) return 0;
  return Math.min(1, Math.max(0, ((o.not_after ?? at) - at) / within));
}
