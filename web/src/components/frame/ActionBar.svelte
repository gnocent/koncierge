<script lang="ts">
  // The actions of a screen, in one bar: the buttons of the screen, then the components that own a panel (export, photo, acts of an object),
  // then the dangerous ones after a separator, in red. One primary action at most. A label is whole where the row has room for it: the screen says
  // the length it is cut at, 20 characters at the least, and a cut one is said whole in a bubble; a closed action stays in place, grey, and says why.
  // The bar wraps when the width is short, never folds into a menu.
  import { getContext, type Snippet } from 'svelte';
  import { popOut } from '../../lib/popOut';
  import { BAR_CUT, NAME_MAX, type BarCut } from '../../lib/frame.svelte';
  import { t } from '../../lib/i18n';
  import { tip } from '../../lib/tip';
  import CurveIcon from '../CurveIcon.svelte';
  import Icon from '../Icon.svelte';
  import type { Picto } from '../../lib/pictos';

  export type ActionItem = {
    id: string;
    libelle: string;
    /** The short label shown when `libelle` is long; `libelle` then goes in the bubble. */
    court?: string;
    /** The short label taken only where the row has no room for `libelle`. */
    repli?: string;
    primaire?: boolean;
    danger?: boolean;
    presse?: boolean;
    /** Why the action is closed; its presence greys the button. */
    ferme?: string;
    onclick?: () => void;
    href?: string;
    testid: string;
    /** The name of a pictogram of `Icon`, drawn before the label. */
    icone?: string;
    /** An illustrated pictogram (in colours) instead of a line icon, with the identifier of its drawing. */
    picto?: { name: Picto; testid: string };
    /** The button writes nothing by itself: it opens the choice of these, one line each. */
    choix?: ActionItem[];
    /** On a line of a choice: what it does, under its name (a closed line says why instead). */
    phrase?: string;
  };

  let { items, children }: { items: ActionItem[]; children?: Snippet } = $props();

  const barCut = getContext<BarCut | undefined>(BAR_CUT);
  const cut = (s: string) => {
    const max = barCut?.max ?? NAME_MAX;
    return s.length > max ? `${s.slice(0, max - 1)}…` : s;
  };
  const short = (i: ActionItem) => i.court ?? (i.repli && i.libelle.length > (barCut?.max ?? NAME_MAX) ? i.repli : undefined);
  const shown = (i: ActionItem) => cut(short(i) ?? i.libelle);
  const bubble = (i: ActionItem) => (i.ferme ? `${i.libelle} : ${i.ferme}` : short(i) || i.libelle.length > NAME_MAX ? i.libelle : undefined);

  const normal = $derived(items.filter((i) => !i.danger));
  const dangerous = $derived(items.filter((i) => i.danger));
  // Only the first primary counts.
  const primary = $derived(items.find((i) => i.primaire && !i.danger)?.id);

  function activate(e: MouseEvent, i: ActionItem) {
    if (i.ferme) {
      e.preventDefault();
      return;
    }
    i.onclick?.();
  }

  // The choice of a button, one at a time: it hangs under its button, takes the focus, and gives it back to the button when it shuts.
  let open = $state<string | null>(null);
  let anchor: HTMLElement | null = null;
  function toggle(e: MouseEvent, i: ActionItem) {
    anchor = e.currentTarget as HTMLElement;
    open = open === i.id || i.ferme ? null : i.id;
  }
  function hang(node: HTMLElement) {
    const out = popOut(node, anchor!, {});
    node.querySelector<HTMLElement>('[role="menuitem"]')?.focus();
    return out;
  }
  function shut() {
    open = null;
    anchor?.focus();
  }
  function left(e: FocusEvent) {
    const to = e.relatedTarget as Node | null;
    if (to !== anchor && !(e.currentTarget as HTMLElement).contains(to)) open = null;
  }
  function outside(e: MouseEvent) {
    if (open && !anchor?.contains(e.target as Node) && !(e.target as HTMLElement).closest('[role="menu"]')) open = null;
  }
  function menuKeys(e: KeyboardEvent) {
    // Nothing of the menu reaches the bar.
    e.stopPropagation();
    if (e.key === 'Escape') {
      e.preventDefault();
      return shut();
    }
    const all = [...(e.currentTarget as HTMLElement).querySelectorAll<HTMLElement>('[role="menuitem"]')];
    const at = all.indexOf(e.target as HTMLElement);
    const to = e.key === 'ArrowDown' ? at + 1 : e.key === 'ArrowUp' ? at - 1 : e.key === 'Home' ? 0 : e.key === 'End' ? -1 : null;
    if (to === null) return;
    e.preventDefault();
    all[(to + all.length) % all.length]?.focus();
  }
  function pick(e: MouseEvent, c: ActionItem) {
    if (c.ferme) return;
    shut();
    activate(e, c);
  }

  // Arrows move the focus along the bar, like a toolbar; Tab still crosses every control.
  function keys(e: KeyboardEvent) {
    const dir = e.key === 'ArrowRight' || e.key === 'ArrowDown' ? 1 : e.key === 'ArrowLeft' || e.key === 'ArrowUp' ? -1 : 0;
    if (!dir || (e.target as HTMLElement).closest('input, select, textarea, [role="dialog"]')) return;
    const all = [...e.currentTarget instanceof HTMLElement ? e.currentTarget.querySelectorAll<HTMLElement>('button, a[href]') : []].filter((el) => !el.closest('[hidden], [role="dialog"]') && el.getClientRects().length);
    const at = all.indexOf(e.target as HTMLElement);
    if (at < 0) return;
    e.preventDefault();
    all[(at + dir + all.length) % all.length].focus();
  }
