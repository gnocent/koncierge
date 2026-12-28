<script lang="ts">
  // The partitions of one job, a page at a time: filtered by state, by error from the figures of the job, and by broker from the address.
  // In a page, the failed come first, then those on the way, the furthest first.
  import Broken from '../../components/frame/Broken.svelte';
  import DataTable, { type Column } from '../../components/frame/DataTable.svelte';
  import DrawPicto from '../../components/group/draw/DrawPicto.svelte';
  import { api, type MoveItem, type MoveItemState, type MoveJob, type MoveProgress } from '../../lib/api';
  import { bytes, num } from '../../lib/format';
  import { rackTint, TINTS } from '../../lib/groupDraw';
  import { t } from '../../lib/i18n';
  import { itemPercent } from '../../lib/moves';
  import { itemTold } from '../../lib/refusals';
  import { router } from '../../lib/router.svelte';
  import { lineCount } from './lines';
  import { brokerRows, type BrokerRow } from './model';

  let {
    cluster,
    job,
    items: all,
    progress,
    failures,
    broker,
    filter,
    reason,
    offset,
    page,
    topicHref,
    perBroker,
    brokerHref,
  }: {
    cluster: string;
    job: MoveJob;
    /** The page read with the job, every broker together. */
    items: MoveItem[];
    progress?: MoveProgress;
    /** The failed partitions by error, every broker together. */
    failures?: { error: string; n: number }[];
    /** The broker the address keeps the rows to (`lu=broker:`). */
    broker?: number;
    filter?: MoveItemState;
    reason?: string;
    offset: number;
    page: number;
    topicHref: (name: string) => string;
    /** The moves at once that a broker takes. */
    perBroker: number;
    brokerHref: (id: number) => string;
  } = $props();

  const STATES: MoveItemState[] = ['done', 'moving', 'failed', 'cancelled', 'pending'];
  const ORDER: MoveItemState[] = ['failed', 'moving', 'pending', 'done', 'cancelled'];

  // The rows of one broker are their own page, read again each time the job is.
  let own = $state.raw<{ broker: number; job: MoveJob; items: MoveItem[]; failures?: { error: string; n: number }[] } | null>(null);
  $effect(() => {
    const [c, id, b, state, error, from, limit] = [cluster, job.id, broker, filter, reason, offset, page];
    void all;
    if (b === undefined) return;
    const stop = new AbortController();
    api.moveJob(c, id, { state, error, limit, offset: from, broker: b }, stop.signal).then(
      (d) => (own = { broker: b, job: d.job, items: d.items, failures: d.failures }),
      () => {},
    );
    return () => stop.abort();
  });
  const mine = $derived(broker === undefined ? null : own?.broker === broker && own.job.id === job.id ? own : null);
  const counts = $derived(broker === undefined ? job.counts : (mine?.job.counts ?? {}));
  const total = $derived(STATES.reduce((n, s) => n + (counts[s] ?? 0), 0));
  const count = $derived(lineCount(counts, filter, reason, broker === undefined ? failures : mine?.failures));

  // A balance of the leaders copies nothing: it has no count by broker.
  const loads = $derived(progress && job.kind !== 'placement.leaders' ? brokerRows(progress) : []);
  const byBroker = $derived(router.query.get('par') === 'broker' && loads.length > 0);
  const size = (v: number | null | undefined) => (v === null || v === undefined ? '—' : bytes(v));
  const places = (used: number | undefined) => t('movesp.broker.slotsOf', { n: num(used ?? 0), max: num(perBroker) });
  const brokerColumns = $derived<Column<BrokerRow>[]>([
    { id: 'broker', label: t('movesp.byb.broker'), text: (r) => r.broker },
    { id: 'rack', label: t('movesp.broker.rack'), text: (r) => r.rack },
    { id: 'done', label: t('movesp.byb.done'), num: true, text: (r) => (r.partitions === null ? '' : t('move.of', { done: num(r.done ?? 0), total: num(r.partitions) })) },
    { id: 'copied', label: t('movesp.table.copied'), num: true, text: (r) => (r.partitions === null ? '' : r.copied === null ? '—' : `${r.atLeast ? '≥ ' : ''}${t('move.of', { done: bytes(r.copied), total: bytes(r.total!) })}`) },
    ...(progress?.brokers
      ? [
          { id: 'receive', label: t('movesp.broker.left'), num: true, text: (r: BrokerRow) => size(r.receive) },
          { id: 'send', label: t('movesp.byb.send'), num: true, text: (r: BrokerRow) => `${r.sendAtLeast && r.send != null ? '≥ ' : ''}${size(r.send)}` },
          { id: 'receiving', label: t('movesp.byb.receiving'), num: true, text: (r: BrokerRow) => places(r.receiving) },
          { id: 'giving', label: t('movesp.byb.giving'), num: true, text: (r: BrokerRow) => places(r.giving) },
        ]
      : []),
  ]);
  const share = (it: MoveItem): number | undefined => (it.state === 'done' ? 100 : it.state === 'pending' ? 0 : it.state === 'moving' ? itemPercent(it) : undefined);
  const items = $derived(
    [...(broker === undefined ? all : (mine?.items ?? []))].sort((a, b) => ORDER.indexOf(a.state) - ORDER.indexOf(b.state) || (share(b) ?? 0) - (share(a) ?? 0)),
  );

  const leaves = (it: MoveItem) => it.before.filter((id) => !it.after.includes(id));
  const arrives = (it: MoveItem) => it.after.filter((id) => !it.before.includes(id));
  const brokers = (ids: number[]) => (ids.length ? `broker ${ids.join(', ')}` : '');
  const order = (it: MoveItem) => t('movesp.table.order', { before: it.before.join(' '), after: it.after.join(' ') });
  const racks = $derived([...new Set([...(progress?.receivers ?? []), ...(progress?.givers ?? [])].map((b) => b.rack))].sort());
  const tint = (it: MoveItem) => {
    const rack = progress?.receivers?.find((r) => r.broker === arrives(it)[0])?.rack;
    return rack === undefined ? TINTS.plain : rackTint(rack, racks);
  };

  const columns = $derived<Column<MoveItem>[]>([
    { id: 'partition', label: t('movesp.table.partition'), text: (it) => `${it.topic} p${it.partition}` },
    // A change of order alone takes no broker away and brings none: the new order is said instead.
    { id: 'leaves', label: t('movesp.table.leaves'), text: (it) => brokers(leaves(it)), hint: order },
    { id: 'arrives', label: t('movesp.table.arrives'), text: (it) => (leaves(it).length || arrives(it).length ? brokers(arrives(it)) : t('movesp.table.newOrder', { after: it.after.join(' ') })), hint: order },
    { id: 'size', label: t('movesp.table.size'), num: true, text: (it) => (it.bytes ? bytes(it.bytes) : '') },
    { id: 'copied', label: t('movesp.table.copied'), text: (it) => share(it) ?? '', cell: copied },
    { id: 'state', label: t('movesp.table.state'), text: (it) => t(`move.item.${it.state}` as const), cell: state },
  ]);
