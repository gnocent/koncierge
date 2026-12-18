<script lang="ts">
  // The band of five tiles under the identity of a broker (Activité): charge, entering and leaving, lag, size, balance. Nothing
  // is computed here but wording and drawings: the model (`brokerBand`) gives the figures and the tones. The elements kept as they were
  // in the old band (rates in messages, deviations, bubbles) come as snippets of the sheet, which owns their data; without one, the tile
  // shows its own figures only. An unknown figure is « — », never 0.
  import type { Snippet } from 'svelte';
  import BandRow from '../../components/band/Band.svelte';
  import BandTile from '../../components/band/BandTile.svelte';
  import Spark from '../../components/Spark.svelte';
  import { daysLeftText } from '../../lib/brokerFil';
  import type { BrokerBand, Tone } from '../../lib/brokerFilBand';
  import type { Cells } from '../../lib/fil';
  import { bytes, num, pct } from '../../lib/format';
  import { t } from '../../lib/i18n';
  import { middle } from '../../lib/moves';
  import { bytesPerSecond } from '../../lib/volume';
  import { tip } from '../../lib/tip';
  import type { Niveau } from '../../lib/frame.svelte';

  let {
    cap,
    band,
    grid = { from: 0, step: 1 },
    produced,
    read,
    tips = {},
    hrefs = {},
    leadersCount,
  }: {
    /** null = nothing is read yet (or the reading is not done): the five tiles are drawn empty. */
    band: BrokerBand | null;
    /** Time of the cells of the curves (`from` in seconds, `step` in seconds); without it the curves carry no time in their bubble. */
    grid?: { from: number; step: number };
    /** The deviations of the rates written and read, drawn by the sheet (which owns their data). */
    produced?: Snippet;
    read?: Snippet;
    /** The bubbles of the own lines of the tiles, told by the sheet: what the figure is, the mean of the cluster, the date. */
    tips?: { written?: string; read?: string; outOfIsr?: string; disk?: string; leaders?: string };
    /** Where a figure leads: the replicas of the broker (leaders, out of ISR), its health (disk). Without one, the figure is plain text. */
    hrefs?: { replicas?: string; health?: string };
    /** Number of leaders, shown in the balance tile. */
    leadersCount?: number;
    /** The level served for the object of the sheet: no tile is graver than it. */
    cap?: Niveau;
  } = $props();

  const hasCurve = (c: Cells | null): c is Cells => !!c && c.filter((v) => v !== null).length > 1;
  const share = (v: number | null) => (v === null ? '—' : pct(v * 100));
  const level = (tone: Tone): Niveau | undefined => tone || undefined;

  const ld = $derived(band!.load);
  const fl = $derived(band!.flow);
  const lg = $derived(band!.lag);
  const sz = $derived(band!.size);
  const bl = $derived(band!.balance);
  // The tile of the flow is drawn as soon as one of its series exists; the others then share the row.
  const flowDrawn = $derived(!band || fl.spark !== null || fl.written !== null || fl.read !== null);
  const how = $derived(t(fl.measured ? 'phys.broker.band.measured' : 'phys.broker.band.estimated'));
  const about = $derived(fl.measured ? '' : '≈ ');

  // The signed gap in whole percent, with the typographic minus.
  const gapText = (what: 'leaders' | 'written' | 'read', ratio: number) => {
    const n = Math.round(Math.abs(ratio) * 100);
    const key = what === 'leaders' ? 'phys.broker.band.gapLeaders' : what === 'written' ? 'phys.broker.band.gapWritten' : 'phys.broker.band.gapRead';
    return t(key, { sign: ratio < 0 ? '−' : '+', n: num(n) });
  };
  const gapOf = (g: number | null) => (g === null ? '—' : `${g < 0 ? '−' : '+'} ${num(Math.round(Math.abs(g) * 100))} %`);
  const gapsTip = $derived(`${gapOf(bl.gaps.leaders)} · ${gapOf(bl.gaps.written)} · ${gapOf(bl.gaps.read)}`);
  const name = (key: 'load' | 'flow' | 'lag' | 'size' | 'balance') => t(`phys.broker.band.${key}`);
</script>

