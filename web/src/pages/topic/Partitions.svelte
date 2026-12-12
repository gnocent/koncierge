<script lang="ts" module>
  /** The size and the readers of each partition over the columns of the period: a null cell is unknown, not a zero. */
  export interface PartSeries {
    from: number;
    step: number;
    size: Map<number, (number | null)[]>;
    readers: Map<number, (number | null)[]>;
    readersMax: number;
  }
</script>

<script lang="ts">
  // The Partitions pane of a topic: the grid of the placement (a row per partition, a tile per replica), the distribution of the
  // partitions and the table of them; the partition chosen in the grid goes to the column of the screen. Nothing is read here: the page gives the topic, the map and the readings of the period,
  // and keeps the gestures (the callbacks open them).
  import ExportButton from '../../components/ExportButton.svelte';
  import Info from '../../components/Info.svelte';
  import PartitionDetail from '../../components/topics/PartitionDetail.svelte';
  import PartitionGrid from '../../components/topics/PartitionGrid.svelte';
  import Spark from '../../components/Spark.svelte';
  import TopicDistribution from '../../components/TopicDistribution.svelte';
  import type { ClusterMap, PartitionInfo, TopicDetail, TopicTimeline } from '../../lib/api';
  import { elrSay, hasElr } from '../../lib/elr';
  import { snapshotJob, type Format } from '../../lib/export';
  import { rateWords } from '../../lib/flow';
  import { bytes, num, utc } from '../../lib/format';
  import { median } from '../../lib/heat';
  import { t, tn, type Key } from '../../lib/i18n';
  import { partitionWriteFull } from '../../lib/lastWrite';
  import type { Poll } from '../../lib/poll.svelte';
  import { enc, router } from '../../lib/router.svelte';
  import { tip } from '../../lib/tip';
  import { placement, type PlacementCell } from '../../lib/topics/placement';
  import type { Snippet } from 'svelte';

  let {
    cluster,
    base,
    name,
    at,
    keep,
    topic,
    map,
    view,
    live,
    operator,
    rates,
    series,
    timeline,
    partSeries,
    showAll = $bindable(),
    chosen,
    onchoose,
    onside,
    onelect,
    onrebalance,
    onprepare,
  }: {
    cluster: string;
    base: string;
    name: string;
    at: number | undefined;
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
    topic: TopicDetail;
    map: ClusterMap;
    view: string | null;
    /** Producers and last write are read now: a past date does not have them. */
    live: boolean;
    /** The person may prepare gestures here, and the cluster is open to them. */
    operator: boolean;
    rates: Poll;
    series: Poll;
    timeline: TopicTimeline | null;
    partSeries: PartSeries | null;
    showAll: boolean;
    /** The partition chosen in the grid (in the address), shown in the column of the screen. */
    chosen: number | null;
    onchoose: (id: number | null) => void;
    /** Gives the page the detail of the chosen partition to put in the column; undefined when there is none. */
    onside: (detail: Snippet | undefined) => void;
    onelect: () => void;
    onrebalance: () => void;
    onprepare: (kind: 'partitions' | 'copy' | 'delete', partitions: number) => void;
  } = $props();

  const s = $derived(topic.summary);

  type Role = 'leader' | 'follower' | 'out_of_isr' | 'adding' | 'elr';
  interface Held {
    p: PartitionInfo;
    role: Role;
  }

  const roleOf = (p: PartitionInfo, r: number): Role =>
    r === p.leader ? 'leader' : p.isr.includes(r) ? 'follower' : p.adding?.includes(r) ? 'adding' : p.elr?.includes(r) ? 'elr' : 'out_of_isr';

  const held = $derived.by(() => {
    const by = new Map<number, Held[]>();
    for (const p of topic?.partitions ?? []) {
      for (const r of p.replicas) {
        if (!by.has(r)) by.set(r, []);
        by.get(r)?.push({ p, role: roleOf(p, r) });
      }
    }
    return by;
  });

  // The columns of the grid: the brokers holding this topic, by rack.
  const columns = $derived(
    (map?.racks ?? [])
      .map((d) => ({ name: d.name, brokers: d.machines.flatMap((m) => m.brokers).filter((b) => held.has(b.id)) }))
      .filter((d) => d.brokers.length > 0),
  );


  const count = $derived(topic?.partitions?.length ?? 0);
  // Kafka 4.x: the ELR of the partitions in trouble, when read. Without them, nothing of it shows.
  const withElr = $derived(hasElr(topic?.partitions));
  // The hovered copy, held here so that the strip and the other copies of the grid follow the same state.
  let hover = $state<{ p: number; b: number } | null>(null);
  const plan = $derived(placement(topic?.partitions ?? [], map));
  const byId = $derived(new Map((topic?.partitions ?? []).map((p) => [p.id, p])));
  const sayOf = (id: number, cell: PlacementCell) => {
    const p = byId.get(id);
    return p ? label({ p, role: cell.role }, cell.broker) : '';
  };
  const sizes = $derived(partSeries ? { from: partSeries.from, step: partSeries.step, cells: partSeries.size } : null);
  // A copy of the grid chooses its partition: its detail opens in the column, and Back returns.
  const chooseHref = (id: number) => keep(`${base}/t/${enc(name)}`, { tab: 'partitions', partition: String(id), view: undefined, broker: router.query.get('broker') ?? undefined });
  // The detail is mounted with the placement only (the table says the same facts under the same identifiers).
  const open = $derived(view !== 'table' && view !== 'balance' ? (byId.get(chosen ?? -1) ?? null) : null);
  $effect(() => {
    onside(open ? side : undefined);
    return () => onside(undefined);
  });

  const roleWord = (r: Role) => t(`topic.legend.${r === 'out_of_isr' ? 'out' : r}` as Key);
  function label(h: Held, broker: number): string {
    return t('topic.tile', {
      p: h.p.id,
      b: broker,
      role: roleWord(h.role),
      leader: h.p.leader < 0 ? t('topic.noLeader') : h.p.leader,
      replicas: h.p.replicas.join(', '),
      isr: h.p.isr.join(', ') || t('topic.noLeader'),
    });
  }

  // A partition opens on its messages; reached from a broker, the way back stays.
  const messagesOf = (id: number) =>
    keep(`${base}/t/${enc(name)}`, { tab: 'messages', partition: String(id), broker: router.query.get('broker') ?? undefined });
  // Début and Fin open the messages, filled and waiting for « Lire »: Début at the first message (start), Fin at the last (end − 1, the position `end` holds none); not for an empty partition or one without leader.
  const edge = (p: PartitionInfo, which: 'start' | 'end') => {
    if (p.leader < 0 || p.start === undefined || p.end === undefined || p.start >= p.end) return null;
    const offset = which === 'start' ? p.start : p.end - 1;
    return { offset, href: keep(`${base}/t/${enc(name)}`, { tab: 'messages', partition: String(p.id), offset: String(offset), wait: '1' }) };
  };
  // A broker opens with a partition of this topic framed: the first it leads, else the first it holds.
  const brokerFocus = (id: string) => {
    const b = Number(id);
    const ps = [...(topic?.partitions ?? [])].sort((x, y) => x.id - y.id);
    const p = ps.find((x) => x.leader === b) ?? ps.find((x) => x.replicas.includes(b));
    return keep(`${base}/b/${enc(id)}`, p ? { focus: `${name}/${p.id}` } : undefined);
  };
  const historyOf = (id: number) => keep(`${base}/t/${enc(name)}`, { tab: 'activity', view: 'history', partition: String(id) });

  const ROWS = 48;

  /** The last known value of a series of cells. */
  const lastKnown = (cells: (number | null)[] | undefined) => cells?.filter((v): v is number => v !== null).at(-1);
  // The messages a step produced as a rate; null where the partition was not read.
  const sparks = $derived.by(() => {
    if (!timeline) return null;
    const step = timeline.step;
    const byId = new Map(timeline.items.map((i) => [i.partition, i.produced.map((v) => (v < 0 ? null : v / step))]));
    let max = 0;
    for (const cells of byId.values()) for (const v of cells) if (v !== null && v > max) max = v;
    return { from: timeline.from / 1000, step, max, byId, short: timeline.data_from !== undefined && timeline.data_from > timeline.from };
  });
  // The band of the rates of all the partitions (C22.8): in each column from the lowest to the highest, the median as a line; and the
  // three figures of the current rates. Drawn in 240 × 32 on the scale of the highest.
  const BAND = { w: 240, h: 32 };
  const band = $derived.by(() => {
    if (!sparks) return null;
    const rows = [...sparks.byId.values()];
    const cols = Array.from({ length: rows[0]?.length ?? 0 }, (_, i) => {
      const v = rows.map((r) => r[i]).filter((x): x is number => x !== null);
      return v.length ? { lo: Math.min(...v), mid: median(v), hi: Math.max(...v) } : null;
    });
    const top = Math.max(0, ...cols.map((c) => c?.hi ?? 0));
    const x = (i: number) => ((i + 0.5) / cols.length) * BAND.w;
    const y = (v: number) => Math.round((BAND.h - 1 - (top > 0 ? v / top : 0) * (BAND.h - 2)) * 10) / 10;
    // The runs of columns that have a measure: a gap in the data is a gap in the band.
    const runs: { area: string; mid: string }[] = [];
    let run: { i: number; c: NonNullable<(typeof cols)[number]> }[] = [];
    const close = () => {
      if (run.length) {
        const up = run.map((r) => `${x(r.i)} ${y(r.c.hi)}`);
        const down = [...run].reverse().map((r) => `${x(r.i)} ${y(r.c.lo)}`);
        runs.push({ area: `M${up.join('L')}L${down.join('L')}Z`, mid: `M${run.map((r) => `${x(r.i)} ${y(r.c.mid)}`).join('L')}` });
      }
      run = [];
    };
    cols.forEach((c, i) => (c ? run.push({ i, c }) : close()));
    close();
    const now = (topic?.partitions ?? []).map(rateOf).filter((v): v is number => v !== undefined);
    return { runs, figures: now.length ? { min: Math.min(...now), mid: median(now), max: Math.max(...now) } : null };
  });
  // The order of the rows: by partition by default; a column head sorts, a second click reverses (the figures begin with the largest).
  type SortKey = 'id' | 'rate' | 'size' | 'readers';
  let order = $state<{ key: SortKey; dir: 1 | -1 }>({ key: 'id', dir: 1 });
  const sortBy = (key: SortKey) => (order = order.key === key ? { key, dir: order.dir === 1 ? -1 : 1 } : { key, dir: key === 'id' ? 1 : -1 });
  const ariaSort = (key: SortKey) => (order.key !== key ? 'none' : order.dir === 1 ? 'ascending' : 'descending');
  const mark = (key: SortKey) => (order.key !== key ? '' : order.dir === 1 ? ' ↑' : ' ↓');
  const valueOf = (p: PartitionInfo): number => {
    switch (order.key) {
      case 'rate':
        return rateOf(p) ?? -1;
      case 'size':
        return p.size ?? -1;
      case 'readers':
        return lastKnown(partSeries?.readers.get(p.id)) ?? -1;
      default:
        return p.id;
    }
  };
  const sorted = $derived(order.key === 'id' && order.dir === 1 ? (topic?.partitions ?? []) : [...(topic?.partitions ?? [])].sort((a, b) => (valueOf(a) - valueOf(b)) * order.dir || a.id - b.id));
  const shownParts = $derived(showAll ? sorted : sorted.slice(0, ROWS));
  // The rate of a row: the current one when the list has it, else the last step read.
  const rateOf = (p: PartitionInfo): number | undefined => p.rate ?? sparks?.byId.get(p.id)?.filter((v) => v !== null).at(-1) ?? undefined;
  const exportPartitions = (_f: Format, when: number) =>
    snapshotJob({
      cluster,
      view: 'topic-partitions',
      at: when,
      filters: { topic: name },
      format: _f === 'json' ? 'json' : 'csv',
      items: () =>
        (topic?.partitions ?? []).map((p) => ({
          partition: p.id,
          leader: p.leader,
          replicas: p.replicas.join(' '),
          isr: p.isr.join(' '),
          start: p.start,
          end: p.end,
          produced_per_second: rateOf(p),
          size: p.size,
          active_consumers: lastKnown(partSeries?.readers.get(p.id)),
          producers: p.producers,
          last_write: p.last_write,
        })),
    });
