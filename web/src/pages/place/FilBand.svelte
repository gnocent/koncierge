<script lang="ts">
  // The band of five tiles of a rack or of a machine (under its identity, over the panes): charge, entering and leaving, lag, size,
  // balance. Nothing is computed here but wording and drawings: the model (`placeBand`) gives the figures and the tones. Each tile has a
  // ↗ to the Activité pane, which details it. An unknown figure is « — », never 0. `band` null = still being read.
  import BandRow from '../../components/band/Band.svelte';
  import BandTile from '../../components/band/BandTile.svelte';
  import Spark from '../../components/Spark.svelte';
  import { daysLeftText } from '../../lib/brokerFil';
  import type { Cells } from '../../lib/fil';
  import { bytes, num, pct } from '../../lib/format';
  import type { Niveau } from '../../lib/frame.svelte';
  import { t } from '../../lib/i18n';
  import type { PlaceBand, Tone } from '../../lib/placeFilBand';
  import type { PlaceRef } from '../../lib/placeFil';
  import { bytesPerSecond } from '../../lib/volume';

  let {
    cap,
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
    /** The level served for the object of the sheet: no tile is graver than it. */
    cap?: Niveau;
  } = $props();

  type Key = 'load' | 'flow' | 'lag' | 'size' | 'balance';
  const KEYS: Key[] = ['load', 'flow', 'lag', 'size', 'balance'];
  const hasCurve = (c: Cells | null): c is Cells => !!c && c.filter((v) => v !== null).length > 1;
  // The figure and its sign stay on one line (a no-break space): a narrow tile breaks before the figure, never inside it.
  const share = (v: number | null) => (v === null ? '—' : pct(v * 100).replace(' %', '\u00a0%'));
  const rack = $derived(ref.scope === 'rack');
  const level = (tone: Tone): Niveau | undefined => tone || undefined;
  const name = (key: Key) => t(`phys.place.band.${key}`);
  const open = (key: Key) => t('phys.place.band.open', { name: name(key) });
  const go = $derived(hrefOf('activity'));
</script>

