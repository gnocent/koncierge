<script lang="ts">
  // The detail of what is chosen in the drawing, in the right column: a partition, a reader, a broker, a rack, or the topic itself.
  import CurveIcon from '../../../components/CurveIcon.svelte';
  import ObjectDetail from '../../../components/group/draw/ObjectDetail.svelte';
  import type { ConnectorItem, FlowNode, PartitionInfo, TopicDetail, TopicReader } from '../../../lib/api';
  import { bytes, duration, num, rate, sinceClock } from '../../../lib/format';
  import { list, part } from '../../../lib/groupSay';
  import { t, tn } from '../../../lib/i18n';
  import { crossing, enc } from '../../../lib/router.svelte';
  import type { TopicChoice } from '../../../lib/topics/address';
  import { brokerHref } from '../../../lib/topology';
  import { andBytes } from '../../../lib/volume';
  import type { Load } from './facts';
  import { across, delayOf } from './lanes';

  let { cluster, chosen, topic, name, base, keep, at, racks, readers, groups, made, connectors, connectorHref, held, lost }: {
    /** What each broker holds and writes: the same figures as the drawing. */
    held: Map<number, Load>;
    cluster: string;
    /** The brokers that are lost. */
    lost: Set<number>;
    chosen: TopicChoice;
    topic: TopicDetail;
    name: string;
    base: string;
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
    at: number | undefined;
    racks: { name: string | null; brokers: { id: number; host: string }[] }[];
    /** null: not read. */
    readers: TopicReader[] | null;
    /** The consumer groups of the flow of the topic: stopped, and read across racks. */
    groups: FlowNode[];
    /** What is produced into the topic, msg/s; undefined: not measured. */
    made: number | undefined;
    /** The connectors of Kafka Connect on this topic. */
    connectors: ConnectorItem[];
    connectorHref: (c: ConnectorItem) => string;
  } = $props();

  type Row = { label: string; value: string; tone?: 'warn' | 'bad' };
  const parts = $derived(topic.partitions ?? []);
  const unmeasured = $derived(t('tabout.racks.unmeasured'));
  const msgs = (v: number | null | undefined) => (v === undefined || v === null ? unmeasured : andBytes(t('tabout.draw.msgs', { n: rate(v) }), v, topic.summary.mean_size));
  const own = $derived(`${base}/t/${enc(name)}`);
  const brokers = $derived(racks.flatMap((r) => r.brokers.map((b) => ({ ...b, rack: r.name }))));
  const unread = $derived(t('tabout.side.unmeasured'));

  const partition = $derived(chosen.kind === 'partition' ? parts.find((p) => String(p.id) === chosen.key) : undefined);
  const reader = $derived(chosen.kind === 'group' ? readers?.find((r) => r.group === chosen.key) : undefined);
  const broker = $derived(chosen.kind === 'broker' ? brokers.find((b) => String(b.id) === chosen.key) : undefined);
  const rack = $derived(chosen.kind === 'rack' ? racks.find((r) => r.name === chosen.key) : undefined);

  function ofPartition(p: PartitionInfo): Row[] {
    const away = p.leader !== p.replicas[0];
    return [
      { label: t('tabout.side.leader'), value: p.leader < 0 ? t('tabout.side.noLeader') : t('tabout.draw.broker', { id: p.leader }), tone: p.leader < 0 ? 'bad' : away ? 'warn' : undefined },
      ...(away ? [{ label: t('tabout.side.place'), value: t('tabout.draw.broker', { id: p.replicas[0] }) }] : []),
      { label: t('tabout.side.copies'), value: list(p.replicas.filter((b) => b !== p.leader).map((b) => (lost.has(b) || p.offline?.includes(b) ? t('tabout.side.offline', { id: b }) : String(b)))) || t('tabout.side.none') },
      { label: t('tabout.side.inSync'), value: t('tabout.draw.on', { on: p.isr.length, n: p.replicas.length }), tone: p.isr.length < p.replicas.length ? 'bad' : undefined },
      { label: t('tabout.side.produced'), value: msgs(p.rate) },
      { label: t('tabout.side.disk'), value: p.size === undefined ? unread : bytes(p.size) },
    ];
  }

  function ofReader(g: TopicReader): Row[] {
    const node = groups.find((n) => n.name === g.group);
    const n = across(node);
    const cross = n === null ? [] : [{ label: t('tabout.side.crossRack'), value: t('tabout.draw.on', { on: n, n: parts.length }) }];
    const lag = g.lag === undefined ? unread : num(g.lag);
    if (node?.stopped)
      return [
        { label: t('tabout.side.state'), value: t('tabout.side.stopped'), tone: 'bad' },
        ...(g.last_advance === undefined ? [] : [{ label: t('tabout.side.lastRead'), value: sinceClock(g.last_advance, topic.at) }]),
        { label: t('tabout.side.unread'), value: lag, tone: 'bad' },
        { label: t('tabout.side.members'), value: num(g.members), tone: g.members ? undefined : 'bad' },
      ];
    const late = g.health === 'bad' || g.health === 'warn';
    const speed = g.rate_unknown ? unmeasured : made && g.rate <= made * 1.02 ? `${msgs(g.rate)}, ${part(g.rate, made)}` : msgs(g.rate);
    const b = g.behind;
    const d = delayOf({ lag: g.lag ?? null, age: b === undefined ? null : ((b.open ? b.lo : b.age) ?? b.lo) / 1000, open: !!b?.open, late });
    // A closed age is said from a second on, even where the drawing calls it up to date.
    const age = d.kind === 'atLeast' ? t('tabout.side.atLeast', { d: duration(d.ms) })
      : d.kind === 'unread' ? t('tabout.draw.unread', { n: num(g.lag!) })
        : d.kind === 'unknown' ? unread
          : g.lag && b?.age !== undefined && b.age >= 1000 ? duration(b.age) : t('tabout.side.none');
    const head: Row[] = [
      { label: t('tabout.side.members'), value: num(g.members) },
      { label: t('tabout.side.reads'), value: speed, tone: late ? 'bad' : undefined },
    ];
    if (!late) return [...head, { label: t('tabout.side.delay'), value: age }, ...cross];
    const c = g.catchup;
    const catches = c?.state === 'never' ? t('tabout.side.no') : c?.state === 'keeping_pace' ? t('tabout.side.barely') : c?.state === 'eta' && c.eta_ms !== undefined ? duration(c.eta_ms) : null;
    return [
      ...head,
      { label: t('tabout.side.unread'), value: lag, tone: 'bad' },
      { label: t('tabout.side.oldest'), value: age, tone: 'bad' },
      ...(c?.since === undefined ? [] : [{ label: t('tabout.side.lateSince'), value: sinceClock(c.since, topic.at) }]),
      ...(catches === null ? [] : [{ label: t('tabout.side.catchUp'), value: catches, tone: c?.state === 'eta' ? undefined : ('bad' as const) }]),
      ...(topic.summary.reader?.group === g.group && topic.summary.erased_in_ms !== undefined ? [{ label: t('tabout.side.beforeLoss'), value: duration(topic.summary.erased_in_ms) }] : []),
      ...cross,
    ];
  }

  function ofBrokers(ids: number[]): Row[] {
    const l = ids.map((id) => held.get(id)!);
    const written = l.reduce<number | null>((a, b) => (a === null || b.rate === null ? null : a + b.rate), 0);
    return [
      { label: t('tabout.side.leaders'), value: num(l.reduce((a, b) => a + b.leads, 0)) },
      { label: t('tabout.side.copies'), value: num(l.reduce((a, b) => a + b.copies, 0)) },
      { label: t('tabout.side.written'), value: `${written !== null && l.some((b) => b.approx) ? '≈ ' : ''}${msgs(written)}` },
    ];
  }

  const ofTopic = $derived.by((): Row[] => {
    const sized = parts.length > 0 && parts.every((p) => p.size !== undefined);
    return [
      { label: t('tabout.side.produced'), value: msgs(made) },
      { label: t('tabout.side.disk'), value: sized ? bytes(parts.reduce((a, p) => a + p.size!, 0)) : unread },
      { label: t('tabout.side.readers'), value: readers === null ? unread : readers.length ? tn('tabout.top.readers', readers.length) : t('tabout.side.none') },
    ];
  });
