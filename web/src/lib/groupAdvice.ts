// « Que faire ? » of a consumer group: the codes of `advice` (lib/groupFacts.ts) turned into sentences, each with its gesture and the tab that
// shows its cause. Pure: the words come from `tr`, so that no catalogue and no page is loaded here.
import type { GroupDetail } from './api/groups.ts';
import type { Etat } from './frame.svelte';
import { advice, type Advice, type RebalanceEvent } from './groupFacts.ts';
import type { Key, PluralKey } from './i18n';

export interface AdviceOpts {
  /** The address of a tab of the page. */
  href: (view: string, extra?: Record<string, string | undefined>) => string;
  /** The tab on screen: a piece of advice does not lead to where the reader already is. */
  here?: string;
  /** Absent when nothing can be written. */
  skip?: (topic: string, partitions: number[]) => void;
  /** ms; a past date: nothing to do about it. */
  at: number | undefined;
  tr: {
    t: (key: Key, vars?: Record<string, string | number>) => string;
    tn: (key: PluralKey, n: number, vars?: Record<string, string | number>) => string;
    num: (n: number) => string;
    /** What follows « depuis »: the hour, its date before it on another day. */
    since: (ms: number) => string;
    lang: string;
  };
}

/** The tab that shows the cause; none for "nothing to do". */
const VIEW: Record<string, string> = {
  stuck: 'topics',
  retention: 'topics',
  coordNoLeader: 'description',
  coordAside: 'description',
  manualStopped: 'topics',
  manualIndiscernible: 'topics',
  staticGone: 'members',
  noMember: 'members',
  noMemberLost: 'topics',
  past: 'topics',
  catchingUp: 'topics',
  keepingPace: 'members',
  unreadTopic: 'topics',
  unheld: 'members',
  unheldTopic: 'members',
  slowTopic: 'topics',
  addMembers: 'members',
  addMembersCapped: 'members',
  addMembersCappedWidest: 'members',
  addMembersCappedTasks: 'members',
  slowMachine: 'members',
  slowMachineHalf: 'members',
  slowMachineQuiet: 'members',
  holder: 'members',
  flapping: 'activity',
  churnMost: 'activity',
  churnUnnamed: 'activity',
  churn: 'activity',
  range: 'members',
  hotPartitions: 'topics',
  evenShare: 'members',
  bestShare: 'members',
  unbalanced: 'members',
};

/** The codes whose sentence has a `.one` and a `.other` form, chosen by `n`, or else by `total`. */
const PLURAL = new Set(['unreadTopic', 'unheldTopic', 'slowTopic', 'manualStopped', 'manualIndiscernible', 'staticGone', 'past', 'addMembers', 'addMembersCapped', 'addMembersCappedWidest', 'addMembersCappedTasks', 'shareAdd', 'holder', 'churnUnnamed', 'churn', 'range', 'hotPartitions', 'evenShare', 'bestShare']);

/** Past this many, a list of partitions names the first ones and counts the others. */
const NAMED = 4;

function sentence({ code, values }: Advice, tr: AdviceOpts['tr']): string {
  const list = new Intl.ListFormat(tr.lang === 'fr' ? 'fr' : 'en-GB');
  // Of several topics, a number names no partition: they are counted.
  const partitions = (l: number[]) =>
    values.topics !== undefined ? tr.tn('gfacts.partitions', l.length)
    : l.length > NAMED ? list.format([...l.slice(0, NAMED - 1).map((p) => `p${p}`), tr.tn('gfacts.others', l.length - NAMED + 1)])
    : list.format(l.map((p) => `p${p}`));
  const vars: Record<string, string | number> = {};
  for (const [k, v] of Object.entries(values)) {
    if (Array.isArray(v)) vars[k] = partitions(v);
    else if (typeof v === 'string' || k === 'partition' || k === 'broker') vars[k] = v;
    else vars[k] = k === 'since' || k === 'at' ? tr.since(v) : tr.num(v);
  }
  // Summed over a page of the positions.
  if (values.atLeast) vars.messages = tr.t('gfacts.atLeast', { n: vars.messages });
  // What would make the share even: a number of partitions, or one of these numbers of members.
  if (code === 'evenShare') {
    const counts = values.counts as number[];
    const n = Number(values.partitions);
    const part = values.topic === undefined ? 'group.balance.even.partitions' : 'group.balance.even.partitionsOn';
    const options = [
      n > 0 ? tr.t(part, { ...vars, n: tr.num(n) }) : '',
      counts.length ? tr.t('group.balance.even.members', { list: counts.map(tr.num).join(tr.t('group.balance.or')) }) : '',
    ];
    vars.options = options.filter(Boolean).join(tr.t('group.balance.or'));
  }
  const key = `gfacts.do.${code === 'hotPartitions' && values.topic !== undefined ? 'hotPartitionsOf' : code === 'unbalanced' && values.worst !== undefined ? 'unbalancedRates' : code}`;
  const plural = PLURAL.has(code) || key.endsWith('unbalancedRates');
  return plural ? tr.tn(key as PluralKey, Number(values.n ?? values.total), vars) : tr.t(key as Key, vars);
}

