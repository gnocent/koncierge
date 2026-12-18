<script lang="ts">
  // The strip of indicators (0.42): the tiles of the one band template (`Band`, `BandTile`), each a whole-tile link to the screen that
  // explains it. The level is said by `LevelMark` (shape) and the edge of the tile, the trend by an arrow with its word. An indicator
  // may carry its series over the period (`serie`, the shape of the `grid` route), drawn as a micro-curve (48 × 28) on the right.
  // `bare` keeps the old discreet line (no tile): a figure that a tile of the screen carries.
  import type { Snippet } from 'svelte';
  import { t } from '../../lib/i18n';
  import Spark from '../Spark.svelte';
  import Band from '../band/Band.svelte';
  import BandTile from '../band/BandTile.svelte';
  import CurveIcon from '../CurveIcon.svelte';
  import type { Picto } from '../../lib/pictos';
  import { tip } from '../../lib/tip';
  import type { Niveau } from '../../lib/frame.svelte';

  export type Indicateur = {
    id: string;
    valeur: string;
    libelle: string;
    tendance?: 'up' | 'down' | 'flat';
    serie?: { cells: (number | null)[]; from: number; step: number };
    niveau?: Niveau;
    /** What the figure counts, said in a bubble on hover and on focus (the detail that a v33 counter gave in its tooltip). */
    bulle?: string;
    /** The drawn icon of what is counted (the one a v33 block carried); its identifier is `<testid>-icon`. */
    picto?: Picto;
    /** A second, quieter line under the figure (what a v33 block said under it); its identifier is `<testid>-detail`, and a cut detail says its full text in its own bubble. */
    detail?: string;
    /** What follows the label on the first line (a gap to the usual, a pill): drawn by the screen, inside the link. */
    suite?: Snippet;
    href: string;
    testid: string;
    /** The identifier of the figure alone, when a spec reads it whole (the figure of a v33 counter kept its own). */
    valeurTestid?: string;
    /** The value is not known (collection absent or failed): the tile shows a dash, quieter, and `bulle` says why (a default reason if none). Never a zero. */
    indisponible?: boolean;
  };

  /** `bare`: the figure alone on one discreet line (value, label, detail), without frame, background, icon or curve; for a figure a tile of the screen carries (default: the tile). */
  let { items, testid = 'indicators', bare = false }: { items: Indicateur[]; testid?: string; bare?: boolean } = $props();
  // A label « name · what it adds » (« consumer groups · dont 4 à traiter ») keeps its name in the head of the tile and
  // gives the rest to the sub-line when the indicator has no detail of its own: the head of a 150 px tile cuts what is long.
  const cutLabel = (it: Indicateur): [string, string] => {
    const at = it.detail === undefined && !it.indisponible ? it.libelle.indexOf(' · ') : -1;
    return at > 0 ? [it.libelle.slice(0, at), it.libelle.slice(at + 3)] : [it.libelle, ''];
  };
  const ARROW = { up: '↑', down: '↓', flat: '→' };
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
<Band n={items.length || 1} role="navigation" label={t('frame.indicators.label')} {testid} class="indicateurs">
  {#each items as it (it.id)}
    {@const off = !!it.indisponible}
    {@const curve = !off && it.serie !== undefined && it.serie.cells.length > 1}
    {@const [name, rest] = cutLabel(it)}
    {#snippet label()}
      {#if it.picto}<CurveIcon name={it.picto} size={14} testid="{it.testid}-icon" />{/if}{name}
    {/snippet}
    {#snippet sub()}
      {#if it.tendance && !off}<span class="tendance" role="img" aria-label={t(`frame.trend.${it.tendance}`)}>{ARROW[it.tendance]}</span>{/if}
      {#if off}{it.bulle ?? t('frame.indicator.unavailable')}{:else if it.detail !== undefined}<span use:tip={it.detail}>{it.detail}</span>{:else if rest}<span use:tip={rest}>{rest}</span>{/if}
      {#if it.suite && !off}{@render it.suite()}{/if}
    {/snippet}
    {#snippet curveDraw()}
      <Spark cells={it.serie!.cells} from={it.serie!.from} step={it.serie!.step} w={48} h={28} testid="{it.testid}-serie" />
    {/snippet}
    <BandTile
      testid={it.testid}
      niveau={off ? undefined : it.niveau}
      state={off ? 'none' : undefined}
      value={it.valeur}
      valueTestid={it.valeurTestid}
      rowTitle={off ? undefined : it.bulle}
      valueTip={off ? undefined : it.bulle}
      subTitle={off ? (it.bulle ?? t('frame.indicator.unavailable')) : undefined}
      subTestid={it.detail !== undefined ? `${it.testid}-detail` : undefined}
      href={it.href}
      goLabel={it.libelle}
      {label}
      {sub}
      draw={curve ? curveDraw : undefined}
    />
  {/each}
</Band>
{/if}

<style>
  .tendance {
    font-size: var(--t2);
    color: var(--muted);
  }
  /* The band of tiles carries no margin of its own here: the screens space it (as the strip did). */
  :global(.band.indicateurs) {
    margin-bottom: 0;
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
