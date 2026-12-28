<script lang="ts">
  // The replicas of a broker as a table: a line per topic that unfolds into its partitions; in a crowd, a line per family first.
  import type { BrokerReplicas, ReplicaTopic } from '../../../lib/api/home';
  import { bytes, num, rate } from '../../../lib/format';
  import { rackPaint } from '../../../lib/groupDraw';
  import { t, tn } from '../../../lib/i18n';
  import DataTable, { type Column } from '../../../components/frame/DataTable.svelte';
  import DrawPicto from '../../../components/group/draw/DrawPicto.svelte';
  import Loupe from '../../../components/group/draw/Loupe.svelte';
  import { tip } from '../../../lib/tip';
  import { isNarrowed, luParam, type Address } from './address';
  import { chosenOf } from './detail';
  import { isCrowd, lineOf, order, sumSaid } from './facts';
  import { tableLines, type TableLine } from './table';
  import { overOf, signed } from './top';

  let { data, topics, address, family, old = false, onpick, opens }: { data: BrokerReplicas; topics: ReplicaTopic[]; address: Address; family: string | null; old?: boolean; onpick: (lu: string) => void; opens: (lu: string) => boolean } = $props();

  // A comparison asked at the foot, and held by a capture of that date.
  const compare = $derived(address.cmp !== null && !data.then_missing && data.state !== 'lost');
  let unfolded = $state<Record<string, boolean>>({});

  // Until a head is asked for, the table follows the measure of the axis.
  let asked = $state<{ sort: string; down: boolean } | null>(null);
  const sort = $derived(asked?.sort ?? (address.axis === 'produced' ? 'rate' : address.axis));
  const down = $derived(asked?.down ?? true);

  const chosen = $derived(chosenOf(data, address.lu, order(topics.map(lineOf), address.axis), isNarrowed(address)));
  const families = $derived(family === null && isCrowd(topics.length));
  const held = $derived(family === null ? topics : topics.filter((x) => x.family === family));
  // Folded or unfolded by hand; without it, the topic of what is chosen is open, and all of them when a search keeps few lines.
  let folds = $state<Record<string, boolean>>({});
  const open = $derived.by(() => {
    const lu = address.lu;
    const first = lu?.kind === 'topic' ? lu.name : lu?.kind === 'partition' ? lu.topic : chosen?.slice(0, chosen.lastIndexOf('/'));
    const few = isNarrowed(address) && held.reduce((n, x) => n + x.replicas.length, 0) <= 100;
    return new Set(held.map((x) => x.topic).filter((name) => folds[name] ?? (few || name === first)));
  });
  const lines = $derived(
    tableLines(held, { sort, down, open, families, compare, fold: compare && !address.q.trim(), unfolded: new Set(Object.keys(unfolded).filter((k) => unfolded[k])) }),
  );
  const selected = $derived(chosen === null ? ((address.lu && luParam(address.lu)) ?? undefined) : `partition:${chosen}`);

  // One scale for the whole table: the biggest topic or family.
  const groups = $derived(lines.filter((l) => l.kind === 'family' || l.kind === 'topic'));
  const most = $derived({ size: Math.max(0, ...groups.map((l) => l.size ?? 0)), rate: Math.max(0, ...groups.map((l) => l.rate ?? 0)) });
  const peers = $derived(new Map((data.brokers ?? []).map((b) => [b.id, b.rack])));
  const racks = $derived([...new Set(peers.values())].sort());

  function choose(key: string) {
    const l = lines.find((x) => x.key === key);
    if (!l) return;
    if (l.kind === 'unchanged') return void (unfolded[l.name] = !l.open);
    const lu = luParam(l.kind === 'partition' ? { kind: 'partition', topic: l.name, partition: l.partition! } : { kind: l.kind as 'family' | 'topic', name: l.name })!;
    // The click that shows a topic alone unfolds it: its partitions are what is left to see.
    if (l.kind === 'topic') folds[l.name] = opens(lu) || !open.has(l.name);
    onpick(lu);
  }

  /** What came and left since the date compared to. */
  function gap(l: TableLine): string {
    if (l.change) return t(l.change === 'led' ? 'brep.table.led' : l.change === 'gone' ? 'brep.table.gone' : 'brep.table.arrived');
    const c = l.changes;
    if (!c) return '';
    return ([['nArrived', c.arrived], ['nGone', c.gone], ['nLed', c.led]] as const)
      .filter(([, n]) => n > 0)
      .map(([key, n]) => tn(`brep.table.${key}`, n, { n: num(n) }))
      .join(' · ');
  }
  const over = $derived(overOf(data.at, data.then, { t }));
  const columns = $derived<Column<TableLine>[]>([
    { id: 'name', label: families ? t('brep.draw.family') : t('brep.table.head'), sort: 'name', text: (l) => l.name },
    { id: 'replicas', label: t('brep.table.replicas'), sort: 'replicas', num: true, text: (l) => (l.replicas === undefined ? '' : num(l.replicas)) },
    { id: 'leaders', label: t('brep.table.leaders'), sort: 'leaders', fold: true, num: true, text: (l) => (l.leaders === undefined ? '' : num(l.leaders)) },
    { id: 'others', label: t('brep.table.others'), fold: 'wide', text: () => '', cell: others },
    { id: 'size', label: t('brep.table.size'), sort: 'size', num: true, text: () => '', cell: size },
    { id: 'growth', label: over.charAt(0).toUpperCase() + over.slice(1), sort: 'growth', num: true, text: (l) => (l.kind === 'unchanged' ? '' : !compare && l.change === 'arrived' ? t('brep.table.arrived') : (sumSaid(l.growth, !!l.partial?.growth, 'growth', (n) => signed(n, bytes)) ?? '—')), hint: (l) => (sumSaid(l.growth, !!l.partial?.growth, 'growth', String) === undefined && !l.change && l.kind !== 'unchanged' ? t('brep.draw.unmeasured') : undefined) },
    ...(compare && lines.some((l) => gap(l)) ? [{ id: 'gap', label: t('brep.table.gap'), sort: 'gap', text: gap }] : []),
    { id: 'rate', label: address.unit ? `${t('brep.by.produced')}, ${t('brep.unit.bytes')}` : t('brep.table.produced'), sort: 'rate', num: true, text: () => '', cell: produced },
    { id: 'stop', label: data.state === 'lost' ? t('brep.draw.without') : t('brep.draw.ifStops'), sort: 'stop', text: () => '', cell: stop },
  ]);
