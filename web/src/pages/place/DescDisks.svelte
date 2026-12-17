<script lang="ts">
  // « Ses disques » (Description of a machine): a reservoir per file system (agent), or one per broker when there is no agent. The bar is the
  // occupied share, the orange tick the threshold; the fullest one stands out, its projection written below. Reads nothing: the page gives
  // the model. `threshold` is a share, 0 to 1.
  import { daysLeftText } from '../../lib/brokerFil';
  import { bytes, pct } from '../../lib/format';
  import { t } from '../../lib/i18n';
  import { middle } from '../../lib/moves';
  import type { DiskRows } from '../../lib/placeDesc';
  import { tip } from '../../lib/tip';

  let { model, threshold, healthHref, agents = false, loading = false }: {
    model: DiskRows; threshold: number; healthHref: string;
    /** The machine has an agent: when its file systems are not read, the brokers stand in, and nothing says « no agent ». */
    agents?: boolean;
    /** The agent is being read: no row yet, rather than the brokers in its place for a moment. */
    loading?: boolean;
  } = $props();

  const NAME_MAX = 26;
  const agent = $derived(model.source === 'agent');
  const label = (r: DiskRows['rows'][number]) => (r.mount !== null ? r.mount : t('phys.place.disks.broker', { id: r.brokerId ?? '' }));
  const share = (r: DiskRows['rows'][number]) =>
    r.used === null ? '—' : r.capacity ? t('phys.place.disks.of', { pct: pct(r.used * 100), cap: bytes(r.capacity) }) : pct(r.used * 100);
  const level = (r: DiskRows['rows'][number]) => (r.over ? 'bad' : r.used !== null && r.used >= threshold - 0.1 ? 'warn' : '');
  const projected = $derived(model.rows.find((r) => r.fullest && r.daysLeft !== null));
</script>

<section class="disks panel zone" data-testid="place-disks">
  <header>
    <h3>{t('phys.place.disks.title')} <span data-testid={agent || agents ? undefined : 'place-disks-no-agent'}>{t(agent ? 'phys.place.disks.sub.agent' : agents ? 'phys.place.disks.sub.fallback' : 'phys.place.disks.sub.brokers')}</span></h3>
    {#if agent}<a href={healthHref}>{t('phys.place.disks.health')} ↗</a>{/if}
  </header>
  {#if loading}<p class="foot muted" data-testid="place-disks-loading">{t('phys.place.fil.flux.loading')}</p>{/if}
  {#each loading ? [] : model.rows as r, i (i)}
    <div class="row" class:fullest={agent && r.fullest} data-testid="place-disk-row">
      <div class="top">
        <span class="name" title={label(r)} use:tip={label(r)}>{middle(label(r), NAME_MAX)}</span>
        <span class="share">{share(r)}{#if agent && r.fullest}<b data-testid="place-disks-fullest"> · {t('phys.place.disks.fullest')}</b>{/if}</span>
      </div>
      <span class="gauge" aria-hidden="true">
        {#if r.used !== null}<i class={level(r)} style:--w={Math.min(1, Math.max(0, r.used))}></i>{/if}
        <u style:left="{Math.min(1, Math.max(0, threshold)) * 100}%"></u>
      </span>
    </div>
  {/each}
  {#if projected}
    <p class="foot muted">{t('phys.place.disks.threshold', { pct: pct(threshold * 100) })} · {t('phys.place.disks.fullIn', { mount: projected.mount ?? '', n: daysLeftText(projected.daysLeft ?? 0) })}</p>
  {/if}
</section>

<style>
  header {
    display: flex;
    align-items: baseline;
    justify-content: space-between;
    gap: var(--s2);
    margin: 0 0 var(--s2);
  }
  h3 {
    margin: 0;
    font-size: var(--t3);
  }
  h3 span {
    font-size: var(--t1);
    font-weight: 400;
    color: var(--muted);
  }
  header a {
    font-size: var(--t1);
    white-space: nowrap;
  }
  .row {
    /* `row` is also a class of the page (a flex line): here a row is the name over its gauge. */
    display: block;
    padding: var(--s1) 0;
    font-size: var(--t1);
  }
  .row.fullest {
    padding: var(--s1) var(--s2);
    border: 1px solid var(--tile-border);
    border-radius: var(--r1);
    background: var(--well);
  }
  .top {
    display: flex;
    justify-content: space-between;
    gap: var(--s2);
    min-width: 0;
  }
  .name {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .share {
    flex: none;
    font-variant-numeric: tabular-nums;
    white-space: nowrap;
    color: var(--muted);
  }
  .fullest .share {
    color: inherit;
    font-weight: 600;
  }
  .gauge {
    position: relative;
    display: block;
    height: 10px;
    margin-top: var(--s1);
    overflow: hidden;
    border-radius: 999px;
    background: var(--border);
  }
  .gauge i {
    position: absolute;
    inset: 0;
    transform-origin: 0 50%;
    transform: scaleX(var(--w));
    border-bottom: 2px solid var(--disk);
    background: linear-gradient(90deg, color-mix(in srgb, var(--disk) 25%, transparent), var(--disk));
  }
  .gauge i.warn {
    border-bottom-color: var(--warn);
    background: linear-gradient(90deg, color-mix(in srgb, var(--warn) 25%, transparent), var(--warn));
  }
  .gauge i.bad {
    border-bottom-color: var(--bad);
    background: linear-gradient(90deg, color-mix(in srgb, var(--bad) 25%, transparent), var(--bad));
  }
  .gauge u {
    position: absolute;
    top: 0;
    bottom: 0;
    width: 2px;
    background: var(--warn);
  }
  .foot {
    margin: var(--s2) 0 0;
    font-size: var(--t1);
  }
</style>