{#snippet curve(spark: Cells | null, key: Key)}
  {#if hasCurve(spark)}<Spark cells={spark} from={grid.from} step={grid.step} w={48} h={28} fade testid="place-band-{key}-spark" />{/if}
{/snippet}

{#snippet empty(key: Key)}
  <BandTile testid="place-band-{key}" state="none">
    {#snippet label()}{name(key)}{/snippet}
    {#snippet sub()}{/snippet}
  </BandTile>
{/snippet}

<BandRow n={5} {cap} label={t(rack ? 'phys.place.band.labelRack' : 'phys.place.band.labelMachine')} testid="place-indicators">
  {#if band}
    {@const ld = band.load}
    {@const fl = band.flow}
    {@const lg = band.lag}
    {@const sz = band.size}
    {@const bl = band.balance}
    <!-- Charge -->
    <BandTile
      testid="place-band-load"
      niveau={level(ld.tone)}
      value={ld.scope === 'rack' ? (ld.share === null ? '—' : t('phys.place.band.share', { n: share(ld.share) })) : ld.state === 'ok' ? t('phys.place.band.cpu', { n: share(ld.cpu) }) : t('phys.place.band.leadersReplicas', { leaders: ld.leaders, replicas: ld.replicas })}
      rowTestid="place-load"
      href={go}
      goLabel={open('load')}
      goTitle={open('load')}>
      {#snippet label()}{name('load')}{/snippet}
      {#snippet sub()}
        {#if ld.scope === 'rack'}
          {ld.brokersShare === null ? t('phys.place.band.ofCluster') : t('phys.place.band.ofClusterBrokers', { n: share(ld.brokersShare) })}{#if ld.cpu !== null} · {t('phys.place.band.cpuMean', { n: share(ld.cpu) })}{#if ld.cpuMax !== null} · {t('phys.place.band.cpuMax', { n: share(ld.cpuMax) })}{/if}{/if}
        {:else if ld.state === 'ok'}{t('phys.place.band.ram', { n: share(ld.ram) })}
        {:else}<span class="none">{t('phys.place.band.noAgent')}</span>{/if}
      {/snippet}
      {#snippet draw()}{@render curve(ld.spark, 'load')}{/snippet}
    </BandTile>

    <!-- Entrant et sortant -->
    <BandTile
      testid="place-band-flow"
      niveau={level(fl.tone)}
      value={fl.written === null ? '—' : t('phys.place.band.written', { n: bytesPerSecond(fl.written) })}
      valueTestid="place-produced"
      href={go}
      goLabel={open('flow')}
      goTitle={open('flow')}>
      {#snippet label()}{name('flow')}{/snippet}
      {#snippet sub()}
        <span class:none={fl.readState === 'unmeasured'} data-testid="place-read">{fl.readState === 'unmeasured' || fl.read === null ? t('phys.place.band.readUnmeasured') : t('phys.place.band.read', { n: bytesPerSecond(fl.read) })}</span>
        {#if fl.netIn !== null || fl.netOut !== null}<span>· {t('phys.place.band.network', { in: fl.netIn === null ? '—' : bytesPerSecond(fl.netIn), out: fl.netOut === null ? '—' : bytesPerSecond(fl.netOut) })}</span>{/if}
      {/snippet}
      {#snippet draw()}{@render curve(fl.spark, 'flow')}{/snippet}
    </BandTile>

    <!-- Retard -->
    <BandTile
      testid="place-band-lag"
      niveau={level(lg.tone)}
      value={String(lg.outOfIsr)}
      valueTestid="place-out-of-isr"
      href={go}
      goLabel={open('lag')}
      goTitle={open('lag')}>
      {#snippet label()}{name('lag')}{/snippet}
      {#snippet sub()}
        {t('phys.place.band.outOfIsr')}{#if lg.replicated !== null} · {t('phys.place.band.replicated', { n: bytesPerSecond(lg.replicated) })}{/if} ·
        <span class:none={lg.state === 'no_history'}>{lg.state === 'no_history' || lg.windowMax === null ? t('phys.place.band.noHistory') : t('phys.place.band.windowMax', { n: lg.windowMax })}</span>
      {/snippet}
      {#snippet draw()}{@render curve(lg.spark, 'lag')}{/snippet}
    </BandTile>

    <!-- Taille -->
    {@const noSize = sz.source === 'none' || (sz.ratioNow === null && sz.usedNow === null)}
    <BandTile
      testid="place-band-size"
      niveau={level(sz.tone)}
      state={noSize ? 'none' : undefined}
      value={noSize ? undefined : sz.source === 'fs' ? share(sz.ratioNow) : sz.usedNow === null ? '—' : bytes(sz.usedNow)}
      valueTestid="place-disk"
      href={go}
      goLabel={open('size')}
      goTitle={open('size')}>
      {#snippet label()}{name('size')}{/snippet}
      {#snippet sub()}
        {#if noSize}<span class="none">{t('group.band.noReading')}</span>
        {:else}
          {#if sz.source === 'fs'}
            {#if sz.mount}<span class="mount" title={sz.mount} data-testid="place-disk-mount">{sz.mount}</span> · {/if}{t('phys.place.band.fullest')}
          {:else}
            <span class:none={sz.ratioNow === null || sz.total === null}>{sz.ratioNow === null || sz.total === null ? t('phys.place.band.unknownCapacity') : t('phys.place.band.usedOf', { n: share(sz.ratioNow), total: bytes(sz.total) })}</span>
            {#if sz.fullest !== null}<span>· {t('phys.place.band.fullestBroker', { id: sz.fullest })}</span>{/if}
          {/if}
          {#if sz.daysLeft !== null}<span>· {t('phys.place.band.fullIn', { n: num(daysLeftText(sz.daysLeft)) })}</span>
          {:else}<span class="none">· {t('phys.place.band.noProjection')}</span>{/if}
        {/if}
      {/snippet}
      {#snippet draw()}{@render curve(sz.spark, 'size')}{/snippet}
    </BandTile>

    <!-- Équilibre -->
    {@const plain = bl.state === 'ok' && !!bl.worst}
    <BandTile
      testid="place-band-balance"
      niveau={level(bl.tone)}
      value={bl.worst && bl.state === 'ok' ? t('phys.place.band.worst', { id: bl.worst.id, n: share(bl.worst.share) }) : '—'}
      valueTestid={plain ? 'place-balance' : undefined}
      subTestid={plain ? undefined : 'place-balance'}
      href={go}
      goLabel={open('balance')}
      goTitle={open('balance')}>
      {#snippet label()}{name('balance')}{/snippet}
      {#snippet sub()}
        {#if bl.state === 'alone'}{t('phys.place.band.alone')}
        {:else if bl.state === 'no_mean' || !bl.worst}{t('phys.place.band.noMean')}
        {:else}{t(rack ? 'phys.place.band.ofRack' : 'phys.place.band.ofMachine', { n: share(bl.worst.expected) })}{#if bl.place} · {t('phys.place.band.standing', { n: share(bl.place.share), expected: share(bl.place.expected) })}{/if}{/if}
      {/snippet}
      {#snippet draw()}{@render curve(bl.spark, 'balance')}{/snippet}
    </BandTile>
  {:else}
    {#each KEYS as key (key)}{@render empty(key)}{/each}
  {/if}
</BandRow>

<style>
  .none {
    color: var(--muted);
  }
</style>
