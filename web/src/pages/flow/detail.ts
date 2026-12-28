// What the right column says of the object chosen on the Flow screen: its lines and the ways out. Pure: the words and the addresses
// are given, no Svelte, no DOM. A line whose figure the server does not give is left out.
import { slopeSay } from './slope.ts';
import type { Flow, FlowNode } from '../../lib/api/flow';
import { count, DASH, kilo, per, span } from '../../lib/groupSay.ts';
import type { t, tn } from '../../lib/i18n';
import type { Picto } from '../../lib/pictos';
import { weighed } from '../../lib/volume.ts';
import type { Weight } from '../../lib/weight.ts';
import type { Lu } from './address.ts';
import { loadWeights } from './brokers.ts';
import { floorRate } from './issues.ts';
import { idOf } from './model.ts';

export interface DetailWords {
  t: typeof t;
  tn: typeof tn;
  /** A size in bytes, written. */
  bytes: (n: number) => string;
  /** The state of a consumer group in Kafka, in its word. */
  state: (s: string) => string;
}
export interface Row {
  label: string;
  value: string;
  tone?: 'ok' | 'warn' | 'bad';
  title?: string;
  /** Wraps where it is too long, instead of being cut. */
  whole?: boolean;
}
export interface Way {
  id: 'late' | 'topicGroups' | 'group' | 'groupTopics' | 'position' | 'topic' | 'partitions' | 'topicMessages' | 'schemas' | 'onlyHim' | 'onlyFamily' | 'family' | 'topics' | 'groups' | 'broker' | 'messages';
  /** The path under the cluster, and its parameters; none for a way that is shut. */
  path?: string;
  query?: Record<string, string | undefined>;
  off?: boolean;
}
export interface Detail {
  icon: Picto;
  title: string;
  rows: Row[];
  /** A sentence too long for a line of figures. */
  said?: string;
  ways: Way[];
}

interface Input {
  flow: Flow;
  /** Reduced to brokers, the flow as the drawing shows it (`onBroker`): the rates of its topics and consumer groups are their part. */
  here?: Flow;
  lu: Lu;
  mute: boolean;
  past: boolean;
  /** The reader may read messages at a position. */
  operates: boolean;
  /** The cluster declares a schema registry. */
  registry?: boolean;
  /** The id of the broker that coordinates the chosen consumer group, once read. */
  coordinator?: number;
  words: DetailWords;
}

const sum = <T>(l: T[], of: (v: T) => number) => l.reduce((a, v) => a + of(v), 0);
const enc = encodeURIComponent;
const last = (cells: (number | null)[] | undefined) => {
  const known = (cells ?? []).filter((v) => v !== null);
  return known.length < 2 ? undefined : [known[0], known.at(-1)!];
};

/** The node of the chosen object; a rack of the view by broker has none, a broker has none in the logical flow and is named by its id alone. */
export function nodeOf(flow: Flow, lu: Lu): FlowNode | undefined {
  if (lu.kind === 'rack') return undefined;
  const id = idOf(lu);
  if (lu.kind === 'broker') return flow.brokers?.find((n) => n.id === id) ?? ({ id, kind: 'broker', name: lu.name } as FlowNode);
  const nodes = lu.kind === 'family' || lu.kind === 'topic' ? [...(flow.scope ?? []), ...(flow.topics ?? [])] : (flow.groups ?? []);
  return nodes.find((n) => n.id === id);
}

export interface Member {
  id: string;
  /** The node that stands for what no member holds, or for those folded past the thirtieth. */
  kind: 'member' | 'unheld' | 'rest';
  name: string;
  count: number;
  leader: boolean;
  machine?: string;
  rack?: string;
  partitions?: number;
  /** « topic : 1, 2 » for the first twelve, and how many are not named. */
  held: string;
  more: number;
  rate: number;
  lag?: number;
  state?: 'ok' | 'warn' | 'bad';
}

const NAMED = 12;

