<script lang="ts">
  // The band of five tiles under the line of identity of a consumer group (Résumé, `fil=1`): charge, entering and leaving, lag, size,
  // balance. Nothing is computed here but wording and drawings: the model (`groupBand`) gives the figures and the tones, a tile with
  // nothing to show stays in its place with a dash and its reason. Each tile leads to the pane that details it (`href(key)`, the keys
  // of `groupIndicators`). An unknown figure is « — », never 0.
  import Deviation from '../../components/Deviation.svelte';
  import Rate from '../../components/Rate.svelte';
  import Spark from '../../components/Spark.svelte';
  import type { UsualFigure } from '../../lib/api';
  import { duration, num, timeOfDay } from '../../lib/format';
  import type { Niveau } from '../../lib/frame.svelte';
  import { rateWords } from '../../lib/flow';
  import { t, tn } from '../../lib/i18n';
  import type { GroupBand, Tone } from '../../lib/groupFilBand';
  import type { GroupSummaryFigures } from '../../lib/groupSummary';

  let {
    band,
    figures,
    href,
    live,
    usual,
    balanceSerie = null,
  }: {
    band: GroupBand;
    figures: GroupSummaryFigures;
    /** Where each tile is told: `read`, `produced`, `lag`, `delay`, `balance`, `orphans`. */
    href: (key: string) => string;
    /** False in a view at a past date: the size tile then says it cannot be told. */
    live: boolean;
    /** What the group usually reads at this hour (`summary.usual.read`): the gap shown beside the load. */
    usual?: UsualFigure;
    /** The spread between members over time (max / min of their rates), told by the thread. */
    balanceSerie?: { cells: (number | null)[]; from: number; step: number } | null;
  } = $props();

  const uid = $props.id();
  const level = (tone: Tone | undefined): Niveau | undefined => (tone ? tone : undefined);

  // ---- Charge, entering and leaving ----
  const readSerie = $derived(figures.read?.serie);
  const flowRatio = $derived(band.flow && band.flow.read !== null && band.flow.produced !== null && band.flow.produced > 0 ? Math.min(1, band.flow.read / band.flow.produced) : null);
  const gapWords = $derived.by(() => {
    const g = band.flow?.gap;
    if (g === null || g === undefined) return '';
    if (Math.abs(g) < 0.5) return t('group.band.gapNone');
    return t(g > 0 ? 'group.band.gapLag' : 'group.band.gapDrain', { n: rateWords(Math.abs(g)) });
  });

  // ---- Lag ----
  const lg = $derived(band.lag);
  const delayWords = $derived(lg && lg.seconds !== null ? (lg.seconds < 1 ? t('group.sum.delayNone') : duration(lg.seconds * 1000)) : '—');
  const lagMessages = $derived.by(() => {
    if (!lg || lg.messages === null) return '—';
    return lg.messages === 0 && lg.beyond ? t('group.band.lagBeyond') : tn('unit.messages', lg.messages);
  });
  const peakWords = $derived.by(() => {
    const p = lg?.peak;
    const s = figures.delaySerie ?? figures.lagSerie;
    if (!p || !s) return '';
    const v = p.unit === 'seconds' ? (p.value < 1 ? t('group.sum.delayNone') : duration(p.value * 1000)) : tn('unit.messages', Math.round(p.value));
    return t('group.band.peak', { v, at: timeOfDay((s.from + p.column * s.step) * 1000) });
  });
  const catchWords = $derived.by(() => {
    const c = lg?.catchup;
    if (!c) return '';
    if (c.state === 'eta' && c.etaMs !== null) return t('group.band.catchEta', { d: duration(c.etaMs) });
    if (c.state === 'never') return t('catchup.never');
    if (c.state === 'keeping_pace') return t('catchup.keepingPaceShort');
    return '';
  });
  const refWords = $derived(lg?.ref ? t(lg.ref.source === 'usual' ? 'group.sum.delayUsual' : 'group.sum.delayMean') : '');
  const lagSpark = $derived(figures.delaySerie ?? figures.lagSerie);
  const hasCurve = (s: { cells: (number | null)[] } | undefined) => !!s && s.cells.filter((v) => v !== null).length > 1;
  const producedSerie = $derived(figures.produced?.serie);
  // The size is the lag in messages: it gets its own curve only when the lag tile draws the delay (else it would be the same curve twice).
  const sizeSpark = $derived(figures.delaySerie ? figures.lagSerie : undefined);

  // ---- Size, balance ----
  const bl = $derived(band.balance);
  const balanceWord = $derived.by(() => {
    if (!bl) return '';
    if (bl.code === 'idle') return t('group.band.balance.idle');
    if (bl.code === 'not_applicable') return t('group.band.balance.notApplicable');
    return t(`group.sum.balance.${bl.code}`);
  });
  const balanceNumbers = $derived.by(() => {
    if (!bl || bl.min === null || bl.max === null) return '';
    const p = { min: num(Math.round(bl.min)), max: num(Math.round(bl.max)) };
    // The ratio written after « de min à max » is the one of these two figures (as the members lane says it), not the share of the
    // busiest member over the fair one (`worstX`), which read as a wrong division here.
    const x = bl.min > 0 ? bl.max / bl.min : null;
    return x !== null ? t('group.band.balanceRangeX', { ...p, x: num(Math.round(x * 10) / 10) }) : t('group.band.balanceRange', p);
  });
  const balanceRatio = $derived(bl && bl.min !== null && bl.max !== null && bl.max > 0 ? Math.min(1, bl.min / bl.max) : null);
