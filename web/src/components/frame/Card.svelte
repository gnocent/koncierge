<script lang="ts">
  // The card of a screen (v0.59): on its head the title on the left and the filter on the right, or a whole row of `outils`; on its foot the
  // filters with what each one counts, then the legend (the signs that lack room are left out); and between them the content, which takes the height that is left and scrolls inside the card (rule 5 of the charter). In a `Screen` that holds in the
  // window (`tient`) the last card takes the rest of it; elsewhere it is as tall as its content.
  import { setContext, type Snippet } from 'svelte';
  import { t } from '../../lib/i18n';
  import { SLIGHT } from '../../lib/scrollFade';

  let {
    testid,
    titre,
    filtre,
    outils,
    legende,
    filtres,
    onfiltre,
    apres,
    plein = false,
    children,
  }: {
    testid: string;
    titre?: string;
    filtre?: Snippet;
    /** The whole head, in place of the title and the filter. */
    outils?: Snippet;
    /** `ton`: a sign that says something is wrong; only then does its text take a colour. */
    legende?: { signe: Snippet; texte: string; ton?: 'bad'; testid?: string }[];
    /** At the left of the foot; one that counts nothing is not given, unless it is on. */
    filtres?: { id: string; texte: string; compte: string; signe?: Snippet; on: boolean; testid: string; bulle?: string }[];
    onfiltre?: (id: string) => void;
    /** At the right of the line of the legend: a link to elsewhere. */
    apres?: Snippet;
    /** A drawing that keeps its own margins: the card adds none around it. */
    plein?: boolean;
    children: Snippet;
  } = $props();

  // The place of the head where a table of the content puts its choice of columns, before the filter.
  let columns = $state<HTMLElement | null>(null);
  setContext('card-columns', {
    get host() {
      return columns;
    },
  });

  let corps = $state<HTMLDivElement | null>(null);
  // Only a content that really scrolls is a stop of the keyboard.
  let defile = $state(false);
  // For a few pixels it scrolls without a bar.
  let leger = $state(false);
  $effect(() => {
    const el = corps;
    if (!el) return;
    let frame = 0;
    const size = new ResizeObserver(later);
    function later() {
      if (!frame) frame = requestAnimationFrame(check);
    }
    function check() {
      frame = 0;
      // Observing an element already observed does nothing.
      for (const c of el!.children) size.observe(c);
      defile = el!.scrollHeight > el!.clientHeight + 1 || el!.scrollWidth > el!.clientWidth + 1;
      leger = el!.scrollHeight - el!.clientHeight <= SLIGHT && el!.scrollWidth - el!.clientWidth <= SLIGHT;
    }
    size.observe(el);
    const content = new MutationObserver(later);
    content.observe(el, { childList: true, subtree: true, characterData: true, attributes: true });
    later();
    return () => {
      if (frame) cancelAnimationFrame(frame);
      size.disconnect();
      content.disconnect();
    };
  });
</script>

