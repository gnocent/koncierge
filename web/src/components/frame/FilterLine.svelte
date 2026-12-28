<script lang="ts">
  // The line « Filtrer »: the active filters as tokens that a click removes, and the button of the drawer (`FilterDrawer`) that holds the choices.
  // `compact` (v0.59): a short field for the head of a card, that neither grows nor wraps: the tokens sit inside it, the free text is typed
  // in it, the button of the drawer is joined to it.
  import type { Snippet } from 'svelte';
  import { t } from '../../lib/i18n';
  import { tip } from '../../lib/tip';
  import FilterDrawer, { type Groupe } from './FilterDrawer.svelte';

  let {
    groupes,
    actifs,
    onchange,
    testids,
    libre,
    children,
    compact = false,
    resume,
    dits = [],
  }: {
    groupes: Groupe[];
    /** The active options, written `groupe:option`. */
    actifs: string[];
    onchange: (actifs: string[]) => void;
    /** A `data-testid` per option, keyed `groupe:option`. */
    testids?: Record<string, string>;
    libre?: { titre: string; valeur: string; onchange: (valeur: string) => void; testid?: string };
    /** Further controls of the screen, shown in the drawer. */
    children?: Snippet;
    compact?: boolean;
    /** `compact` only: one short word in place of the field and its tokens, which opens the drawer. */
    resume?: string;
    /** The groups whose choice the title says already: pressed in the drawer, not said again as a token. */
    dits?: string[];
  } = $props();

  let ouvert = $state(false);
  let bouton = $state<HTMLButtonElement | null>(null);

  const jetons = $derived(
    groupes.filter((g) => !dits.includes(g.id)).flatMap((g) => g.options.filter((o) => actifs.includes(`${g.id}:${o.id}`)).map((o) => ({ k: `${g.id}:${o.id}`, titre: o.titre }))),
  );
</script>

{#if compact && resume !== undefined}
<div class="champ brief" data-testid="filter-line">
  <button type="button" class="resume" bind:this={bouton} aria-expanded={ouvert} aria-haspopup="dialog" onclick={() => (ouvert = !ouvert)} data-testid="filter-drawer-open">{resume} <span aria-hidden="true">▾</span></button>
</div>
{:else if compact}
<div class="champ" data-testid="filter-line">
  {#if jetons.length}
    <span class="jetons">
      {#each jetons as j (j.k)}
        <button type="button" class="jeton" use:tip={j.titre} aria-label="{t('frame.filter.remove')} : {j.titre}" onclick={() => onchange(actifs.filter((a) => a !== j.k))} data-testid={testids ? `${testids[j.k]}-retirer` : undefined}><span class="nom">{j.titre}</span><span aria-hidden="true">✕</span></button>
      {/each}
    </span>
  {/if}
  {#if libre}
    <input type="text" aria-label={libre.titre} placeholder={libre.titre} value={libre.valeur} oninput={(e) => libre.onchange(e.currentTarget.value)} data-testid={libre.testid} />
  {:else}
    <span class="mot vide">{jetons.length ? '' : `${t('frame.filter')}…`}</span>
  {/if}
  {#if groupes.length || children}<button type="button" class="tiroir-btn" bind:this={bouton} aria-expanded={ouvert} aria-haspopup="dialog" aria-label={t('frame.filter.open')} title={t('frame.filter.open')} onclick={() => (ouvert = !ouvert)} data-testid="filter-drawer-open">▾</button>{/if}
</div>
{:else}
<div class="filtre" data-testid="filter-line">
  <span class="mot">{t('frame.filter')}</span>
  {#each jetons as j (j.k)}
    <button type="button" class="jeton" title={t('frame.filter.remove')} aria-label="{t('frame.filter.remove')} : {j.titre}" onclick={() => onchange(actifs.filter((a) => a !== j.k))} data-testid={testids ? `${testids[j.k]}-retirer` : undefined}>{j.titre} ✕</button>
  {:else}
    <span class="mot">{t('frame.filter.none')}</span>
  {/each}
  <button type="button" class="tiroir-btn" bind:this={bouton} aria-expanded={ouvert} aria-haspopup="dialog" title={t('frame.filter.open')} onclick={() => (ouvert = !ouvert)} data-testid="filter-drawer-open">{t('frame.filter.drawer')} ▾</button>
</div>
{/if}
<FilterDrawer {groupes} {actifs} {onchange} {ouvert} onclose={() => (ouvert = false)} {testids} {libre} libreAilleurs={compact} retour={bouton}>{@render children?.()}</FilterDrawer>

<style>
  .filtre {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s2);
    font-size: var(--t2);
  }
  .mot {
    color: var(--muted);
  }
  .jeton {
    padding: 0 var(--s2);
    border: 1px solid var(--accent);
    border-radius: 999px;
    background: var(--accent-soft);
    box-shadow: none;
    font-family: inherit;
    font-size: var(--t1);
    font-weight: 600;
    color: var(--accent);
    cursor: pointer;
  }
  .tiroir-btn {
    margin-left: auto;
    padding: var(--s1) var(--s2);
    border: none;
    background: none;
    box-shadow: none;
    font-family: inherit;
    font-size: var(--t2);
    color: var(--accent);
    cursor: pointer;
  }
  .champ {
    display: flex;
    align-items: center;
    gap: var(--s2);
    box-sizing: border-box;
    width: 330px;
    max-width: 100%;
    height: 30px;
    min-width: 0;
    padding-left: var(--s2);
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
    background: var(--surface);
    font-size: var(--t2);
  }
  .champ.brief {
    width: auto;
    padding: 0;
  }
  .resume {
    height: 100%;
    padding: 0 var(--s3);
    border: none;
    background: none;
    box-shadow: none;
    font-family: inherit;
    font-size: var(--t2);
    color: var(--muted);
    white-space: nowrap;
    cursor: pointer;
  }
  .champ:focus-within {
    outline: 2px solid var(--accent-ring);
  }
  /* The tokens scroll inside the field: it never grows. */
  .jetons {
    display: flex;
    flex: 0 1 auto;
    gap: var(--s1);
    min-width: 0;
    overflow-x: auto;
    scrollbar-width: none;
  }
  .champ .jeton {
    display: inline-flex;
    flex: 0 1 auto;
    min-width: 3.5rem;
    align-items: center;
    gap: var(--s1);
    max-width: 10rem;
    line-height: 20px;
  }
  .nom {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .champ input,
  .vide {
    flex: 1 1 6rem;
    width: 0;
    min-width: 6rem;
  }
  .champ input {
    height: 100%;
    padding: 0;
    border: none;
    outline: none;
    background: none;
    box-shadow: none;
    font-family: inherit;
    font-size: var(--t2);
    color: var(--text);
  }
  /* Beside tokens the empty word only fills: its width goes to them in a narrow field. */
  .jetons ~ .vide {
    min-width: 0;
    flex-basis: 0;
  }
  /* Beside tokens the field keeps enough to type in: their names shorten first, the bubble says them whole. */
  .champ .jetons ~ input {
    flex-basis: 4.5rem;
    min-width: 4.5rem;
  }
  .champ .tiroir-btn {
    flex: none;
    align-self: stretch;
    margin-left: 0;
    border-left: 1px solid var(--border-strong);
  }
</style>