</script>

{#snippet name(it: MoveItem)}
  <a class="who" href={topicHref(it.topic)}><svg width="16" height="16" aria-hidden="true"><DrawPicto name="messages" x={0} y={0} size={16} /></svg> <b><Broken text={it.topic} /></b> p{it.partition}</a>
{/snippet}

{#snippet brokerName(r: BrokerRow)}
  <a class="who" href={brokerHref(r.broker)}><svg width="16" height="16" aria-hidden="true"><DrawPicto name="broker" x={0} y={0} size={16} /></svg> <b>broker {r.broker}</b></a>
{/snippet}

{#snippet copied(it: MoveItem)}
  {@const part = share(it)}
  {#if part === undefined && it.state === 'moving' && job.kind !== 'placement.leaders'}
    <span class="copied" data-testid="move-item-size">—</span>
  {:else if part !== undefined && job.kind !== 'placement.leaders'}
    <span class="copied" data-testid="move-item-size" title={it.copied === undefined ? undefined : bytes(it.copied)}>
      <span class="track" aria-hidden="true"><i style:width="{part}%" style:--tint={tint(it)}></i></span>{part} %
    </span>
  {/if}
{/snippet}

{#snippet state(it: MoveItem)}
  <span class={it.state}>{t(`move.item.${it.state}` as const)}</span>
  {#if it.error}
    {@const told = itemTold(it.error)}
    <span class="error" data-testid="move-item-error">{told.phrase}{#if told.orig}<details data-testid="move-orig"><summary>{t('refusal.original')}</summary><pre>{told.orig}</pre></details>{/if}</span>
  {/if}
{/snippet}

<div data-testid="move-items">
  <div class="filters" role="group" aria-label={t('move.detail')}>
    <button aria-pressed={!byBroker && !filter} onclick={() => router.set({ par: null, state: null, error: null, offset: null })} data-testid="move-filter-all">{t('move.filter.all', { n: num(total) })}</button>
    {#each STATES as s (s)}
      <button aria-pressed={!byBroker && filter === s} disabled={!counts[s]} onclick={() => router.set({ par: null, state: s, error: null, offset: null })} data-testid="move-filter-{s}">{t(`move.item.${s}` as const)} {num(counts[s] ?? 0)}</button>
    {/each}
    {#if broker !== undefined}
      <button aria-pressed="true" onclick={() => router.set({ lu: null, broker: null, offset: null })} title={t('movesp.table.allBrokers')} data-testid="move-filter-broker">{t('movesp.table.onBroker', { id: broker })} ✕</button>
    {/if}
    {#if loads.length}
      <button aria-pressed={byBroker} onclick={() => router.set({ par: byBroker ? null : 'broker' })} data-testid="move-by-broker">{t('movesp.byb.title')}</button>
    {/if}
  </div>
  {#if byBroker}
    <DataTable testid="move-brokers" columns={brokerColumns} rows={loads} name={brokerName} cle={(r) => String(r.broker)} sort="" down={false} onsort={() => {}}
      rowAttrs={(r) => ({ 'data-testid': 'move-broker-row', 'data-broker': String(r.broker) })} />
  {:else if items.length}
    <!-- The order is the one of the page: no column sorts across pages. -->
    <DataTable testid="move-table" {columns} rows={items} {name} cle={(it) => `${it.topic}/${it.partition}`} sort="" down={false} onsort={() => {}}
      rowAttrs={(it) => ({ 'data-testid': 'move-item', 'data-state': it.state })} />
    {#if count > page}
      <div class="pages">
        <button disabled={offset === 0} onclick={() => router.set({ offset: Math.max(0, offset - page) || null })} data-testid="move-prev">{t('move.prev')}</button>
        <span class="muted" data-testid="move-range">{t('move.range', { from: num(offset + 1), to: num(offset + items.length), total: num(count) })}</span>
        <button disabled={offset + items.length >= count} onclick={() => router.set({ offset: offset + page })} data-testid="move-next">{t('move.next')}</button>
      </div>
    {/if}
  {:else if broker === undefined || mine}
    <p class="muted none">{t('move.noItem')}</p>
  {:else}
    <p class="muted loading">{t('common.loading')}</p>
  {/if}
  {#if progress?.send_unknown_bytes}
    <p class="muted foot">{t('movesp.table.sendUnknown', { size: bytes(progress.send_unknown_bytes) })}</p>
  {/if}
</div>

<style>
  /* Pressed buttons on a rail: not a tab bar, the frame has the only one. */
  .filters {
    display: inline-flex;
    flex-wrap: wrap;
    gap: var(--s1);
    margin: 0 0 var(--s2);
    padding: var(--s1);
    border: 1px solid var(--menu-border);
    border-radius: var(--r2);
    background: var(--menu);
  }
  .filters > button {
    padding: 0 var(--s2);
    font-size: var(--t1);
    border-color: transparent;
    background: none;
    box-shadow: none;
    color: var(--menu-ink);
  }
  .filters > button:hover {
    color: var(--text);
    background: var(--glass-hi);
  }
  .filters > button[aria-pressed='true'] {
    background: linear-gradient(135deg, var(--glass-hi), var(--tint));
    border-color: var(--border);
    color: var(--accent);
    box-shadow: var(--shadow);
  }
  .who {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    color: var(--text);
  }
  .copied {
    display: inline-flex;
    align-items: center;
    gap: var(--s2);
    font-variant-numeric: tabular-nums;
  }
  .track {
    display: inline-block;
    width: 7rem;
    height: 0.6rem;
    border-radius: var(--r1);
    background: var(--layer);
    overflow: hidden;
  }
  .track i {
    display: block;
    height: 100%;
    background: linear-gradient(90deg, color-mix(in srgb, var(--tint) 30%, transparent), var(--tint));
  }
  .failed {
    color: var(--bad-ink);
    font-weight: 600;
  }
  .done {
    color: var(--ok-ink);
  }
  .pending,
  .cancelled {
    color: var(--muted);
  }
  .error {
    display: block;
    white-space: normal;
    color: var(--bad-ink);
  }
  .error pre {
    margin: var(--s1) 0 0;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }
  .pages {
    display: flex;
    align-items: center;
    gap: var(--s2);
    margin-top: var(--s2);
    font-size: var(--t1);
  }
  .pages button {
    padding-block: 0;
    font-size: var(--t1);
  }
  .none,
  .foot {
    margin: var(--s2) 0 0;
  }
  @media (max-width: 700px) {
    .track {
      width: 3rem;
    }
  }
</style>
