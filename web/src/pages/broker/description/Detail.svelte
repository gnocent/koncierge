<script lang="ts">
  // The column on the right: what is chosen in the drawing (a topic or family, a consumer group, a disk, else the broker itself).
  import ObjectDetail from '../../../components/group/draw/ObjectDetail.svelte';
  import type { BrokerDetail, ClusterMap, DashboardBlock } from '../../../lib/api';
  import type { BrokerFlow, FlowGroup, FlowRow } from '../../../lib/api/brokerFlow';
  import { bytes, duration, fullRate, num, pct, sinceClock } from '../../../lib/format';
  import { t, tn } from '../../../lib/i18n';
  import { keep } from '../../../lib/links';
  import { enc, href } from '../../../lib/router.svelte';
  import { session } from '../../../lib/session.svelte';
  import type { Lu } from './address';
  import { freeOf, offlineRows, quorumRead, rateFigure } from './floor';
  import { behindSaid, lateOf, rateSaid } from './said';
  import { fullDay } from '../../../lib/fullDay';

  let { flow, broker, id, cluster, at, chosen, map }: { flow: BrokerFlow; broker: BrokerDetail; id: number; cluster: string; at: number | undefined; chosen: Lu | null; map: ClusterMap | null } = $props();

  const base = $derived(`/c/${enc(cluster)}`);
  const tab = (name: string, extra: Record<string, string> = {}) => keep(`${base}/b/${id}`, { tab: name, ...extra });
  const operator = $derived(!!session.info?.super && at === undefined);
  const alert = (scope: string, object: string, metric?: string) => (operator ? [{ href: href(`${base}/alerts`, { view: 'rules', new: 1, scope, object, ...(metric ? { metric } : {}) }) }] : []);

  const group = $derived(chosen?.kind === 'group' ? flow.groups?.find((g) => g.name === chosen.name) : undefined);
  const disk = $derived(chosen?.kind === 'disk' ? flow.disks.find((d) => d.dir === chosen.name) : undefined);
  const row = $derived((chosen?.kind === 'topic' || chosen?.kind === 'family' ? flow.rows.find((r) => r.name === chosen.name) : undefined) ?? (group || disk ? undefined : flow.rows[0]));

  /** « Épingler » writes a block of the dashboard: one figure of the object, now. */
  const block = (object: 'topic' | 'group', name: string, measure: string) => ({ id: '', form: 'indicator', title: '', w: 0, h: 0, clusters: [cluster], object, selection: { mode: 'names', names: [name] }, measure, reduce: 'each', window: 'now' }) as DashboardBlock;
  // An estimate, or a floor when a partition has no rate, as the lines of the drawing say it.
  const speed = (v: number | undefined, partial?: boolean) => (flow.rates === 'not_kept' ? '—' : rateFigure(v, partial, (x) => `${partial ? '' : '≈ '}${bytes(x)}/s`, t('bdesc.draw.nothing')));
  /** Said when the rates are not those of the view. */
  const ratesOf = $derived(flow.rates_at && flow.rates !== 'not_kept' ? [{ label: t('bdesc.detail.ratesAt'), value: sinceClock(flow.rates_at, at ?? Date.now()) }] : []);
  function ofRow(r: FlowRow) {
    const msgs = r.bytes === undefined && r.messages !== undefined && flow.rates !== 'not_kept';
    const written = msgs ? rateFigure(r.messages, r.partial, (x) => t('bdesc.draw.msgs', { rate: fullRate(x) }), t('bdesc.draw.nothing')) : speed(r.bytes, r.partial);
    const hot = r.hot;
    return [
      { label: t('bdesc.detail.writtenHere'), value: written },
      { label: t('bdesc.detail.onDisk'), value: r.size === undefined ? (broker.lost ? t('bdesc.draw.unknown') : '—') : `${r.size_partial && r.size ? '≥ ' : ''}${bytes(r.size)}` },
      ...(r.topics === undefined ? [] : [{ label: t('bdesc.detail.topics'), value: num(r.topics) }]),
      { label: t('bdesc.detail.led'), value: r.of ? t('bdesc.detail.ledOf', { n: num(r.leads), total: num(r.of) }) : num(r.leads) },
      { label: t('bdesc.detail.copies'), value: num(r.copies) },
      ...(hot ? [{ label: t('bdesc.detail.hotAlone', { id: hot.partition }), value: t('bdesc.draw.msgs', { rate: fullRate(hot.messages) }) }] : []),
      { label: t('bdesc.detail.copiedOut'), value: speed(r.copied_out, r.partial) },
      ...ratesOf,
    ];
  }
  function ofGroup(g: FlowGroup) {
    const tone = lateOf(g) ? ('bad' as const) : undefined;
    const from = g.from?.flatMap((f) => (f.row ? [f.row] : [])) ?? [];
    return [
      { label: t('bdesc.detail.lag'), value: behindSaid(g, duration), tone },
      { label: t('bdesc.detail.readsHere'), value: rateSaid(g, flow), tone, whole: !!flow.read_unknown },
      ...(g.from?.length ? [{ label: t('bdesc.detail.topicsRead'), value: num(g.from.length) }] : []),
      ...(flow.by === 'topic' && from.length ? [{ label: t('bdesc.detail.which'), value: from.join(', '), whole: true }] : []),
      ...ratesOf,
    ];
  }
  const free = $derived(freeOf(flow.disks));
  const dir = $derived(disk ? broker.log_dirs?.find((d) => d.dir === disk.dir) : undefined);
