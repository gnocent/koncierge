<script module lang="ts">
  import type { Picto } from '../../lib/pictos';

  /** One entry of the menu of an object: a link (`href`), a button (`onclick`, a checkbox entry with `aria-checked` when `pressed` is set) or, with `off`, a greyed entry that says why. */
  export interface Entree {
    key: string;
    picto: Picto;
    label: string;
    href?: string;
    onclick?: () => void;
    pressed?: boolean;
    /** A line under the label. */
    note?: string;
    /** The entry is there but cannot be taken, and this says why. */
    off?: string;
    testid: string;
    pictoTestid?: string;
  }
</script>

<script lang="ts">
  // The menu of an object, carried by its detail in the column on the right behind « Autres actions ▾ »: two titled groups, « Dans cet écran » (the entries that stay on the same screen) and « Ouvrir » (a tinted
  // ground, the pictogram of the tab where each one leads, never a ↗). « Centrer ici » is added by the menu itself when the object is
  // drawn on the screen (a node that carries `data-menu-node="<cle>"`).
  import { flushSync } from 'svelte';
  import { t } from '../../lib/i18n';
  import CurveIcon from '../CurveIcon.svelte';

  let { ici = [], ouvrir = [], cle, titre, testid, deplie = false }: { ici?: Entree[]; ouvrir?: Entree[]; cle?: string; titre?: string; testid: string; deplie?: boolean } = $props();

  const uid = $props.id();
  let pop: HTMLDivElement | undefined = $state();
  let bouton: HTMLButtonElement | undefined = $state();
  let ouvert = $state(false);
  let centre = $state(false);
  // Whether Escape asked for the closing.
  let echap = false;

  // The first node on screen that carries the key (several drawings may use the same key).
  const noeud = (): Element | null => {
    if (!cle) return null;
    const tous = [...document.querySelectorAll(`[data-menu-node="${CSS.escape(cle)}"]`)];
    return tous.find((n) => n.getClientRects().length > 0) ?? tous[0] ?? null;
  };

  const sousBouton = (): { x: number; y: number } => {
    const r = bouton?.getBoundingClientRect();
    return { x: r?.left ?? 0, y: (r?.bottom ?? 0) + 4 };
  };

  // The line « Centrer ici » is known before the menu is shown, so that the height measured to keep it inside the window counts it.
  function avant(e: Event) {
    if ((e as ToggleEvent).newState !== 'open' || !pop) return;
    flushSync(() => (centre = noeud() !== null));
    const p = sousBouton();
    pop.style.left = `${p.x}px`;
    pop.style.top = `${p.y}px`;
  }

  function surBascule(e: Event) {
    const o = (e as ToggleEvent).newState === 'open';
    ouvert = o;
    if (o && pop?.matches(':popover-open')) {
      // Kept inside the window, now that the height of the menu is known.
      const p = sousBouton();
      pop.style.left = `${Math.max(0, Math.min(p.x, window.innerWidth - pop.offsetWidth))}px`;
      pop.style.top = `${Math.max(0, Math.min(p.y, window.innerHeight - pop.offsetHeight))}px`;
    }
    if (o) (items().find((i) => !i.classList.contains('off')) ?? items()[0])?.focus({ preventScroll: true });
    if (!o && echap) {
      echap = false;
      bouton?.focus();
    }
  }

  /** The entries the arrows walk through (a greyed one too: it says why it is greyed, and does nothing). */
  const items = (): HTMLElement[] => (pop ? [...pop.querySelectorAll<HTMLElement>('a.it, button.it, span.it.off')] : []);

  // Tab out of the menu closes it, and the focus goes where Tab took it. Its own button is left alone: a click on it toggles the menu, and closing it here would reopen it.
  function sortie(e: FocusEvent) {
    const vers = e.relatedTarget as Node | null;
    if (vers && vers !== bouton && pop && !pop.contains(vers) && pop.matches(':popover-open')) pop.hidePopover();
  }

  function clavier(e: KeyboardEvent) {
    if (e.key === 'Tab') {
      // Tab leaves the menu and closes it; Shift+Tab gives the focus back to what opened it.
      pop?.hidePopover();
      if (e.shiftKey) {
        e.preventDefault();
        bouton?.focus();
      }
      return;
    }
    if (!['ArrowDown', 'ArrowUp', 'Home', 'End'].includes(e.key)) return;
    const l = items();
    if (l.length === 0) return;
    e.preventDefault();
    const i = l.indexOf(document.activeElement as HTMLElement);
    const n = e.key === 'Home' ? 0 : e.key === 'End' ? l.length - 1 : e.key === 'ArrowDown' ? (i + 1) % l.length : (i <= 0 ? l.length : i) - 1;
    l[n].focus();
  }

  function centrer() {
    const el = noeud();
    pop?.hidePopover();
    if (!el) return;
    el.scrollIntoView({ block: 'center', inline: 'center' });
    // The mark that stays (what the tests and assistive tools read) until the next centring; the outline is the visual one, for 4 s.
    document.querySelectorAll('[data-anchored]').forEach((o) => o.removeAttribute('data-anchored'));
    el.setAttribute('data-anchored', 'true');
    el.classList.add('anchor-hl');
    setTimeout(() => el.classList.remove('anchor-hl'), 4000);
  }

  function choisit(e: Entree) {
    pop?.hidePopover();
    e.onclick?.();
  }

  // Unfolded: no button and no popover, the groups are in the detail itself; « Centrer ici » is known as soon as the detail is shown.
  $effect(() => {
    if (deplie) centre = noeud() !== null;
  });

  const role = (r: string) => (deplie ? undefined : r);

  // A menu with no entry has no button: nothing to open.
  const entrees = $derived(ici.length + ouvrir.length > 0);