</script>

{#snippet orphansLink()}
  {#if figures.orphans !== undefined}<a class="sub orphans" href={href('orphans')} title={t('group.orphansHelp')} data-testid="group-summary-orphans">{tn('group.band.orphans', figures.orphans)}</a>{/if}
{/snippet}

{#snippet shape(n: Niveau)}
  <svg width="12" height="12" viewBox="0 0 12 12" aria-hidden="true">
    {#if n === 'ok'}
      <circle cx="6" cy="6" r="5" fill="currentColor" />
    {:else if n === 'warn'}
      <path d="M6 1 L11 11 H1 Z" fill="currentColor" />
    {:else if n === 'bad'}
      <rect x="1" y="1" width="10" height="10" fill="currentColor" />
    {:else}
      <circle cx="6" cy="6" r="4.5" fill="none" stroke="currentColor" stroke-width="1.5" />
    {/if}
  </svg>
{/snippet}

{#snippet mark(mid: string, n: Niveau | undefined)}
  <span class="mark {n ?? ''}" data-testid="group-mark-{mid}" data-niveau={n} title={n ? t(`frame.state.${n}`) : undefined} role={n ? 'img' : undefined} aria-label={n ? t(`frame.state.${n}`) : undefined}>{#if n}{@render shape(n)}{/if}</span>
{/snippet}

{#snippet gradient(gid: string, colour: string, horizontal = false)}
  <linearGradient id="{uid}-{gid}" x1="0" y1="0" x2={horizontal ? 1 : 0} y2={horizontal ? 0 : 1}>
    <stop offset="0" style="stop-color: var({colour}); stop-opacity: 0.95" />
    <stop offset="1" style="stop-color: var({colour}); stop-opacity: 0.35" />
  </linearGradient>
{/snippet}

<div class="tiles" aria-label={t('group.band.label')} data-testid="group-summary-band">
  <!-- Charge -->
  <div class="tile ind {band.load.tone}" data-testid="group-tile-load">
    <div class="cap"><span class="name"><Rate gesture="read" text={t('group.band.load')} over={live ? 'flux' : 'slice'} /></span>{@render mark('load', level(band.load.tone))}</div>
    {#if band.load.rate !== null}
      <div class="row">
        <div class="main">
          <b class="fig" data-testid="group-load-fig">{rateWords(band.load.rate)} {t('group.band.loadRead')}</b>
          <span class="sub">
            {#if band.load.partitions !== null}<span>{tn('group.band.loadOn', band.load.partitions)}</span>{/if}
            {#if live}<Deviation figure={usual} unit="rate" />{/if}
          </span>
        </div>
        {#if readSerie && readSerie.cells.filter((v) => v !== null).length > 1}<span class="draw"><Spark cells={readSerie.cells} from={readSerie.from} step={readSerie.step} w={48} h={28} fade testid="group-load-spark" /></span>{/if}
      </div>
      <a class="go over" href={href('read')} aria-label={t('group.band.load')} title={t('group.sum.readTip')} data-testid="group-summary-read">↗</a>
    {:else}
      <div class="row"><div class="main"><b class="fig none" data-testid="group-summary-read">—</b><span class="sub">{t('group.band.noFlow')}</span></div></div>
    {/if}
  </div>

  <!-- Entrant et sortant -->
  <div class="tile ind {band.flow?.tone ?? ''}" data-testid="group-tile-flow">
    <div class="cap"><span class="name">{t('group.band.flow')}</span>{#if band.flow}{@render mark('flow', level(band.flow.tone))}{/if}</div>
    {#if band.flow}
      {@const fl = band.flow}
      <div class="row">
        <div class="main">
          <b class="fig lines">
            <span class="line" data-testid="group-summary-produced">{fl.produced === null ? '—' : t('group.band.produced', { n: rateWords(fl.produced) })}</span>
            <span class="line" data-testid="group-flow-read">{fl.read === null ? '—' : t('group.band.read', { n: rateWords(fl.read) })}</span>
          </b>
          <span class="sub" title={gapWords}>{gapWords}</span>
        </div>
        <span class="draw stack">
        {#if hasCurve(producedSerie)}<Spark cells={producedSerie!.cells} from={producedSerie!.from} step={producedSerie!.step} w={48} h={28} fade testid="group-flow-spark" />{/if}
        <svg width="64" height="28" viewBox="0 0 64 28" aria-hidden="true">
          <defs>{@render gradient('fa', '--series-1', true)}{@render gradient('fb', '--series-2', true)}</defs>
          <rect x="0" y="4" width="64" height="8" rx="4" fill="url(#{uid}-fa)" />
          {#if flowRatio !== null}
            <rect x="0" y="16" width={Math.max(4, 64 * flowRatio)} height="8" rx="4" fill="url(#{uid}-fb)" />
          {:else}
            <rect x="0.5" y="16.5" width="63" height="7" rx="3.5" fill="none" stroke="var(--border)" stroke-dasharray="3 3" />
          {/if}
        </svg>
        </span>
      </div>
      <a class="go over" href={href('produced')} aria-label={t('group.band.flow')} title={t('group.sum.producedTip')} data-testid="group-go-flow">↗</a>
    {:else}
      <div class="row"><div class="main"><b class="fig none" data-testid="group-summary-produced">—</b><span class="sub">{t('group.band.noFlow')}</span></div></div>
    {/if}
  </div>

  <!-- Retard -->
  <div class="tile ind {lg?.tone ?? ''}" data-testid="group-tile-lag">
    <div class="cap"><span class="name">{t('group.band.lag')}</span>{#if lg}{@render mark('lag', level(lg.tone))}{/if}</div>
    {#if lg}
      <div class="row">
        <div class="main">
          <b class="fig" class:none={lg.seconds === null} class:word={delayWords.length > 9} title={delayWords} data-testid="group-summary-delay">{delayWords}</b>
          <span class="sub" title={lagMessages} data-testid="group-summary-lag">{lagMessages}</span>
          {#if peakWords}<span class="sub" title={peakWords} data-testid="group-lag-peak">{peakWords}</span>{/if}
          {#if catchWords}<span class="sub" title={[catchWords, refWords].filter(Boolean).join(' · ')} data-testid="group-lag-catch">{catchWords}</span>{/if}
          {#if refWords}<span class="sub" title={refWords} data-testid="group-lag-ref">{refWords}</span>{/if}
        </div>
        {#if lagSpark && lagSpark.cells.filter((v) => v !== null).length > 1}<span class="draw"><Spark cells={lagSpark.cells} from={lagSpark.from} step={lagSpark.step} w={48} h={28} fade testid="group-lag-spark" /></span>{/if}
      </div>
      <a class="go over" href={href('delay')} aria-label={t('group.band.lag')} title={t('group.sum.delayTip')} data-testid="group-go-lag">↗</a>
    {:else}
      <div class="row"><div class="main"><b class="fig none" data-testid="group-summary-delay">—</b><span class="sub" data-testid="group-summary-lag">{t('group.band.noReading')}</span></div></div>
    {/if}
  </div>

  <!-- Taille -->
  <div class="tile ind {band.size?.tone ?? ''}" data-testid="group-tile-size">
    <div class="cap"><span class="name">{t('group.band.size')}</span>{#if band.size}{@render mark('size', level(band.size.tone))}{/if}</div>
    {#if band.size}
      {@const z = band.size}
      <div class="row" data-testid="group-size">
        <div class="main">
          <b class="fig" class:word={z.margin.main.length > 9} title={z.margin.note || undefined}>{z.margin.main || '—'}</b>
          <span class="sub" title={z.margin.note || z.margin.sub}>{z.margin.sub}</span>
          {#if z.atRisk > 0}<span class="sub" title={tn('group.band.sizeAtRisk', z.atRisk)}>{tn('group.band.sizeAtRisk', z.atRisk)}</span>{/if}
        </div>
        {#if hasCurve(sizeSpark)}<span class="draw"><Spark cells={sizeSpark!.cells} from={sizeSpark!.from} step={sizeSpark!.step} w={48} h={28} fade testid="group-size-spark" /></span>{/if}
      </div>
      <a class="go over" href={href('lag')} aria-label={t('group.band.size')} title={z.margin.note || undefined} data-testid="group-go-size">↗</a>
    {:else}
      <div class="row"><div class="main"><b class="fig none">—</b><span class="sub" title={live ? undefined : t('group.band.sizePast')}>{live ? t('group.band.sizeNone') : t('group.band.sizePast')}</span></div>{#if hasCurve(sizeSpark)}<span class="draw"><Spark cells={sizeSpark!.cells} from={sizeSpark!.from} step={sizeSpark!.step} w={48} h={28} fade testid="group-size-spark" /></span>{/if}</div>
    {/if}
  </div>

  <!-- Équilibre -->
  <div class="tile ind {bl?.tone ?? ''}" data-testid="group-tile-balance">
    <div class="cap"><span class="name">{t('group.band.balance')}</span>{#if bl}{@render mark('balance', level(bl.tone))}{/if}</div>
    {#if bl}
      <div class="row">
        <div class="main">
          <b class="fig" class:none={bl.code === 'unmeasured' || bl.code === 'not_applicable'} class:word={balanceWord.length > 9} title={balanceWord} data-testid="group-summary-balance">{balanceWord}</b>
          {#if balanceNumbers}<span class="sub" title={balanceNumbers}>{balanceNumbers}</span>{/if}
          {@render orphansLink()}
        </div>
        {#if balanceRatio !== null || hasCurve(balanceSerie ?? undefined)}
          <span class="draw stack">
          {#if balanceSerie && hasCurve(balanceSerie)}<Spark cells={balanceSerie.cells} from={balanceSerie.from} step={balanceSerie.step} w={48} h={28} fade fmt={(n) => `× ${num(Math.round(n * 10) / 10)}`} testid="group-balance-spark" />{/if}
          {#if balanceRatio !== null}
          <svg width="64" height="28" viewBox="0 0 64 28" aria-hidden="true">
            <defs>{@render gradient('ba', '--series-1', true)}{@render gradient('bb', '--warn', true)}</defs>
            <rect x="0" y="4" width="64" height="8" rx="4" fill="url(#{uid}-ba)" />
            <rect x="0" y="16" width={Math.max(4, 64 * balanceRatio)} height="8" rx="4" fill="url(#{uid}-{bl.tone === 'warn' ? 'bb' : 'ba'})" />
          </svg>
          {/if}
          </span>
        {/if}
      </div>
      <a class="go over" href={href('balance')} aria-label={t('group.band.balance')} title={t('group.sum.balanceTip')} data-testid="group-go-balance">↗</a>
    {:else}
      <div class="row"><div class="main"><b class="fig none" data-testid="group-summary-balance">—</b><span class="sub">{t('group.band.noFlow')}</span>{@render orphansLink()}</div></div>
    {/if}
  </div>
</div>

<style>
  .go {
    text-decoration: none;
    font-size: var(--t2);
  }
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
    min-height: 0;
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
    padding-right: var(--s4);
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
  .row .fig {
    font-size: var(--t4);
    font-weight: 600;
    line-height: 1.25;
    font-variant-numeric: tabular-nums;
    /* A figure is never cut (« 1,8 k msg/… » reads as another figure): it goes to the line in a narrow tile. */
    overflow-wrap: anywhere;
  }
  /* A word instead of a figure (« moins d'une seconde », « déséquilibré »): a size down so that it fits a tile of about 130 px. */
  .row .fig.word {
    font-size: var(--t3);
    white-space: normal;
    overflow-wrap: anywhere;
  }
  .row .fig.none {
    color: var(--muted);
    font-weight: 400;
  }
  .row .fig.lines {
    display: flex;
    flex-direction: column;
    font-size: var(--t2);
  }
  .line {
    overflow-wrap: anywhere;
  }
  .sub {
    display: flex;
    align-items: center;
    gap: var(--s1);
    font-size: var(--t1);
    color: var(--muted);
    /* A sentence goes to the line rather than being cut: « de 245 à 548 msg/s (× 1,5) » loses its end otherwise. */
    flex-wrap: wrap;
    overflow-wrap: anywhere;
  }
  .stack svg {
    flex: none;
    width: 48px;
    height: auto;
  }
  span.draw {
    flex: none;
  }
  span.stack {
    display: flex;
    flex-direction: column;
    align-items: flex-end;
    gap: var(--s1);
  }
  .orphans {
    position: relative;
    z-index: 1;
    display: block;
    text-decoration: none;
  }
  /* The whole tile leads to its pane: the arrow in the corner stretches over it, what has its own action stays above. */
  .go.over {
    position: absolute;
    inset: 0;
    font-size: var(--t1);
    text-align: right;
    padding: var(--s1) var(--s2);
    color: var(--muted);
  }
  .go.over:hover {
    color: var(--text);
  }
  .tile :global(.dev),
  .tile :global(.rate) {
    position: relative;
    z-index: 1;
  }
</style>
