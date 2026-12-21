<script lang="ts">
  // The strip of indicators (0.42): the tiles of the one band template (`Band`, `BandTile`), each a whole-tile link to the screen that
  // explains it. The level is said by `LevelMark` (shape) and the edge of the tile, the trend by an arrow with its word. An indicator
  // may carry its series over the period (`serie`, the shape of the `grid` route), drawn as a micro-curve (48 × 28) on the right.
  // `bare` keeps the old discreet line (no tile): a figure that a tile of the screen carries.
  import type { Snippet } from 'svelte';
  import { t } from '../../lib/i18n';
  import Spark from '../Spark.svelte';
  import FitSpark from './FitSpark.svelte';
  import Band from '../band/Band.svelte';
  import BandTile from '../band/BandTile.svelte';
  import CurveIcon from '../CurveIcon.svelte';
  import type { Picto } from '../../lib/pictos';
  import { tip } from '../../lib/tip';
  import type { Niveau } from '../../lib/frame.svelte';
  import { fitIndicator, gridColumns, type IndicatorFit } from '../../lib/dashboardFit';

  export type Indicateur = {
    id: string;
    valeur: string;
    /** The unit set small after the figure (« constats »); absent on every other screen. */
    unite?: string;
    libelle: string;
    tendance?: 'up' | 'down' | 'flat';
    serie?: { cells: (number | null)[]; from: number; step: number; /** Says a value of the curve for the bubble of the pointer (« 29 partitions menées »); without it the curve keeps its one bubble. */ read?: (v: number) => string };
    niveau?: Niveau;
    /** What the figure counts, said in a bubble on hover and on focus (the detail that a v33 counter gave in its tooltip). */
    bulle?: string;
    /** The drawn icon of what is counted (the one a v33 block carried); its identifier is `<testid>-icon`. */
    picto?: Picto;
    /** A second, quieter line under the figure (what a v33 block said under it); its identifier is `<testid>-detail`, and a cut detail says its full text in its own bubble. */
    detail?: string;
    /** What follows the label on the first line (a gap to the usual, a pill): drawn by the screen, inside the link. */
    suite?: Snippet;
    /** A drawing of the tile (48 × 28 at most, an svg) in place of the micro-curve, for a screen whose figure has a shape of its own. */
    dessin?: Snippet;
    /** The figure in compact notation (« 1,8 M »), used by a dashboard block when the full figure does not fit. */
    court?: string;
    /** Dashboard block, compact: the exact value under an abbreviated figure (« messages en retard · 35 393 343 »), the name of the object that holds a maximum, the trend pill (« ▲ +1,2 M en 24 h ») and the label of the reference mark (« il y a 24 h : 34,2 M »). Each is drawn only where the measured tile has the room; the rest goes in the bubble. */
    exacte?: string;
    porteur?: string;
    pastille?: { sens: 'up' | 'down' | 'flat'; texte: string };
    repere?: string;
    href: string;
    testid: string;
    /** The identifier of the figure alone, when a spec reads it whole (the figure of a v33 counter kept its own). */
    valeurTestid?: string;
    /** The value is not known (collection absent or failed): the tile shows a dash, quieter, and `bulle` says why (a default reason if none). Never a zero. */
    indisponible?: boolean;
    /** The value follows a filter or a search of the screen, set under the band: the tile then says « filtered » beside its label (the ordinary tile only). */
    filtre?: boolean;
    /** The indicator is the one the screen shows below the band (a band that chooses): marked on the tile only; the screens that do not choose leave it out. */
    choisi?: boolean;
  };

  /** `bare`: the figure alone on one discreet line (value, label, detail), without frame, background, icon or curve; for a figure a tile of the screen carries (default: the tile). */
  /** `compact`: inside a dashboard block, the tiles without frame nor padding (the block is the frame). */
  let { items, testid = 'indicators', bare = false, compact = false, minTile }: { items: Indicateur[]; testid?: string; bare?: boolean; compact?: boolean; /** The narrowest a tile may get before the band folds in two rows (default: the band's 150 px); for a screen whose tiles carry long text. */ minTile?: number } = $props();
  // A label « name · what it adds » (« consumer groups · dont 4 à traiter ») keeps its name in the head of the tile and
  // gives the rest to the sub-line when the indicator has no detail of its own: the head of a 150 px tile cuts what is long.
  const cutLabel = (it: Indicateur): [string, string] => {
    const at = it.detail === undefined && !it.indisponible ? it.libelle.indexOf(' · ') : -1;
    return at > 0 ? [it.libelle.slice(0, at), it.libelle.slice(at + 3)] : [it.libelle, ''];
  };
  const ARROW = { up: '↑', down: '↓', flat: '→' };

  // Compact: the room of the block is measured, the cells share it equally and each figure fills its cell (`dashboardFit`).
  let room = $state({ w: 0, h: 0 });
  const measured = $derived(compact && room.w > 0 && room.h > 0);
  const cols = $derived(measured ? gridColumns(items.length || 1, room.w, room.h) : undefined);
  const cell = $derived.by(() => {
    const n = items.length || 1;
    const c = cols ?? n;
    const r = Math.ceil(n / c);
    return { w: (room.w - 8 * (c - 1)) / c, h: (room.h - 8 * (r - 1)) / r };
  });
  const fitOf = (it: Indicateur): IndicatorFit | undefined =>
    measured
      ? fitIndicator(cell.w, cell.h, it.valeur, {
          short: it.court,
          series: !!it.serie && it.serie.cells.length > 1 && !it.indisponible,
          label: it.libelle !== '',
          lines: { trend: it.pastille ? it.pastille.texte.length : it.tendance ? 0 : false, exact: it.exacte?.length, owner: it.porteur?.length, ref: it.repere?.length },
        })
      : undefined;
  const fitStyle = (f: IndicatorFit) => `font-size:${f.font.toFixed(1)}px;--fit-dw:${f.curveW}px;--fit-dh:${f.curveH}px`;
  // What the block does not draw (the exact figure, the trend) goes into the bubble.
  const bubble = (it: Indicateur, f: IndicatorFit | undefined) => {
    if (!f) return it.bulle;
    const trendSaid = it.pastille ? (f.trend ? '' : it.pastille.texte) : it.tendance && !f.trend ? `${ARROW[it.tendance]} ${t(`frame.trend.${it.tendance}`)}` : '';
    const more = [f.abbreviated && !f.exact ? (it.exacte ?? it.valeur) : '', it.porteur && !f.owner ? it.porteur : '', trendSaid, it.repere && !f.ref ? it.repere : ''].filter(Boolean).join(' · ');
    return [it.bulle, more].filter(Boolean).join(' — ') || undefined;
  };