/** A member the rebalance has been waiting for: who, since when, and what it has not handed back when the collection knows it. */
function laggingConseils(detail: GroupDetail, { href, here, tr }: AdviceOpts): NonNullable<Etat['conseils']> {
  return Object.entries(detail.lagging ?? {}).map(([id, ms]) => {
    const m = detail.group.members?.find((x) => x.id === id);
    const gives = Object.entries(m?.to_give_up ?? {}).flatMap(([topic, l]) => l.map((p) => `${topic} ${p}`));
    const holds = gives.length
      ? tr.tn('group.advice.lagging.holds', gives.length, { list: gives.join(', ') })
      : tr.t('group.advice.lagging.unknown', { epoch: m?.member_epoch ?? '?', group: detail.group.epoch ?? '?' });
    return {
      texte: `${tr.t('group.advice.lagging.title', { member: m?.client_id ?? id, since: tr.since(ms) })} ${holds} ${tr.t('remedy.group_member_lagging.fix')}`,
      texteTestid: 'group-advice-member-lagging',
      ...(here === 'members' ? {} : { href: href('members', { lu: `member:${id}` }), voir: {}, testid: 'group-advice-member-link' }),
    };
  });
}

/** Who reads the hot partition, when the server names it: added to the advice about it. */
function hotHolder(detail: GroupDetail, tr: AdviceOpts['tr']): string {
  const v = detail.summary.verdict?.proofs?.find((p) => p.code === 'hot_partition')?.values;
  if (!v?.member) return '';
  const rack = v.rack ? tr.t('group.member.holderRack', { rack: String(v.rack) }) : '';
  return ` ${tr.t('group.member.holder', { who: String(v.client_id || v.member), host: String(v.host ?? ''), rack })}`;
}

/** Since when a partition stands still and what it has left to read; a figure the server does not give is not said. */
function stuckProof(detail: GroupDetail, topic: unknown, partition: unknown, tr: AdviceOpts['tr']): string {
  const b = detail.summary.blocked?.find((v) => v.topic === topic && v.partition === partition);
  const since = b?.since === undefined ? '' : tr.t(b.no_commit ? 'group.blocked.sinceLeast' : 'group.blocked.since', { since: tr.since(b.since) });
  const lag = b?.lag === undefined ? '' : tr.t('group.blocked.lag', { lag: tr.num(b.lag) });
  return [since, lag].map((s) => (s ? ` ${s}.` : '')).join('');
}

/** The other partitions that stand still beside the one the sentence names. */
function stuckOthers(others: number[], tr: AdviceOpts['tr']): string {
  if (!others.length) return '';
  const list = new Intl.ListFormat(tr.lang === 'fr' ? 'fr' : 'en-GB').format(others.map((p) => `p${p}`));
  return ` ${tr.tn('group.blocked.others', others.length, { list })}`;
}

/** The advice of the right column, in the order of `advice`: the gravest first, so the blocking messages before all. */
export function groupConseils(detail: GroupDetail, events: RebalanceEvent[], opts: AdviceOpts): NonNullable<Etat['conseils']> {
  const { href, here, skip, at, tr } = opts;
  if (at !== undefined) return [];
  const lagging = laggingConseils(detail, opts);
  // The member the rebalance waits for is said once, with since when.
  const waited = new Set(Object.keys(detail.lagging ?? {}).map((id) => detail.group.members?.find((m) => m.id === id)?.client_id));
  const rest = advice(detail, events).filter((a) => a.code !== 'holder' || !waited.has(String(a.values.member)));
  const said = rest.map((a): NonNullable<Etat['conseils']>[number] => {
    const view = VIEW[a.code];
    const kept = a.code === 'retention';
    const link = view === undefined || view === here ? {} : { href: href(view, kept ? { sub: 'retention' } : undefined), voir: kept ? { more: tr.t('group.advice.corridor') } : {}, ...(kept ? { testid: 'group-advice-retention-link' } : {}) };
    if (a.code !== 'stuck') return { texte: sentence(a, tr) + (a.code === 'hotPartitions' ? hotHolder(detail, tr) : ''), texteTestid: kept ? 'group-advice-retention' : `group-advice-do-${a.code}`, ...link };
    const partitions = [a.values.partition as number, ...((a.values.others as number[] | undefined) ?? [])];
    return {
      texte: sentence(a, tr) + stuckProof(detail, a.values.topic, a.values.partition, tr) + stuckOthers(partitions.slice(1), tr),
      texteTestid: 'group-advice-blocked',
      ...link,
      ...(skip
        ? {
            action: {
              texte: partitions.length > 1 ? tr.tn('group.blocked.skipMany', partitions.length) : tr.t('group.blocked.skip'),
              run: () => skip(a.values.topic as string, partitions),
            },
            testid: 'group-advice-blocked-skip',
          }
        : { testid: 'group-advice-blocked-see' }),
    };
  });
  return [...said.slice(0, said[0]?.texteTestid === 'group-advice-blocked' ? 1 : 0), ...lagging, ...said.slice(said[0]?.texteTestid === 'group-advice-blocked' ? 1 : 0)];
}