<section class="carte" data-testid={testid}>
  {#if outils}
    <div class="tete">{@render outils()}<span class="columns after" bind:this={columns}></span></div>
  {:else if titre || filtre}
    <div class="tete">
      {#if titre}<h2 title={titre}>{titre}</h2>{/if}
      <span class="columns" bind:this={columns}></span>
      {#if filtre}<div class="filtre">{@render filtre()}</div>{/if}
    </div>
  {/if}
  <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
  <div class="dedans" class:plein class:leger bind:this={corps} tabindex={defile ? 0 : undefined} role={defile && titre ? 'region' : undefined} aria-label={defile && titre ? titre : undefined}>
    {@render children()}
  </div>
  {#snippet signs()}
    <ul class="legende">
      {#each legende ?? [] as l (l.texte)}
        <li><span class="signe" aria-hidden="true">{@render l.signe()}</span><span class="texte {l.ton ?? ''}" title={l.texte} data-testid={l.testid}>{l.texte}</span></li>
      {/each}
    </ul>
  {/snippet}
  {#if apres || filtres?.length}
    <div class="pied" class:filtree={!!filtres?.length}>
      {#if filtres?.length}
        <div class="filtres" data-anchor="etats" role="group" aria-label={t('frame.card.filters')}>
          {#each filtres as f (f.id)}
            <button type="button" aria-pressed={f.on} title={f.bulle} onclick={() => onfiltre?.(f.id)} data-testid={f.testid}>
              {#if f.signe}<span class="signe" aria-hidden="true">{@render f.signe()}</span>{/if}{f.texte} <b>{f.compte}</b>
            </button>
          {/each}
        </div>
      {/if}
      {#if legende?.length}{@render signs()}{/if}
      {#if apres}<span class="apres">{@render apres()}</span>{/if}
    </div>
  {:else if legende?.length}
    {@render signs()}
  {/if}
</section>

<style>
  .carte {
    display: flex;
    flex-direction: column;
    min-width: 0;
    min-height: 0;
    background: var(--surface);
    border: 1px solid var(--border);
    border-radius: var(--r2);
    box-shadow: var(--shadow);
  }
  /* The card of a table ends after its last row, wherever the screen would stretch it; a long table scrolls inside. */
  .carte:has(:global([data-table])) {
    max-height: max-content;
  }
  .tete {
    display: flex;
    align-items: center;
    gap: var(--s3);
    min-width: 0;
    padding: var(--s2) var(--s3) 0;
  }
  h2 {
    flex: 0 1 auto;
    min-width: 0;
    margin: 0;
    overflow: hidden;
    white-space: nowrap;
    text-overflow: ellipsis;
    font-size: var(--t3);
    font-weight: 600;
  }
  /* Beside a filter a short title stays whole: it is cut only past 45 % of the head. */
  .tete:has(.filtre) h2 {
    flex-shrink: 0;
    max-width: 45%;
  }
  .filtre {
    display: flex;
    flex: 0 1 auto;
    justify-content: flex-end;
    /* The title gives way first: the filter keeps room for its field. */
    min-width: min(11rem, 55%);
    margin-left: auto;
  }
  .columns {
    flex: none;
    margin-left: auto;
  }
  .columns:empty {
    display: none;
  }
  .columns.after,
  .columns:not(:empty) + .filtre {
    margin-left: 0;
  }
  .dedans {
    flex: 1 1 auto;
    min-height: 0;
    overflow: auto;
    padding: var(--s2) var(--s3) var(--s3);
  }
  .dedans.plein {
    padding: 0;
  }
  .dedans.leger {
    scrollbar-width: none;
  }
  .legende {
    display: flex;
    gap: var(--s4);
    min-width: 0;
    margin: 0;
    padding: var(--s2) var(--s3);
    border-top: 1px solid var(--border);
    list-style: none;
    font-size: var(--t1);
    color: var(--muted);
  }
  .pied {
    display: flex;
    align-items: center;
    min-width: 0;
    border-top: 1px solid var(--border);
  }
  .pied .legende {
    flex: 1 1 auto;
    border-top: none;
  }
  .filtres {
    display: flex;
    flex: 0 1 auto;
    flex-wrap: wrap;
    gap: var(--s2);
    max-width: 100%;
    padding: var(--s2) var(--s3);
  }
  .filtres button {
    display: inline-flex;
    align-items: center;
    gap: var(--s2);
    min-height: 24px;
    padding: 0 var(--s3);
    border: 1px solid var(--border-strong);
    border-radius: var(--r2);
    background: var(--surface);
    color: var(--text);
    font-size: var(--t2);
  }
  .filtres button:hover {
    border-color: var(--accent);
  }
  .filtres button[aria-pressed='true'] {
    border-color: var(--accent);
    background: var(--accent-soft);
  }
  .filtres b {
    font-weight: 600;
    font-variant-numeric: tabular-nums;
  }
  /* Beside the filters, on one line: a sign that lacks room goes to a second line, which is not shown. */
  .filtree .legende {
    flex: 1 1 0;
    flex-wrap: wrap;
    justify-content: flex-end;
    height: calc(1.5em + 2 * var(--s2));
    row-gap: var(--s3);
    overflow: hidden;
  }
  /* The filters, the signs and what follows them do not all hold on one line of a narrow window: the last goes under. */
  .filtree:has(.apres) {
    flex-wrap: wrap;
  }
  .apres {
    flex: none;
    margin-left: auto;
    padding: var(--s2) var(--s3);
    font-size: var(--t1);
    white-space: nowrap;
  }
  li {
    display: flex;
    align-items: center;
    gap: var(--s1);
    min-width: 0;
  }
  .signe {
    display: inline-flex;
    flex: none;
  }
  .texte {
    overflow: hidden;
    white-space: nowrap;
    text-overflow: ellipsis;
  }
  .texte.bad {
    font-weight: 600;
    color: var(--bad-ink);
  }
  @media (max-width: 700px) {
    /* The title keeps its line, the filter goes under it. */
    .tete:has(.filtre) {
      flex-wrap: wrap;
      row-gap: var(--s1);
    }
    .tete:has(.filtre) h2 {
      flex: 1 1 60%;
      max-width: 100%;
    }
    .filtre {
      flex: 1 1 100%;
      justify-content: flex-start;
      margin-left: 0;
    }
    .pied {
      flex-wrap: wrap;
    }
    .legende {
      flex-wrap: wrap;
      row-gap: var(--s1);
    }
    .filtree .legende {
      flex: 1 1 100%;
      justify-content: flex-start;
      height: auto;
      row-gap: var(--s1);
    }
    .texte {
      white-space: normal;
    }
  }
</style>
