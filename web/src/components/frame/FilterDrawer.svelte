<script lang="ts">
  import { menuOuvert } from '../../lib/menu';
  // The drawer of the filters, on the right: one block of toggles per group (a finite choice is never a drop-down list), « Tout effacer »,
  // and an optional free text field. Escape closes it and the focus goes back to the button that opened it (`retour`).
  import { tick, type Snippet } from 'svelte';
  import { t } from '../../lib/i18n';

  export type Groupe = { id: string; titre: string; options: { id: string; titre: string; desactive?: boolean }[] };

  let {
    groupes,
    actifs,
    onchange,
    ouvert,
    onclose,
    testids,
    libre,
    retour,
    children,
  }: {
    groupes: Groupe[];
    /** The active options, written `groupe:option`. */
    actifs: string[];
    onchange: (actifs: string[]) => void;
    ouvert: boolean;
    onclose: () => void;
    /** A `data-testid` per option, keyed `groupe:option` (keeps the identifiers of the v33). */
    testids?: Record<string, string>;
    /** An optional free text field. */
    libre?: { titre: string; valeur: string; onchange: (valeur: string) => void; testid?: string };
    /** The element that gets the focus back on closing. */
    retour?: HTMLElement | null;
    /** Further controls of the screen (a threshold on a scale of notches), after the blocks. */
    children?: Snippet;
  } = $props();

  let panel = $state<HTMLElement | null>(null);

  const key = (g: Groupe, o: { id: string }) => `${g.id}:${o.id}`;
  function toggle(k: string) {
    onchange(actifs.includes(k) ? actifs.filter((a) => a !== k) : [...actifs, k]);
  }
  function close() {
    onclose();
    void tick().then(() => retour?.focus());
  }
  // On the window, so that Escape closes the drawer whatever holds the focus while it is open.
  function keydown(e: KeyboardEvent) {
    if (ouvert && e.key === 'Escape' && !menuOuvert()) {
      e.stopPropagation();
      close();
    }
  }
  $effect(() => {
    if (ouvert) void tick().then(() => panel?.querySelector<HTMLElement>('button, input')?.focus());
  });
</script>

<svelte:window onkeydown={keydown} />

{#if ouvert}
  <div class="tiroir" role="dialog" aria-label={t('frame.filter.drawer')} tabindex="-1" bind:this={panel} data-testid="filter-drawer">
    <div class="tete">
      <b>{t('frame.filter.drawer')}</b>
      <button type="button" class="discret" onclick={close} data-testid="filter-drawer-close">{t('frame.filter.close')}</button>
    </div>
    {#each groupes as g (g.id)}
      <div class="groupe" role="group" aria-label={g.titre}>
        <span class="titre">{g.titre}</span>
        <div class="blocs">
          {#each g.options as o (o.id)}
            <button
              type="button"
              class="bloc"
              aria-pressed={actifs.includes(key(g, o))}
              disabled={o.desactive}
              onclick={() => toggle(key(g, o))}
              data-testid={testids?.[key(g, o)]}>{o.titre}</button>
          {/each}
        </div>
      </div>
    {/each}
    {@render children?.()}
    {#if libre}
      <label class="groupe">
        <span class="titre">{libre.titre}</span>
        <input type="text" value={libre.valeur} oninput={(e) => libre.onchange(e.currentTarget.value)} data-testid={libre.testid} />
      </label>
    {/if}
    <button type="button" class="discret" disabled={actifs.length === 0 && !libre?.valeur} onclick={() => { onchange([]); libre?.onchange(''); }} data-testid="filter-clear">{t('frame.filter.clear')}</button>
  </div>
{/if}

<style>
  .tiroir {
    position: fixed;
    top: var(--sticky-top);
    right: 0;
    bottom: var(--foot-h, 0px);
    z-index: 30;
    box-sizing: border-box;
    width: 320px;
    max-width: 100%;
    padding: var(--s4);
    overflow: auto;
    display: flex;
    flex-direction: column;
    gap: var(--s4);
    border-left: 1px solid var(--border);
    background: var(--surface);
    box-shadow: -4px 0 16px var(--layer);
    font-size: var(--t2);
  }
  .tete {
    display: flex;
    align-items: center;
    justify-content: space-between;
    font-size: var(--t3);
  }
  .groupe {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
  }
  .titre {
    color: var(--muted);
    font-size: var(--t1);
    font-weight: 600;
  }
  .blocs {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s2);
  }
  .bloc {
    padding: var(--s1) var(--s3);
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
    background: var(--surface);
    box-shadow: none;
    font-family: inherit;
    font-size: var(--t2);
    color: var(--text);
    cursor: pointer;
  }
  .bloc[aria-pressed='true'] {
    border-color: var(--accent);
    background: var(--accent-soft);
    color: var(--accent);
    font-weight: 600;
  }
  .bloc[aria-pressed='true']::before {
    content: '✓ ';
  }
  .discret {
    align-self: flex-start;
    padding: var(--s1) var(--s2);
    border: none;
    background: none;
    box-shadow: none;
    font-family: inherit;
    font-size: var(--t2);
    color: var(--accent);
    cursor: pointer;
  }
  .discret:disabled {
    color: var(--muted);
    cursor: default;
  }
  input {
    padding: var(--s1) var(--s2);
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
    font-family: inherit;
    font-size: var(--t2);
  }
</style>