/** The members of a consumer group as its physical flow gives them: the leader first, then the most behind, what nobody holds last. */
export function peopleOf(nodes: FlowNode[] | null | undefined): Member[] {
  const rank = (m: Member) => (m.kind === 'member' ? (m.leader ? 0 : 1) : m.kind === 'rest' ? 2 : 3);
  return (nodes ?? [])
    .map((n): Member => {
      const named = (n.assigned ?? []).slice(0, NAMED);
      const by = new Map<string, string[]>();
      for (const a of named) {
        const i = a.lastIndexOf('/');
        const topic = a.slice(0, i);
        by.set(topic, [...(by.get(topic) ?? []), a.slice(i + 1)]);
      }
      return {
        id: n.id,
        kind: n.kind === 'others' ? 'rest' : n.count === 0 ? 'unheld' : 'member',
        name: n.name,
        count: n.count,
        leader: !!n.leader,
        machine: n.host,
        rack: n.rack,
        partitions: n.partitions,
        held: [...by].map(([topic, l]) => `${topic} : ${l.join(', ')}`).join(' · '),
        more: named.length ? Math.max(0, (n.partitions ?? 0) - named.length) : 0,
        rate: n.rate,
        lag: n.lag_unknown ? undefined : n.lag,
        state: n.state as Member['state'],
      };
    })
    .sort((a, b) => rank(a) - rank(b) || (b.lag ?? 0) - (a.lag ?? 0));
}

