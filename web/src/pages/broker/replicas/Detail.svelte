<script lang="ts">
  // The column on the right of the tab Replicas of a broker: the object chosen, under « Que faire ? ».
  import type { ActionBody, BrokerDetail } from '../../../lib/api';
  import type { BrokerReplicas, ReplicaTopic } from '../../../lib/api/home';
  import { closed, closedWhy } from '../../../lib/actions';
  import { bytes, duration, num, pct, rate, timeOfDay } from '../../../lib/format';
  import { t, tn } from '../../../lib/i18n';
  import { keep } from '../../../lib/links';
  import { enc, href } from '../../../lib/router.svelte';
  import { session } from '../../../lib/session.svelte';
  import ObjectDetail from '../../../components/group/draw/ObjectDetail.svelte';
  import { isNarrowed, type Address } from './address';
  import { chosenOf, moveBody, rowOf } from './detail';
  import { allSince, lineOf, order, sumsOf, partialOf, sumSaid, toCopyOf, wholeBytes } from './facts';
  import { comparedOf, overOf, signed } from './top';

  let {
    data,
    broker,
    id,
    cluster,
    at,
    address,
    topics,
    onmove,
    failed = false,
  }: { data: BrokerReplicas; broker: BrokerDetail; id: number; cluster: string; at: number | undefined; address: Address; topics: ReplicaTopic[]; onmove?: (body: ActionBody) => void;
    /** The last read failed: what is shown is old, no gesture is prepared from it. */
    failed?: boolean } = $props();

  type Props = import('svelte').ComponentProps<typeof ObjectDetail>;
  type Line = Props['rows'][number];

  const base = $derived(`/c/${enc(cluster)}`);
  const peers = $derived(new Map((data.brokers ?? []).map((b) => [b.id, b])));
  const lines = $derived(order(topics.map(lineOf), address.axis));
  const picked = $derived(rowOf(data.topics ?? [], chosenOf(data, address.lu, lines, isNarrowed(address))));
  const approx = $derived(data.estimated ? '≈ ' : '');
  const span = $derived(overOf(data.at, data.then, { t }));
  const over = $derived(span.charAt(0).toUpperCase() + span.slice(1));
  const flow = (v: number) => (address.unit ? `≈ ${bytes(v)}/s` : `${rate(v)} msg/s`);
  const onBroker = (b: number) => t('brep.side.brokerRack', { id: b, rack: peers.get(b)?.rack ?? '—' });
  const shut = $derived(closed(cluster, at));

  const replica = $derived.by((): Omit<Props, 'children'> | null => {
    if (!picked) return null;
    const { topic, r } = picked;
    const name = topic.topic;
    const hot = r.apart?.includes('size') ? ('warn' as const) : undefined;
    const lost = data.state === 'lost';
    const rows: Line[] = [{ label: t('brep.side.weighs'), value: r.size === undefined ? t('brep.draw.unmeasured') : `${approx}${bytes(r.size)}`, tone: hot }];
    const total = wholeBytes(data.summary);
    if (r.size !== undefined && total) rows.push({ label: t('brep.side.share'), value: pct(Math.round((r.size / total) * 100)), tone: hot });
    if (r.growth !== undefined) rows.push({ label: over, value: signed(r.growth, bytes) });
    if (r.rate !== undefined) rows.push({ label: t('brep.side.receives'), value: flow(r.rate) });
    if (r.role === 'adding') rows.push({ label: t('brep.side.state'), value: t('brep.draw.adding') });
    else if (r.moving) rows.push({ label: t('brep.side.state'), value: t('brep.side.moving') });
    if (r.role === 'out_of_isr') {
      rows.push({ label: t('brep.side.state'), value: t('brep.draw.late'), tone: 'bad' });
      rows.push({ label: t('brep.side.since'), value: r.out_since === undefined ? t('brep.side.sinceUnknown') : timeOfDay(r.out_since), tone: 'bad' });
    }
    if (r.role === 'leader') r.others.forEach((b, i) => rows.push({ label: i ? '' : t('brep.side.copiedOn'), value: onBroker(b) }));
    else if (r.leader !== undefined) rows.push({ label: t(lost ? 'brep.side.ledBy' : 'brep.side.takenFrom'), value: onBroker(r.leader) });
    if (r.after) rows.push({ label: t('brep.side.ifStops'), value: t(r.after === 'offline' ? 'brep.draw.offline' : 'brep.draw.closed'), tone: 'bad' });
    else if (r.next !== undefined && !lost) rows.push({ label: t('brep.side.ifStops'), value: t('brep.side.next', { id: r.next }) });
    const links: Props['links'] = [{ href: keep(`${base}/t/${enc(name)}`, { tab: 'partitions', partition: String(r.id), broker: String(id) }), more: t('brep.side.partition'), testid: 'broker-replicas-partition' }];
    // Only for one who may write rules, and never at a past date.
    if (at === undefined && session.info?.super) links.push({ href: href(`${base}/alerts`, { view: 'rules', new: 1, metric: 'topic.produced', scope: 'topic', object: name }) });
    return {
      icon: 'disk',
      title: t('brep.side.replica', { partition: r.id, role: t(r.role === 'leader' ? 'brep.draw.leader' : 'brep.draw.copy') }),
      sub: name,
      rows,
      links,
      actions: failed ? [] : [{ text: t('brep.side.move.button'), testid: 'broker-replicas-move', shut: closedWhy(shut), onclick: () => onmove?.(moveBody(broker.advice, id, name, r.id)) }],
    };
  });

  const empty = $derived<Omit<Props, 'children'>>({
    icon: 'broker',
    title: t('brep.draw.broker', { id }),
    rows: [
      { label: t('brep.side.rack'), value: broker.rack },
      { label: t('brep.side.machine'), value: broker.host },
      ...(broker.disk_total > 0 ? [{ label: t('brep.side.free'), value: bytes(broker.disk_usable) }] : []),
    ],
    links: [],
  });
  // What one topic, or the topics of one family, weigh here.
  const figures = (held: ReplicaTopic[]): Line[] => {
    const s = sumsOf(held);
    const rows: Line[] = [{ label: t('brep.table.replicas'), value: num(s.replicas) }];
    if (s.leaders !== undefined) rows.push({ label: t('brep.table.leaders'), value: num(s.leaders) });
    if (s.late) rows.push({ label: t('brep.draw.late'), value: num(s.late), tone: 'bad' });
    const counted = held.flatMap((x) => x.replicas);
    const said = (v: number, axis: 'size' | 'growth' | 'produced', say: (n: number) => string) => sumSaid(v, partialOf(counted, axis), axis, say) ?? t('brep.draw.unmeasured');
    rows.push({ label: t('brep.side.weighs'), value: s.bytes === undefined ? t('brep.draw.unmeasured') : said(s.bytes, 'size', (n) => `${approx}${bytes(n)}`) });
    const whole = wholeBytes(data.summary);
    if (s.bytes !== undefined && whole) rows.push({ label: t('brep.side.share'), value: pct(Math.round((s.bytes / whole) * 100)) });
    if (s.growth !== undefined) rows.push({ label: over, value: said(s.growth, 'growth', (n) => signed(n, bytes)) });
    if (s.rate !== undefined) rows.push({ label: t('brep.side.receives'), value: said(s.rate, 'produced', flow) });
    const mine = address.cmp && !data.then_missing && data.state !== 'lost' ? comparedOf(held) : null;
    const all = mine && comparedOf(data.topics ?? []);
    if (mine && all?.before && all.now) rows.push({ label: t('brep.side.shareMoved'), value: `≈ ${pct(Math.round((mine.before / all.before) * 100))} → ${pct(Math.round((mine.now / all.now) * 100))}` });
    return rows;
  };

  const topicDetail = (name: string): Omit<Props, 'children'> | null => {
    const topic = data.topics?.find((x) => x.topic === name);
    if (!topic) return null;
    const rows = figures([topic]);
    if (topic.min_isr !== undefined) rows.push({ label: t('brep.side.topic.minIsr'), value: num(topic.min_isr) });
    if (topic.retention_ms !== undefined && topic.retention_ms >= 0) rows.push({ label: t('brep.side.topic.retention'), value: duration(topic.retention_ms) });
    return { icon: 'messages', title: name, rows, links: [{ href: keep(`${base}/t/${enc(name)}`, { broker: String(id) }) }, { href: keep(`${base}/t/${enc(name)}`, { tab: 'partitions', broker: String(id) }) }, { href: keep(`${base}/org`, { tab: 'groups', topic: name }), testid: 'broker-replicas-topic-groups' }] };
  };

  const familyDetail = (family: string): Omit<Props, 'children'> | null => {
    const held = data.topics?.filter((x) => x.family === family) ?? [];
    return held.length ? { icon: 'folder', title: family, sub: tn('brep.top.ofTopics', held.length, { n: num(held.length) }), rows: figures(held), links: [] } : null;
  };

  // A broker that shares replicas with this one: what this one takes from it, and how much of it lags.
  const peerDetail = (other: number): Omit<Props, 'children'> | null => {
    const peer = peers.get(other);
    if (!peer) return null;
    const copies = (data.topics ?? []).flatMap((x) => x.replicas).filter((r) => r.role && r.role !== 'leader');
    const here = copies.filter((r) => r.leader === other);
    const late = here.filter((r) => r.role === 'out_of_isr');
    const elsewhere = copies.length - here.length;
    const rows: Line[] = [{ label: t('brep.side.rack'), value: peer.rack }];
    if (other !== id) {
      rows.push({ label: t('brep.side.copiesHere'), value: num(here.length) });
      if (late.length) {
        rows.push({ label: t('brep.draw.late'), value: t('brep.side.lateOf', { n: num(late.length), total: num(here.length) }), tone: 'bad' });
        const since = allSince(late);
        if (since !== undefined) rows.push({ label: t('brep.side.since'), value: timeOfDay(since), tone: 'bad' });
        const fine = copies.every((r) => r.leader === other || r.role !== 'out_of_isr');
        if (elsewhere) rows.push({ label: t('brep.side.elsewhere'), value: fine ? t('brep.side.upToDate', { n: num(elsewhere) }) : num(elsewhere), tone: fine ? 'ok' : undefined });
      }
    }
    rows.push({ label: t('brep.side.holds'), value: tn('brep.top.replicas', peer.replicas, { n: num(peer.replicas) }) });
    const links: Props['links'] = [{ href: keep(`${base}/b/${other}`), testid: 'broker-replicas-open' }];
    if (at === undefined && session.info?.super) links.push({ href: href(`${base}/alerts`, { view: 'rules', new: 1, scope: 'broker', object: String(other) }) });
    return { icon: 'broker', title: t('brep.draw.broker', { id: other }), rows, links };
  };

  // A broker gone: who leads in its place, and what comes back with it.
  const goneDetail = $derived.by((): Omit<Props, 'children'> => {
    const s = data.summary;
    const taken = (data.brokers ?? []).filter((b) => b.gets).sort((a, b) => b.gets! - a.gets!);
    const shown = taken.slice(0, taken.length > 4 ? 3 : 4);
    const rest = taken.slice(shown.length);
    const rows: Line[] = shown.map((b, i) => ({ label: i ? '' : t('brep.side.takenOverBy'), value: t('brep.side.takenOverLine', { id: b.id, n: num(b.gets!) }) }));
    if (rest.length) rows.push({ label: '', value: tn('brep.side.takenOverRest', rest.length, { n: num(rest.length), total: num(rest.reduce((a, b) => a + b.gets!, 0)) }) });
    const orphans = (data.topics ?? []).flatMap((x) => x.replicas).filter((r) => r.role === 'leader' && r.leader === undefined).length;
    if (orphans) rows.push({ label: t('brep.side.orphans'), value: num(orphans), tone: 'bad' });
    if (s.bytes !== undefined) rows.push({ label: t('brep.side.toCopy'), value: toCopyOf(s, (n) => `${approx}${bytes(n)}`) ?? t('brep.draw.unmeasured') });
    rows.push({ label: t('brep.side.noSecond'), value: num((data.topics ?? []).flatMap((x) => x.replicas).filter((r) => r.left < 2).length) });
    return {
      icon: s.leaders === undefined ? 'broker' : 'crown',
      title: s.leaders === undefined ? t('brep.draw.broker', { id }) : tn('brep.side.itsLeaders', s.leaders, { n: num(s.leaders) }),
      rows,
      links: [
        { href: keep(`${base}/m/${enc(broker.host)}`) },
        { href: keep(`${base}/b/${id}`, { tab: 'activity' }) },
      ],
    };
  });

  const shownDetail = $derived.by(() => {
    if (data.summary.replicas === 0) return empty;
    const lu = address.lu;
    if (lu?.kind === 'topic') return topicDetail(lu.name);
    if (lu?.kind === 'family') return familyDetail(lu.name);
    if (lu?.kind === 'broker') return peerDetail(lu.id);
    if (lu) return replica;
    if (data.state === 'lost') return goneDetail;
    return data.summary.late_source !== undefined ? peerDetail(data.summary.late_source) : replica;
  });
  // What the address names is not held by this broker.
  const notHeld = $derived(address.lu !== null && !shownDetail);
</script>

<div data-testid="broker-replicas-detail">
  {#if shownDetail}
    <ObjectDetail {...shownDetail} />
  {:else if notHeld}
    <p>{t('brep.notHeld')}</p>
  {/if}
</div>

<style>
</style>
