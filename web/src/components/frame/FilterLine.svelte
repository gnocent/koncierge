<script lang="ts">
  // The line « Filtrer »: the active filters as tokens that a click removes, and the button of the drawer (`FilterDrawer`) that holds the choices.
  import type { Snippet } from 'svelte';
  import { t } from '../../lib/i18n';
  import FilterDrawer, { type Groupe } from './FilterDrawer.svelte';

  let {
    groupes,
    actifs,
    onchange,
    testids,
    libre,
    children,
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
  } = $props();

  let ouvert = $state(false);
  let bouton = $state<HTMLButtonElement | null>(null);

  const jetons = $derived(
    groupes.flatMap((g) => g.options.filter((o) => actifs.includes(`${g.id}:${o.id}`)).map((o) => ({ k: `${g.id}:${o.id}`, titre: o.titre }))),
  );
</script>

<div class="filtre" data-testid="filter-line">
  <span class="mot">{t('frame.filter')}</span>
  {#each jetons as j (j.k)}
    <button type="button" class="jeton" title={t('frame.filter.remove')} aria-label="{t('frame.filter.remove')} : {j.titre}" onclick={() => onchange(actifs.filter((a) => a !== j.k))} data-testid={testids ? `${testids[j.k]}-retirer` : undefined}>{j.titre} ✕</button>
  {:else}
    <span class="mot">{t('frame.filter.none')}</span>
  {/each}
  <button type="button" class="tiroir-btn" bind:this={bouton} aria-expanded={ouvert} aria-haspopup="dialog" title={t('frame.filter.open')} onclick={() => (ouvert = !ouvert)} data-testid="filter-drawer-open">{t('frame.filter.drawer')} ▾</button>
</div>
<FilterDrawer {groupes} {actifs} {onchange} {ouvert} onclose={() => (ouvert = false)} {testids} {libre} retour={bouton}>{@render children?.()}</FilterDrawer>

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
</style>