</script>

{#snippet one(i: ActionItem)}
  {#if i.choix}
    <button
      type="button"
      class="act"
      class:danger={i.danger}
      class:closed={!!i.ferme}
      aria-disabled={i.ferme ? 'true' : undefined}
      aria-haspopup="menu"
      aria-expanded={open === i.id}
      aria-pressed={i.presse}
      use:tip={bubble(i)}
      data-testid={i.testid}
      onclick={(e) => toggle(e, i)}
    >{#if i.icone}<Icon name={i.icone} size={14} /> {/if}{shown(i)}</button>
    {#if open === i.id}
      <div class="choix" role="menu" tabindex="-1" aria-label={i.libelle} use:hang onkeydown={menuKeys} onfocusout={left}>
        {#each i.choix as c (c.id)}
          <button type="button" role="menuitem" class="ligne" class:closed={!!c.ferme} class:danger={i.danger} aria-disabled={c.ferme ? 'true' : undefined} aria-current={c.presse ? 'true' : undefined} data-testid={c.testid} onclick={(e) => pick(e, c)}>
            <span class="nom">{c.libelle}</span>
            <span class="phrase">{c.ferme ?? c.phrase}</span>
          </button>
        {/each}
      </div>
    {/if}
  {:else if i.href && !i.ferme}
    <a class="act" class:primary={i.id === primary} class:danger={i.danger} href={i.href} aria-current={i.presse ? "true" : undefined} use:tip={bubble(i)} data-testid={i.testid} onclick={(e) => activate(e, i)}>{#if i.picto}<CurveIcon name={i.picto.name} size={14} testid={i.picto.testid} /> {:else if i.icone}<Icon name={i.icone} size={14} /> {/if}{shown(i)}</a>
  {:else}
    <button
      type="button"
      class="act"
      class:primary={i.id === primary}
      class:danger={i.danger}
      class:closed={!!i.ferme}
      aria-disabled={i.ferme ? 'true' : undefined}
      aria-pressed={i.presse}
      aria-label={short(i) || i.libelle.length > NAME_MAX ? i.libelle : undefined}
      use:tip={bubble(i)}
      data-testid={i.testid}
      onclick={(e) => activate(e, i)}
    >{#if i.picto}<CurveIcon name={i.picto.name} size={14} testid={i.picto.testid} /> {:else if i.icone}<Icon name={i.icone} size={14} /> {/if}{shown(i)}</button>
  {/if}
{/snippet}

<svelte:window onclick={outside} />

<!-- svelte-ignore a11y_interactive_supports_focus -->
<div class="bar" role="toolbar" aria-label={t('frame.actions.label')} tabindex="-1" onkeydown={keys} data-testid="action-bar">
  {#each normal as i (i.id)}
    {@render one(i)}
  {/each}
  {@render children?.()}
  {#if dangerous.length}
    <span class="sep" role="separator" aria-orientation="vertical"></span>
    {#each dangerous as i (i.id)}
      {@render one(i)}
    {/each}
  {/if}
</div>

<style>
  .bar {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s2);
  }
  .act {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    white-space: nowrap;
    text-decoration: none;
  }
  .act:focus-visible {
    outline: 2px solid var(--accent-ring);
    outline-offset: 1px;
  }
  .choix {
    position: fixed;
    margin: 0;
    z-index: 30;
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    width: 20rem;
    max-width: 90vw;
    padding: var(--s1);
    overflow-y: auto;
    color: var(--text);
    background: var(--surface);
    border: 1px solid var(--border-strong);
    border-radius: var(--r2);
    box-shadow: var(--shadow-3);
  }
  .ligne {
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    padding: var(--s2);
    border: 0;
    border-radius: var(--r1);
    background: none;
    box-shadow: none;
    text-align: left;
    white-space: normal;
    font-family: inherit;
    font-size: var(--t2);
    cursor: pointer;
  }
  .ligne:hover,
  .ligne:focus-visible,
  .ligne[aria-current] {
    background: var(--accent-soft);
  }
  .nom {
    color: var(--text);
    font-weight: 600;
  }
  .ligne.danger .nom {
    color: var(--bad-ink);
  }
  .phrase {
    color: var(--muted);
    font-size: var(--t1);
    font-weight: 400;
  }
  .ligne.closed {
    cursor: default;
  }
  .ligne.closed .nom {
    color: var(--muted);
  }
  .sep {
    align-self: stretch;
    width: 1px;
    margin: 0 var(--s1);
    background: var(--border-strong);
  }
</style>
