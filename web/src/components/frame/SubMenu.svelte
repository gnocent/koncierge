<script module lang="ts">
  /** The current element of line 2, said once: the pane that is pressed, else the current entry that is not folded away (`hidden`). The focus (`Screen`) and the keeping in sight (here) both read it. */
  export const CURRENT = '[aria-pressed="true"], [aria-current="page"]:not([hidden])';
</script>

<script lang="ts">
  // Line 2 of the frame: the screens of the domain, as links that keep the date and the window. A screen that has panes (`volets`) puts its
  // own entry behind « Écran ▾ » and shows its panes after it; the closed entries stay in the DOM (`hidden`). Past the width the line scrolls
  // sideways; a fade on the edge that hides links says there are more, and the current link is kept in sight.
  import { PANEL, onEscape } from '../../lib/keys';
  import type { Snippet } from 'svelte';
  import CurveIcon from '../CurveIcon.svelte';
  import { t, type Key } from '../../lib/i18n';
  import { entryHref } from '../../lib/links';
  import { router } from '../../lib/router.svelte';
  import { tip } from '../../lib/tip';
  import type { Picto } from '../../lib/pictos';
  import type { Ecran } from '../../lib/tree';

  // The identifiers of the v33 that the entries keep, written whole so that the check of the identifiers reads them.
  const COUNTS: Record<string, { testid: string; tip: Key }> = {
    alerts: { testid: 'tab-alerts-count', tip: 'tab.alerts.count' },
    approvals: { testid: 'tab-approvals-count', tip: 'approval.tab.count' },
  };
  const PICTO = { testid: 'tab-picto' };
  const PICTO_IDS: Record<string, { testid: string }> = {
    note: { testid: 'tab-note-icon' },
    streams: { testid: 'tab-streams-icon' },
  };

  let {
    ecrans,
    courant,
    cluster,
    alertCount = 0,
    pending = 0,
    volets,
  }: {
    /** The entries of the menu of the domain (`menuOf`). */
    ecrans: Ecran[];
    /** The `id` of the screen in view. */
    courant: string;
    cluster: string;
    /** The alerts under way, shown on the entry that names the `alerts` counter. */
    alertCount?: number;
    /** The requests that wait, shown on the entry that names the `approvals` counter. */
    pending?: number;
    volets?: Snippet;
  } = $props();

  let open = $state(false);
  let scroller = $state<HTMLDivElement | null>(null);

  const FADE = 56;

  function count(e: Ecran): number {
    return e.compteur === 'alerts' ? alertCount : e.compteur === 'approvals' ? pending : 0;
  }
  // With entries and panes, the entries go behind « Écran ▾ »; panes alone have nothing to put behind it.
  const drop = $derived(!!volets && ecrans.length > 0);
  const current = $derived(ecrans.find((e) => e.id === courant));

  $effect(() => {
    const el = scroller;
    if (!el) return;
    const fades = () => {
      const more = el.scrollWidth - el.clientWidth;
      el.style.setProperty('--fl', el.scrollLeft > 2 ? `${FADE}px` : '0px');
      el.style.setProperty('--fr', more - el.scrollLeft > 2 ? `${FADE}px` : '0px');
    };
    fades();
    el.addEventListener('scroll', fades, { passive: true });
    const ro = new ResizeObserver(fades);
    ro.observe(el);
    if (el.firstElementChild) ro.observe(el.firstElementChild);
    return () => {
      el.removeEventListener('scroll', fades);
      ro.disconnect();
    };
  });

  // The link of the screen is never under a fade.
  $effect(() => {
    void courant;
    const el = scroller;
    const link = el?.querySelector(CURRENT);
    if (!el || !link) return;
    const r = link.getBoundingClientRect();
    const c = el.getBoundingClientRect();
    if (r.left < c.left + FADE) el.scrollLeft -= c.left + FADE - r.left;
    else if (r.right > c.right - FADE) el.scrollLeft += r.right - (c.right - FADE);
  });

  $effect(() =>
    onEscape(PANEL, () => {
      if (!open) return false;
      open = false;
      return true;
    }),
  );
</script>

<div class="menu" data-anchor="menus" data-testid="menu-band">
  <div class="scroller" bind:this={scroller} data-testid="menu-scroller">
    <nav class="line" aria-label={t('frame.screens.label')}>
      {#if drop}
        <button type="button" class="screen" aria-expanded={open} aria-haspopup="true" onclick={() => (open = !open)}>
          {current ? t(current.titre as Key) : t('frame.screen')} ▾
        </button>
      {/if}
      {#each ecrans as e (e.id)}
        {@const n = count(e)}
        {@const c = e.compteur ? COUNTS[e.compteur] : undefined}
        <a
          href={entryHref(e, cluster)}
          class:active={e.id === courant}
          class:drop
          hidden={drop && !open}
          aria-current={e.id === courant ? 'page' : undefined}
          data-testid={e.testid ?? undefined}
          onclick={() => (open = false)}
        >
          {#if e.picto}<CurveIcon name={e.picto as Picto} size={16} testid={(PICTO_IDS[e.picto] ?? PICTO).testid} />{/if}
          {t(e.titre as Key)}{#if n && c}<span class="nb" use:tip={t(c.tip)} data-testid={c.testid}>{n}</span>{/if}
        </a>
      {/each}
      {#if volets}{@render volets()}{/if}
    </nav>
  </div>
</div>

<style>
  .menu {
    position: sticky;
    top: var(--menu-top);
    z-index: 19;
    box-sizing: border-box;
    height: var(--ln2-h);
    overflow: hidden;
    /* Opaque, of the colour of the page: the mesh shows around the frame, not through a line that sticks over the content. */
    background: var(--bg);
    border-bottom: 1px solid var(--border);
  }
  .scroller {
    display: flex;
    align-items: center;
    width: 100%;
    height: 100%;
    padding: 0 var(--s3);
    box-sizing: border-box;
    overflow-x: auto;
    scrollbar-width: none;
    -webkit-mask-image: linear-gradient(90deg, transparent 0, #000 var(--fl, 0px), #000 calc(100% - var(--fr, 0px)), transparent 100%);
    mask-image: linear-gradient(90deg, transparent 0, #000 var(--fl, 0px), #000 calc(100% - var(--fr, 0px)), transparent 100%);
  }
  .scroller::-webkit-scrollbar {
    display: none;
  }
  .line {
    display: flex;
    flex: none;
    align-items: center;
    width: max-content;
    gap: var(--s1);
  }
  a,
  .screen {
    position: relative;
    display: inline-flex;
    flex: none;
    align-items: center;
    gap: var(--s1);
    padding: 0 var(--s3);
    border: none;
    border-radius: var(--r1);
    background: none;
    color: var(--muted);
    font-family: inherit;
    font-size: var(--t2);
    font-weight: 500;
    white-space: nowrap;
    cursor: pointer;
  }
  a[hidden] {
    display: none;
  }
  a:hover,
  .screen:hover {
    color: var(--text);
    background: var(--row-hover);
    text-decoration: none;
  }
  /* The chosen screen is underlined as well as tinted: the tint alone is faint.
     The count is an inline block, so the line does not run under it. */
  a.active {
    color: var(--accent);
    background: var(--accent-soft);
    font-weight: 600;
    text-decoration: underline;
    text-decoration-color: var(--accent);
    text-decoration-thickness: 2px;
    text-underline-offset: 6px;
  }
  .nb {
    display: inline-block;
    margin-left: var(--s1);
    color: var(--muted);
    font-size: var(--t1);
    font-weight: 600;
  }
</style>