</script>

{#snippet mentions(list: ConnectorItem[])}
  {#each list as c (`${c.connect}/${c.name}`)}
    <p><a class:bad={c.health === 'FAILED'} href={connectorHref(c)} data-testid="connector-mention" data-connector={c.name} data-health={c.health}><CurveIcon name="plug" size={14} /> {c.name} ↗</a> <span class="muted">{t(`connect.type.${c.type}`)}{at === undefined ? '' : ` · ${t('tabout.live.now')}`}</span></p>
  {/each}
{/snippet}

<div data-testid="topic-about-side">
  {#if partition}
    <ObjectDetail icon="disk" title="p{partition.id}" rows={ofPartition(partition)} links={[
      { href: keep(own, { tab: 'messages', partition: String(partition.id) }), more: t('tabout.side.ofPartition') },
      { href: keep(own, { tab: 'partitions' }) },
    ]} />
  {:else if reader}
    <ObjectDetail icon="people" title={reader.group} rows={ofReader(reader)} links={[
      { href: keep(`${base}/g/${enc(reader.group)}`) },
      { href: keep(crossing(cluster, reader.group, name)) },
    ]}>
      {#snippet below()}{@render mentions(connectors.filter((c) => c.group === reader.group))}{/snippet}
    </ObjectDetail>
  {:else if broker}
    <ObjectDetail icon="broker" title={t('tabout.draw.broker', { id: broker.id })}
      rows={[...(lost.has(broker.id) ? [{ label: t('tabout.side.state'), value: t('tabout.side.lost'), tone: 'bad' as const }] : []), ...(broker.rack ? [{ label: t('tabout.side.rack'), value: broker.rack }] : []), { label: t('tabout.side.machine'), value: broker.host }, ...ofBrokers([broker.id])]}
      links={[{ href: brokerHref(keep, base, broker.id) }, { href: keep(`${base}/b/${broker.id}`, { tab: 'replicas' }) }]} />
  {:else if rack}
    <ObjectDetail icon="rack" title={t('tabout.draw.rack', { rack: rack.name ?? '' })}
      rows={[{ label: t('tabout.side.brokers'), value: num(rack.brokers.length) }, ...ofBrokers(rack.brokers.map((b) => b.id))]} links={[]} />
  {:else}
    <ObjectDetail icon="queue" title={t('tabout.side.topic')} rows={ofTopic} links={[
      { href: keep(own, { tab: 'messages' }) },
      { href: keep(own, { tab: 'config' }) },
    ]}>
      {#snippet below()}
        {#if topic.summary.declared_by && at === undefined}
          <p data-testid="topic-declared-by" data-connect={topic.summary.declared_by}>
            <a href={keep(`${base}/connect`, { connect: topic.summary.declared_by })} data-testid="topic-declared-by-link"><CurveIcon name="plug" size={14} /> {t('connect.declared.topic', { connect: topic.summary.declared_by })} ↗</a>
          </p>
        {/if}
        {@render mentions(connectors.filter((c) => c.type === 'sink' && !readers?.some((r) => r.group === c.group)))}
      {/snippet}
    </ObjectDetail>
  {/if}
</div>

<style>
  .bad {
    color: var(--bad-ink);
  }
</style>
