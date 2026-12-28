<script lang="ts">
  // Nothing moves: said, with the way to start; or a throttle that no job needs any more, on the brokers and topics that still carry it.
  import Empty from '../../components/frame/Empty.svelte';
  import Icon from '../../components/Icon.svelte';
  import { closed } from '../../lib/actions';
  import type { BrokerLot } from '../../lib/api/home';
  import type { Outside } from '../../lib/api/outside';
  import { bytes, num, timeOfDay } from '../../lib/format';
  import { rackTint, TINTS } from '../../lib/groupDraw';
  import { t, tn } from '../../lib/i18n';
  import { middle } from '../../lib/moves';
  import { outsideStale } from './outsideModel';

  let {
    part,
    cluster,
    keep,
    base,
    outside,
    lot,
    onstart,
    onchoose,
    failedSince,
  }: {
    part: 'empty' | 'throttle' | 'side';
    cluster: string;
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
    base: string;
    outside?: Outside | null;
    lot?: BrokerLot | null;
    onstart?: () => void;
    onchoose?: () => void;
    /** When the screen last read, once it no longer does (ms). */
    failedSince?: number | null;
  } = $props();

  const lock = $derived(closed(cluster, undefined));
  const rateOf = (b?: { leader?: number; follower?: number }) => `${bytes(Math.max(b?.leader ?? 0, b?.follower ?? 0))}/s`;
  const held = $derived(new Map((outside?.brokers ?? []).map((b) => [b.id, b])));
  // With the brokers not read, only those that carry the throttle are drawn.
  const all = $derived(lot?.brokers?.map((b) => ({ id: b.id, rack: b.rack })) ?? (outside?.brokers ?? []).map((b) => ({ id: b.id, rack: '' })));
  const racks = $derived([...new Set(all.map((b) => b.rack))].sort());
  const stale = $derived(outside ? outsideStale(outside, Date.now(), failedSince ?? null) : undefined);
  const fastest = $derived(Math.max(0, ...(outside?.brokers ?? []).flatMap((b) => [b.leader ?? 0, b.follower ?? 0])));
</script>

{#snippet locked()}
  {#if lock === 'reader'}
    <p class="small" data-testid="move-new-reader"><Icon name="lock" size={14} /> {t('move.new.reader')}</p>
  {:else}
    <p class="small" data-testid="move-new-closed">{t('move.new.closed')}</p>
  {/if}
{/snippet}

{#if part === 'empty'}
  <section class="panel zone empty">
    <Empty testid="moves-empty" picto="reassign" phrase={t('move.empty')} action={lock ? undefined : { texte: t('move.start.rebalance'), testid: 'moves-rest-rebalance', onclick: onstart }} exemple={lock ? locked : undefined} />
  </section>
{:else if part === 'side'}
  <section class="side" data-testid="moves-throttle-side">
    <h2>{t('movesp.kept.title')}</h2>
    {#if stale !== undefined}<p class="muted small" data-testid="moves-throttle-dated">{t('movesp.since', { time: timeOfDay(stale) })}</p>{/if}
    <dl>
      {#if fastest}<dt>{t('movesp.kept.rate')}</dt><dd>{bytes(fastest)}/s</dd>{/if}
      <dt>{t('movesp.kept.brokers')}</dt>
      <dd>{(outside?.brokers ?? []).map((b) => b.id).join(', ') || '—'}</dd>
      <dt>{t('movesp.kept.topics')}</dt>
      <dd>{num(outside?.throttle_topics ?? 0)}</dd>
    </dl>
    <button class="act" onclick={onchoose} data-testid="moves-throttle-choose">{lock ? t('movesp.away.see') : t('movesp.kept.remove')}</button>
  </section>
{:else}
  <section class="panel zone kept" data-testid="moves-throttle-drawing">
    {#if all.length}
      <div class="racks">
        {#each racks as rack (rack)}
          {@const tint = TINTS[rackTint(rack, racks)]}
          <div class="rack" style:--tint={tint}>
            {#if rack}<b><Icon name="rack" size={16} /> {rack}</b>{/if}
            {#each all.filter((b) => b.rack === rack) as b (b.id)}
              <a class="broker" class:on={held.has(b.id)} href={keep(`${base}/b/${b.id}`)} data-testid="moves-throttle-broker" data-broker={b.id}>
                <Icon name="broker" size={20} />
                <span>broker {b.id}</span>
                <small>{held.has(b.id) ? t('movesp.kept.at', { rate: rateOf(held.get(b.id)) }) : t('movesp.kept.none')}</small>
              </a>
            {/each}
          </div>
        {/each}
      </div>
    {/if}
    {#if outside?.topics.length}
      <p class="muted small">{t('movesp.kept.follow')}</p>
      <ul>
        {#each outside.topics as x (x.topic)}
          <li><a href={keep(`${base}/t/${encodeURIComponent(x.topic)}`)} title={x.topic}>{middle(x.topic, 40)}</a><span class="muted">{tn('movesp.kept.replicas', x.replicas)}</span></li>
        {/each}
      </ul>
    {/if}
  </section>
{/if}

<style>
  .zone {
    padding: var(--s3);
    margin-bottom: var(--s2);
  }
  .empty {
    display: flex;
    flex: 1;
    flex-direction: column;
    min-height: 16rem;
  }
  .racks {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(14rem, 1fr));
    gap: var(--s2);
  }
  .rack {
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    padding: var(--s2);
    border-left: 4px solid var(--tint);
    border-radius: var(--r1);
    background: linear-gradient(color-mix(in srgb, var(--tint) 14%, var(--surface)), color-mix(in srgb, var(--tint) 4%, var(--surface)));
  }
  .broker {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s1) var(--s2);
    padding: var(--s2);
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
    background: var(--surface);
    color: var(--text);
    font-weight: 600;
  }
  .broker.on {
    border: 2px solid var(--warn);
  }
  .broker small {
    margin-left: auto;
    font-size: var(--t1);
    color: var(--muted);
    font-weight: 400;
  }
  .broker.on small {
    color: var(--warn-ink);
  }
  ul {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(20rem, 1fr));
    gap: var(--s1) var(--s2);
    margin: 0;
    padding: 0;
    list-style: none;
  }
  li {
    display: flex;
    justify-content: space-between;
    gap: var(--s2);
    padding: var(--s2);
    border: 2px solid var(--warn);
    border-radius: var(--r1);
    overflow-wrap: anywhere;
  }
  .side h2 {
    margin: 0 0 var(--s2);
    font-size: var(--t3);
  }
  dl {
    display: grid;
    grid-template-columns: auto minmax(0, 1fr);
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
  }
</style>