export function detailOf({ flow, here, lu, mute, past, operates, registry, coordinator, words }: Input): Detail | null {
  const { t, bytes } = words;
  const rows: Row[] = [];
  const add = (label: Parameters<typeof t>[0], value: string | null, more: Partial<Row> = {}) => {
    if (value !== null) rows.push({ label: t(label), value, ...more });
  };
  // The column is narrow: a great number is abridged.
  const big = (v: number) => (v >= 1e4 ? kilo(v) : per(v));
  const rate = (v: number, floor = false) => (mute ? DASH : (floorRate(v, floor, (x) => t('flowp.top.rate', { v: big(x) })) ?? DASH));
  /** The bytes of a rate, in the bubble of its line: the column is too narrow for both. */
  const sized = (words: string, w: Weight): Partial<Row> => (mute || !w.sum ? {} : { title: weighed(words, w) });
  const caughtUp = (l: { catchup?: FlowNode['catchup'] }[]) => {
    if (l.some((x) => x.catchup?.state === 'never')) return t('flowp.of.never');
    const etas = l.flatMap((x) => (x.catchup?.state === 'eta' && x.catchup.eta_ms !== undefined ? [x.catchup.eta_ms] : []));
    return etas.length ? span(Math.max(...etas) / 1000) : null;
  };
  const lateWay = (n: FlowNode, path: string, query?: Way['query']): Way[] => (n.trouble > 0 ? [{ id: 'late', path, query }] : []);
  const volume = (n: FlowNode) => (mute || n.bytes_rate === undefined ? null : `${n.bytes_partial ? '≥' : '≈'} ${bytes(n.bytes_rate)}/s`);
  const unreadOf = (n: FlowNode) => (n.lag_unknown ? '?' : n.lag === undefined ? null : n.lag >= 1e4 ? kilo(n.lag) : count(n.lag));
  const late = (n: FlowNode): 'bad' | 'warn' | undefined => (n.bad ? 'bad' : n.trouble ? 'warn' : undefined);
  const lateReads = (n: FlowNode) => t('flowp.of.ofTotal', { n: count(n.trouble), total: count(n.pairs) });
  const nameOf = (nodes: FlowNode[] | null | undefined, target: string) => nodes?.find((n) => n.id === target)?.name;
  // The slope is the server's (catchup.trend, from the same speeds as the delay): the arrow is not computed again on the curve shown.

  // Reduced to brokers, the answer holds the loads of those alone, and the figures of the others are not reduced.
  const reduced = !!flow.unreduced;
  const ici = (value: string) => (reduced && !mute ? t('again.here', { v: value }) : value);

  if (lu.kind === 'broker') {
    const all = flow.broker_load ?? [];
    const b = all.find((x) => String(x.id) === lu.name);
    if (!b) return null;
    const total = sum(all, (x) => x.rate);
    const held = all.filter((x) => !x.down && x.replicas > 0).length;
    const share = !reduced && total && held > 1 ? t('flowp.of.fairShare', { p: String(Math.round((100 * b.rate) / total)), fair: String(Math.round(100 / held)) }) : '';
    add('flowp.of.rack', b.rack || t('flowp.broker.noRack'));
    const ways: Way[] = [{ id: 'broker', path: `/b/${b.id}` }, { id: 'topics', path: `/b/${b.id}`, query: { tab: 'replicas' } }];
    // A broker that does not answer has no figure.
    if (b.down) return { icon: 'broker', title: t('flowp.broker.name', { n: lu.name }), rows, said: t('flowp.broker.down'), ways };
    const w = loadWeights([b]);
    add('flowp.of.produced', rate(b.rate, b.rate_partial), { tone: b.uneven ? 'warn' : undefined, ...sized(rate(b.rate, b.rate_partial), w.produced) });
    add('flowp.of.read', rate(b.read, b.rate_partial), sized(rate(b.read, b.rate_partial), w.read));
    add('flowp.of.copied', rate(b.replication, b.rate_partial), sized(rate(b.replication, b.rate_partial), w.copied));
    add('flowp.of.led', count(b.partitions));
    add('flowp.of.coordinated', count(b.coordinates));
    return {
      icon: 'broker',
      title: t('flowp.broker.name', { n: lu.name }),
      rows,
      ...(share && !mute ? { said: share } : {}),
      ways,
    };
  }

  if (lu.kind === 'rack') {
    const own = (flow.broker_load ?? []).filter((b) => b.rack === lu.name);
    if (!own.length) return null;
    const there = own.filter((b) => !b.down);
    const floor = there.some((b) => b.rate_partial);
    // A broker that does not answer has no figure: the sum is that of those there.
    add('flowp.of.brokers', count(own.length));
    if (there.length) {
      const w = loadWeights(there);
      const three = { produced: rate(sum(there, (b) => b.rate), floor), read: rate(sum(there, (b) => b.read), floor), copied: rate(sum(there, (b) => b.replication), floor) };
      add('flowp.of.produced', three.produced, sized(three.produced, w.produced));
      add('flowp.of.read', three.read, sized(three.read, w.read));
      add('flowp.of.copied', three.copied, sized(three.copied, w.copied));
    }
    add('flowp.of.led', count(sum(own, (b) => b.partitions)));
    add('flowp.of.coordinated', count(sum(own, (b) => b.coordinates)));
    const down = own.filter((b) => b.down).map((b) => t('flowp.broker.name', { n: String(b.id) }));
    const said = [down.length ? `${down.join(', ')} : ${t('flowp.broker.down')}` : '', reduced && flow.asked_rack !== lu.name ? t('flowp.of.shownOnly') : ''].filter(Boolean).join('. ');
    return { icon: 'rack', title: t('flowp.broker.rack', { name: lu.name }), rows, ...(said ? { said } : {}), ways: [] };
  }

  const n = nodeOf(flow, lu);
  if (!n) return null;
  const reads = (flow.links ?? []).filter((l) => l.kind === 'read');
  // The rate that the drawing writes, the part of the brokers shown, comes first; the whole one follows, named.
  const part = mute ? undefined : [...(here?.topics ?? []), ...(here?.groups ?? [])].find((x) => x.id === n.id);
  const ofNode = (label: Parameters<typeof t>[0], whole: string, more: Partial<Row> = {}) => {
    if (!part) return add(label, whole, more);
    add(label, t('again.here', { v: rate(part.rate, n.rate_partial) }), more);
    add('flowp.of.allBrokers', whole);
  };
  const elsewhere = reduced && !mute ? { said: t('flowp.of.elsewhere') } : {};

  if (lu.kind === 'topic' || lu.kind === 'family') {
    const makers = (flow.producers ?? []).find((p) => p.id === `p:${n.id}`);
    const producers = () => add('flowp.of.producers', makers && !makers.uncounted ? count(makers.count) : DASH, { title: makers && !makers.uncounted ? undefined : t(past ? 'flowp.of.producersPast' : 'flowp.of.producersUnknown') });
    if (lu.kind === 'family') {
      add('flowp.of.topics', count(n.count));
      add('flowp.of.noReader', n.no_reader === undefined ? (flow.no_reader_unknown ? DASH : '0') : count(n.no_reader));
      ofNode('flowp.of.produced', rate(n.rate, n.rate_partial));
      add('flowp.of.volume', volume(n));
      producers();
      add('flowp.of.lateReads', lateReads(n), { tone: late(n) });
      add('flowp.of.unread', unreadOf(n), { tone: late(n) });
      return {
        icon: 'folder',
        title: n.name,
        rows,
        ...elsewhere,
        ways: [
          { id: 'family', path: '/flow', query: { family: n.name } },
          ...lateWay(n, '/flow', { family: n.name }),
          { id: 'topics', path: '/org', query: { tab: 'topics', family: n.name } },
          { id: 'groups', path: '/org', query: { tab: 'groups', family: n.name } },
        ],
      };
    }
    const mine = reads.filter((l) => l.source === n.id || l.topics?.includes(n.id));
    // Only a consumer group has a name and a page of its own: a family and a fold are told as such.
    const targets = mine.map((l) => flow.groups?.find((g) => g.id === l.target)).filter((x) => x !== undefined);
    const readers = targets.map((g) => (g.kind === 'group' ? g.name : g.kind === 'group_family' ? t('flowp.of.familyNamed', { name: g.name }) : words.tn('flowp.line.restGroups', g.count, { n: count(g.count) })));
    const behind = mine.filter((l) => l.trouble > 0);
    const oldest = behind.length ? Math.max(...behind.map((l) => l.delay ?? 0)) : 0;
    const usual = (flow.usual?.[n.id] as { rate?: { value?: number } } | undefined)?.rate?.value;
    ofNode('flowp.of.produced', rate(n.rate, n.rate_partial));
    add('flowp.of.volume', volume(n));
    producers();
    add('flowp.of.usual', usual === undefined ? null : rate(usual));
    add('flowp.of.readBy', readers.length ? readers.join(', ') : flow.no_reader_unknown || n.readers !== 0 ? DASH : t('flowp.table.noReader'));
    add('flowp.of.read', mine.length ? ici(rate(sum(mine, (l) => l.rate))) : null, { tone: late(n) });
    add('flowp.of.lateReads', mine.length ? lateReads(n) : null, { tone: late(n) });
    add('flowp.of.unread', mine.length ? unreadOf(n) : null, { tone: late(n) });
    add('flowp.of.oldest', oldest ? span(oldest) : null, { tone: late(n) });
    add('flowp.of.caughtUp', caughtUp(mine), { tone: mine.some((l) => l.catchup?.state === 'never') ? 'bad' : undefined, whole: true });
    if (past) add('flowp.of.lastWrite', DASH, { title: t('flowp.of.writePast') });
    else if (n.never_written) add('flowp.of.lastWrite', t('flowp.of.neverWritten'));
    else add('flowp.of.lastWrite', n.last_write === undefined ? null : `${n.last_write_open ? '≥ ' : ''}${span(Math.max(0, (flow.at - n.last_write) / 1000))}`);
    add('flowp.of.meanSize', n.mean_size === undefined ? null : bytes(n.mean_size));
    const first = [...behind, ...mine].map((l) => flow.groups?.find((g) => g.id === l.target)).find((g) => g?.kind === 'group')?.name;
    return {
      icon: 'messages',
      title: n.name,
      rows,
      ...elsewhere,
      ways: [
        ...(first ? [{ id: 'group' as const, path: `/g/${enc(first)}` }] : []),
        { id: 'topic', path: `/t/${enc(n.name)}` },
        { id: n.trouble > 0 ? 'late' : 'topicGroups', path: `/t/${enc(n.name)}`, query: { tab: 'consumers' } },
        { id: 'partitions', path: `/t/${enc(n.name)}`, query: { tab: 'partitions' } },
        { id: 'topicMessages', path: '/messages', query: { topic: n.name } },
        ...(registry ? [{ id: 'schemas' as const, path: `/t/${enc(n.name)}`, query: { tab: 'config', view: 'schemas' } }] : []),
        { id: 'onlyHim', path: '/flow', query: { topic: n.name, level: 'topics' } },
      ],
    };
  }

  const trend = slopeSay(n.catchup, t);
  const zoomed = !!flow.scope?.length || flow.level === 'topic';
  const unread = () => add('flowp.of.unread', unreadOf(n), { tone: late(n) });
  if (lu.kind === 'group_family') {
    add('flowp.of.groups', count(n.count));
    add('flowp.of.members', n.members === undefined ? null : count(n.members));
    if (n.rate_unknown) add('flowp.of.reads', t('flowp.line.unmeasured'));
    else ofNode('flowp.of.reads', rate(n.rate, n.rate_partial));
    add('flowp.of.lateReads', lateReads(n), { tone: late(n) });
    unread();
    add('flowp.of.trend', trend);
    return {
      icon: 'folder',
      title: n.name,
      rows,
      ...elsewhere,
      ways: [
        { id: 'onlyFamily', path: '/flow', query: { group_family: n.name } },
        ...lateWay(n, '/org', { tab: 'groups', sort: 'lag', dir: 'desc', family: n.name }),
        { id: 'groups', path: '/org', query: { tab: 'groups', family: n.name } },
      ],
    };
  }
  const own = reads.filter((l) => l.target === n.id);
  const sources = (flow.topics ?? []).filter((x) => own.some((l) => l.source === x.id || l.topics?.includes(x.id)));
  const usual = (flow.usual?.[n.id] as { read?: { value?: number } } | undefined)?.read?.value;
  const age = n.behind?.age ?? n.behind?.lo;
  add('flowp.of.kafkaState', n.group_state ? words.state(n.group_state) : null);
  add('flowp.of.nature', n.nature === 'connect' ? 'Connect' : n.nature === 'streams' ? 'Streams' : null);
  add('flowp.of.nature', n.share ? t('flowp.of.share') : null, { title: t('flowp.of.shareHelp') });
  if (n.rate_unknown) add('flowp.of.reads', t('flowp.line.unmeasured'), { tone: late(n) });
  else ofNode('flowp.of.reads', rate(n.rate, n.rate_partial), { tone: late(n) });
  add('flowp.of.volume', volume(n));
  add('flowp.of.usual', usual === undefined ? null : rate(usual));
  add('flowp.of.producedInTopics', sources.length ? rate(sum(sources, (x) => x.rate), sources.some((x) => x.rate_partial)) : null);
  unread();
  add('flowp.of.unreadBytes', n.lag_unknown || n.lag_bytes === undefined ? null : `${n.lag_bytes_partial ? '≥ ' : ''}${bytes(n.lag_bytes)}`);
  add('flowp.of.oldest', age === undefined ? null : span(age / 1000), { tone: late(n) });
  add('flowp.of.trend', trend, zoomed ? { title: t('flowp.of.onShown') } : {});
  add('flowp.of.caughtUp', n.catchup?.state === 'never' ? t('flowp.of.never') : n.catchup?.state === 'eta' && n.catchup.eta_ms !== undefined ? span(n.catchup.eta_ms / 1000) : null, { tone: n.catchup?.state === 'never' ? 'bad' : undefined, whole: true });
  add('flowp.of.worstTopic', n.worst_topic ?? null);
  if (n.copies) {
    const total = n.copies.leader + n.copies.rack + n.copies.rack_any;
    add('flowp.of.copies', count(total));
    add('flowp.of.offRack', count(n.copies.cross_rack));
  }
  add('flowp.of.coordinator', coordinator === undefined ? null : t('flowp.broker.name', { n: String(coordinator) }));
  add('flowp.of.members', n.members === undefined ? null : count(n.members));
  const messages = past || !n.worst_topic ? null : { id: 'messages' as const, ...(operates ? { path: '/messages', query: { topic: n.worst_topic, group: n.name, wait: '1' } } : { off: true }) };
  return {
    icon: 'people',
    title: n.name,
    rows,
    ...elsewhere,
    ways: [
      { id: 'group', path: `/g/${enc(n.name)}` },
      { id: 'groupTopics', path: `/g/${enc(n.name)}`, query: { view: 'topics' } },
      ...(n.worst_topic ? [{ id: 'position' as const, path: `/g/${enc(n.name)}/t/${enc(n.worst_topic)}` }] : []),
      { id: 'onlyHim', path: '/flow', query: { group: n.name } },
      ...(messages ? [messages] : []),
    ],
  };
}