</script>

<div class="side" data-testid="broker-description-side">
  {#if group}
    {#key group.name}
      <ObjectDetail pin={at === undefined ? { block: block('group', group.name, 'group_delay'), testid: 'broker-description-pin' } : undefined} icon="people" title={group.name} rows={ofGroup(group)} links={[{ href: keep(`${base}/g/${enc(group.name)}`) }, ...alert('group', group.name, 'group.lag_seconds')]} />
    {/key}
  {:else if disk}
    <ObjectDetail
      icon="disk"
      title={disk.dir}
      rows={[
        ...offlineRows(disk, { t }),
        { label: t('bdesc.detail.used'), value: disk.used === undefined || disk.total === undefined ? '—' : `${bytes(disk.used)}, ${pct((disk.used / disk.total) * 100)}`, tone: disk.level },
        { label: t('bdesc.detail.free'), value: disk.used === undefined || disk.total === undefined ? '—' : bytes(disk.total - disk.used) },
        ...(fullDay(disk.full_at, at ?? Date.now()) === undefined ? [] : [{ label: t('bdesc.detail.full'), value: fullDay(disk.full_at, at ?? Date.now())!, tone: 'warn' as const }]),
        ...(dir?.replicas === undefined || (disk.offline && !dir.replicas) ? [] : [{ label: t('bdesc.detail.replicas'), value: num(dir.replicas) }]),
        ...(dir?.led === undefined || (disk.offline && !dir.led) ? [] : [{ label: t('bdesc.detail.leaders'), value: num(dir.led) }]),
        ...(disk.same_disk ? [{ label: t('bdesc.detail.sameDisk'), value: t('bdesc.detail.yes') }] : []),
      ]}
      links={[{ href: tab('replicas', at === undefined && flow.disks.length > 1 ? { dir: disk.dir } : {}), more: at === undefined && flow.disks.length > 1 ? t('bdesc.way.ofDisk') : undefined }, ...alert('broker', String(id), 'broker.disk_ratio')]}
    />
  {:else if row}
    {#key row.name}
      <ObjectDetail
        pin={at === undefined && flow.by === 'topic' ? { block: block('topic', row.name, 'topic_rate'), testid: 'broker-description-pin' } : undefined}
        icon={flow.by === 'family' ? 'folder' : 'queue'}
        title={row.name}
        rows={ofRow(row)}
        links={flow.by === 'family'
          ? [{ href: tab('replicas', { lu: `family:${row.name}` }), more: t('bdesc.way.ofFamily') }, { href: keep(`${base}/org`, { tab: 'topics', family: row.name }), more: t('bdesc.way.ofFamily') }]
          : [{ href: tab('replicas', { lu: `topic:${row.name}` }), more: t('bdesc.way.ofTopic') }, { href: keep(`${base}/t/${enc(row.name)}`) }, ...alert('topic', row.name)]}
      />
    {/key}
  {:else}
    <ObjectDetail
      icon="broker"
      title={t('bdesc.draw.broker', { id })}
      rows={[
        { label: t('bdesc.detail.rack'), value: broker.rack || '—' },
        { label: t('bdesc.detail.machine'), value: broker.machine },
        ...(quorumRead(map) ? [{ label: t('bdesc.detail.controller'), value: t(broker.quorum_leader ? 'bdesc.detail.active' : broker.voter ? 'bdesc.detail.standby' : 'bdesc.detail.no') }] : []),
        { label: t('bdesc.detail.free'), value: free === undefined ? '—' : bytes(free) },
        ...(flow.disks.length === 1 ? [{ label: t('bdesc.detail.disk'), value: flow.disks[0].dir }] : []),
      ]}
      links={[{ href: tab('config') }, { href: tab('restarts') }]}
    />
  {/if}
</div>

<style>
  .side {
    display: grid;
    gap: var(--s3);
    min-width: 0;
  }
</style>
