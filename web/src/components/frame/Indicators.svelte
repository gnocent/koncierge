<script lang="ts">
  // The strip of indicators: one line, each indicator a link to the screen that explains it. The level is said by a word and a shape
  // (as in `StatePill`), the trend by an arrow and a word, so that no color is alone to say it. An indicator may carry its
  // series over the period (`serie`, the shape of the `grid` route), drawn as a micro-curve after the value; the label has a line of its own under it and wraps (never cut), so that it reads whole from 1280 px.
  import type { Snippet } from 'svelte';
  import { t } from '../../lib/i18n';
  import Spark from '../Spark.svelte';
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
  const ARROW = { up: '↑', down: '↓', flat: '→' };
</script>

<nav class="indicateurs" class:bare aria-label={t('frame.indicators.label')} data-testid={testid}>
  {#each items as it (it.id)}
    <a class="ind {it.indisponible ? '' : (it.niveau ?? '')}" class:off={it.indisponible} href={it.href} data-testid={it.testid} data-niveau={it.indisponible ? undefined : it.niveau} data-indisponible={it.indisponible ? 'true' : undefined} use:tip={it.indisponible ? (it.bulle ?? t('frame.indicator.unavailable')) : it.bulle}>
      {#if it.picto && !bare}<CurveIcon name={it.picto} size={18} testid="{it.testid}-icon" />{/if}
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
          {#if it.serie && !bare && !it.indisponible && it.serie.cells.length > 1}
            <span class="serie"><Spark cells={it.serie.cells} from={it.serie.from} step={it.serie.step} w={40} h={14} testid="{it.testid}-serie" /></span>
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

<style>
  .indicateurs {
    display: flex;
    flex-wrap: nowrap;
    gap: var(--s2);
    overflow-x: auto;
  }
  .ind {
    display: inline-flex;
    flex: 1 1 0;
    align-items: center;
    gap: var(--s1);
    min-width: 0;
    /* Close gaps: with the right column open at 1280 px the six tiles are 150 px wide, and « Consommateurs » must fit on one line (a second line costs 16 px of height, and the 36th broker of the large cluster goes under the foot). */
    padding: var(--s2);
    border: 1px solid var(--border);
    border-radius: var(--r2);
    background: var(--chrome);
    color: var(--text);
    text-decoration: none;
    white-space: nowrap;
    container: ind / inline-size;
  }
  /* A narrow tile (six in the strip with the right column open at 1280 px): the state word leaves the eye, the shape before
     the value still says the level and the word stays for the reader of the page and in the text; what follows the label
     (a gauge) goes under it rather than cutting the label in the middle of a word. */
  @container ind (max-width: 170px) {
    .mot {
      position: absolute;
      width: 1px;
      height: 1px;
      overflow: hidden;
      clip-path: inset(50%);
    }
    .ligne + .ligne {
      flex-wrap: wrap;
      row-gap: 0;
    }
  }
  /* Bare: the figure on one discreet line, no frame, no size container (a container of inline size collapses in a shrinking box). */
  .bare {
    overflow: visible;
    gap: 0;
    min-width: 0;
  }
  .bare .ind {
    flex: 0 1 auto;
    padding: 0;
    border: 0;
    background: none;
    container-type: normal;
    min-width: 0;
    max-width: 100%;
    white-space: normal;
  }
  .bare .corps {
    flex: 0 1 auto;
    flex-direction: row;
    flex-wrap: wrap;
    align-items: baseline;
    gap: 0 var(--s1);
    min-width: 0;
  }
  .bare .ligne {
    flex: 0 1 auto;
    flex-wrap: wrap;
    gap: 0 var(--s1);
  }
  .bare .valeur,
  .bare .libelle,
  .bare .detail,
  .bare .tendance {
    font-size: var(--t1);
    line-height: 1.3;
  }
  .bare .valeur {
    color: var(--text);
  }
  .bare .libelle {
    overflow-wrap: normal;
    hyphens: none;
  }
  /* The detail wraps inside the tile that carries the figure, it is never cut nor does it leave it. */
  .bare .detail {
    overflow: visible;
    white-space: normal;
  }
  /* The word of the level leaves the eye (the shape before the value says it, and the tile has its own mark); it stays for the reader of the page. */
  .bare .mot {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
  }
  .off {
    border-style: dashed;
  }
  .off .valeur,
  .off .libelle {
    color: var(--muted);
    opacity: 0.75;
  }
  .ind:hover {
    border-color: var(--accent);
  }
  .corps {
    display: flex;
    flex: 1 1 0;
    flex-direction: column;
    min-width: 0;
  }
  .ligne {
    display: flex;
    align-items: baseline;
    gap: var(--s2);
    min-width: 0;
  }
  .detail {
    overflow: hidden;
    text-overflow: ellipsis;
    font-size: var(--t1);
    color: var(--muted);
  }
  .valeur {
    font-size: var(--t4);
    font-weight: 600;
  }
  .libelle {
    min-width: 0;
    white-space: normal;
    overflow-wrap: anywhere;
    hyphens: auto;
    font-size: var(--t2);
    line-height: 1.2;
    color: var(--muted);
  }
  .tendance {
    font-size: var(--t3);
  }
  .serie {
    flex: none;
    align-self: center;
  }
  .mot {
    font-size: var(--t1);
    font-weight: 600;
  }
  .ok svg,
  .ok .mot {
    color: var(--ok);
  }
  .warn svg,
  .warn .mot {
    color: var(--warn);
  }
  .bad svg,
  .bad .mot {
    color: var(--bad);
  }
  .mute svg,
  .mute .mot {
    color: var(--muted);
  }
  svg {
    align-self: center;
  }
</style>