</script>

{#snippet side()}
  {#if open}
    {@const p = open}
    {@const rate = sparks?.byId.get(p.id)}
    {@const sz = partSeries?.size.get(p.id)}
    {@const rd = partSeries?.readers.get(p.id)}
    <PartitionDetail
      {p}
      minIsr={s.min_isr}
      {live}
      now={topic?.offsets_at ?? topic?.at ?? Date.now()}
      clock={s.newest?.clock}
      rate={{ now: rateOf(p), series: sparks && rate ? { from: sparks.from, step: sparks.step, cells: rate } : null, max: sparks?.max ?? 0 }}
      size={partSeries && sz ? { from: partSeries.from, step: partSeries.step, cells: sz } : null}
      readers={partSeries && rd ? { series: { from: partSeries.from, step: partSeries.step, cells: rd }, max: partSeries.readersMax } : null}
      messagesHref={messagesOf(p.id)}
      startHref={edge(p, 'start')?.href ?? null}
      endHref={edge(p, 'end')?.href ?? null}
      brokerHref={(b) => keep(`${base}/b/${b}`)}
      leaderHref={p.leader >= 0 ? keep(`${base}/b/${p.leader}`, { focus: `${name}/${p.id}` }) : null}
      historyHref={historyOf(p.id)}
      onclose={() => onchoose(null)}
    />
  {/if}
{/snippet}

    {#if view === 'table'}
    <section class="panel zone" aria-label={t('donnees.parts.table')} data-testid="partitions-fold">
      <header>
        <h2>{t('donnees.parts.table')}</h2>
        <div class="legend">
          <span><i class="part leader sample"></i>{t('topic.legend.leader')}</span>
          <span><i class="part follower sample"></i>{t('topic.legend.follower')}</span>
          <span><i class="part out_of_isr sample"></i>{t('topic.legend.out')}</span>
          <span><i class="part adding sample"></i>{t('topic.legend.adding')}</span>
          {#if [...held.values()].some((hs) => hs.some((h) => h.p.preferred !== undefined))}<span data-testid="legend-np"><i class="part leader np sample"></i>{t('topic.legend.notPreferred')}</span>{/if}
          {#if [...held.values()].some((hs) => hs.some((h) => h.p.rule))}<span data-testid="legend-rule"><i class="part follower rb sample"></i>{t('topic.legend.rule')}</span>{/if}
          {#if withElr}<span data-testid="table-legend-elr"><i class="part elr sample"></i>{t('topic.legend.elr')}</span>{/if}
        </div>
        <span class="spacer"></span>
        <ExportButton {cluster} view="topic-partitions" title={t('export.title.partitions')} {at} filters={{ topic: name }} formats={[{ id: 'csv' }, { id: 'json' }]} start={exportPartitions} />
      </header>
      {#if rates.status === 'failed' && !timeline}
        <p class="muted" data-testid="partitions-rate-error">{t('common.error', { msg: rates.message })}</p>
      {/if}
      {#if series.status === 'failed' && !partSeries}
        <p class="muted" data-testid="partitions-series-error">{t('common.error', { msg: series.message })}</p>
      {/if}
      {#if band && band.runs.length}
        <div class="band" data-testid="partitions-band">
          <svg viewBox={`0 0 ${BAND.w} ${BAND.h}`} width={BAND.w} height={BAND.h} role="img" aria-label={t('partitions.bandHelp')} use:tip={t('partitions.bandHelp')}>
            {#each band.runs as r}<path class="area" d={r.area} /><path class="mid" d={r.mid} />{/each}
          </svg>
          <span><b>{t('partitions.band')}</b>{#if band.figures} <span class="muted" data-testid="partitions-band-figures">{t('partitions.bandFigures', { min: rateWords(band.figures.min), mid: rateWords(band.figures.mid), max: rateWords(band.figures.max) })}</span>{/if}</span>
        </div>
      {/if}
      <div class="grid">
      <table class="data dense" data-testid="topic-partitions">
        <thead>
          <tr class="rack-row">
            <th></th>
            {#each columns as d (d.name)}<th class="rack-head" colspan={d.brokers.length}>{d.name}</th>{/each}
            <th colspan={(live ? 8 : 6) + (withElr ? 2 : 0)}></th>
          </tr>
          <tr>
            <th class="num" aria-sort={ariaSort('id')}><button type="button" class="link" onclick={() => sortBy('id')} data-testid="partitions-sort-id">{t('partitions.id')}{mark('id')}</button></th>
            {#each columns as d (d.name)}
              {#each d.brokers as b, i (b.id)}
                <th class="cell" class:first={i === 0}><a href={keep(`${base}/b/${b.id}`)}>{b.id}</a></th>
              {/each}
            {/each}
            {#if withElr}<th data-testid="partitions-elr-head">{t('partitions.elr')} <Info text={t('partitions.elrHelp')} /></th>{/if}
            <th class="num">{t('partitions.start')}</th>
            <th class="num">{t('partitions.end')}</th>
            <th class="num" data-testid="partitions-rate-head" aria-sort={ariaSort('rate')}><button type="button" class="link" onclick={() => sortBy('rate')} data-testid="partitions-sort-rate">{t('partitions.produced')}{mark('rate')}</button> <Info text={sparks?.short ? `${t('partitions.producedHelp')} ${t('partitions.producedShort')}` : t('partitions.producedHelp')} /></th>
            <th class="num" data-testid="partitions-size-head" aria-sort={ariaSort('size')}><button type="button" class="link" onclick={() => sortBy('size')} data-testid="partitions-sort-size">{t('partitions.size')}{mark('size')}</button> <Info text={t('partitions.sizeHelp')} /></th>
            <th class="num" data-testid="partitions-readers-head" aria-sort={ariaSort('readers')}><button type="button" class="link" onclick={() => sortBy('readers')} data-testid="partitions-sort-readers">{t('partitions.readers')}{mark('readers')}</button> <Info text={t('partitions.readersHelp')} /></th>
            {#if withElr}<th data-testid="partitions-say-head">{t('col.state')}</th>{/if}
            {#if live}
              <th class="num" data-testid="partitions-producers-head">{t('partitions.producers')} <Info text={`${t('partitions.producersHelp')} ${t('partitions.producersNote')}`} /></th>
              <th data-testid="partitions-lastwrite-head">{t('partitions.lastWrite')}</th>
            {/if}
            <th></th>
          </tr>
        </thead>
        <tbody>
          {#each shownParts as p (p.id)}
            {@const edgeStart = edge(p, 'start')}
            {@const edgeEnd = edge(p, 'end')}
            <tr data-testid={`partition-row-${p.id}`}>
              <td class="num strong">
                <a href={messagesOf(p.id)}>{p.id}</a>
                {#if p.leader < 0}<span class="absent">{t('topic.noLeader')}</span>{/if}
                {#if p.preferred !== undefined}<span class="badge tone-warn" data-testid={`partition-notpreferred-${p.id}`}>{t('partitions.notPreferred', { b: p.preferred })}</span>{/if}
                {#if p.rule}<span class="badge tone-bad" use:tip={t(`partitions.ruleTip.${p.rule}` as Key)} data-testid={`partition-rule-${p.id}`}>{t('partitions.rule')}</span>{/if}
              </td>
              {#each columns as d (d.name)}
                {#each d.brokers as b, i (b.id)}
                  <td class="cell" class:first={i === 0}>
                    {#if p.replicas.includes(b.id)}
                      {@const role = roleOf(p, b.id)}
                      <a
                        class="part {role}"
                        class:np={role === 'leader' && p.preferred !== undefined}
                        class:rb={!!p.rule}
                        href={role === 'leader' ? keep(`${base}/b/${b.id}`, { focus: `${name}/${p.id}` }) : keep(`${base}/b/${b.id}`)}
                        aria-label={label({ p, role }, b.id)}
                        data-broker={b.id}
                        data-role={role}
                        use:tip={label({ p, role }, b.id)}></a>
                    {/if}
                  </td>
                {/each}
              {/each}
              {#if withElr}
                <td class="elr" data-testid={`partition-elr-${p.id}`}>
                  {#if p.elr?.length}
                    <span class="mono">{p.elr.join(', ')}</span>
                  {:else}
                    <span class="muted">—</span>
                    {#if p.last_known_elr?.length}<span class="muted small">{t('partitions.elrLast', { b: p.last_known_elr.join(', ') })}</span>{/if}
                  {/if}
                </td>
              {/if}
              <td class="num">{#if edgeStart}<a href={edgeStart.href} use:tip={t('partitions.startLink', { n: num(edgeStart.offset) })} data-testid={`partition-start-${p.id}`}>{num(p.start)}</a>{:else}{num(p.start)}{/if}</td>
              <td class="num">{#if edgeEnd}<a href={edgeEnd.href} use:tip={t('partitions.endLink', { n: num(edgeEnd.offset) })} data-testid={`partition-end-${p.id}`}>{num(p.end)}</a>{:else}{num(p.end)}{/if}{#if p.start !== undefined && p.start === p.end} <span class="muted" data-testid={`partition-empty-${p.id}`}>{t('partitions.empty')}</span>{/if}</td>
              <td class="num rate" data-testid={`partition-rate-${p.id}`}>
                {#if sparks?.byId.get(p.id)}
                  {@const r = rateOf(p)}
                  <Spark cells={sparks.byId.get(p.id) ?? []} from={sparks.from} step={sparks.step} max={sparks.max} fmt={rateWords} testid={`partition-spark-${p.id}`} />
                  <span class="now">{r === undefined ? '—' : rateWords(r)}</span>
                {:else}
                  <span class="muted">—</span>
                {/if}
              </td>
              <td class="num rate" data-testid={`partition-size-${p.id}`}>
                {#if partSeries?.size.get(p.id)}
                  <!-- Its own scale: the size of a row says its own growth and its purges, the figure its order of magnitude. -->
                  <Spark cells={partSeries.size.get(p.id) ?? []} from={partSeries.from} step={partSeries.step} fmt={bytes} testid={`partition-size-spark-${p.id}`} />
                {/if}
                <span class="now">{p.size ? bytes(p.size) : '—'}</span>
              </td>
              <td class="num rate" data-testid={`partition-readers-${p.id}`}>
                {#if partSeries?.readers.get(p.id)}
                  {@const last = lastKnown(partSeries.readers.get(p.id))}
                  <Spark cells={partSeries.readers.get(p.id) ?? []} from={partSeries.from} step={partSeries.step} max={partSeries.readersMax} fmt={num} testid={`partition-readers-spark-${p.id}`} />
                  <span class="now">{last === undefined ? '—' : num(last)}</span>
                {:else}
                  <span class="muted">—</span>
                {/if}
              </td>
              {#if withElr}
                {@const say = elrSay(p, s.min_isr)}
                <td class="say" class:hard={say?.hard} class:warn={say && p.leader >= 0} class:bad={say && p.leader < 0} data-testid={`partition-say-${p.id}`}>{say?.text ?? ''}</td>
              {/if}
              {#if live}
                <td class="num" data-testid={`partition-producers-${p.id}`}>
                  {#if p.producers === undefined}
                    <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
                    <span class="muted" tabindex="0" use:tip={t('partitions.producersUnknownWhy')}>{t('partitions.producersUnknown')}</span>
                  {:else}
                    {num(p.producers)}
                  {/if}
                  {#if p.open_txn_offset !== undefined}
                    <span class="badge warn" use:tip={t('partitions.openTxnTip', { offset: num(p.open_txn_offset) })} data-testid={`partition-txn-${p.id}`}>{t('partitions.openTxn')}</span>
                  {/if}
                </td>
                <td data-testid={`partition-lastwrite-${p.id}`} use:tip={p.last_write ? utc(p.last_write) : ''}>{partitionWriteFull(p, topic?.offsets_at ?? topic?.at ?? Date.now(), s.newest?.clock)}</td>
              {/if}
              <td>
                {#if p.leader >= 0}<a href={keep(`${base}/b/${p.leader}`, { focus: `${name}/${p.id}` })} data-testid={`partition-inbroker-${p.id}`}>{t('partitions.inBroker', { b: p.leader })} ↗</a>{/if}
                <a href={historyOf(p.id)} data-testid={`partition-history-${p.id}`}>{t('topic.tab.history')}</a>
              </td>
            </tr>
          {/each}
          {#if !showAll && count > ROWS}
            <tr data-testid="partitions-others">
              <td colspan={1 + columns.reduce((a, d) => a + d.brokers.length, 0) + (live ? 8 : 6) + (withElr ? 2 : 0)} class="others muted">
                {tn('partitions.others', count - ROWS)} · <button class="link" onclick={() => (showAll = true)} data-testid="partitions-show-all">{t('partitions.show')}</button>
              </td>
            </tr>
          {/if}
        </tbody>
      </table>
      </div>
    </section>
    {:else if view === 'balance'}
    <TopicDistribution
      {cluster}
      topic={name}
      {at}
      {operator}
      rate={at === undefined ? s.rate : undefined}
      lag={at === undefined ? s.lag : undefined}
      partitionHref={(id) => keep(`${base}/t/${enc(name)}`, { tab: 'activity', view: 'curves', partition: id })}
      brokerHref={brokerFocus}
      placementHref={keep(`${base}/t/${enc(name)}`, { tab: 'partitions' })}
      {onelect}
      {onrebalance}
      {onprepare}
    />
    {:else}
    <section class="panel zone" aria-label={t('topic.map')}>
      <header>
        <h2>{t('topic.map')}</h2>
        <Info text={t('topic.help')} />
      </header>
      <PartitionGrid {plan} href={chooseHref} brokerHref={(b) => keep(`${base}/b/${b}`)} say={sayOf} bind:hover sizes={sizes} elr={withElr} />
    </section>
    {/if}
    <section class="panel zone" aria-label={t('donnees.parts.evolution')} data-testid="partitions-evolution">
      <header>
        <h2>{t('donnees.parts.evolution')}</h2>
        <span class="muted small">{t('donnees.parts.evolutionHint')}</span>
        <a href={keep(`${base}/t/${enc(name)}`, { tab: 'activity', view: 'history', partition: undefined })} data-testid="partitions-evolution-link">{t('donnees.parts.evolutionLink')} ↗</a>
      </header>
    </section>

<style>
  /* The table and the band are reached by their identifier, so that no other table or band of the application is. */
  :global(table.dense[data-testid='topic-partitions'] th),
  :global(table.dense[data-testid='topic-partitions'] td) {
    padding: var(--s1) var(--s2);
    font-size: var(--t1);
    font-variant-numeric: tabular-nums;
    white-space: nowrap;
  }
  :global(.band[data-testid='partitions-band']) {
    display: flex;
    align-items: center;
    gap: var(--s2);
    margin: 0 0 var(--s2);
    font-size: var(--t1);
  }
  .strong {
    font-weight: 600;
  }
  .rate .now {
    display: inline-block;
    min-width: 5.2em;
    text-align: right;
  }
  .others {
    text-align: center;
  }
  .band svg {
    flex: none;
    cursor: help;
  }
  .band .area {
    fill: color-mix(in srgb, var(--series-1) 22%, transparent);
  }
  .band .mid {
    fill: none;
    stroke: var(--series-1);
    stroke-width: 1.2;
    stroke-linejoin: round;
  }
  .link {
    padding: 0;
    border: 0;
    background: none;
    color: var(--accent);
    cursor: pointer;
    font-family: inherit;
    font-size: inherit;
  }
  .absent {
    color: var(--bad-ink);
    font-weight: 600;
  }
  .zone {
    padding: var(--s2) var(--s2) var(--s2);
    min-width: 0;
  }
  .zone header {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--s1) var(--s3);
    margin-bottom: var(--s2);
  }
  h2 {
    margin: 0;
    font-size: var(--t2);
  }
  .legend {
    margin: 0;
    gap: 0 var(--s3);
    font-size: var(--t1);
  }
  /* Full = leader, outline = follower, striped = out of ISR: three ways to
     be read, in colour or not. */
  .part {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 1.25rem;
    height: 1.25rem;
    border-radius: var(--r1);
    font-size: var(--t1);
    font-weight: 600;
    font-variant-numeric: tabular-nums;
    cursor: default;
    transition: opacity 160ms var(--ease);
  }
  .legend .part {
    width: 0.8rem;
    height: 0.8rem;
    margin-right: var(--s1);
    vertical-align: -0.12rem;
  }
  .part.leader {
    background: var(--role-leader);
    color: #fff;
  }
  .part.follower {
    box-shadow: inset 0 0 0 1.5px var(--role-leader);
    color: var(--text);
  }
  .part.out_of_isr {
    background: var(--role-out-pattern);
    color: var(--on-out);
    text-shadow: 0 0 2px var(--role-out);
  }
  .part.adding {
    background: var(--role-moving);
    color: #fff;
  }
  /* Out of the ISR but in the ELR: it kept all the committed data. Dashed outline, no stripes. */
  /* Not preferred leader: orange ring; partition off the rule of the racks: red ring (the figures 5a and 5b of the mock-up). */
  .part.np {
    outline: 2px solid var(--warn);
    outline-offset: 1px;
  }
  .part.rb {
    outline: 2px solid var(--bad);
    outline-offset: 1px;
  }
  /* Both marks: the two rings stay, the red one inside, the orange one around it. */
  .part.np.rb {
    outline: 2px solid var(--bad);
    box-shadow:
      0 0 0 4px var(--surface),
      0 0 0 6px var(--warn);
  }
  .part.elr {
    border: 1.5px dashed var(--warn);
    color: var(--text);
  }
  .grid td.say {
    white-space: normal;
    max-width: 24rem;
    font-size: var(--t1);
  }
  .grid td.say.warn {
    color: var(--warn-ink);
  }
  .grid td.say.bad {
    color: var(--bad-ink);
  }
  .grid td.say.hard {
    font-weight: 600;
    box-shadow: inset 4px 0 0 var(--bad);
  }
  .grid td.elr {
    font-variant-numeric: tabular-nums;
    white-space: nowrap;
  }
  .small {
    font-size: var(--t1);
  }
  .grid {
    overflow-x: auto;
  }
  .grid th.cell,
  .grid td.cell {
    width: 1.7rem;
    padding-inline: 0;
    text-align: center;
  }
  .grid .first {
    border-left: 1px solid var(--border-strong);
  }
  .rack-head {
    border-left: 1px solid var(--border-strong);
    color: var(--muted);
    font-weight: 500;
    text-align: left;
  }
  .grid .part {
    vertical-align: middle;
  }
</style>
