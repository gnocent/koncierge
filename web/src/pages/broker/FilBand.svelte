<script lang="ts">
  // The band of five tiles under the identity of a broker (Activité): charge, entering and leaving, lag, size, balance. Nothing
  // is computed here but wording and drawings: the model (`brokerBand`) gives the figures and the tones. The elements kept as they were
  // in the old band (rates in messages, deviations, bubbles) come as snippets of the sheet, which owns their data; without one, the tile
  // shows its own figures only. An unknown figure is « — », never 0.
  import type { Snippet } from 'svelte';
  import Spark from '../../components/Spark.svelte';
  import { daysLeftText } from '../../lib/brokerFil';
  import type { BrokerBand, Tone } from '../../lib/brokerFilBand';
  import type { Cells } from '../../lib/fil';
  import { bytes, num, pct } from '../../lib/format';
  import { t } from '../../lib/i18n';
  import { middle } from '../../lib/moves';
  import { bytesPerSecond } from '../../lib/volume';
  import { tip } from '../../lib/tip';

  let {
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
  } = $props();

  const uid = $props.id();
  const hasCurve = (c: Cells | null): c is Cells => !!c && c.filter((v) => v !== null).length > 1;
  const share = (v: number | null) => (v === null ? '—' : pct(v * 100));

  const ld = $derived(band!.load);
  const fl = $derived(band!.flow);
  const lg = $derived(band!.lag);
  const sz = $derived(band!.size);
  const bl = $derived(band!.balance);
  // The tile of the flow is drawn as soon as one of its series exists; the others then share the row.
  const flowDrawn = $derived(!band || fl.spark !== null || fl.written !== null || fl.read !== null);

  // The signed gap in whole percent, with the typographic minus.
  const gapText = (what: 'leaders' | 'written' | 'read', ratio: number) => {
    const n = Math.round(Math.abs(ratio) * 100);
    const key = what === 'leaders' ? 'phys.broker.band.gapLeaders' : what === 'written' ? 'phys.broker.band.gapWritten' : 'phys.broker.band.gapRead';
    return t(key, { sign: ratio < 0 ? '−' : '+', n: num(n) });
  };
  const gapOf = (g: number | null) => (g === null ? '—' : `${g < 0 ? '−' : '+'} ${num(Math.round(Math.abs(g) * 100))} %`);
  const gapsTip = $derived(`${gapOf(bl.gaps.leaders)} · ${gapOf(bl.gaps.written)} · ${gapOf(bl.gaps.read)}`);
</script>