</script>

{#if bare}
<nav class="indicateurs bare" aria-label={t('frame.indicators.label')} data-testid={testid}>
  {#each items as it (it.id)}
    <a class="ind {it.indisponible ? '' : (it.niveau ?? '')}" class:off={it.indisponible} href={it.href} data-testid={it.testid} data-niveau={it.indisponible ? undefined : it.niveau} data-indisponible={it.indisponible ? 'true' : undefined} use:tip={it.indisponible ? (it.bulle ?? t('frame.indicator.unavailable')) : it.bulle}>
      <span class="corps">
        <span class="ligne">
          {#if it.niveau && !it.indisponible}
            <svg width="12" height="12" viewBox="0 0 12 12" aria-hidden="true">
              {#if it.niveau === 'ok'}
                <circle cx="6" cy="6" r="5" fill="currentColor" />
              {:else if it.niveau === 'warn'}
                <path d="M6 1 L11 11 H1 Z" fill="currentColor" />
              {:else if it.niveau === 'bad'}
                <rect x="1" y="1" width="10" height="10" fill="currentColor" />
              {:else}
                <circle cx="6" cy="6" r="4.5" fill="none" stroke="currentColor" stroke-width="1.5" />
              {/if}
            </svg>
          {/if}
          <span class="valeur" data-testid={it.valeurTestid}>{it.indisponible ? '—' : it.valeur}</span>
          {#if it.tendance && !it.indisponible}
            <span class="tendance" role="img" aria-label={t(`frame.trend.${it.tendance}`)}>{ARROW[it.tendance]}</span>
          {/if}
          {#if it.niveau && !it.indisponible}<span class="mot">{t(`frame.state.${it.niveau}`)}</span>{/if}
        </span>
        <span class="ligne">
          <span class="libelle">{it.libelle}</span>
          {#if it.suite}{@render it.suite()}{/if}
        </span>
        {#if it.detail !== undefined}<span class="detail" data-testid="{it.testid}-detail" use:tip={it.detail}>{it.detail}</span>{/if}
      </span>
    </a>
  {/each}
</nav>
{:else}
<div class="fitbox" class:on={compact} bind:clientWidth={room.w} bind:clientHeight={room.h}>
<Band n={items.length || 1} {cols} min={minTile} role="navigation" label={t('frame.indicators.label')} {testid} class={compact ? 'indicateurs compact' : 'indicateurs'}>
  {#each items as it (it.id)}
    {@const f = fitOf(it)}
    {@const off = !!it.indisponible}
    {@const curve = !off && it.serie !== undefined && it.serie.cells.length > 1 && (!f || f.curve !== 'none')}
    {@const [name, rest] = cutLabel(it)}
    {#snippet label()}
      {#if it.picto}<CurveIcon name={it.picto} size={14} testid="{it.testid}-icon" />{/if}{name}
    {/snippet}
    {#snippet sub()}
      {#if it.tendance && !off && (!f || f.trend) && !(f && it.pastille)}<span class="tendance" role="img" aria-label={t(`frame.trend.${it.tendance}`)}>{ARROW[it.tendance]}</span>{/if}
      {#if off}{it.bulle ?? t('frame.indicator.unavailable')}{:else if it.detail !== undefined}<span use:tip={it.detail}>{it.detail}</span>{:else if rest}<span use:tip={rest}>{rest}</span>{/if}
      {#if it.suite && !off}{@render it.suite()}{/if}
      {#if it.filtre && !off && !compact}<span class="filtered" data-testid="{it.testid}-filtered">{t('band.filtered')}</span>{/if}
      {#if f && !off && (f.trend && it.pastille || f.exact || f.owner || f.ref)}
        <span class="lines" data-testid="{it.testid}-lines">
          {#if f.trend && it.pastille}<span class="pill {it.pastille.sens}" data-testid="{it.testid}-trend">{it.pastille.texte}</span>{/if}
          {#if f.exact && it.exacte}<span class="exact" data-testid="{it.testid}-exact">{it.exacte}</span>{/if}
          {#if f.owner && it.porteur}<span class="owner" data-testid="{it.testid}-of">{it.porteur}</span>{/if}
          {#if f.ref && it.repere}<span class="refl" data-testid="{it.testid}-ref">{it.repere}</span>{/if}
        </span>
      {/if}
    {/snippet}
    {#snippet curveDraw()}
      {#if f && f.curve !== 'none'}
        <FitSpark cells={it.serie!.cells} from={it.serie!.from} step={it.serie!.step} w={f.curveW} h={f.curveH} testid="{it.testid}-serie" read={it.serie!.read} />
      {:else}
        <Spark cells={it.serie!.cells} from={it.serie!.from} step={it.serie!.step} w={48} h={28} testid="{it.testid}-serie" read={it.serie!.read} />
      {/if}
    {/snippet}
    <BandTile
      testid={it.testid}
      niveau={off ? undefined : it.niveau}
      state={off ? 'none' : undefined}
      value={f ? f.text : it.valeur}
      unit={off ? undefined : it.unite}
      nocap={!!f && !f.label}
      fitStyle={f ? fitStyle(f) : undefined}
      fitLayout={f?.curve}
      valueTestid={it.valeurTestid}
      rowTitle={off ? undefined : bubble(it, f)}
      valueTip={off ? undefined : bubble(it, f)}
      subTitle={off ? (it.bulle ?? t('frame.indicator.unavailable')) : undefined}
      subTestid={it.detail !== undefined ? `${it.testid}-detail` : undefined}
      chosen={it.choisi}
      href={it.href}
      goLabel={it.libelle}
      {label}
      {sub}
      draw={off ? undefined : curve ? curveDraw : it.dessin}
    />
  {/each}
</Band>
</div>
{/if}

<style>
  .tendance {
    font-size: var(--t2);
    color: var(--muted);
  }
  /* Compact: the lines under the figure (pill, exact value, owner, reference), one per line, never cut: the fit left them their width. */
  .lines {
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    overflow: visible;
    font-size: var(--t1);
    line-height: 18px;
    color: var(--muted);
  }
  .lines > span {
    flex: none;
    max-width: 100%;
    overflow: visible;
    white-space: nowrap;
  }
  /* The pill is neutral and tinted: whether a rise is good or bad depends on the measure. */
  .pill {
    padding: 0 var(--s1);
    border-radius: var(--r2);
    background: color-mix(in srgb, var(--muted) 16%, transparent);
    color: var(--text);
    font-variant-numeric: tabular-nums;
  }
  /* The mark of a filtered figure: discreet, in words, no ground. */
  .filtered {
    font-size: var(--t1);
    color: var(--muted);
  }
  .exact,
  .refl {
    font-variant-numeric: tabular-nums;
  }
  .owner {
    font-family: var(--mono);
  }
  /* The band of tiles carries no margin of its own here: the screens space it (as the strip did). */
  :global(.band.indicateurs) {
    margin-bottom: 0;
  }
  /* Compact: the box takes the room of the block and is measured; the band fills it, one row of cells (or two) of equal height. */
  .fitbox.on {
    flex: 1;
    min-height: 0;
    min-width: 0;
    overflow: hidden;
  }
  /* Compact: in a dashboard block, the block is the frame. */
  :global(.band.indicateurs.compact) {
    height: 100%;
    grid-auto-rows: minmax(0, 1fr);
    overflow: hidden;
  }
  :global(.band.indicateurs.compact .tile[data-fit]) {
    height: 100%;
  }
  /* The figure takes the measured size, whole (never an ellipsis); the curve takes the measured box. */
  :global(.band.indicateurs.compact .tile[data-fit] .fig) {
    overflow: visible;
    font-size: inherit;
    line-height: 1.15;
    text-overflow: clip;
  }
  :global(.band.indicateurs.compact .tile[data-fit] .main) {
    flex: none;
  }
  :global(.band.indicateurs.compact .tile[data-fit] .draw),
  :global(.band.indicateurs.compact .tile[data-fit] .draw svg) {
    height: var(--fit-dh);
  }
  /* The tile's own rule fixes the svg at 48 px: in a block it follows the box the curve was given. */
  :global(.band.indicateurs.compact .tile[data-fit] .draw svg) {
    width: 100%;
  }
  :global(.band.indicateurs.compact .tile[data-fit] .draw) {
    flex: none;
    width: var(--fit-dw);
  }
  /* Beside the figure: the curve takes all the room it leaves (the measured width of the figure is below the estimate). */
  :global(.band.indicateurs.compact .tile[data-fit='right'] .draw) {
    flex: 1;
    min-width: var(--fit-dw);
    width: auto;
  }
  :global(.band.indicateurs.compact .tile[data-fit='below'] .row) {
    flex-direction: column;
    align-items: flex-start;
    justify-content: flex-start;
    gap: 0;
  }
  :global(.band.indicateurs.compact .tile[data-fit='none'] .row) {
    justify-content: center;
    text-align: center;
  }
  :global(.band.indicateurs.compact .tile) {
    padding: 0;
    border: 0;
    background: none;
  }
  /* Bare: the figure on one discreet line, no frame, no tile. */
  .bare {
    display: flex;
    flex-wrap: nowrap;
    overflow: visible;
    gap: 0;
    min-width: 0;
  }
  .ind {
    display: inline-flex;
    flex: 0 1 auto;
    align-items: center;
    min-width: 0;
    max-width: 100%;
    color: var(--text);
    text-decoration: none;
    white-space: normal;
  }
  .corps {
    display: flex;
    flex: 0 1 auto;
    flex-flow: row wrap;
    align-items: baseline;
    gap: 0 var(--s1);
    min-width: 0;
  }
  .ligne {
    display: flex;
    flex: 0 1 auto;
    flex-wrap: wrap;
    align-items: baseline;
    gap: 0 var(--s1);
    min-width: 0;
  }
  .valeur,
  .libelle,
  .detail,
  .tendance {
    font-size: var(--t1);
    line-height: 1.3;
  }
  .valeur {
    font-weight: 600;
    color: var(--text);
  }
  .libelle {
    min-width: 0;
    color: var(--muted);
  }
  /* The detail wraps inside the tile that carries the figure, it is never cut nor does it leave it. */
  .detail {
    color: var(--muted);
  }
  /* The word of the level leaves the eye (the shape before the value says it, and the tile has its own mark); it stays for the reader of the page. */
  .mot {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
  }
  .off .valeur,
  .off .libelle {
    color: var(--muted);
    opacity: 0.75;
  }
  .ind:hover {
    color: var(--accent);
  }
  .ok svg {
    color: var(--ok);
  }
  .warn svg {
    color: var(--warn);
  }
  .bad svg {
    color: var(--bad);
  }
  .mute svg {
    color: var(--muted);
  }
  svg {
    align-self: center;
  }
</style>