</script>

{#snippet entree(e: Entree)}
  {#if e.off}
    <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
    <span class="it off" role={role('menuitem')} tabindex={deplie ? undefined : -1} aria-disabled="true" data-testid={e.testid}
      ><CurveIcon name={e.picto} size={18} testid={e.pictoTestid ?? 'menu-picto'} /><span class="lbl">{e.label}<span class="note">{e.off}</span></span></span
    >
  {:else if e.href !== undefined}
    <a class="it" role={role('menuitem')} href={e.href} onclick={() => pop?.hidePopover()} data-testid={e.testid}
      ><CurveIcon name={e.picto} size={18} testid={e.pictoTestid ?? 'menu-picto'} /><span class="lbl">{e.label}{#if e.note}<span class="note">{e.note}</span>{/if}</span></a
    >
  {:else}
    <button class="it" type="button" role={role(e.pressed === undefined ? 'menuitem' : 'menuitemcheckbox')} aria-checked={e.pressed} onclick={() => choisit(e)} data-testid={e.testid}
      ><CurveIcon name={e.picto} size={18} testid={e.pictoTestid ?? 'menu-picto'} /><span class="lbl">{e.label}{#if e.note}<span class="note">{e.note}</span>{/if}</span></button
    >
  {/if}
{/snippet}

<svelte:window onkeydown={(e) => e.key === 'Escape' && ouvert && (echap = true)} />

{#if entrees && deplie}
  <div class="objmenu plie" data-menu-owner={cle} data-testid="{testid}-list">
    {#if ici.length > 0 || centre}
      <section data-menu="here" role="group" aria-labelledby="{uid}-here">
        <h5 id="{uid}-here">{t('frame.menu.here')}</h5>
        <ul>
          {#each ici as e (e.key)}<li>{@render entree(e)}</li>{/each}
          {#if centre}
            <li><button class="it" type="button" onclick={centrer} data-testid="{testid}-center"><CurveIcon name="cible" size={18} testid="menu-picto" /><span class="lbl">{t('frame.menu.center')}</span></button></li>
          {/if}
        </ul>
      </section>
    {/if}
    {#if ouvrir.length > 0}
      <section class="open" data-menu="open" role="group" aria-labelledby="{uid}-open">
        <h5 id="{uid}-open">{t('frame.menu.open')}</h5>
        <ul>
          {#each ouvrir as e (e.key)}<li>{@render entree(e)}</li>{/each}
        </ul>
      </section>
    {/if}
  </div>
{:else if entrees}
  <div class="objmenu" data-menu-owner={cle}>
    <button class="act more" type="button" bind:this={bouton} popovertarget={uid} aria-haspopup="menu" aria-expanded={ouvert} data-menu-more data-testid="{testid}-more">{t('frame.menu.more')} ▾</button>
    <div class="pop" id={uid} popover="auto" role="menu" tabindex="-1" bind:this={pop} onbeforetoggle={avant} ontoggle={surBascule} onkeydown={clavier} onfocusout={sortie} data-testid="{testid}-menu">
      {#if titre}<div class="tete">{titre}</div>{/if}
      {#if ici.length > 0 || centre}
        <section data-menu="here" role="group" aria-labelledby="{uid}-here">
          <h5 id="{uid}-here" role="presentation">{t('frame.menu.here')}</h5>
          {#each ici as e (e.key)}{@render entree(e)}{/each}
          {#if centre}
            <button class="it" type="button" role="menuitem" onclick={centrer} data-testid="{testid}-center"><CurveIcon name="cible" size={18} testid="menu-picto" /><span class="lbl">{t('frame.menu.center')}</span></button>
          {/if}
        </section>
      {/if}
      {#if ouvrir.length > 0}
        <section class="open" data-menu="open" role="group" aria-labelledby="{uid}-open">
          <h5 id="{uid}-open" role="presentation">{t('frame.menu.open')}</h5>
          {#each ouvrir as e (e.key)}{@render entree(e)}{/each}
        </section>
      {/if}
    </div>
  </div>
{/if}

<style>
  .objmenu {
    display: inline-block;
  }
  .objmenu.plie {
    display: block;
    width: 100%;
  }
  ul {
    list-style: none;
    margin: 0;
    padding: 0;
  }
  .pop {
    position: fixed;
    inset: auto;
    margin: 0;
    width: 17rem;
    max-width: calc(100vw - var(--s4));
    max-height: calc(100vh - var(--s4));
    overflow: auto;
    padding: var(--s1);
    background: var(--surface);
    color: var(--text);
    border: 1px solid var(--border-strong);
    border-radius: var(--r2);
    box-shadow: var(--shadow-3);
  }
  .pop:popover-open {
    display: flex;
    flex-direction: column;
  }
  .tete {
    padding: var(--s2) var(--s3);
    font-size: var(--t2);
    font-weight: 600;
    overflow-wrap: anywhere;
  }
  section {
    display: flex;
    flex-direction: column;
  }
  section.open {
    margin-top: var(--s1);
    padding-bottom: var(--s1);
    background: color-mix(in srgb, var(--accent) 7%, var(--surface));
    border-radius: var(--r1);
  }
  h5 {
    margin: 0;
    padding: var(--s2) var(--s3) var(--s1);
    font-size: var(--t1);
    font-weight: 600;
    color: var(--muted);
  }
  .it {
    display: flex;
    align-items: center;
    gap: var(--s2);
    width: 100%;
    padding: var(--s2) var(--s3);
    border: 0;
    border-radius: var(--r1);
    background: none;
    box-shadow: none;
    color: var(--text);
    font-size: var(--t2);
    text-align: left;
    text-decoration: none;
  }
  .it:hover {
    background: var(--row-hover);
  }
  section.open .it:hover {
    background: color-mix(in srgb, var(--accent) 12%, var(--surface));
  }
  .it[aria-checked='true'] {
    color: var(--accent);
  }
  .it.off {
    opacity: 0.55;
    cursor: not-allowed;
  }
  .lbl {
    flex: 1;
    min-width: 0;
    overflow-wrap: anywhere;
  }
  .note {
    display: block;
    font-size: var(--t1);
    font-weight: 400;
    color: var(--muted);
  }
</style>