<!-- A figure that leads to the pane that details it, when the sheet says where. -->
{#snippet go(text: string, href: string | undefined)}
  {#if href}<a class="go" {href}>{text}</a>{:else}{text}{/if}
{/snippet}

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

<!-- One tile: a caption with its mark, the lines of the tile, a curve (a gradient under a underlined crest, never a flat fill). -->
{#snippet tile(key: 'load' | 'flow' | 'lag' | 'size' | 'balance', tone: Tone, spark: Cells | null, body: Snippet)}
  <div class="tile ind {tone}" data-testid="broker-band-{key}">
    <div class="cap">
      <span class="name">{t(`phys.broker.band.${key}`)}</span>
      {#if tone}{@const word = t(`frame.state.${tone}`)}<span class="mark {tone}" role="img" aria-label={word} title={word}>{@render shape(tone)}</span>{/if}
    </div>
    <div class="row">
      <div class="main">{@render body()}</div>
      {#if hasCurve(spark)}<span class="draw"><Spark cells={spark} from={grid.from} step={grid.step} w={48} h={28} fade testid="broker-band-{key}-spark" /></span>{/if}
    </div>
  </div>
{/snippet}

{#snippet loadBody()}
  {#if ld.state === 'ok'}
    <b class="fig lines">
      <span class="line" data-testid="broker-load-cpu">{t('phys.broker.band.cpu', { n: share(ld.cpu) })}</span>
      <span class="line" data-testid="broker-load-ram">{t('phys.broker.band.ram', { n: share(ld.ram) })}</span>
    </b>
    {#if ld.machine}<span class="sub" title={t('phys.broker.band.onMachine', { name: ld.machine })} use:tip={ld.machine}>{t('phys.broker.band.onMachine', { name: middle(ld.machine, 22) })}</span>{/if}
  {:else}
    <b class="fig word">{t('phys.broker.band.leadersReplicas', { leaders: ld.leaders, replicas: ld.replicas })}</b>
    <span class="sub none">{t('phys.broker.band.noAgent')}</span>
  {/if}
{/snippet}

{#snippet flowBody()}
  {@const how = t(fl.measured ? 'phys.broker.band.measured' : 'phys.broker.band.estimated')}
  {@const about = fl.measured ? '' : '≈ '}
  <b class="fig lines" use:tip={how}>
    <span class="line" data-testid="broker-produced" use:tip={tips.written ?? ''}>{fl.written === null ? '—' : about + t('phys.broker.band.written', { n: bytesPerSecond(fl.written) })}</span>
    <span class="line" class:none={fl.readState === 'unmeasured'} data-testid="broker-read" use:tip={tips.read ?? ''}>{fl.readState === 'unmeasured' || fl.read === null ? t('phys.broker.band.readUnmeasured') : about + t('phys.broker.band.read', { n: bytesPerSecond(fl.read) })}</span>
  </b>
  {#if produced || read}<span class="sub stack">{@render produced?.()}{@render read?.()}</span>{/if}
{/snippet}

{#snippet lagBody()}
  <b class="fig" data-testid="broker-out-of-isr" use:tip={tips.outOfIsr ?? ''}>{@render go(String(lg.outOfIsr), hrefs.replicas)}</b>
  <span class="sub">{t('phys.broker.band.outOfIsr')} {t('phys.broker.band.onReplicas', { n: lg.replicas })}</span>
  <span class="sub" class:none={lg.state === 'no_history'}>{lg.state === 'no_history' || lg.windowMax === null ? t('phys.broker.band.noHistory') : t('phys.broker.band.windowMax', { n: lg.windowMax })}</span>
{/snippet}
{#snippet emptyBody()}
  <b class="fig none">—</b>
{/snippet}

{#snippet sizeBody()}
  {#if sz.usedNow === null}
    <b class="fig none">—</b>
  {:else}
    <b class="fig">{bytes(sz.usedNow)}</b>
    <span class="sub" class:none={sz.ratioNow === null} data-testid={sz.ratioNow === null ? undefined : 'broker-disk'} use:tip={tips.disk ?? ''}>{#if sz.ratioNow === null || sz.total === null}{t('phys.broker.band.sizeUnknownCapacity')}{:else}{@render go(t('phys.broker.band.sizeUsedPct', { n: pct(sz.ratioNow * 100), total: bytes(sz.total) }), hrefs.health)}{/if}</span>
    {#if sz.projectionState === 'ok' && sz.projection?.daysLeft != null}
      <span class="sub">{t('phys.broker.band.fullIn', { n: num(daysLeftText(sz.projection.daysLeft)) })}</span>
    {:else if sz.projectionState === 'none'}
      <span class="sub none">{t('phys.broker.band.noProjection')}</span>
    {:else if sz.projectionState === 'short'}
      <span class="sub none">{t('phys.broker.band.shortHistory')}</span>
    {/if}
  {/if}
{/snippet}

{#snippet balanceBody()}
  {#if bl.state === 'alone'}
    <b class="fig word none" data-testid="broker-balance">{t('phys.broker.band.alone')}</b>
  {:else if bl.state === 'no_mean' || !bl.worst}
    <b class="fig word none" data-testid="broker-balance">{t('phys.broker.band.noMean')}</b>
  {:else}
    <b class="fig word" data-testid="broker-balance">{gapText(bl.worst.what, bl.worst.ratio)}</b>
    <span class="sub" title={gapsTip} use:tip={gapsTip}>{t('phys.broker.band.againstMean')}</span>
  {/if}
  {#if leadersCount !== undefined}<span class="sub" data-testid="broker-leaders" use:tip={tips.leaders ?? ''}>{@render go(t('phys.broker.band.leadersReplicas', { leaders: num(leadersCount), replicas: num(lg.replicas) }), hrefs.replicas)}</span>{/if}
{/snippet}

<div class="tiles" style:--n={flowDrawn ? 5 : 4} data-testid="broker-indicators" aria-label={t('phys.broker.band.label')}>
  {#if band}
    {@render tile('load', ld.tone, ld.spark, loadBody)}
    <!-- No series of the flow at all (its reading failed): no tile, rather than a tile drawn from nothing. -->
    {#if flowDrawn}{@render tile('flow', fl.tone, fl.spark, flowBody)}{/if}
    {@render tile('lag', lg.tone, lg.spark, lagBody)}
    {@render tile('size', band.size.tone, band.size.spark, sizeBody)}
    {@render tile('balance', band.balance.tone, band.balance.spark, balanceBody)}
  {:else}
    {#each ['load', 'flow', 'lag', 'size', 'balance'] as const as key (key)}{@render tile(key, '', null, emptyBody)}{/each}
  {/if}
</div>

<style>
  /* A figure that is a link keeps the ink of its line: the underline comes at the pointer. */
  .go {
    color: inherit;
  }
  .tiles {
    display: grid;
    grid-template-columns: repeat(var(--n, 5), minmax(0, 1fr));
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
  .stack {
    flex-direction: column;
    align-items: flex-start;
    gap: 0;
  }
  .draw {
    flex: none;
  }
</style>
