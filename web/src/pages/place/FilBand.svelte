<script lang="ts">
  // The band of five tiles of a rack or of a machine (under its identity, over the panes): charge, entering and leaving, lag, size,
  // balance. Nothing is computed here but wording and drawings: the model (`placeBand`) gives the figures and the tones. Each tile has a
  // ↗ to the Activité pane, which details it. An unknown figure is « — », never 0. `band` null = still being read.
  import Spark from '../../components/Spark.svelte';
  import { daysLeftText } from '../../lib/brokerFil';
  import type { Cells } from '../../lib/fil';
  import { bytes, num, pct } from '../../lib/format';
  import { t } from '../../lib/i18n';
  import type { PlaceBand, Tone } from '../../lib/placeFilBand';
  import type { PlaceRef } from '../../lib/placeFil';
  import { bytesPerSecond } from '../../lib/volume';

  let {
    ref,
    band,
    grid = { from: 0, step: 1 },
    hrefOf,
  }: {
    ref: PlaceRef;
    /** null = the reading is not done: the five tiles are drawn empty. */
    band: PlaceBand | null;
    /** Time of the cells of the curves (`from` and `step` in seconds); without it the curves carry no time in their bubble. */
    grid?: { from: number; step: number };
    /** Where a tile leads: the pane that details it (`activity`). */
    hrefOf: (pane: string) => string;
  } = $props();

  type Key = 'load' | 'flow' | 'lag' | 'size' | 'balance';
  const hasCurve = (c: Cells | null): c is Cells => !!c && c.filter((v) => v !== null).length > 1;
  // The figure and its sign stay on one line (a no-break space): a narrow tile breaks before the figure, never inside it.
  const share = (v: number | null) => (v === null ? '—' : pct(v * 100).replace(' %', '\u00a0%'));
  const rack = $derived(ref.scope === 'rack');
</script>