</script>

<!-- The gradients of the bars, drawn once: never a flat fill. -->
<svg width="0" height="0" aria-hidden="true">
  <defs>
    {#each [['brt-size', 'var(--kept)'], ['brt-rate', 'var(--series-1)'], ['brt-warn', 'var(--warn)']] as [id, color] (id)}
      <linearGradient {id} x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color={color} stop-opacity="0.25" /><stop offset="1" stop-color={color} stop-opacity="0.65" /></linearGradient>
    {/each}
  </defs>
</svg>

<div data-testid="broker-replicas-table">
  <DataTable {columns} rows={lines} cle={(l) => l.key} {name} {sort} {down} onsort={(s, d) => (asked = { sort: s, down: d })} testid="broker-replicas-lines" stale={old} choisi={selected} onchoisi={choose} rowAttrs={(l) => ({ 'data-testid': `broker-replicas-line-${l.kind === 'partition' ? `${l.name}/${l.partition}` : l.name}` })} />
</div>

{#snippet name(l: TableLine)}
  {#if l.kind === 'unchanged'}
    <span class="group muted" class:part={l.name !== ''}><span class="fold" aria-hidden="true">{l.open ? '▾' : '▸'}</span>{tn('brep.table.unchanged', l.replicas!, { n: num(l.replicas!) })}</span>
  {:else if l.kind === 'partition'}
    <span class="part">
      <b>p{l.partition}</b>
      <span class="role" class:bad={l.role === 'out_of_isr'}>
        {#if l.role === 'leader'}<svg width="14" height="14" aria-hidden="true"><DrawPicto name="crown" x={0} y={0} size={14} /></svg> {t('brep.draw.leader')}
        {:else if l.role === 'adding'}{t('brep.draw.adding')}
        {:else if l.copy && l.source !== undefined}{t('brep.table.copyFrom', { id: l.source })}
        {:else if l.copy}{t('brep.draw.copy')}{/if}
      </span>
    </span>
  {:else}
    <span class="group">
      {#if l.kind === 'topic'}<span class="fold" aria-hidden="true">{l.open ? '▾' : '▸'}</span>{:else}<svg width="14" height="14" aria-hidden="true"><DrawPicto name="folder" x={0} y={0} size={14} /></svg>{/if}
      <b>{l.name}</b>
      {#if opens(`${l.kind}:${l.name}`)}<span class="glass" use:tip={t('again.again', { name: l.name })}><svg width="20" height="20"><Loupe x={10} y={10} /></svg></span>{/if}
      {#if l.kind === 'family'}<span class="muted">{tn('brep.top.ofTopics', l.topics!, { n: num(l.topics!) })}</span>{/if}
      {#if l.late}<span class="bad">{tn('brep.top.late', l.late, { n: num(l.late) })}</span>{/if}
    </span>
  {/if}
{/snippet}
{#snippet others(l: TableLine)}
  {#if l.others}
    {#each l.others as b (b)}<b class="peer" style:color={peers.has(b) ? rackPaint(peers.get(b), racks) : undefined}>{b}</b>{/each}
  {:else if l.brokers !== undefined}
    <span class="muted">{tn('brep.table.brokers', l.brokers, { n: num(l.brokers) })}</span>
  {/if}
{/snippet}
{#snippet bar(v: number | undefined, max: number, fill: string, text: string, grey: boolean)}
  {#if v === undefined}
    <span class="muted">{t('brep.draw.unmeasured')}</span>
  {:else}
    <span class="measure" class:muted={grey}>
      <svg width="72" height="10" aria-hidden="true">
        <rect width="72" height="10" rx="3" fill="var(--border)" fill-opacity="0.45" />
        {#if !grey && max > 0 && v > 0}<rect width={Math.max(2, (72 * v) / max)} height="10" rx="3" fill="url(#{fill})" />{/if}
      </svg>
      <span class="figure">{text}</span>
    </span>
  {/if}
{/snippet}
{#snippet size(l: TableLine)}
  {#if l.kind !== 'unchanged' && l.change !== 'gone'}{@const text = sumSaid(l.size, !!l.partial?.size, 'size', (n) => `${data.estimated ? '≈ ' : ''}${bytes(n)}`)}{@render bar(text === undefined ? undefined : l.size, most.size, l.apart ? 'brt-warn' : 'brt-size', text ?? '', false)}{/if}
{/snippet}
{#snippet produced(l: TableLine)}
  <!-- A group without a leader here produces nothing on this broker: not a measure that is missing. -->
  {#if l.kind === 'unchanged' || l.change === 'gone'}{''}
  {:else if l.kind !== 'partition' && l.leaders === 0}<span class="muted">{t('brep.draw.noLeader')}</span>
  {:else}{@const text = sumSaid(l.rate, !!l.partial?.produced, 'produced', (n) => (address.unit ? `≈ ${bytes(n)}/s` : rate(n)))}{@render bar(text === undefined ? undefined : l.rate, most.rate, 'brt-rate', text ?? '', !!l.copy)}{/if}
{/snippet}
{#snippet stop(l: TableLine)}
  {#if l.stop.kind === 'none'}{''}
  {:else if l.stop.kind === 'offline' || l.stop.kind === 'closed'}
    <span class="bad">✗ {l.kind === 'partition' ? t(l.stop.kind === 'offline' ? 'brep.draw.offline' : 'brep.draw.closed') : t(l.stop.kind === 'offline' ? 'brep.table.offline' : 'brep.table.closed', { n: num(l.stop.n) })}</span>
  {:else}
    <span class:muted={l.stop.kind === 'unread'}>{#if l.stop.kind === 'stays'}<span class="ok">✓</span> {/if}{tn('brep.draw.left', l.stop.n, { n: num(l.stop.n) })}</span>
  {/if}
{/snippet}

<style>
  .part {
    display: inline-flex;
    gap: var(--s3);
    padding-left: var(--s4);
  }
  .role {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
  }
  .part b {
    min-width: 3.5ch;
  }
  .group {
    display: inline-flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s2);
  }
  .glass {
    display: inline-flex;
    cursor: zoom-in;
  }
  .fold {
    width: 1ch;
    color: var(--muted);
  }
  .peer {
    margin-right: var(--s2);
  }
  .measure {
    display: inline-flex;
    align-items: center;
    gap: var(--s2);
  }
  .figure {
    min-width: 8ch;
    text-align: right;
  }
  .muted {
    color: var(--muted);
  }
  .bad {
    color: var(--bad);
  }
  .ok {
    color: var(--ok);
  }
</style>
