<script lang="ts">
  // The actions of a screen, in one bar: the buttons of the screen, then the components that own a panel (export, photo, acts of an object),
  // then the dangerous ones after a separator, in red. One primary action at most. A label past 20 characters is cut and said whole in a bubble;
  // a closed action stays in place, grey, and says why. The bar wraps when the width is short, never folds into a menu.
  import type { Snippet } from 'svelte';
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
  };

  let { items, children }: { items: ActionItem[]; children?: Snippet } = $props();

  const MAX = 20;
  const cut = (s: string) => (s.length > MAX ? `${s.slice(0, MAX - 1)}…` : s);
  const shown = (i: ActionItem) => cut(i.court ?? i.libelle);
  const bubble = (i: ActionItem) => (i.ferme ? `${i.libelle} : ${i.ferme}` : i.court || i.libelle.length > MAX ? i.libelle : undefined);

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
  {#if i.href && !i.ferme}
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
      aria-label={i.court || i.libelle.length > MAX ? i.libelle : undefined}
      use:tip={bubble(i)}
      data-testid={i.testid}
      onclick={(e) => activate(e, i)}
    >{#if i.picto}<CurveIcon name={i.picto.name} size={14} testid={i.picto.testid} /> {:else if i.icone}<Icon name={i.icone} size={14} /> {/if}{shown(i)}</button>
  {/if}
{/snippet}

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
  .sep {
    align-self: stretch;
    width: 1px;
    margin: 0 var(--s1);
    background: var(--border-strong);
  }
</style>