{#snippet shape(n: 'ok' | 'warn' | 'bad')}
  <svg width="12" height="12" viewBox="0 0 12 12" aria-hidden="true">
    {#if n === 'ok'}
      <circle cx="6" cy="6" r="5" fill="currentColor" />
    {:else if n === 'warn'}
      <path d="M6 1 L11 11 H1 Z" fill="currentColor" />
    {:else}
      <rect x="1" y="1" width="10" height="10" fill="currentColor" />
    {/if}
  </svg>
{/snippet}

<!-- One tile: a caption with its mark, the lines of the tile, a curve (a gradient under a underlined crest, never a flat fill), the ↗. -->
{#snippet tile(key: Key, tone: Tone, spark: Cells | null, b: PlaceBand | null)}
  <div class="tile ind {tone}" data-testid="place-band-{key}">
    <div class="cap">
      <span class="name">{t(`phys.place.band.${key}`)}</span>
      {#if tone}{@const word = t(`frame.state.${tone}`)}<span class="mark {tone}" role="img" aria-label={word} title={word}>{@render shape(tone)}</span>{/if}
    </div>
    <div class="row">
      <!-- The body is chosen here by the key: a snippet is not a plain function, a closure calling one would be rendered without its argument. -->
      <div class="main">
        {#if !b}{@render empty()}
        {:else if key === 'load'}{@render loadBody(b.load)}
        {:else if key === 'flow'}{@render flowBody(b.flow)}
        {:else if key === 'lag'}{@render lagBody(b.lag)}
        {:else if key === 'size'}{@render sizeBody(b.size)}
        {:else}{@render balanceBody(b.balance)}{/if}
      </div>
      {#if hasCurve(spark)}<span class="draw"><Spark cells={spark} from={grid.from} step={grid.step} w={48} h={28} fade testid="place-band-{key}-spark" /></span>{/if}
    </div>
    <a class="out" href={hrefOf('activity')} aria-label={t('phys.place.band.open', { name: t(`phys.place.band.${key}`) })} title={t('phys.place.band.open', { name: t(`phys.place.band.${key}`) })}>↗</a>
  </div>
{/snippet}

{#snippet empty()}
  <b class="fig none">—</b>
{/snippet}

{#snippet loadBody(ld: PlaceBand['load'])}
  {#if ld.scope === 'rack'}
    <b class="fig word" data-testid="place-load">{ld.share === null ? '—' : t('phys.place.band.share', { n: share(ld.share) })}</b>
    <span class="sub">{ld.brokersShare === null ? t('phys.place.band.ofCluster') : t('phys.place.band.ofClusterBrokers', { n: share(ld.brokersShare) })}</span>
    {#if ld.cpu !== null}<span class="sub">{t('phys.place.band.cpuMean', { n: share(ld.cpu) })}{#if ld.cpuMax !== null} · {t('phys.place.band.cpuMax', { n: share(ld.cpuMax) })}{/if}</span>{/if}
  {:else if ld.state === 'ok'}
    <b class="fig lines" data-testid="place-load"><span class="line">{t('phys.place.band.cpu', { n: share(ld.cpu) })}</span><span class="line">{t('phys.place.band.ram', { n: share(ld.ram) })}</span></b>
  {:else}
    <b class="fig word" data-testid="place-load">{t('phys.place.band.leadersReplicas', { leaders: ld.leaders, replicas: ld.replicas })}</b>
    <span class="sub none">{t('phys.place.band.noAgent')}</span>
  {/if}
{/snippet}

{#snippet flowBody(fl: PlaceBand['flow'])}
  <b class="fig lines">
    <span class="line" data-testid="place-produced">{fl.written === null ? '—' : t('phys.place.band.written', { n: bytesPerSecond(fl.written) })}</span>
    <span class="line" class:none={fl.readState === 'unmeasured'} data-testid="place-read">{fl.readState === 'unmeasured' || fl.read === null ? t('phys.place.band.readUnmeasured') : t('phys.place.band.read', { n: bytesPerSecond(fl.read) })}</span>
  </b>
  {#if fl.netIn !== null || fl.netOut !== null}<span class="sub">{t('phys.place.band.network', { in: fl.netIn === null ? '—' : bytesPerSecond(fl.netIn), out: fl.netOut === null ? '—' : bytesPerSecond(fl.netOut) })}</span>{/if}
{/snippet}

{#snippet lagBody(lg: PlaceBand['lag'])}
  <b class="fig" data-testid="place-out-of-isr">{lg.outOfIsr}</b>
  <span class="sub">{t('phys.place.band.outOfIsr')}</span>
  {#if lg.replicated !== null}<span class="sub">{t('phys.place.band.replicated', { n: bytesPerSecond(lg.replicated) })}</span>{/if}
  <span class="sub" class:none={lg.state === 'no_history'}>{lg.state === 'no_history' || lg.windowMax === null ? t('phys.place.band.noHistory') : t('phys.place.band.windowMax', { n: lg.windowMax })}</span>
{/snippet}

{#snippet sizeBody(sz: PlaceBand['size'])}
  {#if sz.source === 'none' || sz.ratioNow === null && sz.usedNow === null}
    <b class="fig none" data-testid="place-disk">—</b>
  {:else if sz.source === 'fs'}
    <!-- The share is the figure; the mount point, which may be long, has its own line under it. -->
    <b class="fig" data-testid="place-disk">{share(sz.ratioNow)}</b>
    {#if sz.mount}<span class="sub mount" title={sz.mount} data-testid="place-disk-mount">{sz.mount}</span>{/if}
    <span class="sub">{t('phys.place.band.fullest')}</span>
  {:else}
    <b class="fig" data-testid="place-disk">{sz.usedNow === null ? '—' : bytes(sz.usedNow)}</b>
    <span class="sub" class:none={sz.ratioNow === null || sz.total === null}>{sz.ratioNow === null || sz.total === null ? t('phys.place.band.unknownCapacity') : t('phys.place.band.usedOf', { n: share(sz.ratioNow), total: bytes(sz.total) })}</span>
    {#if sz.fullest !== null}<span class="sub">{t('phys.place.band.fullestBroker', { id: sz.fullest })}</span>{/if}
  {/if}
  {#if sz.daysLeft !== null}<span class="sub">{t('phys.place.band.fullIn', { n: num(daysLeftText(sz.daysLeft)) })}</span>
  {:else if sz.source !== 'none'}<span class="sub none">{t('phys.place.band.noProjection')}</span>{/if}
{/snippet}

{#snippet balanceBody(bl: PlaceBand['balance'])}
  {#if bl.state === 'alone'}
    <b class="fig word none" data-testid="place-balance">{t('phys.place.band.alone')}</b>
  {:else if bl.state === 'no_mean' || !bl.worst}
    <b class="fig word none" data-testid="place-balance">{t('phys.place.band.noMean')}</b>
  {:else}
    <b class="fig word" data-testid="place-balance">{t('phys.place.band.worst', { id: bl.worst.id, n: share(bl.worst.share) })}</b>
    <span class="sub">{t(rack ? 'phys.place.band.ofRack' : 'phys.place.band.ofMachine', { n: share(bl.worst.expected) })}</span>
  {/if}
  {#if bl.place}<span class="sub">{t('phys.place.band.standing', { n: share(bl.place.share), expected: share(bl.place.expected) })}</span>{/if}
{/snippet}

<div class="tiles" data-testid="place-indicators" aria-label={t(rack ? 'phys.place.band.labelRack' : 'phys.place.band.labelMachine')}>
  {#if band}
    {@render tile('load', band.load.tone, band.load.spark, band)}
    {@render tile('flow', band.flow.tone, band.flow.spark, band)}
    {@render tile('lag', band.lag.tone, band.lag.spark, band)}
    {@render tile('size', band.size.tone, band.size.spark, band)}
    {@render tile('balance', band.balance.tone, band.balance.spark, band)}
  {:else}
    {#each ['load', 'flow', 'lag', 'size', 'balance'] as const as key (key)}{@render tile(key, '', null, null)}{/each}
  {/if}
</div>

<style>
  .tiles {
    display: grid;
    grid-template-columns: repeat(5, minmax(0, 1fr));
    gap: var(--s2);
    margin-bottom: var(--s3);
  }
  @media (max-width: 900px) {
    .tiles {
      grid-template-columns: repeat(auto-fit, minmax(13rem, 1fr));
    }
  }
  .tile {
    --tone: var(--border);
    position: relative;
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    min-width: 0;
    padding: var(--s2) var(--s3);
    border: 1px solid var(--tile-border);
    border-left: 3px solid var(--tone);
    border-radius: var(--r2);
    background: linear-gradient(135deg, color-mix(in srgb, var(--tone) 9%, var(--panel)), var(--panel) 70%);
  }
  .tile.ok {
    --tone: var(--ok);
  }
  .tile.warn {
    --tone: var(--warn);
  }
  .tile.bad {
    --tone: var(--bad);
  }
  .cap {
    display: flex;
    align-items: center;
    gap: var(--s1);
    font-size: var(--t1);
    color: var(--muted);
  }
  .name {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .mark {
    display: inline-flex;
    order: -1;
  }
  .mark.ok {
    color: var(--ok);
  }
  .mark.warn {
    color: var(--warn);
  }
  .mark.bad {
    color: var(--bad);
  }
  .row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--s2);
    min-width: 0;
  }
  .main {
    display: flex;
    flex-direction: column;
    min-width: 0;
    flex: 1;
  }
  .fig {
    font-size: var(--t4);
    font-weight: 600;
    line-height: 1.25;
    font-variant-numeric: tabular-nums;
    overflow-wrap: anywhere;
  }
  .fig.word {
    font-size: var(--t3);
  }
  .fig.lines {
    display: flex;
    flex-direction: column;
    font-size: var(--t2);
  }
  .fig.none,
  .none {
    color: var(--muted);
    font-weight: 400;
  }
  .sub {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s1);
    font-size: var(--t1);
    color: var(--muted);
    overflow-wrap: anywhere;
  }
  .draw {
    flex: none;
  }
  /* The ↗ sits at the bottom right, over the corner: it leaves the figures their width. */
  .out {
    align-self: flex-end;
    font-size: var(--t1);
    color: var(--muted);
    line-height: 1;
    text-decoration: none;
  }
  .out:hover {
    color: var(--text);
  }
</style>