<!-- A figure that leads to the pane that details it, when the sheet says where (it stays above the stretched link of the tile). -->
{#snippet go(text: string, href: string | undefined)}
  {#if href}<a class="own" {href}>{text}</a>{:else}{text}{/if}
{/snippet}

{#snippet curve(spark: Cells | null, key: 'load' | 'flow' | 'lag' | 'size' | 'balance')}
  {#if hasCurve(spark)}<Spark cells={spark} from={grid.from} step={grid.step} w={48} h={28} fade testid="broker-band-{key}-spark" />{/if}
{/snippet}

{#snippet empty(key: 'load' | 'flow' | 'lag' | 'size' | 'balance')}
  <BandTile testid="broker-band-{key}" state="none">
    {#snippet label()}{name(key)}{/snippet}
    {#snippet sub()}{/snippet}
  </BandTile>
{/snippet}

<BandRow n={flowDrawn ? 5 : 4} {cap} label={t('phys.broker.band.label')} testid="broker-indicators">
  {#if band}
    <!-- Charge -->
    <BandTile
      testid="broker-band-load"
      niveau={level(ld.tone)}
      value={ld.state === 'ok' ? t('phys.broker.band.cpu', { n: share(ld.cpu) }) : t('phys.broker.band.leadersReplicas', { leaders: ld.leaders, replicas: ld.replicas })}
      valueTestid={ld.state === 'ok' ? 'broker-load-cpu' : undefined}>
      {#snippet label()}{name('load')}{/snippet}
      {#snippet sub()}
        {#if ld.state === 'ok'}
          <span data-testid="broker-load-ram">{t('phys.broker.band.ram', { n: share(ld.ram) })}</span>
          {#if ld.machine}<span title={t('phys.broker.band.onMachine', { name: ld.machine })} use:tip={ld.machine}>· {t('phys.broker.band.onMachine', { name: middle(ld.machine, 22) })}</span>{/if}
        {:else}{t('phys.broker.band.noAgent')}{/if}
      {/snippet}
      {#snippet draw()}{@render curve(ld.spark, 'load')}{/snippet}
    </BandTile>

    <!-- Entrant et sortant. No series of the flow at all (its reading failed): no tile, rather than a tile drawn from nothing. -->
    {#if flowDrawn}
      <BandTile
        testid="broker-band-flow"
        niveau={level(fl.tone)}
        value={fl.written === null ? '—' : about + t('phys.broker.band.written', { n: bytesPerSecond(fl.written) })}
        valueTip={[how, tips.written].filter(Boolean).join(' · ')}
        valueTestid="broker-produced">
        {#snippet label()}{name('flow')}{/snippet}
        {#snippet sub()}
          <span class:none={fl.readState === 'unmeasured'} data-testid="broker-read" use:tip={tips.read ?? ''}>{fl.readState === 'unmeasured' || fl.read === null ? t('phys.broker.band.readUnmeasured') : about + t('phys.broker.band.read', { n: bytesPerSecond(fl.read) })}</span>
          {@render produced?.()}{@render read?.()}
        {/snippet}
        {#snippet draw()}{@render curve(fl.spark, 'flow')}{/snippet}
      </BandTile>
    {/if}

    <!-- Retard -->
    <BandTile
      testid="broker-band-lag"
      niveau={level(lg.tone)}
      value={String(lg.outOfIsr)}
      valueTitle={tips.outOfIsr}
      valueTestid="broker-out-of-isr"
      href={hrefs.replicas}
      goLabel={name('lag')}
      goTitle={name('lag')}>
      {#snippet label()}{name('lag')}{/snippet}
      {#snippet sub()}
        {t('phys.broker.band.outOfIsr')} {t('phys.broker.band.onReplicas', { n: lg.replicas })} ·
        <span class:none={lg.state === 'no_history'}>{lg.state === 'no_history' || lg.windowMax === null ? t('phys.broker.band.noHistory') : t('phys.broker.band.windowMax', { n: lg.windowMax })}</span>
      {/snippet}
      {#snippet draw()}{@render curve(lg.spark, 'lag')}{/snippet}
    </BandTile>

    <!-- Taille -->
    <BandTile
      testid="broker-band-size"
      niveau={level(sz.tone)}
      state={sz.usedNow === null ? 'none' : undefined}
      value={sz.usedNow === null ? undefined : bytes(sz.usedNow)}
      href={hrefs.health}
      goLabel={name('size')}
      goTitle={name('size')}>
      {#snippet label()}{name('size')}{/snippet}
      {#snippet sub()}
        {#if sz.usedNow === null}
          {t('group.band.noReading')}
        {:else}
          <span class:none={sz.ratioNow === null} data-testid={sz.ratioNow === null ? undefined : 'broker-disk'} use:tip={tips.disk ?? ''}>{#if sz.ratioNow === null || sz.total === null}{t('phys.broker.band.sizeUnknownCapacity')}{:else}{t('phys.broker.band.sizeUsedPct', { n: pct(sz.ratioNow * 100), total: bytes(sz.total) })}{/if}</span>
          {#if sz.projectionState === 'ok' && sz.projection?.daysLeft != null}
            <span>· {t('phys.broker.band.fullIn', { n: num(daysLeftText(sz.projection.daysLeft)) })}</span>
          {:else if sz.projectionState === 'none'}
            <span class="none">· {t('phys.broker.band.noProjection')}</span>
          {:else if sz.projectionState === 'short'}
            <span class="none">· {t('phys.broker.band.shortHistory')}</span>
          {/if}
        {/if}
      {/snippet}
      {#snippet draw()}{@render curve(sz.spark, 'size')}{/snippet}
    </BandTile>

    <!-- Équilibre -->
    <BandTile
      testid="broker-band-balance"
      niveau={level(bl.tone)}
      value={bl.state === 'ok' && bl.worst ? gapText(bl.worst.what, bl.worst.ratio) : '—'}
      valueTestid={bl.state === 'ok' && bl.worst ? 'broker-balance' : undefined}
      subTestid={bl.state === 'ok' && bl.worst ? undefined : 'broker-balance'}
      subTitle={bl.state === 'ok' && bl.worst ? gapsTip : undefined}>
      {#snippet label()}{name('balance')}{/snippet}
      {#snippet sub()}
        {#if bl.state === 'alone'}{t('phys.broker.band.alone')}
        {:else if bl.state === 'no_mean' || !bl.worst}{t('phys.broker.band.noMean')}
        {:else}{t('phys.broker.band.againstMean')}{/if}
        {#if leadersCount !== undefined}<span data-testid="broker-leaders" use:tip={tips.leaders ?? ''}>· {@render go(t('phys.broker.band.leadersReplicas', { leaders: num(leadersCount), replicas: num(lg.replicas) }), hrefs.replicas)}</span>{/if}
      {/snippet}
      {#snippet draw()}{@render curve(bl.spark, 'balance')}{/snippet}
    </BandTile>
  {:else}
    {#each ['load', 'flow', 'lag', 'size', 'balance'] as const as key (key)}{@render empty(key)}{/each}
  {/if}
</BandRow>

<style>
  /* A figure that is a link keeps the ink of its line and stays above the stretched link of the tile. */
  .own {
    position: relative;
    z-index: 1;
    color: inherit;
  }
  .none {
    color: var(--muted);
  }
</style>
