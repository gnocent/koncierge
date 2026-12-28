<script lang="ts">
  // A balance of the leaders copies nothing: who leads before and after, partition by partition, and the leaders of each broker beside.
  import Broken from '../../components/frame/Broken.svelte';
  import DataTable, { type Column } from '../../components/frame/DataTable.svelte';
  import type { MoveItem, MoveProgress } from '../../lib/api/actions';
  import { num } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';
  import { itemTold } from '../../lib/refusals';

  let {
    items = [],
    total = 0,
    allHref,
    topicHref,
    leaders,
    side = false,
  }: { items?: MoveItem[]; total?: number; allHref?: string; topicHref?: (name: string) => string; leaders?: MoveProgress['leaders']; side?: boolean } = $props();

  const SHOWN = 8;
  // The brokers that change the most first.
  const far = $derived([...(leaders ?? [])].filter((b) => b.before !== b.after).sort((a, b) => Math.abs(b.after - b.before) - Math.abs(a.after - a.before)));
  const columns: Column<MoveItem>[] = [
    { id: 'partition', label: t('movesp.lead.partition'), text: (i) => `${i.topic} p${i.partition}` },
    { id: 'from', label: t('movesp.lead.from'), text: (i) => `broker ${i.before[0]}` },
    { id: 'to', label: t('movesp.lead.to'), text: (i) => `broker ${i.after[0]}` },
    { id: 'replicas', label: t('movesp.lead.replicas'), text: (i) => i.before.join(', ') },
    { id: 'order', label: t('movesp.lead.order'), text: (i) => i.after.join(', ') },
    { id: 'state', label: t('movesp.lead.state'), text: (i) => i.state, cell: state },
  ];
</script>

{#snippet partition(i: MoveItem)}
  <a href={topicHref?.(i.topic)}><b><Broken text={i.topic} /></b></a> p{i.partition}
{/snippet}

{#snippet state(i: MoveItem)}
  {#if i.state === 'done'}<span class="done">✓ {t('movesp.lead.done')}</span>
  {:else if i.state === 'failed'}<span class="failed">✗ {i.error ? itemTold(i.error).phrase : t('move.item.failed')}</span>
  {:else}<span class="muted">{t(`move.item.${i.state}` as const)}</span>{/if}
{/snippet}

{#if side}
  {#if far.length}
    <section class="side" data-testid="moves-leader-counts">
      <h2>{t('movesp.lead.perBroker')}</h2>
      <dl>
        {#each far.slice(0, SHOWN) as b (b.broker)}
          <dt>broker {b.broker}</dt>
          <dd>{num(b.before)} → {num(b.after)}</dd>
        {/each}
      </dl>
      {#if far.length > SHOWN}<p class="muted small">{tn('movesp.lead.more', far.length - SHOWN)}</p>{/if}
    </section>
  {/if}
{:else}
  <div data-testid="move-items">
    <DataTable testid="move-table" rows={items} name={partition} cle={(i) => `${i.topic}/${i.partition}`} sort="" down={false} onsort={() => {}} {columns} rowAttrs={(i) => ({ 'data-testid': 'move-item', 'data-state': i.state })} />
    {#if total > items.length}<p class="muted small"><a href={allHref} data-testid="moves-leaders-all">{t('movesp.lead.all', { n: num(items.length), total: num(total) })}</a></p>{/if}
  </div>
{/if}

<style>
  .done {
    color: var(--ok-ink);
  }
  .failed {
    color: var(--bad-ink);
  }
  .side h2 {
    margin: 0 0 var(--s2);
    font-size: var(--t3);
  }
  dl {
    display: grid;
    grid-template-columns: auto 1fr;
    gap: var(--s1) var(--s2);
    margin: 0 0 var(--s2);
    font-size: var(--t2);
  }
  dt {
    color: var(--muted);
  }
  dd {
    margin: 0;
    text-align: right;
    font-weight: 600;
    font-variant-numeric: tabular-nums;
  }
</style>
